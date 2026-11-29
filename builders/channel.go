package builders

import (
	"slices"

	"github.com/discordgox/discord.go/bitfield"
	"github.com/discordgox/discord.go/option"
	"github.com/discordgox/discord.go/rest"
	"github.com/discordgox/discord.go/snowflake"
	"github.com/discordgox/discord.go/types"
)

// ChannelBuilder constructs and validates Guild channel creation and PATCH modification payloads.
type ChannelBuilder struct {
	name                          option.Optional[string]
	channelType                   option.Optional[types.ChannelType]
	topic                         option.Nullable[string]
	bitrate                       option.Nullable[int]
	userLimit                     option.Nullable[int]
	rateLimitPerUser              option.Nullable[int]
	position                      option.Nullable[int]
	overwrites                    option.Nullable[[]types.PermissionOverwriteData]
	parentID                      option.Nullable[snowflake.ID]
	nsfw                          option.Nullable[bool]
	rtcRegion                     option.Nullable[string]
	videoQualityMode              option.Nullable[int]
	defaultAutoArchiveDuration    option.Nullable[int]
	defaultReactionEmoji          *types.DefaultReactionData
	availableTags                 []types.ForumTagData
	defaultSortOrder              option.Nullable[int]
	defaultForumLayout            option.Nullable[int]
	defaultThreadRateLimitPerUser option.Nullable[int]
	archived                      option.Optional[bool]
	autoArchiveDuration           option.Optional[int]
	locked                        option.Optional[bool]
	flags                         option.Optional[bitfield.ChannelFlags]
}

// NewChannel creates a new ChannelBuilder with the given name and channel type.
func NewChannel(name string, typ types.ChannelType) *ChannelBuilder {
	return &ChannelBuilder{
		name:        option.Some(name),
		channelType: option.Some(typ),
	}
}

// ChannelFrom seeds a ChannelBuilder from an existing types.ChannelData snapshot.
func ChannelFrom(existing types.ChannelData) *ChannelBuilder {
	b := &ChannelBuilder{
		channelType: option.Some(existing.Type),
		topic:       existing.Topic,
		parentID:    existing.ParentID,
		rtcRegion:   existing.RTCRegion,
	}
	if n, ok := existing.Name.Get(); ok {
		b.name = option.Some(n)
	}
	if len(existing.PermissionOverwrites) > 0 {
		b.overwrites = option.Value(slices.Clone(existing.PermissionOverwrites))
	}
	if v, ok := existing.Bitrate.Unwrap(); ok {
		b.bitrate = option.Value(v)
	}
	if v, ok := existing.UserLimit.Unwrap(); ok {
		b.userLimit = option.Value(v)
	}
	if v, ok := existing.RateLimitPerUser.Unwrap(); ok {
		b.rateLimitPerUser = option.Value(v)
	}
	if v, ok := existing.Position.Unwrap(); ok {
		b.position = option.Value(v)
	}
	if v, ok := existing.NSFW.Unwrap(); ok {
		b.nsfw = option.Value(v)
	}
	if len(existing.AvailableTags) > 0 {
		b.availableTags = slices.Clone(existing.AvailableTags)
	}
	return b
}

// SetName sets the channel name (1-100 runes).
func (b *ChannelBuilder) SetName(name string) *ChannelBuilder {
	b.name = option.Some(name)
	return b
}

// SetType sets the channel type.
func (b *ChannelBuilder) SetType(typ types.ChannelType) *ChannelBuilder {
	b.channelType = option.Some(typ)
	return b
}

// SetTopic sets the channel topic.
func (b *ChannelBuilder) SetTopic(topic string) *ChannelBuilder {
	b.topic = option.Value(topic)
	return b
}

// ClearTopic explicitly sets the channel topic to JSON null.
func (b *ChannelBuilder) ClearTopic() *ChannelBuilder {
	b.topic = option.Null[string]()
	return b
}

// SetPosition sets the sorting position (0 is valid).
func (b *ChannelBuilder) SetPosition(pos int) *ChannelBuilder {
	b.position = option.Value(pos)
	return b
}

// SetParent sets the category parent channel ID.
func (b *ChannelBuilder) SetParent(parentID snowflake.ID) *ChannelBuilder {
	b.parentID = option.Value(parentID)
	return b
}

// ClearParent explicitly detaches the channel from its parent category (null).
func (b *ChannelBuilder) ClearParent() *ChannelBuilder {
	b.parentID = option.Null[snowflake.ID]()
	return b
}

// SetNSFW sets whether the channel is age-restricted (false is serialized explicitly).
func (b *ChannelBuilder) SetNSFW(nsfw bool) *ChannelBuilder {
	b.nsfw = option.Value(nsfw)
	return b
}

// SetBitrate sets the audio bitrate in bits/sec (8000-384000).
func (b *ChannelBuilder) SetBitrate(bitrate int) *ChannelBuilder {
	b.bitrate = option.Value(bitrate)
	return b
}

// SetUserLimit sets the voice channel user limit (0 for unlimited).
func (b *ChannelBuilder) SetUserLimit(limit int) *ChannelBuilder {
	b.userLimit = option.Value(limit)
	return b
}

// SetSlowmode sets rate_limit_per_user in seconds (0 to disable).
func (b *ChannelBuilder) SetSlowmode(seconds int) *ChannelBuilder {
	b.rateLimitPerUser = option.Value(seconds)
	return b
}

// SetRateLimitPerUser is an alias for SetSlowmode.
func (b *ChannelBuilder) SetRateLimitPerUser(seconds int) *ChannelBuilder {
	return b.SetSlowmode(seconds)
}

// AddOverwrite appends an explicit permission overwrite to the channel.
func (b *ChannelBuilder) AddOverwrite(ow types.PermissionOverwriteData) *ChannelBuilder {
	var cur []types.PermissionOverwriteData
	if existing, ok := b.overwrites.Get(); ok {
		cur = slices.Clone(existing)
	}
	cur = append(cur, ow)
	b.overwrites = option.Value(cur)
	return b
}

// AddRoleOverwrite appends a role permission overwrite.
func (b *ChannelBuilder) AddRoleOverwrite(roleID snowflake.ID, allow, deny bitfield.Permissions) *ChannelBuilder {
	return b.AddOverwrite(types.PermissionOverwriteData{
		ID:    roleID,
		Type:  types.OverwriteTypeRole,
		Allow: allow,
		Deny:  deny,
	})
}

// AddMemberOverwrite appends a member permission overwrite.
func (b *ChannelBuilder) AddMemberOverwrite(userID snowflake.ID, allow, deny bitfield.Permissions) *ChannelBuilder {
	return b.AddOverwrite(types.PermissionOverwriteData{
		ID:    userID,
		Type:  types.OverwriteTypeMember,
		Allow: allow,
		Deny:  deny,
	})
}

// ClearOverwrites sets permission_overwrites to an explicit empty slice.
func (b *ChannelBuilder) ClearOverwrites() *ChannelBuilder {
	b.overwrites = option.Value([]types.PermissionOverwriteData{})
	return b
}

// SetDefaultAutoArchiveDuration sets default thread auto-archive duration in minutes.
func (b *ChannelBuilder) SetDefaultAutoArchiveDuration(minutes int) *ChannelBuilder {
	b.defaultAutoArchiveDuration = option.Value(minutes)
	return b
}

// SetDefaultReactionEmoji sets the default forum reaction emoji.
func (b *ChannelBuilder) SetDefaultReactionEmoji(emoji *types.DefaultReactionData) *ChannelBuilder {
	if emoji == nil {
		b.defaultReactionEmoji = nil
		return b
	}
	cp := *emoji
	b.defaultReactionEmoji = &cp
	return b
}

// SetAvailableTags sets available tags for a forum or media channel.
func (b *ChannelBuilder) SetAvailableTags(tags ...types.ForumTagData) *ChannelBuilder {
	b.availableTags = slices.Clone(tags)
	return b
}

// SetDefaultSortOrder sets the default forum sort order.
func (b *ChannelBuilder) SetDefaultSortOrder(order int) *ChannelBuilder {
	b.defaultSortOrder = option.Value(order)
	return b
}

// SetDefaultForumLayout sets the default forum layout view.
func (b *ChannelBuilder) SetDefaultForumLayout(layout int) *ChannelBuilder {
	b.defaultForumLayout = option.Value(layout)
	return b
}

// SetDefaultThreadRateLimitPerUser sets default thread slowmode seconds.
func (b *ChannelBuilder) SetDefaultThreadRateLimitPerUser(seconds int) *ChannelBuilder {
	b.defaultThreadRateLimitPerUser = option.Value(seconds)
	return b
}

// SetArchived marks a thread as archived or unarchived (PATCH only).
func (b *ChannelBuilder) SetArchived(archived bool) *ChannelBuilder {
	b.archived = option.Some(archived)
	return b
}

// SetAutoArchiveDuration sets thread auto_archive_duration (PATCH only).
func (b *ChannelBuilder) SetAutoArchiveDuration(minutes int) *ChannelBuilder {
	b.autoArchiveDuration = option.Some(minutes)
	return b
}

// SetLocked marks a thread as locked or unlocked (PATCH only).
func (b *ChannelBuilder) SetLocked(locked bool) *ChannelBuilder {
	b.locked = option.Some(locked)
	return b
}

// SetFlags sets channel flags (PATCH only).
func (b *ChannelBuilder) SetFlags(flags bitfield.ChannelFlags) *ChannelBuilder {
	b.flags = option.Some(flags)
	return b
}

// Validate checks configured channel fields against Discord API v10 limits.
func (b *ChannelBuilder) Validate() error {
	return b.validate(false)
}

func (b *ChannelBuilder) validate(requireName bool) error {
	var errs ValidationErrors
	if name, ok := b.name.Unwrap(); ok {
		if n := runeLen(name); n < 1 || n > 100 {
			errs = append(errs, ValidationError{Builder: "ChannelBuilder", Field: "name", Message: "must be 1..100 characters"})
		}
	} else if requireName {
		errs = append(errs, ValidationError{Builder: "ChannelBuilder", Field: "name", Message: "is required"})
	}

	if topic, ok := b.topic.Get(); ok {
		maxTopic := 1024
		if typ, hasTyp := b.channelType.Unwrap(); hasTyp && (typ == types.ChannelTypeGuildForum || typ == types.ChannelTypeGuildMedia) {
			maxTopic = 4096
		}
		if runeLen(topic) > maxTopic {
			errs = append(errs, ValidationError{Builder: "ChannelBuilder", Field: "topic", Message: "exceeds maximum length"})
		}
	}

	if rate, ok := b.rateLimitPerUser.Get(); ok && (rate < 0 || rate > 21600) {
		errs = append(errs, ValidationError{Builder: "ChannelBuilder", Field: "rate_limit_per_user", Message: "must be between 0 and 21600 seconds"})
	}

	if bitrate, ok := b.bitrate.Get(); ok && (bitrate < 8000 || bitrate > 384000) {
		errs = append(errs, ValidationError{Builder: "ChannelBuilder", Field: "bitrate", Message: "must be between 8000 and 384000"})
	}

	if limit, ok := b.userLimit.Get(); ok {
		maxLimit := 99
		if typ, hasTyp := b.channelType.Unwrap(); hasTyp && typ == types.ChannelTypeGuildStageVoice {
			maxLimit = 10000
		}
		if limit < 0 || limit > maxLimit {
			errs = append(errs, ValidationError{Builder: "ChannelBuilder", Field: "user_limit", Message: "out of valid range"})
		}
	}

	if pos, ok := b.position.Get(); ok && pos < 0 {
		errs = append(errs, ValidationError{Builder: "ChannelBuilder", Field: "position", Message: "cannot be negative"})
	}

	if len(b.availableTags) > 20 {
		errs = append(errs, ValidationError{Builder: "ChannelBuilder", Field: "available_tags", Message: "cannot exceed 20 tags"})
	}

	return errs.asErr()
}

// BuildCreate validates and returns a CreateGuildChannelParams payload.
func (b *ChannelBuilder) BuildCreate() (rest.CreateGuildChannelParams, error) {
	if err := b.validate(true); err != nil {
		return rest.CreateGuildChannelParams{}, err
	}
	name, _ := b.name.Unwrap()
	var overwrites []types.PermissionOverwriteData
	if ow, ok := b.overwrites.Get(); ok {
		overwrites = slices.Clone(ow)
	}
	var reaction *types.DefaultReactionData
	if b.defaultReactionEmoji != nil {
		cp := *b.defaultReactionEmoji
		reaction = &cp
	}
	return rest.CreateGuildChannelParams{
		Name:                          name,
		Type:                          b.channelType,
		Topic:                         b.topic,
		Bitrate:                       b.bitrate,
		UserLimit:                     b.userLimit,
		RateLimitPerUser:              b.rateLimitPerUser,
		Position:                      b.position,
		PermissionOverwrites:          overwrites,
		ParentID:                      b.parentID,
		NSFW:                          b.nsfw,
		RTCRegion:                     b.rtcRegion,
		VideoQualityMode:              b.videoQualityMode,
		DefaultAutoArchiveDuration:    b.defaultAutoArchiveDuration,
		DefaultReactionEmoji:          reaction,
		AvailableTags:                 slices.Clone(b.availableTags),
		DefaultSortOrder:              b.defaultSortOrder,
		DefaultForumLayout:            b.defaultForumLayout,
		DefaultThreadRateLimitPerUser: b.defaultThreadRateLimitPerUser,
	}, nil
}

// BuildModify validates and returns a ModifyChannelParams PATCH payload.
func (b *ChannelBuilder) BuildModify() (rest.ModifyChannelParams, error) {
	if err := b.validate(false); err != nil {
		return rest.ModifyChannelParams{}, err
	}
	overwrites := b.overwrites
	if slice, ok := overwrites.Get(); ok {
		overwrites = option.Value(slices.Clone(slice))
	}
	return rest.ModifyChannelParams{
		Name:                 b.name,
		Topic:                b.topic,
		NSFW:                 b.nsfw,
		Position:             b.position,
		RateLimitPerUser:     b.rateLimitPerUser,
		ParentID:             b.parentID,
		PermissionOverwrites: overwrites,
		Archived:             b.archived,
		AutoArchiveDuration:  b.autoArchiveDuration,
		Locked:               b.locked,
		Flags:                b.flags,
	}, nil
}
