// Package permissions implements Discord's channel and guild permission
// calculation hierarchy, adapted in part from bwmarrin/discordgo (BSD 3-Clause)
// with Discord's implicit channel and member timeout rules.
package permissions

import (
	"time"

	"github.com/discordgox/discordgox/bitfield"
	"github.com/discordgox/discordgox/snowflake"
)

// OverwriteType indicates whether a channel permission overwrite targets a role or member.
type OverwriteType uint8

const (
	// OverwriteTypeRole identifies a role permission overwrite.
	OverwriteTypeRole OverwriteType = 0
	// OverwriteTypeMember identifies a member permission overwrite.
	OverwriteTypeMember OverwriteType = 1
)

// RoleInput supplies the minimal role data needed for permission evaluation.
type RoleInput struct {
	ID          snowflake.ID
	Permissions bitfield.Permissions
}

// OverwriteInput supplies a channel permission overwrite entry.
type OverwriteInput struct {
	ID    snowflake.ID
	Type  OverwriteType
	Allow bitfield.Permissions
	Deny  bitfield.Permissions
}

// MemberInput supplies member IDs, assigned roles, and optional timeout expiration.
type MemberInput struct {
	UserID                     snowflake.ID
	RoleIDs                    []snowflake.ID
	CommunicationDisabledUntil *time.Time
}

const (
	implicitSendDependentPermissions = bitfield.PermissionSendTTSMessages |
		bitfield.PermissionMentionEveryone |
		bitfield.PermissionEmbedLinks |
		bitfield.PermissionAttachFiles

	implicitVoiceDependentPermissions = bitfield.PermissionSpeak |
		bitfield.PermissionStream |
		bitfield.PermissionMuteMembers |
		bitfield.PermissionDeafenMembers |
		bitfield.PermissionMoveMembers |
		bitfield.PermissionUseVAD |
		bitfield.PermissionPrioritySpeaker |
		bitfield.PermissionUseEmbeddedActivities |
		bitfield.PermissionUseSoundboard |
		bitfield.PermissionUseExternalSounds

	timeoutAllowedPermissions = bitfield.PermissionViewChannel | bitfield.PermissionReadMessageHistory
)

// ComputeBasePermissions calculates a member's guild-wide base permissions from
// ownership, the @everyone role (role.ID == guildID), and assigned roles. An active
// communication timeout is evaluated against time.Now().
func ComputeBasePermissions(
	guildID, ownerID snowflake.ID,
	guildRoles []RoleInput,
	member MemberInput,
) bitfield.Permissions {
	return ComputeBasePermissionsAt(guildID, ownerID, guildRoles, member, time.Now())
}

// ComputeBasePermissionsAt is ComputeBasePermissions with an explicit clock. A member
// whose CommunicationDisabledUntil is after now keeps only ViewChannel and
// ReadMessageHistory, unless the member is the guild owner or an administrator.
func ComputeBasePermissionsAt(
	guildID, ownerID snowflake.ID,
	guildRoles []RoleInput,
	member MemberInput,
	now time.Time,
) bitfield.Permissions {
	perms := computeBase(guildID, ownerID, guildRoles, member)
	if perms == bitfield.PermissionsAll {
		return perms
	}
	if member.CommunicationDisabledUntil != nil && member.CommunicationDisabledUntil.After(now) {
		perms &= timeoutAllowedPermissions
	}
	return perms
}

func computeBase(
	guildID, ownerID snowflake.ID,
	guildRoles []RoleInput,
	member MemberInput,
) bitfield.Permissions {
	if member.UserID != 0 && member.UserID == ownerID {
		return bitfield.PermissionsAll
	}

	rolePerms := make(map[snowflake.ID]bitfield.Permissions, len(guildRoles))
	for _, r := range guildRoles {
		rolePerms[r.ID] = r.Permissions
	}

	perms := rolePerms[guildID] // @everyone role shares guildID
	for _, rid := range member.RoleIDs {
		perms |= rolePerms[rid]
	}

	if perms.HasRaw(bitfield.PermissionAdministrator) {
		return bitfield.PermissionsAll
	}
	return perms
}

// ComputeChannelPermissions calculates a member's effective permissions in a specific
// channel, applying base permissions, @everyone overwrites, combined role overwrites,
// member-specific overwrites, Discord implicit channel rules, and active timeouts.
func ComputeChannelPermissions(
	guildID, ownerID snowflake.ID,
	guildRoles []RoleInput,
	member MemberInput,
	overwrites []OverwriteInput,
	now time.Time,
) bitfield.Permissions {
	return computeChannelPermissions(guildID, ownerID, guildRoles, member, overwrites, now, false)
}

// ComputeThreadPermissions calculates a member's effective permissions in a Discord
// thread channel using the parent channel's overwrites, evaluating
// PermissionSendMessagesInThreads rather than PermissionSendMessages when preserving
// send-dependent permissions (EmbedLinks, AttachFiles, MentionEveryone, SendTTSMessages).
func ComputeThreadPermissions(
	guildID, ownerID snowflake.ID,
	guildRoles []RoleInput,
	member MemberInput,
	overwrites []OverwriteInput,
	now time.Time,
) bitfield.Permissions {
	return computeChannelPermissions(guildID, ownerID, guildRoles, member, overwrites, now, true)
}

func computeChannelPermissions(
	guildID, ownerID snowflake.ID,
	guildRoles []RoleInput,
	member MemberInput,
	overwrites []OverwriteInput,
	now time.Time,
	isThread bool,
) bitfield.Permissions {
	if member.UserID != 0 && member.UserID == ownerID {
		return bitfield.PermissionsAll
	}

	perms := computeBase(guildID, ownerID, guildRoles, member)
	if perms.HasRaw(bitfield.PermissionAdministrator) {
		return bitfield.PermissionsAll
	}

	memberRoles := make(map[snowflake.ID]struct{}, len(member.RoleIDs))
	for _, rid := range member.RoleIDs {
		memberRoles[rid] = struct{}{}
	}

	// 1. Apply @everyone channel overwrite (overwrite.ID == guildID).
	for _, ov := range overwrites {
		if ov.ID == guildID {
			perms &^= ov.Deny
			perms |= ov.Allow
			break
		}
	}

	// 2. Aggregate all matching role overwrites (excluding @everyone) before applying.
	var roleDeny, roleAllow bitfield.Permissions
	for _, ov := range overwrites {
		if ov.Type != OverwriteTypeRole || ov.ID == guildID {
			continue
		}
		if _, ok := memberRoles[ov.ID]; ok {
			roleDeny |= ov.Deny
			roleAllow |= ov.Allow
		}
	}
	perms &^= roleDeny
	perms |= roleAllow

	// 3. Apply member-specific overwrite last so it overrides role overwrites.
	for _, ov := range overwrites {
		if ov.Type == OverwriteTypeMember && ov.ID == member.UserID {
			perms &^= ov.Deny
			perms |= ov.Allow
			break
		}
	}

	// 4. Implicit channel rules.
	if !perms.HasRaw(bitfield.PermissionViewChannel) {
		return 0
	}
	sendPerm := bitfield.PermissionSendMessages
	if isThread {
		sendPerm = bitfield.PermissionSendMessagesInThreads
	}
	if !perms.HasRaw(sendPerm) {
		perms &^= implicitSendDependentPermissions
	}
	if !perms.HasRaw(bitfield.PermissionConnect) {
		perms &^= implicitVoiceDependentPermissions
	}

	// 5. Active member communication timeout restricts non-admin members to viewing & reading history.
	if member.CommunicationDisabledUntil != nil && member.CommunicationDisabledUntil.After(now) {
		perms &= timeoutAllowedPermissions
	}

	return perms
}
