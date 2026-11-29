package types

import (
	"github.com/discordgox/discord.go/bitfield"
	"github.com/discordgox/discord.go/option"
	"github.com/discordgox/discord.go/snowflake"
)

// PremiumType indicates a Discord Nitro subscription tier.
type PremiumType uint8

const (
	// PremiumTypeNone indicates no active Nitro subscription.
	PremiumTypeNone PremiumType = 0
	// PremiumTypeNitroClassic indicates a legacy Nitro Classic subscription.
	PremiumTypeNitroClassic PremiumType = 1
	// PremiumTypeNitro indicates a standard Nitro subscription.
	PremiumTypeNitro PremiumType = 2
	// PremiumTypeNitroBasic indicates a Nitro Basic subscription.
	PremiumTypeNitroBasic PremiumType = 3
)

// AvatarDecorationData describes a user's avatar decoration asset.
type AvatarDecorationData struct {
	Asset string       `json:"asset"`
	SKUID snowflake.ID `json:"sku_id"`
}

// UserPrimaryGuild describes a user's primary/clan guild badge.
type UserPrimaryGuild struct {
	IdentityGuildID option.Nullable[snowflake.ID] `json:"identity_guild_id,omitzero"`
	IdentityEnabled option.Nullable[bool]         `json:"identity_enabled,omitzero"`
	Tag             option.Nullable[string]       `json:"tag,omitzero"`
	Badge           option.Nullable[string]       `json:"badge,omitzero"`
}

// UserData represents a raw Discord User object (API v10).
type UserData struct {
	ID                   snowflake.ID                        `json:"id"`
	Username             string                              `json:"username"`
	Discriminator        string                              `json:"discriminator"`
	GlobalName           option.Nullable[string]             `json:"global_name,omitzero"`
	Avatar               option.Nullable[string]             `json:"avatar,omitzero"`
	Bot                  option.Optional[bool]               `json:"bot,omitzero"`
	System               option.Optional[bool]               `json:"system,omitzero"`
	MFAEnabled           option.Optional[bool]               `json:"mfa_enabled,omitzero"`
	Banner               option.Nullable[string]             `json:"banner,omitzero"`
	AccentColor          option.Nullable[int]                `json:"accent_color,omitzero"`
	Locale               option.Optional[Locale]             `json:"locale,omitzero"`
	Verified             option.Optional[bool]               `json:"verified,omitzero"`
	Email                option.Nullable[string]             `json:"email,omitzero"`
	Flags                option.Optional[bitfield.UserFlags] `json:"flags,omitzero"`
	PremiumType          option.Optional[PremiumType]        `json:"premium_type,omitzero"`
	PublicFlags          option.Optional[bitfield.UserFlags] `json:"public_flags,omitzero"`
	AvatarDecorationData *AvatarDecorationData               `json:"avatar_decoration_data,omitzero"`
	PrimaryGuild         *UserPrimaryGuild                   `json:"primary_guild,omitzero"`
}

// DisplayName returns GlobalName when present and non-empty, otherwise Username.
func (u *UserData) DisplayName() string {
	if gn, ok := u.GlobalName.Get(); ok && gn != "" {
		return gn
	}
	return u.Username
}
