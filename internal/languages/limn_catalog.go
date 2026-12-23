package languages

import (
	"strings"
	"unicode"
)

// limnToMyGoName aligns limn grammar names with MyGo's canonical language names
// so built-in editor metadata, keyword completion, snippets, and symbol scanners
// stay unified without duplicate entries.
var limnToMyGoName = map[string]string{
	"go":      "Go",
	"js":      "JavaScript",
	"ts":      "TypeScript",
	"json":    "JSON",
	"py":      "Python",
	"rs":      "Rust",
	"c":       "C",
	"cpp":     "C++",
	"java":    "Java",
	"kt":      "Kotlin",
	"scala":   "Scala",
	"swift":   "Swift",
	"dart":    "Dart",
	"cs":      "C#",
	"bash":    "Shell",
	"yaml":    "YAML",
	"toml":    "TOML",
	"sql":     "SQL",
	"r":       "R",
	"rb":      "Ruby",
	"lua":     "Lua",
	"php":     "PHP",
	"css":     "CSS",
	"html":    "HTML",
	"xml":     "XML",
	"md":      "Markdown",
	"diff":    "Diff",
	"docker":  "Dockerfile",
	"make":    "Makefile",
	"proto":   "Protobuf",
	"graphql": "GraphQL",
	"zig":     "Zig",
	"nix":     "Nix",
	"hcl":     "HCL",
	"jinja":   "Jinja",
	"erb":     "ERB",
	"svelte":  "Svelte",
}

type limnLangMeta struct {
	DisplayName  string
	Extensions   []string
	Filenames    []string
	Interpreters []string
	LineComment  string
	BlockComment [2]string
}

// limnCatalog provides display names, file extensions, exact filenames, and
// comment metadata for limn grammars beyond MyGo built-ins and MTE Tier-2 overrides.
var limnCatalog = map[string]limnLangMeta{
	"abap":          {DisplayName: "ABAP", Extensions: []string{".abap"}, LineComment: `"`},
	"ada":           {DisplayName: "Ada", Extensions: []string{".ada", ".adb", ".ads"}, LineComment: "--"},
	"ahk":           {DisplayName: "AutoHotkey", Extensions: []string{".ahk"}, LineComment: ";", BlockComment: [2]string{"/*", "*/"}},
	"angular":       {DisplayName: "Angular", Extensions: []string{".component.html", ".ng.html"}, BlockComment: [2]string{"<!--", "-->"}},
	"antlr":         {DisplayName: "ANTLR", Extensions: []string{".g4"}, LineComment: "//", BlockComment: [2]string{"/*", "*/"}},
	"apache":        {DisplayName: "Apache", Extensions: []string{".apacheconf"}, Filenames: []string{".htaccess", "httpd.conf"}, LineComment: "#"},
	"apex":          {DisplayName: "Apex", Extensions: []string{".apex", ".trigger"}, LineComment: "//", BlockComment: [2]string{"/*", "*/"}},
	"applescript":   {DisplayName: "AppleScript", Extensions: []string{".applescript", ".scpt"}, LineComment: "--", BlockComment: [2]string{"(*", "*)"}},
	"arkts":         {DisplayName: "ArkTS", Extensions: []string{".ets"}, LineComment: "//", BlockComment: [2]string{"/*", "*/"}},
	"asciidoc":      {DisplayName: "AsciiDoc", Extensions: []string{".adoc", ".asciidoc"}, LineComment: "//"},
	"asl":           {DisplayName: "ASL", Extensions: []string{".asl", ".dsl"}, LineComment: "//", BlockComment: [2]string{"/*", "*/"}},
	"asm":           {DisplayName: "Assembly", Extensions: []string{".asm", ".s", ".nasm"}, LineComment: ";"},
	"awk":           {DisplayName: "AWK", Extensions: []string{".awk"}, Interpreters: []string{"awk", "gawk", "mawk"}, LineComment: "#"},
	"bat":           {DisplayName: "Batch", Extensions: []string{".bat", ".cmd"}, LineComment: "REM"},
	"beancount":     {DisplayName: "Beancount", Extensions: []string{".beancount", ".bean"}, LineComment: ";"},
	"bibtex":        {DisplayName: "BibTeX", Extensions: []string{".bib"}, LineComment: "%"},
	"bicep":         {DisplayName: "Bicep", Extensions: []string{".bicep"}, LineComment: "//", BlockComment: [2]string{"/*", "*/"}},
	"blade":         {DisplayName: "Blade", Extensions: []string{".blade.php"}, BlockComment: [2]string{"{{--", "--}}"}},
	"c3":            {DisplayName: "C3", Extensions: []string{".c3", ".c3i"}, LineComment: "//", BlockComment: [2]string{"/*", "*/"}},
	"caddy":         {DisplayName: "Caddyfile", Extensions: []string{".caddy"}, Filenames: []string{"Caddyfile"}, LineComment: "#"},
	"cairo":         {DisplayName: "Cairo", Extensions: []string{".cairo"}, LineComment: "//"},
	"cangjie":       {DisplayName: "Cangjie", Extensions: []string{".cj"}, LineComment: "//", BlockComment: [2]string{"/*", "*/"}},
	"cobol":         {DisplayName: "COBOL", Extensions: []string{".cob", ".cbl", ".cpy"}, LineComment: "*>"},
	"codeowners":    {DisplayName: "CODEOWNERS", Filenames: []string{"CODEOWNERS"}, LineComment: "#"},
	"codeql":        {DisplayName: "CodeQL", Extensions: []string{".ql", ".qll"}, LineComment: "//", BlockComment: [2]string{"/*", "*/"}},
	"coffee":        {DisplayName: "CoffeeScript", Extensions: []string{".coffee", ".cson"}, LineComment: "#", BlockComment: [2]string{"###", "###"}},
	"coq":           {DisplayName: "Coq", Extensions: []string{".v"}, BlockComment: [2]string{"(*", "*)"}},
	"crystal":       {DisplayName: "Crystal", Extensions: []string{".cr"}, Interpreters: []string{"crystal"}, LineComment: "#"},
	"csv":           {DisplayName: "CSV", Extensions: []string{".csv"}},
	"cue":           {DisplayName: "CUE", Extensions: []string{".cue"}, LineComment: "//"},
	"cypher":        {DisplayName: "Cypher", Extensions: []string{".cypher", ".cql"}, LineComment: "//", BlockComment: [2]string{"/*", "*/"}},
	"d":             {DisplayName: "D", Extensions: []string{".d"}, LineComment: "//", BlockComment: [2]string{"/*", "*/"}},
	"dts":           {DisplayName: "DeviceTree", Extensions: []string{".dts", ".dtsi", ".dtso"}, LineComment: "//", BlockComment: [2]string{"/*", "*/"}},
	"elm":           {DisplayName: "Elm", Extensions: []string{".elm"}, LineComment: "--", BlockComment: [2]string{"{-", "-}"}},
	"erlang":        {DisplayName: "Erlang", Extensions: []string{".erl", ".hrl"}, Interpreters: []string{"escript"}, LineComment: "%"},
	"fortran":       {DisplayName: "Fortran", Extensions: []string{".f90", ".f95", ".f03", ".f08", ".f77", ".f", ".for"}, LineComment: "!"},
	"fsharp":        {DisplayName: "F#", Extensions: []string{".fs", ".fsx", ".fsi"}, LineComment: "//", BlockComment: [2]string{"(*", "*)"}},
	"gdshader":      {DisplayName: "GDShader", Extensions: []string{".gdshader", ".gdshaderinc"}, LineComment: "//", BlockComment: [2]string{"/*", "*/"}},
	"gherkin":       {DisplayName: "Gherkin", Extensions: []string{".feature"}, LineComment: "#"},
	"git-commit":    {DisplayName: "Git Commit", Filenames: []string{"COMMIT_EDITMSG", "MERGE_MSG"}, LineComment: "#"},
	"git-rebase":    {DisplayName: "Git Rebase", Filenames: []string{"git-rebase-todo"}, LineComment: "#"},
	"gitattributes": {DisplayName: "Git Attributes", Filenames: []string{".gitattributes"}, LineComment: "#"},
	"gitignore":     {DisplayName: "Git Ignore", Extensions: []string{".gitignore"}, Filenames: []string{".gitignore", ".dockerignore", ".npmignore", ".prettierignore", ".eslintignore", ".ignore"}, LineComment: "#"},
	"gn":            {DisplayName: "GN", Extensions: []string{".gn", ".gni"}, LineComment: "#"},
	"hack":          {DisplayName: "Hack", Extensions: []string{".hack", ".hhi"}, LineComment: "//", BlockComment: [2]string{"/*", "*/"}},
	"haml":          {DisplayName: "Haml", Extensions: []string{".haml"}, LineComment: "-#"},
	"handlebars":    {DisplayName: "Handlebars", Extensions: []string{".hbs", ".handlebars", ".mustache"}, BlockComment: [2]string{"{{!", "}}"}},
	"haxe":          {DisplayName: "Haxe", Extensions: []string{".hx"}, LineComment: "//", BlockComment: [2]string{"/*", "*/"}},
	"hlsl":          {DisplayName: "HLSL", Extensions: []string{".hlsl", ".hlsli", ".fx"}, LineComment: "//", BlockComment: [2]string{"/*", "*/"}},
	"http":          {DisplayName: "HTTP", Extensions: []string{".http", ".rest"}, LineComment: "#"},
	"hurl":          {DisplayName: "Hurl", Extensions: []string{".hurl"}, LineComment: "#"},
	"ini":           {DisplayName: "INI", Extensions: []string{".ini", ".cfg", ".conf", ".properties"}, Filenames: []string{".editorconfig", ".gitconfig", ".gitmodules"}, LineComment: "#"},
	"jai":           {DisplayName: "Jai", Extensions: []string{".jai"}, LineComment: "//", BlockComment: [2]string{"/*", "*/"}},
	"jq":            {DisplayName: "jq", Extensions: []string{".jq"}, Interpreters: []string{"jq"}, LineComment: "#"},
	"jsonnet":       {DisplayName: "Jsonnet", Extensions: []string{".jsonnet", ".libsonnet"}, LineComment: "//", BlockComment: [2]string{"/*", "*/"}},
	"jsx":           {DisplayName: "JSX", Extensions: []string{".jsx"}, LineComment: "//", BlockComment: [2]string{"/*", "*/"}},
	"just":          {DisplayName: "Just", Extensions: []string{".just"}, Filenames: []string{"Justfile", "justfile", ".justfile"}, LineComment: "#"},
	"kdl":           {DisplayName: "KDL", Extensions: []string{".kdl"}, LineComment: "//", BlockComment: [2]string{"/*", "*/"}},
	"kusto":         {DisplayName: "Kusto", Extensions: []string{".kql", ".csl"}, LineComment: "//"},
	"lean":          {DisplayName: "Lean", Extensions: []string{".lean"}, LineComment: "--", BlockComment: [2]string{"/-", "-/"}},
	"lineform":      {DisplayName: "Lineform", Extensions: []string{".lf"}, LineComment: "#"},
	"liquid":        {DisplayName: "Liquid", Extensions: []string{".liquid"}},
	"lisp":          {DisplayName: "Common Lisp", Extensions: []string{".lisp", ".lsp", ".cl", ".el"}, LineComment: ";", BlockComment: [2]string{"#|", "|#"}},
	"llvm":          {DisplayName: "LLVM IR", Extensions: []string{".ll"}, LineComment: ";"},
	"luau":          {DisplayName: "Luau", Extensions: []string{".luau"}, LineComment: "--", BlockComment: [2]string{"--[[", "]]"}},
	"matlab":        {DisplayName: "MATLAB", Extensions: []string{".matlab"}, LineComment: "%", BlockComment: [2]string{"%{", "%}"}},
	"mdx":           {DisplayName: "MDX", Extensions: []string{".mdx"}, BlockComment: [2]string{"{/*", "*/}"}},
	"mermaid":       {DisplayName: "Mermaid", Extensions: []string{".mmd", ".mermaid"}, LineComment: "%%"},
	"meson":         {DisplayName: "Meson", Filenames: []string{"meson.build", "meson_options.txt", "meson.options"}, LineComment: "#"},
	"mojo":          {DisplayName: "Mojo", Extensions: []string{".mojo", ".🔥"}, LineComment: "#"},
	"moonbit":       {DisplayName: "MoonBit", Extensions: []string{".mbt"}, LineComment: "//"},
	"move":          {DisplayName: "Move", Extensions: []string{".move"}, LineComment: "//", BlockComment: [2]string{"/*", "*/"}},
	"nu":            {DisplayName: "Nushell", Extensions: []string{".nu"}, Interpreters: []string{"nu"}, LineComment: "#"},
	"nunjucks":      {DisplayName: "Nunjucks", Extensions: []string{".njk"}, BlockComment: [2]string{"{#", "#}"}},
	"objc":          {DisplayName: "Objective-C", Extensions: []string{".m"}, LineComment: "//", BlockComment: [2]string{"/*", "*/"}},
	"objcpp":        {DisplayName: "Objective-C++", Extensions: []string{".mm"}, LineComment: "//", BlockComment: [2]string{"/*", "*/"}},
	"openscad":      {DisplayName: "OpenSCAD", Extensions: []string{".scad"}, LineComment: "//", BlockComment: [2]string{"/*", "*/"}},
	"org":           {DisplayName: "Org", Extensions: []string{".org"}, LineComment: "#"},
	"pascal":        {DisplayName: "Pascal", Extensions: []string{".pas", ".dpr"}, LineComment: "//", BlockComment: [2]string{"{", "}"}},
	"pkl":           {DisplayName: "Pkl", Extensions: []string{".pkl"}, LineComment: "//", BlockComment: [2]string{"/*", "*/"}},
	"po":            {DisplayName: "Gettext PO", Extensions: []string{".po", ".pot"}, LineComment: "#"},
	"prolog":        {DisplayName: "Prolog", Extensions: []string{".plg", ".pro"}, LineComment: "%", BlockComment: [2]string{"/*", "*/"}},
	"pug":           {DisplayName: "Pug", Extensions: []string{".pug", ".jade"}, LineComment: "//"},
	"puppet":        {DisplayName: "Puppet", Extensions: []string{".pp"}, LineComment: "#"},
	"purescript":    {DisplayName: "PureScript", Extensions: []string{".purs"}, LineComment: "--", BlockComment: [2]string{"{-", "-}"}},
	"qml":           {DisplayName: "QML", Extensions: []string{".qml"}, LineComment: "//", BlockComment: [2]string{"/*", "*/"}},
	"raku":          {DisplayName: "Raku", Extensions: []string{".raku", ".rakumod", ".p6"}, Interpreters: []string{"raku", "perl6"}, LineComment: "#"},
	"razor":         {DisplayName: "Razor", Extensions: []string{".cshtml", ".razor"}, BlockComment: [2]string{"@*", "*@"}},
	"regex":         {DisplayName: "RegExp", Extensions: []string{".regex"}},
	"ron":           {DisplayName: "RON", Extensions: []string{".ron"}, LineComment: "//", BlockComment: [2]string{"/*", "*/"}},
	"rst":           {DisplayName: "reStructuredText", Extensions: []string{".rst"}},
	"sass":          {DisplayName: "Sass", Extensions: []string{".sass"}, LineComment: "//"},
	"scheme":        {DisplayName: "Scheme", Extensions: []string{".scm", ".ss", ".rkt"}, LineComment: ";", BlockComment: [2]string{"#|", "|#"}},
	"shaderlab":     {DisplayName: "ShaderLab", Extensions: []string{".shader"}, LineComment: "//", BlockComment: [2]string{"/*", "*/"}},
	"smithy":        {DisplayName: "Smithy", Extensions: []string{".smithy"}, LineComment: "//"},
	"sparql":        {DisplayName: "SPARQL", Extensions: []string{".rq", ".sparql"}, LineComment: "#"},
	"ssh-config":    {DisplayName: "SSH Config", Filenames: []string{"ssh_config", "sshd_config"}, LineComment: "#"},
	"stylus":        {DisplayName: "Stylus", Extensions: []string{".styl"}, LineComment: "//", BlockComment: [2]string{"/*", "*/"}},
	"surrealql":     {DisplayName: "SurrealQL", Extensions: []string{".surql"}, LineComment: "--"},
	"svg":           {DisplayName: "SVG", Extensions: []string{".svg"}, BlockComment: [2]string{"<!--", "-->"}},
	"tcl":           {DisplayName: "Tcl", Extensions: []string{".tcl"}, Interpreters: []string{"tclsh", "wish"}, LineComment: "#"},
	"templ":         {DisplayName: "Templ", Extensions: []string{".templ"}, LineComment: "//", BlockComment: [2]string{"/*", "*/"}},
	"tex":           {DisplayName: "LaTeX"},
	"thrift":        {DisplayName: "Thrift", Extensions: []string{".thrift"}, LineComment: "//", BlockComment: [2]string{"/*", "*/"}},
	"tsv":           {DisplayName: "TSV", Extensions: []string{".tsv"}},
	"turtle":        {DisplayName: "Turtle", Extensions: []string{".ttl"}, LineComment: "#"},
	"twig":          {DisplayName: "Twig", Extensions: []string{".twig"}, BlockComment: [2]string{"{#", "#}"}},
	"typespec":      {DisplayName: "TypeSpec", Extensions: []string{".tsp"}, LineComment: "//", BlockComment: [2]string{"/*", "*/"}},
	"v":             {DisplayName: "V", Extensions: []string{".vsh"}, LineComment: "//", BlockComment: [2]string{"/*", "*/"}},
	"vala":          {DisplayName: "Vala", Extensions: []string{".vala", ".vapi"}, LineComment: "//", BlockComment: [2]string{"/*", "*/"}},
	"vb":            {DisplayName: "Visual Basic", Extensions: []string{".vb", ".vbs", ".vba"}, LineComment: "'"},
	"verilog":       {DisplayName: "Verilog", Extensions: []string{".sv", ".svh", ".vh"}, LineComment: "//", BlockComment: [2]string{"/*", "*/"}},
	"vhdl":          {DisplayName: "VHDL", Extensions: []string{".vhd", ".vhdl"}, LineComment: "--"},
	"vim":           {DisplayName: "Vim Script", Extensions: []string{".vim"}, Filenames: []string{".vimrc", "vimrc"}, LineComment: `"`},
	"vyper":         {DisplayName: "Vyper", Extensions: []string{".vy"}, LineComment: "#"},
	"wat":           {DisplayName: "WebAssembly", Extensions: []string{".wat", ".wast"}, LineComment: ";;", BlockComment: [2]string{"(;", ";)"}},
	"wikitext":      {DisplayName: "Wikitext", Extensions: []string{".wiki", ".mediawiki"}, BlockComment: [2]string{"<!--", "-->"}},
	"wit":           {DisplayName: "WIT", Extensions: []string{".wit"}, LineComment: "//", BlockComment: [2]string{"/*", "*/"}},
	"wolfram":       {DisplayName: "Wolfram", Extensions: []string{".wl", ".wls"}, BlockComment: [2]string{"(*", "*)"}},
	"wxml":          {DisplayName: "WXML", Extensions: []string{".wxml"}, BlockComment: [2]string{"<!--", "-->"}},
}

// mygoShadowedExts lists extensions inherited from MyGo built-ins that belong
// to dedicated limn or MTE languages and should not be claimed by the host entry.
var mygoShadowedExts = map[string]map[string]bool{
	"js":   {".jsx": true},
	"ts":   {".tsx": true},
	"html": {".vue": true},
	"md":   {".mdx": true},
	"css":  {".scss": true, ".sass": true},
	"cpp":  {".m": true, ".mm": true},
	"xml":  {".svg": true},
	"toml": {".ini": true, ".cfg": true, ".conf": true, ".properties": true, ".editorconfig": true},
	"bash": {".fish": true},
}

var mygoShadowedFiles = map[string]map[string]bool{
	"toml": {".gitconfig": true},
}

func filterShadowedMyGoExts(limnName string, exts []string) []string {
	drop := mygoShadowedExts[limnName]
	out := make([]string, 0, len(exts))
	for _, ext := range exts {
		if drop[strings.ToLower(ext)] {
			continue
		}
		out = append(out, ext)
	}
	return out
}

func filterShadowedMyGoFiles(limnName string, files []string) []string {
	drop := mygoShadowedFiles[limnName]
	out := make([]string, 0, len(files))
	for _, f := range files {
		if drop[f] {
			continue
		}
		out = append(out, f)
	}
	return out
}

func limnDisplayName(name string) string {
	if mapped, ok := limnToMyGoName[name]; ok {
		return mapped
	}
	if meta, ok := limnCatalog[name]; ok && meta.DisplayName != "" {
		return meta.DisplayName
	}
	parts := strings.FieldsFunc(name, func(r rune) bool { return r == '-' || r == '_' })
	for i, p := range parts {
		if p == "" {
			continue
		}
		runes := []rune(p)
		runes[0] = unicode.ToUpper(runes[0])
		parts[i] = string(runes)
	}
	if len(parts) == 0 {
		return name
	}
	return strings.Join(parts, " ")
}
