package rest

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"time"

	"github.com/discordgox/discord.go/option"
	"github.com/discordgox/discord.go/snowflake"
	"github.com/discordgox/discord.go/types"
)

// ListGuildMembersParams configures GET /guilds/{guild.id}/members.
type ListGuildMembersParams struct {
	Limit int
	After snowflake.ID
}

// SearchGuildMembersParams configures GET /guilds/{guild.id}/members/search.
type SearchGuildMembersParams struct {
	Query string
	Limit int
}

// AddGuildMemberParams configures PUT /guilds/{guild.id}/members/{user.id}.
type AddGuildMemberParams struct {
	AccessToken string                  `json:"access_token"`
	Nick        option.Optional[string] `json:"nick,omitzero"`
	Roles       []snowflake.ID          `json:"roles,omitzero"`
	Mute        option.Optional[bool]   `json:"mute,omitzero"`
	Deaf        option.Optional[bool]   `json:"deaf,omitzero"`
}

// ModifyGuildMemberParams configures PATCH /guilds/{guild.id}/members/{user.id}.
type ModifyGuildMemberParams struct {
	Nick                       option.Nullable[string]         `json:"nick,omitzero"`
	Roles                      option.Nullable[[]snowflake.ID] `json:"roles,omitzero"`
	Mute                       option.Nullable[bool]           `json:"mute,omitzero"`
	Deaf                       option.Nullable[bool]           `json:"deaf,omitzero"`
	ChannelID                  option.Nullable[snowflake.ID]   `json:"channel_id,omitzero"`
	CommunicationDisabledUntil option.Nullable[time.Time]      `json:"communication_disabled_until,omitzero"`
	Flags                      option.Optional[int]            `json:"flags,omitzero"`
}

// ModifyCurrentMemberParams configures PATCH /guilds/{guild.id}/members/@me.
type ModifyCurrentMemberParams struct {
	Nick   option.Nullable[string] `json:"nick,omitzero"`
	Banner option.Nullable[string] `json:"banner,omitzero"`
	Avatar option.Nullable[string] `json:"avatar,omitzero"`
	Bio    option.Nullable[string] `json:"bio,omitzero"`
}

// GetGuildMember fetches a single guild member by userID.
func (c *Client) GetGuildMember(ctx context.Context, guildID, userID snowflake.ID, opts ...RequestOption) (*types.MemberData, error) {
	return doPtr[types.MemberData](c, ctx, Request{Route: RouteGuildMember(http.MethodGet, guildID, userID)}, opts...)
}

// ListGuildMembers fetches a page of guild members.
func (c *Client) ListGuildMembers(ctx context.Context, guildID snowflake.ID, params ListGuildMembersParams, opts ...RequestOption) ([]types.MemberData, error) {
	q := make(url.Values)
	if params.Limit > 0 {
		q.Set("limit", strconv.Itoa(params.Limit))
	}
	if params.After != 0 {
		q.Set("after", params.After.String())
	}
	return doVal[[]types.MemberData](c, ctx, Request{Route: RouteGuildMembers(guildID), Query: q}, opts...)
}

// SearchGuildMembers returns members whose username or nickname starts with params.Query.
func (c *Client) SearchGuildMembers(ctx context.Context, guildID snowflake.ID, params SearchGuildMembersParams, opts ...RequestOption) ([]types.MemberData, error) {
	q := make(url.Values)
	if params.Query != "" {
		q.Set("query", params.Query)
	}
	if params.Limit > 0 {
		q.Set("limit", strconv.Itoa(params.Limit))
	}
	return doVal[[]types.MemberData](c, ctx, Request{Route: RouteGuildMembersSearch(guildID), Query: q}, opts...)
}

// AddGuildMember adds a user with an OAuth2 guilds.join token to guildID.
func (c *Client) AddGuildMember(ctx context.Context, guildID, userID snowflake.ID, params AddGuildMemberParams, opts ...RequestOption) (*types.MemberData, error) {
	var res types.MemberData
	if err := c.Do(ctx, Request{Route: RouteGuildMember(http.MethodPut, guildID, userID), Body: params}, &res, opts...); err != nil {
		return nil, err
	}
	if res.User == nil && res.JoinedAt.IsZero() {
		return nil, nil
	}
	return &res, nil
}

// ModifyGuildMember updates attributes (nick, roles, timeout, mute, deaf, voice channel) of userID.
func (c *Client) ModifyGuildMember(ctx context.Context, guildID, userID snowflake.ID, params ModifyGuildMemberParams, opts ...RequestOption) (*types.MemberData, error) {
	return doPtr[types.MemberData](c, ctx, Request{Route: RouteGuildMember(http.MethodPatch, guildID, userID), Body: params}, opts...)
}

// ModifyCurrentMember modifies the bot's own member profile in guildID.
func (c *Client) ModifyCurrentMember(ctx context.Context, guildID snowflake.ID, params ModifyCurrentMemberParams, opts ...RequestOption) (*types.MemberData, error) {
	return doPtr[types.MemberData](c, ctx, Request{Route: RouteModifyCurrentMember(guildID), Body: params}, opts...)
}

// RemoveGuildMember kicks userID from guildID.
func (c *Client) RemoveGuildMember(ctx context.Context, guildID, userID snowflake.ID, opts ...RequestOption) error {
	return c.Do(ctx, Request{Route: RouteGuildMember(http.MethodDelete, guildID, userID)}, nil, opts...)
}

// AddGuildMemberRole adds roleID to userID in guildID.
func (c *Client) AddGuildMemberRole(ctx context.Context, guildID, userID, roleID snowflake.ID, opts ...RequestOption) error {
	return c.Do(ctx, Request{Route: RouteGuildMemberRole(http.MethodPut, guildID, userID, roleID)}, nil, opts...)
}

// RemoveGuildMemberRole removes roleID from userID in guildID.
func (c *Client) RemoveGuildMemberRole(ctx context.Context, guildID, userID, roleID snowflake.ID, opts ...RequestOption) error {
	return c.Do(ctx, Request{Route: RouteGuildMemberRole(http.MethodDelete, guildID, userID, roleID)}, nil, opts...)
}

// GetGuildBansParams configures GET /guilds/{guild.id}/bans pagination.
type GetGuildBansParams struct {
	Limit  int
	Before snowflake.ID
	After  snowflake.ID
}

// GetGuildBans fetches a page of banned users in guildID.
func (c *Client) GetGuildBans(ctx context.Context, guildID snowflake.ID, params GetGuildBansParams, opts ...RequestOption) ([]types.GuildBanData, error) {
	q := make(url.Values)
	if params.Limit > 0 {
		q.Set("limit", strconv.Itoa(params.Limit))
	}
	if params.Before != 0 {
		q.Set("before", params.Before.String())
	}
	if params.After != 0 {
		q.Set("after", params.After.String())
	}
	return doVal[[]types.GuildBanData](c, ctx, Request{Route: RouteGuildBans(guildID), Query: q}, opts...)
}

// GetGuildBan fetches a single ban record for userID in guildID.
func (c *Client) GetGuildBan(ctx context.Context, guildID, userID snowflake.ID, opts ...RequestOption) (*types.GuildBanData, error) {
	return doPtr[types.GuildBanData](c, ctx, Request{Route: RouteGuildBan(http.MethodGet, guildID, userID)}, opts...)
}

// CreateGuildBanParams configures PUT /guilds/{guild.id}/bans/{user.id}.
type CreateGuildBanParams struct {
	DeleteMessageSeconds option.Optional[int] `json:"delete_message_seconds,omitzero"`
}

// CreateGuildBan bans userID from guildID.
func (c *Client) CreateGuildBan(ctx context.Context, guildID, userID snowflake.ID, params CreateGuildBanParams, opts ...RequestOption) error {
	return c.Do(ctx, Request{Route: RouteGuildBan(http.MethodPut, guildID, userID), Body: params}, nil, opts...)
}

// RemoveGuildBan unbans userID from guildID.
func (c *Client) RemoveGuildBan(ctx context.Context, guildID, userID snowflake.ID, opts ...RequestOption) error {
	return c.Do(ctx, Request{Route: RouteGuildBan(http.MethodDelete, guildID, userID)}, nil, opts...)
}

// BulkGuildBanParams configures POST /guilds/{guild.id}/bulk-ban (up to 200 user IDs).
type BulkGuildBanParams struct {
	UserIDs              []snowflake.ID       `json:"user_ids"`
	DeleteMessageSeconds option.Optional[int] `json:"delete_message_seconds,omitzero"`
}

// BulkGuildBan bans up to 200 users in a single request and returns banned/failed IDs.
func (c *Client) BulkGuildBan(ctx context.Context, guildID snowflake.ID, params BulkGuildBanParams, opts ...RequestOption) (*types.BulkBanResponseData, error) {
	return doPtr[types.BulkBanResponseData](c, ctx, Request{Route: RouteGuildBulkBan(guildID), Body: params}, opts...)
}
