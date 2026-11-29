package cache

import (
	"context"
	"time"

	"github.com/discordgox/discordgox/types"
)

// SweeperConfig configures periodic cache eviction across StateCache stores.
type SweeperConfig struct {
	Interval        time.Duration
	MessageLifetime time.Duration
	OnSweep         func(SweepReport)
}

// SweepReport records how many entries were evicted from each store during a sweep cycle.
type SweepReport struct {
	Guilds           int
	Channels         int
	Users            int
	Members          int
	Roles            int
	Emojis           int
	Messages         int
	VoiceStates      int
	Presences        int
	StageInstances   int
	ScheduledEvents  int
	SoundboardSounds int
	Total            int
}

// Sweeper periodically triggers TTL and custom eviction passes on a StateCache.
type Sweeper struct {
	state  *StateCache
	config SweeperConfig
}

// NewSweeper constructs a Sweeper for state with cfg.
// If cfg.Interval <= 0 it defaults to 5 minutes.
func NewSweeper(state *StateCache, cfg SweeperConfig) *Sweeper {
	if cfg.Interval <= 0 {
		cfg.Interval = 5 * time.Minute
	}
	return &Sweeper{
		state:  state,
		config: cfg,
	}
}

// SweepOnce runs a single eviction pass across all StateCache stores.
func (sw *Sweeper) SweepOnce(ctx context.Context) SweepReport {
	var rep SweepReport
	if sw.state == nil {
		return rep
	}

	now := time.Now()
	rep.Guilds, _ = sw.state.Guilds.Sweep(ctx, nil)
	rep.Channels, _ = sw.state.Channels.Sweep(ctx, nil)
	rep.Users, _ = sw.state.Users.Sweep(ctx, nil)
	rep.Members, _ = sw.state.Members.Sweep(ctx, nil)
	rep.Roles, _ = sw.state.Roles.Sweep(ctx, nil)
	rep.Emojis, _ = sw.state.Emojis.Sweep(ctx, nil)
	rep.VoiceStates, _ = sw.state.VoiceStates.Sweep(ctx, nil)
	rep.Presences, _ = sw.state.Presences.Sweep(ctx, nil)
	rep.StageInstances, _ = sw.state.StageInstances.Sweep(ctx, nil)
	rep.ScheduledEvents, _ = sw.state.ScheduledEvents.Sweep(ctx, nil)
	rep.SoundboardSounds, _ = sw.state.SoundboardSounds.Sweep(ctx, nil)

	var msgFilter func(CompositeKey, types.MessageData, time.Time) bool
	if sw.config.MessageLifetime > 0 {
		cutoff := now.Add(-sw.config.MessageLifetime)
		msgFilter = func(_ CompositeKey, msg types.MessageData, storedAt time.Time) bool {
			ts := storedAt
			if !msg.Timestamp.IsZero() {
				ts = msg.Timestamp
			} else if msg.ID != 0 {
				ts = msg.ID.CreatedAt()
			}
			return ts.Before(cutoff)
		}
	}
	rep.Messages, _ = sw.state.Messages.Sweep(ctx, msgFilter)

	rep.Total = rep.Guilds + rep.Channels + rep.Users + rep.Members +
		rep.Roles + rep.Emojis + rep.Messages + rep.VoiceStates +
		rep.Presences + rep.StageInstances + rep.ScheduledEvents + rep.SoundboardSounds

	if sw.config.OnSweep != nil {
		sw.config.OnSweep(rep)
	}
	return rep
}

// Start runs SweepOnce periodically until ctx is canceled.
func (sw *Sweeper) Start(ctx context.Context) {
	ticker := time.NewTicker(sw.config.Interval)
	defer ticker.Stop()

	for {
		select {
		case <-ticker.C:
			sw.SweepOnce(ctx)
		case <-ctx.Done():
			return
		}
	}
}
