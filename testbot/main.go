// Package main runs an interactive Discord bot and live integration suite for discord.go.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	discord "github.com/discordgox/discord.go"
	"github.com/discordgox/discord.go/bitfield"
	"github.com/discordgox/discord.go/builders"
	"github.com/discordgox/discord.go/cache"
	"github.com/discordgox/discord.go/gateway"
	"github.com/discordgox/discord.go/rest"
	"github.com/discordgox/discord.go/types"
)

func buildClient(cfg BotConfig, tel *BotTelemetry, logger *slog.Logger) (*discord.Client, error) {
	if tel == nil {
		tel = NewBotTelemetry()
	}
	if logger == nil {
		logger = slog.New(slog.DiscardHandler)
	}

	intents := bitfield.IntentsNonPrivileged
	if cfg.PrivilegedIntents {
		intents |= bitfield.IntentsPrivileged
	}

	sessionStore := NewLoggingSessionStore(logger)

	client, err := discord.New(
		cfg.Token,
		discord.WithIntents(intents),
		discord.WithCompression(gateway.CompressionZstdStream),
		discord.WithPresence(
			builders.NewPresence().
				SetStatus(types.PresenceStatusOnline).
				AddActivities(builders.NewWatchingActivity("discord.go v1.0.0 testleri")).
				Build(),
		),
		discord.WithCacheConfig(cache.WithSafeClones(cache.DefaultConfig())),
		discord.WithSweeper(cache.SweeperConfig{
			Interval:        2 * time.Minute,
			MessageLifetime: 15 * time.Minute,
			OnSweep:         tel.RecordSweep,
		}),
		discord.WithPartials(discord.PartialsAll),
		discord.WithOrderedChannelEvents(8),
		discord.WithOrderedChannelQueueSize(256),
		discord.WithOrderedChannelOverflow(discord.OrderedOverflowAsync),
		discord.WithSessionStore(sessionStore),
		discord.WithMetrics(tel.Recorder()),
		discord.WithLogger(logger),
		discord.WithPanicHandler(func(event any, recovered any, stack []byte) {
			tel.RecordPanic()
			logger.Error("Event handler panic yakalandi (izole edildi)",
				"event", fmt.Sprintf("%T", event),
				"panic", recovered,
				"stack", string(stack),
			)
		}),
		discord.WithRESTOptions(
			rest.WithMaxRetryAfter(60*time.Second),
			rest.WithOnRateLimit(func(info rest.RateLimitInfo) {
				logger.Warn("REST rate limit hit",
					"route", info.BucketRoute,
					"global", info.Global,
					"retry_after", info.RetryAfter,
				)
			}),
		),
	)
	if err != nil {
		return nil, err
	}

	r := client.Router()
	registerEvents(client, cfg, tel, logger)
	registerCoreRoutes(r, client, cfg, tel, logger)
	registerInteractiveRoutes(r, client, tel, logger)
	registerManagementRoutes(r, client, logger)

	discord.Once(client, func(_ *discord.ReadyEvent) {
		go func() {
			syncCtx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer cancel()

			if cfg.GuildID != 0 {
				cmds, err := r.SmartSyncGuild(syncCtx, 0, cfg.GuildID)
				if err != nil {
					logger.Error("SmartSyncGuild basarisiz", "guild_id", cfg.GuildID, "err", err)
					return
				}
				logger.Info("Komutlar sunucuya senkronize edildi (SmartSyncGuild)", "guild_id", cfg.GuildID, "count", len(cmds))
				return
			}

			cmds, err := r.SmartSyncGlobal(syncCtx, 0)
			if err != nil {
				logger.Error("SmartSyncGlobal basarisiz", "err", err)
				return
			}
			logger.Info("Komutlar global olarak senkronize edildi (SmartSyncGlobal)", "count", len(cmds))
		}()
	})

	return client, nil
}

func main() {
	stressMode := flag.Bool("stress", false, "Canli stres ve dayaniklilik test paketini calistir")
	flag.Parse()

	cfg, err := loadConfig(".env")
	if err != nil {
		fmt.Fprintf(os.Stderr, "Yapilandirma hatasi: %v\n", err)
		os.Exit(1)
	}

	logger := slog.New(slog.NewTextHandler(os.Stdout, &slog.HandlerOptions{
		Level: cfg.LogLevel,
	}))

	sigCtx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	if *stressMode {
		if err := runStressSuite(sigCtx, cfg, logger); err != nil {
			logger.Error("Canli stres testi basarisiz", "err", err)
			os.Exit(1)
		}
		return
	}

	tel := NewBotTelemetry()

	client, err := buildClient(cfg, tel, logger)
	if err != nil {
		logger.Error("Client baslatilamadi", "err", err)
		os.Exit(1)
	}

	if cfg.WebhookPublicKey != "" && cfg.WebhookAddr != "" {
		wh, err := client.WebhookHandler(cfg.WebhookPublicKey)
		if err != nil {
			logger.Error("WebhookHandler olusturulamadi", "err", err)
			os.Exit(1)
		}
		mux := http.NewServeMux()
		mux.Handle("/interactions", wh)
		srv := &http.Server{
			Addr:              cfg.WebhookAddr,
			Handler:           mux,
			ReadHeaderTimeout: 10 * time.Second,
		}
		go func() {
			logger.Info("Ed25519 Webhook sunucusu dinleniyor", "addr", cfg.WebhookAddr, "path", "/interactions")
			if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
				logger.Error("Webhook HTTP sunucusu hatasi", "err", err)
			}
		}()
		go func() {
			<-sigCtx.Done()
			shutCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			_ = srv.Shutdown(shutCtx)
		}()
	}

	logger.Info("discord.go bagimsiz test botu baslatiliyor...",
		"privileged_intents", cfg.PrivilegedIntents,
		"guild_id", cfg.GuildID,
		"log_channel_id", cfg.LogChannelID,
		"registered_commands", len(client.Router().Definitions()),
	)

	if err := client.Start(sigCtx); err != nil && !errors.Is(err, context.Canceled) {
		logger.Error("Bot hata ile durdu", "err", err)
		os.Exit(1)
	}
	logger.Info("Bot temiz bir sekilde kapatildi.")
}
