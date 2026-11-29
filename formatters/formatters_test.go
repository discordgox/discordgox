package formatters

import (
	"github.com/discordgox/discordgox/snowflake"
	"strings"
	"testing"
	"time"
)

func TestMarkdownAndMentions(t *testing.T) {
	if Bold("hi") != "**hi**" {
		t.Fatal("Bold failed")
	}
	if Italic("hi") != "_hi_" {
		t.Fatal("Italic failed")
	}
	if Underline("hi") != "__hi__" {
		t.Fatal("Underline failed")
	}
	if Strikethrough("hi") != "~~hi~~" {
		t.Fatal("Strikethrough failed")
	}
	if Spoiler("hi") != "||hi||" {
		t.Fatal("Spoiler failed")
	}
	if InlineCode("x") != "`x`" {
		t.Fatal("InlineCode failed")
	}
	if CodeBlock("go", "fmt.Println()") != "```go\nfmt.Println()\n```" {
		t.Fatal("CodeBlock(go) failed")
	}
	if CodeBlock("", "raw") != "```\nraw\n```" {
		t.Fatal("CodeBlock(empty) failed")
	}
	if Quote("a\nb") != "> a\n> b" {
		t.Fatal("Quote failed")
	}
	if BlockQuote("a\nb") != ">>> a\nb" {
		t.Fatal("BlockQuote failed")
	}
	if Heading("title", 2) != "## title" || Heading("x", 9) != "### x" || Heading("x", 0) != "# x" {
		t.Fatal("Heading failed")
	}
	if Subtext("note") != "-# note" {
		t.Fatal("Subtext failed")
	}
	if Hyperlink("docs", "https://example.com") != "[docs](https://example.com)" {
		t.Fatal("Hyperlink without title failed")
	}
	if Hyperlink("docs", "https://example.com", `my "title"`) != `[docs](https://example.com "my \"title\"")` {
		t.Fatal("Hyperlink with title failed")
	}
	if HideLinkEmbed("https://example.com") != "<https://example.com>" {
		t.Fatal("HideLinkEmbed failed")
	}

	const id snowflake.ID = 123456
	if UserMention(id) != "<@123456>" || ChannelMention(id) != "<#123456>" || RoleMention(id) != "<@&123456>" {
		t.Fatal("Mentions failed")
	}
	if SlashCommandMention("ping", id) != "</ping:123456>" {
		t.Fatal("SlashCommandMention failed")
	}
	if CustomEmoji("wave", id, false) != "<:wave:123456>" || CustomEmoji("wave", id, true) != "<a:wave:123456>" {
		t.Fatal("CustomEmoji failed")
	}

	ts := time.Unix(1700000000, 0).UTC()
	if Timestamp(ts, TimestampRelative) != "<t:1700000000:R>" || Timestamp(ts, "") != "<t:1700000000>" {
		t.Fatal("Timestamp failed")
	}

	if MessageURL(0, 10, 20) != "https://discord.com/channels/@me/10/20" {
		t.Fatal("DM MessageURL failed")
	}
	if MessageURL(1, 10, 20) != "https://discord.com/channels/1/10/20" {
		t.Fatal("Guild MessageURL failed")
	}
}

func TestEscapersAndColors(t *testing.T) {
	if EscapeCodeBlock("a ```b```") != "a `\u200b``b`\u200b``" {
		t.Fatalf("EscapeCodeBlock unexpected: %q", EscapeCodeBlock("a ```b```"))
	}
	if EscapeInlineCode("`x`") != "`\u200bx`\u200b" {
		t.Fatal("EscapeInlineCode failed")
	}
	esc := EscapeMarkdown("**bold** _it_ [link](https://a.com)\n# head\n> quote\n1. item")
	if esc == "**bold** _it_ [link](https://a.com)\n# head\n> quote\n1. item" {
		t.Fatal("EscapeMarkdown did not escape syntax")
	}

	for _, hex := range []string{"#5865F2", "0x5865f2", "5865F2"} {
		c, err := ParseHexColor(hex)
		if err != nil || c != ColorBlurple {
			t.Fatalf("ParseHexColor(%q) = %x, %v", hex, c, err)
		}
	}
	if _, err := ParseHexColor("#12345"); err == nil {
		t.Fatal("expected short hex error")
	}
	if _, err := ParseHexColor("#ZZZZZZ"); err == nil {
		t.Fatal("expected invalid hex error")
	}
}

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
