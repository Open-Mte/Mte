// Package symbols extracts declarations from a document snapshot.
// Positions use the editor's zero-based lines and UTF-8 byte columns.
package symbols

import (
	"context"
	"regexp"
	"strings"
	"unicode/utf8"

	"github.com/egoist/mygo/ui/editor"
	"github.com/egoist/mygo/ui/syntax"

	"mte/internal/languages"
)

type Source interface {
	LineCount() int
	Line(i int) string
	String() string
}

type Symbol struct {
	Name, Kind, Container string
	Line, Column          int
}

type codeScanner func(line int, code string, add func(Symbol))

func Scan(ctx context.Context, lang *syntax.Language, src Source) []Symbol {
	var result []Symbol
	scanDeclarations(ctx, lang, src, func(s Symbol) { result = append(result, s) })
	if ctx.Err() != nil {
		return nil
	}
	return result
}

// ScanPositions reports each declaration and its one-based character column.
// Advance through a line only once even when many properties share a long line.
func ScanPositions(ctx context.Context, lang *syntax.Language, src editor.Snapshot, visit func(Symbol, int)) {
	line, start, offset, column := -1, 0, 0, 1
	scanDeclarations(ctx, lang, src, func(s Symbol) {
		if s.Line != line || s.Column < offset {
			line, start, offset, column = s.Line, src.LineStart(s.Line), 0, 1
		}
		src.Chunks(start+offset, start+s.Column, func(text string) bool {
			column += utf8.RuneCountInString(text)
			return true
		})
		offset = s.Column
		visit(s, column)
	})
}

func scanDeclarations(ctx context.Context, lang *syntax.Language, src Source, visit func(Symbol)) {
	if lang == nil || ctx.Err() != nil {
		return
	}
	add := func(s Symbol) {
		if s.Name != "" && ctx.Err() == nil {
			visit(s)
		}
	}
	if lang.Name == "Go" {
		scanGo(ctx, src, add)
		return
	}
	scan := markupScanner(lang.Name)
	raw := scan != nil
	if !raw {
		switch lang.Name {
		case "JavaScript", "TypeScript", "TSX":
			scan = scriptScanner()
		case "Python":
			scan = pythonScanner()
		default:
			scan = declarationScanner(lang.Name)
		}
	}
	if scan == nil {
		return
	}
	var lineTok syntax.Tokenizer
	if !raw {
		lineTok = languages.Default().LineTokenizer(lang)
	}
	var state uint64
	var tokens []syntax.Token
	for i, n := 0, src.LineCount(); i < n; i++ {
		if ctx.Err() != nil {
			return
		}
		text := src.Line(i)
		if !raw && lineTok != nil {
			tokens, state = lineTok.Tokenize(text, state, tokens[:0])
			text = maskLiterals(text, tokens)
		}
		scan(i, text, add)
	}
}

// Keep byte positions intact even when a comment contains multibyte text.
// MyGo's lexical state carries multiline comments and strings across lines.
func maskLiterals(line string, tokens []syntax.Token) string {
	var b []byte
	start := 0
	for _, tok := range tokens {
		switch tok.Kind {
		case syntax.TokenComment, syntax.TokenString, syntax.TokenEscape, syntax.TokenRegexp:
			if b == nil {
				b = []byte(line)
			}
			for i := start; i < tok.End; i++ {
				b[i] = ' '
			}
		}
		start = tok.End
	}
	if b == nil {
		return line
	}
	return string(b)
}

const identifier = `[\p{L}_$][\p{L}\p{M}\p{N}_$]*`

var pyDeclaration = regexp.MustCompile(`^(\s*)(?:(?:async\s+)?(class|def)\s+)?(` + identifier + `)(.*)$`)

func pythonScanner() codeScanner {
	type scope struct {
		indent int
		name   string
		class  bool
	}
	var scopes []scope
	return func(line int, code string, add func(Symbol)) {
		m := pyDeclaration.FindStringSubmatchIndex(code)
		if m == nil {
			return
		}
		indent := m[3]
		for len(scopes) > 0 && scopes[len(scopes)-1].indent >= indent {
			scopes = scopes[:len(scopes)-1]
		}
		name := code[m[6]:m[7]]
		s := Symbol{Name: name, Line: line, Column: m[6]}
		var parent scope
		if len(scopes) > 0 {
			parent = scopes[len(scopes)-1]
			s.Container = parent.name
		}
		if m[4] < 0 {
			// Module and class attributes; local assignments are not declarations.
			tail := strings.TrimSpace(code[m[7]:])
			if indent > 0 && !parent.class || !strings.HasPrefix(tail, "=") || strings.HasPrefix(tail, "==") {
				return
			}
			switch {
			case parent.class:
				s.Kind = "field"
			case strings.ToUpper(name) == name:
				s.Kind = "constant"
			default:
				s.Kind = "variable"
			}
		} else {
			class := code[m[4]:m[5]] == "class"
			switch {
			case class:
				s.Kind = "class"
			case parent.class:
				s.Kind = "method"
			default:
				s.Kind = "function"
			}
			scopes = append(scopes, scope{indent, name, class})
		}
		add(s)
	}
}

// Recognize declaration headers in the other built-in languages. Requiring
// a keyword or return type avoids listing ordinary calls as definitions.
var (
	namedDecl = regexp.MustCompile(`^\s*(?:(?:pub(?:\([^)]*\))?|public|open|internal|private|protected|final|override|abstract|static|async|suspend|unsafe|export|local|inline|sealed|partial|data|extern)\s+)*(class|struct|enum|interface|record|protocol|trait|object|namespace|module|mod|type|fn|fun|func|function|def|const|var|val|let|message|service)\s+(?:mut\s+)?(` + identifier + `)`)
	typedDecl = regexp.MustCompile(`^\s*(?:[\w.<>\[\],:?]+\s+)+[*&\s]*(?:\w+::)*(` + identifier + `)\s*\([^;{}]*\)\s*(?:const\s*)?(?:throws\s+[\w., ]+)?(?:\{|=>|$)`)
	shellDecl = regexp.MustCompile(`^\s*(?:function\s+)?([\w.-]+)\s*\(\s*\)\s*(?:\{|$)`)
	sqlDecl   = regexp.MustCompile(`(?i)^\s*create\s+(?:or\s+replace\s+)?(?:table|view|procedure|function|index|trigger)\s+(?:if\s+not\s+exists\s+)?([\w.]+)`)
)

func declarationScanner(language string) codeScanner {
	typed := false
	switch language {
	case "C", "C++", "C#", "Java", "Dart":
		typed = true
	case "Kotlin", "Rust", "Swift", "Scala", "Ruby", "PHP", "Lua", "Shell", "Zig", "Protobuf", "GraphQL", "SQL":
	default:
		return nil
	}
	return func(line int, code string, add func(Symbol)) {
		col, end, kind := 0, 0, "function"
		if m := namedDecl.FindStringSubmatchIndex(code); m != nil {
			col, end = m[4], m[5]
			switch k := code[m[2]:m[3]]; k {
			case "fn", "fun", "func", "function", "def":
			case "let", "var", "val":
				kind = "variable"
			case "const":
				kind = "constant"
			case "class", "object", "record", "message":
				kind = "class"
			case "protocol", "trait", "interface", "service":
				kind = "interface"
			case "namespace", "mod", "module":
				kind = "namespace"
			default:
				kind = k
			}
		} else {
			var p *regexp.Regexp
			switch {
			case typed:
				if fields := strings.Fields(code); len(fields) > 0 {
					switch fields[0] {
					case "return", "throw", "new", "else", "yield", "case", "if", "while", "for":
						return
					}
				}
				p = typedDecl
			case language == "Shell":
				p = shellDecl
			case language == "SQL":
				p, kind = sqlDecl, "type"
			default:
				return
			}
			m := p.FindStringSubmatchIndex(code)
			if m == nil {
				return
			}
			col, end = m[2], m[3]
		}
		add(Symbol{Name: code[col:end], Kind: kind, Line: line, Column: col})
	}
}
