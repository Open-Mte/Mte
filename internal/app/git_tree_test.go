package app

import (
	"image/color"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"

	"mte/internal/loc"
)

func TestGitChangesViewSwitchAndStage(t *testing.T) {
	root, git := gitWorkspace(t)
	const path = "src/ui/form.ts"
	write(t, root, path, "before\n")
	git("add", path)
	git("commit", "-m", "add form")
	write(t, root, path, "after\n")
	write(t, root, "readme.md", "other\n")
	a, tt := sourceApp(t, root)
	flatDir := filepath.Dir(path)
	if !tt.HasExactText(flatDir) || tt.HasExactText("src / ui") {
		t.Fatalf("expected flat list: %q", tt.Texts())
	}
	click(t, tt, "提交消息")
	tt.Type("draft")
	click(t, tt, "切换到树形视图")
	if !tt.HasExactText("src / ui") || !tt.HasExactText("readme.md") || tt.HasExactText(flatDir) {
		t.Fatalf("expected compact folders and root file: %q", tt.Texts())
	}
	click(t, tt, "form.ts")
	gitIdle(t, a, tt)
	d := a.current()
	if d == nil || d.diff == nil || d.change.Path != path || d.change.Staged ||
		d.diff.Old.String() != "before\n" || d.diff.New.String() != "after\n" {
		t.Fatalf("wrong working-tree comparison: %q", tt.Texts())
	}
	if err := tt.RightClick("form.ts"); err != nil {
		t.Fatal(err)
	}
	chooseMenuItem(t, tt, "暂存更改")
	gitIdle(t, a, tt)
	if got := git("diff", "--cached", "--name-only"); got != path || !tt.HasExactText("src / ui") {
		t.Fatalf("staged %q, expected only %q in tree view: %q", got, path, tt.Texts())
	}
	click(t, tt, "切换到平铺视图")
	if !tt.HasExactText(flatDir) || tt.HasExactText("src / ui") || a.scm.draft.Peek() != "draft" {
		t.Fatalf("flat list or draft not restored: %q", tt.Texts())
	}
}

func TestGitChangesTreeGroupExpansion(t *testing.T) {
	root, git := gitWorkspace(t)
	write(t, root, "src/ui/index.ts", "staged")
	git("add", "src/ui/index.ts")
	write(t, root, "src/ui/work.ts", "working")
	a, tt := sourceApp(t, root)
	click(t, tt, "切换到树形视图")
	if !tt.HasExactText("index.ts") || !tt.HasExactText("work.ts") {
		t.Fatalf("folders should start expanded: %q", tt.Texts())
	}
	// The first matching folder is in the staged group.
	click(t, tt, "src / ui")
	if tt.HasExactText("index.ts") || !tt.HasExactText("work.ts") || a.current() != nil {
		t.Fatalf("folding a folder affected the other group or opened a diff: %q", tt.Texts())
	}
	click(t, tt, "切换到平铺视图")
	if !tt.HasExactText("index.ts") || !tt.HasExactText("work.ts") {
		t.Fatalf("flat list hid files in a collapsed folder: %q", tt.Texts())
	}
	click(t, tt, "切换到树形视图")
	if tt.HasExactText("index.ts") || !tt.HasExactText("work.ts") {
		t.Fatalf("lost expansion after switching views: %q", tt.Texts())
	}
	before := a.git.Peek()
	write(t, root, "src/ui/another.ts", "new")
	refreshSourceControl(tt)
	until(t, tt, func() bool { return a.git.Peek() != before && tt.HasExactText("another.ts") })
	if tt.HasExactText("index.ts") || !tt.HasExactText("work.ts") {
		t.Fatalf("refresh lost group-specific expansion: %q", tt.Texts())
	}
	// Splitting a formerly compact chain must not change the key of src/ui.
	write(t, root, "src/extra.ts", "another")
	git("add", "src/extra.ts")
	refreshSourceControl(tt)
	until(t, tt, func() bool { return tt.HasExactText("extra.ts") })
	if tt.HasExactText("index.ts") {
		t.Fatal("a different folder label reopened a collapsed path")
	}
	click(t, tt, "ui")
	if !tt.HasExactText("index.ts") {
		t.Fatalf("cannot reopen the staged folder: %q", tt.Texts())
	}
}

func TestChangesSectionMoreMenuViewAndSort(t *testing.T) {
	root, git := gitWorkspace(t)
	write(t, root, "a/z.txt", "before")
	git("add", ".")
	git("commit", "-m", "add z")
	write(t, root, "a/z.txt", "after")
	write(t, root, "b/a.txt", "untracked")

	a, tt := sourceApp(t, root)
	until(t, tt, func() bool { return tt.HasExactText("z.txt") && tt.HasExactText("a.txt") })

	// Default sort is by path: a/z.txt appears above b/a.txt.
	zBefore, okZ := tt.Find("z.txt")
	aBefore, okA := tt.Find("a.txt")
	if !okZ || !okA || zBefore.Y >= aBefore.Y {
		t.Fatalf("expected path order (z.txt above a.txt): z=%v a=%v", zBefore.Y, aBefore.Y)
	}

	// Sort by name from the changes header menu: a.txt moves above z.txt.
	click(t, tt, "更多更改操作")
	chooseMenuItem(t, tt, "查看和排序", "按名称排序")
	until(t, tt, func() bool {
		zNow, ok1 := tt.Find("z.txt")
		aNow, ok2 := tt.Find("a.txt")
		return ok1 && ok2 && aNow.Y < zNow.Y
	})

	// Switch to tree view from the same menu.
	click(t, tt, "更多更改操作")
	chooseMenuItem(t, tt, "查看和排序", "以树形视图查看")
	if !a.scm.treeView.Peek() {
		t.Fatal("View as Tree menu item did not enable tree view")
	}

	// Full Git menu actions are also accessible from the changes header menu.
	click(t, tt, "更多更改操作")
	chooseMenuItem(t, tt, "显示 Git 输出")
	until(t, tt, func() bool {
		return a.terminals.visible.Peek() && a.terminals.tab.Peek() == bottomTabOutput && a.output.selected.Peek() == outputChannelGit
	})
}

func TestGitChangesTreeSelectionStyle(t *testing.T) {
	root, _ := gitWorkspace(t)
	write(t, root, "a.txt", "new")
	_, tt := sourceApp(t, root)
	until(t, tt, func() bool { return tt.HasExactText("a.txt") })

	// Locate the Changes tree and click its first row (the Changes group header).
	treeRect, ok := tt.Find(loc.GitChangesTree())
	if !ok || treeRect.H < 24 {
		t.Fatalf("missing changes tree: %v", treeRect)
	}
	rowY := treeRect.Y + 12
	tt.ClickAt(ui.Point{X: treeRect.X + treeRect.W/2, Y: rowY})
	tt.MoveTo(ui.Point{X: treeRect.X + treeRect.W + 40, Y: rowY})

	for _, tc := range []struct {
		dark bool
		want color.RGBA
	}{
		{true, color.RGBA{0x37, 0x37, 0x3d, 0xff}},
		{false, color.RGBA{0xe4, 0xe8, 0xf2, 0xff}},
	} {
		tt.SetDark(tc.dark)
		img := tt.Image()
		got := img.RGBAAt(int(treeRect.X+treeRect.W/2), int(rowY))
		if got != tc.want {
			t.Fatalf("dark=%v: selected changes row background = %#v, want %#v", tc.dark, got, tc.want)
		}
	}
	if len(tt.Untracked()) != 0 || len(tt.StaticEffects()) != 0 {
		t.Fatalf("reactivity: %v %v", tt.Untracked(), tt.StaticEffects())
	}
}
