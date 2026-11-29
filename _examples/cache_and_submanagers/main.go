package main

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"strings"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/discordgox/discordgox"
	"github.com/discordgox/discordgox/bitfield"
	"github.com/discordgox/discordgox/builders"
	"github.com/discordgox/discordgox/cache"
	"github.com/discordgox/discordgox/metrics"
	"github.com/discordgox/discordgox/types"
)

func main() {
	token := strings.TrimSpace(os.Getenv("DISCORD_TOKEN"))
	if token == "" {
		fmt.Fprintln(os.Stderr, "DISCORD_TOKEN is required")
		os.Exit(1)
	}

	logger := slog.New(slog.NewTextHandler(os.Stderr, nil))

	cfg := cache.WithSafeClones(cache.DefaultConfig())
	cfg.Messages.Policy.MaxSize = 2_000
	cfg.Messages.Policy.TTL = 15 * time.Minute

	var cacheHits, cacheMisses, restRequests atomic.Int64
	recorder := &metrics.Funcs{
		CacheAccess: func(_ string, hit bool) {
			if hit {
				cacheHits.Add(1)
			} else {
				cacheMisses.Add(1)
			}
		},
		GatewayHeartbeat: func(shardID int, latency time.Duration) {
			logger.Debug("gateway heartbeat", "shard_id", shardID, "latency", latency)
		},
		RESTRequest: func(method, route string, status int, duration time.Duration) {
			restRequests.Add(1)
			logger.Debug("rest request", "method", method, "route", route, "status", status, "duration", duration)
		},
	}

	presence := builders.NewPresence().
		SetStatus(types.PresenceStatusOnline).
		AddActivities(builders.NewWatchingActivity("cache state")).
		Build()

	client, err := discord.New(
		token,
		discord.WithIntents(bitfield.IntentGuilds|bitfield.IntentGuildMessages|bitfield.IntentMessageContent),
		discord.WithCacheConfig(cfg),
		discord.WithSweeper(cache.SweeperConfig{
			Interval:        5 * time.Minute,
			MessageLifetime: 15 * time.Minute,
			OnSweep: func(rep cache.SweepReport) {
				logger.Info("cache sweep complete", "evicted_total", rep.Total, "evicted_messages", rep.Messages)
			},
		}),
		discord.WithMetrics(recorder),
		discord.WithPresence(presence),
		discord.WithLogger(logger),
	)
	if err != nil {
		logger.Error("failed to initialize client", "error", err)
		os.Exit(1)
	}

	discord.On(client, func(ev *discord.GuildCreateEvent) {
		ctx := context.Background()
		channels, _ := ev.Channels().CacheAll(ctx)
		roles, _ := ev.Roles().CacheAll(ctx)
		members, _ := ev.Members().CacheAll(ctx)

		logger.Info("guild cached",
			"guild_id", ev.ID(),
			"name", ev.Name(),
			"channels", len(channels),
			"roles", len(roles),
			"members", len(members),
		)
	})

	discord.On(client, func(ev *discord.MessageUpdateEvent) {
		if ev.After == nil {
			return
		}
		if ev.Before != nil && ev.Before.Content() != ev.After.Content() {
			logger.Info("cached message edited",
				"channel_id", ev.After.ChannelID(),
				"message_id", ev.After.ID(),
				"before_len", len(ev.Before.Content()),
				"after_len", len(ev.After.Content()),
			)
		}
	})

	discord.On(client, func(ev *discord.MessageCreateEvent) {
		if ev == nil || ev.Message == nil {
			return
		}
		author := ev.Author()
		if author == nil || author.Bot() {
			return
		}
		if strings.TrimSpace(ev.Content()) != "!cacheinfo" {
			return
		}

		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()

		guilds, _ := client.Guilds.CacheAll(ctx)
		guildSummary := "DM channel"
		if g, err := ev.Guild(ctx); err == nil && g != nil {
			channels, _ := g.Channels().CacheAll(ctx)
			roles, _ := g.Roles().CacheAll(ctx)
			guildSummary = fmt.Sprintf("Guild `%s`: %d cached channels, %d cached roles", g.Name(), len(channels), len(roles))
		}

		reply := fmt.Sprintf(
			"Cached guilds: %d\n%s\nMetrics: cache hits=%d, cache misses=%d, REST requests=%d",
			len(guilds),
			guildSummary,
			cacheHits.Load(),
			cacheMisses.Load(),
			restRequests.Load(),
		)
		if _, err := ev.ReplyContent(ctx, reply); err != nil {
			logger.Error("failed to reply to !cacheinfo", "error", err)
		}
	})

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	if err := client.Start(ctx); err != nil {
		logger.Error("client stopped with error", "error", err)
		os.Exit(1)
	}
}
