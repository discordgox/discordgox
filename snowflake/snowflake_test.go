package snowflake

import (
	jsonv1 "encoding/json"
	jsonv2 "encoding/json/v2"
	"testing"
	"time"
)

func TestSnowflakeKnownID(t *testing.T) {
	const raw = "175928847299117063"
	id, err := Parse(raw)
	if err != nil {
		t.Fatalf("Parse(%q) unexpected error: %v", raw, err)
	}
	if id != 175928847299117063 {
		t.Fatalf("got %d, want 175928847299117063", id)
	}
	if !id.Valid() || id.IsZero() {
		t.Fatalf("expected valid non-zero ID")
	}

	wantTime := time.Date(2016, 4, 30, 11, 18, 25, 796*int(time.Millisecond), time.UTC)
	if got := id.CreatedAt(); !got.Equal(wantTime) {
		t.Fatalf("CreatedAt() = %v, want %v", got, wantTime)
	}
	if got := id.WorkerID(); got != 1 {
		t.Fatalf("WorkerID() = %d, want 1", got)
	}
	if got := id.ProcessID(); got != 0 {
		t.Fatalf("ProcessID() = %d, want 0", got)
	}
	if got := id.Increment(); got != 7 {
		t.Fatalf("Increment() = %d, want 7", got)
	}
	if got := id.DefaultAvatarIndex(); got != int((uint64(id)>>22)%6) {
		t.Fatalf("unexpected DefaultAvatarIndex: %d", got)
	}
	if got := id.UserMention(); got != "<@175928847299117063>" {
		t.Fatalf("UserMention() = %q", got)
	}
	if got := id.ChannelMention(); got != "<#175928847299117063>" {
		t.Fatalf("ChannelMention() = %q", got)
	}
	if got := id.RoleMention(); got != "<@&175928847299117063>" {
		t.Fatalf("RoleMention() = %q", got)
	}
	if got := id.GuildAllChannelsID(); got != 175928847299117062 {
		t.Fatalf("GuildAllChannelsID() = %d", got)
	}
}

func TestSnowflakeFromTimeAndZero(t *testing.T) {
	before := time.UnixMilli(DiscordEpoch - 1000).UTC()
	if got := FromTime(before); got != 0 {
		t.Fatalf("FromTime(before epoch) = %d, want 0", got)
	}

	ts := time.Date(2026, 1, 2, 3, 4, 5, 123*int(time.Millisecond), time.UTC)
	id := FromTime(ts)
	if !id.CreatedAt().Equal(ts) {
		t.Fatalf("FromTime round-trip = %v, want %v", id.CreatedAt(), ts)
	}

	var zero ID
	if !zero.IsZero() || zero.Valid() {
		t.Fatalf("zero ID flags mismatch")
	}
	if zero.GuildAllChannelsID() != 0 {
		t.Fatalf("zero GuildAllChannelsID should stay 0")
	}
}

func TestSnowflakeParseErrors(t *testing.T) {
	badInputs := []string{"", "abc", "-1", " 123", "999999999999999999999999999"}
	for _, in := range badInputs {
		if _, err := Parse(in); err == nil {
			t.Errorf("Parse(%q) expected error, got nil", in)
		}
	}
}

func TestSnowflakeJSONAndMapKeys(t *testing.T) {
	type payload struct {
		ID      ID            `json:"id"`
		OptID   ID            `json:"opt_id,omitzero"`
		ByGuild map[ID]string `json:"by_guild,omitzero"`
	}

	in := payload{
		ID: 175928847299117063,
		ByGuild: map[ID]string{
			80351110224678912: "main",
		},
	}

	b2, err := jsonv2.Marshal(in)
	if err != nil {
		t.Fatalf("jsonv2.Marshal error: %v", err)
	}
	want := `{"id":"175928847299117063","by_guild":{"80351110224678912":"main"}}`
	if string(b2) != want {
		t.Fatalf("jsonv2.Marshal = %s, want %s", b2, want)
	}

	var out2 payload
	if err := jsonv2.Unmarshal(b2, &out2); err != nil {
		t.Fatalf("jsonv2.Unmarshal error: %v", err)
	}
	if out2.ID != in.ID || out2.OptID != 0 || out2.ByGuild[80351110224678912] != "main" {
		t.Fatalf("jsonv2 round-trip mismatch: %+v", out2)
	}

	// Verify numeric and null decoding as well as encoding/json v1 compatibility.
	rawMixed := `{"id":175928847299117063,"opt_id":null,"by_guild":{"80351110224678912":"v1"}}`
	var out1 payload
	if err := jsonv1.Unmarshal([]byte(rawMixed), &out1); err != nil {
		t.Fatalf("jsonv1.Unmarshal error: %v", err)
	}
	if out1.ID != 175928847299117063 || out1.OptID != 0 || out1.ByGuild[80351110224678912] != "v1" {
		t.Fatalf("jsonv1 round-trip mismatch: %+v", out1)
	}

	b1, err := jsonv1.Marshal(in)
	if err != nil {
		t.Fatalf("jsonv1.Marshal error: %v", err)
	}
	if len(b1) == 0 {
		t.Fatal("jsonv1.Marshal returned empty bytes")
	}
}

func BenchmarkSnowflakeMarshalV2(b *testing.B) {
	type msg struct {
		ID        ID `json:"id"`
		ChannelID ID `json:"channel_id"`
		GuildID   ID `json:"guild_id,omitzero"`
	}
	m := msg{
		ID:        175928847299117063,
		ChannelID: 80351110224678912,
		GuildID:   999888777666555444,
	}
	b.ReportAllocs()
	for b.Loop() {
		_, err := jsonv2.Marshal(m)
		if err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkSnowflakeUnmarshalV2(b *testing.B) {
	type msg struct {
		ID        ID `json:"id"`
		ChannelID ID `json:"channel_id"`
		GuildID   ID `json:"guild_id,omitzero"`
	}
	raw := []byte(`{"id":"175928847299117063","channel_id":"80351110224678912","guild_id":"999888777666555444"}`)
	b.ReportAllocs()
	for b.Loop() {
		var m msg
		if err := jsonv2.Unmarshal(raw, &m); err != nil {
			b.Fatal(err)
		}
	}
}
