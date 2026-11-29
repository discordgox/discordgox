package discord

import (
	"context"
	jsonv2 "encoding/json/v2"
	"errors"
	"slices"
	"strings"
	"sync"

	"github.com/discordgox/discord.go/bitfield"
	"github.com/discordgox/discord.go/builders"
	"github.com/discordgox/discord.go/cache"
	"github.com/discordgox/discord.go/option"
	"github.com/discordgox/discord.go/rest"
	"github.com/discordgox/discord.go/router"
	"github.com/discordgox/discord.go/types"
)

// ErrInteractionAlreadyAcknowledged is returned when sending a second initial
// callback to an interaction that has already been replied to or deferred.
var ErrInteractionAlreadyAcknowledged = errors.New("discord: interaction has already been acknowledged")

// OptionResolver hoists Discord slash command subcommand/subcommand-group nesting
// and provides typed getters and resolved entity lookups for command options.
type OptionResolver struct {
	client          *Client
	guildID         Snowflake
	subcommandGroup string
	subcommand      string
	options         []types.InteractionOptionValue
	byName          map[string]types.InteractionOptionValue
	resolved        *types.ResolvedData
}

func newOptionResolver(c *Client, guildID Snowflake, data *types.InteractionPayloadData) *OptionResolver {
	r := &OptionResolver{
		client:  c,
		guildID: guildID,
		byName:  make(map[string]types.InteractionOptionValue),
	}
	if data == nil {
		return r
	}
	r.resolved = data.Resolved

	opts := data.Options
	if len(opts) == 1 && opts[0].Type == types.OptionTypeSubcommandGroup {
		r.subcommandGroup = opts[0].Name
		opts = opts[0].Options
	}
	if len(opts) == 1 && opts[0].Type == types.OptionTypeSubcommand {
		r.subcommand = opts[0].Name
		opts = opts[0].Options
	}

	r.options = slices.Clone(opts)
	for _, opt := range opts {
		r.byName[opt.Name] = opt
	}
	return r
}

// SubcommandGroup returns the selected subcommand group name, if any.
func (r *OptionResolver) SubcommandGroup() (string, bool) {
	return r.subcommandGroup, r.subcommandGroup != ""
}

// Subcommand returns the selected subcommand name, if any.
func (r *OptionResolver) Subcommand() (string, bool) {
	return r.subcommand, r.subcommand != ""
}

// Has reports whether an option named name was provided.
func (r *OptionResolver) Has(name string) bool {
	_, ok := r.byName[name]
	return ok
}

// Get returns the raw option value named name, if present.
func (r *OptionResolver) Get(name string) (types.InteractionOptionValue, bool) {
	opt, ok := r.byName[name]
	return opt, ok
}

// String decodes and returns a string option value by name.
func (r *OptionResolver) String(name string) (string, bool) {
	opt, ok := r.byName[name]
	if !ok || len(opt.Value) == 0 {
		return "", false
	}
	var v string
	if err := jsonv2.Unmarshal(opt.Value, &v); err != nil {
		return "", false
	}
	return v, true
}

// Int decodes and returns an integer option value by name.
func (r *OptionResolver) Int(name string) (int64, bool) {
	opt, ok := r.byName[name]
	if !ok || len(opt.Value) == 0 {
		return 0, false
	}
	var v int64
	if err := jsonv2.Unmarshal(opt.Value, &v); err != nil {
		return 0, false
	}
	return v, true
}

// Float decodes and returns a floating-point option value by name.
func (r *OptionResolver) Float(name string) (float64, bool) {
	opt, ok := r.byName[name]
	if !ok || len(opt.Value) == 0 {
		return 0, false
	}
	var v float64
	if err := jsonv2.Unmarshal(opt.Value, &v); err != nil {
		return 0, false
	}
	return v, true
}

// Bool decodes and returns a boolean option value by name.
func (r *OptionResolver) Bool(name string) (bool, bool) {
	opt, ok := r.byName[name]
	if !ok || len(opt.Value) == 0 {
		return false, false
	}
	var v bool
	if err := jsonv2.Unmarshal(opt.Value, &v); err != nil {
		return false, false
	}
	return v, true
}

// Snowflake decodes and returns a non-zero Snowflake option value by name.
func (r *OptionResolver) Snowflake(name string) (Snowflake, bool) {
	opt, ok := r.byName[name]
	if !ok || len(opt.Value) == 0 {
		return 0, false
	}
	var id Snowflake
	if err := jsonv2.Unmarshal(opt.Value, &id); err != nil {
		return 0, false
	}
	return id, id != 0
}

// Focused returns the name, option type, and raw user-typed string of whichever
// option currently has focused=true in an autocomplete interaction.
func (r *OptionResolver) Focused() (name string, typ types.ApplicationCommandOptionType, value string, ok bool) {
	for _, opt := range r.options {
		if !opt.Focused.ValueOr(false) {
			continue
		}
		var s string
		if len(opt.Value) > 0 {
			if err := jsonv2.Unmarshal(opt.Value, &s); err != nil {
				s = strings.TrimSpace(string(opt.Value))
			}
		}
		return opt.Name, opt.Type, s, true
	}
	return "", 0, "", false
}

// User looks up the resolved User for a user or mentionable option by name.
func (r *OptionResolver) User(name string) (*User, bool) {
	if r.resolved == nil {
		return nil, false
	}
	id, ok := r.Snowflake(name)
	if !ok {
		return nil, false
	}
	u, exists := r.resolved.Users[id]
	if !exists {
		return nil, false
	}
	return &User{Client: r.client, Data: u, partial: u.Username == ""}, true
}

// Member looks up the resolved guild Member for a user or mentionable option by name.
func (r *OptionResolver) Member(name string) (*Member, bool) {
	if r.resolved == nil {
		return nil, false
	}
	id, ok := r.Snowflake(name)
	if !ok {
		return nil, false
	}
	m, exists := r.resolved.Members[id]
	if !exists {
		return nil, false
	}
	if m.GuildID == 0 {
		m.GuildID = r.guildID
	}
	if m.User == nil {
		if u, ok := r.resolved.Users[id]; ok {
			uc := u
			m.User = &uc
		}
	}
	return &Member{Client: r.client, Data: m, partial: m.JoinedAt.IsZero()}, true
}

// Role looks up the resolved RoleData for a role or mentionable option by name.
func (r *OptionResolver) Role(name string) (types.RoleData, bool) {
	if r.resolved == nil {
		return types.RoleData{}, false
	}
	id, ok := r.Snowflake(name)
	if !ok {
		return types.RoleData{}, false
	}
	role, exists := r.resolved.Roles[id]
	return role, exists
}

// Channel looks up the resolved Channel for a channel option by name.
func (r *OptionResolver) Channel(name string) (*Channel, bool) {
	if r.resolved == nil {
		return nil, false
	}
	id, ok := r.Snowflake(name)
	if !ok {
		return nil, false
	}
	ch, exists := r.resolved.Channels[id]
	if !exists {
		return nil, false
	}
	return &Channel{Client: r.client, Data: ch}, true
}

// Attachment looks up the resolved AttachmentData for an attachment option by name.
func (r *OptionResolver) Attachment(name string) (types.AttachmentData, bool) {
	if r.resolved == nil {
		return types.AttachmentData{}, false
	}
	id, ok := r.Snowflake(name)
	if !ok {
		return types.AttachmentData{}, false
	}
	att, exists := r.resolved.Attachments[id]
	return att, exists
}

// ReplyOptions configures an Interaction initial reply or message update.
type ReplyOptions struct {
	Content         option.Optional[string]
	Embeds          []types.EmbedData
	Components      []types.AnyComponent
	Attachments     []types.AttachmentData
	AllowedMentions *types.AllowedMentionsData
	Poll            *types.PollData
	Flags           bitfield.MessageFlags
	TTS             bool
	Ephemeral       bool
	Files           []rest.File
	WithResponse    bool
}

func (o ReplyOptions) toCallbackData() *types.InteractionCallbackData {
	flags := o.Flags
	if o.Ephemeral {
		flags |= bitfield.MessageFlagEphemeral
	}
	data := &types.InteractionCallbackData{
		Content:         o.Content,
		Embeds:          o.Embeds,
		Components:      o.Components,
		Attachments:     o.Attachments,
		AllowedMentions: o.AllowedMentions,
		Poll:            o.Poll,
	}
	if o.TTS {
		data.TTS = option.Some(true)
	}
	if !flags.IsZero() {
		data.Flags = option.Some(flags)
	}
	return data
}

// Interaction wraps types.InteractionData with typed option/modal extraction
// and thread-safe response/defer/edit/followup tracking.
type Interaction struct {
	Client  *Client
	ShardID int
	Data    types.InteractionData

	mu           sync.Mutex
	inFlight     bool
	acked        bool
	deferred     bool
	callbackHook func(ctx context.Context, cb types.InteractionCallbackResponse, files []rest.File, withResponse bool) (*types.MessageData, error)

	optionsOnce sync.Once
	options     *OptionResolver
}

func (c *Client) wrapInteraction(data types.InteractionData, shardID int) *Interaction {
	return &Interaction{
		Client:  c,
		ShardID: shardID,
		Data:    data,
	}
}

// ID returns the interaction Snowflake ID.
func (i *Interaction) ID() Snowflake { return i.Data.ID }

// Type returns the Discord interaction type.
func (i *Interaction) Type() types.InteractionType { return i.Data.Type }

// GuildID returns the guild Snowflake ID where the interaction occurred, if any.
func (i *Interaction) GuildID() (Snowflake, bool) { return i.Data.GuildID.Unwrap() }

// ChannelID returns the channel Snowflake ID associated with the interaction, or 0 if absent.
func (i *Interaction) ChannelID() Snowflake {
	if id, ok := i.Data.ChannelID.Unwrap(); ok && id != 0 {
		return id
	}
	if i.Data.Channel != nil {
		return i.Data.Channel.ID
	}
	if i.Data.Message != nil {
		return i.Data.Message.ChannelID
	}
	return 0
}

// Message returns the attached message for component interactions, or nil.
func (i *Interaction) Message() *Message {
	if i.Data.Message == nil {
		return nil
	}
	return i.Client.wrapMessage(*i.Data.Message, i.Data.Message.Author == nil || i.Data.Message.Timestamp.IsZero())
}

// User returns the invoking User from top-level user or guild member data, or nil.
func (i *Interaction) User() *User {
	if i.Data.User != nil {
		return i.Client.wrapUser(*i.Data.User, i.Data.User.Username == "")
	}
	if i.Data.Member != nil && i.Data.Member.User != nil {
		return i.Client.wrapUser(*i.Data.Member.User, i.Data.Member.User.Username == "")
	}
	return nil
}

// Member returns the invoking guild Member, or nil outside a guild.
func (i *Interaction) Member() *Member {
	if i.Data.Member == nil {
		return nil
	}
	m := *i.Data.Member
	if m.GuildID == 0 {
		m.GuildID = i.Data.GuildID.ValueOr(0)
	}
	if m.User == nil && i.Data.User != nil {
		u := *i.Data.User
		m.User = &u
	}
	return i.Client.wrapMember(m, m.JoinedAt.IsZero())
}

// CommandName returns the application command name, or "" if not a command interaction.
func (i *Interaction) CommandName() string {
	if i.Data.Data == nil {
		return ""
	}
	return i.Data.Data.Name
}

// CustomID returns the component or modal custom_id, or "" if not present.
func (i *Interaction) CustomID() string {
	if i.Data.Data == nil {
		return ""
	}
	return i.Data.Data.CustomID
}

// Values returns the selected string values for a select-menu interaction.
func (i *Interaction) Values() []string {
	if i.Data.Data == nil {
		return nil
	}
	return i.Data.Data.Values
}

// TargetID returns the target user or message ID for a context-menu command interaction.
func (i *Interaction) TargetID() (Snowflake, bool) {
	if i.Data.Data == nil {
		return 0, false
	}
	return i.Data.Data.TargetID.Unwrap()
}

// Options returns a lazy OptionResolver with subcommand/group nesting hoisted.
func (i *Interaction) Options() *OptionResolver {
	i.optionsOnce.Do(func() {
		var payload *types.InteractionPayloadData
		if i.Data.Data != nil {
			payload = i.Data.Data
		}
		i.options = newOptionResolver(i.Client, i.Data.GuildID.ValueOr(0), payload)
	})
	return i.options
}

// IsAcknowledged reports whether an initial callback response has succeeded.
func (i *Interaction) IsAcknowledged() bool {
	i.mu.Lock()
	defer i.mu.Unlock()
	return i.acked
}

// IsDeferred reports whether the interaction was initially acknowledged via DeferReply or DeferUpdate.
func (i *Interaction) IsDeferred() bool {
	i.mu.Lock()
	defer i.mu.Unlock()
	return i.deferred
}

// ModalValue returns the first string value submitted for customID in a modal submit
// interaction (supporting both v1 ActionRow TextInputs and v2 Label inputs).
func (i *Interaction) ModalValue(customID string) (string, bool) {
	vals, ok := i.ModalValues(customID)
	if !ok || len(vals) == 0 {
		return "", false
	}
	return vals[0], true
}

// ModalValues returns all values submitted for customID in a modal submit interaction
// across ActionRow TextInputs, SelectMenus, Label children, and FileUpload components.
func (i *Interaction) ModalValues(customID string) ([]string, bool) {
	if i.Data.Data == nil || len(i.Data.Data.Components) == 0 {
		return nil, false
	}
	return findModalValues(i.Data.Data.Components, customID)
}

func findModalValues(comps []types.AnyComponent, customID string) ([]string, bool) {
	for _, anyComp := range comps {
		if vals, ok := matchModalComponent(anyComp.Value, customID); ok {
			return vals, true
		}
	}
	return nil, false
}

func matchModalComponent(comp types.Component, customID string) ([]string, bool) {
	switch c := comp.(type) {
	case nil:
		return nil, false
	case *types.TextInputComponent:
		if c != nil && c.CustomID == customID {
			return []string{c.Value}, true
		}
	case types.TextInputComponent:
		if c.CustomID == customID {
			return []string{c.Value}, true
		}
	case *types.SelectMenuComponent:
		if c != nil && c.CustomID == customID {
			return slices.Clone(c.Values), true
		}
	case types.SelectMenuComponent:
		if c.CustomID == customID {
			return slices.Clone(c.Values), true
		}
	case *types.FileUploadComponent:
		if c != nil && c.CustomID == customID {
			out := make([]string, len(c.Values))
			for idx, id := range c.Values {
				out[idx] = id.String()
			}
			return out, true
		}
	case types.FileUploadComponent:
		if c.CustomID == customID {
			out := make([]string, len(c.Values))
			for idx, id := range c.Values {
				out[idx] = id.String()
			}
			return out, true
		}
	case *types.ActionRowComponent:
		if c != nil {
			return findModalValues(c.Components, customID)
		}
	case types.ActionRowComponent:
		return findModalValues(c.Components, customID)
	case *types.LabelComponent:
		if c != nil {
			return matchModalComponent(c.Component.Value, customID)
		}
	case types.LabelComponent:
		return matchModalComponent(c.Component.Value, customID)
	case *types.ContainerComponent:
		if c != nil {
			return findModalValues(c.Components, customID)
		}
	case types.ContainerComponent:
		return findModalValues(c.Components, customID)
	case *types.SectionComponent:
		if c != nil {
			return findModalValues(c.Components, customID)
		}
	case types.SectionComponent:
		return findModalValues(c.Components, customID)
	}
	return nil, false
}

func (i *Interaction) sendCallback(
	ctx context.Context,
	cb types.InteractionCallbackResponse,
	files []rest.File,
	withResponse bool,
	isDefer bool,
) (*Message, error) {
	i.mu.Lock()
	if i.acked || i.inFlight {
		i.mu.Unlock()
		return nil, ErrInteractionAlreadyAcknowledged
	}
	i.inFlight = true
	i.mu.Unlock()

	var (
		msgData *types.MessageData
		err     error
	)
	if i.callbackHook != nil {
		msgData, err = i.callbackHook(ctx, cb, files, withResponse)
		if errors.Is(err, router.ErrHTTPWindowClosed) || errors.Is(err, router.ErrNeedsRESTCallback) {
			msgData, err = i.Client.REST.CreateInteractionResponse(ctx, i.Data.ID, i.Data.Token, cb, files, withResponse)
		}
	} else {
		msgData, err = i.Client.REST.CreateInteractionResponse(ctx, i.Data.ID, i.Data.Token, cb, files, withResponse)
	}

	i.mu.Lock()
	i.inFlight = false
	if err == nil {
		i.acked = true
		i.deferred = isDefer
	}
	i.mu.Unlock()

	if err != nil {
		return nil, err
	}
	if msgData == nil {
		return nil, nil
	}
	_ = i.Client.State.Messages.Set(ctx, cache.CompositeKey{ScopeID: msgData.ChannelID, EntityID: msgData.ID}, *msgData)
	return i.Client.wrapMessage(*msgData, false), nil
}

// Reply sends an initial ChannelMessageWithSource callback response.
func (i *Interaction) Reply(ctx context.Context, opts ReplyOptions) (*Message, error) {
	return i.sendCallback(ctx, types.InteractionCallbackResponse{
		Type: types.InteractionCallbackChannelMessageWithSource,
		Data: opts.toCallbackData(),
	}, opts.Files, opts.WithResponse, false)
}

// ReplyContent is a shorthand for sending a text reply (optionally ephemeral).
func (i *Interaction) ReplyContent(ctx context.Context, content string, ephemeral bool) (*Message, error) {
	return i.Reply(ctx, ReplyOptions{
		Content:   option.Some(content),
		Ephemeral: ephemeral,
	})
}

// ReplyBuilder validates b and sends it as an initial ChannelMessageWithSource reply.
func (i *Interaction) ReplyBuilder(ctx context.Context, b *builders.MessageBuilder, ephemeral, withResponse bool) (*Message, error) {
	cb, files, err := b.BuildInteractionReply(ephemeral)
	if err != nil {
		return nil, err
	}
	return i.sendCallback(ctx, cb, files, withResponse, false)
}

// DeferReply acknowledges the interaction immediately with a loading indicator.
func (i *Interaction) DeferReply(ctx context.Context, ephemeral bool) error {
	var data *types.InteractionCallbackData
	if ephemeral {
		data = &types.InteractionCallbackData{
			Flags: option.Some(bitfield.MessageFlagEphemeral),
		}
	}
	_, err := i.sendCallback(ctx, types.InteractionCallbackResponse{
		Type: types.InteractionCallbackDeferredChannelMessageWithSource,
		Data: data,
	}, nil, false, true)
	return err
}

// DeferUpdate acknowledges a component interaction without showing a loading state.
func (i *Interaction) DeferUpdate(ctx context.Context) error {
	_, err := i.sendCallback(ctx, types.InteractionCallbackResponse{
		Type: types.InteractionCallbackDeferredUpdateMessage,
	}, nil, false, true)
	return err
}

// Update edits the message attached to a component interaction via InteractionCallbackUpdateMessage.
func (i *Interaction) Update(ctx context.Context, opts ReplyOptions) (*Message, error) {
	return i.sendCallback(ctx, types.InteractionCallbackResponse{
		Type: types.InteractionCallbackUpdateMessage,
		Data: opts.toCallbackData(),
	}, opts.Files, opts.WithResponse, false)
}

// UpdateBuilder validates b and updates the component interaction's parent message.
func (i *Interaction) UpdateBuilder(ctx context.Context, b *builders.MessageBuilder, withResponse bool) (*Message, error) {
	cb, files, err := b.BuildInteractionReply(false)
	if err != nil {
		return nil, err
	}
	cb.Type = types.InteractionCallbackUpdateMessage
	return i.sendCallback(ctx, cb, files, withResponse, false)
}

// EditReply edits the original interaction response (@original) after Reply or DeferReply.
func (i *Interaction) EditReply(ctx context.Context, params rest.EditMessageParams) (*Message, error) {
	msgData, err := i.Client.REST.EditOriginalInteractionResponse(ctx, i.Data.ApplicationID, i.Data.Token, params)
	if err != nil {
		return nil, err
	}
	_ = i.Client.State.Messages.Set(ctx, cache.CompositeKey{ScopeID: msgData.ChannelID, EntityID: msgData.ID}, *msgData)
	return i.Client.wrapMessage(*msgData, false), nil
}

// EditReplyContent replaces the original interaction response text.
func (i *Interaction) EditReplyContent(ctx context.Context, content string) (*Message, error) {
	return i.EditReply(ctx, rest.EditMessageParams{
		Content: option.Value(content),
	})
}

// EditReplyBuilder validates b and edits the original interaction response.
func (i *Interaction) EditReplyBuilder(ctx context.Context, b *builders.MessageBuilder) (*Message, error) {
	params, err := b.BuildEdit()
	if err != nil {
		return nil, err
	}
	return i.EditReply(ctx, params)
}

// DeleteReply deletes the original interaction response (@original).
func (i *Interaction) DeleteReply(ctx context.Context) error {
	return i.Client.REST.DeleteOriginalInteractionResponse(ctx, i.Data.ApplicationID, i.Data.Token)
}

// FollowUp sends an additional followup message on the interaction webhook.
func (i *Interaction) FollowUp(ctx context.Context, params rest.CreateMessageParams, ephemeral bool) (*Message, error) {
	if ephemeral {
		f := params.Flags.ValueOr(0) | bitfield.MessageFlagEphemeral
		params.Flags = option.Some(f)
	}
	msgData, err := i.Client.REST.CreateFollowupMessage(ctx, i.Data.ApplicationID, i.Data.Token, params)
	if err != nil {
		return nil, err
	}
	_ = i.Client.State.Messages.Set(ctx, cache.CompositeKey{ScopeID: msgData.ChannelID, EntityID: msgData.ID}, *msgData)
	return i.Client.wrapMessage(*msgData, false), nil
}

// FollowUpBuilder validates b and sends it as an interaction followup message.
func (i *Interaction) FollowUpBuilder(ctx context.Context, b *builders.MessageBuilder, ephemeral bool) (*Message, error) {
	if ephemeral {
		b.SetEphemeral(true)
	}
	params, err := b.Build()
	if err != nil {
		return nil, err
	}
	return i.FollowUp(ctx, params, false)
}

// ShowModal responds to the interaction by opening a popup Modal.
func (i *Interaction) ShowModal(ctx context.Context, modal *builders.ModalBuilder) error {
	cb, err := modal.BuildCallback()
	if err != nil {
		return err
	}
	_, err = i.sendCallback(ctx, cb, nil, false, false)
	return err
}

// Autocomplete responds to an application command autocomplete interaction with candidate choices.
func (i *Interaction) Autocomplete(ctx context.Context, choices ...types.ApplicationCommandOptionChoice) error {
	_, err := i.sendCallback(ctx, types.InteractionCallbackResponse{
		Type: types.InteractionCallbackApplicationCommandAutocompleteResult,
		Data: &types.InteractionCallbackData{
			Choices: choices,
		},
	}, nil, false, false)
	return err
}
