package oauth2

import (
	"bytes"
	jsonv1 "encoding/json"
	jsonv2 "encoding/json/v2"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/discordgox/discordgox/option"
	"github.com/discordgox/discordgox/snowflake"
	"github.com/discordgox/discordgox/types"
)

func TestTokenLifecycleAndJSONCompat(t *testing.T) {
	t.Parallel()

	base := time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC)
	resp := &types.OAuth2TokenData{
		AccessToken:  "acc-1",
		TokenType:    "Bearer",
		ExpiresIn:    3600,
		RefreshToken: option.Some("ref-1"),
		Scope:        types.OAuth2ScopeList{types.ScopeIdentify, types.ScopeGuilds},
		Guild:        &types.GuildData{ID: 42, Name: "Guild", Features: []string{"COMMUNITY"}},
	}

	tok := tokenFromResponse(resp, base)
	if !tok.ValidAt(base) {
		t.Fatal("expected newly issued token to be valid")
	}
	if tok.ValidAt(base.Add(3580 * time.Second)) {
		t.Fatal("expected ValidAt with default 30s skew to be false with 20s remaining")
	}
	if !tok.ValidAt(base.Add(3580*time.Second), 0) {
		t.Fatal("expected ValidAt with 0s skew to be true before exact expiry")
	}
	if !tok.ExpiredAt(base.Add(3600 * time.Second)) {
		t.Fatal("expected ExpiredAt at exact expiration timestamp")
	}
	if !tok.CanRefresh() || !tok.HasScope(types.ScopeIdentify) || !tok.HasScopes(types.ScopeIdentify, types.ScopeGuilds) {
		t.Fatalf("unexpected token capabilities: %+v", tok)
	}

	// Non-expiring token check.
	noExp := Token{AccessToken: "static"}
	if noExp.ExpiredAt(base.Add(24*time.Hour)) || !noExp.ValidAt(base.Add(24*time.Hour)) {
		t.Fatal("expected token without ExpiresAt to stay valid")
	}

	// Clone isolation.
	cloned := tok.Clone()
	cloned.Scopes[0] = types.ScopeEmail
	cloned.Guild.Features[0] = "MUTATED"
	if tok.Scopes[0] != types.ScopeIdentify || tok.Guild.Features[0] != "COMMUNITY" {
		t.Fatal("Token.Clone did not isolate slices")
	}

	// Cross-engine JSON round-trip.
	rawV1, err := jsonv1.Marshal(tok)
	if err != nil {
		t.Fatal(err)
	}
	var fromV1 Token
	if err := jsonv2.Unmarshal(rawV1, &fromV1); err != nil {
		t.Fatal(err)
	}
	if fromV1.AccessToken != "acc-1" || !fromV1.ExpiresAt.Equal(tok.ExpiresAt) || !fromV1.HasScopes(types.ScopeIdentify, types.ScopeGuilds) {
		t.Fatalf("JSON v1->v2 token mismatch: %+v", fromV1)
	}
}

func TestParseOAuthErrorAndValidation(t *testing.T) {
	t.Parallel()

	if _, err := New(0, "secret"); !errors.Is(err, ErrMissingClientID) {
		t.Fatalf("New(0) = %v, want ErrMissingClientID", err)
	}

	rawAPI := &types.APIError{
		HTTPStatus: http.StatusBadRequest,
		Method:     http.MethodPost,
		URL:        "/oauth2/token",
		Message:    `{"error":"invalid_grant","error_description":"Invalid \"code\" in request."}`,
	}
	parsed := parseOAuthError(rawAPI)
	if !errors.Is(parsed, ErrInvalidGrant) {
		t.Fatalf("expected errors.Is(ErrInvalidGrant), got %v", parsed)
	}
	if !errors.Is(parsed, &Error{HTTPStatus: http.StatusBadRequest}) {
		t.Fatalf("expected errors.Is(HTTPStatus: 400), got %v", parsed)
	}
	var oauthErr *Error
	if !errors.As(parsed, &oauthErr) || oauthErr.Description == "" {
		t.Fatalf("expected *oauth2.Error with description, got %v", parsed)
	}
	var unwrappedAPI *types.APIError
	if !errors.As(parsed, &unwrappedAPI) || unwrappedAPI.HTTPStatus != 400 {
		t.Fatalf("expected errors.As(*types.APIError), got %v", parsed)
	}

	nonOAuthAPI := &types.APIError{HTTPStatus: 403, Code: types.ErrCodeMissingPermissions, Message: "Missing Permissions"}
	if got := parseOAuthError(nonOAuthAPI); got != nonOAuthAPI {
		t.Fatalf("expected non-OAuth APIError unchanged, got %v", got)
	}

	scopeErr := &MissingScopeError{Scope: types.ScopeGuildsJoin}
	if !errors.Is(scopeErr, ErrMissingScope) {
		t.Fatal("expected MissingScopeError to match ErrMissingScope")
	}
	if !errors.Is(scopeErr, &MissingScopeError{Scope: types.ScopeGuildsJoin}) {
		t.Fatal("expected MissingScopeError to match same scope")
	}

	c, err := New(snowflake.ID(123), "", WithRedirectURI("https://example.com/cb"))
	if err != nil {
		t.Fatalf("New valid public client: %v", err)
	}
	if c.ClientID() != 123 || c.RedirectURI() != "https://example.com/cb" || c.REST() == nil {
		t.Fatalf("unexpected client accessors")
	}
}

func TestTokenSecretRedaction(t *testing.T) {
	t.Parallel()

	const acc = "super-secret-access-token"
	const ref = "super-secret-refresh-token"

	tok := Token{
		AccessToken:  acc,
		TokenType:    "Bearer",
		RefreshToken: ref,
		Scopes:       types.OAuth2ScopeList{types.ScopeIdentify, types.ScopeGuilds},
		ExpiresAt:    time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC),
		Guild:        &types.GuildData{ID: 42, Name: "Guild"},
		Webhook:      &types.WebhookData{ID: 84},
	}

	for _, formatted := range []string{
		tok.String(),
		fmt.Sprintf("%s", tok),
		fmt.Sprintf("%v", tok),
		fmt.Sprintf("%+v", tok),
	} {
		if strings.Contains(formatted, acc) || strings.Contains(formatted, ref) {
			t.Fatalf("Token format leaked secrets: %s", formatted)
		}
		if !strings.Contains(formatted, "[REDACTED]") {
			t.Fatalf("Token format missing [REDACTED]: %s", formatted)
		}
	}

	for _, tc := range []struct {
		name string
		arg  any
		json bool
	}{
		{name: "text_val", arg: tok},
		{name: "text_ptr", arg: &tok},
		{name: "json_val", arg: tok, json: true},
		{name: "json_ptr", arg: &tok, json: true},
	} {
		var buf bytes.Buffer
		var h slog.Handler = slog.NewTextHandler(&buf, nil)
		if tc.json {
			h = slog.NewJSONHandler(&buf, nil)
		}
		slog.New(h).Info("token event", "token", tc.arg)
		out := buf.String()
		if strings.Contains(out, acc) || strings.Contains(out, ref) {
			t.Fatalf("%s slog leaked secret: %s", tc.name, out)
		}
		if !strings.Contains(out, "[REDACTED]") || !strings.Contains(out, "Bearer") {
			t.Fatalf("%s slog missing redacted secret or metadata: %s", tc.name, out)
		}
	}

	// Empty secrets should stay empty rather than showing [REDACTED].
	if emptyStr := (Token{TokenType: "Bearer"}).String(); strings.Contains(emptyStr, "[REDACTED]") {
		t.Fatalf("empty Token redacted empty fields unexpectedly: %s", emptyStr)
	}

	// JSON v1 and v2 serialization must still emit full secrets.
	rawV1, err := jsonv1.Marshal(tok)
	if err != nil {
		t.Fatal(err)
	}
	rawV2, err := jsonv2.Marshal(tok)
	if err != nil {
		t.Fatal(err)
	}
	for _, raw := range [][]byte{rawV1, rawV2} {
		s := string(raw)
		if !strings.Contains(s, acc) || !strings.Contains(s, ref) {
			t.Fatalf("JSON serialization unexpectedly redacted secret: %s", s)
		}
	}
}
