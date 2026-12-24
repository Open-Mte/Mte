package app

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"mte/internal/settings"
)

// Check the painted control, not just the window theme. This catches a popup
// with a fixed palette or a previously mounted input that hasn't repainted.
func checkSurface(t *testing.T, tt *ui.Tester, label string, dark bool) {
	t.Helper()
	r, ok := tt.Find(label)
	if !ok || r.W < 8 || r.H < 8 {
		t.Fatalf("missing surface %q: %v", label, r)
	}
	checkRectSurface(t, tt, r, label, dark)
}

func checkRectSurface(t *testing.T, tt *ui.Tester, r ui.Rect, label string, dark bool) {
	t.Helper()
	if r.W < 8 || r.H < 8 {
		t.Fatalf("invalid surface rect %q: %v", label, r)
	}
	img := tt.Image()
	var count, dim int
	for y := int(r.Y) + 2; y < int(r.Y+r.H)-2; y += 3 {
		for x := int(r.X) + 2; x < int(r.X+r.W)-2; x += 3 {
			c := img.RGBAAt(x, y)
			if int(c.R)+int(c.G)+int(c.B) < 3*128 {
				dim++
			}
			count++
		}
	}
	if (dim*2 > count) != dark {
		t.Fatalf("%q: dark pixels %d/%d, want dark=%v", label, dim, count, dark)
	}
}

func TestColorThemePreference(t *testing.T) {
	root, other := t.TempDir(), t.TempDir()
	store := settings.Store{Dir: t.TempDir()}
	a, tt, c := preferenceApp(t, root, store)
	for _, dark := range []bool{true, false} {
		tt.SetDark(dark)
		if a.pref(colorTheme) != "system" || c.Theme().Dark != dark {
			t.Fatalf("unconfigured theme did not follow system dark=%v", dark)
		}
	}
	click(t, tt, "管理")
	click(t, tt, "应用设置")
	choose := func(name string) {
		t.Helper()
		click(t, tt, "颜色主题")
		click(t, tt, name)
		if !a.prefs.open.Peek() {
			t.Fatal("theme switch closed the settings dialog")
		}
	}
	choose("浅色")
	tt.SetDark(true)
	checkSurface(t, tt, "搜索设置", false)
	a.prefs.wait()
	if got := newConfiguredApp(root, store).pref(colorTheme); got != "light" {
		t.Fatalf("expected saved light theme after restart, got %q", got)
	}
	click(t, tt, "工作台")
	choose("深色")
	tt.SetDark(false)
	checkSurface(t, tt, "搜索设置", true)
	a.prefs.wait()
	if got := newConfiguredApp(root, store).pref(colorTheme); got != "dark" {
		t.Fatalf("expected saved dark theme after restart, got %q", got)
	}
	choose("跟随系统")
	checkSurface(t, tt, "搜索设置", false)
	tt.SetDark(true)
	checkSurface(t, tt, "搜索设置", true)
	click(t, tt, "工作区")
	choose("浅色")
	click(t, tt, "关闭设置")
	checkSurface(t, tt, "快速打开", false)
	tt.DropFiles(ui.Point{X: 500, Y: 300}, other)
	if a.pref(colorTheme) != "system" || !c.Theme().Dark {
		t.Fatal("switching workspaces did not restore the user's system theme")
	}
	tt.DropFiles(ui.Point{X: 500, Y: 300}, root)
	if c.Theme().Dark || a.pref(colorTheme) != "light" {
		t.Fatal("workspace theme was not restored")
	}
	restarted, tt2, _ := preferenceApp(t, root, store)
	tt2.SetDark(true)
	checkSurface(t, tt2, "快速打开", false)
	click(t, tt2, "管理")
	click(t, tt2, "应用设置")
	click(t, tt2, "工作区")
	click(t, tt2, "重置颜色主题")
	if restarted.pref(colorTheme) != "system" {
		t.Fatal("reset did not re-enable system appearance")
	}
	checkSurface(t, tt2, "搜索设置", true)
}

func TestThemeWhilePickerAndGoToLineOpen(t *testing.T) {
	root := t.TempDir()
	store := settings.Store{Dir: t.TempDir()}
	write(t, root, "test.go", "package main\n// note\nfunc main() {}\n")
	a, tt, _ := preferenceApp(t, root, store)
	d := openPreferenceFile(t, a, tt, "test.go")
	tt.Type("// ")
	click(t, tt, "选择缩进")
	tt.Type("spaces")
	for _, dark := range []bool{true, false} {
		tt.SetDark(dark)
		checkSurface(t, tt, "可选操作", dark)
	}
	tt.Key(0, ui.KeyEscape)
	click(t, tt, "行 1，列 4")
	tt.Type("3:5")
	for _, dark := range []bool{false, true} {
		tt.SetDark(dark)
		checkSurface(t, tt, "转到行或列", dark)
		if !tt.Focused("转到行或列") {
			t.Fatal("theme switch removed navigation focus")
		}
	}
	tt.Key(0, ui.KeyEnter)
	if !tt.HasExactText("行 3，列 5") || !d.modified() {
		t.Fatal("lost jump target or pending edit", tt.Texts())
	}
	tt.Key(ui.Ctrl, ui.KeyG)
	tt.Type("1")
	tt.SetDark(false)
	checkSurface(t, tt, "转到行或列", false)
	tt.Key(0, ui.KeyEscape)
	if !tt.HasExactText("行 3，列 5") {
		t.Fatal("cancelling the jump moved the cursor")
	}
	tt.Key(ui.Cmd, ui.KeyZ)
	if d.modified() || a.current() != d {
		t.Fatal("lost edit history across theme changes")
	}
	if u := tt.Untracked(); len(u) > 0 {
		t.Fatal(u)
	}
	if u := tt.StaticEffects(); len(u) > 0 {
		t.Fatal(u)
	}
}

func TestTooltipMatchesTheme(t *testing.T) {
	root := t.TempDir()
	store := settings.Store{Dir: t.TempDir()}
	a, tt, _ := preferenceApp(t, root, store)

	btn, ok := tt.Find("管理")
	if !ok {
		t.Fatal("missing 管理 button")
	}
	center := ui.Point{X: btn.X + btn.W/2, Y: btn.Y + btn.H/2}
	for _, dark := range []bool{false, true} {
		tt.SetDark(dark)
		tt.MoveTo(ui.Point{X: 1, Y: 1})
		tt.MoveTo(center)
		tt.Advance(700 * time.Millisecond)
		tip, ok := tt.AccessByRole(ui.RoleTooltip, "管理")
		if !ok {
			t.Fatalf("tooltip did not show for dark=%v; texts=%q", dark, tt.Texts())
		}
		if tip.Bounds.X < btn.X+btn.W {
			t.Fatalf("expected 管理 tooltip on right of activity bar: tip=%v btn=%v", tip.Bounds, btn)
		}
		checkRectSurface(t, tt, tip.Bounds, "tooltip(管理)", dark)
	}
	gitBtn, ok := tt.Find("源代码管理")
	if !ok {
		t.Fatal("missing 源代码管理 button")
	}
	tt.MoveTo(ui.Point{X: gitBtn.X + gitBtn.W/2, Y: gitBtn.Y + gitBtn.H/2})
	tt.Advance(700 * time.Millisecond)
	gitTip, ok := tt.AccessByRole(ui.RoleTooltip, a.keys.hint("源代码管理", "workbench.git")())
	if !ok {
		t.Fatalf("源代码管理 tooltip did not show; texts=%q", tt.Texts())
	}
	if gitTip.Bounds.X < gitBtn.X+gitBtn.W {
		t.Fatalf("expected 源代码管理 tooltip on right of activity bar: tip=%v btn=%v", gitTip.Bounds, gitBtn)
	}
	if u := tt.Untracked(); len(u) > 0 {
		t.Fatal(u)
	}
	if u := tt.StaticEffects(); len(u) > 0 {
		t.Fatal(u)
	}
}
