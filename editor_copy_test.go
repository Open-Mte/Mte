package main

import (
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
)

func testCopyModifier() ui.Modifiers {
	if ui.Cmd == ui.Super {
		return ui.Alt
	}
	return ui.Ctrl
}

// Tester.Drag does not forward held modifiers to pointer events.
func dragCopyTab(tt *ui.Tester, from, to ui.Point) {
	tt.HoldModifiers(testCopyModifier())
	tt.PressButton(from, 0, 1)
	tt.MoveTo(to)
	tt.ReleaseButton(to, 0)
	tt.HoldModifiers(0)
}

func TestDragCopyEditor(t *testing.T) {
	lines := strings.Repeat("\nmore", 200)
	a, tt, left := openStatusFile(t, "shared.txt", "alpha beta"+lines)
	left.edit.Select(0, 5)
	tt.Frame()
	from := dragBounds(t, tt, ui.RoleTab, left).Center()
	dragCopyTab(tt, from, ui.Point{X: 1040, Y: 300})
	groups := a.tabs.layout.Peek().groups()
	if len(groups) != 2 || groups[0].current() != left || len(a.tabs.Peek()) != 1 {
		t.Fatal("copying the only tab should give one open file in two groups")
	}
	right := groups[1].current()
	if right == nil || right.edit == nil || right.edit == left.edit || right.edit.Buffer != left.edit.Buffer ||
		a.current() != right || !right.edit.Focused() {
		t.Fatal("expected a focused second editor sharing the original buffer")
	}

	right.edit.Select(6, 10)
	tt.Type("BETA")
	tt.Frame()
	if left.edit.SelectedText() != "alpha" || right.edit.Cursor() != 10 || !left.modified() || !right.modified() {
		t.Fatal("editing the copy changed the original selection or failed to mark both views dirty")
	}
	tt.ClickAt(groups[0].editor.Bounds().Center())
	left.edit.Select(6, 10)
	if left.edit.SelectedText() != "BETA" {
		t.Fatal("the original view missed edits from the copy")
	}
	left.edit.Select(0, 5)
	tt.Type("ALPHA")
	tt.Frame()
	if left.edit.Cursor() != 5 || right.edit.Cursor() != 10 {
		t.Fatal("editing the original moved the copy's cursor")
	}
	right.edit.Select(0, 5)
	if right.edit.SelectedText() != "ALPHA" {
		t.Fatal("the copied view missed edits from the original")
	}
	tt.Frame()
	tt.Scroll(groups[1].editor.Bounds().Center(), 0, 240)
	if right.edit.ScrollY() <= 0 || left.edit.ScrollY() != 0 {
		t.Fatalf("scroll positions are not independent: %v, %v", left.edit.ScrollY(), right.edit.ScrollY())
	}

	tt.Key(ui.Cmd, ui.KeyS)
	until(t, tt, func() bool { return !left.saving.Peek() && !left.modified() && !right.modified() })
	checkBytes(t, left, "ALPHA BETA"+lines)
	tt.Type("!")
	tt.Key(ui.Cmd, ui.KeyW)
	if a.confirm.Peek() || a.current() != right || !right.modified() || right.edit.Buffer.Line(0) != "ALPHA! BETA" {
		t.Fatal("closing one dirty view should keep the other open with its changes and no prompt")
	}
	tt.Key(ui.Cmd, ui.KeyW)
	if !a.confirm.Peek() || len(a.pending) != 1 {
		t.Fatal("closing the last dirty view must prompt once")
	}
	click(t, tt, "保存")
	until(t, tt, func() bool { return a.current() == nil })
	checkBytes(t, right, "ALPHA! BETA"+lines)
}

func TestDragCopyModifierAtDrop(t *testing.T) {
	a, tt, source := openStatusFile(t, "draft.txt", "file")
	tt.Type("draft ")
	from := dragBounds(t, tt, ui.RoleTab, source).Center()
	to := ui.Point{X: 1040, Y: 300}
	tt.HoldModifiers(testCopyModifier())
	tt.PressButton(from, 0, 1)
	tt.MoveTo(to)
	tt.HoldModifiers(0)
	tt.ReleaseButton(to, 0)
	if len(a.tabs.layout.Peek().groups()) != 1 || a.current() != source {
		t.Fatal("releasing the modifier before dropping should cancel the copy")
	}

	tt.PressButton(from, 0, 1)
	tt.MoveTo(to)
	tt.HoldModifiers(testCopyModifier())
	tt.ReleaseButton(to, 0)
	tt.HoldModifiers(0)
	other := a.current()
	if len(a.tabs.layout.Peek().groups()) != 2 || other == nil || other == source ||
		other.edit.Buffer.String() != "draft file" {
		t.Fatal("pressing the modifier before dropping should copy the unsaved buffer")
	}
	tt.DropFiles(to, t.TempDir())
	if !a.confirm.Peek() || len(a.pending) != 1 {
		t.Fatal("workspace change should ask once for the shared dirty file")
	}
	click(t, tt, "取消")
}

func TestDragCopyIntoExistingGroup(t *testing.T) {
	root := t.TempDir()
	write(t, root, "one.txt", "0123456789")
	write(t, root, "two.txt", "other")
	a, tt := testApp(t, root)
	first := openPreferenceFile(t, a, tt, "one.txt")
	tt.Key(ui.Cmd, ui.KeyS)
	other := openPreferenceFile(t, a, tt, "two.txt")
	tt.Drag(dragBounds(t, tt, ui.RoleTab, other).Center(), ui.Point{X: 1040, Y: 300})
	from := dragBounds(t, tt, ui.RoleTab, first).Center()
	to := dragBounds(t, tt, ui.RoleTab, other)
	first.edit.Select(1, 3)
	dragCopyTab(tt, from, ui.Point{X: to.X + 8, Y: to.Center().Y})
	groups := a.tabs.layout.Peek().groups()
	right := a.current()
	if len(groups) != 2 || right == first || right.edit.SelectedText() != "12" ||
		groups[1].tabs.Peek()[0] != right || len(groups[1].tabs.Peek()) != 2 {
		t.Fatal("copy into the tab strip did not retain the source selection and insertion slot")
	}
	right.edit.Select(7, 7)
	tt.Type("!")
	tt.ClickAt(groups[0].editor.Bounds().Center())
	tt.Key(ui.Cmd, ui.KeyZ)
	if right.modified() || right.edit.Buffer.String() != "0123456789" {
		t.Fatal("undo in the other pane did not undo the shared edit")
	}
	tt.Key(ui.Cmd|ui.Shift, ui.KeyZ)
	right.edit.Select(4, 4)
	target := groups[1].editor.Bounds().Center()
	dragCopyTab(tt, from, target)
	if a.current() != right || right.edit.Cursor() != 4 || !right.edit.Focused() || len(groups[1].tabs.Peek()) != 2 {
		t.Fatal("copying again should reveal the existing view at its own position")
	}
	tt.Drag(from, target)
	if len(a.tabs.layout.Peek().groups()) != 1 || a.current() != right || right.edit.Cursor() != 4 ||
		right.edit.Buffer.String() != "0123456!789" || len(groups[1].tabs.Peek()) != 2 || a.confirm.Peek() {
		t.Fatal("merging duplicate views should retain one edited tab in the destination")
	}
}

func TestDragCopyMarkdownPreview(t *testing.T) {
	a, tt, original := openStatusFile(t, "guide.md", "# Guide")
	click(t, tt, "预览")
	dragCopyTab(tt, dragBounds(t, tt, ui.RoleTab, original).Center(), ui.Point{X: 1040, Y: 300})
	if a.current() == original || !a.current().rendered.Peek() {
		t.Fatal("copying a rendered tab should initially preserve its mode")
	}
	click(t, tt, "编辑源码")
	tt.Type("# Updated\n\n")
	until(t, tt, func() bool { return tt.HasExactText("Updated") })
	views := a.tabs.viewsOf(original)
	if len(views) != 2 || views[0].rendered.Peek() == views[1].rendered.Peek() || !a.current().edit.Focused() {
		t.Fatal("source and live preview should remain independent views")
	}
	tt.Key(ui.Cmd, ui.KeyZ)
	until(t, tt, func() bool { return !tt.HasExactText("Updated") })
	if original.modified() {
		t.Fatal("preview missed undo in the other view")
	}
}
