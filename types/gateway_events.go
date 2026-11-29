package types

import (
	"time"

	"github.com/discordgox/discord.go/option"
	"github.com/discordgox/discord.go/snowflake"
)

// RequestGuildMembersData is the outgoing Gateway Opcode 8 payload for chunking guild members.
type RequestGuildMembersData struct {
	GuildID   snowflake.ID            `json:"guild_id"`
	Query     option.Optional[string] `json:"query,omitzero"`
	Limit     int                     `json:"limit"`
	Presences option.Optional[bool]   `json:"presences,omitzero"`
	UserIDs   []snowflake.ID          `json:"user_ids,omitzero"`
	Nonce     option.Optional[string] `json:"nonce,omitzero"`
}

// RequestSoundboardSoundsData is the outgoing Gateway Opcode 31 payload.
type RequestSoundboardSoundsData struct {
	GuildIDs []snowflake.ID `json:"guild_ids"`
}

// ResumedDispatchData represents the Gateway RESUMED dispatch payload.
type ResumedDispatchData struct {
	Trace []string `json:"_trace,omitzero"`
}

// ChannelPinsUpdateData represents a CHANNEL_PINS_UPDATE dispatch payload.
type ChannelPinsUpdateData struct {
	GuildID          option.Optional[snowflake.ID] `json:"guild_id,omitzero"`
	ChannelID        snowflake.ID                  `json:"channel_id"`
	LastPinTimestamp option.Nullable[time.Time]    `json:"last_pin_timestamp,omitzero"`
}

// ThreadListSyncData represents a THREAD_LIST_SYNC dispatch payload.
type ThreadListSyncData struct {
	GuildID    snowflake.ID       `json:"guild_id"`
	ChannelIDs []snowflake.ID     `json:"channel_ids,omitzero"`
	Threads    []ChannelData      `json:"threads"`
	Members    []ThreadMemberData `json:"members"`
}

// ThreadMemberUpdateData represents a THREAD_MEMBER_UPDATE dispatch payload.
type ThreadMemberUpdateData struct {
	ThreadMemberData
	GuildID snowflake.ID `json:"guild_id"`
}

// ThreadMembersUpdateData represents a THREAD_MEMBERS_UPDATE dispatch payload.
type ThreadMembersUpdateData struct {
	ID               snowflake.ID       `json:"id"`
	GuildID          snowflake.ID       `json:"guild_id"`
	MemberCount      int                `json:"member_count"`
	AddedMembers     []ThreadMemberData `json:"added_members,omitzero"`
	RemovedMemberIDs []snowflake.ID     `json:"removed_member_ids,omitzero"`
}

// GuildBanEventData represents a GUILD_BAN_ADD or GUILD_BAN_REMOVE dispatch payload.
type GuildBanEventData struct {
	GuildID snowflake.ID `json:"guild_id"`
	User    UserData     `json:"user"`
}

// GuildEmojisUpdateData represents a GUILD_EMOJIS_UPDATE dispatch payload.
type GuildEmojisUpdateData struct {
	GuildID snowflake.ID `json:"guild_id"`
	Emojis  []EmojiData  `json:"emojis"`
}

// GuildStickersUpdateData represents a GUILD_STICKERS_UPDATE dispatch payload.
type GuildStickersUpdateData struct {
	GuildID  snowflake.ID  `json:"guild_id"`
	Stickers []StickerData `json:"stickers"`
}

// GuildIntegrationsUpdateData represents a GUILD_INTEGRATIONS_UPDATE dispatch payload.
type GuildIntegrationsUpdateData struct {
	GuildID snowflake.ID `json:"guild_id"`
}

// GuildRoleEventData represents a GUILD_ROLE_CREATE or GUILD_ROLE_UPDATE dispatch payload.
type GuildRoleEventData struct {
	GuildID snowflake.ID `json:"guild_id"`
	Role    RoleData     `json:"role"`
}

// GuildRoleDeleteData represents a GUILD_ROLE_DELETE dispatch payload.
type GuildRoleDeleteData struct {
	GuildID snowflake.ID `json:"guild_id"`
	RoleID  snowflake.ID `json:"role_id"`
}

// GuildMembersChunkData represents a GUILD_MEMBERS_CHUNK dispatch payload in response to Op 8.
type GuildMembersChunkData struct {
	GuildID    snowflake.ID            `json:"guild_id"`
	Members    []MemberData            `json:"members"`
	ChunkIndex int                     `json:"chunk_index"`
	ChunkCount int                     `json:"chunk_count"`
	NotFound   []snowflake.ID          `json:"not_found,omitzero"`
	Presences  []PresenceUpdateData    `json:"presences,omitzero"`
	Nonce      option.Optional[string] `json:"nonce,omitzero"`
}

// GuildScheduledEventUserEventData represents GUILD_SCHEDULED_EVENT_USER_ADD / USER_REMOVE.
type GuildScheduledEventUserEventData struct {
	GuildScheduledEventID snowflake.ID `json:"guild_scheduled_event_id"`
	UserID                snowflake.ID `json:"user_id"`
	GuildID               snowflake.ID `json:"guild_id"`
}

// GuildSoundboardSoundDeleteData represents GUILD_SOUNDBOARD_SOUND_DELETE.
type GuildSoundboardSoundDeleteData struct {
	SoundID snowflake.ID `json:"sound_id"`
	GuildID snowflake.ID `json:"guild_id"`
}

// GuildSoundboardSoundsUpdateData represents GUILD_SOUNDBOARD_SOUNDS_UPDATE.
type GuildSoundboardSoundsUpdateData struct {
	SoundboardSounds []SoundboardSoundData `json:"soundboard_sounds"`
	GuildID          snowflake.ID          `json:"guild_id"`
}

// SoundboardSoundsDispatchData represents SOUNDBOARD_SOUNDS (in response to Op 31).
type SoundboardSoundsDispatchData struct {
	SoundboardSounds []SoundboardSoundData `json:"soundboard_sounds"`
	GuildID          snowflake.ID          `json:"guild_id"`
}

// IntegrationEventData represents INTEGRATION_CREATE or INTEGRATION_UPDATE.
type IntegrationEventData struct {
	IntegrationData
	GuildID snowflake.ID `json:"guild_id"`
}

// IntegrationDeleteData represents INTEGRATION_DELETE.
type IntegrationDeleteData struct {
	ID            snowflake.ID                  `json:"id"`
	GuildID       snowflake.ID                  `json:"guild_id"`
	ApplicationID option.Optional[snowflake.ID] `json:"application_id,omitzero"`
}

// InviteCreateData represents INVITE_CREATE.
type InviteCreateData struct {
	ChannelID         snowflake.ID                      `json:"channel_id"`
	Code              string                            `json:"code"`
	CreatedAt         time.Time                         `json:"created_at"`
	GuildID           option.Optional[snowflake.ID]     `json:"guild_id,omitzero"`
	Inviter           *UserData                         `json:"inviter,omitzero"`
	MaxAge            int                               `json:"max_age"`
	MaxUses           int                               `json:"max_uses"`
	TargetType        option.Optional[InviteTargetType] `json:"target_type,omitzero"`
	TargetUser        *UserData                         `json:"target_user,omitzero"`
	TargetApplication *ApplicationData                  `json:"target_application,omitzero"`
	Temporary         bool                              `json:"temporary"`
	Uses              int                               `json:"uses"`
}

// InviteDeleteData represents INVITE_DELETE.
type InviteDeleteData struct {
	ChannelID snowflake.ID                  `json:"channel_id"`
	GuildID   option.Optional[snowflake.ID] `json:"guild_id,omitzero"`
	Code      string                        `json:"code"`
}

// MessageReactionRemoveAllData represents MESSAGE_REACTION_REMOVE_ALL.
type MessageReactionRemoveAllData struct {
	ChannelID snowflake.ID                  `json:"channel_id"`
	MessageID snowflake.ID                  `json:"message_id"`
	GuildID   option.Optional[snowflake.ID] `json:"guild_id,omitzero"`
}

// MessageReactionRemoveEmojiData represents MESSAGE_REACTION_REMOVE_EMOJI.
type MessageReactionRemoveEmojiData struct {
	ChannelID snowflake.ID                  `json:"channel_id"`
	GuildID   option.Optional[snowflake.ID] `json:"guild_id,omitzero"`
	MessageID snowflake.ID                  `json:"message_id"`
	Emoji     EmojiData                     `json:"emoji"`
}

// MessagePollVoteData represents MESSAGE_POLL_VOTE_ADD and MESSAGE_POLL_VOTE_REMOVE.
type MessagePollVoteData struct {
	UserID    snowflake.ID                  `json:"user_id"`
	ChannelID snowflake.ID                  `json:"channel_id"`
	MessageID snowflake.ID                  `json:"message_id"`
	GuildID   option.Optional[snowflake.ID] `json:"guild_id,omitzero"`
	AnswerID  int                           `json:"answer_id"`
}

// TypingStartData represents TYPING_START.
type TypingStartData struct {
	ChannelID snowflake.ID                  `json:"channel_id"`
	GuildID   option.Optional[snowflake.ID] `json:"guild_id,omitzero"`
	UserID    snowflake.ID                  `json:"user_id"`
	Timestamp int64                         `json:"timestamp"`
	Member    *MemberData                   `json:"member,omitzero"`
}

// VoiceChannelEffectSendData represents VOICE_CHANNEL_EFFECT_SEND.
type VoiceChannelEffectSendData struct {
	ChannelID     snowflake.ID                  `json:"channel_id"`
	GuildID       snowflake.ID                  `json:"guild_id"`
	UserID        snowflake.ID                  `json:"user_id"`
	Emoji         *EmojiData                    `json:"emoji,omitzero"`
	AnimationType option.Nullable[int]          `json:"animation_type,omitzero"`
	AnimationID   option.Optional[int]          `json:"animation_id,omitzero"`
	SoundID       option.Optional[snowflake.ID] `json:"sound_id,omitzero"`
	SoundVolume   option.Optional[float64]      `json:"sound_volume,omitzero"`
}

// WebhooksUpdateData represents WEBHOOKS_UPDATE.
type WebhooksUpdateData struct {
	GuildID   snowflake.ID `json:"guild_id"`
	ChannelID snowflake.ID `json:"channel_id"`
}
