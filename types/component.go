package types

import (
	"encoding/json/jsontext"
	jsonv2 "encoding/json/v2"
	"fmt"
	"reflect"
	"slices"

	"github.com/discordgox/discordgox/option"
	"github.com/discordgox/discordgox/snowflake"
)

// ComponentType identifies the Discord UI component kind (v1 + Components v2).
type ComponentType uint8

const (
	// ComponentTypeActionRow is a layout row holding interactive components.
	ComponentTypeActionRow ComponentType = 1
	// ComponentTypeButton is a clickable button component.
	ComponentTypeButton ComponentType = 2
	// ComponentTypeStringSelect is a dropdown menu with static string options.
	ComponentTypeStringSelect ComponentType = 3
	// ComponentTypeTextInput is a modal text input field.
	ComponentTypeTextInput ComponentType = 4
	// ComponentTypeUserSelect is a dropdown menu populated with guild users.
	ComponentTypeUserSelect ComponentType = 5
	// ComponentTypeRoleSelect is a dropdown menu populated with guild roles.
	ComponentTypeRoleSelect ComponentType = 6
	// ComponentTypeMentionableSelect is a dropdown menu populated with users and roles.
	ComponentTypeMentionableSelect ComponentType = 7
	// ComponentTypeChannelSelect is a dropdown menu populated with guild channels.
	ComponentTypeChannelSelect ComponentType = 8
	// ComponentTypeSection is a Components v2 layout grouping text displays with an accessory.
	ComponentTypeSection ComponentType = 9
	// ComponentTypeTextDisplay is a Components v2 markdown text block.
	ComponentTypeTextDisplay ComponentType = 10
	// ComponentTypeThumbnail is a Components v2 image thumbnail accessory.
	ComponentTypeThumbnail ComponentType = 11
	// ComponentTypeMediaGallery is a Components v2 grid of media items.
	ComponentTypeMediaGallery ComponentType = 12
	// ComponentTypeFile is a Components v2 file attachment card.
	ComponentTypeFile ComponentType = 13
	// ComponentTypeSeparator is a Components v2 vertical spacer with an optional divider line.
	ComponentTypeSeparator ComponentType = 14
	// ComponentTypeContainer is a Components v2 styled container card with an optional accent color.
	ComponentTypeContainer ComponentType = 17
	// ComponentTypeLabel is a modal wrapper pairing a label and description with an input component.
	ComponentTypeLabel ComponentType = 18
	// ComponentTypeFileUpload is a modal file upload input component.
	ComponentTypeFileUpload ComponentType = 19
)

// Component is implemented by every Discord message/modal component struct.
type Component interface {
	ComponentType() ComponentType
}

// AnyComponent is a polymorphic JSON wrapper around Component that automatically
// injects `"type"` on marshal and dispatches by `"type"` on unmarshal.
// Unrecognized component types decode into *UnknownComponent without failing.
type AnyComponent struct {
	Value Component
}

// MarshalJSONTo encodes AnyComponent with its discriminator `"type"` field.
func (a AnyComponent) MarshalJSONTo(enc *jsontext.Encoder) error {
	if a.Value == nil {
		return enc.WriteToken(jsontext.Null)
	}
	rv := reflect.ValueOf(a.Value)
	if rv.Kind() == reflect.Pointer && rv.IsNil() {
		return enc.WriteToken(jsontext.Null)
	}

	switch u := a.Value.(type) {
	case UnknownComponent:
		if len(u.Raw) == 0 {
			return enc.WriteToken(jsontext.Null)
		}
		return enc.WriteValue(u.Raw)
	case *UnknownComponent:
		if u == nil || len(u.Raw) == 0 {
			return enc.WriteToken(jsontext.Null)
		}
		return enc.WriteValue(u.Raw)
	}

	raw, err := jsonv2.Marshal(a.Value)
	if err != nil {
		return err
	}
	if len(raw) < 2 || raw[0] != '{' || raw[len(raw)-1] != '}' {
		return fmt.Errorf("types: component %T did not marshal as JSON object", a.Value)
	}

	typePrefix := fmt.Sprintf(`{"type":%d`, a.Value.ComponentType())
	var out []byte
	if len(raw) == 2 {
		out = append([]byte(typePrefix), '}')
	} else {
		out = make([]byte, 0, len(typePrefix)+1+len(raw)-1)
		out = append(out, typePrefix...)
		out = append(out, ',')
		out = append(out, raw[1:]...)
	}
	return enc.WriteValue(out)
}

// UnmarshalJSONFrom decodes a JSON component object into the matching concrete Component.
func (a *AnyComponent) UnmarshalJSONFrom(dec *jsontext.Decoder) error {
	if dec.PeekKind() == jsontext.KindNull {
		if _, err := dec.ReadToken(); err != nil {
			return err
		}
		a.Value = nil
		return nil
	}

	val, err := dec.ReadValue()
	if err != nil {
		return err
	}

	var head struct {
		Type ComponentType `json:"type"`
	}
	if err := jsonv2.Unmarshal(val, &head); err != nil {
		return err
	}

	switch head.Type {
	case ComponentTypeActionRow:
		var c ActionRowComponent
		if err := jsonv2.Unmarshal(val, &c); err != nil {
			return err
		}
		a.Value = &c
	case ComponentTypeButton:
		var c ButtonComponent
		if err := jsonv2.Unmarshal(val, &c); err != nil {
			return err
		}
		a.Value = &c
	case ComponentTypeStringSelect,
		ComponentTypeUserSelect,
		ComponentTypeRoleSelect,
		ComponentTypeMentionableSelect,
		ComponentTypeChannelSelect:
		var c SelectMenuComponent
		if err := jsonv2.Unmarshal(val, &c); err != nil {
			return err
		}
		c.MenuType = head.Type
		a.Value = &c
	case ComponentTypeTextInput:
		var c TextInputComponent
		if err := jsonv2.Unmarshal(val, &c); err != nil {
			return err
		}
		a.Value = &c
	case ComponentTypeSection:
		var c SectionComponent
		if err := jsonv2.Unmarshal(val, &c); err != nil {
			return err
		}
		a.Value = &c
	case ComponentTypeTextDisplay:
		var c TextDisplayComponent
		if err := jsonv2.Unmarshal(val, &c); err != nil {
			return err
		}
		a.Value = &c
	case ComponentTypeThumbnail:
		var c ThumbnailComponent
		if err := jsonv2.Unmarshal(val, &c); err != nil {
			return err
		}
		a.Value = &c
	case ComponentTypeMediaGallery:
		var c MediaGalleryComponent
		if err := jsonv2.Unmarshal(val, &c); err != nil {
			return err
		}
		a.Value = &c
	case ComponentTypeFile:
		var c FileComponent
		if err := jsonv2.Unmarshal(val, &c); err != nil {
			return err
		}
		a.Value = &c
	case ComponentTypeSeparator:
		var c SeparatorComponent
		if err := jsonv2.Unmarshal(val, &c); err != nil {
			return err
		}
		a.Value = &c
	case ComponentTypeContainer:
		var c ContainerComponent
		if err := jsonv2.Unmarshal(val, &c); err != nil {
			return err
		}
		a.Value = &c
	case ComponentTypeLabel:
		var c LabelComponent
		if err := jsonv2.Unmarshal(val, &c); err != nil {
			return err
		}
		a.Value = &c
	case ComponentTypeFileUpload:
		var c FileUploadComponent
		if err := jsonv2.Unmarshal(val, &c); err != nil {
			return err
		}
		a.Value = &c
	default:
		a.Value = &UnknownComponent{
			Type: head.Type,
			Raw:  jsontext.Value(slices.Clone(val)),
		}
	}
	return nil
}

// MarshalJSON implements json.Marshaler for encoding/json v1 callers.
func (a AnyComponent) MarshalJSON() ([]byte, error) {
	return jsonv2.Marshal(a)
}

// UnmarshalJSON implements json.Unmarshaler for encoding/json v1 callers.
func (a *AnyComponent) UnmarshalJSON(data []byte) error {
	return jsonv2.Unmarshal(data, a)
}

// UnknownComponent preserves unrecognized or future Discord component types.
type UnknownComponent struct {
	Type ComponentType
	Raw  jsontext.Value
}

// ComponentType returns the raw type value of the unrecognized component.
func (u UnknownComponent) ComponentType() ComponentType { return u.Type }

// ComponentEmoji represents a partial emoji attached to a button or select option.
type ComponentEmoji struct {
	ID       option.Optional[snowflake.ID] `json:"id,omitzero"`
	Name     string                        `json:"name,omitzero"`
	Animated option.Optional[bool]         `json:"animated,omitzero"`
}

// ActionRowComponent groups interactive components in a horizontal row.
type ActionRowComponent struct {
	ID         option.Optional[int] `json:"id,omitzero"`
	Components []AnyComponent       `json:"components"`
}

// ComponentType returns ComponentTypeActionRow.
func (ActionRowComponent) ComponentType() ComponentType { return ComponentTypeActionRow }

// ButtonStyle determines the appearance and behavior of a ButtonComponent.
type ButtonStyle uint8

const (
	// ButtonStylePrimary is the blurple button that sends a custom_id interaction.
	ButtonStylePrimary ButtonStyle = 1
	// ButtonStyleSecondary is the grey button that sends a custom_id interaction.
	ButtonStyleSecondary ButtonStyle = 2
	// ButtonStyleSuccess is the green button that sends a custom_id interaction.
	ButtonStyleSuccess ButtonStyle = 3
	// ButtonStyleDanger is the red button that sends a custom_id interaction.
	ButtonStyleDanger ButtonStyle = 4
	// ButtonStyleLink is a grey button that opens a URL and sends no interaction.
	ButtonStyleLink ButtonStyle = 5
	// ButtonStylePremium is a blurple button that opens a purchase flow for an SKU.
	ButtonStylePremium ButtonStyle = 6
)

// ButtonComponent represents an interactive button.
type ButtonComponent struct {
	ID       option.Optional[int]          `json:"id,omitzero"`
	Style    ButtonStyle                   `json:"style"`
	Label    string                        `json:"label,omitzero"`
	Emoji    *ComponentEmoji               `json:"emoji,omitzero"`
	CustomID string                        `json:"custom_id,omitzero"`
	SKUID    option.Optional[snowflake.ID] `json:"sku_id,omitzero"`
	URL      string                        `json:"url,omitzero"`
	Disabled option.Optional[bool]         `json:"disabled,omitzero"`
}

// ComponentType returns ComponentTypeButton.
func (ButtonComponent) ComponentType() ComponentType { return ComponentTypeButton }

// SelectMenuOption represents a choice inside a StringSelect menu.
type SelectMenuOption struct {
	Label       string                `json:"label"`
	Value       string                `json:"value"`
	Description string                `json:"description,omitzero"`
	Emoji       *ComponentEmoji       `json:"emoji,omitzero"`
	Default     option.Optional[bool] `json:"default,omitzero"`
}

// SelectDefaultValueType classifies an auto-populated select menu default value.
type SelectDefaultValueType string

const (
	// SelectDefaultUser pre-selects a user.
	SelectDefaultUser SelectDefaultValueType = "user"
	// SelectDefaultRole pre-selects a role.
	SelectDefaultRole SelectDefaultValueType = "role"
	// SelectDefaultChannel pre-selects a channel.
	SelectDefaultChannel SelectDefaultValueType = "channel"
)

// SelectDefaultValue pre-selects an entity in a user/role/channel/mentionable select menu.
type SelectDefaultValue struct {
	ID   snowflake.ID           `json:"id"`
	Type SelectDefaultValueType `json:"type"`
}

// SelectMenuComponent covers all Discord select menu types (3, 5, 6, 7, 8).
type SelectMenuComponent struct {
	MenuType      ComponentType         `json:"-"`
	ID            option.Optional[int]  `json:"id,omitzero"`
	CustomID      string                `json:"custom_id"`
	Options       []SelectMenuOption    `json:"options,omitzero"`
	ChannelTypes  []ChannelType         `json:"channel_types,omitzero"`
	Placeholder   string                `json:"placeholder,omitzero"`
	DefaultValues []SelectDefaultValue  `json:"default_values,omitzero"`
	MinValues     option.Optional[int]  `json:"min_values,omitzero"`
	MaxValues     option.Optional[int]  `json:"max_values,omitzero"`
	Disabled      option.Optional[bool] `json:"disabled,omitzero"`
	Required      option.Optional[bool] `json:"required,omitzero"`
	Values        []string              `json:"values,omitzero"`
}

// ComponentType returns the menu type, or ComponentTypeStringSelect if MenuType is unset.
func (s SelectMenuComponent) ComponentType() ComponentType {
	if s.MenuType != 0 {
		return s.MenuType
	}
	return ComponentTypeStringSelect
}

// TextInputStyle selects single-line or multi-line input in a Modal.
type TextInputStyle uint8

const (
	// TextInputStyleShort is a single-line input.
	TextInputStyleShort TextInputStyle = 1
	// TextInputStyleParagraph is a multi-line input.
	TextInputStyleParagraph TextInputStyle = 2
)

// TextInputComponent represents a modal text input field.
type TextInputComponent struct {
	ID          option.Optional[int]  `json:"id,omitzero"`
	CustomID    string                `json:"custom_id"`
	Style       TextInputStyle        `json:"style"`
	Label       string                `json:"label,omitzero"`
	MinLength   option.Optional[int]  `json:"min_length,omitzero"`
	MaxLength   option.Optional[int]  `json:"max_length,omitzero"`
	Required    option.Optional[bool] `json:"required,omitzero"`
	Value       string                `json:"value,omitzero"`
	Placeholder string                `json:"placeholder,omitzero"`
}

// ComponentType returns ComponentTypeTextInput.
func (TextInputComponent) ComponentType() ComponentType { return ComponentTypeTextInput }

// UnfurledMediaItem references an attachment (`attachment://...`) or external URL for Components v2.
type UnfurledMediaItem struct {
	URL         string               `json:"url"`
	ProxyURL    string               `json:"proxy_url,omitzero"`
	Width       option.Optional[int] `json:"width,omitzero"`
	Height      option.Optional[int] `json:"height,omitzero"`
	ContentType string               `json:"content_type,omitzero"`
}

// SectionComponent (Components v2) pairs up to 3 TextDisplay components with an accessory (Thumbnail or Button).
type SectionComponent struct {
	ID         option.Optional[int] `json:"id,omitzero"`
	Components []AnyComponent       `json:"components"`
	Accessory  AnyComponent         `json:"accessory"`
}

// ComponentType returns ComponentTypeSection.
func (SectionComponent) ComponentType() ComponentType { return ComponentTypeSection }

// TextDisplayComponent (Components v2) renders markdown text inside a message or Container.
type TextDisplayComponent struct {
	ID      option.Optional[int] `json:"id,omitzero"`
	Content string               `json:"content"`
}

// ComponentType returns ComponentTypeTextDisplay.
func (TextDisplayComponent) ComponentType() ComponentType { return ComponentTypeTextDisplay }

// ThumbnailComponent (Components v2) renders an image thumbnail inside a Section accessory.
type ThumbnailComponent struct {
	ID          option.Optional[int]    `json:"id,omitzero"`
	Media       UnfurledMediaItem       `json:"media"`
	Description option.Nullable[string] `json:"description,omitzero"`
	Spoiler     option.Optional[bool]   `json:"spoiler,omitzero"`
}

// ComponentType returns ComponentTypeThumbnail.
func (ThumbnailComponent) ComponentType() ComponentType { return ComponentTypeThumbnail }

// MediaGalleryItem represents a single media entry in a MediaGalleryComponent.
type MediaGalleryItem struct {
	Media       UnfurledMediaItem       `json:"media"`
	Description option.Nullable[string] `json:"description,omitzero"`
	Spoiler     option.Optional[bool]   `json:"spoiler,omitzero"`
}

// MediaGalleryComponent (Components v2) renders a grid of up to 10 media items.
type MediaGalleryComponent struct {
	ID    option.Optional[int] `json:"id,omitzero"`
	Items []MediaGalleryItem   `json:"items"`
}

// ComponentType returns ComponentTypeMediaGallery.
func (MediaGalleryComponent) ComponentType() ComponentType { return ComponentTypeMediaGallery }

// FileComponent (Components v2) displays an uploaded file card.
type FileComponent struct {
	ID      option.Optional[int]  `json:"id,omitzero"`
	File    UnfurledMediaItem     `json:"file"`
	Spoiler option.Optional[bool] `json:"spoiler,omitzero"`
}

// ComponentType returns ComponentTypeFile.
func (FileComponent) ComponentType() ComponentType { return ComponentTypeFile }

// SeparatorSpacingSize controls vertical padding around a SeparatorComponent.
type SeparatorSpacingSize uint8

const (
	// SeparatorSpacingSmall is small padding.
	SeparatorSpacingSmall SeparatorSpacingSize = 1
	// SeparatorSpacingLarge is large padding.
	SeparatorSpacingLarge SeparatorSpacingSize = 2
)

// SeparatorComponent (Components v2) inserts vertical padding and an optional divider line.
type SeparatorComponent struct {
	ID      option.Optional[int]                  `json:"id,omitzero"`
	Divider option.Optional[bool]                 `json:"divider,omitzero"`
	Spacing option.Optional[SeparatorSpacingSize] `json:"spacing,omitzero"`
}

// ComponentType returns ComponentTypeSeparator.
func (SeparatorComponent) ComponentType() ComponentType { return ComponentTypeSeparator }

// ContainerComponent (Components v2) groups child components inside a styled card with an optional accent color.
type ContainerComponent struct {
	ID          option.Optional[int]  `json:"id,omitzero"`
	Components  []AnyComponent        `json:"components"`
	AccentColor option.Optional[int]  `json:"accent_color,omitzero"`
	Spoiler     option.Optional[bool] `json:"spoiler,omitzero"`
}

// ComponentType returns ComponentTypeContainer.
func (ContainerComponent) ComponentType() ComponentType { return ComponentTypeContainer }

// LabelComponent wraps a modal input component with a label and optional description.
type LabelComponent struct {
	ID          option.Optional[int] `json:"id,omitzero"`
	Label       string               `json:"label"`
	Description string               `json:"description,omitzero"`
	Component   AnyComponent         `json:"component"`
}

// ComponentType returns ComponentTypeLabel.
func (LabelComponent) ComponentType() ComponentType { return ComponentTypeLabel }

// FileUploadComponent allows uploading files inside a Modal Label.
type FileUploadComponent struct {
	ID        option.Optional[int]  `json:"id,omitzero"`
	CustomID  string                `json:"custom_id"`
	MinValues option.Optional[int]  `json:"min_values,omitzero"`
	MaxValues option.Optional[int]  `json:"max_values,omitzero"`
	Required  option.Optional[bool] `json:"required,omitzero"`
	Values    []snowflake.ID        `json:"values,omitzero"`
}

// ComponentType returns ComponentTypeFileUpload.
func (FileUploadComponent) ComponentType() ComponentType { return ComponentTypeFileUpload }
