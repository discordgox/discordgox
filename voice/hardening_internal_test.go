package voice

import "testing"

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
