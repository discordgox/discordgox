package discord

import (
	"context"

	"github.com/discordgox/discordgox/builders"
	"github.com/discordgox/discordgox/cache"
	"github.com/discordgox/discordgox/option"
	"github.com/discordgox/discordgox/rest"
	"github.com/discordgox/discordgox/snowflake"
	"github.com/discordgox/discordgox/types"
)

// GuildManager provides discord.js-style cached and REST access to guilds.
type GuildManager struct {
	c *Client
}

// Cache retrieves a guild from the local StateCache without performing a REST request.
func (m *GuildManager) Cache(id Snowflake) (*Guild, bool) {
	g, ok, _ := m.CacheCtx(context.Background(), id)
	return g, ok
}

// CacheCtx retrieves a guild from the local StateCache using ctx and returns any store error.
func (m *GuildManager) CacheCtx(ctx context.Context, id Snowflake) (*Guild, bool, error) {
	if m == nil || m.c == nil || m.c.State == nil {
		return nil, false, nil
	}
	g, ok, err := m.c.State.Guilds.Get(ctx, id)
	if err != nil {
		return nil, false, err
	}
	if !ok {
		return nil, false, nil
	}
	return m.c.wrapGuild(g, false), true, nil
}

// CacheAll returns a slice of all currently cached guilds.
func (m *GuildManager) CacheAll(ctx context.Context) ([]*Guild, error) {
	if m.c == nil || m.c.State == nil {
		return nil, nil
	}
	var out []*Guild
	err := m.c.State.Guilds.Range(ctx, func(_ snowflake.ID, g types.GuildData) bool {
		out = append(out, m.c.wrapGuild(g, false))
		return true
	})
	return out, err
}

// Fetch retrieves a guild from Discord REST and updates StateCache.
func (m *GuildManager) Fetch(ctx context.Context, id Snowflake, opts ...rest.RequestOption) (*Guild, error) {
	return m.FetchWithCounts(ctx, id, false, opts...)
}

// FetchWithCounts retrieves a guild from Discord REST (optionally with member/presence counts)
// and updates StateCache.
func (m *GuildManager) FetchWithCounts(ctx context.Context, id Snowflake, withCounts bool, opts ...rest.RequestOption) (*Guild, error) {
	g, err := m.c.REST.GetGuild(ctx, id, withCounts, opts...)
	if err != nil {
		return nil, err
	}
	m.c.cacheRESTGuild(ctx, *g)
	return m.c.wrapGuild(*g, false), nil
}

func (c *Client) cacheRESTGuild(ctx context.Context, g types.GuildData) {
	if c == nil || c.State == nil {
		return
	}
	roles := g.Roles
	emojis := g.Emojis
	g.Roles = nil
	g.Emojis = nil
	g.Channels = nil
	g.Threads = nil
	g.Members = nil
	g.VoiceStates = nil
	g.Presences = nil
	g.StageInstances = nil
	g.GuildScheduledEvents = nil
	g.SoundboardSounds = nil
	_ = c.State.Guilds.Set(ctx, g.ID, g)
	for _, r := range roles {
		_ = c.State.Roles.Set(ctx, cache.CompositeKey{ScopeID: g.ID, EntityID: r.ID}, r)
	}
	for _, em := range emojis {
		if eid, ok := em.ID.Get(); ok && eid != 0 {
			_ = c.State.Emojis.Set(ctx, cache.CompositeKey{ScopeID: g.ID, EntityID: eid}, em)
		}
	}
}

// ChannelManager provides discord.js-style cached and REST access to channels and threads.
type ChannelManager struct {
	c *Client
}

// Cache retrieves a channel from the local StateCache without performing a REST request.
func (m *ChannelManager) Cache(id Snowflake) (*Channel, bool) {
	ch, ok, _ := m.CacheCtx(context.Background(), id)
	return ch, ok
}

// CacheCtx retrieves a channel from the local StateCache using ctx and returns any store error.
func (m *ChannelManager) CacheCtx(ctx context.Context, id Snowflake) (*Channel, bool, error) {
	if m == nil || m.c == nil || m.c.State == nil {
		return nil, false, nil
	}
	ch, ok, err := m.c.State.Channels.Get(ctx, id)
	if err != nil {
		return nil, false, err
	}
	if !ok {
		return nil, false, nil
	}
	return m.c.wrapChannel(ch, false), true, nil
}

// CacheAll returns a slice of all currently cached channels.
func (m *ChannelManager) CacheAll(ctx context.Context) ([]*Channel, error) {
	if m.c == nil || m.c.State == nil {
		return nil, nil
	}
	var out []*Channel
	err := m.c.State.Channels.Range(ctx, func(_ snowflake.ID, ch types.ChannelData) bool {
		out = append(out, m.c.wrapChannel(ch, false))
		return true
	})
	return out, err
}

// Fetch retrieves a channel from Discord REST and updates StateCache.
func (m *ChannelManager) Fetch(ctx context.Context, id Snowflake, opts ...rest.RequestOption) (*Channel, error) {
	ch, err := m.c.REST.GetChannel(ctx, id, opts...)
	if err != nil {
		return nil, err
	}
	_ = m.c.State.Channels.Set(ctx, ch.ID, *ch)
	return m.c.wrapChannel(*ch, false), nil
}

// FetchGuildChannels retrieves all non-thread channels in guildID via REST and caches them.
func (m *ChannelManager) FetchGuildChannels(ctx context.Context, guildID Snowflake, opts ...rest.RequestOption) ([]*Channel, error) {
	raw, err := m.c.REST.GetGuildChannels(ctx, guildID, opts...)
	if err != nil {
		return nil, err
	}
	out := make([]*Channel, 0, len(raw))
	for _, ch := range raw {
		_ = m.c.State.Channels.Set(ctx, ch.ID, ch)
		out = append(out, m.c.wrapChannel(ch, false))
	}
	return out, nil
}

// UserManager provides cached and REST access to Discord users and DMs.
type UserManager struct {
	c *Client
}

// Cache retrieves a user from the local StateCache without performing a REST request.
func (m *UserManager) Cache(id Snowflake) (*User, bool) {
	u, ok, _ := m.CacheCtx(context.Background(), id)
	return u, ok
}

// CacheCtx retrieves a user from the local StateCache using ctx and returns any store error.
func (m *UserManager) CacheCtx(ctx context.Context, id Snowflake) (*User, bool, error) {
	if m == nil || m.c == nil || m.c.State == nil {
		return nil, false, nil
	}
	u, ok, err := m.c.State.Users.Get(ctx, id)
	if err != nil {
		return nil, false, err
	}
	if !ok {
		return nil, false, nil
	}
	return m.c.wrapUser(u, false), true, nil
}

// CacheAll returns a slice of all currently cached users.
func (m *UserManager) CacheAll(ctx context.Context) ([]*User, error) {
	if m.c == nil || m.c.State == nil {
		return nil, nil
	}
	var out []*User
	err := m.c.State.Users.Range(ctx, func(_ snowflake.ID, u types.UserData) bool {
		out = append(out, m.c.wrapUser(u, false))
		return true
	})
	return out, err
}

// Fetch retrieves a user from Discord REST and updates StateCache.
func (m *UserManager) Fetch(ctx context.Context, id Snowflake, opts ...rest.RequestOption) (*User, error) {
	u, err := m.c.REST.GetUser(ctx, id, opts...)
	if err != nil {
		return nil, err
	}
	_ = m.c.State.Users.Set(ctx, u.ID, *u)
	return m.c.wrapUser(*u, false), nil
}

// CreateDM opens (or retrieves) a DM channel with recipientID and caches it.
func (m *UserManager) CreateDM(ctx context.Context, recipientID Snowflake, opts ...rest.RequestOption) (*Channel, error) {
	ch, err := m.c.REST.CreateDM(ctx, recipientID, opts...)
	if err != nil {
		return nil, err
	}
	_ = m.c.State.Channels.Set(ctx, ch.ID, *ch)
	return m.c.wrapChannel(*ch, false), nil
}

// MessageManager provides cached and REST access to messages across channels.
type MessageManager struct {
	c *Client
}

// Cache retrieves a message from StateCache by (channelID, messageID).
func (m *MessageManager) Cache(channelID, messageID Snowflake) (*Message, bool) {
	msg, ok, _ := m.CacheCtx(context.Background(), channelID, messageID)
	return msg, ok
}

// CacheCtx retrieves a message from StateCache by (channelID, messageID) using ctx and returns any store error.
func (m *MessageManager) CacheCtx(ctx context.Context, channelID, messageID Snowflake) (*Message, bool, error) {
	if m == nil || m.c == nil || m.c.State == nil {
		return nil, false, nil
	}
	msg, ok, err := m.c.State.Messages.Get(ctx, cache.CompositeKey{
		ScopeID:  channelID,
		EntityID: messageID,
	})
	if err != nil {
		return nil, false, err
	}
	if !ok {
		return nil, false, nil
	}
	isPartial := msg.Author == nil || msg.Timestamp.IsZero()
	return m.c.wrapMessage(msg, isPartial), true, nil
}

// Fetch retrieves a message from Discord REST and caches it.
func (m *MessageManager) Fetch(ctx context.Context, channelID, messageID Snowflake, opts ...rest.RequestOption) (*Message, error) {
	msg, err := m.c.REST.GetMessage(ctx, channelID, messageID, opts...)
	if err != nil {
		return nil, err
	}
	_ = m.c.State.Messages.Set(ctx, cache.CompositeKey{ScopeID: msg.ChannelID, EntityID: msg.ID}, *msg)
	return m.c.wrapMessage(*msg, false), nil
}

// FetchMany retrieves a page of messages in channelID and updates StateCache.
func (m *MessageManager) FetchMany(ctx context.Context, channelID Snowflake, params rest.GetMessagesParams, opts ...rest.RequestOption) ([]*Message, error) {
	raw, err := m.c.REST.GetMessages(ctx, channelID, params, opts...)
	if err != nil {
		return nil, err
	}
	out := make([]*Message, 0, len(raw))
	for _, msg := range raw {
		_ = m.c.State.Messages.Set(ctx, cache.CompositeKey{ScopeID: msg.ChannelID, EntityID: msg.ID}, msg)
		out = append(out, m.c.wrapMessage(msg, false))
	}
	return out, nil
}

// Send creates a message in channelID via REST and caches the resulting message.
func (m *MessageManager) Send(ctx context.Context, channelID Snowflake, params rest.CreateMessageParams, opts ...rest.RequestOption) (*Message, error) {
	msg, err := m.c.REST.CreateMessage(ctx, channelID, params, opts...)
	if err != nil {
		return nil, err
	}
	_ = m.c.State.Messages.Set(ctx, cache.CompositeKey{ScopeID: msg.ChannelID, EntityID: msg.ID}, *msg)
	return m.c.wrapMessage(*msg, false), nil
}

// SendContent sends a plain text message in channelID.
func (m *MessageManager) SendContent(ctx context.Context, channelID Snowflake, content string, opts ...rest.RequestOption) (*Message, error) {
	return m.Send(ctx, channelID, rest.CreateMessageParams{
		Content: option.Some(content),
	}, opts...)
}

// SendBuilder validates b and sends it in channelID.
func (m *MessageManager) SendBuilder(ctx context.Context, channelID Snowflake, b *builders.MessageBuilder, opts ...rest.RequestOption) (*Message, error) {
	params, err := b.Build()
	if err != nil {
		return nil, err
	}
	return m.Send(ctx, channelID, params, opts...)
}

// Edit modifies an existing message in channelID via REST and caches the update.
func (m *MessageManager) Edit(ctx context.Context, channelID, messageID Snowflake, params rest.EditMessageParams, opts ...rest.RequestOption) (*Message, error) {
	msg, err := m.c.REST.EditMessage(ctx, channelID, messageID, params, opts...)
	if err != nil {
		return nil, err
	}
	_ = m.c.State.Messages.Set(ctx, cache.CompositeKey{ScopeID: msg.ChannelID, EntityID: msg.ID}, *msg)
	return m.c.wrapMessage(*msg, false), nil
}

// Delete deletes a message in channelID via REST and evicts it from StateCache.
func (m *MessageManager) Delete(ctx context.Context, channelID, messageID Snowflake, opts ...rest.RequestOption) error {
	if err := m.c.REST.DeleteMessage(ctx, channelID, messageID, opts...); err != nil {
		return err
	}
	return m.c.State.Messages.Delete(ctx, cache.CompositeKey{ScopeID: channelID, EntityID: messageID})
}
