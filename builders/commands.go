package builders

import (
	"fmt"
	"maps"
	"slices"

	"github.com/discordgox/discordgox/bitfield"
	"github.com/discordgox/discordgox/option"
	"github.com/discordgox/discordgox/types"
)

// OptionBuilder builds a typed Discord Slash Command option.
type OptionBuilder struct {
	data types.ApplicationCommandOptionData
}

func newOption(typ types.ApplicationCommandOptionType, name, description string) *OptionBuilder {
	return &OptionBuilder{
		data: types.ApplicationCommandOptionData{
			Type:        typ,
			Name:        name,
			Description: description,
		},
	}
}

// StringOption creates a string slash command option.
func StringOption(name, description string) *OptionBuilder {
	return newOption(types.OptionTypeString, name, description)
}

// IntegerOption creates an integer slash command option.
func IntegerOption(name, description string) *OptionBuilder {
	return newOption(types.OptionTypeInteger, name, description)
}

// NumberOption creates a floating-point number slash command option.
func NumberOption(name, description string) *OptionBuilder {
	return newOption(types.OptionTypeNumber, name, description)
}

// BooleanOption creates a boolean slash command option.
func BooleanOption(name, description string) *OptionBuilder {
	return newOption(types.OptionTypeBoolean, name, description)
}

// UserOption creates a user slash command option.
func UserOption(name, description string) *OptionBuilder {
	return newOption(types.OptionTypeUser, name, description)
}

// ChannelOption creates a channel slash command option.
func ChannelOption(name, description string) *OptionBuilder {
	return newOption(types.OptionTypeChannel, name, description)
}

// RoleOption creates a role slash command option.
func RoleOption(name, description string) *OptionBuilder {
	return newOption(types.OptionTypeRole, name, description)
}

// MentionableOption creates a mentionable (user or role) slash command option.
func MentionableOption(name, description string) *OptionBuilder {
	return newOption(types.OptionTypeMentionable, name, description)
}

// AttachmentOption creates a file attachment slash command option.
func AttachmentOption(name, description string) *OptionBuilder {
	return newOption(types.OptionTypeAttachment, name, description)
}

// SetRequired marks whether the option is required.
func (o *OptionBuilder) SetRequired(required bool) *OptionBuilder {
	o.data.Required = option.Some(required)
	return o
}

// SetAutocomplete enables or disables dynamic autocomplete for the option.
func (o *OptionBuilder) SetAutocomplete(autocomplete bool) *OptionBuilder {
	o.data.Autocomplete = option.Some(autocomplete)
	return o
}

// AddChoice appends a static choice to the option.
func (o *OptionBuilder) AddChoice(name string, value any) *OptionBuilder {
	o.data.Choices = append(o.data.Choices, types.ApplicationCommandOptionChoice{
		Name:  name,
		Value: value,
	})
	return o
}

// AddChoices appends multiple static choices to the option.
func (o *OptionBuilder) AddChoices(choices ...types.ApplicationCommandOptionChoice) *OptionBuilder {
	o.data.Choices = append(o.data.Choices, choices...)
	return o
}

// SetMinValue sets the minimum permitted numeric value.
func (o *OptionBuilder) SetMinValue(v float64) *OptionBuilder {
	o.data.MinValue = option.Some(v)
	return o
}

// SetMaxValue sets the maximum permitted numeric value.
func (o *OptionBuilder) SetMaxValue(v float64) *OptionBuilder {
	o.data.MaxValue = option.Some(v)
	return o
}

// SetMinLength sets the minimum permitted string length (0-6000).
func (o *OptionBuilder) SetMinLength(n int) *OptionBuilder {
	o.data.MinLength = option.Some(n)
	return o
}

// SetMaxLength sets the maximum permitted string length (1-6000).
func (o *OptionBuilder) SetMaxLength(n int) *OptionBuilder {
	o.data.MaxLength = option.Some(n)
	return o
}

// AddChannelTypes restricts a channel option to the specified channel types.
func (o *OptionBuilder) AddChannelTypes(ct ...types.ChannelType) *OptionBuilder {
	o.data.ChannelTypes = append(o.data.ChannelTypes, ct...)
	return o
}

// SetNameLocalization sets the localized option name for locale.
func (o *OptionBuilder) SetNameLocalization(locale types.Locale, name string) *OptionBuilder {
	if o.data.NameLocalizations == nil {
		o.data.NameLocalizations = make(map[types.Locale]string)
	}
	o.data.NameLocalizations[locale] = name
	return o
}

// SetDescriptionLocalization sets the localized option description for locale.
func (o *OptionBuilder) SetDescriptionLocalization(locale types.Locale, desc string) *OptionBuilder {
	if o.data.DescriptionLocalizations == nil {
		o.data.DescriptionLocalizations = make(map[types.Locale]string)
	}
	o.data.DescriptionLocalizations[locale] = desc
	return o
}

func (o *OptionBuilder) cloneData() types.ApplicationCommandOptionData {
	cp := o.data
	cp.NameLocalizations = maps.Clone(o.data.NameLocalizations)
	cp.DescriptionLocalizations = maps.Clone(o.data.DescriptionLocalizations)
	cp.Choices = slices.Clone(o.data.Choices)
	cp.ChannelTypes = slices.Clone(o.data.ChannelTypes)
	return cp
}

func validateOptionData(opt types.ApplicationCommandOptionData, prefix string, errs *ValidationErrors) {
	if n := runeLen(opt.Name); n < 1 || n > 32 || !slashCommandNameRe.MatchString(opt.Name) {
		*errs = append(*errs, ValidationError{Builder: "SlashCommand", Field: prefix + ".name", Message: "must be 1..32 lowercase characters matching Discord command name rules"})
	}
	if n := runeLen(opt.Description); n < 1 || n > 100 {
		*errs = append(*errs, ValidationError{Builder: "SlashCommand", Field: prefix + ".description", Message: "must be between 1 and 100 characters"})
	}
	if len(opt.Choices) > 25 {
		*errs = append(*errs, ValidationError{Builder: "SlashCommand", Field: prefix + ".choices", Message: "must have 25 or fewer choices"})
	}
	if opt.Autocomplete.ValueOr(false) && len(opt.Choices) > 0 {
		*errs = append(*errs, ValidationError{Builder: "SlashCommand", Field: prefix, Message: "autocomplete and static choices cannot both be set"})
	}
	if minV, okMin := opt.MinValue.Unwrap(); okMin {
		if maxV, okMax := opt.MaxValue.Unwrap(); okMax && minV > maxV {
			*errs = append(*errs, ValidationError{Builder: "SlashCommand", Field: prefix, Message: "min_value cannot exceed max_value"})
		}
	}
	if minL, okMin := opt.MinLength.Unwrap(); okMin {
		if minL < 0 || minL > 6000 {
			*errs = append(*errs, ValidationError{Builder: "SlashCommand", Field: prefix + ".min_length", Message: "must be between 0 and 6000"})
		}
		if maxL, okMax := opt.MaxLength.Unwrap(); okMax && minL > maxL {
			*errs = append(*errs, ValidationError{Builder: "SlashCommand", Field: prefix, Message: "min_length cannot exceed max_length"})
		}
	}
	if maxL, okMax := opt.MaxLength.Unwrap(); okMax && (maxL < 1 || maxL > 6000) {
		*errs = append(*errs, ValidationError{Builder: "SlashCommand", Field: prefix + ".max_length", Message: "must be between 1 and 6000"})
	}
}

func validateOptionSlice(opts []types.ApplicationCommandOptionData, prefix string, errs *ValidationErrors) {
	if len(opts) > 25 {
		*errs = append(*errs, ValidationError{Builder: "SlashCommand", Field: prefix, Message: "must have 25 or fewer options"})
	}

	seenSub := false
	seenVal := false
	seenOptional := false

	for i, opt := range opts {
		p := fmt.Sprintf("%s[%d]", prefix, i)
		isSub := opt.Type == types.OptionTypeSubcommand || opt.Type == types.OptionTypeSubcommandGroup
		if isSub {
			seenSub = true
		} else {
			seenVal = true
			if opt.Required.ValueOr(false) {
				if seenOptional {
					*errs = append(*errs, ValidationError{Builder: "SlashCommand", Field: p + ".required", Message: "required options must appear before optional options"})
				}
			} else {
				seenOptional = true
			}
		}

		validateOptionData(opt, p, errs)

		if opt.Type == types.OptionTypeSubcommandGroup {
			if len(opt.Options) == 0 {
				*errs = append(*errs, ValidationError{Builder: "SlashCommand", Field: p + ".options", Message: "subcommand group must contain at least one subcommand"})
			}
			for j, sub := range opt.Options {
				if sub.Type != types.OptionTypeSubcommand {
					*errs = append(*errs, ValidationError{Builder: "SlashCommand", Field: fmt.Sprintf("%s.options[%d]", p, j), Message: "subcommand group may only contain subcommands"})
				}
			}
			validateOptionSlice(opt.Options, p+".options", errs)
		} else if opt.Type == types.OptionTypeSubcommand && len(opt.Options) > 0 {
			for j, subOpt := range opt.Options {
				if subOpt.Type == types.OptionTypeSubcommand || subOpt.Type == types.OptionTypeSubcommandGroup {
					*errs = append(*errs, ValidationError{Builder: "SlashCommand", Field: fmt.Sprintf("%s.options[%d]", p, j), Message: "subcommand cannot contain nested subcommands"})
				}
			}
			validateOptionSlice(opt.Options, p+".options", errs)
		}
	}

	if seenSub && seenVal {
		*errs = append(*errs, ValidationError{Builder: "SlashCommand", Field: prefix, Message: "cannot mix subcommands and value options at the same level"})
	}
}

// SubcommandBuilder constructs a Slash Command subcommand.
type SubcommandBuilder struct {
	data    types.ApplicationCommandOptionData
	options []*OptionBuilder
}

// NewSubcommand creates a SubcommandBuilder with the given name and description.
func NewSubcommand(name, description string) *SubcommandBuilder {
	return &SubcommandBuilder{
		data: types.ApplicationCommandOptionData{
			Type:        types.OptionTypeSubcommand,
			Name:        name,
			Description: description,
		},
	}
}

// AddOptions appends non-nil OptionBuilder entries to the subcommand.
func (s *SubcommandBuilder) AddOptions(opts ...*OptionBuilder) *SubcommandBuilder {
	for _, o := range opts {
		if o != nil {
			s.options = append(s.options, o)
		}
	}
	return s
}

// SetNameLocalization sets the localized subcommand name for locale.
func (s *SubcommandBuilder) SetNameLocalization(locale types.Locale, name string) *SubcommandBuilder {
	if s.data.NameLocalizations == nil {
		s.data.NameLocalizations = make(map[types.Locale]string)
	}
	s.data.NameLocalizations[locale] = name
	return s
}

// SetDescriptionLocalization sets the localized subcommand description for locale.
func (s *SubcommandBuilder) SetDescriptionLocalization(locale types.Locale, desc string) *SubcommandBuilder {
	if s.data.DescriptionLocalizations == nil {
		s.data.DescriptionLocalizations = make(map[types.Locale]string)
	}
	s.data.DescriptionLocalizations[locale] = desc
	return s
}

func (s *SubcommandBuilder) toData() types.ApplicationCommandOptionData {
	cp := s.data
	cp.NameLocalizations = maps.Clone(s.data.NameLocalizations)
	cp.DescriptionLocalizations = maps.Clone(s.data.DescriptionLocalizations)
	cp.Options = make([]types.ApplicationCommandOptionData, 0, len(s.options))
	for _, o := range s.options {
		cp.Options = append(cp.Options, o.cloneData())
	}
	return cp
}

// SubcommandGroupBuilder constructs a Slash Command subcommand group.
type SubcommandGroupBuilder struct {
	data        types.ApplicationCommandOptionData
	subcommands []*SubcommandBuilder
}

// NewSubcommandGroup creates a SubcommandGroupBuilder with the given name and description.
func NewSubcommandGroup(name, description string) *SubcommandGroupBuilder {
	return &SubcommandGroupBuilder{
		data: types.ApplicationCommandOptionData{
			Type:        types.OptionTypeSubcommandGroup,
			Name:        name,
			Description: description,
		},
	}
}

// AddSubcommand appends non-nil SubcommandBuilder entries to the group.
func (g *SubcommandGroupBuilder) AddSubcommand(subs ...*SubcommandBuilder) *SubcommandGroupBuilder {
	for _, s := range subs {
		if s != nil {
			g.subcommands = append(g.subcommands, s)
		}
	}
	return g
}

// SetNameLocalization sets the localized subcommand group name for locale.
func (g *SubcommandGroupBuilder) SetNameLocalization(locale types.Locale, name string) *SubcommandGroupBuilder {
	if g.data.NameLocalizations == nil {
		g.data.NameLocalizations = make(map[types.Locale]string)
	}
	g.data.NameLocalizations[locale] = name
	return g
}

// SetDescriptionLocalization sets the localized subcommand group description for locale.
func (g *SubcommandGroupBuilder) SetDescriptionLocalization(locale types.Locale, desc string) *SubcommandGroupBuilder {
	if g.data.DescriptionLocalizations == nil {
		g.data.DescriptionLocalizations = make(map[types.Locale]string)
	}
	g.data.DescriptionLocalizations[locale] = desc
	return g
}

func (g *SubcommandGroupBuilder) toData() types.ApplicationCommandOptionData {
	cp := g.data
	cp.NameLocalizations = maps.Clone(g.data.NameLocalizations)
	cp.DescriptionLocalizations = maps.Clone(g.data.DescriptionLocalizations)
	cp.Options = make([]types.ApplicationCommandOptionData, 0, len(g.subcommands))
	for _, s := range g.subcommands {
		cp.Options = append(cp.Options, s.toData())
	}
	return cp
}

// SlashCommandBuilder constructs a Discord ChatInput (Slash) Application Command.
type SlashCommandBuilder struct {
	data    types.ApplicationCommandData
	options []*OptionBuilder
	subs    []*SubcommandBuilder
	groups  []*SubcommandGroupBuilder
}

// NewSlashCommand creates a SlashCommandBuilder with the given name and description.
func NewSlashCommand(name, description string) *SlashCommandBuilder {
	return &SlashCommandBuilder{
		data: types.ApplicationCommandData{
			Type:        option.Some(types.ApplicationCommandTypeChatInput),
			Name:        name,
			Description: description,
		},
	}
}

// AddOptions appends non-nil OptionBuilder entries to the command.
func (b *SlashCommandBuilder) AddOptions(opts ...*OptionBuilder) *SlashCommandBuilder {
	for _, o := range opts {
		if o != nil {
			b.options = append(b.options, o)
		}
	}
	return b
}

// AddSubcommand appends non-nil SubcommandBuilder entries to the command.
func (b *SlashCommandBuilder) AddSubcommand(subs ...*SubcommandBuilder) *SlashCommandBuilder {
	for _, s := range subs {
		if s != nil {
			b.subs = append(b.subs, s)
		}
	}
	return b
}

// AddSubcommandGroup appends non-nil SubcommandGroupBuilder entries to the command.
func (b *SlashCommandBuilder) AddSubcommandGroup(groups ...*SubcommandGroupBuilder) *SlashCommandBuilder {
	for _, g := range groups {
		if g != nil {
			b.groups = append(b.groups, g)
		}
	}
	return b
}

// SetDefaultMemberPermissions sets the default member permissions required to invoke the command.
func (b *SlashCommandBuilder) SetDefaultMemberPermissions(perms bitfield.Permissions) *SlashCommandBuilder {
	b.data.DefaultMemberPermissions = option.Value(perms)
	return b
}

// ClearDefaultMemberPermissions explicitly clears default member permissions (JSON null).
func (b *SlashCommandBuilder) ClearDefaultMemberPermissions() *SlashCommandBuilder {
	b.data.DefaultMemberPermissions = option.Null[bitfield.Permissions]()
	return b
}

// SetNSFW marks whether the command is age-restricted.
func (b *SlashCommandBuilder) SetNSFW(nsfw bool) *SlashCommandBuilder {
	b.data.NSFW = option.Some(nsfw)
	return b
}

// SetContexts sets the interaction contexts where the command can be invoked.
func (b *SlashCommandBuilder) SetContexts(contexts ...types.InteractionContextType) *SlashCommandBuilder {
	b.data.Contexts = slices.Clone(contexts)
	return b
}

// SetIntegrationTypes sets the installation contexts supported by the command.
func (b *SlashCommandBuilder) SetIntegrationTypes(intTypes ...types.ApplicationIntegrationType) *SlashCommandBuilder {
	b.data.IntegrationTypes = slices.Clone(intTypes)
	return b
}

// SetNameLocalization sets the localized command name for locale.
func (b *SlashCommandBuilder) SetNameLocalization(locale types.Locale, name string) *SlashCommandBuilder {
	if b.data.NameLocalizations == nil {
		b.data.NameLocalizations = make(map[types.Locale]string)
	}
	b.data.NameLocalizations[locale] = name
	return b
}

// SetDescriptionLocalization sets the localized command description for locale.
func (b *SlashCommandBuilder) SetDescriptionLocalization(locale types.Locale, desc string) *SlashCommandBuilder {
	if b.data.DescriptionLocalizations == nil {
		b.data.DescriptionLocalizations = make(map[types.Locale]string)
	}
	b.data.DescriptionLocalizations[locale] = desc
	return b
}

func (b *SlashCommandBuilder) assembleData() types.ApplicationCommandData {
	cp := b.data
	cp.NameLocalizations = maps.Clone(b.data.NameLocalizations)
	cp.DescriptionLocalizations = maps.Clone(b.data.DescriptionLocalizations)
	cp.Contexts = slices.Clone(b.data.Contexts)
	cp.IntegrationTypes = slices.Clone(b.data.IntegrationTypes)

	opts := make([]types.ApplicationCommandOptionData, 0, len(b.options)+len(b.subs)+len(b.groups))
	for _, o := range b.options {
		opts = append(opts, o.cloneData())
	}
	for _, s := range b.subs {
		opts = append(opts, s.toData())
	}
	for _, g := range b.groups {
		opts = append(opts, g.toData())
	}
	if len(opts) > 0 {
		cp.Options = opts
	}
	return cp
}

// Validate checks SlashCommandBuilder against Discord API v10 command schema constraints.
func (b *SlashCommandBuilder) Validate() error {
	var errs ValidationErrors
	d := b.assembleData()

	if n := runeLen(d.Name); n < 1 || n > 32 || !slashCommandNameRe.MatchString(d.Name) {
		errs = append(errs, ValidationError{Builder: "SlashCommand", Field: "name", Message: "must be 1..32 lowercase characters matching Discord command name rules"})
	}
	if n := runeLen(d.Description); n < 1 || n > 100 {
		errs = append(errs, ValidationError{Builder: "SlashCommand", Field: "description", Message: "must be between 1 and 100 characters"})
	}
	if len(d.Options) > 0 {
		validateOptionSlice(d.Options, "options", &errs)
	}

	return errs.asErr()
}

// Build validates and returns the finalized types.ApplicationCommandData.
func (b *SlashCommandBuilder) Build() (types.ApplicationCommandData, error) {
	if err := b.Validate(); err != nil {
		return types.ApplicationCommandData{}, err
	}
	return b.assembleData(), nil
}

// ContextMenuCommandBuilder builds User or Message Context Menu Application Commands.
type ContextMenuCommandBuilder struct {
	data types.ApplicationCommandData
}

// NewUserContextCommand creates a ContextMenuCommandBuilder for a User context menu command.
func NewUserContextCommand(name string) *ContextMenuCommandBuilder {
	return &ContextMenuCommandBuilder{
		data: types.ApplicationCommandData{
			Type: option.Some(types.ApplicationCommandTypeUser),
			Name: name,
		},
	}
}

// NewMessageContextCommand creates a ContextMenuCommandBuilder for a Message context menu command.
func NewMessageContextCommand(name string) *ContextMenuCommandBuilder {
	return &ContextMenuCommandBuilder{
		data: types.ApplicationCommandData{
			Type: option.Some(types.ApplicationCommandTypeMessage),
			Name: name,
		},
	}
}

// SetDefaultMemberPermissions sets the default member permissions required to invoke the command.
func (b *ContextMenuCommandBuilder) SetDefaultMemberPermissions(perms bitfield.Permissions) *ContextMenuCommandBuilder {
	b.data.DefaultMemberPermissions = option.Value(perms)
	return b
}

// SetNSFW marks whether the command is age-restricted.
func (b *ContextMenuCommandBuilder) SetNSFW(nsfw bool) *ContextMenuCommandBuilder {
	b.data.NSFW = option.Some(nsfw)
	return b
}

// SetContexts sets the interaction contexts where the command can be invoked.
func (b *ContextMenuCommandBuilder) SetContexts(contexts ...types.InteractionContextType) *ContextMenuCommandBuilder {
	b.data.Contexts = slices.Clone(contexts)
	return b
}

// SetIntegrationTypes sets the installation contexts supported by the command.
func (b *ContextMenuCommandBuilder) SetIntegrationTypes(intTypes ...types.ApplicationIntegrationType) *ContextMenuCommandBuilder {
	b.data.IntegrationTypes = slices.Clone(intTypes)
	return b
}

// SetNameLocalization sets the localized command name for locale.
func (b *ContextMenuCommandBuilder) SetNameLocalization(locale types.Locale, name string) *ContextMenuCommandBuilder {
	if b.data.NameLocalizations == nil {
		b.data.NameLocalizations = make(map[types.Locale]string)
	}
	b.data.NameLocalizations[locale] = name
	return b
}

// Validate checks the context menu command name length (1-32 runes).
func (b *ContextMenuCommandBuilder) Validate() error {
	var errs ValidationErrors
	if n := runeLen(b.data.Name); n < 1 || n > 32 {
		errs = append(errs, ValidationError{Builder: "ContextMenuCommand", Field: "name", Message: "must be between 1 and 32 characters"})
	}
	return errs.asErr()
}

// Build validates and returns a cloned types.ApplicationCommandData payload.
func (b *ContextMenuCommandBuilder) Build() (types.ApplicationCommandData, error) {
	if err := b.Validate(); err != nil {
		return types.ApplicationCommandData{}, err
	}
	cp := b.data
	cp.NameLocalizations = maps.Clone(b.data.NameLocalizations)
	cp.Contexts = slices.Clone(b.data.Contexts)
	cp.IntegrationTypes = slices.Clone(b.data.IntegrationTypes)
	return cp, nil
}
