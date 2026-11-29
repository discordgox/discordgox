package types

import (
	"time"

	"github.com/discordgox/discord.go/option"
	"github.com/discordgox/discord.go/snowflake"
)

// StagePrivacyLevel controls visibility of a Discord Stage instance.
type StagePrivacyLevel uint8

const (
	// StagePrivacyPublic makes the Stage instance visible in Server Discovery.
	StagePrivacyPublic StagePrivacyLevel = 1
	// StagePrivacyGuildOnly restricts the Stage instance to guild members.
	StagePrivacyGuildOnly StagePrivacyLevel = 2
)

// StageInstanceData represents an active Discord Stage channel session.
type StageInstanceData struct {
	ID                    snowflake.ID                  `json:"id"`
	GuildID               snowflake.ID                  `json:"guild_id"`
	ChannelID             snowflake.ID                  `json:"channel_id"`
	Topic                 string                        `json:"topic"`
	PrivacyLevel          StagePrivacyLevel             `json:"privacy_level"`
	DiscoverableDisabled  bool                          `json:"discoverable_disabled"`
	GuildScheduledEventID option.Nullable[snowflake.ID] `json:"guild_scheduled_event_id,omitzero"`
}

// OnboardingMode determines how Discord evaluates Guild onboarding criteria.
type OnboardingMode uint8

const (
	// OnboardingModeDefault counts only default channels toward onboarding criteria.
	OnboardingModeDefault OnboardingMode = 0
	// OnboardingModeAdvanced counts both default channels and questions toward onboarding criteria.
	OnboardingModeAdvanced OnboardingMode = 1
)

// OnboardingPromptType controls rendering of an onboarding prompt.
type OnboardingPromptType uint8

const (
	// OnboardingPromptMultipleChoice renders options as selectable pills or tiles.
	OnboardingPromptMultipleChoice OnboardingPromptType = 0
	// OnboardingPromptDropdown renders options in a dropdown menu.
	OnboardingPromptDropdown OnboardingPromptType = 1
)

// OnboardingPromptOptionData represents an answer option inside an OnboardingPromptData.
type OnboardingPromptOptionData struct {
	ID            snowflake.ID                  `json:"id,omitzero"`
	ChannelIDs    []snowflake.ID                `json:"channel_ids"`
	RoleIDs       []snowflake.ID                `json:"role_ids"`
	Emoji         *EmojiData                    `json:"emoji,omitzero"`
	EmojiID       option.Optional[snowflake.ID] `json:"emoji_id,omitzero"`
	EmojiName     option.Optional[string]       `json:"emoji_name,omitzero"`
	EmojiAnimated option.Optional[bool]         `json:"emoji_animated,omitzero"`
	Title         string                        `json:"title"`
	Description   option.Nullable[string]       `json:"description,omitzero"`
}

// OnboardingPromptData configures a question presented during guild onboarding.
type OnboardingPromptData struct {
	ID           snowflake.ID                 `json:"id,omitzero"`
	Type         OnboardingPromptType         `json:"type"`
	Options      []OnboardingPromptOptionData `json:"options"`
	Title        string                       `json:"title"`
	SingleSelect bool                         `json:"single_select"`
	Required     bool                         `json:"required"`
	InOnboarding bool                         `json:"in_onboarding"`
}

// GuildOnboardingData represents the Guild Onboarding configuration.
type GuildOnboardingData struct {
	GuildID           snowflake.ID           `json:"guild_id"`
	Prompts           []OnboardingPromptData `json:"prompts"`
	DefaultChannelIDs []snowflake.ID         `json:"default_channel_ids"`
	Enabled           bool                   `json:"enabled"`
	Mode              OnboardingMode         `json:"mode"`
}

// WelcomeScreenChannelData highlights a recommended channel in a Guild Welcome Screen.
type WelcomeScreenChannelData struct {
	ChannelID   snowflake.ID                  `json:"channel_id"`
	Description string                        `json:"description"`
	EmojiID     option.Nullable[snowflake.ID] `json:"emoji_id,omitzero"`
	EmojiName   option.Nullable[string]       `json:"emoji_name,omitzero"`
}

// WelcomeScreenData represents a Community Guild's Welcome Screen.
type WelcomeScreenData struct {
	Description     option.Nullable[string]    `json:"description,omitzero"`
	WelcomeChannels []WelcomeScreenChannelData `json:"welcome_channels"`
}

// GuildPreviewData represents public metadata returned by GET /guilds/{guild.id}/preview.
type GuildPreviewData struct {
	ID                       snowflake.ID            `json:"id"`
	Name                     string                  `json:"name"`
	Icon                     option.Nullable[string] `json:"icon,omitzero"`
	Splash                   option.Nullable[string] `json:"splash,omitzero"`
	DiscoverySplash          option.Nullable[string] `json:"discovery_splash,omitzero"`
	Emojis                   []EmojiData             `json:"emojis"`
	Features                 []string                `json:"features"`
	ApproximateMemberCount   int                     `json:"approximate_member_count"`
	ApproximatePresenceCount int                     `json:"approximate_presence_count"`
	Description              option.Nullable[string] `json:"description,omitzero"`
	Stickers                 []StickerData           `json:"stickers"`
}

// GuildWidgetSettingsData controls whether the server embed widget is enabled.
type GuildWidgetSettingsData struct {
	Enabled   bool                          `json:"enabled"`
	ChannelID option.Nullable[snowflake.ID] `json:"channel_id,omitzero"`
}

// GuildWidgetChannelData is a partial channel entry inside GuildWidgetData.
type GuildWidgetChannelData struct {
	ID       snowflake.ID `json:"id"`
	Name     string       `json:"name"`
	Position int          `json:"position"`
}

// GuildWidgetMemberData is an anonymized member entry inside GuildWidgetData.
type GuildWidgetMemberData struct {
	ID            string                  `json:"id"`
	Username      string                  `json:"username"`
	Discriminator string                  `json:"discriminator"`
	Avatar        option.Nullable[string] `json:"avatar,omitzero"`
	Status        string                  `json:"status"`
	AvatarURL     string                  `json:"avatar_url,omitzero"`
}

// GuildWidgetData represents the JSON payload returned by GET /guilds/{guild.id}/widget.json.
type GuildWidgetData struct {
	ID            snowflake.ID             `json:"id"`
	Name          string                   `json:"name"`
	InstantInvite option.Nullable[string]  `json:"instant_invite,omitzero"`
	Channels      []GuildWidgetChannelData `json:"channels"`
	Members       []GuildWidgetMemberData  `json:"members"`
	PresenceCount int                      `json:"presence_count"`
}

// GuildTemplateData represents a reusable Discord Guild Template.
type GuildTemplateData struct {
	Code                  string                  `json:"code"`
	Name                  string                  `json:"name"`
	Description           option.Nullable[string] `json:"description,omitzero"`
	UsageCount            int                     `json:"usage_count"`
	CreatorID             snowflake.ID            `json:"creator_id"`
	Creator               UserData                `json:"creator"`
	CreatedAt             time.Time               `json:"created_at"`
	UpdatedAt             time.Time               `json:"updated_at"`
	SourceGuildID         snowflake.ID            `json:"source_guild_id"`
	SerializedSourceGuild GuildData               `json:"serialized_source_guild"`
	IsDirty               option.Nullable[bool]   `json:"is_dirty,omitzero"`
}

// GuildBanData represents a banned user entry and optional audit reason.
type GuildBanData struct {
	Reason option.Nullable[string] `json:"reason,omitzero"`
	User   UserData                `json:"user"`
}

// BulkBanResponseData summarizes the result of POST /guilds/{guild.id}/bulk-ban.
type BulkBanResponseData struct {
	BannedUsers []snowflake.ID `json:"banned_users"`
	FailedUsers []snowflake.ID `json:"failed_users"`
}

// GuildPruneData represents the member prune count returned by GET/POST /guilds/{guild.id}/prune.
type GuildPruneData struct {
	Pruned option.Nullable[int] `json:"pruned,omitzero"`
}

// GuildVanityURLData represents the partial invite code and uses from GET /guilds/{guild.id}/vanity-url.
type GuildVanityURLData struct {
	Code option.Nullable[string] `json:"code,omitzero"`
	Uses int                     `json:"uses"`
}

// VoiceRegionData represents an available Discord voice region.
type VoiceRegionData struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	Optimal    bool   `json:"optimal"`
	Deprecated bool   `json:"deprecated"`
	Custom     bool   `json:"custom"`
}

// IntegrationAccountData holds external account identity for a guild integration.
type IntegrationAccountData struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// IntegrationApplicationData holds the bot/OAuth2 application associated with a Discord integration.
type IntegrationApplicationData struct {
	ID          snowflake.ID            `json:"id"`
	Name        string                  `json:"name"`
	Icon        option.Nullable[string] `json:"icon,omitzero"`
	Description string                  `json:"description"`
	Bot         *UserData               `json:"bot,omitzero"`
}

// IntegrationData represents a Guild Integration (Twitch, YouTube, Discord Bot, etc.).
type IntegrationData struct {
	ID                snowflake.ID                  `json:"id"`
	Name              string                        `json:"name"`
	Type              string                        `json:"type"`
	Enabled           bool                          `json:"enabled"`
	Syncing           option.Optional[bool]         `json:"syncing,omitzero"`
	RoleID            option.Optional[snowflake.ID] `json:"role_id,omitzero"`
	EnableEmoticons   option.Optional[bool]         `json:"enable_emoticons,omitzero"`
	ExpireBehavior    option.Optional[int]          `json:"expire_behavior,omitzero"`
	ExpireGracePeriod option.Optional[int]          `json:"expire_grace_period,omitzero"`
	User              *UserData                     `json:"user,omitzero"`
	Account           *IntegrationAccountData       `json:"account,omitzero"`
	SyncedAt          option.Optional[time.Time]    `json:"synced_at,omitzero"`
	SubscriberCount   option.Optional[int]          `json:"subscriber_count,omitzero"`
	Revoked           option.Optional[bool]         `json:"revoked,omitzero"`
	Application       *IntegrationApplicationData   `json:"application,omitzero"`
	Scopes            []string                      `json:"scopes,omitzero"`
}

// FollowedChannelData represents the response from POST /channels/{channel.id}/followers.
type FollowedChannelData struct {
	ChannelID snowflake.ID `json:"channel_id"`
	WebhookID snowflake.ID `json:"webhook_id"`
}

// ArchivedThreadsResponseData wraps archived thread list responses.
type ArchivedThreadsResponseData struct {
	Threads []ChannelData      `json:"threads"`
	Members []ThreadMemberData `json:"members"`
	HasMore bool               `json:"has_more"`
}

// ActiveThreadsResponseData wraps GET /guilds/{guild.id}/threads/active responses.
type ActiveThreadsResponseData struct {
	Threads []ChannelData      `json:"threads"`
	Members []ThreadMemberData `json:"members"`
}

// PollAnswerVotersResponseData wraps GET /channels/{channel.id}/polls/{message.id}/answers/{answer_id}.
type PollAnswerVotersResponseData struct {
	Users []UserData `json:"users"`
}

// RolePositionEntry updates a single role's sort position (and optional icon/emoji metadata).
type RolePositionEntry struct {
	ID       snowflake.ID         `json:"id"`
	Position option.Nullable[int] `json:"position,omitzero"`
}

// ChannelPositionEntry updates a channel's sort position and optional category parent.
type ChannelPositionEntry struct {
	ID              snowflake.ID                  `json:"id"`
	Position        option.Nullable[int]          `json:"position,omitzero"`
	LockPermissions option.Nullable[bool]         `json:"lock_permissions,omitzero"`
	ParentID        option.Nullable[snowflake.ID] `json:"parent_id,omitzero"`
}

// GuildRoleMemberCount maps RoleID -> member count from GET /guilds/{guild.id}/roles/member-counts.
type GuildRoleMemberCount map[snowflake.ID]int
