package formatters

import (
	"strings"
	"testing"
)

func TestEscapeCodeBlockLeavesNoFence(t *testing.T) {
	for _, in := range []string{"```", "````", "``````", "a ````` b"} {
		if out := EscapeCodeBlock(in); strings.Contains(out, "```") {
			t.Fatalf("EscapeCodeBlock(%q) = %q still contains a fence", in, out)
		}
	}
}

func TestEscapeMarkdownSingleLineQuote(t *testing.T) {
	if got := EscapeMarkdown("> quoted"); !strings.HasPrefix(got, `\>`) {
		t.Fatalf("EscapeMarkdown(\"> quoted\") = %q, want leading escaped >", got)
	}
}
