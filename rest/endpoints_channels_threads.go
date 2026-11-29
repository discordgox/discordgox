package rest

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"time"

	"github.com/discordgox/discord.go/bitfield"
	"github.com/discordgox/discord.go/option"
	"github.com/discordgox/discord.go/snowflake"
	"github.com/discordgox/discord.go/types"
)

// EditChannelPermissionsParams configures PUT /channels/{channel.id}/permissions/{overwrite.id}.
type EditChannelPermissionsParams struct {
	Allow option.Nullable[bitfield.Permissions] `json:"allow,omitzero"`
	Deny  option.Nullable[bitfield.Permissions] `json:"deny,omitzero"`
	Type  types.OverwriteType                   `json:"type"`
}

// EditChannelPermissions creates or replaces a channel permission overwrite for a role or member.
func (c *Client) EditChannelPermissions(ctx context.Context, channelID, overwriteID snowflake.ID, params EditChannelPermissionsParams, opts ...RequestOption) error {
	return c.Do(ctx, Request{Route: RouteChannelPermission(http.MethodPut, channelID, overwriteID), Body: params}, nil, opts...)
}

// DeleteChannelPermission removes a permission overwrite from channelID.
func (c *Client) DeleteChannelPermission(ctx context.Context, channelID, overwriteID snowflake.ID, opts ...RequestOption) error {
	return c.Do(ctx, Request{Route: RouteChannelPermission(http.MethodDelete, channelID, overwriteID)}, nil, opts...)
}

// FollowAnnouncementChannel subscribes webhookChannelID to announcement channelID.
func (c *Client) FollowAnnouncementChannel(ctx context.Context, channelID, webhookChannelID snowflake.ID, opts ...RequestOption) (*types.FollowedChannelData, error) {
	body := struct {
		WebhookChannelID snowflake.ID `json:"webhook_channel_id"`
	}{WebhookChannelID: webhookChannelID}
	return doPtr[types.FollowedChannelData](c, ctx, Request{Route: RouteChannelFollowers(channelID), Body: body}, opts...)
}

// GetPinnedMessages fetches all pinned messages in channelID.
func (c *Client) GetPinnedMessages(ctx context.Context, channelID snowflake.ID, opts ...RequestOption) ([]types.MessageData, error) {
	return doVal[[]types.MessageData](c, ctx, Request{Route: RouteChannelPins(channelID)}, opts...)
}

// PinMessage pins messageID in channelID.
func (c *Client) PinMessage(ctx context.Context, channelID, messageID snowflake.ID, opts ...RequestOption) error {
	return c.Do(ctx, Request{Route: RouteChannelPin(http.MethodPut, channelID, messageID)}, nil, opts...)
}

// UnpinMessage unpins messageID in channelID.
func (c *Client) UnpinMessage(ctx context.Context, channelID, messageID snowflake.ID, opts ...RequestOption) error {
	return c.Do(ctx, Request{Route: RouteChannelPin(http.MethodDelete, channelID, messageID)}, nil, opts...)
}

// CrosspostMessage publishes a message in an announcement channel to all following channels.
func (c *Client) CrosspostMessage(ctx context.Context, channelID, messageID snowflake.ID, opts ...RequestOption) (*types.MessageData, error) {
	return doPtr[types.MessageData](c, ctx, Request{Route: RouteChannelMessageCrosspost(channelID, messageID)}, opts...)
}

// StartThreadParams configures creating a thread from or without an existing message.
type StartThreadParams struct {
	Name                string                             `json:"name"`
	AutoArchiveDuration option.Optional[int]               `json:"auto_archive_duration,omitzero"`
	Type                option.Optional[types.ChannelType] `json:"type,omitzero"`
	Invitable           option.Optional[bool]              `json:"invitable,omitzero"`
	RateLimitPerUser    option.Nullable[int]               `json:"rate_limit_per_user,omitzero"`
}

// StartThreadFromMessage creates a public/announcement thread from messageID.
func (c *Client) StartThreadFromMessage(ctx context.Context, channelID, messageID snowflake.ID, params StartThreadParams, opts ...RequestOption) (*types.ChannelData, error) {
	return doPtr[types.ChannelData](c, ctx, Request{Route: RouteChannelMessageThreads(channelID, messageID), Body: params}, opts...)
}

// StartThreadWithoutMessage creates a new public or private thread without a starter message.
func (c *Client) StartThreadWithoutMessage(ctx context.Context, channelID snowflake.ID, params StartThreadParams, opts ...RequestOption) (*types.ChannelData, error) {
	return doPtr[types.ChannelData](c, ctx, Request{Route: RouteChannelThreads(channelID), Body: params}, opts...)
}

// StartForumThreadParams configures POST /channels/{channel.id}/threads in a Forum or Media channel.
type StartForumThreadParams struct {
	Name                string               `json:"name"`
	AutoArchiveDuration option.Optional[int] `json:"auto_archive_duration,omitzero"`
	RateLimitPerUser    option.Nullable[int] `json:"rate_limit_per_user,omitzero"`
	Message             CreateMessageParams  `json:"message"`
	AppliedTags         []snowflake.ID       `json:"applied_tags,omitzero"`

	Files []File `json:"-"`
}

// StartThreadInForumOrMedia creates a new post/thread in a Forum or Media channel.
func (c *Client) StartThreadInForumOrMedia(ctx context.Context, channelID snowflake.ID, params StartForumThreadParams, opts ...RequestOption) (*types.ChannelData, error) {
	files := params.Files
	if len(files) == 0 && len(params.Message.Files) > 0 {
		files = params.Message.Files
	}
	return doPtr[types.ChannelData](c, ctx, Request{
		Route: RouteChannelThreads(channelID),
		Body:  params,
		Files: files,
	}, opts...)
}

// JoinThread adds the bot user to threadID.
func (c *Client) JoinThread(ctx context.Context, threadID snowflake.ID, opts ...RequestOption) error {
	return c.Do(ctx, Request{Route: RouteThreadMemberOwn(http.MethodPut, threadID)}, nil, opts...)
}

// AddThreadMember adds userID to threadID.
func (c *Client) AddThreadMember(ctx context.Context, threadID, userID snowflake.ID, opts ...RequestOption) error {
	return c.Do(ctx, Request{Route: RouteThreadMember(http.MethodPut, threadID, userID)}, nil, opts...)
}

// LeaveThread removes the bot user from threadID.
func (c *Client) LeaveThread(ctx context.Context, threadID snowflake.ID, opts ...RequestOption) error {
	return c.Do(ctx, Request{Route: RouteThreadMemberOwn(http.MethodDelete, threadID)}, nil, opts...)
}

// RemoveThreadMember removes userID from threadID.
func (c *Client) RemoveThreadMember(ctx context.Context, threadID, userID snowflake.ID, opts ...RequestOption) error {
	return c.Do(ctx, Request{Route: RouteThreadMember(http.MethodDelete, threadID, userID)}, nil, opts...)
}

// GetThreadMember fetches a ThreadMemberData entry for userID in threadID.
func (c *Client) GetThreadMember(ctx context.Context, threadID, userID snowflake.ID, withMember bool, opts ...RequestOption) (*types.ThreadMemberData, error) {
	q := make(url.Values)
	if withMember {
		q.Set("with_member", "true")
	}
	return doPtr[types.ThreadMemberData](c, ctx, Request{Route: RouteThreadMember(http.MethodGet, threadID, userID), Query: q}, opts...)
}

// ListThreadMembersParams configures GET /channels/{channel.id}/thread-members.
type ListThreadMembersParams struct {
	WithMember bool
	After      snowflake.ID
	Limit      int
}

// ListThreadMembers lists members of threadID.
func (c *Client) ListThreadMembers(ctx context.Context, threadID snowflake.ID, params ListThreadMembersParams, opts ...RequestOption) ([]types.ThreadMemberData, error) {
	q := make(url.Values)
	if params.WithMember {
		q.Set("with_member", "true")
	}
	if params.After != 0 {
		q.Set("after", params.After.String())
	}
	if params.Limit > 0 {
		q.Set("limit", strconv.Itoa(params.Limit))
	}
	return doVal[[]types.ThreadMemberData](c, ctx, Request{Route: RouteThreadMembers(threadID), Query: q}, opts...)
}

// ListActiveGuildThreads returns all active threads across guildID.
func (c *Client) ListActiveGuildThreads(ctx context.Context, guildID snowflake.ID, opts ...RequestOption) (*types.ActiveThreadsResponseData, error) {
	return doPtr[types.ActiveThreadsResponseData](c, ctx, Request{Route: RouteGuildActiveThreads(guildID)}, opts...)
}

// ListArchivedThreadsParams configures archived thread listing endpoints.
type ListArchivedThreadsParams struct {
	Before time.Time
	Limit  int
}

func archivedThreadsQuery(params ListArchivedThreadsParams) url.Values {
	q := make(url.Values)
	if !params.Before.IsZero() {
		q.Set("before", params.Before.UTC().Format(time.RFC3339))
	}
	if params.Limit > 0 {
		q.Set("limit", strconv.Itoa(params.Limit))
	}
	return q
}

// ListPublicArchivedThreads fetches archived public threads in channelID.
func (c *Client) ListPublicArchivedThreads(ctx context.Context, channelID snowflake.ID, params ListArchivedThreadsParams, opts ...RequestOption) (*types.ArchivedThreadsResponseData, error) {
	return doPtr[types.ArchivedThreadsResponseData](c, ctx, Request{
		Route: RouteChannelPublicArchivedThreads(channelID),
		Query: archivedThreadsQuery(params),
	}, opts...)
}

// ListPrivateArchivedThreads fetches archived private threads in channelID.
func (c *Client) ListPrivateArchivedThreads(ctx context.Context, channelID snowflake.ID, params ListArchivedThreadsParams, opts ...RequestOption) (*types.ArchivedThreadsResponseData, error) {
	return doPtr[types.ArchivedThreadsResponseData](c, ctx, Request{
		Route: RouteChannelPrivateArchivedThreads(channelID),
		Query: archivedThreadsQuery(params),
	}, opts...)
}

// ListJoinedPrivateArchivedThreads fetches archived private threads in channelID that the bot joined.
func (c *Client) ListJoinedPrivateArchivedThreads(ctx context.Context, channelID snowflake.ID, before snowflake.ID, limit int, opts ...RequestOption) (*types.ArchivedThreadsResponseData, error) {
	q := make(url.Values)
	if before != 0 {
		q.Set("before", before.String())
	}
	if limit > 0 {
		q.Set("limit", strconv.Itoa(limit))
	}
	return doPtr[types.ArchivedThreadsResponseData](c, ctx, Request{
		Route: RouteChannelJoinedPrivateArchivedThreads(channelID),
		Query: q,
	}, opts...)
}
