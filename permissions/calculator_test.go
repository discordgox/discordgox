package permissions

import (
	"github.com/discordgox/discordgox/bitfield"
	"github.com/discordgox/discordgox/snowflake"
	"testing"
	"time"
)

func TestComputeChannelPermissionsHierarchy(t *testing.T) {
	const (
		guildID snowflake.ID = 100
		ownerID snowflake.ID = 200
		userID  snowflake.ID = 300
		modRole snowflake.ID = 400
		vipRole snowflake.ID = 401
	)

	now := time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC)

	roles := []RoleInput{
		{ID: guildID, Permissions: bitfield.PermissionViewChannel | bitfield.PermissionSendMessages | bitfield.PermissionEmbedLinks},
		{ID: modRole, Permissions: bitfield.PermissionManageMessages},
		{ID: vipRole, Permissions: bitfield.PermissionAdministrator},
	}

	// 1. Guild owner always receives PermissionsAll.
	ownerPerms := ComputeChannelPermissions(guildID, ownerID, roles, MemberInput{UserID: ownerID}, []OverwriteInput{
		{ID: guildID, Type: OverwriteTypeRole, Deny: bitfield.PermissionsAll},
	}, now)
	if ownerPerms != bitfield.PermissionsAll {
		t.Fatalf("owner permissions = %v, want PermissionsAll", ownerPerms)
	}

	// 2. Administrator bypasses channel overwrites and active timeout.
	future := now.Add(10 * time.Minute)
	adminPerms := ComputeChannelPermissions(guildID, ownerID, roles, MemberInput{
		UserID:                     userID,
		RoleIDs:                    []snowflake.ID{vipRole},
		CommunicationDisabledUntil: &future,
	}, []OverwriteInput{
		{ID: guildID, Type: OverwriteTypeRole, Deny: bitfield.PermissionViewChannel},
	}, now)
	if adminPerms != bitfield.PermissionsAll {
		t.Fatalf("admin permissions = %v, want PermissionsAll", adminPerms)
	}

	// 3. @everyone deny overridden by role allow, which in turn is overridden by member deny.
	overwrites := []OverwriteInput{
		{ID: guildID, Type: OverwriteTypeRole, Deny: bitfield.PermissionSendMessages},
		{ID: modRole, Type: OverwriteTypeRole, Allow: bitfield.PermissionSendMessages | bitfield.PermissionAttachFiles},
		{ID: userID, Type: OverwriteTypeMember, Deny: bitfield.PermissionAttachFiles},
	}
	got := ComputeChannelPermissions(guildID, ownerID, roles, MemberInput{
		UserID:  userID,
		RoleIDs: []snowflake.ID{modRole},
	}, overwrites, now)

	want := bitfield.PermissionViewChannel | bitfield.PermissionSendMessages | bitfield.PermissionEmbedLinks | bitfield.PermissionManageMessages
	if got != want {
		t.Fatalf("hierarchy permissions = %v, want %v", got.Names(), want.Names())
	}
}

func TestComputeChannelPermissionsImplicitAndTimeout(t *testing.T) {
	const (
		guildID snowflake.ID = 100
		ownerID snowflake.ID = 200
		userID  snowflake.ID = 300
	)
	now := time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC)

	roles := []RoleInput{
		{
			ID: guildID,
			Permissions: bitfield.PermissionViewChannel |
				bitfield.PermissionSendMessages |
				bitfield.PermissionEmbedLinks |
				bitfield.PermissionAttachFiles |
				bitfield.PermissionReadMessageHistory |
				bitfield.PermissionConnect |
				bitfield.PermissionSpeak,
		},
	}

	// Denying ViewChannel clears every permission in that channel.
	noView := ComputeChannelPermissions(guildID, ownerID, roles, MemberInput{UserID: userID}, []OverwriteInput{
		{ID: guildID, Type: OverwriteTypeRole, Deny: bitfield.PermissionViewChannel},
	}, now)
	if noView != 0 {
		t.Fatalf("expected 0 when ViewChannel denied, got %v", noView.Names())
	}

	// Denying SendMessages clears EmbedLinks & AttachFiles; denying Connect clears Speak.
	implicit := ComputeChannelPermissions(guildID, ownerID, roles, MemberInput{UserID: userID}, []OverwriteInput{
		{ID: guildID, Type: OverwriteTypeRole, Deny: bitfield.PermissionSendMessages | bitfield.PermissionConnect},
	}, now)
	if implicit.AnyRaw(bitfield.PermissionEmbedLinks | bitfield.PermissionAttachFiles | bitfield.PermissionSpeak) {
		t.Fatalf("implicit permissions not stripped: %v", implicit.Names())
	}
	if !implicit.HasRaw(bitfield.PermissionViewChannel | bitfield.PermissionReadMessageHistory) {
		t.Fatalf("expected ViewChannel + ReadMessageHistory to remain: %v", implicit.Names())
	}

	// Active timeout masks down to ViewChannel | ReadMessageHistory.
	future := now.Add(time.Hour)
	timedOut := ComputeChannelPermissions(guildID, ownerID, roles, MemberInput{
		UserID:                     userID,
		CommunicationDisabledUntil: &future,
	}, nil, now)
	if timedOut != (bitfield.PermissionViewChannel | bitfield.PermissionReadMessageHistory) {
		t.Fatalf("active timeout permissions = %v", timedOut.Names())
	}

	// Expired timeout does not restrict permissions.
	past := now.Add(-time.Minute)
	expired := ComputeChannelPermissions(guildID, ownerID, roles, MemberInput{
		UserID:                     userID,
		CommunicationDisabledUntil: &past,
	}, nil, now)
	if !expired.HasRaw(bitfield.PermissionSendMessages | bitfield.PermissionSpeak) {
		t.Fatalf("expired timeout should not mask permissions: %v", expired.Names())
	}
}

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

func TestComputeThreadPermissions(t *testing.T) {
	const (
		guildID = snowflake.ID(1)
		ownerID = snowflake.ID(999)
		userID  = snowflake.ID(42)
	)
	now := time.Now()
	roles := []RoleInput{
		{
			ID: guildID,
			Permissions: bitfield.PermissionViewChannel |
				bitfield.PermissionSendMessages |
				bitfield.PermissionSendMessagesInThreads |
				bitfield.PermissionReadMessageHistory |
				bitfield.PermissionEmbedLinks |
				bitfield.PermissionAttachFiles |
				bitfield.PermissionMentionEveryone |
				bitfield.PermissionSendTTSMessages,
		},
	}

	// Denying SendMessages while allowing SendMessagesInThreads preserves send-dependent permissions.
	canSendInThread := ComputeThreadPermissions(guildID, ownerID, roles, MemberInput{UserID: userID}, []OverwriteInput{
		{ID: guildID, Type: OverwriteTypeRole, Deny: bitfield.PermissionSendMessages},
	}, now)
	sendDependent := bitfield.PermissionEmbedLinks |
		bitfield.PermissionAttachFiles |
		bitfield.PermissionMentionEveryone |
		bitfield.PermissionSendTTSMessages
	if !canSendInThread.HasRaw(sendDependent) {
		t.Fatalf("thread with SendMessagesInThreads stripped send-dependent perms: %v", canSendInThread.Names())
	}

	// Denying SendMessagesInThreads strips send-dependent permissions in threads even if SendMessages is set.
	cannotSendInThread := ComputeThreadPermissions(guildID, ownerID, roles, MemberInput{UserID: userID}, []OverwriteInput{
		{ID: guildID, Type: OverwriteTypeRole, Deny: bitfield.PermissionSendMessagesInThreads},
	}, now)
	if cannotSendInThread&(sendDependent) != 0 {
		t.Fatalf("thread without SendMessagesInThreads kept send-dependent perms: %v", cannotSendInThread.Names())
	}

	// Denying ViewChannel still clears everything.
	noView := ComputeThreadPermissions(guildID, ownerID, roles, MemberInput{UserID: userID}, []OverwriteInput{
		{ID: guildID, Type: OverwriteTypeRole, Deny: bitfield.PermissionViewChannel},
	}, now)
	if noView != 0 {
		t.Fatalf("expected 0 when ViewChannel denied in thread, got %v", noView.Names())
	}

	// Active timeout still masks thread permissions.
	until := now.Add(time.Minute)
	timedOut := ComputeThreadPermissions(guildID, ownerID, roles, MemberInput{
		UserID:                     userID,
		CommunicationDisabledUntil: &until,
	}, nil, now)
	if timedOut != (bitfield.PermissionViewChannel | bitfield.PermissionReadMessageHistory) {
		t.Fatalf("timed out thread permissions = %v", timedOut.Names())
	}
}
