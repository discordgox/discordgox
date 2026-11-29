// Package snowflake implements Discord's 64-bit Snowflake ID type and helpers.
package snowflake

import (
	"encoding/json/jsontext"
	jsonv2 "encoding/json/v2"
	"fmt"
	"strconv"
	"time"
)

// DiscordEpoch is the first second of 2015 in Unix milliseconds (2015-01-01T00:00:00Z).
const DiscordEpoch int64 = 1420070400000

// ID represents a Discord 64-bit Snowflake identifier.
// It is stored in memory as uint64 and serialized to/from JSON as a decimal string.
type ID uint64

// Parse parses a decimal string representation of a Discord Snowflake ID.
func Parse(s string) (ID, error) {
	v, err := strconv.ParseUint(s, 10, 64)
	if err != nil {
		return 0, fmt.Errorf("snowflake: invalid ID %q: %w", s, err)
	}
	return ID(v), nil
}

// MustParse parses a decimal string representation of a Snowflake ID and panics on error.
func MustParse(s string) ID {
	id, err := Parse(s)
	if err != nil {
		panic(err)
	}
	return id
}

// FromTime constructs a Snowflake ID at the start of the given timestamp with zeroed worker/process/increment bits.
// Timestamps before DiscordEpoch clamp to 0.
func FromTime(t time.Time) ID {
	ms := t.UnixMilli() - DiscordEpoch
	if ms <= 0 {
		return 0
	}
	return ID(uint64(ms) << 22)
}

// IsZero reports whether the Snowflake ID is 0, enabling encoding/json/v2 omitzero tags.
func (id ID) IsZero() bool {
	return id == 0
}

// Valid reports whether the Snowflake ID is non-zero.
func (id ID) Valid() bool {
	return id != 0
}

// String returns the decimal string representation of the Snowflake ID.
func (id ID) String() string {
	return strconv.FormatUint(uint64(id), 10)
}

// TimestampMillis returns the creation timestamp in Unix milliseconds.
func (id ID) TimestampMillis() int64 {
	return int64(id>>22) + DiscordEpoch
}

// CreatedAt returns the UTC creation time encoded in the Snowflake ID.
func (id ID) CreatedAt() time.Time {
	return time.UnixMilli(id.TimestampMillis()).UTC()
}

// WorkerID returns the internal worker ID (5 bits: 17..21).
func (id ID) WorkerID() uint8 {
	return uint8((id & 0x3E0000) >> 17)
}

// ProcessID returns the internal process ID (5 bits: 12..16).
func (id ID) ProcessID() uint8 {
	return uint8((id & 0x1F000) >> 12)
}

// Increment returns the per-process increment sequence (12 bits: 0..11).
func (id ID) Increment() uint16 {
	return uint16(id & 0xFFF)
}

// DefaultAvatarIndex returns the default avatar index (0..5) for a user Snowflake ID.
func (id ID) DefaultAvatarIndex() int {
	return int((id >> 22) % 6)
}

// GuildAllChannelsID returns id - 1, used by Discord application command permissions
// to target all channels in a guild. Returns 0 if id is 0.
func (id ID) GuildAllChannelsID() ID {
	if id == 0 {
		return 0
	}
	return id - 1
}

// UserMention formats the ID as a Discord user mention (<@id>).
func (id ID) UserMention() string {
	return "<@" + id.String() + ">"
}

// ChannelMention formats the ID as a Discord channel mention (<#id>).
func (id ID) ChannelMention() string {
	return "<#" + id.String() + ">"
}

// RoleMention formats the ID as a Discord role mention (<@&id>).
func (id ID) RoleMention() string {
	return "<@&" + id.String() + ">"
}

// MarshalJSONTo writes the Snowflake ID as a JSON string token.
func (id ID) MarshalJSONTo(enc *jsontext.Encoder) error {
	return enc.WriteToken(jsontext.String(id.String()))
}

// UnmarshalJSONFrom decodes a Snowflake ID from a JSON string, unsigned integer, or null token.
func (id *ID) UnmarshalJSONFrom(dec *jsontext.Decoder) error {
	switch dec.PeekKind() {
	case jsontext.KindNull:
		if _, err := dec.ReadToken(); err != nil {
			return err
		}
		*id = 0
		return nil
	case jsontext.KindString:
		tok, err := dec.ReadToken()
		if err != nil {
			return err
		}
		s := tok.String()
		if s == "" || s == "null" {
			*id = 0
			return nil
		}
		parsed, err := Parse(s)
		if err != nil {
			return err
		}
		*id = parsed
		return nil
	case jsontext.KindNumber:
		tok, err := dec.ReadToken()
		if err != nil {
			return err
		}
		u, err := tok.Uint()
		if err != nil {
			return fmt.Errorf("snowflake: invalid numeric ID: %w", err)
		}
		*id = ID(u)
		return nil
	default:
		tok, err := dec.ReadToken()
		if err != nil {
			return err
		}
		return fmt.Errorf("snowflake: unexpected JSON token %s", tok.Kind())
	}
}

// MarshalJSON implements json.Marshaler for compatibility with encoding/json v1 callers.
func (id ID) MarshalJSON() ([]byte, error) {
	return jsonv2.Marshal(id)
}

// UnmarshalJSON implements json.Unmarshaler for compatibility with encoding/json v1 callers.
func (id *ID) UnmarshalJSON(data []byte) error {
	return jsonv2.Unmarshal(data, id)
}

// AppendText implements encoding.TextAppender so map[snowflake.ID]V encodes with minimal allocations.
func (id ID) AppendText(b []byte) ([]byte, error) {
	return strconv.AppendUint(b, uint64(id), 10), nil
}

// MarshalText implements encoding.TextMarshaler so ID can serve as a JSON map key.
func (id ID) MarshalText() ([]byte, error) {
	return id.AppendText(nil)
}

// UnmarshalText implements encoding.TextUnmarshaler so ID can serve as a JSON map key.
func (id *ID) UnmarshalText(data []byte) error {
	if len(data) == 0 {
		*id = 0
		return nil
	}
	parsed, err := Parse(string(data))
	if err != nil {
		return err
	}
	*id = parsed
	return nil
}
