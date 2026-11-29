package main

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/discordgox/discordgox"
	"github.com/discordgox/discordgox/bitfield"
	"github.com/discordgox/discordgox/gateway"
)

func main() {
	token := strings.TrimSpace(os.Getenv("DISCORD_TOKEN"))
	if token == "" {
		fmt.Fprintln(os.Stderr, "DISCORD_TOKEN is required")
		os.Exit(1)
	}

	var shardCount int
	if rawCount := strings.TrimSpace(os.Getenv("SHARD_COUNT")); rawCount != "" {
		n, err := strconv.Atoi(rawCount)
		if err != nil || n < 0 {
			fmt.Fprintf(os.Stderr, "invalid SHARD_COUNT %q\n", rawCount)
			os.Exit(1)
		}
		shardCount = n
	}

	var shardIDs []int
	if rawIDs := strings.TrimSpace(os.Getenv("SHARD_IDS")); rawIDs != "" {
		for _, part := range strings.Split(rawIDs, ",") {
			part = strings.TrimSpace(part)
			if part == "" {
				continue
			}
			id, err := strconv.Atoi(part)
			if err != nil || id < 0 {
				fmt.Fprintf(os.Stderr, "invalid SHARD_IDS element %q\n", part)
				os.Exit(1)
			}
			shardIDs = append(shardIDs, id)
		}
	}

	logger := slog.New(slog.NewTextHandler(os.Stderr, nil))

	// Replace NewMemorySessionStore with a Redis or file-backed gateway.SessionStore
	// to resume sessions across process restarts.
	store := gateway.NewMemorySessionStore()

	opts := []discord.ClientOption{
		discord.WithIntents(bitfield.IntentsNonPrivileged),
		discord.WithShardCount(shardCount),
		discord.WithCompression(gateway.CompressionZstdStream),
		discord.WithSessionStore(store),
		discord.WithOrderedChannelEvents(8),
		discord.WithLogger(logger),
	}
	if len(shardIDs) > 0 {
		opts = append(opts, discord.WithShardIDs(shardIDs...))
	}

	client, err := discord.New(token, opts...)
	if err != nil {
		logger.Error("failed to initialize client", "error", err)
		os.Exit(1)
	}

	discord.On(client, func(ev *discord.ReadyEvent) {
		logger.Info("shard ready",
			"shard_id", ev.ShardID,
			"shard", ev.Shard,
			"guilds", len(ev.Guilds),
			"session_id", ev.SessionID,
		)
	})

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	if err := client.Connect(ctx); err != nil {
		logger.Error("failed to connect shards", "error", err)
		os.Exit(1)
	}

	<-ctx.Done()

	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	// CloseResumable keeps shard session state in SessionStore instead of invalidating it.
	if err := client.CloseResumable(shutdownCtx); err != nil {
		logger.Error("resumable shutdown error", "error", err)
		os.Exit(1)
	}
}
