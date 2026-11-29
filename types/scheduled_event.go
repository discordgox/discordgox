package types

import (
	"time"

	"github.com/discordgox/discordgox/option"
	"github.com/discordgox/discordgox/snowflake"
)

// ScheduledEventPrivacyLevel defines visibility of a guild scheduled event.
type ScheduledEventPrivacyLevel uint8

const (
	// ScheduledEventPrivacyGuildOnly restricts event visibility to guild members.
	ScheduledEventPrivacyGuildOnly ScheduledEventPrivacyLevel = 2
)

// ScheduledEventStatus tracks lifecycle state of a guild scheduled event.
type ScheduledEventStatus uint8

const (
	// ScheduledEventStatusScheduled indicates the event has not started yet.
	ScheduledEventStatusScheduled ScheduledEventStatus = 1
	// ScheduledEventStatusActive indicates the event is running.
	ScheduledEventStatusActive ScheduledEventStatus = 2
	// ScheduledEventStatusCompleted indicates the event has finished.
	ScheduledEventStatusCompleted ScheduledEventStatus = 3
	// ScheduledEventStatusCanceled indicates the event was canceled.
	ScheduledEventStatusCanceled ScheduledEventStatus = 4
)

// ScheduledEventEntityType specifies where a scheduled event takes place.
type ScheduledEventEntityType uint8

const (
	// ScheduledEventEntityStageInstance hosts the event in a Stage channel.
	ScheduledEventEntityStageInstance ScheduledEventEntityType = 1
	// ScheduledEventEntityVoice hosts the event in a Voice channel.
	ScheduledEventEntityVoice ScheduledEventEntityType = 2
	// ScheduledEventEntityExternal hosts the event at an external location or URL.
	ScheduledEventEntityExternal ScheduledEventEntityType = 3
)

// ScheduledEventEntityMetadata provides location metadata for external scheduled events.
type ScheduledEventEntityMetadata struct {
	Location option.Optional[string] `json:"location,omitzero"`
}

// ScheduledEventRecurrenceRule defines recurring schedule parameters for a guild event.
type ScheduledEventRecurrenceRule struct {
	Start      time.Time                    `json:"start"`
	End        option.Nullable[time.Time]   `json:"end,omitzero"`
	Frequency  int                          `json:"frequency"`
	Interval   int                          `json:"interval"`
	ByWeekday  []int                        `json:"by_weekday,omitzero"`
	ByNWeekday []ScheduledEventNWeekdayRule `json:"by_n_weekday,omitzero"`
	ByMonth    []int                        `json:"by_month,omitzero"`
	ByMonthDay []int                        `json:"by_month_day,omitzero"`
	ByYearDay  []int                        `json:"by_year_day,omitzero"`
	Count      option.Nullable[int]         `json:"count,omitzero"`
}

// ScheduledEventNWeekdayRule pairs occurrence ordinal N with weekday index.
type ScheduledEventNWeekdayRule struct {
	N   int `json:"n"`
	Day int `json:"day"`
}

// GuildScheduledEventData represents a Discord Guild Scheduled Event (API v10).
type GuildScheduledEventData struct {
	ID                 snowflake.ID                  `json:"id"`
	GuildID            snowflake.ID                  `json:"guild_id"`
	ChannelID          option.Nullable[snowflake.ID] `json:"channel_id,omitzero"`
	CreatorID          option.Nullable[snowflake.ID] `json:"creator_id,omitzero"`
	Name               string                        `json:"name"`
	Description        option.Nullable[string]       `json:"description,omitzero"`
	ScheduledStartTime time.Time                     `json:"scheduled_start_time"`
	ScheduledEndTime   option.Nullable[time.Time]    `json:"scheduled_end_time,omitzero"`
	PrivacyLevel       ScheduledEventPrivacyLevel    `json:"privacy_level"`
	Status             ScheduledEventStatus          `json:"status"`
	EntityType         ScheduledEventEntityType      `json:"entity_type"`
	EntityID           option.Nullable[snowflake.ID] `json:"entity_id,omitzero"`
	EntityMetadata     *ScheduledEventEntityMetadata `json:"entity_metadata,omitzero"`
	Creator            *UserData                     `json:"creator,omitzero"`
	UserCount          option.Optional[int]          `json:"user_count,omitzero"`
	Image              option.Nullable[string]       `json:"image,omitzero"`
	RecurrenceRule     *ScheduledEventRecurrenceRule `json:"recurrence_rule,omitzero"`
}

// ScheduledEventUserData represents a user subscribed to a GuildScheduledEventData.
type ScheduledEventUserData struct {
	GuildScheduledEventID snowflake.ID `json:"guild_scheduled_event_id"`
	User                  UserData     `json:"user"`
	Member                *MemberData  `json:"member,omitzero"`
}
