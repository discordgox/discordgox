package discord_test

import (
	"context"
	jsonv2 "encoding/json/v2"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/discordgox/discordgox"
	"github.com/discordgox/discordgox/bitfield"
	"github.com/discordgox/discordgox/builders"
	"github.com/discordgox/discordgox/cache"
	"github.com/discordgox/discordgox/option"
	"github.com/discordgox/discordgox/rest"
	"github.com/discordgox/discordgox/snowflake"
	"github.com/discordgox/discordgox/types"
)

var (
	benchGuildMembers   discord.GuildMemberManager
	benchGuildRoles     discord.GuildRoleManager
	benchGuildChannels  discord.GuildChannelManager
	benchGuildThreads   discord.GuildThreadManager
	benchGuildBans      discord.GuildBanManager
	benchGuildEmojis    discord.GuildEmojiManager
	benchGuildStickers  discord.GuildStickerManager
	benchGuildWebhooks  discord.GuildWebhookManager
	benchGuildInvites   discord.GuildInviteManager
	benchGuildAutoMod   discord.GuildAutoModManager
	benchGuildEvents    discord.GuildScheduledEventManager
	benchGuildSound     discord.GuildSoundboardManager
	benchGuildAudit     discord.GuildAuditLogManager
	benchMemberRoles    discord.MemberRoleManager
	benchChanMessages   discord.ChannelMessageManager
	benchChanThreads    discord.ChannelThreadManager
	benchChanOverwrites discord.ChannelOverwriteManager
	benchChanPins       discord.ChannelPinManager
	benchChanWebhooks   discord.ChannelWebhookManager
	benchChanInvites    discord.ChannelInviteManager
	benchMsgReactions   discord.MessageReactionManager
)

func TestValueSubManagersZeroAlloc(t *testing.T) {
	c, err := discord.New("Bot test")
	if err != nil {
		t.Fatalf("discord.New error: %v", err)
	}
	g := &discord.Guild{Client: c, Data: types.GuildData{ID: 100}}
	m := &discord.Member{Client: c, Data: types.MemberData{GuildID: 100, User: &types.UserData{ID: 200}}}
	ch := &discord.Channel{Client: c, Data: types.ChannelData{ID: 300, GuildID: option.Some(snowflake.ID(100))}}
	msg := &discord.Message{Client: c, Data: types.MessageData{ID: 400, ChannelID: 300}}

	allocs := testing.AllocsPerRun(100, func() {
		benchGuildMembers = g.Members()
		benchGuildRoles = g.Roles()
		benchGuildChannels = g.Channels()
		benchGuildThreads = g.Threads()
		benchGuildBans = g.Bans()
		benchGuildEmojis = g.Emojis()
		benchGuildStickers = g.Stickers()
		benchGuildWebhooks = g.Webhooks()
		benchGuildInvites = g.Invites()
		benchGuildAutoMod = g.AutoMod()
		benchGuildEvents = g.ScheduledEvents()
		benchGuildSound = g.Soundboard()
		benchGuildAudit = g.AuditLogs()
		benchMemberRoles = m.Roles()
		benchChanMessages = ch.Messages()
		benchChanThreads = ch.Threads()
		benchChanOverwrites = ch.Overwrites()
		benchChanPins = ch.Pins()
		benchChanWebhooks = ch.Webhooks()
		benchChanInvites = ch.Invites()
		benchMsgReactions = msg.Reactions()
	})
	if allocs != 0 {
		t.Fatalf("value sub-manager constructors allocated: %v allocs/run, want 0", allocs)
	}
}

func BenchmarkValueSubManagersZeroAlloc(b *testing.B) {
	c, err := discord.New("Bot bench")
	if err != nil {
		b.Fatalf("discord.New error: %v", err)
	}
	g := &discord.Guild{Client: c, Data: types.GuildData{ID: 100}}
	m := &discord.Member{Client: c, Data: types.MemberData{GuildID: 100, User: &types.UserData{ID: 200}}}
	ch := &discord.Channel{Client: c, Data: types.ChannelData{ID: 300, GuildID: option.Some(snowflake.ID(100))}}
	msg := &discord.Message{Client: c, Data: types.MessageData{ID: 400, ChannelID: 300}}

	b.ReportAllocs()
	for b.Loop() {
		benchGuildMembers = g.Members()
		benchGuildRoles = g.Roles()
		benchGuildChannels = g.Channels()
		benchGuildThreads = g.Threads()
		benchGuildBans = g.Bans()
		benchGuildEmojis = g.Emojis()
		benchGuildStickers = g.Stickers()
		benchGuildWebhooks = g.Webhooks()
		benchGuildInvites = g.Invites()
		benchGuildAutoMod = g.AutoMod()
		benchGuildEvents = g.ScheduledEvents()
		benchGuildSound = g.Soundboard()
		benchGuildAudit = g.AuditLogs()
		benchMemberRoles = m.Roles()
		benchChanMessages = ch.Messages()
		benchChanThreads = ch.Threads()
		benchChanOverwrites = ch.Overwrites()
		benchChanPins = ch.Pins()
		benchChanWebhooks = ch.Webhooks()
		benchChanInvites = ch.Invites()
		benchMsgReactions = msg.Reactions()
	}
}

func TestSnapshotVsLiveCacheAndRefresh(t *testing.T) {
	ctx := context.Background()
	const (
		guildID   snowflake.ID = 100
		channelID snowflake.ID = 200
		userID    snowflake.ID = 300
		msgID     snowflake.ID = 400
	)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path := strings.TrimPrefix(r.URL.Path, "/api/v10")
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodGet && path == "/users/300":
			_ = jsonv2.MarshalWrite(w, types.UserData{ID: userID, Username: "alice_rest"})
		case r.Method == http.MethodGet && path == "/guilds/100":
			_ = jsonv2.MarshalWrite(w, types.GuildData{ID: guildID, Name: "Guild REST"})
		case r.Method == http.MethodGet && path == "/guilds/100/members/300":
			_ = jsonv2.MarshalWrite(w, types.MemberData{
				User:     &types.UserData{ID: userID, Username: "alice_rest"},
				Nick:     option.Value("REST Nick"),
				JoinedAt: time.Unix(1700000000, 0).UTC(),
			})
		case r.Method == http.MethodGet && path == "/channels/200":
			_ = jsonv2.MarshalWrite(w, types.ChannelData{
				ID:      channelID,
				Type:    types.ChannelTypeGuildText,
				GuildID: option.Some(guildID),
				Name:    option.Value("rest-channel"),
			})
		case r.Method == http.MethodGet && path == "/channels/200/messages/400":
			_ = jsonv2.MarshalWrite(w, types.MessageData{
				ID:        msgID,
				ChannelID: channelID,
				Content:   "message rest",
			})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	c, err := discord.New("Bot test", discord.WithRESTOptions(rest.WithBaseURL(srv.URL+"/api")))
	if err != nil {
		t.Fatalf("discord.New error: %v", err)
	}

	// Seed v1 into cache and take snapshots.
	_ = c.State.Users.Set(ctx, userID, types.UserData{ID: userID, Username: "alice_v1"})
	_ = c.State.Guilds.Set(ctx, guildID, types.GuildData{ID: guildID, Name: "Guild V1"})
	_ = c.State.Members.Set(ctx, cache.CompositeKey{ScopeID: guildID, EntityID: userID}, types.MemberData{
		GuildID:  guildID,
		User:     &types.UserData{ID: userID, Username: "alice_v1"},
		Nick:     option.Value("V1 Nick"),
		JoinedAt: time.Unix(1700000000, 0).UTC(),
	})
	_ = c.State.Channels.Set(ctx, channelID, types.ChannelData{
		ID:      channelID,
		Type:    types.ChannelTypeGuildText,
		GuildID: option.Some(guildID),
		Name:    option.Value("v1-channel"),
	})
	_ = c.State.Messages.Set(ctx, cache.CompositeKey{ScopeID: channelID, EntityID: msgID}, types.MessageData{
		ID:        msgID,
		ChannelID: channelID,
		Content:   "message v1",
	})

	uSnap, _ := c.Users.Cache(userID)
	gSnap, _ := c.Guilds.Cache(guildID)
	mSnap, _ := gSnap.Members().Cache(userID)
	chSnap, _ := gSnap.Channels().Cache(channelID)
	msgSnap, _ := chSnap.Messages().Cache(msgID)

	// Mutate underlying StateCache -> snapshots remain v1, Latest() observes v2.
	_ = c.State.Users.Set(ctx, userID, types.UserData{ID: userID, Username: "alice_v2"})
	_ = c.State.Guilds.Set(ctx, guildID, types.GuildData{ID: guildID, Name: "Guild V2"})
	_ = c.State.Members.Set(ctx, cache.CompositeKey{ScopeID: guildID, EntityID: userID}, types.MemberData{
		GuildID:  guildID,
		User:     &types.UserData{ID: userID, Username: "alice_v2"},
		Nick:     option.Value("V2 Nick"),
		JoinedAt: time.Unix(1700000000, 0).UTC(),
	})
	_ = c.State.Channels.Set(ctx, channelID, types.ChannelData{
		ID:      channelID,
		Type:    types.ChannelTypeGuildText,
		GuildID: option.Some(guildID),
		Name:    option.Value("v2-channel"),
	})
	_ = c.State.Messages.Set(ctx, cache.CompositeKey{ScopeID: channelID, EntityID: msgID}, types.MessageData{
		ID:        msgID,
		ChannelID: channelID,
		Content:   "message v2",
	})

	if uSnap.Username() != "alice_v1" || gSnap.Name() != "Guild V1" || mSnap.DisplayName() != "V1 Nick" || chSnap.Name() != "v1-channel" || msgSnap.Content() != "message v1" {
		t.Fatal("snapshot mutated after cache update")
	}

	uLive, ok := uSnap.Latest()
	if !ok || uLive.Username() != "alice_v2" {
		t.Fatalf("User.Latest = %v (%v), want alice_v2", uLive, ok)
	}
	gLive, ok := gSnap.Latest()
	if !ok || gLive.Name() != "Guild V2" {
		t.Fatalf("Guild.Latest = %v (%v), want Guild V2", gLive, ok)
	}
	mLive, ok := mSnap.Latest()
	if !ok || mLive.DisplayName() != "V2 Nick" {
		t.Fatalf("Member.Latest = %v (%v), want V2 Nick", mLive, ok)
	}
	chLive, ok := chSnap.Latest()
	if !ok || chLive.Name() != "v2-channel" {
		t.Fatalf("Channel.Latest = %v (%v), want v2-channel", chLive, ok)
	}
	msgLive, ok := msgSnap.Latest()
	if !ok || msgLive.Content() != "message v2" {
		t.Fatalf("Message.Latest = %v (%v), want message v2", msgLive, ok)
	}

	// Fetch pulls REST state and updates cache too.
	if uRef, err := uSnap.Fetch(ctx); err != nil || uRef.Username() != "alice_rest" {
		t.Fatalf("User.Fetch = (%v, %v)", uRef, err)
	}
	if gRef, err := gSnap.Fetch(ctx); err != nil || gRef.Name() != "Guild REST" {
		t.Fatalf("Guild.Fetch = (%v, %v)", gRef, err)
	}
	if mRef, err := mSnap.Fetch(ctx); err != nil || mRef.DisplayName() != "REST Nick" {
		t.Fatalf("Member.Fetch = (%v, %v)", mRef, err)
	}
	if chRef, err := chSnap.Fetch(ctx); err != nil || chRef.Name() != "rest-channel" {
		t.Fatalf("Channel.Fetch = (%v, %v)", chRef, err)
	}
	if msgRef, err := msgSnap.Fetch(ctx); err != nil || msgRef.Content() != "message rest" {
		t.Fatalf("Message.Fetch = (%v, %v)", msgRef, err)
	}
}

func TestSubManagersCRUDPaginatorsAndEntityActions(t *testing.T) {
	ctx := context.Background()
	const (
		guildID   snowflake.ID = 100
		channelID snowflake.ID = 200
		threadID  snowflake.ID = 250
		userID    snowflake.ID = 300
		roleID    snowflake.ID = 400
		msgID     snowflake.ID = 500
		emojiID   snowflake.ID = 600
		ruleID    snowflake.ID = 700
		eventID   snowflake.ID = 800
		soundID   snowflake.ID = 900
	)

	var (
		mu   sync.Mutex
		hits []string
	)
	record := func(r *http.Request) {
		mu.Lock()
		hits = append(hits, r.Method+" "+strings.TrimPrefix(r.URL.Path, "/api/v10"))
		mu.Unlock()
	}

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		record(r)
		path := strings.TrimPrefix(r.URL.Path, "/api/v10")
		w.Header().Set("Content-Type", "application/json")
		key := r.Method + " " + path

		switch key {
		case "PATCH /guilds/100":
			_ = jsonv2.MarshalWrite(w, types.GuildData{ID: guildID, Name: "Edited Guild"})
		case "GET /guilds/100/members":
			after := r.URL.Query().Get("after")
			if after == "" || after == "0" {
				_ = jsonv2.MarshalWrite(w, []types.MemberData{
					{User: &types.UserData{ID: 1, Username: "m1"}},
					{User: &types.UserData{ID: 2, Username: "m2"}},
				})
			} else {
				_ = jsonv2.MarshalWrite(w, []types.MemberData{
					{User: &types.UserData{ID: 3, Username: "m3"}},
				})
			}
		case "GET /guilds/100/members/search":
			_ = jsonv2.MarshalWrite(w, []types.MemberData{{User: &types.UserData{ID: userID, Username: "alice"}}})
		case "PATCH /guilds/100/members/300":
			_ = jsonv2.MarshalWrite(w, types.MemberData{User: &types.UserData{ID: userID, Username: "alice"}, Nick: option.Value("NewNick")})
		case "DELETE /guilds/100/members/300":
			w.WriteHeader(http.StatusNoContent)
		case "PUT /guilds/100/members/300/roles/400", "DELETE /guilds/100/members/300/roles/400":
			w.WriteHeader(http.StatusNoContent)
		case "POST /guilds/100/roles":
			_ = jsonv2.MarshalWrite(w, types.RoleData{ID: roleID, Name: "Mod", Color: 0, Permissions: bitfield.PermissionManageMessages})
		case "PATCH /guilds/100/roles/400":
			_ = jsonv2.MarshalWrite(w, types.RoleData{ID: roleID, Name: "Admin"})
		case "DELETE /guilds/100/roles/400":
			w.WriteHeader(http.StatusNoContent)
		case "POST /guilds/100/channels":
			_ = jsonv2.MarshalWrite(w, types.ChannelData{ID: channelID, Type: types.ChannelTypeGuildText, GuildID: option.Some(guildID), Name: option.Value("general")})
		case "GET /guilds/100/threads/active":
			_ = jsonv2.MarshalWrite(w, types.ActiveThreadsResponseData{
				Threads: []types.ChannelData{{ID: threadID, Type: types.ChannelTypePublicThread, GuildID: option.Some(guildID), ParentID: option.Value(channelID), Name: option.Value("t1")}},
			})
		case "POST /guilds/100/emojis":
			_ = jsonv2.MarshalWrite(w, types.EmojiData{ID: option.Value(emojiID), Name: option.Value("party")})
		case "DELETE /guilds/100/emojis/600":
			w.WriteHeader(http.StatusNoContent)
		case "POST /guilds/100/auto-moderation/rules":
			_ = jsonv2.MarshalWrite(w, types.AutoModRuleData{ID: ruleID, GuildID: guildID, Name: "NoSpam"})
		case "POST /guilds/100/scheduled-events":
			_ = jsonv2.MarshalWrite(w, types.GuildScheduledEventData{ID: eventID, GuildID: guildID, Name: "TownHall"})
		case "POST /guilds/100/soundboard-sounds":
			_ = jsonv2.MarshalWrite(w, types.SoundboardSoundData{SoundID: soundID, Name: "horn", Volume: 1.0})
		case "POST /channels/200/send-soundboard-sound":
			w.WriteHeader(http.StatusNoContent)
		case "GET /channels/200/messages":
			before := r.URL.Query().Get("before")
			if before == "" || before == "0" {
				_ = jsonv2.MarshalWrite(w, []types.MessageData{{ID: 12, ChannelID: channelID, Content: "p1"}, {ID: 11, ChannelID: channelID, Content: "p2"}})
			} else {
				_ = jsonv2.MarshalWrite(w, []types.MessageData{{ID: 10, ChannelID: channelID, Content: "p3"}})
			}
		case "POST /channels/200/messages":
			_ = jsonv2.MarshalWrite(w, types.MessageData{ID: msgID, ChannelID: channelID, Content: "hello"})
		case "POST /channels/200/messages/bulk-delete", "PUT /channels/200/permissions/400", "DELETE /channels/200/permissions/400":
			w.WriteHeader(http.StatusNoContent)
		case "POST /channels/200/followers":
			_ = jsonv2.MarshalWrite(w, types.FollowedChannelData{ChannelID: channelID, WebhookID: 999})
		case "POST /channels/200/threads":
			_ = jsonv2.MarshalWrite(w, types.ChannelData{ID: threadID, Type: types.ChannelTypePublicThread, GuildID: option.Some(guildID), ParentID: option.Value(channelID)})
		case "POST /channels/200/messages/500/threads":
			_ = jsonv2.MarshalWrite(w, types.ChannelData{ID: threadID + 1, Type: types.ChannelTypePublicThread, GuildID: option.Some(guildID), ParentID: option.Value(channelID)})
		case "PUT /channels/200/pins/500", "DELETE /channels/200/pins/500":
			w.WriteHeader(http.StatusNoContent)
		case "GET /channels/200/pins":
			_ = jsonv2.MarshalWrite(w, []types.MessageData{{ID: msgID, ChannelID: channelID, Pinned: true}})
		case "POST /channels/200/messages/500/crosspost":
			_ = jsonv2.MarshalWrite(w, types.MessageData{ID: msgID, ChannelID: channelID, Content: "crossposted"})
		case "GET /channels/200/messages/500/reactions/👍":
			after := r.URL.Query().Get("after")
			if after == "" || after == "0" {
				_ = jsonv2.MarshalWrite(w, []types.UserData{{ID: 1, Username: "u1"}, {ID: 2, Username: "u2"}})
			} else {
				_ = jsonv2.MarshalWrite(w, []types.UserData{{ID: 3, Username: "u3"}})
			}
		case "PUT /channels/200/messages/500/reactions/👍/@me",
			"DELETE /channels/200/messages/500/reactions/👍/300":
			w.WriteHeader(http.StatusNoContent)
		case "DELETE /guilds/100":
			w.WriteHeader(http.StatusNoContent)
		default:
			t.Errorf("unexpected REST call: %s", key)
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	c, err := discord.New("Bot test", discord.WithRESTOptions(rest.WithBaseURL(srv.URL+"/api")))
	if err != nil {
		t.Fatalf("discord.New error: %v", err)
	}

	g := &discord.Guild{Client: c, Data: types.GuildData{ID: guildID, OwnerID: 999}}
	_ = c.State.Guilds.Set(ctx, guildID, g.Data)

	// Guild direct actions & Shard()
	editedGuild, err := g.Edit(ctx, rest.ModifyGuildParams{Name: option.Some("Edited Guild")})
	if err != nil || editedGuild.Name() != "Edited Guild" {
		t.Fatalf("Guild.Edit = (%v, %v)", editedGuild, err)
	}
	if sh, ok := g.Shard(); ok || sh != nil {
		t.Fatalf("expected Shard() = (nil, false) before Gateway.Start, got (%v, %v)", sh, ok)
	}
	if g.ShardID() != 0 {
		t.Fatalf("ShardID() = %d, want 0", g.ShardID())
	}

	// Guild Members paginator + GuildID stamping
	var memIDs []snowflake.ID
	for mem, err := range g.Members().Paginate(ctx, rest.ListGuildMembersParams{Limit: 2}) {
		if err != nil {
			t.Fatalf("Members.Paginate error: %v", err)
		}
		if mem.GuildID() != guildID {
			t.Fatalf("Paginated member missing GuildID: %v", mem.GuildID())
		}
		memIDs = append(memIDs, mem.UserID())
	}
	if len(memIDs) != 3 {
		t.Fatalf("got %d paginated members, want 3", len(memIDs))
	}

	// Roles builder & cache integration
	createdRole, err := g.Roles().CreateBuilder(ctx, builders.NewRole().SetName("Mod").SetColor(0).SetPermissions(bitfield.PermissionManageMessages))
	if err != nil || createdRole.ID != roleID {
		t.Fatalf("Roles.CreateBuilder = (%v, %v)", createdRole, err)
	}
	if cachedRole, ok := g.Roles().Cache(roleID); !ok || cachedRole.Name != "Mod" {
		t.Fatalf("Roles.Cache = (%v, %v)", cachedRole, ok)
	}

	// Guild Channels & Threads
	createdCh, err := g.Channels().CreateBuilder(ctx, builders.NewChannel("general", types.ChannelTypeGuildText))
	if err != nil || createdCh.ID() != channelID {
		t.Fatalf("Channels.CreateBuilder = (%v, %v)", createdCh, err)
	}
	activeThreads, _, err := g.Threads().FetchActive(ctx)
	if err != nil || len(activeThreads) != 1 || activeThreads[0].ID() != threadID {
		t.Fatalf("Threads.FetchActive = (%v, %v)", activeThreads, err)
	}
	if cachedThreads, err := g.Threads().CacheAll(ctx); err != nil || len(cachedThreads) != 1 {
		t.Fatalf("Threads.CacheAll = (%v, %v)", cachedThreads, err)
	}

	// Guild Emojis, AutoMod, ScheduledEvents, Soundboard
	if emoji, err := g.Emojis().Create(ctx, rest.CreateGuildEmojiParams{Name: "party"}); err != nil || emoji.Name.ValueOr("") != "party" {
		t.Fatalf("Emojis.Create = (%v, %v)", emoji, err)
	}
	if _, ok := g.Emojis().Cache(emojiID); !ok {
		t.Fatal("expected emoji to be cached")
	}
	_ = g.Emojis().Delete(ctx, emojiID)
	if _, ok := g.Emojis().Cache(emojiID); ok {
		t.Fatal("expected deleted emoji to be evicted from cache")
	}

	if rule, err := g.AutoMod().CreateBuilder(ctx, builders.NewAutoModRule("NoSpam", types.AutoModEventMessageSend, types.AutoModTriggerSpam).AddBlockMessageAction("")); err != nil || rule.ID != ruleID {
		t.Fatalf("AutoMod.CreateBuilder = (%v, %v)", rule, err)
	}
	if ev, err := g.ScheduledEvents().CreateBuilder(ctx, builders.NewScheduledEvent("TownHall", types.ScheduledEventEntityVoice, time.Now().Add(time.Hour)).SetChannel(channelID)); err != nil || ev.ID != eventID {
		t.Fatalf("ScheduledEvents.CreateBuilder = (%v, %v)", ev, err)
	}
	if snd, err := g.Soundboard().Create(ctx, rest.CreateSoundboardSoundParams{Name: "horn", Sound: "data:audio/ogg;base64,AAA"}); err != nil || snd.SoundID != soundID {
		t.Fatalf("Soundboard.Create = (%v, %v)", snd, err)
	}
	if err := g.Soundboard().Send(ctx, channelID, rest.SendSoundboardSoundParams{SoundID: soundID}); err != nil {
		t.Fatalf("Soundboard.Send error: %v", err)
	}

	// Member direct actions + Roles() + VoiceState/Presence
	mem := &discord.Member{Client: c, Data: types.MemberData{
		GuildID: guildID,
		User:    &types.UserData{ID: userID, Username: "alice"},
		Roles:   []snowflake.ID{roleID},
	}}
	_ = c.State.Members.Set(ctx, cache.CompositeKey{ScopeID: guildID, EntityID: userID}, mem.Data)
	_ = c.State.VoiceStates.Set(ctx, cache.CompositeKey{ScopeID: guildID, EntityID: userID}, types.VoiceStateData{UserID: userID, SessionID: "vs1"})
	_ = c.State.Presences.Set(ctx, cache.CompositeKey{ScopeID: guildID, EntityID: userID}, types.PresenceUpdateData{GuildID: guildID, Status: types.PresenceStatusOnline})

	if vs, ok := mem.VoiceState(); !ok || vs.SessionID != "vs1" {
		t.Fatalf("Member.VoiceState = (%v, %v)", vs, ok)
	}
	if pr, ok := mem.Presence(); !ok || pr.Status != types.PresenceStatusOnline {
		t.Fatalf("Member.Presence = (%v, %v)", pr, ok)
	}
	if roles, err := mem.Roles().Cache(ctx); err != nil || len(roles) != 1 || roles[0].ID != roleID {
		t.Fatalf("Member.Roles.Cache = (%v, %v)", roles, err)
	}
	if updatedMem, err := mem.SetNickname(ctx, "NewNick"); err != nil || updatedMem.DisplayName() != "NewNick" {
		t.Fatalf("Member.SetNickname = (%v, %v)", updatedMem, err)
	}
	if _, err := mem.Timeout(ctx, 5*time.Minute); err != nil {
		t.Fatalf("Member.Timeout error: %v", err)
	}
	if _, err := mem.ClearTimeout(ctx); err != nil {
		t.Fatalf("Member.ClearTimeout error: %v", err)
	}
	if _, err := mem.MoveTo(ctx, channelID); err != nil {
		t.Fatalf("Member.MoveTo error: %v", err)
	}
	if _, err := mem.DisconnectVoice(ctx); err != nil {
		t.Fatalf("Member.DisconnectVoice error: %v", err)
	}

	// Channel Messages / Pins / Overwrites / Threads / Direct actions
	var msgs []*discord.Message
	for pm, err := range createdCh.Messages().Paginate(ctx, rest.GetMessagesParams{Limit: 2}) {
		if err != nil {
			t.Fatalf("Messages.Paginate error: %v", err)
		}
		msgs = append(msgs, pm)
	}
	if len(msgs) != 3 {
		t.Fatalf("got %d paginated messages, want 3", len(msgs))
	}
	sent, err := createdCh.Messages().SendContent(ctx, "hello")
	if err != nil || sent.ID() != msgID {
		t.Fatalf("Messages.SendContent = (%v, %v)", sent, err)
	}
	if err := createdCh.Overwrites().Edit(ctx, roleID, rest.EditChannelPermissionsParams{Type: types.OverwriteTypeRole}); err != nil {
		t.Fatalf("Overwrites.Edit error: %v", err)
	}
	if err := sent.Pin(ctx); err != nil {
		t.Fatalf("Message.Pin error: %v", err)
	}
	if pinned, err := createdCh.Pins().Fetch(ctx); err != nil || len(pinned) != 1 || pinned[0].ID() != msgID {
		t.Fatalf("Pins.Fetch = (%v, %v)", pinned, err)
	}
	if xp, err := sent.Crosspost(ctx); err != nil || xp.Content() != "crossposted" {
		t.Fatalf("Message.Crosspost = (%v, %v)", xp, err)
	}
	if th, err := sent.StartThread(ctx, rest.StartThreadParams{Name: "discuss"}); err != nil || !th.IsThread() {
		t.Fatalf("Message.StartThread = (%v, %v)", th, err)
	}
	if err := createdCh.BulkDelete(ctx, []snowflake.ID{1, 2}); err != nil {
		t.Fatalf("Channel.BulkDelete error: %v", err)
	}
	if _, err := createdCh.Follow(ctx, 999); err != nil {
		t.Fatalf("Channel.Follow error: %v", err)
	}

	// Message Reactions paginator + actions
	if err := sent.Reactions().Add(ctx, "👍"); err != nil {
		t.Fatalf("Reactions.Add error: %v", err)
	}
	if err := sent.Reactions().RemoveUser(ctx, "👍", userID); err != nil {
		t.Fatalf("Reactions.RemoveUser error: %v", err)
	}
	var reactUsers []*discord.User
	for u, err := range sent.Reactions().PaginateUsers(ctx, "👍", rest.GetReactionsParams{Limit: 2}) {
		if err != nil {
			t.Fatalf("Reactions.PaginateUsers error: %v", err)
		}
		reactUsers = append(reactUsers, u)
	}
	if len(reactUsers) != 3 {
		t.Fatalf("got %d reaction users, want 3", len(reactUsers))
	}

	// Guild delete clears cache entry
	if err := g.Delete(ctx); err != nil {
		t.Fatalf("Guild.Delete error: %v", err)
	}
	if _, ok := g.Latest(); ok {
		t.Fatal("expected deleted guild to be evicted from cache")
	}

	mu.Lock()
	totalHits := len(hits)
	mu.Unlock()
	if totalHits < 20 {
		t.Fatalf("expected >= 20 mock REST calls, got %d", totalHits)
	}
}
