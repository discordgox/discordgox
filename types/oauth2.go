package types

import (
	"encoding/json/jsontext"
	jsonv2 "encoding/json/v2"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/discordgox/discordgox/option"
)

// OAuth2Scope identifies a Discord OAuth2 authorization scope.
type OAuth2Scope string

// String returns the scope identifier string.
func (s OAuth2Scope) String() string { return string(s) }

// Discord API v10 OAuth2 scopes.
const (
	ScopeActivitiesRead                        OAuth2Scope = "activities.read"
	ScopeActivitiesWrite                       OAuth2Scope = "activities.write"
	ScopeApplicationsBuildsRead                OAuth2Scope = "applications.builds.read"
	ScopeApplicationsBuildsUpload              OAuth2Scope = "applications.builds.upload"
	ScopeApplicationsCommands                  OAuth2Scope = "applications.commands"
	ScopeApplicationsCommandsUpdate            OAuth2Scope = "applications.commands.update"
	ScopeApplicationsCommandsPermissionsUpdate OAuth2Scope = "applications.commands.permissions.update"
	ScopeApplicationsEntitlements              OAuth2Scope = "applications.entitlements"
	ScopeApplicationsStoreUpdate               OAuth2Scope = "applications.store.update"
	ScopeBot                                   OAuth2Scope = "bot"
	ScopeConnections                           OAuth2Scope = "connections"
	ScopeDMChannelsRead                        OAuth2Scope = "dm_channels.read"
	ScopeEmail                                 OAuth2Scope = "email"
	ScopeGDMJoin                               OAuth2Scope = "gdm.join"
	ScopeGuilds                                OAuth2Scope = "guilds"
	ScopeGuildsJoin                            OAuth2Scope = "guilds.join"
	ScopeGuildsMembersRead                     OAuth2Scope = "guilds.members.read"
	ScopeIdentify                              OAuth2Scope = "identify"
	ScopeMessagesRead                          OAuth2Scope = "messages.read"
	ScopeRelationshipsRead                     OAuth2Scope = "relationships.read"
	ScopeRoleConnectionsWrite                  OAuth2Scope = "role_connections.write"
	ScopeRPC                                   OAuth2Scope = "rpc"
	ScopeRPCActivitiesWrite                    OAuth2Scope = "rpc.activities.write"
	ScopeRPCNotificationsRead                  OAuth2Scope = "rpc.notifications.read"
	ScopeRPCVoiceRead                          OAuth2Scope = "rpc.voice.read"
	ScopeRPCVoiceWrite                         OAuth2Scope = "rpc.voice.write"
	ScopeVoice                                 OAuth2Scope = "voice"
	ScopeWebhookIncoming                       OAuth2Scope = "webhook.incoming"
)

// OAuth2ScopeList is a list of Discord OAuth2 scopes serialized as a space-delimited
// string per RFC 6749, while accepting either a space-delimited string or a JSON array on decode.
type OAuth2ScopeList []OAuth2Scope

// String returns the space-delimited scope string.
func (l OAuth2ScopeList) String() string {
	if len(l) == 0 {
		return ""
	}
	parts := make([]string, len(l))
	for i, s := range l {
		parts[i] = string(s)
	}
	return strings.Join(parts, " ")
}

// IsZero reports whether the scope list is empty.
func (l OAuth2ScopeList) IsZero() bool { return len(l) == 0 }

// Has reports whether l contains scope.
func (l OAuth2ScopeList) Has(scope OAuth2Scope) bool {
	return slices.Contains(l, scope)
}

// HasAll reports whether l contains every scope in scopes.
func (l OAuth2ScopeList) HasAll(scopes ...OAuth2Scope) bool {
	for _, s := range scopes {
		if !slices.Contains(l, s) {
			return false
		}
	}
	return true
}

// MarshalJSONTo encodes OAuth2ScopeList as a space-delimited JSON string.
func (l OAuth2ScopeList) MarshalJSONTo(enc *jsontext.Encoder) error {
	return enc.WriteToken(jsontext.String(l.String()))
}

// UnmarshalJSONFrom decodes OAuth2ScopeList from a space-delimited string, string array, or null.
func (l *OAuth2ScopeList) UnmarshalJSONFrom(dec *jsontext.Decoder) error {
	switch dec.PeekKind() {
	case jsontext.KindNull:
		if _, err := dec.ReadToken(); err != nil {
			return err
		}
		*l = nil
		return nil
	case jsontext.KindString:
		tok, err := dec.ReadToken()
		if err != nil {
			return err
		}
		fields := strings.Fields(tok.String())
		if len(fields) == 0 {
			*l = nil
			return nil
		}
		out := make(OAuth2ScopeList, len(fields))
		for i, f := range fields {
			out[i] = OAuth2Scope(f)
		}
		*l = out
		return nil
	case jsontext.KindBeginArray:
		if _, err := dec.ReadToken(); err != nil {
			return err
		}
		var out OAuth2ScopeList
		for dec.PeekKind() != ']' {
			tok, err := dec.ReadToken()
			if err != nil {
				return err
			}
			if tok.Kind() != '"' {
				return fmt.Errorf("types: unexpected OAuth2 scope array token %s", tok.Kind())
			}
			if s := strings.TrimSpace(tok.String()); s != "" {
				out = append(out, OAuth2Scope(s))
			}
		}
		if _, err := dec.ReadToken(); err != nil {
			return err
		}
		*l = out
		return nil
	default:
		tok, err := dec.ReadToken()
		if err != nil {
			return err
		}
		return fmt.Errorf("types: unexpected OAuth2ScopeList JSON token %s", tok.Kind())
	}
}

// MarshalJSON implements json.Marshaler for encoding/json v1 callers.
func (l OAuth2ScopeList) MarshalJSON() ([]byte, error) { return jsonv2.Marshal(l) }

// UnmarshalJSON implements json.Unmarshaler for encoding/json v1 callers.
func (l *OAuth2ScopeList) UnmarshalJSON(data []byte) error { return jsonv2.Unmarshal(data, l) }

// OAuth2GrantType identifies a Discord OAuth2 token grant type.
type OAuth2GrantType string

const (
	// GrantTypeAuthorizationCode exchanges an authorization code for access/refresh tokens.
	GrantTypeAuthorizationCode OAuth2GrantType = "authorization_code"
	// GrantTypeRefreshToken exchanges a refresh token for a new access/refresh token pair.
	GrantTypeRefreshToken OAuth2GrantType = "refresh_token"
	// GrantTypeClientCredentials exchanges application credentials for an application-owned token.
	GrantTypeClientCredentials OAuth2GrantType = "client_credentials"
)

// OAuth2Prompt controls consent screen behavior during authorization.
type OAuth2Prompt string

const (
	// PromptConsent always displays the authorization prompt.
	PromptConsent OAuth2Prompt = "consent"
	// PromptNone skips the authorization prompt when the user already consented.
	PromptNone OAuth2Prompt = "none"
)

// OAuth2TokenData represents a Discord POST /oauth2/token access token response.
type OAuth2TokenData struct {
	AccessToken  string                  `json:"access_token"`
	TokenType    string                  `json:"token_type"`
	ExpiresIn    int                     `json:"expires_in"`
	RefreshToken option.Optional[string] `json:"refresh_token,omitzero"`
	Scope        OAuth2ScopeList         `json:"scope"`
	Guild        *GuildData              `json:"guild,omitzero"`
	Webhook      *WebhookData            `json:"webhook,omitzero"`
}

// AuthorizationInfoData represents the response from GET /oauth2/@me.
type AuthorizationInfoData struct {
	Application ApplicationData `json:"application"`
	Scopes      []OAuth2Scope   `json:"scopes"`
	Expires     time.Time       `json:"expires"`
	User        *UserData       `json:"user,omitzero"`
}

// ConnectionVisibility controls whether an external connection appears on a user profile.
type ConnectionVisibility uint8

const (
	// ConnectionVisibilityNone hides the connection from the user's profile.
	ConnectionVisibilityNone ConnectionVisibility = 0
	// ConnectionVisibilityEveryone displays the connection on the user's profile.
	ConnectionVisibilityEveryone ConnectionVisibility = 1
)

// UserConnectionData represents an external account connection from GET /users/@me/connections.
type UserConnectionData struct {
	ID           string                `json:"id"`
	Name         string                `json:"name"`
	Type         string                `json:"type"`
	Revoked      option.Optional[bool] `json:"revoked,omitzero"`
	Integrations []IntegrationData     `json:"integrations,omitzero"`
	Verified     bool                  `json:"verified"`
	FriendSync   bool                  `json:"friend_sync"`
	ShowActivity bool                  `json:"show_activity"`
	TwoWayLink   bool                  `json:"two_way_link"`
	Visibility   ConnectionVisibility  `json:"visibility"`
}

// ApplicationRoleConnectionData represents a user's Linked Role connection record
// for an application (/users/@me/applications/{application.id}/role-connection).
type ApplicationRoleConnectionData struct {
	PlatformName     option.Nullable[string] `json:"platform_name,omitzero"`
	PlatformUsername option.Nullable[string] `json:"platform_username,omitzero"`
	Metadata         map[string]string       `json:"metadata,omitzero"`
}
