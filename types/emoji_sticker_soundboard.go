package types

import (
	"github.com/discordgox/discord.go/option"
	"github.com/discordgox/discord.go/snowflake"
)

// StickerPackData represents a Discord Nitro sticker pack.
type StickerPackData struct {
	ID             snowflake.ID                  `json:"id"`
	Stickers       []StickerData                 `json:"stickers"`
	Name           string                        `json:"name"`
	SKUID          snowflake.ID                  `json:"sku_id"`
	CoverStickerID option.Optional[snowflake.ID] `json:"cover_sticker_id,omitzero"`
	Description    string                        `json:"description"`
	BannerAssetID  option.Optional[snowflake.ID] `json:"banner_asset_id,omitzero"`
}

// StickerPacksResponseData wraps the list of Nitro sticker packs.
type StickerPacksResponseData struct {
	StickerPacks []StickerPackData `json:"sticker_packs"`
}

// ApplicationEmojiListData wraps GET /applications/{app.id}/emojis response items.
type ApplicationEmojiListData struct {
	Items []EmojiData `json:"items"`
}

// SoundboardSoundData represents a Discord Soundboard sound effect (default or guild-owned).
type SoundboardSoundData struct {
	Name      string                        `json:"name"`
	SoundID   snowflake.ID                  `json:"sound_id"`
	Volume    float64                       `json:"volume"`
	EmojiID   option.Nullable[snowflake.ID] `json:"emoji_id,omitzero"`
	EmojiName option.Nullable[string]       `json:"emoji_name,omitzero"`
	GuildID   option.Optional[snowflake.ID] `json:"guild_id,omitzero"`
	Available option.Optional[bool]         `json:"available,omitzero"`
	User      *UserData                     `json:"user,omitzero"`
}

// GuildSoundboardSoundsResponseData wraps GET /guilds/{guild.id}/soundboard-sounds response items.
type GuildSoundboardSoundsResponseData struct {
	Items []SoundboardSoundData `json:"items"`
}
