package main

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestGitActionsInLinkedWorktree(t *testing.T) {
	root, git := gitWorkspace(t)
	linked := filepath.Join(t.TempDir(), "linked-checkout")
	git("worktree", "add", "-b", "linked", linked)
	write(t, root, "readme.md", "main copy\n")
	write(t, linked, "readme.md", "linked copy\n")
	a, tt := testApp(t, root)
	parent := openPreferenceFile(t, a, tt, "readme.md")
	tt.Type("draft ")
	click(t, tt, "源代码管理")
	until(t, tt, func() bool { return tt.HasExactText("linked-checkout") })
	click(t, tt, "linked-checkout")
	until(t, tt, func() bool { return a.git.Peek() != nil && a.git.Peek().Branch == "linked" })

	// A dirty tab from another worktree must neither gate this checkout
	// nor make its same-named file available for file-specific commands.
	cmds := gitPalette(t, a, parent)
	if cmds["暂存更改"] != nil || cmds["打开更改"] != nil || cmds["暂存所有更改"] == nil || cmds["切换分支"] == nil {
		t.Fatal("wrong actions for an editor outside the selected checkout")
	}
	if err := tt.RightClick("readme.md"); err != nil {
		t.Fatal(err)
	}
	if err := tt.ChooseMenuItem("打开文件"); err != nil {
		t.Fatal(err)
	}
	gitIdle(t, a, tt)
	doc := a.current()
	if doc == nil || doc.edit == nil || doc.path != filepath.Join(a.gitRoot(), "readme.md") || doc.edit.Buffer.String() != "linked copy\n" {
		t.Fatalf("opened the wrong working file: %q", tt.Texts())
	}
	tt.Type("draft ")
	cmds = gitPalette(t, a, doc)
	if cmds["暂存更改"] != nil || cmds["放弃所有更改"] != nil || cmds["切换分支"] != nil {
		t.Fatal("dirty selected checkout not protected")
	}
	tt.Key(ui.Cmd, ui.KeyZ)
	if gitPalette(t, a, doc)["暂存更改"] == nil {
		t.Fatal("missing action for the selected checkout's saved file")
	}
	click(t, tt, "暂存所有更改")
	gitIdle(t, a, tt)
	if git("-C", linked, "show", ":readme.md") != "linked copy" || git("diff", "--cached", "--name-only") != "" {
		t.Fatal("staging used another worktree's index")
	}
	click(t, tt, "提交消息")
	tt.Type("only linked")
	click(t, tt, "提交")
	gitIdle(t, a, tt)
	if git("-C", linked, "log", "-1", "--format=%s") != "only linked" || git("log", "-1", "--format=%s") != "base" {
		t.Fatal("wrong target branch for commit")
	}

	tt.ClickAt(a.activeEditor().Bounds().Center())
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("saved\n")
	tt.Key(ui.Cmd, ui.KeyS)
	until(t, tt, func() bool { return !doc.saving.Peek() && !doc.modified() && tt.HasExactText(workChanges) })
	if err := tt.Hover(workChanges); err != nil {
		t.Fatal(err)
	}
	click(t, tt, "放弃所有更改")
	click(t, tt, "放弃更改")
	gitIdle(t, a, tt)
	if doc.edit.Buffer.String() != "linked copy\n" || doc.modified() || !parent.modified() ||
		parent.edit.Buffer.String() != "draft main copy\n" || git("-C", linked, "status", "--porcelain") != "" {
		t.Fatalf("wrong editors or worktree after restore: %q", tt.Texts())
	}
	checkBytes(t, parent, "main copy\n")
}

func TestGitRemovedNestedRepoCannotStageInParent(t *testing.T) {
	root, git := gitWorkspace(t)
	child := filepath.Join(root, "child-repo")
	git("init", "-b", "nested", child)
	write(t, child, "new.txt", "new")
	a, tt := sourceApp(t, root)
	until(t, tt, func() bool { return tt.HasExactText("child-repo") })
	click(t, tt, "child-repo")
	until(t, tt, func() bool {
		return a.git.Peek() != nil && a.git.Peek().Branch == "nested" && tt.HasExactText("new.txt")
	})
	// Git's ordinary upward search now finds the workspace, whose index
	// would accept the same untracked path when called from child-repo.
	if err := os.Rename(filepath.Join(child, ".git"), filepath.Join(t.TempDir(), "gone")); err != nil {
		t.Fatal(err)
	}
	click(t, tt, "暂存所有更改")
	gitIdle(t, a, tt)
	if got := git("diff", "--cached", "--name-only"); got != "" {
		t.Fatalf("staged in the parent repository: %s", got)
	}
}
