package rest_test

import (
	"testing"

	"github.com/discordgox/discord.go/rest"
)

func FuzzParseRoute(f *testing.F) {
	f.Add("GET", "/channels/123456789012345678/messages/987654321098765432")
	f.Add("DELETE", "/channels/123456789012345678/messages/1")
	f.Add("POST", "/webhooks/123456789012345678/super-secret-token/messages/999?wait=true")
	f.Add("POST", "/interactions/123456789012345678/tok123/callback")
	f.Add("PUT", "/channels/123456789012345678/messages/999/reactions/%F0%9F%91%8D/@me")
	f.Add("GET", "/invites/discord-developers")
	f.Add("GET", "/guilds/templates/abc123")
	f.Add("", "")
	f.Add("PATCH", "///guilds//channels/")

	f.Fuzz(func(t *testing.T, method, rawPath string) {
		rt := rest.ParseRoute(method, rawPath)
		if rt.Method == "" {
			t.Fatalf("ParseRoute(%q, %q) returned empty Method", method, rawPath)
		}
		if rt.BucketRoute == "" {
			t.Fatalf("ParseRoute(%q, %q) returned empty BucketRoute", method, rawPath)
		}
	})
}
