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
	"github.com/discordgox/discordgox/collectors"
	"github.com/discordgox/discordgox/option"
	"github.com/discordgox/discordgox/rest"
)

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
		discord.WithIntents(bitfield.IntentGuilds|bitfield.IntentGuildMessages|bitfield.IntentMessageContent),
		discord.WithLogger(logger),
	)
	if err != nil {
		logger.Error("failed to initialize client", "error", err)
		os.Exit(1)
	}

	r := client.Router()
	r.OnError(func(c *discord.InteractionContext, err error) {
		logger.Error("interaction error", "command", c.CommandName(), "error", err)
	})

	// Ad-hoc custom_id values ("ad_hoc_confirm", "ad_hoc_cancel") are not registered
	// on Router, so AwaitComponent handles them directly.
	r.MustCommand(
		builders.NewSlashCommand("confirm", "Ask for confirmation with an ad-hoc button collector"),
		func(c *discord.InteractionContext) error {
			invoker := c.User()
			if invoker == nil {
				_, err := c.ReplyContent(c.Context(), "Cannot identify invoking user.", true)
				return err
			}
			invokerID := invoker.ID()

			msg := builders.NewMessage().
				SetContent("Proceed with this action? You have 30 seconds.").
				AddActionRow(
					builders.NewActionRow(
						builders.NewSuccessButton("ad_hoc_confirm", "Confirm"),
						builders.NewSecondaryButton("ad_hoc_cancel", "Cancel"),
					),
				)

			reply, err := c.ReplyBuilder(c.Context(), msg, false, true)
			if err != nil {
				return err
			}

			waitCtx, cancel := context.WithTimeout(context.Background(), 35*time.Second)
			defer cancel()

			btn, err := reply.AwaitComponent(waitCtx, collectors.Options[*discord.Interaction]{
				Timeout: 30 * time.Second,
				Filter: func(inter *discord.Interaction) bool {
					u := inter.User()
					return u != nil && u.ID() == invokerID &&
						(inter.CustomID() == "ad_hoc_confirm" || inter.CustomID() == "ad_hoc_cancel")
				},
			})
			if err != nil {
				if errors.Is(err, collectors.ErrTimeout) {
					_, editErr := c.EditReplyBuilder(
						context.Background(),
						builders.NewMessage().SetContent("Confirmation timed out.").AddActionRow(
							builders.NewActionRow(
								builders.NewSuccessButton("ad_hoc_confirm", "Confirm").SetDisabled(true),
								builders.NewSecondaryButton("ad_hoc_cancel", "Cancel").SetDisabled(true),
							),
						),
					)
					return editErr
				}
				return err
			}

			statusText := "Action canceled."
			if btn.CustomID() == "ad_hoc_confirm" {
				statusText = "Action confirmed."
			}
			_, err = btn.UpdateBuilder(
				context.Background(),
				builders.NewMessage().SetContent(statusText).AddActionRow(
					builders.NewActionRow(
						builders.NewSuccessButton("ad_hoc_confirm", "Confirm").SetDisabled(true),
						builders.NewSecondaryButton("ad_hoc_cancel", "Cancel").SetDisabled(true),
					),
				),
				false,
			)
			return err
		},
	)

	r.MustCommand(
		builders.NewSlashCommand("collect", "Collect up to 3 messages from the invoking user"),
		func(c *discord.InteractionContext) error {
			invoker := c.User()
			if invoker == nil {
				_, err := c.ReplyContent(c.Context(), "Cannot identify invoking user.", true)
				return err
			}
			invokerID := invoker.ID()

			chID := c.ChannelID()
			ch, ok := client.Channels.Cache(chID)
			if !ok {
				var fetchErr error
				ch, fetchErr = client.Channels.Fetch(c.Context(), chID)
				if fetchErr != nil {
					return fetchErr
				}
			}

			if _, err := c.ReplyContent(c.Context(), "Send up to 3 messages in this channel (30s total, 15s idle).", false); err != nil {
				return err
			}

			collectCtx, cancel := context.WithTimeout(context.Background(), 35*time.Second)
			defer cancel()

			col := ch.CollectMessages(collectCtx, collectors.Options[*discord.MessageCreateEvent]{
				Max:         3,
				Timeout:     30 * time.Second,
				IdleTimeout: 15 * time.Second,
				Filter: func(ev *discord.MessageCreateEvent) bool {
					author := ev.Author()
					return author != nil && !author.Bot() && author.ID() == invokerID
				},
			})

			var collected []string
			for ev := range col.All() {
				collected = append(collected, ev.Content())
			}

			summary := fmt.Sprintf("Collected %d message(s) (reason: %s).", len(collected), col.EndReason())
			if len(collected) > 0 {
				summary += "\n- " + strings.Join(collected, "\n- ")
			}

			_, err := c.FollowUp(context.Background(), rest.CreateMessageParams{
				Content: option.Some(summary),
			}, false)
			return err
		},
	)

	discord.Once(client, func(ev *discord.ReadyEvent) {
		syncCtx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()

		var err error
		if guildID != 0 {
			_, err = r.SmartSyncGuild(syncCtx, ev.ApplicationID, guildID)
		} else {
			_, err = r.SmartSyncGlobal(syncCtx, ev.ApplicationID)
		}
		if err != nil {
			logger.Error("failed to sync application commands", "error", err)
		}
	})

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	if err := client.Start(ctx); err != nil {
		logger.Error("client stopped with error", "error", err)
		os.Exit(1)
	}
}
