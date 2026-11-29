package bitfield

// MessageFlags represents bitfield flags attached to a Discord message or interaction response.
type MessageFlags uint64

const (
	// MessageFlagCrossposted marks a message published to subscribed channels.
	MessageFlagCrossposted MessageFlags = 1 << 0
	// MessageFlagIsCrosspost marks a message published from another channel.
	MessageFlagIsCrosspost MessageFlags = 1 << 1
	// MessageFlagSuppressEmbeds suppresses embeds on the message.
	MessageFlagSuppressEmbeds MessageFlags = 1 << 2
	// MessageFlagSourceMessageDeleted marks a crosspost whose source message was deleted.
	MessageFlagSourceMessageDeleted MessageFlags = 1 << 3
	// MessageFlagUrgent marks an urgent Discord system message.
	MessageFlagUrgent MessageFlags = 1 << 4
	// MessageFlagHasThread marks a message with an associated thread.
	MessageFlagHasThread MessageFlags = 1 << 5
	// MessageFlagEphemeral marks an interaction response visible only to the invoking user.
	MessageFlagEphemeral MessageFlags = 1 << 6
	// MessageFlagLoading marks a deferred interaction response showing a thinking state.
	MessageFlagLoading MessageFlags = 1 << 7
	// MessageFlagFailedToMentionSomeRolesInThread marks a message where some thread role mentions failed.
	MessageFlagFailedToMentionSomeRolesInThread MessageFlags = 1 << 8
	// MessageFlagSuppressNotifications disables push and desktop notifications for the message.
	MessageFlagSuppressNotifications MessageFlags = 1 << 12
	// MessageFlagIsVoiceMessage marks a voice message with an audio attachment.
	MessageFlagIsVoiceMessage MessageFlags = 1 << 13
	// MessageFlagHasSnapshot marks a message containing forwarded message snapshots.
	MessageFlagHasSnapshot MessageFlags = 1 << 14
	// MessageFlagIsComponentsV2 enables Components v2 layout mode on the message.
	MessageFlagIsComponentsV2 MessageFlags = 1 << 15
)

// Has reports whether all bits in bits are set in f.
func (f MessageFlags) Has(bits MessageFlags) bool { return Has(f, bits) }

// Any reports whether at least one bit in bits is set in f.
func (f MessageFlags) Any(bits MessageFlags) bool { return Any(f, bits) }

// Add returns f with bits set.
func (f MessageFlags) Add(bits ...MessageFlags) MessageFlags { return Add(f, bits...) }

// Remove returns f with bits cleared.
func (f MessageFlags) Remove(bits ...MessageFlags) MessageFlags { return Remove(f, bits...) }

// IsZero reports whether no flags are set in f.
func (f MessageFlags) IsZero() bool { return f == 0 }

// UserFlags represents public flags on a Discord User account.
type UserFlags uint64

const (
	// UserFlagStaff identifies a Discord employee.
	UserFlagStaff UserFlags = 1 << 0
	// UserFlagPartner identifies a partnered server owner.
	UserFlagPartner UserFlags = 1 << 1
	// UserFlagHypeSquad identifies a HypeSquad Events member.
	UserFlagHypeSquad UserFlags = 1 << 2
	// UserFlagBugHunterLevel1 identifies a Bug Hunter Level 1 user.
	UserFlagBugHunterLevel1 UserFlags = 1 << 3
	// UserFlagHypeSquadOnlineHouse1 identifies a House Bravery member.
	UserFlagHypeSquadOnlineHouse1 UserFlags = 1 << 6
	// UserFlagHypeSquadOnlineHouse2 identifies a House Brilliance member.
	UserFlagHypeSquadOnlineHouse2 UserFlags = 1 << 7
	// UserFlagHypeSquadOnlineHouse3 identifies a House Balance member.
	UserFlagHypeSquadOnlineHouse3 UserFlags = 1 << 8
	// UserFlagPremiumEarlySupporter identifies an Early Nitro Supporter.
	UserFlagPremiumEarlySupporter UserFlags = 1 << 9
	// UserFlagTeamPseudoUser identifies a team pseudo-user account.
	UserFlagTeamPseudoUser UserFlags = 1 << 10
	// UserFlagBugHunterLevel2 identifies a Bug Hunter Level 2 user.
	UserFlagBugHunterLevel2 UserFlags = 1 << 14
	// UserFlagVerifiedBot identifies a verified bot account.
	UserFlagVerifiedBot UserFlags = 1 << 16
	// UserFlagVerifiedDeveloper identifies an Early Verified Bot Developer.
	UserFlagVerifiedDeveloper UserFlags = 1 << 17
	// UserFlagCertifiedModerator identifies a Discord Certified Moderator alumni user.
	UserFlagCertifiedModerator UserFlags = 1 << 18
	// UserFlagBotHTTPInteractions identifies a bot using an HTTP interactions endpoint URL.
	UserFlagBotHTTPInteractions UserFlags = 1 << 19
	// UserFlagActiveDeveloper identifies an Active Developer badge holder.
	UserFlagActiveDeveloper UserFlags = 1 << 22
)

// Has reports whether all bits in bits are set in f.
func (f UserFlags) Has(bits UserFlags) bool { return Has(f, bits) }

// Any reports whether at least one bit in bits is set in f.
func (f UserFlags) Any(bits UserFlags) bool { return Any(f, bits) }

// Add returns f with bits set.
func (f UserFlags) Add(bits ...UserFlags) UserFlags { return Add(f, bits...) }

// Remove returns f with bits cleared.
func (f UserFlags) Remove(bits ...UserFlags) UserFlags { return Remove(f, bits...) }

// IsZero reports whether no flags are set in f.
func (f UserFlags) IsZero() bool { return f == 0 }

// ChannelFlags represents flags set on a Discord Channel or Thread.
type ChannelFlags uint64

const (
	// ChannelFlagPinned pins a thread to the top of its parent forum or media channel.
	ChannelFlagPinned ChannelFlags = 1 << 1
	// ChannelFlagRequireTag requires a tag when creating posts in a forum or media channel.
	ChannelFlagRequireTag ChannelFlags = 1 << 4
	// ChannelFlagHideMediaDownloadOptions hides embedded media download options in a media channel.
	ChannelFlagHideMediaDownloadOptions ChannelFlags = 1 << 15
)

// Has reports whether all bits in bits are set in f.
func (f ChannelFlags) Has(bits ChannelFlags) bool { return Has(f, bits) }

// Any reports whether at least one bit in bits is set in f.
func (f ChannelFlags) Any(bits ChannelFlags) bool { return Any(f, bits) }

// Add returns f with bits set.
func (f ChannelFlags) Add(bits ...ChannelFlags) ChannelFlags { return Add(f, bits...) }

// Remove returns f with bits cleared.
func (f ChannelFlags) Remove(bits ...ChannelFlags) ChannelFlags { return Remove(f, bits...) }

// IsZero reports whether no flags are set in f.
func (f ChannelFlags) IsZero() bool { return f == 0 }

// GuildSystemChannelFlags controls system messages suppressed in a guild's system channel.
type GuildSystemChannelFlags uint64

const (
	// SystemChannelFlagSuppressJoinNotifications suppresses member join notifications.
	SystemChannelFlagSuppressJoinNotifications GuildSystemChannelFlags = 1 << 0
	// SystemChannelFlagSuppressPremiumSubscriptions suppresses server boost notifications.
	SystemChannelFlagSuppressPremiumSubscriptions GuildSystemChannelFlags = 1 << 1
	// SystemChannelFlagSuppressGuildReminderNotifications suppresses server setup tip notifications.
	SystemChannelFlagSuppressGuildReminderNotifications GuildSystemChannelFlags = 1 << 2
	// SystemChannelFlagSuppressJoinNotificationReplies suppresses sticker reply buttons on join messages.
	SystemChannelFlagSuppressJoinNotificationReplies GuildSystemChannelFlags = 1 << 3
	// SystemChannelFlagSuppressRoleSubscriptionPurchaseNotifications suppresses role subscription purchase notifications.
	SystemChannelFlagSuppressRoleSubscriptionPurchaseNotifications GuildSystemChannelFlags = 1 << 4
	// SystemChannelFlagSuppressRoleSubscriptionPurchaseReplies suppresses sticker reply buttons on role subscription messages.
	SystemChannelFlagSuppressRoleSubscriptionPurchaseReplies GuildSystemChannelFlags = 1 << 5
)

// Has reports whether all bits in bits are set in f.
func (f GuildSystemChannelFlags) Has(bits GuildSystemChannelFlags) bool { return Has(f, bits) }

// Any reports whether at least one bit in bits is set in f.
func (f GuildSystemChannelFlags) Any(bits GuildSystemChannelFlags) bool { return Any(f, bits) }

// Add returns f with bits set.
func (f GuildSystemChannelFlags) Add(bits ...GuildSystemChannelFlags) GuildSystemChannelFlags {
	return Add(f, bits...)
}

// Remove returns f with bits cleared.
func (f GuildSystemChannelFlags) Remove(bits ...GuildSystemChannelFlags) GuildSystemChannelFlags {
	return Remove(f, bits...)
}

// IsZero reports whether no flags are set in f.
func (f GuildSystemChannelFlags) IsZero() bool { return f == 0 }
