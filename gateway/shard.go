package gateway

import (
	"context"
	"encoding/json/jsontext"
	jsonv2 "encoding/json/v2"
	"errors"
	"fmt"
	"log/slog"
	"math/rand/v2"
	"net/url"
	"runtime"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/coder/websocket"
	"github.com/discordgox/discordgox/bitfield"
	"github.com/discordgox/discordgox/metrics"
	"github.com/discordgox/discordgox/option"
	"github.com/discordgox/discordgox/snowflake"
	"github.com/discordgox/discordgox/types"
)

// CloseCodeResuming is a non-1000 WebSocket close code used when disconnecting
// with the intent to RESUME the Gateway session.
const CloseCodeResuming websocket.StatusCode = 4200

const maxShardSendsPerMinute = 115

// ShardStatus represents the lifecycle state of a single Gateway shard.
type ShardStatus uint32

const (
	// StatusIdle indicates the shard has been constructed but not started.
	StatusIdle ShardStatus = iota
	// StatusConnecting indicates the shard is dialing the Gateway WebSocket.
	StatusConnecting
	// StatusIdentifying indicates the shard is sending Opcode 2 Identify.
	StatusIdentifying
	// StatusResuming indicates the shard is sending Opcode 6 Resume.
	StatusResuming
	// StatusReady indicates the shard completed READY or RESUMED and is receiving events.
	StatusReady
	// StatusReconnecting indicates the shard disconnected and is waiting before reconnecting.
	StatusReconnecting
	// StatusClosed indicates the shard loop has stopped permanently.
	StatusClosed
)

// String returns the lowercase name of the ShardStatus value.
func (s ShardStatus) String() string {
	switch s {
	case StatusIdle:
		return "idle"
	case StatusConnecting:
		return "connecting"
	case StatusIdentifying:
		return "identifying"
	case StatusResuming:
		return "resuming"
	case StatusReady:
		return "ready"
	case StatusReconnecting:
		return "reconnecting"
	case StatusClosed:
		return "closed"
	default:
		return "unknown"
	}
}

// FatalGatewayError indicates Discord closed the Gateway with a non-recoverable close code.
type FatalGatewayError struct {
	ShardID int
	Code    types.GatewayCloseCode
	Reason  string
}

// Error returns a formatted error message with the shard ID, close code, and reason.
func (e *FatalGatewayError) Error() string {
	return fmt.Sprintf("gateway shard %d fatal close code %d: %s", e.ShardID, e.Code, e.Reason)
}

// DispatchHandler is invoked sequentially for each Opcode 0 DISPATCH event on a shard.
type DispatchHandler func(ctx context.Context, shardID int, eventType string, data jsontext.Value)

// ShardConfig configures a single Gateway WebSocket Shard.
type ShardConfig struct {
	Token              string
	Intents            bitfield.Intents
	ShardID            int
	ShardCount         int
	GatewayURL         string
	Compression        CompressionMode
	DisableCompression bool
	SessionStore       SessionStore
	Throttler          IdentifyThrottler
	Logger             *slog.Logger
	Metrics            metrics.Recorder
	// Handler is invoked for each DISPATCH frame. When HandlerQueueSize == 0 it runs inline
	// on the shard reader goroutine and must return quickly to avoid delaying HeartbeatACKs.
	Handler DispatchHandler
	// HandlerQueueSize sets an optional bounded per-shard async dispatch buffer (0 runs
	// Handler inline). When > 0, buffered dispatches run sequentially on a worker goroutine
	// using context.WithoutCancel(parentCtx) so queued events drain before flushSession
	// runs on disconnect or Close; handlers must not block indefinitely waiting on ctx.Done().
	HandlerQueueSize int
	LargeThreshold   int
	InitialPresence  *types.GatewayPresenceUpdateData
	DialOptions      *websocket.DialOptions

	// Optional timing overrides (useful for deterministic testing).
	InitialJitterFunc func(interval time.Duration) time.Duration
	BackoffBase       time.Duration
	BackoffMax        time.Duration
	HandshakeTimeout  time.Duration
}

// Shard manages a single Discord Gateway WebSocket connection, heartbeat, compression,
// send rate limiting, and automatic RESUME / Re-Identify recovery.
type Shard struct {
	config      ShardConfig
	compression CompressionMode
	store       SessionStore
	throttler   IdentifyThrottler
	logger      *slog.Logger

	status                atomic.Uint32
	seq                   atomic.Int64
	latencyMu             sync.Mutex
	heartbeatSent         time.Time
	latencyNano           atomic.Int64
	awaitingAck           atomic.Bool
	closing               atomic.Bool
	discardSessionOnClose atomic.Bool

	sessionMu     sync.Mutex
	cachedSession *SessionInfo
	sessionDirty  bool

	startMu   sync.Mutex
	runCancel context.CancelFunc
	readyOnce sync.Once
	readyCh   chan struct{}
	doneOnce  sync.Once
	done      chan struct{}

	errMu    sync.RWMutex
	fatalErr error

	connMu sync.RWMutex
	conn   *websocket.Conn

	writeMu     sync.Mutex
	sendMu      sync.Mutex
	sendRing    [maxShardSendsPerMinute]time.Time
	sendHead    int
	sendLen     int
	nowFunc     func() time.Time
	sleepBudget func(context.Context, time.Duration) error

	presenceMu      sync.RWMutex
	currentPresence *types.GatewayPresenceUpdateData
}

// NewShard constructs a Shard from cfg without connecting yet.
func NewShard(cfg ShardConfig) *Shard {
	if cfg.ShardCount <= 0 {
		cfg.ShardCount = 1
	}
	cfg.Token = strings.TrimSpace(strings.TrimPrefix(cfg.Token, "Bot "))

	comp := cfg.Compression
	if cfg.DisableCompression {
		comp = CompressionNone
	} else if comp == "" {
		comp = CompressionZstdStream
	}

	store := cfg.SessionStore
	if store == nil {
		store = NewMemorySessionStore()
	}
	throttler := cfg.Throttler
	if throttler == nil {
		throttler = NewMemoryIdentifyThrottler(1, 5*time.Second)
	}
	logger := cfg.Logger
	if logger == nil {
		logger = slog.New(slog.DiscardHandler)
	}
	if cfg.BackoffBase <= 0 {
		cfg.BackoffBase = 500 * time.Millisecond
	}
	if cfg.BackoffMax <= 0 {
		cfg.BackoffMax = 30 * time.Second
	}
	if cfg.HandshakeTimeout <= 0 {
		cfg.HandshakeTimeout = 15 * time.Second
	}
	if cfg.InitialJitterFunc == nil {
		cfg.InitialJitterFunc = func(interval time.Duration) time.Duration {
			if interval <= 0 {
				return 0
			}
			return time.Duration(rand.Float64() * float64(interval))
		}
	}

	var initPresence *types.GatewayPresenceUpdateData
	if cfg.InitialPresence != nil {
		cp := clonePresence(*cfg.InitialPresence)
		initPresence = &cp
	}

	return &Shard{
		config:          cfg,
		compression:     comp,
		store:           store,
		throttler:       throttler,
		logger:          logger,
		readyCh:         make(chan struct{}),
		done:            make(chan struct{}),
		currentPresence: initPresence,
		nowFunc:         time.Now,
		sleepBudget:     defaultSleepBudget,
	}
}

func defaultSleepBudget(ctx context.Context, d time.Duration) error {
	timer := time.NewTimer(d)
	select {
	case <-timer.C:
		return nil
	case <-ctx.Done():
		timer.Stop()
		return ctx.Err()
	}
}

func (s *Shard) now() time.Time {
	if s.nowFunc != nil {
		return s.nowFunc()
	}
	return time.Now()
}

// ID returns the shard's zero-based index.
func (s *Shard) ID() int { return s.config.ShardID }

// Status returns the shard's current lifecycle state.
func (s *Shard) Status() ShardStatus { return ShardStatus(s.status.Load()) }

// Sequence returns the latest Gateway dispatch sequence number observed by the shard.
func (s *Shard) Sequence() int64 { return s.seq.Load() }

// Done returns a channel that closes when the shard loop terminates.
func (s *Shard) Done() <-chan struct{} { return s.done }

// Err returns any fatal Gateway error that terminated the shard loop.
func (s *Shard) Err() error {
	s.errMu.RLock()
	defer s.errMu.RUnlock()
	return s.fatalErr
}

// Latency returns the duration between the most recent scheduled Heartbeat send
// and its HeartbeatACK, or 0 if no ACK has completed yet.
func (s *Shard) Latency() time.Duration {
	n := s.latencyNano.Load()
	if n <= 0 {
		return 0
	}
	return time.Duration(n)
}

// Connect starts the shard connection loop in the background and waits until the
// shard completes its initial READY or RESUMED handshake (or ctx / fatal error aborts).
func (s *Shard) Connect(ctx context.Context) error {
	if s.config.GatewayURL == "" {
		return errors.New("gateway: GatewayURL is required")
	}

	s.startMu.Lock()
	if s.closing.Load() {
		s.startMu.Unlock()
		return errors.New("gateway: shard is closed")
	}
	if s.runCancel != nil {
		s.startMu.Unlock()
		return errors.New("gateway: shard already started")
	}
	runCtx, cancel := context.WithCancel(context.Background())
	s.runCancel = cancel
	s.startMu.Unlock()

	go s.runLoop(runCtx)

	select {
	case <-s.readyCh:
		return nil
	case <-s.done:
		if err := s.Err(); err != nil {
			return err
		}
		return errors.New("gateway: shard stopped before becoming ready")
	case <-ctx.Done():
		_ = s.Close(context.Background())
		return ctx.Err()
	}
}

// Close permanently shuts down the shard with WebSocket close code 1000 (invalidating the session).
func (s *Shard) Close(ctx context.Context) error {
	return s.shutdown(ctx, websocket.StatusNormalClosure, "client shutdown", true)
}

// CloseResumable closes the shard using CloseCodeResuming (4200) so the session
// remains resumable on next startup when backed by a persistent SessionStore.
func (s *Shard) CloseResumable(ctx context.Context) error {
	return s.shutdown(ctx, CloseCodeResuming, "resumable shutdown", false)
}

func (s *Shard) closeDone() {
	s.doneOnce.Do(func() {
		close(s.done)
	})
}

func (s *Shard) shutdown(ctx context.Context, code websocket.StatusCode, reason string, clearSession bool) error {
	s.closing.Store(true)
	if clearSession {
		s.discardSessionOnClose.Store(true)
	}

	s.startMu.Lock()
	cancel := s.runCancel
	s.startMu.Unlock()

	if conn := s.currentConn(); conn != nil {
		_ = conn.Close(code, reason)
	}

	if cancel != nil {
		cancel()
	} else {
		// Never started; ensure done channel is closed.
		s.closeDone()
	}

	select {
	case <-s.done:
		if clearSession {
			_ = s.clearSession(ctx)
		} else {
			_ = s.flushSession(ctx)
		}
		return nil
	case <-ctx.Done():
		if clearSession {
			_ = s.clearSession(context.Background())
		} else {
			_ = s.flushSession(context.Background())
		}
		return ctx.Err()
	}
}

// Send transmits an outgoing Gateway payload, enforcing Discord's 115/60s rate limit
// for non-priority opcodes while allowing Heartbeat, Identify, and Resume immediately.
func (s *Shard) Send(ctx context.Context, op types.GatewayOpcode, data any) error {
	conn := s.currentConn()
	if conn == nil {
		return errors.New("gateway: shard is not connected")
	}

	isPriority := op == types.GatewayOpHeartbeat || op == types.GatewayOpIdentify || op == types.GatewayOpResume
	if !isPriority {
		if err := s.waitSendBudget(ctx); err != nil {
			return err
		}
		conn = s.currentConn()
		if conn == nil {
			return errors.New("gateway: shard is not connected")
		}
	}

	return s.writePayload(ctx, conn, op, data)
}

func (s *Shard) waitSendBudget(ctx context.Context) error {
	const window = time.Minute
	sleep := s.sleepBudget
	if sleep == nil {
		sleep = defaultSleepBudget
	}
	for {
		s.sendMu.Lock()
		now := s.now()
		for s.sendLen > 0 {
			oldest := s.sendRing[s.sendHead]
			if now.Sub(oldest) < window {
				break
			}
			s.sendHead = (s.sendHead + 1) % maxShardSendsPerMinute
			s.sendLen--
		}
		if s.sendLen < maxShardSendsPerMinute {
			tail := (s.sendHead + s.sendLen) % maxShardSendsPerMinute
			s.sendRing[tail] = now
			s.sendLen++
			s.sendMu.Unlock()
			return nil
		}
		wait := window - now.Sub(s.sendRing[s.sendHead])
		s.sendMu.Unlock()

		if wait <= 0 {
			continue
		}
		if err := sleep(ctx, wait); err != nil {
			return err
		}
	}
}

func (s *Shard) writePayload(ctx context.Context, conn *websocket.Conn, op types.GatewayOpcode, data any) error {
	var rawData jsontext.Value
	if data != nil {
		b, err := jsonv2.Marshal(data)
		if err != nil {
			return fmt.Errorf("gateway: marshal op %d payload: %w", op, err)
		}
		rawData = b
	} else {
		rawData = jsontext.Value("null")
	}

	envelope := struct {
		Op types.GatewayOpcode `json:"op"`
		D  jsontext.Value      `json:"d"`
	}{
		Op: op,
		D:  rawData,
	}

	encoded, err := jsonv2.Marshal(envelope)
	if err != nil {
		return fmt.Errorf("gateway: marshal op %d envelope: %w", op, err)
	}

	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	return conn.Write(ctx, websocket.MessageText, encoded)
}

type connResult struct {
	wasReady   bool
	minBackoff time.Duration
	fatalErr   error
	err        error
}

type queuedDispatch struct {
	typ       string
	data      jsontext.Value
	markReady bool
}

func (s *Shard) runLoop(ctx context.Context) {
	defer s.closeDone()

	attempt := 0
	for {
		if ctx.Err() != nil || s.closing.Load() {
			s.status.Store(uint32(StatusClosed))
			return
		}

		res := s.runConnection(ctx)
		if res.fatalErr != nil {
			s.setFatalErr(res.fatalErr)
			s.status.Store(uint32(StatusClosed))
			s.logger.Error("gateway shard fatal close", "shard", s.config.ShardID, "err", res.fatalErr)
			return
		}
		if ctx.Err() != nil || s.closing.Load() {
			s.status.Store(uint32(StatusClosed))
			return
		}

		if res.wasReady {
			attempt = 0
		} else {
			attempt++
		}

		backoff := s.config.BackoffBase << min(attempt, 10)
		if backoff > s.config.BackoffMax {
			backoff = s.config.BackoffMax
		}
		if res.minBackoff > backoff {
			backoff = res.minBackoff
		}
		s.status.Store(uint32(StatusReconnecting))
		s.logger.Warn("gateway shard reconnecting", "shard", s.config.ShardID, "backoff", backoff, "err", res.err)

		timer := time.NewTimer(backoff)
		select {
		case <-timer.C:
		case <-ctx.Done():
			timer.Stop()
			s.status.Store(uint32(StatusClosed))
			return
		}
	}
}

func (s *Shard) runConnection(parentCtx context.Context) connResult {
	var wg sync.WaitGroup
	defer wg.Wait()

	connCtx, connCancel := context.WithCancel(parentCtx)
	defer connCancel()

	sess := s.loadSession(connCtx)
	canResume := sess != nil && sess.SessionID != "" && sess.ResumeURL != ""
	if canResume && sess.ShardCount > 0 && sess.ShardCount != s.config.ShardCount {
		s.logger.Warn("discarding stored session with mismatched ShardCount",
			"shard", s.config.ShardID,
			"session_shard_count", sess.ShardCount,
			"configured_shard_count", s.config.ShardCount,
		)
		_ = s.clearSession(context.Background())
		canResume = false
	}
	if canResume {
		if valErr := validateResumeURL(s.config.GatewayURL, sess.ResumeURL); valErr != nil {
			s.logger.Warn("discarding invalid resume_gateway_url, falling back to primary gateway URL", "shard", s.config.ShardID, "err", valErr)
			_ = s.clearSession(context.Background())
			canResume = false
		}
	}

	if !canResume {
		s.status.Store(uint32(StatusIdentifying))
		if err := s.throttler.WaitForIdentify(connCtx, s.config.ShardID); err != nil {
			return connResult{err: fmt.Errorf("identify throttle: %w", err)}
		}
	}

	baseURL := s.config.GatewayURL
	if canResume {
		baseURL = sess.ResumeURL
	}
	dialURL, err := s.buildGatewayURL(baseURL)
	if err != nil {
		return connResult{err: err}
	}

	s.status.Store(uint32(StatusConnecting))
	dialCtx, dialCancel := context.WithTimeout(connCtx, s.config.HandshakeTimeout)
	conn, _, err := websocket.Dial(dialCtx, dialURL, s.config.DialOptions)
	dialCancel()
	if err != nil {
		// If ResumeURL itself failed to connect, discard resume URL so next attempt uses primary GatewayURL.
		if canResume {
			_ = s.clearSession(context.Background())
		}
		return connResult{err: err}
	}

	s.setConn(conn)
	defer s.clearConn(conn, CloseCodeResuming, "reconnect")
	defer func() {
		if !s.discardSessionOnClose.Load() {
			_ = s.flushSession(context.Background())
		}
	}()

	pr := newPayloadReader(conn, s.compression)
	defer func() { _ = pr.Close() }()

	// First frame from Discord Gateway must be Op 10 Hello.
	helloCtx, helloCancel := context.WithTimeout(connCtx, s.config.HandshakeTimeout)
	helloPayload, err := pr.Next(helloCtx)
	helloCancel()
	if err != nil {
		return connResult{err: fmt.Errorf("read hello: %w", err)}
	}
	if helloPayload.Op != types.GatewayOpHello {
		return connResult{err: fmt.Errorf("expected Op 10 Hello, got Op %d", helloPayload.Op)}
	}

	var hello types.GatewayHelloData
	if err := jsonv2.Unmarshal(helloPayload.Data, &hello); err != nil {
		return connResult{err: fmt.Errorf("decode hello: %w", err)}
	}
	interval := time.Duration(hello.HeartbeatInterval) * time.Millisecond
	if interval <= 0 {
		interval = 41250 * time.Millisecond
	}

	s.awaitingAck.Store(false)
	s.latencyMu.Lock()
	s.heartbeatSent = time.Time{}
	s.latencyMu.Unlock()
	wg.Add(1)
	go func() {
		defer wg.Done()
		s.heartbeatLoop(connCtx, conn, interval)
	}()

	var (
		dispatchCh chan queuedDispatch
		handlerWG  sync.WaitGroup
	)
	if s.config.Handler != nil && s.config.HandlerQueueSize > 0 {
		dispatchCh = make(chan queuedDispatch, s.config.HandlerQueueSize)
		handlerCtx := context.WithoutCancel(parentCtx)
		handlerWG.Add(1)
		go func() {
			defer handlerWG.Done()
			for item := range dispatchCh {
				start := time.Now()
				s.config.Handler(handlerCtx, s.config.ShardID, item.typ, item.data)
				if s.config.Metrics != nil {
					s.config.Metrics.OnGatewayEvent(s.config.ShardID, item.typ, time.Since(start))
				}
				if item.markReady {
					s.markReady()
				}
			}
		}()
		// Registered after flushSession (LIFO) so buffered dispatches finish
		// before session state is persisted on reconnect or resumable shutdown.
		defer func() {
			close(dispatchCh)
			handlerWG.Wait()
		}()
	}

	if canResume {
		s.status.Store(uint32(StatusResuming))
		s.seq.Store(sess.Sequence)
		resume := types.ResumeData{
			Token:     s.config.Token,
			SessionID: sess.SessionID,
			Seq:       sess.Sequence,
		}
		if err := s.writePayload(connCtx, conn, types.GatewayOpResume, resume); err != nil {
			return connResult{err: fmt.Errorf("send resume: %w", err)}
		}
	} else {
		s.status.Store(uint32(StatusIdentifying))
		ident := types.IdentifyData{
			Token:   s.config.Token,
			Intents: s.config.Intents,
			Properties: types.IdentifyProperties{
				OS:      runtime.GOOS,
				Browser: "discordgox",
				Device:  "discordgox",
			},
			Shard: &[2]int{s.config.ShardID, s.config.ShardCount},
		}
		if s.config.LargeThreshold >= 50 && s.config.LargeThreshold <= 250 {
			ident.LargeThreshold = option.Some(s.config.LargeThreshold)
		}
		s.presenceMu.RLock()
		if s.currentPresence != nil {
			cp := clonePresence(*s.currentPresence)
			ident.Presence = &cp
		}
		s.presenceMu.RUnlock()
		if err := s.writePayload(connCtx, conn, types.GatewayOpIdentify, ident); err != nil {
			return connResult{err: fmt.Errorf("send identify: %w", err)}
		}
	}

	var wasReady bool
	for {
		p, err := pr.Next(connCtx)
		if err != nil {
			code := websocket.CloseStatus(err)
			if code >= 4000 && code <= 4999 {
				gc := types.GatewayCloseCode(code)
				if !gc.CanReconnect() {
					return connResult{
						wasReady: wasReady,
						fatalErr: &FatalGatewayError{
							ShardID: s.config.ShardID,
							Code:    gc,
							Reason:  err.Error(),
						},
					}
				}
				if gc == types.GatewayCloseInvalidSeq || gc == types.GatewayCloseSessionTimedOut {
					_ = s.clearSession(context.Background())
					s.seq.Store(0)
				}
			}
			return connResult{wasReady: wasReady, err: err}
		}

		switch p.Op {
		case types.GatewayOpHeartbeat:
			if err := s.sendHeartbeat(connCtx, conn, false); err != nil {
				return connResult{wasReady: wasReady, err: err}
			}

		case types.GatewayOpHeartbeatACK:
			s.awaitingAck.Store(false)
			s.latencyMu.Lock()
			sentAt := s.heartbeatSent
			s.latencyMu.Unlock()
			if !sentAt.IsZero() {
				rtt := time.Since(sentAt)
				if rtt <= 0 {
					rtt = time.Nanosecond
				}
				s.latencyNano.Store(int64(rtt))
			}
			if s.config.Metrics != nil {
				s.config.Metrics.OnGatewayHeartbeat(s.config.ShardID, s.Latency())
			}
			_ = s.flushSession(connCtx)

		case types.GatewayOpReconnect:
			s.logger.Info("gateway requested reconnect (Op 7)", "shard", s.config.ShardID)
			if s.config.Metrics != nil {
				s.config.Metrics.OnGatewayReconnect(s.config.ShardID, true)
			}
			_ = conn.Close(CloseCodeResuming, "gateway requested reconnect")
			return connResult{wasReady: wasReady}

		case types.GatewayOpInvalidSession:
			var resumable bool
			_ = jsonv2.Unmarshal(p.Data, &resumable)
			s.logger.Warn("gateway invalid session (Op 9)", "shard", s.config.ShardID, "resumable", resumable)
			if s.config.Metrics != nil {
				s.config.Metrics.OnGatewayReconnect(s.config.ShardID, resumable)
			}
			if !resumable {
				_ = s.clearSession(context.Background())
				s.seq.Store(0)
			}
			_ = conn.Close(CloseCodeResuming, "invalid session")
			minBackoff := time.Second + time.Duration(rand.Int64N(int64(4*time.Second)+1))
			return connResult{wasReady: wasReady, minBackoff: minBackoff}

		case types.GatewayOpDispatch:
			prevSeq := s.seq.Load()
			var (
				hadCachedSeq  bool
				prevCachedSeq int64
				prevDirty     bool
			)
			if seq, ok := p.Seq.Get(); ok && seq > 0 {
				s.seq.Store(seq)
				s.sessionMu.Lock()
				if s.cachedSession != nil && s.cachedSession.Sequence != seq {
					hadCachedSeq = true
					prevCachedSeq = s.cachedSession.Sequence
					prevDirty = s.sessionDirty
					s.cachedSession.Sequence = seq
					s.sessionDirty = true
				}
				s.sessionMu.Unlock()
			}

			shouldMarkReady := false
			switch p.Type {
			case "READY":
				var ready types.ReadyDispatchData
				if err := jsonv2.Unmarshal(p.Data, &ready); err == nil {
					resumeURL := ready.ResumeGatewayURL
					if resumeURL != "" {
						if valErr := validateResumeURL(s.config.GatewayURL, resumeURL); valErr != nil {
							s.logger.Warn("ignoring invalid resume_gateway_url from READY", "shard", s.config.ShardID, "err", valErr)
							resumeURL = ""
						}
					}
					info := SessionInfo{
						SessionID:  ready.SessionID,
						Sequence:   s.seq.Load(),
						ResumeURL:  resumeURL,
						ShardID:    s.config.ShardID,
						ShardCount: s.config.ShardCount,
					}
					s.sessionMu.Lock()
					s.cachedSession = &info
					s.sessionDirty = false
					s.sessionMu.Unlock()
					_ = s.store.Save(connCtx, info)
				}
				s.status.Store(uint32(StatusReady))
				wasReady = true
				shouldMarkReady = true

			case "RESUMED":
				_ = s.flushSession(connCtx)
				s.status.Store(uint32(StatusReady))
				wasReady = true
				shouldMarkReady = true
			}

			if s.config.Handler != nil {
				if dispatchCh != nil {
					item := queuedDispatch{
						typ:       p.Type,
						data:      jsontext.Value(slices.Clone(p.Data)),
						markReady: shouldMarkReady,
					}
					select {
					case dispatchCh <- item:
					case <-connCtx.Done():
						s.seq.Store(prevSeq)
						if hadCachedSeq {
							s.sessionMu.Lock()
							if s.cachedSession != nil {
								s.cachedSession.Sequence = prevCachedSeq
								s.sessionDirty = prevDirty
							}
							s.sessionMu.Unlock()
						}
						return connResult{wasReady: wasReady, err: connCtx.Err()}
					}
				} else {
					start := time.Now()
					s.config.Handler(connCtx, s.config.ShardID, p.Type, p.Data)
					if s.config.Metrics != nil {
						s.config.Metrics.OnGatewayEvent(s.config.ShardID, p.Type, time.Since(start))
					}
					if shouldMarkReady {
						s.markReady()
					}
				}
			} else if shouldMarkReady {
				s.markReady()
			}
		}
	}
}

func (s *Shard) heartbeatLoop(ctx context.Context, conn *websocket.Conn, interval time.Duration) {
	jitter := s.config.InitialJitterFunc(interval)
	if jitter > 0 {
		timer := time.NewTimer(jitter)
		select {
		case <-timer.C:
		case <-ctx.Done():
			timer.Stop()
			return
		}
	}

	if err := s.sendHeartbeat(ctx, conn, true); err != nil {
		s.logger.Warn("gateway heartbeat send failed, closing for resume", "shard", s.config.ShardID, "err", err)
		_ = conn.Close(CloseCodeResuming, "heartbeat write failed")
		return
	}

	ticker := time.NewTicker(interval)
	defer ticker.Stop()

	for {
		select {
		case <-ticker.C:
			if s.awaitingAck.Load() {
				s.logger.Warn("gateway heartbeat ACK missed (zombie connection), closing for resume", "shard", s.config.ShardID)
				_ = conn.Close(CloseCodeResuming, "zombie heartbeat")
				return
			}
			if err := s.sendHeartbeat(ctx, conn, true); err != nil {
				s.logger.Warn("gateway heartbeat send failed, closing for resume", "shard", s.config.ShardID, "err", err)
				_ = conn.Close(CloseCodeResuming, "heartbeat write failed")
				return
			}
		case <-ctx.Done():
			return
		}
	}
}

func (s *Shard) sendHeartbeat(ctx context.Context, conn *websocket.Conn, scheduled bool) error {
	if scheduled {
		s.latencyMu.Lock()
		s.heartbeatSent = time.Now()
		s.latencyMu.Unlock()
		s.awaitingAck.Store(true)
	}

	seq := s.seq.Load()
	var d any
	if seq > 0 {
		d = seq
	}
	writeCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	return s.writePayload(writeCtx, conn, types.GatewayOpHeartbeat, d)
}

func (s *Shard) loadSession(ctx context.Context) *SessionInfo {
	s.sessionMu.Lock()
	if s.cachedSession != nil {
		cp := *s.cachedSession
		s.sessionMu.Unlock()
		return &cp
	}
	s.sessionMu.Unlock()

	sess, err := s.store.Load(ctx, s.config.ShardID)
	if err != nil || sess == nil {
		return nil
	}

	s.sessionMu.Lock()
	if s.cachedSession == nil {
		cp := *sess
		s.cachedSession = &cp
	}
	cp := *s.cachedSession
	s.sessionMu.Unlock()
	return &cp
}

func (s *Shard) flushSession(ctx context.Context) error {
	s.sessionMu.Lock()
	if !s.sessionDirty || s.cachedSession == nil {
		s.sessionMu.Unlock()
		return nil
	}
	snapshot := *s.cachedSession
	s.sessionDirty = false
	s.sessionMu.Unlock()

	if err := s.store.Save(ctx, snapshot); err != nil {
		s.sessionMu.Lock()
		if s.cachedSession != nil && s.cachedSession.SessionID == snapshot.SessionID {
			s.sessionDirty = true
		}
		s.sessionMu.Unlock()
		return err
	}
	return nil
}

func (s *Shard) clearSession(ctx context.Context) error {
	s.sessionMu.Lock()
	s.cachedSession = nil
	s.sessionDirty = false
	s.sessionMu.Unlock()
	return s.store.Delete(ctx, s.config.ShardID)
}

func (s *Shard) buildGatewayURL(base string) (string, error) {
	u, err := url.Parse(base)
	if err != nil {
		return "", fmt.Errorf("gateway: invalid gateway URL %q: %w", base, err)
	}
	q := u.Query()
	q.Set("v", "10")
	q.Set("encoding", "json")
	if s.compression != CompressionNone {
		q.Set("compress", string(s.compression))
	}
	u.RawQuery = q.Encode()
	return u.String(), nil
}

func (s *Shard) setConn(conn *websocket.Conn) {
	s.connMu.Lock()
	s.conn = conn
	s.connMu.Unlock()
}

func (s *Shard) currentConn() *websocket.Conn {
	s.connMu.RLock()
	conn := s.conn
	s.connMu.RUnlock()
	return conn
}

func (s *Shard) clearConn(conn *websocket.Conn, code websocket.StatusCode, reason string) {
	s.connMu.Lock()
	if s.conn == conn {
		s.conn = nil
	}
	s.connMu.Unlock()
	_ = conn.Close(code, reason)
}

func (s *Shard) markReady() {
	s.readyOnce.Do(func() {
		close(s.readyCh)
	})
}

func (s *Shard) setFatalErr(err error) {
	s.errMu.Lock()
	if s.fatalErr == nil {
		s.fatalErr = err
	}
	s.errMu.Unlock()
}

// UpdatePresence sends Gateway Opcode 3 (Presence Update) on this shard and saves
// the presence state so subsequent re-IDENTIFY handshakes preserve it.
func (s *Shard) UpdatePresence(ctx context.Context, p types.GatewayPresenceUpdateData) error {
	cp := clonePresence(p)
	s.presenceMu.Lock()
	s.currentPresence = &cp
	s.presenceMu.Unlock()
	return s.Send(ctx, types.GatewayOpPresenceUpdate, cp)
}

// RequestGuildMembers sends Gateway Opcode 8 (Request Guild Members) on this shard.
func (s *Shard) RequestGuildMembers(ctx context.Context, req types.RequestGuildMembersData) error {
	return s.Send(ctx, types.GatewayOpRequestGuildMembers, req)
}

// RequestSoundboardSounds sends Gateway Opcode 31 (Request Soundboard Sounds) on this shard.
func (s *Shard) RequestSoundboardSounds(ctx context.Context, guildIDs []snowflake.ID) error {
	return s.Send(ctx, types.GatewayOpRequestSoundboardSounds, types.RequestSoundboardSoundsData{
		GuildIDs: guildIDs,
	})
}

func validateResumeURL(primaryBase, resumeURL string) error {
	ru, err := url.Parse(resumeURL)
	if err != nil {
		return fmt.Errorf("gateway: invalid resume_gateway_url: %w", err)
	}
	if ru.Host == "" || ru.User != nil {
		return errors.New("gateway: resume_gateway_url missing host or contains userinfo")
	}
	scheme := strings.ToLower(ru.Scheme)
	if scheme != "wss" && scheme != "ws" {
		return fmt.Errorf("gateway: unsupported resume_gateway_url scheme %q", ru.Scheme)
	}
	if primaryBase != "" {
		if pu, pErr := url.Parse(primaryBase); pErr == nil && strings.EqualFold(pu.Scheme, "wss") && scheme != "wss" {
			return errors.New("gateway: refusing ws:// resume_gateway_url downgrade from wss://")
		}
	}
	return nil
}

func clonePresence(p types.GatewayPresenceUpdateData) types.GatewayPresenceUpdateData {
	if p.Since.IsUndefined() {
		p.Since = option.Null[int64]()
	}
	if p.Activities == nil {
		p.Activities = []types.ActivityData{}
	} else {
		p.Activities = append([]types.ActivityData(nil), p.Activities...)
	}
	if p.Status == "" {
		p.Status = types.PresenceStatusOnline
	}
	return p
}
