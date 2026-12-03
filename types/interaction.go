package types

import (
	"encoding/json/jsontext"

	"github.com/discordgox/discordgox/bitfield"
	"github.com/discordgox/discordgox/option"
	"github.com/discordgox/discordgox/snowflake"
)

// ApplicationIntegrationType indicates where an app can be installed.
type ApplicationIntegrationType uint8

const (
	// ApplicationIntegrationGuildInstall allows installing the application into guilds.
	ApplicationIntegrationGuildInstall ApplicationIntegrationType = 0
	// ApplicationIntegrationUserInstall allows installing the application onto user accounts.
	ApplicationIntegrationUserInstall ApplicationIntegrationType = 1
)

// InteractionContextType indicates the surface where an interaction may be invoked.
type InteractionContextType uint8

const (
	// InteractionContextGuild allows invoking the interaction inside a guild channel.
	InteractionContextGuild InteractionContextType = 0
	// InteractionContextBotDM allows invoking the interaction in a DM with the bot.
	InteractionContextBotDM InteractionContextType = 1
	// InteractionContextPrivateChannel allows invoking the interaction in group DMs and user-installed DMs.
	InteractionContextPrivateChannel InteractionContextType = 2
)

// ApplicationCommandType identifies Slash, User Context, or Message Context commands.
type ApplicationCommandType uint8

const (
	// ApplicationCommandTypeChatInput is a slash command triggered from the chat input box.
	ApplicationCommandTypeChatInput ApplicationCommandType = 1
	// ApplicationCommandTypeUser is a context menu command shown on user profiles.
	ApplicationCommandTypeUser ApplicationCommandType = 2
	// ApplicationCommandTypeMessage is a context menu command shown on messages.
	ApplicationCommandTypeMessage ApplicationCommandType = 3
	// ApplicationCommandTypePrimaryEntryPoint is the command launching an application's activity.
	ApplicationCommandTypePrimaryEntryPoint ApplicationCommandType = 4
)

// ApplicationCommandOptionType identifies an option type in a Slash Command definition or payload.
type ApplicationCommandOptionType uint8

const (
	// OptionTypeSubcommand defines a subcommand nested under a top-level command or group.
	OptionTypeSubcommand ApplicationCommandOptionType = 1
	// OptionTypeSubcommandGroup groups related subcommands under a single prefix.
	OptionTypeSubcommandGroup ApplicationCommandOptionType = 2
	// OptionTypeString accepts a string value.
	OptionTypeString ApplicationCommandOptionType = 3
	// OptionTypeInteger accepts an integer value between -2^53 and 2^53.
	OptionTypeInteger ApplicationCommandOptionType = 4
	// OptionTypeBoolean accepts a boolean value.
	OptionTypeBoolean ApplicationCommandOptionType = 5
	// OptionTypeUser accepts a user mention or ID.
	OptionTypeUser ApplicationCommandOptionType = 6
	// OptionTypeChannel accepts a channel mention or ID.
	OptionTypeChannel ApplicationCommandOptionType = 7
	// OptionTypeRole accepts a role mention or ID.
	OptionTypeRole ApplicationCommandOptionType = 8
	// OptionTypeMentionable accepts either a user or role mention or ID.
	OptionTypeMentionable ApplicationCommandOptionType = 9
	// OptionTypeNumber accepts a floating-point number between -2^53 and 2^53.
	OptionTypeNumber ApplicationCommandOptionType = 10
	// OptionTypeAttachment accepts an uploaded file attachment.
	OptionTypeAttachment ApplicationCommandOptionType = 11
)

// ApplicationCommandOptionChoice represents a pre-defined choice on a command option.
type ApplicationCommandOptionChoice struct {
	Name              string            `json:"name"`
	NameLocalizations map[Locale]string `json:"name_localizations,omitzero"`
	Value             any               `json:"value"`
}

// ApplicationCommandOptionData defines an option, subcommand, or subcommand group on a Slash Command.
type ApplicationCommandOptionData struct {
	Type                     ApplicationCommandOptionType     `json:"type"`
	Name                     string                           `json:"name"`
	NameLocalizations        map[Locale]string                `json:"name_localizations,omitzero"`
	Description              string                           `json:"description"`
	DescriptionLocalizations map[Locale]string                `json:"description_localizations,omitzero"`
	Required                 option.Optional[bool]            `json:"required,omitzero"`
	Choices                  []ApplicationCommandOptionChoice `json:"choices,omitzero"`
	Options                  []ApplicationCommandOptionData   `json:"options,omitzero"`
	ChannelTypes             []ChannelType                    `json:"channel_types,omitzero"`
	MinValue                 option.Optional[float64]         `json:"min_value,omitzero"`
	MaxValue                 option.Optional[float64]         `json:"max_value,omitzero"`
	MinLength                option.Optional[int]             `json:"min_length,omitzero"`
	MaxLength                option.Optional[int]             `json:"max_length,omitzero"`
	Autocomplete             option.Optional[bool]            `json:"autocomplete,omitzero"`
}

// ApplicationCommandData represents a registered Discord application command payload.
type ApplicationCommandData struct {
	ID                       option.Optional[snowflake.ID]           `json:"id,omitzero"`
	Type                     option.Optional[ApplicationCommandType] `json:"type,omitzero"`
	ApplicationID            option.Optional[snowflake.ID]           `json:"application_id,omitzero"`
	GuildID                  option.Optional[snowflake.ID]           `json:"guild_id,omitzero"`
	Name                     string                                  `json:"name"`
	NameLocalizations        map[Locale]string                       `json:"name_localizations,omitzero"`
	Description              string                                  `json:"description,omitzero"`
	DescriptionLocalizations map[Locale]string                       `json:"description_localizations,omitzero"`
	Options                  []ApplicationCommandOptionData          `json:"options,omitzero"`
	DefaultMemberPermissions option.Nullable[bitfield.Permissions]   `json:"default_member_permissions,omitzero"`
	NSFW                     option.Optional[bool]                   `json:"nsfw,omitzero"`
	IntegrationTypes         []ApplicationIntegrationType            `json:"integration_types,omitzero"`
	Contexts                 []InteractionContextType                `json:"contexts,omitzero"`
	Version                  option.Optional[snowflake.ID]           `json:"version,omitzero"`
}

// InteractionType identifies the kind of incoming Discord interaction.
type InteractionType uint8

const (
	// InteractionTypePing is Discord's HTTP endpoint verification ping.
	InteractionTypePing InteractionType = 1
	// InteractionTypeApplicationCommand is an invoked slash or context menu command.
	InteractionTypeApplicationCommand InteractionType = 2
	// InteractionTypeMessageComponent is a clicked button or selected menu option.
	InteractionTypeMessageComponent InteractionType = 3
	// InteractionTypeApplicationCommandAutocomplete is an autocomplete query for a command option.
	InteractionTypeApplicationCommandAutocomplete InteractionType = 4
	// InteractionTypeModalSubmit is a submitted modal dialog.
	InteractionTypeModalSubmit InteractionType = 5
)

// InteractionCallbackType selects how an interaction HTTP callback responds.
type InteractionCallbackType uint8

const (
	// InteractionCallbackPong acknowledges an InteractionTypePing.
	InteractionCallbackPong InteractionCallbackType = 1
	// InteractionCallbackChannelMessageWithSource responds immediately with a message.
	InteractionCallbackChannelMessageWithSource InteractionCallbackType = 4
	// InteractionCallbackDeferredChannelMessageWithSource acknowledges the interaction and shows a loading state before editing the response.
	InteractionCallbackDeferredChannelMessageWithSource InteractionCallbackType = 5
	// InteractionCallbackDeferredUpdateMessage acknowledges a component interaction without sending a new message.
	InteractionCallbackDeferredUpdateMessage InteractionCallbackType = 6
	// InteractionCallbackUpdateMessage updates the message that owns the interacted component.
	InteractionCallbackUpdateMessage InteractionCallbackType = 7
	// InteractionCallbackApplicationCommandAutocompleteResult returns autocomplete choices for a command option.
	InteractionCallbackApplicationCommandAutocompleteResult InteractionCallbackType = 8
	// InteractionCallbackModal opens a modal dialog for the user.
	InteractionCallbackModal InteractionCallbackType = 9
	// InteractionCallbackLaunchActivity launches the application's associated activity.
	InteractionCallbackLaunchActivity InteractionCallbackType = 12
)

// ResolvedData maps resolved Snowflake IDs to full Discord objects inside an interaction.
type ResolvedData struct {
	Users       map[snowflake.ID]UserData       `json:"users,omitzero"`
	Members     map[snowflake.ID]MemberData     `json:"members,omitzero"`
	Roles       map[snowflake.ID]RoleData       `json:"roles,omitzero"`
	Channels    map[snowflake.ID]ChannelData    `json:"channels,omitzero"`
	Messages    map[snowflake.ID]MessageData    `json:"messages,omitzero"`
	Attachments map[snowflake.ID]AttachmentData `json:"attachments,omitzero"`
}

// InteractionOptionValue represents a user-supplied option in an incoming command interaction.
type InteractionOptionValue struct {
	Name    string                       `json:"name"`
	Type    ApplicationCommandOptionType `json:"type"`
	Value   jsontext.Value               `json:"value,omitzero"`
	Options []InteractionOptionValue     `json:"options,omitzero"`
	Focused option.Optional[bool]        `json:"focused,omitzero"`
}

// InteractionPayloadData contains the inner `data` object of an Interaction payload.
type InteractionPayloadData struct {
	// Application Command fields
	ID       option.Optional[snowflake.ID]           `json:"id,omitzero"`
	Name     string                                  `json:"name,omitzero"`
	Type     option.Optional[ApplicationCommandType] `json:"type,omitzero"`
	Resolved *ResolvedData                           `json:"resolved,omitzero"`
	Options  []InteractionOptionValue                `json:"options,omitzero"`
	GuildID  option.Optional[snowflake.ID]           `json:"guild_id,omitzero"`
	TargetID option.Optional[snowflake.ID]           `json:"target_id,omitzero"`

	// Component & Modal fields
	CustomID      string                         `json:"custom_id,omitzero"`
	ComponentType option.Optional[ComponentType] `json:"component_type,omitzero"`
	Values        []string                       `json:"values,omitzero"`
	Title         string                         `json:"title,omitzero"`
	Components    []AnyComponent                 `json:"components,omitzero"`
}

// InteractionData represents an incoming Discord Interaction event or HTTP webhook payload.
type InteractionData struct {
	ID                           snowflake.ID                                `json:"id"`
	ApplicationID                snowflake.ID                                `json:"application_id"`
	Type                         InteractionType                             `json:"type"`
	Data                         *InteractionPayloadData                     `json:"data,omitzero"`
	GuildID                      option.Optional[snowflake.ID]               `json:"guild_id,omitzero"`
	Channel                      *ChannelData                                `json:"channel,omitzero"`
	ChannelID                    option.Optional[snowflake.ID]               `json:"channel_id,omitzero"`
	Member                       *MemberData                                 `json:"member,omitzero"`
	User                         *UserData                                   `json:"user,omitzero"`
	Token                        string                                      `json:"token"`
	Version                      int                                         `json:"version"`
	Message                      *MessageData                                `json:"message,omitzero"`
	AppPermissions               option.Optional[bitfield.Permissions]       `json:"app_permissions,omitzero"`
	Locale                       option.Optional[Locale]                     `json:"locale,omitzero"`
	GuildLocale                  option.Optional[Locale]                     `json:"guild_locale,omitzero"`
	Context                      option.Optional[InteractionContextType]     `json:"context,omitzero"`
	AuthorizingIntegrationOwners map[ApplicationIntegrationType]snowflake.ID `json:"authorizing_integration_owners,omitzero"`
	Entitlements                 []EntitlementData                           `json:"entitlements,omitzero"`
	AttachmentSizeLimit          option.Optional[int]                        `json:"attachment_size_limit,omitzero"`
}

// InteractionCallbackData holds the response payload sent inside an InteractionCallback.
type InteractionCallbackData struct {
	TTS             option.Optional[bool]                  `json:"tts,omitzero"`
	Content         option.Optional[string]                `json:"content,omitzero"`
	Embeds          []EmbedData                            `json:"embeds,omitzero"`
	AllowedMentions *AllowedMentionsData                   `json:"allowed_mentions,omitzero"`
	Flags           option.Optional[bitfield.MessageFlags] `json:"flags,omitzero"`
	Components      []AnyComponent                         `json:"components,omitzero"`
	Attachments     []AttachmentData                       `json:"attachments,omitzero"`
	Poll            *PollData                              `json:"poll,omitzero"`
	Choices         []ApplicationCommandOptionChoice       `json:"choices,omitzero"`
	CustomID        string                                 `json:"custom_id,omitzero"`
	Title           string                                 `json:"title,omitzero"`
}

// InteractionCallbackResponse is the top-level JSON body returned to POST /interactions/{id}/{token}/callback
// or written synchronously by an HTTP Interactions endpoint.
type InteractionCallbackResponse struct {
	Type InteractionCallbackType  `json:"type"`
	Data *InteractionCallbackData `json:"data,omitzero"`
}
