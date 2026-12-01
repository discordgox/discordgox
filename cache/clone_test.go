package cache

import (
	"context"
	"testing"

	"github.com/discordgox/discordgox/snowflake"
	"github.com/discordgox/discordgox/types"
)

func TestMemoryStoreCloneFuncIsolatesMutations(t *testing.T) {
	ctx := context.Background()
	store := NewMemoryStore[snowflake.ID, types.GuildData](Policy[snowflake.ID, types.GuildData]{
		CloneFunc: CloneGuild,
	})

	guildID := snowflake.ID(100)
	original := types.GuildData{
		ID:       guildID,
		Name:     "Original",
		Features: []string{"COMMUNITY"},
		Roles: []types.RoleData{
			{ID: 1, Name: "Admin", Tags: &types.RoleTags{}},
		},
	}
	if err := store.Set(ctx, guildID, original); err != nil {
		t.Fatalf("Set error: %v", err)
	}

	got, ok, err := store.Get(ctx, guildID)
	if err != nil || !ok {
		t.Fatalf("Get = (%v, %v), want ok", ok, err)
	}

	// Mutate returned slices and nested pointers.
	got.Features[0] = "MUTATED"
	got.Roles[0].Name = "Hacked"

	// Re-read from cache and confirm original state is untouched.
	gotAgain, ok, err := store.Get(ctx, guildID)
	if err != nil || !ok {
		t.Fatalf("Get again = (%v, %v), want ok", ok, err)
	}
	if gotAgain.Features[0] != "COMMUNITY" {
		t.Fatalf("cache Features[0] mutated to %q", gotAgain.Features[0])
	}
	if gotAgain.Roles[0].Name != "Admin" {
		t.Fatalf("cache Roles[0].Name mutated to %q", gotAgain.Roles[0].Name)
	}

	// Also verify Range clones entries before yielding to fn.
	if err := store.Range(ctx, func(_ snowflake.ID, g types.GuildData) bool {
		g.Features[0] = "RANGE_MUTATED"
		return true
	}); err != nil {
		t.Fatalf("Range error: %v", err)
	}
	gotAfterRange, _, _ := store.Get(ctx, guildID)
	if gotAfterRange.Features[0] != "COMMUNITY" {
		t.Fatalf("Range mutated cached Features[0] to %q", gotAfterRange.Features[0])
	}
}

func TestWithSafeClonesDeepIsolatesEntities(t *testing.T) {
	ctx := context.Background()
	st := NewStateCache(WithSafeClones(DefaultConfig()))

	chID := snowflake.ID(200)
	roleID := snowflake.ID(300)
	userID := snowflake.ID(400)
	guildID := snowflake.ID(100)
	msgID := snowflake.ID(500)

	_ = st.Channels.Set(ctx, chID, types.ChannelData{
		ID:                   chID,
		PermissionOverwrites: []types.PermissionOverwriteData{{ID: roleID, Allow: 8}},
		AppliedTags:          []snowflake.ID{1, 2},
	})
	_ = st.Members.Set(ctx, CompositeKey{ScopeID: guildID, EntityID: userID}, types.MemberData{
		GuildID: guildID,
		User:    &types.UserData{ID: userID, Username: "alice"},
		Roles:   []snowflake.ID{roleID},
	})
	_ = st.Messages.Set(ctx, CompositeKey{ScopeID: chID, EntityID: msgID}, types.MessageData{
		ID:        msgID,
		ChannelID: chID,
		Embeds:    []types.EmbedData{{Title: "v1", Fields: []types.EmbedFieldData{{Name: "a", Value: "b"}}}},
		ReferencedMessage: &types.MessageData{
			ID:      msgID - 1,
			Content: "parent",
		},
	})

	ch, _, _ := st.Channels.Get(ctx, chID)
	ch.PermissionOverwrites[0].Allow = 999
	ch.AppliedTags[0] = 999

	m, _, _ := st.Members.Get(ctx, CompositeKey{ScopeID: guildID, EntityID: userID})
	m.Roles[0] = 999
	m.User.Username = "mallory"

	msg, _, _ := st.Messages.Get(ctx, CompositeKey{ScopeID: chID, EntityID: msgID})
	msg.Embeds[0].Fields[0].Value = "changed"
	msg.ReferencedMessage.Content = "mutated"

	ch2, _, _ := st.Channels.Get(ctx, chID)
	if ch2.PermissionOverwrites[0].Allow != 8 || ch2.AppliedTags[0] != 1 {
		t.Fatalf("Channel cache mutated: %+v", ch2)
	}
	m2, _, _ := st.Members.Get(ctx, CompositeKey{ScopeID: guildID, EntityID: userID})
	if m2.Roles[0] != roleID || m2.User.Username != "alice" {
		t.Fatalf("Member cache mutated: %+v", m2)
	}
	msg2, _, _ := st.Messages.Get(ctx, CompositeKey{ScopeID: chID, EntityID: msgID})
	if msg2.Embeds[0].Fields[0].Value != "b" || msg2.ReferencedMessage.Content != "parent" {
		t.Fatalf("Message cache mutated: %+v", msg2)
	}

	// Mutating inputs after Set must not mutate cached Channels or Members either.
	inChan := types.ChannelData{
		ID:          chID + 1,
		AppliedTags: []snowflake.ID{11, 22},
	}
	_ = st.Channels.Set(ctx, chID+1, inChan)
	inChan.AppliedTags[0] = 777
	ch3, _, _ := st.Channels.Get(ctx, chID+1)
	if ch3.AppliedTags[0] != 11 {
		t.Fatalf("Channel cache mutated via caller input after Set: %+v", ch3)
	}

	inMem := types.MemberData{
		GuildID: guildID,
		User:    &types.UserData{ID: userID + 1, Username: "bob"},
		Roles:   []snowflake.ID{roleID},
	}
	_ = st.Members.Set(ctx, CompositeKey{ScopeID: guildID, EntityID: userID + 1}, inMem)
	inMem.Roles[0] = 777
	inMem.User.Username = "eve"
	m3, _, _ := st.Members.Get(ctx, CompositeKey{ScopeID: guildID, EntityID: userID + 1})
	if m3.Roles[0] != roleID || m3.User.Username != "bob" {
		t.Fatalf("Member cache mutated via caller input after Set: %+v", m3)
	}
}

func TestMemoryStoreSetClonesInput(t *testing.T) {
	ctx := context.Background()
	store := NewMemoryStore[snowflake.ID, types.GuildData](Policy[snowflake.ID, types.GuildData]{
		CloneFunc: CloneGuild,
	})

	guildID := snowflake.ID(101)
	original := types.GuildData{
		ID:       guildID,
		Name:     "Original",
		Features: []string{"COMMUNITY"},
		Roles: []types.RoleData{
			{ID: 1, Name: "Admin", Tags: &types.RoleTags{}},
		},
	}
	if err := store.Set(ctx, guildID, original); err != nil {
		t.Fatalf("Set error: %v", err)
	}

	// Mutate caller input after Set.
	original.Features[0] = "MUTATED"
	original.Roles[0].Name = "Hacked"

	got, ok, err := store.Get(ctx, guildID)
	if err != nil || !ok {
		t.Fatalf("Get = (%v, %v), want ok", ok, err)
	}
	if got.Features[0] != "COMMUNITY" {
		t.Fatalf("cached Features[0] mutated via Set input to %q", got.Features[0])
	}
	if got.Roles[0].Name != "Admin" {
		t.Fatalf("cached Roles[0].Name mutated via Set input to %q", got.Roles[0].Name)
	}
}

func TestMemoryStoreNilCloneFuncZeroAlloc(t *testing.T) {
	ctx := context.Background()
	store := NewMemoryStore[snowflake.ID, types.GuildData](Policy[snowflake.ID, types.GuildData]{})
	id := snowflake.ID(1)
	val := types.GuildData{ID: id, Name: "ZeroAlloc"}

	allocs := testing.AllocsPerRun(100, func() {
		_ = store.Set(ctx, id, val)
		got, ok, err := store.Get(ctx, id)
		if err != nil || !ok || got.ID != id {
			t.Fatalf("unexpected Get result: ok=%v err=%v", ok, err)
		}
	})
	if allocs != 0 {
		t.Fatalf("expected 0 allocs with CloneFunc == nil, got %v", allocs)
	}
}
