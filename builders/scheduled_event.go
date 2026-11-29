package builders

import (
	"slices"
	"time"

	"github.com/discordgox/discordgox/option"
	"github.com/discordgox/discordgox/rest"
	"github.com/discordgox/discordgox/snowflake"
	"github.com/discordgox/discordgox/types"
)

// ScheduledEventBuilder constructs and validates Discord Guild Scheduled Event payloads.
type ScheduledEventBuilder struct {
	name           option.Optional[string]
	description    option.Nullable[string]
	channelID      option.Nullable[snowflake.ID]
	entityMetadata *types.ScheduledEventEntityMetadata
	privacyLevel   option.Optional[types.ScheduledEventPrivacyLevel]
	entityType     option.Optional[types.ScheduledEventEntityType]
	status         option.Optional[types.ScheduledEventStatus]
	startTime      option.Optional[time.Time]
	endTime        option.Optional[time.Time]
	image          option.Nullable[string]
	recurrenceRule option.Nullable[types.ScheduledEventRecurrenceRule]
}

// NewScheduledEvent creates a ScheduledEventBuilder with required name, entity type, and start time.
// PrivacyLevel defaults to ScheduledEventPrivacyGuildOnly.
func NewScheduledEvent(name string, entityType types.ScheduledEventEntityType, startTime time.Time) *ScheduledEventBuilder {
	return &ScheduledEventBuilder{
		name:         option.Some(name),
		entityType:   option.Some(entityType),
		privacyLevel: option.Some(types.ScheduledEventPrivacyGuildOnly),
		startTime:    option.Some(startTime),
	}
}

// SetName sets the event name (1-100 runes).
func (b *ScheduledEventBuilder) SetName(name string) *ScheduledEventBuilder {
	b.name = option.Some(name)
	return b
}

// SetDescription sets the event description (up to 1000 runes).
func (b *ScheduledEventBuilder) SetDescription(desc string) *ScheduledEventBuilder {
	b.description = option.Value(desc)
	return b
}

// ClearDescription explicitly sets description to JSON null on PATCH.
func (b *ScheduledEventBuilder) ClearDescription() *ScheduledEventBuilder {
	b.description = option.Null[string]()
	return b
}

// SetChannel sets the voice or stage channel ID (required for Voice / StageInstance events).
func (b *ScheduledEventBuilder) SetChannel(channelID snowflake.ID) *ScheduledEventBuilder {
	b.channelID = option.Value(channelID)
	return b
}

// ClearChannel clears the channel ID to null (e.g. when switching to External).
func (b *ScheduledEventBuilder) ClearChannel() *ScheduledEventBuilder {
	b.channelID = option.Null[snowflake.ID]()
	return b
}

// SetLocation sets external event entity metadata location (1-100 runes).
func (b *ScheduledEventBuilder) SetLocation(location string) *ScheduledEventBuilder {
	b.entityMetadata = &types.ScheduledEventEntityMetadata{
		Location: option.Some(location),
	}
	return b
}

// SetPrivacyLevel sets the scheduled event privacy level.
func (b *ScheduledEventBuilder) SetPrivacyLevel(level types.ScheduledEventPrivacyLevel) *ScheduledEventBuilder {
	b.privacyLevel = option.Some(level)
	return b
}

// SetEntityType sets the scheduled event entity type.
func (b *ScheduledEventBuilder) SetEntityType(typ types.ScheduledEventEntityType) *ScheduledEventBuilder {
	b.entityType = option.Some(typ)
	return b
}

// SetStartTime sets the scheduled start time.
func (b *ScheduledEventBuilder) SetStartTime(t time.Time) *ScheduledEventBuilder {
	b.startTime = option.Some(t)
	return b
}

// SetEndTime sets the scheduled end time (required for External events).
func (b *ScheduledEventBuilder) SetEndTime(t time.Time) *ScheduledEventBuilder {
	b.endTime = option.Some(t)
	return b
}

// SetStatus sets the event lifecycle status (used on PATCH, e.g. ACTIVE, COMPLETED, CANCELED).
func (b *ScheduledEventBuilder) SetStatus(status types.ScheduledEventStatus) *ScheduledEventBuilder {
	b.status = option.Some(status)
	return b
}

// SetImage sets the cover image data URI.
func (b *ScheduledEventBuilder) SetImage(dataURI string) *ScheduledEventBuilder {
	b.image = option.Value(dataURI)
	return b
}

// ClearImage explicitly removes the cover image (JSON null on PATCH).
func (b *ScheduledEventBuilder) ClearImage() *ScheduledEventBuilder {
	b.image = option.Null[string]()
	return b
}

// SetRecurrenceRule sets the event recurrence rule.
func (b *ScheduledEventBuilder) SetRecurrenceRule(rule types.ScheduledEventRecurrenceRule) *ScheduledEventBuilder {
	b.recurrenceRule = option.Value(rule)
	return b
}

// ClearRecurrenceRule explicitly removes the recurrence rule (JSON null on PATCH).
func (b *ScheduledEventBuilder) ClearRecurrenceRule() *ScheduledEventBuilder {
	b.recurrenceRule = option.Null[types.ScheduledEventRecurrenceRule]()
	return b
}

// Validate checks configured Scheduled Event fields against Discord API v10 constraints.
func (b *ScheduledEventBuilder) Validate() error {
	return b.validate(true)
}

func (b *ScheduledEventBuilder) validate(forCreate bool) error {
	var errs ValidationErrors
	if name, ok := b.name.Unwrap(); ok {
		if n := runeLen(name); n < 1 || n > 100 {
			errs = append(errs, ValidationError{Builder: "ScheduledEventBuilder", Field: "name", Message: "must be 1..100 characters"})
		}
	} else if forCreate {
		errs = append(errs, ValidationError{Builder: "ScheduledEventBuilder", Field: "name", Message: "is required"})
	}

	if desc, ok := b.description.Get(); ok && runeLen(desc) > 1000 {
		errs = append(errs, ValidationError{Builder: "ScheduledEventBuilder", Field: "description", Message: "cannot exceed 1000 characters"})
	}

	if start, hasStart := b.startTime.Unwrap(); hasStart {
		if start.IsZero() {
			errs = append(errs, ValidationError{Builder: "ScheduledEventBuilder", Field: "scheduled_start_time", Message: "cannot be zero"})
		}
		if end, hasEnd := b.endTime.Unwrap(); hasEnd && !end.After(start) {
			errs = append(errs, ValidationError{Builder: "ScheduledEventBuilder", Field: "scheduled_end_time", Message: "must be after scheduled_start_time"})
		}
	} else if forCreate {
		errs = append(errs, ValidationError{Builder: "ScheduledEventBuilder", Field: "scheduled_start_time", Message: "is required"})
	}

	if b.entityMetadata != nil {
		if loc, ok := b.entityMetadata.Location.Unwrap(); ok {
			if n := runeLen(loc); n < 1 || n > 100 {
				errs = append(errs, ValidationError{Builder: "ScheduledEventBuilder", Field: "entity_metadata.location", Message: "must be 1..100 characters"})
			}
		}
	}

	if typ, hasTyp := b.entityType.Unwrap(); hasTyp {
		switch typ {
		case types.ScheduledEventEntityStageInstance, types.ScheduledEventEntityVoice:
			if cid, ok := b.channelID.Get(); (!ok || cid == 0) && forCreate {
				errs = append(errs, ValidationError{Builder: "ScheduledEventBuilder", Field: "channel_id", Message: "is required for Voice and StageInstance events"})
			}
		case types.ScheduledEventEntityExternal:
			if forCreate {
				if cid, ok := b.channelID.Get(); ok && cid != 0 {
					errs = append(errs, ValidationError{Builder: "ScheduledEventBuilder", Field: "channel_id", Message: "must not be set for External events"})
				}
				if b.entityMetadata == nil {
					errs = append(errs, ValidationError{Builder: "ScheduledEventBuilder", Field: "entity_metadata.location", Message: "is required for External events"})
				} else if loc, ok := b.entityMetadata.Location.Unwrap(); !ok || loc == "" {
					errs = append(errs, ValidationError{Builder: "ScheduledEventBuilder", Field: "entity_metadata.location", Message: "is required for External events"})
				}
				if _, hasEnd := b.endTime.Unwrap(); !hasEnd {
					errs = append(errs, ValidationError{Builder: "ScheduledEventBuilder", Field: "scheduled_end_time", Message: "is required for External events"})
				}
			}
		}
	} else if forCreate {
		errs = append(errs, ValidationError{Builder: "ScheduledEventBuilder", Field: "entity_type", Message: "is required"})
	}

	return errs.asErr()
}

func (b *ScheduledEventBuilder) cloneMeta() *types.ScheduledEventEntityMetadata {
	if b.entityMetadata == nil {
		return nil
	}
	cp := *b.entityMetadata
	return &cp
}

func cloneRecurrenceRuleVal(r types.ScheduledEventRecurrenceRule) types.ScheduledEventRecurrenceRule {
	r.ByWeekday = slices.Clone(r.ByWeekday)
	r.ByNWeekday = slices.Clone(r.ByNWeekday)
	r.ByMonth = slices.Clone(r.ByMonth)
	r.ByMonthDay = slices.Clone(r.ByMonthDay)
	r.ByYearDay = slices.Clone(r.ByYearDay)
	return r
}

// BuildCreate validates and returns a CreateScheduledEventParams payload.
func (b *ScheduledEventBuilder) BuildCreate() (rest.CreateScheduledEventParams, error) {
	if err := b.validate(true); err != nil {
		return rest.CreateScheduledEventParams{}, err
	}
	name, _ := b.name.Unwrap()
	priv, ok := b.privacyLevel.Unwrap()
	if !ok {
		priv = types.ScheduledEventPrivacyGuildOnly
	}
	typ, _ := b.entityType.Unwrap()
	start, _ := b.startTime.Unwrap()

	var chanOpt option.Optional[snowflake.ID]
	if cid, ok := b.channelID.Get(); ok {
		chanOpt = option.Some(cid)
	}
	var descOpt option.Optional[string]
	if d, ok := b.description.Get(); ok {
		descOpt = option.Some(d)
	}
	var imgOpt option.Optional[string]
	if img, ok := b.image.Get(); ok {
		imgOpt = option.Some(img)
	}
	var rrPtr *types.ScheduledEventRecurrenceRule
	if rr, ok := b.recurrenceRule.Get(); ok {
		cp := cloneRecurrenceRuleVal(rr)
		rrPtr = &cp
	}

	return rest.CreateScheduledEventParams{
		ChannelID:          chanOpt,
		EntityMetadata:     b.cloneMeta(),
		Name:               name,
		PrivacyLevel:       priv,
		ScheduledStartTime: start,
		ScheduledEndTime:   b.endTime,
		Description:        descOpt,
		EntityType:         typ,
		Image:              imgOpt,
		RecurrenceRule:     rrPtr,
	}, nil
}

// BuildModify validates and returns a ModifyScheduledEventParams PATCH payload.
func (b *ScheduledEventBuilder) BuildModify() (rest.ModifyScheduledEventParams, error) {
	if err := b.validate(false); err != nil {
		return rest.ModifyScheduledEventParams{}, err
	}
	var rr option.Nullable[types.ScheduledEventRecurrenceRule]
	if b.recurrenceRule.IsNull() {
		rr = option.Null[types.ScheduledEventRecurrenceRule]()
	} else if val, ok := b.recurrenceRule.Get(); ok {
		rr = option.Value(cloneRecurrenceRuleVal(val))
	}

	return rest.ModifyScheduledEventParams{
		ChannelID:          b.channelID,
		EntityMetadata:     b.cloneMeta(),
		Name:               b.name,
		PrivacyLevel:       b.privacyLevel,
		ScheduledStartTime: b.startTime,
		ScheduledEndTime:   b.endTime,
		Description:        b.description,
		EntityType:         b.entityType,
		Status:             b.status,
		Image:              b.image,
		RecurrenceRule:     rr,
	}, nil
}
