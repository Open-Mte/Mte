package main

import (
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestEditorMinimap(t *testing.T) {
	a, tt, d := openStatusFile(t, "main.go", strings.Repeat("func example() {}\n", 500))
	for _, size := range []ui.Size{{Width: 1050, Height: 680}, {Width: 740, Height: 430}} {
		tt.Resize(size.Width, size.Height)
		d.edit.SetScrollY(0)
		tt.Frame()
		view := a.activeEditor().Bounds()
		p := ui.Point{X: size.Width - 24, Y: view.Center().Y}
		if view.X+view.W >= p.X {
			t.Fatalf("no room for the minimap to the right of %v at %v", view, size)
		}
		tt.ClickAt(p)
		if d.edit.ScrollY() <= 0 || !d.edit.Focused() {
			t.Fatal("clicking the minimap should scroll the editor and keep focus")
		}
		before := d.edit.ScrollY()
		tt.Scroll(p, 0, 36)
		if d.edit.ScrollY() <= before {
			t.Fatal("scrolling over the minimap did not scroll the editor")
		}
	}
}
