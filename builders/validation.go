// Package builders constructs and validates Discord API v10 request payloads
// for embeds, commands, components, modals, polls, channels, roles, scheduled events,
// AutoMod rules, presence updates, and messages.
package builders

import (
	"fmt"
	"net/url"
	"regexp"
	"strings"
	"unicode/utf8"
)

// ValidationError describes a single Discord API limit or constraint violation.
type ValidationError struct {
	Builder string
	Field   string
	Message string
}

// Error formats the validation error with builder and field context.
func (e ValidationError) Error() string {
	if e.Field == "" {
		return fmt.Sprintf("%s: %s", e.Builder, e.Message)
	}
	return fmt.Sprintf("%s.%s: %s", e.Builder, e.Field, e.Message)
}

// ValidationErrors collects one or more ValidationError violations.
type ValidationErrors []ValidationError

// Error formats all collected validation errors into a single message.
func (errs ValidationErrors) Error() string {
	if len(errs) == 0 {
		return ""
	}
	if len(errs) == 1 {
		return errs[0].Error()
	}
	var b strings.Builder
	fmt.Fprintf(&b, "%d validation errors:", len(errs))
	for _, err := range errs {
		b.WriteString("\n  - ")
		b.WriteString(err.Error())
	}
	return b.String()
}

func (errs ValidationErrors) asErr() error {
	if len(errs) == 0 {
		return nil
	}
	return errs
}

var slashCommandNameRe = regexp.MustCompile(`^[\p{Ll}\p{Lm}\p{Lo}\p{N}_-]+$`)

func runeLen(s string) int {
	return utf8.RuneCountInString(s)
}

func isValidHTTPURL(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil {
		return false
	}
	return (u.Scheme == "http" || u.Scheme == "https") && u.Host != ""
}

func isValidHTTPOrAttachmentURL(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil {
		return false
	}
	switch u.Scheme {
	case "http", "https":
		return u.Host != ""
	case "attachment":
		return u.Host != "" || strings.TrimPrefix(u.Path, "/") != ""
	default:
		return false
	}
}

func isValidAttachmentOnlyURL(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil {
		return false
	}
	return u.Scheme == "attachment" && (u.Host != "" || strings.TrimPrefix(u.Path, "/") != "")
}

func isValidButtonURL(raw string) bool {
	if runeLen(raw) > 512 {
		return false
	}
	u, err := url.Parse(raw)
	if err != nil {
		return false
	}
	switch u.Scheme {
	case "http", "https", "discord":
		return u.Host != "" || u.Path != ""
	default:
		return false
	}
}
