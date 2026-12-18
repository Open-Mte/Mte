package main

import (
	"path/filepath"
	"slices"
	"testing"

	"github.com/egoist/mygo/ui"

	"mte/internal/loc"
	"mte/internal/settings"
)

func TestFilesExcludeExplorerAndRecent(t *testing.T) {
	root := t.TempDir()
	write(t, root, "src/note.txt", "saved")
	write(t, root, "src/keep.txt", "keep")
	write(t, root, "node_modules/lib.js", "lib")
	write(t, root, "vendor/tool.txt", "vendor")
	a, tt, c := preferenceApp(t, root, settings.Store{})
	set := func(value string) {
		c.Post(func() { a.changePreference(workspaceScope, filesExclude, value) })
		tt.Frame()
	}
	visible := func(name string) bool {
		_, ok := tt.AccessByRole(ui.RoleTreeItem, name)
		return ok
	}
	until(t, tt, func() bool { return visible("src") })
	if visible("node_modules") || !visible("vendor") {
		t.Fatal("wrong explorer defaults", tt.Texts())
	}
	click(t, tt, "src")
	until(t, tt, func() bool { return visible("note.txt") })
	set(`{"**/note.txt":true,"**/node_modules":false}`)
	until(t, tt, func() bool { return visible("node_modules") && visible("keep.txt") && !visible("note.txt") })

	// Opening an excluded file explicitly still works, including edits.
	open := func(path string) {
		c.Post(func() { a.openPath(path) })
		until(t, tt, func() bool { return a.current() != nil && a.current().path == path })
	}
	outside := t.TempDir()
	write(t, outside, "note.txt", "outside")
	external := filepath.Join(outside, "note.txt")
	open(external)
	open(filepath.Join(a.root.Peek(), "src", "note.txt"))
	d := a.current()
	tt.Type("draft ")
	history, recent := slices.Clone(a.history.recent.Peek()), slices.Clone(a.quick.recent)
	tt.Key(ui.Cmd, ui.KeyP)
	inPicker := func(path string) bool {
		_, ok := tt.AccessByRole(ui.RoleListItem, path)
		return ok
	}
	lib := filepath.Join("node_modules", "lib.js")
	until(t, tt, func() bool { return a.quick.cancelIndex == nil && inPicker(lib) })
	rel := filepath.Join("src", "note.txt")
	if inPicker(rel) || !inPicker(external) || !tt.HasExactText(loc.QuickRecent()) || inPicker(filepath.Join("vendor", "tool.txt")) {
		t.Fatal("quick open leaked a hidden path or lost external history", tt.Texts())
	}
	set("")
	until(t, tt, func() bool { return a.quick.cancelIndex == nil && inPicker(rel) && !inPicker(lib) })
	tt.Key(0, ui.KeyEscape)
	until(t, tt, func() bool { return visible("note.txt") && !visible("node_modules") })
	if a.current() != d || d.edit.Buffer.String() != "draft saved" || !d.modified() ||
		!slices.Equal(history, a.history.recent.Peek()) || !slices.Equal(recent, a.quick.recent) {
		t.Fatal("changing exclusions modified the active file or history")
	}
	checkBytes(t, d, "saved")
}

func TestFilesExcludeRefreshSearch(t *testing.T) {
	root := t.TempDir()
	write(t, root, "first.txt", "match")
	write(t, root, "other.txt", "match")
	a, tt, c := preferenceApp(t, root, settings.Store{})
	set := func(value string) {
		c.Post(func() { a.changePreference(userScope, filesExclude, value) })
		tt.Frame()
	}
	d := openPreferenceFile(t, a, tt, "other.txt")
	tt.Type("match ")
	tt.Key(ui.Cmd|ui.Shift, ui.KeyF)
	tt.Type("match")
	waitSearch(t, tt, loc.SearchCount(2, 3))
	const hide = `{"**/other.txt":true}`
	set(hide)
	waitSearch(t, tt, loc.SearchCount(1, 1))
	tt.Key(ui.Cmd|ui.Shift, ui.KeyJ)
	click(t, tt, loc.SearchInOpen())
	waitSearch(t, tt, loc.SearchNoHits())
	set("")
	waitSearch(t, tt, loc.SearchCount(1, 2))
	c.Post(func() { a.find(0); a.query.Set(".txt") })
	tt.Frame()
	waitSearch(t, tt, loc.QuickResultCount(2))
	set(hide)
	waitSearch(t, tt, loc.QuickResultCount(1))

	// A queued Enter must be canceled together with the old content query.
	tt.Key(ui.Cmd|ui.Shift, ui.KeyE)
	tt.Key(ui.Cmd, ui.KeyP)
	tt.Type("%match")
	tt.Key(0, ui.KeyEnter)
	set("")
	waitSearch(t, tt, loc.QuickResultCount(3))
	set(hide)
	waitSearch(t, tt, loc.QuickResultCount(1))
	if !a.quick.open.Peek() || a.current() != d || !d.modified() {
		t.Fatal("a canceled quick search opened a file")
	}
}

func TestFilesExcludeCancelIndexAndSwitchWorkspace(t *testing.T) {
	root, next := t.TempDir(), t.TempDir()
	write(t, root, "pick-a.txt", "")
	write(t, root, "pick-b.txt", "")
	write(t, next, "pick-a.txt", "")
	a, tt, c := preferenceApp(t, root, settings.Store{})
	tt.Key(ui.Cmd, ui.KeyP)
	holdQuickIndex(t, a, tt)
	tt.Type("pick")
	tt.Key(0, ui.KeyEnter)
	c.Post(func() { a.changePreference(workspaceScope, filesExclude, `{"**/pick-a.txt":true}`) })
	tt.Frame()
	until(t, tt, func() bool { return a.quick.cancelIndex == nil && tt.HasExactText(loc.QuickResultCount(1)) })
	if _, ok := tt.AccessByRole(ui.RoleListItem, "pick-b.txt"); !ok || a.current() != nil || !a.quick.open.Peek() {
		t.Fatal("stale selection after rebuilding the file index", tt.Texts())
	}
	tt.Key(0, ui.KeyEscape)
	tt.DropFiles(ui.Point{X: 500, Y: 300}, next)
	tt.Key(ui.Cmd, ui.KeyP)
	tt.Type("pick")
	until(t, tt, func() bool { return a.quick.cancelIndex == nil && tt.HasExactText(loc.QuickResultCount(1)) })
	if _, ok := tt.AccessByRole(ui.RoleListItem, "pick-a.txt"); !ok {
		t.Fatal("previous workspace rules leaked into the new index", tt.Texts())
	}
}
