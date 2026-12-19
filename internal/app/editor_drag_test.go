package app

import (
	"testing"

	"github.com/egoist/mygo/ui"

	"mte/internal/loc"
)

func dragBounds(t *testing.T, tt *ui.Tester, role ui.AccessRole, d *document) ui.Rect {
	t.Helper()
	item, ok := tt.AccessByRole(role, d.title())
	if !ok || item.Offscreen {
		t.Fatalf("missing visible %v for %q", role, d.title())
	}
	return item.Bounds
}

func TestDragEditorGroups(t *testing.T) {
	root := t.TempDir()
	for _, name := range []string{"a.txt", "b.txt", "c.txt"} {
		write(t, root, name, "")
	}
	a, tt := testApp(t, root)
	const width = 1200
	tt.Resize(width, 680)
	tab := func(d *document) ui.Rect { return dragBounds(t, tt, ui.RoleTab, d) }
	body := func(d *document) ui.Rect { return dragBounds(t, tt, ui.RoleTextField, d) }
	first := openPreferenceFile(t, a, tt, "a.txt")
	tt.Type("first")
	second := openPreferenceFile(t, a, tt, "b.txt")
	tt.Type("second")
	// Drag past the minimap to the right edge of the window.
	tt.Drag(tab(second).Center(), ui.Point{X: width - 10, Y: body(second).Center().Y})
	left, right := body(first), body(second)
	if left.X+left.W > right.X || left.Y != right.Y || a.current() != second || !second.edit.Focused() {
		t.Fatalf("expected a focused right split, got %v and %v", left, right)
	}
	tt.Key(ui.Cmd, ui.KeyZ)
	if second.modified() || !first.modified() {
		t.Fatal("undo did not follow the dragged document")
	}
	tt.Key(ui.Cmd|ui.Shift, ui.KeyZ)
	if second.edit.Buffer.String() != "second" || !second.modified() {
		t.Fatal("lost the dragged document's redo history")
	}

	third := openPreferenceFile(t, a, tt, "c.txt")
	if body(first) != left || body(third) != right {
		t.Fatal("opening a preview did not target the active group")
	}
	tt.Drag(tab(third).Center(), ui.Point{X: right.Center().X, Y: right.Y + right.H - 10})
	top, bottom := body(second), body(third)
	if top.Y+top.H > bottom.Y || top.X != bottom.X || body(first) != left || third.preview.Peek() {
		t.Fatalf("expected a split inside the right group, got %v and %v", top, bottom)
	}

	// Moving the only tab away removes the empty group.
	tt.Drag(tab(third).Center(), left.Center())
	if a.current() != third || body(third) != left || body(second) != right {
		t.Fatal("dropping on the left editor did not merge and restore the right group")
	}
	tt.ClickAt(tab(first).Center())
	tt.ClickAt(right.Center())
	if a.current() != second || !second.edit.Focused() {
		t.Fatal("clicking a visible editor did not switch the active group")
	}
	tt.Key(ui.Cmd, ui.KeyS)
	until(t, tt, func() bool { return !second.saving.Peek() && !second.modified() })
	checkBytes(t, second, "second")
	checkBytes(t, first, "")
	tt.Key(ui.Cmd, ui.KeyW)
	if _, ok := tt.AccessByRole(ui.RoleTab, second.title()); ok || a.current() != first || body(first).W <= left.W {
		t.Fatal("closing the last right tab did not return to the left editor")
	}
	if !first.modified() || first.edit.Buffer.String() != "first" {
		t.Fatal("lost the unsaved edit during the moves")
	}
	tt.Key(ui.Cmd, ui.KeyZ)
	if first.modified() || first.edit.Buffer.String() != "" {
		t.Fatal("the surviving editor lost focus or undo history")
	}
}

func TestDragEditorCancelAndReorder(t *testing.T) {
	root := t.TempDir()
	write(t, root, "a.txt", "a")
	write(t, root, "b.txt", "b")
	a, tt := testApp(t, root)
	tab := func(d *document) ui.Rect { return dragBounds(t, tt, ui.RoleTab, d) }
	body := func(d *document) ui.Rect { return dragBounds(t, tt, ui.RoleTextField, d) }
	first := openPreferenceFile(t, a, tt, "a.txt")
	tt.Key(ui.Cmd, ui.KeyS)
	second := openPreferenceFile(t, a, tt, "b.txt")
	full := body(second)
	edge := ui.Point{X: full.X + 10, Y: full.Center().Y}
	tt.PressButton(tab(second).Center(), 0, 1)
	tt.MoveTo(edge)
	tt.Key(0, ui.KeyEscape)
	tt.ReleaseButton(edge, 0)
	if body(second) != full || !second.preview.Peek() || tab(first).X >= tab(second).X {
		t.Fatal("canceling a drag changed the layout or pinned the preview")
	}

	tt.Drag(tab(second).Center(), ui.Point{X: tab(first).X + 8, Y: tab(first).Center().Y})
	if tab(second).X >= tab(first).X || a.current() != second || second.preview.Peek() {
		t.Fatal("dragging before the first tab did not reorder and keep the preview")
	}
	tt.Drag(tab(second).Center(), edge)
	if body(second).X >= body(first).X {
		t.Fatal("expected the dragged tab on the left")
	}
	end := tab(first)
	tt.Drag(tab(second).Center(), ui.Point{X: end.X + end.W - 8, Y: end.Center().Y})
	if tab(second).X <= tab(first).X || a.current() != second || body(second) != full {
		t.Fatal("dropping after a tab in another group did not insert and merge")
	}
	tt.Drag(tab(second).Center(), ui.Point{X: full.Center().X, Y: full.Y + 8})
	if body(second).Y >= body(first).Y {
		t.Fatal("expected the dragged tab above the first editor")
	}
	tt.Key(ui.Cmd, ui.KeyW)
	tt.Drag(tab(first).Center(), edge)
	if a.current() != first || body(first) != full {
		t.Fatal("dragging the only tab into its own edge created an empty group")
	}
}

func TestDragEditorGroupFocusAndResize(t *testing.T) {
	root := t.TempDir()
	for _, name := range []string{"a.txt", "b.txt", "c.txt", "d.txt", "e.txt"} {
		write(t, root, name, name)
	}
	a, tt := testApp(t, root)
	tab := func(d *document) ui.Rect { return dragBounds(t, tt, ui.RoleTab, d) }
	body := func(d *document) ui.Rect { return dragBounds(t, tt, ui.RoleTextField, d) }
	first := openPreferenceFile(t, a, tt, "a.txt")
	tt.Key(ui.Cmd, ui.KeyS)
	second := openPreferenceFile(t, a, tt, "b.txt")
	tt.Drag(tab(second).Center(), ui.Point{X: 1040, Y: body(second).Center().Y})
	left, right := body(first), body(second)
	at := ui.Point{X: right.X - 1, Y: right.Center().Y}
	moved := ui.Point{X: at.X + 55, Y: at.Y}
	tt.Drag(at, moved)
	if body(first).W <= left.W || body(second).W >= right.W {
		t.Fatal("divider did not resize the groups")
	}
	tt.PressButton(moved, 0, 2)
	tt.ReleaseButton(moved, 0)
	if body(first) != left || body(second) != right {
		t.Fatal("double clicking the divider did not restore equal widths")
	}

	// Both tabs are already visible. Changing groups must also move the
	// input focus, even when there is no selection change inside a group.
	tt.ClickAt(tab(first).Center())
	tt.Type("left ")
	if !first.edit.Focused() || first.edit.Buffer.String() != "left a.txt" || second.modified() {
		t.Fatal("clicking a visible tab did not give its editor the keyboard")
	}
	third := openPreferenceFile(t, a, tt, "c.txt")
	tt.ClickAt(tab(second).Center())
	fourth := openPreferenceFile(t, a, tt, "d.txt")
	fifth := openPreferenceFile(t, a, tt, "e.txt")
	if _, ok := tt.AccessByRole(ui.RoleTab, fourth.title()); ok || body(third) != left || body(fifth) != right || !third.preview.Peek() {
		t.Fatal("a preview replaced a tab outside the active group")
	}
	// Both groups stay mounted. The moved editor must receive input
	// after its old view detaches, without replacing the other preview.
	tt.Drag(tab(fifth).Center(), left.Center())
	tt.Type("moved ")
	if body(fifth) != left || body(second) != right || !fifth.edit.Focused() ||
		fifth.edit.Buffer.String() != "moved e.txt" || !third.preview.Peek() {
		t.Fatal("cross-group drop lost its editor or changed the other preview")
	}
	openPreferenceFile(t, a, tt, "b.txt")
	if a.current() != second || !second.edit.Focused() || len(a.tabs.Peek()) != 4 {
		t.Fatal("reopening an existing file did not return to its group")
	}
}

func TestDragRenderedPreview(t *testing.T) {
	root, next := t.TempDir(), t.TempDir()
	write(t, root, "note.txt", "note")
	write(t, root, "guide.md", "# Guide")
	a, tt := testApp(t, root)
	note := openPreferenceFile(t, a, tt, "note.txt")
	tt.Type("draft ")
	guide := openPreferenceFile(t, a, tt, "guide.md")
	tt.Type("# Changes\n\n")
	pos := guide.edit.Cursor()
	click(t, tt, "预览")
	tt.Drag(dragBounds(t, tt, ui.RoleTab, guide).Center(), ui.Point{X: 1040, Y: 240})
	left := dragBounds(t, tt, ui.RoleTextField, note)
	if !tt.HasExactText("Changes") || !tt.HasExactText("Markdown 预览") || a.current() != guide {
		t.Fatal("dragging a rendered tab lost its preview or unsaved changes")
	}
	tt.ClickAt(left.Center())
	click(t, tt, "编辑源码")
	if a.current() != guide || !guide.edit.Focused() || guide.edit.Cursor() != pos {
		t.Fatal("the other group's preview action did not restore its source editor")
	}
	tt.DropFiles(left.Center(), next)
	if len(a.pending) != 2 {
		t.Fatal("workspace switch did not check both groups")
	}
	click(t, tt, loc.SaveAll())
	until(t, tt, func() bool { return a.root.Peek() == next })
	checkBytes(t, note, "draft note")
	checkBytes(t, guide, "# Changes\n\n# Guide")
	if a.current() != nil || len(a.tabs.layout.Peek().groups()) != 1 {
		t.Fatal("workspace switch retained old panes")
	}
}
