package voice

import (
	"bytes"
	"encoding/binary"
	"errors"
	"sync"

	"github.com/discordgox/discordgox/snowflake"
)

const (
	// DAVEMagicMarker is the 2-byte big-endian footer (0xFAFA) terminating DAVE-encrypted frames.
	DAVEMagicMarker uint16 = 0xFAFA
	// DefaultDecryptionFailureTolerance matches discord.js's consecutive decrypt
	// failure threshold before triggering DAVE invalid-transition recovery.
	DefaultDecryptionFailureTolerance = 36
	daveTransitionExpirySeconds       = 10
)

const (
	// MediaAudio identifies an audio media stream in DAVE operations.
	MediaAudio uint8 = 0
	// MediaVideo identifies a video media stream in DAVE operations.
	MediaVideo uint8 = 1
	// DAVECodecOpus identifies the Opus codec passed to DAVEEngine.AssignSSRCToCodec.
	DAVECodecOpus uint8 = 1
)

// IsDAVEFrame reports whether packet ends with the 2-byte DAVE magic marker 0xFAFA.
func IsDAVEFrame(packet []byte) bool {
	return len(packet) > 2 && packet[len(packet)-2] == 0xFA && packet[len(packet)-1] == 0xFA
}

// AppendULEB128 appends an unsigned LEB128 varint (used by DAVE media frame trailers) to dst.
func AppendULEB128(dst []byte, v uint64) []byte {
	for {
		b := byte(v & 0x7f)
		v >>= 7
		if v != 0 {
			b |= 0x80
		}
		dst = append(dst, b)
		if v == 0 {
			return dst
		}
	}
}

// ReadULEB128 decodes an unsigned LEB128 varint from src.
func ReadULEB128(src []byte) (val uint64, n int, err error) {
	var shift uint
	for i, b := range src {
		if i >= 10 || (i == 9 && b > 1) {
			return 0, 0, errors.New("voice: uleb128 overflow")
		}
		val |= uint64(b&0x7f) << shift
		if b&0x80 == 0 {
			return val, i + 1, nil
		}
		shift += 7
	}
	return 0, 0, errors.New("voice: truncated uleb128")
}

// DAVEEngine abstracts the underlying MLS / AES-GCM E2EE cryptographic backend
// (such as bindings to libdave / RFC 9420 MLS) driven by DAVECoordinator.
//
// AddUser and AssignSSRCToCodec must tolerate idempotent re-synchronization after
// reconnects or mid-session Reinit calls (OpDavePrepareEpoch / invalid transition).
type DAVEEngine interface {
	MaxProtocolVersion() int
	Reinit(protocolVersion int, userID, channelID snowflake.ID) (keyPackage []byte, err error)
	Reset() error
	Close() error
	Ready() bool
	CanEncrypt() bool
	CanPassthrough(userID snowflake.ID) bool
	SetPassthroughMode(enabled bool, expirySeconds int)
	SetExternalSender(externalSender []byte) error
	AddUser(userID snowflake.ID) error
	RemoveUser(userID snowflake.ID)
	AssignSSRCToCodec(ssrc uint32, codec uint8) error
	ProcessProposals(opType uint8, proposals []byte, recognizedUserIDs []snowflake.ID) (commit, welcome []byte, err error)
	ProcessCommit(commit []byte) error
	ProcessWelcome(welcome []byte, recognizedUserIDs []snowflake.ID) error
	PrepareTransition(transitionID uint16, protocolVersion int) error
	ExecuteTransition(transitionID uint16) (bool, error)
	EncryptAudio(opus []byte) ([]byte, error)
	DecryptAudio(userID snowflake.ID, frame []byte) ([]byte, error)
}

// DAVEBufferEngine is an optional extension interface that DAVEEngine
// implementations may satisfy to encrypt and decrypt into caller-provided
// buffers without per-frame heap allocations.
type DAVEBufferEngine interface {
	EncryptAudioTo(dst, opus []byte) ([]byte, error)
	DecryptAudioTo(dst []byte, userID snowflake.ID, frame []byte) ([]byte, error)
}

// DAVEOutbound carries protocol actions produced by DAVECoordinator that the
// Voice WebSocket connection should transmit to Discord.
type DAVEOutbound struct {
	TransitionReady   *uint16
	InvalidTransition *uint16
	Transitioned      *uint16
	KeyPackage        []byte
	CommitWelcome     []byte
}

// DAVECoordinator implements the Discord DAVE protocol transition and MLS group
// coordination state machine on top of a pluggable DAVEEngine.
type DAVECoordinator struct {
	mu                  sync.Mutex
	userID              snowflake.ID
	channelID           snowflake.ID
	protocolVersion     int
	downgraded          bool
	reinitializing      bool
	lastTransitionID    *uint16
	pendingTransitions  map[uint16]int
	consecutiveFailures int
	failureTolerance    int
	engine              DAVEEngine
}

// NewDAVECoordinator creates a DAVE session coordinator and initializes epoch keys
// when protocolVersion > 0 and engine != nil, returning any initial KeyPackage.
func NewDAVECoordinator(
	protocolVersion int,
	userID, channelID snowflake.ID,
	engine DAVEEngine,
	failureTolerance int,
) (*DAVECoordinator, []byte, error) {
	if failureTolerance <= 0 {
		failureTolerance = DefaultDecryptionFailureTolerance
	}
	d := &DAVECoordinator{
		userID:             userID,
		channelID:          channelID,
		protocolVersion:    protocolVersion,
		downgraded:         protocolVersion == 0,
		pendingTransitions: make(map[uint16]int),
		failureTolerance:   failureTolerance,
		engine:             engine,
	}
	if engine == nil {
		return d, nil, nil
	}
	kp, err := d.reinitLocked()
	return d, kp, err
}

func (d *DAVECoordinator) availableLocked() bool {
	return d.engine != nil && d.protocolVersion > 0 && !d.downgraded
}

// SetChannelID updates the channel ID associated with the DAVE session so
// subsequent MLS reinitializations target the new channel after a channel move.
func (d *DAVECoordinator) SetChannelID(channelID snowflake.ID) {
	if d == nil || channelID == 0 {
		return
	}
	d.mu.Lock()
	d.channelID = channelID
	d.mu.Unlock()
}

func (d *DAVECoordinator) reinitLocked() ([]byte, error) {
	clear(d.pendingTransitions)
	if d.engine == nil {
		return nil, nil
	}
	if d.protocolVersion > 0 {
		kp, err := d.engine.Reinit(d.protocolVersion, d.userID, d.channelID)
		if err != nil {
			return nil, err
		}
		if d.downgraded {
			d.engine.SetPassthroughMode(true, 0)
		}
		return kp, nil
	}
	if err := d.engine.Reset(); err != nil {
		return nil, err
	}
	d.engine.SetPassthroughMode(true, 0)
	return nil, nil
}

// PrepareTransition registers a pending DAVE protocol transition from Opcode 21 and
// executes transition ID 0 immediately when received, returning outbound frames to send.
func (d *DAVECoordinator) PrepareTransition(data DavePrepareTransitionData) (DAVEOutbound, error) {
	d.mu.Lock()
	defer d.mu.Unlock()

	var out DAVEOutbound
	if d.engine == nil {
		return out, nil
	}

	d.pendingTransitions[data.TransitionID] = data.ProtocolVersion
	if err := d.engine.PrepareTransition(data.TransitionID, data.ProtocolVersion); err != nil {
		delete(d.pendingTransitions, data.TransitionID)
		return out, err
	}
	if data.ProtocolVersion == 0 {
		d.engine.SetPassthroughMode(true, 0)
	}

	if data.TransitionID == 0 {
		ok, err := d.executeTransitionLocked(0)
		if ok {
			tid := uint16(0)
			out.Transitioned = &tid
		}
		return out, err
	}

	tid := data.TransitionID
	out.TransitionReady = &tid
	return out, nil
}

// ExecuteTransition applies a previously prepared DAVE transition ID from Opcode 22
// and reports whether the transition existed and executed.
func (d *DAVECoordinator) ExecuteTransition(transitionID uint16) (bool, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.executeTransitionLocked(transitionID)
}

func (d *DAVECoordinator) executeTransitionLocked(transitionID uint16) (bool, error) {
	targetVer, exists := d.pendingTransitions[transitionID]
	if !exists || d.engine == nil {
		return false, nil
	}
	delete(d.pendingTransitions, transitionID)

	if transitionID != 0 {
		ok, err := d.engine.ExecuteTransition(transitionID)
		if err != nil || !ok {
			return false, err
		}
	}

	oldVer := d.protocolVersion
	d.protocolVersion = targetVer
	if oldVer != targetVer && targetVer == 0 {
		d.downgraded = true
	} else if transitionID > 0 && d.downgraded {
		d.downgraded = false
		d.engine.SetPassthroughMode(false, daveTransitionExpirySeconds)
	}

	d.reinitializing = false
	tid := transitionID
	d.lastTransitionID = &tid
	return true, nil
}

// PrepareEpoch resets and reinitializes the DAVE MLS group for epoch 1 (Opcode 24),
// returning any generated KeyPackage in DAVEOutbound.
func (d *DAVECoordinator) PrepareEpoch(data DavePrepareEpochData) (DAVEOutbound, error) {
	d.mu.Lock()
	defer d.mu.Unlock()

	var out DAVEOutbound
	if d.engine == nil || data.Epoch != 1 {
		return out, nil
	}
	d.protocolVersion = data.ProtocolVersion
	d.downgraded = data.ProtocolVersion == 0
	kp, err := d.reinitLocked()
	if err != nil {
		return out, err
	}
	out.KeyPackage = kp
	return out, nil
}

// OnExternalSender sets the MLS external sender credential from Opcode 25.
func (d *DAVECoordinator) OnExternalSender(payload []byte) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.engine == nil {
		return nil
	}
	return d.engine.SetExternalSender(payload)
}

// OnProposals processes binary MLS proposals from Opcode 27 against connectedUsers
// and returns any resulting CommitWelcome payload in DAVEOutbound.
func (d *DAVECoordinator) OnProposals(payload []byte, connectedUsers []snowflake.ID) (DAVEOutbound, error) {
	d.mu.Lock()
	defer d.mu.Unlock()

	var out DAVEOutbound
	if d.engine == nil {
		return out, nil
	}
	if len(payload) < 1 {
		return out, errors.New("voice: empty DAVE MLS proposals frame")
	}

	roster := recognizedRoster(connectedUsers, d.userID)
	commit, welcome, err := d.engine.ProcessProposals(payload[0], payload[1:], roster)
	if err != nil {
		return out, err
	}
	if len(commit) > 0 {
		if len(welcome) > 0 {
			combined := make([]byte, len(commit)+len(welcome))
			copy(combined, commit)
			copy(combined[len(commit):], welcome)
			out.CommitWelcome = combined
		} else {
			out.CommitWelcome = commit
		}
	}
	return out, nil
}

// OnAnnounceCommit processes a binary MLS commit transition from Opcode 29, preparing
// the transition or returning invalid-transition recovery actions on failure.
func (d *DAVECoordinator) OnAnnounceCommit(payload []byte) (DAVEOutbound, error) {
	d.mu.Lock()
	defer d.mu.Unlock()

	var out DAVEOutbound
	if d.engine == nil {
		return out, nil
	}
	if len(payload) < 2 {
		return out, errors.New("voice: malformed DAVE announce commit frame")
	}
	tid := binary.BigEndian.Uint16(payload[0:2])
	if err := d.engine.ProcessCommit(payload[2:]); err != nil {
		out = d.recoverFromInvalidTransitionLocked(tid)
		return out, nil
	}
	if err := d.engine.PrepareTransition(tid, d.protocolVersion); err != nil {
		return out, err
	}
	if tid == 0 {
		d.reinitializing = false
		d.lastTransitionID = &tid
		out.Transitioned = &tid
	} else {
		d.pendingTransitions[tid] = d.protocolVersion
		out.TransitionReady = &tid
	}
	return out, nil
}

// OnWelcome processes a binary MLS welcome message from Opcode 30 against connectedUsers,
// preparing the transition or returning invalid-transition recovery actions on failure.
func (d *DAVECoordinator) OnWelcome(payload []byte, connectedUsers []snowflake.ID) (DAVEOutbound, error) {
	d.mu.Lock()
	defer d.mu.Unlock()

	var out DAVEOutbound
	if d.engine == nil {
		return out, nil
	}
	if len(payload) < 2 {
		return out, errors.New("voice: malformed DAVE welcome frame")
	}
	tid := binary.BigEndian.Uint16(payload[0:2])
	roster := recognizedRoster(connectedUsers, d.userID)
	if err := d.engine.ProcessWelcome(payload[2:], roster); err != nil {
		out = d.recoverFromInvalidTransitionLocked(tid)
		return out, nil
	}
	if err := d.engine.PrepareTransition(tid, d.protocolVersion); err != nil {
		return out, err
	}
	if tid == 0 {
		d.reinitializing = false
		d.lastTransitionID = &tid
		out.Transitioned = &tid
	} else {
		d.pendingTransitions[tid] = d.protocolVersion
		out.TransitionReady = &tid
	}
	return out, nil
}

func (d *DAVECoordinator) recoverFromInvalidTransitionLocked(tid uint16) DAVEOutbound {
	d.reinitializing = true
	d.consecutiveFailures = 0
	kp, _ := d.reinitLocked()
	idCopy := tid
	return DAVEOutbound{
		InvalidTransition: &idCopy,
		KeyPackage:        kp,
	}
}

// Encrypt wraps an Opus frame with DAVE E2EE when active. Returns (nil, false, nil)
// when DAVE expects outgoing frames to be dropped until key transition executes.
func (d *DAVECoordinator) Encrypt(opus []byte) ([]byte, bool, error) {
	return d.EncryptTo(nil, opus)
}

// EncryptTo wraps an Opus frame with DAVE E2EE using dst when the engine
// implements DAVEBufferEngine, falling back to EncryptAudio otherwise.
func (d *DAVECoordinator) EncryptTo(dst, opus []byte) ([]byte, bool, error) {
	d.mu.Lock()
	defer d.mu.Unlock()

	if !d.availableLocked() || !d.engine.Ready() || bytes.Equal(opus, OpusSilenceFrame) {
		return opus, true, nil
	}
	if !d.engine.CanEncrypt() {
		return nil, false, nil
	}
	var (
		enc []byte
		err error
	)
	if be, ok := d.engine.(DAVEBufferEngine); ok {
		enc, err = be.EncryptAudioTo(dst, opus)
	} else {
		enc, err = d.engine.EncryptAudio(opus)
	}
	if err != nil {
		return nil, false, err
	}
	return enc, true, nil
}

// Decrypt unwraps an incoming DAVE media frame when active. When consecutive decryption
// failures exceed failureTolerance after a transition, it emits an invalid-transition recovery DAVEOutbound.
func (d *DAVECoordinator) Decrypt(userID snowflake.ID, frame []byte) ([]byte, bool, DAVEOutbound, error) {
	return d.DecryptTo(nil, userID, frame)
}

// DecryptTo unwraps an incoming DAVE media frame using dst when the engine
// implements DAVEBufferEngine, falling back to DecryptAudio otherwise.
func (d *DAVECoordinator) DecryptTo(dst []byte, userID snowflake.ID, frame []byte) ([]byte, bool, DAVEOutbound, error) {
	d.mu.Lock()
	defer d.mu.Unlock()

	var out DAVEOutbound
	if d.engine == nil || bytes.Equal(frame, OpusSilenceFrame) {
		return frame, true, out, nil
	}

	canDecrypt := d.engine.Ready() && (d.availableLocked() || d.engine.CanPassthrough(userID))
	if !canDecrypt {
		if d.availableLocked() || IsDAVEFrame(frame) {
			return nil, false, out, nil
		}
		return frame, true, out, nil
	}

	var (
		plain []byte
		err   error
	)
	if be, ok := d.engine.(DAVEBufferEngine); ok {
		plain, err = be.DecryptAudioTo(dst, userID, frame)
	} else {
		plain, err = d.engine.DecryptAudio(userID, frame)
	}
	if err == nil {
		d.consecutiveFailures = 0
		return plain, true, out, nil
	}

	if !d.availableLocked() || d.reinitializing || len(d.pendingTransitions) > 0 {
		return nil, false, out, nil
	}

	d.consecutiveFailures++
	if d.consecutiveFailures > d.failureTolerance {
		if d.lastTransitionID == nil {
			return nil, false, out, err
		}
		out = d.recoverFromInvalidTransitionLocked(*d.lastTransitionID)
	}
	return nil, false, out, nil
}

// AddUser notifies the underlying DAVEEngine that userID joined the voice session.
func (d *DAVECoordinator) AddUser(userID snowflake.ID) error {
	if d == nil || userID == 0 {
		return nil
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.engine == nil {
		return nil
	}
	return d.engine.AddUser(userID)
}

// RemoveUser notifies the underlying DAVEEngine that userID left the voice session.
func (d *DAVECoordinator) RemoveUser(userID snowflake.ID) {
	if d == nil || userID == 0 {
		return
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.engine == nil {
		return
	}
	d.engine.RemoveUser(userID)
}

// AssignSSRCToCodec binds an incoming or outgoing SSRC to codec on the DAVEEngine.
func (d *DAVECoordinator) AssignSSRCToCodec(ssrc uint32, codec uint8) error {
	if d == nil || ssrc == 0 {
		return nil
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.engine == nil {
		return nil
	}
	return d.engine.AssignSSRCToCodec(ssrc, codec)
}

// Reset tears down the underlying DAVE session state.
func (d *DAVECoordinator) Reset() error {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.engine == nil {
		return nil
	}
	return d.engine.Reset()
}

// Close releases all resources held by the underlying DAVEEngine.
func (d *DAVECoordinator) Close() error {
	if d == nil {
		return nil
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	clear(d.pendingTransitions)
	if d.engine == nil {
		return nil
	}
	return d.engine.Close()
}

func recognizedRoster(connected []snowflake.ID, self snowflake.ID) []snowflake.ID {
	seen := make(map[snowflake.ID]struct{}, len(connected)+1)
	out := make([]snowflake.ID, 0, len(connected)+1)
	for _, id := range connected {
		if id == 0 {
			continue
		}
		if _, exists := seen[id]; !exists {
			seen[id] = struct{}{}
			out = append(out, id)
		}
	}
	if self != 0 {
		if _, exists := seen[self]; !exists {
			out = append(out, self)
		}
	}
	return out
}
