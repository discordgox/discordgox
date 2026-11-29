// Package formatters provides Discord markdown formatting, mentions, timestamps,
// escaping utilities, and standard Discord embed/accent color constants.
package formatters

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/discordgox/discord.go/snowflake"
)

// TimestampStyle controls how Discord renders a formatted Unix timestamp.
type TimestampStyle string

const (
	TimestampShortTime     TimestampStyle = "t" // e.g. 16:20
	TimestampLongTime      TimestampStyle = "T" // e.g. 16:20:30
	TimestampShortDate     TimestampStyle = "d" // e.g. 20/04/2021
	TimestampLongDate      TimestampStyle = "D" // e.g. 20 April 2021
	TimestampShortDateTime TimestampStyle = "f" // e.g. 20 April 2021 16:20
	TimestampLongDateTime  TimestampStyle = "F" // e.g. Tuesday, 20 April 2021 16:20
	TimestampRelative      TimestampStyle = "R" // e.g. 2 months ago
)

// Bold wraps content in Discord bold markdown (**content**).
func Bold(content string) string { return "**" + content + "**" }

// Italic wraps content in Discord italic markdown (_content_).
func Italic(content string) string { return "_" + content + "_" }

// Underline wraps content in Discord underline markdown (__content__).
func Underline(content string) string { return "__" + content + "__" }

// Strikethrough wraps content in Discord strikethrough markdown (~~content~~).
func Strikethrough(content string) string { return "~~" + content + "~~" }

// Spoiler wraps content in Discord spoiler tags (||content||).
func Spoiler(content string) string { return "||" + content + "||" }

// InlineCode wraps content in backticks (`content`).
func InlineCode(content string) string { return "`" + content + "`" }

// BlockQuote formats content as a full-message Discord block quote (>>> content).
func BlockQuote(content string) string { return ">>> " + content }

// Subtext formats content as a Discord subtext line (-# content).
func Subtext(content string) string { return "-# " + content }

// HideLinkEmbed wraps url in angle brackets (<url>) to suppress link previews.
func HideLinkEmbed(url string) string { return "<" + url + ">" }

// CodeBlock wraps content in a fenced Discord markdown code block with an optional language.
func CodeBlock(lang, content string) string {
	if lang == "" {
		return "```\n" + content + "\n```"
	}
	return "```" + lang + "\n" + content + "\n```"
}

// Quote formats content as a multi-line Discord block quote (`> ` prefixed per line).
func Quote(content string) string {
	lines := strings.Split(content, "\n")
	for i, line := range lines {
		lines[i] = "> " + line
	}
	return strings.Join(lines, "\n")
}

// Heading formats content as a level 1..3 Discord markdown heading. Levels outside 1..3 clamp to [1, 3].
func Heading(content string, level int) string {
	if level < 1 {
		level = 1
	} else if level > 3 {
		level = 3
	}
	return strings.Repeat("#", level) + " " + content
}

// Hyperlink formats a masked markdown link `[content](url)` with an optional hover title.
func Hyperlink(content, url string, title ...string) string {
	if len(title) > 0 && title[0] != "" {
		escapedTitle := strings.ReplaceAll(title[0], `"`, `\"`)
		return fmt.Sprintf(`[%s](%s "%s")`, content, url, escapedTitle)
	}
	return fmt.Sprintf("[%s](%s)", content, url)
}

// UserMention formats id as a Discord user mention (<@id>).
func UserMention(id snowflake.ID) string { return id.UserMention() }

// ChannelMention formats id as a Discord channel mention (<#id>).
func ChannelMention(id snowflake.ID) string { return id.ChannelMention() }

// RoleMention formats id as a Discord role mention (<@&id>).
func RoleMention(id snowflake.ID) string { return id.RoleMention() }

// SlashCommandMention formats a clickable slash command mention (</name:id>).
func SlashCommandMention(name string, id snowflake.ID) string {
	return "</" + name + ":" + id.String() + ">"
}

// CustomEmoji formats a static (<:name:id>) or animated (<a:name:id>) custom emoji string.
func CustomEmoji(name string, id snowflake.ID, animated bool) string {
	if animated {
		return "<a:" + name + ":" + id.String() + ">"
	}
	return "<:" + name + ":" + id.String() + ">"
}

// Timestamp formats t as a Discord dynamic timestamp (<t:unix:style>).
// If style is empty, Discord's default formatting (<t:unix>) is emitted.
func Timestamp(t time.Time, style TimestampStyle) string {
	unix := strconv.FormatInt(t.Unix(), 10)
	if style == "" {
		return "<t:" + unix + ">"
	}
	return "<t:" + unix + ":" + string(style) + ">"
}

// MessageURL builds a jump link to a Discord message. If guildID is 0, "@me" (DM) is used.
func MessageURL(guildID, channelID, messageID snowflake.ID) string {
	guildSegment := "@me"
	if guildID != 0 {
		guildSegment = guildID.String()
	}
	return "https://discord.com/channels/" + guildSegment + "/" + channelID.String() + "/" + messageID.String()
}
