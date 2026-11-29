package formatters

import (
	"fmt"
	"strconv"
	"strings"
)

// Standard Discord embed and container accent color constants.
const (
	ColorDefault           = 0x000000
	ColorWhite             = 0xFFFFFF
	ColorAqua              = 0x1ABC9C
	ColorGreen             = 0x57F287
	ColorBlue              = 0x3498DB
	ColorYellow            = 0xFEE75C
	ColorPurple            = 0x9B59B6
	ColorLuminousVividPink = 0xE91E63
	ColorFuchsia           = 0xEB459E
	ColorGold              = 0xF1C40F
	ColorOrange            = 0xE67E22
	ColorRed               = 0xED4245
	ColorGrey              = 0x95A5A6
	ColorNavy              = 0x34495E
	ColorDarkAqua          = 0x11806A
	ColorDarkGreen         = 0x1F8B4C
	ColorDarkBlue          = 0x206694
	ColorDarkPurple        = 0x71368A
	ColorDarkVividPink     = 0xAD1457
	ColorDarkGold          = 0xC27C0E
	ColorDarkOrange        = 0xA84300
	ColorDarkRed           = 0x992D22
	ColorDarkGrey          = 0x979C9F
	ColorDarkerGrey        = 0x7F8C8D
	ColorLightGrey         = 0xBCC0C0
	ColorDarkNavy          = 0x2C3E50
	ColorBlurple           = 0x5865F2
	ColorGreyple           = 0x99AAB5
	ColorDarkButNotBlack   = 0x2C2F33
	ColorNotQuiteBlack     = 0x23272A
)

// ParseHexColor parses a 6-digit hex color string (with or without leading `#` or `0x`)
// into a 24-bit RGB integer suitable for Discord embeds and Containers.
func ParseHexColor(hex string) (int, error) {
	cleaned := strings.TrimSpace(hex)
	cleaned = strings.TrimPrefix(cleaned, "#")
	cleaned = strings.TrimPrefix(cleaned, "0x")
	cleaned = strings.TrimPrefix(cleaned, "0X")
	if len(cleaned) != 6 {
		return 0, fmt.Errorf("formatters: expected 6-digit hex color, got %q", hex)
	}
	v, err := strconv.ParseUint(cleaned, 16, 24)
	if err != nil {
		return 0, fmt.Errorf("formatters: invalid hex color %q: %w", hex, err)
	}
	return int(v), nil
}
