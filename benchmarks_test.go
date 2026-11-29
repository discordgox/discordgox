package discord_test

import (
	"context"
	"crypto/rand"
	jsonv2 "encoding/json/v2"
	"testing"
	"time"

	"github.com/discordgox/discord.go"
	"github.com/discordgox/discord.go/bitfield"
	"github.com/discordgox/discord.go/builders"
	"github.com/discordgox/discord.go/cache"
	"github.com/discordgox/discord.go/option"
	"github.com/discordgox/discord.go/router"
	"github.com/discordgox/discord.go/snowflake"
	"github.com/discordgox/discord.go/types"
	"github.com/discordgox/discord.go/voice"
)

func BenchmarkSnowflakeParse(b *testing.B) {
	b.ReportAllocs()
	for b.Loop() {
		id, err := snowflake.Parse("81384788765712384")
		if err != nil || id == 0 {
			b.Fatal(err)
		}
	}
}

func BenchmarkJSONv2MessageRoundTrip(b *testing.B) {
	raw := []byte(`{
		"id": "123456789012345678",
		"channel_id": "223456789012345678",
		"guild_id": "323456789012345678",
		"content": "benchmark payload",
		"timestamp": "2026-01-01T00:00:00Z",
		"tts": false,
		"mention_everyone": false,
		"pinned": false,
		"type": 0,
		"author": {"id": "423456789012345678", "username": "alice", "discriminator": "0"},
		"embeds": [{"title": "Status", "color": 0}],
		"components": [{"type": 1, "components": [{"type": 2, "style": 1, "label": "Click", "custom_id": "btn:1"}]}]
	}`)

	b.ReportAllocs()
	for b.Loop() {
		var msg types.MessageData
		if err := jsonv2.Unmarshal(raw, &msg); err != nil {
			b.Fatal(err)
		}
		out, err := jsonv2.Marshal(msg)
		if err != nil || len(out) == 0 {
			b.Fatal(err)
		}
	}
}

func BenchmarkRouterCustomIDMatch(b *testing.B) {
	m := router.NewMatcher[int]()
	m.MustAdd("ticket:close", 1)
	m.MustAdd("ticket:close:{id}", 2)
	m.MustAdd("tickets/:guild/:id/claim", 3)
	m.MustAdd("role:{rest...}", 4)

	b.ReportAllocs()
	for b.Loop() {
		h, params, ok := m.Match("ticket:close:987654321012345678")
		if !ok || h != 2 || params.Value("id") == "" {
			b.Fatal("unexpected match failure")
		}
	}
}

func BenchmarkVoiceAES256GCMSealRTP(b *testing.B) {
	key := make([]byte, 32)
	if _, err := rand.Read(key); err != nil {
		b.Fatal(err)
	}
	cipher, err := voice.NewAES256GCMRTPCipher(key)
	if err != nil {
		b.Fatal(err)
	}

	hdr := voice.NewOpusRTPHeader(10, 9600, 4444).Encode()
	opus := make([]byte, 160) // typical 20ms stereo Opus frame
	dst := make([]byte, 0, 256)
	var nonce uint32

	b.ReportAllocs()
	for b.Loop() {
		nonce++
		var err error
		dst, err = cipher.SealRTP(dst[:0], hdr, opus, nonce)
		if err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkMessageBuilderBuild(b *testing.B) {
	ts := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	b.ReportAllocs()
	for b.Loop() {
		embed := builders.NewEmbed().
			SetTitle("Build Status").
			SetColor(0x000000).
			SetTimestamp(ts).
			AddField("State", "Green", true)

		msg := builders.NewMessage().
			SetContent("deploy finished").
			AddEmbeds(embed).
			AddActionRow(builders.NewActionRow().AddComponents(
				builders.NewSuccessButton("ok", "Acknowledge"),
			))

		params, err := msg.Build()
		if err != nil || params.Content != option.Some("deploy finished") {
			b.Fatal(err)
		}
	}
}

func BenchmarkMemberPermissionsMultiGuild(b *testing.B) {
	c, err := discord.New("Bot bench")
	if err != nil {
		b.Fatal(err)
	}
	ctx := context.Background()
	const numGuilds = 500
	const rolesPerGuild = 10

	for g := range numGuilds {
		gid := snowflake.ID(1000 + g)
		_ = c.State.Guilds.Set(ctx, gid, types.GuildData{ID: gid, OwnerID: 1})
		for r := range rolesPerGuild {
			rid := snowflake.ID(100000 + g*rolesPerGuild + r)
			_ = c.State.Roles.Set(ctx, cache.CompositeKey{ScopeID: gid, EntityID: rid}, types.RoleData{
				ID:          rid,
				Permissions: bitfield.PermissionSendMessages,
			})
		}
	}

	target := &discord.Member{
		Client: c,
		Data: types.MemberData{
			GuildID: 1250,
			User:    &types.UserData{ID: 999999, Username: "bench"},
			Roles:   []snowflake.ID{100000 + 250*rolesPerGuild + 1},
		},
	}

	b.ResetTimer()
	b.ReportAllocs()
	for b.Loop() {
		perms, err := target.Permissions(ctx)
		if err != nil || !perms.Has(bitfield.PermissionSendMessages) {
			b.Fatalf("Permissions = (%v, %v)", perms, err)
		}
	}
}
