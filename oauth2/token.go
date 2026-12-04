package oauth2

import (
	"fmt"
	"log/slog"
	"slices"
	"time"

	"github.com/discordgox/discordgox/types"
)

var _ slog.LogValuer = Token{}

// DefaultExpirySkew is subtracted from ExpiresAt in Valid checks so tokens are
// proactively refreshed shortly before reaching Discord's hard expiration.
const DefaultExpirySkew = 30 * time.Second

// Token represents an OAuth2 access/refresh token pair and associated grant metadata.
type Token struct {
	AccessToken  string                `json:"access_token"`
	TokenType    string                `json:"token_type"`
	RefreshToken string                `json:"refresh_token,omitzero"`
	Scopes       types.OAuth2ScopeList `json:"scopes,omitzero"`
	ExpiresAt    time.Time             `json:"expires_at,omitzero"`
	Guild        *types.GuildData      `json:"guild,omitzero"`
	Webhook      *types.WebhookData    `json:"webhook,omitzero"`
}

// Expired reports whether the token has reached or passed ExpiresAt.
// Tokens with a zero ExpiresAt are treated as non-expiring.
func (t Token) Expired() bool {
	return t.ExpiredAt(time.Now())
}

// ExpiredAt reports whether the token is expired at the given timestamp now.
func (t Token) ExpiredAt(now time.Time) bool {
	if t.ExpiresAt.IsZero() {
		return false
	}
	return !now.Before(t.ExpiresAt)
}

// Valid reports whether AccessToken is non-empty and not expired considering an
// optional proactive refresh skew (defaults to DefaultExpirySkew; pass 0 to check exact expiry).
func (t Token) Valid(skew ...time.Duration) bool {
	return t.ValidAt(time.Now(), skew...)
}

// ValidAt reports whether the token is valid at timestamp now with the optional skew.
func (t Token) ValidAt(now time.Time, skew ...time.Duration) bool {
	if t.AccessToken == "" {
		return false
	}
	if t.ExpiresAt.IsZero() {
		return true
	}
	s := DefaultExpirySkew
	if len(skew) > 0 {
		s = max(0, skew[0])
	}
	return now.Add(s).Before(t.ExpiresAt)
}

// HasScope reports whether t includes scope.
func (t Token) HasScope(scope types.OAuth2Scope) bool {
	return t.Scopes.Has(scope)
}

// HasScopes reports whether t includes every scope in scopes.
func (t Token) HasScopes(scopes ...types.OAuth2Scope) bool {
	return t.Scopes.HasAll(scopes...)
}

// CanRefresh reports whether the token holds a non-empty RefreshToken.
func (t Token) CanRefresh() bool {
	return t.RefreshToken != ""
}

func redactedSecret(s string) string {
	if s == "" {
		return ""
	}
	return "[REDACTED]"
}

// String formats t with AccessToken and RefreshToken redacted.
func (t Token) String() string {
	expires := ""
	if !t.ExpiresAt.IsZero() {
		expires = t.ExpiresAt.UTC().Format(time.RFC3339)
	}
	return fmt.Sprintf(
		"oauth2.Token{TokenType:%q AccessToken:%q RefreshToken:%q Scopes:%v ExpiresAt:%q}",
		t.TokenType,
		redactedSecret(t.AccessToken),
		redactedSecret(t.RefreshToken),
		[]types.OAuth2Scope(t.Scopes),
		expires,
	)
}

// LogValue implements slog.LogValuer with AccessToken and RefreshToken redacted.
func (t Token) LogValue() slog.Value {
	attrs := make([]slog.Attr, 0, 7)
	attrs = append(attrs,
		slog.String("token_type", t.TokenType),
		slog.String("access_token", redactedSecret(t.AccessToken)),
		slog.String("refresh_token", redactedSecret(t.RefreshToken)),
		slog.Any("scopes", []types.OAuth2Scope(t.Scopes)),
	)
	if !t.ExpiresAt.IsZero() {
		attrs = append(attrs, slog.Time("expires_at", t.ExpiresAt))
	}
	if t.Guild != nil {
		attrs = append(attrs, slog.Any("guild_id", t.Guild.ID))
	}
	if t.Webhook != nil {
		attrs = append(attrs, slog.Any("webhook_id", t.Webhook.ID))
	}
	return slog.GroupValue(attrs...)
}

// Clone returns an isolated copy of t whose slices and top-level metadata pointers cannot
// alias caller mutations.
func (t Token) Clone() Token {
	out := t
	out.Scopes = slices.Clone(t.Scopes)
	if t.Guild != nil {
		g := *t.Guild
		g.Features = slices.Clone(t.Guild.Features)
		out.Guild = &g
	}
	if t.Webhook != nil {
		w := *t.Webhook
		out.Webhook = &w
	}
	return out
}

func tokenFromResponse(resp *types.OAuth2TokenData, now time.Time) Token {
	if resp == nil {
		return Token{}
	}
	var expiresAt time.Time
	if resp.ExpiresIn > 0 {
		expiresAt = now.Add(time.Duration(resp.ExpiresIn) * time.Second)
	}
	return Token{
		AccessToken:  resp.AccessToken,
		TokenType:    resp.TokenType,
		RefreshToken: resp.RefreshToken.ValueOr(""),
		Scopes:       slices.Clone(resp.Scope),
		ExpiresAt:    expiresAt,
		Guild:        resp.Guild,
		Webhook:      resp.Webhook,
	}.Clone()
}
