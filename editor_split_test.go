package main

import (
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"mte/internal/loc"
)

func TestSplitEditorButton(t *testing.T) {
	root := t.TempDir()
	write(t, root, "first.txt", "first")
	write(t, root, "second.txt", "second")
	a, tt := testApp(t, root)
	first := openPreferenceFile(t, a, tt, "first.txt")
	button := func(name string) ui.AccessInfo {
		t.Helper()
		b, ok := tt.AccessByRole(ui.RoleButton, name)
		if !ok || b.Offscreen || !strings.Contains(b.Description, name) || !strings.HasSuffix(b.Description, "\\") {
			t.Fatalf("missing split button or shortcut for %q: %+v", name, b)
		}
		return b
	}
	right := button(loc.SplitEditorRight())
	body := a.tabs.active.Peek().body.Bounds()
	if right.Bounds.Center().Y >= body.Y || right.Bounds.Center().X < body.X+body.W-32 {
		t.Fatalf("split action not at the upper right: %v", right.Bounds)
	}
	tt.MoveTo(right.Bounds.Center())
	tt.HoldModifiers(ui.Alt)
	down := button(loc.SplitEditorDown())
	if down.Bounds != right.Bounds || down.Description == right.Description {
		t.Fatal("the alternate action should update in place")
	}
	tt.ClickAt(down.Bounds.Center())
	tt.HoldModifiers(0)
	groups := a.tabs.layout.Peek().groups()
	if len(groups) != 2 || groups[1].body.Bounds().Y <= groups[0].body.Bounds().Y ||
		a.current() == first || a.current().edit.Buffer != first.edit.Buffer || !a.current().edit.Focused() {
		t.Fatal("Option/Alt click should open and focus a second view below")
	}

	// The upper group's action must split its own file even when the lower
	// group has a different file focused.
	second := openPreferenceFile(t, a, tt, "second.txt")
	tt.ClickAt(button(loc.SplitEditorRight()).Bounds.Center())
	groups = a.tabs.layout.Peek().groups()
	if len(groups) != 3 || groups[0].current() != first || groups[2].current() != second ||
		groups[1].body.Bounds().X <= groups[0].body.Bounds().X || a.current() != groups[1].current() ||
		a.current().edit.Buffer != first.edit.Buffer {
		t.Fatal("split button did not open the clicked group's editor to its right")
	}
}

func TestSplitEditorShortcuts(t *testing.T) {
	root := t.TempDir()
	write(t, root, "draft.txt", "text")
	a, tt := testApp(t, root)
	tt.Key(ui.Cmd, ui.KeyBackslash)
	if a.current() != nil || len(a.tabs.layout.Peek().groups()) != 1 {
		t.Fatal("shortcut split the empty workbench")
	}
	d := openPreferenceFile(t, a, tt, "draft.txt")
	tt.Type("draft ")
	tt.KeyPress(ui.Cmd, ui.KeyBackslash)
	tt.KeyRepeat(ui.Cmd, ui.KeyBackslash)
	tt.KeyRelease(ui.Cmd, ui.KeyBackslash)
	groups := a.tabs.layout.Peek().groups()
	if len(groups) != 2 || groups[1].body.Bounds().X <= groups[0].body.Bounds().X ||
		groups[0].current() != d || a.current() != groups[1].current() || !a.current().edit.Focused() {
		t.Fatal("one press should split the active editor to the right once")
	}
	tt.Key(ui.Cmd|ui.Alt, ui.KeyBackslash)
	groups = a.tabs.layout.Peek().groups()
	if len(groups) != 3 || groups[1].body.Bounds().X != groups[2].body.Bounds().X ||
		groups[1].body.Bounds().Y >= groups[2].body.Bounds().Y || a.current() != groups[2].current() {
		t.Fatal("modified shortcut did not split the active group down")
	}
	if a.current().edit.Cursor() != d.edit.Cursor() {
		t.Fatal("shortcut split did not start at the source position")
	}
	a.current().edit.Select(10, 10)
	tt.Type("!")
	if d.edit.Buffer.String() != "draft text!" || d.edit.Cursor() != 6 || a.current().edit.Cursor() != 11 {
		t.Fatal("shortcut split lost the shared buffer or independent selection")
	}
	tt.Key(ui.Cmd, ui.KeyP)
	tt.Key(ui.Cmd, ui.KeyBackslash)
	if !a.quick.open.Peek() || len(a.tabs.layout.Peek().groups()) != 3 {
		t.Fatal("shortcut changed the layout behind Quick Open")
	}
}

func TestFocusEditorGroupsByNumber(t *testing.T) {
	root := t.TempDir()
	for _, name := range []string{"top.txt", "right.txt", "bottom.txt"} {
		write(t, root, name, "")
	}
	a, tt := testApp(t, root)
	top := openPreferenceFile(t, a, tt, "top.txt")
	tt.Key(ui.Cmd, ui.KeyBackslash)
	right := openPreferenceFile(t, a, tt, "right.txt")
	tt.Key(ui.Cmd, ui.Key1)
	if a.current() != top || !top.edit.Focused() {
		t.Fatal("first group did not receive keyboard focus")
	}

	// Splitting the left column makes the new bottom pane second and
	// moves the original right column to third in layout order.
	tt.Key(ui.Cmd|ui.Alt, ui.KeyBackslash)
	bottom := openPreferenceFile(t, a, tt, "bottom.txt")
	for _, tc := range []struct {
		key  ui.Key
		doc  *document
		text string
	}{
		{ui.Key3, right, "right"},
		{ui.Key1, top, "top"},
		{ui.Key2, bottom, "bottom"},
	} {
		tt.Key(ui.Cmd, tc.key)
		tt.Type(tc.text)
		if a.current() != tc.doc || !tc.doc.edit.Focused() || tc.doc.edit.Buffer.String() != tc.text {
			t.Fatalf("typing did not reach %s after switching groups", tc.doc.title())
		}
	}

	tt.Key(ui.Cmd, ui.KeyZ)
	tt.Key(ui.Cmd, ui.KeyW) // Reveal the copied top.txt in the lower pane.
	tt.Key(ui.Cmd, ui.KeyW) // Close that view and collapse the lower pane.
	tt.Key(ui.Cmd, ui.Key1)
	tt.Key(ui.Cmd, ui.Key2)
	if len(a.tabs.layout.Peek().groups()) != 2 || a.current() != right || !right.edit.Focused() {
		t.Fatal("remaining groups did not follow the new layout order")
	}
}

func TestFocusEditorFromSidebar(t *testing.T) {
	a, tt, d := openStatusFile(t, "notes.txt", "")
	tt.Key(ui.Cmd|ui.Shift, ui.KeyF)
	if a.searchInput == nil || !a.searchInput.Focused() {
		t.Fatal("search field should have focus")
	}
	tt.Key(ui.Cmd, ui.Key2)
	if len(a.tabs.layout.Peek().groups()) != 1 || !a.searchInput.Focused() {
		t.Fatal("a missing group should leave the layout and focus alone")
	}
	tt.Key(ui.Cmd, ui.Key1)
	tt.Type("edit")
	if !d.edit.Focused() || d.edit.Buffer.String() != "edit" || a.query.Peek() != "" {
		t.Fatal("selecting the already active group should return focus to its editor")
	}
	tt.Key(ui.Cmd, ui.KeyBackslash)
	other := a.current()
	tt.Key(ui.Cmd, ui.KeyP)
	tt.Key(ui.Cmd, ui.Key1)
	if !a.quick.open.Peek() || a.current() != other || d.edit.Focused() {
		t.Fatal("group shortcut stole focus from Quick Open")
	}
}
