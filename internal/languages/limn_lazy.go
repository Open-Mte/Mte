package languages

import (
	"strings"
	"sync"

	"ekesti.dev/limn"
	limnlang "ekesti.dev/limn/lang"
)

type dynamicEmbedKind uint8

const (
	embedNone dynamicEmbedKind = iota
	embedMarkdown
	embedMDX
	embedAsciiDoc
	embedTypst
	embedOrg
	embedHurl
)

// limnBuiltinSpec describes a built-in ekesti.dev/limn grammar without
// triggering vm.BuildGrammar until the language is actually highlighted.
type limnBuiltinSpec struct {
	name          string
	load          func() *limn.Grammar
	aliases       []string
	markupEmbeds  bool             // needs the 8 markup <script>/<style> embedded grammars
	embeds        []string         // additional static embedLookup targets
	dynamicEmbeds dynamicEmbedKind // dynamic fenced blocks (md, mdx, asciidoc, typst, org, hurl)

	embedOnce sync.Once
	embedReg  *limn.Registry
}

var (
	limnIndexOnce sync.Once
	limnSpecByKey map[string]*limnBuiltinSpec

	markupEmbedOnce sync.Once
	markupEmbedReg  *limn.Registry

	sharedDynamicEmbeds = &dynamicEmbedPool{
		loaded: make(map[string]bool),
	}
)

var markupEmbedNames = []string{"js", "ts", "tsx", "jsx", "json", "css", "scss", "sass"}

type dynamicEmbedPool struct {
	mu     sync.RWMutex
	loaded map[string]bool
	reg    *limn.Registry
}

func (p *dynamicEmbedPool) ensure(kind dynamicEmbedKind, text string) *limn.Registry {
	if kind == embedNone {
		return nil
	}
	var want []string
	addLang := func(raw string) {
		spec := lookupLimnSpec(raw)
		if spec == nil {
			return
		}
		want = append(want, spec.name)
		if spec.markupEmbeds {
			want = append(want, markupEmbedNames...)
		}
		for _, dep := range spec.embeds {
			if ds := lookupLimnSpec(dep); ds != nil {
				want = append(want, ds.name)
			}
		}
	}
	collectDynamicEmbeds(kind, text, addLang)

	p.mu.RLock()
	var missing []string
	for _, name := range want {
		if !p.loaded[name] {
			missing = append(missing, name)
		}
	}
	cur := p.reg
	p.mu.RUnlock()
	if len(missing) == 0 {
		return cur
	}

	p.mu.Lock()
	defer p.mu.Unlock()
	var add []*limn.Grammar
	for _, name := range missing {
		if p.loaded[name] {
			continue
		}
		if spec := lookupLimnSpec(name); spec != nil {
			p.loaded[name] = true
			add = append(add, spec.load())
		}
	}
	if len(add) > 0 {
		if p.reg == nil {
			p.reg = limn.NewRegistry(add...)
		} else {
			p.reg = p.reg.With(add...)
		}
	}
	return p.reg
}

func collectDynamicEmbeds(kind dynamicEmbedKind, text string, emit func(string)) {
	switch kind {
	case embedMDX:
		emit("tsx")
	}
	if (kind == embedMarkdown || kind == embedMDX) && strings.HasPrefix(text, "---") {
		if len(text) == 3 || text[3] == '\n' || text[3] == '\r' {
			emit("yaml")
		}
	}

	for pos := 0; pos < len(text); {
		nl := strings.IndexByte(text[pos:], '\n')
		var line string
		if nl < 0 {
			line = text[pos:]
			pos = len(text)
		} else {
			line = text[pos : pos+nl]
			pos += nl + 1
		}
		trimmed := strings.TrimLeft(line, " \t>")
		if trimmed == "" {
			continue
		}
		switch kind {
		case embedMarkdown, embedMDX:
			if c := trimmed[0]; c == '`' || c == '~' {
				if lang := extractFenceLang(trimmed, c); lang != "" {
					emit(lang)
				}
			} else if kind == embedMarkdown && trimmed[0] == '<' {
				if hasPrefixFoldASCII(trimmed, "<script") || hasPrefixFoldASCII(trimmed, "<style") {
					for _, m := range markupEmbedNames {
						emit(m)
					}
				}
			}
		case embedTypst, embedHurl:
			for i := 0; i < len(line); {
				idx := strings.Index(line[i:], "```")
				if idx < 0 {
					break
				}
				if lang := extractFenceLang(line[i+idx:], '`'); lang != "" {
					emit(lang)
				}
				i += idx + 3
			}
		case embedAsciiDoc:
			if trimmed[0] == '[' {
				if lang := extractAsciiDocLang(trimmed); lang != "" {
					emit(lang)
				}
			}
		case embedOrg:
			if hasPrefixFoldASCII(trimmed, "#+begin_src") {
				rest := strings.TrimLeft(trimmed[len("#+begin_src"):], " \t")
				if lang := extractWord(rest); lang != "" {
					emit(lang)
				}
			}
		}
	}
}

func extractFenceLang(s string, ch byte) string {
	n := 0
	for n < len(s) && s[n] == ch {
		n++
	}
	if n < 3 {
		return ""
	}
	rest := strings.TrimLeft(s[n:], " \t")
	return extractWord(rest)
}

func extractAsciiDocLang(s string) string {
	rest := s[1:]
	if hasPrefixFoldASCII(rest, "source") {
		rest = strings.TrimLeft(rest[len("source"):], " \t")
	}
	if len(rest) == 0 || rest[0] != ',' {
		return ""
	}
	rest = strings.TrimLeft(rest[1:], " \t")
	return extractWord(rest)
}

func extractWord(s string) string {
	end := 0
	for end < len(s) {
		c := s[end]
		if c == ' ' || c == '\t' || c == '\r' || c == ',' || c == '{' || c == ']' || c == '`' || c == '~' {
			break
		}
		end++
	}
	return s[:end]
}

func hasPrefixFoldASCII(s, prefix string) bool {
	if len(s) < len(prefix) {
		return false
	}
	for i := 0; i < len(prefix); i++ {
		a, b := s[i], prefix[i]
		if a >= 'A' && a <= 'Z' {
			a += 'a' - 'A'
		}
		if b >= 'A' && b <= 'Z' {
			b += 'a' - 'A'
		}
		if a != b {
			return false
		}
	}
	return true
}

func markupEmbedRegistry() *limn.Registry {
	markupEmbedOnce.Do(func() {
		markupEmbedReg = limn.NewRegistry(
			limnlang.JS(),
			limnlang.TS(),
			limnlang.TSX(),
			limnlang.JSX(),
			limnlang.JSON(),
			limnlang.CSS(),
			limnlang.SCSS(),
			limnlang.Sass(),
		)
	})
	return markupEmbedReg
}

func (s *limnBuiltinSpec) registry() *limn.Registry {
	if s == nil || s.dynamicEmbeds != embedNone {
		return nil
	}
	if !s.markupEmbeds && len(s.embeds) == 0 {
		return nil
	}
	if s.markupEmbeds && len(s.embeds) == 0 {
		return markupEmbedRegistry()
	}
	s.embedOnce.Do(func() {
		var grammars []*limn.Grammar
		if s.markupEmbeds {
			grammars = append(grammars,
				limnlang.JS(),
				limnlang.TS(),
				limnlang.TSX(),
				limnlang.JSX(),
				limnlang.JSON(),
				limnlang.CSS(),
				limnlang.SCSS(),
				limnlang.Sass(),
			)
		}
		for _, dep := range s.embeds {
			if target := lookupLimnSpec(dep); target != nil {
				grammars = append(grammars, target.load())
			}
		}
		s.embedReg = limn.NewRegistry(grammars...)
	})
	return s.embedReg
}

func lookupLimnSpec(key string) *limnBuiltinSpec {
	key = strings.ToLower(strings.TrimSpace(key))
	if key == "" {
		return nil
	}
	limnIndexOnce.Do(func() {
		m := make(map[string]*limnBuiltinSpec, len(limnBuiltinSpecs)*2)
		for i := range limnBuiltinSpecs {
			spec := &limnBuiltinSpecs[i]
			m[spec.name] = spec
			for _, a := range spec.aliases {
				if a != "" {
					m[strings.ToLower(a)] = spec
				}
			}
		}
		limnSpecByKey = m
	})
	return limnSpecByKey[key]
}

// limnBuiltinSpecs mirrors limnlang.All() (excluding "plain") so MTE can
// register metadata and resolve names/aliases at startup with zero grammar
// compilation, compiling each VM lazily on first highlight.
var limnBuiltinSpecs = []limnBuiltinSpec{
	{name: "abap", load: limnlang.ABAP},
	{name: "ada", load: limnlang.Ada, aliases: []string{"adb", "ads"}},
	{name: "ahk", load: limnlang.AHK, aliases: []string{"autohotkey", "ahk1", "ahk2"}},
	{name: "angular", load: limnlang.Angular, aliases: []string{"angular-html", "ng-html", "ng"}, markupEmbeds: true},
	{name: "antlr", load: limnlang.Antlr, aliases: []string{"g4"}},
	{name: "apache", load: limnlang.Apache, aliases: []string{"htaccess", "apacheconf", "httpd"}},
	{name: "apex", load: limnlang.Apex},
	{name: "applescript", load: limnlang.Applescript},
	{name: "arkts", load: limnlang.Arkts, aliases: []string{"ets"}},
	{name: "asciidoc", load: limnlang.AsciiDoc, aliases: []string{"adoc", "asciidoctor"}, dynamicEmbeds: embedAsciiDoc},
	{name: "asl", load: limnlang.Asl, aliases: []string{"acpi", "dsl"}},
	{name: "asm", load: limnlang.Asm, aliases: []string{"s", "nasm", "assembly", "mipsasm", "mips", "riscv"}},
	{name: "astro", load: limnlang.Astro, markupEmbeds: true},
	{name: "awk", load: limnlang.Awk, aliases: []string{"gawk"}},
	{name: "bash", load: limnlang.Bash, aliases: []string{"sh", "shell", "zsh", "console"}},
	{name: "bat", load: limnlang.Bat, aliases: []string{"cmd", "batch", "dos"}},
	{name: "beancount", load: limnlang.Beancount},
	{name: "bibtex", load: limnlang.Bibtex, aliases: []string{"bib"}},
	{name: "bicep", load: limnlang.Bicep},
	{name: "blade", load: limnlang.Blade, aliases: []string{"laravel-blade"}, markupEmbeds: true, embeds: []string{"php"}},
	{name: "c", load: limnlang.C, aliases: []string{"h"}},
	{name: "c3", load: limnlang.C3},
	{name: "caddy", load: limnlang.Caddy, aliases: []string{"caddyfile"}},
	{name: "cairo", load: limnlang.Cairo},
	{name: "cangjie", load: limnlang.Cangjie, aliases: []string{"cj"}},
	{name: "clojure", load: limnlang.Clojure, aliases: []string{"clj", "cljs", "cljc", "edn"}},
	{name: "cmake", load: limnlang.CMake},
	{name: "cobol", load: limnlang.Cobol, aliases: []string{"cob"}},
	{name: "codeowners", load: limnlang.Codeowners},
	{name: "codeql", load: limnlang.CodeQL, aliases: []string{"ql"}},
	{name: "coffee", load: limnlang.Coffee, aliases: []string{"coffeescript"}},
	{name: "coq", load: limnlang.Coq, aliases: []string{"rocq"}},
	{name: "cpp", load: limnlang.CPP, aliases: []string{"c++", "cc", "cxx", "hpp", "cu", "cuh", "ino", "hh", "hxx"}},
	{name: "crystal", load: limnlang.Crystal, aliases: []string{"cr"}},
	{name: "cs", load: limnlang.CS, aliases: []string{"csharp", "c#"}},
	{name: "css", load: limnlang.CSS, aliases: []string{"wxss", "qss"}},
	{name: "csv", load: limnlang.CSV},
	{name: "cue", load: limnlang.CUE},
	{name: "cypher", load: limnlang.Cypher, aliases: []string{"cql"}},
	{name: "d", load: limnlang.D, aliases: []string{"dlang"}},
	{name: "dart", load: limnlang.Dart},
	{name: "diff", load: limnlang.Diff, aliases: []string{"patch"}},
	{name: "docker", load: limnlang.Docker, aliases: []string{"dockerfile"}},
	{name: "dotenv", load: limnlang.Dotenv, aliases: []string{"env"}},
	{name: "dts", load: limnlang.Dts, aliases: []string{"devicetree", "dtsi", "dtso"}},
	{name: "elixir", load: limnlang.Elixir, aliases: []string{"ex", "exs"}},
	{name: "elm", load: limnlang.Elm},
	{name: "erb", load: limnlang.ERB, aliases: []string{"rhtml"}, markupEmbeds: true, embeds: []string{"rb"}},
	{name: "erlang", load: limnlang.Erlang, aliases: []string{"erl", "hrl"}},
	{name: "fish", load: limnlang.Fish},
	{name: "fortran", load: limnlang.Fortran, aliases: []string{"f90", "f95", "f03", "f77"}},
	{name: "fsharp", load: limnlang.Fsharp, aliases: []string{"fs", "fsx", "fsi"}},
	{name: "gdscript", load: limnlang.Gdscript, aliases: []string{"gd"}},
	{name: "gdshader", load: limnlang.Gdshader},
	{name: "gherkin", load: limnlang.Gherkin, aliases: []string{"cucumber"}},
	{name: "git-commit", load: limnlang.GitCommit, aliases: []string{"gitcommit"}},
	{name: "git-rebase", load: limnlang.GitRebase, aliases: []string{"gitrebase"}},
	{name: "gitattributes", load: limnlang.Gitattributes, aliases: []string{"git-attributes"}},
	{name: "gitignore", load: limnlang.Gitignore, aliases: []string{"ignore", "dockerignore", "npmignore", "prettierignore", "eslintignore", "stylelintignore", "containerignore", "hgignore"}},
	{name: "gleam", load: limnlang.Gleam},
	{name: "glsl", load: limnlang.GLSL, aliases: []string{"vert", "frag"}},
	{name: "gn", load: limnlang.GN},
	{name: "go", load: limnlang.Go, aliases: []string{"golang"}},
	{name: "graphql", load: limnlang.GraphQL, aliases: []string{"gql"}},
	{name: "groovy", load: limnlang.Groovy, aliases: []string{"gradle", "jenkinsfile"}},
	{name: "hack", load: limnlang.Hack},
	{name: "haml", load: limnlang.Haml, embeds: []string{"rb"}},
	{name: "handlebars", load: limnlang.Handlebars, aliases: []string{"hbs", "mustache"}, markupEmbeds: true},
	{name: "haskell", load: limnlang.Haskell, aliases: []string{"hs"}},
	{name: "haxe", load: limnlang.Haxe, aliases: []string{"hx"}},
	{name: "hcl", load: limnlang.HCL, aliases: []string{"terraform", "tf", "tfvars", "tofu"}},
	{name: "hlsl", load: limnlang.HLSL, aliases: []string{"fx", "hlsli"}},
	{name: "html", load: limnlang.HTML, aliases: []string{"htm", "xhtml"}, markupEmbeds: true},
	{name: "http", load: limnlang.HTTP, markupEmbeds: true, embeds: []string{"html", "xml"}},
	{name: "hurl", load: limnlang.Hurl, dynamicEmbeds: embedHurl},
	{name: "ini", load: limnlang.INI, aliases: []string{"conf", "cfg", "properties", "editorconfig", "gitconfig", "gitmodules", "dosini", "systemd", "desktop", "reg"}},
	{name: "jai", load: limnlang.Jai},
	{name: "java", load: limnlang.Java},
	{name: "jinja", load: limnlang.Jinja, aliases: []string{"jinja2", "j2"}, markupEmbeds: true},
	{name: "jq", load: limnlang.JQ},
	{name: "js", load: limnlang.JS, aliases: []string{"javascript", "mjs", "cjs"}},
	{name: "json", load: limnlang.JSON, aliases: []string{"jsonc", "json5", "jsonl", "ndjson"}},
	{name: "jsonnet", load: limnlang.Jsonnet, aliases: []string{"libsonnet"}},
	{name: "jsx", load: limnlang.JSX},
	{name: "julia", load: limnlang.Julia, aliases: []string{"jl"}},
	{name: "just", load: limnlang.Just, aliases: []string{"justfile"}},
	{name: "kdl", load: limnlang.KDL},
	{name: "kt", load: limnlang.KT, aliases: []string{"kotlin", "kts"}},
	{name: "kusto", load: limnlang.Kusto, aliases: []string{"kql"}},
	{name: "lean", load: limnlang.Lean, aliases: []string{"lean4"}},
	{name: "lineform", load: limnlang.Lineform, aliases: []string{"lf"}},
	{name: "liquid", load: limnlang.Liquid, markupEmbeds: true},
	{name: "lisp", load: limnlang.Lisp, aliases: []string{"common-lisp", "cl", "el", "elisp"}},
	{name: "llvm", load: limnlang.LLVM, aliases: []string{"ll", "llvm-ir"}},
	{name: "log", load: limnlang.Log, aliases: []string{"logs"}},
	{name: "lua", load: limnlang.Lua},
	{name: "luau", load: limnlang.Luau},
	{name: "make", load: limnlang.Make, aliases: []string{"makefile", "mk"}},
	{name: "matlab", load: limnlang.Matlab, aliases: []string{"octave"}},
	{name: "md", load: limnlang.MD, aliases: []string{"markdown"}, dynamicEmbeds: embedMarkdown},
	{name: "mdx", load: limnlang.MDX, dynamicEmbeds: embedMDX},
	{name: "mermaid", load: limnlang.Mermaid, aliases: []string{"mmd"}},
	{name: "meson", load: limnlang.Meson},
	{name: "mojo", load: limnlang.Mojo},
	{name: "moonbit", load: limnlang.Moonbit, aliases: []string{"mbt"}},
	{name: "move", load: limnlang.Move},
	{name: "nginx", load: limnlang.Nginx, aliases: []string{"nginxconf"}},
	{name: "nim", load: limnlang.Nim},
	{name: "nix", load: limnlang.Nix},
	{name: "nu", load: limnlang.Nu, aliases: []string{"nushell"}},
	{name: "nunjucks", load: limnlang.Nunjucks, aliases: []string{"njk"}, markupEmbeds: true},
	{name: "objc", load: limnlang.Objc, aliases: []string{"objective-c", "obj-c"}},
	{name: "objcpp", load: limnlang.Objcpp, aliases: []string{"objective-c++", "objective-cpp", "obj-c++", "mm"}},
	{name: "ocaml", load: limnlang.Ocaml, aliases: []string{"ml", "mli"}},
	{name: "odin", load: limnlang.Odin},
	{name: "openscad", load: limnlang.OpenSCAD, aliases: []string{"scad"}},
	{name: "org", load: limnlang.Org, dynamicEmbeds: embedOrg},
	{name: "pascal", load: limnlang.Pascal, aliases: []string{"pas", "delphi", "dpr"}},
	{name: "perl", load: limnlang.Perl, aliases: []string{"pl", "pm"}},
	{name: "php", load: limnlang.PHP},
	{name: "pkl", load: limnlang.Pkl},
	{name: "po", load: limnlang.PO, aliases: []string{"pot", "gettext"}},
	{name: "powershell", load: limnlang.PowerShell, aliases: []string{"ps1", "pwsh"}},
	{name: "prisma", load: limnlang.Prisma},
	{name: "prolog", load: limnlang.Prolog, aliases: []string{"plg", "pro"}},
	{name: "proto", load: limnlang.Proto, aliases: []string{"protobuf"}},
	{name: "pug", load: limnlang.Pug, aliases: []string{"jade"}, embeds: []string{"js"}},
	{name: "puppet", load: limnlang.Puppet},
	{name: "purescript", load: limnlang.Purescript, aliases: []string{"purs"}},
	{name: "py", load: limnlang.PY, aliases: []string{"python", "python3", "py3", "starlark", "bzl", "bazel"}},
	{name: "qml", load: limnlang.QML},
	{name: "r", load: limnlang.R},
	{name: "raku", load: limnlang.Raku, aliases: []string{"perl6", "p6"}},
	{name: "razor", load: limnlang.Razor, aliases: []string{"cshtml"}, markupEmbeds: true, embeds: []string{"cs"}},
	{name: "rb", load: limnlang.RB, aliases: []string{"ruby"}},
	{name: "regex", load: limnlang.Regex, aliases: []string{"regexp"}},
	{name: "ron", load: limnlang.RON},
	{name: "rs", load: limnlang.RS, aliases: []string{"rust"}},
	{name: "rst", load: limnlang.Rst, aliases: []string{"restructuredtext"}},
	{name: "sass", load: limnlang.Sass},
	{name: "scala", load: limnlang.Scala, aliases: []string{"sc"}},
	{name: "scheme", load: limnlang.Scheme, aliases: []string{"scm", "racket", "rkt"}},
	{name: "scss", load: limnlang.SCSS, aliases: []string{"less", "postcss"}},
	{name: "shaderlab", load: limnlang.Shaderlab, aliases: []string{"shader"}},
	{name: "smithy", load: limnlang.Smithy},
	{name: "solidity", load: limnlang.Solidity, aliases: []string{"sol"}},
	{name: "sparql", load: limnlang.Sparql, aliases: []string{"rq"}},
	{name: "sql", load: limnlang.SQL, aliases: []string{"postgres", "postgresql", "pgsql", "psql", "plsql", "tsql", "sqlite", "mysql"}},
	{name: "ssh-config", load: limnlang.SSHConfig, aliases: []string{"ssh_config", "sshd_config"}},
	{name: "stylus", load: limnlang.Stylus, aliases: []string{"styl"}},
	{name: "surrealql", load: limnlang.SurrealQL, aliases: []string{"surql"}},
	{name: "svelte", load: limnlang.Svelte, markupEmbeds: true},
	{name: "svg", load: limnlang.Svg, markupEmbeds: true},
	{name: "swift", load: limnlang.Swift},
	{name: "tcl", load: limnlang.Tcl},
	{name: "templ", load: limnlang.Templ, embeds: []string{"go", "js"}},
	{name: "tex", load: limnlang.Tex, aliases: []string{"latex"}},
	{name: "thrift", load: limnlang.Thrift},
	{name: "toml", load: limnlang.TOML},
	{name: "ts", load: limnlang.TS, aliases: []string{"typescript", "mts", "cts"}},
	{name: "tsv", load: limnlang.TSV},
	{name: "tsx", load: limnlang.TSX},
	{name: "turtle", load: limnlang.Turtle, aliases: []string{"ttl"}},
	{name: "twig", load: limnlang.Twig, markupEmbeds: true},
	{name: "typespec", load: limnlang.TypeSpec, aliases: []string{"tsp"}},
	{name: "typst", load: limnlang.Typst, aliases: []string{"typ"}, dynamicEmbeds: embedTypst},
	{name: "v", load: limnlang.V, aliases: []string{"vlang"}},
	{name: "vala", load: limnlang.Vala, aliases: []string{"vapi"}},
	{name: "vb", load: limnlang.Vb, aliases: []string{"vbnet", "vba", "vbs"}},
	{name: "verilog", load: limnlang.Verilog, aliases: []string{"sv", "systemverilog", "system-verilog"}},
	{name: "vhdl", load: limnlang.Vhdl, aliases: []string{"vhd"}},
	{name: "vim", load: limnlang.Vim, aliases: []string{"viml", "vimscript", "vimrc"}},
	{name: "vue", load: limnlang.Vue, aliases: []string{"vue-html"}, markupEmbeds: true},
	{name: "vyper", load: limnlang.Vyper, aliases: []string{"vy"}},
	{name: "wat", load: limnlang.WAT, aliases: []string{"wast", "wasm"}},
	{name: "wgsl", load: limnlang.WGSL},
	{name: "wikitext", load: limnlang.Wikitext, aliases: []string{"mediawiki", "wiki"}},
	{name: "wit", load: limnlang.WIT},
	{name: "wolfram", load: limnlang.Wolfram, aliases: []string{"wl", "mathematica"}},
	{name: "wxml", load: limnlang.Wxml, embeds: []string{"js"}},
	{name: "xml", load: limnlang.XML, aliases: []string{"plist", "xaml", "csproj", "xsl", "xslt"}},
	{name: "yaml", load: limnlang.YAML, aliases: []string{"yml"}},
	{name: "zig", load: limnlang.Zig},
}
