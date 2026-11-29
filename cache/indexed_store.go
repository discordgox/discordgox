package cache

import (
	"context"
	"sync"
	"time"

	"github.com/discordgox/discordgox/snowflake"
)

// ScopedStore is an optional extension of Store for backends that support
// native secondary-index queries grouped by a parent snowflake ID (such as
// GuildID or ChannelID).
type ScopedStore[K comparable, V any] interface {
	Store[K, V]
	GetByScope(ctx context.Context, scopeID snowflake.ID) ([]V, error)
}

// scopeIndexedStore wraps a Store[K, V] with an O(1)-key secondary index grouped
// by a parent scope ID (such as GuildID or ChannelID) so per-guild/per-channel
// queries avoid full-store O(N) Range scans across all guilds.
type scopeIndexedStore[K comparable, V any] struct {
	inner     Store[K, V]
	scopeOf   func(K, V) (snowflake.ID, bool)
	mu        sync.RWMutex
	gen       uint64
	byScope   map[snowflake.ID]map[K]struct{}
	keyScopes map[K]snowflake.ID
}

func newScopeIndexedStore[K comparable, V any](inner Store[K, V], scopeOf func(K, V) (snowflake.ID, bool)) *scopeIndexedStore[K, V] {
	idx := &scopeIndexedStore[K, V]{
		inner:     inner,
		scopeOf:   scopeOf,
		byScope:   make(map[snowflake.ID]map[K]struct{}),
		keyScopes: make(map[K]snowflake.ID),
	}
	if mem, ok := inner.(*MemoryStore[K, V]); ok {
		mem.onEvict = idx.removeKey
	}
	return idx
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
	if mem, ok := s.inner.(*MemoryStore[K, V]); ok && mem.policy.RetainFilter != nil && !mem.policy.RetainFilter(key, val) {
		s.removeKey(key)
		return nil
	}
	scope, ok := s.scopeOf(key, val)
	s.mu.Lock()
	s.gen++
	s.removeKeyLocked(key)
	if ok && scope != 0 {
		set, exists := s.byScope[scope]
		if !exists {
			set = make(map[K]struct{})
			s.byScope[scope] = set
		}
		set[key] = struct{}{}
		s.keyScopes[key] = scope
	}
	s.mu.Unlock()
	return nil
}

// Delete removes key from the backing store and the scope index.
func (s *scopeIndexedStore[K, V]) Delete(ctx context.Context, key K) error {
	if err := s.inner.Delete(ctx, key); err != nil {
		return err
	}
	s.mu.Lock()
	s.gen++
	s.removeKeyLocked(key)
	s.mu.Unlock()
	return nil
}

// Clear removes all entries from the backing store and clears the scope index.
func (s *scopeIndexedStore[K, V]) Clear(ctx context.Context) error {
	if err := s.inner.Clear(ctx); err != nil {
		return err
	}
	s.mu.Lock()
	s.gen++
	s.byScope = make(map[snowflake.ID]map[K]struct{})
	s.keyScopes = make(map[K]snowflake.ID)
	s.mu.Unlock()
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
	if len(removed) > 0 {
		s.mu.Lock()
		s.gen++
		for _, k := range removed {
			s.removeKeyLocked(k)
		}
		s.mu.Unlock()
	}
	return n, err
}

// Range iterates over all entries in the backing store.
func (s *scopeIndexedStore[K, V]) Range(ctx context.Context, fn func(key K, val V) bool) error {
	return s.inner.Range(ctx, fn)
}

func (s *scopeIndexedStore[K, V]) removeKey(key K) {
	s.mu.Lock()
	s.gen++
	s.removeKeyLocked(key)
	s.mu.Unlock()
}

func (s *scopeIndexedStore[K, V]) removeKeyLocked(key K) {
	oldScope, existed := s.keyScopes[key]
	if !existed {
		return
	}
	delete(s.keyScopes, key)
	if set, ok := s.byScope[oldScope]; ok {
		delete(set, key)
		if len(set) == 0 {
			delete(s.byScope, oldScope)
		}
	}
}

// GetByScope returns all live cached entries currently indexed under scopeID,
// lazily pruning any keys that were evicted by LRU/TTL from the backing Store.
func (s *scopeIndexedStore[K, V]) GetByScope(ctx context.Context, scopeID snowflake.ID) ([]V, error) {
	s.mu.RLock()
	set := s.byScope[scopeID]
	if len(set) == 0 {
		s.mu.RUnlock()
		return nil, nil
	}
	keys := make([]K, 0, len(set))
	for k := range set {
		keys = append(keys, k)
	}
	snapGen := s.gen
	s.mu.RUnlock()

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
	if len(stale) > 0 {
		s.mu.Lock()
		if s.gen == snapGen {
			for _, k := range stale {
				s.removeKeyLocked(k)
			}
		} else {
			s.mu.Unlock()
			// Re-verify stale keys individually if concurrent mutations happened.
			for _, k := range stale {
				if _, ok, gErr := s.inner.Get(ctx, k); gErr == nil && !ok {
					s.mu.Lock()
					s.removeKeyLocked(k)
					s.mu.Unlock()
				}
			}
			return out, nil
		}
		s.mu.Unlock()
	}
	return out, nil
}
