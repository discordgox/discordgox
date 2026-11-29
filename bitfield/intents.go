package bitfield

// Intents represents a Discord Gateway Intents bitfield.
type Intents uint64

// Discord Gateway v10 Intents.
const (
	IntentGuilds                      Intents = 1 << 0
	IntentGuildMembers                Intents = 1 << 1 // Privileged
	IntentGuildModeration             Intents = 1 << 2
	IntentGuildExpressions            Intents = 1 << 3
	IntentGuildIntegrations           Intents = 1 << 4
	IntentGuildWebhooks               Intents = 1 << 5
	IntentGuildInvites                Intents = 1 << 6
	IntentGuildVoiceStates            Intents = 1 << 7
	IntentGuildPresences              Intents = 1 << 8 // Privileged
	IntentGuildMessages               Intents = 1 << 9
	IntentGuildMessageReactions       Intents = 1 << 10
	IntentGuildMessageTyping          Intents = 1 << 11
	IntentDirectMessages              Intents = 1 << 12
	IntentDirectMessageReactions      Intents = 1 << 13
	IntentDirectMessageTyping         Intents = 1 << 14
	IntentMessageContent              Intents = 1 << 15 // Privileged
	IntentGuildScheduledEvents        Intents = 1 << 16
	IntentAutoModerationConfiguration Intents = 1 << 20
	IntentAutoModerationExecution     Intents = 1 << 21
	IntentGuildMessagePolls           Intents = 1 << 24
	IntentDirectMessagePolls          Intents = 1 << 25
)

// Composite intent masks.
const (
	IntentsNone Intents = 0

	// IntentsPrivileged is the set of Gateway intents requiring explicit verification in the Discord Developer Portal.
	IntentsPrivileged Intents = IntentGuildMembers | IntentGuildPresences | IntentMessageContent

	// IntentsNonPrivileged includes all standard Gateway intents that do not require privileged approval.
	IntentsNonPrivileged Intents = IntentGuilds |
		IntentGuildModeration |
		IntentGuildExpressions |
		IntentGuildIntegrations |
		IntentGuildWebhooks |
		IntentGuildInvites |
		IntentGuildVoiceStates |
		IntentGuildMessages |
		IntentGuildMessageReactions |
		IntentGuildMessageTyping |
		IntentDirectMessages |
		IntentDirectMessageReactions |
		IntentDirectMessageTyping |
		IntentGuildScheduledEvents |
		IntentAutoModerationConfiguration |
		IntentAutoModerationExecution |
		IntentGuildMessagePolls |
		IntentDirectMessagePolls

	// IntentsAll enables every defined Gateway v10 intent.
	IntentsAll Intents = IntentsNonPrivileged | IntentsPrivileged
)

type intentEntry struct {
	bit  Intents
	name string
}

var intentTable = []intentEntry{
	{IntentGuilds, "Guilds"},
	{IntentGuildMembers, "GuildMembers"},
	{IntentGuildModeration, "GuildModeration"},
	{IntentGuildExpressions, "GuildExpressions"},
	{IntentGuildIntegrations, "GuildIntegrations"},
	{IntentGuildWebhooks, "GuildWebhooks"},
	{IntentGuildInvites, "GuildInvites"},
	{IntentGuildVoiceStates, "GuildVoiceStates"},
	{IntentGuildPresences, "GuildPresences"},
	{IntentGuildMessages, "GuildMessages"},
	{IntentGuildMessageReactions, "GuildMessageReactions"},
	{IntentGuildMessageTyping, "GuildMessageTyping"},
	{IntentDirectMessages, "DirectMessages"},
	{IntentDirectMessageReactions, "DirectMessageReactions"},
	{IntentDirectMessageTyping, "DirectMessageTyping"},
	{IntentMessageContent, "MessageContent"},
	{IntentGuildScheduledEvents, "GuildScheduledEvents"},
	{IntentAutoModerationConfiguration, "AutoModerationConfiguration"},
	{IntentAutoModerationExecution, "AutoModerationExecution"},
	{IntentGuildMessagePolls, "GuildMessagePolls"},
	{IntentDirectMessagePolls, "DirectMessagePolls"},
}

// Has reports whether all bits in bits are enabled in i.
func (i Intents) Has(bits Intents) bool {
	return Has(i, bits)
}

// Any reports whether any bit in bits is enabled in i.
func (i Intents) Any(bits Intents) bool {
	return Any(i, bits)
}

// Add returns i with bits enabled.
func (i Intents) Add(bits ...Intents) Intents {
	return Add(i, bits...)
}

// Remove returns i with bits cleared.
func (i Intents) Remove(bits ...Intents) Intents {
	return Remove(i, bits...)
}

// IsPrivileged reports whether i includes any privileged Gateway intent.
func (i Intents) IsPrivileged() bool {
	return i.Any(IntentsPrivileged)
}

// IsZero reports whether no intents are set.
func (i Intents) IsZero() bool {
	return i == 0
}

// Names returns a deterministically ordered list of intent names enabled in i.
func (i Intents) Names() []string {
	var names []string
	for _, entry := range intentTable {
		if (i & entry.bit) != 0 {
			names = append(names, entry.name)
		}
	}
	return names
}
