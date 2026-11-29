package rest

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/discordgox/discord.go/snowflake"
)

// ImageFormat selects the output format for Discord CDN URLs.
type ImageFormat string

const (
	// FormatWebP selects WebP image format.
	FormatWebP ImageFormat = "webp"
	// FormatPNG selects PNG image format.
	FormatPNG ImageFormat = "png"
	// FormatJPEG selects JPEG image format.
	FormatJPEG ImageFormat = "jpg"
	// FormatGIF selects animated GIF image format.
	FormatGIF ImageFormat = "gif"
	// FormatLottie selects Lottie JSON sticker format.
	FormatLottie ImageFormat = "json"
)

// CDNOptions configures format, resolution size, and animation behavior for CDN URLs.
type CDNOptions struct {
	Format      ImageFormat
	Size        int
	ForceStatic bool
}

// CDN builds Discord CDN asset URLs with webp defaults, animated a_ detection, and size parameters.
type CDN struct {
	BaseURL       string
	MediaProxyURL string
}

// DefaultCDN returns a CDN configured with Discord's production CDN URLs.
func DefaultCDN() *CDN {
	return &CDN{
		BaseURL:       DefaultCDNBaseURL,
		MediaProxyURL: DefaultMediaProxyURL,
	}
}

// IsValidImageSize reports whether size is a valid Discord CDN power-of-two dimension (16..4096).
func IsValidImageSize(size int) bool {
	return size >= 16 && size <= 4096 && (size&(size-1)) == 0
}

func (c *CDN) base() string {
	if c != nil && c.BaseURL != "" {
		return strings.TrimRight(c.BaseURL, "/")
	}
	return DefaultCDNBaseURL
}

func isSafeAssetSegment(s string) bool {
	if s == "" || s == "." || s == ".." || strings.Contains(s, "..") {
		return false
	}
	return !strings.ContainsAny(s, "/\\?#%")
}

func sanitizeImageFormat(format ImageFormat) ImageFormat {
	switch format {
	case FormatWebP, FormatPNG, FormatJPEG, "jpeg", FormatGIF, FormatLottie:
		return format
	default:
		return FormatWebP
	}
}

func (c *CDN) buildAssetURL(path, hash string, opts *CDNOptions) string {
	var format ImageFormat
	var size int
	var forceStatic bool
	if opts != nil {
		format = opts.Format
		size = opts.Size
		forceStatic = opts.ForceStatic
	}

	if format == "" {
		if !forceStatic && strings.HasPrefix(hash, "a_") {
			format = FormatGIF
		} else {
			format = FormatWebP
		}
	} else {
		format = sanitizeImageFormat(format)
	}

	u := c.base() + path + "." + string(format)
	if IsValidImageSize(size) {
		u += "?size=" + strconv.Itoa(size)
	}
	return u
}

// AvatarURL returns the user's custom avatar URL, or their default avatar URL if hash is empty or invalid.
func (c *CDN) AvatarURL(userID snowflake.ID, hash string, opts *CDNOptions) string {
	if !isSafeAssetSegment(hash) {
		return c.DefaultAvatarURL(userID)
	}
	return c.buildAssetURL(fmt.Sprintf("/avatars/%s/%s", userID, hash), hash, opts)
}

// DefaultAvatarURL returns the default Discord embed avatar URL for userID.
func (c *CDN) DefaultAvatarURL(userID snowflake.ID) string {
	return fmt.Sprintf("%s/embed/avatars/%d.png", c.base(), userID.DefaultAvatarIndex())
}

// UserBannerURL returns a user's profile banner URL, or "" if hash is empty or invalid.
func (c *CDN) UserBannerURL(userID snowflake.ID, hash string, opts *CDNOptions) string {
	if !isSafeAssetSegment(hash) {
		return ""
	}
	return c.buildAssetURL(fmt.Sprintf("/banners/%s/%s", userID, hash), hash, opts)
}

// MemberAvatarURL returns a guild-specific member avatar URL, or "" if hash is empty or invalid.
func (c *CDN) MemberAvatarURL(guildID, userID snowflake.ID, hash string, opts *CDNOptions) string {
	if !isSafeAssetSegment(hash) {
		return ""
	}
	return c.buildAssetURL(fmt.Sprintf("/guilds/%s/users/%s/avatars/%s", guildID, userID, hash), hash, opts)
}

// GuildIconURL returns a guild's icon URL, or "" if hash is empty or invalid.
func (c *CDN) GuildIconURL(guildID snowflake.ID, hash string, opts *CDNOptions) string {
	if !isSafeAssetSegment(hash) {
		return ""
	}
	return c.buildAssetURL(fmt.Sprintf("/icons/%s/%s", guildID, hash), hash, opts)
}

// GuildBannerURL returns a guild's banner URL, or "" if hash is empty or invalid.
func (c *CDN) GuildBannerURL(guildID snowflake.ID, hash string, opts *CDNOptions) string {
	if !isSafeAssetSegment(hash) {
		return ""
	}
	return c.buildAssetURL(fmt.Sprintf("/banners/%s/%s", guildID, hash), hash, opts)
}

// GuildSplashURL returns a guild's invite splash URL, or "" if hash is empty or invalid.
func (c *CDN) GuildSplashURL(guildID snowflake.ID, hash string, opts *CDNOptions) string {
	if !isSafeAssetSegment(hash) {
		return ""
	}
	return c.buildAssetURL(fmt.Sprintf("/splashes/%s/%s", guildID, hash), hash, opts)
}

// EmojiURL returns the CDN URL for a custom Discord emoji.
func (c *CDN) EmojiURL(emojiID snowflake.ID, animated bool, opts *CDNOptions) string {
	var local CDNOptions
	if opts != nil {
		local = *opts
	}
	if local.Format == "" {
		if animated && !local.ForceStatic {
			local.Format = FormatGIF
		} else {
			local.Format = FormatWebP
		}
	}
	return c.buildAssetURL(fmt.Sprintf("/emojis/%s", emojiID), "", &local)
}

// RoleIconURL returns a role icon URL, or "" if hash is empty or invalid.
func (c *CDN) RoleIconURL(roleID snowflake.ID, hash string, opts *CDNOptions) string {
	if !isSafeAssetSegment(hash) {
		return ""
	}
	return c.buildAssetURL(fmt.Sprintf("/role-icons/%s/%s", roleID, hash), hash, opts)
}

// StickerURL returns the CDN URL for a Discord sticker in the specified format (defaults to FormatPNG).
func (c *CDN) StickerURL(stickerID snowflake.ID, format ImageFormat) string {
	if format == "" {
		format = FormatPNG
	} else {
		format = sanitizeImageFormat(format)
	}
	return fmt.Sprintf("%s/stickers/%s.%s", c.base(), stickerID, format)
}
