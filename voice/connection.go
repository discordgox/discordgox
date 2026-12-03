package voice

import (
	"context"
	"crypto/rand"
	"encoding/binary"
	"encoding/json/jsontext"
	jsonv2 "encoding/json/v2"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/coder/websocket"
	"github.com/discordgox/discordgox/snowflake"
)

// Status represents the lifecycle state of a Discord Voice Connection.
type Status uint32

const (
	// StatusIdle indicates the voice connection has not been started.
	StatusIdle Status = iota
	// StatusConnecting indicates the connection is dialing the Voice Gateway WebSocket.
	StatusConnecting
	// StatusIdentifying indicates the connection is performing the Voice Identify handshake.
	StatusIdentifying
	// StatusUDPHandshaking indicates the connection is performing UDP IP discovery.
	StatusUDPHandshaking
	// StatusSelectingProtocol indicates the connection sent Select Protocol and is awaiting Session Description.
	StatusSelectingProtocol
	// StatusReady indicates media encryption is initialized and UDP audio transport is active.
	StatusReady
	// StatusResuming indicates the connection is re-dialing the Voice Gateway with Opcode 7 Resume.
	StatusResuming
	// StatusClosed indicates the voice connection has stopped permanently.
	StatusClosed
)

// String returns the snake_case name of the Status value.
func (s Status) String() string {
	switch s {
	case StatusIdle:
		return "idle"
	case StatusConnecting:
		return "connecting"
	case StatusIdentifying:
		return "identifying"
	case StatusUDPHandshaking:
		return "udp_handshaking"
	case StatusSelectingProtocol:
		return "selecting_protocol"
	case StatusReady:
		return "ready"
	case StatusResuming:
		return "resuming"
	case StatusClosed:
		return "closed"
	default:
		return "unknown"
	}
}

// ReceivedAudio represents a decrypted incoming RTP Opus packet mapped to a user when known.
type ReceivedAudio struct {
	UserID    snowflake.ID
	SSRC      uint32
	Sequence  uint16
	Timestamp uint32
	Opus      []byte
}

// Config configures a Voice Connection (driven by VOICE_STATE_UPDATE + VOICE_SERVER_UPDATE).
type Config struct {
	GuildID              snowflake.ID
	ChannelID            snowflake.ID
	UserID               snowflake.ID
	SessionID            string
	Endpoint             string
	Token                string
	DAVEEngine           DAVEEngine
	DAVEFailureTolerance int
	CustomCipher         func(mode EncryptionMode, key []byte) (PacketCipher, error)
	Logger               *slog.Logger
	DialOptions          *websocket.DialOptions
	HandshakeTimeout     time.Duration
	PacketBuffer         int
}

// Connection manages a single guild Voice Gateway v8 WebSocket + encrypted UDP
// media stream (`aead_aes256_gcm_rtpsize`) + optional DAVE E2EE coordinator.
type Connection struct {
	cfg    Config
	logger *slog.Logger

	cfgMu     sync.RWMutex
	endpoint  string
	token     string
	sessionID string
	channelID snowflake.ID

	status          atomic.Uint32
	seq             atomic.Int64
	forceFreshIdent atomic.Bool
	migrateCh       chan struct{}

	awaitingAck atomic.Bool

	startMu   sync.Mutex
	runCancel context.CancelFunc
	closing   atomic.Bool
	readyOnce sync.Once
	readyCh   chan struct{}
	done      chan struct{}
	doneOnce  sync.Once

	sessMu     sync.Mutex
	sessCancel context.CancelFunc

	errMu    sync.RWMutex
	fatalErr error

	wsMu sync.RWMutex
	ws   *websocket.Conn

	writeMu      sync.Mutex
	writeTimeout time.Duration

	hbMu     sync.Mutex
	hbSentAt time.Time
	pingNano atomic.Int64

	mediaMu       sync.Mutex
	udpConn       net.Conn
	udpLoopCancel context.CancelFunc
	mode          EncryptionMode
	cipher        PacketCipher
	dave          *DAVECoordinator
	daveCloseOnce sync.Once
	ssrc          uint32
	sequence      uint16
	timestamp     uint32
	nonce         uint32
	speaking      bool
	sendBuf       []byte
	daveEncBuf    []byte

	stateMu        sync.RWMutex
	ssrcToUser     map[uint32]snowflake.ID
	connectedUsers map[snowflake.ID]struct{}

	packetsCh chan ReceivedAudio
}

// NewConnection creates an idle Voice Connection ready to dial on Connect(ctx).
func NewConnection(cfg Config) *Connection {
	logger := cfg.Logger
	if logger == nil {
		logger = slog.New(slog.DiscardHandler)
	}
	if cfg.HandshakeTimeout <= 0 {
		cfg.HandshakeTimeout = 15 * time.Second
	}
	if cfg.PacketBuffer <= 0 {
		cfg.PacketBuffer = 128
	}
	return &Connection{
		cfg:            cfg,
		logger:         logger,
		endpoint:       cfg.Endpoint,
		token:          cfg.Token,
		sessionID:      cfg.SessionID,
		channelID:      cfg.ChannelID,
		migrateCh:      make(chan struct{}, 1),
		seq:            atomic.Int64{},
		readyCh:        make(chan struct{}),
		done:           make(chan struct{}),
		ssrcToUser:     make(map[uint32]snowflake.ID),
		connectedUsers: make(map[snowflake.ID]struct{}),
		packetsCh:      make(chan ReceivedAudio, cfg.PacketBuffer),
		sendBuf:        make([]byte, 0, 1500),
		daveEncBuf:     make([]byte, 0, 1500),
	}
}

// Endpoint returns the current Voice Gateway server endpoint.
func (c *Connection) Endpoint() string {
	c.cfgMu.RLock()
	defer c.cfgMu.RUnlock()
	return c.endpoint
}

// ChannelID returns the current voice channel ID for this connection.
func (c *Connection) ChannelID() snowflake.ID {
	c.cfgMu.RLock()
	defer c.cfgMu.RUnlock()
	return c.channelID
}

// SessionID returns the current voice session ID for this connection.
func (c *Connection) SessionID() string {
	c.cfgMu.RLock()
	defer c.cfgMu.RUnlock()
	return c.sessionID
}

func (c *Connection) snapshotIdentifiers() (endpoint, token, sessionID string, channelID snowflake.ID) {
	c.cfgMu.RLock()
	endpoint = c.endpoint
	token = c.token
	sessionID = c.sessionID
	channelID = c.channelID
	c.cfgMu.RUnlock()
	return endpoint, token, sessionID, channelID
}

// UpdateServer switches the connection to a new voice server endpoint and token
// after a VOICE_SERVER_UPDATE dispatch and triggers an immediate fresh Identify.
func (c *Connection) UpdateServer(endpoint, token string) error {
	if token == "" {
		return errors.New("voice: empty token")
	}
	if _, err := buildVoiceWSURL(endpoint); err != nil {
		return err
	}
	if c.closing.Load() {
		return errors.New("voice: connection is closed")
	}

	c.cfgMu.Lock()
	c.endpoint = endpoint
	c.token = token
	c.cfgMu.Unlock()

	c.triggerFreshReconnect("voice server updated")
	return nil
}

// Suspend clears the active voice server endpoint, tears down media, and pauses
// reconnection attempts until UpdateServer provides a new endpoint.
func (c *Connection) Suspend() error {
	if c.closing.Load() {
		return errors.New("voice: connection is closed")
	}
	c.cfgMu.Lock()
	c.endpoint = ""
	c.cfgMu.Unlock()

	c.status.Store(uint32(StatusConnecting))
	c.triggerFreshReconnect("voice server endpoint suspended")
	return nil
}

// UpdateSession updates the channel ID and session ID after a VOICE_STATE_UPDATE
// dispatch (for example when moved between voice channels). If sessionID changed,
// a fresh Voice Identify is triggered.
func (c *Connection) UpdateSession(channelID snowflake.ID, sessionID string) error {
	if channelID == 0 || sessionID == "" {
		return errors.New("voice: channelID and sessionID are required")
	}
	if c.closing.Load() {
		return errors.New("voice: connection is closed")
	}

	c.cfgMu.Lock()
	prevSession := c.sessionID
	c.channelID = channelID
	c.sessionID = sessionID
	c.cfgMu.Unlock()

	if dave := c.currentDAVE(); dave != nil {
		dave.SetChannelID(channelID)
	}
	if prevSession != "" && sessionID != prevSession {
		c.triggerFreshReconnect("voice session updated")
	}
	return nil
}

func (c *Connection) triggerFreshReconnect(reason string) {
	c.forceFreshIdent.Store(true)
	c.seq.Store(-1)

	c.sessMu.Lock()
	sessCancel := c.sessCancel
	c.sessMu.Unlock()
	if sessCancel != nil {
		sessCancel()
	}

	c.closeMedia(false)
	if conn := c.currentWS(); conn != nil {
		_ = conn.Close(websocket.StatusGoingAway, reason)
	}
	select {
	case c.migrateCh <- struct{}{}:
	default:
	}
}

func (c *Connection) drainMigrate() {
	for {
		select {
		case <-c.migrateCh:
		default:
			return
		}
	}
}

// Status returns the current lifecycle state of the voice connection.
func (c *Connection) Status() Status { return Status(c.status.Load()) }

// Packets returns the receive channel delivering decrypted incoming Opus audio packets.
func (c *Connection) Packets() <-chan ReceivedAudio { return c.packetsCh }

// Done returns a channel that closes when the connection loop exits.
func (c *Connection) Done() <-chan struct{} { return c.done }

// Ping returns the round-trip time of the most recent voice heartbeat, or 0 before the first ACK.
func (c *Connection) Ping() time.Duration {
	n := c.pingNano.Load()
	if n <= 0 {
		return 0
	}
	return time.Duration(n)
}

// Err returns any fatal error that terminated the voice connection.
func (c *Connection) Err() error {
	c.errMu.RLock()
	defer c.errMu.RUnlock()
	return c.fatalErr
}

// Connect opens the Voice Gateway v8 WebSocket, performs UDP IP Discovery, selects
// AEAD encryption, and blocks until the connection reaches StatusReady (or fails).
func (c *Connection) Connect(ctx context.Context) error {
	endpoint, token, sessionID, _ := c.snapshotIdentifiers()
	if endpoint == "" || token == "" || sessionID == "" {
		return errors.New("voice: Endpoint, SessionID, and Token are required")
	}

	c.startMu.Lock()
	if c.closing.Load() {
		c.startMu.Unlock()
		return errors.New("voice: connection is closed")
	}
	if c.runCancel != nil {
		c.startMu.Unlock()
		return errors.New("voice: connection already started")
	}
	runCtx, cancel := context.WithCancel(context.Background())
	c.runCancel = cancel
	c.startMu.Unlock()

	c.seq.Store(-1)
	go c.runLoop(runCtx)

	select {
	case <-c.readyCh:
		return nil
	case <-c.done:
		if err := c.Err(); err != nil {
			return err
		}
		return errors.New("voice: connection stopped before becoming ready")
	case <-ctx.Done():
		_ = c.Close(context.Background())
		return ctx.Err()
	}
}

// Close permanently shuts down the Voice WebSocket, UDP socket, and DAVE session.
func (c *Connection) Close(ctx context.Context) error {
	c.closing.Store(true)

	c.startMu.Lock()
	cancel := c.runCancel
	c.startMu.Unlock()
	if cancel != nil {
		cancel()
	} else {
		c.doneOnce.Do(func() {
			close(c.packetsCh)
			close(c.done)
		})
	}

	c.closeMedia(cancel == nil)
	if conn := c.currentWS(); conn != nil {
		_ = conn.Close(websocket.StatusNormalClosure, "client closed voice")
	}

	select {
	case <-c.done:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// SetSpeaking transmits Opcode 5 Speaking state on the Voice WebSocket.
func (c *Connection) SetSpeaking(ctx context.Context, flags SpeakingFlags) error {
	c.mediaMu.Lock()
	ssrc := c.ssrc
	isReady := c.Status() == StatusReady
	if ssrc == 0 || !isReady {
		c.mediaMu.Unlock()
		return errors.New("voice: connection is not ready")
	}
	c.speaking = flags != SpeakingNone
	c.mediaMu.Unlock()

	ws := c.currentWS()
	if ws == nil {
		return errors.New("voice: websocket not connected")
	}
	return c.writeJSON(ctx, ws, OpSpeaking, SpeakingData{
		Speaking: flags,
		Delay:    0,
		SSRC:     ssrc,
	})
}

// SendOpus encrypts opus (applying DAVE E2EE when active + AEAD transport encryption)
// and transmits the RTP packet over UDP, advancing RTP sequence/timestamp/nonce state.
func (c *Connection) SendOpus(opus []byte) error {
	if c.Status() != StatusReady {
		return errors.New("voice: connection is not ready")
	}

	c.mediaMu.Lock()
	defer c.mediaMu.Unlock()

	if c.udpConn == nil || c.cipher == nil {
		return errors.New("voice: media transport not initialized")
	}

	payload := opus
	if c.dave != nil {
		enc, send, err := c.dave.EncryptTo(c.daveEncBuf[:0], opus)
		if err != nil {
			return err
		}
		if !send {
			// Dropped intentionally until DAVE key transition executes.
			return nil
		}
		if len(enc) > 0 && (len(opus) == 0 || &enc[0] != &opus[0]) {
			c.daveEncBuf = enc
		}
		payload = enc
	}

	hdr := NewOpusRTPHeader(c.sequence, c.timestamp, c.ssrc).Encode()
	c.sequence++
	c.timestamp += OpusFrameSamples
	c.nonce++
	nonceVal := c.nonce

	sealed, err := c.cipher.SealRTP(c.sendBuf[:0], hdr, payload, nonceVal)
	if err != nil {
		return err
	}
	c.sendBuf = sealed

	_, err = c.udpConn.Write(sealed)
	return err
}

// SendSilence transmits count Opus DTX silence frames spaced 20ms apart until sent or ctx cancels.
func (c *Connection) SendSilence(ctx context.Context, count int) error {
	if count <= 0 {
		count = 5
	}
	for i := range count {
		if err := c.SendOpus(OpusSilenceFrame); err != nil {
			return err
		}
		if i+1 < count {
			timer := time.NewTimer(20 * time.Millisecond)
			select {
			case <-timer.C:
			case <-ctx.Done():
				timer.Stop()
				return ctx.Err()
			}
		}
	}
	return nil
}

func (c *Connection) runLoop(ctx context.Context) {
	defer c.doneOnce.Do(func() {
		c.closeMedia(true)
		close(c.packetsCh)
		close(c.done)
	})

	defer c.status.Store(uint32(StatusClosed))

	attempt := 0
	for {
		if ctx.Err() != nil || c.closing.Load() {
			return
		}

		c.drainMigrate()
		for c.Endpoint() == "" {
			if ctx.Err() != nil || c.closing.Load() {
				return
			}
			c.status.Store(uint32(StatusConnecting))
			select {
			case <-c.migrateCh:
				attempt = 0
			case <-ctx.Done():
				return
			}
		}

		res := c.runSession(ctx)
		if res.fatalErr != nil && !c.forceFreshIdent.Load() {
			c.setFatalErr(res.fatalErr)
			return
		}
		if ctx.Err() != nil || c.closing.Load() {
			return
		}
		if res.wasReady {
			attempt = 0
		}
		if res.immediate || c.forceFreshIdent.Load() {
			attempt = 0
			c.drainMigrate()
			continue
		}

		attempt++
		backoff := min(500*time.Millisecond<<min(attempt, 6), 15*time.Second)
		timer := time.NewTimer(backoff)
		select {
		case <-c.migrateCh:
			timer.Stop()
			attempt = 0
		case <-timer.C:
		case <-ctx.Done():
			timer.Stop()
			return
		}
	}
}

type sessionResult struct {
	fatalErr  error
	immediate bool
	wasReady  bool
}

func (c *Connection) runSession(parentCtx context.Context) sessionResult {
	var wg sync.WaitGroup
	defer wg.Wait()

	sessCtx, sessCancel := context.WithCancel(parentCtx)
	c.sessMu.Lock()
	c.sessCancel = sessCancel
	c.sessMu.Unlock()
	defer func() {
		c.sessMu.Lock()
		c.sessCancel = nil
		c.sessMu.Unlock()
		sessCancel()
	}()

	shouldImmediateReconnect := func() bool {
		return c.forceFreshIdent.Load() || (sessCtx.Err() != nil && parentCtx.Err() == nil)
	}

	fresh := c.forceFreshIdent.Swap(false)
	endpoint, token, sessionID, _ := c.snapshotIdentifiers()
	if strings.TrimSpace(endpoint) == "" {
		return sessionResult{immediate: true}
	}
	if sessCtx.Err() != nil && parentCtx.Err() == nil {
		return sessionResult{immediate: true}
	}

	wsURL, err := buildVoiceWSURL(endpoint)
	if err != nil {
		return sessionResult{fatalErr: err}
	}

	canResume := !fresh && c.hasEstablishedMedia() && c.seq.Load() >= 0
	if canResume {
		c.status.Store(uint32(StatusResuming))
	} else {
		c.status.Store(uint32(StatusConnecting))
		c.stateMu.Lock()
		clear(c.ssrcToUser)
		clear(c.connectedUsers)
		c.stateMu.Unlock()
	}

	dialCtx, dialCancel := context.WithTimeout(sessCtx, c.cfg.HandshakeTimeout)
	ws, _, err := websocket.Dial(dialCtx, wsURL, c.cfg.DialOptions)
	dialCancel()
	if err != nil {
		return sessionResult{immediate: shouldImmediateReconnect()}
	}

	ws.SetReadLimit(4 << 20)
	c.setWS(ws)
	defer c.clearWS(ws)
	helloHandled := false
	wasReady := false

	if canResume {
		if err := c.writeJSON(sessCtx, ws, OpResume, ResumeData{
			ServerID:  c.cfg.GuildID,
			SessionID: sessionID,
			Token:     token,
			SeqAck:    c.seq.Load(),
		}); err != nil {
			return sessionResult{immediate: shouldImmediateReconnect()}
		}
	} else {
		c.status.Store(uint32(StatusIdentifying))
		maxDave := 0
		if c.cfg.DAVEEngine != nil {
			maxDave = c.cfg.DAVEEngine.MaxProtocolVersion()
		}
		if err := c.writeJSON(sessCtx, ws, OpIdentify, IdentifyData{
			ServerID:               c.cfg.GuildID,
			UserID:                 c.cfg.UserID,
			SessionID:              sessionID,
			Token:                  token,
			MaxDaveProtocolVersion: maxDave,
		}); err != nil {
			return sessionResult{immediate: shouldImmediateReconnect()}
		}
	}

	for {
		msgType, raw, err := ws.Read(sessCtx)
		if err != nil {
			if shouldImmediateReconnect() {
				return sessionResult{immediate: true, wasReady: wasReady}
			}
			code := int(websocket.CloseStatus(err))
			if code >= 4000 && code != 4015 {
				return sessionResult{
					fatalErr: fmt.Errorf("voice: fatal close code %d: %w", code, err),
					wasReady: wasReady,
				}
			}
			return sessionResult{wasReady: wasReady}
		}

		if msgType == websocket.MessageBinary {
			seq, op, payload, err := ParseServerBinaryFrame(raw)
			if err != nil {
				c.logger.Warn("malformed voice binary frame", "err", err)
				continue
			}
			c.seq.Store(int64(seq))
			c.handleBinary(sessCtx, ws, op, payload)
			continue
		}

		var pkt VoicePacket
		if err := jsonv2.Unmarshal(raw, &pkt); err != nil {
			c.logger.Warn("malformed voice json packet", "err", err)
			continue
		}
		if seq, ok := pkt.Seq.Unwrap(); ok {
			c.seq.Store(seq)
		}

		switch pkt.Op {
		case OpHello:
			var hello HelloData
			if err := jsonv2.Unmarshal(pkt.Data, &hello); err != nil || helloHandled {
				continue
			}
			if hello.HeartbeatInterval < 100 || hello.HeartbeatInterval > 600_000 {
				c.logger.Warn("voice hello heartbeat_interval out of range", "interval_ms", hello.HeartbeatInterval)
				continue
			}
			helloHandled = true
			interval := time.Duration(hello.HeartbeatInterval * float64(time.Millisecond))
			c.awaitingAck.Store(false)
			wg.Add(1)
			go func() {
				defer wg.Done()
				c.heartbeatLoop(sessCtx, ws, interval)
			}()

		case OpHeartbeatACK:
			c.awaitingAck.Store(false)
			c.hbMu.Lock()
			sentAt := c.hbSentAt
			c.hbMu.Unlock()
			if !sentAt.IsZero() {
				c.pingNano.Store(int64(max(time.Since(sentAt), time.Nanosecond)))
			}

		case OpReady:
			var ready ReadyData
			if err := jsonv2.Unmarshal(pkt.Data, &ready); err != nil {
				return sessionResult{fatalErr: fmt.Errorf("voice: decode OpReady: %w", err), wasReady: wasReady}
			}
			if err := c.setupUDPAndSelectProtocol(sessCtx, ws, ready); err != nil {
				return sessionResult{immediate: shouldImmediateReconnect(), wasReady: wasReady}
			}

		case OpSessionDescription:
			var desc SessionDescriptionData
			if err := jsonv2.Unmarshal(pkt.Data, &desc); err != nil {
				return sessionResult{fatalErr: fmt.Errorf("voice: decode SessionDescription: %w", err), wasReady: wasReady}
			}
			if err := c.activateMedia(sessCtx, ws, desc, &wg); err != nil {
				if shouldImmediateReconnect() {
					return sessionResult{immediate: true, wasReady: wasReady}
				}
				return sessionResult{fatalErr: err, wasReady: wasReady}
			}
			wasReady = true

		case OpResumed:
			c.mediaMu.Lock()
			c.speaking = false
			udp := c.udpConn
			pCipher := c.cipher
			dave := c.dave
			c.mediaMu.Unlock()
			c.status.Store(uint32(StatusReady))
			wasReady = true
			c.startUDPLoops(sessCtx, ws, udp, pCipher, dave, &wg)

		case OpSpeaking:
			var sp SpeakingData
			if err := jsonv2.Unmarshal(pkt.Data, &sp); err != nil {
				c.logger.Warn("malformed voice OpSpeaking payload", "err", err)
				continue
			}
			if uid, ok := sp.UserID.Unwrap(); ok && uid != 0 && sp.SSRC != 0 {
				c.stateMu.Lock()
				c.ssrcToUser[sp.SSRC] = uid
				c.stateMu.Unlock()
				if dave := c.currentDAVE(); dave != nil {
					if err := dave.AssignSSRCToCodec(sp.SSRC, DAVECodecOpus); err != nil {
						c.logger.Warn("DAVE assign SSRC codec failed", "ssrc", sp.SSRC, "user_id", uid, "err", err)
					}
				}
			}

		case OpClientsConnect:
			var cc ClientsConnectData
			if err := jsonv2.Unmarshal(pkt.Data, &cc); err != nil {
				c.logger.Warn("malformed voice OpClientsConnect payload", "err", err)
				continue
			}
			c.stateMu.Lock()
			for _, id := range cc.UserIDs {
				if id != 0 {
					c.connectedUsers[id] = struct{}{}
				}
			}
			c.stateMu.Unlock()
			if dave := c.currentDAVE(); dave != nil {
				for _, id := range cc.UserIDs {
					if id == 0 {
						continue
					}
					if err := dave.AddUser(id); err != nil {
						c.logger.Warn("DAVE add user failed", "user_id", id, "err", err)
					}
				}
			}

		case OpClientDisconnect:
			var dc ClientDisconnectData
			if err := jsonv2.Unmarshal(pkt.Data, &dc); err != nil {
				c.logger.Warn("malformed voice OpClientDisconnect payload", "err", err)
				continue
			}
			c.stateMu.Lock()
			delete(c.connectedUsers, dc.UserID)
			for ssrc, uid := range c.ssrcToUser {
				if uid == dc.UserID {
					delete(c.ssrcToUser, ssrc)
				}
			}
			c.stateMu.Unlock()
			if dave := c.currentDAVE(); dave != nil {
				dave.RemoveUser(dc.UserID)
			}

		case OpDavePrepareTransition:
			var d DavePrepareTransitionData
			if err := jsonv2.Unmarshal(pkt.Data, &d); err != nil {
				c.logger.Warn("malformed DAVE prepare transition payload", "op", OpDavePrepareTransition, "err", err)
				continue
			}
			if dave := c.currentDAVE(); dave != nil {
				out, err := dave.PrepareTransition(d)
				if err != nil {
					c.logger.Warn("DAVE prepare transition failed", "op", OpDavePrepareTransition, "transition_id", d.TransitionID, "protocol_version", d.ProtocolVersion, "err", err)
					continue
				}
				c.dispatchDAVEOutbound(sessCtx, ws, out)
			}

		case OpDaveExecuteTransition:
			var d DaveExecuteTransitionData
			if err := jsonv2.Unmarshal(pkt.Data, &d); err != nil {
				c.logger.Warn("malformed DAVE execute transition payload", "op", OpDaveExecuteTransition, "err", err)
				continue
			}
			if dave := c.currentDAVE(); dave != nil {
				if _, err := dave.ExecuteTransition(d.TransitionID); err != nil {
					c.logger.Warn("DAVE execute transition failed", "op", OpDaveExecuteTransition, "transition_id", d.TransitionID, "err", err)
				}
			}

		case OpDavePrepareEpoch:
			var d DavePrepareEpochData
			if err := jsonv2.Unmarshal(pkt.Data, &d); err != nil {
				c.logger.Warn("malformed DAVE prepare epoch payload", "op", OpDavePrepareEpoch, "err", err)
				continue
			}
			if dave := c.currentDAVE(); dave != nil {
				out, err := dave.PrepareEpoch(d)
				if err != nil {
					c.logger.Warn("DAVE prepare epoch failed", "op", OpDavePrepareEpoch, "epoch", d.Epoch, "protocol_version", d.ProtocolVersion, "err", err)
					continue
				}
				c.dispatchDAVEOutbound(sessCtx, ws, out)
			}
		}
	}
}

func (c *Connection) setupUDPAndSelectProtocol(ctx context.Context, ws *websocket.Conn, ready ReadyData) error {
	c.status.Store(uint32(StatusUDPHandshaking))

	addr, err := net.ResolveUDPAddr("udp", net.JoinHostPort(ready.IP, strconv.Itoa(int(ready.Port))))
	if err != nil {
		return err
	}
	udp, err := net.DialUDP("udp", nil, addr)
	if err != nil {
		return err
	}

	req := BuildIPDiscoveryPacket(ready.SSRC)
	if _, err := udp.Write(req[:]); err != nil {
		_ = udp.Close()
		return err
	}

	_ = udp.SetReadDeadline(time.Now().Add(c.cfg.HandshakeTimeout))
	stopWatchDone := make(chan struct{})
	var watchWG sync.WaitGroup
	watchWG.Add(1)
	go func() {
		defer watchWG.Done()
		select {
		case <-ctx.Done():
			_ = udp.SetReadDeadline(time.Now())
		case <-stopWatchDone:
		}
	}()
	stopWatch := sync.OnceFunc(func() {
		close(stopWatchDone)
		watchWG.Wait()
	})
	defer stopWatch()

	buf := make([]byte, 128)
	var localIP string
	var localPort uint16
	for {
		n, err := udp.Read(buf)
		if err != nil {
			stopWatch()
			_ = udp.Close()
			return err
		}
		if n == IPDiscoveryPacketSize && binary.BigEndian.Uint32(buf[4:8]) != ready.SSRC {
			continue
		}
		if ip, port, perr := ParseIPDiscoveryPacket(buf[:n]); perr == nil {
			localIP = ip
			localPort = port
			break
		}
	}
	stopWatch()
	_ = udp.SetReadDeadline(time.Time{})

	mode, err := c.chooseEncryptionMode(ready.Modes)
	if err != nil {
		_ = udp.Close()
		return err
	}

	c.mediaMu.Lock()
	if c.udpConn != nil {
		_ = c.udpConn.Close()
	}
	c.udpConn = udp
	c.ssrc = ready.SSRC
	c.mediaMu.Unlock()

	c.status.Store(uint32(StatusSelectingProtocol))
	return c.writeJSON(ctx, ws, OpSelectProtocol, SelectProtocolData{
		Protocol: "udp",
		Data: SelectProtocolUDPData{
			Address: localIP,
			Port:    localPort,
			Mode:    mode,
		},
	})
}

func (c *Connection) activateMedia(ctx context.Context, ws *websocket.Conn, desc SessionDescriptionData, wg *sync.WaitGroup) error {
	var (
		pCipher PacketCipher
		err     error
	)
	if desc.Mode == EncryptionAEADAES256GCMRTPSize {
		pCipher, err = NewAES256GCMRTPCipher(desc.SecretKey)
	} else if c.cfg.CustomCipher != nil {
		pCipher, err = c.cfg.CustomCipher(desc.Mode, desc.SecretKey)
	} else {
		err = fmt.Errorf("voice: unsupported encryption mode %q", desc.Mode)
	}
	if desc.Mode == EncryptionAEADAES256GCMRTPSize {
		clear(desc.SecretKey)
	}
	if err != nil {
		return err
	}

	c.mediaMu.Lock()
	if ctx.Err() != nil || c.udpConn == nil || c.closing.Load() {
		c.mediaMu.Unlock()
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return errors.New("voice: media transport closed before activation")
	}
	prevDave := c.dave
	localSSRC := c.ssrc
	c.mediaMu.Unlock()
	if prevDave != nil {
		_ = prevDave.Reset()
	}

	var dave *DAVECoordinator
	if c.cfg.DAVEEngine != nil {
		var kp []byte
		dave, kp, err = NewDAVECoordinator(
			desc.DaveProtocolVersion,
			c.cfg.UserID,
			c.ChannelID(),
			c.cfg.DAVEEngine,
			c.cfg.DAVEFailureTolerance,
		)
		if err != nil {
			return fmt.Errorf("voice: init DAVE session: %w", err)
		}
		c.syncDAVEState(dave, localSSRC)
		if len(kp) > 0 {
			_ = c.writeBinary(ctx, ws, OpDaveMLSKeyPackage, kp)
		}
	}

	seq, ts := randomRTPSeed()

	c.mediaMu.Lock()
	if ctx.Err() != nil || c.udpConn == nil || c.closing.Load() {
		c.mediaMu.Unlock()
		if dave != nil {
			_ = dave.Reset()
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return errors.New("voice: media transport closed before activation")
	}
	udp := c.udpConn
	c.mode = desc.Mode
	c.cipher = pCipher
	c.dave = dave
	c.sequence = seq
	c.timestamp = ts
	c.nonce = 0
	c.speaking = false
	c.mediaMu.Unlock()

	c.status.Store(uint32(StatusReady))
	c.readyOnce.Do(func() { close(c.readyCh) })
	c.startUDPLoops(ctx, ws, udp, pCipher, dave, wg)
	return nil
}

func (c *Connection) startUDPLoops(
	ctx context.Context,
	ws *websocket.Conn,
	udp net.Conn,
	pCipher PacketCipher,
	dave *DAVECoordinator,
	wg *sync.WaitGroup,
) {
	if udp == nil || pCipher == nil {
		return
	}
	loopCtx, cancel := context.WithCancel(ctx)
	c.mediaMu.Lock()
	if c.udpLoopCancel != nil {
		c.udpLoopCancel()
	}
	c.udpLoopCancel = cancel
	c.mediaMu.Unlock()

	wg.Add(2)
	go func() {
		defer wg.Done()
		c.udpKeepaliveLoop(loopCtx, udp)
	}()
	go func() {
		defer wg.Done()
		c.udpReadLoop(loopCtx, ws, udp, pCipher, dave)
	}()
}

func (c *Connection) handleBinary(ctx context.Context, ws *websocket.Conn, op VoiceOpcode, payload []byte) {
	dave := c.currentDAVE()
	if dave == nil {
		return
	}

	switch op {
	case OpDaveMLSExternalSender:
		if err := dave.OnExternalSender(payload); err != nil {
			c.logger.Warn("DAVE external sender failed", "err", err)
		}
	case OpDaveMLSProposals:
		roster := c.snapshotConnectedUsers()
		out, err := dave.OnProposals(payload, roster)
		if err != nil {
			c.logger.Warn("DAVE proposals failed", "err", err)
			return
		}
		c.dispatchDAVEOutbound(ctx, ws, out)
	case OpDaveMLSAnnounceCommitTransition:
		out, err := dave.OnAnnounceCommit(payload)
		if err != nil {
			c.logger.Warn("DAVE announce commit failed", "err", err)
			return
		}
		c.dispatchDAVEOutbound(ctx, ws, out)
	case OpDaveMLSWelcome:
		roster := c.snapshotConnectedUsers()
		out, err := dave.OnWelcome(payload, roster)
		if err != nil {
			c.logger.Warn("DAVE welcome failed", "err", err)
			return
		}
		c.dispatchDAVEOutbound(ctx, ws, out)
	}
}

func (c *Connection) syncDAVEState(dave *DAVECoordinator, localSSRC uint32) {
	if dave == nil {
		return
	}
	c.stateMu.RLock()
	users := make([]snowflake.ID, 0, len(c.connectedUsers))
	for uid := range c.connectedUsers {
		users = append(users, uid)
	}
	ssrcs := make([]uint32, 0, len(c.ssrcToUser))
	for ssrc := range c.ssrcToUser {
		ssrcs = append(ssrcs, ssrc)
	}
	c.stateMu.RUnlock()

	for _, uid := range users {
		if aerr := dave.AddUser(uid); aerr != nil {
			c.logger.Warn("DAVE add connected user failed", "user_id", uid, "err", aerr)
		}
	}
	if localSSRC != 0 {
		if aerr := dave.AssignSSRCToCodec(localSSRC, DAVECodecOpus); aerr != nil {
			c.logger.Warn("DAVE assign local SSRC codec failed", "ssrc", localSSRC, "err", aerr)
		}
	}
	for _, ssrc := range ssrcs {
		if aerr := dave.AssignSSRCToCodec(ssrc, DAVECodecOpus); aerr != nil {
			c.logger.Warn("DAVE assign remote SSRC codec failed", "ssrc", ssrc, "err", aerr)
		}
	}
}

func (c *Connection) dispatchDAVEOutbound(ctx context.Context, ws *websocket.Conn, out DAVEOutbound) {
	if out.InvalidTransition != nil || len(out.KeyPackage) > 0 {
		c.mediaMu.Lock()
		dave := c.dave
		localSSRC := c.ssrc
		c.mediaMu.Unlock()
		c.syncDAVEState(dave, localSSRC)
	}
	if out.TransitionReady != nil {
		_ = c.writeJSON(ctx, ws, OpDaveTransitionReady, DaveTransitionReadyData{
			TransitionID: *out.TransitionReady,
		})
	}
	if len(out.CommitWelcome) > 0 {
		_ = c.writeBinary(ctx, ws, OpDaveMLSCommitWelcome, out.CommitWelcome)
	}
	if out.InvalidTransition != nil {
		_ = c.writeJSON(ctx, ws, OpDaveMLSInvalidCommitWelcome, DaveInvalidCommitWelcomeData{
			TransitionID: *out.InvalidTransition,
		})
	}
	if len(out.KeyPackage) > 0 {
		_ = c.writeBinary(ctx, ws, OpDaveMLSKeyPackage, out.KeyPackage)
	}
}

func (c *Connection) udpKeepaliveLoop(ctx context.Context, udp net.Conn) {
	var buf [8]byte
	var counter uint32

	sendKA := func() {
		binary.LittleEndian.PutUint32(buf[:4], counter)
		counter++
		_, _ = udp.Write(buf[:])
	}

	sendKA()
	ticker := time.NewTicker(5 * time.Second)
	defer ticker.Stop()

	for {
		select {
		case <-ticker.C:
			sendKA()
		case <-ctx.Done():
			return
		}
	}
}

func (c *Connection) udpReadLoop(ctx context.Context, ws *websocket.Conn, udp net.Conn, pCipher PacketCipher, dave *DAVECoordinator) {
	if ctx.Err() != nil {
		return
	}
	_ = udp.SetReadDeadline(time.Time{})

	stopWatchDone := make(chan struct{})
	var watchWG sync.WaitGroup
	watchWG.Add(1)
	go func() {
		defer watchWG.Done()
		select {
		case <-ctx.Done():
			_ = udp.SetReadDeadline(time.Now())
		case <-stopWatchDone:
		}
	}()
	defer func() {
		close(stopWatchDone)
		watchWG.Wait()
	}()

	buf := make([]byte, 4096)
	daveDecBuf := make([]byte, 0, 1500)
	for {
		n, err := udp.Read(buf)
		if err != nil {
			if ctx.Err() != nil || c.closing.Load() {
				return
			}
			var netErr net.Error
			if errors.As(err, &netErr) && netErr.Timeout() {
				_ = udp.SetReadDeadline(time.Time{})
				continue
			}
			if errors.Is(err, net.ErrClosed) && c.forceFreshIdent.Load() {
				return
			}
			c.logger.Warn("voice UDP read error, triggering reconnect", "guild_id", c.cfg.GuildID, "err", err)
			c.closeMedia(false)
			_ = ws.Close(websocket.StatusGoingAway, "udp read error")
			return
		}
		raw := buf[:n]
		if len(raw) <= 12 {
			continue
		}
		if (raw[0]>>6) != 2 || (raw[1]&0x7F) != RTPPayloadTypeOpus {
			continue
		}

		rtpPkt, err := pCipher.OpenRTP(raw)
		if err != nil {
			continue
		}

		c.stateMu.RLock()
		uid := c.ssrcToUser[rtpPkt.SSRC]
		c.stateMu.RUnlock()

		payload := rtpPkt.Payload
		if dave != nil {
			if uid == 0 {
				continue
			}
			plain, ok, out, derr := dave.DecryptTo(daveDecBuf[:0], uid, payload)
			if derr != nil {
				c.logger.Warn("DAVE decrypt failed", "ssrc", rtpPkt.SSRC, "err", derr)
			}
			c.dispatchDAVEOutbound(ctx, ws, out)
			if !ok {
				continue
			}
			if len(plain) > 0 && (len(payload) == 0 || &plain[0] != &payload[0]) {
				daveDecBuf = plain
			}
			payload = plain
		}

		audio := ReceivedAudio{
			UserID:    uid,
			SSRC:      rtpPkt.SSRC,
			Sequence:  rtpPkt.Sequence,
			Timestamp: rtpPkt.Timestamp,
			Opus:      slices.Clone(payload),
		}
		select {
		case c.packetsCh <- audio:
		default:
		}
	}
}

func (c *Connection) heartbeatLoop(ctx context.Context, ws *websocket.Conn, interval time.Duration) {
	sendHB := func() error {
		if c.awaitingAck.Load() {
			_ = ws.Close(websocket.StatusGoingAway, "missed voice heartbeat ACK")
			return errors.New("voice: missed heartbeat ACK")
		}
		c.awaitingAck.Store(true)
		now := time.Now()
		c.hbMu.Lock()
		c.hbSentAt = now
		c.hbMu.Unlock()
		if err := c.writeJSON(ctx, ws, OpHeartbeat, HeartbeatData{
			T:      now.UnixMilli(),
			SeqAck: c.seq.Load(),
		}); err != nil {
			if ctx.Err() == nil {
				c.logger.Warn("voice heartbeat send failed, closing for reconnect", "guild_id", c.cfg.GuildID, "err", err)
				_ = ws.Close(websocket.StatusGoingAway, "voice heartbeat write failed")
			}
			return err
		}
		return nil
	}

	if err := sendHB(); err != nil {
		return
	}

	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ticker.C:
			if err := sendHB(); err != nil {
				return
			}
		case <-ctx.Done():
			return
		}
	}
}

func (c *Connection) effectiveWriteTimeout() time.Duration {
	if c != nil && c.writeTimeout > 0 {
		return c.writeTimeout
	}
	return 10 * time.Second
}

func (c *Connection) writeJSON(ctx context.Context, ws *websocket.Conn, op VoiceOpcode, d any) error {
	var rawData jsontext.Value
	if d != nil {
		b, err := jsonv2.Marshal(d)
		if err != nil {
			return err
		}
		rawData = b
	}
	frame, err := jsonv2.Marshal(VoicePacket{Op: op, Data: rawData})
	if err != nil {
		return err
	}
	c.writeMu.Lock()
	defer c.writeMu.Unlock()
	wctx, cancel := context.WithTimeout(ctx, c.effectiveWriteTimeout())
	defer cancel()
	return ws.Write(wctx, websocket.MessageText, frame)
}

func (c *Connection) writeBinary(ctx context.Context, ws *websocket.Conn, op VoiceOpcode, payload []byte) error {
	frame := BuildClientBinaryFrame(op, payload)
	c.writeMu.Lock()
	defer c.writeMu.Unlock()
	wctx, cancel := context.WithTimeout(ctx, c.effectiveWriteTimeout())
	defer cancel()
	return ws.Write(wctx, websocket.MessageBinary, frame)
}

func (c *Connection) chooseEncryptionMode(modes []EncryptionMode) (EncryptionMode, error) {
	if slices.Contains(modes, EncryptionAEADAES256GCMRTPSize) {
		return EncryptionAEADAES256GCMRTPSize, nil
	}
	if c.cfg.CustomCipher != nil {
		for _, m := range modes {
			if m == EncryptionAEADXChaCha20Poly1305RTPSize {
				return m, nil
			}
		}
	}
	return "", fmt.Errorf("voice: no compatible encryption mode in server offer %v", modes)
}

func (c *Connection) currentWS() *websocket.Conn {
	c.wsMu.RLock()
	ws := c.ws
	c.wsMu.RUnlock()
	return ws
}

func (c *Connection) setWS(ws *websocket.Conn) {
	c.wsMu.Lock()
	c.ws = ws
	c.wsMu.Unlock()
}

func (c *Connection) clearWS(ws *websocket.Conn) {
	c.wsMu.Lock()
	if c.ws == ws {
		c.ws = nil
	}
	c.wsMu.Unlock()
	_ = ws.Close(websocket.StatusGoingAway, "reconnect")
}

func (c *Connection) hasEstablishedMedia() bool {
	c.mediaMu.Lock()
	defer c.mediaMu.Unlock()
	return c.udpConn != nil && c.cipher != nil
}

func (c *Connection) currentDAVE() *DAVECoordinator {
	c.mediaMu.Lock()
	defer c.mediaMu.Unlock()
	return c.dave
}

func (c *Connection) closeMedia(permanent bool) {
	c.mediaMu.Lock()
	cancel := c.udpLoopCancel
	c.udpLoopCancel = nil
	udp := c.udpConn
	dave := c.dave
	c.udpConn = nil
	c.cipher = nil
	c.dave = nil
	c.mediaMu.Unlock()

	if cancel != nil {
		cancel()
	}
	if udp != nil {
		_ = udp.Close()
	}
	if permanent {
		c.daveCloseOnce.Do(func() {
			if dave != nil {
				_ = dave.Close()
			} else if c.cfg.DAVEEngine != nil {
				_ = c.cfg.DAVEEngine.Close()
			}
		})
	} else if dave != nil {
		_ = dave.Reset()
	}
}

func (c *Connection) snapshotConnectedUsers() []snowflake.ID {
	c.stateMu.RLock()
	defer c.stateMu.RUnlock()
	out := make([]snowflake.ID, 0, len(c.connectedUsers))
	for id := range c.connectedUsers {
		out = append(out, id)
	}
	return out
}

func (c *Connection) setFatalErr(err error) {
	c.errMu.Lock()
	if c.fatalErr == nil {
		c.fatalErr = err
	}
	c.errMu.Unlock()
}

func buildVoiceWSURL(endpoint string) (string, error) {
	raw := strings.TrimSpace(endpoint)
	if raw == "" {
		return "", errors.New("voice: empty endpoint")
	}
	if !strings.HasPrefix(raw, "ws://") && !strings.HasPrefix(raw, "wss://") {
		raw = "wss://" + raw
	}
	u, err := url.Parse(raw)
	if err != nil {
		return "", fmt.Errorf("voice: invalid endpoint %q: %w", endpoint, err)
	}
	if u.Scheme == "ws" {
		host := u.Hostname()
		ip := net.ParseIP(host)
		if host != "localhost" && (ip == nil || !ip.IsLoopback()) {
			return "", fmt.Errorf("voice: refusing insecure ws:// endpoint %q for non-loopback host", endpoint)
		}
	}
	q := u.Query()
	q.Set("v", strconv.Itoa(APIVersion))
	u.RawQuery = q.Encode()
	return u.String(), nil
}

func randomRTPSeed() (seq uint16, ts uint32) {
	var b [6]byte
	if _, err := rand.Read(b[:]); err == nil {
		return binary.BigEndian.Uint16(b[0:2]), binary.BigEndian.Uint32(b[2:6])
	}
	return 1, 960
}
