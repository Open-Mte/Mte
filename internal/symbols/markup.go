package symbols

import (
	"regexp"
	"strconv"
	"strings"

	"github.com/egoist/mygo/ui/syntax"
)

// Keep the same multiline string, comment and fenced-code state as the editor.
func markupScanner(language string) codeScanner {
	switch language {
	case "YAML":
		return yamlScanner()
	case "Markdown", "JSON", "TOML":
	default:
		return nil
	}
	lexer := syntax.LanguageNamed(language).Tokenizer
	var tokens []syntax.Token
	var state uint64
	var previous, section string
	return func(line int, code string, add func(Symbol)) {
		before := state
		tokens, state = lexer.Tokenize(code, state, tokens[:0])
		if language == "Markdown" {
			prev := previous
			previous = ""
			if syntax.MarkdownFenced(before) || syntax.MarkdownFenced(state) || len(tokens) == 0 {
				return
			}
			if tokens[0].Kind != syntax.TokenHeading {
				if tokens[0].Kind == syntax.TokenText && !strings.HasPrefix(code, "    ") {
					previous = code
				}
				return
			}
			title := strings.TrimLeft(code, " ")
			if !strings.HasPrefix(title, "#") {
				// Setext underlines refer to the previous line. A spaced
				// rule like "- - -" is not a heading.
				if strings.Trim(title, "=") != "" && strings.Trim(title, "-") != "" {
					return
				}
				code, line = prev, line-1
				title = strings.TrimLeft(code, " \t")
			} else {
				title = strings.TrimLeft(strings.TrimLeft(title, "#"), " \t")
			}
			col := len(code) - len(title)
			name := strings.TrimSpace(title)
			if bare := strings.TrimRight(name, "#"); strings.HasSuffix(bare, " ") || strings.HasSuffix(bare, "\t") {
				name = strings.TrimSpace(bare)
			}
			if name != "" {
				add(Symbol{Name: name, Kind: "heading", Line: line, Column: col})
			}
			return
		}

		start := 0
		for _, tok := range tokens {
			value, col := code[start:tok.End], start
			start = tok.End
			if language == "TOML" && tok.Kind == syntax.TokenType {
				table := strings.TrimLeft(value, "[ \t")
				section = strings.TrimRight(table, "] \t")
				if section != "" {
					add(Symbol{Name: section, Kind: "namespace", Line: line, Column: col + len(value) - len(table)})
				}
				continue
			}
			// The TOML tokenizer leaves a quoted key as a string.
			quoted := language == "TOML" && tok.Kind == syntax.TokenString &&
				strings.TrimSpace(code[:col]) == "" && strings.HasPrefix(strings.TrimLeft(code[tok.End:], " \t"), "=")
			if tok.Kind != syntax.TokenProperty && !quoted || strings.HasPrefix(value, ";") {
				continue
			}
			name, col := configKey(value, col)
			if name != "" {
				add(Symbol{Name: name, Kind: "property", Container: section, Line: line, Column: col})
			}
		}
	}
}

func configKey(raw string, col int) (string, int) {
	if len(raw) >= 2 && (raw[0] == '"' || raw[0] == '\'') && raw[len(raw)-1] == raw[0] {
		if decoded, err := strconv.Unquote(raw); err == nil {
			return decoded, col + 1
		}
		return raw[1 : len(raw)-1], col + 1
	}
	return raw, col
}

// A YAML colon separates a block key only before whitespace or end of line.
// Unlike a highlighted identifier, a key may include spaces or be quoted.
var yamlKey = regexp.MustCompile(`^[ \t]*(?:-[ \t]+)?("(?:[^"\\]|\\.)*"|'(?:[^']|'')*'|[^ \t:#"'{}\[\],][^:#{}\[\],]*?)[ \t]*:(?:[ \t]+|$)`)

func yamlScanner() codeScanner {
	block := -1
	return func(line int, code string, add func(Symbol)) {
		if block >= 0 {
			body := strings.TrimLeft(code, " \t")
			if body == "" || len(code)-len(body) > block {
				return
			}
			block = -1
		}
		if m := yamlKey.FindStringSubmatchIndex(code); m != nil {
			name, col := configKey(code[m[2]:m[3]], m[2])
			if name != "" {
				add(Symbol{Name: name, Kind: "property", Line: line, Column: col})
			}
			if value := code[m[1]:]; value != "" && (value[0] == '|' || value[0] == '>') {
				block = m[2]
			}
		}
	}
}
