package gateway

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/coder/websocket"
	"github.com/discordgox/discordgox/bitfield"
	"github.com/discordgox/discordgox/metrics"
	"github.com/discordgox/discordgox/rest"
	"github.com/discordgox/discordgox/snowflake"
	"github.com/discordgox/discordgox/types"
)

// ShardIDForGuild calculates the shard responsible for guildID given total shardCount,
// using Discord's documented sharding formula: (guild_id >> 22) % num_shards.
func ShardIDForGuild(guildID snowflake.ID, shardCount int) int {
	if shardCount <= 1 {
		return 0
	}
	return int((uint64(guildID) >> 22) % uint64(shardCount))
}

// ManagerConfig configures a multi-shard Gateway Manager.
type ManagerConfig struct {
	Token              string
	Intents            bitfield.Intents
	REST               *rest.Client
	GatewayURL         string // Optional override; if empty, fetched via REST.GetGatewayBot.
	ShardCount         int    // 0 uses Discord's recommended shard count from /gateway/bot.
	ShardIDs           []int  // nil spawns shards 0..ShardCount-1.
	MaxConcurrency     int    // Optional override; 0 uses /gateway/bot or 1.
	Throttler          IdentifyThrottler
	Compression        CompressionMode
	DisableCompression bool
	SessionStore       SessionStore
	Logger             *slog.Logger
	Metrics            metrics.Recorder
	Handler            DispatchHandler // Must return quickly when HandlerQueueSize == 0 so heartbeats are not delayed.
	HandlerQueueSize   int             // Optional bounded per-shard async dispatch buffer; 0 runs Handler inline.
	InitialPresence    *types.GatewayPresenceUpdateData
	IdentifyWindow     time.Duration
	DialOptions        *websocket.DialOptions
	InitialJitterFunc  func(interval time.Duration) time.Duration
}

// Manager orchestrates one or more Discord Gateway Shards with shared Identify throttling
// and unified lifecycle control.
type Manager struct {
	config ManagerConfig
	store  SessionStore
	logger *slog.Logger

	startMu    sync.Mutex
	started    bool
	mu         sync.RWMutex
	shardCount int
	shards     map[int]*Shard
	shardOrder []*Shard
}

// NewManager constructs a Manager from cfg without opening WebSocket connections yet.
func NewManager(cfg ManagerConfig) *Manager {
	store := cfg.SessionStore
	if store == nil {
		store = NewMemorySessionStore()
	}
	logger := cfg.Logger
	if logger == nil {
		logger = slog.New(slog.DiscardHandler)
	}
	shardCount := 0
	if cfg.ShardCount > 0 {
		shardCount = cfg.ShardCount
	}
	return &Manager{
		config:     cfg,
		store:      store,
		logger:     logger,
		shardCount: shardCount,
		shards:     make(map[int]*Shard),
	}
}

// Start discovers Gateway routing (via REST.GetGatewayBot when needed), initializes
// the shared IdentifyThrottler, and connects all configured shards concurrently.
func (m *Manager) Start(ctx context.Context) error {
	m.startMu.Lock()
	if m.started {
		m.startMu.Unlock()
		return errors.New("gateway: manager already started")
	}
	m.started = true
	m.startMu.Unlock()

	startedOK := false
	defer func() {
		if !startedOK {
			m.startMu.Lock()
			m.started = false
			m.startMu.Unlock()
		}
	}()

	gatewayURL := m.config.GatewayURL
	shardCount := m.config.ShardCount
	maxConcurrency := m.config.MaxConcurrency
	if maxConcurrency <= 0 {
		maxConcurrency = 1
	}

	if gatewayURL == "" || shardCount <= 0 {
		if m.config.REST == nil {
			return errors.New("gateway: ManagerConfig requires either REST or both GatewayURL and ShardCount")
		}
		botInfo, err := m.config.REST.GetGatewayBot(ctx)
		if err != nil {
			return fmt.Errorf("gateway: fetch /gateway/bot: %w", err)
		}
		if gatewayURL == "" {
			gatewayURL = botInfo.URL
		}
		if shardCount <= 0 {
			shardCount = max(1, botInfo.Shards)
		}
		if botInfo.SessionStartLimit.MaxConcurrency > 0 && m.config.MaxConcurrency <= 0 {
			maxConcurrency = botInfo.SessionStartLimit.MaxConcurrency
		}
	}

	shardIDs := m.config.ShardIDs
	if len(shardIDs) == 0 {
		shardIDs = make([]int, shardCount)
		for i := range shardCount {
			shardIDs[i] = i
		}
	}

	throttler := m.config.Throttler
	if throttler == nil {
		throttler = NewMemoryIdentifyThrottler(maxConcurrency, m.config.IdentifyWindow)
	}

	m.mu.Lock()
	m.shardCount = shardCount
	m.shards = make(map[int]*Shard, len(shardIDs))
	m.shardOrder = make([]*Shard, 0, len(shardIDs))

	for _, id := range shardIDs {
		sh := NewShard(ShardConfig{
			Token:              m.config.Token,
			Intents:            m.config.Intents,
			ShardID:            id,
			ShardCount:         shardCount,
			GatewayURL:         gatewayURL,
			Compression:        m.config.Compression,
			DisableCompression: m.config.DisableCompression,
			SessionStore:       m.store,
			Throttler:          throttler,
			Logger:             m.logger,
			Metrics:            m.config.Metrics,
			Handler:            m.config.Handler,
			HandlerQueueSize:   m.config.HandlerQueueSize,
			InitialPresence:    m.config.InitialPresence,
			DialOptions:        m.config.DialOptions,
			InitialJitterFunc:  m.config.InitialJitterFunc,
		})
		m.shards[id] = sh
		m.shardOrder = append(m.shardOrder, sh)
	}
	shards := append([]*Shard(nil), m.shardOrder...)
	m.mu.Unlock()

	startCtx, startCancel := context.WithCancel(ctx)
	defer startCancel()

	errCh := make(chan error, len(shards))
	var wg sync.WaitGroup
	for _, sh := range shards {
		wg.Add(1)
		go func(shard *Shard) {
			defer wg.Done()
			if err := shard.Connect(startCtx); err != nil {
				errCh <- err
				startCancel()
			}
		}(sh)
	}
	wg.Wait()
	close(errCh)

	var errs []error
	for err := range errCh {
		errs = append(errs, err)
	}
	if len(errs) > 0 {
		_ = m.Close(context.Background())
		return errors.Join(errs...)
	}
	startedOK = true
	return nil
}

// Close permanently shuts down all managed shards.
func (m *Manager) Close(ctx context.Context) error {
	return m.shutdownAll(ctx, false)
}

// CloseResumable closes all managed shards with CloseCodeResuming (4200) so their sessions remain resumable.
func (m *Manager) CloseResumable(ctx context.Context) error {
	return m.shutdownAll(ctx, true)
}

func (m *Manager) shutdownAll(ctx context.Context, resumable bool) error {
	m.mu.RLock()
	shards := append([]*Shard(nil), m.shardOrder...)
	m.mu.RUnlock()

	var wg sync.WaitGroup
	errCh := make(chan error, len(shards))
	for _, sh := range shards {
		wg.Add(1)
		go func(shard *Shard) {
			defer wg.Done()
			var err error
			if resumable {
				err = shard.CloseResumable(ctx)
			} else {
				err = shard.Close(ctx)
			}
			if err != nil {
				errCh <- err
			}
		}(sh)
	}
	wg.Wait()
	close(errCh)

	var errs []error
	for err := range errCh {
		errs = append(errs, err)
	}
	return errors.Join(errs...)
}

// Shards returns a snapshot slice of all managed shards in spawn order.
func (m *Manager) Shards() []*Shard {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return append([]*Shard(nil), m.shardOrder...)
}

// Shard returns the Shard with the given ID if managed by this Manager.
func (m *Manager) Shard(id int) (*Shard, bool) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	sh, ok := m.shards[id]
	return sh, ok
}

// ShardForGuild returns the shard ID responsible for guildID.
func (m *Manager) ShardForGuild(guildID snowflake.ID) int {
	m.mu.RLock()
	count := m.shardCount
	m.mu.RUnlock()
	return ShardIDForGuild(guildID, count)
}

// SendToGuild sends a Gateway payload on the shard responsible for guildID.
func (m *Manager) SendToGuild(ctx context.Context, guildID snowflake.ID, op types.GatewayOpcode, data any) error {
	id := m.ShardForGuild(guildID)
	sh, ok := m.Shard(id)
	if !ok {
		return fmt.Errorf("gateway: shard %d for guild %s is not managed here", id, guildID)
	}
	return sh.Send(ctx, op, data)
}

// AverageLatency returns the mean heartbeat latency across all shards reporting non-zero latency.
func (m *Manager) AverageLatency() time.Duration {
	shards := m.Shards()
	var total time.Duration
	var count int
	for _, sh := range shards {
		if l := sh.Latency(); l > 0 {
			total += l
			count++
		}
	}
	if count == 0 {
		return 0
	}
	return total / time.Duration(count)
}

// UpdatePresence sends Gateway Opcode 3 (Presence Update) across all managed shards
// and persists the presence as the Manager's InitialPresence for re-IDENTIFY handshakes.
func (m *Manager) UpdatePresence(ctx context.Context, p types.GatewayPresenceUpdateData) error {
	cp := clonePresence(p)
	m.mu.Lock()
	m.config.InitialPresence = &cp
	shards := append([]*Shard(nil), m.shardOrder...)
	m.mu.Unlock()

	var errs []error
	for _, sh := range shards {
		if err := sh.UpdatePresence(ctx, cp); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

// UpdateShardPresence sends Gateway Opcode 3 on a single managed shard.
func (m *Manager) UpdateShardPresence(ctx context.Context, shardID int, p types.GatewayPresenceUpdateData) error {
	sh, ok := m.Shard(shardID)
	if !ok {
		return fmt.Errorf("gateway: shard %d is not managed here", shardID)
	}
	return sh.UpdatePresence(ctx, p)
}

// RequestGuildMembers routes Gateway Opcode 8 (Request Guild Members) to the shard
// responsible for req.GuildID.
func (m *Manager) RequestGuildMembers(ctx context.Context, req types.RequestGuildMembersData) error {
	return m.SendToGuild(ctx, req.GuildID, types.GatewayOpRequestGuildMembers, req)
}

// RequestSoundboardSounds routes Gateway Opcode 31 (Request Soundboard Sounds) per shard
// for the specified guildIDs.
func (m *Manager) RequestSoundboardSounds(ctx context.Context, guildIDs []snowflake.ID) error {
	if len(guildIDs) == 0 {
		return nil
	}
	grouped := make(map[int][]snowflake.ID)
	for _, gid := range guildIDs {
		sid := m.ShardForGuild(gid)
		grouped[sid] = append(grouped[sid], gid)
	}
	var errs []error
	for sid, ids := range grouped {
		sh, ok := m.Shard(sid)
		if !ok {
			errs = append(errs, fmt.Errorf("gateway: shard %d is not managed here", sid))
			continue
		}
		if err := sh.RequestSoundboardSounds(ctx, ids); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}
