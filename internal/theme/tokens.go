package theme

import (
	"strings"

	"github.com/egoist/mygo/ui/editor"
)

// ParseTokenKind maps an MTE token name (or VS Code plural shorthand such as
// "comments", "strings", "keywords") to its editor.TokenKind.
func ParseTokenKind(name string) (editor.TokenKind, bool) {
	switch strings.ToLower(strings.TrimSpace(name)) {
	case "text", "plain":
		return editor.TokenText, true
	case "keyword", "keywords":
		return editor.TokenKeyword, true
	case "type", "types":
		return editor.TokenType, true
	case "function", "functions":
		return editor.TokenFunction, true
	case "variable", "variables":
		return editor.TokenVariable, true
	case "property", "properties":
		return editor.TokenProperty, true
	case "constant", "constants":
		return editor.TokenConstant, true
	case "number", "numbers":
		return editor.TokenNumber, true
	case "string", "strings":
		return editor.TokenString, true
	case "escape", "escapes":
		return editor.TokenEscape, true
	case "regexp", "regex":
		return editor.TokenRegexp, true
	case "comment", "comments":
		return editor.TokenComment, true
	case "operator", "operators":
		return editor.TokenOperator, true
	case "punctuation":
		return editor.TokenPunctuation, true
	case "tag", "tags":
		return editor.TokenTag, true
	case "attribute", "attributes":
		return editor.TokenAttribute, true
	case "meta":
		return editor.TokenMeta, true
	case "heading", "headings":
		return editor.TokenHeading, true
	case "emphasis":
		return editor.TokenEmphasis, true
	case "strong":
		return editor.TokenStrong, true
	case "link", "links":
		return editor.TokenLink, true
	case "code":
		return editor.TokenCode, true
	case "inserted":
		return editor.TokenInserted, true
	case "deleted":
		return editor.TokenDeleted, true
	case "invalid":
		return editor.TokenInvalid, true
	default:
		return editor.TokenText, false
	}
}

// applyTokenStyle applies spec onto dst, leaving unspecified properties intact.
func applyTokenStyle(dst *editor.TokenStyle, spec TokenStyleSpec) {
	if hex := spec.colorHex(); hex != "" {
		if c, err := ParseColor(hex); err == nil && c.IsSet() {
			dst.Color = c
		}
	}
	if spec.FontStyle != nil {
		dst.Bold = false
		dst.Italic = false
		dst.Underline = false
		dst.Strikethrough = false
		for _, tok := range strings.Fields(strings.ToLower(*spec.FontStyle)) {
			switch tok {
			case "bold":
				dst.Bold = true
			case "italic":
				dst.Italic = true
			case "underline":
				dst.Underline = true
			case "strikethrough":
				dst.Strikethrough = true
			}
		}
	}
	if spec.Bold != nil {
		dst.Bold = *spec.Bold
	}
	if spec.Italic != nil {
		dst.Italic = *spec.Italic
	}
	if spec.Underline != nil {
		dst.Underline = *spec.Underline
	}
	if spec.Strikethrough != nil {
		dst.Strikethrough = *spec.Strikethrough
	}
}

// applyTokenColors applies a TokenColorsField (either VS Code TextMate rule array
// or MTE's direct token map) to the editor token table.
func applyTokenColors(tokens []editor.TokenStyle, tc TokenColorsField) {
	applyTokenColorsScored(tokens, tc, make([]int, len(tokens)))
}

func applyTokenColorsScored(tokens []editor.TokenStyle, tc TokenColorsField, best []int) {
	if len(tc.Rules) > 0 {
		applyTextMateRulesScored(tokens, tc.Rules, best)
	}
	if len(tc.Map) > 0 {
		for k, spec := range tc.Map {
			if kind, ok := ParseTokenKind(k); ok && int(kind) < len(tokens) {
				applyTokenStyle(&tokens[kind], spec)
				best[kind] = 200
			}
		}
	}
}

// textMateScopeTarget maps canonical TextMate scopes to MTE TokenKinds with a
// priority score (higher wins for a given kind; later rules win ties).
type scopeMatch struct {
	kind  editor.TokenKind
	score int
}

func matchTextMateScope(scope string) (scopeMatch, bool) {
	s := strings.ToLower(strings.TrimSpace(scope))
	if s == "" {
		return scopeMatch{}, false
	}
	// Context-qualified selectors like "source.cpp keyword.operator.new" are
	// language-specific overrides and must not outrank general canonical scopes.
	ancestorPenalty := 0
	if idx := strings.LastIndexByte(s, ' '); idx >= 0 {
		s = strings.TrimSpace(s[idx+1:])
		ancestorPenalty = 30
	}
	// Direct MTE token name shorthand inside VS Code scope arrays.
	if kind, ok := ParseTokenKind(s); ok {
		return scopeMatch{kind: kind, score: 120 - ancestorPenalty}, true
	}

	// Ordered from more specific prefixes to general ones.
	type rule struct {
		prefix string
		kind   editor.TokenKind
		score  int
	}
	rules := []rule{
		// Escape / Regexp / String
		{"constant.character.escape", editor.TokenEscape, 90},
		{"punctuation.definition.template-expression", editor.TokenEscape, 70},
		{"string.regexp", editor.TokenRegexp, 95},
		{"string", editor.TokenString, 85},

		// Numbers & Constants
		{"constant.numeric", editor.TokenNumber, 95},
		{"constant.language", editor.TokenConstant, 88},
		{"constant.other", editor.TokenConstant, 80},
		{"variable.other.constant", editor.TokenConstant, 90},
		{"variable.other.enummember", editor.TokenConstant, 86},
		{"constant", editor.TokenConstant, 72},

		// Comments
		{"comment", editor.TokenComment, 90},

		// Keywords & Operators
		{"keyword.operator", editor.TokenOperator, 92},
		{"keyword.control", editor.TokenKeyword, 86},
		{"storage.type", editor.TokenKeyword, 82},
		{"storage.modifier", editor.TokenKeyword, 80},
		{"storage", editor.TokenKeyword, 74},
		{"keyword", editor.TokenKeyword, 90},

		// Functions
		{"entity.name.function", editor.TokenFunction, 95},
		{"support.function", editor.TokenFunction, 85},
		{"meta.function-call", editor.TokenFunction, 75},

		// Types
		{"support.type", editor.TokenType, 96},
		{"entity.name.type", editor.TokenType, 95},
		{"entity.name.class", editor.TokenType, 92},
		{"entity.name.struct", editor.TokenType, 92},
		{"entity.name.interface", editor.TokenType, 92},
		{"entity.name.enum", editor.TokenType, 92},
		{"entity.other.inherited-class", editor.TokenType, 80},
		{"support.class", editor.TokenType, 85},

		// Properties & Variables
		{"variable.other.property", editor.TokenProperty, 95},
		{"variable.other.object.property", editor.TokenProperty, 92},
		{"support.type.property-name", editor.TokenProperty, 90},
		{"meta.object-literal.key", editor.TokenProperty, 85},
		{"variable.parameter", editor.TokenVariable, 85},
		{"variable", editor.TokenVariable, 90},

		// Tags & Attributes
		{"entity.name.tag", editor.TokenTag, 95},
		{"entity.other.attribute-name", editor.TokenAttribute, 95},

		// Meta / Preprocessor / Decorators
		{"meta.decorator", editor.TokenMeta, 95},
		{"meta.preprocessor", editor.TokenMeta, 92},
		{"entity.name.function.decorator", editor.TokenMeta, 90},
		{"keyword.control.directive", editor.TokenMeta, 88},

		// Punctuation
		{"punctuation", editor.TokenPunctuation, 75},

		// Markup / Markdown
		{"markup.heading", editor.TokenHeading, 95},
		{"entity.name.section", editor.TokenHeading, 88},
		{"markup.italic", editor.TokenEmphasis, 95},
		{"markup.bold", editor.TokenStrong, 95},
		{"markup.underline.link", editor.TokenLink, 95},
		{"string.other.link", editor.TokenLink, 85},
		{"markup.inline.raw", editor.TokenCode, 95},
		{"markup.fenced_code", editor.TokenCode, 90},
		{"markup.raw", editor.TokenCode, 85},

		// Diff & Invalid
		{"markup.inserted", editor.TokenInserted, 95},
		{"markup.deleted", editor.TokenDeleted, 95},
		{"invalid", editor.TokenInvalid, 95},
	}

	for _, r := range rules {
		if s == r.prefix {
			return scopeMatch{kind: r.kind, score: r.score + 20 - ancestorPenalty}, true
		}
		if strings.HasPrefix(s, r.prefix+".") {
			// Skip regexp sub-scopes (e.g. keyword.control.anchor.regexp,
			// keyword.operator.or.regexp) for non-regexp token kinds.
			if r.kind != editor.TokenRegexp && strings.HasSuffix(s, ".regexp") {
				return scopeMatch{}, false
			}
			extra := strings.Count(s[len(r.prefix):], ".")
			score := r.score - extra*6 - ancestorPenalty
			if score < 1 {
				score = 1
			}
			return scopeMatch{kind: r.kind, score: score}, true
		}
	}
	return scopeMatch{}, false
}

func applyTextMateRulesScored(tokens []editor.TokenStyle, rules []TokenColorRule, best []int) {
	for _, r := range rules {
		if len(r.Scope) == 0 {
			// Global default rule applies to TokenText if nothing more specific set it.
			if best[editor.TokenText] == 0 {
				applyTokenStyle(&tokens[editor.TokenText], r.Settings)
			}
			continue
		}
		for _, sc := range r.Scope {
			m, ok := matchTextMateScope(sc)
			if !ok || int(m.kind) >= len(tokens) {
				continue
			}
			if m.score >= best[m.kind] {
				best[m.kind] = m.score
				applyTokenStyle(&tokens[m.kind], r.Settings)
			}
		}
	}
}

// applySemanticTokenColors merges VS Code semanticTokenColors into MTE's
// editor token table according to MTE's LSP semantic token kind mapping.
func applySemanticTokenColors(tokens []editor.TokenStyle, sem map[string]TokenStyleSpec) {
	if len(sem) == 0 {
		return
	}
	type candidate struct {
		kind  editor.TokenKind
		score int
	}
	// Primary names outrank secondary aliases so e.g. "type" wins over "namespace"
	// regardless of Go map iteration order.
	mapKey := func(raw string) (candidate, bool) {
		k := strings.TrimSpace(raw)
		// Drop optional ":languageId" suffix only if generic; skip language-specific rules.
		if strings.Contains(k, ":") {
			return candidate{}, false
		}
		// Drop modifiers for now, except give bare tokenType higher priority.
		base, mod, hasMod := strings.Cut(k, ".")
		if hasMod {
			if base == "variable" && mod == "readonly" {
				return candidate{editor.TokenConstant, 70}, true
			}
			return candidate{}, false
		}
		switch base {
		case "type":
			return candidate{editor.TokenType, 100}, true
		case "class", "struct", "interface", "enum", "typeParameter", "namespace":
			return candidate{editor.TokenType, 80}, true
		case "function":
			return candidate{editor.TokenFunction, 100}, true
		case "method":
			return candidate{editor.TokenFunction, 85}, true
		case "property":
			return candidate{editor.TokenProperty, 100}, true
		case "enumMember":
			return candidate{editor.TokenConstant, 100}, true
		case "variable":
			return candidate{editor.TokenVariable, 100}, true
		case "parameter", "event":
			return candidate{editor.TokenVariable, 85}, true
		case "macro", "decorator":
			return candidate{editor.TokenMeta, 100}, true
		case "keyword":
			return candidate{editor.TokenKeyword, 100}, true
		case "modifier":
			return candidate{editor.TokenKeyword, 85}, true
		case "comment":
			return candidate{editor.TokenComment, 100}, true
		case "string":
			return candidate{editor.TokenString, 100}, true
		case "number":
			return candidate{editor.TokenNumber, 100}, true
		case "regexp":
			return candidate{editor.TokenRegexp, 100}, true
		case "operator":
			return candidate{editor.TokenOperator, 100}, true
		default:
			return candidate{}, false
		}
	}

	best := make([]int, len(tokens))
	for k, spec := range sem {
		c, ok := mapKey(k)
		if !ok || int(c.kind) >= len(tokens) {
			continue
		}
		if c.score > best[c.kind] {
			best[c.kind] = c.score
			applyTokenStyle(&tokens[c.kind], spec)
		}
	}
}
