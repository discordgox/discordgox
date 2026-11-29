package permissions

import (
	"testing"
	"time"

	"github.com/discordgox/discord.go/bitfield"
)

func TestBasePermissionsAtAppliesTimeout(t *testing.T) {
	const guildID = 1
	roles := []RoleInput{{ID: guildID, Permissions: bitfield.PermissionViewChannel | bitfield.PermissionSendMessages | bitfield.PermissionReadMessageHistory}}
	now := time.Now()
	until := now.Add(time.Hour)

	got := ComputeBasePermissionsAt(guildID, 99, roles, MemberInput{UserID: 5, CommunicationDisabledUntil: &until}, now)
	if got.HasRaw(bitfield.PermissionSendMessages) || !got.HasRaw(bitfield.PermissionViewChannel) {
		t.Fatalf("timed out member perms = %v", got)
	}

	expired := now.Add(-time.Hour)
	got = ComputeBasePermissionsAt(guildID, 99, roles, MemberInput{UserID: 5, CommunicationDisabledUntil: &expired}, now)
	if !got.HasRaw(bitfield.PermissionSendMessages) {
		t.Fatalf("expired timeout should not restrict, got %v", got)
	}

	got = ComputeBasePermissionsAt(guildID, 5, roles, MemberInput{UserID: 5, CommunicationDisabledUntil: &until}, now)
	if got != bitfield.PermissionsAll {
		t.Fatalf("owner must keep all permissions, got %v", got)
	}
}
