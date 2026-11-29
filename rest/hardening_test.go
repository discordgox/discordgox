package rest

import (
	"strings"
	"testing"
	"time"
)

func TestRedactURLHidesWebhookAndInteractionTokens(t *testing.T) {
	for _, in := range []string{
		"https://discord.com/api/v10/webhooks/123/secrettoken/messages/@original",
		"https://discord.com/api/v10/interactions/123/secrettoken/callback",
	} {
		if out := redactURL(in); strings.Contains(out, "secrettoken") {
			t.Fatalf("redactURL(%q) = %q leaks token", in, out)
		}
	}
}

func TestParseSecondsHeaderIsBounded(t *testing.T) {
	if d := parseSecondsHeader("999999999"); d != maxParsedRetryAfter {
		t.Fatalf("parseSecondsHeader capped = %v, want %v", d, maxParsedRetryAfter)
	}
	if d := parseSecondsHeader("1.5"); d != 1500*time.Millisecond {
		t.Fatalf("parseSecondsHeader(1.5) = %v", d)
	}
	if d := parseSecondsHeader("NaN"); d != 0 {
		t.Fatalf("parseSecondsHeader(NaN) = %v", d)
	}
}

func TestEscapePathSegmentBlocksDotSegments(t *testing.T) {
	for _, in := range []string{".", ".."} {
		if out := escapePathSegment(in); out == in {
			t.Fatalf("escapePathSegment(%q) not escaped", in)
		}
	}
}

func TestGlobalBucketsPartitionedPerAuth(t *testing.T) {
	r := NewRateLimiter(1, 0)
	r.setGlobalReset("a", time.Now().Add(time.Hour))
	if gb := r.getGlobalBucket("b"); gb.remaining != 1 {
		t.Fatalf("auth partition b affected by partition a: remaining=%d", gb.remaining)
	}
}
