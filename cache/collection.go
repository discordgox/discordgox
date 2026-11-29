// Package cache provides thread-safe generic collections, sharded LRU/TTL
// entity stores, Gateway state synchronization, and background sweepers.
package cache

import (
	"iter"
	"maps"
	"sync"
)

type kvPair[K comparable, V any] struct {
	key K
	val V
}

// Collection is a concurrency-safe generic map inspired by @discordjs/collection
// with Go iter.Seq / iter.Seq2 support and functional helpers.
type Collection[K comparable, V any] struct {
	mu    sync.RWMutex
	items map[K]V
}

// NewCollection creates an empty Collection.
func NewCollection[K comparable, V any]() *Collection[K, V] {
	return &Collection[K, V]{
		items: make(map[K]V),
	}
}

// Get returns the value for key and whether it existed.
func (c *Collection[K, V]) Get(key K) (V, bool) {
	c.mu.RLock()
	v, ok := c.items[key]
	c.mu.RUnlock()
	return v, ok
}

// Set inserts or replaces the value for key.
func (c *Collection[K, V]) Set(key K, val V) {
	c.mu.Lock()
	c.items[key] = val
	c.mu.Unlock()
}

// Ensure returns the existing value for key, or computes and stores a new one via defaultFn.
func (c *Collection[K, V]) Ensure(key K, defaultFn func(K) V) V {
	c.mu.RLock()
	v, ok := c.items[key]
	c.mu.RUnlock()
	if ok {
		return v
	}

	c.mu.Lock()
	defer c.mu.Unlock()
	if v, ok = c.items[key]; ok {
		return v
	}
	v = defaultFn(key)
	c.items[key] = v
	return v
}

// Has reports whether key exists in the collection.
func (c *Collection[K, V]) Has(key K) bool {
	c.mu.RLock()
	_, ok := c.items[key]
	c.mu.RUnlock()
	return ok
}

// HasAll reports whether every key in keys exists in the collection.
func (c *Collection[K, V]) HasAll(keys ...K) bool {
	c.mu.RLock()
	defer c.mu.RUnlock()
	for _, k := range keys {
		if _, ok := c.items[k]; !ok {
			return false
		}
	}
	return true
}

// HasAny reports whether at least one key in keys exists in the collection.
func (c *Collection[K, V]) HasAny(keys ...K) bool {
	c.mu.RLock()
	defer c.mu.RUnlock()
	for _, k := range keys {
		if _, ok := c.items[k]; ok {
			return true
		}
	}
	return false
}

// Delete removes key from the collection and reports whether it was present.
func (c *Collection[K, V]) Delete(key K) bool {
	c.mu.Lock()
	_, ok := c.items[key]
	if ok {
		delete(c.items, key)
	}
	c.mu.Unlock()
	return ok
}

// Clear removes all entries from the collection.
func (c *Collection[K, V]) Clear() {
	c.mu.Lock()
	clear(c.items)
	c.mu.Unlock()
}

// Len returns the number of items in the collection.
func (c *Collection[K, V]) Len() int {
	c.mu.RLock()
	n := len(c.items)
	c.mu.RUnlock()
	return n
}

// Clone returns a shallow copy of the collection.
func (c *Collection[K, V]) Clone() *Collection[K, V] {
	c.mu.RLock()
	cp := maps.Clone(c.items)
	c.mu.RUnlock()
	return &Collection[K, V]{items: cp}
}

func (c *Collection[K, V]) snapshot() []kvPair[K, V] {
	c.mu.RLock()
	snap := make([]kvPair[K, V], 0, len(c.items))
	for k, v := range c.items {
		snap = append(snap, kvPair[K, V]{key: k, val: v})
	}
	c.mu.RUnlock()
	return snap
}

// All returns an iterator over a snapshot of all key-value pairs taken under RLock,
// allowing callers to mutate the collection or stop iteration early.
func (c *Collection[K, V]) All() iter.Seq2[K, V] {
	return func(yield func(K, V) bool) {
		for _, kv := range c.snapshot() {
			if !yield(kv.key, kv.val) {
				return
			}
		}
	}
}

// Keys returns an iterator over all keys in the collection.
func (c *Collection[K, V]) Keys() iter.Seq[K] {
	return func(yield func(K) bool) {
		c.mu.RLock()
		keys := make([]K, 0, len(c.items))
		for k := range c.items {
			keys = append(keys, k)
		}
		c.mu.RUnlock()

		for _, k := range keys {
			if !yield(k) {
				return
			}
		}
	}
}

// Values returns an iterator over all values in the collection.
func (c *Collection[K, V]) Values() iter.Seq[V] {
	return func(yield func(V) bool) {
		c.mu.RLock()
		vals := make([]V, 0, len(c.items))
		for _, v := range c.items {
			vals = append(vals, v)
		}
		c.mu.RUnlock()

		for _, v := range vals {
			if !yield(v) {
				return
			}
		}
	}
}

// Find returns the first value satisfying fn(val, key), or zero/false if none match.
func (c *Collection[K, V]) Find(fn func(V, K) bool) (V, bool) {
	for _, kv := range c.snapshot() {
		if fn(kv.val, kv.key) {
			return kv.val, true
		}
	}
	var zero V
	return zero, false
}

// Filter returns a new Collection containing entries for which fn(val, key) returns true.
func (c *Collection[K, V]) Filter(fn func(V, K) bool) *Collection[K, V] {
	out := NewCollection[K, V]()
	for _, kv := range c.snapshot() {
		if fn(kv.val, kv.key) {
			out.items[kv.key] = kv.val
		}
	}
	return out
}

// Some reports whether at least one entry satisfies fn(val, key).
func (c *Collection[K, V]) Some(fn func(V, K) bool) bool {
	for _, kv := range c.snapshot() {
		if fn(kv.val, kv.key) {
			return true
		}
	}
	return false
}

// Every reports whether every entry satisfies fn(val, key).
func (c *Collection[K, V]) Every(fn func(V, K) bool) bool {
	for _, kv := range c.snapshot() {
		if !fn(kv.val, kv.key) {
			return false
		}
	}
	return true
}

// Partition splits entries into two new Collections based on fn(val, key).
func (c *Collection[K, V]) Partition(fn func(V, K) bool) (truthy, falsy *Collection[K, V]) {
	truthy = NewCollection[K, V]()
	falsy = NewCollection[K, V]()
	for _, kv := range c.snapshot() {
		if fn(kv.val, kv.key) {
			truthy.items[kv.key] = kv.val
		} else {
			falsy.items[kv.key] = kv.val
		}
	}
	return truthy, falsy
}

// Sweep removes all entries for which fn(val, key) returns true and returns the removed count.
func (c *Collection[K, V]) Sweep(fn func(V, K) bool) int {
	c.mu.Lock()
	defer c.mu.Unlock()
	removed := 0
	for k, v := range c.items {
		if fn(v, k) {
			delete(c.items, k)
			removed++
		}
	}
	return removed
}

// First returns an arbitrary entry from the collection, or zero/false if empty.
func (c *Collection[K, V]) First() (V, bool) {
	c.mu.RLock()
	defer c.mu.RUnlock()
	for _, v := range c.items {
		return v, true
	}
	var zero V
	return zero, false
}

// Slice returns a snapshot slice of all values.
func (c *Collection[K, V]) Slice() []V {
	c.mu.RLock()
	defer c.mu.RUnlock()
	out := make([]V, 0, len(c.items))
	for _, v := range c.items {
		out = append(out, v)
	}
	return out
}

// KeySlice returns a snapshot slice of all keys.
func (c *Collection[K, V]) KeySlice() []K {
	c.mu.RLock()
	defer c.mu.RUnlock()
	out := make([]K, 0, len(c.items))
	for k := range c.items {
		out = append(out, k)
	}
	return out
}

// MapValues transforms every entry in c using fn into a newly allocated slice.
func MapValues[K comparable, V any, R any](c *Collection[K, V], fn func(V, K) R) []R {
	snap := c.snapshot()
	out := make([]R, 0, len(snap))
	for _, kv := range snap {
		out = append(out, fn(kv.val, kv.key))
	}
	return out
}
