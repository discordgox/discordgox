package discord

import (
	"context"
	"encoding/json/jsontext"
	jsonv2 "encoding/json/v2"
	"reflect"
	"slices"

	"github.com/discordgox/discordgox/cache"
	"github.com/discordgox/discordgox/option"
	"github.com/discordgox/discordgox/snowflake"
	"github.com/discordgox/discordgox/types"
)

type handlerEntry struct {
	id   uint64
	once bool
	fn   func(any)
}

// On registers a typed event listener on c and returns an unsubscribe function.
// Example: discord.On(client, func(e *discord.MessageCreateEvent) { ... })
func On[E any](c *Client, fn func(E)) func() {
	return registerHandler(c, false, fn)
}

// Once registers a one-shot typed event listener on c and returns an unsubscribe function.
func Once[E any](c *Client, fn func(E)) func() {
	return registerHandler(c, true, fn)
}

func registerHandler[E any](c *Client, once bool, fn func(E)) func() {
	if c == nil || fn == nil {
		return func() {}
	}
	typ := reflect.TypeFor[E]()
	id := c.nextHandlerID.Add(1)
	entry := handlerEntry{
		id:   id,
		once: once,
		fn: func(ev any) {
			if typed, ok := ev.(E); ok {
				fn(typed)
			}
		},
	}

	c.mu.Lock()
	if c.handlers == nil {
		c.handlers = make(map[reflect.Type][]handlerEntry)
	}
	c.handlers[typ] = append(c.handlers[typ], entry)
	c.mu.Unlock()

	return func() {
		c.removeHandler(typ, id)
	}
}

func (c *Client) removeHandler(typ reflect.Type, id uint64) {
	c.mu.Lock()
	defer c.mu.Unlock()
	list := c.handlers[typ]
	for i := range list {
		if list[i].id == id {
			c.handlers[typ] = slices.Delete(list, i, i+1)
			return
		}
	}
}

func emit[E any](c *Client, ev E) {
	if c == nil {
		return
	}
	typ := reflect.TypeFor[E]()

	c.mu.Lock()
	list := c.handlers[typ]
	if len(list) == 0 {
		c.mu.Unlock()
		return
	}
	snapshot := slices.Clone(list)
	// Remove one-shot entries atomically before releasing the lock.
	kept := list[:0]
	for _, h := range list {
		if !h.once {
			kept = append(kept, h)
		}
	}
	if len(kept) == 0 {
		delete(c.handlers, typ)
	} else {
		c.handlers[typ] = kept
	}
	syncRun := c.syncEvents
	c.mu.Unlock()

	if !syncRun && c.eventPool != nil {
		if chID, ok := orderedChannelKey(ev); ok {
			c.eventPool.Submit(chID, func() {
				for _, h := range snapshot {
					func(entry handlerEntry) {
						defer c.recoverHandler(ev)
						entry.fn(ev)
					}(h)
				}
			})
			return
		}
	}

	for _, h := range snapshot {
		if syncRun {
			func(entry handlerEntry) {
				defer c.recoverHandler(ev)
				entry.fn(ev)
			}(h)
		} else {
			go func(entry handlerEntry) {
				defer c.recoverHandler(ev)
				entry.fn(ev)
			}(h)
		}
	}
}

// RawDispatchEvent exposes every raw Gateway dispatch frame alongside typed events.
type RawDispatchEvent struct {
	Client  *Client
	ShardID int
	Type    string
	Data    jsontext.Value
}

// ReadyEvent is emitted when a shard completes Gateway handshake and receives READY.
type ReadyEvent struct {
	Client           *Client
	ShardID          int
	Version          int
	User             *User
	Guilds           []types.UnavailableGuild
	SessionID        string
	ResumeGatewayURL string
	Shard            [2]int
	ApplicationID    Snowflake
}

// GuildCreateEvent is emitted when a guild becomes available or the bot joins a guild.
type GuildCreateEvent struct {
	ShardID int
	*Guild
}

// GuildUpdateEvent is emitted when a guild's settings are updated.
type GuildUpdateEvent struct {
	Client  *Client
	ShardID int
	Before  *Guild
	After   *Guild
}

// GuildDeleteEvent is emitted when a guild becomes unavailable or the bot leaves/is kicked.
type GuildDeleteEvent struct {
	Client      *Client
	ShardID     int
	GuildID     Snowflake
	Unavailable bool
	Before      *Guild
}

// ChannelCreateEvent is emitted when a channel or thread is created.
type ChannelCreateEvent struct {
	ShardID int
	*Channel
}

// ChannelUpdateEvent is emitted when a channel or thread is updated.
type ChannelUpdateEvent struct {
	Client  *Client
	ShardID int
	Before  *Channel
	After   *Channel
}

// ChannelDeleteEvent is emitted when a channel or thread is deleted.
type ChannelDeleteEvent struct {
	ShardID int
	*Channel
}

// MemberAddEvent is emitted when a user joins a guild.
type MemberAddEvent struct {
	ShardID int
	*Member
}

// MemberUpdateEvent is emitted when a guild member's roles, nickname, or timeout changes.
type MemberUpdateEvent struct {
	Client  *Client
	ShardID int
	Before  *Member
	After   *Member
}

// MemberRemoveEvent is emitted when a user leaves or is removed from a guild.
type MemberRemoveEvent struct {
	Client  *Client
	ShardID int
	GuildID Snowflake
	User    *User
	Before  *Member
}

// MessageCreateEvent is emitted when a message is created.
type MessageCreateEvent struct {
	ShardID int
	*Message
}

// MessageUpdateEvent is emitted when a message is edited or embeds are unfurled.
type MessageUpdateEvent struct {
	Client  *Client
	ShardID int
	Before  *Message
	After   *Message
}

// MessageDeleteEvent is emitted when a message is deleted.
type MessageDeleteEvent struct {
	Client    *Client
	ShardID   int
	ID        Snowflake
	ChannelID Snowflake
	GuildID   Snowflake
	Message   *Message
}

// MessageDeleteBulkEvent is emitted when multiple messages are deleted at once.
type MessageDeleteBulkEvent struct {
	Client    *Client
	ShardID   int
	IDs       []Snowflake
	ChannelID Snowflake
	GuildID   Snowflake
}

// ReactionEvent carries payload data shared by reaction add/remove events.
type ReactionEvent struct {
	Client    *Client
	ShardID   int
	ChannelID Snowflake
	MessageID Snowflake
	GuildID   Snowflake
	UserID    Snowflake
	Emoji     types.EmojiData
	Member    *Member
	Message   *Message
	Burst     bool
}

// ReactionAddEvent is emitted when a reaction is added to a message.
type ReactionAddEvent struct {
	ReactionEvent
}

// ReactionRemoveEvent is emitted when a reaction is removed from a message.
type ReactionRemoveEvent struct {
	ReactionEvent
}

// VoiceStateUpdateEvent is emitted when a member joins, moves, leaves, or toggles mute/deaf in voice.
type VoiceStateUpdateEvent struct {
	Client  *Client
	ShardID int
	Before  *types.VoiceStateData
	After   types.VoiceStateData
}

// VoiceServerUpdateEvent is emitted when Discord assigns or updates the voice server endpoint for a guild.
type VoiceServerUpdateEvent struct {
	Client   *Client
	ShardID  int
	Token    string
	GuildID  Snowflake
	Endpoint option.Nullable[string]
}

// OnRawDispatch subscribes fn to RawDispatchEvent dispatches and returns an unsubscribe function.
func (c *Client) OnRawDispatch(fn func(*RawDispatchEvent)) func() { return On(c, fn) }

// OnReady subscribes fn to ReadyEvent dispatches and returns an unsubscribe function.
func (c *Client) OnReady(fn func(*ReadyEvent)) func() { return On(c, fn) }

// OnGuildCreate subscribes fn to GuildCreateEvent dispatches and returns an unsubscribe function.
func (c *Client) OnGuildCreate(fn func(*GuildCreateEvent)) func() { return On(c, fn) }

// OnGuildUpdate subscribes fn to GuildUpdateEvent dispatches and returns an unsubscribe function.
func (c *Client) OnGuildUpdate(fn func(*GuildUpdateEvent)) func() { return On(c, fn) }

// OnGuildDelete subscribes fn to GuildDeleteEvent dispatches and returns an unsubscribe function.
func (c *Client) OnGuildDelete(fn func(*GuildDeleteEvent)) func() { return On(c, fn) }

// OnChannelCreate subscribes fn to ChannelCreateEvent dispatches and returns an unsubscribe function.
func (c *Client) OnChannelCreate(fn func(*ChannelCreateEvent)) func() {
	return On(c, fn)
}

// OnChannelUpdate subscribes fn to ChannelUpdateEvent dispatches and returns an unsubscribe function.
func (c *Client) OnChannelUpdate(fn func(*ChannelUpdateEvent)) func() {
	return On(c, fn)
}

// OnChannelDelete subscribes fn to ChannelDeleteEvent dispatches and returns an unsubscribe function.
func (c *Client) OnChannelDelete(fn func(*ChannelDeleteEvent)) func() {
	return On(c, fn)
}

// OnMemberAdd subscribes fn to MemberAddEvent dispatches and returns an unsubscribe function.
func (c *Client) OnMemberAdd(fn func(*MemberAddEvent)) func() { return On(c, fn) }

// OnMemberUpdate subscribes fn to MemberUpdateEvent dispatches and returns an unsubscribe function.
func (c *Client) OnMemberUpdate(fn func(*MemberUpdateEvent)) func() { return On(c, fn) }

// OnMemberRemove subscribes fn to MemberRemoveEvent dispatches and returns an unsubscribe function.
func (c *Client) OnMemberRemove(fn func(*MemberRemoveEvent)) func() { return On(c, fn) }

// OnMessageCreate subscribes fn to MessageCreateEvent dispatches and returns an unsubscribe function.
func (c *Client) OnMessageCreate(fn func(*MessageCreateEvent)) func() { return On(c, fn) }

// OnMessageUpdate subscribes fn to MessageUpdateEvent dispatches and returns an unsubscribe function.
func (c *Client) OnMessageUpdate(fn func(*MessageUpdateEvent)) func() { return On(c, fn) }

// OnMessageDelete subscribes fn to MessageDeleteEvent dispatches and returns an unsubscribe function.
func (c *Client) OnMessageDelete(fn func(*MessageDeleteEvent)) func() { return On(c, fn) }

// OnMessageDeleteBulk subscribes fn to MessageDeleteBulkEvent dispatches and returns an unsubscribe function.
func (c *Client) OnMessageDeleteBulk(fn func(*MessageDeleteBulkEvent)) func() {
	return On(c, fn)
}

// OnReactionAdd subscribes fn to ReactionAddEvent dispatches and returns an unsubscribe function.
func (c *Client) OnReactionAdd(fn func(*ReactionAddEvent)) func() { return On(c, fn) }

// OnReactionRemove subscribes fn to ReactionRemoveEvent dispatches and returns an unsubscribe function.
func (c *Client) OnReactionRemove(fn func(*ReactionRemoveEvent)) func() { return On(c, fn) }

// OnInteractionCreate subscribes fn to Interaction dispatches and returns an unsubscribe function.
func (c *Client) OnInteractionCreate(fn func(*Interaction)) func() { return On(c, fn) }

// OnVoiceStateUpdate subscribes fn to VoiceStateUpdateEvent dispatches and returns an unsubscribe function.
func (c *Client) OnVoiceStateUpdate(fn func(*VoiceStateUpdateEvent)) func() {
	return On(c, fn)
}

// OnVoiceServerUpdate subscribes fn to VoiceServerUpdateEvent dispatches and returns an unsubscribe function.
func (c *Client) OnVoiceServerUpdate(fn func(*VoiceServerUpdateEvent)) func() {
	return On(c, fn)
}

func (c *Client) cacheInteractionEntities(ctx context.Context, inter types.InteractionData) {
	if c == nil || c.State == nil {
		return
	}
	if inter.Channel != nil {
		_ = c.State.Channels.Set(ctx, inter.Channel.ID, *inter.Channel)
	}
	if inter.Message != nil {
		_ = c.State.Messages.Set(ctx, cache.CompositeKey{ScopeID: inter.Message.ChannelID, EntityID: inter.Message.ID}, *inter.Message)
	}
	if u := inter.User; u != nil {
		_ = c.State.Users.Set(ctx, u.ID, *u)
	}
	if m := inter.Member; m != nil && m.User != nil {
		mc := *m
		mc.GuildID = inter.GuildID.ValueOr(0)
		_ = c.State.Users.Set(ctx, mc.User.ID, *mc.User)
		_ = c.State.Members.Set(ctx, cache.CompositeKey{ScopeID: mc.GuildID, EntityID: mc.User.ID}, mc)
	}
}

// handleGatewayDispatch updates StateCache synchronously (preserving Before snapshots),
// enforces Partials filtering, and emits typed + raw events.
func (c *Client) handleGatewayDispatch(ctx context.Context, shardID int, eventType string, data jsontext.Value) {
	if ctx == nil {
		ctx = context.Background()
	}

	// Capture Before state synchronously before ApplyGatewayEvent mutates stores.
	var (
		beforeGuild      *Guild
		beforeChannel    *Channel
		beforeMember     *Member
		hasCachedMember  bool
		beforeMessage    *Message
		hasCachedMessage bool
		beforeVoice      *types.VoiceStateData
		preErr           error
	)

	switch eventType {
	case "GUILD_UPDATE":
		var idOnly struct {
			ID snowflake.ID `json:"id"`
		}
		if err := jsonv2.Unmarshal(data, &idOnly); err == nil {
			if g, ok, _ := c.State.Guilds.Get(ctx, idOnly.ID); ok {
				beforeGuild = c.wrapGuild(g, false)
			}
		}
	case "GUILD_DELETE":
		var ug types.UnavailableGuild
		if err := jsonv2.Unmarshal(data, &ug); err == nil {
			if g, ok, _ := c.State.Guilds.Get(ctx, ug.ID); ok {
				beforeGuild = c.wrapGuild(g, false)
			}
		}
	case "CHANNEL_UPDATE", "THREAD_UPDATE":
		var idOnly struct {
			ID snowflake.ID `json:"id"`
		}
		if err := jsonv2.Unmarshal(data, &idOnly); err == nil {
			if ch, ok, _ := c.State.Channels.Get(ctx, idOnly.ID); ok {
				beforeChannel = c.wrapChannel(ch, false)
			}
		}
	case "GUILD_MEMBER_UPDATE":
		var idOnly struct {
			GuildID snowflake.ID    `json:"guild_id"`
			User    *types.UserData `json:"user"`
		}
		if err := jsonv2.Unmarshal(data, &idOnly); err == nil && idOnly.User != nil {
			if m, ok, _ := c.State.Members.Get(ctx, cache.CompositeKey{ScopeID: idOnly.GuildID, EntityID: idOnly.User.ID}); ok {
				hasCachedMember = true
				beforeMember = c.wrapMember(m, false)
			}
		}
	case "GUILD_MEMBER_REMOVE":
		var payload struct {
			GuildID snowflake.ID   `json:"guild_id"`
			User    types.UserData `json:"user"`
		}
		if err := jsonv2.Unmarshal(data, &payload); err == nil {
			if m, ok, _ := c.State.Members.Get(ctx, cache.CompositeKey{ScopeID: payload.GuildID, EntityID: payload.User.ID}); ok {
				hasCachedMember = true
				beforeMember = c.wrapMember(m, false)
			}
		}
	case "MESSAGE_UPDATE", "MESSAGE_DELETE":
		var idOnly struct {
			ID        snowflake.ID `json:"id"`
			ChannelID snowflake.ID `json:"channel_id"`
		}
		if err := jsonv2.Unmarshal(data, &idOnly); err == nil {
			if m, ok, _ := c.State.Messages.Get(ctx, cache.CompositeKey{ScopeID: idOnly.ChannelID, EntityID: idOnly.ID}); ok {
				hasCachedMessage = true
				beforeMessage = c.wrapMessage(m, false)
			}
		}
	case "VOICE_STATE_UPDATE":
		var idOnly struct {
			GuildID option.Optional[snowflake.ID] `json:"guild_id"`
			UserID  snowflake.ID                  `json:"user_id"`
		}
		if err := jsonv2.Unmarshal(data, &idOnly); err == nil {
			if vs, ok, _ := c.State.VoiceStates.Get(ctx, cache.CompositeKey{ScopeID: idOnly.GuildID.ValueOr(0), EntityID: idOnly.UserID}); ok {
				cp := vs
				beforeVoice = &cp
			}
		}
	}

	v10Before := c.captureV10Before(ctx, eventType, data)

	if !c.readOnlyCache {
		preErr = c.State.ApplyGatewayEvent(ctx, eventType, data)
		if preErr != nil {
			c.Logger.Warn("failed applying gateway event to state cache", "event", eventType, "shard", shardID, "err", preErr)
		}
	}

	// Emit raw frame to any raw listeners.
	emit(c, &RawDispatchEvent{
		Client:  c,
		ShardID: shardID,
		Type:    eventType,
		Data:    jsontext.Value(slices.Clone(data)),
	})

	switch eventType {
	case "READY":
		var ready types.ReadyDispatchData
		if err := jsonv2.Unmarshal(data, &ready); err != nil {
			c.Logger.Warn("failed decoding READY dispatch", "shard", shardID, "err", err)
			return
		}
		var shardPair [2]int
		if ready.Shard != nil {
			shardPair = *ready.Shard
		} else {
			shardPair = [2]int{shardID, max(1, c.shardCount)}
		}
		var appID snowflake.ID
		if ready.Application != nil {
			appID = ready.Application.ID
		}
		emit(c, &ReadyEvent{
			Client:           c,
			ShardID:          shardID,
			Version:          ready.Version,
			User:             c.wrapUser(ready.User, false),
			Guilds:           ready.Guilds,
			SessionID:        ready.SessionID,
			ResumeGatewayURL: ready.ResumeGatewayURL,
			Shard:            shardPair,
			ApplicationID:    appID,
		})

	case "GUILD_CREATE":
		var g types.GuildData
		if err := jsonv2.Unmarshal(data, &g); err != nil {
			c.Logger.Warn("failed decoding GUILD_CREATE", "shard", shardID, "err", err)
			return
		}
		if stored, ok, _ := c.State.Guilds.Get(ctx, g.ID); ok {
			g = stored
		}
		emit(c, &GuildCreateEvent{
			ShardID: shardID,
			Guild:   c.wrapGuild(g, false),
		})

	case "GUILD_UPDATE":
		var g types.GuildData
		if err := jsonv2.Unmarshal(data, &g); err != nil {
			c.Logger.Warn("failed decoding GUILD_UPDATE", "shard", shardID, "err", err)
			return
		}
		if stored, ok, _ := c.State.Guilds.Get(ctx, g.ID); ok {
			g = stored
		}
		emit(c, &GuildUpdateEvent{
			Client:  c,
			ShardID: shardID,
			Before:  beforeGuild,
			After:   c.wrapGuild(g, false),
		})

	case "GUILD_DELETE":
		var ug types.UnavailableGuild
		if err := jsonv2.Unmarshal(data, &ug); err != nil {
			c.Logger.Warn("failed decoding GUILD_DELETE", "shard", shardID, "err", err)
			return
		}
		emit(c, &GuildDeleteEvent{
			Client:      c,
			ShardID:     shardID,
			GuildID:     ug.ID,
			Unavailable: ug.Unavailable.ValueOr(false),
			Before:      beforeGuild,
		})

	case "CHANNEL_CREATE", "THREAD_CREATE":
		var ch types.ChannelData
		if err := jsonv2.Unmarshal(data, &ch); err != nil {
			c.Logger.Warn("failed decoding "+eventType, "shard", shardID, "err", err)
			return
		}
		emit(c, &ChannelCreateEvent{
			ShardID: shardID,
			Channel: c.wrapChannel(ch, false),
		})

	case "CHANNEL_UPDATE", "THREAD_UPDATE":
		var ch types.ChannelData
		if err := jsonv2.Unmarshal(data, &ch); err != nil {
			c.Logger.Warn("failed decoding "+eventType, "shard", shardID, "err", err)
			return
		}
		emit(c, &ChannelUpdateEvent{
			Client:  c,
			ShardID: shardID,
			Before:  beforeChannel,
			After:   c.wrapChannel(ch, false),
		})

	case "CHANNEL_DELETE", "THREAD_DELETE":
		var ch types.ChannelData
		if err := jsonv2.Unmarshal(data, &ch); err != nil {
			c.Logger.Warn("failed decoding "+eventType, "shard", shardID, "err", err)
			return
		}
		emit(c, &ChannelDeleteEvent{
			ShardID: shardID,
			Channel: c.wrapChannel(ch, false),
		})

	case "GUILD_MEMBER_ADD":
		var m types.MemberData
		if err := jsonv2.Unmarshal(data, &m); err != nil {
			c.Logger.Warn("failed decoding GUILD_MEMBER_ADD", "shard", shardID, "err", err)
			return
		}
		emit(c, &MemberAddEvent{
			ShardID: shardID,
			Member:  c.wrapMember(m, false),
		})

	case "GUILD_MEMBER_UPDATE":
		var m types.MemberData
		if err := jsonv2.Unmarshal(data, &m); err != nil {
			c.Logger.Warn("failed decoding GUILD_MEMBER_UPDATE", "shard", shardID, "err", err)
			return
		}
		if !hasCachedMember && m.JoinedAt.IsZero() && !c.Partials.Has(PartialGuildMember) {
			return
		}
		if m.User != nil {
			if stored, ok, _ := c.State.Members.Get(ctx, cache.CompositeKey{ScopeID: m.GuildID, EntityID: m.User.ID}); ok {
				m = stored
			}
		}
		emit(c, &MemberUpdateEvent{
			Client:  c,
			ShardID: shardID,
			Before:  beforeMember,
			After:   c.wrapMember(m, !hasCachedMember && m.JoinedAt.IsZero()),
		})

	case "GUILD_MEMBER_REMOVE":
		var payload struct {
			GuildID snowflake.ID   `json:"guild_id"`
			User    types.UserData `json:"user"`
		}
		if err := jsonv2.Unmarshal(data, &payload); err != nil {
			c.Logger.Warn("failed decoding GUILD_MEMBER_REMOVE", "shard", shardID, "err", err)
			return
		}
		if !hasCachedMember && !c.Partials.Has(PartialGuildMember) {
			return
		}
		emit(c, &MemberRemoveEvent{
			Client:  c,
			ShardID: shardID,
			GuildID: payload.GuildID,
			User:    c.wrapUser(payload.User, false),
			Before:  beforeMember,
		})

	case "MESSAGE_CREATE":
		var msg types.MessageData
		if err := jsonv2.Unmarshal(data, &msg); err != nil {
			c.Logger.Warn("failed decoding MESSAGE_CREATE", "shard", shardID, "err", err)
			return
		}
		emit(c, &MessageCreateEvent{
			ShardID: shardID,
			Message: c.wrapMessage(msg, false),
		})

	case "MESSAGE_UPDATE":
		var incoming types.MessageData
		if err := jsonv2.Unmarshal(data, &incoming); err != nil {
			c.Logger.Warn("failed decoding MESSAGE_UPDATE", "shard", shardID, "err", err)
			return
		}
		isFullPayload := incoming.Author != nil && !incoming.Timestamp.IsZero()
		if !hasCachedMessage && !isFullPayload && !c.Partials.Has(PartialMessage) {
			return
		}
		afterData := incoming
		if stored, ok, _ := c.State.Messages.Get(ctx, cache.CompositeKey{ScopeID: incoming.ChannelID, EntityID: incoming.ID}); ok {
			afterData = stored
		}
		isPartial := afterData.Author == nil || afterData.Timestamp.IsZero()
		emit(c, &MessageUpdateEvent{
			Client:  c,
			ShardID: shardID,
			Before:  beforeMessage,
			After:   c.wrapMessage(afterData, isPartial),
		})

	case "MESSAGE_DELETE":
		var payload struct {
			ID        snowflake.ID                  `json:"id"`
			ChannelID snowflake.ID                  `json:"channel_id"`
			GuildID   option.Optional[snowflake.ID] `json:"guild_id"`
		}
		if err := jsonv2.Unmarshal(data, &payload); err != nil {
			c.Logger.Warn("failed decoding MESSAGE_DELETE", "shard", shardID, "err", err)
			return
		}
		msg := beforeMessage
		if msg == nil {
			if !c.Partials.Has(PartialMessage) {
				return
			}
			msg = c.wrapMessage(types.MessageData{
				ID:        payload.ID,
				ChannelID: payload.ChannelID,
				GuildID:   payload.GuildID,
			}, true)
		}
		emit(c, &MessageDeleteEvent{
			Client:    c,
			ShardID:   shardID,
			ID:        payload.ID,
			ChannelID: payload.ChannelID,
			GuildID:   payload.GuildID.ValueOr(0),
			Message:   msg,
		})

	case "MESSAGE_DELETE_BULK":
		var payload struct {
			IDs       []snowflake.ID                `json:"ids"`
			ChannelID snowflake.ID                  `json:"channel_id"`
			GuildID   option.Optional[snowflake.ID] `json:"guild_id"`
		}
		if err := jsonv2.Unmarshal(data, &payload); err != nil {
			c.Logger.Warn("failed decoding MESSAGE_DELETE_BULK", "shard", shardID, "err", err)
			return
		}
		emit(c, &MessageDeleteBulkEvent{
			Client:    c,
			ShardID:   shardID,
			IDs:       payload.IDs,
			ChannelID: payload.ChannelID,
			GuildID:   payload.GuildID.ValueOr(0),
		})

	case "MESSAGE_REACTION_ADD", "MESSAGE_REACTION_REMOVE":
		var p struct {
			UserID    snowflake.ID                  `json:"user_id"`
			ChannelID snowflake.ID                  `json:"channel_id"`
			MessageID snowflake.ID                  `json:"message_id"`
			GuildID   option.Optional[snowflake.ID] `json:"guild_id"`
			Member    *types.MemberData             `json:"member"`
			Emoji     types.EmojiData               `json:"emoji"`
			Burst     option.Optional[bool]         `json:"burst"`
		}
		if err := jsonv2.Unmarshal(data, &p); err != nil {
			c.Logger.Warn("failed decoding "+eventType, "shard", shardID, "err", err)
			return
		}
		var msg *Message
		if stored, ok, _ := c.State.Messages.Get(ctx, cache.CompositeKey{ScopeID: p.ChannelID, EntityID: p.MessageID}); ok {
			msg = c.wrapMessage(stored, false)
		} else {
			if !c.Partials.Has(PartialReaction) && !c.Partials.Has(PartialMessage) {
				return
			}
			msg = c.wrapMessage(types.MessageData{
				ID:        p.MessageID,
				ChannelID: p.ChannelID,
				GuildID:   p.GuildID,
			}, true)
		}
		var member *Member
		if p.Member != nil {
			mCopy := *p.Member
			if gid, ok := p.GuildID.Unwrap(); ok && mCopy.GuildID == 0 {
				mCopy.GuildID = gid
			}
			member = c.wrapMember(mCopy, false)
		}
		base := ReactionEvent{
			Client:    c,
			ShardID:   shardID,
			ChannelID: p.ChannelID,
			MessageID: p.MessageID,
			GuildID:   p.GuildID.ValueOr(0),
			UserID:    p.UserID,
			Emoji:     p.Emoji,
			Member:    member,
			Message:   msg,
			Burst:     p.Burst.ValueOr(false),
		}
		if eventType == "MESSAGE_REACTION_ADD" {
			emit(c, &ReactionAddEvent{ReactionEvent: base})
		} else {
			emit(c, &ReactionRemoveEvent{ReactionEvent: base})
		}

	case "INTERACTION_CREATE":
		var inter types.InteractionData
		if err := jsonv2.Unmarshal(data, &inter); err != nil {
			c.Logger.Warn("failed decoding INTERACTION_CREATE", "shard", shardID, "err", err)
			return
		}
		c.cacheInteractionEntities(ctx, inter)
		emit(c, c.wrapInteraction(inter, shardID))

	case "VOICE_STATE_UPDATE":
		var vs types.VoiceStateData
		if err := jsonv2.Unmarshal(data, &vs); err != nil {
			c.Logger.Warn("failed decoding VOICE_STATE_UPDATE", "shard", shardID, "err", err)
			return
		}
		emit(c, &VoiceStateUpdateEvent{
			Client:  c,
			ShardID: shardID,
			Before:  beforeVoice,
			After:   vs,
		})

	case "VOICE_SERVER_UPDATE":
		var vs struct {
			Token    string                  `json:"token"`
			GuildID  snowflake.ID            `json:"guild_id"`
			Endpoint option.Nullable[string] `json:"endpoint"`
		}
		if err := jsonv2.Unmarshal(data, &vs); err != nil {
			c.Logger.Warn("failed decoding VOICE_SERVER_UPDATE", "shard", shardID, "err", err)
			return
		}
		emit(c, &VoiceServerUpdateEvent{
			Client:   c,
			ShardID:  shardID,
			Token:    vs.Token,
			GuildID:  vs.GuildID,
			Endpoint: vs.Endpoint,
		})

	default:
		c.dispatchV10GatewayEvent(shardID, eventType, data, v10Before)
	}
}
