package languages

import (
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/egoist/mygo/ui/editor"
)

func waitTokens(t *testing.T, lang *editor.Language, src string) [][]editor.Token {
	t.Helper()
	buf := editor.NewBuffer(src)
	snap := buf.Snapshot()
	hlFunc, ok := lang.Tokenizer.(editor.HighlighterFunc)
	if !ok {
		h := editor.NewTokenHighlighter(lang.Tokenizer, snap)
		h.Highlight(snap.LineCount()-1, time.Second)
		out := make([][]editor.Token, snap.LineCount())
		for i := range snap.LineCount() {
			out[i], _ = h.Tokens(i, snap.Line(i), nil)
		}
		return out
	}

	var invalidated atomic.Int32
	h := hlFunc(snap, func() { invalidated.Add(1) })
	deadline := time.Now().Add(5 * time.Second)
	for {
		if h.Highlight(snap.LineCount()-1, 50*time.Millisecond) {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for highlighter on %s", lang.Name)
		}
		time.Sleep(2 * time.Millisecond)
	}
	out := make([][]editor.Token, snap.LineCount())
	for i := range snap.LineCount() {
		toks, final := h.Tokens(i, snap.Line(i), nil)
		if !final {
			t.Fatalf("line %d tokens not final after Highlight returned true", i)
		}
		out[i] = toks
	}
	return out
}

func hasTokenKind(lines [][]editor.Token, kind editor.TokenKind) bool {
	for _, toks := range lines {
		for _, tok := range toks {
			if tok.Kind == kind {
				return true
			}
		}
	}
	return false
}

func TestPriorityOrder(t *testing.T) {
	dir := t.TempDir()
	userJSON := `[
		{
			"name": "Vue",
			"extensions": [".vue"],
			"lineComment": "//",
			"tabSize": 4,
			"rules": {
				"lineComments": ["//"],
				"words": {"customvue": "keyword"}
			}
		},
		{
			"name": "MyDSL",
			"aliases": ["dsl"],
			"extensions": [".mydsl"],
			"lineComment": "#",
			"rules": {
				"lineComments": ["#"],
				"words": {"rule": "keyword", "true": "constant"}
			}
		},
		{
			"name": "Go",
			"extensions": [".go", ".mygo"],
			"tabSize": 8
		}
	]`
	if err := os.WriteFile(filepath.Join(dir, "languages.json"), []byte(userJSON), 0o600); err != nil {
		t.Fatal(err)
	}

	reg, errs := New(dir)
	if len(errs) != 0 {
		t.Fatalf("unexpected user config errors: %v", errs)
	}

	// Tier 1 (User) overrides Tier 2 (MTE): Vue
	vue := reg.For("App.vue")
	if vue == nil || vue.Name != "Vue" || reg.SourceOf(vue) != SourceUser || vue.TabSize != 4 {
		t.Fatalf("expected user override for Vue, got %+v (source=%v)", vue, reg.SourceOf(vue))
	}
	toks := waitTokens(t, vue, "customvue // note")
	if !hasTokenKind(toks, editor.TokenKeyword) || !hasTokenKind(toks, editor.TokenComment) {
		t.Fatalf("user Vue lexer tokens = %+v", toks)
	}

	// Tier 1 (User) custom language: MyDSL
	dsl := reg.For("demo.mydsl")
	if dsl == nil || dsl.Name != "MyDSL" || reg.SourceOf(dsl) != SourceUser {
		t.Fatalf("expected MyDSL from user tier, got %+v", dsl)
	}
	if reg.Named("dsl") != dsl {
		t.Fatalf("expected alias dsl to resolve to MyDSL")
	}

	// Tier 1 (User) partial override inherits lower-tier Tree-sitter tokenizer for Go
	goLang := reg.For("custom.mygo")
	if goLang == nil || goLang.Name != "Go" || reg.SourceOf(goLang) != SourceUser || goLang.TabSize != 8 {
		t.Fatalf("expected user Go override, got %+v (source=%v)", goLang, reg.SourceOf(goLang))
	}
	if _, ok := goLang.Tokenizer.(editor.HighlighterFunc); !ok {
		t.Fatalf("user Go override should inherit Tree-sitter HighlighterFunc")
	}

	// Tier 2 (MTE) overrides Tier 3 (gotreesitter) and Tier 4 (MyGo): Astro, CMake, Dotenv
	def := Default()
	if astro := def.For("index.astro"); astro == nil || astro.Name != "Astro" || def.SourceOf(astro) != SourceMTE {
		t.Fatalf("expected MTE override for Astro, got %+v", astro)
	}
	if vueDef := def.For("App.vue"); vueDef == nil || vueDef.Name != "Vue" || def.SourceOf(vueDef) != SourceMTE {
		t.Fatalf("expected MTE override for Vue, got %+v", vueDef)
	}
	if dotenv := def.For(".env.production"); dotenv == nil || dotenv.Name != "Dotenv" || def.SourceOf(dotenv) != SourceMTE {
		t.Fatalf("expected MTE override for .env.production, got %+v", dotenv)
	}

	// Tier 3 (gotreesitter) overrides Tier 4 (MyGo): Go, Rust, Python, and adds 150+ new languages
	if goDef := def.For("main.go"); goDef == nil || goDef.Name != "Go" || def.SourceOf(goDef) != SourceTreeSitter {
		t.Fatalf("expected gotreesitter tier for Go, got %+v (source=%v)", goDef, def.SourceOf(goDef))
	}
	if len(def.All()) < 150 {
		t.Fatalf("expected at least 150 registered languages, got %d", len(def.All()))
	}

	// Tier 4 (MyGo) fallback: any language registered only in Tier 4 still resolves
	// when no higher tier claims its extension.
	mygoOnly := &editor.Language{Name: "MyGoFallbackOnly", Extensions: []string{".mygofb"}}
	customReg, _ := New("")
	customReg.addEntry(&entry{lang: mygoOnly, source: SourceMyGo})
	customReg.buildAll()
	if got := customReg.For("sample.mygofb"); got != mygoOnly || customReg.SourceOf(got) != SourceMyGo {
		t.Fatalf("expected MyGo tier fallback, got %+v (source=%v)", got, customReg.SourceOf(got))
	}
}

func TestTreeSitterHighlightingAndIncrementalEdit(t *testing.T) {
	reg := Default()
	cases := []struct {
		file string
		src  string
		want []editor.TokenKind
	}{
		{
			file: "main.go",
			src:  "package main\n\n// greeting\nfunc hello(name string) int {\n\treturn 42\n}\n",
			want: []editor.TokenKind{editor.TokenKeyword, editor.TokenComment, editor.TokenFunction, editor.TokenType, editor.TokenNumber},
		},
		{
			file: "App.vue",
			src:  "<template>\n  <div class=\"box\">hello</div>\n</template>\n<script setup lang=\"ts\">\nconst count: number = 1\n</script>\n",
			want: []editor.TokenKind{editor.TokenTag, editor.TokenAttribute, editor.TokenString},
		},
		{
			file: "CMakeLists.txt",
			src:  "# build config\ncmake_minimum_required(VERSION 3.20)\nproject(mte)\n",
			want: []editor.TokenKind{editor.TokenComment, editor.TokenFunction},
		},
		{
			file: "schema.prisma",
			src:  "// schema\nmodel User {\n  id Int @id\n}\n",
			want: []editor.TokenKind{editor.TokenComment, editor.TokenKeyword},
		},
		{
			file: "Component.tsx",
			src:  "export function renderApp(): JSX.Element {\n  return <div className=\"a\">hi</div>\n}\n",
			want: []editor.TokenKind{editor.TokenKeyword, editor.TokenFunction, editor.TokenTag, editor.TokenAttribute},
		},
	}

	for _, tc := range cases {
		t.Run(tc.file, func(t *testing.T) {
			lang := reg.For(tc.file)
			if lang == nil {
				t.Fatalf("no language detected for %s", tc.file)
			}
			lines := waitTokens(t, lang, tc.src)
			for _, kind := range tc.want {
				if !hasTokenKind(lines, kind) {
					t.Errorf("%s (%s): missing token kind %d in %+v", tc.file, lang.Name, kind, lines)
				}
			}
		})
	}

	// Verify incremental Edit updates tokens cleanly without races.
	goLang := reg.For("main.go")
	buf := editor.NewBuffer("package main\nvar x = 1\n")
	oldSnap := buf.Snapshot()
	hlFunc := goLang.Tokenizer.(editor.HighlighterFunc)
	h := hlFunc(oldSnap, func() {})
	for !h.Highlight(oldSnap.LineCount()-1, 50*time.Millisecond) {
		time.Sleep(2 * time.Millisecond)
	}
	buf.Edit(editor.Edit{Start: len("package main\nvar x = "), End: len("package main\nvar x = 1"), Text: `"hello"`})
	newSnap := buf.Snapshot()
	h.Edit(oldSnap, newSnap, []editor.Change{{
		OldStart: len("package main\nvar x = "),
		OldEnd:   len("package main\nvar x = 1"),
		NewStart: len("package main\nvar x = "),
		NewEnd:   len("package main\nvar x = \"hello\""),
	}})
	for !h.Highlight(newSnap.LineCount()-1, 50*time.Millisecond) {
		time.Sleep(2 * time.Millisecond)
	}
	toks, final := h.Tokens(1, newSnap.Line(1), nil)
	if !final || !hasTokenKind([][]editor.Token{toks}, editor.TokenString) {
		t.Fatalf("expected string token after incremental edit, got final=%v toks=%+v", final, toks)
	}
}

func TestLineTokenizerFallbackForSymbols(t *testing.T) {
	reg := Default()
	for _, name := range []string{"Go", "TypeScript", "JavaScript", "Python", "Rust"} {
		lang := reg.Named(name)
		if lang == nil {
			t.Fatalf("missing %s", name)
		}
		tok := reg.LineTokenizer(lang)
		if tok == nil {
			t.Fatalf("missing LineTokenizer for %s", name)
		}
		if _, isHL := tok.(editor.HighlighterFunc); isHL {
			t.Fatalf("LineTokenizer for %s must not be HighlighterFunc", name)
		}
	}
}

func TestLargeFileFallback(t *testing.T) {
	reg := Default()
	goLang := reg.For("big.go")
	big := "package main\n" + strings.Repeat("var x = 1\n", maxTreeSitterLines+10)
	buf := editor.NewBuffer(big)
	snap := buf.Snapshot()
	h := goLang.Tokenizer.(editor.HighlighterFunc)(snap, func() {})
	if !h.Highlight(10, time.Second) {
		t.Fatal("expected large file fallback to finish synchronously")
	}
	toks, final := h.Tokens(0, snap.Line(0), nil)
	if !final || !hasTokenKind([][]editor.Token{toks}, editor.TokenKeyword) {
		t.Fatalf("expected fallback keyword token on line 0, got final=%v toks=%+v", final, toks)
	}
}
