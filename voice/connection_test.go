package voice

import (
	"testing"

	"github.com/discordgox/discordgox/snowflake"
)

func TestReadULEB128RejectsTenthByteOverflow(t *testing.T) {
	src := []byte{0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0x02}
	if _, _, err := ReadULEB128(src); err == nil {
		t.Fatal("expected overflow error for 10th byte > 1")
	}
	ok := []byte{0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0x01}
	v, n, err := ReadULEB128(ok)
	if err != nil || n != 10 || v != ^uint64(0) {
		t.Fatalf("max uint64 decode = (%d, %d, %v)", v, n, err)
	}
}

func TestBuildVoiceWSURLRejectsInsecureRemote(t *testing.T) {
	if _, err := buildVoiceWSURL("ws://example.com:443"); err == nil {
		t.Fatal("expected ws:// to a remote host to be rejected")
	}
	if _, err := buildVoiceWSURL("ws://127.0.0.1:8080"); err != nil {
		t.Fatalf("loopback ws:// should be allowed: %v", err)
	}
	if _, err := buildVoiceWSURL("voice.example.com:443"); err != nil {
		t.Fatalf("bare host should default to wss: %v", err)
	}
}

func TestRecognizedRosterLinearScale(t *testing.T) {
	connected := make([]snowflake.ID, 0, 10_005)
	for i := 1; i <= 10_000; i++ {
		connected = append(connected, snowflake.ID(i))
	}
	// Inject duplicates, zero IDs, and self ID.
	connected = append(connected, 0, 1, 500, 10_000, 42)
	const selfID snowflake.ID = 99_999

	roster := recognizedRoster(connected, selfID)
	if len(roster) != 10_001 {
		t.Fatalf("len(roster) = %d, want 10001", len(roster))
	}
	seen := make(map[snowflake.ID]bool, len(roster))
	for _, id := range roster {
		if id == 0 {
			t.Fatal("roster must not include ID 0")
		}
		if seen[id] {
			t.Fatalf("duplicate ID %d in roster", id)
		}
		seen[id] = true
	}
	if !seen[selfID] {
		t.Fatalf("expected selfID %d in roster", selfID)
	}
}
