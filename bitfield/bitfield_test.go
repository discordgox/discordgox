package bitfield

import (
	jsonv1 "encoding/json"
	jsonv2 "encoding/json/v2"
	"slices"
	"testing"
)

func TestPermissionsBitField(t *testing.T) {
	p := PermissionSendMessages.Add(PermissionEmbedLinks, PermissionPinMessages, PermissionBypassSlowmode)
	if !p.Has(PermissionSendMessages | PermissionPinMessages) {
		t.Fatal("expected Has to match SendMessages and PinMessages")
	}
	if p.Has(PermissionManageMessages) {
		t.Fatal("did not expect ManageMessages")
	}

	missing := p.Missing(PermissionSendMessages | PermissionManageMessages | PermissionBypassSlowmode)
	if !slices.Equal(missing, []Permissions{PermissionManageMessages}) {
		t.Fatalf("Missing = %v, want [PermissionManageMessages]", missing)
	}

	// Administrator acts as wildcard for Has/Any/Missing, while HasRaw checks exact bits.
	admin := PermissionAdministrator
	if !admin.Has(PermissionBanMembers | PermissionBypassSlowmode) {
		t.Fatal("expected Administrator to satisfy Has")
	}
	if admin.HasRaw(PermissionBanMembers) {
		t.Fatal("HasRaw must not treat Administrator as wildcard")
	}
	if got := admin.Missing(PermissionBanMembers); got != nil {
		t.Fatalf("Administrator Missing = %v, want nil", got)
	}

	if got := p.Names(); !slices.Equal(got, []string{"SendMessages", "EmbedLinks", "PinMessages", "BypassSlowmode"}) {
		t.Fatalf("Names = %v", got)
	}

	// Verify PermissionsAll includes bit 52 (BypassSlowmode) and bit 49 (SendPolls).
	if !PermissionsAll.HasRaw(PermissionBypassSlowmode | PermissionSendPolls | PermissionUseExternalApps) {
		t.Fatal("PermissionsAll missing modern Discord permission bits")
	}
}

func TestPermissionsJSONCodec(t *testing.T) {
	type rolePayload struct {
		Permissions    Permissions `json:"permissions"`
		OptPermissions Permissions `json:"opt_permissions,omitzero"`
	}

	in := rolePayload{
		Permissions: PermissionSendPolls | PermissionPinMessages | PermissionBypassSlowmode,
	}

	b, err := jsonv2.Marshal(in)
	if err != nil {
		t.Fatalf("jsonv2.Marshal error: %v", err)
	}
	var out rolePayload
	if err := jsonv2.Unmarshal(b, &out); err != nil {
		t.Fatalf("jsonv2.Unmarshal error: %v", err)
	}
	if out.Permissions != in.Permissions || out.OptPermissions != 0 {
		t.Fatalf("round-trip mismatch: %+v", out)
	}

	// Decode numeric and null JSON values + v1 compatibility.
	var numOut rolePayload
	if err := jsonv1.Unmarshal([]byte(`{"permissions":8,"opt_permissions":null}`), &numOut); err != nil {
		t.Fatalf("jsonv1.Unmarshal error: %v", err)
	}
	if numOut.Permissions != PermissionAdministrator || numOut.OptPermissions != 0 {
		t.Fatalf("numeric/null decode mismatch: %+v", numOut)
	}
}

func TestIntentsAndFlags(t *testing.T) {
	if !IntentsNonPrivileged.Has(IntentGuildMessagePolls | IntentDirectMessagePolls) {
		t.Fatal("IntentsNonPrivileged must include Poll intents")
	}
	if IntentsNonPrivileged.IsPrivileged() {
		t.Fatal("IntentsNonPrivileged must not contain privileged intents")
	}
	if !IntentsAll.IsPrivileged() || !IntentsAll.Has(IntentMessageContent) {
		t.Fatal("IntentsAll must include privileged intents")
	}

	mf := MessageFlagIsComponentsV2.Add(MessageFlagEphemeral)
	if !mf.Has(MessageFlagIsComponentsV2 | MessageFlagEphemeral) {
		t.Fatal("MessageFlags Add/Has failed")
	}
	mf = mf.Remove(MessageFlagEphemeral)
	if mf.Has(MessageFlagEphemeral) || !mf.Has(MessageFlagIsComponentsV2) {
		t.Fatal("MessageFlags Remove failed")
	}
}

func TestPermissionsUnknownBits(t *testing.T) {
	const (
		unknownReserved Permissions = 1 << 47
		unknownFuture   Permissions = 1 << 53
	)

	have := PermissionSendMessages
	required := PermissionSendMessages | PermissionManageMessages | unknownReserved | unknownFuture
	missing := have.Missing(required)
	wantMissing := []Permissions{PermissionManageMessages, unknownReserved, unknownFuture}
	if !slices.Equal(missing, wantMissing) {
		t.Fatalf("Missing with unknown bits = %v, want %v", missing, wantMissing)
	}

	if got := (PermissionSendMessages | unknownFuture).Missing(unknownFuture); got != nil {
		t.Fatalf("Missing when unknown bit is present = %v, want nil", got)
	}
	if got := PermissionAdministrator.Missing(unknownFuture); got != nil {
		t.Fatalf("Admin Missing unknown bit = %v, want nil", got)
	}

	names := (PermissionSendMessages | unknownReserved | unknownFuture).Names()
	wantNames := []string{"SendMessages", "0x800000000000", "0x20000000000000"}
	if !slices.Equal(names, wantNames) {
		t.Fatalf("Names with unknown bits = %v, want %v", names, wantNames)
	}
}
