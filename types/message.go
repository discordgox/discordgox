package types

import (
	"encoding/json/jsontext"
	jsonv2 "encoding/json/v2"
	"fmt"
	"time"

	"github.com/discordgox/discord.go/bitfield"
	"github.com/discordgox/discord.go/option"
	"github.com/discordgox/discord.go/snowflake"
)

// Nonce represents a Discord message nonce encoded on the wire as either a JSON
// string or an integer.
type Nonce string

// IsZero reports whether the nonce is empty.
func (n Nonce) IsZero() bool { return n == "" }

// String returns the string form of the nonce.
func (n Nonce) String() string { return string(n) }

// MarshalJSONTo writes the nonce as a JSON string token.
func (n Nonce) MarshalJSONTo(enc *jsontext.Encoder) error {
	return enc.WriteToken(jsontext.String(string(n)))
}

// UnmarshalJSONFrom decodes a nonce from a JSON string, number, or null token.
func (n *Nonce) UnmarshalJSONFrom(dec *jsontext.Decoder) error {
	switch dec.PeekKind() {
	case jsontext.KindNull:
		if _, err := dec.ReadToken(); err != nil {
			return err
		}
		*n = ""
		return nil
	case jsontext.KindString, jsontext.KindNumber:
		tok, err := dec.ReadToken()
		if err != nil {
			return err
		}
		*n = Nonce(tok.String())
		return nil
	default:
		tok, err := dec.ReadToken()
		if err != nil {
			return err
		}
		return fmt.Errorf("types: unexpected nonce JSON token %s", tok.Kind())
	}
}

// MarshalJSON implements json.Marshaler for encoding/json v1 callers.
func (n Nonce) MarshalJSON() ([]byte, error) { return jsonv2.Marshal(n) }

// UnmarshalJSON implements json.Unmarshaler for encoding/json v1 callers.
func (n *Nonce) UnmarshalJSON(data []byte) error { return jsonv2.Unmarshal(data, n) }

// MessageType identifies the kind of Discord message.
type MessageType uint8

const (
	// MessageTypeDefault is a standard user or bot message.
	MessageTypeDefault MessageType = 0
	// MessageTypeRecipientAdd is a system notice that a user was added to a group DM.
	MessageTypeRecipientAdd MessageType = 1
	// MessageTypeRecipientRemove is a system notice that a user was removed from a group DM.
	MessageTypeRecipientRemove MessageType = 2
	// MessageTypeCall is a system notice for a DM or group DM call.
	MessageTypeCall MessageType = 3
	// MessageTypeChannelNameChange is a system notice that a channel name changed.
	MessageTypeChannelNameChange MessageType = 4
	// MessageTypeChannelIconChange is a system notice that a channel icon changed.
	MessageTypeChannelIconChange MessageType = 5
	// MessageTypeChannelPinnedMessage is a system notice that a message was pinned.
	MessageTypeChannelPinnedMessage MessageType = 6
	// MessageTypeUserJoin is a system welcome message when a member joins a guild.
	MessageTypeUserJoin MessageType = 7
	// MessageTypeGuildBoost is a system notice when a member boosts a guild.
	MessageTypeGuildBoost MessageType = 8
	// MessageTypeGuildBoostTier1 is a system notice when a guild reaches Server Boost tier 1.
	MessageTypeGuildBoostTier1 MessageType = 9
	// MessageTypeGuildBoostTier2 is a system notice when a guild reaches Server Boost tier 2.
	MessageTypeGuildBoostTier2 MessageType = 10
	// MessageTypeGuildBoostTier3 is a system notice when a guild reaches Server Boost tier 3.
	MessageTypeGuildBoostTier3 MessageType = 11
	// MessageTypeChannelFollowAdd is a system notice that a channel follower was added.
	MessageTypeChannelFollowAdd MessageType = 12
	// MessageTypeGuildDiscoveryDisqualified is a system notice that a guild was disqualified from Server Discovery.
	MessageTypeGuildDiscoveryDisqualified MessageType = 14
	// MessageTypeGuildDiscoveryRequalified is a system notice that a guild requalified for Server Discovery.
	MessageTypeGuildDiscoveryRequalified MessageType = 15
	// MessageTypeGuildDiscoveryGracePeriodInitialWarning is the initial Server Discovery grace period warning.
	MessageTypeGuildDiscoveryGracePeriodInitialWarning MessageType = 16
	// MessageTypeGuildDiscoveryGracePeriodFinalWarning is the final Server Discovery grace period warning.
	MessageTypeGuildDiscoveryGracePeriodFinalWarning MessageType = 17
	// MessageTypeThreadCreated is a system notice that a thread was created.
	MessageTypeThreadCreated MessageType = 18
	// MessageTypeReply is a message replying to another message.
	MessageTypeReply MessageType = 19
	// MessageTypeChatInputCommand is a response to a slash command interaction.
	MessageTypeChatInputCommand MessageType = 20
	// MessageTypeThreadStarterMessage is a system notice referencing a thread starter message.
	MessageTypeThreadStarterMessage MessageType = 21
	// MessageTypeGuildInviteReminder is a system prompt reminding a guild owner to invite members.
	MessageTypeGuildInviteReminder MessageType = 22
	// MessageTypeContextMenuCommand is a response to a context menu command interaction.
	MessageTypeContextMenuCommand MessageType = 23
	// MessageTypeAutoModerationAction is a system alert sent by an AutoMod rule action.
	MessageTypeAutoModerationAction MessageType = 24
	// MessageTypeRoleSubscriptionPurchase is a system notice for a role subscription purchase.
	MessageTypeRoleSubscriptionPurchase MessageType = 25
	// MessageTypeInteractionPremiumUpsell is a system prompt promoting a premium interaction upgrade.
	MessageTypeInteractionPremiumUpsell MessageType = 26
	// MessageTypeStageStart is a system notice that a Stage session started.
	MessageTypeStageStart MessageType = 27
	// MessageTypeStageEnd is a system notice that a Stage session ended.
	MessageTypeStageEnd MessageType = 28
	// MessageTypeStageSpeaker is a system notice that a Stage speaker was added.
	MessageTypeStageSpeaker MessageType = 29
	// MessageTypeStageTopic is a system notice that a Stage topic changed.
	MessageTypeStageTopic MessageType = 31
	// MessageTypeGuildApplicationPremiumSubscription is a system notice for an application subscription in a guild.
	MessageTypeGuildApplicationPremiumSubscription MessageType = 32
	// MessageTypePollResult is a system message announcing finalized poll results.
	MessageTypePollResult MessageType = 46
)

// EmbedFooterData represents the footer of a message embed.
type EmbedFooterData struct {
	Text         string `json:"text"`
	IconURL      string `json:"icon_url,omitzero"`
	ProxyIconURL string `json:"proxy_icon_url,omitzero"`
}

// EmbedMediaData represents an embed image, thumbnail, or video entry.
type EmbedMediaData struct {
	URL      string `json:"url"`
	ProxyURL string `json:"proxy_url,omitzero"`
	Height   int    `json:"height,omitzero"`
	Width    int    `json:"width,omitzero"`
}

// EmbedProviderData represents an embed provider.
type EmbedProviderData struct {
	Name string `json:"name,omitzero"`
	URL  string `json:"url,omitzero"`
}

// EmbedAuthorData represents an embed author block.
type EmbedAuthorData struct {
	Name         string `json:"name"`
	URL          string `json:"url,omitzero"`
	IconURL      string `json:"icon_url,omitzero"`
	ProxyIconURL string `json:"proxy_icon_url,omitzero"`
}

// EmbedFieldData represents a field inside an embed.
type EmbedFieldData struct {
	Name   string                `json:"name"`
	Value  string                `json:"value"`
	Inline option.Optional[bool] `json:"inline,omitzero"`
}

// EmbedData represents a Discord message embed object.
// Color uses option.Optional[int] so pure black (0x000000) is preserved in JSON.
type EmbedData struct {
	Title       string                     `json:"title,omitzero"`
	Type        string                     `json:"type,omitzero"`
	Description string                     `json:"description,omitzero"`
	URL         string                     `json:"url,omitzero"`
	Timestamp   option.Optional[time.Time] `json:"timestamp,omitzero"`
	Color       option.Optional[int]       `json:"color,omitzero"`
	Footer      *EmbedFooterData           `json:"footer,omitzero"`
	Image       *EmbedMediaData            `json:"image,omitzero"`
	Thumbnail   *EmbedMediaData            `json:"thumbnail,omitzero"`
	Video       *EmbedMediaData            `json:"video,omitzero"`
	Provider    *EmbedProviderData         `json:"provider,omitzero"`
	Author      *EmbedAuthorData           `json:"author,omitzero"`
	Fields      []EmbedFieldData           `json:"fields,omitzero"`
}

// AttachmentData represents a file attachment on a Discord message.
type AttachmentData struct {
	ID           snowflake.ID             `json:"id"`
	Filename     string                   `json:"filename,omitzero"`
	Title        option.Optional[string]  `json:"title,omitzero"`
	Description  option.Optional[string]  `json:"description,omitzero"`
	ContentType  option.Optional[string]  `json:"content_type,omitzero"`
	Size         int                      `json:"size,omitzero"`
	URL          string                   `json:"url,omitzero"`
	ProxyURL     string                   `json:"proxy_url,omitzero"`
	Height       option.Nullable[int]     `json:"height,omitzero"`
	Width        option.Nullable[int]     `json:"width,omitzero"`
	Ephemeral    option.Optional[bool]    `json:"ephemeral,omitzero"`
	DurationSecs option.Optional[float64] `json:"duration_secs,omitzero"`
	Waveform     option.Optional[string]  `json:"waveform,omitzero"`
	Flags        option.Optional[int]     `json:"flags,omitzero"`
}

// MessageReferenceType distinguishes replies from forwarded messages.
type MessageReferenceType uint8

const (
	// MessageReferenceDefault references a message for an inline reply.
	MessageReferenceDefault MessageReferenceType = 0
	// MessageReferenceForward references a message being forwarded to another channel.
	MessageReferenceForward MessageReferenceType = 1
)

// MessageReferenceData links a message to a replied-to or forwarded message.
type MessageReferenceData struct {
	Type            option.Optional[MessageReferenceType] `json:"type,omitzero"`
	MessageID       option.Optional[snowflake.ID]         `json:"message_id,omitzero"`
	ChannelID       option.Optional[snowflake.ID]         `json:"channel_id,omitzero"`
	GuildID         option.Optional[snowflake.ID]         `json:"guild_id,omitzero"`
	FailIfNotExists option.Optional[bool]                 `json:"fail_if_not_exists,omitzero"`
}

// MessageSnapshotData wraps the partial message payload of a forwarded message.
type MessageSnapshotData struct {
	Message MessageData `json:"message"`
}

// AllowedMentionType selects which mention categories Discord parses.
type AllowedMentionType string

const (
	// AllowedMentionRoles allows all role mentions in the message content.
	AllowedMentionRoles AllowedMentionType = "roles"
	// AllowedMentionUsers allows all user mentions in the message content.
	AllowedMentionUsers AllowedMentionType = "users"
	// AllowedMentionEveryone allows @everyone and @here mentions in the message content.
	AllowedMentionEveryone AllowedMentionType = "everyone"
)

// AllowedMentionsData controls which pings are triggered by a sent message.
type AllowedMentionsData struct {
	Parse       []AllowedMentionType  `json:"parse,omitzero"`
	Roles       []snowflake.ID        `json:"roles,omitzero"`
	Users       []snowflake.ID        `json:"users,omitzero"`
	RepliedUser option.Optional[bool] `json:"replied_user,omitzero"`
}

// ReactionCountDetailsData separates normal and burst (super) reaction counts.
type ReactionCountDetailsData struct {
	Burst  int `json:"burst"`
	Normal int `json:"normal"`
}

// ReactionData represents an emoji reaction aggregate on a message.
type ReactionData struct {
	Count        int                      `json:"count"`
	CountDetails ReactionCountDetailsData `json:"count_details"`
	Me           bool                     `json:"me"`
	MeBurst      bool                     `json:"me_burst"`
	Emoji        EmojiData                `json:"emoji"`
	BurstColors  []string                 `json:"burst_colors,omitzero"`
}

// PollLayoutType defines the visual layout of a Discord Poll.
type PollLayoutType uint8

const (
	// PollLayoutDefault is Discord's standard vertical poll layout.
	PollLayoutDefault PollLayoutType = 1
)

// PollMediaData holds question or answer text and optional emoji for a Poll.
type PollMediaData struct {
	Text  string     `json:"text,omitzero"`
	Emoji *EmojiData `json:"emoji,omitzero"`
}

// PollAnswerData represents a single option in a Discord Poll.
type PollAnswerData struct {
	AnswerID  int           `json:"answer_id,omitzero"`
	PollMedia PollMediaData `json:"poll_media"`
}

// PollAnswerCountData stores vote counts for one poll answer.
type PollAnswerCountData struct {
	ID      int  `json:"id"`
	Count   int  `json:"count"`
	MeVoted bool `json:"me_voted"`
}

// PollResultsData holds aggregated results of a Discord Poll.
type PollResultsData struct {
	IsFinalized  bool                  `json:"is_finalized"`
	AnswerCounts []PollAnswerCountData `json:"answer_counts"`
}

// PollData represents a native Discord Poll object.
type PollData struct {
	Question         PollMediaData              `json:"question"`
	Answers          []PollAnswerData           `json:"answers"`
	Duration         option.Optional[int]       `json:"duration,omitzero"`
	Expiry           option.Nullable[time.Time] `json:"expiry,omitzero"`
	AllowMultiselect bool                       `json:"allow_multiselect"`
	LayoutType       PollLayoutType             `json:"layout_type,omitzero"`
	Results          *PollResultsData           `json:"results,omitzero"`
}

// MessageInteractionMetadataData describes the interaction that spawned a message.
type MessageInteractionMetadataData struct {
	ID                           snowflake.ID                                `json:"id"`
	Type                         InteractionType                             `json:"type"`
	User                         UserData                                    `json:"user"`
	AuthorizingIntegrationOwners map[ApplicationIntegrationType]snowflake.ID `json:"authorizing_integration_owners,omitzero"`
	OriginalResponseMessageID    option.Optional[snowflake.ID]               `json:"original_response_message_id,omitzero"`
	InteractedMessageID          option.Optional[snowflake.ID]               `json:"interacted_message_id,omitzero"`
}

// MessageData represents a Discord Message object (API v10).
type MessageData struct {
	ID                  snowflake.ID                           `json:"id"`
	ChannelID           snowflake.ID                           `json:"channel_id"`
	GuildID             option.Optional[snowflake.ID]          `json:"guild_id,omitzero"`
	Author              *UserData                              `json:"author,omitzero"`
	Member              *MemberData                            `json:"member,omitzero"`
	Content             string                                 `json:"content"`
	Timestamp           time.Time                              `json:"timestamp"`
	EditedTimestamp     option.Nullable[time.Time]             `json:"edited_timestamp,omitzero"`
	TTS                 bool                                   `json:"tts"`
	MentionEveryone     bool                                   `json:"mention_everyone"`
	Mentions            []UserData                             `json:"mentions,omitzero"`
	MentionRoles        []snowflake.ID                         `json:"mention_roles,omitzero"`
	Attachments         []AttachmentData                       `json:"attachments,omitzero"`
	Embeds              []EmbedData                            `json:"embeds,omitzero"`
	Reactions           []ReactionData                         `json:"reactions,omitzero"`
	Nonce               option.Nullable[Nonce]                 `json:"nonce,omitzero"`
	Pinned              bool                                   `json:"pinned"`
	WebhookID           option.Optional[snowflake.ID]          `json:"webhook_id,omitzero"`
	Type                MessageType                            `json:"type"`
	ApplicationID       option.Optional[snowflake.ID]          `json:"application_id,omitzero"`
	MessageReference    *MessageReferenceData                  `json:"message_reference,omitzero"`
	Flags               option.Optional[bitfield.MessageFlags] `json:"flags,omitzero"`
	ReferencedMessage   *MessageData                           `json:"referenced_message,omitzero"`
	MessageSnapshots    []MessageSnapshotData                  `json:"message_snapshots,omitzero"`
	InteractionMetadata *MessageInteractionMetadataData        `json:"interaction_metadata,omitzero"`
	Thread              *ChannelData                           `json:"thread,omitzero"`
	Components          []AnyComponent                         `json:"components,omitzero"`
	Poll                *PollData                              `json:"poll,omitzero"`
}
