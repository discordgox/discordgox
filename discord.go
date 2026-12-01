// Package discord provides a Go 1.27+ Discord API v10 client combining REST,
// Gateway sharding, StateCache, payload builders, and interaction routing.
package discord

import (
	"github.com/discordgox/discordgox/bitfield"
	"github.com/discordgox/discordgox/rest"
	"github.com/discordgox/discordgox/snowflake"
)

const (
	// Version is the semantic version of the discordgox module.
	Version = rest.Version

	// APIVersion is the targeted Discord REST and Gateway API version.
	APIVersion = 10
)

type (
	// Snowflake aliases snowflake.ID for Discord entity identifiers.
	Snowflake = snowflake.ID
	// Permissions aliases bitfield.Permissions for Discord permission bitfields.
	Permissions = bitfield.Permissions
	// Intents aliases bitfield.Intents for Gateway intent bitfields.
	Intents = bitfield.Intents
	// MessageFlags aliases bitfield.MessageFlags for Discord message flag bitfields.
	MessageFlags = bitfield.MessageFlags
	// File aliases rest.File for multipart upload attachments.
	File = rest.File
	// CDNOptions aliases rest.CDNOptions for CDN image URL options.
	CDNOptions = rest.CDNOptions
	// ImageFormat aliases rest.ImageFormat for CDN image formats.
	ImageFormat = rest.ImageFormat
)

// ParseSnowflake parses a decimal string into a Snowflake ID.
func ParseSnowflake(s string) (Snowflake, error) {
	return snowflake.Parse(s)
}

// MustParseSnowflake parses a decimal string into a Snowflake ID and panics on error.
func MustParseSnowflake(s string) Snowflake {
	return snowflake.MustParse(s)
}
