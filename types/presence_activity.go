package types

import (
	"time"

	"github.com/discordgox/discord.go/option"
	"github.com/discordgox/discord.go/snowflake"
)

// PresenceStatus indicates a user's availability state on Discord.
type PresenceStatus string

const (
	// PresenceStatusOnline indicates the user is online.
	PresenceStatusOnline PresenceStatus = "online"
	// PresenceStatusDND indicates Do Not Disturb mode.
	PresenceStatusDND PresenceStatus = "dnd"
	// PresenceStatusIdle indicates the user is AFK or idle.
	PresenceStatusIdle PresenceStatus = "idle"
	// PresenceStatusInvisible sets the bot online while appearing offline to others.
	PresenceStatusInvisible PresenceStatus = "invisible"
	// PresenceStatusOffline indicates the user is offline.
	PresenceStatusOffline PresenceStatus = "offline"
)

// ActivityType classifies the activity displayed under a user's presence.
type ActivityType uint8

const (
	// ActivityTypePlaying displays "Playing {name}".
	ActivityTypePlaying ActivityType = 0
	// ActivityTypeStreaming displays "Streaming {name}" with a stream URL.
	ActivityTypeStreaming ActivityType = 1
	// ActivityTypeListening displays "Listening to {name}".
	ActivityTypeListening ActivityType = 2
	// ActivityTypeWatching displays "Watching {name}".
	ActivityTypeWatching ActivityType = 3
	// ActivityTypeCustom displays custom status text and optional emoji.
	ActivityTypeCustom ActivityType = 4
	// ActivityTypeCompeting displays "Competing in {name}".
	ActivityTypeCompeting ActivityType = 5
)

// ActivityTimestamps stores Unix millisecond start/end boundaries for an activity.
type ActivityTimestamps struct {
	Start option.Optional[int64] `json:"start,omitzero"`
	End   option.Optional[int64] `json:"end,omitzero"`
}

// ActivityEmoji represents an emoji shown on a custom status activity.
type ActivityEmoji struct {
	Name     string                        `json:"name"`
	ID       option.Optional[snowflake.ID] `json:"id,omitzero"`
	Animated option.Optional[bool]         `json:"animated,omitzero"`
}

// ActivityParty describes the party capacity and membership for a Rich Presence activity.
type ActivityParty struct {
	ID   option.Optional[string] `json:"id,omitzero"`
	Size [2]int                  `json:"size,omitzero"`
}

// ActivityAssets holds image asset keys and hover tooltips for a Rich Presence activity.
type ActivityAssets struct {
	LargeImage option.Optional[string] `json:"large_image,omitzero"`
	LargeText  option.Optional[string] `json:"large_text,omitzero"`
	SmallImage option.Optional[string] `json:"small_image,omitzero"`
	SmallText  option.Optional[string] `json:"small_text,omitzero"`
}

// ActivitySecrets holds opaque tokens for Rich Presence join/spectate/match flows.
type ActivitySecrets struct {
	Join     option.Optional[string] `json:"join,omitzero"`
	Spectate option.Optional[string] `json:"spectate,omitzero"`
	Match    option.Optional[string] `json:"match,omitzero"`
}

// ActivityButton represents a custom clickable button inside a Rich Presence activity.
type ActivityButton struct {
	Label string `json:"label"`
	URL   string `json:"url"`
}

// ActivityData represents a Discord Gateway Presence Activity object (API v10).
type ActivityData struct {
	Name          string                        `json:"name"`
	Type          ActivityType                  `json:"type"`
	URL           option.Nullable[string]       `json:"url,omitzero"`
	CreatedAt     option.Optional[int64]        `json:"created_at,omitzero"`
	Timestamps    *ActivityTimestamps           `json:"timestamps,omitzero"`
	ApplicationID option.Optional[snowflake.ID] `json:"application_id,omitzero"`
	Details       option.Nullable[string]       `json:"details,omitzero"`
	State         option.Nullable[string]       `json:"state,omitzero"`
	Emoji         *ActivityEmoji                `json:"emoji,omitzero"`
	Party         *ActivityParty                `json:"party,omitzero"`
	Assets        *ActivityAssets               `json:"assets,omitzero"`
	Secrets       *ActivitySecrets              `json:"secrets,omitzero"`
	Instance      option.Optional[bool]         `json:"instance,omitzero"`
	Flags         option.Optional[int]          `json:"flags,omitzero"`
	Buttons       []string                      `json:"buttons,omitzero"`
}

// CreatedTime returns CreatedAt converted from Unix milliseconds, or the zero time if absent.
func (a *ActivityData) CreatedTime() time.Time {
	ms, ok := a.CreatedAt.Unwrap()
	if !ok || ms == 0 {
		return time.Time{}
	}
	return time.UnixMilli(ms).UTC()
}

// ClientStatusData breaks down a user's active presence by platform.
type ClientStatusData struct {
	Desktop option.Optional[PresenceStatus] `json:"desktop,omitzero"`
	Mobile  option.Optional[PresenceStatus] `json:"mobile,omitzero"`
	Web     option.Optional[PresenceStatus] `json:"web,omitzero"`
}

// PresenceUserStub identifies the user inside a PRESENCE_UPDATE dispatch payload.
type PresenceUserStub struct {
	ID snowflake.ID `json:"id"`
}

// PresenceUpdateData represents a PRESENCE_UPDATE dispatch payload.
type PresenceUpdateData struct {
	User         PresenceUserStub `json:"user"`
	GuildID      snowflake.ID     `json:"guild_id"`
	Status       PresenceStatus   `json:"status"`
	Activities   []ActivityData   `json:"activities"`
	ClientStatus ClientStatusData `json:"client_status"`
}

// GatewayPresenceUpdateData is the outgoing Gateway Opcode 3 payload for bot status updates.
type GatewayPresenceUpdateData struct {
	Since      option.Nullable[int64] `json:"since"`
	Activities []ActivityData         `json:"activities"`
	Status     PresenceStatus         `json:"status"`
	AFK        bool                   `json:"afk"`
}
