package discord

import (
	"context"
	"iter"
	"slices"

	"github.com/discordgox/discordgox/cache"
	"github.com/discordgox/discordgox/option"
	"github.com/discordgox/discordgox/rest"
	"github.com/discordgox/discordgox/types"
)

// Roles returns a MemberRoleManager for this guild member.
func (m *Member) Roles() MemberRoleManager {
	if m == nil {
		return MemberRoleManager{}
	}
	return MemberRoleManager{
		c:       m.Client,
		guildID: m.GuildID(),
		userID:  m.UserID(),
	}
}

// MemberRoleManager reads, assigns, and revokes roles for one guild member.
type MemberRoleManager struct {
	c       *Client
	guildID Snowflake
	userID  Snowflake
}

// Cache returns the member's resolved cached RoleData entries from Client.State.
func (m MemberRoleManager) Cache(ctx context.Context) ([]types.RoleData, error) {
	if m.c == nil || m.c.State == nil {
		return nil, nil
	}
	mem, ok, err := m.c.State.Members.Get(ctx, cache.CompositeKey{
		ScopeID:  m.guildID,
		EntityID: m.userID,
	})
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, ErrEntityNotCached
	}
	out := make([]types.RoleData, 0, len(mem.Roles))
	for _, rid := range mem.Roles {
		if role, rOK, rErr := m.c.State.Roles.Get(ctx, cache.CompositeKey{ScopeID: m.guildID, EntityID: rid}); rErr == nil && rOK {
			out = append(out, role)
		}
	}
	return out, nil
}

// Add assigns roleID to this member.
func (m MemberRoleManager) Add(ctx context.Context, roleID Snowflake, opts ...rest.RequestOption) error {
	return m.c.REST.AddGuildMemberRole(ctx, m.guildID, m.userID, roleID, opts...)
}

// Remove revokes roleID from this member.
func (m MemberRoleManager) Remove(ctx context.Context, roleID Snowflake, opts ...rest.RequestOption) error {
	return m.c.REST.RemoveGuildMemberRole(ctx, m.guildID, m.userID, roleID, opts...)
}

// Set replaces all roles assigned to this member and updates Client.State.
func (m MemberRoleManager) Set(ctx context.Context, roleIDs []Snowflake, opts ...rest.RequestOption) (*Member, error) {
	data, err := m.c.REST.ModifyGuildMember(ctx, m.guildID, m.userID, rest.ModifyGuildMemberParams{
		Roles: option.Value(slices.Clone(roleIDs)),
	}, opts...)
	if err != nil {
		return nil, err
	}
	return cacheMemberSnapshot(ctx, m.c, m.guildID, data), nil
}

// Reactions returns a MessageReactionManager for this message.
func (m *Message) Reactions() MessageReactionManager {
	if m == nil {
		return MessageReactionManager{}
	}
	return MessageReactionManager{
		c:         m.Client,
		channelID: m.Data.ChannelID,
		messageID: m.Data.ID,
	}
}

// MessageReactionManager reads, adds, and removes reactions on one message.
type MessageReactionManager struct {
	c         *Client
	channelID Snowflake
	messageID Snowflake
}

// Cache returns a copy of the message's cached ReactionData list, if cached.
func (m MessageReactionManager) Cache() ([]types.ReactionData, bool) {
	reactions, ok, _ := m.CacheCtx(context.Background())
	return reactions, ok
}

// CacheCtx returns a copy of the message's cached ReactionData list using ctx and returns any store error.
func (m MessageReactionManager) CacheCtx(ctx context.Context) ([]types.ReactionData, bool, error) {
	if m.c == nil || m.c.State == nil {
		return nil, false, nil
	}
	msg, ok, err := m.c.State.Messages.Get(ctx, cache.CompositeKey{
		ScopeID:  m.channelID,
		EntityID: m.messageID,
	})
	if err != nil {
		return nil, false, err
	}
	if !ok {
		return nil, false, nil
	}
	return slices.Clone(msg.Reactions), true, nil
}

// Add adds an emoji reaction as the bot user to this message.
func (m MessageReactionManager) Add(ctx context.Context, emoji string, opts ...rest.RequestOption) error {
	return m.c.REST.CreateReaction(ctx, m.channelID, m.messageID, emoji, opts...)
}

// RemoveOwn removes the bot user's emoji reaction from this message.
func (m MessageReactionManager) RemoveOwn(ctx context.Context, emoji string, opts ...rest.RequestOption) error {
	return m.c.REST.DeleteOwnReaction(ctx, m.channelID, m.messageID, emoji, opts...)
}

// RemoveUser removes userID's emoji reaction from this message.
func (m MessageReactionManager) RemoveUser(ctx context.Context, emoji string, userID Snowflake, opts ...rest.RequestOption) error {
	return m.c.REST.DeleteUserReaction(ctx, m.channelID, m.messageID, emoji, userID, opts...)
}

// RemoveAll removes all reactions from this message.
func (m MessageReactionManager) RemoveAll(ctx context.Context, opts ...rest.RequestOption) error {
	return m.c.REST.DeleteAllReactions(ctx, m.channelID, m.messageID, opts...)
}

// RemoveEmoji removes all reactions for emoji from this message.
func (m MessageReactionManager) RemoveEmoji(ctx context.Context, emoji string, opts ...rest.RequestOption) error {
	return m.c.REST.DeleteAllReactionsForEmoji(ctx, m.channelID, m.messageID, emoji, opts...)
}

// FetchUsers lists users who reacted with emoji on this message via REST and caches them.
func (m MessageReactionManager) FetchUsers(ctx context.Context, emoji string, params rest.GetReactionsParams, opts ...rest.RequestOption) ([]*User, error) {
	raw, err := m.c.REST.GetReactions(ctx, m.channelID, m.messageID, emoji, params, opts...)
	if err != nil {
		return nil, err
	}
	out := make([]*User, 0, len(raw))
	for _, u := range raw {
		if m.c.State != nil {
			_ = m.c.State.Users.Set(ctx, u.ID, u)
		}
		out = append(out, m.c.wrapUser(u, false))
	}
	return out, nil
}

// PaginateUsers iterates through users who reacted with emoji on this message via REST.
func (m MessageReactionManager) PaginateUsers(ctx context.Context, emoji string, params rest.GetReactionsParams, opts ...rest.RequestOption) iter.Seq2[*User, error] {
	return func(yield func(*User, error) bool) {
		if m.c == nil || m.c.REST == nil {
			return
		}
		for u, err := range m.c.REST.PaginateReactions(ctx, m.channelID, m.messageID, emoji, params, opts...) {
			if err != nil {
				yield(nil, err)
				return
			}
			if m.c.State != nil {
				_ = m.c.State.Users.Set(ctx, u.ID, u)
			}
			if !yield(m.c.wrapUser(u, false), nil) {
				return
			}
		}
	}
}
