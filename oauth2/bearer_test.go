package oauth2

import (
	"context"
	jsonv2 "encoding/json/v2"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/discordgox/discordgox/rest"
	"github.com/discordgox/discordgox/snowflake"
	"github.com/discordgox/discordgox/types"
)

func TestBearerEndpointsAndUserClientScopeExpiryChecks(t *testing.T) {
	t.Parallel()

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/api/v10/oauth2/@me":
			if got := r.Header.Get("Authorization"); got != "Bearer user-tok-1" {
				t.Errorf("@me Authorization = %q", got)
			}
			_ = jsonv2.MarshalWrite(w, map[string]any{
				"application": map[string]any{"id": "10", "name": "App", "description": "", "bot_public": true, "bot_require_code_grant": false, "verify_key": "vk"},
				"scopes":      []string{"identify"},
				"expires":     "2026-12-31T00:00:00Z",
				"user":        map[string]any{"id": "55", "username": "alice", "discriminator": "0"},
			})

		case r.Method == http.MethodGet && r.URL.Path == "/api/v10/users/@me":
			if got := r.Header.Get("Authorization"); got != "Bearer user-tok-1" {
				t.Errorf("users/@me Authorization = %q", got)
			}
			_ = jsonv2.MarshalWrite(w, map[string]any{"id": "55", "username": "alice", "discriminator": "0"})

		case r.Method == http.MethodGet && r.URL.Path == "/api/v10/users/@me/guilds":
			_ = jsonv2.MarshalWrite(w, []map[string]any{
				{"id": "1001", "name": "GuildOne", "owner_id": "55", "roles": []any{}, "emojis": []any{}, "features": []string{}},
			})

		case r.Method == http.MethodGet && r.URL.Path == "/api/v10/users/@me/guilds/1001/member":
			_ = jsonv2.MarshalWrite(w, map[string]any{
				"user":      map[string]any{"id": "55", "username": "alice", "discriminator": "0"},
				"roles":     []string{},
				"joined_at": "2026-01-01T00:00:00Z",
			})

		case r.Method == http.MethodGet && r.URL.Path == "/api/v10/users/@me/connections":
			_ = jsonv2.MarshalWrite(w, []map[string]any{
				{"id": "gh-1", "name": "alice", "type": "github", "verified": true, "friend_sync": false, "show_activity": true, "two_way_link": false, "visibility": 1},
			})

		case r.Method == http.MethodGet && r.URL.Path == "/api/v10/users/@me/applications/10/role-connection":
			_ = jsonv2.MarshalWrite(w, map[string]any{"metadata": map[string]string{"level": "7"}})

		case r.Method == http.MethodPut && r.URL.Path == "/api/v10/users/@me/applications/10/role-connection":
			var rc types.ApplicationRoleConnectionData
			_ = jsonv2.UnmarshalRead(r.Body, &rc)
			_ = jsonv2.MarshalWrite(w, rc)

		case r.Method == http.MethodPut && r.URL.Path == "/api/v10/guilds/1001/members/55":
			if got := r.Header.Get("Authorization"); got != "Bot bot-secret" {
				t.Errorf("AddGuildMember Authorization = %q, want Bot bot-secret", got)
			}
			var body rest.AddGuildMemberParams
			_ = jsonv2.UnmarshalRead(r.Body, &body)
			if body.AccessToken != "user-tok-1" {
				t.Errorf("AddGuildMember body access_token = %q, want user-tok-1", body.AccessToken)
			}
			_ = jsonv2.MarshalWrite(w, map[string]any{
				"user":      map[string]any{"id": "55", "username": "alice", "discriminator": "0"},
				"roles":     []string{},
				"joined_at": "2026-06-01T00:00:00Z",
			})

		case r.Method == http.MethodPost && r.URL.Path == "/api/v10/oauth2/token":
			_ = jsonv2.MarshalWrite(w, map[string]any{
				"access_token":  "user-tok-2",
				"token_type":    "Bearer",
				"expires_in":    600,
				"refresh_token": "ref-2",
				"scope":         "identify",
			})

		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	now := time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC)
	c, err := New(
		snowflake.ID(10),
		"secret",
		WithClock(func() time.Time { return now }),
		WithRESTOptions(rest.WithBaseURL(srv.URL+"/api"), rest.WithDisableRateLimiter(true)),
	)
	if err != nil {
		t.Fatal(err)
	}

	ctx := context.Background()
	fullTok := Token{
		AccessToken:  "user-tok-1",
		TokenType:    "Bearer",
		RefreshToken: "ref-1",
		Scopes: types.OAuth2ScopeList{
			types.ScopeIdentify,
			types.ScopeGuilds,
			types.ScopeGuildsMembersRead,
			types.ScopeConnections,
			types.ScopeRoleConnectionsWrite,
			types.ScopeGuildsJoin,
		},
		ExpiresAt: now.Add(time.Hour),
	}

	if me, err := c.GetCurrentUser(ctx, "Bearer user-tok-1"); err != nil || me.ID != 55 {
		t.Fatalf("GetCurrentUser with Bearer prefix = (%+v, %v)", me, err)
	}

	uc := c.ForToken(fullTok)
	if authInfo, err := uc.Authorization(ctx); err != nil || authInfo.Application.ID != 10 {
		t.Fatalf("Authorization = (%+v, %v)", authInfo, err)
	}
	if me, err := uc.Me(ctx); err != nil || me.ID != 55 {
		t.Fatalf("Me = (%+v, %v)", me, err)
	}
	if guilds, err := uc.Guilds(ctx, rest.GetCurrentUserGuildsParams{Limit: 10}); err != nil || len(guilds) != 1 {
		t.Fatalf("Guilds = (%+v, %v)", guilds, err)
	}
	if mem, err := uc.GuildMember(ctx, 1001); err != nil || mem.User.ID != 55 {
		t.Fatalf("GuildMember = (%+v, %v)", mem, err)
	}
	if conns, err := uc.Connections(ctx); err != nil || len(conns) != 1 {
		t.Fatalf("Connections = (%+v, %v)", conns, err)
	}
	if rc, err := uc.RoleConnection(ctx); err != nil || rc.Metadata["level"] != "7" {
		t.Fatalf("RoleConnection = (%+v, %v)", rc, err)
	}
	if rc, err := uc.UpdateRoleConnection(ctx, types.ApplicationRoleConnectionData{Metadata: map[string]string{"level": "8"}}); err != nil || rc.Metadata["level"] != "8" {
		t.Fatalf("UpdateRoleConnection = (%+v, %v)", rc, err)
	}
	if joined, err := uc.JoinGuild(ctx, "Bot bot-secret", 1001, 55, rest.AddGuildMemberParams{}); err != nil || joined.User.ID != 55 {
		t.Fatalf("JoinGuild = (%+v, %v)", joined, err)
	}

	// Missing scope enforcement.
	limited := c.ForToken(Token{
		AccessToken: "user-tok-1",
		Scopes:      types.OAuth2ScopeList{types.ScopeIdentify},
		ExpiresAt:   now.Add(time.Hour),
	})
	if _, err := limited.Guilds(ctx, rest.GetCurrentUserGuildsParams{}); !errors.Is(err, ErrMissingScope) {
		t.Fatalf("expected ErrMissingScope, got %v", err)
	}

	// Expiration enforcement + EnsureFresh update.
	now = now.Add(2 * time.Hour)
	if _, err := uc.Me(ctx); !errors.Is(err, ErrTokenExpired) {
		t.Fatalf("expected ErrTokenExpired on expired UserClient token, got %v", err)
	}
	fresh, refreshed, err := uc.EnsureFresh(ctx)
	if err != nil || !refreshed || fresh.AccessToken != "user-tok-2" || uc.Token().AccessToken != "user-tok-2" {
		t.Fatalf("UserClient.EnsureFresh = (%+v, %v, %v)", fresh, refreshed, err)
	}
}
