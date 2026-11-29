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
)

func main() {
	token := strings.TrimSpace(os.Getenv("DISCORD_TOKEN"))
	if token == "" {
		fmt.Fprintln(os.Stderr, "DISCORD_TOKEN is required")
		os.Exit(1)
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

	discord.On(client, func(ev *discord.ReadyEvent) {
		var username string
		if ev.User != nil {
			username = ev.User.Username()
		}
		logger.Info("gateway ready",
			"user", username,
			"shard_id", ev.ShardID,
			"guilds", len(ev.Guilds),
		)
	})

	discord.On(client, func(ev *discord.MessageCreateEvent) {
		if ev == nil || ev.Message == nil {
			return
		}
		author := ev.Author()
		if author == nil || author.Bot() {
			return
		}
		if strings.TrimSpace(ev.Content()) != "!ping" {
			return
		}

		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()

		reply := fmt.Sprintf("Pong! Gateway ping: %s", client.Ping().Round(time.Millisecond))
		if _, err := ev.ReplyContent(ctx, reply); err != nil {
			logger.Error("failed to reply to !ping", "channel_id", ev.ChannelID(), "error", err)
		}
	})

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	if err := client.Start(ctx); err != nil {
		logger.Error("client stopped with error", "error", err)
		os.Exit(1)
	}
}
