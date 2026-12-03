package oauth2

import (
	"context"
	"encoding/base64"
	jsonv2 "encoding/json/v2"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
	"time"

	"github.com/discordgox/discordgox/rest"
	"github.com/discordgox/discordgox/snowflake"
	"github.com/discordgox/discordgox/types"
)

func TestGrantsExchangeCompleteRefreshRevokeAndClientCredentials(t *testing.T) {
	t.Parallel()

	var (
		lastPath string
		lastAuth string
		lastForm url.Values
		nextErr  bool
	)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		lastPath = r.URL.Path
		lastAuth = r.Header.Get("Authorization")
		rawBody, _ := io.ReadAll(r.Body)
		lastForm, _ = url.ParseQuery(string(rawBody))
		w.Header().Set("Content-Type", "application/json")

		if nextErr {
			nextErr = false
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(`{"error":"invalid_grant","error_description":"Invalid \"code\" in request."}`))
			return
		}

		switch r.URL.Path {
		case "/api/v10/oauth2/token":
			switch lastForm.Get("grant_type") {
			case "authorization_code":
				_ = jsonv2.MarshalWrite(w, map[string]any{
					"access_token":  "acc-auth",
					"token_type":    "Bearer",
					"expires_in":    600,
					"refresh_token": "ref-1",
					"scope":         "identify guilds webhook.incoming",
					"guild":         map[string]any{"id": "88", "name": "TestGuild", "owner_id": "1", "roles": []any{}, "emojis": []any{}, "features": []string{}},
					"webhook":       map[string]any{"id": "99", "type": 1, "token": "wh-tok", "channel_id": "77"},
				})
			case "refresh_token":
				_ = jsonv2.MarshalWrite(w, map[string]any{
					"access_token":  "acc-refreshed",
					"token_type":    "Bearer",
					"expires_in":    600,
					"refresh_token": "ref-2",
					"scope":         "identify guilds",
				})
			case "client_credentials":
				_ = jsonv2.MarshalWrite(w, map[string]any{
					"access_token": "acc-app",
					"token_type":   "Bearer",
					"expires_in":   604800,
					"scope":        lastForm.Get("scope"),
				})
			}
		case "/api/v10/oauth2/token/revoke":
			w.WriteHeader(http.StatusNoContent)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	now := time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC)
	ctx := context.Background()

	// 1. Confidential client ExchangeCode, RefreshToken, ClientCredentials, RevokeToken, and invalid_grant parsing.
	confClient, err := New(
		snowflake.ID(100),
		"super-secret",
		WithRedirectURI("https://app.example.com/cb"),
		WithClock(func() time.Time { return now }),
		WithRESTOptions(rest.WithBaseURL(srv.URL+"/api"), rest.WithDisableRateLimiter(true)),
	)
	if err != nil {
		t.Fatal(err)
	}

	tok, err := confClient.ExchangeCode(ctx, "auth-code-1")
	if err != nil {
		t.Fatalf("ExchangeCode: %v", err)
	}
	if lastAuth != "" || lastForm.Get("client_secret") != "super-secret" || tok.AccessToken != "acc-auth" || tok.Guild == nil || tok.Guild.ID != 88 || tok.Webhook == nil || tok.Webhook.ID != 99 {
		t.Fatalf("ExchangeCode mismatch: auth=%q form=%v tok=%+v", lastAuth, lastForm, tok)
	}

	// EnsureFreshToken skips refresh while valid, refreshes near/after expiry.
	sameTok, refreshed, err := confClient.EnsureFreshToken(ctx, *tok)
	if err != nil || refreshed || sameTok.AccessToken != "acc-auth" {
		t.Fatalf("EnsureFreshToken valid = (%+v, %v, %v)", sameTok, refreshed, err)
	}
	now = now.Add(590 * time.Second) // inside DefaultExpirySkew (30s)
	newTok, refreshed, err := confClient.EnsureFreshToken(ctx, *tok)
	if err != nil || !refreshed || newTok.AccessToken != "acc-refreshed" || newTok.RefreshToken != "ref-2" {
		t.Fatalf("EnsureFreshToken refresh = (%+v, %v, %v)", newTok, refreshed, err)
	}

	// ClientCredentials uses Basic Auth.
	appTok, err := confClient.ClientCredentials(ctx, []types.OAuth2Scope{types.ScopeIdentify, types.ScopeApplicationsCommandsUpdate})
	if err != nil {
		t.Fatalf("ClientCredentials: %v", err)
	}
	wantBasic := "Basic " + base64.StdEncoding.EncodeToString([]byte("100:super-secret"))
	if lastAuth != wantBasic || appTok.AccessToken != "acc-app" {
		t.Fatalf("ClientCredentials auth=%q want=%q tok=%+v", lastAuth, wantBasic, appTok)
	}

	// RevokeToken with hint and Basic Auth.
	if err := confClient.RevokeToken(ctx, newTok.RefreshToken, TokenTypeHintRefresh); err != nil {
		t.Fatalf("RevokeToken: %v", err)
	}
	if lastPath != "/api/v10/oauth2/token/revoke" || lastAuth != wantBasic || lastForm.Get("token_type_hint") != "refresh_token" {
		t.Fatalf("RevokeToken request mismatch: path=%q auth=%q form=%v", lastPath, lastAuth, lastForm)
	}

	// RFC 6749 error parsing wraps *types.APIError inside *oauth2.Error.
	nextErr = true
	_, err = confClient.ExchangeCode(ctx, "bad-code")
	if !errors.Is(err, ErrInvalidGrant) {
		t.Fatalf("expected ErrInvalidGrant, got %v", err)
	}
	var apiErr *types.APIError
	if !errors.As(err, &apiErr) || apiErr.HTTPStatus != 400 {
		t.Fatalf("expected wrapped *types.APIError, got %v", err)
	}

	// 2. Public PKCE flow: BeginAuth -> CompleteAuth -> replay rejected.
	pubClient, err := New(
		snowflake.ID(200),
		"",
		WithRedirectURI("https://app.example.com/pkce"),
		WithScopes(types.ScopeIdentify),
		WithClock(func() time.Time { return now }),
		WithRESTOptions(rest.WithBaseURL(srv.URL+"/api"), rest.WithDisableRateLimiter(true)),
	)
	if err != nil {
		t.Fatal(err)
	}

	_, state, pkce, err := pubClient.BeginAuth(ctx, AuthURLParams{Extra: "route=/me"})
	if err != nil {
		t.Fatal(err)
	}
	pkceTok, authState, err := pubClient.CompleteAuth(ctx, "pkce-code-1", state)
	if err != nil {
		t.Fatalf("CompleteAuth: %v", err)
	}
	if pkceTok.AccessToken != "acc-auth" || authState.Extra != "route=/me" || lastForm.Get("code_verifier") != pkce.Verifier || lastForm.Get("client_secret") != "" {
		t.Fatalf("CompleteAuth mismatch: form=%v state=%+v", lastForm, authState)
	}

	// State replay fails before hitting token endpoint.
	if _, _, err := pubClient.CompleteAuth(ctx, "pkce-code-1", state); !errors.Is(err, ErrStateNotFound) {
		t.Fatalf("expected ErrStateNotFound on state replay, got %v", err)
	}

	// Public client RevokeToken sends client_id in form instead of Basic Auth.
	if err := pubClient.RevokeToken(ctx, "acc-auth", TokenTypeHintAccess); err != nil {
		t.Fatalf("public RevokeToken: %v", err)
	}
	if lastAuth != "" || lastForm.Get("client_id") != "200" {
		t.Fatalf("public RevokeToken auth=%q form=%v", lastAuth, lastForm)
	}
}
