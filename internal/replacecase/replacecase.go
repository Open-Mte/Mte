// Package replacecase preserves casing when replacing search matches.
package replacecase

import (
	"regexp"
	"strings"
	"unicode/utf8"

	"golang.org/x/text/cases"
	"golang.org/x/text/language"
)

// A Go replacement token, including escaped and unmatched dollar signs.
var dollar = regexp.MustCompile(`\$(?:\$|\{[\pL\p{Nd}_]+\}|[\pL\p{Nd}_]+)?`)

// Literal returns the text of a static replacement. Leave capture references
// to the regexp engine so neither group names nor captured text change case.
func Literal(text string, regex bool) (string, bool) {
	if !regex || !strings.Contains(text, "$") {
		return text, true
	}
	for rest := text; ; {
		i := strings.IndexByte(rest, '$')
		if i < 0 {
			break
		}
		token := dollar.FindString(rest[i:])
		if token != "$" && token != "$$" {
			return "", false
		}
		rest = rest[i+len(token):]
	}
	return strings.ReplaceAll(text, "$$", "$"), true
}

// ApplyTemplate adapts the literal parts of a workspace replacement before
// expansion. Mask each token as a single dollar so even names containing
// underscores are preserved and don't affect segment pairing.
func ApplyTemplate(matched, template string) string {
	masked := dollar.ReplaceAllLiteralString(template, "$")
	cased := Apply(matched, masked)
	if cased == masked {
		return template
	}
	var out strings.Builder
	out.Grow(len(template))
	for {
		before, rest, found := strings.Cut(cased, "$")
		out.WriteString(before)
		if !found {
			return out.String()
		}
		at := strings.IndexByte(template, '$')
		token := dollar.FindString(template[at:])
		out.WriteString(token)
		template, cased = template[at+len(token):], rest
	}
}

// Apply adapts replacement to the spelling of the actual matched text.
func Apply(matched, replacement string) string {
	if matched == "" || replacement == "" {
		return replacement
	}
	// Only split when exactly one separator gives an unambiguous pairing.
	dash := paired(matched, replacement, "-")
	if underscore := paired(matched, replacement, "_"); dash != underscore {
		sep := "_"
		if dash {
			sep = "-"
		}
		var out strings.Builder
		out.Grow(len(replacement))
		for {
			a, tail, more := strings.Cut(matched, sep)
			b, rest, _ := strings.Cut(replacement, sep)
			out.WriteString(Apply(a, b))
			if !more {
				return out.String()
			}
			out.WriteString(sep)
			matched, replacement = tail, rest
		}
	}

	upper, lower := casing(matched)
	if upper || lower {
		// A match with no cased letters satisfies both. Uppercase wins.
		return convert(replacement, upper)
	}
	_, n := utf8.DecodeRuneInString(matched)
	upper, lower = casing(matched[:n])
	if upper == lower {
		return replacement
	}
	_, n = utf8.DecodeRuneInString(replacement)
	first := convert(replacement[:n], upper)
	if first == replacement[:n] {
		return replacement
	}
	return first + replacement[n:]
}

func paired(a, b, sep string) bool {
	n := strings.Count(a, sep)
	return n > 0 && n == strings.Count(b, sep)
}

// Recognize common ASCII identifiers without allocating either converted
// spelling. For Unicode, full mappings include expansions such as ß to SS.
func casing(s string) (upper, lower bool) {
	upper, lower = true, true
	for i := 0; i < len(s) && (upper || lower); i++ {
		switch c := s[i]; {
		case c >= 'A' && c <= 'Z':
			lower = false
		case c >= 'a' && c <= 'z':
			upper = false
		case c >= utf8.RuneSelf:
			return upper && cases.Upper(language.Und).String(s) == s,
				lower && cases.Lower(language.Und).String(s) == s
		}
	}
	return upper, lower
}

func convert(s string, upper bool) string {
	for i := 0; i < len(s); i++ {
		if s[i] >= utf8.RuneSelf {
			if upper {
				return cases.Upper(language.Und).String(s)
			}
			return cases.Lower(language.Und).String(s)
		}
	}
	if upper {
		return strings.ToUpper(s)
	}
	return strings.ToLower(s)
}
