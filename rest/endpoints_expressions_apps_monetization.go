package rest

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/discordgox/discordgox/option"
	"github.com/discordgox/discordgox/snowflake"
	"github.com/discordgox/discordgox/types"
)

// CreateGuildEmojiParams configures POST /guilds/{guild.id}/emojis.
type CreateGuildEmojiParams struct {
	Name  string         `json:"name"`
	Image string         `json:"image"`
	Roles []snowflake.ID `json:"roles,omitzero"`
}

// ModifyGuildEmojiParams configures PATCH /guilds/{guild.id}/emojis/{emoji.id}.
type ModifyGuildEmojiParams struct {
	Name  option.Optional[string]         `json:"name,omitzero"`
	Roles option.Nullable[[]snowflake.ID] `json:"roles,omitzero"`
}

// ListGuildEmojis lists all custom emojis in guildID.
func (c *Client) ListGuildEmojis(ctx context.Context, guildID snowflake.ID, opts ...RequestOption) ([]types.EmojiData, error) {
	return doVal[[]types.EmojiData](c, ctx, Request{Route: RouteGuildEmojis(http.MethodGet, guildID)}, opts...)
}

// GetGuildEmoji fetches a single custom emoji from guildID.
func (c *Client) GetGuildEmoji(ctx context.Context, guildID, emojiID snowflake.ID, opts ...RequestOption) (*types.EmojiData, error) {
	return doPtr[types.EmojiData](c, ctx, Request{Route: RouteGuildEmoji(http.MethodGet, guildID, emojiID)}, opts...)
}

// CreateGuildEmoji uploads a new custom emoji to guildID.
func (c *Client) CreateGuildEmoji(ctx context.Context, guildID snowflake.ID, params CreateGuildEmojiParams, opts ...RequestOption) (*types.EmojiData, error) {
	return doPtr[types.EmojiData](c, ctx, Request{Route: RouteGuildEmojis(http.MethodPost, guildID), Body: params}, opts...)
}

// ModifyGuildEmoji modifies an existing guild emoji.
func (c *Client) ModifyGuildEmoji(ctx context.Context, guildID, emojiID snowflake.ID, params ModifyGuildEmojiParams, opts ...RequestOption) (*types.EmojiData, error) {
	return doPtr[types.EmojiData](c, ctx, Request{Route: RouteGuildEmoji(http.MethodPatch, guildID, emojiID), Body: params}, opts...)
}

// DeleteGuildEmoji removes an emoji from guildID.
func (c *Client) DeleteGuildEmoji(ctx context.Context, guildID, emojiID snowflake.ID, opts ...RequestOption) error {
	return c.Do(ctx, Request{Route: RouteGuildEmoji(http.MethodDelete, guildID, emojiID)}, nil, opts...)
}

// ApplicationEmojiParams configures application-scoped emoji creation or update.
type ApplicationEmojiParams struct {
	Name  option.Optional[string] `json:"name,omitzero"`
	Image option.Optional[string] `json:"image,omitzero"`
}

// ListApplicationEmojis lists all custom emojis belonging to appID.
func (c *Client) ListApplicationEmojis(ctx context.Context, appID snowflake.ID, opts ...RequestOption) ([]types.EmojiData, error) {
	res, err := doPtr[types.ApplicationEmojiListData](c, ctx, Request{Route: RouteApplicationEmojis(http.MethodGet, appID)}, opts...)
	if err != nil {
		return nil, err
	}
	return res.Items, nil
}

// GetApplicationEmoji fetches a single application emoji.
func (c *Client) GetApplicationEmoji(ctx context.Context, appID, emojiID snowflake.ID, opts ...RequestOption) (*types.EmojiData, error) {
	return doPtr[types.EmojiData](c, ctx, Request{Route: RouteApplicationEmoji(http.MethodGet, appID, emojiID)}, opts...)
}

// CreateApplicationEmoji creates a new application-owned emoji.
func (c *Client) CreateApplicationEmoji(ctx context.Context, appID snowflake.ID, params ApplicationEmojiParams, opts ...RequestOption) (*types.EmojiData, error) {
	return doPtr[types.EmojiData](c, ctx, Request{Route: RouteApplicationEmojis(http.MethodPost, appID), Body: params}, opts...)
}

// ModifyApplicationEmoji renames an application-owned emoji.
func (c *Client) ModifyApplicationEmoji(ctx context.Context, appID, emojiID snowflake.ID, name string, opts ...RequestOption) (*types.EmojiData, error) {
	return doPtr[types.EmojiData](c, ctx, Request{
		Route: RouteApplicationEmoji(http.MethodPatch, appID, emojiID),
		Body: struct {
			Name string `json:"name"`
		}{Name: name},
	}, opts...)
}

// DeleteApplicationEmoji deletes an application-owned emoji.
func (c *Client) DeleteApplicationEmoji(ctx context.Context, appID, emojiID snowflake.ID, opts ...RequestOption) error {
	return c.Do(ctx, Request{Route: RouteApplicationEmoji(http.MethodDelete, appID, emojiID)}, nil, opts...)
}

// GetSticker fetches a sticker by ID.
func (c *Client) GetSticker(ctx context.Context, stickerID snowflake.ID, opts ...RequestOption) (*types.StickerData, error) {
	return doPtr[types.StickerData](c, ctx, Request{Route: RouteSticker(stickerID)}, opts...)
}

// ListStickerPacks fetches Discord's built-in Nitro sticker packs.
func (c *Client) ListStickerPacks(ctx context.Context, opts ...RequestOption) ([]types.StickerPackData, error) {
	res, err := doPtr[types.StickerPacksResponseData](c, ctx, Request{Route: RouteStickerPacks()}, opts...)
	if err != nil {
		return nil, err
	}
	return res.StickerPacks, nil
}

// ListGuildStickers lists all custom stickers in guildID.
func (c *Client) ListGuildStickers(ctx context.Context, guildID snowflake.ID, opts ...RequestOption) ([]types.StickerData, error) {
	return doVal[[]types.StickerData](c, ctx, Request{Route: RouteGuildStickers(http.MethodGet, guildID)}, opts...)
}

// GetGuildSticker fetches a custom sticker in guildID.
func (c *Client) GetGuildSticker(ctx context.Context, guildID, stickerID snowflake.ID, opts ...RequestOption) (*types.StickerData, error) {
	return doPtr[types.StickerData](c, ctx, Request{Route: RouteGuildSticker(http.MethodGet, guildID, stickerID)}, opts...)
}

// CreateGuildStickerParams configures multipart form fields for POST /guilds/{guild.id}/stickers.
type CreateGuildStickerParams struct {
	Name        string
	Description string
	Tags        string
	File        File
}

// CreateGuildSticker uploads a custom guild sticker using multipart/form-data (`file`, `name`, `description`, `tags`).
func (c *Client) CreateGuildSticker(ctx context.Context, guildID snowflake.ID, params CreateGuildStickerParams, opts ...RequestOption) (*types.StickerData, error) {
	file := params.File
	if file.FieldName == "" {
		file.FieldName = "file"
	}
	fields := map[string]string{
		"name":        params.Name,
		"description": params.Description,
		"tags":        params.Tags,
	}
	return doPtr[types.StickerData](c, ctx, Request{
		Route:      RouteGuildStickers(http.MethodPost, guildID),
		FormFields: fields,
		Files:      []File{file},
	}, opts...)
}

// ModifyGuildStickerParams configures PATCH /guilds/{guild.id}/stickers/{sticker.id}.
type ModifyGuildStickerParams struct {
	Name        option.Optional[string] `json:"name,omitzero"`
	Description option.Nullable[string] `json:"description,omitzero"`
	Tags        option.Optional[string] `json:"tags,omitzero"`
}

// ModifyGuildSticker modifies a guild sticker's metadata.
func (c *Client) ModifyGuildSticker(ctx context.Context, guildID, stickerID snowflake.ID, params ModifyGuildStickerParams, opts ...RequestOption) (*types.StickerData, error) {
	return doPtr[types.StickerData](c, ctx, Request{Route: RouteGuildSticker(http.MethodPatch, guildID, stickerID), Body: params}, opts...)
}

// DeleteGuildSticker removes a sticker from guildID.
func (c *Client) DeleteGuildSticker(ctx context.Context, guildID, stickerID snowflake.ID, opts ...RequestOption) error {
	return c.Do(ctx, Request{Route: RouteGuildSticker(http.MethodDelete, guildID, stickerID)}, nil, opts...)
}

// SendSoundboardSoundParams configures POST /channels/{channel.id}/send-soundboard-sound.
type SendSoundboardSoundParams struct {
	SoundID       snowflake.ID                  `json:"sound_id"`
	SourceGuildID option.Optional[snowflake.ID] `json:"source_guild_id,omitzero"`
}

// SendSoundboardSound plays a soundboard sound in voice channelID.
func (c *Client) SendSoundboardSound(ctx context.Context, channelID snowflake.ID, params SendSoundboardSoundParams, opts ...RequestOption) error {
	return c.Do(ctx, Request{Route: RouteSendSoundboardSound(channelID), Body: params}, nil, opts...)
}

// ListDefaultSoundboardSounds returns Discord's built-in default soundboard sounds.
func (c *Client) ListDefaultSoundboardSounds(ctx context.Context, opts ...RequestOption) ([]types.SoundboardSoundData, error) {
	return doVal[[]types.SoundboardSoundData](c, ctx, Request{Route: RouteDefaultSoundboardSounds()}, opts...)
}

// ListGuildSoundboardSounds lists custom soundboard sounds in guildID.
func (c *Client) ListGuildSoundboardSounds(ctx context.Context, guildID snowflake.ID, opts ...RequestOption) ([]types.SoundboardSoundData, error) {
	res, err := doPtr[types.GuildSoundboardSoundsResponseData](c, ctx, Request{Route: RouteGuildSoundboardSounds(http.MethodGet, guildID)}, opts...)
	if err != nil {
		return nil, err
	}
	return res.Items, nil
}

// GetGuildSoundboardSound fetches a single soundboard sound in guildID.
func (c *Client) GetGuildSoundboardSound(ctx context.Context, guildID, soundID snowflake.ID, opts ...RequestOption) (*types.SoundboardSoundData, error) {
	return doPtr[types.SoundboardSoundData](c, ctx, Request{Route: RouteGuildSoundboardSound(http.MethodGet, guildID, soundID)}, opts...)
}

// CreateSoundboardSoundParams configures POST /guilds/{guild.id}/soundboard-sounds.
type CreateSoundboardSoundParams struct {
	Name      string                        `json:"name"`
	Sound     string                        `json:"sound"` // Base64 audio data URI
	Volume    option.Nullable[float64]      `json:"volume,omitzero"`
	EmojiID   option.Nullable[snowflake.ID] `json:"emoji_id,omitzero"`
	EmojiName option.Nullable[string]       `json:"emoji_name,omitzero"`
}

// CreateGuildSoundboardSound creates a custom soundboard sound in guildID.
func (c *Client) CreateGuildSoundboardSound(ctx context.Context, guildID snowflake.ID, params CreateSoundboardSoundParams, opts ...RequestOption) (*types.SoundboardSoundData, error) {
	return doPtr[types.SoundboardSoundData](c, ctx, Request{Route: RouteGuildSoundboardSounds(http.MethodPost, guildID), Body: params}, opts...)
}

// ModifySoundboardSoundParams configures PATCH /guilds/{guild.id}/soundboard-sounds/{sound.id}.
type ModifySoundboardSoundParams struct {
	Name      option.Optional[string]       `json:"name,omitzero"`
	Volume    option.Nullable[float64]      `json:"volume,omitzero"`
	EmojiID   option.Nullable[snowflake.ID] `json:"emoji_id,omitzero"`
	EmojiName option.Nullable[string]       `json:"emoji_name,omitzero"`
}

// ModifyGuildSoundboardSound updates a guild soundboard sound.
func (c *Client) ModifyGuildSoundboardSound(ctx context.Context, guildID, soundID snowflake.ID, params ModifySoundboardSoundParams, opts ...RequestOption) (*types.SoundboardSoundData, error) {
	return doPtr[types.SoundboardSoundData](c, ctx, Request{Route: RouteGuildSoundboardSound(http.MethodPatch, guildID, soundID), Body: params}, opts...)
}

// DeleteGuildSoundboardSound deletes a custom soundboard sound from guildID.
func (c *Client) DeleteGuildSoundboardSound(ctx context.Context, guildID, soundID snowflake.ID, opts ...RequestOption) error {
	return c.Do(ctx, Request{Route: RouteGuildSoundboardSound(http.MethodDelete, guildID, soundID)}, nil, opts...)
}

// GetGlobalCommand fetches a single global application command by cmdID.
func (c *Client) GetGlobalCommand(ctx context.Context, appID, cmdID snowflake.ID, opts ...RequestOption) (*types.ApplicationCommandData, error) {
	return doPtr[types.ApplicationCommandData](c, ctx, Request{Route: RouteGlobalApplicationCommand(http.MethodGet, appID, cmdID)}, opts...)
}

// EditGlobalCommand updates an existing global application command.
func (c *Client) EditGlobalCommand(ctx context.Context, appID, cmdID snowflake.ID, cmd types.ApplicationCommandData, opts ...RequestOption) (*types.ApplicationCommandData, error) {
	return doPtr[types.ApplicationCommandData](c, ctx, Request{Route: RouteGlobalApplicationCommand(http.MethodPatch, appID, cmdID), Body: cmd}, opts...)
}

// DeleteGlobalCommand deletes a global application command.
func (c *Client) DeleteGlobalCommand(ctx context.Context, appID, cmdID snowflake.ID, opts ...RequestOption) error {
	return c.Do(ctx, Request{Route: RouteGlobalApplicationCommand(http.MethodDelete, appID, cmdID)}, nil, opts...)
}

// CreateGuildCommand registers or updates a guild-scoped application command.
func (c *Client) CreateGuildCommand(ctx context.Context, appID, guildID snowflake.ID, cmd types.ApplicationCommandData, opts ...RequestOption) (*types.ApplicationCommandData, error) {
	return doPtr[types.ApplicationCommandData](c, ctx, Request{Route: RouteGuildApplicationCommands(http.MethodPost, appID, guildID), Body: cmd}, opts...)
}

// GetGuildCommand fetches a single guild application command by cmdID.
func (c *Client) GetGuildCommand(ctx context.Context, appID, guildID, cmdID snowflake.ID, opts ...RequestOption) (*types.ApplicationCommandData, error) {
	return doPtr[types.ApplicationCommandData](c, ctx, Request{Route: RouteGuildApplicationCommand(http.MethodGet, appID, guildID, cmdID)}, opts...)
}

// EditGuildCommand updates an existing guild application command.
func (c *Client) EditGuildCommand(ctx context.Context, appID, guildID, cmdID snowflake.ID, cmd types.ApplicationCommandData, opts ...RequestOption) (*types.ApplicationCommandData, error) {
	return doPtr[types.ApplicationCommandData](c, ctx, Request{Route: RouteGuildApplicationCommand(http.MethodPatch, appID, guildID, cmdID), Body: cmd}, opts...)
}

// DeleteGuildCommand deletes a guild application command.
func (c *Client) DeleteGuildCommand(ctx context.Context, appID, guildID, cmdID snowflake.ID, opts ...RequestOption) error {
	return c.Do(ctx, Request{Route: RouteGuildApplicationCommand(http.MethodDelete, appID, guildID, cmdID)}, nil, opts...)
}

// ListGuildCommandPermissions lists command permission overrides for all commands in guildID.
func (c *Client) ListGuildCommandPermissions(ctx context.Context, appID, guildID snowflake.ID, opts ...RequestOption) ([]types.GuildApplicationCommandPermissionsData, error) {
	return doVal[[]types.GuildApplicationCommandPermissionsData](c, ctx, Request{Route: RouteGuildCommandPermissionsList(appID, guildID)}, opts...)
}

// GetGuildCommandPermissions fetches permission overrides for cmdID in guildID.
func (c *Client) GetGuildCommandPermissions(ctx context.Context, appID, guildID, cmdID snowflake.ID, opts ...RequestOption) (*types.GuildApplicationCommandPermissionsData, error) {
	return doPtr[types.GuildApplicationCommandPermissionsData](c, ctx, Request{Route: RouteGuildCommandPermissions(http.MethodGet, appID, guildID, cmdID)}, opts...)
}

// EditGuildCommandPermissions updates permission overrides for cmdID in guildID (requires OAuth2 Bearer token).
func (c *Client) EditGuildCommandPermissions(ctx context.Context, appID, guildID, cmdID snowflake.ID, perms []types.ApplicationCommandPermissionData, opts ...RequestOption) (*types.GuildApplicationCommandPermissionsData, error) {
	body := struct {
		Permissions []types.ApplicationCommandPermissionData `json:"permissions"`
	}{Permissions: perms}
	return doPtr[types.GuildApplicationCommandPermissionsData](c, ctx, Request{Route: RouteGuildCommandPermissions(http.MethodPut, appID, guildID, cmdID), Body: body}, opts...)
}

// GetCurrentApplication returns the ApplicationData object for the authenticated bot.
func (c *Client) GetCurrentApplication(ctx context.Context, opts ...RequestOption) (*types.ApplicationData, error) {
	return doPtr[types.ApplicationData](c, ctx, Request{Route: RouteCurrentApplication(http.MethodGet)}, opts...)
}

// EditCurrentApplicationParams configures PATCH /applications/@me.
type EditCurrentApplicationParams struct {
	CustomInstallURL               option.Optional[string]                                                 `json:"custom_install_url,omitzero"`
	Description                    option.Optional[string]                                                 `json:"description,omitzero"`
	RoleConnectionsVerificationURL option.Optional[string]                                                 `json:"role_connections_verification_url,omitzero"`
	InstallParams                  *types.InstallParamsData                                                `json:"install_params,omitzero"`
	IntegrationTypesConfig         map[types.ApplicationIntegrationType]types.IntegrationTypeConfiguration `json:"integration_types_config,omitzero"`
	Flags                          option.Optional[int]                                                    `json:"flags,omitzero"`
	Icon                           option.Nullable[string]                                                 `json:"icon,omitzero"`
	CoverImage                     option.Nullable[string]                                                 `json:"cover_image,omitzero"`
	InteractionsEndpointURL        option.Optional[string]                                                 `json:"interactions_endpoint_url,omitzero"`
	Tags                           []string                                                                `json:"tags,omitzero"`
}

// EditCurrentApplication updates properties on the current bot application.
func (c *Client) EditCurrentApplication(ctx context.Context, params EditCurrentApplicationParams, opts ...RequestOption) (*types.ApplicationData, error) {
	return doPtr[types.ApplicationData](c, ctx, Request{Route: RouteCurrentApplication(http.MethodPatch), Body: params}, opts...)
}

// GetApplicationRoleConnectionMetadata fetches Linked Role metadata records for appID.
func (c *Client) GetApplicationRoleConnectionMetadata(ctx context.Context, appID snowflake.ID, opts ...RequestOption) ([]types.ApplicationRoleConnectionMetadataData, error) {
	return doVal[[]types.ApplicationRoleConnectionMetadataData](c, ctx, Request{Route: RouteApplicationRoleConnectionMetadata(http.MethodGet, appID)}, opts...)
}

// UpdateApplicationRoleConnectionMetadata replaces Linked Role metadata records for appID.
func (c *Client) UpdateApplicationRoleConnectionMetadata(ctx context.Context, appID snowflake.ID, records []types.ApplicationRoleConnectionMetadataData, opts ...RequestOption) ([]types.ApplicationRoleConnectionMetadataData, error) {
	return doVal[[]types.ApplicationRoleConnectionMetadataData](c, ctx, Request{Route: RouteApplicationRoleConnectionMetadata(http.MethodPut, appID), Body: records}, opts...)
}

// ListSKUs lists all monetized SKUs defined for appID.
func (c *Client) ListSKUs(ctx context.Context, appID snowflake.ID, opts ...RequestOption) ([]types.SKUData, error) {
	return doVal[[]types.SKUData](c, ctx, Request{Route: RouteSKUs(appID)}, opts...)
}

// ListEntitlementsParams configures GET /applications/{application.id}/entitlements.
type ListEntitlementsParams struct {
	UserID         snowflake.ID
	SKUIDs         []snowflake.ID
	Before         snowflake.ID
	After          snowflake.ID
	Limit          int
	GuildID        snowflake.ID
	ExcludeEnded   bool
	ExcludeDeleted bool
}

// ListEntitlements returns active or historical entitlements granted for appID.
func (c *Client) ListEntitlements(ctx context.Context, appID snowflake.ID, params ListEntitlementsParams, opts ...RequestOption) ([]types.EntitlementData, error) {
	q := make(url.Values)
	if params.UserID != 0 {
		q.Set("user_id", params.UserID.String())
	}
	if len(params.SKUIDs) > 0 {
		ids := make([]string, len(params.SKUIDs))
		for i, id := range params.SKUIDs {
			ids[i] = id.String()
		}
		q.Set("sku_ids", strings.Join(ids, ","))
	}
	if params.Before != 0 {
		q.Set("before", params.Before.String())
	}
	if params.After != 0 {
		q.Set("after", params.After.String())
	}
	if params.Limit > 0 {
		q.Set("limit", strconv.Itoa(params.Limit))
	}
	if params.GuildID != 0 {
		q.Set("guild_id", params.GuildID.String())
	}
	if params.ExcludeEnded {
		q.Set("exclude_ended", "true")
	}
	if params.ExcludeDeleted {
		q.Set("exclude_deleted", "true")
	}
	return doVal[[]types.EntitlementData](c, ctx, Request{Route: RouteEntitlements(http.MethodGet, appID), Query: q}, opts...)
}

// GetEntitlement fetches a single entitlement by ID.
func (c *Client) GetEntitlement(ctx context.Context, appID, entitlementID snowflake.ID, opts ...RequestOption) (*types.EntitlementData, error) {
	return doPtr[types.EntitlementData](c, ctx, Request{Route: RouteEntitlement(http.MethodGet, appID, entitlementID)}, opts...)
}

// ConsumeEntitlement marks a one-time consumable entitlement as consumed.
func (c *Client) ConsumeEntitlement(ctx context.Context, appID, entitlementID snowflake.ID, opts ...RequestOption) error {
	return c.Do(ctx, Request{Route: RouteEntitlementConsume(appID, entitlementID)}, nil, opts...)
}

// EntitlementOwnerType identifies whether a test entitlement is granted to a guild (1) or user (2).
type EntitlementOwnerType uint8

const (
	// EntitlementOwnerGuild identifies a guild target for a test entitlement.
	EntitlementOwnerGuild EntitlementOwnerType = 1
	// EntitlementOwnerUser identifies a user target for a test entitlement.
	EntitlementOwnerUser EntitlementOwnerType = 2
)

// CreateTestEntitlementParams configures POST /applications/{application.id}/entitlements.
type CreateTestEntitlementParams struct {
	SKUID     snowflake.ID         `json:"sku_id"`
	OwnerID   snowflake.ID         `json:"owner_id"`
	OwnerType EntitlementOwnerType `json:"owner_type"`
}

// CreateTestEntitlement grants a sandbox test entitlement for testing monetization flows.
func (c *Client) CreateTestEntitlement(ctx context.Context, appID snowflake.ID, params CreateTestEntitlementParams, opts ...RequestOption) (*types.EntitlementData, error) {
	return doPtr[types.EntitlementData](c, ctx, Request{Route: RouteEntitlements(http.MethodPost, appID), Body: params}, opts...)
}

// DeleteTestEntitlement deletes a previously granted sandbox test entitlement.
func (c *Client) DeleteTestEntitlement(ctx context.Context, appID, entitlementID snowflake.ID, opts ...RequestOption) error {
	return c.Do(ctx, Request{Route: RouteEntitlement(http.MethodDelete, appID, entitlementID)}, nil, opts...)
}

// ListSKUSubscriptionsParams configures GET /skus/{sku.id}/subscriptions.
type ListSKUSubscriptionsParams struct {
	Before snowflake.ID
	After  snowflake.ID
	Limit  int
	UserID snowflake.ID
}

// ListSKUSubscriptions lists recurring subscriptions associated with skuID.
func (c *Client) ListSKUSubscriptions(ctx context.Context, skuID snowflake.ID, params ListSKUSubscriptionsParams, opts ...RequestOption) ([]types.SubscriptionData, error) {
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
	if params.UserID != 0 {
		q.Set("user_id", params.UserID.String())
	}
	return doVal[[]types.SubscriptionData](c, ctx, Request{Route: RouteSKUSubscriptions(skuID), Query: q}, opts...)
}

// GetSKUSubscription fetches a single SKU subscription record by subscriptionID.
func (c *Client) GetSKUSubscription(ctx context.Context, skuID, subscriptionID snowflake.ID, opts ...RequestOption) (*types.SubscriptionData, error) {
	return doPtr[types.SubscriptionData](c, ctx, Request{Route: RouteSKUSubscription(skuID, subscriptionID)}, opts...)
}
