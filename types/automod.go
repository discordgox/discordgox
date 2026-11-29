package types

import (
	"github.com/discordgox/discordgox/option"
	"github.com/discordgox/discordgox/snowflake"
)

// AutoModTriggerType specifies what content/event triggers an AutoMod rule.
type AutoModTriggerType uint8

const (
	// AutoModTriggerKeyword triggers on words matching a custom keyword or regex list.
	AutoModTriggerKeyword AutoModTriggerType = 1
	// AutoModTriggerSpam triggers on generic spam content.
	AutoModTriggerSpam AutoModTriggerType = 3
	// AutoModTriggerKeywordPreset triggers on words from a Discord-maintained preset list.
	AutoModTriggerKeywordPreset AutoModTriggerType = 4
	// AutoModTriggerMentionSpam triggers when a message mentions more than the configured number of users or roles.
	AutoModTriggerMentionSpam AutoModTriggerType = 5
	// AutoModTriggerMemberProfile triggers on keywords found in member profiles.
	AutoModTriggerMemberProfile AutoModTriggerType = 6
)

// AutoModKeywordPresetType selects Discord-maintained word lists.
type AutoModKeywordPresetType uint8

const (
	// AutoModPresetProfanity selects the preset list of profane words.
	AutoModPresetProfanity AutoModKeywordPresetType = 1
	// AutoModPresetSexualContent selects the preset list of sexually explicit words.
	AutoModPresetSexualContent AutoModKeywordPresetType = 2
	// AutoModPresetSlurs selects the preset list of slurs.
	AutoModPresetSlurs AutoModKeywordPresetType = 3
)

// AutoModEventType selects the event context evaluated by AutoMod.
type AutoModEventType uint8

const (
	// AutoModEventMessageSend evaluates a message when a member sends it.
	AutoModEventMessageSend AutoModEventType = 1
	// AutoModEventMemberUpdate evaluates a member profile when it is created or updated.
	AutoModEventMemberUpdate AutoModEventType = 2
)

// AutoModActionType selects the action executed when an AutoMod rule triggers.
type AutoModActionType uint8

const (
	// AutoModActionBlockMessage blocks the message and shows the member an optional custom explanation.
	AutoModActionBlockMessage AutoModActionType = 1
	// AutoModActionSendAlertMessage posts an alert message to a configured channel.
	AutoModActionSendAlertMessage AutoModActionType = 2
	// AutoModActionTimeout times out the member for a configured duration.
	AutoModActionTimeout AutoModActionType = 3
	// AutoModActionBlockMemberInteraction blocks the member from interacting with the guild until a moderator reviews the profile.
	AutoModActionBlockMemberInteraction AutoModActionType = 4
)

// AutoModTriggerMetadata holds per-trigger configuration parameters.
type AutoModTriggerMetadata struct {
	KeywordFilter                []string                   `json:"keyword_filter,omitzero"`
	RegexPatterns                []string                   `json:"regex_patterns,omitzero"`
	Presets                      []AutoModKeywordPresetType `json:"presets,omitzero"`
	AllowList                    []string                   `json:"allow_list,omitzero"`
	MentionTotalLimit            option.Optional[int]       `json:"mention_total_limit,omitzero"`
	MentionRaidProtectionEnabled option.Optional[bool]      `json:"mention_raid_protection_enabled,omitzero"`
}

// AutoModActionMetadata supplies additional data needed by an AutoModActionData.
type AutoModActionMetadata struct {
	ChannelID       option.Optional[snowflake.ID] `json:"channel_id,omitzero"`
	DurationSeconds option.Optional[int]          `json:"duration_seconds,omitzero"`
	CustomMessage   option.Optional[string]       `json:"custom_message,omitzero"`
}

// AutoModActionData defines a single enforcement action executed by an AutoMod rule.
type AutoModActionData struct {
	Type     AutoModActionType      `json:"type"`
	Metadata *AutoModActionMetadata `json:"metadata,omitzero"`
}

// AutoModRuleData represents a Discord Guild Auto Moderation Rule (API v10).
type AutoModRuleData struct {
	ID              snowflake.ID           `json:"id"`
	GuildID         snowflake.ID           `json:"guild_id"`
	Name            string                 `json:"name"`
	CreatorID       snowflake.ID           `json:"creator_id"`
	EventType       AutoModEventType       `json:"event_type"`
	TriggerType     AutoModTriggerType     `json:"trigger_type"`
	TriggerMetadata AutoModTriggerMetadata `json:"trigger_metadata"`
	Actions         []AutoModActionData    `json:"actions"`
	Enabled         bool                   `json:"enabled"`
	ExemptRoles     []snowflake.ID         `json:"exempt_roles,omitzero"`
	ExemptChannels  []snowflake.ID         `json:"exempt_channels,omitzero"`
}

// AutoModActionExecutionData represents an AUTO_MODERATION_ACTION_EXECUTION Gateway event.
type AutoModActionExecutionData struct {
	GuildID              snowflake.ID                  `json:"guild_id"`
	Action               AutoModActionData             `json:"action"`
	RuleID               snowflake.ID                  `json:"rule_id"`
	RuleTriggerType      AutoModTriggerType            `json:"rule_trigger_type"`
	UserID               snowflake.ID                  `json:"user_id"`
	ChannelID            option.Optional[snowflake.ID] `json:"channel_id,omitzero"`
	MessageID            option.Optional[snowflake.ID] `json:"message_id,omitzero"`
	AlertSystemMessageID option.Optional[snowflake.ID] `json:"alert_system_message_id,omitzero"`
	Content              string                        `json:"content"`
	MatchedKeyword       option.Nullable[string]       `json:"matched_keyword,omitzero"`
	MatchedContent       option.Nullable[string]       `json:"matched_content,omitzero"`
}
