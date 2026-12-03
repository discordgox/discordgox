package types

import (
	"time"

	"github.com/discordgox/discordgox/bitfield"
	"github.com/discordgox/discordgox/option"
	"github.com/discordgox/discordgox/snowflake"
)

// VerificationLevel sets the verification requirement for guild members.
type VerificationLevel uint8

const (
	// VerificationLevelNone places no verification requirement on members.
	VerificationLevelNone VerificationLevel = 0
	// VerificationLevelLow requires a verified email address.
	VerificationLevelLow VerificationLevel = 1
	// VerificationLevelMedium requires the account to be registered for more than 5 minutes.
	VerificationLevelMedium VerificationLevel = 2
	// VerificationLevelHigh requires the member to be in the guild for more than 10 minutes.
	VerificationLevelHigh VerificationLevel = 3
	// VerificationLevelVeryHigh requires a verified phone number.
	VerificationLevelVeryHigh VerificationLevel = 4
)

// DefaultMessageNotificationLevel controls default push notifications in a guild.
type DefaultMessageNotificationLevel uint8

const (
	// MessageNotificationsAllMessages notifies members for every message.
	MessageNotificationsAllMessages DefaultMessageNotificationLevel = 0
	// MessageNotificationsOnlyMentions notifies members only for mentions.
	MessageNotificationsOnlyMentions DefaultMessageNotificationLevel = 1
)

// ExplicitContentFilterLevel sets media scanning for a guild.
type ExplicitContentFilterLevel uint8

const (
	// ExplicitContentFilterDisabled disables media scanning.
	ExplicitContentFilterDisabled ExplicitContentFilterLevel = 0
	// ExplicitContentFilterMembersWithoutRoles scans media from members without a role.
	ExplicitContentFilterMembersWithoutRoles ExplicitContentFilterLevel = 1
	// ExplicitContentFilterAllMembers scans media from every member.
	ExplicitContentFilterAllMembers ExplicitContentFilterLevel = 2
)

// GuildNSFWLevel classifies a guild's NSFW status.
type GuildNSFWLevel uint8

const (
	// GuildNSFWLevelDefault is the default NSFW level.
	GuildNSFWLevelDefault GuildNSFWLevel = 0
	// GuildNSFWLevelExplicit marks the guild as explicit.
	GuildNSFWLevelExplicit GuildNSFWLevel = 1
	// GuildNSFWLevelSafe marks the guild as safe.
	GuildNSFWLevelSafe GuildNSFWLevel = 2
	// GuildNSFWLevelAgeRestricted marks the guild as age restricted.
	GuildNSFWLevelAgeRestricted GuildNSFWLevel = 3
)

// PremiumTier represents a guild's Server Boost level.
type PremiumTier uint8

const (
	// PremiumTierNone means the guild has no Server Boost level.
	PremiumTierNone PremiumTier = 0
	// PremiumTierTier1 is Server Boost level 1.
	PremiumTierTier1 PremiumTier = 1
	// PremiumTierTier2 is Server Boost level 2.
	PremiumTierTier2 PremiumTier = 2
	// PremiumTierTier3 is Server Boost level 3.
	PremiumTierTier3 PremiumTier = 3
)

// RoleTags contains metadata about special guild roles.
//
// Note on Discord API v10 null-presence booleans: Discord encodes
// PremiumSubscriber ("premium_subscriber": null), AvailableForPurchase
// ("available_for_purchase": null), and GuildConnections
// ("guild_connections": null) as JSON null when true and omits them when false.
// Prefer IsPremiumSubscriber, IsAvailableForPurchase, and IsGuildConnections
// over ValueOr(false), which treats null as false.
type RoleTags struct {
	BotID                 option.Optional[snowflake.ID] `json:"bot_id,omitzero"`
	IntegrationID         option.Optional[snowflake.ID] `json:"integration_id,omitzero"`
	PremiumSubscriber     option.Nullable[bool]         `json:"premium_subscriber,omitzero"`
	SubscriptionListingID option.Optional[snowflake.ID] `json:"subscription_listing_id,omitzero"`
	AvailableForPurchase  option.Nullable[bool]         `json:"available_for_purchase,omitzero"`
	GuildConnections      option.Nullable[bool]         `json:"guild_connections,omitzero"`
}

func roleTagPresent(f option.Nullable[bool]) bool {
	if f.IsUndefined() {
		return false
	}
	if f.IsNull() {
		return true
	}
	v, _ := f.Get()
	return v
}

// IsPremiumSubscriber reports whether this role is the guild's Booster role
// (handling Discord's `"premium_subscriber": null` presence encoding).
func (t *RoleTags) IsPremiumSubscriber() bool {
	return t != nil && roleTagPresent(t.PremiumSubscriber)
}

// IsAvailableForPurchase reports whether this role can be purchased
// (handling Discord's `"available_for_purchase": null` presence encoding).
func (t *RoleTags) IsAvailableForPurchase() bool {
	return t != nil && roleTagPresent(t.AvailableForPurchase)
}

// IsGuildConnections reports whether this role is a linked-role connection role
// (handling Discord's `"guild_connections": null` presence encoding).
func (t *RoleTags) IsGuildConnections() bool {
	return t != nil && roleTagPresent(t.GuildConnections)
}

// RoleData represents a Discord Guild Role object (API v10).
type RoleData struct {
	ID           snowflake.ID            `json:"id"`
	Name         string                  `json:"name"`
	Color        int                     `json:"color"`
	Hoist        bool                    `json:"hoist"`
	Icon         option.Nullable[string] `json:"icon,omitzero"`
	UnicodeEmoji option.Nullable[string] `json:"unicode_emoji,omitzero"`
	Position     int                     `json:"position"`
	Permissions  bitfield.Permissions    `json:"permissions"`
	Managed      bool                    `json:"managed"`
	Mentionable  bool                    `json:"mentionable"`
	Tags         *RoleTags               `json:"tags,omitzero"`
	Flags        int                     `json:"flags"`
}

// MemberData represents a Discord Guild Member object (API v10).
type MemberData struct {
	GuildID                    snowflake.ID                          `json:"guild_id,omitzero"`
	User                       *UserData                             `json:"user,omitzero"`
	Nick                       option.Nullable[string]               `json:"nick,omitzero"`
	Avatar                     option.Nullable[string]               `json:"avatar,omitzero"`
	Banner                     option.Nullable[string]               `json:"banner,omitzero"`
	Roles                      []snowflake.ID                        `json:"roles"`
	JoinedAt                   time.Time                             `json:"joined_at"`
	PremiumSince               option.Nullable[time.Time]            `json:"premium_since,omitzero"`
	Deaf                       bool                                  `json:"deaf"`
	Mute                       bool                                  `json:"mute"`
	Flags                      int                                   `json:"flags"`
	Pending                    option.Optional[bool]                 `json:"pending,omitzero"`
	Permissions                option.Optional[bitfield.Permissions] `json:"permissions,omitzero"`
	CommunicationDisabledUntil option.Nullable[time.Time]            `json:"communication_disabled_until,omitzero"`
}

// EmojiData represents a custom or standard Discord Emoji object.
type EmojiData struct {
	ID            option.Nullable[snowflake.ID] `json:"id,omitzero"`
	Name          option.Nullable[string]       `json:"name,omitzero"`
	Roles         []snowflake.ID                `json:"roles,omitzero"`
	User          *UserData                     `json:"user,omitzero"`
	RequireColons option.Optional[bool]         `json:"require_colons,omitzero"`
	Managed       option.Optional[bool]         `json:"managed,omitzero"`
	Animated      option.Optional[bool]         `json:"animated,omitzero"`
	Available     option.Optional[bool]         `json:"available,omitzero"`
}

// StickerFormatType identifies the file format of a Discord sticker.
type StickerFormatType uint8

const (
	// StickerFormatPNG is a PNG sticker.
	StickerFormatPNG StickerFormatType = 1
	// StickerFormatAPNG is an animated PNG sticker.
	StickerFormatAPNG StickerFormatType = 2
	// StickerFormatLottie is a Lottie sticker.
	StickerFormatLottie StickerFormatType = 3
	// StickerFormatGIF is a GIF sticker.
	StickerFormatGIF StickerFormatType = 4
)

// StickerData represents a Discord Sticker object.
type StickerData struct {
	ID          snowflake.ID                  `json:"id"`
	PackID      option.Optional[snowflake.ID] `json:"pack_id,omitzero"`
	Name        string                        `json:"name"`
	Description option.Nullable[string]       `json:"description,omitzero"`
	Tags        string                        `json:"tags"`
	Type        uint8                         `json:"type"`
	FormatType  StickerFormatType             `json:"format_type"`
	Available   option.Optional[bool]         `json:"available,omitzero"`
	GuildID     option.Optional[snowflake.ID] `json:"guild_id,omitzero"`
	User        *UserData                     `json:"user,omitzero"`
	SortValue   option.Optional[int]          `json:"sort_value,omitzero"`
}

// VoiceStateData represents a user's voice connection state in a guild.
type VoiceStateData struct {
	GuildID                 option.Optional[snowflake.ID] `json:"guild_id,omitzero"`
	ChannelID               option.Nullable[snowflake.ID] `json:"channel_id,omitzero"`
	UserID                  snowflake.ID                  `json:"user_id"`
	Member                  *MemberData                   `json:"member,omitzero"`
	SessionID               string                        `json:"session_id"`
	Deaf                    bool                          `json:"deaf"`
	Mute                    bool                          `json:"mute"`
	SelfDeaf                bool                          `json:"self_deaf"`
	SelfMute                bool                          `json:"self_mute"`
	SelfStream              option.Optional[bool]         `json:"self_stream,omitzero"`
	SelfVideo               bool                          `json:"self_video"`
	Suppress                bool                          `json:"suppress"`
	RequestToSpeakTimestamp option.Nullable[time.Time]    `json:"request_to_speak_timestamp,omitzero"`
}

// UnavailableGuild represents a stub guild entry received in READY or GUILD_DELETE.
type UnavailableGuild struct {
	ID          snowflake.ID          `json:"id"`
	Unavailable option.Optional[bool] `json:"unavailable,omitzero"`
}

// GuildData represents a Discord Guild (Server) object (API v10).
type GuildData struct {
	ID                          snowflake.ID                          `json:"id"`
	Name                        string                                `json:"name"`
	Icon                        option.Nullable[string]               `json:"icon,omitzero"`
	IconHash                    option.Nullable[string]               `json:"icon_hash,omitzero"`
	Splash                      option.Nullable[string]               `json:"splash,omitzero"`
	DiscoverySplash             option.Nullable[string]               `json:"discovery_splash,omitzero"`
	Owner                       option.Optional[bool]                 `json:"owner,omitzero"`
	OwnerID                     snowflake.ID                          `json:"owner_id"`
	Permissions                 option.Optional[bitfield.Permissions] `json:"permissions,omitzero"`
	AFKChannelID                option.Nullable[snowflake.ID]         `json:"afk_channel_id,omitzero"`
	AFKTimeout                  int                                   `json:"afk_timeout"`
	WidgetEnabled               option.Optional[bool]                 `json:"widget_enabled,omitzero"`
	WidgetChannelID             option.Nullable[snowflake.ID]         `json:"widget_channel_id,omitzero"`
	VerificationLevel           VerificationLevel                     `json:"verification_level"`
	DefaultMessageNotifications DefaultMessageNotificationLevel       `json:"default_message_notifications"`
	ExplicitContentFilter       ExplicitContentFilterLevel            `json:"explicit_content_filter"`
	Roles                       []RoleData                            `json:"roles"`
	Emojis                      []EmojiData                           `json:"emojis"`
	Features                    []string                              `json:"features"`
	MFALevel                    uint8                                 `json:"mfa_level"`
	ApplicationID               option.Nullable[snowflake.ID]         `json:"application_id,omitzero"`
	SystemChannelID             option.Nullable[snowflake.ID]         `json:"system_channel_id,omitzero"`
	SystemChannelFlags          bitfield.GuildSystemChannelFlags      `json:"system_channel_flags"`
	RulesChannelID              option.Nullable[snowflake.ID]         `json:"rules_channel_id,omitzero"`
	MaxPresences                option.Nullable[int]                  `json:"max_presences,omitzero"`
	MaxMembers                  option.Optional[int]                  `json:"max_members,omitzero"`
	VanityURLCode               option.Nullable[string]               `json:"vanity_url_code,omitzero"`
	Description                 option.Nullable[string]               `json:"description,omitzero"`
	Banner                      option.Nullable[string]               `json:"banner,omitzero"`
	PremiumTier                 PremiumTier                           `json:"premium_tier"`
	PremiumSubscriptionCount    option.Optional[int]                  `json:"premium_subscription_count,omitzero"`
	PreferredLocale             Locale                                `json:"preferred_locale"`
	PublicUpdatesChannelID      option.Nullable[snowflake.ID]         `json:"public_updates_channel_id,omitzero"`
	MaxVideoChannelUsers        option.Optional[int]                  `json:"max_video_channel_users,omitzero"`
	MaxStageVideoChannelUsers   option.Optional[int]                  `json:"max_stage_video_channel_users,omitzero"`
	ApproximateMemberCount      option.Optional[int]                  `json:"approximate_member_count,omitzero"`
	ApproximatePresenceCount    option.Optional[int]                  `json:"approximate_presence_count,omitzero"`
	NSFWLevel                   GuildNSFWLevel                        `json:"nsfw_level"`
	Stickers                    []StickerData                         `json:"stickers,omitzero"`
	PremiumProgressBarEnabled   bool                                  `json:"premium_progress_bar_enabled"`
	SafetyAlertsChannelID       option.Nullable[snowflake.ID]         `json:"safety_alerts_channel_id,omitzero"`

	// Fields present on Gateway GUILD_CREATE payloads.
	JoinedAt             option.Optional[time.Time] `json:"joined_at,omitzero"`
	Large                option.Optional[bool]      `json:"large,omitzero"`
	Unavailable          option.Optional[bool]      `json:"unavailable,omitzero"`
	MemberCount          option.Optional[int]       `json:"member_count,omitzero"`
	VoiceStates          []VoiceStateData           `json:"voice_states,omitzero"`
	Members              []MemberData               `json:"members,omitzero"`
	Channels             []ChannelData              `json:"channels,omitzero"`
	Threads              []ChannelData              `json:"threads,omitzero"`
	Presences            []PresenceUpdateData       `json:"presences,omitzero"`
	StageInstances       []StageInstanceData        `json:"stage_instances,omitzero"`
	GuildScheduledEvents []GuildScheduledEventData  `json:"guild_scheduled_events,omitzero"`
	SoundboardSounds     []SoundboardSoundData      `json:"soundboard_sounds,omitzero"`
}
