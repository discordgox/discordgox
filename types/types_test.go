package types

import (
	"encoding/json/jsontext"
	jsonv2 "encoding/json/v2"
	"strings"
	"testing"

	"github.com/discordgox/discord.go/bitfield"
	"github.com/discordgox/discord.go/option"
	"github.com/discordgox/discord.go/snowflake"
)

func TestEmbedDataBlackColorPreserved(t *testing.T) {
	embed := EmbedData{
		Title: "Pure Black",
		Color: option.Some(0x000000),
	}
	b, err := jsonv2.Marshal(embed)
	if err != nil {
		t.Fatalf("Marshal embed failed: %v", err)
	}
	if !strings.Contains(string(b), `"color":0`) {
		t.Fatalf("expected black color 0 to be serialized, got %s", b)
	}
}

func TestComponentsV2AndUnknownRoundTrip(t *testing.T) {
	msg := MessageData{
		ID:        1001,
		ChannelID: 2002,
		Flags:     option.Some(bitfield.MessageFlagIsComponentsV2),
		Components: []AnyComponent{
			{Value: &ContainerComponent{
				AccentColor: option.Some(0x000000),
				Components: []AnyComponent{
					{Value: &TextDisplayComponent{Content: "## Panel"}},
					{Value: &SectionComponent{
						Components: []AnyComponent{
							{Value: &TextDisplayComponent{Content: "Status: OK"}},
						},
						Accessory: AnyComponent{Value: &ThumbnailComponent{
							Media: UnfurledMediaItem{URL: "https://example.com/thumb.png"},
						}},
					}},
					{Value: &ActionRowComponent{
						Components: []AnyComponent{
							{Value: &ButtonComponent{
								Style:    ButtonStylePrimary,
								Label:    "Confirm",
								CustomID: "confirm",
								Disabled: option.Some(false),
							}},
						},
					}},
				},
			}},
			{Value: &UnknownComponent{
				Type: 99,
				Raw:  jsontext.Value(`{"type":99,"future_flag":true}`),
			}},
		},
	}

	b, err := jsonv2.Marshal(msg)
	if err != nil {
		t.Fatalf("Marshal MessageData failed: %v", err)
	}

	var decoded MessageData
	if err := jsonv2.Unmarshal(b, &decoded); err != nil {
		t.Fatalf("Unmarshal MessageData failed: %v", err)
	}

	if len(decoded.Components) != 2 {
		t.Fatalf("decoded component count = %d, want 2", len(decoded.Components))
	}

	container, ok := decoded.Components[0].Value.(*ContainerComponent)
	if !ok {
		t.Fatalf("expected *ContainerComponent, got %T", decoded.Components[0].Value)
	}
	if c, ok := container.AccentColor.Unwrap(); !ok || c != 0 {
		t.Fatalf("expected AccentColor Some(0), got %v, %v", c, ok)
	}

	section, ok := container.Components[1].Value.(*SectionComponent)
	if !ok {
		t.Fatalf("expected *SectionComponent, got %T", container.Components[1].Value)
	}
	if _, ok := section.Accessory.Value.(*ThumbnailComponent); !ok {
		t.Fatalf("expected *ThumbnailComponent accessory, got %T", section.Accessory.Value)
	}

	row, ok := container.Components[2].Value.(*ActionRowComponent)
	if !ok {
		t.Fatalf("expected *ActionRowComponent, got %T", container.Components[2].Value)
	}
	btn, ok := row.Components[0].Value.(*ButtonComponent)
	if !ok || btn.CustomID != "confirm" {
		t.Fatalf("unexpected button: %#v", row.Components[0].Value)
	}
	if d, ok := btn.Disabled.Unwrap(); !ok || d != false {
		t.Fatalf("expected Disabled Some(false), got %v, %v", d, ok)
	}

	unk, ok := decoded.Components[1].Value.(*UnknownComponent)
	if !ok || unk.Type != 99 || !strings.Contains(string(unk.Raw), `"future_flag":true`) {
		t.Fatalf("UnknownComponent did not round-trip: %#v", decoded.Components[1].Value)
	}
}

func TestResolvedDataSnowflakeKeys(t *testing.T) {
	raw := []byte(`{
		"users": {"123456": {"id": "123456", "username": "alice", "discriminator": "0", "global_name": "Alice"}},
		"roles": {"789": {"id": "789", "name": "Admin", "color": 0, "hoist": false, "position": 1, "permissions": "8", "managed": false, "mentionable": false, "flags": 0}}
	}`)
	var res ResolvedData
	if err := jsonv2.Unmarshal(raw, &res); err != nil {
		t.Fatalf("Unmarshal ResolvedData failed: %v", err)
	}
	u, ok := res.Users[snowflake.ID(123456)]
	if !ok || u.DisplayName() != "Alice" {
		t.Fatalf("unexpected resolved user: %+v, ok=%v", u, ok)
	}
	r, ok := res.Roles[snowflake.ID(789)]
	if !ok || !r.Permissions.HasRaw(bitfield.PermissionAdministrator) {
		t.Fatalf("unexpected resolved role: %+v, ok=%v", r, ok)
	}
}

func TestAPIErrorFlatten(t *testing.T) {
	raw := []byte(`{
		"code": 50035,
		"message": "Invalid Form Body",
		"errors": {
			"components": {
				"0": {
					"custom_id": {
						"_errors": [
							{"code": "STRING_TYPE_MAX", "message": "Must be 100 or fewer in length."}
						]
					}
				}
			}
		}
	}`)
	var apiErr APIError
	if err := jsonv2.Unmarshal(raw, &apiErr); err != nil {
		t.Fatalf("Unmarshal APIError failed: %v", err)
	}
	apiErr.HTTPStatus = 400
	msg := apiErr.Error()
	wantSub := "components[0].custom_id[STRING_TYPE_MAX]: Must be 100 or fewer in length."
	if !strings.Contains(msg, wantSub) {
		t.Fatalf("APIError.Error() = %q, expected substring %q", msg, wantSub)
	}
}

func TestGatewayCloseCodeCanReconnect(t *testing.T) {
	fatalCodes := []GatewayCloseCode{
		GatewayCloseAuthenticationFailed,
		GatewayCloseInvalidShard,
		GatewayCloseShardingRequired,
		GatewayCloseInvalidAPIVersion,
		GatewayCloseInvalidIntents,
		GatewayCloseDisallowedIntents,
	}
	for _, code := range fatalCodes {
		if code.CanReconnect() {
			t.Errorf("code %d should not allow reconnect", code)
		}
	}

	recoverable := []GatewayCloseCode{
		GatewayCloseUnknownError,
		GatewayCloseRateLimited,
		GatewayCloseSessionTimedOut,
		GatewayCloseInvalidSeq,
	}
	for _, code := range recoverable {
		if !code.CanReconnect() {
			t.Errorf("code %d should allow reconnect", code)
		}
	}
}

func TestMessageDataStringAndIntegerNonce(t *testing.T) {
	strPayload := []byte(`{"id":"1","channel_id":"2","content":"hi","timestamp":"2026-01-01T00:00:00Z","nonce":"abc-123"}`)
	var mStr MessageData
	if err := jsonv2.Unmarshal(strPayload, &mStr); err != nil {
		t.Fatalf("unmarshal string nonce: %v", err)
	}
	if v, ok := mStr.Nonce.Get(); !ok || v != "abc-123" {
		t.Fatalf("string nonce = (%q, %v), want (abc-123, true)", v, ok)
	}

	intPayload := []byte(`{"id":"1","channel_id":"2","content":"hi","timestamp":"2026-01-01T00:00:00Z","nonce":123456789012345678}`)
	var mInt MessageData
	if err := jsonv2.Unmarshal(intPayload, &mInt); err != nil {
		t.Fatalf("unmarshal integer nonce: %v", err)
	}
	if v, ok := mInt.Nonce.Get(); !ok || v != "123456789012345678" {
		t.Fatalf("integer nonce = (%q, %v), want (123456789012345678, true)", v, ok)
	}

	nullPayload := []byte(`{"id":"1","channel_id":"2","content":"hi","timestamp":"2026-01-01T00:00:00Z","nonce":null}`)
	var mNull MessageData
	if err := jsonv2.Unmarshal(nullPayload, &mNull); err != nil {
		t.Fatalf("unmarshal null nonce: %v", err)
	}
	if !mNull.Nonce.IsNull() {
		t.Fatalf("expected null nonce, got %+v", mNull.Nonce)
	}
}
