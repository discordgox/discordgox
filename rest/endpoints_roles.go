package rest

import (
	"context"
	"net/http"

	"github.com/discordgox/discord.go/bitfield"
	"github.com/discordgox/discord.go/option"
	"github.com/discordgox/discord.go/snowflake"
	"github.com/discordgox/discord.go/types"
)

// RoleParams configures POST /guilds/{guild.id}/roles or PATCH /guilds/{guild.id}/roles/{role.id}.
type RoleParams struct {
	Name         option.Nullable[string]               `json:"name,omitzero"`
	Permissions  option.Nullable[bitfield.Permissions] `json:"permissions,omitzero"`
	Color        option.Nullable[int]                  `json:"color,omitzero"`
	Hoist        option.Nullable[bool]                 `json:"hoist,omitzero"`
	Icon         option.Nullable[string]               `json:"icon,omitzero"`
	UnicodeEmoji option.Nullable[string]               `json:"unicode_emoji,omitzero"`
	Mentionable  option.Nullable[bool]                 `json:"mentionable,omitzero"`
}

// GetGuildRoles returns all roles in guildID.
func (c *Client) GetGuildRoles(ctx context.Context, guildID snowflake.ID, opts ...RequestOption) ([]types.RoleData, error) {
	return doVal[[]types.RoleData](c, ctx, Request{Route: RouteGuildRoles(http.MethodGet, guildID)}, opts...)
}

// GetGuildRole fetches a single role by ID in guildID.
func (c *Client) GetGuildRole(ctx context.Context, guildID, roleID snowflake.ID, opts ...RequestOption) (*types.RoleData, error) {
	return doPtr[types.RoleData](c, ctx, Request{Route: RouteGuildRole(http.MethodGet, guildID, roleID)}, opts...)
}

// CreateGuildRole creates a new role in guildID.
func (c *Client) CreateGuildRole(ctx context.Context, guildID snowflake.ID, params RoleParams, opts ...RequestOption) (*types.RoleData, error) {
	return doPtr[types.RoleData](c, ctx, Request{Route: RouteGuildRoles(http.MethodPost, guildID), Body: params}, opts...)
}

// ModifyGuildRolePositions reorders roles in guildID and returns all updated roles.
func (c *Client) ModifyGuildRolePositions(ctx context.Context, guildID snowflake.ID, positions []types.RolePositionEntry, opts ...RequestOption) ([]types.RoleData, error) {
	return doVal[[]types.RoleData](c, ctx, Request{Route: RouteGuildRoles(http.MethodPatch, guildID), Body: positions}, opts...)
}

// ModifyGuildRole updates an existing role in guildID.
func (c *Client) ModifyGuildRole(ctx context.Context, guildID, roleID snowflake.ID, params RoleParams, opts ...RequestOption) (*types.RoleData, error) {
	return doPtr[types.RoleData](c, ctx, Request{Route: RouteGuildRole(http.MethodPatch, guildID, roleID), Body: params}, opts...)
}

// DeleteGuildRole deletes roleID from guildID.
func (c *Client) DeleteGuildRole(ctx context.Context, guildID, roleID snowflake.ID, opts ...RequestOption) error {
	return c.Do(ctx, Request{Route: RouteGuildRole(http.MethodDelete, guildID, roleID)}, nil, opts...)
}

// GetGuildRoleMemberCounts returns a map of role ID to member count for guildID.
func (c *Client) GetGuildRoleMemberCounts(ctx context.Context, guildID snowflake.ID, opts ...RequestOption) (types.GuildRoleMemberCount, error) {
	return doVal[types.GuildRoleMemberCount](c, ctx, Request{Route: RouteGuildRoleMemberCounts(guildID)}, opts...)
}
