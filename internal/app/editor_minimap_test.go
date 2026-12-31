package app

import (
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"

	"mte/internal/settings"
)

func TestEditorScrollbarCaretVisibleWhenHoveringMinimap(t *testing.T) {
	a, tt, d := openStatusFile(t, "main.go", strings.Repeat("func example() {}\n", 500))
	if !d.edit.KeepScrollbars {
		t.Fatal("expected text editor to keep scrollbars visible")
	}
	tt.SetPreferences(ui.Preferences{AlwaysShowScrollbars: false})
	tt.Resize(1050, 680)
	// Place the caret near the middle and scroll back to the top so the caret
	// scrollbar mark sits away from the scrollbar thumb.
	d.edit.GoTo(editor.Pos{Line: 250})
	d.edit.SetScrollY(0)
	tt.Frame()

	view := a.activeEditor().Bounds()
	minimapPt := ui.Point{X: 1050 - 24, Y: view.Center().Y}
	if view.X+view.W >= minimapPt.X {
		t.Fatalf("expected minimap to the right of editor %v", view)
	}
	// Hover the editor first, then move pointer onto the minimap (outside editor).
	tt.MoveTo(view.Center())
	tt.Frame()
	tt.MoveTo(minimapPt)
	tt.Frame()

	img := tt.Image()
	barX := int(view.X+view.W) - 5
	bgX := int(view.X+view.W) - 24
	if bgX <= int(view.X) {
		t.Fatalf("unexpected editor bounds: %v", view)
	}
	// Sample the scrollbar track in the middle half where the caret mark sits
	// (away from the top thumb) and verify it remains painted while hovering minimap.
	foundMark := false
	for y := int(view.Y + view.H*0.35); y < int(view.Y+view.H*0.65); y++ {
		if img.RGBAAt(barX, y) != img.RGBAAt(bgX, y) {
			foundMark = true
			break
		}
	}
	if !foundMark {
		t.Fatal("expected cursor position mark on editor scrollbar to remain visible while hovering minimap")
	}
	// Also verify the scrollbar thumb at the top remains visible while hovering minimap.
	thumbY := int(view.Y) + 12
	if img.RGBAAt(barX, thumbY) == img.RGBAAt(bgX, thumbY) {
		t.Fatal("expected editor scrollbar thumb to remain visible while hovering minimap")
	}
	if len(tt.Untracked()) != 0 || len(tt.StaticEffects()) != 0 {
		t.Fatal(tt.Untracked(), tt.StaticEffects())
	}
}

func TestMinimapSelectionHighlight(t *testing.T) {
	a, tt, d := openStatusFile(t, "main.go", strings.Repeat("func example(arg int) { return arg + 1 }\n", 200))
	tt.Resize(1050, 680)
	tt.SetDark(true)
	d.edit.SetScrollY(0)
	d.edit.Select(0, 0)
	tt.Frame()

	view := a.activeEditor().Bounds()
	minimapX := int(view.X + view.W + 24)
	if minimapX >= 1050 {
		t.Fatalf("no minimap area to the right of %v", view)
	}
	before := tt.Image()

	// Select lines 20..40 and verify minimap rows in that band repaint with selection highlight.
	snap := d.buffer.Snapshot()
	d.edit.Select(snap.LineStart(20), snap.LineStart(40))
	tt.Frame()
	after := tt.Image()

	changed := 0
	for y := int(view.Y) + 60; y < int(view.Y)+130; y++ {
		if before.RGBAAt(minimapX, y) != after.RGBAAt(minimapX, y) {
			changed++
		}
	}
	if changed < 20 {
		t.Fatalf("expected minimap to highlight selected lines, only %d pixels changed", changed)
	}

	// Clearing the selection removes the minimap highlight.
	d.edit.Select(0, 0)
	tt.Frame()
	cleared := tt.Image()
	diffAfterClear := 0
	for y := int(view.Y) + 60; y < int(view.Y)+130; y++ {
		if before.RGBAAt(minimapX, y) != cleared.RGBAAt(minimapX, y) {
			diffAfterClear++
		}
	}
	if diffAfterClear != 0 {
		t.Fatalf("expected clearing selection to restore minimap pixels, %d differed", diffAfterClear)
	}
}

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

func TestMinimapSettings(t *testing.T) {
	root := t.TempDir()
	store := settings.Store{Dir: t.TempDir()}
	write(t, root, "main.go", strings.Repeat("func example() {}\n", 500))
	a, tt, _ := preferenceApp(t, root, store)
	d := openPreferenceFile(t, a, tt, "main.go")
	d.edit.Select(5, 12)
	tt.Frame()
	right := a.activeEditor().Bounds()
	click(t, tt, "管理")
	click(t, tt, "设置")
	click(t, tt, "文本编辑器")
	click(t, tt, "代码缩略图")
	if box, ok := tt.AccessByRole(ui.RoleCheckBox, "显示代码缩略图"); !ok || !box.Checked || !tt.HasExactText("右侧") {
		t.Fatal("expected a visible minimap on the right", tt.Texts())
	}
	click(t, tt, "缩略图位置")
	click(t, tt, "左侧")
	left := a.activeEditor().Bounds()
	if left.X <= right.X || left.W != right.W {
		t.Fatalf("editor bounds before and after moving the minimap: %v, %v", right, left)
	}
	click(t, tt, "工作区")
	click(t, tt, "显示代码缩略图")
	if full := a.activeEditor().Bounds(); full.X != right.X || full.W <= left.W {
		t.Fatalf("hiding the minimap did not free its space: %v", full)
	}
	a.prefs.wait()
	restarted := newConfiguredApp(root, store)
	if restarted.pref(minimapEnabled) != "false" || restarted.pref(minimapSide) != "left" {
		t.Fatal("minimap preferences did not survive restart")
	}
	click(t, tt, "重置显示代码缩略图")
	click(t, tt, "关闭设置")
	if a.activeEditor().Bounds() != left || d.edit.SelectedText() != "example" {
		t.Fatal("reset did not restore the user's minimap or lost the selection")
	}
	tt.ClickAt(ui.Point{X: (right.X + left.X) / 2, Y: left.Center().Y})
	if d.edit.ScrollY() <= 0 || !d.edit.Focused() {
		t.Fatal("left minimap did not navigate the editor")
	}
	if len(tt.Untracked()) != 0 || len(tt.StaticEffects()) != 0 {
		t.Fatal(tt.Untracked(), tt.StaticEffects())
	}
}
