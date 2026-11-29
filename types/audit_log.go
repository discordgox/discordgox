package types

import (
	"encoding/json/jsontext"

	"github.com/discordgox/discord.go/option"
	"github.com/discordgox/discord.go/snowflake"
)

// AuditLogEvent identifies the action recorded in a Discord Audit Log entry.
type AuditLogEvent uint16

const (
	// AuditLogEventGuildUpdate is the GUILD_UPDATE audit log event.
	AuditLogEventGuildUpdate AuditLogEvent = 1
	// AuditLogEventChannelCreate is the CHANNEL_CREATE audit log event.
	AuditLogEventChannelCreate AuditLogEvent = 10
	// AuditLogEventChannelUpdate is the CHANNEL_UPDATE audit log event.
	AuditLogEventChannelUpdate AuditLogEvent = 11
	// AuditLogEventChannelDelete is the CHANNEL_DELETE audit log event.
	AuditLogEventChannelDelete AuditLogEvent = 12
	// AuditLogEventChannelOverwriteCreate is the CHANNEL_OVERWRITE_CREATE audit log event.
	AuditLogEventChannelOverwriteCreate AuditLogEvent = 13
	// AuditLogEventChannelOverwriteUpdate is the CHANNEL_OVERWRITE_UPDATE audit log event.
	AuditLogEventChannelOverwriteUpdate AuditLogEvent = 14
	// AuditLogEventChannelOverwriteDelete is the CHANNEL_OVERWRITE_DELETE audit log event.
	AuditLogEventChannelOverwriteDelete AuditLogEvent = 15
	// AuditLogEventChannelPositionUpdate is the CHANNEL_POSITION_UPDATE audit log event.
	AuditLogEventChannelPositionUpdate AuditLogEvent = 16
	// AuditLogEventMemberKick is the MEMBER_KICK audit log event.
	AuditLogEventMemberKick AuditLogEvent = 20
	// AuditLogEventMemberPrune is the MEMBER_PRUNE audit log event.
	AuditLogEventMemberPrune AuditLogEvent = 21
	// AuditLogEventMemberBanAdd is the MEMBER_BAN_ADD audit log event.
	AuditLogEventMemberBanAdd AuditLogEvent = 22
	// AuditLogEventMemberBanRemove is the MEMBER_BAN_REMOVE audit log event.
	AuditLogEventMemberBanRemove AuditLogEvent = 23
	// AuditLogEventMemberUpdate is the MEMBER_UPDATE audit log event.
	AuditLogEventMemberUpdate AuditLogEvent = 24
	// AuditLogEventMemberRoleUpdate is the MEMBER_ROLE_UPDATE audit log event.
	AuditLogEventMemberRoleUpdate AuditLogEvent = 25
	// AuditLogEventMemberMove is the MEMBER_MOVE audit log event.
	AuditLogEventMemberMove AuditLogEvent = 26
	// AuditLogEventMemberDisconnect is the MEMBER_DISCONNECT audit log event.
	AuditLogEventMemberDisconnect AuditLogEvent = 27
	// AuditLogEventBotAdd is the BOT_ADD audit log event.
	AuditLogEventBotAdd AuditLogEvent = 28
	// AuditLogEventRoleCreate is the ROLE_CREATE audit log event.
	AuditLogEventRoleCreate AuditLogEvent = 30
	// AuditLogEventRoleUpdate is the ROLE_UPDATE audit log event.
	AuditLogEventRoleUpdate AuditLogEvent = 31
	// AuditLogEventRoleDelete is the ROLE_DELETE audit log event.
	AuditLogEventRoleDelete AuditLogEvent = 32
	// AuditLogEventRolePositionUpdate is the ROLE_POSITION_UPDATE audit log event.
	AuditLogEventRolePositionUpdate AuditLogEvent = 33
	// AuditLogEventInviteCreate is the INVITE_CREATE audit log event.
	AuditLogEventInviteCreate AuditLogEvent = 40
	// AuditLogEventInviteUpdate is the INVITE_UPDATE audit log event.
	AuditLogEventInviteUpdate AuditLogEvent = 41
	// AuditLogEventInviteDelete is the INVITE_DELETE audit log event.
	AuditLogEventInviteDelete AuditLogEvent = 42
	// AuditLogEventWebhookCreate is the WEBHOOK_CREATE audit log event.
	AuditLogEventWebhookCreate AuditLogEvent = 50
	// AuditLogEventWebhookUpdate is the WEBHOOK_UPDATE audit log event.
	AuditLogEventWebhookUpdate AuditLogEvent = 51
	// AuditLogEventWebhookDelete is the WEBHOOK_DELETE audit log event.
	AuditLogEventWebhookDelete AuditLogEvent = 52
	// AuditLogEventEmojiCreate is the EMOJI_CREATE audit log event.
	AuditLogEventEmojiCreate AuditLogEvent = 60
	// AuditLogEventEmojiUpdate is the EMOJI_UPDATE audit log event.
	AuditLogEventEmojiUpdate AuditLogEvent = 61
	// AuditLogEventEmojiDelete is the EMOJI_DELETE audit log event.
	AuditLogEventEmojiDelete AuditLogEvent = 62
	// AuditLogEventMessageDelete is the MESSAGE_DELETE audit log event.
	AuditLogEventMessageDelete AuditLogEvent = 72
	// AuditLogEventMessageBulkDelete is the MESSAGE_BULK_DELETE audit log event.
	AuditLogEventMessageBulkDelete AuditLogEvent = 73
	// AuditLogEventMessagePin is the MESSAGE_PIN audit log event.
	AuditLogEventMessagePin AuditLogEvent = 74
	// AuditLogEventMessageUnpin is the MESSAGE_UNPIN audit log event.
	AuditLogEventMessageUnpin AuditLogEvent = 75
	// AuditLogEventIntegrationCreate is the INTEGRATION_CREATE audit log event.
	AuditLogEventIntegrationCreate AuditLogEvent = 80
	// AuditLogEventIntegrationUpdate is the INTEGRATION_UPDATE audit log event.
	AuditLogEventIntegrationUpdate AuditLogEvent = 81
	// AuditLogEventIntegrationDelete is the INTEGRATION_DELETE audit log event.
	AuditLogEventIntegrationDelete AuditLogEvent = 82
	// AuditLogEventStageInstanceCreate is the STAGE_INSTANCE_CREATE audit log event.
	AuditLogEventStageInstanceCreate AuditLogEvent = 83
	// AuditLogEventStageInstanceUpdate is the STAGE_INSTANCE_UPDATE audit log event.
	AuditLogEventStageInstanceUpdate AuditLogEvent = 84
	// AuditLogEventStageInstanceDelete is the STAGE_INSTANCE_DELETE audit log event.
	AuditLogEventStageInstanceDelete AuditLogEvent = 85
	// AuditLogEventStickerCreate is the STICKER_CREATE audit log event.
	AuditLogEventStickerCreate AuditLogEvent = 90
	// AuditLogEventStickerUpdate is the STICKER_UPDATE audit log event.
	AuditLogEventStickerUpdate AuditLogEvent = 91
	// AuditLogEventStickerDelete is the STICKER_DELETE audit log event.
	AuditLogEventStickerDelete AuditLogEvent = 92
	// AuditLogEventGuildScheduledEventCreate is the GUILD_SCHEDULED_EVENT_CREATE audit log event.
	AuditLogEventGuildScheduledEventCreate AuditLogEvent = 100
	// AuditLogEventGuildScheduledEventUpdate is the GUILD_SCHEDULED_EVENT_UPDATE audit log event.
	AuditLogEventGuildScheduledEventUpdate AuditLogEvent = 101
	// AuditLogEventGuildScheduledEventDelete is the GUILD_SCHEDULED_EVENT_DELETE audit log event.
	AuditLogEventGuildScheduledEventDelete AuditLogEvent = 102
	// AuditLogEventThreadCreate is the THREAD_CREATE audit log event.
	AuditLogEventThreadCreate AuditLogEvent = 110
	// AuditLogEventThreadUpdate is the THREAD_UPDATE audit log event.
	AuditLogEventThreadUpdate AuditLogEvent = 111
	// AuditLogEventThreadDelete is the THREAD_DELETE audit log event.
	AuditLogEventThreadDelete AuditLogEvent = 112
	// AuditLogEventApplicationCommandPermissionUpdate is the APPLICATION_COMMAND_PERMISSION_UPDATE audit log event.
	AuditLogEventApplicationCommandPermissionUpdate AuditLogEvent = 121
	// AuditLogEventSoundboardSoundCreate is the SOUNDBOARD_SOUND_CREATE audit log event.
	AuditLogEventSoundboardSoundCreate AuditLogEvent = 130
	// AuditLogEventSoundboardSoundUpdate is the SOUNDBOARD_SOUND_UPDATE audit log event.
	AuditLogEventSoundboardSoundUpdate AuditLogEvent = 131
	// AuditLogEventSoundboardSoundDelete is the SOUNDBOARD_SOUND_DELETE audit log event.
	AuditLogEventSoundboardSoundDelete AuditLogEvent = 132
	// AuditLogEventAutoModerationRuleCreate is the AUTO_MODERATION_RULE_CREATE audit log event.
	AuditLogEventAutoModerationRuleCreate AuditLogEvent = 140
	// AuditLogEventAutoModerationRuleUpdate is the AUTO_MODERATION_RULE_UPDATE audit log event.
	AuditLogEventAutoModerationRuleUpdate AuditLogEvent = 141
	// AuditLogEventAutoModerationRuleDelete is the AUTO_MODERATION_RULE_DELETE audit log event.
	AuditLogEventAutoModerationRuleDelete AuditLogEvent = 142
	// AuditLogEventAutoModerationBlockMessage is the AUTO_MODERATION_BLOCK_MESSAGE audit log event.
	AuditLogEventAutoModerationBlockMessage AuditLogEvent = 143
	// AuditLogEventAutoModerationFlagToChannel is the AUTO_MODERATION_FLAG_TO_CHANNEL audit log event.
	AuditLogEventAutoModerationFlagToChannel AuditLogEvent = 144
	// AuditLogEventAutoModerationUserCommunicationDisable is the AUTO_MODERATION_USER_COMMUNICATION_DISABLED audit log event.
	AuditLogEventAutoModerationUserCommunicationDisable AuditLogEvent = 145
	// AuditLogEventOnboardingPromptCreate is the ONBOARDING_PROMPT_CREATE audit log event.
	AuditLogEventOnboardingPromptCreate AuditLogEvent = 163
	// AuditLogEventOnboardingPromptUpdate is the ONBOARDING_PROMPT_UPDATE audit log event.
	AuditLogEventOnboardingPromptUpdate AuditLogEvent = 164
	// AuditLogEventOnboardingPromptDelete is the ONBOARDING_PROMPT_DELETE audit log event.
	AuditLogEventOnboardingPromptDelete AuditLogEvent = 165
	// AuditLogEventOnboardingCreate is the ONBOARDING_CREATE audit log event.
	AuditLogEventOnboardingCreate AuditLogEvent = 166
	// AuditLogEventOnboardingUpdate is the ONBOARDING_UPDATE audit log event.
	AuditLogEventOnboardingUpdate AuditLogEvent = 167
	// AuditLogEventHomeSettingsCreate is the HOME_SETTINGS_CREATE audit log event.
	AuditLogEventHomeSettingsCreate AuditLogEvent = 190
	// AuditLogEventHomeSettingsUpdate is the HOME_SETTINGS_UPDATE audit log event.
	AuditLogEventHomeSettingsUpdate AuditLogEvent = 191
)

// AuditLogChange describes a single changed property in an AuditLogEntryData.
type AuditLogChange struct {
	Key      string         `json:"key"`
	NewValue jsontext.Value `json:"new_value,omitzero"`
	OldValue jsontext.Value `json:"old_value,omitzero"`
}

// OptionalAuditEntryInfo holds action-specific metadata attached to an audit log entry.
type OptionalAuditEntryInfo struct {
	ApplicationID                 option.Optional[snowflake.ID] `json:"application_id,omitzero"`
	AutoModerationRuleName        option.Optional[string]       `json:"auto_moderation_rule_name,omitzero"`
	AutoModerationRuleTriggerType option.Optional[string]       `json:"auto_moderation_rule_trigger_type,omitzero"`
	ChannelID                     option.Optional[snowflake.ID] `json:"channel_id,omitzero"`
	Count                         option.Optional[string]       `json:"count,omitzero"`
	DeleteMemberDays              option.Optional[string]       `json:"delete_member_days,omitzero"`
	ID                            option.Optional[snowflake.ID] `json:"id,omitzero"`
	MembersRemoved                option.Optional[string]       `json:"members_removed,omitzero"`
	MessageID                     option.Optional[snowflake.ID] `json:"message_id,omitzero"`
	RoleName                      option.Optional[string]       `json:"role_name,omitzero"`
	Type                          option.Optional[string]       `json:"type,omitzero"`
	IntegrationType               option.Optional[string]       `json:"integration_type,omitzero"`
}

// AuditLogEntryData represents a single entry in a Guild's audit log.
type AuditLogEntryData struct {
	TargetID   option.Nullable[string]       `json:"target_id,omitzero"`
	Changes    []AuditLogChange              `json:"changes,omitzero"`
	UserID     option.Nullable[snowflake.ID] `json:"user_id,omitzero"`
	ID         snowflake.ID                  `json:"id"`
	ActionType AuditLogEvent                 `json:"action_type"`
	Options    *OptionalAuditEntryInfo       `json:"options,omitzero"`
	Reason     option.Optional[string]       `json:"reason,omitzero"`
	GuildID    option.Optional[snowflake.ID] `json:"guild_id,omitzero"`
}

// AuditLogData represents the GET /guilds/{guild.id}/audit-logs response payload.
type AuditLogData struct {
	ApplicationCommands  []ApplicationCommandData  `json:"application_commands,omitzero"`
	AuditLogEntries      []AuditLogEntryData       `json:"audit_log_entries"`
	AutoModerationRules  []AutoModRuleData         `json:"auto_moderation_rules,omitzero"`
	GuildScheduledEvents []GuildScheduledEventData `json:"guild_scheduled_events,omitzero"`
	Integrations         []IntegrationData         `json:"integrations,omitzero"`
	Threads              []ChannelData             `json:"threads,omitzero"`
	Users                []UserData                `json:"users,omitzero"`
	Webhooks             []WebhookData             `json:"webhooks,omitzero"`
}
