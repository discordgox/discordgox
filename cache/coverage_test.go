package cache

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/discordgox/discordgox/option"
	"github.com/discordgox/discordgox/snowflake"
	"github.com/discordgox/discordgox/types"
)

func TestCollectionFullCoverage(t *testing.T) {
	t.Parallel()

	c := NewCollection[snowflake.ID, string]()
	if _, ok := c.First(); ok {
		t.Fatal("empty Collection.First should return false")
	}

	c.Set(1, "alpha")
	c.Set(2, "beta")
	c.Set(3, "gamma")

	if v, ok := c.Get(2); !ok || v != "beta" {
		t.Fatalf("Get(2) = (%q, %v)", v, ok)
	}
	if !c.Has(1) || c.Has(99) {
		t.Fatal("unexpected Has result")
	}

	cp := c.Clone()
	if !c.Delete(2) || c.Delete(2) || cp.Len() != 3 {
		t.Fatal("Delete / Clone isolation mismatch")
	}
	c.Set(2, "beta")

	var seen []snowflake.ID
	for k := range c.All() {
		seen = append(seen, k)
		if len(seen) == 2 {
			break
		}
	}
	var vals []string
	for v := range c.Values() {
		vals = append(vals, v)
		if len(vals) == 2 {
			break
		}
	}
	var keysOnly []snowflake.ID
	for k := range c.Keys() {
		keysOnly = append(keysOnly, k)
	}
	if len(keysOnly) != 3 {
		t.Fatalf("Keys len = %d", len(keysOnly))
	}

	if v, ok := c.Find(func(v string, _ snowflake.ID) bool { return v == "gamma" }); !ok || v != "gamma" {
		t.Fatalf("Find(gamma) = (%q, %v)", v, ok)
	}
	if _, ok := c.Find(func(v string, _ snowflake.ID) bool { return v == "missing" }); ok {
		t.Fatal("Find(missing) should be false")
	}
	filtered := c.Filter(func(_ string, k snowflake.ID) bool { return k >= 2 })
	if filtered.Len() != 2 {
		t.Fatalf("Filter len = %d, want 2", filtered.Len())
	}
	if !c.Some(func(_ string, k snowflake.ID) bool { return k == 3 }) {
		t.Fatal("Some should return true")
	}
	if c.Some(func(_ string, k snowflake.ID) bool { return k == 99 }) {
		t.Fatal("Some should return false")
	}
	if !c.Every(func(v string, _ snowflake.ID) bool { return len(v) > 0 }) {
		t.Fatal("Every should return true")
	}
	if c.Every(func(_ string, k snowflake.ID) bool { return k == 1 }) {
		t.Fatal("Every should return false")
	}
	if _, ok := c.First(); !ok {
		t.Fatal("First on non-empty should succeed")
	}
	if len(c.Slice()) != 3 || len(c.KeySlice()) != 3 {
		t.Fatalf("unexpected Slice/KeySlice lengths: %d/%d", len(c.Slice()), len(c.KeySlice()))
	}

	c.Clear()
	if c.Len() != 0 {
		t.Fatalf("Len after Clear = %d", c.Len())
	}
}

func TestStoresConfigsAndIndexedScopeConsistency(t *testing.T) {
	t.Parallel()
	ctx := context.Background()

	// NoopStore
	var noop NoopStore[snowflake.ID, string]
	_ = noop.Set(ctx, 1, "x")
	nLen, _ := noop.Len(ctx)
	if _, ok, _ := noop.Get(ctx, 1); ok || nLen != 0 {
		t.Fatal("NoopStore should store nothing")
	}
	_ = noop.Delete(ctx, 1)
	_ = noop.Clear(ctx)
	if n, err := noop.Sweep(ctx, nil); err != nil || n != 0 {
		t.Fatalf("NoopStore.Sweep = (%d, %v)", n, err)
	}
	_ = noop.Range(ctx, func(snowflake.ID, string) bool { return true })

	// MinimalConfig & DisabledConfig
	minState := NewStateCache(MinimalConfig())
	if _, ok := minState.Guilds.(*MemoryStore[snowflake.ID, types.GuildData]); !ok {
		t.Fatal("MinimalConfig should retain Guilds")
	}
	if _, ok := minState.Messages.(NoopStore[CompositeKey, types.MessageData]); !ok {
		t.Fatal("MinimalConfig should disable Messages")
	}
	disState := NewStateCache(DisabledConfig())
	if _, ok := disState.Guilds.(NoopStore[snowflake.ID, types.GuildData]); !ok {
		t.Fatal("DisabledConfig should disable Guilds")
	}

	// Indexed store consistency (Len, Delete, Range, Sweep, Clear)
	state := NewStateCache(DefaultConfig())
	_ = state.Roles.Set(ctx, CompositeKey{ScopeID: 100, EntityID: 1}, types.RoleData{ID: 1, Name: "G1-A"})
	_ = state.Roles.Set(ctx, CompositeKey{ScopeID: 100, EntityID: 2}, types.RoleData{ID: 2, Name: "G1-B"})
	_ = state.Roles.Set(ctx, CompositeKey{ScopeID: 200, EntityID: 3}, types.RoleData{ID: 3, Name: "G2-A"})
	_ = state.Channels.Set(ctx, 10, types.ChannelData{ID: 10, GuildID: option.Some(snowflake.ID(100)), Name: option.Value("c1")})
	_ = state.Channels.Set(ctx, 20, types.ChannelData{ID: 20, GuildID: option.Some(snowflake.ID(200)), Name: option.Value("c2")})
	_ = state.Members.Set(ctx, CompositeKey{ScopeID: 100, EntityID: 50}, types.MemberData{GuildID: 100, User: &types.UserData{ID: 50}})
	_ = state.Emojis.Set(ctx, CompositeKey{ScopeID: 100, EntityID: 60}, types.EmojiData{ID: option.Value(snowflake.ID(60))})
	_ = state.ScheduledEvents.Set(ctx, CompositeKey{ScopeID: 100, EntityID: 70}, types.GuildScheduledEventData{ID: 70, GuildID: 100})
	_ = state.SoundboardSounds.Set(ctx, CompositeKey{ScopeID: 100, EntityID: 80}, types.SoundboardSoundData{SoundID: 80})
	_ = state.Messages.Set(ctx, CompositeKey{ScopeID: 10, EntityID: 90}, types.MessageData{ID: 90, ChannelID: 10})
	_ = state.Messages.Set(ctx, CompositeKey{ScopeID: 20, EntityID: 91}, types.MessageData{ID: 91, ChannelID: 20})

	if roles, err := state.GuildRoles(ctx, 100); err != nil || len(roles) != 2 {
		t.Fatalf("GuildRoles(100) = (%d, %v), want 2", len(roles), err)
	}
	if chans, err := state.GuildChannels(ctx, 100); err != nil || len(chans) != 1 || chans[0].ID != 10 {
		t.Fatalf("GuildChannels(100) = (%+v, %v)", chans, err)
	}
	if mems, err := state.GuildMembers(ctx, 100); err != nil || len(mems) != 1 {
		t.Fatalf("GuildMembers(100) = (%d, %v)", len(mems), err)
	}
	if ems, err := state.GuildEmojis(ctx, 100); err != nil || len(ems) != 1 {
		t.Fatalf("GuildEmojis(100) = (%d, %v)", len(ems), err)
	}
	if evs, err := state.GuildScheduledEvents(ctx, 100); err != nil || len(evs) != 1 {
		t.Fatalf("GuildScheduledEvents(100) = (%d, %v)", len(evs), err)
	}
	if sbs, err := state.GuildSoundboardSounds(ctx, 100); err != nil || len(sbs) != 1 {
		t.Fatalf("GuildSoundboardSounds(100) = (%d, %v)", len(sbs), err)
	}
	if msgs, err := state.ChannelMessages(ctx, 10); err != nil || len(msgs) != 1 || msgs[0].ID != 90 {
		t.Fatalf("ChannelMessages(10) = (%+v, %v)", msgs, err)
	}

	if n, _ := state.Roles.Len(ctx); n != 3 {
		t.Fatalf("Roles.Len = %d, want 3", n)
	}
	count := 0
	_ = state.Roles.Range(ctx, func(CompositeKey, types.RoleData) bool {
		count++
		return count < 2
	})
	if count != 2 {
		t.Fatalf("Roles.Range early break count = %d", count)
	}
	_ = state.Roles.Delete(ctx, CompositeKey{ScopeID: 100, EntityID: 1})
	if roles, _ := state.GuildRoles(ctx, 100); len(roles) != 1 {
		t.Fatal("Delete should update secondary role index")
	}
	if removed, err := state.Roles.Sweep(ctx, func(k CompositeKey, _ types.RoleData, _ time.Time) bool {
		return k.EntityID == 2
	}); err != nil || removed != 1 {
		t.Fatalf("Sweep should remove from role index: removed=%d err=%v", removed, err)
	}
	if roles, _ := state.GuildRoles(ctx, 100); len(roles) != 0 {
		t.Fatal("Sweep should empty guild 100 role index")
	}
	_ = state.Roles.Clear(ctx)
	if n, _ := state.Roles.Len(ctx); n != 0 {
		t.Fatal("Clear should clear role store")
	}
	if roles, _ := state.GuildRoles(ctx, 200); len(roles) != 0 {
		t.Fatal("Clear should clear role scope index")
	}

	// MemoryStore Delete / Clear / Len / Range
	ms := NewMemoryStore[snowflake.ID, string](Policy[snowflake.ID, string]{TTL: 15 * time.Millisecond})
	_ = ms.Set(ctx, 1, "one")
	_ = ms.Set(ctx, 2, "two")
	if n, _ := ms.Len(ctx); n != 2 {
		t.Fatalf("MemoryStore.Len = %d", n)
	}
	var visited int
	_ = ms.Range(ctx, func(snowflake.ID, string) bool {
		visited++
		return false
	})
	if visited != 1 {
		t.Fatalf("MemoryStore.Range early stop visited=%d", visited)
	}
	_ = ms.Delete(ctx, 1)
	if n, _ := ms.Len(ctx); n != 1 {
		t.Fatalf("MemoryStore.Len after Delete = %d", n)
	}
	time.Sleep(25 * time.Millisecond)
	if _, ok, _ := ms.Get(ctx, 2); ok {
		t.Fatal("MemoryStore.Get should expire TTL entry")
	}
	_ = ms.Set(ctx, 3, "three")
	_ = ms.Clear(ctx)
	if n, _ := ms.Len(ctx); n != 0 {
		t.Fatalf("MemoryStore.Len after Clear = %d", n)
	}
}

func TestCloneIsolationAndSweeper(t *testing.T) {
	t.Parallel()
	ctx := context.Background()

	emoji := CloneEmoji(types.EmojiData{ID: option.Value(snowflake.ID(1)), Roles: []snowflake.ID{10, 20}, User: &types.UserData{ID: 5}})
	emoji.Roles[0] = 999
	emoji.User.Username = "mutated"

	vs := CloneVoiceState(types.VoiceStateData{
		GuildID:   option.Some(snowflake.ID(1)),
		ChannelID: option.Value(snowflake.ID(2)),
		UserID:    3,
		Member:    &types.MemberData{GuildID: 1, Roles: []snowflake.ID{10}},
	})
	vs.Member.Roles[0] = 888

	prOrig := types.PresenceUpdateData{
		GuildID: 1,
		User:    types.PresenceUserStub{ID: 3},
		Activities: []types.ActivityData{
			{
				Name:       "Game",
				Buttons:    []string{"Join"},
				Timestamps: &types.ActivityTimestamps{Start: option.Some(int64(1))},
				Emoji:      &types.ActivityEmoji{Name: "🔥"},
				Party:      &types.ActivityParty{ID: option.Some("p1"), Size: []int{1, 4}},
				Assets:     &types.ActivityAssets{LargeImage: option.Some("img")},
				Secrets:    &types.ActivitySecrets{Join: option.Some("sec")},
			},
		},
	}
	prCloned := ClonePresence(prOrig)
	prCloned.Activities[0].Buttons[0] = "Mutated"
	prCloned.Activities[0].Party.Size[0] = 9
	prCloned.Activities[0].Assets.LargeImage = option.Some("other")
	if prOrig.Activities[0].Buttons[0] != "Join" || prOrig.Activities[0].Party.Size[0] != 1 || prOrig.Activities[0].Assets.LargeImage.ValueOr("") != "img" {
		t.Fatal("ClonePresence mutated original")
	}

	evOrig := types.GuildScheduledEventData{
		ID:             10,
		GuildID:        1,
		EntityMetadata: &types.ScheduledEventEntityMetadata{Location: option.Some("Room A")},
		Creator:        &types.UserData{ID: 2},
		RecurrenceRule: &types.ScheduledEventRecurrenceRule{ByWeekday: []int{1}, ByMonth: []int{2}, ByMonthDay: []int{3}, ByYearDay: []int{4}},
	}
	evCloned := CloneScheduledEvent(evOrig)
	evCloned.RecurrenceRule.ByWeekday[0] = 9
	evCloned.Creator.Username = "hacked"
	if evOrig.RecurrenceRule.ByWeekday[0] != 1 || evOrig.Creator.Username == "hacked" {
		t.Fatal("CloneScheduledEvent mutated original")
	}

	sbOrig := types.SoundboardSoundData{SoundID: 50, Name: "airhorn", User: &types.UserData{ID: 9}}
	sbCloned := CloneSoundboardSound(sbOrig)
	sbCloned.User.Username = "changed"
	if sbOrig.User.Username == "changed" {
		t.Fatal("CloneSoundboardSound mutated original")
	}

	gOrig := types.GuildData{
		ID:                   1,
		Name:                 "BigGuild",
		Roles:                []types.RoleData{{ID: 1, Name: "R"}},
		Channels:             []types.ChannelData{{ID: 2, PermissionOverwrites: []types.PermissionOverwriteData{{ID: 1}}}},
		Threads:              []types.ChannelData{{ID: 3}},
		Emojis:               []types.EmojiData{{ID: option.Value(snowflake.ID(4)), Roles: []snowflake.ID{1}}},
		Stickers:             []types.StickerData{{ID: 5, Name: "s"}},
		VoiceStates:          []types.VoiceStateData{{UserID: 6}},
		Presences:            []types.PresenceUpdateData{prOrig},
		StageInstances:       []types.StageInstanceData{{ID: 7}},
		GuildScheduledEvents: []types.GuildScheduledEventData{evOrig},
		SoundboardSounds:     []types.SoundboardSoundData{sbOrig},
	}
	gCloned := CloneGuild(gOrig)
	gCloned.Presences[0].Activities[0].Buttons[0] = "Z"
	gCloned.Channels[0].PermissionOverwrites[0].ID = 999
	if gOrig.Presences[0].Activities[0].Buttons[0] != "Join" || gOrig.Channels[0].PermissionOverwrites[0].ID != 1 {
		t.Fatal("CloneGuild mutated original nested slices")
	}

	msgOrig := types.MessageData{
		ID:        500,
		ChannelID: 100,
		Poll: &types.PollData{
			Question: types.PollMediaData{Text: "Q", Emoji: &types.EmojiData{ID: option.Value(snowflake.ID(1)), Roles: []snowflake.ID{1}}},
			Answers:  []types.PollAnswerData{{AnswerID: 1, PollMedia: types.PollMediaData{Text: "A"}}},
			Results:  &types.PollResultsData{IsFinalized: true, AnswerCounts: []types.PollAnswerCountData{{ID: 1, Count: 5}}},
		},
		Components: []types.AnyComponent{
			{Value: &types.ActionRowComponent{Components: []types.AnyComponent{
				{Value: &types.ButtonComponent{CustomID: "b1"}},
				{Value: &types.SelectMenuComponent{MenuType: types.ComponentTypeStringSelect, CustomID: "s1", Options: []types.SelectMenuOption{{Label: "L", Value: "V", Emoji: &types.ComponentEmoji{Name: "x"}}}}},
			}}},
			{Value: &types.ContainerComponent{Components: []types.AnyComponent{
				{Value: &types.SectionComponent{Components: []types.AnyComponent{{Value: &types.TextDisplayComponent{Content: "hi"}}}, Accessory: types.AnyComponent{Value: &types.ThumbnailComponent{Media: types.UnfurledMediaItem{URL: "https://example.com"}}}}},
				{Value: &types.MediaGalleryComponent{Items: []types.MediaGalleryItem{{Media: types.UnfurledMediaItem{URL: "https://example.com"}}}}},
			}}},
		},
	}
	msgCloned := CloneMessage(msgOrig)
	msgCloned.Poll.Answers[0].PollMedia.Text = "B"
	msgCloned.Components[0].Value.(*types.ActionRowComponent).Components[1].Value.(*types.SelectMenuComponent).Options[0].Label = "Changed"
	if msgOrig.Poll.Answers[0].PollMedia.Text != "A" {
		t.Fatal("CloneMessage mutated original Poll")
	}
	if msgOrig.Components[0].Value.(*types.ActionRowComponent).Components[1].Value.(*types.SelectMenuComponent).Options[0].Label != "L" {
		t.Fatal("CloneMessage mutated original nested component")
	}

	// SafeClones + Sweeper
	cfg := WithSafeClones(DefaultConfig())
	cfg.Guilds.Policy.TTL = 15 * time.Millisecond
	st := NewStateCache(cfg)
	_ = st.Guilds.Set(ctx, 1, types.GuildData{ID: 1, Name: "Temp"})
	_ = st.Messages.Set(ctx, CompositeKey{ScopeID: 10, EntityID: 1}, types.MessageData{
		ID:        1,
		ChannelID: 10,
		Timestamp: time.Now().Add(-2 * time.Hour),
	})
	_ = st.Messages.Set(ctx, CompositeKey{ScopeID: 10, EntityID: 2}, types.MessageData{
		ID:        2,
		ChannelID: 10,
		Timestamp: time.Now(),
	})

	time.Sleep(25 * time.Millisecond)
	var reported SweepReport
	sw := NewSweeper(st, SweeperConfig{
		MessageLifetime: time.Hour,
		OnSweep: func(r SweepReport) {
			reported = r
		},
	})
	rep := sw.SweepOnce(ctx)
	if rep.Guilds != 1 || rep.Messages != 1 || rep.Total != 2 || reported.Total != 2 {
		t.Fatalf("unexpected SweepReport: %+v", rep)
	}
}

func TestStateCacheApplyGatewayEventMatrix(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	st := NewStateCache(DefaultConfig())

	events := []struct {
		name    string
		payload string
	}{
		{"READY", `{"v":10,"user":{"id":"1","username":"bot"},"guilds":[],"session_id":"s1","resume_gateway_url":"wss://r","application":{"id":"9999"}}`},
		{"USER_UPDATE", `{"id":"1","username":"bot2"}`},
		{"GUILD_CREATE", `{"id":"100","name":"G","owner_id":"2","roles":[{"id":"10","name":"@everyone"}],"channels":[{"id":"20","type":0,"name":"gen"}],"threads":[{"id":"21","type":11,"name":"th"}],"members":[{"user":{"id":"2","username":"alice"},"roles":["10"]}],"emojis":[{"id":"30","name":"e"}],"voice_states":[{"user_id":"2","channel_id":"20","session_id":"vs"}],"presences":[{"user":{"id":"2"},"guild_id":"100","status":"online","activities":[]}],"stage_instances":[{"id":"40","guild_id":"100","channel_id":"20","topic":"Stage","privacy_level":2}],"guild_scheduled_events":[{"id":"50","guild_id":"100","name":"Ev","scheduled_start_time":"2026-01-01T00:00:00Z","privacy_level":2,"status":1,"entity_type":3}],"soundboard_sounds":[{"sound_id":"60","guild_id":"100","name":"Pop","volume":1}]}`},
		{"GUILD_UPDATE", `{"id":"100","name":"G-Updated","owner_id":"2"}`},
		{"GUILD_DELETE", `{"id":"100","unavailable":true}`},
		{"CHANNEL_CREATE", `{"id":"22","guild_id":"100","type":0,"name":"chat"}`},
		{"THREAD_CREATE", `{"id":"23","guild_id":"100","type":11,"name":"th2"}`},
		{"CHANNEL_PINS_UPDATE", `{"guild_id":"100","channel_id":"22","last_pin_timestamp":"2026-01-01T01:00:00Z"}`},
		{"THREAD_DELETE", `{"id":"23"}`},
		{"CHANNEL_DELETE", `{"id":"22"}`},
		{"GUILD_ROLE_CREATE", `{"guild_id":"100","role":{"id":"11","name":"Mod"}}`},
		{"GUILD_ROLE_UPDATE", `{"guild_id":"100","role":{"id":"11","name":"Admin"}}`},
		{"GUILD_ROLE_DELETE", `{"guild_id":"100","role_id":"11"}`},
		{"GUILD_MEMBER_ADD", `{"guild_id":"100","user":{"id":"3","username":"bob"},"roles":[]}`},
		{"GUILD_MEMBER_UPDATE", `{"guild_id":"100","user":{"id":"3","username":"bob"},"nick":"Bobby","roles":["10"]}`},
		{"GUILD_MEMBERS_CHUNK", `{"guild_id":"100","members":[{"user":{"id":"4","username":"carol"},"roles":[]}]}`},
		{"GUILD_MEMBER_REMOVE", `{"guild_id":"100","user":{"id":"4","username":"carol"}}`},
		{"GUILD_EMOJIS_UPDATE", `{"guild_id":"100","emojis":[{"id":"31","name":"new_e"}]}`},
		{"GUILD_STICKERS_UPDATE", `{"guild_id":"100","stickers":[{"id":"70","name":"st","format_type":1}]}`},
		{"THREAD_LIST_SYNC", `{"guild_id":"100","threads":[{"id":"24","type":11,"name":"synced"}]}`},
		{"PRESENCE_UPDATE", `{"guild_id":"100","user":{"id":"3"},"status":"dnd","activities":[]}`},
		{"VOICE_STATE_UPDATE", `{"guild_id":"100","channel_id":"20","user_id":"3","session_id":"vs3"}`},
		{"VOICE_STATE_UPDATE", `{"guild_id":"100","channel_id":null,"user_id":"3","session_id":"vs3"}`},
		{"STAGE_INSTANCE_UPDATE", `{"id":"40","guild_id":"100","channel_id":"20","topic":"Stage2","privacy_level":2}`},
		{"STAGE_INSTANCE_DELETE", `{"id":"40","guild_id":"100","channel_id":"20"}`},
		{"GUILD_SCHEDULED_EVENT_UPDATE", `{"id":"50","guild_id":"100","name":"Ev2","scheduled_start_time":"2026-01-01T00:00:00Z","privacy_level":2,"status":1,"entity_type":3}`},
		{"GUILD_SCHEDULED_EVENT_DELETE", `{"id":"50","guild_id":"100"}`},
		{"GUILD_SOUNDBOARD_SOUND_CREATE", `{"sound_id":"61","guild_id":"100","name":"Ding","volume":0.8}`},
		{"GUILD_SOUNDBOARD_SOUND_DELETE", `{"sound_id":"61","guild_id":"100"}`},
		{"GUILD_SOUNDBOARD_SOUNDS_UPDATE", `{"guild_id":"100","soundboard_sounds":[{"sound_id":"62","guild_id":"100","name":"Bang","volume":1}]}`},
		{"MESSAGE_CREATE", `{"id":"500","channel_id":"20","author":{"id":"3","username":"bob"},"content":"hello"}`},
		{"MESSAGE_UPDATE", `{"id":"500","channel_id":"20","content":"edited"}`},
		{"MESSAGE_DELETE", `{"id":"500","channel_id":"20"}`},
		{"MESSAGE_CREATE", `{"id":"501","channel_id":"20","content":"a"}`},
		{"MESSAGE_DELETE_BULK", `{"ids":["501"],"channel_id":"20"}`},
		{"GUILD_BAN_ADD", `{"guild_id":"100","user":{"id":"3","username":"bob"}}`},
		{"GUILD_DELETE", `{"id":"100"}`},
	}

	for _, ev := range events {
		if err := st.ApplyGatewayEvent(ctx, ev.name, []byte(ev.payload)); err != nil {
			t.Fatalf("ApplyGatewayEvent(%s) error: %v", ev.name, err)
		}
	}

	if st.SelfUserID.Load() != 1 || st.SelfApplicationID.Load() != 9999 {
		t.Fatalf("unexpected SelfIDs: user=%d app=%d", st.SelfUserID.Load(), st.SelfApplicationID.Load())
	}
	if _, ok, _ := st.Guilds.Get(ctx, 100); ok {
		t.Fatal("expected guild 100 to be deleted after final GUILD_DELETE")
	}
	if err := st.ApplyGatewayEvent(ctx, "READY", []byte("{bad")); err == nil || !strings.Contains(err.Error(), "READY") {
		t.Fatalf("expected READY decode error, got %v", err)
	}
}
