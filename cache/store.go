package cache

import (
	"container/list"
	"context"
	"fmt"
	"sync"
	"time"

	"github.com/discordgox/discordgox/metrics"
	"github.com/discordgox/discordgox/snowflake"
)

// CompositeKey identifies an entity scoped by a parent GuildID or ChannelID without string allocation.
type CompositeKey struct {
	ScopeID  snowflake.ID
	EntityID snowflake.ID
}

// Store defines a pluggable, context-aware backing store for cached Discord entities
// (in-memory sharded LRU/TTL store, no-op store, or external Redis/KV backend).
type Store[K comparable, V any] interface {
	Get(ctx context.Context, key K) (V, bool, error)
	Set(ctx context.Context, key K, val V) error
	Delete(ctx context.Context, key K) error
	Clear(ctx context.Context) error
	Len(ctx context.Context) (int, error)
	Sweep(ctx context.Context, shouldRemove func(key K, val V, storedAt time.Time) bool) (int, error)
	Range(ctx context.Context, fn func(key K, val V) bool) error
}

// EvictionHookable is an optional interface implemented by Store backends that
// notify a wrapper (such as scopeIndexedStore) when a key is evicted by LRU,
// TTL expiration, or RetainFilter.
type EvictionHookable[K comparable] interface {
	SetEvictHook(fn func(key K))
}

// Policy configures eviction, TTL, sharding, retention filtering, cloning, and telemetry for a Store.
type Policy[K comparable, V any] struct {
	Disabled     bool
	MaxSize      int           // 0 means unlimited.
	TTL          time.Duration // 0 means no expiration.
	ShardCount   int           // Defaults to 32 (clamped to 1 when MaxSize > 0 && MaxSize < 64).
	RetainFilter func(key K, val V) bool
	CloneFunc    func(val V) V // Optional deep-clone applied on write (Set) and after lock release on read (Get, Range).
	EntityName   string
	Metrics      metrics.Recorder
}

// NewStore instantiates either a NoopStore (when policy.Disabled is true) or a MemoryStore.
func NewStore[K comparable, V any](policy Policy[K, V]) Store[K, V] {
	if policy.Disabled {
		return NoopStore[K, V]{}
	}
	return NewMemoryStore(policy)
}

// NoopStore discards all writes and always returns cache misses.
type NoopStore[K comparable, V any] struct{}

// Get returns the zero value and false.
func (NoopStore[K, V]) Get(context.Context, K) (V, bool, error) {
	var zero V
	return zero, false, nil
}

// Set discards the write and returns nil.
func (NoopStore[K, V]) Set(context.Context, K, V) error { return nil }

// Delete does nothing and returns nil.
func (NoopStore[K, V]) Delete(context.Context, K) error { return nil }

// Clear does nothing and returns nil.
func (NoopStore[K, V]) Clear(context.Context) error { return nil }

// Len always returns 0.
func (NoopStore[K, V]) Len(context.Context) (int, error) { return 0, nil }

// Sweep does nothing and returns 0.
func (NoopStore[K, V]) Sweep(context.Context, func(K, V, time.Time) bool) (int, error) {
	return 0, nil
}

// Range does nothing and returns nil.
func (NoopStore[K, V]) Range(context.Context, func(K, V) bool) error { return nil }

// DeleteByScope does nothing and returns 0.
func (NoopStore[K, V]) DeleteByScope(context.Context, snowflake.ID) (int, error) {
	return 0, nil
}

type lruEntry[K comparable, V any] struct {
	key       K
	val       V
	storedAt  time.Time
	expiresAt time.Time
}

type storeShard[K comparable, V any] struct {
	mu      sync.Mutex
	maxSize int
	items   map[K]*list.Element
	lru     *list.List
}

// MemoryStore is a lock-striped, O(1) LRU + TTL in-memory Store.
type MemoryStore[K comparable, V any] struct {
	policy    Policy[K, V]
	shardMask uint64
	shards    []storeShard[K, V]
	onEvict   func(K)
}

// NewMemoryStore constructs a sharded MemoryStore using policy.
func NewMemoryStore[K comparable, V any](policy Policy[K, V]) *MemoryStore[K, V] {
	shardCount := policy.ShardCount
	if shardCount <= 0 {
		shardCount = 32
	}
	// Round shardCount up to nearest power of two.
	pow2 := 1
	for pow2 < shardCount {
		pow2 <<= 1
	}
	shardCount = pow2

	// For small MaxSize bounds, a single shard guarantees exact global LRU count.
	if policy.MaxSize > 0 && policy.MaxSize < 64 {
		shardCount = 1
	}

	shards := make([]storeShard[K, V], shardCount)
	baseCap := 0
	rem := 0
	if policy.MaxSize > 0 {
		baseCap = policy.MaxSize / shardCount
		rem = policy.MaxSize % shardCount
	}

	for i := range shards {
		capLimit := baseCap
		if i < rem {
			capLimit++
		}
		shards[i] = storeShard[K, V]{
			maxSize: capLimit,
			items:   make(map[K]*list.Element),
			lru:     list.New(),
		}
	}

	return &MemoryStore[K, V]{
		policy:    policy,
		shardMask: uint64(shardCount - 1),
		shards:    shards,
	}
}

func (m *MemoryStore[K, V]) shardFor(key K) *storeShard[K, V] {
	h := hashKey(key)
	return &m.shards[h&m.shardMask]
}

// SetEvictHook registers fn to be invoked whenever an entry is evicted.
// Must be configured before concurrent use.
func (m *MemoryStore[K, V]) SetEvictHook(fn func(K)) {
	m.onEvict = fn
}

// Get returns the cached value for key and reports whether it existed and had not expired.
func (m *MemoryStore[K, V]) Get(ctx context.Context, key K) (V, bool, error) {
	if err := ctx.Err(); err != nil {
		var zero V
		return zero, false, err
	}
	sh := m.shardFor(key)
	sh.mu.Lock()

	elem, ok := sh.items[key]
	if !ok {
		sh.mu.Unlock()
		if m.policy.Metrics != nil {
			m.policy.Metrics.OnCacheAccess(m.policy.EntityName, false)
		}
		var zero V
		return zero, false, nil
	}
	entry := elem.Value.(*lruEntry[K, V])
	if !entry.expiresAt.IsZero() && time.Now().After(entry.expiresAt) {
		sh.lru.Remove(elem)
		delete(sh.items, key)
		sh.mu.Unlock()
		if m.onEvict != nil {
			m.onEvict(key)
		}
		if m.policy.Metrics != nil {
			m.policy.Metrics.OnCacheEvict(m.policy.EntityName, 1)
			m.policy.Metrics.OnCacheAccess(m.policy.EntityName, false)
		}
		var zero V
		return zero, false, nil
	}
	sh.lru.MoveToFront(elem)
	val := entry.val
	sh.mu.Unlock()
	if m.policy.CloneFunc != nil {
		val = m.policy.CloneFunc(val)
	}
	if m.policy.Metrics != nil {
		m.policy.Metrics.OnCacheAccess(m.policy.EntityName, true)
	}
	return val, true, nil
}

// Set inserts or updates key with val, enforcing RetainFilter, TTL, and per-shard MaxSize LRU eviction.
func (m *MemoryStore[K, V]) Set(ctx context.Context, key K, val V) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if m.policy.RetainFilter != nil && !m.policy.RetainFilter(key, val) {
		sh := m.shardFor(key)
		sh.mu.Lock()
		existed := false
		if elem, ok := sh.items[key]; ok {
			sh.lru.Remove(elem)
			delete(sh.items, key)
			existed = true
		}
		sh.mu.Unlock()
		if existed && m.onEvict != nil {
			m.onEvict(key)
		}
		return nil
	}
	if m.policy.CloneFunc != nil {
		val = m.policy.CloneFunc(val)
	}

	now := time.Now()
	var exp time.Time
	if m.policy.TTL > 0 {
		exp = now.Add(m.policy.TTL)
	}

	sh := m.shardFor(key)
	sh.mu.Lock()

	if elem, ok := sh.items[key]; ok {
		entry := elem.Value.(*lruEntry[K, V])
		entry.val = val
		entry.storedAt = now
		entry.expiresAt = exp
		sh.lru.MoveToFront(elem)
		sh.mu.Unlock()
		return nil
	}

	entry := &lruEntry[K, V]{
		key:       key,
		val:       val,
		storedAt:  now,
		expiresAt: exp,
	}
	elem := sh.lru.PushFront(entry)
	sh.items[key] = elem

	evicted := 0
	var firstEvicted K
	var extraEvicted []K
	if sh.maxSize > 0 {
		for sh.lru.Len() > sh.maxSize {
			oldest := sh.lru.Back()
			if oldest == nil {
				break
			}
			oldEntry := oldest.Value.(*lruEntry[K, V])
			sh.lru.Remove(oldest)
			delete(sh.items, oldEntry.key)
			if m.onEvict != nil {
				if evicted == 0 {
					firstEvicted = oldEntry.key
				} else {
					extraEvicted = append(extraEvicted, oldEntry.key)
				}
			}
			evicted++
		}
	}
	sh.mu.Unlock()
	if m.onEvict != nil && evicted > 0 {
		m.onEvict(firstEvicted)
		for _, k := range extraEvicted {
			m.onEvict(k)
		}
	}
	if evicted > 0 && m.policy.Metrics != nil {
		m.policy.Metrics.OnCacheEvict(m.policy.EntityName, evicted)
	}
	return nil
}

func (m *MemoryStore[K, V]) exists(key K) bool {
	sh := m.shardFor(key)
	sh.mu.Lock()
	defer sh.mu.Unlock()

	elem, ok := sh.items[key]
	if !ok {
		return false
	}
	entry := elem.Value.(*lruEntry[K, V])
	return entry.expiresAt.IsZero() || !time.Now().After(entry.expiresAt)
}

// Delete removes key from the store if present.
func (m *MemoryStore[K, V]) Delete(ctx context.Context, key K) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	sh := m.shardFor(key)
	sh.mu.Lock()
	if elem, ok := sh.items[key]; ok {
		sh.lru.Remove(elem)
		delete(sh.items, key)
	}
	sh.mu.Unlock()
	return nil
}

// Clear removes all entries from every shard.
func (m *MemoryStore[K, V]) Clear(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	for i := range m.shards {
		sh := &m.shards[i]
		sh.mu.Lock()
		clear(sh.items)
		sh.lru.Init()
		sh.mu.Unlock()
	}
	return nil
}

// Len returns the total number of entries currently stored across all shards.
func (m *MemoryStore[K, V]) Len(ctx context.Context) (int, error) {
	if err := ctx.Err(); err != nil {
		return 0, err
	}
	total := 0
	for i := range m.shards {
		sh := &m.shards[i]
		sh.mu.Lock()
		total += len(sh.items)
		sh.mu.Unlock()
	}
	return total, nil
}

// Sweep removes expired entries and entries for which shouldRemove returns true, returning the evicted count.
func (m *MemoryStore[K, V]) Sweep(ctx context.Context, shouldRemove func(key K, val V, storedAt time.Time) bool) (int, error) {
	now := time.Now()
	removed := 0
	for i := range m.shards {
		if err := ctx.Err(); err != nil {
			return removed, err
		}
		sh := &m.shards[i]
		var evictedKeys []K
		sh.mu.Lock()
		for elem := sh.lru.Back(); elem != nil; {
			prev := elem.Prev()
			entry := elem.Value.(*lruEntry[K, V])
			expired := !entry.expiresAt.IsZero() && now.After(entry.expiresAt)
			if expired || (shouldRemove != nil && shouldRemove(entry.key, entry.val, entry.storedAt)) {
				sh.lru.Remove(elem)
				delete(sh.items, entry.key)
				if m.onEvict != nil {
					evictedKeys = append(evictedKeys, entry.key)
				}
				removed++
			}
			elem = prev
		}
		sh.mu.Unlock()
		if m.onEvict != nil {
			for _, k := range evictedKeys {
				m.onEvict(k)
			}
		}
	}
	if removed > 0 && m.policy.Metrics != nil {
		m.policy.Metrics.OnCacheEvict(m.policy.EntityName, removed)
	}
	return removed, nil
}

// Range snapshots non-expired entries per shard and calls fn until fn returns false.
func (m *MemoryStore[K, V]) Range(ctx context.Context, fn func(key K, val V) bool) error {
	now := time.Now()
	for i := range m.shards {
		if err := ctx.Err(); err != nil {
			return err
		}
		sh := &m.shards[i]
		sh.mu.Lock()
		snap := make([]lruEntry[K, V], 0, len(sh.items))
		for elem := sh.lru.Front(); elem != nil; elem = elem.Next() {
			entry := elem.Value.(*lruEntry[K, V])
			if !entry.expiresAt.IsZero() && now.After(entry.expiresAt) {
				continue
			}
			snap = append(snap, *entry)
		}
		sh.mu.Unlock()

		for _, entry := range snap {
			val := entry.val
			if m.policy.CloneFunc != nil {
				val = m.policy.CloneFunc(val)
			}
			if !fn(entry.key, val) {
				return nil
			}
		}
	}
	return nil
}

func hashKey[K comparable](k K) uint64 {
	switch v := any(k).(type) {
	case snowflake.ID:
		return mix64(uint64(v))
	case CompositeKey:
		return mix64(uint64(v.ScopeID)) ^ mix64(uint64(v.EntityID)*0x9e3779b97f4a7c15)
	case uint64:
		return mix64(v)
	case int64:
		return mix64(uint64(v))
	case int:
		return mix64(uint64(v))
	case string:
		const (
			offset64 = 14695981039346656037
			prime64  = 1099511628211
		)
		var h uint64 = offset64
		for i := 0; i < len(v); i++ {
			h ^= uint64(v[i])
			h *= prime64
		}
		return h
	default:
		s := fmt.Sprint(k)
		const (
			offset64 = 14695981039346656037
			prime64  = 1099511628211
		)
		var h uint64 = offset64
		for i := 0; i < len(s); i++ {
			h ^= uint64(s[i])
			h *= prime64
		}
		return h
	}
}

func mix64(z uint64) uint64 {
	z = (z ^ (z >> 30)) * 0xbf58476d1ce4e5b9
	z = (z ^ (z >> 27)) * 0x94d049bb133111eb
	return z ^ (z >> 31)
}
