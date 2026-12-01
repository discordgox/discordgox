package oauth2

import (
	"context"
	"encoding/base64"
	"net/url"
	"strings"
	"time"

	"github.com/discordgox/discordgox/rest"
	"github.com/discordgox/discordgox/types"
)

// TokenTypeHint identifies the type of token passed to RevokeToken per RFC 7009.
type TokenTypeHint string

const (
	// TokenTypeHintAccess hints that the token being revoked is an access_token.
	TokenTypeHintAccess TokenTypeHint = "access_token"
	// TokenTypeHintRefresh hints that the token being revoked is a refresh_token.
	TokenTypeHintRefresh TokenTypeHint = "refresh_token"
)

// ExchangeCodeParams configures an authorization_code token exchange.
type ExchangeCodeParams struct {
	Code         string
	RedirectURI  string
	CodeVerifier string
}

func (c *Client) basicAuthToken() string {
	return base64.StdEncoding.EncodeToString([]byte(c.clientID.String() + ":" + c.clientSecret))
}

func prependReqOption(first rest.RequestOption, restOpts []rest.RequestOption) []rest.RequestOption {
	out := make([]rest.RequestOption, 0, 1+len(restOpts))
	out = append(out, first)
	return append(out, restOpts...)
}

// ExchangeCode exchanges an authorization code for a Token using the Client's default RedirectURI.
func (c *Client) ExchangeCode(ctx context.Context, code string, opts ...rest.RequestOption) (*Token, error) {
	return c.ExchangeCodeWithParams(ctx, ExchangeCodeParams{Code: code}, opts...)
}

// ExchangeCodeWithParams exchanges an authorization code for a Token with optional
// redirect_uri override and PKCE code_verifier.
func (c *Client) ExchangeCodeWithParams(ctx context.Context, params ExchangeCodeParams, opts ...rest.RequestOption) (*Token, error) {
	if c == nil || c.clientID == 0 {
		return nil, ErrMissingClientID
	}
	code := strings.TrimSpace(params.Code)
	if code == "" {
		return nil, ErrMissingCode
	}
	redirectURI := c.resolveRedirectURI(params.RedirectURI)
	if redirectURI == "" {
		return nil, ErrMissingRedirectURI
	}
	verifier := strings.TrimSpace(params.CodeVerifier)
	if c.clientSecret == "" && verifier == "" {
		return nil, ErrMissingClientSecret
	}

	form := url.Values{
		"client_id":    {c.clientID.String()},
		"grant_type":   {string(types.GrantTypeAuthorizationCode)},
		"code":         {code},
		"redirect_uri": {redirectURI},
	}
	if c.clientSecret != "" {
		form.Set("client_secret", c.clientSecret)
	}
	if verifier != "" {
		form.Set("code_verifier", verifier)
	}

	resp, err := c.rest.ExchangeOAuth2Token(ctx, form, prependReqOption(rest.WithUnauthenticated(), opts)...)
	if err != nil {
		return nil, parseOAuthError(err)
	}
	tok := tokenFromResponse(resp, c.now())
	return &tok, nil
}

// CompleteAuth atomically validates and consumes state from StateStore and exchanges
// code (carrying the stored redirect_uri and PKCE code_verifier) for a Token.
func (c *Client) CompleteAuth(ctx context.Context, code, state string, opts ...rest.RequestOption) (*Token, AuthState, error) {
	if c == nil || c.clientID == 0 {
		return nil, AuthState{}, ErrMissingClientID
	}
	if strings.TrimSpace(code) == "" {
		return nil, AuthState{}, ErrMissingCode
	}
	state = strings.TrimSpace(state)
	if state == "" {
		return nil, AuthState{}, ErrStateMismatch
	}
	if c.stateStore == nil {
		return nil, AuthState{}, ErrStateNotFound
	}

	authState, ok, err := c.stateStore.Consume(ctx, state)
	if err != nil {
		return nil, AuthState{}, err
	}
	if !ok {
		return nil, AuthState{}, ErrStateNotFound
	}

	tok, err := c.ExchangeCodeWithParams(ctx, ExchangeCodeParams{
		Code:         code,
		RedirectURI:  authState.RedirectURI,
		CodeVerifier: authState.CodeVerifier,
	}, opts...)
	if err != nil {
		return nil, authState, err
	}
	return tok, authState, nil
}

// RefreshToken exchanges refreshToken for a new Token pair.
func (c *Client) RefreshToken(ctx context.Context, refreshToken string, opts ...rest.RequestOption) (*Token, error) {
	if c == nil || c.clientID == 0 {
		return nil, ErrMissingClientID
	}
	refreshToken = strings.TrimSpace(refreshToken)
	if refreshToken == "" {
		return nil, ErrMissingRefreshToken
	}

	form := url.Values{
		"client_id":     {c.clientID.String()},
		"grant_type":    {string(types.GrantTypeRefreshToken)},
		"refresh_token": {refreshToken},
	}
	if c.clientSecret != "" {
		form.Set("client_secret", c.clientSecret)
	}

	resp, err := c.rest.ExchangeOAuth2Token(ctx, form, prependReqOption(rest.WithUnauthenticated(), opts)...)
	if err != nil {
		return nil, parseOAuthError(err)
	}
	tok := tokenFromResponse(resp, c.now())
	if tok.RefreshToken == "" {
		tok.RefreshToken = refreshToken
	}
	return &tok, nil
}

// EnsureFreshToken returns tok unchanged if it is still valid within skew, or refreshes
// it via RefreshToken otherwise.
func (c *Client) EnsureFreshToken(ctx context.Context, tok Token, skew ...time.Duration) (Token, bool, error) {
	if c == nil || c.clientID == 0 {
		return Token{}, false, ErrMissingClientID
	}
	if tok.ValidAt(c.now(), skew...) {
		return tok, false, nil
	}
	if !tok.CanRefresh() {
		return tok, false, ErrTokenExpired
	}
	refreshed, err := c.RefreshToken(ctx, tok.RefreshToken)
	if err != nil {
		return Token{}, false, err
	}
	return *refreshed, true, nil
}

// ClientCredentials acquires an application-owned OAuth2 Token via HTTP Basic Auth
// for the requested scopes (or Client's default scopes when omitted).
func (c *Client) ClientCredentials(ctx context.Context, scopes []types.OAuth2Scope, opts ...rest.RequestOption) (*Token, error) {
	if c == nil || c.clientID == 0 {
		return nil, ErrMissingClientID
	}
	if c.clientSecret == "" {
		return nil, ErrMissingClientSecret
	}
	resolved := c.resolveScopes(scopes)
	if len(resolved) == 0 {
		return nil, ErrInvalidScope
	}

	form := url.Values{
		"grant_type": {string(types.GrantTypeClientCredentials)},
		"scope":      {types.OAuth2ScopeList(resolved).String()},
	}
	reqOpts := prependReqOption(rest.WithCustomAuth("Basic", c.basicAuthToken()), opts)
	resp, err := c.rest.ExchangeOAuth2Token(ctx, form, reqOpts...)
	if err != nil {
		return nil, parseOAuthError(err)
	}
	tok := tokenFromResponse(resp, c.now())
	return &tok, nil
}

// RevokeToken revokes an access or refresh token on Discord's revocation endpoint.
func (c *Client) RevokeToken(ctx context.Context, token string, hint TokenTypeHint, opts ...rest.RequestOption) error {
	if c == nil || c.clientID == 0 {
		return ErrMissingClientID
	}
	token = strings.TrimSpace(token)
	if token == "" {
		return ErrMissingAccessToken
	}

	form := url.Values{
		"token": {token},
	}
	if hint != "" {
		form.Set("token_type_hint", string(hint))
	}

	var authOpt rest.RequestOption
	if c.clientSecret != "" {
		authOpt = rest.WithCustomAuth("Basic", c.basicAuthToken())
	} else {
		form.Set("client_id", c.clientID.String())
		authOpt = rest.WithUnauthenticated()
	}

	if err := c.rest.RevokeOAuth2Token(ctx, form, prependReqOption(authOpt, opts)...); err != nil {
		return parseOAuthError(err)
	}
	return nil
}
