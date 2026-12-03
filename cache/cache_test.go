package cache

import (
	"context"
	"encoding/json/jsontext"
	"fmt"
	"slices"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/discordgox/discordgox/metrics"
	"github.com/discordgox/discordgox/option"
	"github.com/discordgox/discordgox/snowflake"
	"github.com/discordgox/discordgox/types"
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
	n := idx.indexedKeyCount()
	if n != 2 {
		t.Fatalf("index tracks %d keys after eviction, want 2", n)
	}
}

type mockHookableStore[K comparable, V any] struct {
	mu      sync.Mutex
	items   map[K]V
	onEvict func(K)
}

func (s *mockHookableStore[K, V]) Get(_ context.Context, k K) (V, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	v, ok := s.items[k]
	return v, ok, nil
}

func (s *mockHookableStore[K, V]) Set(_ context.Context, k K, v V) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.items == nil {
		s.items = make(map[K]V)
	}
	s.items[k] = v
	return nil
}

func (s *mockHookableStore[K, V]) Delete(_ context.Context, k K) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.items, k)
	return nil
}

func (s *mockHookableStore[K, V]) Clear(_ context.Context) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	clear(s.items)
	return nil
}

func (s *mockHookableStore[K, V]) Len(_ context.Context) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.items), nil
}

func (s *mockHookableStore[K, V]) Sweep(_ context.Context, _ func(K, V, time.Time) bool) (int, error) {
	return 0, nil
}

func (s *mockHookableStore[K, V]) Range(_ context.Context, fn func(K, V) bool) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for k, v := range s.items {
		if !fn(k, v) {
			break
		}
	}
	return nil
}

func (s *mockHookableStore[K, V]) SetEvictHook(fn func(K)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.onEvict = fn
}

func (s *mockHookableStore[K, V]) triggerEvict(k K) {
	s.mu.Lock()
	delete(s.items, k)
	hook := s.onEvict
	s.mu.Unlock()
	if hook != nil {
		hook(k)
	}
}

func TestScopeIndexedStoreDeleteByScopeAndConcurrency(t *testing.T) {
	ctx := context.Background()
	mem := NewMemoryStore[CompositeKey, int](Policy[CompositeKey, int]{})
	idx := newScopeIndexedStore[CompositeKey, int](mem, func(k CompositeKey, _ int) (snowflake.ID, bool) {
		return k.ScopeID, true
	})

	for i := 1; i <= 50; i++ {
		_ = idx.Set(ctx, CompositeKey{ScopeID: 10, EntityID: snowflake.ID(i)}, i)
		_ = idx.Set(ctx, CompositeKey{ScopeID: 20, EntityID: snowflake.ID(i)}, i*10)
	}

	removed, err := idx.DeleteByScope(ctx, 10)
	if err != nil || removed != 50 {
		t.Fatalf("DeleteByScope(10) = (%d, %v), want (50, nil)", removed, err)
	}
	if got, err := idx.GetByScope(ctx, 10); err != nil || len(got) != 0 {
		t.Fatalf("GetByScope(10) after delete = (%v, %v), want empty", got, err)
	}
	if got, err := idx.GetByScope(ctx, 20); err != nil || len(got) != 50 {
		t.Fatalf("GetByScope(20) = (%d, %v), want 50", len(got), err)
	}
	if innerLen, _ := mem.Len(ctx); innerLen != 50 || idx.indexedKeyCount() != 50 {
		t.Fatalf("lengths = (inner=%d, idx=%d), want (50, 50)", innerLen, idx.indexedKeyCount())
	}

	// Concurrent Set/Delete/GetByScope across shared scopes with disjoint worker keys.
	var wg sync.WaitGroup
	for g := range 8 {
		wg.Add(1)
		go func(worker int) {
			defer wg.Done()
			base := snowflake.ID(1000 + worker*100)
			for i := range 50 {
				scope := snowflake.ID(1 + (i % 4))
				key := CompositeKey{ScopeID: scope, EntityID: base + snowflake.ID(i)}
				_ = idx.Set(ctx, key, i)
				if i%3 == 0 {
					_ = idx.Delete(ctx, key)
				}
				if i%7 == 0 {
					_, _ = idx.GetByScope(ctx, scope)
				}
			}
		}(g)
	}
	wg.Wait()

	innerLen, _ := mem.Len(ctx)
	if innerLen != idx.indexedKeyCount() {
		t.Fatalf("post-concurrency mismatch: inner=%d, idx=%d", innerLen, idx.indexedKeyCount())
	}

	// Stress overlapping keys including concurrent DeleteByScope under -race.
	for g := range 8 {
		wg.Add(1)
		go func(worker int) {
			defer wg.Done()
			scope := snowflake.ID(200 + (worker % 2))
			for i := range 40 {
				key := CompositeKey{ScopeID: scope, EntityID: snowflake.ID(i % 10)}
				switch i % 4 {
				case 0:
					_ = idx.Set(ctx, key, worker*100+i)
				case 1:
					_ = idx.Delete(ctx, key)
				case 2:
					_, _ = idx.GetByScope(ctx, scope)
				case 3:
					_, _ = idx.DeleteByScope(ctx, scope)
				}
			}
		}(g)
	}
	wg.Wait()

	for _, sc := range []snowflake.ID{200, 201} {
		if _, err := idx.DeleteByScope(ctx, sc); err != nil {
			t.Fatalf("final DeleteByScope(%d): %v", sc, err)
		}
	}
}

func TestScopeIndexedStoreExternalEvictionHook(t *testing.T) {
	ctx := context.Background()
	ext := &mockHookableStore[CompositeKey, int]{}
	idx := newScopeIndexedStore[CompositeKey, int](ext, func(k CompositeKey, _ int) (snowflake.ID, bool) {
		return k.ScopeID, true
	})

	k := CompositeKey{ScopeID: 77, EntityID: 88}
	if err := idx.Set(ctx, k, 42); err != nil {
		t.Fatalf("Set: %v", err)
	}
	if idx.indexedKeyCount() != 1 {
		t.Fatalf("indexedKeyCount = %d, want 1", idx.indexedKeyCount())
	}

	ext.triggerEvict(k)
	if idx.indexedKeyCount() != 0 {
		t.Fatalf("indexedKeyCount after external eviction = %d, want 0", idx.indexedKeyCount())
	}
	if got, err := idx.GetByScope(ctx, 77); err != nil || len(got) != 0 {
		t.Fatalf("GetByScope after external eviction = (%v, %v), want empty", got, err)
	}
}

func TestStateCacheGuildDeleteDeletesAllScopedEntities(t *testing.T) {
	ctx := context.Background()
	sc := NewStateCache(DefaultConfig())

	populateGuild := func(gid, chID, uid, msgID, roleID, emojiID, schedID, soundID snowflake.ID) {
		_ = sc.Guilds.Set(ctx, gid, types.GuildData{ID: gid, Name: fmt.Sprintf("guild-%d", gid)})
		_ = sc.Channels.Set(ctx, chID, types.ChannelData{ID: chID, GuildID: option.Some(gid)})
		_ = sc.Roles.Set(ctx, CompositeKey{ScopeID: gid, EntityID: roleID}, types.RoleData{ID: roleID, Name: "role"})
		_ = sc.Emojis.Set(ctx, CompositeKey{ScopeID: gid, EntityID: emojiID}, types.EmojiData{ID: option.Value(emojiID), Name: option.Value("em")})
		_ = sc.Members.Set(ctx, CompositeKey{ScopeID: gid, EntityID: uid}, types.MemberData{GuildID: gid, User: &types.UserData{ID: uid, Username: "u"}})
		_ = sc.VoiceStates.Set(ctx, CompositeKey{ScopeID: gid, EntityID: uid}, types.VoiceStateData{GuildID: option.Some(gid), ChannelID: option.Value(chID), UserID: uid})
		_ = sc.Presences.Set(ctx, CompositeKey{ScopeID: gid, EntityID: uid}, types.PresenceUpdateData{GuildID: gid, User: types.PresenceUserStub{ID: uid}})
		_ = sc.StageInstances.Set(ctx, chID, types.StageInstanceData{ID: chID + 1, GuildID: gid, ChannelID: chID, Topic: "stage"})
		_ = sc.ScheduledEvents.Set(ctx, CompositeKey{ScopeID: gid, EntityID: schedID}, types.GuildScheduledEventData{ID: schedID, GuildID: gid, Name: "ev"})
		_ = sc.SoundboardSounds.Set(ctx, CompositeKey{ScopeID: gid, EntityID: soundID}, types.SoundboardSoundData{SoundID: soundID, GuildID: option.Some(gid), Name: "snd"})
		_ = sc.Messages.Set(ctx, CompositeKey{ScopeID: chID, EntityID: msgID}, types.MessageData{ID: msgID, ChannelID: chID, GuildID: option.Some(gid), Content: "hi"})
	}

	populateGuild(1, 101, 1001, 10001, 11, 21, 31, 41)
	populateGuild(2, 202, 2002, 20002, 12, 22, 32, 42)

	if err := sc.ApplyGatewayEvent(ctx, "GUILD_DELETE", jsontext.Value(`{"id":"1"}`)); err != nil {
		t.Fatalf("ApplyGatewayEvent GUILD_DELETE: %v", err)
	}

	// Guild 1 entities must all be removed.
	if _, ok, _ := sc.Guilds.Get(ctx, 1); ok {
		t.Fatal("guild 1 still cached")
	}
	if _, ok, _ := sc.Channels.Get(ctx, 101); ok {
		t.Fatal("guild 1 channel still cached")
	}
	if _, ok, _ := sc.Roles.Get(ctx, CompositeKey{ScopeID: 1, EntityID: 11}); ok {
		t.Fatal("guild 1 role still cached")
	}
	if _, ok, _ := sc.Emojis.Get(ctx, CompositeKey{ScopeID: 1, EntityID: 21}); ok {
		t.Fatal("guild 1 emoji still cached")
	}
	if _, ok, _ := sc.Members.Get(ctx, CompositeKey{ScopeID: 1, EntityID: 1001}); ok {
		t.Fatal("guild 1 member still cached")
	}
	if _, ok, _ := sc.VoiceStates.Get(ctx, CompositeKey{ScopeID: 1, EntityID: 1001}); ok {
		t.Fatal("guild 1 voice state still cached")
	}
	if _, ok, _ := sc.Presences.Get(ctx, CompositeKey{ScopeID: 1, EntityID: 1001}); ok {
		t.Fatal("guild 1 presence still cached")
	}
	if _, ok, _ := sc.StageInstances.Get(ctx, 101); ok {
		t.Fatal("guild 1 stage instance still cached")
	}
	if _, ok, _ := sc.ScheduledEvents.Get(ctx, CompositeKey{ScopeID: 1, EntityID: 31}); ok {
		t.Fatal("guild 1 scheduled event still cached")
	}
	if _, ok, _ := sc.SoundboardSounds.Get(ctx, CompositeKey{ScopeID: 1, EntityID: 41}); ok {
		t.Fatal("guild 1 soundboard sound still cached")
	}
	if _, ok, _ := sc.Messages.Get(ctx, CompositeKey{ScopeID: 101, EntityID: 10001}); ok {
		t.Fatal("guild 1 message still cached")
	}

	// Guild 2 entities must remain untouched.
	if _, ok, _ := sc.Guilds.Get(ctx, 2); !ok {
		t.Fatal("guild 2 missing")
	}
	if _, ok, _ := sc.Channels.Get(ctx, 202); !ok {
		t.Fatal("guild 2 channel missing")
	}
	if _, ok, _ := sc.Members.Get(ctx, CompositeKey{ScopeID: 2, EntityID: 2002}); !ok {
		t.Fatal("guild 2 member missing")
	}
	if _, ok, _ := sc.VoiceStates.Get(ctx, CompositeKey{ScopeID: 2, EntityID: 2002}); !ok {
		t.Fatal("guild 2 voice state missing")
	}
	if _, ok, _ := sc.Presences.Get(ctx, CompositeKey{ScopeID: 2, EntityID: 2002}); !ok {
		t.Fatal("guild 2 presence missing")
	}
	if _, ok, _ := sc.StageInstances.Get(ctx, 202); !ok {
		t.Fatal("guild 2 stage instance missing")
	}
	if _, ok, _ := sc.Messages.Get(ctx, CompositeKey{ScopeID: 202, EntityID: 20002}); !ok {
		t.Fatal("guild 2 message missing")
	}
}

func BenchmarkScopeIndexedStoreParallelSet(b *testing.B) {
	ctx := context.Background()
	cfg := DefaultConfig()
	cfg.Members.Policy.MaxSize = 0
	sc := NewStateCache(cfg)

	var seq atomic.Uint64
	b.ReportAllocs()
	b.RunParallel(func(pb *testing.PB) {
		for pb.Next() {
			n := seq.Add(1)
			gid := snowflake.ID(1000 + (n & 63))
			uid := snowflake.ID(100_000 + (n & 8191))
			_ = sc.Members.Set(ctx, CompositeKey{ScopeID: gid, EntityID: uid}, types.MemberData{
				GuildID: gid,
				User:    &types.UserData{ID: uid, Username: "bench"},
			})
		}
	})
}

func BenchmarkStateCacheGuildDelete(b *testing.B) {
	for _, bgEntries := range []int{10_000, 100_000} {
		b.Run(fmt.Sprintf("bg=%d", bgEntries), func(b *testing.B) {
			ctx := context.Background()
			cfg := DefaultConfig()
			cfg.Members.Policy.MaxSize = 0
			cfg.Messages.Policy.MaxSize = 0
			cfg.Messages.Policy.TTL = 0
			cfg.Presences.Policy.MaxSize = 0
			sc := NewStateCache(cfg)

			for i := range bgEntries {
				gid := snowflake.ID(100 + (i % 100))
				uid := snowflake.ID(1_000_000 + i)
				_ = sc.Members.Set(ctx, CompositeKey{ScopeID: gid, EntityID: uid}, types.MemberData{
					GuildID: gid,
					User:    &types.UserData{ID: uid, Username: "bg"},
				})
			}

			const targetGuildID snowflake.ID = 999
			seedTarget := func() {
				_ = sc.Guilds.Set(ctx, targetGuildID, types.GuildData{ID: targetGuildID, Name: "target"})
				for m := range 1000 {
					uid := snowflake.ID(5_000_000 + m)
					_ = sc.Members.Set(ctx, CompositeKey{ScopeID: targetGuildID, EntityID: uid}, types.MemberData{
						GuildID: targetGuildID,
						User:    &types.UserData{ID: uid, Username: "target"},
					})
				}
				for ch := range 10 {
					cid := snowflake.ID(6_000_000 + ch)
					_ = sc.Channels.Set(ctx, cid, types.ChannelData{ID: cid, GuildID: option.Some(targetGuildID)})
					for msg := range 10 {
						mid := snowflake.ID(7_000_000 + ch*10 + msg)
						_ = sc.Messages.Set(ctx, CompositeKey{ScopeID: cid, EntityID: mid}, types.MessageData{
							ID:        mid,
							ChannelID: cid,
							GuildID:   option.Some(targetGuildID),
							Content:   "hi",
						})
					}
				}
			}

			payload := jsontext.Value(`{"id":"999"}`)
			seedTarget()
			b.ResetTimer()
			b.ReportAllocs()
			for i := 0; i < b.N; i++ {
				if err := sc.ApplyGatewayEvent(ctx, "GUILD_DELETE", payload); err != nil {
					b.Fatal(err)
				}
				b.StopTimer()
				seedTarget()
				b.StartTimer()
			}
		})
	}
}

func TestMessageUpdateUncachedPartialDoesNotPolluteCache(t *testing.T) {
	ctx := context.Background()
	sc := NewStateCache(DefaultConfig())

	// Partial embed-unfurl update for an uncached message (no author/timestamp).
	if err := sc.ApplyGatewayEvent(ctx, "MESSAGE_UPDATE", jsontext.Value(`{
		"id": "900",
		"channel_id": "20",
		"embeds": [{"title": "unfurl"}]
	}`)); err != nil {
		t.Fatal(err)
	}
	if n, err := sc.Messages.Len(ctx); err != nil || n != 0 {
		t.Fatalf("Messages.Len after partial miss = (%d, %v), want (0, nil)", n, err)
	}

	// Partial update with author but missing timestamp still does not create a hollow entry.
	if err := sc.ApplyGatewayEvent(ctx, "MESSAGE_UPDATE", jsontext.Value(`{
		"id": "901",
		"channel_id": "20",
		"author": {"id": "50", "username": "alice", "discriminator": "0"},
		"content": "partial"
	}`)); err != nil {
		t.Fatal(err)
	}
	if n, err := sc.Messages.Len(ctx); err != nil || n != 0 {
		t.Fatalf("Messages.Len after missing-timestamp miss = (%d, %v), want (0, nil)", n, err)
	}

	// Complete update with both author and timestamp is stored cleanly.
	if err := sc.ApplyGatewayEvent(ctx, "MESSAGE_UPDATE", jsontext.Value(`{
		"id": "902",
		"channel_id": "20",
		"guild_id": "10",
		"author": {"id": "50", "username": "alice", "discriminator": "0"},
		"content": "complete",
		"timestamp": "2026-01-01T12:00:00Z",
		"type": 19
	}`)); err != nil {
		t.Fatal(err)
	}
	msg, ok, err := sc.Messages.Get(ctx, CompositeKey{ScopeID: 20, EntityID: 902})
	if err != nil || !ok {
		t.Fatalf("Messages.Get(902) = (%+v, %v, %v), want cached", msg, ok, err)
	}
	wantTS := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	if !msg.Timestamp.Equal(wantTS) || msg.Type != types.MessageType(19) || msg.Content != "complete" {
		t.Fatalf("stored complete update = %+v, want ts=%v type=19", msg, wantTS)
	}
}

func TestMessageUpdatePreservesAndAppliesTimestamp(t *testing.T) {
	ctx := context.Background()
	sc := NewStateCache(DefaultConfig())

	origTS := time.Date(2026, 1, 1, 8, 30, 0, 0, time.UTC)
	if err := sc.ApplyGatewayEvent(ctx, "MESSAGE_CREATE", jsontext.Value(`{
		"id": "1000",
		"channel_id": "20",
		"author": {"id": "50", "username": "alice", "discriminator": "0"},
		"content": "v1",
		"timestamp": "2026-01-01T08:30:00Z",
		"type": 0
	}`)); err != nil {
		t.Fatal(err)
	}

	// Partial update omitting timestamp preserves existing Timestamp.
	if err := sc.ApplyGatewayEvent(ctx, "MESSAGE_UPDATE", jsontext.Value(`{
		"id": "1000",
		"channel_id": "20",
		"content": "v2",
		"edited_timestamp": "2026-01-01T08:35:00Z"
	}`)); err != nil {
		t.Fatal(err)
	}
	msg, ok, _ := sc.Messages.Get(ctx, CompositeKey{ScopeID: 20, EntityID: 1000})
	if !ok || !msg.Timestamp.Equal(origTS) || msg.Content != "v2" {
		t.Fatalf("after partial update = %+v, want preserved Timestamp=%v", msg, origTS)
	}

	// Update providing a new timestamp updates it.
	newTS := time.Date(2026, 1, 1, 9, 0, 0, 0, time.UTC)
	if err := sc.ApplyGatewayEvent(ctx, "MESSAGE_UPDATE", jsontext.Value(`{
		"id": "1000",
		"channel_id": "20",
		"timestamp": "2026-01-01T09:00:00Z",
		"type": 7
	}`)); err != nil {
		t.Fatal(err)
	}
	msg, ok, _ = sc.Messages.Get(ctx, CompositeKey{ScopeID: 20, EntityID: 1000})
	if !ok || !msg.Timestamp.Equal(newTS) || msg.Type != types.MessageType(7) {
		t.Fatalf("after timestamp update = %+v, want Timestamp=%v Type=7", msg, newTS)
	}
}

func TestGuildCreateReconcilesDeletedRolesAndEmojis(t *testing.T) {
	ctx := context.Background()
	sc := NewStateCache(DefaultConfig())

	firstCreate := jsontext.Value(`{
		"id": "10",
		"name": "Go Guild",
		"owner_id": "1",
		"roles": [
			{"id": "1", "name": "@everyone"},
			{"id": "2", "name": "TempRole"}
		],
		"emojis": [
			{"id": "10", "name": "keep"},
			{"id": "20", "name": "deleted"}
		]
	}`)
	if err := sc.ApplyGatewayEvent(ctx, "GUILD_CREATE", firstCreate); err != nil {
		t.Fatal(err)
	}

	g, ok, _ := sc.Guilds.Get(ctx, 10)
	if !ok || g.Roles != nil || g.Emojis != nil {
		t.Fatalf("expected GuildData to omit Roles/Emojis slices (single source of truth in scoped stores), got ok=%v roles=%v emojis=%v", ok, g.Roles, g.Emojis)
	}
	if _, ok, _ := sc.Roles.Get(ctx, CompositeKey{ScopeID: 10, EntityID: 2}); !ok {
		t.Fatal("expected role 2 cached after first GUILD_CREATE")
	}
	if _, ok, _ := sc.Emojis.Get(ctx, CompositeKey{ScopeID: 10, EntityID: 20}); !ok {
		t.Fatal("expected emoji 20 cached after first GUILD_CREATE")
	}

	// Simulate reconnect after role 2 and emoji 20 were deleted offline.
	secondCreate := jsontext.Value(`{
		"id": "10",
		"name": "Go Guild",
		"owner_id": "1",
		"roles": [
			{"id": "1", "name": "@everyone"}
		],
		"emojis": [
			{"id": "10", "name": "keep"}
		]
	}`)
	if err := sc.ApplyGatewayEvent(ctx, "GUILD_CREATE", secondCreate); err != nil {
		t.Fatal(err)
	}

	if _, ok, _ := sc.Roles.Get(ctx, CompositeKey{ScopeID: 10, EntityID: 1}); !ok {
		t.Fatal("expected role 1 to remain cached")
	}
	if _, ok, _ := sc.Roles.Get(ctx, CompositeKey{ScopeID: 10, EntityID: 2}); ok {
		t.Fatal("expected offline-deleted role 2 to be removed on second GUILD_CREATE")
	}
	if _, ok, _ := sc.Emojis.Get(ctx, CompositeKey{ScopeID: 10, EntityID: 10}); !ok {
		t.Fatal("expected emoji 10 to remain cached")
	}
	if _, ok, _ := sc.Emojis.Get(ctx, CompositeKey{ScopeID: 10, EntityID: 20}); ok {
		t.Fatal("expected offline-deleted emoji 20 to be removed on second GUILD_CREATE")
	}
}

func TestGuildDeleteWithNoopChannelsSweepsMessages(t *testing.T) {
	ctx := context.Background()
	cfg := DefaultConfig()
	cfg.Channels.Policy.Disabled = true
	sc := NewStateCache(cfg)

	if err := sc.ApplyGatewayEvent(ctx, "MESSAGE_CREATE", jsontext.Value(`{
		"id": "101", "channel_id": "201", "guild_id": "10",
		"author": {"id": "1", "username": "u"}, "content": "hi", "timestamp": "2026-01-01T00:00:00Z"
	}`)); err != nil {
		t.Fatal(err)
	}
	if err := sc.ApplyGatewayEvent(ctx, "MESSAGE_CREATE", jsontext.Value(`{
		"id": "102", "channel_id": "202", "guild_id": "20",
		"author": {"id": "1", "username": "u"}, "content": "keep", "timestamp": "2026-01-01T00:00:00Z"
	}`)); err != nil {
		t.Fatal(err)
	}

	if err := sc.ApplyGatewayEvent(ctx, "GUILD_DELETE", jsontext.Value(`{"id": "10"}`)); err != nil {
		t.Fatal(err)
	}
	if _, ok, _ := sc.Messages.Get(ctx, CompositeKey{ScopeID: 201, EntityID: 101}); ok {
		t.Fatal("expected guild 10 message to be swept even when Channels uses NoopStore")
	}
	if _, ok, _ := sc.Messages.Get(ctx, CompositeKey{ScopeID: 202, EntityID: 102}); !ok {
		t.Fatal("expected guild 20 message to remain cached")
	}
}

func TestGuildCreateReconcilesAllGuildCollectionsAndPreservesPartial(t *testing.T) {
	ctx := context.Background()
	sc := NewStateCache(DefaultConfig())

	firstCreate := jsontext.Value(`{
		"id": "10",
		"name": "Go Guild",
		"owner_id": "1",
		"channels": [
			{"id": "100", "type": 0, "name": "general"},
			{"id": "101", "type": 0, "name": "deleted-ch"}
		],
		"threads": [
			{"id": "200", "type": 11, "name": "keep-thread"},
			{"id": "201", "type": 11, "name": "deleted-thread"}
		],
		"members": [
			{"user": {"id": "300", "username": "offline-mem"}, "roles": []}
		],
		"presences": [
			{"user": {"id": "300"}, "status": "online"}
		],
		"voice_states": [
			{"user_id": "400", "channel_id": "100", "session_id": "vs1"},
			{"user_id": "401", "channel_id": "101", "session_id": "vs2"}
		],
		"stage_instances": [
			{"id": "500", "channel_id": "100", "topic": "keep"},
			{"id": "501", "channel_id": "101", "topic": "stale"}
		],
		"guild_scheduled_events": [
			{"id": "600", "name": "keep-ev"},
			{"id": "601", "name": "stale-ev"}
		],
		"soundboard_sounds": [
			{"sound_id": "700", "name": "keep-sb"},
			{"sound_id": "701", "name": "stale-sb"}
		]
	}`)
	if err := sc.ApplyGatewayEvent(ctx, "GUILD_CREATE", firstCreate); err != nil {
		t.Fatal(err)
	}

	secondCreate := jsontext.Value(`{
		"id": "10",
		"name": "Go Guild",
		"owner_id": "1",
		"channels": [{"id": "100", "type": 0, "name": "general"}],
		"threads": [{"id": "200", "type": 11, "name": "keep-thread"}],
		"voice_states": [{"user_id": "400", "channel_id": "100", "session_id": "vs1"}],
		"stage_instances": [{"id": "500", "channel_id": "100", "topic": "keep"}],
		"guild_scheduled_events": [{"id": "600", "name": "keep-ev"}],
		"soundboard_sounds": [{"sound_id": "700", "name": "keep-sb"}]
	}`)
	if err := sc.ApplyGatewayEvent(ctx, "GUILD_CREATE", secondCreate); err != nil {
		t.Fatal(err)
	}

	for _, id := range []snowflake.ID{100, 200} {
		if _, ok, _ := sc.Channels.Get(ctx, id); !ok {
			t.Fatalf("expected channel/thread %d to remain cached", id)
		}
	}
	for _, id := range []snowflake.ID{101, 201} {
		if _, ok, _ := sc.Channels.Get(ctx, id); ok {
			t.Fatalf("expected stale channel/thread %d to be reconciled out", id)
		}
	}
	if _, ok, _ := sc.VoiceStates.Get(ctx, CompositeKey{ScopeID: 10, EntityID: 400}); !ok {
		t.Fatal("expected voice state 400 to remain")
	}
	if _, ok, _ := sc.VoiceStates.Get(ctx, CompositeKey{ScopeID: 10, EntityID: 401}); ok {
		t.Fatal("expected stale voice state 401 to be removed")
	}
	if _, ok, _ := sc.StageInstances.Get(ctx, 100); !ok {
		t.Fatal("expected stage instance 100 to remain")
	}
	if _, ok, _ := sc.StageInstances.Get(ctx, 101); ok {
		t.Fatal("expected stale stage instance 101 to be removed")
	}
	if _, ok, _ := sc.ScheduledEvents.Get(ctx, CompositeKey{ScopeID: 10, EntityID: 600}); !ok {
		t.Fatal("expected scheduled event 600 to remain")
	}
	if _, ok, _ := sc.ScheduledEvents.Get(ctx, CompositeKey{ScopeID: 10, EntityID: 601}); ok {
		t.Fatal("expected stale scheduled event 601 to be removed")
	}
	if _, ok, _ := sc.SoundboardSounds.Get(ctx, CompositeKey{ScopeID: 10, EntityID: 700}); !ok {
		t.Fatal("expected soundboard sound 700 to remain")
	}
	if _, ok, _ := sc.SoundboardSounds.Get(ctx, CompositeKey{ScopeID: 10, EntityID: 701}); ok {
		t.Fatal("expected stale soundboard sound 701 to be removed")
	}
	// Partial collections (Members and Presences) must still be preserved.
	if _, ok, _ := sc.Members.Get(ctx, CompositeKey{ScopeID: 10, EntityID: 300}); !ok {
		t.Fatal("expected partial member 300 to be preserved across GUILD_CREATE")
	}
	if _, ok, _ := sc.Presences.Get(ctx, CompositeKey{ScopeID: 10, EntityID: 300}); !ok {
		t.Fatal("expected partial presence 300 to be preserved across GUILD_CREATE")
	}
}

func TestScopeIndexedStoreSingleMissMetricOnExpiredKey(t *testing.T) {
	ctx := t.Context()
	var misses atomic.Int32
	rec := &metrics.Funcs{
		CacheAccess: func(entity string, hit bool) {
			if entity == "roles" && !hit {
				misses.Add(1)
			}
		},
	}

	inner := NewMemoryStore(Policy[CompositeKey, types.RoleData]{
		EntityName: "roles",
		TTL:        15 * time.Millisecond,
		Metrics:    rec,
	})
	idx := newScopeIndexedStore(inner, compositeScope[types.RoleData])
	inner.SetEvictHook(func(k CompositeKey) { idx.removeKey(k) })

	k := CompositeKey{ScopeID: 10, EntityID: 1}
	if err := idx.Set(ctx, k, types.RoleData{ID: 1, Name: "role"}); err != nil {
		t.Fatal(err)
	}
	time.Sleep(30 * time.Millisecond)

	vals, err := idx.GetByScope(ctx, 10)
	if err != nil {
		t.Fatalf("GetByScope error: %v", err)
	}
	if len(vals) != 0 {
		t.Fatalf("expected 0 live roles after TTL expiration, got %d", len(vals))
	}
	if got := misses.Load(); got != 1 {
		t.Fatalf("miss metric count = %d, want 1 (must not double-count on stale prune)", got)
	}

	// Second GetByScope sees empty scope index and incurs 0 misses.
	if vals2, err := idx.GetByScope(ctx, 10); err != nil || len(vals2) != 0 {
		t.Fatalf("second GetByScope = (%v, %v), want empty", vals2, err)
	}
	if got := misses.Load(); got != 1 {
		t.Fatalf("miss metric count after second GetByScope = %d, want 1", got)
	}
}

func TestScopeIndexedStoreConcurrentSetDeleteGetByScopeRace(t *testing.T) {
	ctx := t.Context()
	inner := NewMemoryStore(Policy[CompositeKey, types.RoleData]{
		EntityName: "roles",
		MaxSize:    16,
	})
	idx := newScopeIndexedStore(inner, compositeScope[types.RoleData])
	inner.SetEvictHook(func(k CompositeKey) { idx.removeKey(k) })

	var wg sync.WaitGroup
	for g := range 8 {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			for i := range 80 {
				key := CompositeKey{ScopeID: snowflake.ID(10 + (i % 3)), EntityID: snowflake.ID(100 + (id+i)%6)}
				switch i % 3 {
				case 0:
					_ = idx.Set(ctx, key, types.RoleData{ID: key.EntityID, Name: "r"})
				case 1:
					_ = idx.Delete(ctx, key)
				default:
					_, _ = idx.GetByScope(ctx, key.ScopeID)
				}
			}
		}(g)
	}
	wg.Wait()

	// Every key remaining in any scope snapshot must currently exist in inner or clean cleanly.
	for _, scopeID := range []snowflake.ID{10, 11, 12} {
		vals, err := idx.GetByScope(ctx, scopeID)
		if err != nil {
			t.Fatalf("GetByScope(%d): %v", scopeID, err)
		}
		if _, err := idx.DeleteByScope(ctx, scopeID); err != nil {
			t.Fatalf("DeleteByScope(%d): %v", scopeID, err)
		}
		after, err := idx.GetByScope(ctx, scopeID)
		if err != nil || len(after) != 0 {
			t.Fatalf("expected empty scope %d after DeleteByScope (had %d vals), got len=%d err=%v", scopeID, len(vals), len(after), err)
		}
	}
}
