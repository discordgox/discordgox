package builders

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/discordgox/discord.go/bitfield"
	"github.com/discordgox/discord.go/option"
	"github.com/discordgox/discord.go/rest"
	"github.com/discordgox/discord.go/types"
)

// RoleBuilder constructs and validates guild role creation and modification payloads.
type RoleBuilder struct {
	name         option.Nullable[string]
	permissions  option.Nullable[bitfield.Permissions]
	color        option.Nullable[int]
	hoist        option.Nullable[bool]
	icon         option.Nullable[string]
	unicodeEmoji option.Nullable[string]
	mentionable  option.Nullable[bool]
}

// NewRole creates an empty RoleBuilder.
func NewRole() *RoleBuilder {
	return &RoleBuilder{}
}

// RoleFrom seeds a RoleBuilder from an existing types.RoleData snapshot.
func RoleFrom(existing types.RoleData) *RoleBuilder {
	return &RoleBuilder{
		name:         option.Value(existing.Name),
		permissions:  option.Value(existing.Permissions),
		color:        option.Value(existing.Color),
		hoist:        option.Value(existing.Hoist),
		icon:         existing.Icon,
		unicodeEmoji: existing.UnicodeEmoji,
		mentionable:  option.Value(existing.Mentionable),
	}
}

// SetName sets the role name (1-100 runes).
func (b *RoleBuilder) SetName(name string) *RoleBuilder {
	b.name = option.Value(name)
	return b
}

// SetPermissions explicitly sets the role permission bitfield (0 clears all permissions).
func (b *RoleBuilder) SetPermissions(perms bitfield.Permissions) *RoleBuilder {
	b.permissions = option.Value(perms)
	return b
}

// Allow adds the given permissions onto the currently configured permissions bitfield.
func (b *RoleBuilder) Allow(perms ...bitfield.Permissions) *RoleBuilder {
	cur, _ := b.permissions.Get()
	for _, p := range perms {
		cur = cur.Add(p)
	}
	b.permissions = option.Value(cur)
	return b
}

// SetColor sets the RGB role color integer (0 resets/clears role color explicitly in JSON).
func (b *RoleBuilder) SetColor(rgb int) *RoleBuilder {
	b.color = option.Value(rgb)
	return b
}

// SetHexColor parses a hex RGB color string (e.g. "#5865F2" or "5865F2") into the role color.
func (b *RoleBuilder) SetHexColor(hex string) error {
	trimmed := strings.TrimPrefix(strings.TrimSpace(hex), "#")
	if len(trimmed) != 6 {
		return fmt.Errorf("builders: invalid hex color %q", hex)
	}
	v, err := strconv.ParseInt(trimmed, 16, 32)
	if err != nil {
		return fmt.Errorf("builders: invalid hex color %q: %w", hex, err)
	}
	b.color = option.Value(int(v))
	return nil
}

// MustSetHexColor parses a hex RGB color string or panics on invalid syntax.
func (b *RoleBuilder) MustSetHexColor(hex string) *RoleBuilder {
	if err := b.SetHexColor(hex); err != nil {
		panic(err)
	}
	return b
}

// SetHoist sets whether the role is displayed separately in the member sidebar.
func (b *RoleBuilder) SetHoist(hoist bool) *RoleBuilder {
	b.hoist = option.Value(hoist)
	return b
}

// SetMentionable sets whether anyone can @mention this role.
func (b *RoleBuilder) SetMentionable(mentionable bool) *RoleBuilder {
	b.mentionable = option.Value(mentionable)
	return b
}

// SetIcon sets a base64 image data URI for the role icon.
func (b *RoleBuilder) SetIcon(dataURI string) *RoleBuilder {
	b.icon = option.Value(dataURI)
	return b
}

// ClearIcon explicitly clears the role icon (JSON null).
func (b *RoleBuilder) ClearIcon() *RoleBuilder {
	b.icon = option.Null[string]()
	return b
}

// SetUnicodeEmoji sets the unicode emoji displayed alongside the role.
func (b *RoleBuilder) SetUnicodeEmoji(emoji string) *RoleBuilder {
	b.unicodeEmoji = option.Value(emoji)
	return b
}

// ClearUnicodeEmoji explicitly clears the role's unicode emoji (JSON null).
func (b *RoleBuilder) ClearUnicodeEmoji() *RoleBuilder {
	b.unicodeEmoji = option.Null[string]()
	return b
}

// Validate checks role fields against Discord API v10 constraints.
func (b *RoleBuilder) Validate() error {
	var errs ValidationErrors
	if name, ok := b.name.Get(); ok {
		if n := runeLen(name); n < 1 || n > 100 {
			errs = append(errs, ValidationError{Builder: "RoleBuilder", Field: "name", Message: "must be 1..100 characters"})
		}
	}
	if color, ok := b.color.Get(); ok && (color < 0 || color > 0xFFFFFF) {
		errs = append(errs, ValidationError{Builder: "RoleBuilder", Field: "color", Message: "must be between 0x000000 and 0xFFFFFF"})
	}
	if icon, hasIcon := b.icon.Get(); hasIcon && icon != "" {
		if emoji, hasEmoji := b.unicodeEmoji.Get(); hasEmoji && emoji != "" {
			errs = append(errs, ValidationError{Builder: "RoleBuilder", Field: "icon", Message: "cannot set both icon and unicode_emoji"})
		}
	}
	return errs.asErr()
}

// Build validates and returns rest.RoleParams suitable for CreateGuildRole or ModifyGuildRole.
func (b *RoleBuilder) Build() (rest.RoleParams, error) {
	if err := b.Validate(); err != nil {
		return rest.RoleParams{}, err
	}
	return rest.RoleParams{
		Name:         b.name,
		Permissions:  b.permissions,
		Color:        b.color,
		Hoist:        b.hoist,
		Icon:         b.icon,
		UnicodeEmoji: b.unicodeEmoji,
		Mentionable:  b.mentionable,
	}, nil
}
