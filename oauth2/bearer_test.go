package oauth2

import (
	"context"
	jsonv2 "encoding/json/v2"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"sync"
	"sync/atomic"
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
	if me, err := c.GetCurrentUser(ctx, "bearer user-tok-1"); err != nil || me.ID != 55 {
		t.Fatalf("GetCurrentUser with lowercase bearer prefix = (%+v, %v)", me, err)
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

func TestUserClientSingleFlightRefreshAndEnsureFresh(t *testing.T) {
	t.Parallel()

	var calls atomic.Int32
	var seenRefreshTokens []string
	var rtMu sync.Mutex
	var gateMu sync.Mutex
	gate := make(chan struct{})
	started := make(chan struct{}, 4)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		vals, _ := url.ParseQuery(string(body))
		n := calls.Add(1)
		rtMu.Lock()
		seenRefreshTokens = append(seenRefreshTokens, vals.Get("refresh_token"))
		rtMu.Unlock()

		select {
		case started <- struct{}{}:
		default:
		}
		gateMu.Lock()
		g := gate
		gateMu.Unlock()
		<-g

		w.Header().Set("Content-Type", "application/json")
		_ = jsonv2.MarshalWrite(w, map[string]any{
			"access_token":  "acc-" + strconv.Itoa(int(n)),
			"token_type":    "Bearer",
			"expires_in":    3600,
			"refresh_token": "ref-" + strconv.Itoa(int(n)),
			"scope":         "identify",
		})
	}))
	defer srv.Close()

	now := time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC)
	c, err := New(
		snowflake.ID(11),
		"secret",
		WithClock(func() time.Time { return now }),
		WithRESTOptions(rest.WithBaseURL(srv.URL+"/api"), rest.WithDisableRateLimiter(true)),
	)
	if err != nil {
		t.Fatal(err)
	}

	uc := c.ForToken(Token{
		AccessToken:  "stale-acc",
		RefreshToken: "ref-0",
		ExpiresAt:    now.Add(-time.Minute),
	})

	// 1. 8 concurrent EnsureFresh calls share one HTTP refresh and receive the rotated token.
	const workers = 8
	var wg sync.WaitGroup
	results := make([]Token, workers)
	refreshedFlags := make([]bool, workers)
	errs := make([]error, workers)
	ready := make(chan struct{})
	for i := range workers {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			<-ready
			results[idx], refreshedFlags[idx], errs[idx] = uc.EnsureFresh(context.Background())
		}(i)
	}
	close(ready)
	<-started
	time.Sleep(25 * time.Millisecond)
	close(gate)
	wg.Wait()

	if got := calls.Load(); got != 1 {
		t.Fatalf("concurrent EnsureFresh calls = %d, want 1", got)
	}
	for i := range workers {
		if errs[i] != nil || !refreshedFlags[i] || results[i].AccessToken != "acc-1" || results[i].RefreshToken != "ref-1" {
			t.Fatalf("worker %d got (%+v, refreshed=%v, err=%v), want acc-1/ref-1", i, results[i], refreshedFlags[i], errs[i])
		}
	}
	if cur := uc.Token(); cur.AccessToken != "acc-1" || cur.RefreshToken != "ref-1" {
		t.Fatalf("uc.Token() = %+v, want acc-1/ref-1", cur)
	}

	// Subsequent EnsureFresh sees fresh token with no HTTP call.
	tok, ref, err := uc.EnsureFresh(context.Background())
	if err != nil || ref || tok.AccessToken != "acc-1" || calls.Load() != 1 {
		t.Fatalf("post-refresh EnsureFresh = (%+v, %v, %v), calls=%d", tok, ref, err, calls.Load())
	}

	// 2. Concurrent Refresh + waiter context cancellation share single-flight and do not abort the initiator.
	gateMu.Lock()
	gate = make(chan struct{})
	gateMu.Unlock()

	cancelCtx, cancel := context.WithCancel(context.Background())
	defer cancel()

	var wg2 sync.WaitGroup
	var resRefresh Token
	var errRefresh error
	wg2.Add(1)
	go func() {
		defer wg2.Done()
		resRefresh, errRefresh = uc.Refresh(cancelCtx)
	}()
	<-started

	var resWaiter Token
	var errWaiter error
	waiterCtx, cancelWaiter := context.WithCancel(context.Background())
	wg2.Add(1)
	go func() {
		defer wg2.Done()
		resWaiter, errWaiter = uc.Refresh(waiterCtx)
	}()
	time.Sleep(15 * time.Millisecond)
	cancelWaiter()

	gateMu.Lock()
	close(gate)
	gateMu.Unlock()
	wg2.Wait()

	if !errors.Is(errWaiter, context.Canceled) {
		t.Fatalf("canceled waiter err = %v, want context.Canceled (tok=%+v)", errWaiter, resWaiter)
	}
	if errRefresh != nil || resRefresh.AccessToken != "acc-2" || resRefresh.RefreshToken != "ref-2" {
		t.Fatalf("initiator Refresh = (%+v, %v), want acc-2/ref-2", resRefresh, errRefresh)
	}
	if calls.Load() != 2 {
		t.Fatalf("total refresh calls = %d, want 2", calls.Load())
	}
	rtMu.Lock()
	defer rtMu.Unlock()
	if len(seenRefreshTokens) != 2 || seenRefreshTokens[0] != "ref-0" || seenRefreshTokens[1] != "ref-1" {
		t.Fatalf("seen refresh tokens = %v, want [ref-0 ref-1]", seenRefreshTokens)
	}
}

func TestNormalizeAuthSchemeCaseInsensitive(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		fn   func(string) string
		in   string
		want string
	}{
		{normalizeBearerToken, "bearer tok", "tok"},
		{normalizeBearerToken, "BEARER  tok ", "tok"},
		{normalizeBearerToken, "Bearer\ttok", "tok"},
		{normalizeBearerToken, "Bearer ", ""},
		{normalizeBearerToken, "Bearer", ""},
		{normalizeBearerToken, "BearerTokenNoSpace", "BearerTokenNoSpace"},
		{normalizeBotToken, "bot sec", "sec"},
		{normalizeBotToken, "BOT\tsec", "sec"},
		{normalizeBotToken, "Bot ", ""},
		{normalizeBotToken, "BotTokenNoSpace", "BotTokenNoSpace"},
	} {
		if got := tc.fn(tc.in); got != tc.want {
			t.Fatalf("normalize(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}
