package builders

import (
	"fmt"
	"slices"

	"github.com/discordgox/discordgox/option"
	"github.com/discordgox/discordgox/snowflake"
	"github.com/discordgox/discordgox/types"
)

// ComponentBuilder is implemented by every v1, Modal, and Components v2 builder.
type ComponentBuilder interface {
	Validate() error
	ToAnyComponent() types.AnyComponent
	BuildComponent() (types.AnyComponent, error)
}

// ButtonBuilder constructs a Discord interactive button component.
type ButtonBuilder struct {
	data types.ButtonComponent
}

// NewButton creates a ButtonBuilder defaulting to ButtonStylePrimary.
func NewButton() *ButtonBuilder {
	return &ButtonBuilder{
		data: types.ButtonComponent{Style: types.ButtonStylePrimary},
	}
}

// NewPrimaryButton creates a Primary-style interactive button with customID and label.
func NewPrimaryButton(customID, label string) *ButtonBuilder {
	return NewButton().SetStyle(types.ButtonStylePrimary).SetCustomID(customID).SetLabel(label)
}

// NewSecondaryButton creates a Secondary-style interactive button with customID and label.
func NewSecondaryButton(customID, label string) *ButtonBuilder {
	return NewButton().SetStyle(types.ButtonStyleSecondary).SetCustomID(customID).SetLabel(label)
}

// NewSuccessButton creates a Success-style interactive button with customID and label.
func NewSuccessButton(customID, label string) *ButtonBuilder {
	return NewButton().SetStyle(types.ButtonStyleSuccess).SetCustomID(customID).SetLabel(label)
}

// NewDangerButton creates a Danger-style interactive button with customID and label.
func NewDangerButton(customID, label string) *ButtonBuilder {
	return NewButton().SetStyle(types.ButtonStyleDanger).SetCustomID(customID).SetLabel(label)
}

// NewLinkButton creates a Link-style button pointing to rawURL with label.
func NewLinkButton(rawURL, label string) *ButtonBuilder {
	return NewButton().SetStyle(types.ButtonStyleLink).SetURL(rawURL).SetLabel(label)
}

// NewPremiumButton creates a Premium-style upsell button for skuID.
func NewPremiumButton(skuID snowflake.ID) *ButtonBuilder {
	return NewButton().SetStyle(types.ButtonStylePremium).SetSKUID(skuID)
}

// SetID sets the optional component identifier.
func (b *ButtonBuilder) SetID(id int) *ButtonBuilder {
	b.data.ID = option.Some(id)
	return b
}

// SetStyle sets the button visual style.
func (b *ButtonBuilder) SetStyle(style types.ButtonStyle) *ButtonBuilder {
	b.data.Style = style
	return b
}

// SetLabel sets the button text label (up to 80 runes).
func (b *ButtonBuilder) SetLabel(label string) *ButtonBuilder {
	b.data.Label = label
	return b
}

// SetCustomID sets the developer-defined custom_id for interactive buttons (1-100 runes).
func (b *ButtonBuilder) SetCustomID(customID string) *ButtonBuilder {
	b.data.CustomID = customID
	return b
}

// SetURL sets the target URL for link buttons.
func (b *ButtonBuilder) SetURL(rawURL string) *ButtonBuilder {
	b.data.URL = rawURL
	return b
}

// SetSKUID sets the purchasable SKU ID for premium buttons.
func (b *ButtonBuilder) SetSKUID(skuID snowflake.ID) *ButtonBuilder {
	b.data.SKUID = option.Some(skuID)
	return b
}

// SetDisabled controls whether the button is disabled.
func (b *ButtonBuilder) SetDisabled(disabled bool) *ButtonBuilder {
	b.data.Disabled = option.Some(disabled)
	return b
}

// SetEmoji attaches a Unicode or custom emoji to the button.
func (b *ButtonBuilder) SetEmoji(name string, id snowflake.ID, animated bool) *ButtonBuilder {
	em := &types.ComponentEmoji{Name: name}
	if id != 0 {
		em.ID = option.Some(id)
		em.Animated = option.Some(animated)
	}
	b.data.Emoji = em
	return b
}

// Validate checks button style, label, custom_id, URL, and SKU constraints against Discord API v10.
func (b *ButtonBuilder) Validate() error {
	var errs ValidationErrors
	switch b.data.Style {
	case types.ButtonStylePrimary, types.ButtonStyleSecondary, types.ButtonStyleSuccess, types.ButtonStyleDanger:
		if n := runeLen(b.data.CustomID); n < 1 || n > 100 {
			errs = append(errs, ValidationError{Builder: "Button", Field: "custom_id", Message: "must be between 1 and 100 characters"})
		}
		if b.data.URL != "" {
			errs = append(errs, ValidationError{Builder: "Button", Field: "url", Message: "non-link buttons must not set url"})
		}
		if b.data.Label == "" && b.data.Emoji == nil {
			errs = append(errs, ValidationError{Builder: "Button", Message: "must have either label or emoji"})
		}
	case types.ButtonStyleLink:
		if !isValidButtonURL(b.data.URL) {
			errs = append(errs, ValidationError{Builder: "Button", Field: "url", Message: "must be a valid http(s) or discord:// URL (<= 512 chars)"})
		}
		if b.data.CustomID != "" {
			errs = append(errs, ValidationError{Builder: "Button", Field: "custom_id", Message: "link buttons must not set custom_id"})
		}
		if b.data.Label == "" && b.data.Emoji == nil {
			errs = append(errs, ValidationError{Builder: "Button", Message: "link buttons must have either label or emoji"})
		}
	case types.ButtonStylePremium:
		if b.data.SKUID.ValueOr(0) == 0 {
			errs = append(errs, ValidationError{Builder: "Button", Field: "sku_id", Message: "premium buttons require sku_id"})
		}
		if b.data.CustomID != "" || b.data.URL != "" || b.data.Label != "" || b.data.Emoji != nil {
			errs = append(errs, ValidationError{Builder: "Button", Message: "premium buttons cannot set custom_id, url, label, or emoji"})
		}
	default:
		errs = append(errs, ValidationError{Builder: "Button", Field: "style", Message: fmt.Sprintf("invalid button style %d", b.data.Style)})
	}

	if runeLen(b.data.Label) > 80 {
		errs = append(errs, ValidationError{Builder: "Button", Field: "label", Message: "must be 80 or fewer characters"})
	}
	return errs.asErr()
}

// ToAnyComponent returns a cloned types.AnyComponent wrapping the button without validating.
func (b *ButtonBuilder) ToAnyComponent() types.AnyComponent {
	cp := b.data
	if b.data.Emoji != nil {
		em := *b.data.Emoji
		cp.Emoji = &em
	}
	return types.AnyComponent{Value: &cp}
}

// BuildComponent validates the button and returns its types.AnyComponent representation.
func (b *ButtonBuilder) BuildComponent() (types.AnyComponent, error) {
	if err := b.Validate(); err != nil {
		return types.AnyComponent{}, err
	}
	return b.ToAnyComponent(), nil
}

// SelectMenuBuilder constructs String, User, Role, Channel, or Mentionable select menus.
type SelectMenuBuilder struct {
	data types.SelectMenuComponent
}

// NewStringSelectMenu creates a string select menu builder with customID.
func NewStringSelectMenu(customID string) *SelectMenuBuilder {
	return &SelectMenuBuilder{data: types.SelectMenuComponent{MenuType: types.ComponentTypeStringSelect, CustomID: customID}}
}

// NewUserSelectMenu creates a user select menu builder with customID.
func NewUserSelectMenu(customID string) *SelectMenuBuilder {
	return &SelectMenuBuilder{data: types.SelectMenuComponent{MenuType: types.ComponentTypeUserSelect, CustomID: customID}}
}

// NewRoleSelectMenu creates a role select menu builder with customID.
func NewRoleSelectMenu(customID string) *SelectMenuBuilder {
	return &SelectMenuBuilder{data: types.SelectMenuComponent{MenuType: types.ComponentTypeRoleSelect, CustomID: customID}}
}

// NewChannelSelectMenu creates a channel select menu builder with customID.
func NewChannelSelectMenu(customID string) *SelectMenuBuilder {
	return &SelectMenuBuilder{data: types.SelectMenuComponent{MenuType: types.ComponentTypeChannelSelect, CustomID: customID}}
}

// NewMentionableSelectMenu creates a mentionable select menu builder with customID.
func NewMentionableSelectMenu(customID string) *SelectMenuBuilder {
	return &SelectMenuBuilder{data: types.SelectMenuComponent{MenuType: types.ComponentTypeMentionableSelect, CustomID: customID}}
}

// SetID sets the optional component identifier.
func (s *SelectMenuBuilder) SetID(id int) *SelectMenuBuilder {
	s.data.ID = option.Some(id)
	return s
}

// SetPlaceholder sets the placeholder text shown when no option is selected (up to 150 runes).
func (s *SelectMenuBuilder) SetPlaceholder(placeholder string) *SelectMenuBuilder {
	s.data.Placeholder = placeholder
	return s
}

// SetMinValues sets the minimum number of selectable values (0-25).
func (s *SelectMenuBuilder) SetMinValues(n int) *SelectMenuBuilder {
	s.data.MinValues = option.Some(n)
	return s
}

// SetMaxValues sets the maximum number of selectable values (1-25).
func (s *SelectMenuBuilder) SetMaxValues(n int) *SelectMenuBuilder {
	s.data.MaxValues = option.Some(n)
	return s
}

// SetDisabled controls whether the select menu is disabled.
func (s *SelectMenuBuilder) SetDisabled(disabled bool) *SelectMenuBuilder {
	s.data.Disabled = option.Some(disabled)
	return s
}

// SetRequired marks whether selection is required when used inside a modal Label.
func (s *SelectMenuBuilder) SetRequired(required bool) *SelectMenuBuilder {
	s.data.Required = option.Some(required)
	return s
}

// AddOption appends a string select option with label, value, description, and default flag.
func (s *SelectMenuBuilder) AddOption(label, value, description string, isDefault bool) *SelectMenuBuilder {
	opt := types.SelectMenuOption{
		Label:       label,
		Value:       value,
		Description: description,
	}
	if isDefault {
		opt.Default = option.Some(true)
	}
	s.data.Options = append(s.data.Options, opt)
	return s
}

// AddOptions appends multiple types.SelectMenuOption entries.
func (s *SelectMenuBuilder) AddOptions(opts ...types.SelectMenuOption) *SelectMenuBuilder {
	s.data.Options = append(s.data.Options, opts...)
	return s
}

// AddChannelTypes restricts a channel select menu to the given channel types.
func (s *SelectMenuBuilder) AddChannelTypes(ct ...types.ChannelType) *SelectMenuBuilder {
	s.data.ChannelTypes = append(s.data.ChannelTypes, ct...)
	return s
}

// AddDefaultValues appends pre-selected entity IDs for auto-populated select menus.
func (s *SelectMenuBuilder) AddDefaultValues(vals ...types.SelectDefaultValue) *SelectMenuBuilder {
	s.data.DefaultValues = append(s.data.DefaultValues, vals...)
	return s
}

// Validate checks select menu fields, options, and value bounds against Discord API v10.
func (s *SelectMenuBuilder) Validate() error {
	var errs ValidationErrors
	if n := runeLen(s.data.CustomID); n < 1 || n > 100 {
		errs = append(errs, ValidationError{Builder: "SelectMenu", Field: "custom_id", Message: "must be between 1 and 100 characters"})
	}
	if runeLen(s.data.Placeholder) > 150 {
		errs = append(errs, ValidationError{Builder: "SelectMenu", Field: "placeholder", Message: "must be 150 or fewer characters"})
	}
	if minV, ok := s.data.MinValues.Unwrap(); ok && (minV < 0 || minV > 25) {
		errs = append(errs, ValidationError{Builder: "SelectMenu", Field: "min_values", Message: "must be between 0 and 25"})
	}
	if maxV, ok := s.data.MaxValues.Unwrap(); ok && (maxV < 1 || maxV > 25) {
		errs = append(errs, ValidationError{Builder: "SelectMenu", Field: "max_values", Message: "must be between 1 and 25"})
	}
	if minV, okMin := s.data.MinValues.Unwrap(); okMin && minV > effectiveMaxValues(s.data.MaxValues) {
		errs = append(errs, ValidationError{Builder: "SelectMenu", Field: "min_values", Message: "min_values cannot exceed max_values"})
	}

	if s.data.ComponentType() == types.ComponentTypeStringSelect {
		if len(s.data.Options) < 1 || len(s.data.Options) > 25 {
			errs = append(errs, ValidationError{Builder: "SelectMenu", Field: "options", Message: "string select must have between 1 and 25 options"})
		}
		if minV, ok := s.data.MinValues.Unwrap(); ok && len(s.data.Options) < minV {
			errs = append(errs, ValidationError{Builder: "SelectMenu", Field: "options", Message: "options count must be >= min_values"})
		}
		for i, o := range s.data.Options {
			if n := runeLen(o.Label); n < 1 || n > 100 {
				errs = append(errs, ValidationError{Builder: "SelectMenu", Field: fmt.Sprintf("options[%d].label", i), Message: "must be between 1 and 100 characters"})
			}
			if n := runeLen(o.Value); n < 1 || n > 100 {
				errs = append(errs, ValidationError{Builder: "SelectMenu", Field: fmt.Sprintf("options[%d].value", i), Message: "must be between 1 and 100 characters"})
			}
			if runeLen(o.Description) > 100 {
				errs = append(errs, ValidationError{Builder: "SelectMenu", Field: fmt.Sprintf("options[%d].description", i), Message: "must be 100 or fewer characters"})
			}
		}
	}
	if len(s.data.DefaultValues) > 25 {
		errs = append(errs, ValidationError{Builder: "SelectMenu", Field: "default_values", Message: "must contain 25 or fewer default values"})
	}
	return errs.asErr()
}

// ToAnyComponent returns a cloned types.AnyComponent wrapping the select menu without validating.
func (s *SelectMenuBuilder) ToAnyComponent() types.AnyComponent {
	cp := s.data
	cp.Options = slices.Clone(s.data.Options)
	cp.ChannelTypes = slices.Clone(s.data.ChannelTypes)
	cp.DefaultValues = slices.Clone(s.data.DefaultValues)
	return types.AnyComponent{Value: &cp}
}

// BuildComponent validates the select menu and returns its types.AnyComponent representation.
func (s *SelectMenuBuilder) BuildComponent() (types.AnyComponent, error) {
	if err := s.Validate(); err != nil {
		return types.AnyComponent{}, err
	}
	return s.ToAnyComponent(), nil
}

// ActionRowBuilder groups interactive components horizontally.
type ActionRowBuilder struct {
	id         option.Optional[int]
	components []ComponentBuilder
}

// NewActionRow creates an ActionRowBuilder populated with components.
func NewActionRow(components ...ComponentBuilder) *ActionRowBuilder {
	ar := &ActionRowBuilder{}
	return ar.AddComponents(components...)
}

// SetID sets the optional component identifier.
func (r *ActionRowBuilder) SetID(id int) *ActionRowBuilder {
	r.id = option.Some(id)
	return r
}

// AddComponents appends non-nil ComponentBuilder entries to the action row.
func (r *ActionRowBuilder) AddComponents(components ...ComponentBuilder) *ActionRowBuilder {
	for _, c := range components {
		if c != nil {
			r.components = append(r.components, c)
		}
	}
	return r
}

// Validate checks action row child count and component-type exclusivity rules.
func (r *ActionRowBuilder) Validate() error {
	var errs ValidationErrors
	if len(r.components) == 0 {
		errs = append(errs, ValidationError{Builder: "ActionRow", Field: "components", Message: "must contain at least 1 component"})
		return errs.asErr()
	}

	var buttonCount, selectCount, inputCount int
	for i, c := range r.components {
		if err := c.Validate(); err != nil {
			errs = append(errs, ValidationError{Builder: "ActionRow", Field: fmt.Sprintf("components[%d]", i), Message: err.Error()})
		}
		typ := c.ToAnyComponent().Value.ComponentType()
		switch typ {
		case types.ComponentTypeButton:
			buttonCount++
		case types.ComponentTypeStringSelect,
			types.ComponentTypeUserSelect,
			types.ComponentTypeRoleSelect,
			types.ComponentTypeMentionableSelect,
			types.ComponentTypeChannelSelect:
			selectCount++
		case types.ComponentTypeTextInput:
			inputCount++
		default:
			errs = append(errs, ValidationError{Builder: "ActionRow", Field: fmt.Sprintf("components[%d]", i), Message: fmt.Sprintf("component type %d is not valid inside ActionRow", typ)})
		}
	}

	if buttonCount > 5 {
		errs = append(errs, ValidationError{Builder: "ActionRow", Field: "components", Message: "cannot contain more than 5 buttons"})
	}
	if selectCount > 1 || (selectCount > 0 && len(r.components) > 1) {
		errs = append(errs, ValidationError{Builder: "ActionRow", Field: "components", Message: "select menu must be the sole component in an ActionRow"})
	}
	if inputCount > 1 || (inputCount > 0 && len(r.components) > 1) {
		errs = append(errs, ValidationError{Builder: "ActionRow", Field: "components", Message: "text input must be the sole component in an ActionRow"})
	}
	return errs.asErr()
}

// ToAnyComponent returns a types.AnyComponent wrapping the action row without validating.
func (r *ActionRowBuilder) ToAnyComponent() types.AnyComponent {
	children := make([]types.AnyComponent, 0, len(r.components))
	for _, c := range r.components {
		children = append(children, c.ToAnyComponent())
	}
	return types.AnyComponent{Value: &types.ActionRowComponent{
		ID:         r.id,
		Components: children,
	}}
}

// BuildComponent validates the action row and returns its types.AnyComponent representation.
func (r *ActionRowBuilder) BuildComponent() (types.AnyComponent, error) {
	if err := r.Validate(); err != nil {
		return types.AnyComponent{}, err
	}
	return r.ToAnyComponent(), nil
}

// TextInputBuilder constructs a Modal text input field.
type TextInputBuilder struct {
	data types.TextInputComponent
}

// NewTextInput creates a TextInputBuilder with customID and style.
func NewTextInput(customID string, style types.TextInputStyle) *TextInputBuilder {
	return &TextInputBuilder{
		data: types.TextInputComponent{
			CustomID: customID,
			Style:    style,
		},
	}
}

// SetID sets the optional component identifier.
func (t *TextInputBuilder) SetID(id int) *TextInputBuilder {
	t.data.ID = option.Some(id)
	return t
}

// SetLabel sets the text input label (up to 45 runes).
func (t *TextInputBuilder) SetLabel(label string) *TextInputBuilder {
	t.data.Label = label
	return t
}

// SetPlaceholder sets the placeholder text (up to 100 runes).
func (t *TextInputBuilder) SetPlaceholder(placeholder string) *TextInputBuilder {
	t.data.Placeholder = placeholder
	return t
}

// SetValue sets the pre-filled input value (up to 4000 runes).
func (t *TextInputBuilder) SetValue(value string) *TextInputBuilder {
	t.data.Value = value
	return t
}

// SetRequired marks whether filling in the text input is required.
func (t *TextInputBuilder) SetRequired(required bool) *TextInputBuilder {
	t.data.Required = option.Some(required)
	return t
}

// SetMinLength sets the minimum input length (0-4000).
func (t *TextInputBuilder) SetMinLength(n int) *TextInputBuilder {
	t.data.MinLength = option.Some(n)
	return t
}

// SetMaxLength sets the maximum input length (1-4000).
func (t *TextInputBuilder) SetMaxLength(n int) *TextInputBuilder {
	t.data.MaxLength = option.Some(n)
	return t
}

// Validate checks text input custom_id, style, and length constraints against Discord API v10.
func (t *TextInputBuilder) Validate() error {
	var errs ValidationErrors
	if n := runeLen(t.data.CustomID); n < 1 || n > 100 {
		errs = append(errs, ValidationError{Builder: "TextInput", Field: "custom_id", Message: "must be between 1 and 100 characters"})
	}
	if t.data.Style != types.TextInputStyleShort && t.data.Style != types.TextInputStyleParagraph {
		errs = append(errs, ValidationError{Builder: "TextInput", Field: "style", Message: "must be TextInputStyleShort or TextInputStyleParagraph"})
	}
	if runeLen(t.data.Label) > 45 {
		errs = append(errs, ValidationError{Builder: "TextInput", Field: "label", Message: "must be 45 or fewer characters"})
	}
	if runeLen(t.data.Placeholder) > 100 {
		errs = append(errs, ValidationError{Builder: "TextInput", Field: "placeholder", Message: "must be 100 or fewer characters"})
	}
	if runeLen(t.data.Value) > 4000 {
		errs = append(errs, ValidationError{Builder: "TextInput", Field: "value", Message: "must be 4000 or fewer characters"})
	}
	if minL, okMin := t.data.MinLength.Unwrap(); okMin {
		if minL < 0 || minL > 4000 {
			errs = append(errs, ValidationError{Builder: "TextInput", Field: "min_length", Message: "must be between 0 and 4000"})
		}
		if maxL, okMax := t.data.MaxLength.Unwrap(); okMax && minL > maxL {
			errs = append(errs, ValidationError{Builder: "TextInput", Field: "min_length", Message: "min_length cannot exceed max_length"})
		}
	}
	if maxL, okMax := t.data.MaxLength.Unwrap(); okMax && (maxL < 1 || maxL > 4000) {
		errs = append(errs, ValidationError{Builder: "TextInput", Field: "max_length", Message: "must be between 1 and 4000"})
	}
	return errs.asErr()
}

// ToAnyComponent returns a cloned types.AnyComponent wrapping the text input without validating.
func (t *TextInputBuilder) ToAnyComponent() types.AnyComponent {
	cp := t.data
	return types.AnyComponent{Value: &cp}
}

// BuildComponent validates the text input and returns its types.AnyComponent representation.
func (t *TextInputBuilder) BuildComponent() (types.AnyComponent, error) {
	if err := t.Validate(); err != nil {
		return types.AnyComponent{}, err
	}
	return t.ToAnyComponent(), nil
}

// LabelBuilder wraps a Modal input component with a title and optional description.
type LabelBuilder struct {
	id          option.Optional[int]
	label       string
	description string
	component   ComponentBuilder
}

// NewLabel creates a LabelBuilder wrapping component with label.
func NewLabel(label string, component ComponentBuilder) *LabelBuilder {
	return &LabelBuilder{label: label, component: component}
}

// SetID sets the optional component identifier.
func (l *LabelBuilder) SetID(id int) *LabelBuilder {
	l.id = option.Some(id)
	return l
}

// SetDescription sets the helper description shown under the label (up to 100 runes).
func (l *LabelBuilder) SetDescription(desc string) *LabelBuilder {
	l.description = desc
	return l
}

// Validate checks label length, description length, and child component validity.
func (l *LabelBuilder) Validate() error {
	var errs ValidationErrors
	if n := runeLen(l.label); n < 1 || n > 45 {
		errs = append(errs, ValidationError{Builder: "Label", Field: "label", Message: "must be between 1 and 45 characters"})
	}
	if runeLen(l.description) > 100 {
		errs = append(errs, ValidationError{Builder: "Label", Field: "description", Message: "must be 100 or fewer characters"})
	}
	if l.component == nil {
		errs = append(errs, ValidationError{Builder: "Label", Field: "component", Message: "child component is required"})
	} else {
		child := l.component.ToAnyComponent()
		if child.Value == nil || !isAllowedLabelChild(child.Value.ComponentType()) {
			errs = append(errs, ValidationError{Builder: "Label", Field: "component", Message: "label child must be a TextInput, SelectMenu, or FileUpload component"})
		}
		if err := l.component.Validate(); err != nil {
			errs = append(errs, ValidationError{Builder: "Label", Field: "component", Message: err.Error()})
		}
	}
	return errs.asErr()
}

func effectiveMaxValues(maxOpt option.Optional[int]) int {
	if maxV, ok := maxOpt.Unwrap(); ok {
		return maxV
	}
	return 1
}

func isAllowedLabelChild(t types.ComponentType) bool {
	switch t {
	case types.ComponentTypeTextInput,
		types.ComponentTypeStringSelect,
		types.ComponentTypeUserSelect,
		types.ComponentTypeRoleSelect,
		types.ComponentTypeMentionableSelect,
		types.ComponentTypeChannelSelect,
		types.ComponentTypeFileUpload:
		return true
	default:
		return false
	}
}

// ToAnyComponent returns a types.AnyComponent wrapping the label without validating.
func (l *LabelBuilder) ToAnyComponent() types.AnyComponent {
	var child types.AnyComponent
	if l.component != nil {
		child = l.component.ToAnyComponent()
	}
	return types.AnyComponent{Value: &types.LabelComponent{
		ID:          l.id,
		Label:       l.label,
		Description: l.description,
		Component:   child,
	}}
}

// BuildComponent validates the label and returns its types.AnyComponent representation.
func (l *LabelBuilder) BuildComponent() (types.AnyComponent, error) {
	if err := l.Validate(); err != nil {
		return types.AnyComponent{}, err
	}
	return l.ToAnyComponent(), nil
}

// FileUploadBuilder constructs a modal file-upload component (placed inside a Label).
type FileUploadBuilder struct {
	data types.FileUploadComponent
}

// NewFileUpload creates a FileUploadBuilder with customID.
func NewFileUpload(customID string) *FileUploadBuilder {
	return &FileUploadBuilder{data: types.FileUploadComponent{CustomID: customID}}
}

// SetID sets the optional component identifier.
func (f *FileUploadBuilder) SetID(id int) *FileUploadBuilder {
	f.data.ID = option.Some(id)
	return f
}

// SetMinValues sets the minimum number of uploaded files (0-10).
func (f *FileUploadBuilder) SetMinValues(n int) *FileUploadBuilder {
	f.data.MinValues = option.Some(n)
	return f
}

// SetMaxValues sets the maximum number of uploaded files (1-10).
func (f *FileUploadBuilder) SetMaxValues(n int) *FileUploadBuilder {
	f.data.MaxValues = option.Some(n)
	return f
}

// SetRequired marks whether at least one uploaded file is required.
func (f *FileUploadBuilder) SetRequired(required bool) *FileUploadBuilder {
	f.data.Required = option.Some(required)
	return f
}

// Validate checks file upload custom_id and min/max file counts against Discord API v10.
func (f *FileUploadBuilder) Validate() error {
	var errs ValidationErrors
	if n := runeLen(f.data.CustomID); n < 1 || n > 100 {
		errs = append(errs, ValidationError{Builder: "FileUpload", Field: "custom_id", Message: "must be between 1 and 100 characters"})
	}
	if minV, ok := f.data.MinValues.Unwrap(); ok && (minV < 0 || minV > 10) {
		errs = append(errs, ValidationError{Builder: "FileUpload", Field: "min_values", Message: "must be between 0 and 10"})
	}
	if maxV, ok := f.data.MaxValues.Unwrap(); ok && (maxV < 1 || maxV > 10) {
		errs = append(errs, ValidationError{Builder: "FileUpload", Field: "max_values", Message: "must be between 1 and 10"})
	}
	if minV, okMin := f.data.MinValues.Unwrap(); okMin && minV > effectiveMaxValues(f.data.MaxValues) {
		errs = append(errs, ValidationError{Builder: "FileUpload", Field: "min_values", Message: "min_values cannot exceed max_values"})
	}
	return errs.asErr()
}

// ToAnyComponent returns a cloned types.AnyComponent wrapping the file upload without validating.
func (f *FileUploadBuilder) ToAnyComponent() types.AnyComponent {
	cp := f.data
	return types.AnyComponent{Value: &cp}
}

// BuildComponent validates the file upload and returns its types.AnyComponent representation.
func (f *FileUploadBuilder) BuildComponent() (types.AnyComponent, error) {
	if err := f.Validate(); err != nil {
		return types.AnyComponent{}, err
	}
	return f.ToAnyComponent(), nil
}

// ModalBuilder constructs a Discord Modal interaction callback payload.
type ModalBuilder struct {
	customID   string
	title      string
	components []ComponentBuilder
}

// NewModal creates a ModalBuilder with customID and title.
func NewModal(customID, title string) *ModalBuilder {
	return &ModalBuilder{
		customID: customID,
		title:    title,
	}
}

// AddActionRow appends non-nil ActionRowBuilder entries to the modal.
func (m *ModalBuilder) AddActionRow(rows ...*ActionRowBuilder) *ModalBuilder {
	for _, r := range rows {
		if r != nil {
			m.components = append(m.components, r)
		}
	}
	return m
}

// AddLabel appends non-nil LabelBuilder entries to the modal.
func (m *ModalBuilder) AddLabel(labels ...*LabelBuilder) *ModalBuilder {
	for _, l := range labels {
		if l != nil {
			m.components = append(m.components, l)
		}
	}
	return m
}

// AddTextDisplay appends non-nil TextDisplayBuilder entries to the modal.
func (m *ModalBuilder) AddTextDisplay(displays ...*TextDisplayBuilder) *ModalBuilder {
	for _, d := range displays {
		if d != nil {
			m.components = append(m.components, d)
		}
	}
	return m
}

// Validate checks modal custom_id, title, top-level component count (1-5), and allowed child types.
func (m *ModalBuilder) Validate() error {
	var errs ValidationErrors
	if n := runeLen(m.customID); n < 1 || n > 100 {
		errs = append(errs, ValidationError{Builder: "Modal", Field: "custom_id", Message: "must be between 1 and 100 characters"})
	}
	if n := runeLen(m.title); n < 1 || n > 45 {
		errs = append(errs, ValidationError{Builder: "Modal", Field: "title", Message: "must be between 1 and 45 characters"})
	}
	if len(m.components) < 1 || len(m.components) > 5 {
		errs = append(errs, ValidationError{Builder: "Modal", Field: "components", Message: "must have between 1 and 5 top-level components"})
	}
	for i, c := range m.components {
		if err := c.Validate(); err != nil {
			errs = append(errs, ValidationError{Builder: "Modal", Field: fmt.Sprintf("components[%d]", i), Message: err.Error()})
		}
		typ := c.ToAnyComponent().Value.ComponentType()
		if typ != types.ComponentTypeActionRow && typ != types.ComponentTypeLabel && typ != types.ComponentTypeTextDisplay {
			errs = append(errs, ValidationError{Builder: "Modal", Field: fmt.Sprintf("components[%d]", i), Message: fmt.Sprintf("component type %d is not allowed at Modal top level", typ)})
		}
	}
	return errs.asErr()
}

// BuildCallback validates the modal and returns a ready-to-send InteractionCallbackResponse.
func (m *ModalBuilder) BuildCallback() (types.InteractionCallbackResponse, error) {
	if err := m.Validate(); err != nil {
		return types.InteractionCallbackResponse{}, err
	}
	comps := make([]types.AnyComponent, 0, len(m.components))
	for _, c := range m.components {
		comps = append(comps, c.ToAnyComponent())
	}
	return types.InteractionCallbackResponse{
		Type: types.InteractionCallbackModal,
		Data: &types.InteractionCallbackData{
			CustomID:   m.customID,
			Title:      m.title,
			Components: comps,
		},
	}, nil
}
