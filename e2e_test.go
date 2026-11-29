//go:build e2e

package discord_test

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/discordgox/discordgox"
	"github.com/discordgox/discordgox/bitfield"
	"github.com/discordgox/discordgox/builders"
	"github.com/discordgox/discordgox/cache"
	"github.com/discordgox/discordgox/snowflake"
	"github.com/discordgox/discordgox/types"
)

func TestE2ELiveDiscordLifecycle(t *testing.T) {
	token := os.Getenv("DISCORD_E2E_TOKEN")
	guildRaw := os.Getenv("DISCORD_E2E_GUILD_ID")
	chanRaw := os.Getenv("DISCORD_E2E_CHANNEL_ID")
	if token == "" || guildRaw == "" || chanRaw == "" {
		t.Skip("set DISCORD_E2E_TOKEN, DISCORD_E2E_GUILD_ID, DISCORD_E2E_CHANNEL_ID to run live E2E tests")
	}

	guildID, err := snowflake.Parse(guildRaw)
	if err != nil {
		t.Fatalf("invalid DISCORD_E2E_GUILD_ID: %v", err)
	}
	channelID, err := snowflake.Parse(chanRaw)
	if err != nil {
		t.Fatalf("invalid DISCORD_E2E_CHANNEL_ID: %v", err)
	}

	func() {
		presence := builders.NewPresence().
			SetStatus(types.PresenceStatusOnline).
			AddActivities(builders.NewCustomStatus("discord.go v1.0.0 E2E")).
			Build()

		client, err := discord.New(token,
			discord.WithCacheConfig(cache.WithSafeClones(cache.DefaultConfig())),
			discord.WithIntents(bitfield.IntentGuilds|bitfield.IntentGuildMessages),
			discord.WithPresence(presence),
		)
		if err != nil {
			t.Fatalf("discord.New: %v", err)
		}
		defer func() { _ = client.Close(context.Background()) }()

		readyCh := make(chan string, 1)
		client.OnReady(func(ev *discord.ReadyEvent) {
			name := ""
			if ev.User != nil {
				name = ev.User.Username()
			}
			select {
			case readyCh <- name:
			default:
			}
		})

		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()

		if err := client.Connect(ctx); err != nil {
			t.Fatalf("Connect: %v", err)
		}

		select {
		case user := <-readyCh:
			t.Logf("E2E Ready as %s", user)
		case <-ctx.Done():
			t.Fatalf("timed out waiting for READY")
		}

		me, err := client.REST.GetCurrentUser(ctx)
		if err != nil || me.ID == 0 {
			t.Fatalf("GetCurrentUser = (%v, %v)", me, err)
		}

		guild, err := client.Guilds.Fetch(ctx, guildID)
		if err != nil {
			t.Fatalf("Guilds.Fetch: %v", err)
		}
		if _, err := guild.Roles().FetchAll(ctx); err != nil {
			t.Fatalf("Roles.FetchAll: %v", err)
		}
		if _, err := guild.Channels().FetchAll(ctx); err != nil {
			t.Fatalf("Channels.FetchAll: %v", err)
		}

		ch, err := client.Channels.Fetch(ctx, channelID)
		if err != nil {
			t.Fatalf("Channels.Fetch: %v", err)
		}

		msgPayload := builders.NewMessage().
			SetContent("discord.go E2E smoke test").
			AddEmbeds(builders.NewEmbed().
				SetTitle("discord.go E2E").
				SetDescription("Automated live verification").
				SetColor(0x000000))

		sent, err := ch.Messages().SendBuilder(ctx, msgPayload)
		if err != nil {
			t.Fatalf("Messages.SendBuilder: %v", err)
		}
		defer func() { _ = sent.Delete(context.Background()) }()

		if _, err := sent.EditContent(ctx, "discord.go E2E edited"); err != nil {
			t.Fatalf("EditContent: %v", err)
		}
		if err := sent.React(ctx, "👍"); err != nil {
			t.Fatalf("React: %v", err)
		}
		if err := sent.Unreact(ctx, "👍"); err != nil {
			t.Fatalf("Unreact: %v", err)
		}
		if err := sent.Pin(ctx); err != nil {
			t.Fatalf("Pin: %v", err)
		}
		if err := sent.Unpin(ctx); err != nil {
			t.Fatalf("Unpin: %v", err)
		}

		if err := client.Close(context.Background()); err != nil {
			t.Fatalf("Client.Close: %v", err)
		}
	}()

	assertNoLibraryGoroutineLeaks(t)
}
