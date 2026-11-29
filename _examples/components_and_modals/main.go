package main

import (
	"context"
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

func buildStatusCard(service, updatedAt string) *builders.MessageBuilder {
	return builders.NewMessage().
		UseComponentsV2().
		AddComponents(
			builders.NewContainer().
				SetAccentColor(0x5865F2).
				AddTextDisplay(
					builders.NewTextDisplay(fmt.Sprintf("## Service Status (%s)\nAll systems operational.\nLast checked: `%s`", service, updatedAt)),
				).
				AddSeparator(
					builders.NewSeparator().SetDivider(true).SetSpacing(types.SeparatorSpacingSmall),
				).
				AddActionRow(
					builders.NewActionRow(
						builders.NewSuccessButton("status:refresh:"+service, "Refresh"),
					),
				),
		)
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
	r.OnError(func(c *discord.InteractionContext, err error) {
		logger.Error("interaction error", "command", c.CommandName(), "custom_id", c.CustomID(), "error", err)
		if c != nil && !c.IsAcknowledged() {
			_, _ = c.ReplyContent(c.Context(), "Action failed: "+err.Error(), true)
		}
	})

	r.MustCommand(
		builders.NewSlashCommand("panel", "Send interactive buttons and a select menu"),
		func(c *discord.InteractionContext) error {
			mb := builders.NewMessage().
				SetContent("Choose an action below.").
				AddActionRow(
					builders.NewActionRow(
						builders.NewPrimaryButton("feedback:open:general", "Open Feedback"),
						builders.NewDangerButton("ticket:close:42", "Close Ticket #42"),
					),
				).
				AddActionRow(
					builders.NewActionRow(
						builders.NewStringSelectMenu("ticket:priority:42").
							SetPlaceholder("Set ticket priority").
							AddOption("Low", "low", "Non-urgent request", false).
							AddOption("Normal", "normal", "Standard priority", true).
							AddOption("High", "high", "Urgent issue", false),
					),
				)
			_, err := c.ReplyBuilder(c.Context(), mb, false, false)
			return err
		},
	)

	r.MustCommand(
		builders.NewSlashCommand("card", "Send a Components v2 status card"),
		func(c *discord.InteractionContext) error {
			card := buildStatusCard("api", time.Now().UTC().Format(time.RFC3339))
			_, err := c.ReplyBuilder(c.Context(), card, false, false)
			return err
		},
	)

	r.MustButton("ticket:close:{id}", func(c *discord.InteractionContext) error {
		id := c.Params.Value("id")
		userMention := "someone"
		if u := c.User(); u != nil {
			userMention = u.Mention()
		}

		updated := builders.NewMessage().
			SetContentf("Ticket #%s closed by %s.", id, userMention).
			AddActionRow(
				builders.NewActionRow(
					builders.NewDangerButton("ticket:close:"+id, "Closed").SetDisabled(true),
				),
			)
		_, err := c.UpdateBuilder(c.Context(), updated, false)
		return err
	})

	r.MustSelectMenu("ticket:priority:{id}", func(c *discord.InteractionContext) error {
		id := c.Params.Value("id")
		vals := strings.Join(c.Values(), ", ")
		_, err := c.ReplyContent(c.Context(), fmt.Sprintf("Ticket #%s priority set to %s.", id, vals), true)
		return err
	})

	r.MustButton("status:refresh:{service}", func(c *discord.InteractionContext) error {
		service := c.Params.Value("service")
		card := buildStatusCard(service, time.Now().UTC().Format(time.RFC3339))
		_, err := c.UpdateBuilder(c.Context(), card, false)
		return err
	})

	r.MustButton("feedback:open:{topic}", func(c *discord.InteractionContext) error {
		topic := c.Params.Value("topic")
		modal := builders.NewModal("feedback:submit:"+topic, "Send Feedback").
			AddActionRow(
				builders.NewActionRow(
					builders.NewTextInput("summary", types.TextInputStyleShort).
						SetLabel("Summary").
						SetRequired(true),
				),
			).
			AddActionRow(
				builders.NewActionRow(
					builders.NewTextInput("details", types.TextInputStyleParagraph).
						SetLabel("Details").
						SetRequired(false),
				),
			)
		return c.ShowModal(c.Context(), modal)
	})

	r.MustModal("feedback:submit:{topic}", func(c *discord.InteractionContext) error {
		topic := c.Params.Value("topic")
		summary, _ := c.ModalValue("summary")
		details, _ := c.ModalValue("details")
		if details == "" {
			details = "(none)"
		}
		_, err := c.ReplyContent(
			c.Context(),
			fmt.Sprintf("Feedback received for `%s`\nSummary: %s\nDetails: %s", topic, summary, details),
			true,
		)
		return err
	})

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
