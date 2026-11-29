package types

import (
	"time"

	"github.com/discordgox/discordgox/option"
	"github.com/discordgox/discordgox/snowflake"
)

// InviteType classifies the destination kind of a Discord Invite.
type InviteType uint8

const (
	// InviteTypeGuild is an invite to a guild channel.
	InviteTypeGuild InviteType = 0
	// InviteTypeGroupDM is an invite to a group DM.
	InviteTypeGroupDM InviteType = 1
	// InviteTypeFriend is a friend invite.
	InviteTypeFriend InviteType = 2
)

// InviteTargetType classifies special invite targets (voice stream or embedded activity).
type InviteTargetType uint8

const (
	// InviteTargetStream targets an active Go Live voice stream.
	InviteTargetStream InviteTargetType = 1
	// InviteTargetEmbeddedApplication targets an embedded activity application.
	InviteTargetEmbeddedApplication InviteTargetType = 2
)

// InviteData represents a Discord Invite object with optional metadata counts.
type InviteData struct {
	Type                     option.Optional[InviteType]       `json:"type,omitzero"`
	Code                     string                            `json:"code"`
	Guild                    *GuildData                        `json:"guild,omitzero"`
	Channel                  *ChannelData                      `json:"channel,omitzero"`
	Inviter                  *UserData                         `json:"inviter,omitzero"`
	TargetType               option.Optional[InviteTargetType] `json:"target_type,omitzero"`
	TargetUser               *UserData                         `json:"target_user,omitzero"`
	TargetApplication        *ApplicationData                  `json:"target_application,omitzero"`
	ApproximatePresenceCount option.Optional[int]              `json:"approximate_presence_count,omitzero"`
	ApproximateMemberCount   option.Optional[int]              `json:"approximate_member_count,omitzero"`
	ExpiresAt                option.Nullable[time.Time]        `json:"expires_at,omitzero"`
	GuildScheduledEvent      *GuildScheduledEventData          `json:"guild_scheduled_event,omitzero"`
	Flags                    option.Optional[int]              `json:"flags,omitzero"`
	// Metadata fields included in GET /channels/{id}/invites and GET /guilds/{id}/invites.
	Uses      option.Optional[int]       `json:"uses,omitzero"`
	MaxUses   option.Optional[int]       `json:"max_uses,omitzero"`
	MaxAge    option.Optional[int]       `json:"max_age,omitzero"`
	Temporary option.Optional[bool]      `json:"temporary,omitzero"`
	CreatedAt option.Optional[time.Time] `json:"created_at,omitzero"`
}

// WebhookType identifies the category of a Discord Webhook.
type WebhookType uint8

const (
	// WebhookTypeIncoming is a standard incoming webhook that posts messages to a channel.
	WebhookTypeIncoming WebhookType = 1
	// WebhookTypeChannelFollower is an internal webhook created by following an announcement channel.
	WebhookTypeChannelFollower WebhookType = 2
	// WebhookTypeApplication is a webhook owned by a Discord application.
	WebhookTypeApplication WebhookType = 3
)

// WebhookData represents a Discord Webhook object (API v10).
type WebhookData struct {
	ID            snowflake.ID                  `json:"id"`
	Type          WebhookType                   `json:"type"`
	GuildID       option.Nullable[snowflake.ID] `json:"guild_id,omitzero"`
	ChannelID     option.Nullable[snowflake.ID] `json:"channel_id,omitzero"`
	User          *UserData                     `json:"user,omitzero"`
	Name          option.Nullable[string]       `json:"name,omitzero"`
	Avatar        option.Nullable[string]       `json:"avatar,omitzero"`
	Token         option.Optional[string]       `json:"token,omitzero"`
	ApplicationID option.Nullable[snowflake.ID] `json:"application_id,omitzero"`
	SourceGuild   *GuildData                    `json:"source_guild,omitzero"`
	SourceChannel *ChannelData                  `json:"source_channel,omitzero"`
	URL           option.Optional[string]       `json:"url,omitzero"`
}
