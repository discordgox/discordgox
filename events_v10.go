package discord

import (
	"context"
	"encoding/json/jsontext"
	jsonv2 "encoding/json/v2"
	"time"

	"github.com/discordgox/discord.go/cache"
	"github.com/discordgox/discord.go/types"
)

// v10BeforeSnapshots holds cached pre-mutation state for Gateway dispatch events.
type v10BeforeSnapshots struct {
	user           *User
	role           *types.RoleData
	presence       *types.PresenceUpdateData
	stageInstance  *types.StageInstanceData
	scheduledEvent *types.GuildScheduledEventData
}

// ResumedEvent is emitted on the Gateway RESUMED dispatch after reconnecting an existing session.
type ResumedEvent struct {
	Client  *Client
	ShardID int
	Trace   []string
}

// UserUpdateEvent is emitted on the Gateway USER_UPDATE dispatch with cached Before and updated After user data.
type UserUpdateEvent struct {
	Client  *Client
	ShardID int
	Before  *User
	After   *User
}

// RoleCreateEvent is emitted on the Gateway GUILD_ROLE_CREATE dispatch.
type RoleCreateEvent struct {
	Client  *Client
	ShardID int
	GuildID Snowflake
	Role    types.RoleData
}

// RoleUpdateEvent is emitted on the Gateway GUILD_ROLE_UPDATE dispatch with cached Before and updated After role data.
type RoleUpdateEvent struct {
	Client  *Client
	ShardID int
	GuildID Snowflake
	Before  *types.RoleData
	After   types.RoleData
}

// RoleDeleteEvent is emitted on the Gateway GUILD_ROLE_DELETE dispatch with the deleted role's cached Before snapshot when present.
type RoleDeleteEvent struct {
	Client  *Client
	ShardID int
	GuildID Snowflake
	RoleID  Snowflake
	Before  *types.RoleData
}

// GuildBanAddEvent is emitted on the Gateway GUILD_BAN_ADD dispatch.
type GuildBanAddEvent struct {
	Client  *Client
	ShardID int
	GuildID Snowflake
	User    *User
}

// GuildBanRemoveEvent is emitted on the Gateway GUILD_BAN_REMOVE dispatch.
type GuildBanRemoveEvent struct {
	Client  *Client
	ShardID int
	GuildID Snowflake
	User    *User
}

// GuildEmojisUpdateEvent is emitted on the Gateway GUILD_EMOJIS_UPDATE dispatch.
type GuildEmojisUpdateEvent struct {
	Client  *Client
	ShardID int
	GuildID Snowflake
	Emojis  []types.EmojiData
}

// GuildStickersUpdateEvent is emitted on the Gateway GUILD_STICKERS_UPDATE dispatch.
type GuildStickersUpdateEvent struct {
	Client   *Client
	ShardID  int
	GuildID  Snowflake
	Stickers []types.StickerData
}

// GuildIntegrationsUpdateEvent is emitted on the Gateway GUILD_INTEGRATIONS_UPDATE dispatch.
type GuildIntegrationsUpdateEvent struct {
	Client  *Client
	ShardID int
	GuildID Snowflake
}

// IntegrationCreateEvent is emitted on the Gateway INTEGRATION_CREATE dispatch.
type IntegrationCreateEvent struct {
	Client  *Client
	ShardID int
	GuildID Snowflake
	types.IntegrationData
}

// IntegrationUpdateEvent is emitted on the Gateway INTEGRATION_UPDATE dispatch.
type IntegrationUpdateEvent struct {
	Client  *Client
	ShardID int
	GuildID Snowflake
	types.IntegrationData
}

// IntegrationDeleteEvent is emitted on the Gateway INTEGRATION_DELETE dispatch.
type IntegrationDeleteEvent struct {
	Client  *Client
	ShardID int
	types.IntegrationDeleteData
}

// AuditLogEntryCreateEvent is emitted on the Gateway GUILD_AUDIT_LOG_ENTRY_CREATE dispatch.
type AuditLogEntryCreateEvent struct {
	Client  *Client
	ShardID int
	types.AuditLogEntryData
}

// GuildMembersChunkEvent is emitted on the Gateway GUILD_MEMBERS_CHUNK dispatch.
type GuildMembersChunkEvent struct {
	Client  *Client
	ShardID int
	types.GuildMembersChunkData
}

// ChannelPinsUpdateEvent is emitted on the Gateway CHANNEL_PINS_UPDATE dispatch.
type ChannelPinsUpdateEvent struct {
	Client  *Client
	ShardID int
	types.ChannelPinsUpdateData
}

// ThreadListSyncEvent is emitted on the Gateway THREAD_LIST_SYNC dispatch.
type ThreadListSyncEvent struct {
	Client  *Client
	ShardID int
	types.ThreadListSyncData
}

// ThreadMemberUpdateEvent is emitted on the Gateway THREAD_MEMBER_UPDATE dispatch.
type ThreadMemberUpdateEvent struct {
	Client  *Client
	ShardID int
	types.ThreadMemberUpdateData
}

// ThreadMembersUpdateEvent is emitted on the Gateway THREAD_MEMBERS_UPDATE dispatch.
type ThreadMembersUpdateEvent struct {
	Client  *Client
	ShardID int
	types.ThreadMembersUpdateData
}

// InviteCreateEvent is emitted on the Gateway INVITE_CREATE dispatch.
type InviteCreateEvent struct {
	Client  *Client
	ShardID int
	types.InviteCreateData
}

// InviteDeleteEvent is emitted on the Gateway INVITE_DELETE dispatch.
type InviteDeleteEvent struct {
	Client  *Client
	ShardID int
	types.InviteDeleteData
}

// WebhooksUpdateEvent is emitted on the Gateway WEBHOOKS_UPDATE dispatch.
type WebhooksUpdateEvent struct {
	Client  *Client
	ShardID int
	types.WebhooksUpdateData
}

// TypingStartEvent is emitted on the Gateway TYPING_START dispatch.
type TypingStartEvent struct {
	Client    *Client
	ShardID   int
	ChannelID Snowflake
	GuildID   Snowflake
	UserID    Snowflake
	StartedAt time.Time
	Member    *Member
}

// ReactionRemoveAllEvent is emitted on the Gateway MESSAGE_REACTION_REMOVE_ALL dispatch.
type ReactionRemoveAllEvent struct {
	Client  *Client
	ShardID int
	types.MessageReactionRemoveAllData
}

// ReactionRemoveEmojiEvent is emitted on the Gateway MESSAGE_REACTION_REMOVE_EMOJI dispatch.
type ReactionRemoveEmojiEvent struct {
	Client  *Client
	ShardID int
	types.MessageReactionRemoveEmojiData
}

// PollVoteAddEvent is emitted on the Gateway MESSAGE_POLL_VOTE_ADD dispatch.
type PollVoteAddEvent struct {
	Client  *Client
	ShardID int
	types.MessagePollVoteData
}

// PollVoteRemoveEvent is emitted on the Gateway MESSAGE_POLL_VOTE_REMOVE dispatch.
type PollVoteRemoveEvent struct {
	Client  *Client
	ShardID int
	types.MessagePollVoteData
}

// AutoModRuleCreateEvent is emitted on the Gateway AUTO_MODERATION_RULE_CREATE dispatch.
type AutoModRuleCreateEvent struct {
	Client  *Client
	ShardID int
	types.AutoModRuleData
}

// AutoModRuleUpdateEvent is emitted on the Gateway AUTO_MODERATION_RULE_UPDATE dispatch.
type AutoModRuleUpdateEvent struct {
	Client  *Client
	ShardID int
	types.AutoModRuleData
}

// AutoModRuleDeleteEvent is emitted on the Gateway AUTO_MODERATION_RULE_DELETE dispatch.
type AutoModRuleDeleteEvent struct {
	Client  *Client
	ShardID int
	types.AutoModRuleData
}

// AutoModActionExecutionEvent is emitted on the Gateway AUTO_MODERATION_ACTION_EXECUTION dispatch.
type AutoModActionExecutionEvent struct {
	Client  *Client
	ShardID int
	types.AutoModActionExecutionData
}

// ScheduledEventCreateEvent is emitted on the Gateway GUILD_SCHEDULED_EVENT_CREATE dispatch.
type ScheduledEventCreateEvent struct {
	Client  *Client
	ShardID int
	types.GuildScheduledEventData
}

// ScheduledEventUpdateEvent is emitted on the Gateway GUILD_SCHEDULED_EVENT_UPDATE dispatch with cached Before and updated After event data.
type ScheduledEventUpdateEvent struct {
	Client  *Client
	ShardID int
	Before  *types.GuildScheduledEventData
	After   types.GuildScheduledEventData
}

// ScheduledEventDeleteEvent is emitted on the Gateway GUILD_SCHEDULED_EVENT_DELETE dispatch.
type ScheduledEventDeleteEvent struct {
	Client  *Client
	ShardID int
	types.GuildScheduledEventData
}

// ScheduledEventUserAddEvent is emitted on the Gateway GUILD_SCHEDULED_EVENT_USER_ADD dispatch.
type ScheduledEventUserAddEvent struct {
	Client  *Client
	ShardID int
	types.GuildScheduledEventUserEventData
}

// ScheduledEventUserRemoveEvent is emitted on the Gateway GUILD_SCHEDULED_EVENT_USER_REMOVE dispatch.
type ScheduledEventUserRemoveEvent struct {
	Client  *Client
	ShardID int
	types.GuildScheduledEventUserEventData
}

// StageInstanceCreateEvent is emitted on the Gateway STAGE_INSTANCE_CREATE dispatch.
type StageInstanceCreateEvent struct {
	Client  *Client
	ShardID int
	types.StageInstanceData
}

// StageInstanceUpdateEvent is emitted on the Gateway STAGE_INSTANCE_UPDATE dispatch with cached Before and updated After stage data.
type StageInstanceUpdateEvent struct {
	Client  *Client
	ShardID int
	Before  *types.StageInstanceData
	After   types.StageInstanceData
}

// StageInstanceDeleteEvent is emitted on the Gateway STAGE_INSTANCE_DELETE dispatch.
type StageInstanceDeleteEvent struct {
	Client  *Client
	ShardID int
	types.StageInstanceData
}

// PresenceUpdateEvent is emitted on the Gateway PRESENCE_UPDATE dispatch with cached Before and updated After presence data.
type PresenceUpdateEvent struct {
	Client  *Client
	ShardID int
	Before  *types.PresenceUpdateData
	After   types.PresenceUpdateData
}

// VoiceChannelEffectSendEvent is emitted on the Gateway VOICE_CHANNEL_EFFECT_SEND dispatch.
type VoiceChannelEffectSendEvent struct {
	Client  *Client
	ShardID int
	types.VoiceChannelEffectSendData
}

// SoundboardSoundCreateEvent is emitted on the Gateway GUILD_SOUNDBOARD_SOUND_CREATE dispatch.
type SoundboardSoundCreateEvent struct {
	Client  *Client
	ShardID int
	types.SoundboardSoundData
}

// SoundboardSoundUpdateEvent is emitted on the Gateway GUILD_SOUNDBOARD_SOUND_UPDATE dispatch.
type SoundboardSoundUpdateEvent struct {
	Client  *Client
	ShardID int
	types.SoundboardSoundData
}

// SoundboardSoundDeleteEvent is emitted on the Gateway GUILD_SOUNDBOARD_SOUND_DELETE dispatch.
type SoundboardSoundDeleteEvent struct {
	Client  *Client
	ShardID int
	types.GuildSoundboardSoundDeleteData
}

// SoundboardSoundsUpdateEvent is emitted on the Gateway GUILD_SOUNDBOARD_SOUNDS_UPDATE dispatch.
type SoundboardSoundsUpdateEvent struct {
	Client  *Client
	ShardID int
	types.GuildSoundboardSoundsUpdateData
}

// SoundboardSoundsEvent is emitted on the Gateway SOUNDBOARD_SOUNDS dispatch.
type SoundboardSoundsEvent struct {
	Client  *Client
	ShardID int
	types.SoundboardSoundsDispatchData
}

// CommandPermissionsUpdateEvent is emitted on the Gateway APPLICATION_COMMAND_PERMISSIONS_UPDATE dispatch.
type CommandPermissionsUpdateEvent struct {
	Client  *Client
	ShardID int
	types.GuildApplicationCommandPermissionsData
}

// EntitlementCreateEvent is emitted on the Gateway ENTITLEMENT_CREATE dispatch.
type EntitlementCreateEvent struct {
	Client  *Client
	ShardID int
	types.EntitlementData
}

// EntitlementUpdateEvent is emitted on the Gateway ENTITLEMENT_UPDATE dispatch.
type EntitlementUpdateEvent struct {
	Client  *Client
	ShardID int
	types.EntitlementData
}

// EntitlementDeleteEvent is emitted on the Gateway ENTITLEMENT_DELETE dispatch.
type EntitlementDeleteEvent struct {
	Client  *Client
	ShardID int
	types.EntitlementData
}

// SubscriptionCreateEvent is emitted on the Gateway SUBSCRIPTION_CREATE dispatch.
type SubscriptionCreateEvent struct {
	Client  *Client
	ShardID int
	types.SubscriptionData
}

// SubscriptionUpdateEvent is emitted on the Gateway SUBSCRIPTION_UPDATE dispatch.
type SubscriptionUpdateEvent struct {
	Client  *Client
	ShardID int
	types.SubscriptionData
}

// SubscriptionDeleteEvent is emitted on the Gateway SUBSCRIPTION_DELETE dispatch.
type SubscriptionDeleteEvent struct {
	Client  *Client
	ShardID int
	types.SubscriptionData
}

// OnResumed subscribes fn to ResumedEvent dispatches and returns an unsubscribe function.
func (c *Client) OnResumed(fn func(*ResumedEvent)) func() { return On(c, fn) }

// OnUserUpdate subscribes fn to UserUpdateEvent dispatches and returns an unsubscribe function.
func (c *Client) OnUserUpdate(fn func(*UserUpdateEvent)) func() { return On(c, fn) }

// OnRoleCreate subscribes fn to RoleCreateEvent dispatches and returns an unsubscribe function.
func (c *Client) OnRoleCreate(fn func(*RoleCreateEvent)) func() { return On(c, fn) }

// OnRoleUpdate subscribes fn to RoleUpdateEvent dispatches and returns an unsubscribe function.
func (c *Client) OnRoleUpdate(fn func(*RoleUpdateEvent)) func() { return On(c, fn) }

// OnRoleDelete subscribes fn to RoleDeleteEvent dispatches and returns an unsubscribe function.
func (c *Client) OnRoleDelete(fn func(*RoleDeleteEvent)) func() { return On(c, fn) }

// OnGuildBanAdd subscribes fn to GuildBanAddEvent dispatches and returns an unsubscribe function.
func (c *Client) OnGuildBanAdd(fn func(*GuildBanAddEvent)) func() { return On(c, fn) }

// OnGuildBanRemove subscribes fn to GuildBanRemoveEvent dispatches and returns an unsubscribe function.
func (c *Client) OnGuildBanRemove(fn func(*GuildBanRemoveEvent)) func() {
	return On(c, fn)
}

// OnGuildEmojisUpdate subscribes fn to GuildEmojisUpdateEvent dispatches and returns an unsubscribe function.
func (c *Client) OnGuildEmojisUpdate(fn func(*GuildEmojisUpdateEvent)) func() {
	return On(c, fn)
}

// OnGuildStickersUpdate subscribes fn to GuildStickersUpdateEvent dispatches and returns an unsubscribe function.
func (c *Client) OnGuildStickersUpdate(fn func(*GuildStickersUpdateEvent)) func() {
	return On(c, fn)
}

// OnGuildIntegrationsUpdate subscribes fn to GuildIntegrationsUpdateEvent dispatches and returns an unsubscribe function.
func (c *Client) OnGuildIntegrationsUpdate(fn func(*GuildIntegrationsUpdateEvent)) func() {
	return On(c, fn)
}

// OnIntegrationCreate subscribes fn to IntegrationCreateEvent dispatches and returns an unsubscribe function.
func (c *Client) OnIntegrationCreate(fn func(*IntegrationCreateEvent)) func() {
	return On(c, fn)
}

// OnIntegrationUpdate subscribes fn to IntegrationUpdateEvent dispatches and returns an unsubscribe function.
func (c *Client) OnIntegrationUpdate(fn func(*IntegrationUpdateEvent)) func() {
	return On(c, fn)
}

// OnIntegrationDelete subscribes fn to IntegrationDeleteEvent dispatches and returns an unsubscribe function.
func (c *Client) OnIntegrationDelete(fn func(*IntegrationDeleteEvent)) func() {
	return On(c, fn)
}

// OnAuditLogEntryCreate subscribes fn to AuditLogEntryCreateEvent dispatches and returns an unsubscribe function.
func (c *Client) OnAuditLogEntryCreate(fn func(*AuditLogEntryCreateEvent)) func() {
	return On(c, fn)
}

// OnGuildMembersChunk subscribes fn to GuildMembersChunkEvent dispatches and returns an unsubscribe function.
func (c *Client) OnGuildMembersChunk(fn func(*GuildMembersChunkEvent)) func() {
	return On(c, fn)
}

// OnChannelPinsUpdate subscribes fn to ChannelPinsUpdateEvent dispatches and returns an unsubscribe function.
func (c *Client) OnChannelPinsUpdate(fn func(*ChannelPinsUpdateEvent)) func() {
	return On(c, fn)
}

// OnThreadListSync subscribes fn to ThreadListSyncEvent dispatches and returns an unsubscribe function.
func (c *Client) OnThreadListSync(fn func(*ThreadListSyncEvent)) func() {
	return On(c, fn)
}

// OnThreadMemberUpdate subscribes fn to ThreadMemberUpdateEvent dispatches and returns an unsubscribe function.
func (c *Client) OnThreadMemberUpdate(fn func(*ThreadMemberUpdateEvent)) func() {
	return On(c, fn)
}

// OnThreadMembersUpdate subscribes fn to ThreadMembersUpdateEvent dispatches and returns an unsubscribe function.
func (c *Client) OnThreadMembersUpdate(fn func(*ThreadMembersUpdateEvent)) func() {
	return On(c, fn)
}

// OnInviteCreate subscribes fn to InviteCreateEvent dispatches and returns an unsubscribe function.
func (c *Client) OnInviteCreate(fn func(*InviteCreateEvent)) func() { return On(c, fn) }

// OnInviteDelete subscribes fn to InviteDeleteEvent dispatches and returns an unsubscribe function.
func (c *Client) OnInviteDelete(fn func(*InviteDeleteEvent)) func() { return On(c, fn) }

// OnWebhooksUpdate subscribes fn to WebhooksUpdateEvent dispatches and returns an unsubscribe function.
func (c *Client) OnWebhooksUpdate(fn func(*WebhooksUpdateEvent)) func() { return On(c, fn) }

// OnTypingStart subscribes fn to TypingStartEvent dispatches and returns an unsubscribe function.
func (c *Client) OnTypingStart(fn func(*TypingStartEvent)) func() { return On(c, fn) }

// OnReactionRemoveAll subscribes fn to ReactionRemoveAllEvent dispatches and returns an unsubscribe function.
func (c *Client) OnReactionRemoveAll(fn func(*ReactionRemoveAllEvent)) func() {
	return On(c, fn)
}

// OnReactionRemoveEmoji subscribes fn to ReactionRemoveEmojiEvent dispatches and returns an unsubscribe function.
func (c *Client) OnReactionRemoveEmoji(fn func(*ReactionRemoveEmojiEvent)) func() {
	return On(c, fn)
}

// OnPollVoteAdd subscribes fn to PollVoteAddEvent dispatches and returns an unsubscribe function.
func (c *Client) OnPollVoteAdd(fn func(*PollVoteAddEvent)) func() { return On(c, fn) }

// OnPollVoteRemove subscribes fn to PollVoteRemoveEvent dispatches and returns an unsubscribe function.
func (c *Client) OnPollVoteRemove(fn func(*PollVoteRemoveEvent)) func() { return On(c, fn) }

// OnAutoModRuleCreate subscribes fn to AutoModRuleCreateEvent dispatches and returns an unsubscribe function.
func (c *Client) OnAutoModRuleCreate(fn func(*AutoModRuleCreateEvent)) func() {
	return On(c, fn)
}

// OnAutoModRuleUpdate subscribes fn to AutoModRuleUpdateEvent dispatches and returns an unsubscribe function.
func (c *Client) OnAutoModRuleUpdate(fn func(*AutoModRuleUpdateEvent)) func() {
	return On(c, fn)
}

// OnAutoModRuleDelete subscribes fn to AutoModRuleDeleteEvent dispatches and returns an unsubscribe function.
func (c *Client) OnAutoModRuleDelete(fn func(*AutoModRuleDeleteEvent)) func() {
	return On(c, fn)
}

// OnAutoModActionExecution subscribes fn to AutoModActionExecutionEvent dispatches and returns an unsubscribe function.
func (c *Client) OnAutoModActionExecution(fn func(*AutoModActionExecutionEvent)) func() {
	return On(c, fn)
}

// OnScheduledEventCreate subscribes fn to ScheduledEventCreateEvent dispatches and returns an unsubscribe function.
func (c *Client) OnScheduledEventCreate(fn func(*ScheduledEventCreateEvent)) func() {
	return On(c, fn)
}

// OnScheduledEventUpdate subscribes fn to ScheduledEventUpdateEvent dispatches and returns an unsubscribe function.
func (c *Client) OnScheduledEventUpdate(fn func(*ScheduledEventUpdateEvent)) func() {
	return On(c, fn)
}

// OnScheduledEventDelete subscribes fn to ScheduledEventDeleteEvent dispatches and returns an unsubscribe function.
func (c *Client) OnScheduledEventDelete(fn func(*ScheduledEventDeleteEvent)) func() {
	return On(c, fn)
}

// OnScheduledEventUserAdd subscribes fn to ScheduledEventUserAddEvent dispatches and returns an unsubscribe function.
func (c *Client) OnScheduledEventUserAdd(fn func(*ScheduledEventUserAddEvent)) func() {
	return On(c, fn)
}

// OnScheduledEventUserRemove subscribes fn to ScheduledEventUserRemoveEvent dispatches and returns an unsubscribe function.
func (c *Client) OnScheduledEventUserRemove(fn func(*ScheduledEventUserRemoveEvent)) func() {
	return On(c, fn)
}

// OnStageInstanceCreate subscribes fn to StageInstanceCreateEvent dispatches and returns an unsubscribe function.
func (c *Client) OnStageInstanceCreate(fn func(*StageInstanceCreateEvent)) func() {
	return On(c, fn)
}

// OnStageInstanceUpdate subscribes fn to StageInstanceUpdateEvent dispatches and returns an unsubscribe function.
func (c *Client) OnStageInstanceUpdate(fn func(*StageInstanceUpdateEvent)) func() {
	return On(c, fn)
}

// OnStageInstanceDelete subscribes fn to StageInstanceDeleteEvent dispatches and returns an unsubscribe function.
func (c *Client) OnStageInstanceDelete(fn func(*StageInstanceDeleteEvent)) func() {
	return On(c, fn)
}

// OnPresenceUpdate subscribes fn to PresenceUpdateEvent dispatches and returns an unsubscribe function.
func (c *Client) OnPresenceUpdate(fn func(*PresenceUpdateEvent)) func() { return On(c, fn) }

// OnVoiceChannelEffectSend subscribes fn to VoiceChannelEffectSendEvent dispatches and returns an unsubscribe function.
func (c *Client) OnVoiceChannelEffectSend(fn func(*VoiceChannelEffectSendEvent)) func() {
	return On(c, fn)
}

// OnSoundboardSoundCreate subscribes fn to SoundboardSoundCreateEvent dispatches and returns an unsubscribe function.
func (c *Client) OnSoundboardSoundCreate(fn func(*SoundboardSoundCreateEvent)) func() {
	return On(c, fn)
}

// OnSoundboardSoundUpdate subscribes fn to SoundboardSoundUpdateEvent dispatches and returns an unsubscribe function.
func (c *Client) OnSoundboardSoundUpdate(fn func(*SoundboardSoundUpdateEvent)) func() {
	return On(c, fn)
}

// OnSoundboardSoundDelete subscribes fn to SoundboardSoundDeleteEvent dispatches and returns an unsubscribe function.
func (c *Client) OnSoundboardSoundDelete(fn func(*SoundboardSoundDeleteEvent)) func() {
	return On(c, fn)
}

// OnSoundboardSoundsUpdate subscribes fn to SoundboardSoundsUpdateEvent dispatches and returns an unsubscribe function.
func (c *Client) OnSoundboardSoundsUpdate(fn func(*SoundboardSoundsUpdateEvent)) func() {
	return On(c, fn)
}

// OnSoundboardSounds subscribes fn to SoundboardSoundsEvent dispatches and returns an unsubscribe function.
func (c *Client) OnSoundboardSounds(fn func(*SoundboardSoundsEvent)) func() {
	return On(c, fn)
}

// OnCommandPermissionsUpdate subscribes fn to CommandPermissionsUpdateEvent dispatches and returns an unsubscribe function.
func (c *Client) OnCommandPermissionsUpdate(fn func(*CommandPermissionsUpdateEvent)) func() {
	return On(c, fn)
}

// OnEntitlementCreate subscribes fn to EntitlementCreateEvent dispatches and returns an unsubscribe function.
func (c *Client) OnEntitlementCreate(fn func(*EntitlementCreateEvent)) func() {
	return On(c, fn)
}

// OnEntitlementUpdate subscribes fn to EntitlementUpdateEvent dispatches and returns an unsubscribe function.
func (c *Client) OnEntitlementUpdate(fn func(*EntitlementUpdateEvent)) func() {
	return On(c, fn)
}

// OnEntitlementDelete subscribes fn to EntitlementDeleteEvent dispatches and returns an unsubscribe function.
func (c *Client) OnEntitlementDelete(fn func(*EntitlementDeleteEvent)) func() {
	return On(c, fn)
}

// OnSubscriptionCreate subscribes fn to SubscriptionCreateEvent dispatches and returns an unsubscribe function.
func (c *Client) OnSubscriptionCreate(fn func(*SubscriptionCreateEvent)) func() {
	return On(c, fn)
}

// OnSubscriptionUpdate subscribes fn to SubscriptionUpdateEvent dispatches and returns an unsubscribe function.
func (c *Client) OnSubscriptionUpdate(fn func(*SubscriptionUpdateEvent)) func() {
	return On(c, fn)
}

// OnSubscriptionDelete subscribes fn to SubscriptionDeleteEvent dispatches and returns an unsubscribe function.
func (c *Client) OnSubscriptionDelete(fn func(*SubscriptionDeleteEvent)) func() {
	return On(c, fn)
}

func dispatchTyped[Raw any, Ev any](c *Client, shardID int, eventType string, data jsontext.Value, build func(Raw) Ev) {
	var raw Raw
	if err := jsonv2.Unmarshal(data, &raw); err != nil {
		c.Logger.Warn("failed decoding "+eventType, "shard", shardID, "err", err)
		return
	}
	emit(c, build(raw))
}

func (c *Client) captureV10Before(ctx context.Context, eventType string, data jsontext.Value) v10BeforeSnapshots {
	var snap v10BeforeSnapshots
	if c.State == nil {
		return snap
	}
	switch eventType {
	case "USER_UPDATE":
		var u struct {
			ID Snowflake `json:"id"`
		}
		if jsonv2.Unmarshal(data, &u) == nil {
			if existing, ok, _ := c.State.Users.Get(ctx, u.ID); ok {
				snap.user = c.wrapUser(existing, false)
			}
		}
	case "GUILD_ROLE_UPDATE":
		var p types.GuildRoleEventData
		if jsonv2.Unmarshal(data, &p) == nil {
			if existing, ok, _ := c.State.Roles.Get(ctx, cache.CompositeKey{ScopeID: p.GuildID, EntityID: p.Role.ID}); ok {
				cp := existing
				snap.role = &cp
			}
		}
	case "GUILD_ROLE_DELETE":
		var p types.GuildRoleDeleteData
		if jsonv2.Unmarshal(data, &p) == nil {
			if existing, ok, _ := c.State.Roles.Get(ctx, cache.CompositeKey{ScopeID: p.GuildID, EntityID: p.RoleID}); ok {
				cp := existing
				snap.role = &cp
			}
		}
	case "PRESENCE_UPDATE":
		var p struct {
			GuildID Snowflake `json:"guild_id"`
			User    struct {
				ID Snowflake `json:"id"`
			} `json:"user"`
		}
		if jsonv2.Unmarshal(data, &p) == nil {
			if existing, ok, _ := c.State.Presences.Get(ctx, cache.CompositeKey{ScopeID: p.GuildID, EntityID: p.User.ID}); ok {
				cp := existing
				snap.presence = &cp
			}
		}
	case "STAGE_INSTANCE_UPDATE":
		var st struct {
			ChannelID Snowflake `json:"channel_id"`
		}
		if jsonv2.Unmarshal(data, &st) == nil {
			if existing, ok, _ := c.State.StageInstances.Get(ctx, st.ChannelID); ok {
				cp := existing
				snap.stageInstance = &cp
			}
		}
	case "GUILD_SCHEDULED_EVENT_UPDATE":
		var ev struct {
			ID      Snowflake `json:"id"`
			GuildID Snowflake `json:"guild_id"`
		}
		if jsonv2.Unmarshal(data, &ev) == nil {
			if existing, ok, _ := c.State.ScheduledEvents.Get(ctx, cache.CompositeKey{ScopeID: ev.GuildID, EntityID: ev.ID}); ok {
				cp := existing
				snap.scheduledEvent = &cp
			}
		}
	}
	return snap
}

func (c *Client) dispatchV10GatewayEvent(shardID int, eventType string, data jsontext.Value, snap v10BeforeSnapshots) {
	switch eventType {
	case "RESUMED":
		dispatchTyped(c, shardID, eventType, data, func(d types.ResumedDispatchData) *ResumedEvent {
			return &ResumedEvent{Client: c, ShardID: shardID, Trace: d.Trace}
		})
	case "USER_UPDATE":
		dispatchTyped(c, shardID, eventType, data, func(d types.UserData) *UserUpdateEvent {
			return &UserUpdateEvent{Client: c, ShardID: shardID, Before: snap.user, After: c.wrapUser(d, false)}
		})
	case "GUILD_ROLE_CREATE":
		dispatchTyped(c, shardID, eventType, data, func(d types.GuildRoleEventData) *RoleCreateEvent {
			return &RoleCreateEvent{Client: c, ShardID: shardID, GuildID: d.GuildID, Role: d.Role}
		})
	case "GUILD_ROLE_UPDATE":
		dispatchTyped(c, shardID, eventType, data, func(d types.GuildRoleEventData) *RoleUpdateEvent {
			return &RoleUpdateEvent{Client: c, ShardID: shardID, GuildID: d.GuildID, Before: snap.role, After: d.Role}
		})
	case "GUILD_ROLE_DELETE":
		dispatchTyped(c, shardID, eventType, data, func(d types.GuildRoleDeleteData) *RoleDeleteEvent {
			return &RoleDeleteEvent{Client: c, ShardID: shardID, GuildID: d.GuildID, RoleID: d.RoleID, Before: snap.role}
		})
	case "GUILD_BAN_ADD":
		dispatchTyped(c, shardID, eventType, data, func(d types.GuildBanEventData) *GuildBanAddEvent {
			return &GuildBanAddEvent{Client: c, ShardID: shardID, GuildID: d.GuildID, User: c.wrapUser(d.User, false)}
		})
	case "GUILD_BAN_REMOVE":
		dispatchTyped(c, shardID, eventType, data, func(d types.GuildBanEventData) *GuildBanRemoveEvent {
			return &GuildBanRemoveEvent{Client: c, ShardID: shardID, GuildID: d.GuildID, User: c.wrapUser(d.User, false)}
		})
	case "GUILD_EMOJIS_UPDATE":
		dispatchTyped(c, shardID, eventType, data, func(d types.GuildEmojisUpdateData) *GuildEmojisUpdateEvent {
			return &GuildEmojisUpdateEvent{Client: c, ShardID: shardID, GuildID: d.GuildID, Emojis: d.Emojis}
		})
	case "GUILD_STICKERS_UPDATE":
		dispatchTyped(c, shardID, eventType, data, func(d types.GuildStickersUpdateData) *GuildStickersUpdateEvent {
			return &GuildStickersUpdateEvent{Client: c, ShardID: shardID, GuildID: d.GuildID, Stickers: d.Stickers}
		})
	case "GUILD_INTEGRATIONS_UPDATE":
		dispatchTyped(c, shardID, eventType, data, func(d types.GuildIntegrationsUpdateData) *GuildIntegrationsUpdateEvent {
			return &GuildIntegrationsUpdateEvent{Client: c, ShardID: shardID, GuildID: d.GuildID}
		})
	case "INTEGRATION_CREATE":
		dispatchTyped(c, shardID, eventType, data, func(d types.IntegrationEventData) *IntegrationCreateEvent {
			return &IntegrationCreateEvent{Client: c, ShardID: shardID, GuildID: d.GuildID, IntegrationData: d.IntegrationData}
		})
	case "INTEGRATION_UPDATE":
		dispatchTyped(c, shardID, eventType, data, func(d types.IntegrationEventData) *IntegrationUpdateEvent {
			return &IntegrationUpdateEvent{Client: c, ShardID: shardID, GuildID: d.GuildID, IntegrationData: d.IntegrationData}
		})
	case "INTEGRATION_DELETE":
		dispatchTyped(c, shardID, eventType, data, func(d types.IntegrationDeleteData) *IntegrationDeleteEvent {
			return &IntegrationDeleteEvent{Client: c, ShardID: shardID, IntegrationDeleteData: d}
		})
	case "GUILD_AUDIT_LOG_ENTRY_CREATE":
		dispatchTyped(c, shardID, eventType, data, func(d types.AuditLogEntryData) *AuditLogEntryCreateEvent {
			return &AuditLogEntryCreateEvent{Client: c, ShardID: shardID, AuditLogEntryData: d}
		})
	case "GUILD_MEMBERS_CHUNK":
		var chunk types.GuildMembersChunkData
		if err := jsonv2.Unmarshal(data, &chunk); err != nil {
			c.Logger.Warn("failed decoding GUILD_MEMBERS_CHUNK", "shard", shardID, "err", err)
			return
		}
		c.handleMemberChunkForWaiters(chunk)
		emit(c, &GuildMembersChunkEvent{Client: c, ShardID: shardID, GuildMembersChunkData: chunk})
	case "CHANNEL_PINS_UPDATE":
		dispatchTyped(c, shardID, eventType, data, func(d types.ChannelPinsUpdateData) *ChannelPinsUpdateEvent {
			return &ChannelPinsUpdateEvent{Client: c, ShardID: shardID, ChannelPinsUpdateData: d}
		})
	case "THREAD_LIST_SYNC":
		dispatchTyped(c, shardID, eventType, data, func(d types.ThreadListSyncData) *ThreadListSyncEvent {
			return &ThreadListSyncEvent{Client: c, ShardID: shardID, ThreadListSyncData: d}
		})
	case "THREAD_MEMBER_UPDATE":
		dispatchTyped(c, shardID, eventType, data, func(d types.ThreadMemberUpdateData) *ThreadMemberUpdateEvent {
			return &ThreadMemberUpdateEvent{Client: c, ShardID: shardID, ThreadMemberUpdateData: d}
		})
	case "THREAD_MEMBERS_UPDATE":
		dispatchTyped(c, shardID, eventType, data, func(d types.ThreadMembersUpdateData) *ThreadMembersUpdateEvent {
			return &ThreadMembersUpdateEvent{Client: c, ShardID: shardID, ThreadMembersUpdateData: d}
		})
	case "INVITE_CREATE":
		dispatchTyped(c, shardID, eventType, data, func(d types.InviteCreateData) *InviteCreateEvent {
			return &InviteCreateEvent{Client: c, ShardID: shardID, InviteCreateData: d}
		})
	case "INVITE_DELETE":
		dispatchTyped(c, shardID, eventType, data, func(d types.InviteDeleteData) *InviteDeleteEvent {
			return &InviteDeleteEvent{Client: c, ShardID: shardID, InviteDeleteData: d}
		})
	case "WEBHOOKS_UPDATE":
		dispatchTyped(c, shardID, eventType, data, func(d types.WebhooksUpdateData) *WebhooksUpdateEvent {
			return &WebhooksUpdateEvent{Client: c, ShardID: shardID, WebhooksUpdateData: d}
		})
	case "TYPING_START":
		dispatchTyped(c, shardID, eventType, data, func(d types.TypingStartData) *TypingStartEvent {
			var member *Member
			if d.Member != nil {
				mc := *d.Member
				if gid, ok := d.GuildID.Unwrap(); ok && mc.GuildID == 0 {
					mc.GuildID = gid
				}
				member = c.wrapMember(mc, false)
			}
			return &TypingStartEvent{
				Client:    c,
				ShardID:   shardID,
				ChannelID: d.ChannelID,
				GuildID:   d.GuildID.ValueOr(0),
				UserID:    d.UserID,
				StartedAt: time.Unix(d.Timestamp, 0).UTC(),
				Member:    member,
			}
		})
	case "MESSAGE_REACTION_REMOVE_ALL":
		dispatchTyped(c, shardID, eventType, data, func(d types.MessageReactionRemoveAllData) *ReactionRemoveAllEvent {
			return &ReactionRemoveAllEvent{Client: c, ShardID: shardID, MessageReactionRemoveAllData: d}
		})
	case "MESSAGE_REACTION_REMOVE_EMOJI":
		dispatchTyped(c, shardID, eventType, data, func(d types.MessageReactionRemoveEmojiData) *ReactionRemoveEmojiEvent {
			return &ReactionRemoveEmojiEvent{Client: c, ShardID: shardID, MessageReactionRemoveEmojiData: d}
		})
	case "MESSAGE_POLL_VOTE_ADD":
		dispatchTyped(c, shardID, eventType, data, func(d types.MessagePollVoteData) *PollVoteAddEvent {
			return &PollVoteAddEvent{Client: c, ShardID: shardID, MessagePollVoteData: d}
		})
	case "MESSAGE_POLL_VOTE_REMOVE":
		dispatchTyped(c, shardID, eventType, data, func(d types.MessagePollVoteData) *PollVoteRemoveEvent {
			return &PollVoteRemoveEvent{Client: c, ShardID: shardID, MessagePollVoteData: d}
		})
	case "AUTO_MODERATION_RULE_CREATE":
		dispatchTyped(c, shardID, eventType, data, func(d types.AutoModRuleData) *AutoModRuleCreateEvent {
			return &AutoModRuleCreateEvent{Client: c, ShardID: shardID, AutoModRuleData: d}
		})
	case "AUTO_MODERATION_RULE_UPDATE":
		dispatchTyped(c, shardID, eventType, data, func(d types.AutoModRuleData) *AutoModRuleUpdateEvent {
			return &AutoModRuleUpdateEvent{Client: c, ShardID: shardID, AutoModRuleData: d}
		})
	case "AUTO_MODERATION_RULE_DELETE":
		dispatchTyped(c, shardID, eventType, data, func(d types.AutoModRuleData) *AutoModRuleDeleteEvent {
			return &AutoModRuleDeleteEvent{Client: c, ShardID: shardID, AutoModRuleData: d}
		})
	case "AUTO_MODERATION_ACTION_EXECUTION":
		dispatchTyped(c, shardID, eventType, data, func(d types.AutoModActionExecutionData) *AutoModActionExecutionEvent {
			return &AutoModActionExecutionEvent{Client: c, ShardID: shardID, AutoModActionExecutionData: d}
		})
	case "GUILD_SCHEDULED_EVENT_CREATE":
		dispatchTyped(c, shardID, eventType, data, func(d types.GuildScheduledEventData) *ScheduledEventCreateEvent {
			return &ScheduledEventCreateEvent{Client: c, ShardID: shardID, GuildScheduledEventData: d}
		})
	case "GUILD_SCHEDULED_EVENT_UPDATE":
		dispatchTyped(c, shardID, eventType, data, func(d types.GuildScheduledEventData) *ScheduledEventUpdateEvent {
			return &ScheduledEventUpdateEvent{Client: c, ShardID: shardID, Before: snap.scheduledEvent, After: d}
		})
	case "GUILD_SCHEDULED_EVENT_DELETE":
		dispatchTyped(c, shardID, eventType, data, func(d types.GuildScheduledEventData) *ScheduledEventDeleteEvent {
			return &ScheduledEventDeleteEvent{Client: c, ShardID: shardID, GuildScheduledEventData: d}
		})
	case "GUILD_SCHEDULED_EVENT_USER_ADD":
		dispatchTyped(c, shardID, eventType, data, func(d types.GuildScheduledEventUserEventData) *ScheduledEventUserAddEvent {
			return &ScheduledEventUserAddEvent{Client: c, ShardID: shardID, GuildScheduledEventUserEventData: d}
		})
	case "GUILD_SCHEDULED_EVENT_USER_REMOVE":
		dispatchTyped(c, shardID, eventType, data, func(d types.GuildScheduledEventUserEventData) *ScheduledEventUserRemoveEvent {
			return &ScheduledEventUserRemoveEvent{Client: c, ShardID: shardID, GuildScheduledEventUserEventData: d}
		})
	case "STAGE_INSTANCE_CREATE":
		dispatchTyped(c, shardID, eventType, data, func(d types.StageInstanceData) *StageInstanceCreateEvent {
			return &StageInstanceCreateEvent{Client: c, ShardID: shardID, StageInstanceData: d}
		})
	case "STAGE_INSTANCE_UPDATE":
		dispatchTyped(c, shardID, eventType, data, func(d types.StageInstanceData) *StageInstanceUpdateEvent {
			return &StageInstanceUpdateEvent{Client: c, ShardID: shardID, Before: snap.stageInstance, After: d}
		})
	case "STAGE_INSTANCE_DELETE":
		dispatchTyped(c, shardID, eventType, data, func(d types.StageInstanceData) *StageInstanceDeleteEvent {
			return &StageInstanceDeleteEvent{Client: c, ShardID: shardID, StageInstanceData: d}
		})
	case "PRESENCE_UPDATE":
		dispatchTyped(c, shardID, eventType, data, func(d types.PresenceUpdateData) *PresenceUpdateEvent {
			return &PresenceUpdateEvent{Client: c, ShardID: shardID, Before: snap.presence, After: d}
		})
	case "VOICE_CHANNEL_EFFECT_SEND":
		dispatchTyped(c, shardID, eventType, data, func(d types.VoiceChannelEffectSendData) *VoiceChannelEffectSendEvent {
			return &VoiceChannelEffectSendEvent{Client: c, ShardID: shardID, VoiceChannelEffectSendData: d}
		})
	case "GUILD_SOUNDBOARD_SOUND_CREATE":
		dispatchTyped(c, shardID, eventType, data, func(d types.SoundboardSoundData) *SoundboardSoundCreateEvent {
			return &SoundboardSoundCreateEvent{Client: c, ShardID: shardID, SoundboardSoundData: d}
		})
	case "GUILD_SOUNDBOARD_SOUND_UPDATE":
		dispatchTyped(c, shardID, eventType, data, func(d types.SoundboardSoundData) *SoundboardSoundUpdateEvent {
			return &SoundboardSoundUpdateEvent{Client: c, ShardID: shardID, SoundboardSoundData: d}
		})
	case "GUILD_SOUNDBOARD_SOUND_DELETE":
		dispatchTyped(c, shardID, eventType, data, func(d types.GuildSoundboardSoundDeleteData) *SoundboardSoundDeleteEvent {
			return &SoundboardSoundDeleteEvent{Client: c, ShardID: shardID, GuildSoundboardSoundDeleteData: d}
		})
	case "GUILD_SOUNDBOARD_SOUNDS_UPDATE":
		dispatchTyped(c, shardID, eventType, data, func(d types.GuildSoundboardSoundsUpdateData) *SoundboardSoundsUpdateEvent {
			return &SoundboardSoundsUpdateEvent{Client: c, ShardID: shardID, GuildSoundboardSoundsUpdateData: d}
		})
	case "SOUNDBOARD_SOUNDS":
		dispatchTyped(c, shardID, eventType, data, func(d types.SoundboardSoundsDispatchData) *SoundboardSoundsEvent {
			return &SoundboardSoundsEvent{Client: c, ShardID: shardID, SoundboardSoundsDispatchData: d}
		})
	case "APPLICATION_COMMAND_PERMISSIONS_UPDATE":
		dispatchTyped(c, shardID, eventType, data, func(d types.GuildApplicationCommandPermissionsData) *CommandPermissionsUpdateEvent {
			return &CommandPermissionsUpdateEvent{Client: c, ShardID: shardID, GuildApplicationCommandPermissionsData: d}
		})
	case "ENTITLEMENT_CREATE":
		dispatchTyped(c, shardID, eventType, data, func(d types.EntitlementData) *EntitlementCreateEvent {
			return &EntitlementCreateEvent{Client: c, ShardID: shardID, EntitlementData: d}
		})
	case "ENTITLEMENT_UPDATE":
		dispatchTyped(c, shardID, eventType, data, func(d types.EntitlementData) *EntitlementUpdateEvent {
			return &EntitlementUpdateEvent{Client: c, ShardID: shardID, EntitlementData: d}
		})
	case "ENTITLEMENT_DELETE":
		dispatchTyped(c, shardID, eventType, data, func(d types.EntitlementData) *EntitlementDeleteEvent {
			return &EntitlementDeleteEvent{Client: c, ShardID: shardID, EntitlementData: d}
		})
	case "SUBSCRIPTION_CREATE":
		dispatchTyped(c, shardID, eventType, data, func(d types.SubscriptionData) *SubscriptionCreateEvent {
			return &SubscriptionCreateEvent{Client: c, ShardID: shardID, SubscriptionData: d}
		})
	case "SUBSCRIPTION_UPDATE":
		dispatchTyped(c, shardID, eventType, data, func(d types.SubscriptionData) *SubscriptionUpdateEvent {
			return &SubscriptionUpdateEvent{Client: c, ShardID: shardID, SubscriptionData: d}
		})
	case "SUBSCRIPTION_DELETE":
		dispatchTyped(c, shardID, eventType, data, func(d types.SubscriptionData) *SubscriptionDeleteEvent {
			return &SubscriptionDeleteEvent{Client: c, ShardID: shardID, SubscriptionData: d}
		})
	}
}
