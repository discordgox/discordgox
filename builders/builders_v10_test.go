package builders

import (
	"encoding/json"
	jsonv2 "encoding/json/v2"
	"strings"
	"testing"
	"time"

	"github.com/discordgox/discordgox/bitfield"
	"github.com/discordgox/discordgox/snowflake"
	"github.com/discordgox/discordgox/types"
)

func TestEmbedFrom(t *testing.T) {
	orig := types.EmbedData{
		Title: "Base",
		Color: NewEmbed().SetColor(0x000000).Data().Color,
		Fields: []types.EmbedFieldData{
			{Name: "A", Value: "1"},
		},
	}
	eb := EmbedFrom(orig).SetTitle("Updated").AddField("B", "2", true)
	built, err := eb.Build()
	if err != nil {
		t.Fatalf("Build error: %v", err)
	}
	if orig.Title != "Base" || len(orig.Fields) != 1 {
		t.Fatalf("EmbedFrom mutated original snapshot: %+v", orig)
	}
	if built.Title != "Updated" || len(built.Fields) != 2 {
		t.Fatalf("unexpected built embed: %+v", built)
	}
}

func TestChannelBuilderCreateModifyAndValidation(t *testing.T) {
	chParams, err := NewChannel("general-chat", types.ChannelTypeGuildText).
		SetTopic("Welcome").
		SetPosition(0).
		SetSlowmode(0).
		SetNSFW(false).
		AddRoleOverwrite(snowflake.ID(1), bitfield.PermissionViewChannel, 0).
		BuildCreate()
	if err != nil {
		t.Fatalf("BuildCreate error: %v", err)
	}

	raw, err := jsonv2.Marshal(chParams)
	if err != nil {
		t.Fatalf("json/v2 marshal error: %v", err)
	}
	s := string(raw)
	for _, want := range []string{`"name":"general-chat"`, `"position":0`, `"rate_limit_per_user":0`, `"nsfw":false`, `"permission_overwrites":[`} {
		if !strings.Contains(s, want) {
			t.Fatalf("expected %s in %s", want, s)
		}
	}

	patchParams, err := NewChannel("general-chat", types.ChannelTypeGuildText).
		ClearTopic().
		ClearParent().
		BuildModify()
	if err != nil {
		t.Fatalf("BuildModify error: %v", err)
	}
	rawPatch, err := json.Marshal(patchParams)
	if err != nil {
		t.Fatalf("json v1 marshal error: %v", err)
	}
	if !strings.Contains(string(rawPatch), `"topic":null`) || !strings.Contains(string(rawPatch), `"parent_id":null`) {
		t.Fatalf("expected null topic and parent_id in patch %s", rawPatch)
	}

	if _, err := NewChannel("", types.ChannelTypeGuildText).SetSlowmode(99999).BuildCreate(); err == nil {
		t.Fatal("expected validation error for empty channel name and invalid slowmode")
	}
}

func TestRoleBuilderZeroValuesAndHex(t *testing.T) {
	params, err := NewRole().
		SetName("Minimal").
		SetColor(0).
		SetPermissions(0).
		SetHoist(false).
		SetMentionable(false).
		Build()
	if err != nil {
		t.Fatalf("Build error: %v", err)
	}

	for _, marshal := range []func(any) ([]byte, error){json.Marshal, func(v any) ([]byte, error) { return jsonv2.Marshal(v) }} {
		raw, err := marshal(params)
		if err != nil {
			t.Fatalf("marshal error: %v", err)
		}
		s := string(raw)
		for _, want := range []string{`"name":"Minimal"`, `"color":0`, `"permissions":"0"`, `"hoist":false`, `"mentionable":false`} {
			if !strings.Contains(s, want) {
				t.Fatalf("missing %s in %s", want, s)
			}
		}
	}

	hexRole := NewRole().SetName("Blurple").MustSetHexColor("#5865F2")
	builtHex, err := hexRole.Build()
	if err != nil {
		t.Fatalf("Build hex role error: %v", err)
	}
	if c, _ := builtHex.Color.Get(); c != 0x5865F2 {
		t.Fatalf("Color = %#x, want 0x5865F2", c)
	}

	if _, err := NewRole().SetColor(0x1000000).Build(); err == nil {
		t.Fatal("expected out-of-range color validation error")
	}
}

func TestAutoModRuleBuilder(t *testing.T) {
	params, err := NewAutoModRule("Block Bad Words", types.AutoModEventMessageSend, types.AutoModTriggerKeyword).
		SetEnabled(false).
		AddKeywords("badword").
		AddBlockMessageAction("Blocked by AutoMod").
		AddSendAlertAction(snowflake.ID(777)).
		AddTimeoutAction(60).
		ExemptRoles(snowflake.ID(10)).
		ExemptChannels(snowflake.ID(20)).
		BuildCreate()
	if err != nil {
		t.Fatalf("BuildCreate error: %v", err)
	}

	raw, err := jsonv2.Marshal(params)
	if err != nil {
		t.Fatalf("jsonv2 marshal error: %v", err)
	}
	if !strings.Contains(string(raw), `"enabled":false`) {
		t.Fatalf("expected enabled:false in %s", raw)
	}

	// Alert without channel ID and >20 exempt roles should fail validation.
	roles := make([]snowflake.ID, 21)
	_, err = NewAutoModRule("Bad", types.AutoModEventMessageSend, types.AutoModTriggerSpam).
		AddSendAlertAction(0).
		ExemptRoles(roles...).
		BuildCreate()
	if err == nil {
		t.Fatal("expected validation failure for missing alert channel and >20 exempt roles")
	}

	// Timeout > 28 days should fail.
	_, err = NewAutoModRule("TooLong", types.AutoModEventMessageSend, types.AutoModTriggerKeyword).
		AddTimeoutAction(2419201).
		BuildCreate()
	if err == nil {
		t.Fatal("expected validation failure for >28d timeout")
	}
}

func TestScheduledEventBuilder(t *testing.T) {
	start := time.Now().Add(time.Hour).UTC()
	end := start.Add(2 * time.Hour)

	extParams, err := NewScheduledEvent("Launch Party", types.ScheduledEventEntityExternal, start).
		SetEndTime(end).
		SetLocation("https://discord.com").
		SetDescription("Release celebration").
		BuildCreate()
	if err != nil {
		t.Fatalf("BuildCreate external error: %v", err)
	}
	if extParams.EntityMetadata == nil {
		t.Fatal("expected EntityMetadata to be populated")
	}

	// External event missing end time/location should fail.
	if _, err := NewScheduledEvent("Invalid External", types.ScheduledEventEntityExternal, start).BuildCreate(); err == nil {
		t.Fatal("expected error for external event without location/end_time")
	}

	// Voice event missing channel should fail.
	if _, err := NewScheduledEvent("Invalid Voice", types.ScheduledEventEntityVoice, start).BuildCreate(); err == nil {
		t.Fatal("expected error for voice event without channel_id")
	}

	voiceParams, err := NewScheduledEvent("Office Hours", types.ScheduledEventEntityVoice, start).
		SetChannel(snowflake.ID(555)).
		BuildCreate()
	if err != nil {
		t.Fatalf("BuildCreate voice error: %v", err)
	}
	if cid, ok := voiceParams.ChannelID.Unwrap(); !ok || cid != 555 {
		t.Fatalf("ChannelID = %v (%v), want 555", cid, ok)
	}
}
