package cache

import (
	"context"
	"encoding/json/jsontext"
	"github.com/discordgox/discordgox/snowflake"
	"github.com/discordgox/discordgox/types"
	"slices"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestCollectionOperationsAndConcurrency(t *testing.T) {
	c := NewCollection[snowflake.ID, string]()
	c.Set(1, "alpha")
	c.Set(2, "beta")
	if v := c.Ensure(2, func(snowflake.ID) string { return "nope" }); v != "beta" {
		t.Fatalf("Ensure existing returned %q", v)
	}
	if v := c.Ensure(3, func(snowflake.ID) string { return "gamma" }); v != "gamma" {
		t.Fatalf("Ensure new returned %q", v)
	}
	if !c.HasAll(1, 2, 3) || !c.HasAny(99, 2) {
		t.Fatal("HasAll/HasAny failed")
	}

	evens, odds := c.Partition(func(_ string, k snowflake.ID) bool { return k%2 == 0 })
	if evens.Len() != 1 || odds.Len() != 2 {
		t.Fatalf("Partition sizes = (%d, %d)", evens.Len(), odds.Len())
	}

	mapped := MapValues(c, func(v string, _ snowflake.ID) int { return len(v) })
	slices.Sort(mapped)
	if !slices.Equal(mapped, []int{4, 5, 5}) {
		t.Fatalf("MapValues = %v", mapped)
	}

	// Range iteration with iter.Seq2 + concurrent mutations under -race.
	var wg sync.WaitGroup
	for i := range 8 {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			for j := range 20 {
				c.Set(snowflake.ID(100+id*20+j), "v")
				for k := range c.Keys() {
					if k == 1 {
						break
					}
				}
			}
		}(i)
	}
	wg.Wait()

	swept := c.Sweep(func(_ string, k snowflake.ID) bool { return k >= 100 })
	if swept == 0 || c.Len() != 3 {
		t.Fatalf("Sweep removed %d, remaining=%d", swept, c.Len())
	}
}

func TestMemoryStoreLRUAndTTL(t *testing.T) {
	ctx := context.Background()
	st := NewStore(Policy[snowflake.ID, string]{
		MaxSize: 3,
		TTL:     40 * time.Millisecond,
		RetainFilter: func(k snowflake.ID, _ string) bool {
			return k != 999
		},
	})

	_ = st.Set(ctx, 999, "ignored")
	if _, ok, _ := st.Get(ctx, 999); ok {
		t.Fatal("RetainFilter should have skipped key 999")
	}

	_ = st.Set(ctx, 1, "one")
	_ = st.Set(ctx, 2, "two")
	_ = st.Set(ctx, 3, "three")
	// Touch key 1 so key 2 becomes LRU.
	if v, ok, _ := st.Get(ctx, 1); !ok || v != "one" {
		t.Fatalf("Get(1) = %q, %v", v, ok)
	}
	// Inserting key 4 must evict LRU key 2.
	_ = st.Set(ctx, 4, "four")
	if _, ok, _ := st.Get(ctx, 2); ok {
		t.Fatal("expected key 2 to be evicted by LRU")
	}
	if n, _ := st.Len(ctx); n != 3 {
		t.Fatalf("Len = %d, want 3", n)
	}

	// Wait past TTL and verify lazy eviction + sweep.
	time.Sleep(55 * time.Millisecond)
	if _, ok, _ := st.Get(ctx, 1); ok {
		t.Fatal("expected key 1 to expire after TTL")
	}
	removed, err := st.Sweep(ctx, nil)
	if err != nil || removed != 2 {
		t.Fatalf("Sweep remaining expired = (%d, %v), want (2, nil)", removed, err)
	}

	noop := NewStore(Policy[snowflake.ID, string]{Disabled: true})
	_ = noop.Set(ctx, 1, "x")
	if _, ok, _ := noop.Get(ctx, 1); ok {
		t.Fatal("NoopStore should never store entries")
	}
}

func TestStateCacheGatewayEventsAndSweeper(t *testing.T) {
	ctx := context.Background()
	sc := NewStateCache(DefaultConfig())

	// 1. READY sets SelfUserID and caches SelfUser.
	if err := sc.ApplyGatewayEvent(ctx, "READY", jsontext.Value(`{
		"v": 10,
		"user": {"id": "777", "username": "gobot", "discriminator": "0"},
		"guilds": [],
		"session_id": "s",
		"resume_gateway_url": "wss://resume"
	}`)); err != nil {
		t.Fatal(err)
	}
	if sc.SelfUserID.Load() != 777 {
		t.Fatalf("SelfUserID = %d, want 777", sc.SelfUserID.Load())
	}

	// 2. GUILD_CREATE populates Guilds, Channels, Roles, Members, Users, VoiceStates.
	if err := sc.ApplyGatewayEvent(ctx, "GUILD_CREATE", jsontext.Value(`{
		"id": "10",
		"name": "Go Guild",
		"owner_id": "1",
		"afk_timeout": 300,
		"verification_level": 0,
		"default_message_notifications": 0,
		"explicit_content_filter": 0,
		"roles": [{"id": "10", "name": "@everyone", "color": 0, "hoist": false, "position": 0, "permissions": "1024", "managed": false, "mentionable": false, "flags": 0}],
		"emojis": [],
		"features": [],
		"mfa_level": 0,
		"system_channel_flags": 0,
		"premium_tier": 0,
		"preferred_locale": "en-US",
		"nsfw_level": 0,
		"premium_progress_bar_enabled": false,
		"channels": [{"id": "20", "type": 0, "name": "general"}],
		"members": [{"user": {"id": "50", "username": "alice", "discriminator": "0"}, "roles": [], "joined_at": "2026-01-01T00:00:00Z", "deaf": false, "mute": false, "flags": 0}],
		"voice_states": [{"user_id": "50", "channel_id": "30", "session_id": "vs1", "deaf": false, "mute": false, "self_deaf": false, "self_mute": false, "self_video": false, "suppress": false}]
	}`)); err != nil {
		t.Fatal(err)
	}

	if g, ok, _ := sc.Guilds.Get(ctx, 10); !ok || g.Name != "Go Guild" {
		t.Fatalf("Guild not cached: %+v, ok=%v", g, ok)
	}
	if ch, ok, _ := sc.Channels.Get(ctx, 20); !ok || ch.GuildID.ValueOr(0) != 10 {
		t.Fatalf("Channel not cached with GuildID: %+v, ok=%v", ch, ok)
	}
	if _, ok, _ := sc.Members.Get(ctx, CompositeKey{ScopeID: 10, EntityID: 50}); !ok {
		t.Fatal("Member not cached")
	}
	if _, ok, _ := sc.VoiceStates.Get(ctx, CompositeKey{ScopeID: 10, EntityID: 50}); !ok {
		t.Fatal("VoiceState not cached")
	}

	// 3. VOICE_STATE_UPDATE with null channel_id removes voice state.
	if err := sc.ApplyGatewayEvent(ctx, "VOICE_STATE_UPDATE", jsontext.Value(`{
		"guild_id": "10",
		"channel_id": null,
		"user_id": "50",
		"session_id": "vs1",
		"deaf": false, "mute": false, "self_deaf": false, "self_mute": false, "self_video": false, "suppress": false
	}`)); err != nil {
		t.Fatal(err)
	}
	if _, ok, _ := sc.VoiceStates.Get(ctx, CompositeKey{ScopeID: 10, EntityID: 50}); ok {
		t.Fatal("expected VoiceState to be removed on null channel_id")
	}

	// 4. MESSAGE_CREATE followed by partial MESSAGE_UPDATE preserves Author.
	if err := sc.ApplyGatewayEvent(ctx, "MESSAGE_CREATE", jsontext.Value(`{
		"id": "100",
		"channel_id": "20",
		"author": {"id": "50", "username": "alice", "discriminator": "0"},
		"content": "initial",
		"timestamp": "2026-01-01T00:00:00Z",
		"tts": false, "mention_everyone": false, "pinned": false, "type": 0
	}`)); err != nil {
		t.Fatal(err)
	}
	if err := sc.ApplyGatewayEvent(ctx, "MESSAGE_UPDATE", jsontext.Value(`{
		"id": "100",
		"channel_id": "20",
		"content": "edited",
		"edited_timestamp": "2026-01-01T00:05:00Z"
	}`)); err != nil {
		t.Fatal(err)
	}
	msg, ok, _ := sc.Messages.Get(ctx, CompositeKey{ScopeID: 20, EntityID: 100})
	if !ok || msg.Content != "edited" || msg.Author == nil || msg.Author.Username != "alice" {
		t.Fatalf("partial MESSAGE_UPDATE lost fields: %+v", msg)
	}

	// 5. Background Sweeper evicts old messages and exits cleanly on ctx cancel.
	var sweeps atomic.Int32
	sw := NewSweeper(sc, SweeperConfig{
		Interval:        10 * time.Millisecond,
		MessageLifetime: time.Hour, // 2026-01-01 is older than 1h
		OnSweep: func(rep SweepReport) {
			sweeps.Add(int32(rep.Messages))
		},
	})
	swCtx, swCancel := context.WithCancel(ctx)
	done := make(chan struct{})
	go func() {
		defer close(done)
		sw.Start(swCtx)
	}()

	deadline := time.Now().Add(500 * time.Millisecond)
	for sweeps.Load() == 0 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	swCancel()
	<-done

	if sweeps.Load() != 1 {
		t.Fatalf("expected 1 old message swept, got %d", sweeps.Load())
	}

	// 6. GUILD_DELETE outage (unavailable: true) retains guild state marked unavailable,
	// whereas permanent GUILD_DELETE deletes guild and guild-scoped entities.
	if err := sc.ApplyGatewayEvent(ctx, "GUILD_DELETE", jsontext.Value(`{"id":"10","unavailable":true}`)); err != nil {
		t.Fatal(err)
	}
	if g, ok, _ := sc.Guilds.Get(ctx, 10); !ok || !g.Unavailable.ValueOr(false) {
		t.Fatalf("expected guild 10 preserved as unavailable during outage, got (%+v, %v)", g, ok)
	}
	if _, ok, _ := sc.Channels.Get(ctx, 20); !ok {
		t.Fatal("expected channel 20 preserved during temporary guild outage")
	}

	if err := sc.ApplyGatewayEvent(ctx, "GUILD_DELETE", jsontext.Value(`{"id":"10"}`)); err != nil {
		t.Fatal(err)
	}
	if _, ok, _ := sc.Guilds.Get(ctx, 10); ok {
		t.Fatal("expected guild 10 deleted on permanent removal")
	}
	if _, ok, _ := sc.Channels.Get(ctx, 20); ok {
		t.Fatal("expected channel 20 swept on permanent guild removal")
	}
}

func BenchmarkMemoryStoreSetGet(b *testing.B) {
	ctx := context.Background()
	st := NewStore(Policy[snowflake.ID, types.UserData]{MaxSize: 50_000})
	u := types.UserData{ID: 1, Username: "bench", Discriminator: "0"}
	b.ReportAllocs()
	b.RunParallel(func(pb *testing.PB) {
		var i snowflake.ID = 1
		for pb.Next() {
			id := i&4095 + 1
			_ = st.Set(ctx, id, u)
			_, _, _ = st.Get(ctx, id)
			i++
		}
	})
}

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
