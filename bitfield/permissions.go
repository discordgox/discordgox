package bitfield

import (
	"encoding/json/jsontext"
	jsonv2 "encoding/json/v2"
	"fmt"
	"strconv"
)

// Permissions represents a 64-bit Discord permission bitfield.
// Discord serializes permission bitfields as quoted decimal strings.
type Permissions uint64

// Discord API v10 Permission Flags (bits 0..52).
const (
	PermissionCreateInstantInvite              Permissions = 1 << 0
	PermissionKickMembers                      Permissions = 1 << 1
	PermissionBanMembers                       Permissions = 1 << 2
	PermissionAdministrator                    Permissions = 1 << 3
	PermissionManageChannels                   Permissions = 1 << 4
	PermissionManageGuild                      Permissions = 1 << 5
	PermissionAddReactions                     Permissions = 1 << 6
	PermissionViewAuditLog                     Permissions = 1 << 7
	PermissionPrioritySpeaker                  Permissions = 1 << 8
	PermissionStream                           Permissions = 1 << 9
	PermissionViewChannel                      Permissions = 1 << 10
	PermissionSendMessages                     Permissions = 1 << 11
	PermissionSendTTSMessages                  Permissions = 1 << 12
	PermissionManageMessages                   Permissions = 1 << 13
	PermissionEmbedLinks                       Permissions = 1 << 14
	PermissionAttachFiles                      Permissions = 1 << 15
	PermissionReadMessageHistory               Permissions = 1 << 16
	PermissionMentionEveryone                  Permissions = 1 << 17
	PermissionUseExternalEmojis                Permissions = 1 << 18
	PermissionViewGuildInsights                Permissions = 1 << 19
	PermissionConnect                          Permissions = 1 << 20
	PermissionSpeak                            Permissions = 1 << 21
	PermissionMuteMembers                      Permissions = 1 << 22
	PermissionDeafenMembers                    Permissions = 1 << 23
	PermissionMoveMembers                      Permissions = 1 << 24
	PermissionUseVAD                           Permissions = 1 << 25
	PermissionChangeNickname                   Permissions = 1 << 26
	PermissionManageNicknames                  Permissions = 1 << 27
	PermissionManageRoles                      Permissions = 1 << 28
	PermissionManageWebhooks                   Permissions = 1 << 29
	PermissionManageGuildExpressions           Permissions = 1 << 30
	PermissionUseApplicationCommands           Permissions = 1 << 31
	PermissionRequestToSpeak                   Permissions = 1 << 32
	PermissionManageEvents                     Permissions = 1 << 33
	PermissionManageThreads                    Permissions = 1 << 34
	PermissionCreatePublicThreads              Permissions = 1 << 35
	PermissionCreatePrivateThreads             Permissions = 1 << 36
	PermissionUseExternalStickers              Permissions = 1 << 37
	PermissionSendMessagesInThreads            Permissions = 1 << 38
	PermissionUseEmbeddedActivities            Permissions = 1 << 39
	PermissionModerateMembers                  Permissions = 1 << 40
	PermissionViewCreatorMonetizationAnalytics Permissions = 1 << 41
	PermissionUseSoundboard                    Permissions = 1 << 42
	PermissionCreateGuildExpressions           Permissions = 1 << 43
	PermissionCreateEvents                     Permissions = 1 << 44
	PermissionUseExternalSounds                Permissions = 1 << 45
	PermissionSendVoiceMessages                Permissions = 1 << 46
	PermissionSetVoiceChannelStatus            Permissions = 1 << 48
	PermissionSendPolls                        Permissions = 1 << 49
	PermissionUseExternalApps                  Permissions = 1 << 50
	PermissionPinMessages                      Permissions = 1 << 51
	PermissionBypassSlowmode                   Permissions = 1 << 52
)

// Composite permission masks.
const (
	// PermissionsDefault is the default @everyone permission set for new Discord servers.
	PermissionsDefault Permissions = 104324673

	// PermissionsStageModerator is the set of permissions required to moderate stage channels.
	PermissionsStageModerator Permissions = PermissionManageChannels | PermissionMuteMembers | PermissionMoveMembers

	// PermissionsAll is the bitwise OR of every defined Discord API v10 permission bit.
	PermissionsAll Permissions = PermissionCreateInstantInvite |
		PermissionKickMembers |
		PermissionBanMembers |
		PermissionAdministrator |
		PermissionManageChannels |
		PermissionManageGuild |
		PermissionAddReactions |
		PermissionViewAuditLog |
		PermissionPrioritySpeaker |
		PermissionStream |
		PermissionViewChannel |
		PermissionSendMessages |
		PermissionSendTTSMessages |
		PermissionManageMessages |
		PermissionEmbedLinks |
		PermissionAttachFiles |
		PermissionReadMessageHistory |
		PermissionMentionEveryone |
		PermissionUseExternalEmojis |
		PermissionViewGuildInsights |
		PermissionConnect |
		PermissionSpeak |
		PermissionMuteMembers |
		PermissionDeafenMembers |
		PermissionMoveMembers |
		PermissionUseVAD |
		PermissionChangeNickname |
		PermissionManageNicknames |
		PermissionManageRoles |
		PermissionManageWebhooks |
		PermissionManageGuildExpressions |
		PermissionUseApplicationCommands |
		PermissionRequestToSpeak |
		PermissionManageEvents |
		PermissionManageThreads |
		PermissionCreatePublicThreads |
		PermissionCreatePrivateThreads |
		PermissionUseExternalStickers |
		PermissionSendMessagesInThreads |
		PermissionUseEmbeddedActivities |
		PermissionModerateMembers |
		PermissionViewCreatorMonetizationAnalytics |
		PermissionUseSoundboard |
		PermissionCreateGuildExpressions |
		PermissionCreateEvents |
		PermissionUseExternalSounds |
		PermissionSendVoiceMessages |
		PermissionSetVoiceChannelStatus |
		PermissionSendPolls |
		PermissionUseExternalApps |
		PermissionPinMessages |
		PermissionBypassSlowmode
)

type permissionEntry struct {
	bit  Permissions
	name string
}

var permissionTable = []permissionEntry{
	{PermissionCreateInstantInvite, "CreateInstantInvite"},
	{PermissionKickMembers, "KickMembers"},
	{PermissionBanMembers, "BanMembers"},
	{PermissionAdministrator, "Administrator"},
	{PermissionManageChannels, "ManageChannels"},
	{PermissionManageGuild, "ManageGuild"},
	{PermissionAddReactions, "AddReactions"},
	{PermissionViewAuditLog, "ViewAuditLog"},
	{PermissionPrioritySpeaker, "PrioritySpeaker"},
	{PermissionStream, "Stream"},
	{PermissionViewChannel, "ViewChannel"},
	{PermissionSendMessages, "SendMessages"},
	{PermissionSendTTSMessages, "SendTTSMessages"},
	{PermissionManageMessages, "ManageMessages"},
	{PermissionEmbedLinks, "EmbedLinks"},
	{PermissionAttachFiles, "AttachFiles"},
	{PermissionReadMessageHistory, "ReadMessageHistory"},
	{PermissionMentionEveryone, "MentionEveryone"},
	{PermissionUseExternalEmojis, "UseExternalEmojis"},
	{PermissionViewGuildInsights, "ViewGuildInsights"},
	{PermissionConnect, "Connect"},
	{PermissionSpeak, "Speak"},
	{PermissionMuteMembers, "MuteMembers"},
	{PermissionDeafenMembers, "DeafenMembers"},
	{PermissionMoveMembers, "MoveMembers"},
	{PermissionUseVAD, "UseVAD"},
	{PermissionChangeNickname, "ChangeNickname"},
	{PermissionManageNicknames, "ManageNicknames"},
	{PermissionManageRoles, "ManageRoles"},
	{PermissionManageWebhooks, "ManageWebhooks"},
	{PermissionManageGuildExpressions, "ManageGuildExpressions"},
	{PermissionUseApplicationCommands, "UseApplicationCommands"},
	{PermissionRequestToSpeak, "RequestToSpeak"},
	{PermissionManageEvents, "ManageEvents"},
	{PermissionManageThreads, "ManageThreads"},
	{PermissionCreatePublicThreads, "CreatePublicThreads"},
	{PermissionCreatePrivateThreads, "CreatePrivateThreads"},
	{PermissionUseExternalStickers, "UseExternalStickers"},
	{PermissionSendMessagesInThreads, "SendMessagesInThreads"},
	{PermissionUseEmbeddedActivities, "UseEmbeddedActivities"},
	{PermissionModerateMembers, "ModerateMembers"},
	{PermissionViewCreatorMonetizationAnalytics, "ViewCreatorMonetizationAnalytics"},
	{PermissionUseSoundboard, "UseSoundboard"},
	{PermissionCreateGuildExpressions, "CreateGuildExpressions"},
	{PermissionCreateEvents, "CreateEvents"},
	{PermissionUseExternalSounds, "UseExternalSounds"},
	{PermissionSendVoiceMessages, "SendVoiceMessages"},
	{PermissionSetVoiceChannelStatus, "SetVoiceChannelStatus"},
	{PermissionSendPolls, "SendPolls"},
	{PermissionUseExternalApps, "UseExternalApps"},
	{PermissionPinMessages, "PinMessages"},
	{PermissionBypassSlowmode, "BypassSlowmode"},
}

// Has reports whether p includes all bits in bits, treating PermissionAdministrator as a wildcard.
func (p Permissions) Has(bits Permissions) bool {
	return p.HasRaw(PermissionAdministrator) || p.HasRaw(bits)
}

// HasRaw reports whether p includes all bits in bits without treating PermissionAdministrator as a wildcard.
func (p Permissions) HasRaw(bits Permissions) bool {
	return Has(p, bits)
}

// Any reports whether p includes any bit in bits, treating PermissionAdministrator as a wildcard.
func (p Permissions) Any(bits Permissions) bool {
	return p.HasRaw(PermissionAdministrator) || p.AnyRaw(bits)
}

// AnyRaw reports whether p includes any bit in bits without Administrator override.
func (p Permissions) AnyRaw(bits Permissions) bool {
	return Any(p, bits)
}

// Add returns p with all specified permission bits added.
func (p Permissions) Add(bits ...Permissions) Permissions {
	return Add(p, bits...)
}

// Remove returns p with all specified permission bits removed.
func (p Permissions) Remove(bits ...Permissions) Permissions {
	return Remove(p, bits...)
}

// Missing returns the individual permission bits from required that are not satisfied by p.
// If p has PermissionAdministrator, Missing returns nil.
func (p Permissions) Missing(required Permissions) []Permissions {
	if p.HasRaw(PermissionAdministrator) {
		return nil
	}
	var missing []Permissions
	var known Permissions
	for _, entry := range permissionTable {
		known |= entry.bit
		if (required&entry.bit) != 0 && (p&entry.bit) == 0 {
			missing = append(missing, entry.bit)
		}
	}
	for rem := (required &^ p) &^ known; rem != 0; {
		bit := rem & (^rem + 1)
		missing = append(missing, bit)
		rem &^= bit
	}
	return missing
}

// Names returns a deterministically ordered list of permission names set in p.
func (p Permissions) Names() []string {
	var names []string
	var known Permissions
	for _, entry := range permissionTable {
		known |= entry.bit
		if (p & entry.bit) != 0 {
			names = append(names, entry.name)
		}
	}
	for rem := p &^ known; rem != 0; {
		bit := rem & (^rem + 1)
		names = append(names, fmt.Sprintf("0x%x", uint64(bit)))
		rem &^= bit
	}
	return names
}

// IsZero reports whether no permission bits are set.
func (p Permissions) IsZero() bool {
	return p == 0
}

// String returns the base-10 string representation of p.
func (p Permissions) String() string {
	return strconv.FormatUint(uint64(p), 10)
}

// MarshalJSONTo encodes Permissions as a quoted decimal string token, matching Discord's API format.
func (p Permissions) MarshalJSONTo(enc *jsontext.Encoder) error {
	return enc.WriteToken(jsontext.String(p.String()))
}

// UnmarshalJSONFrom decodes Permissions from a quoted decimal string, JSON number, or null.
func (p *Permissions) UnmarshalJSONFrom(dec *jsontext.Decoder) error {
	switch dec.PeekKind() {
	case jsontext.KindNull:
		if _, err := dec.ReadToken(); err != nil {
			return err
		}
		*p = 0
		return nil
	case jsontext.KindString:
		tok, err := dec.ReadToken()
		if err != nil {
			return err
		}
		s := tok.String()
		if s == "" || s == "null" {
			*p = 0
			return nil
		}
		v, err := strconv.ParseUint(s, 10, 64)
		if err != nil {
			return fmt.Errorf("bitfield: invalid permissions string %q: %w", s, err)
		}
		*p = Permissions(v)
		return nil
	case jsontext.KindNumber:
		tok, err := dec.ReadToken()
		if err != nil {
			return err
		}
		v, err := tok.Uint()
		if err != nil {
			return fmt.Errorf("bitfield: invalid numeric permissions: %w", err)
		}
		*p = Permissions(v)
		return nil
	default:
		tok, err := dec.ReadToken()
		if err != nil {
			return err
		}
		return fmt.Errorf("bitfield: unexpected JSON token %s for Permissions", tok.Kind())
	}
}

// MarshalJSON implements json.Marshaler for encoding/json v1 callers.
func (p Permissions) MarshalJSON() ([]byte, error) {
	return jsonv2.Marshal(p)
}

// UnmarshalJSON implements json.Unmarshaler for encoding/json v1 callers.
func (p *Permissions) UnmarshalJSON(data []byte) error {
	return jsonv2.Unmarshal(data, p)
}
