package discord_test

import (
	"strings"
	"testing"

	"github.com/discordgox/discordgox"
	"github.com/discordgox/discordgox/rest"
)

func TestVersionConsistency(t *testing.T) {
	if discord.Version != rest.Version {
		t.Fatalf("discord.Version = %q, want rest.Version (%q)", discord.Version, rest.Version)
	}
	if !strings.Contains(rest.DefaultUserAgent, discord.Version) {
		t.Fatalf("rest.DefaultUserAgent = %q, expected it to contain %q", rest.DefaultUserAgent, discord.Version)
	}
}
