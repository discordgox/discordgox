package cache

import (
	"context"
	"sync"
	"time"

	"github.com/discordgox/discordgox/snowflake"
)

const (
	indexShardCount = 32
	indexShardMask  = indexShardCount - 1
)

// ScopedStore is an optional extension of Store for backends that support
// native secondary-index queries grouped by a parent snowflake ID (such as
// GuildID or ChannelID).
type ScopedStore[K comparable, V any] interface {
	Store[K, V]
	GetByScope(ctx context.Context, scopeID snowflake.ID) ([]V, error)
}

// ScopedDeleter is an optional extension of Store for backends that can delete
// all entries belonging to a parent scope ID in O(entries in scope) time.
type ScopedDeleter interface {
	DeleteByScope(ctx context.Context, scopeID snowflake.ID) (int, error)
}

type keyIndexShard[K comparable] struct {
	mu        sync.RWMutex
	keyScopes map[K]snowflake.ID
}

type scopeIndexShard[K comparable] struct {
	mu      sync.RWMutex
	byScope map[snowflake.ID]map[K]struct{}
}

// scopeIndexedStore wraps a Store[K, V] with a 32-shard O(1)-key secondary index
// grouped by a parent scope ID (such as GuildID or ChannelID) so per-guild and
// per-channel queries and deletions avoid full-store scans and global lock contention.
//
// Lock ordering invariant: ALWAYS acquire keyIndexShard.mu before scopeIndexShard.mu.
// Never acquire a keyIndexShard.mu while holding a scopeIndexShard.mu, and never
// hold two scopeIndexShard locks simultaneously.
type scopeIndexedStore[K comparable, V any] struct {
	inner       Store[K, V]
	scopeOf     func(K, V) (snowflake.ID, bool)
	keyShards   [indexShardCount]keyIndexShard[K]
	scopeShards [indexShardCount]scopeIndexShard[K]
}

func newScopeIndexedStore[K comparable, V any](inner Store[K, V], scopeOf func(K, V) (snowflake.ID, bool)) *scopeIndexedStore[K, V] {
	idx := &scopeIndexedStore[K, V]{
		inner:   inner,
		scopeOf: scopeOf,
	}
	for i := range idx.keyShards {
		idx.keyShards[i].keyScopes = make(map[K]snowflake.ID)
	}
	for i := range idx.scopeShards {
		idx.scopeShards[i].byScope = make(map[snowflake.ID]map[K]struct{})
	}
	if hookable, ok := inner.(EvictionHookable[K]); ok {
		hookable.SetEvictHook(idx.onEvictKey)
	}
	return idx
}

func (s *scopeIndexedStore[K, V]) keyShardFor(key K) *keyIndexShard[K] {
	return &s.keyShards[hashKey(key)&indexShardMask]
}

func (s *scopeIndexedStore[K, V]) scopeShardFor(scope snowflake.ID) *scopeIndexShard[K] {
	return &s.scopeShards[mix64(uint64(scope))&indexShardMask]
}

func (s *scopeIndexedStore[K, V]) onEvictKey(key K) {
	s.removeKey(key)
}

func (s *scopeIndexedStore[K, V]) indexedKeyCount() int {
	total := 0
	for i := range s.keyShards {
		ks := &s.keyShards[i]
		ks.mu.RLock()
		total += len(ks.keyScopes)
		ks.mu.RUnlock()
	}
	return total
}

// Get returns the value for key from the backing store.
func (s *scopeIndexedStore[K, V]) Get(ctx context.Context, key K) (V, bool, error) {
	return s.inner.Get(ctx, key)
}

// Set stores key and val in the backing store and updates the scope index.
func (s *scopeIndexedStore[K, V]) Set(ctx context.Context, key K, val V) error {
	if err := s.inner.Set(ctx, key, val); err != nil {
		return err
	}

	mem, isMem := s.inner.(*MemoryStore[K, V])
	newScope, hasNew := s.scopeOf(key, val)
	if !hasNew {
		newScope = 0
	}

	ks := s.keyShardFor(key)
	ks.mu.Lock()
	if isMem && !mem.exists(key) {
		s.removeKeyLocked(ks, key)
		ks.mu.Unlock()
		return nil
	}
	oldScope, existed := ks.keyScopes[key]
	if existed && oldScope == newScope && newScope != 0 {
		ks.mu.Unlock()
		return nil
	}
	if existed && oldScope != newScope {
		delete(ks.keyScopes, key)
		oldSS := s.scopeShardFor(oldScope)
		oldSS.mu.Lock()
		if set, ok := oldSS.byScope[oldScope]; ok {
			delete(set, key)
			if len(set) == 0 {
				delete(oldSS.byScope, oldScope)
			}
		}
		oldSS.mu.Unlock()
	}
	if newScope != 0 {
		newSS := s.scopeShardFor(newScope)
		newSS.mu.Lock()
		set, exists := newSS.byScope[newScope]
		if !exists {
			set = make(map[K]struct{})
			newSS.byScope[newScope] = set
		}
		set[key] = struct{}{}
		newSS.mu.Unlock()
		ks.keyScopes[key] = newScope
	}
	ks.mu.Unlock()
	return nil
}

// Delete removes key from the backing store and the scope index.
func (s *scopeIndexedStore[K, V]) Delete(ctx context.Context, key K) error {
	if err := s.inner.Delete(ctx, key); err != nil {
		return err
	}
	s.removeKey(key)
	return nil
}

// Clear removes all entries from the backing store and clears the scope index.
func (s *scopeIndexedStore[K, V]) Clear(ctx context.Context) error {
	if err := s.inner.Clear(ctx); err != nil {
		return err
	}
	// Lock key shards in ascending order first, then clear each scope shard one at a time
	// to preserve the keyShard -> scopeShard lock ordering invariant.
	for i := range s.keyShards {
		s.keyShards[i].mu.Lock()
		clear(s.keyShards[i].keyScopes)
	}
	for i := range s.scopeShards {
		ss := &s.scopeShards[i]
		ss.mu.Lock()
		clear(ss.byScope)
		ss.mu.Unlock()
	}
	for i := indexShardCount - 1; i >= 0; i-- {
		s.keyShards[i].mu.Unlock()
	}
	return nil
}

// Len returns the number of entries in the backing store.
func (s *scopeIndexedStore[K, V]) Len(ctx context.Context) (int, error) {
	return s.inner.Len(ctx)
}

// Sweep runs Sweep on the backing store and removes evicted keys from the scope index.
func (s *scopeIndexedStore[K, V]) Sweep(ctx context.Context, shouldRemove func(key K, val V, storedAt time.Time) bool) (int, error) {
	if shouldRemove == nil {
		return s.inner.Sweep(ctx, nil)
	}
	var removedMu sync.Mutex
	var removed []K
	n, err := s.inner.Sweep(ctx, func(key K, val V, storedAt time.Time) bool {
		if shouldRemove(key, val, storedAt) {
			removedMu.Lock()
			removed = append(removed, key)
			removedMu.Unlock()
			return true
		}
		return false
	})
	for _, k := range removed {
		s.removeKey(k)
	}
	return n, err
}

// Range iterates over all entries in the backing store.
func (s *scopeIndexedStore[K, V]) Range(ctx context.Context, fn func(key K, val V) bool) error {
	return s.inner.Range(ctx, fn)
}

func (s *scopeIndexedStore[K, V]) removeKey(key K) bool {
	ks := s.keyShardFor(key)
	ks.mu.Lock()
	existed := s.removeKeyLocked(ks, key)
	ks.mu.Unlock()
	return existed
}

func (s *scopeIndexedStore[K, V]) removeKeyLocked(ks *keyIndexShard[K], key K) bool {
	oldScope, existed := ks.keyScopes[key]
	if !existed {
		return false
	}
	delete(ks.keyScopes, key)

	ss := s.scopeShardFor(oldScope)
	ss.mu.Lock()
	if set, ok := ss.byScope[oldScope]; ok {
		delete(set, key)
		if len(set) == 0 {
			delete(ss.byScope, oldScope)
		}
	}
	ss.mu.Unlock()
	return true
}

func (s *scopeIndexedStore[K, V]) snapshotScopeKeys(scopeID snowflake.ID) []K {
	ss := s.scopeShardFor(scopeID)
	ss.mu.RLock()
	set := ss.byScope[scopeID]
	if len(set) == 0 {
		ss.mu.RUnlock()
		return nil
	}
	keys := make([]K, 0, len(set))
	for k := range set {
		keys = append(keys, k)
	}
	ss.mu.RUnlock()
	return keys
}

// GetByScope returns all live cached entries currently indexed under scopeID,
// lazily pruning any keys that were evicted by LRU/TTL from the backing Store.
func (s *scopeIndexedStore[K, V]) GetByScope(ctx context.Context, scopeID snowflake.ID) ([]V, error) {
	keys := s.snapshotScopeKeys(scopeID)
	if len(keys) == 0 {
		return nil, nil
	}

	out := make([]V, 0, len(keys))
	var stale []K
	for _, k := range keys {
		if err := ctx.Err(); err != nil {
			return out, err
		}
		v, ok, err := s.inner.Get(ctx, k)
		if err != nil {
			return out, err
		}
		if ok {
			out = append(out, v)
		} else {
			stale = append(stale, k)
		}
	}
	mem, isMem := s.inner.(*MemoryStore[K, V])
	for _, k := range stale {
		if isMem {
			ks := s.keyShardFor(k)
			ks.mu.Lock()
			if !mem.exists(k) {
				s.removeKeyLocked(ks, k)
			}
			ks.mu.Unlock()
		} else if _, ok, gErr := s.inner.Get(ctx, k); gErr == nil && !ok {
			s.removeKey(k)
		}
	}
	return out, nil
}

// DeleteByScope deletes all backing store and index entries indexed under scopeID
// in O(entries in scope) time.
func (s *scopeIndexedStore[K, V]) DeleteByScope(ctx context.Context, scopeID snowflake.ID) (int, error) {
	if err := ctx.Err(); err != nil {
		return 0, err
	}
	keys := s.snapshotScopeKeys(scopeID)
	if len(keys) == 0 {
		return 0, nil
	}

	removed := 0
	for _, k := range keys {
		if err := ctx.Err(); err != nil {
			return removed, err
		}
		if err := s.inner.Delete(ctx, k); err != nil {
			return removed, err
		}
		if s.removeKey(k) {
			removed++
		}
	}
	return removed, nil
}
