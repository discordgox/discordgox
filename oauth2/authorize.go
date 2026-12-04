package oauth2

import (
	"context"
	"net/url"
	"strconv"
	"strings"

	"github.com/discordgox/discordgox/bitfield"
	"github.com/discordgox/discordgox/option"
	"github.com/discordgox/discordgox/snowflake"
	"github.com/discordgox/discordgox/types"
)

// AuthURLParams configures a Discord OAuth2 authorize link.
type AuthURLParams struct {
	RedirectURI         string
	Scopes              []types.OAuth2Scope
	State               string
	Prompt              types.OAuth2Prompt
	Permissions         bitfield.Permissions
	GuildID             snowflake.ID
	DisableGuildSelect  bool
	IntegrationType     option.Optional[types.ApplicationIntegrationType]
	CodeChallenge       string
	CodeChallengeMethod string
	UsePKCE             bool
	Extra               string
}

func (c *Client) resolveRedirectURI(override string) string {
	if trimmed := strings.TrimSpace(override); trimmed != "" {
		return trimmed
	}
	return c.redirectURI
}

func (c *Client) resolveScopes(override []types.OAuth2Scope) []types.OAuth2Scope {
	if len(override) > 0 {
		return override
	}
	return c.scopes
}

// AuthURL builds a Discord OAuth2 authorization URL without mutating StateStore.
func (c *Client) AuthURL(params AuthURLParams) (string, error) {
	if c == nil || c.clientID == 0 {
		return "", ErrMissingClientID
	}
	scopes := c.resolveScopes(params.Scopes)
	if len(scopes) == 0 {
		return "", ErrInvalidScope
	}
	u, err := url.Parse(c.authorizeURL)
	if err != nil {
		return "", err
	}

	q := u.Query()
	q.Set("client_id", c.clientID.String())
	q.Set("scope", types.OAuth2ScopeList(scopes).String())

	redirectURI := c.resolveRedirectURI(params.RedirectURI)
	if redirectURI != "" || params.CodeChallenge != "" || params.State != "" {
		q.Set("response_type", "code")
	}
	if redirectURI != "" {
		q.Set("redirect_uri", redirectURI)
	}
	if params.State != "" {
		q.Set("state", params.State)
	}
	if params.Prompt != "" {
		q.Set("prompt", string(params.Prompt))
	}
	if params.Permissions != 0 {
		// Emit raw numeric bitmask as expected by Discord's authorize endpoint.
		q.Set("permissions", strconv.FormatUint(uint64(params.Permissions), 10))
	}
	if params.GuildID != 0 {
		q.Set("guild_id", params.GuildID.String())
	}
	if params.DisableGuildSelect {
		q.Set("disable_guild_select", "true")
	}
	if it, ok := params.IntegrationType.Unwrap(); ok {
		q.Set("integration_type", strconv.Itoa(int(it)))
	}
	if params.CodeChallenge != "" {
		method := params.CodeChallengeMethod
		if method == "" {
			method = PKCEMethodS256
		}
		q.Set("code_challenge", params.CodeChallenge)
		q.Set("code_challenge_method", method)
	}

	u.RawQuery = q.Encode()
	return u.String(), nil
}

// BeginAuth generates a CSRF state token (when omitted) and PKCE S256 verifier/challenge
// (when UsePKCE is true or the client has no clientSecret), persists AuthState to StateStore,
// and returns the authorization URL alongside the state and PKCE secrets.
//
// Callers invoking BeginAuth and CompleteAuth directly outside LoginHandler and
// CallbackHandler should bind state to the initiating user agent session to prevent Login CSRF.
func (c *Client) BeginAuth(ctx context.Context, params AuthURLParams) (authURL string, state string, pkce PKCE, err error) {
	if c == nil || c.clientID == 0 {
		return "", "", PKCE{}, ErrMissingClientID
	}
	redirectURI := c.resolveRedirectURI(params.RedirectURI)
	if redirectURI == "" {
		return "", "", PKCE{}, ErrMissingRedirectURI
	}
	if len(c.resolveScopes(params.Scopes)) == 0 {
		return "", "", PKCE{}, ErrInvalidScope
	}

	state = strings.TrimSpace(params.State)
	if state == "" {
		state, err = GenerateState()
		if err != nil {
			return "", "", PKCE{}, err
		}
	}
	params.State = state
	params.RedirectURI = redirectURI

	if params.CodeChallenge != "" {
		pkce = PKCE{
			Challenge: params.CodeChallenge,
			Method:    params.CodeChallengeMethod,
		}
		if pkce.Method == "" {
			pkce.Method = PKCEMethodS256
			params.CodeChallengeMethod = PKCEMethodS256
		}
	} else if params.UsePKCE || c.clientSecret == "" {
		pkce, err = GeneratePKCE()
		if err != nil {
			return "", "", PKCE{}, err
		}
		params.CodeChallenge = pkce.Challenge
		params.CodeChallengeMethod = pkce.Method
	}

	authURL, err = c.AuthURL(params)
	if err != nil {
		return "", "", PKCE{}, err
	}

	if c.stateStore != nil {
		err = c.stateStore.Save(ctx, state, AuthState{
			RedirectURI:  redirectURI,
			CodeVerifier: pkce.Verifier,
			Extra:        params.Extra,
			CreatedAt:    c.now(),
		}, c.stateTTL)
		if err != nil {
			return "", "", PKCE{}, err
		}
	}
	return authURL, state, pkce, nil
}
