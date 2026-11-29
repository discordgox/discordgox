package discord_test

import (
	"context"
	jsonv2 "encoding/json/v2"
	"fmt"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/discordgox/discordgox"
	"github.com/discordgox/discordgox/builders"
	"github.com/discordgox/discordgox/cache"
	"github.com/discordgox/discordgox/collectors"
	"github.com/discordgox/discordgox/rest"
	"github.com/discordgox/discordgox/snowflake"
	"github.com/discordgox/discordgox/types"
)

func TestPresenceIdentifyAndLiveOp3Update(t *testing.T) {
	t.Parallel()
	srv := newMockGatewayREST(t)

	var (
		mu             sync.Mutex
		identifyFrame  string
		presenceFrames []string
	)
	op3Received := make(chan struct{}, 2)

	srv.onGatewayFrame = func(op types.GatewayOpcode, raw []byte, _ chan<- any) {
		mu.Lock()
		defer mu.Unlock()
		switch op {
		case types.GatewayOpIdentify:
			identifyFrame = string(raw)
		case types.GatewayOpPresenceUpdate:
			presenceFrames = append(presenceFrames, string(raw))
			select {
			case op3Received <- struct{}{}:
			default:
			}
		}
	}

	initPresence := builders.NewPresence().
		SetStatus(types.PresenceStatusIdle).
		AddActivities(builders.NewWatchingActivity("Shards")).
		Build()

	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()

	client, err := discord.New("Bot token",
		discord.WithRESTOptions(rest.WithBaseURL(srv.srv.URL+"/api")),
		discord.WithPresence(initPresence),
		discord.WithInitialJitterFunc(func(time.Duration) time.Duration { return 0 }),
	)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	if err := client.Connect(ctx); err != nil {
		t.Fatalf("Connect: %v", err)
	}
	defer func() { _ = client.Close(context.Background()) }()

	mu.Lock()
	ident := identifyFrame
	mu.Unlock()
	if !strings.Contains(ident, `"status":"idle"`) || !strings.Contains(ident, `"name":"Shards"`) {
		t.Fatalf("IDENTIFY did not include InitialPresence: %s", ident)
	}

	if err := client.SetActivity(ctx, types.PresenceStatusDND, builders.NewPlayingActivity("Go 1.27").Build()); err != nil {
		t.Fatalf("SetActivity: %v", err)
	}

	select {
	case <-op3Received:
	case <-ctx.Done():
		t.Fatal("timeout waiting for Op 3 presence frame")
	}

	mu.Lock()
	frames := slices.Clone(presenceFrames)
	mu.Unlock()
	if len(frames) == 0 || !strings.Contains(frames[0], `"status":"dnd"`) || !strings.Contains(frames[0], `"name":"Go 1.27"`) {
		t.Fatalf("unexpected Op 3 payload: %v", frames)
	}
}

func TestMemberChunkingOp8ReassemblyAndCancellation(t *testing.T) {
	t.Parallel()
	srv := newMockGatewayREST(t)

	var (
		mu          sync.Mutex
		op8Payloads []string
		seqCounter  atomic.Int32
	)
	seqCounter.Store(1)

	srv.onGatewayFrame = func(op types.GatewayOpcode, raw []byte, sendCh chan<- any) {
		if op != types.GatewayOpRequestGuildMembers {
			return
		}
		var env struct {
			D types.RequestGuildMembersData `json:"d"`
		}
		if err := jsonv2.Unmarshal(raw, &env); err != nil {
			t.Errorf("unmarshal Op 8: %v", err)
			return
		}
		mu.Lock()
		op8Payloads = append(op8Payloads, string(raw))
		mu.Unlock()

		nonce := env.D.Nonce.ValueOr("")
		if nonce == "cancel_me" {
			return
		}

		if len(env.D.UserIDs) > 0 {
			sendCh <- map[string]any{
				"op": 0,
				"t":  "GUILD_MEMBERS_CHUNK",
				"s":  seqCounter.Add(1),
				"d": map[string]any{
					"guild_id":    env.D.GuildID.String(),
					"chunk_index": 0,
					"chunk_count": 1,
					"members": []any{
						map[string]any{
							"user":      map[string]any{"id": "501", "username": "alice", "discriminator": "0"},
							"roles":     []string{},
							"joined_at": "2026-01-01T00:00:00Z",
						},
					},
					"not_found": []string{"502"},
					"nonce":     nonce,
				},
			}
			return
		}

		// Intentionally send ChunkIndex 1 before ChunkIndex 0 to verify out-of-order reassembly.
		sendCh <- map[string]any{
			"op": 0,
			"t":  "GUILD_MEMBERS_CHUNK",
			"s":  seqCounter.Add(1),
			"d": map[string]any{
				"guild_id":    env.D.GuildID.String(),
				"chunk_index": 1,
				"chunk_count": 2,
				"members": []any{
					map[string]any{
						"user":      map[string]any{"id": "402", "username": "bob", "discriminator": "0"},
						"roles":     []string{},
						"joined_at": "2026-01-01T00:00:00Z",
					},
				},
				"nonce": nonce,
			},
		}
		sendCh <- map[string]any{
			"op": 0,
			"t":  "GUILD_MEMBERS_CHUNK",
			"s":  seqCounter.Add(1),
			"d": map[string]any{
				"guild_id":    env.D.GuildID.String(),
				"chunk_index": 0,
				"chunk_count": 2,
				"members": []any{
					map[string]any{
						"user":      map[string]any{"id": "401", "username": "carol", "discriminator": "0"},
						"roles":     []string{},
						"joined_at": "2026-01-01T00:00:00Z",
					},
				},
				"presences": []any{
					map[string]any{
						"user":          map[string]any{"id": "401"},
						"guild_id":      env.D.GuildID.String(),
						"status":        "online",
						"activities":    []any{},
						"client_status": map[string]any{"desktop": "online"},
					},
				},
				"nonce": nonce,
			},
		}
	}

	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()

	client, err := discord.New("Bot token",
		discord.WithRESTOptions(rest.WithBaseURL(srv.srv.URL+"/api")),
		discord.WithInitialJitterFunc(func(time.Duration) time.Duration { return 0 }),
	)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	if err := client.Connect(ctx); err != nil {
		t.Fatalf("Connect: %v", err)
	}
	defer func() { _ = client.Close(context.Background()) }()

	// 1. Multi-chunk query:"" + presences
	res, err := client.RequestGuildMembers(ctx, 9001, discord.MemberChunkRequest{
		Query:     "",
		Limit:     0,
		Presences: true,
	})
	if err != nil {
		t.Fatalf("RequestGuildMembers (all): %v", err)
	}
	if res.ChunksReceived != 2 || len(res.Members) != 2 || len(res.Presences) != 1 {
		t.Fatalf("unexpected chunk result: %+v", res)
	}
	if _, ok, _ := client.State.Members.Get(ctx, cache.CompositeKey{ScopeID: 9001, EntityID: 401}); !ok {
		t.Fatalf("expected member 401 cached in StateCache.Members")
	}
	if _, ok, _ := client.State.Presences.Get(ctx, cache.CompositeKey{ScopeID: 9001, EntityID: 401}); !ok {
		t.Fatalf("expected presence 401 cached in StateCache.Presences")
	}

	// 2. Targeted UserIDs request (must omit query field!)
	resUsers, err := client.RequestGuildMembers(ctx, 9001, discord.MemberChunkRequest{
		UserIDs: []snowflake.ID{501, 502},
	})
	if err != nil {
		t.Fatalf("RequestGuildMembers (user_ids): %v", err)
	}
	if len(resUsers.Members) != 1 || len(resUsers.NotFound) != 1 || resUsers.NotFound[0] != 502 {
		t.Fatalf("unexpected user_ids result: %+v", resUsers)
	}

	mu.Lock()
	payload0 := op8Payloads[0]
	payload1 := op8Payloads[1]
	mu.Unlock()
	if !strings.Contains(payload0, `"query":""`) {
		t.Fatalf("expected explicit empty query in Op 8 payload0: %s", payload0)
	}
	if strings.Contains(payload1, `"query"`) || !strings.Contains(payload1, `"user_ids":["501","502"]`) {
		t.Fatalf("expected user_ids without query in Op 8 payload1: %s", payload1)
	}

	// 3. Cancellation cleanup
	cancelCtx, cancelReq := context.WithTimeout(ctx, 40*time.Millisecond)
	defer cancelReq()
	if _, err := client.RequestGuildMembers(cancelCtx, 9001, discord.MemberChunkRequest{Nonce: "cancel_me"}); err == nil {
		t.Fatal("expected deadline error for unfulfilled chunk request")
	}
}

func TestOrderedChannelEventsFIFOAndNonDeadlockingAwaitComponent(t *testing.T) {
	t.Parallel()
	srv := newMockGatewayREST(t)

	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()

	client, err := discord.New("Bot token",
		discord.WithRESTOptions(rest.WithBaseURL(srv.srv.URL+"/api")),
		discord.WithOrderedChannelEvents(4),
		discord.WithOrderedChannelQueueSize(64),
		discord.WithInitialJitterFunc(func(time.Duration) time.Duration { return 0 }),
	)
	if err != nil {
		t.Fatalf("New: %v", err)
	}

	const count = 20
	var (
		orderMu sync.Mutex
		seenIDs []snowflake.ID
		allDone = make(chan struct{})
	)

	client.OnMessageCreate(func(e *discord.MessageCreateEvent) {
		if e.Content() == "await_trigger" {
			// Verify *Interaction is NOT blocked on the channel worker queue!
			inter, err := e.AwaitComponent(ctx, collectors.Options[*discord.Interaction]{
				Timeout: 2 * time.Second,
				Filter: func(i *discord.Interaction) bool {
					return i.CustomID() == "unblock_btn"
				},
			})
			if err == nil && inter != nil {
				close(allDone)
			}
			return
		}
		time.Sleep(500 * time.Microsecond)
		orderMu.Lock()
		seenIDs = append(seenIDs, e.ID())
		orderMu.Unlock()
	})

	if err := client.Connect(ctx); err != nil {
		t.Fatalf("Connect: %v", err)
	}
	defer func() { _ = client.Close(context.Background()) }()

	for i := 1; i <= count; i++ {
		srv.broadcastDispatch(i+1, "MESSAGE_CREATE", map[string]any{
			"id":         fmt.Sprintf("%d", 1000+i),
			"channel_id": "777",
			"guild_id":   "100",
			"content":    "fifo",
			"timestamp":  time.Now().UTC().Format(time.RFC3339),
			"author":     map[string]any{"id": "50", "username": "alice", "discriminator": "0"},
		})
	}
	// Enqueue barrier message on the SAME channel that waits for an Interaction!
	srv.broadcastDispatch(count+2, "MESSAGE_CREATE", map[string]any{
		"id":         "9999",
		"channel_id": "777",
		"guild_id":   "100",
		"content":    "await_trigger",
		"timestamp":  time.Now().UTC().Format(time.RFC3339),
		"author":     map[string]any{"id": "50", "username": "alice", "discriminator": "0"},
	})

	// Give the ordered worker just a brief moment to enter AwaitComponent, then broadcast button click.
	time.Sleep(30 * time.Millisecond)
	srv.broadcastDispatch(count+3, "INTERACTION_CREATE", map[string]any{
		"id":             "8888",
		"application_id": "1001",
		"type":           3,
		"channel_id":     "777",
		"guild_id":       "100",
		"token":          "tok",
		"version":        1,
		"message": map[string]any{
			"id":         "9999",
			"channel_id": "777",
			"content":    "await_trigger",
			"timestamp":  time.Now().UTC().Format(time.RFC3339),
		},
		"data": map[string]any{
			"custom_id":      "unblock_btn",
			"component_type": 2,
		},
	})

	select {
	case <-allDone:
	case <-ctx.Done():
		t.Fatal("timeout waiting for AwaitComponent inside ordered channel worker")
	}

	orderMu.Lock()
	defer orderMu.Unlock()
	if len(seenIDs) != count {
		t.Fatalf("expected %d ordered messages, got %d", count, len(seenIDs))
	}
	for i := range count {
		if want := snowflake.ID(1001 + i); seenIDs[i] != want {
			t.Fatalf("out-of-order message at idx %d: got %s, want %s", i, seenIDs[i], want)
		}
	}
}

func TestV10DispatchEventsAndStateCacheSync(t *testing.T) {
	t.Parallel()
	srv := newMockGatewayREST(t)

	op31Seen := make(chan struct{}, 1)
	srv.onGatewayFrame = func(op types.GatewayOpcode, raw []byte, _ chan<- any) {
		if op == types.GatewayOpRequestSoundboardSounds && strings.Contains(string(raw), `"guild_ids":["100"]`) {
			select {
			case op31Seen <- struct{}{}:
			default:
			}
		}
	}

	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()

	client, err := discord.New("Bot token",
		discord.WithRESTOptions(rest.WithBaseURL(srv.srv.URL+"/api")),
		discord.WithSyncEvents(true),
		discord.WithInitialJitterFunc(func(time.Duration) time.Duration { return 0 }),
	)
	if err != nil {
		t.Fatalf("New: %v", err)
	}

	var (
		mu     sync.Mutex
		counts = make(map[string]int)
		inc    = func(k string) {
			mu.Lock()
			counts[k]++
			mu.Unlock()
		}
		doneMarker = make(chan struct{})
	)

	client.OnResumed(func(*discord.ResumedEvent) { inc("RESUMED") })
	client.OnUserUpdate(func(e *discord.UserUpdateEvent) {
		if e.Before != nil && e.Before.Username() == "discordgo_bot" && e.After.Username() == "renamed_bot" {
			inc("USER_UPDATE")
		}
	})
	client.OnRoleCreate(func(*discord.RoleCreateEvent) { inc("GUILD_ROLE_CREATE") })
	client.OnRoleUpdate(func(e *discord.RoleUpdateEvent) {
		if e.Before != nil && e.Before.Name == "Mod" && e.After.Name == "Admin" {
			inc("GUILD_ROLE_UPDATE")
		}
	})
	client.OnRoleDelete(func(e *discord.RoleDeleteEvent) {
		if e.Before != nil && e.Before.Name == "Admin" {
			inc("GUILD_ROLE_DELETE")
		}
	})
	client.OnGuildBanAdd(func(*discord.GuildBanAddEvent) { inc("GUILD_BAN_ADD") })
	client.OnGuildBanRemove(func(*discord.GuildBanRemoveEvent) { inc("GUILD_BAN_REMOVE") })
	client.OnGuildStickersUpdate(func(*discord.GuildStickersUpdateEvent) { inc("GUILD_STICKERS_UPDATE") })
	client.OnThreadListSync(func(*discord.ThreadListSyncEvent) { inc("THREAD_LIST_SYNC") })
	client.OnChannelPinsUpdate(func(*discord.ChannelPinsUpdateEvent) { inc("CHANNEL_PINS_UPDATE") })
	client.OnAutoModRuleCreate(func(*discord.AutoModRuleCreateEvent) { inc("AUTO_MODERATION_RULE_CREATE") })
	client.OnAutoModActionExecution(func(*discord.AutoModActionExecutionEvent) { inc("AUTO_MODERATION_ACTION_EXECUTION") })
	client.OnScheduledEventCreate(func(*discord.ScheduledEventCreateEvent) { inc("GUILD_SCHEDULED_EVENT_CREATE") })
	client.OnScheduledEventUpdate(func(e *discord.ScheduledEventUpdateEvent) {
		if e.Before != nil && e.Before.Name == "Kickoff" && e.After.Name == "Kickoff v2" {
			inc("GUILD_SCHEDULED_EVENT_UPDATE")
		}
	})
	client.OnScheduledEventDelete(func(*discord.ScheduledEventDeleteEvent) { inc("GUILD_SCHEDULED_EVENT_DELETE") })
	client.OnStageInstanceCreate(func(*discord.StageInstanceCreateEvent) { inc("STAGE_INSTANCE_CREATE") })
	client.OnStageInstanceUpdate(func(e *discord.StageInstanceUpdateEvent) {
		if e.Before != nil && e.Before.Topic == "Old Topic" && e.After.Topic == "New Topic" {
			inc("STAGE_INSTANCE_UPDATE")
		}
	})
	client.OnStageInstanceDelete(func(*discord.StageInstanceDeleteEvent) { inc("STAGE_INSTANCE_DELETE") })
	client.OnPresenceUpdate(func(e *discord.PresenceUpdateEvent) {
		inc("PRESENCE_UPDATE:" + string(e.After.Status))
	})
	client.OnSoundboardSoundCreate(func(*discord.SoundboardSoundCreateEvent) { inc("GUILD_SOUNDBOARD_SOUND_CREATE") })
	client.OnSoundboardSounds(func(*discord.SoundboardSoundsEvent) { inc("SOUNDBOARD_SOUNDS") })
	client.OnEntitlementCreate(func(*discord.EntitlementCreateEvent) { inc("ENTITLEMENT_CREATE") })
	client.OnSubscriptionCreate(func(*discord.SubscriptionCreateEvent) { inc("SUBSCRIPTION_CREATE") })
	client.OnPollVoteAdd(func(*discord.PollVoteAddEvent) { inc("MESSAGE_POLL_VOTE_ADD") })
	client.OnInviteCreate(func(*discord.InviteCreateEvent) { inc("INVITE_CREATE") })
	client.OnWebhooksUpdate(func(*discord.WebhooksUpdateEvent) { inc("WEBHOOKS_UPDATE") })
	client.OnTypingStart(func(*discord.TypingStartEvent) { inc("TYPING_START") })
	client.OnVoiceChannelEffectSend(func(*discord.VoiceChannelEffectSendEvent) { inc("VOICE_CHANNEL_EFFECT_SEND") })
	client.OnCommandPermissionsUpdate(func(*discord.CommandPermissionsUpdateEvent) { inc("APPLICATION_COMMAND_PERMISSIONS_UPDATE") })
	client.OnAuditLogEntryCreate(func(*discord.AuditLogEntryCreateEvent) {
		inc("GUILD_AUDIT_LOG_ENTRY_CREATE")
		close(doneMarker)
	})

	if err := client.Connect(ctx); err != nil {
		t.Fatalf("Connect: %v", err)
	}
	defer func() { _ = client.Close(context.Background()) }()

	// Test Op 31 RequestSoundboardSounds.
	if err := client.Gateway.RequestSoundboardSounds(ctx, []snowflake.ID{100}); err != nil {
		t.Fatalf("RequestSoundboardSounds: %v", err)
	}
	select {
	case <-op31Seen:
	case <-ctx.Done():
		t.Fatal("timeout waiting for Op 31 RequestSoundboardSounds")
	}

	events := []struct {
		typ  string
		data any
	}{
		{"GUILD_CREATE", map[string]any{"id": "100", "name": "TestGuild", "owner_id": "1", "roles": []any{}, "emojis": []any{}, "channels": []any{map[string]any{"id": "200", "type": 0, "name": "general"}}}},
		{"RESUMED", map[string]any{"_trace": []string{"node1"}}},
		{"USER_UPDATE", map[string]any{"id": "1001", "username": "renamed_bot", "discriminator": "0", "bot": true}},
		{"GUILD_ROLE_CREATE", map[string]any{"guild_id": "100", "role": map[string]any{"id": "300", "name": "Mod", "permissions": "0"}}},
		{"GUILD_ROLE_UPDATE", map[string]any{"guild_id": "100", "role": map[string]any{"id": "300", "name": "Admin", "permissions": "8"}}},
		{"GUILD_ROLE_DELETE", map[string]any{"guild_id": "100", "role_id": "300"}},
		{"GUILD_BAN_ADD", map[string]any{"guild_id": "100", "user": map[string]any{"id": "801", "username": "bad", "discriminator": "0"}}},
		{"GUILD_BAN_REMOVE", map[string]any{"guild_id": "100", "user": map[string]any{"id": "801", "username": "bad", "discriminator": "0"}}},
		{"GUILD_STICKERS_UPDATE", map[string]any{"guild_id": "100", "stickers": []any{map[string]any{"id": "901", "name": "wave", "tags": "hi", "type": 2, "format_type": 1}}}},
		{"THREAD_LIST_SYNC", map[string]any{"guild_id": "100", "threads": []any{map[string]any{"id": "205", "type": 11, "name": "synced"}}, "members": []any{}}},
		{"CHANNEL_PINS_UPDATE", map[string]any{"guild_id": "100", "channel_id": "200", "last_pin_timestamp": "2026-07-01T00:00:00Z"}},
		{"AUTO_MODERATION_RULE_CREATE", map[string]any{"id": "701", "guild_id": "100", "name": "Rule1", "creator_id": "1", "event_type": 1, "trigger_type": 1, "trigger_metadata": map[string]any{}, "actions": []any{}, "enabled": true}},
		{"AUTO_MODERATION_ACTION_EXECUTION", map[string]any{"guild_id": "100", "rule_id": "701", "rule_trigger_type": 1, "user_id": "802", "content": "bad", "action": map[string]any{"type": 1}}},
		{"GUILD_SCHEDULED_EVENT_CREATE", map[string]any{"id": "601", "guild_id": "100", "name": "Kickoff", "scheduled_start_time": "2026-08-01T12:00:00Z", "privacy_level": 2, "status": 1, "entity_type": 3}},
		{"GUILD_SCHEDULED_EVENT_UPDATE", map[string]any{"id": "601", "guild_id": "100", "name": "Kickoff v2", "scheduled_start_time": "2026-08-01T12:00:00Z", "privacy_level": 2, "status": 2, "entity_type": 3}},
		{"GUILD_SCHEDULED_EVENT_DELETE", map[string]any{"id": "601", "guild_id": "100", "name": "Kickoff v2", "scheduled_start_time": "2026-08-01T12:00:00Z", "privacy_level": 2, "status": 4, "entity_type": 3}},
		{"STAGE_INSTANCE_CREATE", map[string]any{"id": "501", "guild_id": "100", "channel_id": "210", "topic": "Old Topic", "privacy_level": 2, "discoverable_disabled": false}},
		{"STAGE_INSTANCE_UPDATE", map[string]any{"id": "501", "guild_id": "100", "channel_id": "210", "topic": "New Topic", "privacy_level": 2, "discoverable_disabled": false}},
		{"STAGE_INSTANCE_DELETE", map[string]any{"id": "501", "guild_id": "100", "channel_id": "210", "topic": "New Topic", "privacy_level": 2, "discoverable_disabled": false}},
		{"PRESENCE_UPDATE", map[string]any{"user": map[string]any{"id": "803"}, "guild_id": "100", "status": "online", "activities": []any{}, "client_status": map[string]any{}}},
		{"GUILD_SOUNDBOARD_SOUND_CREATE", map[string]any{"name": "horn", "sound_id": "910", "volume": 1.0, "guild_id": "100"}},
		{"SOUNDBOARD_SOUNDS", map[string]any{"guild_id": "100", "soundboard_sounds": []any{map[string]any{"name": "bell", "sound_id": "911", "volume": 0.9, "guild_id": "100"}}}},
		{"ENTITLEMENT_CREATE", map[string]any{"id": "920", "sku_id": "921", "application_id": "1001", "type": 8, "deleted": false}},
		{"SUBSCRIPTION_CREATE", map[string]any{"id": "930", "user_id": "803", "sku_ids": []string{"921"}, "entitlement_ids": []string{"920"}, "current_period_start": "2026-01-01T00:00:00Z", "current_period_end": "2026-02-01T00:00:00Z", "status": 0}},
		{"MESSAGE_POLL_VOTE_ADD", map[string]any{"user_id": "803", "channel_id": "200", "message_id": "940", "guild_id": "100", "answer_id": 1}},
		{"INVITE_CREATE", map[string]any{"channel_id": "200", "code": "abc", "created_at": "2026-01-01T00:00:00Z", "guild_id": "100", "max_age": 3600, "max_uses": 0, "temporary": false, "uses": 0}},
		{"WEBHOOKS_UPDATE", map[string]any{"guild_id": "100", "channel_id": "200"}},
		{"TYPING_START", map[string]any{"channel_id": "200", "guild_id": "100", "user_id": "803", "timestamp": 1700000000}},
		{"VOICE_CHANNEL_EFFECT_SEND", map[string]any{"channel_id": "200", "guild_id": "100", "user_id": "803"}},
		{"APPLICATION_COMMAND_PERMISSIONS_UPDATE", map[string]any{"id": "950", "application_id": "1001", "guild_id": "100", "permissions": []any{}}},
		{"GUILD_AUDIT_LOG_ENTRY_CREATE", map[string]any{"id": "960", "action_type": 22, "guild_id": "100"}},
	}

	for idx, ev := range events {
		srv.broadcastDispatch(idx+2, ev.typ, ev.data)
	}

	select {
	case <-doneMarker:
	case <-ctx.Done():
		t.Fatal("timeout waiting for Faz 8 v10 dispatch events")
	}

	// Verify StateCache mutations synced properly.
	if ch, ok, _ := client.State.Channels.Get(ctx, 200); !ok || !ch.LastPinTimestamp.IsValue() {
		t.Fatalf("expected channel 200 LastPinTimestamp updated, got (%+v, %v)", ch, ok)
	}
	if _, ok, _ := client.State.Channels.Get(ctx, 205); !ok {
		t.Fatalf("expected synced thread 205 in StateCache.Channels")
	}
	if g, ok, _ := client.State.Guilds.Get(ctx, 100); !ok || len(g.Stickers) != 1 || g.Stickers[0].Name != "wave" {
		t.Fatalf("expected guild 100 stickers updated, got (%+v, %v)", g.Stickers, ok)
	}
	if _, ok, _ := client.State.StageInstances.Get(ctx, 210); ok {
		t.Fatalf("expected deleted stage instance 210 to be evicted from cache")
	}
	if _, ok, _ := client.State.ScheduledEvents.Get(ctx, cache.CompositeKey{ScopeID: 100, EntityID: 601}); ok {
		t.Fatalf("expected deleted scheduled event 601 to be evicted from cache")
	}
	if _, ok, _ := client.State.SoundboardSounds.Get(ctx, cache.CompositeKey{ScopeID: 100, EntityID: 911}); !ok {
		t.Fatalf("expected SOUNDBOARD_SOUNDS 911 to be cached")
	}
	if _, ok, _ := client.State.SoundboardSounds.Get(ctx, cache.CompositeKey{ScopeID: 100, EntityID: 910}); ok {
		t.Fatalf("expected previous sound 910 to be replaced on SOUNDBOARD_SOUNDS")
	}
	if p, ok, _ := client.State.Presences.Get(ctx, cache.CompositeKey{ScopeID: 100, EntityID: 803}); !ok || p.Status != types.PresenceStatusOnline {
		t.Fatalf("expected presence 803 online, got (%+v, %v)", p, ok)
	}

	requiredKeys := []string{
		"RESUMED", "USER_UPDATE", "GUILD_ROLE_CREATE", "GUILD_ROLE_UPDATE", "GUILD_ROLE_DELETE",
		"GUILD_BAN_ADD", "GUILD_BAN_REMOVE", "GUILD_STICKERS_UPDATE", "THREAD_LIST_SYNC",
		"CHANNEL_PINS_UPDATE", "AUTO_MODERATION_RULE_CREATE", "AUTO_MODERATION_ACTION_EXECUTION",
		"GUILD_SCHEDULED_EVENT_CREATE", "GUILD_SCHEDULED_EVENT_UPDATE", "GUILD_SCHEDULED_EVENT_DELETE",
		"STAGE_INSTANCE_CREATE", "STAGE_INSTANCE_UPDATE", "STAGE_INSTANCE_DELETE",
		"PRESENCE_UPDATE:online", "GUILD_SOUNDBOARD_SOUND_CREATE", "SOUNDBOARD_SOUNDS",
		"ENTITLEMENT_CREATE", "SUBSCRIPTION_CREATE", "MESSAGE_POLL_VOTE_ADD", "INVITE_CREATE",
		"WEBHOOKS_UPDATE", "TYPING_START", "VOICE_CHANNEL_EFFECT_SEND",
		"APPLICATION_COMMAND_PERMISSIONS_UPDATE", "GUILD_AUDIT_LOG_ENTRY_CREATE",
	}
	mu.Lock()
	defer mu.Unlock()
	for _, k := range requiredKeys {
		if counts[k] != 1 {
			t.Fatalf("expected event %s count=1, got %d", k, counts[k])
		}
	}
}
