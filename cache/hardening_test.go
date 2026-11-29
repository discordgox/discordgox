package cache

import (
	"context"
	"testing"

	"github.com/discordgox/discord.go/snowflake"
)

func TestScopeIndexPrunedOnLRUEviction(t *testing.T) {
	ctx := context.Background()
	mem := NewMemoryStore[CompositeKey, int](Policy[CompositeKey, int]{MaxSize: 2})
	idx := newScopeIndexedStore[CompositeKey, int](mem, func(k CompositeKey, _ int) (snowflake.ID, bool) {
		return k.ScopeID, true
	})
	for i := 1; i <= 5; i++ {
		_ = idx.Set(ctx, CompositeKey{ScopeID: 10, EntityID: snowflake.ID(i)}, i)
	}
	idx.mu.RLock()
	n := len(idx.keyScopes)
	idx.mu.RUnlock()
	if n != 2 {
		t.Fatalf("index tracks %d keys after eviction, want 2", n)
	}
}
