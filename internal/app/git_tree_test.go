package app

import (
	"image/color"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"

	"mte/internal/loc"
	"mte/internal/settings"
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

func TestGitChangesViewAndSortPersistence(t *testing.T) {
	root, git := gitWorkspace(t)
	write(t, root, "src/ui/z.txt", "before")
	git("add", ".")
	git("commit", "-m", "init")
	write(t, root, "src/ui/z.txt", "after")
	write(t, root, "src/ui/a.txt", "untracked")

	store := settings.Store{Dir: t.TempDir()}
	openSource := func(dir string) (*app, *ui.Tester, *ui.Context) {
		t.Helper()
		a, tt, c := preferenceApp(t, dir, store)
		tt.Key(ui.Cmd|ui.Shift, ui.KeyG)
		until(t, tt, func() bool { return tt.HasText("提交消息") && tt.HasExactText("z.txt") && tt.HasExactText("a.txt") })
		return a, tt, c
	}

	// Switch to tree view via the header toggle button and change sort via menu.
	a1, tt1, _ := openSource(root)
	flatDir := filepath.Dir("src/ui/z.txt")
	if a1.scm.treeView.Peek() || !tt1.HasExactText(flatDir) {
		t.Fatalf("expected default flat view: tree=%v texts=%q", a1.scm.treeView.Peek(), tt1.Texts())
	}
	click(t, tt1, loc.GitShowTree())
	until(t, tt1, func() bool { return tt1.HasExactText("src / ui") })
	click(t, tt1, loc.GitMoreChangesActions())
	chooseMenuItem(t, tt1, loc.GitViewAndSort(), loc.GitSortByName())
	a1.prefs.wait()

	// Restarting restores both tree view (with folders expanded) and name sort.
	a2, tt2, _ := openSource(root)
	if !a2.scm.treeView.Peek() || a2.scm.changeSort.Peek() != changeSortName {
		t.Fatalf("restarted state not restored: tree=%v sort=%v", a2.scm.treeView.Peek(), a2.scm.changeSort.Peek())
	}
	if !tt2.HasExactText("src / ui") || tt2.HasExactText(flatDir) {
		t.Fatalf("restarted UI did not render tree view: %q", tt2.Texts())
	}
	aPos, okA := tt2.Find("a.txt")
	zPos, okZ := tt2.Find("z.txt")
	if !okA || !okZ || aPos.Y >= zPos.Y {
		t.Fatalf("restarted UI did not preserve name sort: a=%v z=%v", aPos.Y, zPos.Y)
	}

	// Switching back to flat list via the header toggle persists across restart.
	click(t, tt2, loc.GitShowList())
	until(t, tt2, func() bool { return tt2.HasExactText(flatDir) && !tt2.HasExactText("src / ui") })
	a2.prefs.wait()

	a3, tt3, c3 := openSource(root)
	if a3.scm.treeView.Peek() || !tt3.HasExactText(flatDir) || tt3.HasExactText("src / ui") {
		t.Fatalf("flat view did not survive restart: tree=%v texts=%q", a3.scm.treeView.Peek(), tt3.Texts())
	}

	// Workspace override takes precedence and follows workspace switches.
	second, _ := gitWorkspace(t)
	write(t, second, "dir/file.txt", "new")
	c3.Post(func() { a3.changePreference(workspaceScope, scmDefaultViewMode, scmViewTree) })
	tt3.Frame()
	if !a3.scm.treeView.Peek() {
		t.Fatal("workspace override did not enable tree view")
	}
	c3.Post(func() { a3.switchWorkspace(second) })
	tt3.Frame()
	if a3.scm.treeView.Peek() {
		t.Fatal("workspace without override did not fall back to user list view")
	}
	c3.Post(func() { a3.switchWorkspace(root) })
	until(t, tt3, func() bool { return tt3.HasExactText("src / ui") })
	if !a3.scm.treeView.Peek() {
		t.Fatal("switching back did not restore workspace tree view override")
	}
	// Toggling the button while a workspace override exists updates that override.
	click(t, tt3, loc.GitShowList())
	a3.prefs.wait()
	if a3.scm.treeView.Peek() || a3.pref(scmDefaultViewMode) != scmViewList {
		t.Fatalf("toggling button did not update workspace override: tree=%v pref=%q", a3.scm.treeView.Peek(), a3.pref(scmDefaultViewMode))
	}

	for _, tt := range []*ui.Tester{tt1, tt2, tt3} {
		if len(tt.Untracked()) != 0 || len(tt.StaticEffects()) != 0 {
			t.Fatalf("reactivity: %v %v", tt.Untracked(), tt.StaticEffects())
		}
	}
}
