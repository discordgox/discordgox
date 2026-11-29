package formatters

import (
	"regexp"
	"strings"
)

var (
	headingLineRe      = regexp.MustCompile(`(?m)^(\s*)(#{1,3}\s+)`)
	subtextLineRe      = regexp.MustCompile(`(?m)^(\s*)(-#\s+)`)
	quoteLineRe        = regexp.MustCompile(`(?m)^(\s*)(>{1,3}\s+)`)
	bulletedListLineRe = regexp.MustCompile(`(?m)^(\s*)([*-])(\s+)`)
	numberedListLineRe = regexp.MustCompile(`(?m)^(\s*\d+)\.(\s+)`)
	maskedLinkRe       = regexp.MustCompile(`\[([^\]]+)\]\(([^)]+)\)`)

	markdownReplacer = strings.NewReplacer(
		`\`, `\\`,
		`*`, `\*`,
		`_`, `\_`,
		`~`, `\~`,
		"`", "\\`",
		`|`, `\|`,
	)
)

// EscapeCodeBlock prevents breaking out of fenced Discord code blocks by inserting
// a zero-width space after the first backtick of any triple-backtick sequence.
func EscapeCodeBlock(s string) string {
	for strings.Contains(s, "```") {
		s = strings.ReplaceAll(s, "```", "`\u200b``")
	}
	return s
}

// EscapeInlineCode escapes backticks in inline code spans using a zero-width space.
func EscapeInlineCode(s string) string {
	return strings.ReplaceAll(s, "`", "`\u200b")
}

// EscapeMarkdown escapes Discord-flavored markdown formatting characters and line prefixes
// so user-supplied text renders literally in messages.
func EscapeMarkdown(s string) string {
	s = markdownReplacer.Replace(s)
	s = headingLineRe.ReplaceAllString(s, `$1\$2`)
	s = subtextLineRe.ReplaceAllString(s, `$1\$2`)
	s = quoteLineRe.ReplaceAllString(s, `$1\$2`)
	s = bulletedListLineRe.ReplaceAllString(s, `$1\$2$3`)
	s = numberedListLineRe.ReplaceAllString(s, `$1\.$2`)
	s = maskedLinkRe.ReplaceAllString(s, `\[$1]($2)`)
	return s
}
