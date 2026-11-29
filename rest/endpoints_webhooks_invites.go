package rest

import (
	"context"
	"net/http"
	"net/url"

	"github.com/discordgox/discord.go/bitfield"
	"github.com/discordgox/discord.go/option"
	"github.com/discordgox/discord.go/snowflake"
	"github.com/discordgox/discord.go/types"
)

// CreateWebhookParams configures POST /channels/{channel.id}/webhooks.
type CreateWebhookParams struct {
	Name   string                  `json:"name"`
	Avatar option.Nullable[string] `json:"avatar,omitzero"`
}

// CreateWebhook creates a new webhook in channelID.
func (c *Client) CreateWebhook(ctx context.Context, channelID snowflake.ID, params CreateWebhookParams, opts ...RequestOption) (*types.WebhookData, error) {
	return doPtr[types.WebhookData](c, ctx, Request{Route: RouteChannelWebhooks(http.MethodPost, channelID), Body: params}, opts...)
}

// GetChannelWebhooks lists webhooks belonging to channelID.
func (c *Client) GetChannelWebhooks(ctx context.Context, channelID snowflake.ID, opts ...RequestOption) ([]types.WebhookData, error) {
	return doVal[[]types.WebhookData](c, ctx, Request{Route: RouteChannelWebhooks(http.MethodGet, channelID)}, opts...)
}

// GetGuildWebhooks lists all webhooks in guildID.
func (c *Client) GetGuildWebhooks(ctx context.Context, guildID snowflake.ID, opts ...RequestOption) ([]types.WebhookData, error) {
	return doVal[[]types.WebhookData](c, ctx, Request{Route: RouteGuildWebhooks(guildID)}, opts...)
}

// GetWebhook fetches a webhook by ID using bot authentication.
func (c *Client) GetWebhook(ctx context.Context, webhookID snowflake.ID, opts ...RequestOption) (*types.WebhookData, error) {
	return doPtr[types.WebhookData](c, ctx, Request{Route: RouteWebhook(http.MethodGet, webhookID)}, opts...)
}

// GetWebhookWithToken fetches a webhook by ID and token without bot authentication.
func (c *Client) GetWebhookWithToken(ctx context.Context, webhookID snowflake.ID, token string, opts ...RequestOption) (*types.WebhookData, error) {
	return doPtr[types.WebhookData](c, ctx, Request{
		Route:           RouteWebhookWithToken(http.MethodGet, webhookID, token),
		Unauthenticated: true,
	}, opts...)
}

// ModifyWebhookParams configures PATCH /webhooks/{webhook.id} and PATCH /webhooks/{webhook.id}/{token}.
type ModifyWebhookParams struct {
	Name      option.Optional[string]       `json:"name,omitzero"`
	Avatar    option.Nullable[string]       `json:"avatar,omitzero"`
	ChannelID option.Optional[snowflake.ID] `json:"channel_id,omitzero"`
}

// ModifyWebhook modifies a webhook using bot authentication.
func (c *Client) ModifyWebhook(ctx context.Context, webhookID snowflake.ID, params ModifyWebhookParams, opts ...RequestOption) (*types.WebhookData, error) {
	return doPtr[types.WebhookData](c, ctx, Request{Route: RouteWebhook(http.MethodPatch, webhookID), Body: params}, opts...)
}

// ModifyWebhookWithToken modifies a webhook by ID and token without bot authentication.
func (c *Client) ModifyWebhookWithToken(ctx context.Context, webhookID snowflake.ID, token string, params ModifyWebhookParams, opts ...RequestOption) (*types.WebhookData, error) {
	return doPtr[types.WebhookData](c, ctx, Request{
		Route:           RouteWebhookWithToken(http.MethodPatch, webhookID, token),
		Body:            params,
		Unauthenticated: true,
	}, opts...)
}

// DeleteWebhook permanently deletes a webhook using bot authentication.
func (c *Client) DeleteWebhook(ctx context.Context, webhookID snowflake.ID, opts ...RequestOption) error {
	return c.Do(ctx, Request{Route: RouteWebhook(http.MethodDelete, webhookID)}, nil, opts...)
}

// DeleteWebhookWithToken permanently deletes a webhook using its token.
func (c *Client) DeleteWebhookWithToken(ctx context.Context, webhookID snowflake.ID, token string, opts ...RequestOption) error {
	return c.Do(ctx, Request{
		Route:           RouteWebhookWithToken(http.MethodDelete, webhookID, token),
		Unauthenticated: true,
	}, nil, opts...)
}

// ExecuteWebhookParams configures POST /webhooks/{webhook.id}/{webhook.token}.
type ExecuteWebhookParams struct {
	Content         option.Optional[string]                `json:"content,omitzero"`
	Username        option.Optional[string]                `json:"username,omitzero"`
	AvatarURL       option.Optional[string]                `json:"avatar_url,omitzero"`
	TTS             option.Optional[bool]                  `json:"tts,omitzero"`
	Embeds          []types.EmbedData                      `json:"embeds,omitzero"`
	AllowedMentions *types.AllowedMentionsData             `json:"allowed_mentions,omitzero"`
	Components      []types.AnyComponent                   `json:"components,omitzero"`
	Attachments     []types.AttachmentData                 `json:"attachments,omitzero"`
	Flags           option.Optional[bitfield.MessageFlags] `json:"flags,omitzero"`
	ThreadName      option.Optional[string]                `json:"thread_name,omitzero"`
	AppliedTags     []snowflake.ID                         `json:"applied_tags,omitzero"`
	Poll            *types.PollData                        `json:"poll,omitzero"`

	Wait           bool         `json:"-"`
	ThreadID       snowflake.ID `json:"-"`
	WithComponents bool         `json:"-"`
	Files          []File       `json:"-"`
}

// ExecuteWebhook posts a message via webhook. When params.Wait is true, returns the created MessageData.
func (c *Client) ExecuteWebhook(ctx context.Context, webhookID snowflake.ID, token string, params ExecuteWebhookParams, opts ...RequestOption) (*types.MessageData, error) {
	q := make(url.Values)
	if params.Wait {
		q.Set("wait", "true")
	}
	if params.ThreadID != 0 {
		q.Set("thread_id", params.ThreadID.String())
	}
	if params.WithComponents {
		q.Set("with_components", "true")
	}
	req := Request{
		Route:           RouteWebhookExecute(webhookID, token),
		Body:            params,
		Files:           params.Files,
		Query:           q,
		Unauthenticated: true,
	}
	if !params.Wait {
		return nil, c.Do(ctx, req, nil, opts...)
	}
	return doPtr[types.MessageData](c, ctx, req, opts...)
}

// GetWebhookMessage fetches a previously sent webhook message.
func (c *Client) GetWebhookMessage(ctx context.Context, webhookID snowflake.ID, token string, messageID snowflake.ID, threadID snowflake.ID, opts ...RequestOption) (*types.MessageData, error) {
	q := make(url.Values)
	if threadID != 0 {
		q.Set("thread_id", threadID.String())
	}
	return doPtr[types.MessageData](c, ctx, Request{
		Route:           RouteWebhookMessage(http.MethodGet, webhookID, token, messageID.String()),
		Query:           q,
		Unauthenticated: true,
	}, opts...)
}

// EditWebhookMessage edits a previously sent webhook message.
func (c *Client) EditWebhookMessage(ctx context.Context, webhookID snowflake.ID, token string, messageID snowflake.ID, threadID snowflake.ID, params EditMessageParams, opts ...RequestOption) (*types.MessageData, error) {
	q := make(url.Values)
	if threadID != 0 {
		q.Set("thread_id", threadID.String())
	}
	return doPtr[types.MessageData](c, ctx, Request{
		Route:           RouteWebhookMessage(http.MethodPatch, webhookID, token, messageID.String()),
		Body:            params,
		Files:           params.Files,
		Query:           q,
		Unauthenticated: true,
	}, opts...)
}

// DeleteWebhookMessage deletes a webhook message.
func (c *Client) DeleteWebhookMessage(ctx context.Context, webhookID snowflake.ID, token string, messageID snowflake.ID, threadID snowflake.ID, opts ...RequestOption) error {
	q := make(url.Values)
	if threadID != 0 {
		q.Set("thread_id", threadID.String())
	}
	return c.Do(ctx, Request{
		Route:           RouteWebhookMessage(http.MethodDelete, webhookID, token, messageID.String()),
		Query:           q,
		Unauthenticated: true,
	}, nil, opts...)
}

// GetInviteParams configures GET /invites/{invite.code}.
type GetInviteParams struct {
	WithCounts            bool
	WithExpiration        bool
	GuildScheduledEventID snowflake.ID
}

// GetInvite fetches an InviteData by its invite code.
func (c *Client) GetInvite(ctx context.Context, code string, params GetInviteParams, opts ...RequestOption) (*types.InviteData, error) {
	q := make(url.Values)
	if params.WithCounts {
		q.Set("with_counts", "true")
	}
	if params.WithExpiration {
		q.Set("with_expiration", "true")
	}
	if params.GuildScheduledEventID != 0 {
		q.Set("guild_scheduled_event_id", params.GuildScheduledEventID.String())
	}
	return doPtr[types.InviteData](c, ctx, Request{Route: RouteInvite(http.MethodGet, code), Query: q}, opts...)
}

// DeleteInvite revokes an invite code.
func (c *Client) DeleteInvite(ctx context.Context, code string, opts ...RequestOption) (*types.InviteData, error) {
	return doPtr[types.InviteData](c, ctx, Request{Route: RouteInvite(http.MethodDelete, code)}, opts...)
}

// GetChannelInvites lists invites targeting channelID.
func (c *Client) GetChannelInvites(ctx context.Context, channelID snowflake.ID, opts ...RequestOption) ([]types.InviteData, error) {
	return doVal[[]types.InviteData](c, ctx, Request{Route: RouteChannelInvites(http.MethodGet, channelID)}, opts...)
}

// CreateChannelInviteParams configures POST /channels/{channel.id}/invites.
type CreateChannelInviteParams struct {
	MaxAge              option.Optional[int]                    `json:"max_age,omitzero"`
	MaxUses             option.Optional[int]                    `json:"max_uses,omitzero"`
	Temporary           option.Optional[bool]                   `json:"temporary,omitzero"`
	Unique              option.Optional[bool]                   `json:"unique,omitzero"`
	TargetType          option.Optional[types.InviteTargetType] `json:"target_type,omitzero"`
	TargetUserID        option.Optional[snowflake.ID]           `json:"target_user_id,omitzero"`
	TargetApplicationID option.Optional[snowflake.ID]           `json:"target_application_id,omitzero"`
}

// CreateChannelInvite creates a new invite for channelID.
func (c *Client) CreateChannelInvite(ctx context.Context, channelID snowflake.ID, params CreateChannelInviteParams, opts ...RequestOption) (*types.InviteData, error) {
	return doPtr[types.InviteData](c, ctx, Request{Route: RouteChannelInvites(http.MethodPost, channelID), Body: params}, opts...)
}

// GetGuildInvites lists all invites in guildID.
func (c *Client) GetGuildInvites(ctx context.Context, guildID snowflake.ID, opts ...RequestOption) ([]types.InviteData, error) {
	return doVal[[]types.InviteData](c, ctx, Request{Route: RouteGuildInvites(guildID)}, opts...)
}
