package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/discordgox/discordgox"
	"github.com/discordgox/discordgox/bitfield"
	"github.com/discordgox/discordgox/builders"
	"github.com/discordgox/discordgox/types"
)

var guideTopics = []struct {
	Name        string
	Description string
}{
	{Name: "getting-started", Description: "Client setup, intents, and graceful shutdown"},
	{Name: "gateway-and-events", Description: "Typed On/Once listeners and before/after snapshots"},
	{Name: "slash-commands", Description: "Router, subcommands, autocomplete, and command syncing"},
	{Name: "components-and-modals", Description: "Buttons, select menus, Components v2, and modals"},
	{Name: "rest-and-pagination", Description: "Rate limits, RequestOption, multipart uploads, iter.Seq2"},
	{Name: "cache-and-submanagers", Description: "MemoryStore policies, WithSafeClones, and live sub-managers"},
}

func main() {
	token := strings.TrimSpace(os.Getenv("DISCORD_TOKEN"))
	if token == "" {
		fmt.Fprintln(os.Stderr, "DISCORD_TOKEN is required")
		os.Exit(1)
	}

	var guildID discord.Snowflake
	if rawGuild := strings.TrimSpace(os.Getenv("GUILD_ID")); rawGuild != "" {
		id, err := discord.ParseSnowflake(rawGuild)
		if err != nil {
			fmt.Fprintf(os.Stderr, "invalid GUILD_ID %q: %v\n", rawGuild, err)
			os.Exit(1)
		}
		guildID = id
	}

	logger := slog.New(slog.NewTextHandler(os.Stderr, nil))

	client, err := discord.New(
		token,
		discord.WithIntents(bitfield.IntentGuilds),
		discord.WithLogger(logger),
	)
	if err != nil {
		logger.Error("failed to initialize client", "error", err)
		os.Exit(1)
	}

	r := client.Router()
	r.Use(discord.CooldownMiddleware(3 * time.Second))
	r.OnError(func(c *discord.InteractionContext, err error) {
		logger.Error("interaction error", "command", c.CommandName(), "error", err)
		if c == nil || c.IsAcknowledged() {
			return
		}

		msg := "Command failed: " + err.Error()
		switch {
		case errors.Is(err, discord.ErrCooldownActive):
			msg = "Please wait before running that command again."
		case errors.Is(err, discord.ErrMissingPermissions):
			msg = "You lack the required permissions for this command."
		}
		_, _ = c.ReplyContent(c.Context(), msg, true)
	})

	r.MustCommand(
		builders.NewSlashCommand("echo", "Repeats the provided text").
			AddOptions(
				builders.StringOption("text", "Text to repeat").SetRequired(true),
				builders.BooleanOption("ephemeral", "Only visible to you"),
			),
		func(c *discord.InteractionContext) error {
			text, _ := c.Options().String("text")
			ephemeral, _ := c.Options().Bool("ephemeral")
			_, err := c.ReplyContent(c.Context(), text, ephemeral)
			return err
		},
	)

	r.MustCommand(
		builders.NewSlashCommand("guide", "Look up a discordgox guide").
			AddOptions(
				builders.StringOption("topic", "Guide topic").SetRequired(true).SetAutocomplete(true),
			),
		func(c *discord.InteractionContext) error {
			topic, _ := c.Options().String("topic")
			for _, t := range guideTopics {
				if t.Name == topic {
					_, err := c.ReplyContent(c.Context(), fmt.Sprintf("**%s**: %s", t.Name, t.Description), true)
					return err
				}
			}
			_, err := c.ReplyContent(c.Context(), fmt.Sprintf("Unknown guide topic: %q", topic), true)
			return err
		},
	)

	r.AutocompleteOption("guide", "topic", func(c *discord.InteractionContext) error {
		_, _, query, _ := c.Options().Focused()
		q := strings.ToLower(strings.TrimSpace(query))

		choices := make([]types.ApplicationCommandOptionChoice, 0, len(guideTopics))
		for _, t := range guideTopics {
			if q == "" || strings.Contains(strings.ToLower(t.Name), q) || strings.Contains(strings.ToLower(t.Description), q) {
				choices = append(choices, types.ApplicationCommandOptionChoice{
					Name:  fmt.Sprintf("%s: %s", t.Name, t.Description),
					Value: t.Name,
				})
			}
		}
		return c.Autocomplete(c.Context(), choices...)
	})

	if err := r.RegisterDefinitions(
		builders.NewSlashCommand("config", "Server configuration").
			AddSubcommand(
				builders.NewSubcommand("status", "Show bot status"),
				builders.NewSubcommand("note", "Post an admin note").
					AddOptions(builders.StringOption("text", "Note body").SetRequired(true)),
			),
	); err != nil {
		logger.Error("failed to register /config definition", "error", err)
		os.Exit(1)
	}

	r.Subcommand("config", "status", func(c *discord.InteractionContext) error {
		reply := fmt.Sprintf("Gateway ping: %s", client.Ping().Round(time.Millisecond))
		_, err := c.ReplyContent(c.Context(), reply, true)
		return err
	})

	r.Subcommand("config", "note",
		discord.RequirePermissionsMiddleware(bitfield.PermissionManageGuild)(
			func(c *discord.InteractionContext) error {
				note, _ := c.Options().String("text")
				_, err := c.ReplyContent(c.Context(), "Admin note saved: "+note, true)
				return err
			},
		),
	)

	r.MustCommand(
		builders.NewUserContextCommand("User Info"),
		func(c *discord.InteractionContext) error {
			targetID, ok := c.TargetID()
			if !ok {
				_, err := c.ReplyContent(c.Context(), "No target user provided.", true)
				return err
			}

			var displayName string
			if c.Data.Data != nil && c.Data.Data.Resolved != nil {
				if u, exists := c.Data.Data.Resolved.Users[targetID]; exists {
					displayName = u.DisplayName()
				}
			}
			if displayName == "" {
				fetched, err := c.Client.Users.Fetch(c.Context(), targetID)
				if err != nil {
					return err
				}
				displayName = fetched.DisplayName()
			}

			info := fmt.Sprintf(
				"User: %s\nID: `%s`\nCreated: `%s`",
				displayName,
				targetID,
				targetID.CreatedAt().UTC().Format(time.RFC3339),
			)
			_, err := c.ReplyContent(c.Context(), info, true)
			return err
		},
	)

	discord.Once(client, func(ev *discord.ReadyEvent) {
		syncCtx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()

		var (
			synced []types.ApplicationCommandData
			err    error
		)
		if guildID != 0 {
			synced, err = r.SmartSyncGuild(syncCtx, ev.ApplicationID, guildID)
		} else {
			synced, err = r.SmartSyncGlobal(syncCtx, ev.ApplicationID)
		}
		if err != nil {
			logger.Error("failed to sync application commands", "error", err)
			return
		}
		logger.Info("application commands ready", "count", len(synced), "guild_id", guildID)
	})

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	if err := client.Start(ctx); err != nil {
		logger.Error("client stopped with error", "error", err)
		os.Exit(1)
	}
}
