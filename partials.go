package discord

// Partials configures which uncached or incomplete entities may be emitted as
// partial wrapper events instead of being silently suppressed.
type Partials uint16

const (
	// PartialsNone suppresses Gateway events whose target entity is not cached and partial.
	PartialsNone Partials = 0
	// PartialUser enables partial User emission.
	PartialUser Partials = 1 << 0
	// PartialChannel enables partial Channel emission.
	PartialChannel Partials = 1 << 1
	// PartialGuildMember enables partial GuildMember emission (e.g. GUILD_MEMBER_REMOVE when uncached).
	PartialGuildMember Partials = 1 << 2
	// PartialMessage enables partial Message emission (e.g. MESSAGE_UPDATE / MESSAGE_DELETE when uncached).
	PartialMessage Partials = 1 << 3
	// PartialReaction enables reaction events on uncached messages or emojis.
	PartialReaction Partials = 1 << 4
	// PartialsAll enables all partial event emissions.
	PartialsAll Partials = PartialUser | PartialChannel | PartialGuildMember | PartialMessage | PartialReaction
)

// Has reports whether all bits in flag are enabled in p.
func (p Partials) Has(flag Partials) bool {
	return p&flag == flag && flag != 0
}
