package app

import (
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"mte/internal/settings"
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
	click(t, tt, "应用设置")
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
