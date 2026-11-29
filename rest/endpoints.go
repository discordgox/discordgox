package rest

import (
	"context"
	"net/http"
	"net/url"
	"strconv"

	"github.com/discordgox/discord.go/bitfield"
	"github.com/discordgox/discord.go/option"
	"github.com/discordgox/discord.go/snowflake"
	"github.com/discordgox/discord.go/types"
)

// CreateMessageParams defines the JSON payload and optional attachments for creating a message.
type CreateMessageParams struct {
	Content          option.Optional[string]                `json:"content,omitzero"`
	Nonce            option.Optional[string]                `json:"nonce,omitzero"`
	TTS              option.Optional[bool]                  `json:"tts,omitzero"`
	Embeds           []types.EmbedData                      `json:"embeds,omitzero"`
	AllowedMentions  *types.AllowedMentionsData             `json:"allowed_mentions,omitzero"`
	MessageReference *types.MessageReferenceData            `json:"message_reference,omitzero"`
	Components       []types.AnyComponent                   `json:"components,omitzero"`
	StickerIDs       []snowflake.ID                         `json:"sticker_ids,omitzero"`
	Attachments      []types.AttachmentData                 `json:"attachments,omitzero"`
	Flags            option.Optional[bitfield.MessageFlags] `json:"flags,omitzero"`
	EnforceNonce     option.Optional[bool]                  `json:"enforce_nonce,omitzero"`
	Poll             *types.PollData                        `json:"poll,omitzero"`

	Files []File `json:"-"`
}

// EditMessageParams defines the 3-state PATCH payload for editing an existing message.
type EditMessageParams struct {
	Content         option.Nullable[string]                    `json:"content,omitzero"`
	Embeds          option.Nullable[[]types.EmbedData]         `json:"embeds,omitzero"`
	Flags           option.Nullable[bitfield.MessageFlags]     `json:"flags,omitzero"`
	AllowedMentions option.Nullable[types.AllowedMentionsData] `json:"allowed_mentions,omitzero"`
	Components      option.Nullable[[]types.AnyComponent]      `json:"components,omitzero"`
	Attachments     option.Nullable[[]types.AttachmentData]    `json:"attachments,omitzero"`

	Files []File `json:"-"`
}

// GetMessagesParams configures pagination for listing channel messages.
type GetMessagesParams struct {
	Around snowflake.ID
	Before snowflake.ID
	After  snowflake.ID
	Limit  int
}

// ModifyChannelParams defines PATCH fields for updating a channel or thread.
type ModifyChannelParams struct {
	Name                 option.Optional[string]                          `json:"name,omitzero"`
	Topic                option.Nullable[string]                          `json:"topic,omitzero"`
	NSFW                 option.Nullable[bool]                            `json:"nsfw,omitzero"`
	Position             option.Nullable[int]                             `json:"position,omitzero"`
	RateLimitPerUser     option.Nullable[int]                             `json:"rate_limit_per_user,omitzero"`
	ParentID             option.Nullable[snowflake.ID]                    `json:"parent_id,omitzero"`
	PermissionOverwrites option.Nullable[[]types.PermissionOverwriteData] `json:"permission_overwrites,omitzero"`
	Archived             option.Optional[bool]                            `json:"archived,omitzero"`
	AutoArchiveDuration  option.Optional[int]                             `json:"auto_archive_duration,omitzero"`
	Locked               option.Optional[bool]                            `json:"locked,omitzero"`
	Flags                option.Optional[bitfield.ChannelFlags]           `json:"flags,omitzero"`
}

// GetGateway retrieves the public Gateway WebSocket URL.
func (c *Client) GetGateway(ctx context.Context, opts ...RequestOption) (string, error) {
	var res struct {
		URL string `json:"url"`
	}
	if err := c.Do(ctx, Request{Route: RouteGateway()}, &res, opts...); err != nil {
		return "", err
	}
	return res.URL, nil
}

// GetGatewayBot retrieves the bot Gateway URL, recommended shard count, and session start limits.
func (c *Client) GetGatewayBot(ctx context.Context, opts ...RequestOption) (*types.GatewayBotResponse, error) {
	var res types.GatewayBotResponse
	if err := c.Do(ctx, Request{Route: RouteGatewayBot()}, &res, opts...); err != nil {
		return nil, err
	}
	return &res, nil
}

// GetCurrentUser fetches the authenticated user (@me).
func (c *Client) GetCurrentUser(ctx context.Context, opts ...RequestOption) (*types.UserData, error) {
	var res types.UserData
	if err := c.Do(ctx, Request{Route: RouteCurrentUser()}, &res, opts...); err != nil {
		return nil, err
	}
	return &res, nil
}

// GetUser fetches a Discord user by ID.
func (c *Client) GetUser(ctx context.Context, userID snowflake.ID, opts ...RequestOption) (*types.UserData, error) {
	var res types.UserData
	if err := c.Do(ctx, Request{Route: RouteUser(userID)}, &res, opts...); err != nil {
		return nil, err
	}
	return &res, nil
}

// CreateDM opens or retrieves a DM channel with recipientID.
func (c *Client) CreateDM(ctx context.Context, recipientID snowflake.ID, opts ...RequestOption) (*types.ChannelData, error) {
	body := struct {
		RecipientID snowflake.ID `json:"recipient_id"`
	}{RecipientID: recipientID}
	var res types.ChannelData
	if err := c.Do(ctx, Request{Route: RouteCurrentUserChannels(), Body: body}, &res, opts...); err != nil {
		return nil, err
	}
	return &res, nil
}

// GetGuild fetches a guild by ID. If withCounts is true, approximate member/presence counts are included.
func (c *Client) GetGuild(ctx context.Context, guildID snowflake.ID, withCounts bool, opts ...RequestOption) (*types.GuildData, error) {
	q := make(url.Values)
	if withCounts {
		q.Set("with_counts", "true")
	}
	var res types.GuildData
	if err := c.Do(ctx, Request{Route: RouteGuild(guildID), Query: q}, &res, opts...); err != nil {
		return nil, err
	}
	return &res, nil
}

// GetGuildChannels fetches all non-thread channels in a guild.
func (c *Client) GetGuildChannels(ctx context.Context, guildID snowflake.ID, opts ...RequestOption) ([]types.ChannelData, error) {
	var res []types.ChannelData
	if err := c.Do(ctx, Request{Route: RouteGuildChannels(guildID)}, &res, opts...); err != nil {
		return nil, err
	}
	return res, nil
}

// GetChannel fetches a channel or thread by ID.
func (c *Client) GetChannel(ctx context.Context, channelID snowflake.ID, opts ...RequestOption) (*types.ChannelData, error) {
	var res types.ChannelData
	if err := c.Do(ctx, Request{Route: RouteChannel(http.MethodGet, channelID)}, &res, opts...); err != nil {
		return nil, err
	}
	return &res, nil
}

// ModifyChannel updates a channel or thread's settings.
func (c *Client) ModifyChannel(ctx context.Context, channelID snowflake.ID, params ModifyChannelParams, opts ...RequestOption) (*types.ChannelData, error) {
	var res types.ChannelData
	if err := c.Do(ctx, Request{Route: RouteChannel(http.MethodPatch, channelID), Body: params}, &res, opts...); err != nil {
		return nil, err
	}
	return &res, nil
}

// DeleteChannel deletes a guild channel or closes a DM channel.
func (c *Client) DeleteChannel(ctx context.Context, channelID snowflake.ID, opts ...RequestOption) (*types.ChannelData, error) {
	var res types.ChannelData
	if err := c.Do(ctx, Request{Route: RouteChannel(http.MethodDelete, channelID)}, &res, opts...); err != nil {
		return nil, err
	}
	return &res, nil
}

// TriggerTyping triggers the typing indicator in channelID.
func (c *Client) TriggerTyping(ctx context.Context, channelID snowflake.ID, opts ...RequestOption) error {
	return c.Do(ctx, Request{Route: RouteChannelTyping(channelID)}, nil, opts...)
}

// CreateMessage sends a message (and optional multipart files) to channelID.
func (c *Client) CreateMessage(ctx context.Context, channelID snowflake.ID, params CreateMessageParams, opts ...RequestOption) (*types.MessageData, error) {
	var res types.MessageData
	req := Request{
		Route: RouteChannelMessages(http.MethodPost, channelID),
		Body:  params,
		Files: params.Files,
	}
	if err := c.Do(ctx, req, &res, opts...); err != nil {
		return nil, err
	}
	return &res, nil
}

// GetMessage fetches a single message in channelID.
func (c *Client) GetMessage(ctx context.Context, channelID, messageID snowflake.ID, opts ...RequestOption) (*types.MessageData, error) {
	var res types.MessageData
	if err := c.Do(ctx, Request{Route: RouteChannelMessage(http.MethodGet, channelID, messageID)}, &res, opts...); err != nil {
		return nil, err
	}
	return &res, nil
}

// GetMessages fetches a page of messages in channelID.
func (c *Client) GetMessages(ctx context.Context, channelID snowflake.ID, params GetMessagesParams, opts ...RequestOption) ([]types.MessageData, error) {
	q := make(url.Values)
	if params.Around != 0 {
		q.Set("around", params.Around.String())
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
	var res []types.MessageData
	if err := c.Do(ctx, Request{Route: RouteChannelMessages(http.MethodGet, channelID), Query: q}, &res, opts...); err != nil {
		return nil, err
	}
	return res, nil
}

// EditMessage edits an existing message in channelID.
func (c *Client) EditMessage(ctx context.Context, channelID, messageID snowflake.ID, params EditMessageParams, opts ...RequestOption) (*types.MessageData, error) {
	var res types.MessageData
	req := Request{
		Route: RouteChannelMessage(http.MethodPatch, channelID, messageID),
		Body:  params,
		Files: params.Files,
	}
	if err := c.Do(ctx, req, &res, opts...); err != nil {
		return nil, err
	}
	return &res, nil
}

// DeleteMessage deletes a message in channelID.
func (c *Client) DeleteMessage(ctx context.Context, channelID, messageID snowflake.ID, opts ...RequestOption) error {
	return c.Do(ctx, Request{Route: RouteChannelMessage(http.MethodDelete, channelID, messageID)}, nil, opts...)
}

// BulkDeleteMessages deletes 2..100 recent messages in channelID.
func (c *Client) BulkDeleteMessages(ctx context.Context, channelID snowflake.ID, messageIDs []snowflake.ID, opts ...RequestOption) error {
	body := struct {
		Messages []snowflake.ID `json:"messages"`
	}{Messages: messageIDs}
	return c.Do(ctx, Request{Route: RouteChannelMessagesBulkDelete(channelID), Body: body}, nil, opts...)
}

// CreateReaction adds the bot's reaction to a message.
func (c *Client) CreateReaction(ctx context.Context, channelID, messageID snowflake.ID, emoji string, opts ...RequestOption) error {
	return c.Do(ctx, Request{Route: RouteMessageReactionOwn(http.MethodPut, channelID, messageID, emoji)}, nil, opts...)
}

// DeleteOwnReaction removes the bot's reaction from a message.
func (c *Client) DeleteOwnReaction(ctx context.Context, channelID, messageID snowflake.ID, emoji string, opts ...RequestOption) error {
	return c.Do(ctx, Request{Route: RouteMessageReactionOwn(http.MethodDelete, channelID, messageID, emoji)}, nil, opts...)
}

// EndPoll immediately expires a poll on a message.
func (c *Client) EndPoll(ctx context.Context, channelID, messageID snowflake.ID, opts ...RequestOption) (*types.MessageData, error) {
	var res types.MessageData
	if err := c.Do(ctx, Request{Route: RoutePollExpire(channelID, messageID)}, &res, opts...); err != nil {
		return nil, err
	}
	return &res, nil
}

// GetGlobalCommands lists all global application commands for appID.
func (c *Client) GetGlobalCommands(ctx context.Context, appID snowflake.ID, withLocalizations bool, opts ...RequestOption) ([]types.ApplicationCommandData, error) {
	q := make(url.Values)
	if withLocalizations {
		q.Set("with_localizations", "true")
	}
	var res []types.ApplicationCommandData
	if err := c.Do(ctx, Request{Route: RouteGlobalApplicationCommands(http.MethodGet, appID), Query: q}, &res, opts...); err != nil {
		return nil, err
	}
	return res, nil
}

// CreateGlobalCommand registers or updates a single global application command.
func (c *Client) CreateGlobalCommand(ctx context.Context, appID snowflake.ID, cmd types.ApplicationCommandData, opts ...RequestOption) (*types.ApplicationCommandData, error) {
	var res types.ApplicationCommandData
	if err := c.Do(ctx, Request{Route: RouteGlobalApplicationCommands(http.MethodPost, appID), Body: cmd}, &res, opts...); err != nil {
		return nil, err
	}
	return &res, nil
}

// BulkOverwriteGlobalCommands replaces all global application commands for appID.
func (c *Client) BulkOverwriteGlobalCommands(ctx context.Context, appID snowflake.ID, cmds []types.ApplicationCommandData, opts ...RequestOption) ([]types.ApplicationCommandData, error) {
	var res []types.ApplicationCommandData
	if err := c.Do(ctx, Request{Route: RouteGlobalApplicationCommands(http.MethodPut, appID), Body: cmds}, &res, opts...); err != nil {
		return nil, err
	}
	return res, nil
}

// GetGuildCommands lists all guild-scoped application commands for appID and guildID.
func (c *Client) GetGuildCommands(ctx context.Context, appID, guildID snowflake.ID, withLocalizations bool, opts ...RequestOption) ([]types.ApplicationCommandData, error) {
	q := make(url.Values)
	if withLocalizations {
		q.Set("with_localizations", "true")
	}
	var res []types.ApplicationCommandData
	if err := c.Do(ctx, Request{Route: RouteGuildApplicationCommands(http.MethodGet, appID, guildID), Query: q}, &res, opts...); err != nil {
		return nil, err
	}
	return res, nil
}

// BulkOverwriteGuildCommands replaces all guild-scoped application commands for appID and guildID.
func (c *Client) BulkOverwriteGuildCommands(ctx context.Context, appID, guildID snowflake.ID, cmds []types.ApplicationCommandData, opts ...RequestOption) ([]types.ApplicationCommandData, error) {
	var res []types.ApplicationCommandData
	if err := c.Do(ctx, Request{Route: RouteGuildApplicationCommands(http.MethodPut, appID, guildID), Body: cmds}, &res, opts...); err != nil {
		return nil, err
	}
	return res, nil
}

// CreateInteractionResponse responds to an incoming Discord Interaction (with optional files and ?with_response=true).
func (c *Client) CreateInteractionResponse(
	ctx context.Context,
	interactionID snowflake.ID,
	token string,
	resp types.InteractionCallbackResponse,
	files []File,
	withResponse bool,
	opts ...RequestOption,
) (*types.MessageData, error) {
	q := make(url.Values)
	if withResponse {
		q.Set("with_response", "true")
	}
	req := Request{
		Route:           RouteInteractionCallback(interactionID, token),
		Body:            resp,
		Files:           files,
		Query:           q,
		Unauthenticated: true,
	}
	if !withResponse {
		return nil, c.Do(ctx, req, nil, opts...)
	}
	var wrapper struct {
		Resource struct {
			Message *types.MessageData `json:"message,omitzero"`
		} `json:"resource,omitzero"`
	}
	if err := c.Do(ctx, req, &wrapper, opts...); err != nil {
		return nil, err
	}
	return wrapper.Resource.Message, nil
}

// GetOriginalInteractionResponse fetches the initial interaction response message.
func (c *Client) GetOriginalInteractionResponse(ctx context.Context, appID snowflake.ID, token string, opts ...RequestOption) (*types.MessageData, error) {
	var res types.MessageData
	req := Request{
		Route:           RouteWebhookMessage(http.MethodGet, appID, token, "@original"),
		Unauthenticated: true,
	}
	if err := c.Do(ctx, req, &res, opts...); err != nil {
		return nil, err
	}
	return &res, nil
}

// EditOriginalInteractionResponse edits the initial interaction response message.
func (c *Client) EditOriginalInteractionResponse(ctx context.Context, appID snowflake.ID, token string, params EditMessageParams, opts ...RequestOption) (*types.MessageData, error) {
	var res types.MessageData
	req := Request{
		Route:           RouteWebhookMessage(http.MethodPatch, appID, token, "@original"),
		Body:            params,
		Files:           params.Files,
		Unauthenticated: true,
	}
	if err := c.Do(ctx, req, &res, opts...); err != nil {
		return nil, err
	}
	return &res, nil
}

// DeleteOriginalInteractionResponse deletes the initial interaction response message.
func (c *Client) DeleteOriginalInteractionResponse(ctx context.Context, appID snowflake.ID, token string, opts ...RequestOption) error {
	req := Request{
		Route:           RouteWebhookMessage(http.MethodDelete, appID, token, "@original"),
		Unauthenticated: true,
	}
	return c.Do(ctx, req, nil, opts...)
}

// CreateFollowupMessage sends an additional followup message for an interaction.
func (c *Client) CreateFollowupMessage(ctx context.Context, appID snowflake.ID, token string, params CreateMessageParams, opts ...RequestOption) (*types.MessageData, error) {
	var res types.MessageData
	req := Request{
		Route:           RouteWebhookExecute(appID, token),
		Body:            params,
		Files:           params.Files,
		Unauthenticated: true,
	}
	if err := c.Do(ctx, req, &res, opts...); err != nil {
		return nil, err
	}
	return &res, nil
}

// EditFollowupMessage edits a previously sent followup message.
func (c *Client) EditFollowupMessage(ctx context.Context, appID snowflake.ID, token string, messageID snowflake.ID, params EditMessageParams, opts ...RequestOption) (*types.MessageData, error) {
	var res types.MessageData
	req := Request{
		Route:           RouteWebhookMessage(http.MethodPatch, appID, token, messageID.String()),
		Body:            params,
		Files:           params.Files,
		Unauthenticated: true,
	}
	if err := c.Do(ctx, req, &res, opts...); err != nil {
		return nil, err
	}
	return &res, nil
}

// DeleteFollowupMessage deletes a previously sent followup message.
func (c *Client) DeleteFollowupMessage(ctx context.Context, appID snowflake.ID, token string, messageID snowflake.ID, opts ...RequestOption) error {
	req := Request{
		Route:           RouteWebhookMessage(http.MethodDelete, appID, token, messageID.String()),
		Unauthenticated: true,
	}
	return c.Do(ctx, req, nil, opts...)
}
