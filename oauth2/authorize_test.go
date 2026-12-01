package oauth2

import (
	"context"
	"net/url"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/discordgox/discordgox/bitfield"
	"github.com/discordgox/discordgox/option"
	"github.com/discordgox/discordgox/snowflake"
	"github.com/discordgox/discordgox/types"
)

func TestPKCES256RFC7636Vector(t *testing.T) {
	t.Parallel()

	// RFC 7636 Appendix B test vector.
	verifier := "dBjftJeZ4CVP-mB92K27uhbUJU1p1r_wW1gFWFOEjXk"
	wantChallenge := "E9Melhoa2OwvFrEMTJguCHaoeK1t8URWbuGJSstw-cM"
	if got := CodeChallengeS256(verifier); got != wantChallenge {
		t.Fatalf("CodeChallengeS256 = %q, want %q", got, wantChallenge)
	}

	p, err := GeneratePKCE()
	if err != nil {
		t.Fatalf("GeneratePKCE: %v", err)
	}
	if len(p.Verifier) != 43 || p.Method != PKCEMethodS256 || p.Challenge != CodeChallengeS256(p.Verifier) {
		t.Fatalf("unexpected generated PKCE: %+v", p)
	}

	st1, err := GenerateState()
	st2, err := GenerateState()
	if err != nil || len(st1) < 32 || st1 == st2 {
		t.Fatalf("unexpected generated states: (%q, %q, %v)", st1, st2, err)
	}
}

func TestAuthURLParameters(t *testing.T) {
	t.Parallel()

	c, err := New(
		snowflake.ID(112233),
		"secret",
		WithRedirectURI("https://app.example.com/callback"),
		WithScopes(types.ScopeIdentify, types.ScopeBot),
	)
	if err != nil {
		t.Fatal(err)
	}

	raw, err := c.AuthURL(AuthURLParams{
		State:              "csrf-1",
		Prompt:             types.PromptConsent,
		Permissions:        bitfield.PermissionManageMessages | bitfield.PermissionSendMessages,
		GuildID:            snowflake.ID(998877),
		DisableGuildSelect: true,
		IntegrationType:    option.Some(types.ApplicationIntegrationGuildInstall),
		CodeChallenge:      "chal-1",
	})
	if err != nil {
		t.Fatalf("AuthURL: %v", err)
	}

	parsed, err := url.Parse(raw)
	if err != nil {
		t.Fatalf("parse AuthURL: %v", err)
	}
	q := parsed.Query()
	wantPerms := strconv.FormatUint(uint64(bitfield.PermissionManageMessages|bitfield.PermissionSendMessages), 10)
	if q.Get("client_id") != "112233" ||
		q.Get("redirect_uri") != "https://app.example.com/callback" ||
		q.Get("response_type") != "code" ||
		q.Get("scope") != "identify bot" ||
		q.Get("state") != "csrf-1" ||
		q.Get("prompt") != "consent" ||
		q.Get("permissions") != wantPerms ||
		q.Get("guild_id") != "998877" ||
		q.Get("disable_guild_select") != "true" ||
		q.Get("integration_type") != "0" ||
		q.Get("code_challenge") != "chal-1" ||
		q.Get("code_challenge_method") != "S256" {
		t.Fatalf("unexpected authorize query params: %v", q)
	}
}

func TestBeginAuthAndMemoryStateStore(t *testing.T) {
	t.Parallel()

	now := time.Date(2026, 6, 1, 10, 0, 0, 0, time.UTC)
	var mu sync.Mutex
	clock := func() time.Time {
		mu.Lock()
		defer mu.Unlock()
		return now
	}

	// Public client (no secret) enables PKCE automatically.
	c, err := New(
		snowflake.ID(555),
		"",
		WithRedirectURI("https://app.example.com/cb"),
		WithScopes(types.ScopeIdentify),
		WithClock(clock),
		WithStateTTL(2*time.Minute),
	)
	if err != nil {
		t.Fatal(err)
	}

	ctx := context.Background()
	authURL, state, pkce, err := c.BeginAuth(ctx, AuthURLParams{Extra: "next=/dashboard"})
	if err != nil {
		t.Fatalf("BeginAuth: %v", err)
	}
	if state == "" || pkce.Verifier == "" || pkce.Challenge == "" {
		t.Fatalf("expected auto state + PKCE, got state=%q pkce=%+v", state, pkce)
	}
	u, _ := url.Parse(authURL)
	if u.Query().Get("code_challenge") != pkce.Challenge || u.Query().Get("state") != state {
		t.Fatalf("BeginAuth URL missing challenge/state: %s", authURL)
	}

	stData, ok, err := c.stateStore.Consume(ctx, state)
	if err != nil || !ok || stData.CodeVerifier != pkce.Verifier || stData.Extra != "next=/dashboard" {
		t.Fatalf("Consume = (%+v, %v, %v)", stData, ok, err)
	}
	// Replay of same state fails cleanly.
	if _, ok, _ := c.stateStore.Consume(ctx, state); ok {
		t.Fatal("expected state replay Consume to return ok=false")
	}

	// TTL expiration check.
	_, expState, _, err := c.BeginAuth(ctx, AuthURLParams{})
	if err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	now = now.Add(3 * time.Minute)
	mu.Unlock()
	if _, ok, _ := c.stateStore.Consume(ctx, expState); ok {
		t.Fatal("expected expired state to return ok=false")
	}

	// Bounded capacity + concurrency stress under -race.
	bounded := NewMemoryStateStore(32)
	var wg sync.WaitGroup
	for g := range 8 {
		wg.Add(1)
		go func(worker int) {
			defer wg.Done()
			for i := range 25 {
				st := "s-" + strconv.Itoa(worker) + "-" + strconv.Itoa(i)
				_ = bounded.Save(ctx, st, AuthState{RedirectURI: "https://example.com"}, time.Minute)
				_, _, _ = bounded.Consume(ctx, st)
			}
		}(g)
	}
	wg.Wait()

	for i := range 50 {
		_ = bounded.Save(ctx, "k-"+strconv.Itoa(i), AuthState{RedirectURI: "https://example.com"}, time.Minute)
	}
	if gotLen := len(bounded.entries); gotLen != 32 {
		t.Fatalf("bounded MemoryStateStore len = %d, want 32", gotLen)
	}
}
