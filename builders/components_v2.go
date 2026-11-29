package builders

import (
	"fmt"
	"slices"
	"strings"

	"github.com/discordgox/discord.go/formatters"
	"github.com/discordgox/discord.go/option"
	"github.com/discordgox/discord.go/types"
)

// TextDisplayBuilder constructs a Components v2 markdown TextDisplay component.
type TextDisplayBuilder struct {
	data types.TextDisplayComponent
}

// NewTextDisplay creates a TextDisplayBuilder with markdown content.
func NewTextDisplay(content string) *TextDisplayBuilder {
	return &TextDisplayBuilder{data: types.TextDisplayComponent{Content: content}}
}

// NewTextDisplayf formats content and creates a TextDisplayBuilder.
func NewTextDisplayf(format string, args ...any) *TextDisplayBuilder {
	return NewTextDisplay(fmt.Sprintf(format, args...))
}

// SetID sets the optional component identifier.
func (t *TextDisplayBuilder) SetID(id int) *TextDisplayBuilder {
	t.data.ID = option.Some(id)
	return t
}

// SetContent sets the markdown content (1-4000 runes).
func (t *TextDisplayBuilder) SetContent(content string) *TextDisplayBuilder {
	t.data.Content = content
	return t
}

// Validate checks text display content length (1-4000 runes).
func (t *TextDisplayBuilder) Validate() error {
	var errs ValidationErrors
	if n := runeLen(t.data.Content); n < 1 || n > 4000 {
		errs = append(errs, ValidationError{Builder: "TextDisplay", Field: "content", Message: "must be between 1 and 4000 characters"})
	}
	return errs.asErr()
}

// ToAnyComponent returns a cloned types.AnyComponent wrapping the text display without validating.
func (t *TextDisplayBuilder) ToAnyComponent() types.AnyComponent {
	cp := t.data
	return types.AnyComponent{Value: &cp}
}

// BuildComponent validates the text display and returns its types.AnyComponent representation.
func (t *TextDisplayBuilder) BuildComponent() (types.AnyComponent, error) {
	if err := t.Validate(); err != nil {
		return types.AnyComponent{}, err
	}
	return t.ToAnyComponent(), nil
}

// ThumbnailBuilder constructs a Components v2 Thumbnail accessory for a Section.
type ThumbnailBuilder struct {
	data types.ThumbnailComponent
}

// NewThumbnail creates a ThumbnailBuilder pointing to rawURL.
func NewThumbnail(rawURL string) *ThumbnailBuilder {
	return &ThumbnailBuilder{
		data: types.ThumbnailComponent{
			Media: types.UnfurledMediaItem{URL: rawURL},
		},
	}
}

// SetID sets the optional component identifier.
func (th *ThumbnailBuilder) SetID(id int) *ThumbnailBuilder {
	th.data.ID = option.Some(id)
	return th
}

// SetDescription sets alt text for the thumbnail (1-1024 runes).
func (th *ThumbnailBuilder) SetDescription(desc string) *ThumbnailBuilder {
	th.data.Description = option.Value(desc)
	return th
}

// SetSpoiler marks whether the thumbnail is blurred as a spoiler.
func (th *ThumbnailBuilder) SetSpoiler(spoiler bool) *ThumbnailBuilder {
	th.data.Spoiler = option.Some(spoiler)
	return th
}

// Validate checks thumbnail media URL and description length constraints.
func (th *ThumbnailBuilder) Validate() error {
	var errs ValidationErrors
	if !isValidHTTPOrAttachmentURL(th.data.Media.URL) {
		errs = append(errs, ValidationError{Builder: "Thumbnail", Field: "media.url", Message: "must be a valid http(s) or attachment:// URL"})
	}
	if desc, ok := th.data.Description.Get(); ok {
		if n := runeLen(desc); n < 1 || n > 1024 {
			errs = append(errs, ValidationError{Builder: "Thumbnail", Field: "description", Message: "must be between 1 and 1024 characters"})
		}
	}
	return errs.asErr()
}

// ToAnyComponent returns a cloned types.AnyComponent wrapping the thumbnail without validating.
func (th *ThumbnailBuilder) ToAnyComponent() types.AnyComponent {
	cp := th.data
	return types.AnyComponent{Value: &cp}
}

// BuildComponent validates the thumbnail and returns its types.AnyComponent representation.
func (th *ThumbnailBuilder) BuildComponent() (types.AnyComponent, error) {
	if err := th.Validate(); err != nil {
		return types.AnyComponent{}, err
	}
	return th.ToAnyComponent(), nil
}

// SectionBuilder constructs a Components v2 Section pairing 1..3 TextDisplays with an accessory.
type SectionBuilder struct {
	id         option.Optional[int]
	components []*TextDisplayBuilder
	accessory  ComponentBuilder
}

// NewSection creates an empty SectionBuilder.
func NewSection() *SectionBuilder {
	return &SectionBuilder{}
}

// SetID sets the optional component identifier.
func (s *SectionBuilder) SetID(id int) *SectionBuilder {
	s.id = option.Some(id)
	return s
}

// AddTextDisplays appends non-nil TextDisplayBuilder entries to the section.
func (s *SectionBuilder) AddTextDisplays(displays ...*TextDisplayBuilder) *SectionBuilder {
	for _, d := range displays {
		if d != nil {
			s.components = append(s.components, d)
		}
	}
	return s
}

// AddText appends a new TextDisplayBuilder with content to the section.
func (s *SectionBuilder) AddText(content string) *SectionBuilder {
	return s.AddTextDisplays(NewTextDisplay(content))
}

// SetButtonAccessory sets a ButtonBuilder as the section's accessory.
func (s *SectionBuilder) SetButtonAccessory(btn *ButtonBuilder) *SectionBuilder {
	s.accessory = btn
	return s
}

// SetThumbnailAccessory sets a ThumbnailBuilder as the section's accessory.
func (s *SectionBuilder) SetThumbnailAccessory(th *ThumbnailBuilder) *SectionBuilder {
	s.accessory = th
	return s
}

// Validate checks section text count (1-3) and accessory validity.
func (s *SectionBuilder) Validate() error {
	var errs ValidationErrors
	if len(s.components) < 1 || len(s.components) > 3 {
		errs = append(errs, ValidationError{Builder: "Section", Field: "components", Message: "must have between 1 and 3 TextDisplay components"})
	}
	for i, c := range s.components {
		if err := c.Validate(); err != nil {
			errs = append(errs, ValidationError{Builder: "Section", Field: fmt.Sprintf("components[%d]", i), Message: err.Error()})
		}
	}
	if s.accessory == nil {
		errs = append(errs, ValidationError{Builder: "Section", Field: "accessory", Message: "accessory (Button or Thumbnail) is required"})
	} else {
		if err := s.accessory.Validate(); err != nil {
			errs = append(errs, ValidationError{Builder: "Section", Field: "accessory", Message: err.Error()})
		}
		typ := s.accessory.ToAnyComponent().Value.ComponentType()
		if typ != types.ComponentTypeButton && typ != types.ComponentTypeThumbnail {
			errs = append(errs, ValidationError{Builder: "Section", Field: "accessory", Message: "accessory must be Button or Thumbnail"})
		}
	}
	return errs.asErr()
}

// ToAnyComponent returns a types.AnyComponent wrapping the section without validating.
func (s *SectionBuilder) ToAnyComponent() types.AnyComponent {
	children := make([]types.AnyComponent, 0, len(s.components))
	for _, c := range s.components {
		children = append(children, c.ToAnyComponent())
	}
	var acc types.AnyComponent
	if s.accessory != nil {
		acc = s.accessory.ToAnyComponent()
	}
	return types.AnyComponent{Value: &types.SectionComponent{
		ID:         s.id,
		Components: children,
		Accessory:  acc,
	}}
}

// BuildComponent validates the section and returns its types.AnyComponent representation.
func (s *SectionBuilder) BuildComponent() (types.AnyComponent, error) {
	if err := s.Validate(); err != nil {
		return types.AnyComponent{}, err
	}
	return s.ToAnyComponent(), nil
}

// MediaGalleryBuilder constructs a Components v2 MediaGallery of 1..10 items.
type MediaGalleryBuilder struct {
	data types.MediaGalleryComponent
}

// NewMediaGallery creates an empty MediaGalleryBuilder.
func NewMediaGallery() *MediaGalleryBuilder {
	return &MediaGalleryBuilder{}
}

// SetID sets the optional component identifier.
func (m *MediaGalleryBuilder) SetID(id int) *MediaGalleryBuilder {
	m.data.ID = option.Some(id)
	return m
}

// AddItem appends a media item with URL, optional alt description, and spoiler flag.
func (m *MediaGalleryBuilder) AddItem(rawURL, description string, spoiler bool) *MediaGalleryBuilder {
	item := types.MediaGalleryItem{
		Media: types.UnfurledMediaItem{URL: rawURL},
	}
	if description != "" {
		item.Description = option.Value(description)
	}
	if spoiler {
		item.Spoiler = option.Some(true)
	}
	m.data.Items = append(m.data.Items, item)
	return m
}

// Validate checks media gallery item count (1-10), URLs, and descriptions.
func (m *MediaGalleryBuilder) Validate() error {
	var errs ValidationErrors
	if len(m.data.Items) < 1 || len(m.data.Items) > 10 {
		errs = append(errs, ValidationError{Builder: "MediaGallery", Field: "items", Message: "must contain between 1 and 10 items"})
	}
	for i, item := range m.data.Items {
		if !isValidHTTPOrAttachmentURL(item.Media.URL) {
			errs = append(errs, ValidationError{Builder: "MediaGallery", Field: fmt.Sprintf("items[%d].media.url", i), Message: "must be a valid http(s) or attachment:// URL"})
		}
		if desc, ok := item.Description.Get(); ok {
			if n := runeLen(desc); n < 1 || n > 1024 {
				errs = append(errs, ValidationError{Builder: "MediaGallery", Field: fmt.Sprintf("items[%d].description", i), Message: "must be between 1 and 1024 characters"})
			}
		}
	}
	return errs.asErr()
}

// ToAnyComponent returns a cloned types.AnyComponent wrapping the media gallery without validating.
func (m *MediaGalleryBuilder) ToAnyComponent() types.AnyComponent {
	cp := m.data
	cp.Items = slices.Clone(m.data.Items)
	return types.AnyComponent{Value: &cp}
}

// BuildComponent validates the media gallery and returns its types.AnyComponent representation.
func (m *MediaGalleryBuilder) BuildComponent() (types.AnyComponent, error) {
	if err := m.Validate(); err != nil {
		return types.AnyComponent{}, err
	}
	return m.ToAnyComponent(), nil
}

// FileBuilder constructs a Components v2 File display component.
// Bare filenames (without a scheme) automatically receive the "attachment://" prefix.
type FileBuilder struct {
	data types.FileComponent
}

// NewFileComponent creates a FileBuilder for an attachment filename or attachment:// URL.
func NewFileComponent(attachmentNameOrURL string) *FileBuilder {
	u := attachmentNameOrURL
	if u != "" && !strings.Contains(u, "://") {
		u = "attachment://" + u
	}
	return &FileBuilder{
		data: types.FileComponent{
			File: types.UnfurledMediaItem{URL: u},
		},
	}
}

// SetID sets the optional component identifier.
func (f *FileBuilder) SetID(id int) *FileBuilder {
	f.data.ID = option.Some(id)
	return f
}

// SetSpoiler marks whether the file attachment is hidden behind a spoiler.
func (f *FileBuilder) SetSpoiler(spoiler bool) *FileBuilder {
	f.data.Spoiler = option.Some(spoiler)
	return f
}

// Validate checks that the file media URL uses the attachment:// scheme.
func (f *FileBuilder) Validate() error {
	var errs ValidationErrors
	if !isValidAttachmentOnlyURL(f.data.File.URL) {
		errs = append(errs, ValidationError{Builder: "File", Field: "file.url", Message: "must use the attachment:// scheme"})
	}
	return errs.asErr()
}

// ToAnyComponent returns a cloned types.AnyComponent wrapping the file component without validating.
func (f *FileBuilder) ToAnyComponent() types.AnyComponent {
	cp := f.data
	return types.AnyComponent{Value: &cp}
}

// BuildComponent validates the file component and returns its types.AnyComponent representation.
func (f *FileBuilder) BuildComponent() (types.AnyComponent, error) {
	if err := f.Validate(); err != nil {
		return types.AnyComponent{}, err
	}
	return f.ToAnyComponent(), nil
}

// SeparatorBuilder constructs a Components v2 vertical spacing/divider element.
type SeparatorBuilder struct {
	data types.SeparatorComponent
}

// NewSeparator creates an empty SeparatorBuilder.
func NewSeparator() *SeparatorBuilder {
	return &SeparatorBuilder{}
}

// SeparatorSmall creates a SeparatorBuilder with a visible divider and small spacing.
func SeparatorSmall() *SeparatorBuilder {
	return NewSeparator().SetDivider(true).SetSpacing(types.SeparatorSpacingSmall)
}

// SeparatorLarge creates a SeparatorBuilder with a visible divider and large spacing.
func SeparatorLarge() *SeparatorBuilder {
	return NewSeparator().SetDivider(true).SetSpacing(types.SeparatorSpacingLarge)
}

// SetID sets the optional component identifier.
func (s *SeparatorBuilder) SetID(id int) *SeparatorBuilder {
	s.data.ID = option.Some(id)
	return s
}

// SetDivider controls whether a horizontal rule is drawn.
func (s *SeparatorBuilder) SetDivider(divider bool) *SeparatorBuilder {
	s.data.Divider = option.Some(divider)
	return s
}

// SetSpacing sets the vertical spacing size (SeparatorSpacingSmall or SeparatorSpacingLarge).
func (s *SeparatorBuilder) SetSpacing(spacing types.SeparatorSpacingSize) *SeparatorBuilder {
	s.data.Spacing = option.Some(spacing)
	return s
}

// Validate checks that any configured spacing matches a valid SeparatorSpacingSize.
func (s *SeparatorBuilder) Validate() error {
	if sp, ok := s.data.Spacing.Unwrap(); ok && sp != types.SeparatorSpacingSmall && sp != types.SeparatorSpacingLarge {
		return ValidationErrors{{Builder: "Separator", Field: "spacing", Message: "must be SeparatorSpacingSmall (1) or SeparatorSpacingLarge (2)"}}
	}
	return nil
}

// ToAnyComponent returns a cloned types.AnyComponent wrapping the separator without validating.
func (s *SeparatorBuilder) ToAnyComponent() types.AnyComponent {
	cp := s.data
	return types.AnyComponent{Value: &cp}
}

// BuildComponent validates the separator and returns its types.AnyComponent representation.
func (s *SeparatorBuilder) BuildComponent() (types.AnyComponent, error) {
	if err := s.Validate(); err != nil {
		return types.AnyComponent{}, err
	}
	return s.ToAnyComponent(), nil
}

// ContainerBuilder constructs a Components v2 styled container card with optional accent color.
type ContainerBuilder struct {
	id          option.Optional[int]
	accentColor option.Optional[int]
	spoiler     option.Optional[bool]
	components  []ComponentBuilder
}

// NewContainer creates an empty ContainerBuilder.
func NewContainer() *ContainerBuilder {
	return &ContainerBuilder{}
}

// SetID sets the optional component identifier.
func (c *ContainerBuilder) SetID(id int) *ContainerBuilder {
	c.id = option.Some(id)
	return c
}

// SetAccentColor sets the 24-bit RGB accent bar color (0x000000-0xFFFFFF).
func (c *ContainerBuilder) SetAccentColor(rgb int) *ContainerBuilder {
	c.accentColor = option.Some(rgb)
	return c
}

// SetHexAccentColor parses a 6-digit hex color string into the container accent color.
func (c *ContainerBuilder) SetHexAccentColor(hex string) error {
	rgb, err := formatters.ParseHexColor(hex)
	if err != nil {
		return err
	}
	c.accentColor = option.Some(rgb)
	return nil
}

// SetSpoiler marks whether the container contents are hidden behind a spoiler.
func (c *ContainerBuilder) SetSpoiler(spoiler bool) *ContainerBuilder {
	c.spoiler = option.Some(spoiler)
	return c
}

// AddActionRow appends non-nil ActionRowBuilder entries to the container.
func (c *ContainerBuilder) AddActionRow(rows ...*ActionRowBuilder) *ContainerBuilder {
	for _, r := range rows {
		if r != nil {
			c.components = append(c.components, r)
		}
	}
	return c
}

// AddTextDisplay appends non-nil TextDisplayBuilder entries to the container.
func (c *ContainerBuilder) AddTextDisplay(displays ...*TextDisplayBuilder) *ContainerBuilder {
	for _, d := range displays {
		if d != nil {
			c.components = append(c.components, d)
		}
	}
	return c
}

// AddSection appends non-nil SectionBuilder entries to the container.
func (c *ContainerBuilder) AddSection(sections ...*SectionBuilder) *ContainerBuilder {
	for _, s := range sections {
		if s != nil {
			c.components = append(c.components, s)
		}
	}
	return c
}

// AddMediaGallery appends non-nil MediaGalleryBuilder entries to the container.
func (c *ContainerBuilder) AddMediaGallery(galleries ...*MediaGalleryBuilder) *ContainerBuilder {
	for _, g := range galleries {
		if g != nil {
			c.components = append(c.components, g)
		}
	}
	return c
}

// AddSeparator appends non-nil SeparatorBuilder entries to the container.
func (c *ContainerBuilder) AddSeparator(seps ...*SeparatorBuilder) *ContainerBuilder {
	for _, s := range seps {
		if s != nil {
			c.components = append(c.components, s)
		}
	}
	return c
}

// AddFile appends non-nil FileBuilder entries to the container.
func (c *ContainerBuilder) AddFile(files ...*FileBuilder) *ContainerBuilder {
	for _, f := range files {
		if f != nil {
			c.components = append(c.components, f)
		}
	}
	return c
}

// AddComponents appends non-nil ComponentBuilder entries to the container.
func (c *ContainerBuilder) AddComponents(comps ...ComponentBuilder) *ContainerBuilder {
	for _, comp := range comps {
		if comp != nil {
			c.components = append(c.components, comp)
		}
	}
	return c
}

// Validate checks container accent color, child count, and allowed child component types.
func (c *ContainerBuilder) Validate() error {
	var errs ValidationErrors
	if color, ok := c.accentColor.Unwrap(); ok && (color < 0 || color > 0xFFFFFF) {
		errs = append(errs, ValidationError{Builder: "Container", Field: "accent_color", Message: "must be between 0x000000 and 0xFFFFFF"})
	}
	if len(c.components) == 0 {
		errs = append(errs, ValidationError{Builder: "Container", Field: "components", Message: "must contain at least 1 component"})
	}
	for i, child := range c.components {
		if err := child.Validate(); err != nil {
			errs = append(errs, ValidationError{Builder: "Container", Field: fmt.Sprintf("components[%d]", i), Message: err.Error()})
		}
		typ := child.ToAnyComponent().Value.ComponentType()
		switch typ {
		case types.ComponentTypeActionRow,
			types.ComponentTypeTextDisplay,
			types.ComponentTypeSection,
			types.ComponentTypeMediaGallery,
			types.ComponentTypeSeparator,
			types.ComponentTypeFile:
		default:
			errs = append(errs, ValidationError{Builder: "Container", Field: fmt.Sprintf("components[%d]", i), Message: fmt.Sprintf("component type %d is not allowed inside Container", typ)})
		}
	}
	return errs.asErr()
}

// ToAnyComponent returns a types.AnyComponent wrapping the container without validating.
func (c *ContainerBuilder) ToAnyComponent() types.AnyComponent {
	children := make([]types.AnyComponent, 0, len(c.components))
	for _, child := range c.components {
		children = append(children, child.ToAnyComponent())
	}
	return types.AnyComponent{Value: &types.ContainerComponent{
		ID:          c.id,
		AccentColor: c.accentColor,
		Spoiler:     c.spoiler,
		Components:  children,
	}}
}

// BuildComponent validates the container and returns its types.AnyComponent representation.
func (c *ContainerBuilder) BuildComponent() (types.AnyComponent, error) {
	if err := c.Validate(); err != nil {
		return types.AnyComponent{}, err
	}
	return c.ToAnyComponent(), nil
}

// CountComponents recursively counts total nested components across roots
// to check Discord's 40-component Components v2 tree limit.
func CountComponents(roots []types.AnyComponent) int {
	total := 0
	for _, root := range roots {
		total += countComponentNode(root)
	}
	return total
}

func countComponentNode(c types.AnyComponent) int {
	if c.Value == nil {
		return 0
	}
	count := 1
	switch v := c.Value.(type) {
	case *types.ActionRowComponent:
		count += CountComponents(v.Components)
	case types.ActionRowComponent:
		count += CountComponents(v.Components)
	case *types.ContainerComponent:
		count += CountComponents(v.Components)
	case types.ContainerComponent:
		count += CountComponents(v.Components)
	case *types.SectionComponent:
		count += CountComponents(v.Components)
		count += countComponentNode(v.Accessory)
	case types.SectionComponent:
		count += CountComponents(v.Components)
		count += countComponentNode(v.Accessory)
	case *types.LabelComponent:
		count += countComponentNode(v.Component)
	case types.LabelComponent:
		count += countComponentNode(v.Component)
	}
	return count
}
