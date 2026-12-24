package app

import (
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"

	"mte/internal/languages"
	"mte/internal/loc"
	"mte/internal/settings"
)

func TestSnippetTemplateSettings(t *testing.T) {
	root := t.TempDir()
	store := settings.Store{Dir: t.TempDir()}
	write(t, root, "sample.go", "")
	a, tt, c := preferenceApp(t, root, store)
	d := openPreferenceFile(t, a, tt, "sample.go")
	tt.Key(ui.Cmd|ui.Shift, ui.KeyP)
	tt.Type("Configure Snippets")
	tt.Key(0, ui.KeyEnter)
	until(t, tt, func() bool { return a.prefs.open.Peek() })
	click(t, tt, loc.SnippetAdd())
	tt.Type("pair")
	click(t, tt, loc.SnippetBody())
	tt.Type("${bad}")
	click(t, tt, loc.Save())
	if !tt.HasExactText(loc.SnippetBadBody()) {
		t.Fatalf("invalid snippet was not rejected: %q", tt.Texts())
	}
	click(t, tt, loc.SnippetBody())
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("pair(${1:key}, ${2:value}, $1)$0")
	click(t, tt, loc.Save())
	until(t, tt, func() bool { return tt.HasExactText("pair") && tt.HasExactText(loc.Saved()) })
	tt.Key(0, ui.KeyEscape)
	c.Post(func() { a.activeEditor().Focus() })
	tt.Frame()
	tt.Type("pai")
	if !tt.HasExactText("pair") {
		t.Fatal(tt.Texts())
	}
	tt.Key(0, ui.KeyTab)
	if d.edit.SelectedText() != "key\nkey" || len(d.edit.Selections()) != 2 {
		t.Fatalf("first placeholder was not linked: %q %v", d.buffer.String(), d.edit.Selections())
	}
	tt.Type("名字")
	tt.Key(0, ui.KeyTab)
	if d.edit.SelectedText() != "value" {
		t.Fatalf("next placeholder = %q", d.edit.SelectedText())
	}
	tt.Key(ui.Shift, ui.KeyTab)
	if d.edit.SelectedText() != "名字\n名字" {
		t.Fatalf("previous placeholder = %q", d.edit.SelectedText())
	}
	tt.Key(0, ui.KeyTab)
	tt.Type("42")
	tt.Key(0, ui.KeyTab)
	if d.buffer.String() != "pair(名字, 42, 名字)" || d.edit.Cursor() != d.buffer.Len() {
		t.Fatal(d.buffer.String(), d.edit.Cursor())
	}
	reopened := newConfiguredApp(root, store)
	find := func(lang *editor.Language) string {
		for _, tmpl := range reopened.prefs.snippetsFor(lang) {
			if tmpl.Prefix == "pair" {
				return tmpl.Body
			}
		}
		return ""
	}
	if find(editor.LanguageNamed("Go")) != "pair(${1:key}, ${2:value}, $1)$0" || find(nil) != "" {
		t.Fatal("snippet scope or body did not survive restart")
	}
	if len(tt.Untracked()) > 0 || len(tt.StaticEffects()) > 0 {
		t.Fatal(tt.Untracked(), tt.StaticEffects())
	}
}

func TestSnippetPickerAndIndentation(t *testing.T) {
	root := t.TempDir()
	write(t, root, "test.py", "")
	a, tt := testApp(t, root)
	d := openPreferenceFile(t, a, tt, "test.py")
	d.setIndent(editor.Indentation{Style: editor.IndentSpaces, Width: 2})
	tt.Type("  ")
	tt.Key(ui.Cmd|ui.Shift, ui.KeyP)
	tt.Type("Insert Snippet")
	tt.Key(0, ui.KeyEnter)
	until(t, tt, func() bool { return a.picker.Peek() != nil })
	click(t, tt, "fn")
	if d.buffer.String() != "  def name():\n    " || d.edit.SelectedText() != "name" {
		t.Fatalf("snippet not indented: %q", d.buffer.String())
	}
	tt.Key(ui.Cmd, ui.KeyZ)
	if d.buffer.String() != "  " {
		t.Fatalf("snippet insertion should be a single undo: %q", d.buffer.String())
	}
}

func TestSnippetLayerPrecedence(t *testing.T) {
	root := t.TempDir()
	store := settings.Store{Dir: t.TempDir()}
	user := `[{"language":"Go","prefix":"fn","body":"user $1"},{"language":"*","prefix":"fn","body":"global $1"}]`
	local := `[{"language":"Go","prefix":"fn","body":"local $1"}]`
	for folder, snippets := range map[string]string{"": user, root: local} {
		if err := store.Save(folder, settings.Values{snippetTemplates: snippets}); err != nil {
			t.Fatal(err)
		}
	}
	for _, tc := range []struct{ root, mode, want string }{{root, "Go", "local"}, {"", "Go", "user"}, {root, "Python", "global"}} {
		p := newPreferences(store, tc.root, languages.Default(), nil)
		var matches []string
		for _, s := range p.snippetsFor(editor.LanguageNamed(tc.mode)) {
			if s.Prefix == "fn" {
				matches = append(matches, s.Body)
			}
		}
		if len(matches) != 1 || !strings.HasPrefix(matches[0], tc.want) {
			t.Fatalf("%v, got %v", tc, matches)
		}
	}
}

func TestSnippetTabAfterTypingKeywordPrefix(t *testing.T) {
	root := t.TempDir()
	write(t, root, "test.go", "")
	a, tt := testApp(t, root)
	d := openPreferenceFile(t, a, tt, "test.go")
	tt.Type("fn")
	tt.Key(0, ui.KeyTab)
	tt.Type("r")
	tt.Type("e")
	tt.Key(0, ui.KeyTab)
	if d.edit.Cursor() != len("func re(") || !strings.HasPrefix(d.buffer.String(), "func re()") {
		t.Fatalf("Tab completed a keyword instead of visiting the next field: %q at %d", d.buffer.String(), d.edit.Cursor())
	}
}
