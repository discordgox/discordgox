package main

import (
	"cmp"
	"context"
	"log/slog"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"github.com/discordgox/discord.go/cache"
	"github.com/discordgox/discord.go/gateway"
	"github.com/discordgox/discord.go/metrics"
)

type eventStat struct {
	Name  string
	Count int64
}

// BotTelemetry captures live metrics across REST, Gateway, Cache, Sweeper, and panic handlers.
type BotTelemetry struct {
	StartedAt time.Time

	RESTRequests    atomic.Int64
	RESTErrors      atomic.Int64
	RateLimits      atomic.Int64
	GatewayEvents   atomic.Int64
	Heartbeats      atomic.Int64
	Reconnects      atomic.Int64
	CacheHits       atomic.Int64
	CacheMisses     atomic.Int64
	CacheEvicts     atomic.Int64
	SweepRuns       atomic.Int64
	SweepEvicted    atomic.Int64
	PanicsRecovered atomic.Int64
	LastLatencyNS   atomic.Int64

	mu          sync.RWMutex
	EventCounts map[string]int64
	LastRoute   string
	LastStatus  int
}

// NewBotTelemetry initializes a telemetry collector stamped with current time.
func NewBotTelemetry() *BotTelemetry {
	return &BotTelemetry{
		StartedAt:   time.Now(),
		EventCounts: make(map[string]int64),
	}
}

// Recorder returns a metrics.Recorder adapter wired into BotTelemetry.
func (t *BotTelemetry) Recorder() metrics.Recorder {
	return &metrics.Funcs{
		RESTRequest: func(method, bucketRoute string, status int, _ time.Duration) {
			t.RESTRequests.Add(1)
			if status >= 400 || status == 0 {
				t.RESTErrors.Add(1)
			}
			t.mu.Lock()
			t.LastRoute = method + " " + bucketRoute
			t.LastStatus = status
			t.mu.Unlock()
		},
		RESTRateLimit: func(_ string, _ bool, _ time.Duration) {
			t.RateLimits.Add(1)
		},
		GatewayEvent: func(_ int, eventType string, _ time.Duration) {
			t.GatewayEvents.Add(1)
			t.mu.Lock()
			t.EventCounts[eventType]++
			t.mu.Unlock()
		},
		GatewayHeartbeat: func(_ int, latency time.Duration) {
			t.Heartbeats.Add(1)
			t.LastLatencyNS.Store(int64(latency))
		},
		GatewayReconnect: func(_ int, _ bool) {
			t.Reconnects.Add(1)
		},
		CacheAccess: func(_ string, hit bool) {
			if hit {
				t.CacheHits.Add(1)
			} else {
				t.CacheMisses.Add(1)
			}
		},
		CacheEvict: func(_ string, count int) {
			t.CacheEvicts.Add(int64(count))
		},
	}
}

// RecordSweep records periodic cache sweeper activity.
func (t *BotTelemetry) RecordSweep(rep cache.SweepReport) {
	t.SweepRuns.Add(1)
	t.SweepEvicted.Add(int64(rep.Total))
}

// RecordPanic increments the recovered panic counter.
func (t *BotTelemetry) RecordPanic() {
	t.PanicsRecovered.Add(1)
}

// LastREST returns the last observed REST route and status code.
func (t *BotTelemetry) LastREST() (string, int) {
	t.mu.RLock()
	defer t.mu.RUnlock()
	return t.LastRoute, t.LastStatus
}

// TopEvents returns the most frequently observed Gateway dispatch event names.
func (t *BotTelemetry) TopEvents(limit int) []eventStat {
	t.mu.RLock()
	stats := make([]eventStat, 0, len(t.EventCounts))
	for name, count := range t.EventCounts {
		stats = append(stats, eventStat{Name: name, Count: count})
	}
	t.mu.RUnlock()

	slices.SortFunc(stats, func(a, b eventStat) int {
		if c := cmp.Compare(b.Count, a.Count); c != 0 {
			return c
		}
		return cmp.Compare(a.Name, b.Name)
	})
	if limit > 0 && len(stats) > limit {
		stats = stats[:limit]
	}
	return stats
}

// LoggingSessionStore is an in-memory gateway.SessionStore that logs resume state mutations.
type LoggingSessionStore struct {
	logger   *slog.Logger
	mu       sync.RWMutex
	sessions map[int]gateway.SessionInfo
}

// NewLoggingSessionStore constructs a LoggingSessionStore bound to logger.
func NewLoggingSessionStore(logger *slog.Logger) *LoggingSessionStore {
	return &LoggingSessionStore{
		logger:   logger,
		sessions: make(map[int]gateway.SessionInfo),
	}
}

// Load returns the stored session info for shardID, or nil if absent.
func (s *LoggingSessionStore) Load(_ context.Context, shardID int) (*gateway.SessionInfo, error) {
	s.mu.RLock()
	info, ok := s.sessions[shardID]
	s.mu.RUnlock()
	if !ok {
		return nil, nil
	}
	cp := info
	if s.logger != nil {
		s.logger.Debug("session store loaded", "shard_id", shardID, "session_id", cp.SessionID, "seq", cp.Sequence)
	}
	return &cp, nil
}

// Save stores info in memory keyed by info.ShardID and logs the update.
func (s *LoggingSessionStore) Save(_ context.Context, info gateway.SessionInfo) error {
	s.mu.Lock()
	s.sessions[info.ShardID] = info
	s.mu.Unlock()
	if s.logger != nil {
		s.logger.Debug("session store saved", "shard_id", info.ShardID, "session_id", info.SessionID, "seq", info.Sequence)
	}
	return nil
}

// Delete removes any stored session info for shardID.
func (s *LoggingSessionStore) Delete(_ context.Context, shardID int) error {
	s.mu.Lock()
	delete(s.sessions, shardID)
	s.mu.Unlock()
	if s.logger != nil {
		s.logger.Info("session store cleared", "shard_id", shardID)
	}
	return nil
}
