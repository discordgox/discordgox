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

	"github.com/discordgox/discordgox/oauth2"
	"github.com/discordgox/discordgox/rest"
	"github.com/discordgox/discordgox/snowflake"
	"github.com/discordgox/discordgox/types"
)

func main() {
	rawClientID := strings.TrimSpace(os.Getenv("DISCORD_CLIENT_ID"))
	if rawClientID == "" {
		fmt.Fprintln(os.Stderr, "DISCORD_CLIENT_ID is required")
		os.Exit(1)
	}
	clientID, err := snowflake.Parse(rawClientID)
	if err != nil {
		fmt.Fprintf(os.Stderr, "invalid DISCORD_CLIENT_ID %q: %v\n", rawClientID, err)
		os.Exit(1)
	}

	clientSecret := strings.TrimSpace(os.Getenv("DISCORD_CLIENT_SECRET"))
	redirectURI := strings.TrimSpace(os.Getenv("DISCORD_REDIRECT_URI"))
	if redirectURI == "" {
		fmt.Fprintln(os.Stderr, "DISCORD_REDIRECT_URI is required")
		os.Exit(1)
	}

	addr := strings.TrimSpace(os.Getenv("ADDR"))
	if addr == "" {
		addr = ":8080"
	}

	logger := slog.New(slog.NewTextHandler(os.Stderr, nil))
	if clientSecret == "" {
		logger.Info("DISCORD_CLIENT_SECRET is empty; running in public PKCE mode")
	}

	client, err := oauth2.New(
		clientID,
		clientSecret,
		oauth2.WithRedirectURI(redirectURI),
		oauth2.WithScopes(types.ScopeIdentify, types.ScopeGuilds),
		oauth2.WithTokenStore(oauth2.NewMemoryTokenStore(1000)),
		oauth2.WithLogger(logger),
	)
	if err != nil {
		logger.Error("failed to initialize OAuth2 client", "error", err)
		os.Exit(1)
	}

	mux := http.NewServeMux()
	mux.HandleFunc("GET /", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write([]byte(`<!doctype html><a href="/login">Login with Discord</a>`))
	})

	mux.Handle("GET /login", client.LoginHandler(oauth2.AuthURLParams{
		UsePKCE: true,
	}))

	mux.Handle("GET /callback", client.CallbackHandler(oauth2.CallbackHandlerConfig{
		OnSuccess: func(w http.ResponseWriter, r *http.Request, res oauth2.CallbackResult) {
			if res.Token == nil {
				http.Error(w, "missing token in callback result", http.StatusInternalServerError)
				return
			}

			uc := client.ForToken(*res.Token)
			user, err := uc.Me(r.Context())
			if err != nil {
				logger.Error("failed to fetch current user", "error", err)
				http.Error(w, "failed to fetch Discord user profile", http.StatusBadGateway)
				return
			}

			guilds, err := uc.Guilds(r.Context(), rest.GetCurrentUserGuildsParams{})
			if err != nil {
				logger.Error("failed to fetch current user guilds", "user_id", user.ID, "error", err)
				http.Error(w, "failed to fetch Discord guilds", http.StatusBadGateway)
				return
			}

			if err := client.SaveToken(r.Context(), user.ID.String(), *res.Token); err != nil {
				logger.Error("failed to persist token", "user_id", user.ID, "error", err)
				http.Error(w, "failed to store session token", http.StatusInternalServerError)
				return
			}

			w.Header().Set("Content-Type", "text/plain; charset=utf-8")
			fmt.Fprintf(w, "Signed in as %s (%s)\nGuild count: %d\nLookup later at: /me?user_id=%s\n",
				user.Username, user.ID, len(guilds), user.ID)
		},
		OnError: func(w http.ResponseWriter, r *http.Request, err error) {
			logger.Warn("oauth2 callback failed", "error", err)
			if errors.Is(err, oauth2.ErrAccessDenied) {
				http.Error(w, "Authorization canceled by user", http.StatusBadRequest)
				return
			}
			http.Error(w, "OAuth2 authentication failed", http.StatusBadRequest)
		},
	}))

	mux.HandleFunc("GET /me", func(w http.ResponseWriter, r *http.Request) {
		userID := strings.TrimSpace(r.URL.Query().Get("user_id"))
		if userID == "" {
			http.Error(w, "user_id query parameter is required", http.StatusBadRequest)
			return
		}

		// TokenFor automatically refreshes expired tokens once per key under concurrency.
		tok, err := client.TokenFor(r.Context(), userID)
		if err != nil {
			status := http.StatusInternalServerError
			if errors.Is(err, oauth2.ErrTokenNotFound) {
				status = http.StatusNotFound
			}
			http.Error(w, err.Error(), status)
			return
		}

		user, err := client.ForToken(tok).Me(r.Context())
		if err != nil {
			http.Error(w, "failed to query Discord API", http.StatusBadGateway)
			return
		}

		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		fmt.Fprintf(w, "User: %s (%s)\nToken expires at: %s\n",
			user.Username, user.ID, tok.ExpiresAt.Format(time.RFC3339))
	})

	srv := &http.Server{
		Addr:              addr,
		Handler:           mux,
		ReadHeaderTimeout: 5 * time.Second,
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	go func() {
		logger.Info("listening for Discord OAuth2 callbacks", "addr", addr, "redirect_uri", redirectURI)
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			logger.Error("HTTP server stopped unexpectedly", "error", err)
			stop()
		}
	}()

	<-ctx.Done()
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := srv.Shutdown(shutdownCtx); err != nil {
		logger.Error("graceful HTTP shutdown error", "error", err)
	}
}
