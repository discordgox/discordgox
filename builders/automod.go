package builders

import (
	"slices"

	"github.com/discordgox/discord.go/option"
	"github.com/discordgox/discord.go/rest"
	"github.com/discordgox/discord.go/snowflake"
	"github.com/discordgox/discord.go/types"
)

// AutoModRuleBuilder constructs and validates Discord Auto Moderation rule payloads.
type AutoModRuleBuilder struct {
	name            option.Optional[string]
	eventType       option.Optional[types.AutoModEventType]
	triggerType     option.Optional[types.AutoModTriggerType]
	triggerMetadata *types.AutoModTriggerMetadata
	actions         []types.AutoModActionData
	enabled         option.Optional[bool]
	exemptRoles     []snowflake.ID
	exemptChannels  []snowflake.ID
}

// NewAutoModRule creates an AutoModRuleBuilder configured with name, event type, and trigger type.
func NewAutoModRule(name string, eventType types.AutoModEventType, triggerType types.AutoModTriggerType) *AutoModRuleBuilder {
	return &AutoModRuleBuilder{
		name:        option.Some(name),
		eventType:   option.Some(eventType),
		triggerType: option.Some(triggerType),
	}
}

func (b *AutoModRuleBuilder) ensureMetadata() *types.AutoModTriggerMetadata {
	if b.triggerMetadata == nil {
		b.triggerMetadata = &types.AutoModTriggerMetadata{}
	}
	return b.triggerMetadata
}

// SetName sets the rule name (1-100 runes).
func (b *AutoModRuleBuilder) SetName(name string) *AutoModRuleBuilder {
	b.name = option.Some(name)
	return b
}

// SetEventType sets when the rule is evaluated.
func (b *AutoModRuleBuilder) SetEventType(eventType types.AutoModEventType) *AutoModRuleBuilder {
	b.eventType = option.Some(eventType)
	return b
}

// SetTriggerType sets what content matches the rule.
func (b *AutoModRuleBuilder) SetTriggerType(triggerType types.AutoModTriggerType) *AutoModRuleBuilder {
	b.triggerType = option.Some(triggerType)
	return b
}

// SetEnabled controls whether the rule is enabled (false is serialized explicitly).
func (b *AutoModRuleBuilder) SetEnabled(enabled bool) *AutoModRuleBuilder {
	b.enabled = option.Some(enabled)
	return b
}

// SetKeywordFilter replaces the trigger metadata keyword filter list.
func (b *AutoModRuleBuilder) SetKeywordFilter(keywords ...string) *AutoModRuleBuilder {
	b.ensureMetadata().KeywordFilter = slices.Clone(keywords)
	return b
}

// AddKeywords appends keywords to the trigger metadata keyword filter.
func (b *AutoModRuleBuilder) AddKeywords(keywords ...string) *AutoModRuleBuilder {
	meta := b.ensureMetadata()
	meta.KeywordFilter = append(meta.KeywordFilter, keywords...)
	return b
}

// SetRegexPatterns sets regex patterns matched by the rule (max 10 patterns).
func (b *AutoModRuleBuilder) SetRegexPatterns(patterns ...string) *AutoModRuleBuilder {
	b.ensureMetadata().RegexPatterns = slices.Clone(patterns)
	return b
}

// AddRegexPatterns appends regex patterns matched by the rule.
func (b *AutoModRuleBuilder) AddRegexPatterns(patterns ...string) *AutoModRuleBuilder {
	meta := b.ensureMetadata()
	meta.RegexPatterns = append(meta.RegexPatterns, patterns...)
	return b
}

// SetPresets configures Discord-managed keyword preset categories.
func (b *AutoModRuleBuilder) SetPresets(presets ...types.AutoModKeywordPresetType) *AutoModRuleBuilder {
	b.ensureMetadata().Presets = slices.Clone(presets)
	return b
}

// SetAllowList configures terms exempt from keyword matching.
func (b *AutoModRuleBuilder) SetAllowList(terms ...string) *AutoModRuleBuilder {
	b.ensureMetadata().AllowList = slices.Clone(terms)
	return b
}

// SetMentionTotalLimit sets the unique mention threshold for MentionSpam triggers (1-50).
func (b *AutoModRuleBuilder) SetMentionTotalLimit(limit int) *AutoModRuleBuilder {
	b.ensureMetadata().MentionTotalLimit = option.Some(limit)
	return b
}

// SetMentionRaidProtection enables or disables mention raid protection.
func (b *AutoModRuleBuilder) SetMentionRaidProtection(enabled bool) *AutoModRuleBuilder {
	b.ensureMetadata().MentionRaidProtectionEnabled = option.Some(enabled)
	return b
}

// AddAction appends a custom AutoModActionData entry.
func (b *AutoModRuleBuilder) AddAction(action types.AutoModActionData) *AutoModRuleBuilder {
	b.actions = append(b.actions, action)
	return b
}

// AddBlockMessageAction blocks the matching message with an optional custom explanation.
func (b *AutoModRuleBuilder) AddBlockMessageAction(customMessage string) *AutoModRuleBuilder {
	var meta *types.AutoModActionMetadata
	if customMessage != "" {
		meta = &types.AutoModActionMetadata{CustomMessage: option.Some(customMessage)}
	}
	return b.AddAction(types.AutoModActionData{
		Type:     types.AutoModActionBlockMessage,
		Metadata: meta,
	})
}

// AddSendAlertAction sends an alert log to channelID.
func (b *AutoModRuleBuilder) AddSendAlertAction(channelID snowflake.ID) *AutoModRuleBuilder {
	return b.AddAction(types.AutoModActionData{
		Type: types.AutoModActionSendAlertMessage,
		Metadata: &types.AutoModActionMetadata{
			ChannelID: option.Some(channelID),
		},
	})
}

// AddTimeoutAction times out the triggering member for durationSeconds (max 2419200 / 28 days).
func (b *AutoModRuleBuilder) AddTimeoutAction(durationSeconds int) *AutoModRuleBuilder {
	return b.AddAction(types.AutoModActionData{
		Type: types.AutoModActionTimeout,
		Metadata: &types.AutoModActionMetadata{
			DurationSeconds: option.Some(durationSeconds),
		},
	})
}

// AddBlockMemberInteractionAction blocks member profile updates matching a MemberProfile trigger.
func (b *AutoModRuleBuilder) AddBlockMemberInteractionAction() *AutoModRuleBuilder {
	return b.AddAction(types.AutoModActionData{
		Type: types.AutoModActionBlockMemberInteraction,
	})
}

// ExemptRoles configures role IDs exempt from the rule (max 20).
func (b *AutoModRuleBuilder) ExemptRoles(roleIDs ...snowflake.ID) *AutoModRuleBuilder {
	b.exemptRoles = slices.Clone(roleIDs)
	return b
}

// ExemptChannels configures channel IDs exempt from the rule (max 50).
func (b *AutoModRuleBuilder) ExemptChannels(channelIDs ...snowflake.ID) *AutoModRuleBuilder {
	b.exemptChannels = slices.Clone(channelIDs)
	return b
}

// Validate checks configured AutoMod fields against Discord API v10 limits.
func (b *AutoModRuleBuilder) Validate() error {
	return b.validate(true)
}

func (b *AutoModRuleBuilder) validate(forCreate bool) error {
	var errs ValidationErrors
	if name, ok := b.name.Unwrap(); ok {
		if n := runeLen(name); n < 1 || n > 100 {
			errs = append(errs, ValidationError{Builder: "AutoModRuleBuilder", Field: "name", Message: "must be 1..100 characters"})
		}
	} else if forCreate {
		errs = append(errs, ValidationError{Builder: "AutoModRuleBuilder", Field: "name", Message: "is required"})
	}

	if forCreate {
		if _, ok := b.eventType.Unwrap(); !ok {
			errs = append(errs, ValidationError{Builder: "AutoModRuleBuilder", Field: "event_type", Message: "is required"})
		}
		if _, ok := b.triggerType.Unwrap(); !ok {
			errs = append(errs, ValidationError{Builder: "AutoModRuleBuilder", Field: "trigger_type", Message: "is required"})
		}
		if len(b.actions) == 0 {
			errs = append(errs, ValidationError{Builder: "AutoModRuleBuilder", Field: "actions", Message: "at least one action is required"})
		}
	}

	if len(b.exemptRoles) > 20 {
		errs = append(errs, ValidationError{Builder: "AutoModRuleBuilder", Field: "exempt_roles", Message: "cannot exceed 20 roles"})
	}
	if len(b.exemptChannels) > 50 {
		errs = append(errs, ValidationError{Builder: "AutoModRuleBuilder", Field: "exempt_channels", Message: "cannot exceed 50 channels"})
	}

	if meta := b.triggerMetadata; meta != nil {
		if len(meta.KeywordFilter) > 1000 {
			errs = append(errs, ValidationError{Builder: "AutoModRuleBuilder", Field: "trigger_metadata.keyword_filter", Message: "cannot exceed 1000 keywords"})
		}
		for _, kw := range meta.KeywordFilter {
			if runeLen(kw) > 60 {
				errs = append(errs, ValidationError{Builder: "AutoModRuleBuilder", Field: "trigger_metadata.keyword_filter", Message: "keyword cannot exceed 60 characters"})
				break
			}
		}
		if len(meta.RegexPatterns) > 10 {
			errs = append(errs, ValidationError{Builder: "AutoModRuleBuilder", Field: "trigger_metadata.regex_patterns", Message: "cannot exceed 10 regex patterns"})
		}
		for _, pat := range meta.RegexPatterns {
			if runeLen(pat) > 260 {
				errs = append(errs, ValidationError{Builder: "AutoModRuleBuilder", Field: "trigger_metadata.regex_patterns", Message: "regex pattern cannot exceed 260 characters"})
				break
			}
		}
		if limit, ok := meta.MentionTotalLimit.Unwrap(); ok && (limit < 1 || limit > 50) {
			errs = append(errs, ValidationError{Builder: "AutoModRuleBuilder", Field: "trigger_metadata.mention_total_limit", Message: "must be between 1 and 50"})
		}
	}

	for _, act := range b.actions {
		switch act.Type {
		case types.AutoModActionSendAlertMessage:
			if act.Metadata == nil {
				errs = append(errs, ValidationError{Builder: "AutoModRuleBuilder", Field: "actions", Message: "SEND_ALERT_MESSAGE requires metadata.channel_id"})
			} else if cid, ok := act.Metadata.ChannelID.Unwrap(); !ok || cid == 0 {
				errs = append(errs, ValidationError{Builder: "AutoModRuleBuilder", Field: "actions", Message: "SEND_ALERT_MESSAGE requires non-zero channel_id"})
			}
		case types.AutoModActionTimeout:
			if act.Metadata == nil {
				errs = append(errs, ValidationError{Builder: "AutoModRuleBuilder", Field: "actions", Message: "TIMEOUT requires metadata.duration_seconds"})
			} else if d, ok := act.Metadata.DurationSeconds.Unwrap(); !ok || d < 1 || d > 2419200 {
				errs = append(errs, ValidationError{Builder: "AutoModRuleBuilder", Field: "actions", Message: "TIMEOUT duration_seconds must be between 1 and 2419200"})
			}
		case types.AutoModActionBlockMessage:
			if act.Metadata != nil {
				if msg, ok := act.Metadata.CustomMessage.Unwrap(); ok && runeLen(msg) > 150 {
					errs = append(errs, ValidationError{Builder: "AutoModRuleBuilder", Field: "actions", Message: "BLOCK_MESSAGE custom_message cannot exceed 150 characters"})
				}
			}
		}
	}

	return errs.asErr()
}

func (b *AutoModRuleBuilder) cloneMetadata() *types.AutoModTriggerMetadata {
	if b.triggerMetadata == nil {
		return nil
	}
	cp := *b.triggerMetadata
	cp.KeywordFilter = slices.Clone(cp.KeywordFilter)
	cp.RegexPatterns = slices.Clone(cp.RegexPatterns)
	cp.Presets = slices.Clone(cp.Presets)
	cp.AllowList = slices.Clone(cp.AllowList)
	return &cp
}

// BuildCreate validates and returns a CreateAutoModRuleParams payload.
func (b *AutoModRuleBuilder) BuildCreate() (rest.CreateAutoModRuleParams, error) {
	if err := b.validate(true); err != nil {
		return rest.CreateAutoModRuleParams{}, err
	}
	name, _ := b.name.Unwrap()
	ev, _ := b.eventType.Unwrap()
	tr, _ := b.triggerType.Unwrap()
	return rest.CreateAutoModRuleParams{
		Name:            name,
		EventType:       ev,
		TriggerType:     tr,
		TriggerMetadata: b.cloneMetadata(),
		Actions:         slices.Clone(b.actions),
		Enabled:         b.enabled,
		ExemptRoles:     slices.Clone(b.exemptRoles),
		ExemptChannels:  slices.Clone(b.exemptChannels),
	}, nil
}

// BuildModify validates and returns a ModifyAutoModRuleParams PATCH payload.
func (b *AutoModRuleBuilder) BuildModify() (rest.ModifyAutoModRuleParams, error) {
	if err := b.validate(false); err != nil {
		return rest.ModifyAutoModRuleParams{}, err
	}
	return rest.ModifyAutoModRuleParams{
		Name:            b.name,
		EventType:       b.eventType,
		TriggerMetadata: b.cloneMetadata(),
		Actions:         slices.Clone(b.actions),
		Enabled:         b.enabled,
		ExemptRoles:     slices.Clone(b.exemptRoles),
		ExemptChannels:  slices.Clone(b.exemptChannels),
	}, nil
}
