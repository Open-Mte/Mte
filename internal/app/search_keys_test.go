package app

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"mte/internal/loc"
)

func TestSearchInputHistoryAndFocus(t *testing.T) {
	root := t.TempDir()
	write(t, root, "words.txt", "alpha beta beta")
	a, tt := testApp(t, root)
	tt.Key(ui.Cmd|ui.Shift, ui.KeyH)
	tt.Type("alpha")
	waitSearch(t, tt, loc.SearchCount(1, 1))
	tt.Key(ui.Cmd, ui.KeyDown)
	if !tt.Focused(loc.CmdReplace()) {
		t.Fatal("missing replacement focus")
	}
	tt.Type("old")
	tt.Advance(650 * time.Millisecond)
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("draft")
	tt.Key(0, ui.KeyUp)
	if a.query.Peek() != "alpha" || a.searchOptions.replace.Peek() != "old" {
		t.Fatal("histories crossed fields")
	}
	tt.Key(0, ui.KeyDown)
	if a.searchOptions.replace.Peek() != "draft" {
		t.Fatal("lost replacement draft")
	}
	tt.Key(ui.Cmd, ui.KeyUp)
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("beta")
	waitSearch(t, tt, loc.SearchCount(1, 2))
	tt.Key(0, ui.KeyUp)
	if a.query.Peek() != "alpha" || !tt.Focused(loc.FilesSearchQuery()) {
		t.Fatal("plain Up did not select the previous search")
	}
	tt.Key(ui.Alt, ui.KeyDown)
	if a.query.Peek() != "beta" {
		t.Fatal("Alt+Down did not restore the search draft")
	}
	tt.Key(ui.Cmd|ui.Shift, ui.KeyJ)
	waitSearch(t, tt, loc.SearchCount(1, 2))
	if !tt.Focused(loc.SearchIncludes()) {
		t.Fatal("expanded details should focus include patterns")
	}
	for _, label := range []string{loc.SearchExcludes(), loc.SearchResults()} {
		tt.Key(ui.Cmd, ui.KeyDown)
		if !tt.Focused(label) {
			t.Fatal("missing focus", label, tt.Texts())
		}
	}
	tt.Key(0, ui.KeyDown)
	if a.query.Peek() != "beta" || a.searchOptions.view.selected.Peek().Column != 12 {
		t.Fatal("tree arrows read history or missed the next hit", a.searchOptions.view.selected.Peek())
	}
	tt.Key(0, ui.KeyUp)
	for _, label := range []string{loc.SearchExcludes(), loc.SearchIncludes(), loc.CmdReplace(), loc.FilesSearchQuery()} {
		tt.Key(ui.Cmd, ui.KeyUp)
		if !tt.Focused(label) {
			t.Fatal("missing reverse focus", label)
		}
	}
	if len(tt.Untracked()) > 0 || len(tt.StaticEffects()) > 0 {
		t.Fatal(tt.Untracked(), tt.StaticEffects())
	}
}

func TestSearchShortcutsRespectBindingsAndMode(t *testing.T) {
	root := t.TempDir()
	write(t, root, "words.txt", "cat Cat cats")
	a, tt := testApp(t, root)
	tt.Key(ui.Cmd|ui.Shift, ui.KeyF)
	tt.Type("cat")
	waitSearch(t, tt, loc.SearchCount(1, 3))
	tt.Advance(650 * time.Millisecond)
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("Cat")
	remapScopedKey(t, a, tt, "search.previous", keyOf(ui.Cmd, ui.KeyF7))
	tt.Key(0, ui.KeyUp)
	if a.query.Peek() != "Cat" {
		t.Fatal("removed Up still active")
	}
	tt.Key(ui.Cmd, ui.KeyF7)
	if a.query.Peek() != "cat" {
		t.Fatal("remapped history key ignored")
	}
	opt := searchOptionModifier()
	for _, key := range []ui.Key{ui.KeyC, ui.KeyW, ui.KeyR, ui.KeyP} {
		tt.Key(opt, key)
	}
	f := &a.searchOptions
	if !f.matchCase.Peek() || !f.wholeWord.Peek() || !f.regex.Peek() || f.preserveCase.Peek() {
		t.Fatal("search options or hidden replacement toggled incorrectly")
	}
	waitSearch(t, tt, loc.SearchCount(1, 1))
	tt.Key(ui.Cmd|ui.Alt, ui.KeyEnter)
	if f.confirm.Peek() != nil || f.preview.Peek() != nil || f.busy.Peek() {
		t.Fatal("hidden replacement field accepted Replace All")
	}
	tt.Key(ui.Cmd|ui.Shift, ui.KeyH)
	tt.Key(opt, ui.KeyP)
	if !f.preserveCase.Peek() {
		t.Fatal("preserve case shortcut missing")
	}
	tt.Key(ui.Cmd|ui.Alt, ui.KeyEnter)
	waitReplacementReady(t, tt)
	if f.confirm.Peek() == nil || f.preview.Peek() != nil || !tt.HasText(loc.SearchConfirmDelete(1, 1)) {
		t.Fatal("Replace All should confirm deletion of the only match", tt.Texts())
	}
	tt.Key(0, ui.KeyEscape)
	if f.confirm.Peek() != nil || f.busy.Peek() || a.current() != nil {
		t.Fatal("canceling Replace All changed an editor")
	}
}

func TestSearchFolderKeyAndOpenSide(t *testing.T) {
	root := t.TempDir()
	write(t, root, "src/main.go", "a b")
	write(t, root, "outside.go", "a b")
	a, tt := testApp(t, root)
	d := openPreferenceFile(t, a, tt, "outside.go")
	tt.Type("edit")
	click(t, tt, "src")
	tt.Key(ui.Alt|ui.Shift, ui.KeyF)
	if a.searchOptions.folder.Peek() != "src" || !tt.Focused(loc.FilesSearchQuery()) {
		t.Fatal("Find in Folder shortcut lost the folder", tt.Texts())
	}
	tt.Type("b")
	waitSearch(t, tt, loc.SearchCount(1, 1))
	tt.Key(ui.Cmd, ui.KeyDown)
	tt.Key(ui.Ctrl, ui.KeyEnter)
	until(t, tt, func() bool { return len(a.tabs.layout.Peek().groups()) == 2 })
	if a.current() == d || a.current().title() != "main.go" || a.current().edit.Cursor() != 2 || !d.modified() {
		t.Fatal("open to side changed original editor or lost the target position")
	}
}

func TestSearchResultShortcuts(t *testing.T) {
	root := t.TempDir()
	write(t, root, "a.txt", "cat cat cat")
	write(t, root, "b.txt", "cat")
	a, tt := testApp(t, root)
	tt.Key(ui.Cmd|ui.Shift, ui.KeyH)
	tt.Type("cat")
	waitSearch(t, tt, loc.SearchCount(2, 4))
	tt.Key(0, ui.KeyF4)
	until(t, tt, func() bool { return a.current() != nil })
	if a.current().title() != "a.txt" || a.current().edit.Cursor() != 0 {
		t.Fatal("F4 skipped first hit")
	}
	tt.Key(0, ui.KeyF4)
	if a.current().edit.Cursor() != 4 {
		t.Fatal("F4 did not advance")
	}
	tt.Key(ui.Shift, ui.KeyF4)
	if a.current().edit.Cursor() != 0 {
		t.Fatal("Shift+F4 did not go back")
	}
	d := a.current()
	click(t, tt, loc.CmdReplace())
	tt.Type("dog")
	tt.Key(ui.Cmd, ui.KeyDown)
	tt.Key(ui.Cmd|ui.Shift, ui.Key1)
	waitSearch(t, tt, loc.SearchCount(2, 3))
	if a.searchOptions.confirm.Peek() != nil || d.edit.Buffer.String() != "dog cat cat" {
		t.Fatal("replace selected match did not directly change just the first occurrence", tt.Texts())
	}
	click(t, tt, loc.CmdReplace())
	tt.Key(ui.Cmd, ui.KeyDown)
	tt.Key(0, ui.KeyLeft)
	tt.Key(ui.Cmd|ui.Shift, ui.KeyEnter)
	waitSearch(t, tt, loc.SearchCount(1, 1))
	if a.searchOptions.confirm.Peek() != nil || d.edit.Buffer.String() != "dog dog dog" || !d.modified() || len(a.tabs.Peek()) != 1 || !tt.HasExactText("b.txt") {
		t.Fatal("replace selected file did not directly change all remaining matches in a.txt", tt.Texts())
	}
	checkBytes(t, d, "cat cat cat")
}

func TestSearchSubmitCancelAndReplaceFocus(t *testing.T) {
	root := t.TempDir()
	write(t, root, "a.txt", "needle")
	a, tt := testApp(t, root)
	tt.Key(ui.Cmd|ui.Shift, ui.KeyH)
	tt.Type("needle")
	tt.Key(0, ui.KeyEscape)
	tt.Advance(250 * time.Millisecond)
	v := a.searchOptions.view
	if a.query.Peek() != "needle" || v.results.Peek().pending || len(v.results.Peek().hits) != 0 {
		t.Fatal("cancel should stop pending search, preserving the input")
	}
	tt.Key(0, ui.KeyEnter)
	waitSearch(t, tt, loc.SearchCount(1, 1))
	if a.current() != nil || !tt.Focused(loc.FilesSearchQuery()) {
		t.Fatal("Enter in the search box should search, not open an editor")
	}
	tt.Key(0, ui.KeyTab)
	if !tt.Focused(loc.CmdReplace()) {
		t.Fatal("Tab should enter the replace box")
	}
	tt.Type("draft")
	tt.Key(ui.Shift, ui.KeyTab)
	if !tt.Focused(loc.FilesSearchQuery()) {
		t.Fatal("Shift+Tab should return to search")
	}
	tt.Key(0, ui.KeyTab)
	tt.Key(0, ui.KeyEscape)
	if a.searchOptions.replacing.Peek() || !tt.Focused(loc.FilesSearchQuery()) || a.query.Peek() != "needle" || a.searchOptions.replace.Peek() != "draft" {
		t.Fatal("Escape should only close replace and keep both drafts")
	}
}
