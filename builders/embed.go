package builders

import (
	"fmt"
	"slices"
	"time"

	"github.com/discordgox/discordgox/formatters"
	"github.com/discordgox/discordgox/option"
	"github.com/discordgox/discordgox/types"
)

// EmbedBuilder constructs and validates a Discord message embed.
type EmbedBuilder struct {
	data types.EmbedData
}

// NewEmbed creates an empty EmbedBuilder.
func NewEmbed() *EmbedBuilder {
	return &EmbedBuilder{}
}

// EmbedFrom clones an existing types.EmbedData into a mutable EmbedBuilder.
func EmbedFrom(existing types.EmbedData) *EmbedBuilder {
	cp := existing
	if existing.Footer != nil {
		f := *existing.Footer
		cp.Footer = &f
	}
	if existing.Image != nil {
		img := *existing.Image
		cp.Image = &img
	}
	if existing.Thumbnail != nil {
		th := *existing.Thumbnail
		cp.Thumbnail = &th
	}
	if existing.Video != nil {
		v := *existing.Video
		cp.Video = &v
	}
	if existing.Provider != nil {
		p := *existing.Provider
		cp.Provider = &p
	}
	if existing.Author != nil {
		a := *existing.Author
		cp.Author = &a
	}
	if existing.Fields != nil {
		cp.Fields = slices.Clone(existing.Fields)
	}
	return &EmbedBuilder{data: cp}
}

// SetTitle sets the embed title (up to 256 runes).
func (b *EmbedBuilder) SetTitle(title string) *EmbedBuilder {
	b.data.Title = title
	return b
}

// SetDescription sets the embed description (up to 4096 runes).
func (b *EmbedBuilder) SetDescription(desc string) *EmbedBuilder {
	b.data.Description = desc
	return b
}

// SetDescriptionf formats and sets the embed description.
func (b *EmbedBuilder) SetDescriptionf(format string, args ...any) *EmbedBuilder {
	b.data.Description = fmt.Sprintf(format, args...)
	return b
}

// SetURL sets the clickable http(s) URL for the embed title.
func (b *EmbedBuilder) SetURL(rawURL string) *EmbedBuilder {
	b.data.URL = rawURL
	return b
}

// SetColor sets the 24-bit RGB sidebar color (0x000000 black is preserved).
func (b *EmbedBuilder) SetColor(rgb int) *EmbedBuilder {
	b.data.Color = option.Some(rgb)
	return b
}

// SetHexColor parses a 6-digit hex color string (e.g. "#5865F2" or "0x000000").
func (b *EmbedBuilder) SetHexColor(hex string) error {
	c, err := formatters.ParseHexColor(hex)
	if err != nil {
		return err
	}
	b.data.Color = option.Some(c)
	return nil
}

// MustSetHexColor parses a hex color string and panics on invalid input.
func (b *EmbedBuilder) MustSetHexColor(hex string) *EmbedBuilder {
	if err := b.SetHexColor(hex); err != nil {
		panic(err)
	}
	return b
}

// ClearColor clears the embed sidebar color so it is omitted from JSON.
func (b *EmbedBuilder) ClearColor() *EmbedBuilder {
	b.data.Color = option.None[int]()
	return b
}

// SetTimestamp sets the embed timestamp converted to UTC.
func (b *EmbedBuilder) SetTimestamp(t time.Time) *EmbedBuilder {
	b.data.Timestamp = option.Some(t.UTC())
	return b
}

// SetTimestampNow sets the embed timestamp to the current UTC time.
func (b *EmbedBuilder) SetTimestampNow() *EmbedBuilder {
	return b.SetTimestamp(time.Now().UTC())
}

// SetAuthor sets the embed author block.
func (b *EmbedBuilder) SetAuthor(name, iconURL, authorURL string) *EmbedBuilder {
	b.data.Author = &types.EmbedAuthorData{
		Name:    name,
		IconURL: iconURL,
		URL:     authorURL,
	}
	return b
}

// ClearAuthor removes the embed author block.
func (b *EmbedBuilder) ClearAuthor() *EmbedBuilder {
	b.data.Author = nil
	return b
}

// SetFooter sets the embed footer text and optional icon URL.
func (b *EmbedBuilder) SetFooter(text, iconURL string) *EmbedBuilder {
	b.data.Footer = &types.EmbedFooterData{
		Text:    text,
		IconURL: iconURL,
	}
	return b
}

// ClearFooter removes the embed footer block.
func (b *EmbedBuilder) ClearFooter() *EmbedBuilder {
	b.data.Footer = nil
	return b
}

// SetImage sets the embed main image URL, or clears it when rawURL is empty.
func (b *EmbedBuilder) SetImage(rawURL string) *EmbedBuilder {
	if rawURL == "" {
		b.data.Image = nil
	} else {
		b.data.Image = &types.EmbedMediaData{URL: rawURL}
	}
	return b
}

// SetThumbnail sets the embed thumbnail URL, or clears it when rawURL is empty.
func (b *EmbedBuilder) SetThumbnail(rawURL string) *EmbedBuilder {
	if rawURL == "" {
		b.data.Thumbnail = nil
	} else {
		b.data.Thumbnail = &types.EmbedMediaData{URL: rawURL}
	}
	return b
}

// AddField appends a field to the embed.
func (b *EmbedBuilder) AddField(name, value string, inline bool) *EmbedBuilder {
	b.data.Fields = append(b.data.Fields, types.EmbedFieldData{
		Name:   name,
		Value:  value,
		Inline: option.Some(inline),
	})
	return b
}

// AddFields appends multiple EmbedFieldData entries to the embed.
func (b *EmbedBuilder) AddFields(fields ...types.EmbedFieldData) *EmbedBuilder {
	b.data.Fields = append(b.data.Fields, fields...)
	return b
}

// SetFields replaces the embed's field slice with a clone of fields.
func (b *EmbedBuilder) SetFields(fields ...types.EmbedFieldData) *EmbedBuilder {
	b.data.Fields = slices.Clone(fields)
	return b
}

// SpliceFields removes deleteCount fields starting at index and inserts fields there.
// Negative indices count backward from the end of the slice.
func (b *EmbedBuilder) SpliceFields(index, deleteCount int, fields ...types.EmbedFieldData) *EmbedBuilder {
	n := len(b.data.Fields)
	if index < 0 {
		index = n + index
	}
	if index < 0 {
		index = 0
	}
	if index > n {
		index = n
	}
	if deleteCount < 0 {
		deleteCount = 0
	}
	end := index + deleteCount
	if end > n {
		end = n
	}
	b.data.Fields = slices.Replace(b.data.Fields, index, end, fields...)
	return b
}

// TotalCharacters returns the total UTF-8 rune count counted toward Discord's 6000-char embed limit.
func (b *EmbedBuilder) TotalCharacters() int {
	total := runeLen(b.data.Title) + runeLen(b.data.Description)
	if b.data.Footer != nil {
		total += runeLen(b.data.Footer.Text)
	}
	if b.data.Author != nil {
		total += runeLen(b.data.Author.Name)
	}
	for _, f := range b.data.Fields {
		total += runeLen(f.Name) + runeLen(f.Value)
	}
	return total
}

// Validate verifies all Discord API v10 Embed length, count, color, and URL constraints.
func (b *EmbedBuilder) Validate() error {
	var errs ValidationErrors

	hasContent := b.data.Title != "" ||
		b.data.Description != "" ||
		len(b.data.Fields) > 0 ||
		b.data.Footer != nil ||
		b.data.Author != nil ||
		b.data.Image != nil ||
		b.data.Thumbnail != nil
	if !hasContent {
		errs = append(errs, ValidationError{Builder: "Embed", Message: "embed must have at least a title, description, field, footer, author, image, or thumbnail"})
	}

	if runeLen(b.data.Title) > 256 {
		errs = append(errs, ValidationError{Builder: "Embed", Field: "title", Message: "must be 256 or fewer characters"})
	}
	if runeLen(b.data.Description) > 4096 {
		errs = append(errs, ValidationError{Builder: "Embed", Field: "description", Message: "must be 4096 or fewer characters"})
	}
	if b.data.URL != "" && !isValidHTTPURL(b.data.URL) {
		errs = append(errs, ValidationError{Builder: "Embed", Field: "url", Message: "must be a valid http(s) URL"})
	}
	if color, ok := b.data.Color.Unwrap(); ok && (color < 0 || color > 0xFFFFFF) {
		errs = append(errs, ValidationError{Builder: "Embed", Field: "color", Message: "must be between 0x000000 and 0xFFFFFF"})
	}

	if b.data.Author != nil {
		if n := runeLen(b.data.Author.Name); n < 1 || n > 256 {
			errs = append(errs, ValidationError{Builder: "Embed", Field: "author.name", Message: "must be between 1 and 256 characters"})
		}
		if b.data.Author.URL != "" && !isValidHTTPURL(b.data.Author.URL) {
			errs = append(errs, ValidationError{Builder: "Embed", Field: "author.url", Message: "must be a valid http(s) URL"})
		}
		if b.data.Author.IconURL != "" && !isValidHTTPOrAttachmentURL(b.data.Author.IconURL) {
			errs = append(errs, ValidationError{Builder: "Embed", Field: "author.icon_url", Message: "must be a valid http(s) or attachment:// URL"})
		}
	}

	if b.data.Footer != nil {
		if n := runeLen(b.data.Footer.Text); n < 1 || n > 2048 {
			errs = append(errs, ValidationError{Builder: "Embed", Field: "footer.text", Message: "must be between 1 and 2048 characters"})
		}
		if b.data.Footer.IconURL != "" && !isValidHTTPOrAttachmentURL(b.data.Footer.IconURL) {
			errs = append(errs, ValidationError{Builder: "Embed", Field: "footer.icon_url", Message: "must be a valid http(s) or attachment:// URL"})
		}
	}

	if b.data.Image != nil && !isValidHTTPOrAttachmentURL(b.data.Image.URL) {
		errs = append(errs, ValidationError{Builder: "Embed", Field: "image.url", Message: "must be a valid http(s) or attachment:// URL"})
	}
	if b.data.Thumbnail != nil && !isValidHTTPOrAttachmentURL(b.data.Thumbnail.URL) {
		errs = append(errs, ValidationError{Builder: "Embed", Field: "thumbnail.url", Message: "must be a valid http(s) or attachment:// URL"})
	}

	if len(b.data.Fields) > 25 {
		errs = append(errs, ValidationError{Builder: "Embed", Field: "fields", Message: "must contain 25 or fewer fields"})
	}
	for i, f := range b.data.Fields {
		if n := runeLen(f.Name); n < 1 || n > 256 {
			errs = append(errs, ValidationError{Builder: "Embed", Field: fmt.Sprintf("fields[%d].name", i), Message: "must be between 1 and 256 characters"})
		}
		if n := runeLen(f.Value); n < 1 || n > 1024 {
			errs = append(errs, ValidationError{Builder: "Embed", Field: fmt.Sprintf("fields[%d].value", i), Message: "must be between 1 and 1024 characters"})
		}
	}

	if b.TotalCharacters() > 6000 {
		errs = append(errs, ValidationError{Builder: "Embed", Message: "combined embed character length must not exceed 6000"})
	}

	return errs.asErr()
}

// Data returns a snapshot of the underlying types.EmbedData without running validation.
func (b *EmbedBuilder) Data() types.EmbedData {
	return EmbedFrom(b.data).data
}

// Build validates the embed and returns the finalized types.EmbedData.
func (b *EmbedBuilder) Build() (types.EmbedData, error) {
	if err := b.Validate(); err != nil {
		return types.EmbedData{}, err
	}
	return b.Data(), nil
}
