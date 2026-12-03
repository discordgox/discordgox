package discord

import (
	"context"
	"encoding/json/jsontext"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"reflect"
	"runtime/debug"
	"sync"
	"sync/atomic"
	"time"

	"github.com/coder/websocket"
	"github.com/discordgox/discordgox/cache"
	"github.com/discordgox/discordgox/gateway"
	"github.com/discordgox/discordgox/metrics"
	"github.com/discordgox/discordgox/rest"
	"github.com/discordgox/discordgox/router"
	"github.com/discordgox/discordgox/snowflake"
	"github.com/discordgox/discordgox/types"
	"github.com/discordgox/discordgox/voice"
)

// ErrMissingToken indicates Connect/Start was called without a bot token.
var ErrMissingToken = errors.New("discord: bot token is required")

// ClientOption configures a Client constructed by New.
type ClientOption func(*clientOptions) error

type clientOptions struct {
	intents                 Intents
	shardCount              int
	shardIDs                []int
	compression             gateway.CompressionMode
	disableCompression      bool
	sessionStore            gateway.SessionStore
	identifyWindow          time.Duration
	dialOptions             *websocket.DialOptions
	initialJitterFunc       func(time.Duration) time.Duration
	gatewayURL              string
	cacheConfig             cache.Config
	sweeperConfig           *cache.SweeperConfig
	partials                Partials
	logger                  *slog.Logger
	metrics                 metrics.Recorder
	restOptions             []rest.ClientOption
	syncEvents              bool
	initialPresence         *types.GatewayPresenceUpdateData
	orderedChannelWorkers   int
	orderedChannelQueueSize int
	orderedChannelOverflow  OrderedChannelOverflow
	maxEventConcurrency     int
	gatewayHandlerQueueSize int
	onPanic                 func(event any, recovered any, stack []byte)
	identifyThrottler       gateway.IdentifyThrottler
	maxConcurrency          int
	applicationID           Snowflake
	readOnlyCache           bool
}

// WithIntents sets the Gateway intent bitfield sent during IDENTIFY.
func WithIntents(intents Intents) ClientOption {
	return func(o *clientOptions) error {
		o.intents = intents
		return nil
	}
}

// WithShardCount sets the total Gateway shard count; 0 lets /gateway/bot decide.
func WithShardCount(count int) ClientOption {
	return func(o *clientOptions) error {
		if count < 0 {
			return errors.New("discord: shard count cannot be negative")
		}
		o.shardCount = count
		return nil
	}
}

// WithShardIDs restricts which shard IDs this Client connects to.
func WithShardIDs(ids ...int) ClientOption {
	return func(o *clientOptions) error {
		o.shardIDs = append([]int(nil), ids...)
		return nil
	}
}

// WithCompression sets the Gateway transport compression mode.
func WithCompression(mode gateway.CompressionMode) ClientOption {
	return func(o *clientOptions) error {
		o.compression = mode
		return nil
	}
}

// WithDisableCompression disables Gateway transport compression when disable is true.
func WithDisableCompression(disable bool) ClientOption {
	return func(o *clientOptions) error {
		o.disableCompression = disable
		return nil
	}
}

// WithSessionStore sets the Gateway session store used to persist resume state.
func WithSessionStore(store gateway.SessionStore) ClientOption {
	return func(o *clientOptions) error {
		o.sessionStore = store
		return nil
	}
}

// WithGatewayURL overrides the Gateway WebSocket URL instead of querying /gateway/bot.
func WithGatewayURL(url string) ClientOption {
	return func(o *clientOptions) error {
		o.gatewayURL = url
		return nil
	}
}

// WithIdentifyWindow sets the minimum spacing between Gateway IDENTIFY payloads per bucket.
func WithIdentifyWindow(d time.Duration) ClientOption {
	return func(o *clientOptions) error {
		o.identifyWindow = d
		return nil
	}
}

// WithDialOptions sets WebSocket dial options for Gateway connections.
func WithDialOptions(opts *websocket.DialOptions) ClientOption {
	return func(o *clientOptions) error {
		o.dialOptions = opts
		return nil
	}
}

// WithInitialJitterFunc sets the startup jitter function applied before connecting shards.
func WithInitialJitterFunc(fn func(time.Duration) time.Duration) ClientOption {
	return func(o *clientOptions) error {
		o.initialJitterFunc = fn
		return nil
	}
}

// WithCacheConfig configures limits and retention policies for the StateCache.
func WithCacheConfig(cfg cache.Config) ClientOption {
	return func(o *clientOptions) error {
		o.cacheConfig = cfg
		return nil
	}
}

// WithSweeper enables periodic background eviction on the StateCache using cfg.
func WithSweeper(cfg cache.SweeperConfig) ClientOption {
	return func(o *clientOptions) error {
		cp := cfg
		o.sweeperConfig = &cp
		return nil
	}
}

// WithPartials enables partial entity dispatch when cache entries are absent.
func WithPartials(p Partials) ClientOption {
	return func(o *clientOptions) error {
		o.partials = p
		return nil
	}
}

// WithLogger sets the structured slog.Logger used across Client components.
func WithLogger(logger *slog.Logger) ClientOption {
	return func(o *clientOptions) error {
		o.logger = logger
		return nil
	}
}

// WithMetrics attaches a zero-dependency telemetry Recorder across REST, Gateway, and StateCache.
func WithMetrics(m metrics.Recorder) ClientOption {
	return func(o *clientOptions) error {
		o.metrics = m
		return nil
	}
}

// WithPanicHandler registers a recovery hook called when an event handler panics.
func WithPanicHandler(fn func(event any, recovered any, stack []byte)) ClientOption {
	return func(o *clientOptions) error {
		o.onPanic = fn
		return nil
	}
}

// WithIdentifyThrottler replaces the in-memory Identify throttler, for example
// with a Redis-backed implementation shared across processes.
func WithIdentifyThrottler(t gateway.IdentifyThrottler) ClientOption {
	return func(o *clientOptions) error {
		o.identifyThrottler = t
		return nil
	}
}

// WithMaxConcurrency overrides max_concurrency from /gateway/bot for Identify throttling.
func WithMaxConcurrency(n int) ClientOption {
	return func(o *clientOptions) error {
		if n < 0 {
			return fmt.Errorf("discord: max concurrency must be >= 0, got %d", n)
		}
		o.maxConcurrency = n
		return nil
	}
}

// WithApplicationID sets the application ID before READY, for clients that never
// open a Gateway connection (HTTP interactions or broker consumers).
func WithApplicationID(id Snowflake) ClientOption {
	return func(o *clientOptions) error {
		o.applicationID = id
		return nil
	}
}

// WithReadOnlyCache stops the Client from applying Gateway events to the StateCache.
// Use it when another process owns the cache and this one only consumes events.
func WithReadOnlyCache(readOnly bool) ClientOption {
	return func(o *clientOptions) error {
		o.readOnlyCache = readOnly
		return nil
	}
}

// WithRESTOptions passes options through to the underlying rest.Client.
func WithRESTOptions(opts ...rest.ClientOption) ClientOption {
	return func(o *clientOptions) error {
		o.restOptions = append(o.restOptions, opts...)
		return nil
	}
}

// WithSyncEvents disables asynchronous goroutine dispatch for event handlers.
// Intended mainly for deterministic tests; keep off in production so handlers
// calling AwaitComponent/AwaitMessage never block the Gateway shard read loop.
func WithSyncEvents(sync bool) ClientOption {
	return func(o *clientOptions) error {
		o.syncEvents = sync
		return nil
	}
}

// WithOrderedChannelEvents routes channel-scoped events (messages, reactions, polls,
// channel lifecycle, typing) through a fixed pool of worker goroutines partitioned by
// ChannelID so handlers for the same channel execute strictly in FIFO Gateway order.
func WithOrderedChannelEvents(workers int) ClientOption {
	return func(o *clientOptions) error {
		if workers < 0 {
			return errors.New("discord: ordered channel workers cannot be negative")
		}
		o.orderedChannelWorkers = workers
		return nil
	}
}

// WithOrderedChannelQueueSize configures the per-worker channel queue buffer size
// when WithOrderedChannelEvents is enabled (defaults to 256).
func WithOrderedChannelQueueSize(size int) ClientOption {
	return func(o *clientOptions) error {
		if size <= 0 {
			return errors.New("discord: ordered channel queue size must be positive")
		}
		o.orderedChannelQueueSize = size
		return nil
	}
}

// WithOrderedChannelOverflow configures overflow behavior when an ordered channel queue fills up
// (OrderedOverflowAsync by default so slow channel handlers never block the Gateway shard loop).
func WithOrderedChannelOverflow(policy OrderedChannelOverflow) ClientOption {
	return func(o *clientOptions) error {
		o.orderedChannelOverflow = policy
		return nil
	}
}

// WithMaxEventConcurrency limits concurrent asynchronous non-ordered event handler
// goroutines to n (0 means unbounded). When combined with
// WithOrderedChannelOverflow(OrderedOverflowDrop), excess dispatches are dropped
// with a warning instead of applying backpressure.
func WithMaxEventConcurrency(n int) ClientOption {
	return func(o *clientOptions) error {
		if n < 0 {
			return errors.New("discord: max event concurrency cannot be negative")
		}
		o.maxEventConcurrency = n
		return nil
	}
}

// WithGatewayHandlerQueueSize configures the per-shard bounded asynchronous Gateway
// dispatch queue size (0 runs HandleGatewayDispatch inline on the shard reader).
func WithGatewayHandlerQueueSize(size int) ClientOption {
	return func(o *clientOptions) error {
		if size < 0 {
			return fmt.Errorf("discord: gateway handler queue size cannot be negative, got %d", size)
		}
		o.gatewayHandlerQueueSize = size
		return nil
	}
}

// Client is the top-level Discord orchestrator combining REST, multi-shard Gateway,
// StateCache, Sweeper, Partials, Managers, and typed Event/Collector subscriptions.
type Client struct {
	REST     *rest.Client
	Gateway  *gateway.Manager
	State    *cache.StateCache
	Sweeper  *cache.Sweeper
	Partials Partials
	Logger   *slog.Logger

	Guilds   *GuildManager
	Channels *ChannelManager
	Users    *UserManager
	Messages *MessageManager

	token         string
	shardCount    int
	syncEvents    bool
	readOnlyCache bool
	onPanic       func(event any, recovered any, stack []byte)

	handlerMu       sync.Mutex
	handlers        map[reflect.Type][]*handlerEntry
	handlerSnapshot atomic.Pointer[map[reflect.Type][]*handlerEntry]
	nextHandlerID   atomic.Uint64
	eventSem        chan struct{}
	eventOverflow   OrderedChannelOverflow

	sweepMu     sync.Mutex
	sweepCancel context.CancelFunc
	sweepWG     sync.WaitGroup

	routerOnce sync.Once
	router     *Router

	voiceMu           sync.Mutex
	voiceConns        map[Snowflake]*voice.Connection
	voiceJoining      map[Snowflake]int
	voiceJoins        map[Snowflake]*activeVoiceJoin
	nextVoiceJoinID   uint64
	voiceClosing      bool
	voiceHandlersOnce sync.Once

	chunkMu        sync.Mutex
	chunkWaiters   map[string]*memberChunkWaiter
	nextChunkNonce atomic.Uint64

	eventPool *channelEventPool
}

// New initializes a Client with its REST client, StateCache, Gateway Manager, and Managers.
func New(token string, opts ...ClientOption) (*Client, error) {
	cfg := clientOptions{
		cacheConfig: cache.DefaultConfig(),
		logger:      slog.New(slog.DiscardHandler),
	}
	for _, opt := range opts {
		if opt == nil {
			continue
		}
		if err := opt(&cfg); err != nil {
			return nil, err
		}
	}
	if cfg.logger == nil {
		cfg.logger = slog.New(slog.DiscardHandler)
	}

	restOpts := append([]rest.ClientOption{rest.WithLogger(cfg.logger)}, cfg.restOptions...)
	if cfg.metrics != nil {
		restOpts = append(restOpts, rest.WithMetrics(cfg.metrics))
		if cfg.cacheConfig.Metrics == nil {
			cfg.cacheConfig.Metrics = cfg.metrics
		}
	}
	restClient := rest.New(token, restOpts...)
	state := cache.NewStateCache(cfg.cacheConfig)

	if cfg.applicationID != 0 {
		state.SelfApplicationID.Store(uint64(cfg.applicationID))
	}

	c := &Client{
		REST:          restClient,
		State:         state,
		Partials:      cfg.partials,
		Logger:        cfg.logger,
		token:         token,
		shardCount:    cfg.shardCount,
		syncEvents:    cfg.syncEvents,
		readOnlyCache: cfg.readOnlyCache,
		onPanic:       cfg.onPanic,
		handlers:      make(map[reflect.Type][]*handlerEntry),
		eventOverflow: cfg.orderedChannelOverflow,
		voiceConns:    make(map[Snowflake]*voice.Connection),
		voiceJoining:  make(map[Snowflake]int),
		voiceJoins:    make(map[Snowflake]*activeVoiceJoin),
		chunkWaiters:  make(map[string]*memberChunkWaiter),
		eventPool:     newChannelEventPool(cfg.orderedChannelWorkers, cfg.orderedChannelQueueSize, cfg.orderedChannelOverflow, cfg.logger),
	}
	emptyHandlers := make(map[reflect.Type][]*handlerEntry)
	c.handlerSnapshot.Store(&emptyHandlers)
	if cfg.maxEventConcurrency > 0 {
		c.eventSem = make(chan struct{}, cfg.maxEventConcurrency)
	}

	if cfg.sweeperConfig != nil {
		c.Sweeper = cache.NewSweeper(state, *cfg.sweeperConfig)
	}

	c.Guilds = &GuildManager{c: c}
	c.Channels = &ChannelManager{c: c}
	c.Users = &UserManager{c: c}
	c.Messages = &MessageManager{c: c}

	c.Gateway = gateway.NewManager(gateway.ManagerConfig{
		Token:              token,
		Intents:            cfg.intents,
		REST:               restClient,
		GatewayURL:         cfg.gatewayURL,
		ShardCount:         cfg.shardCount,
		ShardIDs:           cfg.shardIDs,
		MaxConcurrency:     cfg.maxConcurrency,
		Throttler:          cfg.identifyThrottler,
		Compression:        cfg.compression,
		DisableCompression: cfg.disableCompression,
		SessionStore:       cfg.sessionStore,
		Logger:             cfg.logger,
		Metrics:            cfg.metrics,
		Handler:            c.handleGatewayDispatch,
		HandlerQueueSize:   cfg.gatewayHandlerQueueSize,
		InitialPresence:    cfg.initialPresence,
		IdentifyWindow:     cfg.identifyWindow,
		DialOptions:        cfg.dialOptions,
		InitialJitterFunc:  cfg.initialJitterFunc,
	})

	return c, nil
}

// Connect starts the optional background cache Sweeper and connects all configured
// Gateway shards, returning once initial handshakes complete.
func (c *Client) Connect(ctx context.Context) error {
	if c.token == "" {
		return ErrMissingToken
	}

	if c.Sweeper != nil || c.REST != nil {
		c.sweepMu.Lock()
		if c.sweepCancel != nil {
			c.sweepCancel()
			c.sweepMu.Unlock()
			c.sweepWG.Wait()
			c.sweepMu.Lock()
		}
		sweepCtx, cancel := context.WithCancel(context.Background())
		c.sweepCancel = cancel
		if c.Sweeper != nil {
			c.sweepWG.Add(1)
			go func() {
				defer c.sweepWG.Done()
				c.Sweeper.Start(sweepCtx)
			}()
		}
		if c.REST != nil && c.REST.Limiter() != nil {
			c.sweepWG.Add(1)
			go func() {
				defer c.sweepWG.Done()
				c.sweepRateLimiterLoop(sweepCtx, 5*time.Minute, 15*time.Minute)
			}()
		}
		c.sweepMu.Unlock()
	}

	if err := c.Gateway.Start(ctx); err != nil {
		c.stopSweeper()
		return err
	}
	return nil
}

// Start connects to Discord Gateway and blocks until ctx is canceled (or a shard
// terminates with a fatal Gateway error), then calls Close.
func (c *Client) Start(ctx context.Context) error {
	if err := c.Connect(ctx); err != nil {
		return err
	}

	shards := c.Gateway.Shards()
	exitCh := make(chan error, len(shards))
	for _, sh := range shards {
		go func(s *gateway.Shard) {
			select {
			case <-s.Done():
				exitCh <- s.Err()
			case <-ctx.Done():
			}
		}(sh)
	}

	select {
	case <-ctx.Done():
		return c.Close(context.Background())
	case err := <-exitCh:
		if err == nil {
			// A shard stopped without a fatal error: Close was called externally.
			return nil
		}
		_ = c.Close(context.Background())
		return err
	}
}

// CloseResumable stops the Client like Close but leaves Gateway sessions resumable
// in the SessionStore so a restarted process can RESUME instead of re-IDENTIFY.
func (c *Client) CloseResumable(ctx context.Context) error {
	c.stopSweeper()
	c.closeAllVoice(ctx)
	var err error
	if c.Gateway != nil {
		err = c.Gateway.CloseResumable(ctx)
	}
	if c.eventPool != nil {
		c.eventPool.Close()
	}
	return err
}

// HandleRawDispatch feeds a Gateway DISPATCH payload received from outside the
// built-in Gateway (for example a message broker) through the normal cache and
// event pipeline.
func (c *Client) HandleRawDispatch(ctx context.Context, shardID int, eventType string, data jsontext.Value) {
	c.handleGatewayDispatch(ctx, shardID, eventType, data)
}

func (c *Client) sweepRateLimiterLoop(ctx context.Context, interval, maxIdle time.Duration) {
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ticker.C:
			if c.REST != nil && c.REST.Limiter() != nil {
				c.REST.Limiter().Sweep(maxIdle)
			}
		case <-ctx.Done():
			return
		}
	}
}

func (c *Client) stopSweeper() {
	c.sweepMu.Lock()
	if c.sweepCancel != nil {
		c.sweepCancel()
		c.sweepCancel = nil
	}
	c.sweepMu.Unlock()
	c.sweepWG.Wait()
}

// Close shuts down the background cache Sweeper, voice connections, all Gateway shards,
// and any ordered channel event workers.
func (c *Client) Close(ctx context.Context) error {
	c.stopSweeper()
	c.closeAllVoice(ctx)
	var err error
	if c.Gateway != nil {
		err = c.Gateway.Close(ctx)
	}
	if c.eventPool != nil {
		c.eventPool.Close()
	}
	return err
}

// SelfUser returns the authenticated bot User populated during READY.
func (c *Client) SelfUser() (*User, bool) {
	if c == nil || c.State == nil {
		return nil, false
	}
	id := snowflake.ID(c.State.SelfUserID.Load())
	if id == 0 {
		return nil, false
	}
	u, ok, err := c.State.Users.Get(context.Background(), id)
	if err != nil || !ok {
		return nil, false
	}
	return c.wrapUser(u, false), true
}

// ApplicationID returns the bot's Discord Application ID populated from Gateway READY
// (or 0 if the client has not received READY yet).
func (c *Client) ApplicationID() Snowflake {
	if c == nil || c.State == nil {
		return 0
	}
	return snowflake.ID(c.State.SelfApplicationID.Load())
}

// Ping returns the average heartbeat latency across active Gateway shards.
func (c *Client) Ping() time.Duration {
	if c == nil || c.Gateway == nil {
		return 0
	}
	return c.Gateway.AverageLatency()
}

func (c *Client) recoverHandler(ev any) {
	rec := recover()
	if rec == nil {
		return
	}
	stack := debug.Stack()
	if c != nil && c.onPanic != nil {
		c.onPanic(ev, rec, stack)
		return
	}
	if c != nil && c.Logger != nil {
		c.Logger.Error("event handler panicked", "event", fmt.Sprintf("%T", ev), "panic", rec, "stack", string(stack))
	}
}

// Router returns the Client's lazily initialized parametric interaction Router,
// automatically binding it to Gateway INTERACTION_CREATE events with default panic recovery.
func (c *Client) Router() *Router {
	c.routerOnce.Do(func() {
		c.router = NewRouter(c)
		c.router.Use(RecoverMiddleware(c.Logger))
		c.OnInteractionCreate(func(i *Interaction) {
			// Webhook interactions dispatch synchronously inside WebhookHandler while
			// the HTTP response window is open.
			if i == nil || i.callbackHook != nil {
				return
			}
			_, _ = c.router.Dispatch(context.Background(), i)
		})
	})
	return c.router
}

// WebhookHandler constructs an http.Handler verifying Discord's Ed25519 request
// signatures, answering PING challenges automatically, and dispatching incoming
// HTTP Webhook interactions through Client.Router() and Interaction listeners.
func (c *Client) WebhookHandler(publicKeyHex string, opts ...router.WebhookOption) (http.Handler, error) {
	baseOpts := make([]router.WebhookOption, 0, 1+len(opts))
	baseOpts = append(baseOpts, router.WithLogger(c.Logger))
	baseOpts = append(baseOpts, opts...)

	r := c.Router()
	return router.NewWebhookHandler(publicKeyHex, func(ctx context.Context, data types.InteractionData, resp *router.WebhookResponder) error {
		c.cacheInteractionEntities(ctx, data)
		wrapped := c.wrapInteraction(data, 0)
		wrapped.callbackHook = func(_ context.Context, cb types.InteractionCallbackResponse, files []rest.File, withResponse bool) (*types.MessageData, error) {
			return nil, resp.WriteCallback(cb, files, withResponse)
		}

		// Notify collectors and non-router OnInteractionCreate listeners.
		emit(c, wrapped)

		_, err := r.Dispatch(ctx, wrapped)
		return err
	}, baseOpts...)
}
