package rest

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/discordgox/discordgox/bitfield"
	"github.com/discordgox/discordgox/option"
	"github.com/discordgox/discordgox/snowflake"
	"github.com/discordgox/discordgox/types"
)

func doPtr[T any](c *Client, ctx context.Context, req Request, opts ...RequestOption) (*T, error) {
	var res T
	if err := c.Do(ctx, req, &res, opts...); err != nil {
		return nil, err
	}
	return &res, nil
}

func doVal[T any](c *Client, ctx context.Context, req Request, opts ...RequestOption) (T, error) {
	var res T
	if err := c.Do(ctx, req, &res, opts...); err != nil {
		var zero T
		return zero, err
	}
	return res, nil
}

// ModifyCurrentUserParams configures PATCH /users/@me.
type ModifyCurrentUserParams struct {
	Username option.Optional[string] `json:"username,omitzero"`
	Avatar   option.Nullable[string] `json:"avatar,omitzero"`
	Banner   option.Nullable[string] `json:"banner,omitzero"`
}

// ModifyCurrentUser modifies the authenticated bot user's account settings.
func (c *Client) ModifyCurrentUser(ctx context.Context, params ModifyCurrentUserParams, opts ...RequestOption) (*types.UserData, error) {
	return doPtr[types.UserData](c, ctx, Request{Route: RouteModifyCurrentUser(), Body: params}, opts...)
}

// GetCurrentUserGuildsParams configures pagination for GET /users/@me/guilds.
type GetCurrentUserGuildsParams struct {
	Before     snowflake.ID
	After      snowflake.ID
	Limit      int
	WithCounts bool
}

// GetCurrentUserGuilds returns a page of partial GuildData objects the current user belongs to.
func (c *Client) GetCurrentUserGuilds(ctx context.Context, params GetCurrentUserGuildsParams, opts ...RequestOption) ([]types.GuildData, error) {
	q := make(url.Values)
	if params.Before != 0 {
		q.Set("before", params.Before.String())
	}
	if params.After != 0 {
		q.Set("after", params.After.String())
	}
	if params.Limit > 0 {
		q.Set("limit", strconv.Itoa(params.Limit))
	}
	if params.WithCounts {
		q.Set("with_counts", "true")
	}
	return doVal[[]types.GuildData](c, ctx, Request{Route: RouteCurrentUserGuilds(), Query: q}, opts...)
}

// GetCurrentUserGuildMember returns the current user's MemberData object for guildID.
func (c *Client) GetCurrentUserGuildMember(ctx context.Context, guildID snowflake.ID, opts ...RequestOption) (*types.MemberData, error) {
	return doPtr[types.MemberData](c, ctx, Request{Route: RouteCurrentUserGuildMember(guildID)}, opts...)
}

// LeaveGuild removes the current user from guildID.
func (c *Client) LeaveGuild(ctx context.Context, guildID snowflake.ID, opts ...RequestOption) error {
	return c.Do(ctx, Request{Route: RouteLeaveGuild(guildID)}, nil, opts...)
}

// ModifyGuildParams defines PATCH fields for updating a guild's settings.
type ModifyGuildParams struct {
	Name                        option.Optional[string]                                `json:"name,omitzero"`
	VerificationLevel           option.Nullable[types.VerificationLevel]               `json:"verification_level,omitzero"`
	DefaultMessageNotifications option.Nullable[types.DefaultMessageNotificationLevel] `json:"default_message_notifications,omitzero"`
	ExplicitContentFilter       option.Nullable[types.ExplicitContentFilterLevel]      `json:"explicit_content_filter,omitzero"`
	AFKChannelID                option.Nullable[snowflake.ID]                          `json:"afk_channel_id,omitzero"`
	AFKTimeout                  option.Optional[int]                                   `json:"afk_timeout,omitzero"`
	Icon                        option.Nullable[string]                                `json:"icon,omitzero"`
	OwnerID                     option.Optional[snowflake.ID]                          `json:"owner_id,omitzero"`
	Splash                      option.Nullable[string]                                `json:"splash,omitzero"`
	DiscoverySplash             option.Nullable[string]                                `json:"discovery_splash,omitzero"`
	Banner                      option.Nullable[string]                                `json:"banner,omitzero"`
	SystemChannelID             option.Nullable[snowflake.ID]                          `json:"system_channel_id,omitzero"`
	SystemChannelFlags          option.Optional[bitfield.GuildSystemChannelFlags]      `json:"system_channel_flags,omitzero"`
	RulesChannelID              option.Nullable[snowflake.ID]                          `json:"rules_channel_id,omitzero"`
	PublicUpdatesChannelID      option.Nullable[snowflake.ID]                          `json:"public_updates_channel_id,omitzero"`
	PreferredLocale             option.Nullable[types.Locale]                          `json:"preferred_locale,omitzero"`
	Features                    []string                                               `json:"features,omitzero"`
	Description                 option.Nullable[string]                                `json:"description,omitzero"`
	PremiumProgressBarEnabled   option.Optional[bool]                                  `json:"premium_progress_bar_enabled,omitzero"`
	SafetyAlertsChannelID       option.Nullable[snowflake.ID]                          `json:"safety_alerts_channel_id,omitzero"`
}

// ModifyGuild updates a guild's settings and returns the updated GuildData.
func (c *Client) ModifyGuild(ctx context.Context, guildID snowflake.ID, params ModifyGuildParams, opts ...RequestOption) (*types.GuildData, error) {
	return doPtr[types.GuildData](c, ctx, Request{Route: RouteModifyGuild(guildID), Body: params}, opts...)
}

// DeleteGuild permanently deletes a guild (bot must be owner).
func (c *Client) DeleteGuild(ctx context.Context, guildID snowflake.ID, opts ...RequestOption) error {
	return c.Do(ctx, Request{Route: RouteDeleteGuild(guildID)}, nil, opts...)
}

// GetGuildPreview fetches public preview metadata for guildID.
func (c *Client) GetGuildPreview(ctx context.Context, guildID snowflake.ID, opts ...RequestOption) (*types.GuildPreviewData, error) {
	return doPtr[types.GuildPreviewData](c, ctx, Request{Route: RouteGuildPreview(guildID)}, opts...)
}

// CreateGuildChannelParams configures POST /guilds/{guild.id}/channels.
type CreateGuildChannelParams struct {
	Name                          string                             `json:"name"`
	Type                          option.Optional[types.ChannelType] `json:"type,omitzero"`
	Topic                         option.Nullable[string]            `json:"topic,omitzero"`
	Bitrate                       option.Nullable[int]               `json:"bitrate,omitzero"`
	UserLimit                     option.Nullable[int]               `json:"user_limit,omitzero"`
	RateLimitPerUser              option.Nullable[int]               `json:"rate_limit_per_user,omitzero"`
	Position                      option.Nullable[int]               `json:"position,omitzero"`
	PermissionOverwrites          []types.PermissionOverwriteData    `json:"permission_overwrites,omitzero"`
	ParentID                      option.Nullable[snowflake.ID]      `json:"parent_id,omitzero"`
	NSFW                          option.Nullable[bool]              `json:"nsfw,omitzero"`
	RTCRegion                     option.Nullable[string]            `json:"rtc_region,omitzero"`
	VideoQualityMode              option.Nullable[int]               `json:"video_quality_mode,omitzero"`
	DefaultAutoArchiveDuration    option.Nullable[int]               `json:"default_auto_archive_duration,omitzero"`
	DefaultReactionEmoji          *types.DefaultReactionData         `json:"default_reaction_emoji,omitzero"`
	AvailableTags                 []types.ForumTagData               `json:"available_tags,omitzero"`
	DefaultSortOrder              option.Nullable[int]               `json:"default_sort_order,omitzero"`
	DefaultForumLayout            option.Nullable[int]               `json:"default_forum_layout,omitzero"`
	DefaultThreadRateLimitPerUser option.Nullable[int]               `json:"default_thread_rate_limit_per_user,omitzero"`
}

// CreateGuildChannel creates a new channel in guildID.
func (c *Client) CreateGuildChannel(ctx context.Context, guildID snowflake.ID, params CreateGuildChannelParams, opts ...RequestOption) (*types.ChannelData, error) {
	return doPtr[types.ChannelData](c, ctx, Request{Route: RouteCreateGuildChannel(guildID), Body: params}, opts...)
}

// ModifyGuildChannelPositions modifies the positions (and optional categories) of channels in guildID.
func (c *Client) ModifyGuildChannelPositions(ctx context.Context, guildID snowflake.ID, positions []types.ChannelPositionEntry, opts ...RequestOption) error {
	return c.Do(ctx, Request{Route: RouteModifyGuildChannelPositions(guildID), Body: positions}, nil, opts...)
}

// GetGuildVanityURL fetches the partial invite object for a guild with a vanity URL.
func (c *Client) GetGuildVanityURL(ctx context.Context, guildID snowflake.ID, opts ...RequestOption) (*types.GuildVanityURLData, error) {
	return doPtr[types.GuildVanityURLData](c, ctx, Request{Route: RouteGuildVanityURL(guildID)}, opts...)
}

// GetGuildWidgetSettings fetches a guild's widget settings.
func (c *Client) GetGuildWidgetSettings(ctx context.Context, guildID snowflake.ID, opts ...RequestOption) (*types.GuildWidgetSettingsData, error) {
	return doPtr[types.GuildWidgetSettingsData](c, ctx, Request{Route: RouteGuildWidgetSettings(http.MethodGet, guildID)}, opts...)
}

// ModifyGuildWidgetParams configures PATCH /guilds/{guild.id}/widget.
type ModifyGuildWidgetParams struct {
	Enabled   option.Optional[bool]         `json:"enabled,omitzero"`
	ChannelID option.Nullable[snowflake.ID] `json:"channel_id,omitzero"`
}

// ModifyGuildWidget updates a guild's widget settings.
func (c *Client) ModifyGuildWidget(ctx context.Context, guildID snowflake.ID, params ModifyGuildWidgetParams, opts ...RequestOption) (*types.GuildWidgetSettingsData, error) {
	return doPtr[types.GuildWidgetSettingsData](c, ctx, Request{Route: RouteGuildWidgetSettings(http.MethodPatch, guildID), Body: params}, opts...)
}

// GetGuildWidget fetches the public widget.json metadata for guildID.
func (c *Client) GetGuildWidget(ctx context.Context, guildID snowflake.ID, opts ...RequestOption) (*types.GuildWidgetData, error) {
	return doPtr[types.GuildWidgetData](c, ctx, Request{Route: RouteGuildWidgetJSON(guildID)}, opts...)
}

// GetGuildWelcomeScreen fetches a Community guild's welcome screen configuration.
func (c *Client) GetGuildWelcomeScreen(ctx context.Context, guildID snowflake.ID, opts ...RequestOption) (*types.WelcomeScreenData, error) {
	return doPtr[types.WelcomeScreenData](c, ctx, Request{Route: RouteGuildWelcomeScreen(http.MethodGet, guildID)}, opts...)
}

// ModifyGuildWelcomeScreenParams configures PATCH /guilds/{guild.id}/welcome-screen.
type ModifyGuildWelcomeScreenParams struct {
	Enabled         option.Nullable[bool]                             `json:"enabled,omitzero"`
	WelcomeChannels option.Nullable[[]types.WelcomeScreenChannelData] `json:"welcome_channels,omitzero"`
	Description     option.Nullable[string]                           `json:"description,omitzero"`
}

// ModifyGuildWelcomeScreen updates a guild's welcome screen.
func (c *Client) ModifyGuildWelcomeScreen(ctx context.Context, guildID snowflake.ID, params ModifyGuildWelcomeScreenParams, opts ...RequestOption) (*types.WelcomeScreenData, error) {
	return doPtr[types.WelcomeScreenData](c, ctx, Request{Route: RouteGuildWelcomeScreen(http.MethodPatch, guildID), Body: params}, opts...)
}

// GetGuildOnboarding fetches a guild's onboarding configuration.
func (c *Client) GetGuildOnboarding(ctx context.Context, guildID snowflake.ID, opts ...RequestOption) (*types.GuildOnboardingData, error) {
	return doPtr[types.GuildOnboardingData](c, ctx, Request{Route: RouteGuildOnboarding(http.MethodGet, guildID)}, opts...)
}

// ModifyGuildOnboardingParams configures PUT /guilds/{guild.id}/onboarding.
type ModifyGuildOnboardingParams struct {
	Prompts           []types.OnboardingPromptData          `json:"prompts"`
	DefaultChannelIDs []snowflake.ID                        `json:"default_channel_ids"`
	Enabled           bool                                  `json:"enabled"`
	Mode              option.Optional[types.OnboardingMode] `json:"mode,omitzero"`
}

// ModifyGuildOnboarding replaces the onboarding configuration for guildID.
func (c *Client) ModifyGuildOnboarding(ctx context.Context, guildID snowflake.ID, params ModifyGuildOnboardingParams, opts ...RequestOption) (*types.GuildOnboardingData, error) {
	return doPtr[types.GuildOnboardingData](c, ctx, Request{Route: RouteGuildOnboarding(http.MethodPut, guildID), Body: params}, opts...)
}

// GetGuildVoiceRegions lists available voice regions for guildID (including VIP regions).
func (c *Client) GetGuildVoiceRegions(ctx context.Context, guildID snowflake.ID, opts ...RequestOption) ([]types.VoiceRegionData, error) {
	return doVal[[]types.VoiceRegionData](c, ctx, Request{Route: RouteGuildVoiceRegions(guildID)}, opts...)
}

// ListVoiceRegions returns the global list of Discord voice regions.
func (c *Client) ListVoiceRegions(ctx context.Context, opts ...RequestOption) ([]types.VoiceRegionData, error) {
	return doVal[[]types.VoiceRegionData](c, ctx, Request{Route: RouteListVoiceRegions()}, opts...)
}

// GetGuildIntegrations lists integrations attached to guildID.
func (c *Client) GetGuildIntegrations(ctx context.Context, guildID snowflake.ID, opts ...RequestOption) ([]types.IntegrationData, error) {
	return doVal[[]types.IntegrationData](c, ctx, Request{Route: RouteGuildIntegrations(guildID)}, opts...)
}

// DeleteGuildIntegration deletes an attached integration from guildID.
func (c *Client) DeleteGuildIntegration(ctx context.Context, guildID, integrationID snowflake.ID, opts ...RequestOption) error {
	return c.Do(ctx, Request{Route: RouteGuildIntegration(http.MethodDelete, guildID, integrationID)}, nil, opts...)
}

// GuildPruneCountParams configures GET /guilds/{guild.id}/prune.
type GuildPruneCountParams struct {
	Days         int
	IncludeRoles []snowflake.ID
}

// GetGuildPruneCount estimates how many members would be removed in a prune operation.
func (c *Client) GetGuildPruneCount(ctx context.Context, guildID snowflake.ID, params GuildPruneCountParams, opts ...RequestOption) (*types.GuildPruneData, error) {
	q := make(url.Values)
	if params.Days > 0 {
		q.Set("days", strconv.Itoa(params.Days))
	}
	if len(params.IncludeRoles) > 0 {
		ids := make([]string, len(params.IncludeRoles))
		for i, id := range params.IncludeRoles {
			ids[i] = id.String()
		}
		q.Set("include_roles", strings.Join(ids, ","))
	}
	return doPtr[types.GuildPruneData](c, ctx, Request{Route: RouteGuildPrune(http.MethodGet, guildID), Query: q}, opts...)
}

// BeginGuildPruneParams configures POST /guilds/{guild.id}/prune.
type BeginGuildPruneParams struct {
	Days              int            `json:"days"`
	ComputePruneCount bool           `json:"compute_prune_count"`
	IncludeRoles      []snowflake.ID `json:"include_roles,omitzero"`
}

// BeginGuildPrune starts pruning inactive guild members.
func (c *Client) BeginGuildPrune(ctx context.Context, guildID snowflake.ID, params BeginGuildPruneParams, opts ...RequestOption) (*types.GuildPruneData, error) {
	return doPtr[types.GuildPruneData](c, ctx, Request{Route: RouteGuildPrune(http.MethodPost, guildID), Body: params}, opts...)
}

// ModifyCurrentUserVoiceStateParams configures PATCH /guilds/{guild.id}/voice-states/@me.
type ModifyCurrentUserVoiceStateParams struct {
	ChannelID               option.Optional[snowflake.ID] `json:"channel_id,omitzero"`
	Suppress                option.Optional[bool]         `json:"suppress,omitzero"`
	RequestToSpeakTimestamp option.Nullable[string]       `json:"request_to_speak_timestamp,omitzero"`
}

// ModifyCurrentUserVoiceState updates the current user's stage voice state in guildID.
func (c *Client) ModifyCurrentUserVoiceState(ctx context.Context, guildID snowflake.ID, params ModifyCurrentUserVoiceStateParams, opts ...RequestOption) error {
	return c.Do(ctx, Request{Route: RouteGuildVoiceStateOwn(guildID), Body: params}, nil, opts...)
}

// ModifyUserVoiceStateParams configures PATCH /guilds/{guild.id}/voice-states/{user.id}.
type ModifyUserVoiceStateParams struct {
	ChannelID snowflake.ID          `json:"channel_id"`
	Suppress  option.Optional[bool] `json:"suppress,omitzero"`
}

// ModifyUserVoiceState updates another user's stage voice state in guildID.
func (c *Client) ModifyUserVoiceState(ctx context.Context, guildID, userID snowflake.ID, params ModifyUserVoiceStateParams, opts ...RequestOption) error {
	return c.Do(ctx, Request{Route: RouteGuildVoiceStateUser(guildID, userID), Body: params}, nil, opts...)
}

// GetGuildTemplate fetches a GuildTemplateData object by its template code.
func (c *Client) GetGuildTemplate(ctx context.Context, code string, opts ...RequestOption) (*types.GuildTemplateData, error) {
	return doPtr[types.GuildTemplateData](c, ctx, Request{Route: RoutePublicGuildTemplate(http.MethodGet, code)}, opts...)
}

// CreateGuildFromTemplateParams configures POST /guilds/templates/{template.code}.
type CreateGuildFromTemplateParams struct {
	Name string                  `json:"name"`
	Icon option.Optional[string] `json:"icon,omitzero"`
}

// CreateGuildFromTemplate creates a new guild from a public template code.
func (c *Client) CreateGuildFromTemplate(ctx context.Context, code string, params CreateGuildFromTemplateParams, opts ...RequestOption) (*types.GuildData, error) {
	return doPtr[types.GuildData](c, ctx, Request{Route: RoutePublicGuildTemplate(http.MethodPost, code), Body: params}, opts...)
}

// GetGuildTemplates lists all templates created for guildID.
func (c *Client) GetGuildTemplates(ctx context.Context, guildID snowflake.ID, opts ...RequestOption) ([]types.GuildTemplateData, error) {
	return doVal[[]types.GuildTemplateData](c, ctx, Request{Route: RouteGuildTemplates(http.MethodGet, guildID)}, opts...)
}

// GuildTemplateParams configures POST /guilds/{guild.id}/templates or PATCH /guilds/{guild.id}/templates/{code}.
type GuildTemplateParams struct {
	Name        option.Optional[string] `json:"name,omitzero"`
	Description option.Nullable[string] `json:"description,omitzero"`
}

// CreateGuildTemplate creates a new template snapshot for guildID.
func (c *Client) CreateGuildTemplate(ctx context.Context, guildID snowflake.ID, params GuildTemplateParams, opts ...RequestOption) (*types.GuildTemplateData, error) {
	return doPtr[types.GuildTemplateData](c, ctx, Request{Route: RouteGuildTemplates(http.MethodPost, guildID), Body: params}, opts...)
}

// SyncGuildTemplate synchronizes an existing template with current guild settings.
func (c *Client) SyncGuildTemplate(ctx context.Context, guildID snowflake.ID, code string, opts ...RequestOption) (*types.GuildTemplateData, error) {
	return doPtr[types.GuildTemplateData](c, ctx, Request{Route: RouteGuildTemplate(http.MethodPut, guildID, code)}, opts...)
}

// ModifyGuildTemplate modifies a guild template's name or description.
func (c *Client) ModifyGuildTemplate(ctx context.Context, guildID snowflake.ID, code string, params GuildTemplateParams, opts ...RequestOption) (*types.GuildTemplateData, error) {
	return doPtr[types.GuildTemplateData](c, ctx, Request{Route: RouteGuildTemplate(http.MethodPatch, guildID, code), Body: params}, opts...)
}

// DeleteGuildTemplate deletes a guild template.
func (c *Client) DeleteGuildTemplate(ctx context.Context, guildID snowflake.ID, code string, opts ...RequestOption) (*types.GuildTemplateData, error) {
	return doPtr[types.GuildTemplateData](c, ctx, Request{Route: RouteGuildTemplate(http.MethodDelete, guildID, code)}, opts...)
}
