package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/discordgox/discordgox"
	"github.com/discordgox/discordgox/builders"
)

func main() {
	publicKey := strings.TrimSpace(os.Getenv("DISCORD_PUBLIC_KEY"))
	if publicKey == "" {
		fmt.Fprintln(os.Stderr, "DISCORD_PUBLIC_KEY is required")
		os.Exit(1)
	}

	token := strings.TrimSpace(os.Getenv("DISCORD_TOKEN"))
	addr := strings.TrimSpace(os.Getenv("ADDR"))
	if addr == "" {
		addr = ":8080"
	}

	logger := slog.New(slog.NewTextHandler(os.Stderr, nil))
	opts := []discord.ClientOption{
		discord.WithLogger(logger),
	}

	if rawAppID := strings.TrimSpace(os.Getenv("DISCORD_APP_ID")); rawAppID != "" {
		appID, err := discord.ParseSnowflake(rawAppID)
		if err != nil {
			fmt.Fprintf(os.Stderr, "invalid DISCORD_APP_ID %q: %v\n", rawAppID, err)
			os.Exit(1)
		}
		opts = append(opts, discord.WithApplicationID(appID))
	}

	client, err := discord.New(token, opts...)
	if err != nil {
		logger.Error("failed to initialize client", "error", err)
		os.Exit(1)
	}

	r := client.Router()
	r.OnError(func(c *discord.InteractionContext, err error) {
		logger.Error("webhook interaction error", "command", c.CommandName(), "custom_id", c.CustomID(), "error", err)
	})

	r.MustCommand(
		builders.NewSlashCommand("ping", "Check HTTP interaction webhook responsiveness"),
		func(c *discord.InteractionContext) error {
			msg := builders.NewMessage().
				SetContent("Pong over Ed25519 HTTP webhook.").
				AddActionRow(
					builders.NewActionRow(
						builders.NewPrimaryButton("webhook:ping", "Ping Again"),
					),
				)
			_, err := c.ReplyBuilder(c.Context(), msg, false, false)
			return err
		},
	)

	r.MustButton("webhook:ping", func(c *discord.InteractionContext) error {
		msg := builders.NewMessage().
			SetContentf("Pong again at `%s`.", time.Now().UTC().Format(time.RFC3339)).
			AddActionRow(
				builders.NewActionRow(
					builders.NewPrimaryButton("webhook:ping", "Ping Again"),
				),
			)
		_, err := c.UpdateBuilder(c.Context(), msg, false)
		return err
	})

	handler, err := client.WebhookHandler(publicKey)
	if err != nil {
		logger.Error("failed to initialize webhook handler", "error", err)
		os.Exit(1)
	}

	mux := http.NewServeMux()
	mux.Handle("POST /interactions", handler)

	srv := &http.Server{
		Addr:              addr,
		Handler:           mux,
		ReadHeaderTimeout: 5 * time.Second,
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	go func() {
		<-ctx.Done()
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if err := srv.Shutdown(shutdownCtx); err != nil {
			logger.Error("http server shutdown error", "error", err)
		}
	}()

	logger.Info("listening for Discord webhook interactions", "addr", addr, "path", "/interactions")
	if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		logger.Error("http server failed", "error", err)
		os.Exit(1)
	}
}
