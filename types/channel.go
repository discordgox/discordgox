package types

import (
	"time"

	"github.com/discordgox/discordgox/bitfield"
	"github.com/discordgox/discordgox/option"
	"github.com/discordgox/discordgox/snowflake"
)

// ChannelType identifies the kind of Discord channel or thread (API v10).
type ChannelType uint8

const (
	// ChannelTypeGuildText is a text channel within a guild.
	ChannelTypeGuildText ChannelType = 0
	// ChannelTypeDM is a direct message between two users.
	ChannelTypeDM ChannelType = 1
	// ChannelTypeGuildVoice is a voice channel within a guild.
	ChannelTypeGuildVoice ChannelType = 2
	// ChannelTypeGroupDM is a direct message between multiple users.
	ChannelTypeGroupDM ChannelType = 3
	// ChannelTypeGuildCategory is a category that organizes channels in a guild.
	ChannelTypeGuildCategory ChannelType = 4
	// ChannelTypeGuildAnnouncement is a channel whose messages can be followed and crossposted.
	ChannelTypeGuildAnnouncement ChannelType = 5
	// ChannelTypeAnnouncementThread is a thread inside a guild announcement channel.
	ChannelTypeAnnouncementThread ChannelType = 10
	// ChannelTypePublicThread is a thread inside a text, announcement, forum or media channel that anyone can view.
	ChannelTypePublicThread ChannelType = 11
	// ChannelTypePrivateThread is a thread that only invited members and moderators can view.
	ChannelTypePrivateThread ChannelType = 12
	// ChannelTypeGuildStageVoice is a stage channel for audiences of speakers.
	ChannelTypeGuildStageVoice ChannelType = 13
	// ChannelTypeGuildDirectory is a hub channel in a student hub.
	ChannelTypeGuildDirectory ChannelType = 14
	// ChannelTypeGuildForum is a channel that contains only threads.
	ChannelTypeGuildForum ChannelType = 15
	// ChannelTypeGuildMedia is a forum-like channel for media posts.
	ChannelTypeGuildMedia ChannelType = 16
)

// IsThread reports whether the channel type is a thread channel.
func (t ChannelType) IsThread() bool {
	return t == ChannelTypeAnnouncementThread || t == ChannelTypePublicThread || t == ChannelTypePrivateThread
}

// OverwriteType indicates whether a permission overwrite applies to a role (0) or member (1).
type OverwriteType uint8

const (
	// OverwriteTypeRole marks an overwrite that applies to a role.
	OverwriteTypeRole OverwriteType = 0
	// OverwriteTypeMember marks an overwrite that applies to a member.
	OverwriteTypeMember OverwriteType = 1
)

// PermissionOverwriteData represents a channel permission overwrite entry.
type PermissionOverwriteData struct {
	ID    snowflake.ID         `json:"id"`
	Type  OverwriteType        `json:"type"`
	Allow bitfield.Permissions `json:"allow"`
	Deny  bitfield.Permissions `json:"deny"`
}

// ThreadMetadata contains thread-specific archival and locking state.
type ThreadMetadata struct {
	Archived            bool                       `json:"archived"`
	AutoArchiveDuration int                        `json:"auto_archive_duration"`
	ArchiveTimestamp    time.Time                  `json:"archive_timestamp"`
	Locked              bool                       `json:"locked"`
	Invitable           option.Optional[bool]      `json:"invitable,omitzero"`
	CreateTimestamp     option.Nullable[time.Time] `json:"create_timestamp,omitzero"`
}

// ThreadMemberData represents a user joined to a thread.
type ThreadMemberData struct {
	ID            option.Optional[snowflake.ID] `json:"id,omitzero"`
	UserID        option.Optional[snowflake.ID] `json:"user_id,omitzero"`
	JoinTimestamp time.Time                     `json:"join_timestamp"`
	Flags         int                           `json:"flags"`
	Member        *MemberData                   `json:"member,omitzero"`
}

// ForumTagData represents a tag assignable to threads in a forum/media channel.
type ForumTagData struct {
	ID        snowflake.ID                  `json:"id"`
	Name      string                        `json:"name"`
	Moderated bool                          `json:"moderated"`
	EmojiID   option.Nullable[snowflake.ID] `json:"emoji_id,omitzero"`
	EmojiName option.Nullable[string]       `json:"emoji_name,omitzero"`
}

// DefaultReactionData defines the default emoji shown on forum/media posts.
type DefaultReactionData struct {
	EmojiID   option.Nullable[snowflake.ID] `json:"emoji_id,omitzero"`
	EmojiName option.Nullable[string]       `json:"emoji_name,omitzero"`
}

// ChannelData represents a Discord Channel object (API v10).
type ChannelData struct {
	ID                            snowflake.ID                           `json:"id"`
	Type                          ChannelType                            `json:"type"`
	GuildID                       option.Optional[snowflake.ID]          `json:"guild_id,omitzero"`
	Position                      option.Optional[int]                   `json:"position,omitzero"`
	PermissionOverwrites          []PermissionOverwriteData              `json:"permission_overwrites,omitzero"`
	Name                          option.Nullable[string]                `json:"name,omitzero"`
	Topic                         option.Nullable[string]                `json:"topic,omitzero"`
	NSFW                          option.Optional[bool]                  `json:"nsfw,omitzero"`
	LastMessageID                 option.Nullable[snowflake.ID]          `json:"last_message_id,omitzero"`
	Bitrate                       option.Optional[int]                   `json:"bitrate,omitzero"`
	UserLimit                     option.Optional[int]                   `json:"user_limit,omitzero"`
	RateLimitPerUser              option.Optional[int]                   `json:"rate_limit_per_user,omitzero"`
	Recipients                    []UserData                             `json:"recipients,omitzero"`
	Icon                          option.Nullable[string]                `json:"icon,omitzero"`
	OwnerID                       option.Optional[snowflake.ID]          `json:"owner_id,omitzero"`
	ApplicationID                 option.Optional[snowflake.ID]          `json:"application_id,omitzero"`
	Managed                       option.Optional[bool]                  `json:"managed,omitzero"`
	ParentID                      option.Nullable[snowflake.ID]          `json:"parent_id,omitzero"`
	LastPinTimestamp              option.Nullable[time.Time]             `json:"last_pin_timestamp,omitzero"`
	RTCRegion                     option.Nullable[string]                `json:"rtc_region,omitzero"`
	VideoQualityMode              option.Optional[int]                   `json:"video_quality_mode,omitzero"`
	MessageCount                  option.Optional[int]                   `json:"message_count,omitzero"`
	MemberCount                   option.Optional[int]                   `json:"member_count,omitzero"`
	ThreadMetadata                *ThreadMetadata                        `json:"thread_metadata,omitzero"`
	Member                        *ThreadMemberData                      `json:"member,omitzero"`
	DefaultAutoArchiveDuration    option.Optional[int]                   `json:"default_auto_archive_duration,omitzero"`
	Permissions                   option.Optional[bitfield.Permissions]  `json:"permissions,omitzero"`
	Flags                         option.Optional[bitfield.ChannelFlags] `json:"flags,omitzero"`
	TotalMessageSent              option.Optional[int]                   `json:"total_message_sent,omitzero"`
	AvailableTags                 []ForumTagData                         `json:"available_tags,omitzero"`
	AppliedTags                   []snowflake.ID                         `json:"applied_tags,omitzero"`
	DefaultReactionEmoji          *DefaultReactionData                   `json:"default_reaction_emoji,omitzero"`
	DefaultThreadRateLimitPerUser option.Optional[int]                   `json:"default_thread_rate_limit_per_user,omitzero"`
	DefaultSortOrder              option.Nullable[int]                   `json:"default_sort_order,omitzero"`
	DefaultForumLayout            option.Optional[int]                   `json:"default_forum_layout,omitzero"`
}
