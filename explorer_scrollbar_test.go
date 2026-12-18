package main

import (
	"fmt"
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestExplorerScrollbar(t *testing.T) {
	root := t.TempDir()
	for i := range 48 {
		write(t, root, fmt.Sprintf("file-%02d.txt", i), "")
	}
	_, tt := testApp(t, root)
	until(t, tt, func() bool { return tt.HasExactText("file-00.txt") })
	tree, ok := tt.Find("文件树")
	if !ok {
		t.Fatal("missing file tree")
	}
	right, y := tree.X+tree.W, tree.Y+tree.H/4
	// Sample the thumb away from the hovered row and compare it to the row background.
	check := func(visible bool) {
		t.Helper()
		img := tt.Image()
		x := int(right) - 1
		if painted := img.RGBAAt(x, int(y)) != img.RGBAAt(x-16, int(y)); painted != visible {
			t.Fatalf("scrollbar at right edge = %v, want %v", painted, visible)
		}
	}
	tt.SetPreferences(ui.Preferences{AlwaysShowScrollbars: true})
	check(false)
	tt.MoveTo(tree.Center())
	check(true)
	outside := ui.Point{X: right + 20, Y: tree.Center().Y}
	tt.MoveTo(outside)
	check(false)
	tt.SetPreferences(ui.Preferences{})
	tt.SetDark(true)
	tt.Scroll(tree.Center(), 0, 48)
	check(true)
	tt.MoveTo(outside)
	check(false)

	// The pointer can stray into the editor while dragging the thumb.
	tt.PressButton(ui.Point{X: right - 4, Y: y}, 0, 1)
	tt.MoveTo(ui.Point{X: outside.X, Y: y + 10})
	end := ui.Point{X: outside.X, Y: tree.Y + tree.H - 1}
	tt.MoveTo(end)
	tt.ReleaseButton(end, 0)
	if !tt.HasExactText("file-47.txt") {
		t.Fatal("drag stopped at the divider")
	}
}
