package languages

import (
	"regexp"

	"github.com/egoist/mygo/ui/editor"
)

// grammarToMyGoName aligns gotreesitter grammar names with MyGo's canonical
// language names so built-in editor metadata, keyword completion, snippets and
// symbol scanners stay unified without duplicate entries.
var grammarToMyGoName = map[string]string{
	"go":         "Go",
	"javascript": "JavaScript",
	"typescript": "TypeScript",
	"json":       "JSON",
	"python":     "Python",
	"rust":       "Rust",
	"c":          "C",
	"cpp":        "C++",
	"java":       "Java",
	"kotlin":     "Kotlin",
	"scala":      "Scala",
	"swift":      "Swift",
	"dart":       "Dart",
	"c_sharp":    "C#",
	"bash":       "Shell",
	"yaml":       "YAML",
	"toml":       "TOML",
	"sql":        "SQL",
	"r":          "R",
	"ruby":       "Ruby",
	"lua":        "Lua",
	"php":        "PHP",
	"css":        "CSS",
	"html":       "HTML",
	"xml":        "XML",
	"markdown":   "Markdown",
	"diff":       "Diff",
	"dockerfile": "Dockerfile",
	"make":       "Makefile",
	"proto":      "Protobuf",
	"graphql":    "GraphQL",
	"zig":        "Zig",
	"nix":               "Nix",
	"hcl":               "HCL",
	"jinja":             "Jinja",
	"embedded_template": "ERB",
	"svelte":            "Svelte",
}

// mteOverrideSpec defines a Tier-2 MTE explicit override or extension language.
// It takes precedence over third-party gotreesitter entries and MyGo built-ins,
// while remaining overridable by Tier-1 user configuration.
type mteOverrideSpec struct {
	Name           string
	Aliases        []string
	Extensions     []string
	Filenames      []string
	Prefixes       []string
	Interpreters   []string
	LineComment    string
	BlockComment   [2]string
	Brackets       []editor.BracketPair
	AutoClose      []editor.BracketPair
	IncreaseIndent *regexp.Regexp
	DecreaseIndent *regexp.Regexp
	IndentScopes   bool
	WordChars      string
	TabSize        int
	HardTabs       bool

	// Exactly one highlighting source: TreeSitter grammar name, Rules for
	// editor.NewLexer, or FallbackMyGo name to inherit metadata/fallback lexer.
	TreeSitter           string
	AppendHighlightQuery string
	Rules                *editor.LexerRules
	FallbackMyGo         string
}

var (
	stdBrackets   = []editor.BracketPair{{Open: "(", Close: ")"}, {Open: "[", Close: "]"}, {Open: "{", Close: "}"}}
	angleBrackets = []editor.BracketPair{{Open: "(", Close: ")"}, {Open: "[", Close: "]"}, {Open: "{", Close: "}"}, {Open: "<", Close: ">"}}
	notInLit      = []editor.TokenKind{editor.TokenString, editor.TokenComment}
)

func stdAutoClose(quotes ...string) []editor.BracketPair {
	out := make([]editor.BracketPair, 0, len(stdBrackets)+len(quotes))
	out = append(out, stdBrackets...)
	for _, q := range quotes {
		out = append(out, editor.BracketPair{Open: q, Close: q, NotIn: notInLit})
	}
	return out
}

func mteOverrideSpecs() []mteOverrideSpec {
	return []mteOverrideSpec{
		// Vue: MyGo's HTML built-in claims .vue; MTE explicitly elevates Vue to
		// its own Tree-sitter language with HTML/Vue comment & bracket metadata.
		{
			Name:         "Vue",
			Aliases:      []string{"vue", "vuejs"},
			Extensions:   []string{".vue"},
			BlockComment: [2]string{"<!--", "-->"},
			Brackets:     angleBrackets,
			AutoClose:    stdAutoClose(`"`, `'`, "`"),
			TabSize:      2,
			TreeSitter:   "vue",
			FallbackMyGo: "HTML",
		},
		{
			Name:         "Astro",
			Aliases:      []string{"astro"},
			Extensions:   []string{".astro"},
			BlockComment: [2]string{"<!--", "-->"},
			Brackets:     angleBrackets,
			AutoClose:    stdAutoClose(`"`, `'`, "`"),
			TabSize:      2,
			TreeSitter:   "astro",
			FallbackMyGo: "HTML",
		},
		{
			Name:         "TSX",
			Aliases:      []string{"tsx", "typescriptreact"},
			Extensions:   []string{".tsx"},
			LineComment:  "//",
			BlockComment: [2]string{"/*", "*/"},
			Brackets:     stdBrackets,
			AutoClose:    stdAutoClose(`"`, `'`, "`"),
			TabSize:      2,
			TreeSitter:   "tsx",
			AppendHighlightQuery: `
(jsx_opening_element name: (identifier) @tag)
(jsx_closing_element name: (identifier) @tag)
(jsx_self_closing_element name: (identifier) @tag)
(jsx_opening_element name: (member_expression) @tag)
(jsx_closing_element name: (member_expression) @tag)
(jsx_self_closing_element name: (member_expression) @tag)
(jsx_attribute (property_identifier) @tag.attribute)
`,
			FallbackMyGo: "TypeScript",
		},
		{
			Name:         "SCSS",
			Aliases:      []string{"scss"},
			Extensions:   []string{".scss"},
			LineComment:  "//",
			BlockComment: [2]string{"/*", "*/"},
			Brackets:     stdBrackets,
			AutoClose:    stdAutoClose(`"`, `'`),
			WordChars:    "-",
			TabSize:      2,
			TreeSitter:   "scss",
			FallbackMyGo: "CSS",
		},
		{
			Name:         "CMake",
			Aliases:      []string{"cmake"},
			Extensions:   []string{".cmake"},
			Filenames:    []string{"CMakeLists.txt"},
			LineComment:  "#",
			Brackets:     stdBrackets,
			AutoClose:    stdAutoClose(`"`),
			TabSize:      2,
			TreeSitter:   "cmake",
		},
		{
			Name:        "Nginx",
			Aliases:     []string{"nginx"},
			Extensions:  []string{".nginx"},
			Filenames:   []string{"nginx.conf"},
			LineComment: "#",
			Brackets:    stdBrackets,
			AutoClose:   stdAutoClose(`"`, `'`),
			TabSize:     4,
			TreeSitter:  "nginx",
		},
		{
			Name:         "PowerShell",
			Aliases:      []string{"powershell", "ps1", "pwsh"},
			Extensions:   []string{".ps1", ".psm1", ".psd1"},
			Interpreters: []string{"pwsh", "powershell"},
			LineComment:  "#",
			BlockComment: [2]string{"<#", "#>"},
			Brackets:     stdBrackets,
			AutoClose:    stdAutoClose(`"`, `'`),
			TabSize:      4,
			TreeSitter:   "powershell",
		},
		{
			Name:         "Prisma",
			Aliases:      []string{"prisma"},
			Extensions:   []string{".prisma"},
			LineComment:  "//",
			BlockComment: [2]string{"/*", "*/"},
			Brackets:     stdBrackets,
			AutoClose:    stdAutoClose(`"`),
			TabSize:      2,
			TreeSitter:   "prisma",
		},
		{
			Name:         "Solidity",
			Aliases:      []string{"solidity", "sol"},
			Extensions:   []string{".sol"},
			LineComment:  "//",
			BlockComment: [2]string{"/*", "*/"},
			Brackets:     stdBrackets,
			AutoClose:    stdAutoClose(`"`, `'`),
			TabSize:      4,
			TreeSitter:   "solidity",
		},
		{
			Name:         "Elixir",
			Aliases:      []string{"elixir", "ex", "exs"},
			Extensions:   []string{".ex", ".exs"},
			Interpreters: []string{"elixir"},
			LineComment:  "#",
			Brackets:     stdBrackets,
			AutoClose:    stdAutoClose(`"`, `'`),
			TabSize:      2,
			TreeSitter:   "elixir",
		},
		{
			Name:         "Haskell",
			Aliases:      []string{"haskell", "hs"},
			Extensions:   []string{".hs"},
			LineComment:  "--",
			BlockComment: [2]string{"{-", "-}"},
			Brackets:     stdBrackets,
			AutoClose:    stdAutoClose(`"`),
			TabSize:      2,
			TreeSitter:   "haskell",
		},
		{
			Name:         "OCaml",
			Aliases:      []string{"ocaml", "ml"},
			Extensions:   []string{".ml", ".mli"},
			BlockComment: [2]string{"(*", "*)"},
			Brackets:     stdBrackets,
			AutoClose:    stdAutoClose(`"`),
			TabSize:      2,
			TreeSitter:   "ocaml",
		},
		{
			Name:         "Perl",
			Aliases:      []string{"perl", "pl"},
			Extensions:   []string{".pl", ".pm", ".t"},
			Interpreters: []string{"perl"},
			LineComment:  "#",
			Brackets:     stdBrackets,
			AutoClose:    stdAutoClose(`"`, `'`),
			TabSize:      4,
			TreeSitter:   "perl",
		},
		{
			Name:         "Groovy",
			Aliases:      []string{"groovy"},
			Extensions:   []string{".groovy", ".gradle"},
			Filenames:    []string{"Jenkinsfile"},
			LineComment:  "//",
			BlockComment: [2]string{"/*", "*/"},
			Brackets:     stdBrackets,
			AutoClose:    stdAutoClose(`"`, `'`),
			TabSize:      4,
			TreeSitter:   "groovy",
		},
		{
			Name:        "LaTeX",
			Aliases:     []string{"latex", "tex"},
			Extensions:  []string{".tex", ".sty", ".cls"},
			LineComment: "%",
			Brackets:    stdBrackets,
			AutoClose:   stdAutoClose(`"`),
			TabSize:     2,
			Rules: &editor.LexerRules{
				LineComments: []string{"%"},
				Strings: []editor.StringRule{
					{Open: "$$", Close: "$$", Multiline: true, Kind: editor.TokenNumber},
					{Open: "$", Close: "$", Kind: editor.TokenNumber},
				},
				Decorator: '\\',
				Operators: "=+-*/^_&~",
			},
		},
		{
			Name:         "Typst",
			Aliases:      []string{"typst", "typ"},
			Extensions:   []string{".typ"},
			LineComment:  "//",
			BlockComment: [2]string{"/*", "*/"},
			Brackets:     stdBrackets,
			AutoClose:    stdAutoClose(`"`),
			TabSize:      2,
			TreeSitter:   "typst",
		},
		{
			Name:         "GLSL",
			Aliases:      []string{"glsl"},
			Extensions:   []string{".glsl", ".vert", ".frag", ".geom", ".comp", ".tesc", ".tese"},
			LineComment:  "//",
			BlockComment: [2]string{"/*", "*/"},
			Brackets:     stdBrackets,
			AutoClose:    stdAutoClose(`"`),
			TabSize:      4,
			TreeSitter:   "glsl",
		},
		{
			Name:         "WGSL",
			Aliases:      []string{"wgsl"},
			Extensions:   []string{".wgsl"},
			LineComment:  "//",
			BlockComment: [2]string{"/*", "*/"},
			Brackets:     stdBrackets,
			AutoClose:    stdAutoClose(`"`),
			TabSize:      4,
			TreeSitter:   "wgsl",
		},
		{
			Name:         "Fish",
			Aliases:      []string{"fish"},
			Extensions:   []string{".fish"},
			Interpreters: []string{"fish"},
			LineComment:  "#",
			Brackets:     stdBrackets,
			AutoClose:    stdAutoClose(`"`, `'`),
			TabSize:      4,
			TreeSitter:   "fish",
		},
		{
			Name:         "GDScript",
			Aliases:      []string{"gdscript", "gd"},
			Extensions:   []string{".gd"},
			LineComment:  "#",
			IndentScopes: true,
			Brackets:     stdBrackets,
			AutoClose:    stdAutoClose(`"`, `'`),
			TabSize:      4,
			HardTabs:     true,
			TreeSitter:   "gdscript",
		},
		{
			Name:        "Gleam",
			Aliases:     []string{"gleam"},
			Extensions:  []string{".gleam"},
			LineComment: "//",
			Brackets:    stdBrackets,
			AutoClose:   stdAutoClose(`"`),
			TabSize:     2,
			TreeSitter:  "gleam",
		},
		{
			Name:         "Odin",
			Aliases:      []string{"odin"},
			Extensions:   []string{".odin"},
			LineComment:  "//",
			BlockComment: [2]string{"/*", "*/"},
			Brackets:     stdBrackets,
			AutoClose:    stdAutoClose(`"`, `'`, "`"),
			TabSize:      4,
			HardTabs:     true,
			TreeSitter:   "odin",
		},
		{
			Name:         "Nim",
			Aliases:      []string{"nim"},
			Extensions:   []string{".nim", ".nims", ".nimble"},
			LineComment:  "#",
			BlockComment: [2]string{"#[", "]#"},
			IndentScopes: true,
			Brackets:     stdBrackets,
			AutoClose:    stdAutoClose(`"`),
			TabSize:      2,
			TreeSitter:   "nim",
		},
		{
			Name:         "Julia",
			Aliases:      []string{"julia", "jl"},
			Extensions:   []string{".jl"},
			Interpreters: []string{"julia"},
			LineComment:  "#",
			BlockComment: [2]string{"#=", "=#"},
			Brackets:     stdBrackets,
			AutoClose:    stdAutoClose(`"`),
			TabSize:      4,
			TreeSitter:   "julia",
		},
		{
			Name:        "Clojure",
			Aliases:     []string{"clojure", "clj"},
			Extensions:  []string{".clj", ".cljs", ".cljc", ".edn"},
			LineComment: ";",
			Brackets:    stdBrackets,
			AutoClose:   stdAutoClose(`"`),
			TabSize:     2,
			TreeSitter:  "clojure",
		},
		{
			Name:        "Dotenv",
			Aliases:     []string{"dotenv", "env"},
			Extensions:  []string{".env"},
			Filenames:   []string{".env"},
			Prefixes:    []string{".env."},
			LineComment: "#",
			AutoClose:   stdAutoClose(`"`, `'`),
			TabSize:     2,
			Rules: &editor.LexerRules{
				LineComments: []string{"#"},
				Strings: []editor.StringRule{
					{Open: `"`, Close: `"`, Escape: '\\', Variables: true},
					{Open: `'`, Close: `'`},
				},
				Words: map[string]editor.TokenKind{
					"export": editor.TokenKeyword,
					"true":   editor.TokenConstant,
					"false":  editor.TokenConstant,
				},
				AssignKeys: true,
				Variables:  true,
				Operators:  "=",
			},
		},
		{
			Name:       "Log",
			Aliases:    []string{"log"},
			Extensions: []string{".log"},
			TabSize:    4,
			Rules: &editor.LexerRules{
				Strings: []editor.StringRule{
					{Open: `"`, Close: `"`, Escape: '\\'},
				},
				Words: map[string]editor.TokenKind{
					"ERROR": editor.TokenInvalid,
					"FATAL": editor.TokenInvalid,
					"PANIC": editor.TokenInvalid,
					"FAIL":  editor.TokenInvalid,
					"WARN":  editor.TokenMeta,
					"WARNING": editor.TokenMeta,
					"INFO":  editor.TokenKeyword,
					"DEBUG": editor.TokenComment,
					"TRACE": editor.TokenComment,
					"OK":    editor.TokenInserted,
					"TRUE":  editor.TokenConstant,
					"FALSE": editor.TokenConstant,
					"NULL":  editor.TokenConstant,
				},
				FoldCase:   true,
				AssignKeys: true,
				Operators:  "=:->/",
			},
		},
	}
}
