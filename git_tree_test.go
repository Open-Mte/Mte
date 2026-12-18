package main

import (
	"path/filepath"
	"testing"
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
	if err := tt.ChooseMenuItem("暂存更改"); err != nil {
		t.Fatal(err)
	}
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
