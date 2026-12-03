package router

import (
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"sync"

	"github.com/discordgox/discordgox/snowflake"
)

// Param represents a captured path/custom_id parameter from a Pattern match.
type Param struct {
	Key   string
	Value string
}

// Params holds ordered parameters extracted from matching a custom_id or pattern.
type Params []Param

// Get returns the parameter value matching key and whether it was present.
func (p Params) Get(key string) (string, bool) {
	for i := range p {
		if p[i].Key == key {
			return p[i].Value, true
		}
	}
	return "", false
}

// Value returns the parameter value for key, or "" if absent.
func (p Params) Value(key string) string {
	v, _ := p.Get(key)
	return v
}

// Int parses the named parameter as a base-10 int64.
func (p Params) Int(key string) (int64, bool) {
	v, ok := p.Get(key)
	if !ok {
		return 0, false
	}
	n, err := strconv.ParseInt(v, 10, 64)
	if err != nil {
		return 0, false
	}
	return n, true
}

// Snowflake parses the named parameter as a Discord Snowflake ID.
func (p Params) Snowflake(key string) (snowflake.ID, bool) {
	v, ok := p.Get(key)
	if !ok {
		return 0, false
	}
	id, err := snowflake.Parse(v)
	if err != nil || id == 0 {
		return 0, false
	}
	return id, true
}

// Map converts Params into a string map copy.
func (p Params) Map() map[string]string {
	if len(p) == 0 {
		return nil
	}
	out := make(map[string]string, len(p))
	for _, item := range p {
		out[item.Key] = item.Value
	}
	return out
}

type segmentKind uint8

const (
	kindLiteral segmentKind = iota
	kindParam
	kindCatchAll
)

type patternSegment struct {
	delim   byte
	kind    segmentKind
	literal string
	key     string
}

// Pattern is a compiled Discord custom_id route pattern supporting literals,
// `{name}`, `:name` (after `/` or at start), `{rest...}`, and trailing `*`.
type Pattern struct {
	raw          string
	segments     []patternSegment
	hasParams    bool
	hasCatchAll  bool
	literalCount int
}

// CompilePattern parses and validates raw into a reusable Pattern.
func CompilePattern(raw string) (*Pattern, error) {
	if raw == "" {
		return nil, errors.New("router: pattern cannot be empty")
	}

	type rawToken struct {
		delim byte
		text  string
	}
	var tokens []rawToken

	inBrace := false
	segStart := 0
	var segDelim byte

	for i := 0; i < len(raw); i++ {
		ch := raw[i]
		if ch == '{' {
			if inBrace {
				return nil, fmt.Errorf("router: nested '{' in pattern %q", raw)
			}
			inBrace = true
			continue
		}
		if ch == '}' {
			if !inBrace {
				return nil, fmt.Errorf("router: unmatched '}' in pattern %q", raw)
			}
			inBrace = false
			continue
		}
		if !inBrace && (ch == ':' || ch == '/') {
			// Allow `:name` only at the start of pattern or immediately after `/`,
			// keeping `:` between literals/params as a literal delimiter (`a:b`).
			if ch == ':' && i == segStart && (segDelim == 0 || segDelim == '/') {
				continue
			}
			tok := raw[segStart:i]
			if tok == "" {
				return nil, fmt.Errorf("router: empty segment in pattern %q", raw)
			}
			tokens = append(tokens, rawToken{delim: segDelim, text: tok})
			segDelim = ch
			segStart = i + 1
		}
	}

	if inBrace {
		return nil, fmt.Errorf("router: unclosed '{' in pattern %q", raw)
	}
	if segStart >= len(raw) {
		return nil, fmt.Errorf("router: trailing empty segment in pattern %q", raw)
	}
	tokens = append(tokens, rawToken{delim: segDelim, text: raw[segStart:]})

	p := &Pattern{
		raw:      raw,
		segments: make([]patternSegment, 0, len(tokens)),
	}

	for idx, tok := range tokens {
		isLast := idx == len(tokens)-1
		var seg patternSegment
		seg.delim = tok.delim

		switch {
		case tok.text == "*":
			if !isLast {
				return nil, fmt.Errorf("router: catch-all '*' must be final segment in pattern %q", raw)
			}
			seg.kind = kindCatchAll
			seg.key = "*"
			p.hasParams = true
			p.hasCatchAll = true

		case strings.HasPrefix(tok.text, "{") && strings.HasSuffix(tok.text, "}"):
			inner := tok.text[1 : len(tok.text)-1]
			if strings.HasSuffix(inner, "...") {
				key := strings.TrimSuffix(inner, "...")
				if strings.TrimSpace(key) == "" || strings.ContainsAny(key, "{}:/") {
					return nil, fmt.Errorf("router: invalid catch-all parameter %q in pattern %q", tok.text, raw)
				}
				if !isLast {
					return nil, fmt.Errorf("router: catch-all %q must be final segment in pattern %q", tok.text, raw)
				}
				seg.kind = kindCatchAll
				seg.key = key
				p.hasParams = true
				p.hasCatchAll = true
			} else {
				if strings.TrimSpace(inner) == "" || strings.ContainsAny(inner, "{}:/") {
					return nil, fmt.Errorf("router: invalid parameter %q in pattern %q", tok.text, raw)
				}
				seg.kind = kindParam
				seg.key = inner
				p.hasParams = true
			}

		case strings.HasPrefix(tok.text, ":") && (tok.delim == 0 || tok.delim == '/'):
			key := tok.text[1:]
			if strings.TrimSpace(key) == "" || strings.ContainsAny(key, "{}:/") {
				return nil, fmt.Errorf("router: invalid parameter %q in pattern %q", tok.text, raw)
			}
			seg.kind = kindParam
			seg.key = key
			p.hasParams = true

		case strings.ContainsAny(tok.text, "{}"):
			return nil, fmt.Errorf("router: partial braces are unsupported in segment %q of pattern %q", tok.text, raw)

		default:
			seg.kind = kindLiteral
			seg.literal = tok.text
			p.literalCount++
		}

		p.segments = append(p.segments, seg)
	}

	return p, nil
}

// Raw returns the original pattern string.
func (p *Pattern) Raw() string { return p.raw }

// Match evaluates input against the compiled pattern and returns captured parameters.
func (p *Pattern) Match(input string) (Params, bool) {
	if input == "" || len(p.segments) == 0 {
		return nil, false
	}

	if !p.hasParams {
		if input == p.raw {
			return nil, true
		}
		return nil, false
	}

	var params Params
	pos := 0

	for i, seg := range p.segments {
		if i > 0 {
			if pos >= len(input) || input[pos] != seg.delim {
				return nil, false
			}
			pos++
		}

		if seg.kind == kindCatchAll {
			val := input[pos:]
			if val == "" {
				return nil, false
			}
			params = append(params, Param{Key: seg.key, Value: val})
			return params, true
		}

		end := len(input)
		if rel := strings.IndexAny(input[pos:], ":/"); rel >= 0 {
			end = pos + rel
		}
		val := input[pos:end]
		if val == "" {
			return nil, false
		}

		if seg.kind == kindLiteral {
			if val != seg.literal {
				return nil, false
			}
		} else {
			params = append(params, Param{Key: seg.key, Value: val})
		}
		pos = end
	}

	if pos != len(input) {
		return nil, false
	}
	return params, true
}

type routeEntry[H any] struct {
	pattern *Pattern
	handler H
	order   int
}

// Matcher matches custom_id strings against registered exact and parameterized routes
// using deterministic specificity precedence (exact -> fixed params -> catch-all).
type Matcher[H any] struct {
	mu      sync.RWMutex
	exact   map[string]H
	dynamic []routeEntry[H]
	nextSeq int
}

// NewMatcher constructs an empty parametric Matcher.
func NewMatcher[H any]() *Matcher[H] {
	return &Matcher[H]{
		exact: make(map[string]H),
	}
}

// Add compiles pattern and registers handler. Exact static patterns are stored
// in an O(1) lookup map; parameterized patterns are ordered by specificity.
func (m *Matcher[H]) Add(pattern string, handler H) error {
	pat, err := CompilePattern(pattern)
	if err != nil {
		return err
	}

	m.mu.Lock()
	defer m.mu.Unlock()

	if !pat.hasParams {
		m.exact[pattern] = handler
		return nil
	}

	for i := range m.dynamic {
		if m.dynamic[i].pattern.raw == pattern {
			m.dynamic[i].handler = handler
			return nil
		}
	}

	m.nextSeq++
	m.dynamic = append(m.dynamic, routeEntry[H]{
		pattern: pat,
		handler: handler,
		order:   m.nextSeq,
	})
	slices.SortFunc(m.dynamic, func(a, b routeEntry[H]) int {
		if a.pattern.hasCatchAll != b.pattern.hasCatchAll {
			if !a.pattern.hasCatchAll {
				return -1
			}
			return 1
		}
		if a.pattern.literalCount != b.pattern.literalCount {
			if a.pattern.literalCount > b.pattern.literalCount {
				return -1
			}
			return 1
		}
		if len(a.pattern.segments) != len(b.pattern.segments) {
			if len(a.pattern.segments) > len(b.pattern.segments) {
				return -1
			}
			return 1
		}
		if a.order < b.order {
			return -1
		}
		if a.order > b.order {
			return 1
		}
		return 0
	})
	return nil
}

// MustAdd calls Add and panics on pattern syntax errors.
func (m *Matcher[H]) MustAdd(pattern string, handler H) {
	if err := m.Add(pattern, handler); err != nil {
		panic(err)
	}
}

// Match searches exact routes first, then parameterized routes in specificity order.
func (m *Matcher[H]) Match(customID string) (H, Params, bool) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	if h, ok := m.exact[customID]; ok {
		return h, nil, true
	}
	for _, entry := range m.dynamic {
		if params, ok := entry.pattern.Match(customID); ok {
			return entry.handler, params, true
		}
	}
	var zero H
	return zero, nil, false
}
