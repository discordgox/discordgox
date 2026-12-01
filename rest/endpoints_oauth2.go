package rest

import (
	"context"
	"net/http"
	"net/url"

	"github.com/discordgox/discordgox/snowflake"
	"github.com/discordgox/discordgox/types"
)

// ExchangeOAuth2Token executes an application/x-www-form-urlencoded POST /oauth2/token request.
func (c *Client) ExchangeOAuth2Token(ctx context.Context, form url.Values, opts ...RequestOption) (*types.OAuth2TokenData, error) {
	return doPtr[types.OAuth2TokenData](c, ctx, Request{
		Route:          RouteOAuth2Token(),
		FormURLEncoded: form,
	}, opts...)
}

// RevokeOAuth2Token executes an application/x-www-form-urlencoded POST /oauth2/token/revoke request.
func (c *Client) RevokeOAuth2Token(ctx context.Context, form url.Values, opts ...RequestOption) error {
	return c.Do(ctx, Request{
		Route:          RouteOAuth2TokenRevoke(),
		FormURLEncoded: form,
	}, nil, opts...)
}

// GetCurrentAuthorizationInfo fetches metadata for the active Bearer authorization (GET /oauth2/@me).
func (c *Client) GetCurrentAuthorizationInfo(ctx context.Context, opts ...RequestOption) (*types.AuthorizationInfoData, error) {
	return doPtr[types.AuthorizationInfoData](c, ctx, Request{
		Route: RouteOAuth2CurrentAuthorization(),
	}, opts...)
}

// GetCurrentUserConnections fetches the user's connected third-party accounts (GET /users/@me/connections).
func (c *Client) GetCurrentUserConnections(ctx context.Context, opts ...RequestOption) ([]types.UserConnectionData, error) {
	return doVal[[]types.UserConnectionData](c, ctx, Request{
		Route: RouteCurrentUserConnections(),
	}, opts...)
}

// GetCurrentUserApplicationRoleConnection fetches the user's Linked Role connection for appID.
func (c *Client) GetCurrentUserApplicationRoleConnection(ctx context.Context, appID snowflake.ID, opts ...RequestOption) (*types.ApplicationRoleConnectionData, error) {
	return doPtr[types.ApplicationRoleConnectionData](c, ctx, Request{
		Route: RouteCurrentUserApplicationRoleConnection(http.MethodGet, appID),
	}, opts...)
}

// UpdateCurrentUserApplicationRoleConnection replaces the user's Linked Role connection for appID.
func (c *Client) UpdateCurrentUserApplicationRoleConnection(ctx context.Context, appID snowflake.ID, params types.ApplicationRoleConnectionData, opts ...RequestOption) (*types.ApplicationRoleConnectionData, error) {
	return doPtr[types.ApplicationRoleConnectionData](c, ctx, Request{
		Route: RouteCurrentUserApplicationRoleConnection(http.MethodPut, appID),
		Body:  params,
	}, opts...)
}
