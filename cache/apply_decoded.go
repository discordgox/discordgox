package cache

import (
	"context"

	"github.com/discordgox/discordgox/snowflake"
	"github.com/discordgox/discordgox/types"
)

// ApplyMessageCreate updates cached user and message stores from an already-decoded MESSAGE_CREATE payload.
func (s *StateCache) ApplyMessageCreate(ctx context.Context, msg types.MessageData) error {
	if msg.Author != nil {
		_ = s.Users.Set(ctx, msg.Author.ID, *msg.Author)
	}
	return s.Messages.Set(ctx, CompositeKey{ScopeID: msg.ChannelID, EntityID: msg.ID}, msg)
}

// ApplyMessageDelete removes a deleted message from StateCache.Messages.
func (s *StateCache) ApplyMessageDelete(ctx context.Context, channelID, messageID snowflake.ID) error {
	return s.Messages.Delete(ctx, CompositeKey{ScopeID: channelID, EntityID: messageID})
}

// ApplyGuildMemberAdd updates cached user and member stores from an already-decoded GUILD_MEMBER_ADD payload.
func (s *StateCache) ApplyGuildMemberAdd(ctx context.Context, m types.MemberData) error {
	return s.upsertMember(ctx, m)
}

// ApplyGuildMemberUpdate updates cached user and member stores from an already-decoded GUILD_MEMBER_UPDATE payload,
// preserving cached JoinedAt when the partial update omits it.
func (s *StateCache) ApplyGuildMemberUpdate(ctx context.Context, m types.MemberData) error {
	if m.User != nil {
		if existing, ok, err := s.Members.Get(ctx, CompositeKey{ScopeID: m.GuildID, EntityID: m.User.ID}); err == nil && ok {
			if m.JoinedAt.IsZero() {
				m.JoinedAt = existing.JoinedAt
			}
		}
	}
	return s.upsertMember(ctx, m)
}

// ApplyGuildMemberRemove removes a departed member from StateCache.Members.
func (s *StateCache) ApplyGuildMemberRemove(ctx context.Context, guildID, userID snowflake.ID) error {
	return s.Members.Delete(ctx, CompositeKey{ScopeID: guildID, EntityID: userID})
}

// ApplyVoiceStateUpdate updates StateCache.VoiceStates (and embedded member/user state) from an already-decoded VOICE_STATE_UPDATE payload.
func (s *StateCache) ApplyVoiceStateUpdate(ctx context.Context, vs types.VoiceStateData) error {
	gid, _ := vs.GuildID.Unwrap()
	key := CompositeKey{ScopeID: gid, EntityID: vs.UserID}
	if chID, ok := vs.ChannelID.Get(); !ok || chID == 0 {
		return s.VoiceStates.Delete(ctx, key)
	}
	if vs.Member != nil {
		mc := *vs.Member
		mc.GuildID = gid
		_ = s.upsertMember(ctx, mc)
	}
	return s.VoiceStates.Set(ctx, key, vs)
}
