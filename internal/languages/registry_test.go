package languages

import (
	"os"
	"path/filepath"
	"strings"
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

	h := hlFunc(snap, func() {})
	if !h.Highlight(snap.LineCount()-1, time.Second) {
		t.Fatalf("highlighter for %s did not finish within budget", lang.Name)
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
			"name": "MyRust",
			"extensions": [".myrs"],
			"limn": "rust"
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

	// Tier 1 (User) custom language with LexerRules: MyDSL
	dsl := reg.For("demo.mydsl")
	if dsl == nil || dsl.Name != "MyDSL" || reg.SourceOf(dsl) != SourceUser {
		t.Fatalf("expected MyDSL from user tier, got %+v", dsl)
	}
	if reg.Named("dsl") != dsl {
		t.Fatalf("expected alias dsl to resolve to MyDSL")
	}

	// Tier 1 (User) custom language backed by limn grammar: MyRust
	myRust := reg.For("demo.myrs")
	if myRust == nil || myRust.Name != "MyRust" || reg.SourceOf(myRust) != SourceUser {
		t.Fatalf("expected MyRust from user tier, got %+v", myRust)
	}
	rustToks := waitTokens(t, myRust, "fn main() { let x = 42; }\n")
	if !hasTokenKind(rustToks, editor.TokenKeyword) || !hasTokenKind(rustToks, editor.TokenNumber) {
		t.Fatalf("user limn Rust tokens = %+v", rustToks)
	}

	// Tier 1 (User) partial override inherits lower-tier limn highlighter for Go
	goLang := reg.For("custom.mygo")
	if goLang == nil || goLang.Name != "Go" || reg.SourceOf(goLang) != SourceUser || goLang.TabSize != 8 {
		t.Fatalf("expected user Go override, got %+v (source=%v)", goLang, reg.SourceOf(goLang))
	}
	if _, ok := goLang.Tokenizer.(editor.HighlighterFunc); !ok {
		t.Fatalf("user Go override should inherit limn HighlighterFunc")
	}

	// Tier 2 (MTE) overrides Tier 3 (limn) and Tier 4 (MyGo): Astro, CMake, Dotenv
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

	// Tier 3 (limn) overrides Tier 4 (MyGo): Go, Rust, Python, and adds 150+ languages
	if goDef := def.For("main.go"); goDef == nil || goDef.Name != "Go" || def.SourceOf(goDef) != SourceLimn {
		t.Fatalf("expected limn tier for Go, got %+v (source=%v)", goDef, def.SourceOf(goDef))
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

func TestLimnHighlightingAndMixedLanguages(t *testing.T) {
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
			src: "<template>\n  <div class=\"box\" @click=\"go\">{{ count + 1 }}</div>\n</template>\n" +
				"<script setup lang=\"ts\">\ninterface Item { id: number }\nconst count = ref<number>(1)\n</script>\n" +
				"<style scoped lang=\"scss\">\n$primary: #42b883;\n.box { color: $primary; }\n</style>\n",
			want: []editor.TokenKind{editor.TokenKeyword, editor.TokenProperty, editor.TokenString, editor.TokenType, editor.TokenFunction, editor.TokenVariable, editor.TokenNumber},
		},
		{
			file: "CMakeLists.txt",
			src:  "# build config\ncmake_minimum_required(VERSION 3.20)\nproject(mte)\n",
			want: []editor.TokenKind{editor.TokenComment, editor.TokenKeyword, editor.TokenNumber},
		},
		{
			file: "schema.prisma",
			src:  "// schema\nmodel User {\n  id Int @id\n}\n",
			want: []editor.TokenKind{editor.TokenComment, editor.TokenKeyword, editor.TokenType, editor.TokenProperty},
		},
		{
			file: "Component.tsx",
			src:  "export function renderApp(): JSX.Element {\n  return <div className=\"a\">hi</div>\n}\n",
			want: []editor.TokenKind{editor.TokenKeyword, editor.TokenFunction, editor.TokenType, editor.TokenProperty, editor.TokenString},
		},
		{
			file: "README.md",
			src:  "# Title\n\n```go\nfunc demo() int { return 7 }\n```\n",
			want: []editor.TokenKind{editor.TokenHeading, editor.TokenKeyword, editor.TokenFunction, editor.TokenNumber},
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
}

func TestLimnIncrementalEditsAndBlockComments(t *testing.T) {
	reg := Default()
	goLang := reg.For("main.go")
	hlFunc := goLang.Tokenizer.(editor.HighlighterFunc)

	// 1. Single-line edit: number -> string
	buf := editor.NewBuffer("package main\nvar x = 1\nvar y = 2\n")
	oldSnap := buf.Snapshot()
	h := hlFunc(oldSnap, func() {})
	if !h.Highlight(oldSnap.LineCount()-1, time.Second) {
		t.Fatal("initial Highlight did not finish")
	}

	editStart := len("package main\nvar x = ")
	editEnd := editStart + 1
	buf.Edit(editor.Edit{Start: editStart, End: editEnd, Text: `"hello"`})
	newSnap := buf.Snapshot()
	h.Edit(oldSnap, newSnap, []editor.Change{{
		OldStart: editStart,
		OldEnd:   editEnd,
		NewStart: editStart,
		NewEnd:   editStart + len(`"hello"`),
	}})
	if !h.Highlight(newSnap.LineCount()-1, time.Second) {
		t.Fatal("post-edit Highlight did not finish")
	}
	toks, final := h.Tokens(1, newSnap.Line(1), nil)
	if !final || !hasTokenKind([][]editor.Token{toks}, editor.TokenString) {
		t.Fatalf("expected string token after incremental edit, got final=%v toks=%+v", final, toks)
	}
	// Line 2 should remain highlighted after convergence.
	toks2, final2 := h.Tokens(2, newSnap.Line(2), nil)
	if !final2 || !hasTokenKind([][]editor.Token{toks2}, editor.TokenNumber) {
		t.Fatalf("expected line 2 number token after convergence, got final=%v toks=%+v", final2, toks2)
	}

	// 2. Multi-line block comment open & close propagation
	buf2 := editor.NewBuffer("package main\nvar a = 1\nvar b = 2\nvar c = 3\n")
	snap0 := buf2.Snapshot()
	h2 := hlFunc(snap0, func() {})
	h2.Highlight(snap0.LineCount()-1, time.Second)

	// Open /* on line 1 -> lines 1..3 become comments.
	openAt := snap0.LineStart(1)
	buf2.Edit(editor.Edit{Start: openAt, End: openAt, Text: "/* "})
	snap1 := buf2.Snapshot()
	h2.Edit(snap0, snap1, []editor.Change{{OldStart: openAt, OldEnd: openAt, NewStart: openAt, NewEnd: openAt + 3}})
	h2.Highlight(snap1.LineCount()-1, time.Second)
	for line := 1; line <= 3; line++ {
		lt, ok := h2.Tokens(line, snap1.Line(line), nil)
		if !ok || !hasTokenKind([][]editor.Token{lt}, editor.TokenComment) {
			t.Fatalf("line %d should be comment after opening /*, got ok=%v toks=%+v", line, ok, lt)
		}
	}

	// Close */ at end of line 2 -> line 3 returns to code tokens.
	closeAt := snap1.LineEnd(2)
	buf2.Edit(editor.Edit{Start: closeAt, End: closeAt, Text: " */"})
	snap2 := buf2.Snapshot()
	h2.Edit(snap1, snap2, []editor.Change{{OldStart: closeAt, OldEnd: closeAt, NewStart: closeAt, NewEnd: closeAt + 3}})
	h2.Highlight(snap2.LineCount()-1, time.Second)
	lt3, ok3 := h2.Tokens(3, snap2.Line(3), nil)
	if !ok3 || !hasTokenKind([][]editor.Token{lt3}, editor.TokenKeyword) || !hasTokenKind([][]editor.Token{lt3}, editor.TokenNumber) {
		t.Fatalf("line 3 should return to code tokens after closing */, got ok=%v toks=%+v", ok3, lt3)
	}
}

func TestLimnVueEmbeddedIncrementalEdit(t *testing.T) {
	reg := Default()
	vueLang := reg.For("App.vue")
	src := "<template>\n  <div>hi</div>\n</template>\n<script setup lang=\"ts\">\nconst n: number = 1\nconst s: string = 'ok'\n</script>\n<style scoped lang=\"scss\">\n$c: #fff;\n</style>\n"
	buf := editor.NewBuffer(src)
	snap0 := buf.Snapshot()
	h := vueLang.Tokenizer.(editor.HighlighterFunc)(snap0, func() {})
	if !h.Highlight(snap0.LineCount()-1, time.Second) {
		t.Fatal("initial Vue Highlight did not finish")
	}

	// Edit inside <script setup lang="ts"> on line 4 ("1" -> "42").
	pos := strings.Index(src, "= 1") + 2
	buf.Edit(editor.Edit{Start: pos, End: pos + 1, Text: "42"})
	snap1 := buf.Snapshot()
	h.Edit(snap0, snap1, []editor.Change{{OldStart: pos, OldEnd: pos + 1, NewStart: pos, NewEnd: pos + 2}})
	if !h.Highlight(snap1.LineCount()-1, time.Second) {
		t.Fatal("post-edit Vue Highlight did not finish")
	}

	scriptToks, ok := h.Tokens(4, snap1.Line(4), nil)
	if !ok || !hasTokenKind([][]editor.Token{scriptToks}, editor.TokenType) || !hasTokenKind([][]editor.Token{scriptToks}, editor.TokenNumber) {
		t.Fatalf("expected TS tokens in <script> after edit, got ok=%v toks=%+v", ok, scriptToks)
	}
	styleToks, ok := h.Tokens(8, snap1.Line(8), nil)
	if !ok || !hasTokenKind([][]editor.Token{styleToks}, editor.TokenVariable) {
		t.Fatalf("expected SCSS variable token in <style> after edit, got ok=%v toks=%+v", ok, styleToks)
	}
}

func TestLineTokenizerFallbackForSymbols(t *testing.T) {
	reg := Default()
	for _, name := range []string{"Go", "TypeScript", "JavaScript", "Python", "Rust", "Markdown"} {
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

func TestLimnLargeFileIncremental(t *testing.T) {
	reg := Default()
	goLang := reg.For("big.go")
	big := "package main\n" + strings.Repeat("var x = 1\n", 30000)
	buf := editor.NewBuffer(big)
	snap := buf.Snapshot()
	h := goLang.Tokenizer.(editor.HighlighterFunc)(snap, func() {})
	if !h.Highlight(50, time.Second) {
		t.Fatal("expected large file viewport highlight to finish synchronously")
	}
	toks, final := h.Tokens(0, snap.Line(0), nil)
	if !final || !hasTokenKind([][]editor.Token{toks}, editor.TokenKeyword) {
		t.Fatalf("expected keyword token on line 0, got final=%v toks=%+v", final, toks)
	}
	toks50, final50 := h.Tokens(50, snap.Line(50), nil)
	if !final50 || !hasTokenKind([][]editor.Token{toks50}, editor.TokenNumber) {
		t.Fatalf("expected number token on line 50, got final=%v toks=%+v", final50, toks50)
	}
}

func TestAllRegisteredLanguagesResolvable(t *testing.T) {
	reg := Default()
	for _, lang := range reg.All() {
		var probe string
		if len(lang.Filenames) > 0 {
			probe = lang.Filenames[0]
		} else if len(lang.Extensions) > 0 {
			probe = "sample" + lang.Extensions[0]
		}
		if probe == "" {
			t.Errorf("language %q has neither filenames nor extensions", lang.Name)
			continue
		}
		got := reg.For(probe)
		if got == nil || got.Name != lang.Name {
			gotName := "<nil>"
			if got != nil {
				gotName = got.Name
			}
			t.Errorf("language %q probe %q resolved to %q", lang.Name, probe, gotName)
		}
	}

	// Spot-check compound extensions and previously shadowed extensions.
	for file, want := range map[string]string{
		"widget.jsx":         "JSX",
		"post.mdx":           "MDX",
		"theme.sass":         "Sass",
		"bridge.m":           "Objective-C",
		"bridge.mm":          "Objective-C++",
		"icon.svg":           "SVG",
		"view.blade.php":     "Blade",
		"app.component.html": "Angular",
		"settings.ini":       "INI",
		"site.pp":            "Puppet",
	} {
		got := reg.For(file)
		if got == nil || got.Name != want {
			t.Errorf("For(%q) = %v, want %q", file, got, want)
		}
	}
}

func TestLimnTokenCacheEvictionAndRescan(t *testing.T) {
	reg := Default()
	goLang := reg.For("main.go")
	hlFunc := goLang.Tokenizer.(editor.HighlighterFunc)

	var sb strings.Builder
	sb.WriteString("package main\n")
	for range maxLimnCachedLines + 1500 {
		sb.WriteString("var x = 123\n")
	}
	buf := editor.NewBuffer(sb.String())
	snap := buf.Snapshot()
	h := hlFunc(snap, func() {}).(*limnHighlighter)

	if !h.Highlight(snap.LineCount()-1, 5*time.Second) {
		t.Fatal("Highlight did not finish")
	}
	if h.cachedLines > maxLimnCachedLines {
		t.Fatalf("cachedLines = %d, exceeded maxLimnCachedLines (%d)", h.cachedLines, maxLimnCachedLines)
	}
	if h.lineToks[1] != nil {
		t.Fatal("expected early line 1 to be evicted after scanning past maxLimnCachedLines")
	}
	toks, ok := h.Tokens(1, snap.Line(1), nil)
	if !ok || !hasTokenKind([][]editor.Token{toks}, editor.TokenKeyword) || !hasTokenKind([][]editor.Token{toks}, editor.TokenNumber) {
		t.Fatalf("evicted line 1 rescan failed: ok=%v toks=%+v", ok, toks)
	}
	if h.cachedLines > maxLimnCachedLines {
		t.Fatalf("cachedLines after rescan = %d, exceeded maxLimnCachedLines (%d)", h.cachedLines, maxLimnCachedLines)
	}
	if len(h.checkpoints) > snap.LineCount()/limnCheckpointStride+16 {
		t.Fatalf("checkpoints = %d, expected sparse stride (~%d)", len(h.checkpoints), snap.LineCount()/limnCheckpointStride)
	}
}

func TestLimnLargeJumpWindowCapAndGiantMultilineToken(t *testing.T) {
	reg := Default()
	goLang := reg.For("main.go")
	hlFunc := goLang.Tokenizer.(editor.HighlighterFunc)

	// Build a file > 3*maxLimnWindowBytes so jumping straight to the end must
	// cap each ScanFrom window to maxLimnWindowBytes instead of copying the tail.
	line := "var counter = 1234567890 // padding to grow file beyond window cap\n"
	repeats := (3*maxLimnWindowBytes)/len(line) + 200
	var sb strings.Builder
	sb.WriteString("package main\n")
	for range repeats {
		sb.WriteString(line)
	}
	buf := editor.NewBuffer(sb.String())
	snap := buf.Snapshot()
	h := hlFunc(snap, func() {}).(*limnHighlighter)

	lastLine := snap.LineCount() - 1
	endLine := h.pickWindowEnd(0, 0, lastLine, lastLine, 0)
	if gotBytes := snap.LineEnd(endLine); gotBytes > maxLimnWindowBytes {
		t.Fatalf("pickWindowEnd returned %d bytes, want <= %d", gotBytes, maxLimnWindowBytes)
	}
	if endLine <= 0 || endLine >= lastLine {
		t.Fatalf("pickWindowEnd = %d, want strictly inside (0, %d)", endLine, lastLine)
	}

	// Highlighting incrementally with a small budget must finish across passes
	// and produce valid tokens at both the end and rescanned beginning.
	for range 200 {
		if h.Highlight(lastLine, 20*time.Millisecond) {
			break
		}
	}
	if h.frontier <= lastLine {
		t.Fatalf("frontier = %d, want > %d", h.frontier, lastLine)
	}
	endToks, ok := h.Tokens(lastLine-1, snap.Line(lastLine-1), nil)
	if !ok || !hasTokenKind([][]editor.Token{endToks}, editor.TokenKeyword) {
		t.Fatalf("expected keyword token near EOF, got ok=%v toks=%+v", ok, endToks)
	}
	startToks, ok := h.Tokens(1, snap.Line(1), nil)
	if !ok || !hasTokenKind([][]editor.Token{startToks}, editor.TokenKeyword) {
		t.Fatalf("expected rescanned keyword token near top, got ok=%v toks=%+v", ok, startToks)
	}

	// Giant block comment spanning more than maxLimnWindowBytes must advance
	// cleanly across backtracked windows without stalling.
	var commentBuf strings.Builder
	commentBuf.WriteString("package main\n/*\n")
	commentLine := strings.Repeat("comment text ", 10) + "\n"
	commentLines := (maxLimnWindowBytes*3/2)/len(commentLine) + 50
	for range commentLines {
		commentBuf.WriteString(commentLine)
	}
	commentBuf.WriteString("*/\nvar after = 42\n")
	cbuf := editor.NewBuffer(commentBuf.String())
	csnap := cbuf.Snapshot()
	ch := hlFunc(csnap, func() {}).(*limnHighlighter)
	cLast := csnap.LineCount() - 1
	if !ch.Highlight(cLast, 5*time.Second) {
		t.Fatal("giant multi-line comment highlight did not finish")
	}
	midLine := commentLines / 2
	midToks, ok := ch.Tokens(midLine, csnap.Line(midLine), nil)
	if !ok || !hasTokenKind([][]editor.Token{midToks}, editor.TokenComment) {
		t.Fatalf("expected comment token inside giant block comment, got ok=%v toks=%+v", ok, midToks)
	}
	afterLine := cLast - 1
	afterToks, ok := ch.Tokens(afterLine, csnap.Line(afterLine), nil)
	if !ok || !hasTokenKind([][]editor.Token{afterToks}, editor.TokenKeyword) || !hasTokenKind([][]editor.Token{afterToks}, editor.TokenNumber) {
		t.Fatalf("expected keyword+number after giant block comment, got ok=%v toks=%+v", ok, afterToks)
	}
}

func TestLimnSparseCheckpointsLineInsertDelete(t *testing.T) {
	reg := Default()
	goLang := reg.For("main.go")
	hlFunc := goLang.Tokenizer.(editor.HighlighterFunc)

	var sb strings.Builder
	sb.WriteString("package main\n")
	for range 300 {
		sb.WriteString("var x = 1\n")
	}
	buf := editor.NewBuffer(sb.String())
	snap0 := buf.Snapshot()
	h := hlFunc(snap0, func() {}).(*limnHighlighter)
	if !h.Highlight(snap0.LineCount()-1, time.Second) {
		t.Fatal("initial Highlight did not finish")
	}

	// Insert multiple lines near the top and verify downstream tokens and convergence.
	insertAt := snap0.LineStart(5)
	buf.Edit(editor.Edit{Start: insertAt, End: insertAt, Text: "/*\nblock\n*/\n"})
	snap1 := buf.Snapshot()
	h.Edit(snap0, snap1, []editor.Change{{OldStart: insertAt, OldEnd: insertAt, NewStart: insertAt, NewEnd: insertAt + len("/*\nblock\n*/\n")}})
	if !h.Highlight(snap1.LineCount()-1, time.Second) {
		t.Fatal("post-insert Highlight did not finish")
	}
	toksComment, ok := h.Tokens(6, snap1.Line(6), nil)
	if !ok || !hasTokenKind([][]editor.Token{toksComment}, editor.TokenComment) {
		t.Fatalf("expected inserted line 6 to be comment, got ok=%v toks=%+v", ok, toksComment)
	}
	toksDownstream, ok := h.Tokens(250, snap1.Line(250), nil)
	if !ok || !hasTokenKind([][]editor.Token{toksDownstream}, editor.TokenKeyword) {
		t.Fatalf("expected shifted line 250 to remain keyword, got ok=%v toks=%+v", ok, toksDownstream)
	}

	// Delete the inserted block comment and verify tokens recover.
	delEnd := snap1.LineStart(8)
	buf.Edit(editor.Edit{Start: insertAt, End: delEnd, Text: ""})
	snap2 := buf.Snapshot()
	h.Edit(snap1, snap2, []editor.Change{{OldStart: insertAt, OldEnd: delEnd, NewStart: insertAt, NewEnd: insertAt}})
	if !h.Highlight(snap2.LineCount()-1, time.Second) {
		t.Fatal("post-delete Highlight did not finish")
	}
	toksRecovered, ok := h.Tokens(5, snap2.Line(5), nil)
	if !ok || !hasTokenKind([][]editor.Token{toksRecovered}, editor.TokenKeyword) {
		t.Fatalf("expected line 5 to recover as keyword, got ok=%v toks=%+v", ok, toksRecovered)
	}
}
