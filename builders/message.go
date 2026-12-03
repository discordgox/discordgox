package builders

import (
	"fmt"
	"io"
	"slices"

	"github.com/discordgox/discordgox/bitfield"
	"github.com/discordgox/discordgox/option"
	"github.com/discordgox/discordgox/rest"
	"github.com/discordgox/discordgox/snowflake"
	"github.com/discordgox/discordgox/types"
)

// PollBuilder constructs and validates a native Discord Poll payload.
type PollBuilder struct {
	data types.PollData
}

// NewPoll creates a PollBuilder with the given question and default layout.
func NewPoll(question string) *PollBuilder {
	return &PollBuilder{
		data: types.PollData{
			Question:   types.PollMediaData{Text: question},
			LayoutType: types.PollLayoutDefault,
		},
	}
}

// AddAnswer appends an answer choice with text and an optional emoji.
func (p *PollBuilder) AddAnswer(text string, emoji *types.EmojiData) *PollBuilder {
	p.data.Answers = append(p.data.Answers, types.PollAnswerData{
		PollMedia: types.PollMediaData{
			Text:  text,
			Emoji: emoji,
		},
	})
	return p
}

// SetDurationHours sets how many hours the poll stays open (1-768).
func (p *PollBuilder) SetDurationHours(hours int) *PollBuilder {
	p.data.Duration = option.Some(hours)
	return p
}

// SetMultiSelect controls whether voters can select multiple answers.
func (p *PollBuilder) SetMultiSelect(allow bool) *PollBuilder {
	p.data.AllowMultiselect = allow
	return p
}

// Validate checks poll question, answer, and duration limits against Discord API v10.
func (p *PollBuilder) Validate() error {
	var errs ValidationErrors
	if n := runeLen(p.data.Question.Text); n < 1 || n > 300 {
		errs = append(errs, ValidationError{Builder: "Poll", Field: "question.text", Message: "must be between 1 and 300 characters"})
	}
	if len(p.data.Answers) < 1 || len(p.data.Answers) > 10 {
		errs = append(errs, ValidationError{Builder: "Poll", Field: "answers", Message: "must contain between 1 and 10 answers"})
	}
	for i, a := range p.data.Answers {
		if n := runeLen(a.PollMedia.Text); n < 1 || n > 55 {
			errs = append(errs, ValidationError{Builder: "Poll", Field: fmt.Sprintf("answers[%d].poll_media.text", i), Message: "must be between 1 and 55 characters"})
		}
	}
	if dur, ok := p.data.Duration.Unwrap(); ok && (dur < 1 || dur > 768) {
		errs = append(errs, ValidationError{Builder: "Poll", Field: "duration", Message: "must be between 1 and 768 hours"})
	}
	return errs.asErr()
}

// Build validates and returns a cloned types.PollData payload.
func (p *PollBuilder) Build() (types.PollData, error) {
	if err := p.Validate(); err != nil {
		return types.PollData{}, err
	}
	cp := p.data
	cp.Answers = slices.Clone(p.data.Answers)
	return cp, nil
}

// AllowedMentionsBuilder controls mention ping parsing on Discord messages.
type AllowedMentionsBuilder struct {
	data types.AllowedMentionsData
}

// NewAllowedMentions creates an empty AllowedMentionsBuilder.
func NewAllowedMentions() *AllowedMentionsBuilder {
	return &AllowedMentionsBuilder{}
}

// SuppressAll disables all user, role, @everyone/@here, and reply mention pings.
func (a *AllowedMentionsBuilder) SuppressAll() *AllowedMentionsBuilder {
	a.data.Parse = []types.AllowedMentionType{}
	a.data.Users = nil
	a.data.Roles = nil
	a.data.RepliedUser = option.Some(false)
	return a
}

// ParseUsers enables parsing of user mentions in message content.
func (a *AllowedMentionsBuilder) ParseUsers() *AllowedMentionsBuilder {
	return a.addParse(types.AllowedMentionUsers)
}

// ParseRoles enables parsing of role mentions in message content.
func (a *AllowedMentionsBuilder) ParseRoles() *AllowedMentionsBuilder {
	return a.addParse(types.AllowedMentionRoles)
}

// ParseEveryone enables parsing of @everyone and @here mentions in message content.
func (a *AllowedMentionsBuilder) ParseEveryone() *AllowedMentionsBuilder {
	return a.addParse(types.AllowedMentionEveryone)
}

func (a *AllowedMentionsBuilder) addParse(t types.AllowedMentionType) *AllowedMentionsBuilder {
	if !slices.Contains(a.data.Parse, t) {
		a.data.Parse = append(a.data.Parse, t)
	}
	return a
}

// AllowUsers appends specific user IDs allowed to be pinged.
func (a *AllowedMentionsBuilder) AllowUsers(ids ...snowflake.ID) *AllowedMentionsBuilder {
	a.data.Users = append(a.data.Users, ids...)
	return a
}

// AllowRoles appends specific role IDs allowed to be pinged.
func (a *AllowedMentionsBuilder) AllowRoles(ids ...snowflake.ID) *AllowedMentionsBuilder {
	a.data.Roles = append(a.data.Roles, ids...)
	return a
}

// SetRepliedUser controls whether replying to a message pings its author.
func (a *AllowedMentionsBuilder) SetRepliedUser(ping bool) *AllowedMentionsBuilder {
	a.data.RepliedUser = option.Some(ping)
	return a
}

// Build returns a cloned types.AllowedMentionsData payload.
func (a *AllowedMentionsBuilder) Build() types.AllowedMentionsData {
	cp := a.data
	if a.data.Parse != nil {
		cp.Parse = slices.Clone(a.data.Parse)
	}
	cp.Users = slices.Clone(a.data.Users)
	cp.Roles = slices.Clone(a.data.Roles)
	return cp
}

// MessageBuilder constructs complete message, edit, and interaction reply payloads.
type MessageBuilder struct {
	content         option.Optional[string]
	tts             option.Optional[bool]
	embeds          []*EmbedBuilder
	components      []ComponentBuilder
	flags           bitfield.MessageFlags
	poll            *PollBuilder
	replyRef        *types.MessageReferenceData
	allowedMentions *AllowedMentionsBuilder
	files           []rest.File
}

// NewMessage creates an empty MessageBuilder.
func NewMessage() *MessageBuilder {
	return &MessageBuilder{}
}

// SetContent sets the message text content (up to 2000 runes).
func (m *MessageBuilder) SetContent(content string) *MessageBuilder {
	m.content = option.Some(content)
	return m
}

// SetContentf formats and sets the message text content.
func (m *MessageBuilder) SetContentf(format string, args ...any) *MessageBuilder {
	return m.SetContent(fmt.Sprintf(format, args...))
}

// SetTTS enables or disables text-to-speech playback for the message.
func (m *MessageBuilder) SetTTS(tts bool) *MessageBuilder {
	m.tts = option.Some(tts)
	return m
}

// AddEmbeds appends non-nil EmbedBuilder entries to the message.
func (m *MessageBuilder) AddEmbeds(embeds ...*EmbedBuilder) *MessageBuilder {
	for _, e := range embeds {
		if e != nil {
			m.embeds = append(m.embeds, e)
		}
	}
	return m
}

// AddActionRow appends non-nil ActionRowBuilder entries to the message components.
func (m *MessageBuilder) AddActionRow(rows ...*ActionRowBuilder) *MessageBuilder {
	for _, r := range rows {
		if r != nil {
			m.components = append(m.components, r)
		}
	}
	return m
}

// AddComponents appends non-nil ComponentBuilder entries to the message.
func (m *MessageBuilder) AddComponents(comps ...ComponentBuilder) *MessageBuilder {
	for _, c := range comps {
		if c != nil {
			m.components = append(m.components, c)
		}
	}
	return m
}

// UseComponentsV2 enables MessageFlagIsComponentsV2 (1 << 15).
// Note: Discord rejects `content`, `embeds`, and `poll` when Components v2 is enabled.
func (m *MessageBuilder) UseComponentsV2() *MessageBuilder {
	m.flags = m.flags.Add(bitfield.MessageFlagIsComponentsV2)
	return m
}

// SetEphemeral sets or clears MessageFlagEphemeral on interaction replies.
func (m *MessageBuilder) SetEphemeral(ephemeral bool) *MessageBuilder {
	if ephemeral {
		m.flags = m.flags.Add(bitfield.MessageFlagEphemeral)
	} else {
		m.flags = m.flags.Remove(bitfield.MessageFlagEphemeral)
	}
	return m
}

// SuppressEmbeds sets or clears MessageFlagSuppressEmbeds.
func (m *MessageBuilder) SuppressEmbeds(suppress bool) *MessageBuilder {
	if suppress {
		m.flags = m.flags.Add(bitfield.MessageFlagSuppressEmbeds)
	} else {
		m.flags = m.flags.Remove(bitfield.MessageFlagSuppressEmbeds)
	}
	return m
}

// SuppressNotifications sets or clears MessageFlagSuppressNotifications.
func (m *MessageBuilder) SuppressNotifications(suppress bool) *MessageBuilder {
	if suppress {
		m.flags = m.flags.Add(bitfield.MessageFlagSuppressNotifications)
	} else {
		m.flags = m.flags.Remove(bitfield.MessageFlagSuppressNotifications)
	}
	return m
}

// SetPoll attaches a PollBuilder to the message.
func (m *MessageBuilder) SetPoll(poll *PollBuilder) *MessageBuilder {
	m.poll = poll
	return m
}

// SetReply configures the message as a reply to messageID.
func (m *MessageBuilder) SetReply(messageID snowflake.ID, failIfNotExists bool) *MessageBuilder {
	m.replyRef = &types.MessageReferenceData{
		Type:            option.Some(types.MessageReferenceDefault),
		MessageID:       option.Some(messageID),
		FailIfNotExists: option.Some(failIfNotExists),
	}
	return m
}

// SetAllowedMentions sets the AllowedMentionsBuilder controlling ping behavior.
func (m *MessageBuilder) SetAllowedMentions(am *AllowedMentionsBuilder) *MessageBuilder {
	m.allowedMentions = am
	return m
}

// AddFile attaches an in-memory byte slice as a multipart file upload.
func (m *MessageBuilder) AddFile(name string, data []byte) *MessageBuilder {
	m.files = append(m.files, rest.File{Name: name, Bytes: data})
	return m
}

// AddReaderFile attaches a streaming io.Reader as a multipart file upload.
func (m *MessageBuilder) AddReaderFile(name, contentType string, r io.Reader) *MessageBuilder {
	m.files = append(m.files, rest.File{Name: name, ContentType: contentType, Reader: r})
	return m
}

// Validate checks content, embeds, poll, components, and Components v2 rules against Discord API v10 limits.
func (m *MessageBuilder) Validate() error {
	var errs ValidationErrors
	isV2 := m.flags.Has(bitfield.MessageFlagIsComponentsV2)

	contentVal, hasContent := m.content.Unwrap()
	if hasContent && runeLen(contentVal) > 2000 {
		errs = append(errs, ValidationError{Builder: "Message", Field: "content", Message: "must be 2000 or fewer characters"})
	}

	if len(m.embeds) > 10 {
		errs = append(errs, ValidationError{Builder: "Message", Field: "embeds", Message: "must contain 10 or fewer embeds"})
	}
	totalEmbedChars := 0
	for i, e := range m.embeds {
		if err := e.Validate(); err != nil {
			errs = append(errs, ValidationError{Builder: "Message", Field: fmt.Sprintf("embeds[%d]", i), Message: err.Error()})
		}
		totalEmbedChars += e.TotalCharacters()
	}
	if totalEmbedChars > 6000 {
		errs = append(errs, ValidationError{Builder: "Message", Field: "embeds", Message: "combined embed character count must be 6000 or fewer"})
	}

	if m.poll != nil {
		if err := m.poll.Validate(); err != nil {
			errs = append(errs, ValidationError{Builder: "Message", Field: "poll", Message: err.Error()})
		}
	}

	builtComps := make([]types.AnyComponent, 0, len(m.components))
	for i, c := range m.components {
		if err := c.Validate(); err != nil {
			errs = append(errs, ValidationError{Builder: "Message", Field: fmt.Sprintf("components[%d]", i), Message: err.Error()})
		}
		builtComps = append(builtComps, c.ToAnyComponent())
	}

	if isV2 {
		if hasContent && contentVal != "" {
			errs = append(errs, ValidationError{Builder: "Message", Field: "content", Message: "content cannot be used together with MessageFlagIsComponentsV2"})
		}
		if len(m.embeds) > 0 {
			errs = append(errs, ValidationError{Builder: "Message", Field: "embeds", Message: "embeds cannot be used together with MessageFlagIsComponentsV2"})
		}
		if m.poll != nil {
			errs = append(errs, ValidationError{Builder: "Message", Field: "poll", Message: "poll cannot be used together with MessageFlagIsComponentsV2"})
		}
		if len(m.components) == 0 {
			errs = append(errs, ValidationError{Builder: "Message", Field: "components", Message: "Components v2 messages require at least 1 component"})
		}
		if len(m.components) > 10 {
			errs = append(errs, ValidationError{Builder: "Message", Field: "components", Message: "Components v2 messages allow at most 10 top-level components"})
		}
		if CountComponents(builtComps) > 40 {
			errs = append(errs, ValidationError{Builder: "Message", Field: "components", Message: "Components v2 messages allow at most 40 total nested components"})
		}
	} else {
		if len(m.components) > 5 {
			errs = append(errs, ValidationError{Builder: "Message", Field: "components", Message: "legacy messages allow at most 5 ActionRow components"})
		}
		for i, comp := range builtComps {
			if comp.Value == nil || comp.Value.ComponentType() != types.ComponentTypeActionRow {
				errs = append(errs, ValidationError{Builder: "Message", Field: fmt.Sprintf("components[%d]", i), Message: "legacy messages only allow ActionRow top-level components"})
			}
		}
		if (!hasContent || contentVal == "") && len(m.embeds) == 0 && len(m.components) == 0 && m.poll == nil && len(m.files) == 0 {
			errs = append(errs, ValidationError{Builder: "Message", Message: "message cannot be completely empty"})
		}
	}

	return errs.asErr()
}

func buildFileAttachments(files []rest.File) []types.AttachmentData {
	atts := make([]types.AttachmentData, len(files))
	for i, f := range files {
		name := f.Name
		if name == "" {
			name = fmt.Sprintf("file-%d", i)
		}
		atts[i] = types.AttachmentData{
			ID:       snowflake.ID(i),
			Filename: name,
		}
	}
	return atts
}

// Build validates and constructs rest.CreateMessageParams.
func (m *MessageBuilder) Build() (rest.CreateMessageParams, error) {
	if err := m.Validate(); err != nil {
		return rest.CreateMessageParams{}, err
	}

	var replyRef *types.MessageReferenceData
	if m.replyRef != nil {
		cp := *m.replyRef
		replyRef = &cp
	}
	params := rest.CreateMessageParams{
		Content:          m.content,
		TTS:              m.tts,
		MessageReference: replyRef,
		Files:            slices.Clone(m.files),
	}
	if len(params.Files) > 0 {
		params.Attachments = buildFileAttachments(params.Files)
	}
	if !m.flags.IsZero() {
		params.Flags = option.Some(m.flags)
	}
	if len(m.embeds) > 0 {
		params.Embeds = make([]types.EmbedData, 0, len(m.embeds))
		for _, e := range m.embeds {
			params.Embeds = append(params.Embeds, e.Data())
		}
	}
	if len(m.components) > 0 {
		params.Components = make([]types.AnyComponent, 0, len(m.components))
		for _, c := range m.components {
			params.Components = append(params.Components, c.ToAnyComponent())
		}
	}
	if m.poll != nil {
		p, err := m.poll.Build()
		if err != nil {
			return rest.CreateMessageParams{}, err
		}
		params.Poll = &p
	}
	if m.allowedMentions != nil {
		am := m.allowedMentions.Build()
		params.AllowedMentions = &am
	}
	return params, nil
}

// BuildEdit validates and constructs rest.EditMessageParams.
func (m *MessageBuilder) BuildEdit() (rest.EditMessageParams, error) {
	if err := m.Validate(); err != nil {
		return rest.EditMessageParams{}, err
	}

	params := rest.EditMessageParams{
		Files: slices.Clone(m.files),
	}
	if len(params.Files) > 0 {
		params.Attachments = option.Value(buildFileAttachments(params.Files))
	}
	if v, ok := m.content.Unwrap(); ok {
		params.Content = option.Value(v)
	}
	if !m.flags.IsZero() {
		params.Flags = option.Value(m.flags)
	}
	if len(m.embeds) > 0 {
		embeds := make([]types.EmbedData, 0, len(m.embeds))
		for _, e := range m.embeds {
			embeds = append(embeds, e.Data())
		}
		params.Embeds = option.Value(embeds)
	}
	if len(m.components) > 0 {
		comps := make([]types.AnyComponent, 0, len(m.components))
		for _, c := range m.components {
			comps = append(comps, c.ToAnyComponent())
		}
		params.Components = option.Value(comps)
	}
	if m.allowedMentions != nil {
		params.AllowedMentions = option.Value(m.allowedMentions.Build())
	}
	return params, nil
}

// BuildInteractionReply validates and constructs a ChannelMessageWithSource InteractionCallbackResponse.
func (m *MessageBuilder) BuildInteractionReply(ephemeral bool) (types.InteractionCallbackResponse, []rest.File, error) {
	params, err := m.Build()
	if err != nil {
		return types.InteractionCallbackResponse{}, nil, err
	}
	flags := params.Flags
	if ephemeral {
		flags = option.Some(flags.ValueOr(0) | bitfield.MessageFlagEphemeral)
	}

	data := &types.InteractionCallbackData{
		TTS:             params.TTS,
		Content:         params.Content,
		Embeds:          params.Embeds,
		AllowedMentions: params.AllowedMentions,
		Flags:           flags,
		Components:      params.Components,
		Attachments:     params.Attachments,
		Poll:            params.Poll,
	}
	return types.InteractionCallbackResponse{
		Type: types.InteractionCallbackChannelMessageWithSource,
		Data: data,
	}, params.Files, nil
}
