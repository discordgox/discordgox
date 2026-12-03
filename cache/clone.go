package cache

import (
	"maps"
	"slices"

	"github.com/discordgox/discordgox/types"
)

func clonePtr[T any](p *T) *T {
	if p == nil {
		return nil
	}
	v := *p
	return &v
}

// WithSafeClones returns a copy of cfg with deep-cloning enabled on cache read paths
// so caller mutations of returned slices or pointers cannot corrupt cached entries.
// Leaving CloneFunc nil preserves zero-allocation value reads on the hot path.
func WithSafeClones(cfg Config) Config {
	cfg.Guilds.Policy.CloneFunc = CloneGuild
	cfg.Channels.Policy.CloneFunc = CloneChannel
	cfg.Users.Policy.CloneFunc = CloneUser
	cfg.Members.Policy.CloneFunc = CloneMember
	cfg.Roles.Policy.CloneFunc = CloneRole
	cfg.Emojis.Policy.CloneFunc = CloneEmoji
	cfg.Messages.Policy.CloneFunc = CloneMessage
	cfg.VoiceStates.Policy.CloneFunc = CloneVoiceState
	cfg.Presences.Policy.CloneFunc = ClonePresence
	cfg.ScheduledEvents.Policy.CloneFunc = CloneScheduledEvent
	cfg.SoundboardSounds.Policy.CloneFunc = CloneSoundboardSound
	return cfg
}

// CloneUser deep-clones a types.UserData value.
func CloneUser(u types.UserData) types.UserData {
	u.AvatarDecorationData = clonePtr(u.AvatarDecorationData)
	u.PrimaryGuild = clonePtr(u.PrimaryGuild)
	return u
}

func cloneUserPtr(u *types.UserData) *types.UserData {
	if u == nil {
		return nil
	}
	cloned := CloneUser(*u)
	return &cloned
}

func cloneUsers(users []types.UserData) []types.UserData {
	if users == nil {
		return nil
	}
	out := make([]types.UserData, len(users))
	for i, u := range users {
		out[i] = CloneUser(u)
	}
	return out
}

// CloneRole deep-clones a types.RoleData value.
func CloneRole(r types.RoleData) types.RoleData {
	r.Tags = clonePtr(r.Tags)
	return r
}

// CloneEmoji deep-clones a types.EmojiData value.
func CloneEmoji(e types.EmojiData) types.EmojiData {
	e.Roles = slices.Clone(e.Roles)
	e.User = cloneUserPtr(e.User)
	return e
}

func cloneSticker(s types.StickerData) types.StickerData {
	s.User = cloneUserPtr(s.User)
	return s
}

// CloneMember deep-clones a types.MemberData value.
func CloneMember(m types.MemberData) types.MemberData {
	m.User = cloneUserPtr(m.User)
	m.Roles = slices.Clone(m.Roles)
	return m
}

func cloneMemberPtr(m *types.MemberData) *types.MemberData {
	if m == nil {
		return nil
	}
	cloned := CloneMember(*m)
	return &cloned
}

// CloneVoiceState deep-clones a types.VoiceStateData value.
func CloneVoiceState(v types.VoiceStateData) types.VoiceStateData {
	v.Member = cloneMemberPtr(v.Member)
	return v
}

// CloneChannel deep-clones a types.ChannelData value.
func CloneChannel(ch types.ChannelData) types.ChannelData {
	ch.PermissionOverwrites = slices.Clone(ch.PermissionOverwrites)
	ch.Recipients = cloneUsers(ch.Recipients)
	ch.ThreadMetadata = clonePtr(ch.ThreadMetadata)
	if ch.Member != nil {
		m := *ch.Member
		m.Member = cloneMemberPtr(m.Member)
		ch.Member = &m
	}
	ch.AvailableTags = slices.Clone(ch.AvailableTags)
	ch.AppliedTags = slices.Clone(ch.AppliedTags)
	ch.DefaultReactionEmoji = clonePtr(ch.DefaultReactionEmoji)
	return ch
}

func cloneChannelPtr(ch *types.ChannelData) *types.ChannelData {
	if ch == nil {
		return nil
	}
	cloned := CloneChannel(*ch)
	return &cloned
}

// CloneGuild deep-clones a types.GuildData value and its nested slices/structs.
func CloneGuild(g types.GuildData) types.GuildData {
	if g.Roles != nil {
		roles := make([]types.RoleData, len(g.Roles))
		for i, r := range g.Roles {
			roles[i] = CloneRole(r)
		}
		g.Roles = roles
	}
	if g.Emojis != nil {
		emojis := make([]types.EmojiData, len(g.Emojis))
		for i, e := range g.Emojis {
			emojis[i] = CloneEmoji(e)
		}
		g.Emojis = emojis
	}
	g.Features = slices.Clone(g.Features)
	if g.Stickers != nil {
		stickers := make([]types.StickerData, len(g.Stickers))
		for i, s := range g.Stickers {
			stickers[i] = cloneSticker(s)
		}
		g.Stickers = stickers
	}
	if g.VoiceStates != nil {
		vs := make([]types.VoiceStateData, len(g.VoiceStates))
		for i, v := range g.VoiceStates {
			vs[i] = CloneVoiceState(v)
		}
		g.VoiceStates = vs
	}
	if g.Members != nil {
		members := make([]types.MemberData, len(g.Members))
		for i, m := range g.Members {
			members[i] = CloneMember(m)
		}
		g.Members = members
	}
	if g.Channels != nil {
		channels := make([]types.ChannelData, len(g.Channels))
		for i, ch := range g.Channels {
			channels[i] = CloneChannel(ch)
		}
		g.Channels = channels
	}
	if g.Threads != nil {
		threads := make([]types.ChannelData, len(g.Threads))
		for i, th := range g.Threads {
			threads[i] = CloneChannel(th)
		}
		g.Threads = threads
	}
	if g.Presences != nil {
		pres := make([]types.PresenceUpdateData, len(g.Presences))
		for i, p := range g.Presences {
			pres[i] = ClonePresence(p)
		}
		g.Presences = pres
	}
	g.StageInstances = slices.Clone(g.StageInstances)
	if g.GuildScheduledEvents != nil {
		evs := make([]types.GuildScheduledEventData, len(g.GuildScheduledEvents))
		for i, ev := range g.GuildScheduledEvents {
			evs[i] = CloneScheduledEvent(ev)
		}
		g.GuildScheduledEvents = evs
	}
	if g.SoundboardSounds != nil {
		sounds := make([]types.SoundboardSoundData, len(g.SoundboardSounds))
		for i, snd := range g.SoundboardSounds {
			sounds[i] = CloneSoundboardSound(snd)
		}
		g.SoundboardSounds = sounds
	}
	return g
}

func cloneEmbed(e types.EmbedData) types.EmbedData {
	e.Footer = clonePtr(e.Footer)
	e.Image = clonePtr(e.Image)
	e.Thumbnail = clonePtr(e.Thumbnail)
	e.Video = clonePtr(e.Video)
	e.Provider = clonePtr(e.Provider)
	e.Author = clonePtr(e.Author)
	e.Fields = slices.Clone(e.Fields)
	return e
}

func clonePollMedia(pm types.PollMediaData) types.PollMediaData {
	if pm.Emoji != nil {
		e := CloneEmoji(*pm.Emoji)
		pm.Emoji = &e
	}
	return pm
}

func clonePoll(p *types.PollData) *types.PollData {
	if p == nil {
		return nil
	}
	out := *p
	out.Question = clonePollMedia(out.Question)
	if out.Answers != nil {
		answers := make([]types.PollAnswerData, len(out.Answers))
		for i, a := range out.Answers {
			a.PollMedia = clonePollMedia(a.PollMedia)
			answers[i] = a
		}
		out.Answers = answers
	}
	if out.Results != nil {
		res := *out.Results
		res.AnswerCounts = slices.Clone(res.AnswerCounts)
		out.Results = &res
	}
	return &out
}

// CloneMessage deep-clones a types.MessageData value and its nested slices/structs.
func CloneMessage(msg types.MessageData) types.MessageData {
	msg.Author = cloneUserPtr(msg.Author)
	msg.Member = cloneMemberPtr(msg.Member)
	msg.Mentions = cloneUsers(msg.Mentions)
	msg.MentionRoles = slices.Clone(msg.MentionRoles)
	msg.Attachments = slices.Clone(msg.Attachments)
	if msg.Embeds != nil {
		embeds := make([]types.EmbedData, len(msg.Embeds))
		for i, e := range msg.Embeds {
			embeds[i] = cloneEmbed(e)
		}
		msg.Embeds = embeds
	}
	if msg.Reactions != nil {
		reactions := make([]types.ReactionData, len(msg.Reactions))
		for i, r := range msg.Reactions {
			r.Emoji = CloneEmoji(r.Emoji)
			r.BurstColors = slices.Clone(r.BurstColors)
			reactions[i] = r
		}
		msg.Reactions = reactions
	}
	msg.MessageReference = clonePtr(msg.MessageReference)
	if msg.ReferencedMessage != nil {
		ref := CloneMessage(*msg.ReferencedMessage)
		msg.ReferencedMessage = &ref
	}
	if msg.MessageSnapshots != nil {
		snaps := make([]types.MessageSnapshotData, len(msg.MessageSnapshots))
		for i, s := range msg.MessageSnapshots {
			s.Message = CloneMessage(s.Message)
			snaps[i] = s
		}
		msg.MessageSnapshots = snaps
	}
	if msg.InteractionMetadata != nil {
		im := *msg.InteractionMetadata
		im.User = CloneUser(im.User)
		im.AuthorizingIntegrationOwners = maps.Clone(im.AuthorizingIntegrationOwners)
		msg.InteractionMetadata = &im
	}
	msg.Thread = cloneChannelPtr(msg.Thread)
	msg.Components = cloneAnyComponents(msg.Components)
	msg.Poll = clonePoll(msg.Poll)
	return msg
}

func cloneAnyComponents(comps []types.AnyComponent) []types.AnyComponent {
	if comps == nil {
		return nil
	}
	out := make([]types.AnyComponent, len(comps))
	for i, ac := range comps {
		out[i] = cloneAnyComponent(ac)
	}
	return out
}

func cloneAnyComponent(ac types.AnyComponent) types.AnyComponent {
	if ac.Value == nil {
		return ac
	}
	return types.AnyComponent{Value: cloneComponent(ac.Value)}
}

func cloneComponent(comp types.Component) types.Component {
	switch c := comp.(type) {
	case nil:
		return nil
	case *types.ActionRowComponent:
		if c == nil {
			return nil
		}
		cp := *c
		cp.Components = cloneAnyComponents(cp.Components)
		return &cp
	case types.ActionRowComponent:
		c.Components = cloneAnyComponents(c.Components)
		return c
	case *types.ButtonComponent:
		if c == nil {
			return nil
		}
		cp := *c
		cp.Emoji = clonePtr(cp.Emoji)
		return &cp
	case types.ButtonComponent:
		c.Emoji = clonePtr(c.Emoji)
		return c
	case *types.SelectMenuComponent:
		if c == nil {
			return nil
		}
		cp := *c
		cp.Options = cloneSelectOptions(cp.Options)
		cp.ChannelTypes = slices.Clone(cp.ChannelTypes)
		cp.DefaultValues = slices.Clone(cp.DefaultValues)
		cp.Values = slices.Clone(cp.Values)
		return &cp
	case types.SelectMenuComponent:
		c.Options = cloneSelectOptions(c.Options)
		c.ChannelTypes = slices.Clone(c.ChannelTypes)
		c.DefaultValues = slices.Clone(c.DefaultValues)
		c.Values = slices.Clone(c.Values)
		return c
	case *types.TextInputComponent:
		if c == nil {
			return nil
		}
		cp := *c
		return &cp
	case types.TextInputComponent:
		return c
	case *types.SectionComponent:
		if c == nil {
			return nil
		}
		cp := *c
		cp.Components = cloneAnyComponents(cp.Components)
		cp.Accessory = cloneAnyComponent(cp.Accessory)
		return &cp
	case types.SectionComponent:
		c.Components = cloneAnyComponents(c.Components)
		c.Accessory = cloneAnyComponent(c.Accessory)
		return c
	case *types.TextDisplayComponent:
		if c == nil {
			return nil
		}
		cp := *c
		return &cp
	case types.TextDisplayComponent:
		return c
	case *types.ThumbnailComponent:
		if c == nil {
			return nil
		}
		cp := *c
		return &cp
	case types.ThumbnailComponent:
		return c
	case *types.MediaGalleryComponent:
		if c == nil {
			return nil
		}
		cp := *c
		cp.Items = slices.Clone(cp.Items)
		return &cp
	case types.MediaGalleryComponent:
		c.Items = slices.Clone(c.Items)
		return c
	case *types.FileComponent:
		if c == nil {
			return nil
		}
		cp := *c
		return &cp
	case types.FileComponent:
		return c
	case *types.SeparatorComponent:
		if c == nil {
			return nil
		}
		cp := *c
		return &cp
	case types.SeparatorComponent:
		return c
	case *types.ContainerComponent:
		if c == nil {
			return nil
		}
		cp := *c
		cp.Components = cloneAnyComponents(cp.Components)
		return &cp
	case types.ContainerComponent:
		c.Components = cloneAnyComponents(c.Components)
		return c
	case *types.LabelComponent:
		if c == nil {
			return nil
		}
		cp := *c
		cp.Component = cloneAnyComponent(cp.Component)
		return &cp
	case types.LabelComponent:
		c.Component = cloneAnyComponent(c.Component)
		return c
	case *types.FileUploadComponent:
		if c == nil {
			return nil
		}
		cp := *c
		cp.Values = slices.Clone(cp.Values)
		return &cp
	case types.FileUploadComponent:
		c.Values = slices.Clone(c.Values)
		return c
	case *types.UnknownComponent:
		if c == nil {
			return nil
		}
		cp := *c
		cp.Raw = slices.Clone(cp.Raw)
		return &cp
	case types.UnknownComponent:
		c.Raw = slices.Clone(c.Raw)
		return c
	default:
		return comp
	}
}

func cloneSelectOptions(opts []types.SelectMenuOption) []types.SelectMenuOption {
	if opts == nil {
		return nil
	}
	out := make([]types.SelectMenuOption, len(opts))
	for i, o := range opts {
		o.Emoji = clonePtr(o.Emoji)
		out[i] = o
	}
	return out
}

// ClonePresence deep-clones a types.PresenceUpdateData value.
func ClonePresence(p types.PresenceUpdateData) types.PresenceUpdateData {
	if p.Activities != nil {
		acts := make([]types.ActivityData, len(p.Activities))
		for i, a := range p.Activities {
			a.Timestamps = clonePtr(a.Timestamps)
			a.Emoji = clonePtr(a.Emoji)
			a.Party = clonePtr(a.Party)
			if a.Party != nil {
				a.Party.Size = slices.Clone(a.Party.Size)
			}
			a.Assets = clonePtr(a.Assets)
			a.Secrets = clonePtr(a.Secrets)
			a.Buttons = slices.Clone(a.Buttons)
			acts[i] = a
		}
		p.Activities = acts
	}
	return p
}

// CloneScheduledEvent deep-clones a types.GuildScheduledEventData value.
func CloneScheduledEvent(ev types.GuildScheduledEventData) types.GuildScheduledEventData {
	ev.EntityMetadata = clonePtr(ev.EntityMetadata)
	ev.Creator = cloneUserPtr(ev.Creator)
	if ev.RecurrenceRule != nil {
		rr := *ev.RecurrenceRule
		rr.ByWeekday = slices.Clone(rr.ByWeekday)
		rr.ByNWeekday = slices.Clone(rr.ByNWeekday)
		rr.ByMonth = slices.Clone(rr.ByMonth)
		rr.ByMonthDay = slices.Clone(rr.ByMonthDay)
		rr.ByYearDay = slices.Clone(rr.ByYearDay)
		ev.RecurrenceRule = &rr
	}
	return ev
}

// CloneSoundboardSound deep-clones a types.SoundboardSoundData value.
func CloneSoundboardSound(s types.SoundboardSoundData) types.SoundboardSoundData {
	s.User = cloneUserPtr(s.User)
	return s
}
