package languages

import (
	"regexp"

	"github.com/egoist/mygo/ui/editor"
)

// mteOverrideSpec defines a Tier-2 MTE explicit override or extension language.
// It takes precedence over third-party limn entries and MyGo built-ins,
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

	// Highlighting source: Limn grammar name, Rules for editor.NewLexer, or
	// FallbackMyGo name to inherit metadata/fallback line tokenizer.
	Limn         string
	Rules        *editor.LexerRules
	FallbackMyGo string
}

var (
	stdBrackets        = []editor.BracketPair{{Open: "(", Close: ")"}, {Open: "[", Close: "]"}, {Open: "{", Close: "}"}}
	angleBrackets      = []editor.BracketPair{{Open: "(", Close: ")"}, {Open: "[", Close: "]"}, {Open: "{", Close: "}"}, {Open: "<", Close: ">"}}
	notInLit           = []editor.TokenKind{editor.TokenString, editor.TokenComment}
	stdAutoCloseQuotes = stdAutoClose(`"`, `'`)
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
		// its own limn SFC language with HTML/Vue comment & bracket metadata.
		{
			Name:         "Vue",
			Aliases:      []string{"vue", "vuejs"},
			Extensions:   []string{".vue"},
			BlockComment: [2]string{"<!--", "-->"},
			Brackets:     angleBrackets,
			AutoClose:    stdAutoClose(`"`, `'`, "`"),
			TabSize:      2,
			Limn:         "vue",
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
			Limn:         "astro",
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
			Limn:         "tsx",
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
			Limn:         "scss",
			FallbackMyGo: "CSS",
		},
		{
			Name:        "CMake",
			Aliases:     []string{"cmake"},
			Extensions:  []string{".cmake"},
			Filenames:   []string{"CMakeLists.txt"},
			LineComment: "#",
			Brackets:    stdBrackets,
			AutoClose:   stdAutoClose(`"`),
			TabSize:     2,
			Limn:        "cmake",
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
			Limn:        "nginx",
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
			Limn:         "powershell",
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
			Limn:         "prisma",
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
			Limn:         "solidity",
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
			Limn:         "elixir",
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
			Limn:         "haskell",
		},
		{
			Name:         "OCaml",
			Aliases:      []string{"ocaml", "ml"},
			Extensions:   []string{".ml", ".mli"},
			BlockComment: [2]string{"(*", "*)"},
			Brackets:     stdBrackets,
			AutoClose:    stdAutoClose(`"`),
			TabSize:      2,
			Limn:         "ocaml",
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
			Limn:         "perl",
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
			Limn:         "groovy",
		},
		{
			Name:        "LaTeX",
			Aliases:     []string{"latex", "tex"},
			Extensions:  []string{".tex", ".sty", ".cls"},
			LineComment: "%",
			Brackets:    stdBrackets,
			AutoClose:   stdAutoClose(`"`),
			TabSize:     2,
			Limn:        "tex",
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
			Limn:         "typst",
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
			Limn:         "glsl",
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
			Limn:         "wgsl",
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
			Limn:         "fish",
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
			Limn:         "gdscript",
		},
		{
			Name:        "Gleam",
			Aliases:     []string{"gleam"},
			Extensions:  []string{".gleam"},
			LineComment: "//",
			Brackets:    stdBrackets,
			AutoClose:   stdAutoClose(`"`),
			TabSize:     2,
			Limn:        "gleam",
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
			Limn:         "odin",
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
			Limn:         "nim",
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
			Limn:         "julia",
		},
		{
			Name:        "Clojure",
			Aliases:     []string{"clojure", "clj"},
			Extensions:  []string{".clj", ".cljs", ".cljc", ".edn"},
			LineComment: ";",
			Brackets:    stdBrackets,
			AutoClose:   stdAutoClose(`"`),
			TabSize:     2,
			Limn:        "clojure",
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
			Limn:        "dotenv",
		},
		{
			Name:       "Log",
			Aliases:    []string{"log"},
			Extensions: []string{".log"},
			TabSize:    4,
			Limn:       "log",
		},
	}
}
