package router_test

import (
	"crypto/ed25519"
	"encoding/hex"
	"testing"

	"github.com/discordgox/discord.go/router"
)

func FuzzPatternCompileAndMatch(f *testing.F) {
	f.Add("ticket:close:{id}", "ticket:close:123456789")
	f.Add("tickets/:guild/:id/claim", "tickets/111/222/claim")
	f.Add("role:{rest...}", "role:admin:mod:helper")
	f.Add("files/*", "files/a/b/c.txt")
	f.Add("exact:button", "exact:button")
	f.Add("", "")
	f.Add("::", ":")
	f.Add("{unclosed", "anything")
	f.Add("/{}/{}", "//")

	f.Fuzz(func(t *testing.T, pattern, input string) {
		pat, err := router.CompilePattern(pattern)
		if err != nil {
			if pat != nil {
				t.Fatalf("CompilePattern(%q) returned non-nil pattern alongside error %v", pattern, err)
			}
			return
		}

		m := router.NewMatcher[int]()
		if err := m.Add(pattern, 42); err != nil {
			return
		}
		h, params, ok := m.Match(input)
		if ok && h != 42 {
			t.Fatalf("matched wrong handler value: %d", h)
		}
		for _, p := range params {
			_ = params.Value(p.Key)
			_, _ = params.Snowflake(p.Key)
		}
	})
}

func FuzzVerifySignature(f *testing.F) {
	seedPub := make([]byte, ed25519.PublicKeySize)
	seedPriv := ed25519.NewKeyFromSeed(make([]byte, ed25519.SeedSize))
	copy(seedPub, seedPriv.Public().(ed25519.PublicKey))
	ts := "1700000000"
	body := []byte(`{"type":1}`)
	validSig := ed25519.Sign(seedPriv, append([]byte(ts), body...))

	f.Add(hex.EncodeToString(seedPub), ts, body, hex.EncodeToString(validSig))
	f.Add("deadbeef", "0", []byte(""), "00")
	f.Add("", "", []byte("{}"), "")

	f.Fuzz(func(t *testing.T, hexPub, timestamp string, payload []byte, hexSig string) {
		pub, err := router.ParsePublicKey(hexPub)
		if err != nil {
			return
		}
		_ = router.VerifySignature(pub, timestamp, payload, hexSig)
	})
}
