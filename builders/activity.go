package builders

import (
	"slices"
	"time"

	"github.com/discordgox/discord.go/option"
	"github.com/discordgox/discord.go/snowflake"
	"github.com/discordgox/discord.go/types"
)

// ActivityBuilder constructs a Discord bot/presence ActivityData payload.
type ActivityBuilder struct {
	data types.ActivityData
}

// NewActivity creates an ActivityBuilder with the specified name and ActivityType.
func NewActivity(name string, typ types.ActivityType) *ActivityBuilder {
	return &ActivityBuilder{
		data: types.ActivityData{
			Name: name,
			Type: typ,
		},
	}
}

// NewPlayingActivity creates a "Playing <name>" activity.
func NewPlayingActivity(name string) *ActivityBuilder {
	return NewActivity(name, types.ActivityTypePlaying)
}

// NewListeningActivity creates a "Listening to <name>" activity.
func NewListeningActivity(name string) *ActivityBuilder {
	return NewActivity(name, types.ActivityTypeListening)
}

// NewWatchingActivity creates a "Watching <name>" activity.
func NewWatchingActivity(name string) *ActivityBuilder {
	return NewActivity(name, types.ActivityTypeWatching)
}

// NewStreamingActivity creates a "Streaming <name>" activity with the stream URL (Twitch/YouTube).
func NewStreamingActivity(name, url string) *ActivityBuilder {
	return NewActivity(name, types.ActivityTypeStreaming).SetURL(url)
}

// NewCompetingActivity creates a "Competing in <name>" activity.
func NewCompetingActivity(name string) *ActivityBuilder {
	return NewActivity(name, types.ActivityTypeCompeting)
}

// NewCustomStatus creates a custom bot status text activity.
func NewCustomStatus(state string) *ActivityBuilder {
	return NewActivity("Custom Status", types.ActivityTypeCustom).SetState(state)
}

// SetURL sets the streaming URL on the activity.
func (b *ActivityBuilder) SetURL(url string) *ActivityBuilder {
	b.data.URL = option.Value(url)
	return b
}

// SetState sets the secondary state string (or custom status text).
func (b *ActivityBuilder) SetState(state string) *ActivityBuilder {
	b.data.State = option.Value(state)
	return b
}

// SetDetails sets the primary details line for the activity.
func (b *ActivityBuilder) SetDetails(details string) *ActivityBuilder {
	b.data.Details = option.Value(details)
	return b
}

// SetEmoji attaches a custom or Unicode emoji to a custom status activity.
func (b *ActivityBuilder) SetEmoji(name string, id snowflake.ID, animated bool) *ActivityBuilder {
	em := &types.ActivityEmoji{Name: name}
	if id != 0 {
		em.ID = option.Some(id)
	}
	if animated {
		em.Animated = option.Some(true)
	}
	b.data.Emoji = em
	return b
}

// Build returns a copy of the constructed types.ActivityData.
func (b *ActivityBuilder) Build() types.ActivityData {
	return b.data
}

// PresenceBuilder constructs a Gateway Opcode 3 Presence Update payload.
type PresenceBuilder struct {
	data types.GatewayPresenceUpdateData
}

// NewPresence creates a PresenceBuilder defaulting to Online status, non-AFK, and non-nil empty activities slice.
func NewPresence() *PresenceBuilder {
	return &PresenceBuilder{
		data: types.GatewayPresenceUpdateData{
			Since:      option.Null[int64](),
			Activities: []types.ActivityData{},
			Status:     types.PresenceStatusOnline,
		},
	}
}

// SetStatus sets the bot's online status (online, dnd, idle, invisible, offline).
func (b *PresenceBuilder) SetStatus(status types.PresenceStatus) *PresenceBuilder {
	b.data.Status = status
	return b
}

// SetAFK marks whether the client is AFK.
func (b *PresenceBuilder) SetAFK(afk bool) *PresenceBuilder {
	b.data.AFK = afk
	return b
}

// SetSince sets the idle start timestamp (in Unix milliseconds) or clears it when t is zero.
func (b *PresenceBuilder) SetSince(t time.Time) *PresenceBuilder {
	if t.IsZero() {
		b.data.Since = option.Null[int64]()
	} else {
		b.data.Since = option.Value(t.UnixMilli())
	}
	return b
}

// AddActivities appends one or more ActivityBuilder payloads.
func (b *PresenceBuilder) AddActivities(activities ...*ActivityBuilder) *PresenceBuilder {
	for _, a := range activities {
		if a != nil {
			b.data.Activities = append(b.data.Activities, a.Build())
		}
	}
	return b
}

// AddRawActivities appends raw types.ActivityData entries.
func (b *PresenceBuilder) AddRawActivities(activities ...types.ActivityData) *PresenceBuilder {
	b.data.Activities = append(b.data.Activities, activities...)
	return b
}

// Build returns the finalized types.GatewayPresenceUpdateData payload.
func (b *PresenceBuilder) Build() types.GatewayPresenceUpdateData {
	out := b.data
	if out.Since.IsUndefined() {
		out.Since = option.Null[int64]()
	}
	if out.Activities == nil {
		out.Activities = []types.ActivityData{}
	} else {
		out.Activities = slices.Clone(out.Activities)
	}
	if out.Status == "" {
		out.Status = types.PresenceStatusOnline
	}
	return out
}
