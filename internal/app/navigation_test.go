package app

import (
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"

	"mte/internal/loc"
	"mte/internal/settings"
)

func historyKey(t *testing.T, a *app, tt *ui.Tester, id string) {
	t.Helper()
	keys := a.keys.peek(id)
	if len(keys) == 0 {
		t.Fatalf("missing binding for %s", id)
	}
	k := keys[0]
	tt.Key(k.first.Mods, k.first.Key)
	if !k.second.IsZero() {
		tt.Key(k.second.Mods, k.second.Key)
	}
}

func TestNavigationHistory(t *testing.T) {
	root := t.TempDir()
	write(t, root, "one.txt", "第一行\n第二行\n第三行\n")
	write(t, root, "two.txt", "second\n")
	write(t, root, "third.txt", "third\n")
	a, tt, c := preferenceApp(t, root, settings.Store{})
	first := openPreferenceFile(t, a, tt, "one.txt")
	tt.Type("前")
	edited := first.edit.CursorPos()
	if !a.canGoLastEdit() || a.canGoBack() {
		t.Fatalf("typing history: %+v", a.nav)
	}
	tt.Key(ui.Ctrl, ui.KeyG)
	tt.Type("2:2")
	tt.Key(0, ui.KeyEscape)
	if a.canGoBack() || first.edit.CursorPos() != edited {
		t.Fatal("a cancelled preview became a navigation stop")
	}
	tt.Key(ui.Ctrl, ui.KeyG)
	tt.Type("2:2")
	tt.Key(0, ui.KeyEnter)
	target := first.edit.CursorPos()
	if !a.canGoBack() || target != (editor.Pos{Line: 1, Col: 3}) {
		t.Fatalf("short line jump was not recorded: %v %+v", target, a.nav)
	}
	click(t, tt, loc.GoBack())
	if first.edit.CursorPos() != edited || a.canGoBack() || !a.canGoForward() {
		t.Fatalf("Back did not restore UTF-8 position: %+v", a.nav)
	}
	click(t, tt, loc.GoForward())
	if first.edit.CursorPos() != target || a.canGoForward() {
		t.Fatal("Forward did not restore the accepted jump")
	}
	second := openPreferenceFile(t, a, tt, "two.txt")
	historyKey(t, a, tt, "workbench.goBack")
	if a.current() != first || first.edit.CursorPos() != target || !first.edit.Focused() {
		t.Fatalf("cross-file back failed: %+v", a.nav)
	}
	historyKey(t, a, tt, "workbench.goForward")
	if a.current() != second || !second.edit.Focused() {
		t.Fatal("cross-file forward did not reach second tab")
	}
	historyKey(t, a, tt, "workbench.lastEdit")
	if a.current() != first || first.edit.CursorPos() != edited {
		t.Fatalf("last edit was lost: %+v", a.nav)
	}
	historyKey(t, a, tt, "workbench.goBack")
	if a.current() != second {
		t.Fatal("last edit jump has no back entry")
	}
	c.Post(func() { a.openFile(filepath.Join(root, "third.txt"), 1, 1) })
	until(t, tt, func() bool { return a.current().title() == "third.txt" })
	if a.canGoForward() {
		t.Fatal("a new navigation kept the old forward branch")
	}
}

func TestHistoryReopensPreviewAndClearsOnWorkspaceChange(t *testing.T) {
	root := t.TempDir()
	write(t, root, "a.txt", "one\ntwo\n")
	write(t, root, "b.txt", "two\n")
	a, tt, c := preferenceApp(t, root, settings.Store{})
	d := openPreferenceFile(t, a, tt, "a.txt")
	d.edit.GoTo(editor.Pos{Line: 1, Col: 1})
	tt.Frame()
	second := openPreferenceFile(t, a, tt, "b.txt")
	if len(a.tabs.Peek()) != 1 {
		t.Fatal("the second file did not replace the preview")
	}
	historyKey(t, a, tt, "workbench.goBack")
	until(t, tt, func() bool { return a.current().path == d.path })
	if a.current().edit.CursorPos() != (editor.Pos{Line: 1, Col: 1}) || !a.canGoForward() {
		t.Fatal("reopening replaced preview lost cursor or forward history")
	}
	historyKey(t, a, tt, "workbench.goForward")
	if a.current() != second {
		t.Fatal("wrong tab after forward")
	}
	tt.Key(ui.Cmd, ui.KeyW)
	if !a.canReopenClosed() {
		t.Fatal("missing closed tab history")
	}
	newRoot := t.TempDir()
	c.Post(func() { a.openPath(newRoot) })
	tt.Frame()
	if a.canGoBack() || a.canGoForward() || a.canReopenClosed() || a.canGoLastEdit() {
		t.Fatal("workspace change retained unrelated history")
	}
}

func TestTabPinCloseAndReopen(t *testing.T) {
	root := t.TempDir()
	for _, name := range []string{"a.txt", "b.txt", "c.txt"} {
		write(t, root, name, "one\n两行\n")
	}
	a, tt, c := preferenceApp(t, root, settings.Store{})
	one := openPreferenceFile(t, a, tt, "a.txt")
	tt.Key(ui.Cmd, ui.KeyS)
	two := openPreferenceFile(t, a, tt, "b.txt")
	historyKey(t, a, tt, "workbench.pin")
	if !two.isPinned() || two.preview.Peek() || a.tabs.Peek()[0] != two || a.current() != two {
		t.Fatal("pin did not keep and move the preview")
	}
	tt.Key(ui.Cmd, ui.KeyW)
	if a.current() != two || len(a.tabs.Peek()) != 2 {
		t.Fatal("keyboard shortcut closed pinned tab")
	}
	three := openPreferenceFile(t, a, tt, "c.txt")
	three.edit.GoTo(editor.Pos{Line: 1, Col: 3})
	tt.Frame()
	if !a.canCloseOthers(one) || !a.canCloseRight(one) || a.canCloseRight(three) {
		t.Fatal("tab close commands available for wrong target")
	}
	// Use the context menu on an inactive tab.
	tt.Key(ui.Cmd, ui.KeyB)
	menu := explorerMenu(t, tt, one.title())
	if !slices.Contains(menu, loc.CloseRight()) {
		t.Fatal(menu)
	}
	chooseExplorerItem(t, tt, loc.CloseRight())
	if !slices.Equal(a.tabs.Peek(), []*document{two, one}) || a.current() != one || !a.canReopenClosed() {
		t.Fatalf("close right failed: %v", a.tabs.Peek())
	}
	tt.Key(ui.Cmd|ui.Shift, ui.KeyT)
	until(t, tt, func() bool { return a.current().path == three.path })
	if a.current().edit.CursorPos() != (editor.Pos{Line: 1, Col: 3}) || a.current().preview.Peek() || a.canReopenClosed() {
		t.Fatal("reopen lost cursor or reopened as replaceable preview")
	}
	c.Post(func() { a.closeOthers(one) })
	tt.Frame()
	if !slices.Equal(a.tabs.Peek(), []*document{two, one}) {
		t.Fatal("bulk close removed pinned tab")
	}
	click(t, tt, loc.UnpinTab())
	if two.isPinned() || a.current() != one || !a.canCloseOthers(one) {
		t.Fatal("unpin changed the selection or left tab protected")
	}
}

func TestBulkCloseGuardAndSharedViews(t *testing.T) {
	root := t.TempDir()
	for _, name := range []string{"first.txt", "second.txt", "last.txt"} {
		write(t, root, name, "text")
	}
	a, tt, c := preferenceApp(t, root, settings.Store{})
	first := openPreferenceFile(t, a, tt, "first.txt")
	tt.Type("one ")
	second := openPreferenceFile(t, a, tt, "second.txt")
	tt.Type("two ")
	last := openPreferenceFile(t, a, tt, "last.txt")
	tt.Type("three ")
	c.Post(func() { a.closeOthers(last) })
	tt.Frame()
	if !a.confirm.Peek() || len(a.pending) != 2 || len(a.tabs.Peek()) != 3 {
		t.Fatal("expected single confirmation for exactly two unsaved documents")
	}
	if !tt.HasExactText("是否要保存对下列 2 个文件的更改?") ||
		!tt.HasExactText("first.txt\nsecond.txt\n\n如果不保存，你的更改将丢失。") {
		t.Fatalf("expected the two closing files and the unsaved changes warning: %q", tt.Texts())
	}
	click(t, tt, loc.Cancel())
	if !slices.Equal(a.tabs.Peek(), []*document{first, second, last}) {
		t.Fatal("cancel closed a tab")
	}
	c.Post(func() { a.closeOthers(last) })
	tt.Frame()
	click(t, tt, loc.SaveAll())
	until(t, tt, func() bool { return len(a.tabs.Peek()) == 1 })
	checkBytes(t, first, "one text")
	checkBytes(t, second, "two text")
	checkBytes(t, last, "text")
	if a.current() != last || !last.modified() {
		t.Fatal("save also touched the kept document")
	}
	tt.Key(ui.Cmd, ui.KeyBackslash)
	copy := a.current()
	tt.Key(ui.Cmd|ui.Shift, ui.KeyT)
	until(t, tt, func() bool { return a.current() != copy })
	if !strings.HasSuffix(a.current().path, "first.txt") {
		t.Fatal("reopen did not unwind the batch in tab order")
	}
	// Open another tab in the second split, then close the shared tab.
	kept := openPreferenceFile(t, a, tt, "second.txt")
	c.Post(func() { a.closeOthers(kept) })
	tt.Frame()
	if a.confirm.Peek() || !last.modified() || len(a.tabs.viewsOf(last)) != 1 {
		t.Fatal("bulk close prompted for a surviving shared buffer")
	}
}
