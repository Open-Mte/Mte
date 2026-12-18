package main

import (
	"slices"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"

	"mte/internal/loc"
	"mte/internal/settings"
)

func TestCompletionSources(t *testing.T) {
	a := newApp("")
	d := a.textDocument("app.go", "return return result result2 result 12345 Resume re", nil)
	buf := d.edit.Buffer
	req := editor.CompletionRequest{Offset: buf.Len(), Prefix: "re", Version: buf.Version()}
	items := completionItems(d, req, true, true, nil)
	var labels []string
	for _, it := range items {
		labels = append(labels, it.Label)
	}
	if !slices.Equal(labels, []string{"return", "result", "result2", "Resume"}) ||
		items[0].Kind != editor.CompletionKeyword || items[1].Kind != editor.CompletionText {
		t.Fatalf("missing, duplicate or incorrectly categorized suggestions: %v", items)
	}
	buf.SetLanguage(nil)
	if got := completionItems(d, req, false, true, nil); len(got) != 0 {
		t.Fatal("unexpected plain text keywords", got)
	}
	buf.Edit(editor.Edit{Start: 0, End: buf.Len(), Text: "中文输入 中文输入 中文"})
	if got := completionItems(d, req, true, true, nil); len(got) != 0 {
		t.Fatal("obsolete request was accepted", got)
	}
	req = editor.CompletionRequest{Offset: buf.Len(), Prefix: "中文", Version: buf.Version()}
	if got := completionItems(d, req, true, true, nil); len(got) != 1 || got[0].Label != "中文输入" {
		t.Fatal("live Unicode candidates", got)
	}
	req.Offset = len("中文")
	if got := completionItems(d, req, true, true, nil); len(got) != 0 {
		t.Fatal("completion would duplicate text to the right", got)
	}
}

func TestCompletionBoundedWindow(t *testing.T) {
	text := "distant " + strings.Repeat("x", completionRadius+1) + " nearby 1234 n"
	var labels []string
	nearbyWords(editor.NewBuffer(text).Snapshot(), len(text), nil, func(word string) bool {
		labels = append(labels, word)
		return true
	})
	if !slices.Equal(labels, []string{"nearby"}) {
		t.Fatal(labels)
	}
}

func TestCompletionEditorKeysAndModes(t *testing.T) {
	root := t.TempDir()
	write(t, root, "sample.go", "")
	a, tt, c := preferenceApp(t, root, settings.Store{})
	d := openPreferenceFile(t, a, tt, "sample.go")
	tt.Type("latestCandidate ")
	tt.Type("la")
	if !tt.HasExactText("latestCandidate") || !tt.HasExactText(loc.CompletionWord()) {
		t.Fatal("unsaved word was not offered", tt.Texts())
	}
	tt.Key(0, ui.KeyTab)
	if d.buffer.String() != "latestCandidate latestCandidate" {
		t.Fatal(d.buffer.String())
	}
	tt.Type(" ")
	tt.Type("ret")
	if !tt.HasExactText("return") {
		t.Fatal("missing Go keyword", tt.Texts())
	}
	tt.Key(0, ui.KeyEnter)
	if !strings.HasSuffix(d.buffer.String(), " return") {
		t.Fatal(d.buffer.String())
	}
	tt.Type(" ")
	tt.Key(ui.Ctrl, ui.KeySpace)
	if !tt.HasExactText("func") || !tt.HasExactText("iferr") {
		t.Fatal("explicit suggestions not shown", tt.Texts())
	}
	tt.Key(0, ui.KeyEscape)
	tt.Key(ui.Cmd, ui.KeyBackslash)
	second := a.current()
	c.Post(func() {
		lang := editor.LanguageNamed("Python")
		d.buffer.SetLanguage(lang)
		d.language.Set(lang)
		a.changePreference(workspaceScope, wordSuggestions, "false")
	})
	tt.Frame()
	tt.Type("la")
	if !tt.HasExactText("lambda") || tt.HasExactText("latestCandidate") {
		t.Fatal("language switch or preference was ignored", tt.Texts())
	}
	tt.Key(0, ui.KeyTab)
	if !strings.HasSuffix(d.buffer.String(), " lambda") || second == d {
		t.Fatal(d.buffer.String())
	}
	c.Post(func() {
		a.changePreference(userScope, keywordSuggestions, "false")
		a.changePreference(userScope, snippetSuggestions, "false")
		a.changePreference(userScope, sameNameEnabled, "false")
	})
	tt.Frame()
	for _, view := range []*document{d, second} {
		if view.edit.OnCompletion != nil || view.edit.OnDefinition != nil {
			t.Fatal("disabled providers attached to split editor")
		}
	}
	if len(tt.Untracked()) > 0 || len(tt.StaticEffects()) > 0 {
		t.Fatal(tt.Untracked(), tt.StaticEffects())
	}
}

func TestCompletionFinishedWordEnter(t *testing.T) {
	root := t.TempDir()
	write(t, root, "sample.go", "")
	a, tt := testApp(t, root)
	d := openPreferenceFile(t, a, tt, "sample.go")
	for _, r := range "return" {
		tt.Type(string(r))
	}
	tt.Key(0, ui.KeyEnter)
	if d.buffer.String() != "return\n" {
		t.Fatalf("completion swallowed newline: %q", d.buffer.String())
	}
}
