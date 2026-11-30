package discord

import (
	"context"
	"iter"
	"slices"

	"github.com/discordgox/discordgox/builders"
	"github.com/discordgox/discordgox/option"
	"github.com/discordgox/discordgox/rest"
	"github.com/discordgox/discordgox/snowflake"
	"github.com/discordgox/discordgox/types"
)

// Messages returns a ChannelMessageManager for this channel.
func (ch *Channel) Messages() ChannelMessageManager {
	if ch == nil {
		return ChannelMessageManager{}
	}
	return ChannelMessageManager{c: ch.Client, channelID: ch.Data.ID}
}

// Threads returns a ChannelThreadManager for this channel.
func (ch *Channel) Threads() ChannelThreadManager {
	if ch == nil {
		return ChannelThreadManager{}
	}
	return ChannelThreadManager{c: ch.Client, channelID: ch.Data.ID}
}

// Overwrites returns a ChannelOverwriteManager for this channel.
func (ch *Channel) Overwrites() ChannelOverwriteManager {
	if ch == nil {
		return ChannelOverwriteManager{}
	}
	return ChannelOverwriteManager{c: ch.Client, channelID: ch.Data.ID}
}

// Pins returns a ChannelPinManager for this channel.
func (ch *Channel) Pins() ChannelPinManager {
	if ch == nil {
		return ChannelPinManager{}
	}
	return ChannelPinManager{c: ch.Client, channelID: ch.Data.ID}
}

// Webhooks returns a ChannelWebhookManager for this channel.
func (ch *Channel) Webhooks() ChannelWebhookManager {
	if ch == nil {
		return ChannelWebhookManager{}
	}
	return ChannelWebhookManager{c: ch.Client, channelID: ch.Data.ID}
}

// Invites returns a ChannelInviteManager for this channel.
func (ch *Channel) Invites() ChannelInviteManager {
	if ch == nil {
		return ChannelInviteManager{}
	}
	return ChannelInviteManager{c: ch.Client, channelID: ch.Data.ID}
}

// ChannelMessageManager reads, sends, edits, and deletes messages in one channel.
type ChannelMessageManager struct {
	c         *Client
	channelID Snowflake
}

// Cache returns a cached message from this channel, if present.
func (m ChannelMessageManager) Cache(messageID Snowflake) (*Message, bool) {
	msg, ok, _ := m.CacheCtx(context.Background(), messageID)
	return msg, ok
}

// CacheCtx returns a cached message from this channel using ctx and returns any store error.
func (m ChannelMessageManager) CacheCtx(ctx context.Context, messageID Snowflake) (*Message, bool, error) {
	if m.c == nil || m.c.Messages == nil {
		return nil, false, nil
	}
	return m.c.Messages.CacheCtx(ctx, m.channelID, messageID)
}

// CacheAll returns all cached messages currently stored for this channel.
func (m ChannelMessageManager) CacheAll(ctx context.Context) ([]*Message, error) {
	if m.c == nil || m.c.State == nil {
		return nil, nil
	}
	raw, err := m.c.State.ChannelMessages(ctx, m.channelID)
	if err != nil {
		return nil, err
	}
	out := make([]*Message, 0, len(raw))
	for _, msg := range raw {
		out = append(out, m.c.wrapMessage(msg, false))
	}
	return out, nil
}

// Fetch retrieves messageID from REST and updates the cache.
func (m ChannelMessageManager) Fetch(ctx context.Context, messageID Snowflake, opts ...rest.RequestOption) (*Message, error) {
	data, err := m.c.REST.GetMessage(ctx, m.channelID, messageID, opts...)
	if err != nil {
		return nil, err
	}
	return cacheMessageSnapshot(ctx, m.c, data), nil
}

// FetchMany retrieves a page of messages matching params from REST and caches them.
func (m ChannelMessageManager) FetchMany(ctx context.Context, params rest.GetMessagesParams, opts ...rest.RequestOption) ([]*Message, error) {
	raw, err := m.c.REST.GetMessages(ctx, m.channelID, params, opts...)
	if err != nil {
		return nil, err
	}
	out := make([]*Message, 0, len(raw))
	for i := range raw {
		out = append(out, cacheMessageSnapshot(ctx, m.c, &raw[i]))
	}
	return out, nil
}

// Paginate iterates through channel message history via REST, caching each message.
func (m ChannelMessageManager) Paginate(ctx context.Context, params rest.GetMessagesParams, opts ...rest.RequestOption) iter.Seq2[*Message, error] {
	return func(yield func(*Message, error) bool) {
		if m.c == nil || m.c.REST == nil {
			return
		}
		for msg, err := range m.c.REST.PaginateMessages(ctx, m.channelID, params, opts...) {
			if err != nil {
				yield(nil, err)
				return
			}
			if !yield(cacheMessageSnapshot(ctx, m.c, &msg), nil) {
				return
			}
		}
	}
}

// Send posts a new message to the channel via REST and caches the result.
func (m ChannelMessageManager) Send(ctx context.Context, params rest.CreateMessageParams, opts ...rest.RequestOption) (*Message, error) {
	data, err := m.c.REST.CreateMessage(ctx, m.channelID, params, opts...)
	if err != nil {
		return nil, err
	}
	return cacheMessageSnapshot(ctx, m.c, data), nil
}

// SendBuilder builds b and sends it to the channel via REST.
func (m ChannelMessageManager) SendBuilder(ctx context.Context, b *builders.MessageBuilder, opts ...rest.RequestOption) (*Message, error) {
	params, err := b.Build()
	if err != nil {
		return nil, err
	}
	return m.Send(ctx, params, opts...)
}

// SendContent posts a plain text message to the channel via REST.
func (m ChannelMessageManager) SendContent(ctx context.Context, content string, opts ...rest.RequestOption) (*Message, error) {
	return m.Send(ctx, rest.CreateMessageParams{Content: option.Some(content)}, opts...)
}

// Edit updates messageID via REST and caches the returned message.
func (m ChannelMessageManager) Edit(ctx context.Context, messageID Snowflake, params rest.EditMessageParams, opts ...rest.RequestOption) (*Message, error) {
	data, err := m.c.REST.EditMessage(ctx, m.channelID, messageID, params, opts...)
	if err != nil {
		return nil, err
	}
	return cacheMessageSnapshot(ctx, m.c, data), nil
}

// EditBuilder builds an edit payload from b and applies it to messageID via REST.
func (m ChannelMessageManager) EditBuilder(ctx context.Context, messageID Snowflake, b *builders.MessageBuilder, opts ...rest.RequestOption) (*Message, error) {
	params, err := b.BuildEdit()
	if err != nil {
		return nil, err
	}
	return m.Edit(ctx, messageID, params, opts...)
}

// Delete deletes messageID from the channel via REST and evicts it from cache.
func (m ChannelMessageManager) Delete(ctx context.Context, messageID Snowflake, opts ...rest.RequestOption) error {
	return m.c.Messages.Delete(ctx, m.channelID, messageID, opts...)
}

// BulkDelete deletes 2 to 100 recent messages in one REST request.
func (m ChannelMessageManager) BulkDelete(ctx context.Context, messageIDs []Snowflake, opts ...rest.RequestOption) error {
	return m.c.REST.BulkDeleteMessages(ctx, m.channelID, messageIDs, opts...)
}

// ChannelThreadManager lists and creates threads under one parent channel.
type ChannelThreadManager struct {
	c         *Client
	channelID Snowflake
}

// CacheAll returns all cached threads whose parent channel is this channel.
func (m ChannelThreadManager) CacheAll(ctx context.Context) ([]*Channel, error) {
	if m.c == nil || m.c.State == nil {
		return nil, nil
	}
	if parent, ok, err := m.c.State.Channels.Get(ctx, m.channelID); err == nil && ok {
		if gid, hasGuild := parent.GuildID.Unwrap(); hasGuild && gid != 0 {
			guildChans, gErr := m.c.State.GuildChannels(ctx, gid)
			if gErr != nil {
				return nil, gErr
			}
			var out []*Channel
			for _, ch := range guildChans {
				if pid, hasParent := ch.ParentID.Get(); hasParent && pid == m.channelID && ch.Type.IsThread() {
					out = append(out, m.c.wrapChannel(ch, false))
				}
			}
			return out, nil
		}
	}
	var out []*Channel
	err := m.c.State.Channels.Range(ctx, func(_ snowflake.ID, ch types.ChannelData) bool {
		if pid, ok := ch.ParentID.Get(); ok && pid == m.channelID && ch.Type.IsThread() {
			out = append(out, m.c.wrapChannel(ch, false))
		}
		return true
	})
	return out, err
}

// Create starts a new thread in the channel without a starter message.
func (m ChannelThreadManager) Create(ctx context.Context, params rest.StartThreadParams, opts ...rest.RequestOption) (*Channel, error) {
	data, err := m.c.REST.StartThreadWithoutMessage(ctx, m.channelID, params, opts...)
	if err != nil {
		return nil, err
	}
	return cacheChannelSnapshot(ctx, m.c, data), nil
}

// CreateFromMessage starts a new public thread attached to messageID.
func (m ChannelThreadManager) CreateFromMessage(ctx context.Context, messageID Snowflake, params rest.StartThreadParams, opts ...rest.RequestOption) (*Channel, error) {
	data, err := m.c.REST.StartThreadFromMessage(ctx, m.channelID, messageID, params, opts...)
	if err != nil {
		return nil, err
	}
	return cacheChannelSnapshot(ctx, m.c, data), nil
}

// CreateForum starts a new post thread in a forum or media channel.
func (m ChannelThreadManager) CreateForum(ctx context.Context, params rest.StartForumThreadParams, opts ...rest.RequestOption) (*Channel, error) {
	data, err := m.c.REST.StartThreadInForumOrMedia(ctx, m.channelID, params, opts...)
	if err != nil {
		return nil, err
	}
	return cacheChannelSnapshot(ctx, m.c, data), nil
}

// FetchPublicArchived lists public archived threads in this channel from REST.
func (m ChannelThreadManager) FetchPublicArchived(ctx context.Context, params rest.ListArchivedThreadsParams, opts ...rest.RequestOption) (*types.ArchivedThreadsResponseData, error) {
	return m.c.REST.ListPublicArchivedThreads(ctx, m.channelID, params, opts...)
}

// FetchPrivateArchived lists private archived threads in this channel from REST.
func (m ChannelThreadManager) FetchPrivateArchived(ctx context.Context, params rest.ListArchivedThreadsParams, opts ...rest.RequestOption) (*types.ArchivedThreadsResponseData, error) {
	return m.c.REST.ListPrivateArchivedThreads(ctx, m.channelID, params, opts...)
}

// FetchJoinedPrivateArchived lists joined private archived threads in this channel from REST.
func (m ChannelThreadManager) FetchJoinedPrivateArchived(ctx context.Context, before Snowflake, limit int, opts ...rest.RequestOption) (*types.ArchivedThreadsResponseData, error) {
	return m.c.REST.ListJoinedPrivateArchivedThreads(ctx, m.channelID, before, limit, opts...)
}

// ListMembers lists members of this thread channel from REST.
func (m ChannelThreadManager) ListMembers(ctx context.Context, params rest.ListThreadMembersParams, opts ...rest.RequestOption) ([]types.ThreadMemberData, error) {
	return m.c.REST.ListThreadMembers(ctx, m.channelID, params, opts...)
}

// ChannelOverwriteManager reads, edits, and deletes permission overwrites on one channel.
type ChannelOverwriteManager struct {
	c         *Client
	channelID Snowflake
}

// Cache returns a copy of the channel's cached permission overwrites, or ErrEntityNotCached.
func (m ChannelOverwriteManager) Cache(ctx context.Context) ([]types.PermissionOverwriteData, error) {
	if m.c == nil || m.c.State == nil {
		return nil, nil
	}
	ch, ok, err := m.c.State.Channels.Get(ctx, m.channelID)
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, ErrEntityNotCached
	}
	return slices.Clone(ch.PermissionOverwrites), nil
}

// Edit updates or creates a role or member permission overwrite on the channel.
func (m ChannelOverwriteManager) Edit(ctx context.Context, overwriteID Snowflake, params rest.EditChannelPermissionsParams, opts ...rest.RequestOption) error {
	return m.c.REST.EditChannelPermissions(ctx, m.channelID, overwriteID, params, opts...)
}

// Delete removes overwriteID from the channel's permission overwrites.
func (m ChannelOverwriteManager) Delete(ctx context.Context, overwriteID Snowflake, opts ...rest.RequestOption) error {
	return m.c.REST.DeleteChannelPermission(ctx, m.channelID, overwriteID, opts...)
}

// ChannelPinManager lists, pins, and unpins messages in one channel.
type ChannelPinManager struct {
	c         *Client
	channelID Snowflake
}

// Fetch retrieves all pinned messages in the channel from REST and caches them.
func (m ChannelPinManager) Fetch(ctx context.Context, opts ...rest.RequestOption) ([]*Message, error) {
	raw, err := m.c.REST.GetPinnedMessages(ctx, m.channelID, opts...)
	if err != nil {
		return nil, err
	}
	out := make([]*Message, 0, len(raw))
	for i := range raw {
		out = append(out, cacheMessageSnapshot(ctx, m.c, &raw[i]))
	}
	return out, nil
}

// Add pins messageID in the channel.
func (m ChannelPinManager) Add(ctx context.Context, messageID Snowflake, opts ...rest.RequestOption) error {
	return m.c.REST.PinMessage(ctx, m.channelID, messageID, opts...)
}

// Remove unpins messageID from the channel.
func (m ChannelPinManager) Remove(ctx context.Context, messageID Snowflake, opts ...rest.RequestOption) error {
	return m.c.REST.UnpinMessage(ctx, m.channelID, messageID, opts...)
}

// ChannelWebhookManager lists and creates webhooks in one channel.
type ChannelWebhookManager struct {
	c         *Client
	channelID Snowflake
}

// FetchAll lists all webhooks configured in this channel from REST.
func (m ChannelWebhookManager) FetchAll(ctx context.Context, opts ...rest.RequestOption) ([]types.WebhookData, error) {
	return m.c.REST.GetChannelWebhooks(ctx, m.channelID, opts...)
}

// Create creates a new webhook in this channel via REST.
func (m ChannelWebhookManager) Create(ctx context.Context, params rest.CreateWebhookParams, opts ...rest.RequestOption) (*types.WebhookData, error) {
	return m.c.REST.CreateWebhook(ctx, m.channelID, params, opts...)
}

// ChannelInviteManager lists and creates invites for one channel.
type ChannelInviteManager struct {
	c         *Client
	channelID Snowflake
}

// FetchAll lists all active invites for this channel from REST.
func (m ChannelInviteManager) FetchAll(ctx context.Context, opts ...rest.RequestOption) ([]types.InviteData, error) {
	return m.c.REST.GetChannelInvites(ctx, m.channelID, opts...)
}

// Create creates a new invite for this channel via REST.
func (m ChannelInviteManager) Create(ctx context.Context, params rest.CreateChannelInviteParams, opts ...rest.RequestOption) (*types.InviteData, error) {
	return m.c.REST.CreateChannelInvite(ctx, m.channelID, params, opts...)
}
