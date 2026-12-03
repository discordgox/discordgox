package oauth2

import (
	"context"
	"errors"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/discordgox/discordgox/rest"
	"github.com/discordgox/discordgox/snowflake"
	"github.com/discordgox/discordgox/types"
)

func stripAuthScheme(raw, scheme string) string {
	trimmed := strings.TrimSpace(raw)
	if len(trimmed) > len(scheme) &&
		strings.EqualFold(trimmed[:len(scheme)], scheme) &&
		(trimmed[len(scheme)] == ' ' || trimmed[len(scheme)] == '\t') {
		return strings.TrimSpace(trimmed[len(scheme)+1:])
	}
	if strings.EqualFold(trimmed, scheme) {
		return ""
	}
	return trimmed
}

func normalizeBearerToken(raw string) string {
	return stripAuthScheme(raw, "Bearer")
}

func normalizeBotToken(raw string) string {
	return stripAuthScheme(raw, "Bot")
}

// GetCurrentAuthorization fetches token authorization details via GET /oauth2/@me.
func (c *Client) GetCurrentAuthorization(ctx context.Context, accessToken string, opts ...rest.RequestOption) (*types.AuthorizationInfoData, error) {
	if c == nil {
		return nil, ErrMissingClientID
	}
	tok := normalizeBearerToken(accessToken)
	if tok == "" {
		return nil, ErrMissingAccessToken
	}
	return c.rest.GetCurrentAuthorizationInfo(ctx, prependReqOption(rest.WithCustomAuth("Bearer", tok), opts)...)
}

// GetCurrentUser fetches the authenticated OAuth2 user via GET /users/@me.
func (c *Client) GetCurrentUser(ctx context.Context, accessToken string, opts ...rest.RequestOption) (*types.UserData, error) {
	if c == nil {
		return nil, ErrMissingClientID
	}
	tok := normalizeBearerToken(accessToken)
	if tok == "" {
		return nil, ErrMissingAccessToken
	}
	return c.rest.GetCurrentUser(ctx, prependReqOption(rest.WithCustomAuth("Bearer", tok), opts)...)
}

// GetCurrentUserGuilds lists guilds the authenticated OAuth2 user belongs to via GET /users/@me/guilds.
func (c *Client) GetCurrentUserGuilds(ctx context.Context, accessToken string, params rest.GetCurrentUserGuildsParams, opts ...rest.RequestOption) ([]types.GuildData, error) {
	if c == nil {
		return nil, ErrMissingClientID
	}
	tok := normalizeBearerToken(accessToken)
	if tok == "" {
		return nil, ErrMissingAccessToken
	}
	return c.rest.GetCurrentUserGuilds(ctx, params, prependReqOption(rest.WithCustomAuth("Bearer", tok), opts)...)
}

// GetCurrentUserGuildMember fetches the authenticated user's guild member object via GET /users/@me/guilds/{guild.id}/member.
func (c *Client) GetCurrentUserGuildMember(ctx context.Context, accessToken string, guildID snowflake.ID, opts ...rest.RequestOption) (*types.MemberData, error) {
	if c == nil {
		return nil, ErrMissingClientID
	}
	tok := normalizeBearerToken(accessToken)
	if tok == "" {
		return nil, ErrMissingAccessToken
	}
	return c.rest.GetCurrentUserGuildMember(ctx, guildID, prependReqOption(rest.WithCustomAuth("Bearer", tok), opts)...)
}

// GetCurrentUserConnections fetches external connections via GET /users/@me/connections.
func (c *Client) GetCurrentUserConnections(ctx context.Context, accessToken string, opts ...rest.RequestOption) ([]types.UserConnectionData, error) {
	if c == nil {
		return nil, ErrMissingClientID
	}
	tok := normalizeBearerToken(accessToken)
	if tok == "" {
		return nil, ErrMissingAccessToken
	}
	return c.rest.GetCurrentUserConnections(ctx, prependReqOption(rest.WithCustomAuth("Bearer", tok), opts)...)
}

// GetRoleConnection fetches the user's Linked Role connection metadata for this Client's application ID.
func (c *Client) GetRoleConnection(ctx context.Context, accessToken string, opts ...rest.RequestOption) (*types.ApplicationRoleConnectionData, error) {
	if c == nil || c.clientID == 0 {
		return nil, ErrMissingClientID
	}
	tok := normalizeBearerToken(accessToken)
	if tok == "" {
		return nil, ErrMissingAccessToken
	}
	return c.rest.GetCurrentUserApplicationRoleConnection(ctx, c.clientID, prependReqOption(rest.WithCustomAuth("Bearer", tok), opts)...)
}

// UpdateRoleConnection updates the user's Linked Role connection metadata for this Client's application ID.
func (c *Client) UpdateRoleConnection(ctx context.Context, accessToken string, params types.ApplicationRoleConnectionData, opts ...rest.RequestOption) (*types.ApplicationRoleConnectionData, error) {
	if c == nil || c.clientID == 0 {
		return nil, ErrMissingClientID
	}
	tok := normalizeBearerToken(accessToken)
	if tok == "" {
		return nil, ErrMissingAccessToken
	}
	return c.rest.UpdateCurrentUserApplicationRoleConnection(ctx, c.clientID, params, prependReqOption(rest.WithCustomAuth("Bearer", tok), opts)...)
}

// AddGuildMember adds userID to guildID using botToken for Authorization ("Bot <token>")
// and the user's guilds.join OAuth2 access token inside params.AccessToken.
func (c *Client) AddGuildMember(ctx context.Context, botToken string, guildID, userID snowflake.ID, params rest.AddGuildMemberParams, opts ...rest.RequestOption) (*types.MemberData, error) {
	if c == nil {
		return nil, ErrMissingClientID
	}
	bot := normalizeBotToken(botToken)
	if bot == "" {
		return nil, errors.New("oauth2: bot token is required for AddGuildMember")
	}
	params.AccessToken = normalizeBearerToken(params.AccessToken)
	if params.AccessToken == "" {
		return nil, ErrMissingAccessToken
	}
	return c.rest.AddGuildMember(ctx, guildID, userID, params, prependReqOption(rest.WithCustomAuth("Bot", bot), opts)...)
}

// UserClient binds an OAuth2 Token to Client, enforcing local expiration and scope checks
// before executing Bearer requests.
type UserClient struct {
	client    *Client
	mu        sync.RWMutex
	token     Token
	refreshMu sync.Mutex
	inFlight  *refreshCall
}

// ForToken constructs a scope- and expiry-checked UserClient handle bound to tok.
func (c *Client) ForToken(tok Token) *UserClient {
	return &UserClient{
		client: c,
		token:  tok.Clone(),
	}
}

// Token returns a cloned snapshot of the current Token held by u.
func (u *UserClient) Token() Token {
	if u == nil {
		return Token{}
	}
	u.mu.RLock()
	defer u.mu.RUnlock()
	return u.token.Clone()
}

func (u *UserClient) doRefresh(ctx context.Context, checkFresh bool, skew []time.Duration, opts []rest.RequestOption) (Token, bool, error) {
	if u == nil || u.client == nil {
		return Token{}, false, ErrMissingClientID
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if checkFresh {
		u.mu.RLock()
		tok := u.token.Clone()
		u.mu.RUnlock()
		if tok.ValidAt(u.client.now(), skew...) {
			return tok, false, nil
		}
	}

	waitForCall := func(call *refreshCall) (Token, bool, error) {
		select {
		case <-call.done:
			if call.err != nil {
				if checkFresh {
					return u.Token(), false, call.err
				}
				return Token{}, false, call.err
			}
			return call.tok.Clone(), true, nil
		case <-ctx.Done():
			return Token{}, false, ctx.Err()
		}
	}

	u.refreshMu.Lock()
	if u.inFlight != nil {
		call := u.inFlight
		u.refreshMu.Unlock()
		return waitForCall(call)
	}

	u.mu.RLock()
	tok := u.token.Clone()
	u.mu.RUnlock()

	if checkFresh {
		if tok.ValidAt(u.client.now(), skew...) {
			u.refreshMu.Unlock()
			return tok, false, nil
		}
		if !tok.CanRefresh() {
			u.refreshMu.Unlock()
			return tok, false, ErrTokenExpired
		}
	} else if strings.TrimSpace(tok.RefreshToken) == "" {
		u.refreshMu.Unlock()
		return Token{}, false, ErrMissingRefreshToken
	}
	if err := ctx.Err(); err != nil {
		u.refreshMu.Unlock()
		return Token{}, false, err
	}

	call := &refreshCall{done: make(chan struct{})}
	u.inFlight = call
	u.refreshMu.Unlock()

	refreshCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 15*time.Second)
	reqOpts := slices.Clone(opts)
	go func() {
		defer cancel()
		defer func() {
			u.refreshMu.Lock()
			if u.inFlight == call {
				u.inFlight = nil
			}
			u.refreshMu.Unlock()
			close(call.done)
		}()

		refreshed, rerr := u.client.RefreshToken(refreshCtx, tok.RefreshToken, reqOpts...)
		if rerr != nil {
			call.err = rerr
			return
		}
		u.mu.Lock()
		u.token = refreshed.Clone()
		u.mu.Unlock()
		call.tok = refreshed.Clone()
	}()

	return waitForCall(call)
}

// Refresh refreshes the held token using single-flight deduplication and updates u atomically.
func (u *UserClient) Refresh(ctx context.Context, opts ...rest.RequestOption) (Token, error) {
	tok, _, err := u.doRefresh(ctx, false, nil, opts)
	return tok, err
}

// EnsureFresh returns the held token if valid within skew, or refreshes and updates it
// once across concurrent callers via single-flight deduplication.
func (u *UserClient) EnsureFresh(ctx context.Context, skew ...time.Duration) (Token, bool, error) {
	return u.doRefresh(ctx, true, skew, nil)
}

func (u *UserClient) accessTokenForScope(required types.OAuth2Scope) (string, error) {
	if u == nil || u.client == nil {
		return "", ErrMissingClientID
	}
	u.mu.RLock()
	tok := u.token
	u.mu.RUnlock()

	if tok.AccessToken == "" {
		return "", ErrMissingAccessToken
	}
	if tok.ExpiredAt(u.client.now()) {
		return "", ErrTokenExpired
	}
	if required != "" && len(tok.Scopes) > 0 && !tok.HasScope(required) {
		return "", &MissingScopeError{Scope: required}
	}
	return tok.AccessToken, nil
}

// Authorization calls GET /oauth2/@me using the bound token.
func (u *UserClient) Authorization(ctx context.Context, opts ...rest.RequestOption) (*types.AuthorizationInfoData, error) {
	tok, err := u.accessTokenForScope("")
	if err != nil {
		return nil, err
	}
	return u.client.GetCurrentAuthorization(ctx, tok, opts...)
}

// Me calls GET /users/@me (requires ScopeIdentify when token scopes are populated).
func (u *UserClient) Me(ctx context.Context, opts ...rest.RequestOption) (*types.UserData, error) {
	tok, err := u.accessTokenForScope(types.ScopeIdentify)
	if err != nil {
		return nil, err
	}
	return u.client.GetCurrentUser(ctx, tok, opts...)
}

// Guilds calls GET /users/@me/guilds (requires ScopeGuilds when token scopes are populated).
func (u *UserClient) Guilds(ctx context.Context, params rest.GetCurrentUserGuildsParams, opts ...rest.RequestOption) ([]types.GuildData, error) {
	tok, err := u.accessTokenForScope(types.ScopeGuilds)
	if err != nil {
		return nil, err
	}
	return u.client.GetCurrentUserGuilds(ctx, tok, params, opts...)
}

// GuildMember calls GET /users/@me/guilds/{guild.id}/member (requires ScopeGuildsMembersRead).
func (u *UserClient) GuildMember(ctx context.Context, guildID snowflake.ID, opts ...rest.RequestOption) (*types.MemberData, error) {
	tok, err := u.accessTokenForScope(types.ScopeGuildsMembersRead)
	if err != nil {
		return nil, err
	}
	return u.client.GetCurrentUserGuildMember(ctx, tok, guildID, opts...)
}

// Connections calls GET /users/@me/connections (requires ScopeConnections).
func (u *UserClient) Connections(ctx context.Context, opts ...rest.RequestOption) ([]types.UserConnectionData, error) {
	tok, err := u.accessTokenForScope(types.ScopeConnections)
	if err != nil {
		return nil, err
	}
	return u.client.GetCurrentUserConnections(ctx, tok, opts...)
}

// RoleConnection calls GET /users/@me/applications/{app.id}/role-connection (requires ScopeRoleConnectionsWrite).
func (u *UserClient) RoleConnection(ctx context.Context, opts ...rest.RequestOption) (*types.ApplicationRoleConnectionData, error) {
	tok, err := u.accessTokenForScope(types.ScopeRoleConnectionsWrite)
	if err != nil {
		return nil, err
	}
	return u.client.GetRoleConnection(ctx, tok, opts...)
}

// UpdateRoleConnection calls PUT /users/@me/applications/{app.id}/role-connection (requires ScopeRoleConnectionsWrite).
func (u *UserClient) UpdateRoleConnection(ctx context.Context, params types.ApplicationRoleConnectionData, opts ...rest.RequestOption) (*types.ApplicationRoleConnectionData, error) {
	tok, err := u.accessTokenForScope(types.ScopeRoleConnectionsWrite)
	if err != nil {
		return nil, err
	}
	return u.client.UpdateRoleConnection(ctx, tok, params, opts...)
}

// JoinGuild adds userID to guildID using botToken ("Bot ...") and the bound token (requires ScopeGuildsJoin).
func (u *UserClient) JoinGuild(ctx context.Context, botToken string, guildID, userID snowflake.ID, params rest.AddGuildMemberParams, opts ...rest.RequestOption) (*types.MemberData, error) {
	tok, err := u.accessTokenForScope(types.ScopeGuildsJoin)
	if err != nil {
		return nil, err
	}
	if params.AccessToken == "" {
		params.AccessToken = tok
	}
	return u.client.AddGuildMember(ctx, botToken, guildID, userID, params, opts...)
}
