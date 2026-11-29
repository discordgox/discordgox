package rest

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"time"

	"github.com/discordgox/discord.go/option"
	"github.com/discordgox/discord.go/snowflake"
	"github.com/discordgox/discord.go/types"
)

// GetGuildAuditLogParams configures GET /guilds/{guild.id}/audit-logs.
type GetGuildAuditLogParams struct {
	UserID     snowflake.ID
	ActionType types.AuditLogEvent
	Before     snowflake.ID
	After      snowflake.ID
	Limit      int
}

// GetGuildAuditLog fetches audit log entries and referenced entities for guildID.
func (c *Client) GetGuildAuditLog(ctx context.Context, guildID snowflake.ID, params GetGuildAuditLogParams, opts ...RequestOption) (*types.AuditLogData, error) {
	q := make(url.Values)
	if params.UserID != 0 {
		q.Set("user_id", params.UserID.String())
	}
	if params.ActionType != 0 {
		q.Set("action_type", strconv.Itoa(int(params.ActionType)))
	}
	if params.Before != 0 {
		q.Set("before", params.Before.String())
	}
	if params.After != 0 {
		q.Set("after", params.After.String())
	}
	if params.Limit > 0 {
		q.Set("limit", strconv.Itoa(params.Limit))
	}
	return doPtr[types.AuditLogData](c, ctx, Request{Route: RouteGuildAuditLog(guildID), Query: q}, opts...)
}

// ListAutoModRules lists all Auto Moderation rules configured for guildID.
func (c *Client) ListAutoModRules(ctx context.Context, guildID snowflake.ID, opts ...RequestOption) ([]types.AutoModRuleData, error) {
	return doVal[[]types.AutoModRuleData](c, ctx, Request{Route: RouteAutoModRules(http.MethodGet, guildID)}, opts...)
}

// GetAutoModRule fetches a single Auto Moderation rule in guildID.
func (c *Client) GetAutoModRule(ctx context.Context, guildID, ruleID snowflake.ID, opts ...RequestOption) (*types.AutoModRuleData, error) {
	return doPtr[types.AutoModRuleData](c, ctx, Request{Route: RouteAutoModRule(http.MethodGet, guildID, ruleID)}, opts...)
}

// CreateAutoModRuleParams configures POST /guilds/{guild.id}/auto-moderation/rules.
type CreateAutoModRuleParams struct {
	Name            string                        `json:"name"`
	EventType       types.AutoModEventType        `json:"event_type"`
	TriggerType     types.AutoModTriggerType      `json:"trigger_type"`
	TriggerMetadata *types.AutoModTriggerMetadata `json:"trigger_metadata,omitzero"`
	Actions         []types.AutoModActionData     `json:"actions"`
	Enabled         option.Optional[bool]         `json:"enabled,omitzero"`
	ExemptRoles     []snowflake.ID                `json:"exempt_roles,omitzero"`
	ExemptChannels  []snowflake.ID                `json:"exempt_channels,omitzero"`
}

// CreateAutoModRule creates an Auto Moderation rule in guildID.
func (c *Client) CreateAutoModRule(ctx context.Context, guildID snowflake.ID, params CreateAutoModRuleParams, opts ...RequestOption) (*types.AutoModRuleData, error) {
	return doPtr[types.AutoModRuleData](c, ctx, Request{Route: RouteAutoModRules(http.MethodPost, guildID), Body: params}, opts...)
}

// ModifyAutoModRuleParams configures PATCH /guilds/{guild.id}/auto-moderation/rules/{rule.id}.
type ModifyAutoModRuleParams struct {
	Name            option.Optional[string]                 `json:"name,omitzero"`
	EventType       option.Optional[types.AutoModEventType] `json:"event_type,omitzero"`
	TriggerMetadata *types.AutoModTriggerMetadata           `json:"trigger_metadata,omitzero"`
	Actions         []types.AutoModActionData               `json:"actions,omitzero"`
	Enabled         option.Optional[bool]                   `json:"enabled,omitzero"`
	ExemptRoles     []snowflake.ID                          `json:"exempt_roles,omitzero"`
	ExemptChannels  []snowflake.ID                          `json:"exempt_channels,omitzero"`
}

// ModifyAutoModRule updates an Auto Moderation rule in guildID.
func (c *Client) ModifyAutoModRule(ctx context.Context, guildID, ruleID snowflake.ID, params ModifyAutoModRuleParams, opts ...RequestOption) (*types.AutoModRuleData, error) {
	return doPtr[types.AutoModRuleData](c, ctx, Request{Route: RouteAutoModRule(http.MethodPatch, guildID, ruleID), Body: params}, opts...)
}

// DeleteAutoModRule deletes an Auto Moderation rule in guildID.
func (c *Client) DeleteAutoModRule(ctx context.Context, guildID, ruleID snowflake.ID, opts ...RequestOption) error {
	return c.Do(ctx, Request{Route: RouteAutoModRule(http.MethodDelete, guildID, ruleID)}, nil, opts...)
}

// ListScheduledEvents lists scheduled events in guildID.
func (c *Client) ListScheduledEvents(ctx context.Context, guildID snowflake.ID, withUserCount bool, opts ...RequestOption) ([]types.GuildScheduledEventData, error) {
	q := make(url.Values)
	if withUserCount {
		q.Set("with_user_count", "true")
	}
	return doVal[[]types.GuildScheduledEventData](c, ctx, Request{Route: RouteScheduledEvents(http.MethodGet, guildID), Query: q}, opts...)
}

// CreateScheduledEventParams configures POST /guilds/{guild.id}/scheduled-events.
type CreateScheduledEventParams struct {
	ChannelID          option.Optional[snowflake.ID]       `json:"channel_id,omitzero"`
	EntityMetadata     *types.ScheduledEventEntityMetadata `json:"entity_metadata,omitzero"`
	Name               string                              `json:"name"`
	PrivacyLevel       types.ScheduledEventPrivacyLevel    `json:"privacy_level"`
	ScheduledStartTime time.Time                           `json:"scheduled_start_time"`
	ScheduledEndTime   option.Optional[time.Time]          `json:"scheduled_end_time,omitzero"`
	Description        option.Optional[string]             `json:"description,omitzero"`
	EntityType         types.ScheduledEventEntityType      `json:"entity_type"`
	Image              option.Optional[string]             `json:"image,omitzero"`
	RecurrenceRule     *types.ScheduledEventRecurrenceRule `json:"recurrence_rule,omitzero"`
}

// CreateScheduledEvent creates a guild scheduled event in guildID.
func (c *Client) CreateScheduledEvent(ctx context.Context, guildID snowflake.ID, params CreateScheduledEventParams, opts ...RequestOption) (*types.GuildScheduledEventData, error) {
	return doPtr[types.GuildScheduledEventData](c, ctx, Request{Route: RouteScheduledEvents(http.MethodPost, guildID), Body: params}, opts...)
}

// GetScheduledEvent fetches a single scheduled event in guildID.
func (c *Client) GetScheduledEvent(ctx context.Context, guildID, eventID snowflake.ID, withUserCount bool, opts ...RequestOption) (*types.GuildScheduledEventData, error) {
	q := make(url.Values)
	if withUserCount {
		q.Set("with_user_count", "true")
	}
	return doPtr[types.GuildScheduledEventData](c, ctx, Request{Route: RouteScheduledEvent(http.MethodGet, guildID, eventID), Query: q}, opts...)
}

// ModifyScheduledEventParams configures PATCH /guilds/{guild.id}/scheduled-events/{event.id}.
type ModifyScheduledEventParams struct {
	ChannelID          option.Nullable[snowflake.ID]                       `json:"channel_id,omitzero"`
	EntityMetadata     *types.ScheduledEventEntityMetadata                 `json:"entity_metadata,omitzero"`
	Name               option.Optional[string]                             `json:"name,omitzero"`
	PrivacyLevel       option.Optional[types.ScheduledEventPrivacyLevel]   `json:"privacy_level,omitzero"`
	ScheduledStartTime option.Optional[time.Time]                          `json:"scheduled_start_time,omitzero"`
	ScheduledEndTime   option.Optional[time.Time]                          `json:"scheduled_end_time,omitzero"`
	Description        option.Nullable[string]                             `json:"description,omitzero"`
	EntityType         option.Optional[types.ScheduledEventEntityType]     `json:"entity_type,omitzero"`
	Status             option.Optional[types.ScheduledEventStatus]         `json:"status,omitzero"`
	Image              option.Nullable[string]                             `json:"image,omitzero"`
	RecurrenceRule     option.Nullable[types.ScheduledEventRecurrenceRule] `json:"recurrence_rule,omitzero"`
}

// ModifyScheduledEvent modifies an existing scheduled event in guildID.
func (c *Client) ModifyScheduledEvent(ctx context.Context, guildID, eventID snowflake.ID, params ModifyScheduledEventParams, opts ...RequestOption) (*types.GuildScheduledEventData, error) {
	return doPtr[types.GuildScheduledEventData](c, ctx, Request{Route: RouteScheduledEvent(http.MethodPatch, guildID, eventID), Body: params}, opts...)
}

// DeleteScheduledEvent deletes a scheduled event in guildID.
func (c *Client) DeleteScheduledEvent(ctx context.Context, guildID, eventID snowflake.ID, opts ...RequestOption) error {
	return c.Do(ctx, Request{Route: RouteScheduledEvent(http.MethodDelete, guildID, eventID)}, nil, opts...)
}

// GetScheduledEventUsersParams configures GET /guilds/{guild.id}/scheduled-events/{event.id}/users.
type GetScheduledEventUsersParams struct {
	Limit      int
	WithMember bool
	Before     snowflake.ID
	After      snowflake.ID
}

// GetScheduledEventUsers fetches subscribers for a scheduled event.
func (c *Client) GetScheduledEventUsers(ctx context.Context, guildID, eventID snowflake.ID, params GetScheduledEventUsersParams, opts ...RequestOption) ([]types.ScheduledEventUserData, error) {
	q := make(url.Values)
	if params.Limit > 0 {
		q.Set("limit", strconv.Itoa(params.Limit))
	}
	if params.WithMember {
		q.Set("with_member", "true")
	}
	if params.Before != 0 {
		q.Set("before", params.Before.String())
	}
	if params.After != 0 {
		q.Set("after", params.After.String())
	}
	return doVal[[]types.ScheduledEventUserData](c, ctx, Request{Route: RouteScheduledEventUsers(guildID, eventID), Query: q}, opts...)
}

// CreateStageInstanceParams configures POST /stage-instances.
type CreateStageInstanceParams struct {
	ChannelID             snowflake.ID                             `json:"channel_id"`
	Topic                 string                                   `json:"topic"`
	PrivacyLevel          option.Optional[types.StagePrivacyLevel] `json:"privacy_level,omitzero"`
	SendStartNotification option.Optional[bool]                    `json:"send_start_notification,omitzero"`
	GuildScheduledEventID option.Optional[snowflake.ID]            `json:"guild_scheduled_event_id,omitzero"`
}

// CreateStageInstance creates a new Stage instance associated with a Stage channel.
func (c *Client) CreateStageInstance(ctx context.Context, params CreateStageInstanceParams, opts ...RequestOption) (*types.StageInstanceData, error) {
	return doPtr[types.StageInstanceData](c, ctx, Request{Route: RouteStageInstances(), Body: params}, opts...)
}

// GetStageInstance fetches the active Stage instance for channelID.
func (c *Client) GetStageInstance(ctx context.Context, channelID snowflake.ID, opts ...RequestOption) (*types.StageInstanceData, error) {
	return doPtr[types.StageInstanceData](c, ctx, Request{Route: RouteStageInstance(http.MethodGet, channelID)}, opts...)
}

// ModifyStageInstanceParams configures PATCH /stage-instances/{channel.id}.
type ModifyStageInstanceParams struct {
	Topic        option.Optional[string]                  `json:"topic,omitzero"`
	PrivacyLevel option.Optional[types.StagePrivacyLevel] `json:"privacy_level,omitzero"`
}

// ModifyStageInstance updates the topic or privacy level of a Stage instance.
func (c *Client) ModifyStageInstance(ctx context.Context, channelID snowflake.ID, params ModifyStageInstanceParams, opts ...RequestOption) (*types.StageInstanceData, error) {
	return doPtr[types.StageInstanceData](c, ctx, Request{Route: RouteStageInstance(http.MethodPatch, channelID), Body: params}, opts...)
}

// DeleteStageInstance closes the Stage instance in channelID.
func (c *Client) DeleteStageInstance(ctx context.Context, channelID snowflake.ID, opts ...RequestOption) error {
	return c.Do(ctx, Request{Route: RouteStageInstance(http.MethodDelete, channelID)}, nil, opts...)
}
