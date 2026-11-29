// Package voice implements Discord Voice Gateway v8 transport, UDP IP Discovery,
// RTP aead_aes256_gcm_rtpsize packet encryption/decryption, and the DAVE (MLS E2EE)
// protocol state machine primitives.
//
// Audio encoding/decoding (Opus codec, PCM mixing, or external FFmpeg pipelines)
// is intentionally left to the caller so the core module stays 100% pure Go.
package voice

import (
	"encoding/binary"
	"encoding/json/jsontext"
	jsonv2 "encoding/json/v2"
	"errors"
	"fmt"

	"github.com/discordgox/discord.go/option"
	"github.com/discordgox/discord.go/snowflake"
)

const (
	// APIVersion is the targeted Discord Voice Gateway version.
	APIVersion = 8
	// RTPPayloadTypeOpus is the RTP payload type number used for Opus audio on Discord.
	RTPPayloadTypeOpus byte = 0x78
	// OpusFrameSamples is the RTP timestamp increment per 20ms stereo 48kHz Opus frame.
	OpusFrameSamples uint32 = 960
)

// OpusSilenceFrame is the standard 3-byte Opus DTX silence frame used by Discord voice.
var OpusSilenceFrame = []byte{0xF8, 0xFF, 0xFE}

// VoiceOpcode identifies JSON and binary Voice Gateway v8 operations.
type VoiceOpcode uint8

const (
	// OpIdentify sends Voice Gateway Opcode 0 (Identify) to start a voice session.
	OpIdentify VoiceOpcode = 0
	// OpSelectProtocol sends Voice Gateway Opcode 1 (Select Protocol) to configure UDP encryption.
	OpSelectProtocol VoiceOpcode = 1
	// OpReady receives Voice Gateway Opcode 2 (Ready) with SSRC, UDP endpoint, and supported modes.
	OpReady VoiceOpcode = 2
	// OpHeartbeat sends Voice Gateway Opcode 3 (Heartbeat) to keep the voice connection alive.
	OpHeartbeat VoiceOpcode = 3
	// OpSessionDescription receives Voice Gateway Opcode 4 (Session Description) with the transport secret key.
	OpSessionDescription VoiceOpcode = 4
	// OpSpeaking sends or receives Voice Gateway Opcode 5 (Speaking) state updates.
	OpSpeaking VoiceOpcode = 5
	// OpHeartbeatACK receives Voice Gateway Opcode 6 (Heartbeat ACK) acknowledging a heartbeat.
	OpHeartbeatACK VoiceOpcode = 6
	// OpResume sends Voice Gateway Opcode 7 (Resume) to reconnect an interrupted voice session.
	OpResume VoiceOpcode = 7
	// OpHello receives Voice Gateway Opcode 8 (Hello) with the heartbeat interval.
	OpHello VoiceOpcode = 8
	// OpResumed receives Voice Gateway Opcode 9 (Resumed) after a successful Resume.
	OpResumed VoiceOpcode = 9
	// OpClientsConnect receives Voice Gateway Opcode 11 (Clients Connect) with connected user IDs.
	OpClientsConnect VoiceOpcode = 11
	// OpClientDisconnect receives Voice Gateway Opcode 13 (Client Disconnect) when a user leaves voice.
	OpClientDisconnect VoiceOpcode = 13

	// OpDavePrepareTransition receives Voice Gateway Opcode 21 (DAVE Prepare Transition).
	OpDavePrepareTransition VoiceOpcode = 21
	// OpDaveExecuteTransition receives Voice Gateway Opcode 22 (DAVE Execute Transition).
	OpDaveExecuteTransition VoiceOpcode = 22
	// OpDaveTransitionReady sends Voice Gateway Opcode 23 (DAVE Transition Ready).
	OpDaveTransitionReady VoiceOpcode = 23
	// OpDavePrepareEpoch receives Voice Gateway Opcode 24 (DAVE Prepare Epoch).
	OpDavePrepareEpoch VoiceOpcode = 24
	// OpDaveMLSExternalSender receives Voice Gateway Opcode 25 (DAVE MLS External Sender).
	OpDaveMLSExternalSender VoiceOpcode = 25
	// OpDaveMLSKeyPackage sends Voice Gateway Opcode 26 (DAVE MLS Key Package).
	OpDaveMLSKeyPackage VoiceOpcode = 26
	// OpDaveMLSProposals receives Voice Gateway Opcode 27 (DAVE MLS Proposals).
	OpDaveMLSProposals VoiceOpcode = 27
	// OpDaveMLSCommitWelcome sends Voice Gateway Opcode 28 (DAVE MLS Commit Welcome).
	OpDaveMLSCommitWelcome VoiceOpcode = 28
	// OpDaveMLSAnnounceCommitTransition receives Voice Gateway Opcode 29 (DAVE MLS Announce Commit Transition).
	OpDaveMLSAnnounceCommitTransition VoiceOpcode = 29
	// OpDaveMLSWelcome receives Voice Gateway Opcode 30 (DAVE MLS Welcome).
	OpDaveMLSWelcome VoiceOpcode = 30
	// OpDaveMLSInvalidCommitWelcome sends Voice Gateway Opcode 31 (DAVE MLS Invalid Commit Welcome).
	OpDaveMLSInvalidCommitWelcome VoiceOpcode = 31
)

// SpeakingFlags is the Discord Voice speaking state bitmask sent in Opcode 5.
type SpeakingFlags uint8

const (
	// SpeakingNone clears all active speaking flags.
	SpeakingNone SpeakingFlags = 0
	// SpeakingMicrophone indicates normal microphone voice transmission.
	SpeakingMicrophone SpeakingFlags = 1 << 0
	// SpeakingSoundshare indicates screen-share audio transmission.
	SpeakingSoundshare SpeakingFlags = 1 << 1
	// SpeakingPriority indicates priority speaker transmission.
	SpeakingPriority SpeakingFlags = 1 << 2
)

// EncryptionMode identifies a Discord Voice RTP transport encryption mode.
type EncryptionMode string

const (
	// EncryptionAEADAES256GCMRTPSize selects Discord's aead_aes256_gcm_rtpsize transport mode.
	EncryptionAEADAES256GCMRTPSize EncryptionMode = "aead_aes256_gcm_rtpsize"
	// EncryptionAEADXChaCha20Poly1305RTPSize selects Discord's aead_xchacha20_poly1305_rtpsize transport mode.
	EncryptionAEADXChaCha20Poly1305RTPSize EncryptionMode = "aead_xchacha20_poly1305_rtpsize"
)

// SecretKey encodes/decodes as a JSON byte-integer array (Discord's Voice v8 format)
// rather than Go's default base64 encoding for []byte.
type SecretKey []byte

// MarshalJSONTo encodes SecretKey as a JSON array of uint8 integers for encoding/json/v2.
func (k SecretKey) MarshalJSONTo(enc *jsontext.Encoder) error {
	ints := make([]uint8, len(k))
	copy(ints, k)
	if err := enc.WriteToken(jsontext.BeginArray); err != nil {
		return err
	}
	for _, b := range ints {
		if err := enc.WriteToken(jsontext.Uint(uint64(b))); err != nil {
			return err
		}
	}
	return enc.WriteToken(jsontext.EndArray)
}

// UnmarshalJSONFrom decodes a JSON array of byte-range integers into SecretKey for encoding/json/v2.
func (k *SecretKey) UnmarshalJSONFrom(dec *jsontext.Decoder) error {
	var raw []uint16
	if err := jsonv2.UnmarshalDecode(dec, &raw); err != nil {
		return err
	}
	out := make([]byte, len(raw))
	for i, v := range raw {
		if v > 255 {
			return fmt.Errorf("voice: secret_key byte[%d] out of range: %d", i, v)
		}
		out[i] = byte(v)
	}
	*k = out
	return nil
}

// MarshalJSON encodes SecretKey as a JSON integer array for encoding/json.
func (k SecretKey) MarshalJSON() ([]byte, error) { return jsonv2.Marshal(k) }

// UnmarshalJSON decodes a JSON integer array into SecretKey for encoding/json.
func (k *SecretKey) UnmarshalJSON(b []byte) error { return jsonv2.Unmarshal(b, k) }

// VoicePacket is the top-level JSON envelope on the Voice Gateway v8 WebSocket.
type VoicePacket struct {
	Op   VoiceOpcode            `json:"op"`
	Data jsontext.Value         `json:"d,omitzero"`
	Seq  option.Optional[int64] `json:"seq,omitzero"`
}

// IdentifyData carries the payload for Voice Gateway Opcode 0 (Identify).
type IdentifyData struct {
	ServerID               snowflake.ID `json:"server_id"`
	UserID                 snowflake.ID `json:"user_id"`
	SessionID              string       `json:"session_id"`
	Token                  string       `json:"token"`
	MaxDaveProtocolVersion int          `json:"max_dave_protocol_version,omitzero"`
}

// ResumeData carries the payload for Voice Gateway Opcode 7 (Resume).
type ResumeData struct {
	ServerID  snowflake.ID `json:"server_id"`
	SessionID string       `json:"session_id"`
	Token     string       `json:"token"`
	SeqAck    int64        `json:"seq_ack"`
}

// HelloData carries the payload for Voice Gateway Opcode 8 (Hello).
type HelloData struct {
	HeartbeatInterval float64 `json:"heartbeat_interval"`
}

// HeartbeatData carries the payload for Voice Gateway Opcode 3 (Heartbeat).
type HeartbeatData struct {
	T      int64 `json:"t"`
	SeqAck int64 `json:"seq_ack"`
}

// ReadyData carries the payload for Voice Gateway Opcode 2 (Ready).
type ReadyData struct {
	SSRC  uint32           `json:"ssrc"`
	IP    string           `json:"ip"`
	Port  uint16           `json:"port"`
	Modes []EncryptionMode `json:"modes"`
}

// SelectProtocolUDPData carries the UDP address, port, and cipher mode for SelectProtocolData.
type SelectProtocolUDPData struct {
	Address string         `json:"address"`
	Port    uint16         `json:"port"`
	Mode    EncryptionMode `json:"mode"`
}

// SelectProtocolData carries the payload for Voice Gateway Opcode 1 (Select Protocol).
type SelectProtocolData struct {
	Protocol string                `json:"protocol"`
	Data     SelectProtocolUDPData `json:"data"`
}

// SessionDescriptionData carries the payload for Voice Gateway Opcode 4 (Session Description).
type SessionDescriptionData struct {
	Mode                EncryptionMode `json:"mode"`
	SecretKey           SecretKey      `json:"secret_key"`
	DaveProtocolVersion int            `json:"dave_protocol_version,omitzero"`
}

// SpeakingData carries the payload for Voice Gateway Opcode 5 (Speaking).
type SpeakingData struct {
	Speaking SpeakingFlags                 `json:"speaking"`
	Delay    int                           `json:"delay,omitzero"`
	SSRC     uint32                        `json:"ssrc"`
	UserID   option.Optional[snowflake.ID] `json:"user_id,omitzero"`
}

// ClientsConnectData carries the payload for Voice Gateway Opcode 11 (Clients Connect).
type ClientsConnectData struct {
	UserIDs []snowflake.ID `json:"user_ids"`
}

// ClientDisconnectData carries the payload for Voice Gateway Opcode 13 (Client Disconnect).
type ClientDisconnectData struct {
	UserID snowflake.ID `json:"user_id"`
}

// DavePrepareTransitionData carries the payload for Voice Gateway Opcode 21 (DAVE Prepare Transition).
type DavePrepareTransitionData struct {
	ProtocolVersion int    `json:"protocol_version"`
	TransitionID    uint16 `json:"transition_id"`
}

// DaveExecuteTransitionData carries the payload for Voice Gateway Opcode 22 (DAVE Execute Transition).
type DaveExecuteTransitionData struct {
	TransitionID uint16 `json:"transition_id"`
}

// DaveTransitionReadyData carries the payload for Voice Gateway Opcode 23 (DAVE Transition Ready).
type DaveTransitionReadyData struct {
	TransitionID uint16 `json:"transition_id"`
}

// DavePrepareEpochData carries the payload for Voice Gateway Opcode 24 (DAVE Prepare Epoch).
type DavePrepareEpochData struct {
	ProtocolVersion int    `json:"protocol_version"`
	Epoch           uint64 `json:"epoch"`
}

// DaveInvalidCommitWelcomeData carries the payload for Voice Gateway Opcode 31 (DAVE MLS Invalid Commit Welcome).
type DaveInvalidCommitWelcomeData struct {
	TransitionID uint16 `json:"transition_id"`
}

// ParseServerBinaryFrame parses a server-to-client binary Voice Gateway v8 frame:
// [seq(uint16 big-endian) | opcode(uint8) | payload...].
func ParseServerBinaryFrame(b []byte) (seq uint16, op VoiceOpcode, payload []byte, err error) {
	if len(b) < 3 {
		return 0, 0, nil, errors.New("voice: binary frame shorter than 3-byte header")
	}
	seq = binary.BigEndian.Uint16(b[0:2])
	op = VoiceOpcode(b[2])
	payload = b[3:]
	return seq, op, payload, nil
}

// BuildClientBinaryFrame encodes a client-to-server binary Voice Gateway v8 frame:
// [opcode(uint8) | payload...].
func BuildClientBinaryFrame(op VoiceOpcode, payload []byte) []byte {
	out := make([]byte, 1+len(payload))
	out[0] = byte(op)
	copy(out[1:], payload)
	return out
}
