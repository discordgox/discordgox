package rest

import (
	"context"
	jsonv2 "encoding/json/v2"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"

	"github.com/discordgox/discordgox/snowflake"
	"github.com/discordgox/discordgox/types"
)

func TestOAuth2RoutesAndEndpoints(t *testing.T) {
	t.Parallel()

	// Route normalization check.
	rcRoute := RouteCurrentUserApplicationRoleConnection(http.MethodPut, 123456789)
	if rcRoute.BucketRoute != "/users/@me/applications/:id/role-connection" {
		t.Fatalf("unexpected BucketRoute: %s", rcRoute.BucketRoute)
	}

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/api/v10/oauth2/token":
			if got := r.Header.Get("Authorization"); got != "" {
				t.Errorf("ExchangeOAuth2Token sent unexpected Authorization header %q", got)
			}
			if ct := r.Header.Get("Content-Type"); ct != "application/x-www-form-urlencoded" {
				t.Errorf("Content-Type = %q, want application/x-www-form-urlencoded", ct)
			}
			body, _ := io.ReadAll(r.Body)
			vals, _ := url.ParseQuery(string(body))
			if vals.Get("grant_type") != "authorization_code" || vals.Get("code") != "code-1" {
				t.Errorf("unexpected form body: %v", vals)
			}
			_ = jsonv2.MarshalWrite(w, map[string]any{
				"access_token":  "tok-abc",
				"token_type":    "Bearer",
				"expires_in":    3600,
				"refresh_token": "ref-xyz",
				"scope":         "identify guilds",
			})

		case r.Method == http.MethodPost && r.URL.Path == "/api/v10/oauth2/token/revoke":
			if got := r.Header.Get("Authorization"); got != "Basic MTIzOnNlY3JldA==" {
				t.Errorf("Revoke Authorization = %q, want Basic header", got)
			}
			w.WriteHeader(http.StatusNoContent)

		case r.Method == http.MethodGet && r.URL.Path == "/api/v10/oauth2/@me":
			if got := r.Header.Get("Authorization"); got != "Bearer tok-abc" {
				t.Errorf("Authorization = %q, want Bearer tok-abc", got)
			}
			_ = jsonv2.MarshalWrite(w, map[string]any{
				"application": map[string]any{"id": "10", "name": "App", "description": "", "bot_public": true, "bot_require_code_grant": false, "verify_key": "vk"},
				"scopes":      []string{"identify"},
				"expires":     "2026-12-31T00:00:00Z",
				"user":        map[string]any{"id": "55", "username": "alice", "discriminator": "0"},
			})

		case r.Method == http.MethodGet && r.URL.Path == "/api/v10/users/@me/connections":
			_ = jsonv2.MarshalWrite(w, []map[string]any{
				{"id": "gh-1", "name": "alice", "type": "github", "verified": true, "friend_sync": false, "show_activity": true, "two_way_link": false, "visibility": 1},
			})

		case r.Method == http.MethodPut && r.URL.Path == "/api/v10/users/@me/applications/10/role-connection":
			var body types.ApplicationRoleConnectionData
			_ = jsonv2.UnmarshalRead(r.Body, &body)
			_ = jsonv2.MarshalWrite(w, body)

		case r.Method == http.MethodGet && r.URL.Path == "/api/v10/users/@me/applications/10/role-connection":
			_ = jsonv2.MarshalWrite(w, map[string]any{
				"platform_name":     "App",
				"platform_username": "alice",
				"metadata":          map[string]string{"rank": "5"},
			})

		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	c := New("", WithBaseURL(srv.URL+"/api"), WithDisableRateLimiter(true))
	ctx := context.Background()

	form := url.Values{
		"grant_type": {"authorization_code"},
		"code":       {"code-1"},
	}
	tok, err := c.ExchangeOAuth2Token(ctx, form, WithUnauthenticated())
	if err != nil {
		t.Fatalf("ExchangeOAuth2Token: %v", err)
	}
	if tok.AccessToken != "tok-abc" || !tok.Scope.HasAll(types.ScopeIdentify, types.ScopeGuilds) {
		t.Fatalf("tok = %+v", tok)
	}

	if err := c.RevokeOAuth2Token(ctx, url.Values{"token": {"tok-abc"}}, WithCustomAuth("Basic", "MTIzOnNlY3JldA==")); err != nil {
		t.Fatalf("RevokeOAuth2Token: %v", err)
	}

	info, err := c.GetCurrentAuthorizationInfo(ctx, WithCustomAuth("Bearer", "tok-abc"))
	if err != nil || info.User == nil || info.User.ID != 55 {
		t.Fatalf("GetCurrentAuthorizationInfo = (%+v, %v)", info, err)
	}

	conns, err := c.GetCurrentUserConnections(ctx, WithCustomAuth("Bearer", "tok-abc"))
	if err != nil || len(conns) != 1 || conns[0].Type != "github" {
		t.Fatalf("GetCurrentUserConnections = (%+v, %v)", conns, err)
	}

	rc, err := c.UpdateCurrentUserApplicationRoleConnection(ctx, snowflake.ID(10), types.ApplicationRoleConnectionData{
		Metadata: map[string]string{"rank": "5"},
	}, WithCustomAuth("Bearer", "tok-abc"))
	if err != nil || rc.Metadata["rank"] != "5" {
		t.Fatalf("UpdateCurrentUserApplicationRoleConnection = (%+v, %v)", rc, err)
	}

	rcGet, err := c.GetCurrentUserApplicationRoleConnection(ctx, snowflake.ID(10), WithCustomAuth("Bearer", "tok-abc"))
	if err != nil || rcGet.PlatformName.ValueOr("") != "App" {
		t.Fatalf("GetCurrentUserApplicationRoleConnection = (%+v, %v)", rcGet, err)
	}
}
