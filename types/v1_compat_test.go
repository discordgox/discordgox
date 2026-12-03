package types

import (
	jsonv1 "encoding/json"
	"encoding/json/jsontext"
	jsonv2 "encoding/json/v2"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/discordgox/discordgox/bitfield"
	"github.com/discordgox/discordgox/option"
	"github.com/discordgox/discordgox/snowflake"
)

func TestErrorCodeIsAndHelper(t *testing.T) {
	raw := []byte(`{"code":50013,"message":"Missing Permissions"}`)
	var apiErr APIError
	if err := jsonv1.Unmarshal(raw, &apiErr); err != nil {
		t.Fatalf("v1 unmarshal APIError: %v", err)
	}
	apiErr.HTTPStatus = 403

	wrapped := errors.Join(errors.New("operation failed"), &apiErr)

	if !errors.Is(wrapped, ErrCodeMissingPermissions) {
		t.Fatalf("expected errors.Is(wrapped, ErrCodeMissingPermissions) == true")
	}
	if errors.Is(wrapped, ErrCodeMissingAccess) {
		t.Fatalf("expected errors.Is(wrapped, ErrCodeMissingAccess) == false")
	}
	if !errors.Is(wrapped, &APIError{HTTPStatus: 403}) {
		t.Fatalf("expected errors.Is(wrapped, &APIError{HTTPStatus: 403}) == true")
	}
	if !errors.Is(wrapped, &APIError{Code: ErrCodeMissingPermissions, HTTPStatus: 403}) {
		t.Fatalf("expected errors.Is(wrapped, &APIError{Code: 50013, HTTPStatus: 403}) == true")
	}
	if errors.Is(wrapped, &APIError{HTTPStatus: 404}) {
		t.Fatalf("expected HTTPStatus 404 mismatch")
	}
	if !IsErrorCode(wrapped, ErrCodeUnknownMessage, ErrCodeMissingPermissions) {
		t.Fatalf("expected IsErrorCode to match ErrCodeMissingPermissions")
	}
	if IsErrorCode(errors.New("other error"), ErrCodeMissingPermissions) {
		t.Fatalf("expected non-APIError to return false in IsErrorCode")
	}
	if !strings.Contains(ErrCodeMissingPermissions.Error(), "50013") {
		t.Fatalf("ErrorCode.Error() = %q", ErrCodeMissingPermissions.Error())
	}
}

func TestJSONV1V2CrossCompatibilityCoreTypes(t *testing.T) {
	ts := time.Date(2026, 5, 10, 12, 30, 0, 0, time.UTC)

	msg := MessageData{
		ID:        snowflake.ID(1001),
		ChannelID: snowflake.ID(2002),
		GuildID:   option.Some(snowflake.ID(3003)),
		Content:   "hello v1/v2",
		Timestamp: ts,
		Flags:     option.Some(bitfield.MessageFlagIsComponentsV2),
		Embeds: []EmbedData{
			{
				Title:     "Black Embed",
				Color:     option.Some(0x000000),
				Timestamp: option.Some(ts),
				Fields: []EmbedFieldData{
					{Name: "F1", Value: "V1", Inline: option.Some(false)},
				},
			},
		},
		Components: []AnyComponent{
			{Value: &ContainerComponent{
				AccentColor: option.Some(0x000000),
				Components: []AnyComponent{
					{Value: &TextDisplayComponent{Content: "## Dual Compat"}},
					{Value: &ActionRowComponent{
						Components: []AnyComponent{
							{Value: &ButtonComponent{
								Style:    ButtonStylePrimary,
								Label:    "Click",
								CustomID: "btn:dual",
								Disabled: option.Some(false),
							}},
						},
					}},
				},
			}},
			{Value: &UnknownComponent{
				Type: 120,
				Raw:  jsontext.Value(`{"type":120,"experimental":true}`),
			}},
		},
		Poll: &PollData{
			Question:         PollMediaData{Text: "JSON engine?"},
			Answers:          []PollAnswerData{{AnswerID: 1, PollMedia: PollMediaData{Text: "v2"}}},
			AllowMultiselect: false,
			Duration:         option.Some(24),
		},
	}

	// Marshal with stdlib encoding/json (v1), unmarshal with encoding/json/v2.
	v1Bytes, err := jsonv1.Marshal(msg)
	if err != nil {
		t.Fatalf("json v1 Marshal MessageData: %v", err)
	}
	if !strings.Contains(string(v1Bytes), `"color":0`) {
		t.Fatalf("expected v1 marshal to preserve color:0, got %s", v1Bytes)
	}
	if !strings.Contains(string(v1Bytes), `"disabled":false`) {
		t.Fatalf("expected v1 marshal to preserve disabled:false, got %s", v1Bytes)
	}

	var decodedFromV1 MessageData
	if err := jsonv2.Unmarshal(v1Bytes, &decodedFromV1); err != nil {
		t.Fatalf("json v2 Unmarshal(v1Bytes): %v", err)
	}

	// Marshal with encoding/json/v2, unmarshal with stdlib encoding/json (v1).
	v2Bytes, err := jsonv2.Marshal(decodedFromV1)
	if err != nil {
		t.Fatalf("json v2 Marshal MessageData: %v", err)
	}
	var decodedFromV2 MessageData
	if err := jsonv1.Unmarshal(v2Bytes, &decodedFromV2); err != nil {
		t.Fatalf("json v1 Unmarshal(v2Bytes): %v", err)
	}

	if len(decodedFromV2.Components) != 2 {
		t.Fatalf("decoded components len = %d, want 2", len(decodedFromV2.Components))
	}
	if c, ok := decodedFromV2.Embeds[0].Color.Unwrap(); !ok || c != 0 {
		t.Fatalf("expected Embeds[0].Color Some(0), got %v, %v", c, ok)
	}
	unk, ok := decodedFromV2.Components[1].Value.(*UnknownComponent)
	if !ok || unk.Type != 120 || !strings.Contains(string(unk.Raw), "experimental") {
		t.Fatalf("expected UnknownComponent preservation, got %#v", decodedFromV2.Components[1].Value)
	}
}

func TestJSONV1V2InteractionAndDomainModels(t *testing.T) {
	ts := time.Date(2026, 6, 1, 10, 0, 0, 0, time.UTC)

	inter := InteractionData{
		ID:            snowflake.ID(555),
		ApplicationID: snowflake.ID(666),
		Type:          InteractionTypeApplicationCommand,
		Token:         "tok",
		Version:       1,
		AppPermissions: option.Some(
			bitfield.PermissionAdministrator | bitfield.PermissionSendMessages,
		),
		AuthorizingIntegrationOwners: map[ApplicationIntegrationType]snowflake.ID{
			ApplicationIntegrationGuildInstall: snowflake.ID(777),
		},
		Data: &InteractionPayloadData{
			ID:   option.Some(snowflake.ID(888)),
			Name: "ban",
			Options: []InteractionOptionValue{
				{Name: "reason", Type: OptionTypeString, Value: jsontext.Value(`"spam"`)},
			},
			Resolved: &ResolvedData{
				Users: map[snowflake.ID]UserData{
					snowflake.ID(999): {ID: snowflake.ID(999), Username: "target", Discriminator: "0"},
				},
			},
		},
	}

	b1, err := jsonv1.Marshal(inter)
	if err != nil {
		t.Fatalf("v1 Marshal InteractionData: %v", err)
	}
	var interV2 InteractionData
	if err := jsonv2.Unmarshal(b1, &interV2); err != nil {
		t.Fatalf("v2 Unmarshal InteractionData: %v", err)
	}
	if interV2.AuthorizingIntegrationOwners[ApplicationIntegrationGuildInstall] != snowflake.ID(777) {
		t.Fatalf("unexpected AuthorizingIntegrationOwners: %#v", interV2.AuthorizingIntegrationOwners)
	}
	if !interV2.AppPermissions.ValueOr(0).HasRaw(bitfield.PermissionAdministrator) {
		t.Fatalf("expected PermissionAdministrator after v1->v2 round-trip")
	}

	// Verify tri-state Nullable Undefined vs Null vs Value in v1 and v2.
	ev := GuildScheduledEventData{
		ID:                 snowflake.ID(111),
		GuildID:            snowflake.ID(222),
		ChannelID:          option.Null[snowflake.ID](),
		Name:               "Launch Party",
		Description:        option.Undefined[string](),
		ScheduledStartTime: ts,
		PrivacyLevel:       ScheduledEventPrivacyGuildOnly,
		Status:             ScheduledEventStatusScheduled,
		EntityType:         ScheduledEventEntityVoice,
	}
	evJSON, err := jsonv1.Marshal(ev)
	if err != nil {
		t.Fatalf("v1 Marshal GuildScheduledEventData: %v", err)
	}
	if !strings.Contains(string(evJSON), `"channel_id":null`) {
		t.Fatalf("expected v1 to emit null for ChannelID, got %s", evJSON)
	}
	if strings.Contains(string(evJSON), `"description"`) {
		t.Fatalf("expected v1 to omit Undefined description via omitzero, got %s", evJSON)
	}

	var evOut GuildScheduledEventData
	if err := jsonv2.Unmarshal(evJSON, &evOut); err != nil {
		t.Fatalf("v2 Unmarshal GuildScheduledEventData: %v", err)
	}
	if !evOut.ChannelID.IsNull() || !evOut.Description.IsUndefined() {
		t.Fatalf("unexpected Nullable states after round-trip: channel_id=%+v, desc=%+v", evOut.ChannelID, evOut.Description)
	}

	// Verify AuditLogData, AutoModRuleData, EntitlementData, PresenceUpdateData under both engines.
	audit := AuditLogData{
		AuditLogEntries: []AuditLogEntryData{
			{
				ID:         snowflake.ID(1),
				TargetID:   option.Value("2"),
				UserID:     option.Value(snowflake.ID(3)),
				ActionType: AuditLogEventMemberBanAdd,
				Changes: []AuditLogChange{
					{Key: "name", OldValue: jsontext.Value(`"old"`), NewValue: jsontext.Value(`"new"`)},
				},
			},
		},
	}
	ab, err := jsonv1.Marshal(audit)
	if err != nil {
		t.Fatalf("v1 Marshal AuditLogData: %v", err)
	}
	var audit2 AuditLogData
	if err := jsonv2.Unmarshal(ab, &audit2); err != nil {
		t.Fatalf("v2 Unmarshal AuditLogData: %v", err)
	}
	if len(audit2.AuditLogEntries) != 1 || audit2.AuditLogEntries[0].Changes[0].Key != "name" {
		t.Fatalf("unexpected AuditLogData: %+v", audit2)
	}

	autoMod := AutoModRuleData{
		ID:          snowflake.ID(10),
		GuildID:     snowflake.ID(20),
		Name:        "No Spam",
		CreatorID:   snowflake.ID(30),
		EventType:   AutoModEventMessageSend,
		TriggerType: AutoModTriggerKeyword,
		TriggerMetadata: AutoModTriggerMetadata{
			KeywordFilter:     []string{"badword"},
			MentionTotalLimit: option.Some(5),
		},
		Actions: []AutoModActionData{
			{Type: AutoModActionBlockMessage, Metadata: &AutoModActionMetadata{CustomMessage: option.Some("Blocked")}},
		},
		Enabled: true,
	}
	amb, err := jsonv2.Marshal(autoMod)
	if err != nil {
		t.Fatalf("v2 Marshal AutoModRuleData: %v", err)
	}
	var autoMod1 AutoModRuleData
	if err := jsonv1.Unmarshal(amb, &autoMod1); err != nil {
		t.Fatalf("v1 Unmarshal AutoModRuleData: %v", err)
	}
	if autoMod1.Name != "No Spam" || autoMod1.Actions[0].Metadata.CustomMessage.ValueOr("") != "Blocked" {
		t.Fatalf("unexpected AutoModRuleData: %+v", autoMod1)
	}

	ent := EntitlementData{
		ID:            snowflake.ID(44),
		SKUID:         snowflake.ID(45),
		ApplicationID: snowflake.ID(46),
		Type:          EntitlementTypeApplicationSubscription,
		Consumed:      option.Some(false),
	}
	eb, err := jsonv1.Marshal(ent)
	if err != nil {
		t.Fatalf("v1 Marshal EntitlementData: %v", err)
	}
	var ent2 EntitlementData
	if err := jsonv2.Unmarshal(eb, &ent2); err != nil {
		t.Fatalf("v2 Unmarshal EntitlementData: %v", err)
	}
	if v, ok := ent2.Consumed.Unwrap(); !ok || v {
		t.Fatalf("expected Consumed Some(false), got %v, %v", v, ok)
	}

	pres := PresenceUpdateData{
		User:    PresenceUserStub{ID: snowflake.ID(99)},
		GuildID: snowflake.ID(100),
		Status:  PresenceStatusDND,
		Activities: []ActivityData{
			{
				Name:          "Discord.go",
				Type:          ActivityTypePlaying,
				ApplicationID: option.Some(snowflake.ID(101)),
				CreatedAt:     option.Some(int64(1700000000000)),
			},
		},
		ClientStatus: ClientStatusData{Desktop: option.Some(PresenceStatusDND)},
	}
	pb, err := jsonv1.Marshal(pres)
	if err != nil {
		t.Fatalf("v1 Marshal PresenceUpdateData: %v", err)
	}
	var pres2 PresenceUpdateData
	if err := jsonv2.Unmarshal(pb, &pres2); err != nil {
		t.Fatalf("v2 Unmarshal PresenceUpdateData: %v", err)
	}
	if pres2.Status != PresenceStatusDND || pres2.Activities[0].CreatedTime().UnixMilli() != 1700000000000 {
		t.Fatalf("unexpected PresenceUpdateData: %+v", pres2)
	}

	// Verify integer nonce decodes cleanly under stdlib encoding/json v1 as well.
	rawIntNonce := []byte(`{"id":"10","channel_id":"20","content":"ok","timestamp":"2026-01-01T00:00:00Z","nonce":98765432109876543}`)
	var msgV1 MessageData
	if err := jsonv1.Unmarshal(rawIntNonce, &msgV1); err != nil {
		t.Fatalf("v1 Unmarshal integer nonce: %v", err)
	}
	if v, ok := msgV1.Nonce.Get(); !ok || v != "98765432109876543" {
		t.Fatalf("v1 integer nonce = (%q, %v), want (98765432109876543, true)", v, ok)
	}
	bNonce, err := jsonv1.Marshal(msgV1)
	if err != nil || !strings.Contains(string(bNonce), `"nonce":"98765432109876543"`) {
		t.Fatalf("v1 Marshal integer nonce = (%s, %v)", bNonce, err)
	}
}

func TestActivityPartySizeV1AndV2(t *testing.T) {
	cases := []struct {
		name string
		raw  string
		want []int
	}{
		{name: "empty", raw: `{"size":[]}`, want: []int{}},
		{name: "single", raw: `{"size":[1]}`, want: []int{1}},
		{name: "pair", raw: `{"size":[1,4]}`, want: []int{1, 4}},
	}
	for _, tc := range cases {
		var p1, p2 ActivityParty
		if err := jsonv1.Unmarshal([]byte(tc.raw), &p1); err != nil {
			t.Fatalf("%s jsonv1.Unmarshal: %v", tc.name, err)
		}
		if err := jsonv2.Unmarshal([]byte(tc.raw), &p2); err != nil {
			t.Fatalf("%s jsonv2.Unmarshal: %v", tc.name, err)
		}
		if !slices.Equal(p1.Size, tc.want) || !slices.Equal(p2.Size, tc.want) {
			t.Fatalf("%s size mismatch: v1=%v v2=%v want=%v", tc.name, p1.Size, p2.Size, tc.want)
		}
	}

	orig := ActivityParty{ID: option.Some("party-1"), Size: []int{1, 4}}
	b1, err := jsonv1.Marshal(orig)
	if err != nil {
		t.Fatalf("jsonv1.Marshal: %v", err)
	}
	b2, err := jsonv2.Marshal(orig)
	if err != nil {
		t.Fatalf("jsonv2.Marshal: %v", err)
	}
	if string(b1) != string(b2) {
		t.Fatalf("party marshal mismatch: v1=%s v2=%s", b1, b2)
	}
}

func TestInteractionDataEntitlementsAndAttachmentSizeLimitV1AndV2(t *testing.T) {
	in := InteractionData{
		ID:            1,
		ApplicationID: 2,
		Type:          InteractionTypeApplicationCommand,
		Token:         "tok",
		Version:       1,
		Entitlements: []EntitlementData{
			{
				ID:            10,
				SKUID:         20,
				ApplicationID: 2,
				Type:          EntitlementTypePurchase,
			},
		},
		AttachmentSizeLimit: option.Some(25 << 20),
	}

	b1, err := jsonv1.Marshal(in)
	if err != nil {
		t.Fatalf("jsonv1.Marshal InteractionData: %v", err)
	}
	b2, err := jsonv2.Marshal(in)
	if err != nil {
		t.Fatalf("jsonv2.Marshal InteractionData: %v", err)
	}

	var out1, out2 InteractionData
	if err := jsonv1.Unmarshal(b1, &out1); err != nil {
		t.Fatalf("jsonv1.Unmarshal InteractionData: %v", err)
	}
	if err := jsonv2.Unmarshal(b2, &out2); err != nil {
		t.Fatalf("jsonv2.Unmarshal InteractionData: %v", err)
	}
	if len(out1.Entitlements) != 1 || out1.Entitlements[0].ID != 10 || out1.AttachmentSizeLimit.ValueOr(0) != 25<<20 {
		t.Fatalf("jsonv1 InteractionData mismatch: %+v", out1)
	}
	if len(out2.Entitlements) != 1 || out2.Entitlements[0].ID != 10 || out2.AttachmentSizeLimit.ValueOr(0) != 25<<20 {
		t.Fatalf("jsonv2 InteractionData mismatch: %+v", out2)
	}

	// Verify omitzero omits Entitlements and AttachmentSizeLimit when unset.
	minimal := InteractionData{ID: 1, ApplicationID: 2, Type: InteractionTypePing, Token: "t", Version: 1}
	mb, err := jsonv2.Marshal(minimal)
	if err != nil {
		t.Fatalf("jsonv2.Marshal minimal: %v", err)
	}
	if strings.Contains(string(mb), "entitlements") || strings.Contains(string(mb), "attachment_size_limit") {
		t.Fatalf("expected unset fields omitted via omitzero, got %s", mb)
	}
}

func TestRoleTagsPresenceHelpersAndJSONV1AndV2(t *testing.T) {
	var nilTags *RoleTags
	if nilTags.IsPremiumSubscriber() || nilTags.IsAvailableForPurchase() || nilTags.IsGuildConnections() {
		t.Fatal("nil *RoleTags helpers must return false")
	}

	empty := RoleTags{}
	if empty.IsPremiumSubscriber() || empty.IsAvailableForPurchase() || empty.IsGuildConnections() {
		t.Fatal("empty RoleTags helpers must return false")
	}

	explicitFalse := RoleTags{
		PremiumSubscriber:    option.Value(false),
		AvailableForPurchase: option.Value(false),
		GuildConnections:     option.Value(false),
	}
	if explicitFalse.IsPremiumSubscriber() || explicitFalse.IsAvailableForPurchase() || explicitFalse.IsGuildConnections() {
		t.Fatal("explicit Value(false) RoleTags helpers must return false")
	}

	explicitTrue := RoleTags{
		PremiumSubscriber:    option.Value(true),
		AvailableForPurchase: option.Value(true),
		GuildConnections:     option.Value(true),
	}
	if !explicitTrue.IsPremiumSubscriber() || !explicitTrue.IsAvailableForPurchase() || !explicitTrue.IsGuildConnections() {
		t.Fatal("explicit Value(true) RoleTags helpers must return true")
	}

	raw := []byte(`{"premium_subscriber":null,"available_for_purchase":null,"guild_connections":null}`)
	var t1, t2 RoleTags
	if err := jsonv1.Unmarshal(raw, &t1); err != nil {
		t.Fatalf("jsonv1.Unmarshal RoleTags: %v", err)
	}
	if err := jsonv2.Unmarshal(raw, &t2); err != nil {
		t.Fatalf("jsonv2.Unmarshal RoleTags: %v", err)
	}
	for name, tags := range map[string]*RoleTags{"v1": &t1, "v2": &t2} {
		if !tags.IsPremiumSubscriber() || !tags.IsAvailableForPurchase() || !tags.IsGuildConnections() {
			t.Fatalf("%s null-presence RoleTags helpers returned false: %+v", name, tags)
		}
	}
}
