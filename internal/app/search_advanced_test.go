package app

import (
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"

	"mte/internal/loc"
	"mte/internal/settings"
)

func TestSearchHistoryNavigationAndClear(t *testing.T) {
	root := t.TempDir()
	write(t, root, "words", "alpha beta beta")
	store := settings.Store{Dir: t.TempDir()}
	a, tt, c := preferenceApp(t, root, store)
	h := &a.searchOptions.history
	t.Cleanup(h.wait)
	tt.Key(ui.Cmd|ui.Shift, ui.KeyF)
	for _, query := range []string{"alpha", "beta", "alpha"} {
		click(t, tt, loc.SearchClear())
		tt.Type(query)
		waitSearch(t, tt, loc.SearchCount(1, strings.Count("alpha beta beta", query)))
		tt.Advance(650 * time.Millisecond)
	}
	h.wait()
	want := []string{"alpha", "beta"}
	if terms, err := store.LoadSearchHistory(root); err != nil || !slices.Equal(terms, want) {
		t.Fatal("history not persisted", terms, err)
	}
	if other, err := store.LoadSearchHistory(t.TempDir()); err != nil || len(other) > 0 {
		t.Fatal("history crossed workspace boundary", other, err)
	}
	click(t, tt, loc.SearchClear())
	tt.Type("draft")
	for _, step := range []struct {
		key  ui.Key
		want string
	}{{ui.KeyUp, "alpha"}, {ui.KeyUp, "beta"}, {ui.KeyDown, "alpha"}, {ui.KeyDown, "draft"}} {
		tt.Key(ui.Alt, step.key)
		if a.query.Peek() != step.want {
			t.Fatalf("history key %v: %q, want %q", step.key, a.query.Peek(), step.want)
		}
	}
	click(t, tt, loc.SearchHistory())
	if menu := openMenuLabels(tt); !slices.Equal(menu, []string{"alpha", "beta", "-", loc.SearchHistoryClear()}) {
		t.Fatal("history menu", menu)
	}
	chooseExplorerItem(t, tt, "beta")
	waitSearch(t, tt, loc.SearchCount(1, 2))
	if a.query.Peek() != "beta" || !tt.Focused(loc.FilesSearchQuery()) {
		t.Fatal("menu did not restore search and focus")
	}
	click(t, tt, loc.SearchHistory())
	chooseExplorerItem(t, tt, loc.SearchHistoryClear())
	h.wait()
	if terms, err := store.LoadSearchHistory(root); err != nil || len(terms) != 0 || a.query.Peek() != "beta" {
		t.Fatal("clear should remove stored history but leave the search intact", terms, err)
	}
	c.Post(func() { a.changePreference(userScope, searchHistoryEnabled, "false") })
	tt.Frame()
	click(t, tt, loc.SearchClear())
	tt.Type("alpha")
	waitSearch(t, tt, loc.SearchCount(1, 1))
	h.wait()
	if terms, err := store.LoadSearchHistory(root); err != nil || len(terms) != 0 || len(h.terms) > 0 {
		t.Fatal("history disabled", terms, err)
	}
	if _, ok := tt.Find(loc.SearchHistory()); ok {
		t.Fatal("history is visible despite being disabled")
	}
}

func TestSearchHistoryRestoresBoundedTerms(t *testing.T) {
	root := t.TempDir()
	store := settings.Store{Dir: t.TempDir()}
	queries := []string{"", "one", "one", strings.Repeat("x", 513), "\n", "two"}
	for i := range searchHistoryLimit {
		queries = append(queries, fmt.Sprint(i))
	}
	if err := store.SaveSearchHistory(root, queries); err != nil {
		t.Fatal(err)
	}
	a, tt, _ := preferenceApp(t, root, store)
	tt.Key(ui.Cmd|ui.Shift, ui.KeyF)
	h := &a.searchOptions.history
	until(t, tt, func() bool { return len(h.terms) > 0 })
	if len(h.terms) != searchHistoryLimit || !slices.Equal(h.terms[:3], []string{"one", "two", "0"}) {
		t.Fatal(h.terms)
	}
}

func TestSearchInSelectedFolder(t *testing.T) {
	root := t.TempDir()
	const dir = "子目录,[1]"
	write(t, root, dir+"/a.txt", "findme")
	write(t, root, "src/"+dir+"/b.txt", "findme")
	write(t, root, dir+"-copy/c.txt", "findme")
	a, tt := testApp(t, root)
	until(t, tt, func() bool { return tt.HasExactText(dir) })
	explorerMenu(t, tt, dir)
	chooseExplorerItem(t, tt, loc.SearchInFolder())
	if a.searchOptions.folder.Peek() != dir || a.mode.Peek() != 1 || !tt.Focused(loc.FilesSearchQuery()) {
		t.Fatal("folder search did not focus text input", tt.Texts())
	}
	tt.Type("findme")
	waitSearch(t, tt, loc.SearchCount(1, 1))
	if !tt.HasExactText("a.txt") || tt.HasExactText("b.txt") || tt.HasExactText("c.txt") {
		t.Fatal("folder name was interpreted as a glob", tt.Texts())
	}
	tt.Key(ui.Cmd, ui.KeyDown)
	tt.Key(0, ui.KeyEnter)
	until(t, tt, func() bool { return a.current() != nil })
	if a.current().path != filepath.Join(root, dir, "a.txt") {
		t.Fatal(a.current().path)
	}
	click(t, tt, loc.SearchClearFolder())
	waitSearch(t, tt, loc.SearchCount(3, 3))
}

func TestSearchPreviewRegexAndDraft(t *testing.T) {
	root := t.TempDir()
	write(t, root, "a.txt", "x1 x2\r\n")
	write(t, root, "b.txt", "x3")
	a, tt := testApp(t, root)
	d := openPreferenceFile(t, a, tt, "a.txt")
	tt.Type("draft ")
	tt.Resize(740, 430)
	tt.Key(ui.Cmd|ui.Shift, ui.KeyH)
	click(t, tt, loc.SearchRegex())
	tt.Type("x([0-9])")
	waitSearch(t, tt, loc.SearchCount(2, 3))
	click(t, tt, loc.CmdReplace())
	tt.Type("y-$1")
	checkPreview := func(row, path, old, after string) {
		t.Helper()
		click(t, tt, row)
		p := a.searchOptions.preview.Peek()
		if _, ok := tt.Find(loc.SearchPreview()); !ok || p == nil || p.path != path || a.searchOptions.confirm.Peek() != nil {
			t.Fatal("expected the selected file in the preview editor", path, tt.Texts())
		}
		until(t, tt, func() bool { return p.diff.Peek() != nil || p.failure.Peek() != "" })
		diff := p.diff.Peek()
		if diff == nil || diff.Old == nil || diff.New == nil {
			t.Fatal("missing diff", path, p.failure.Peek())
		}
		if diff.Editable || diff.Layout != editor.DiffUnified || diff.Old.String() != old || diff.New.String() != after || len(a.tabs.Peek()) != 1 || d.edit.Buffer.String() != "draft x1 x2\n" {
			t.Fatalf("bad preview %s: %q -> %q", path, diff.Old.String(), diff.New.String())
		}
	}
	checkPreview("a.txt:1:7 draft x1 x2", "a.txt", "draft x1 x2\n", "draft y-1 y-2\n")
	checkPreview("b.txt:1:1 x3", "b.txt", "x3", "y-3")
	checkPreview("a.txt:1:10 draft x1 x2", "a.txt", "draft x1 x2\n", "draft y-1 y-2\n")
	tt.Key(0, ui.KeyEscape)
	if a.searchOptions.preview.Peek() != nil || len(a.tabs.Peek()) != 1 || d.edit.Buffer.String() != "draft x1 x2\n" {
		t.Fatal("cancel affected editor")
	}
	click(t, tt, loc.SearchReplaceOne())
	until(t, tt, func() bool { return !a.searchOptions.busy.Peek() && d.edit.Buffer.String() == "draft y-1 x2\n" })
	checkBytes(t, d, "x1 x2\r\n")
}

func TestSearchReplaceAllRejectsChangedFile(t *testing.T) {
	root := t.TempDir()
	write(t, root, "a.txt", "red")
	write(t, root, "b.txt", "red")
	a, tt := testApp(t, root)
	tt.Key(ui.Cmd|ui.Shift, ui.KeyH)
	tt.Type("red")
	waitSearch(t, tt, loc.SearchCount(2, 2))
	click(t, tt, loc.SearchReplaceAll())
	waitReplacementReady(t, tt)
	if a.searchOptions.preview.Peek() != nil || a.canRunMenu(false) || !tt.HasText(loc.SearchConfirmDelete(2, 2)) {
		t.Fatal("expected confirmation of a two-file deletion", tt.Texts())
	}
	write(t, root, "b.txt", "red\nexternal")
	click(t, tt, loc.CmdReplace())
	until(t, tt, func() bool { return !a.searchOptions.busy.Peek() && tt.HasText(loc.SearchReplaceStale()) })
	if len(a.tabs.Peek()) != 0 {
		t.Fatal("a changed file allowed a partial batch")
	}
}
