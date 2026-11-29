package types

import (
	"encoding/json/jsontext"

	"github.com/discordgox/discordgox/bitfield"
	"github.com/discordgox/discordgox/option"
	"github.com/discordgox/discordgox/snowflake"
)

// GatewayOpcode identifies the operation type of a Discord Gateway frame.
type GatewayOpcode uint8

const (
	// GatewayOpDispatch is opcode 0. The server sends it for an event dispatch.
	GatewayOpDispatch GatewayOpcode = 0
	// GatewayOpHeartbeat is opcode 1. Either side sends it to keep the connection alive.
	GatewayOpHeartbeat GatewayOpcode = 1
	// GatewayOpIdentify is opcode 2. The client sends it to start a new session.
	GatewayOpIdentify GatewayOpcode = 2
	// GatewayOpPresenceUpdate is opcode 3. The client sends it to update its presence.
	GatewayOpPresenceUpdate GatewayOpcode = 3
	// GatewayOpVoiceStateUpdate is opcode 4. The client sends it to join, move or leave a voice channel.
	GatewayOpVoiceStateUpdate GatewayOpcode = 4
	// GatewayOpResume is opcode 6. The client sends it to resume a dropped session.
	GatewayOpResume GatewayOpcode = 6
	// GatewayOpReconnect is opcode 7. The server sends it to ask the client to reconnect and resume.
	GatewayOpReconnect GatewayOpcode = 7
	// GatewayOpRequestGuildMembers is opcode 8. The client sends it to request guild member chunks.
	GatewayOpRequestGuildMembers GatewayOpcode = 8
	// GatewayOpInvalidSession is opcode 9. The server sends it when the session is invalid.
	GatewayOpInvalidSession GatewayOpcode = 9
	// GatewayOpHello is opcode 10. The server sends it after connect with the heartbeat interval.
	GatewayOpHello GatewayOpcode = 10
	// GatewayOpHeartbeatACK is opcode 11. The server sends it to acknowledge a heartbeat.
	GatewayOpHeartbeatACK GatewayOpcode = 11
	// GatewayOpRequestSoundboardSounds is opcode 31. The client sends it to request soundboard sounds for guilds.
	GatewayOpRequestSoundboardSounds GatewayOpcode = 31
)

// GatewayCloseCode represents Discord's documented WebSocket close codes.
type GatewayCloseCode int

const (
	// GatewayCloseUnknownError is close code 4000: an unknown error occurred.
	GatewayCloseUnknownError GatewayCloseCode = 4000
	// GatewayCloseUnknownOpcode is close code 4001: the client sent an invalid opcode or payload.
	GatewayCloseUnknownOpcode GatewayCloseCode = 4001
	// GatewayCloseDecodeError is close code 4002: the client sent an invalid payload.
	GatewayCloseDecodeError GatewayCloseCode = 4002
	// GatewayCloseNotAuthenticated is close code 4003: the client sent a payload before identifying.
	GatewayCloseNotAuthenticated GatewayCloseCode = 4003
	// GatewayCloseAuthenticationFailed is close code 4004: the token is invalid.
	GatewayCloseAuthenticationFailed GatewayCloseCode = 4004
	// GatewayCloseAlreadyAuthenticated is close code 4005: the client sent more than one Identify.
	GatewayCloseAlreadyAuthenticated GatewayCloseCode = 4005
	// GatewayCloseInvalidSeq is close code 4007: the sequence number sent on resume was invalid.
	GatewayCloseInvalidSeq GatewayCloseCode = 4007
	// GatewayCloseRateLimited is close code 4008: the client is sending payloads too quickly.
	GatewayCloseRateLimited GatewayCloseCode = 4008
	// GatewayCloseSessionTimedOut is close code 4009: the session timed out.
	GatewayCloseSessionTimedOut GatewayCloseCode = 4009
	// GatewayCloseInvalidShard is close code 4010: the shard sent in Identify was invalid.
	GatewayCloseInvalidShard GatewayCloseCode = 4010
	// GatewayCloseShardingRequired is close code 4011: the session would handle too many guilds and needs sharding.
	GatewayCloseShardingRequired GatewayCloseCode = 4011
	// GatewayCloseInvalidAPIVersion is close code 4012: the gateway API version is invalid.
	GatewayCloseInvalidAPIVersion GatewayCloseCode = 4012
	// GatewayCloseInvalidIntents is close code 4013: the intents value is invalid.
	GatewayCloseInvalidIntents GatewayCloseCode = 4013
	// GatewayCloseDisallowedIntents is close code 4014: the client requested intents it is not approved for.
	GatewayCloseDisallowedIntents GatewayCloseCode = 4014
)

// CanReconnect reports whether the client is permitted by Discord to reconnect after this close code.
func (c GatewayCloseCode) CanReconnect() bool {
	switch c {
	case GatewayCloseAuthenticationFailed,
		GatewayCloseInvalidShard,
		GatewayCloseShardingRequired,
		GatewayCloseInvalidAPIVersion,
		GatewayCloseInvalidIntents,
		GatewayCloseDisallowedIntents:
		return false
	default:
		return true
	}
}

// GatewayPayload is the envelope for every sent and received Gateway JSON frame.
type GatewayPayload struct {
	Op   GatewayOpcode          `json:"op"`
	Data jsontext.Value         `json:"d,omitzero"`
	Seq  option.Nullable[int64] `json:"s,omitzero"`
	Type string                 `json:"t,omitzero"`
}

// SessionStartLimit reports remaining Gateway IDENTIFY quota returned by GET /gateway/bot.
type SessionStartLimit struct {
	Total          int `json:"total"`
	Remaining      int `json:"remaining"`
	ResetAfter     int `json:"reset_after"`
	MaxConcurrency int `json:"max_concurrency"`
}

// GatewayBotResponse represents the response from GET /gateway/bot.
type GatewayBotResponse struct {
	URL               string            `json:"url"`
	Shards            int               `json:"shards"`
	SessionStartLimit SessionStartLimit `json:"session_start_limit"`
}

// GatewayHelloData is the payload of Gateway Opcode 10 (Hello).
type GatewayHelloData struct {
	HeartbeatInterval int `json:"heartbeat_interval"`
}

// IdentifyProperties identifies client OS/library metadata in Opcode 2 (Identify).
type IdentifyProperties struct {
	OS      string `json:"os"`
	Browser string `json:"browser"`
	Device  string `json:"device"`
}

// IdentifyData represents the payload for Gateway Opcode 2 (Identify).
type IdentifyData struct {
	Token          string                     `json:"token"`
	Properties     IdentifyProperties         `json:"properties"`
	Compress       option.Optional[bool]      `json:"compress,omitzero"`
	LargeThreshold option.Optional[int]       `json:"large_threshold,omitzero"`
	Shard          *[2]int                    `json:"shard,omitzero"`
	Presence       *GatewayPresenceUpdateData `json:"presence,omitzero"`
	Intents        bitfield.Intents           `json:"intents"`
}

// ResumeData represents the payload for Gateway Opcode 6 (Resume).
type ResumeData struct {
	Token     string `json:"token"`
	SessionID string `json:"session_id"`
	Seq       int64  `json:"seq"`
}

// PartialApplicationData represents the minimal application identity included in Gateway READY payloads.
type PartialApplicationData struct {
	ID    snowflake.ID `json:"id"`
	Flags uint64       `json:"flags,omitzero"`
}

// ReadyDispatchData represents the Gateway READY dispatch event payload.
type ReadyDispatchData struct {
	Version          int                     `json:"v"`
	User             UserData                `json:"user"`
	Guilds           []UnavailableGuild      `json:"guilds"`
	SessionID        string                  `json:"session_id"`
	ResumeGatewayURL string                  `json:"resume_gateway_url"`
	Shard            *[2]int                 `json:"shard,omitzero"`
	Application      *PartialApplicationData `json:"application,omitzero"`
}
