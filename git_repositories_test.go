package main

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"
)

// Git reports physical worktree paths, which can differ from the workspace
// spelling when the temporary directory has a symlinked parent.
func sameGitTestPath(a, b string) bool {
	first, err := os.Stat(a)
	if err != nil {
		return false
	}
	second, err := os.Stat(b)
	return err == nil && os.SameFile(first, second)
}

func initTestChildRepo(t *testing.T, git func(...string) string, dir, branch string) {
	t.Helper()
	write(t, dir, "readme.md", branch+" base\n")
	git("-C", dir, "init", "-b", branch)
	git("-C", dir, "add", "readme.md")
	git("-C", dir, "-c", "user.name=MTE Test", "-c", "user.email=test@example.invalid", "commit", "-m", branch+" commit")
	write(t, dir, "readme.md", branch+" edit\n")
}

func TestGitRepositoryTreeSelection(t *testing.T) {
	root, git := gitWorkspace(t)
	linked := filepath.Join(t.TempDir(), "other-checkout")
	git("worktree", "add", "-b", "topic", linked)
	write(t, linked, "readme.md", "topic base\n")
	git("-C", linked, "commit", "-am", "topic commit")
	write(t, linked, "readme.md", "topic edit\n")
	write(t, linked, "topic-only.txt", "linked")
	child := filepath.Join(root, "embedded")
	initTestChildRepo(t, git, child, "inside")
	git("-C", child, "tag", "v1.2.3")
	git("-C", child, "switch", "--detach", "v1.2.3")
	write(t, root, "readme.md", "main edit\n")

	a, tt := sourceApp(t, root)
	tt.Resize(1200, 900)
	until(t, tt, func() bool {
		return tt.HasExactText("存储库") && tt.HasExactText("other-checkout") && tt.HasExactText("embedded")
	})
	if !tt.HasExactText("v1.2.3") || !tt.HasExactText("topic") || !sameGitTestPath(a.gitRoot(), root) {
		t.Fatalf("missing tag, worktree branch or selected root: %q", tt.Texts())
	}
	click(t, tt, "存储库")
	if tt.HasExactText("other-checkout") || tt.HasExactText("embedded") || !tt.HasExactText("提交消息") {
		t.Fatalf("collapsing repositories affected other sections: %q", tt.Texts())
	}
	click(t, tt, "存储库")
	click(t, tt, "提交消息")
	tt.Type("main draft")

	selectRepo := func(dir, subject, draft string) {
		t.Helper()
		click(t, tt, filepath.Base(dir))
		until(t, tt, func() bool {
			return sameGitTestPath(a.gitRoot(), dir) && a.git.Peek() != nil && tt.HasExactText("readme.md") && tt.HasExactText(subject)
		})
		if !sameGitTestPath(a.root.Peek(), root) || a.scm.draft.Peek() != draft {
			t.Fatalf("workspace or draft changed: root=%q draft=%q", a.root.Peek(), a.scm.draft.Peek())
		}
	}
	checkDiff := func(dir, before, after string) {
		t.Helper()
		click(t, tt, "readme.md")
		gitIdle(t, a, tt)
		d := a.current()
		if d == nil || d.diff == nil || d.commit != nil || !sameGitTestPath(d.path, filepath.Join(dir, "readme.md")) ||
			d.diff.Old.String() != before || d.diff.New.String() != after {
			t.Fatalf("wrong readme comparison for %s: %q", dir, tt.Texts())
		}
	}

	selectRepo(child, "inside commit", "")
	if !a.git.Peek().Detached || tt.HasExactText("topic-only.txt") {
		t.Fatalf("wrong nested repository status: %q", tt.Texts())
	}
	click(t, tt, "提交消息")
	tt.Type("child draft")
	checkDiff(child, "inside base\n", "inside edit\n")
	selectRepo(linked, "topic commit", "")
	if a.git.Peek().Branch != "topic" || !tt.HasExactText("topic-only.txt") || tt.HasExactText("inside commit") {
		t.Fatalf("worktree retained child repository data: %q", tt.Texts())
	}
	checkDiff(linked, "topic base\n", "topic edit\n")
	write(t, linked, "refresh.txt", "new")
	refreshSourceControl(tt)
	until(t, tt, func() bool { return tt.HasExactText("refresh.txt") })
	if !sameGitTestPath(a.gitRoot(), linked) {
		t.Fatal("refresh changed selected worktree")
	}
	selectRepo(root, "base", "main draft")
	if a.git.Peek().Branch != "main" || tt.HasExactText("topic-only.txt") {
		t.Fatalf("wrong main repository status: %q", tt.Texts())
	}
	checkDiff(root, "base\n", "main edit\n")
	selectRepo(child, "inside commit", "child draft")
}

func TestGitRepositoriesInPlainFolder(t *testing.T) {
	_, git := gitWorkspace(t)
	root := t.TempDir()
	first := filepath.Join(root, "alpha")
	second := filepath.Join(root, "beta")
	initTestChildRepo(t, git, first, "first")
	initTestChildRepo(t, git, second, "second")
	a, tt := testApp(t, root)
	click(t, tt, "源代码管理")
	until(t, tt, func() bool { return tt.HasExactText("alpha") && tt.HasExactText("beta") })
	for _, item := range []struct{ dir, branch string }{{second, "second"}, {first, "first"}} {
		click(t, tt, filepath.Base(item.dir))
		until(t, tt, func() bool {
			g := a.git.Peek()
			return g != nil && g.Branch == item.branch && tt.HasExactText(item.branch+" commit")
		})
		if !sameGitTestPath(a.gitRoot(), item.dir) || !sameGitTestPath(a.root.Peek(), root) {
			t.Fatalf("selected git root=%q workspace=%q", a.gitRoot(), a.root.Peek())
		}
	}
	if _, err := os.Stat(filepath.Join(root, ".git")); !os.IsNotExist(err) {
		t.Fatalf("unexpected repository at workspace root: %v", err)
	}
}

func TestGitRepositoryRefreshFromSingle(t *testing.T) {
	root, git := gitWorkspace(t)
	a, tt := sourceApp(t, root)
	until(t, tt, func() bool { return tt.HasExactText("base") })
	if !tt.HasExactText("切换分支") || !sameGitTestPath(a.gitRoot(), root) {
		t.Fatalf("single repository lost branch controls: %q", tt.Texts())
	}
	click(t, tt, "提交消息")
	tt.Type("keep me")
	git("worktree", "add", "-b", "fresh", filepath.Join(t.TempDir(), "new-worktree"))
	refreshSourceControl(tt)
	until(t, tt, func() bool { return tt.HasExactText("new-worktree") })
	if a.scm.draft.Peek() != "keep me" || !sameGitTestPath(a.gitRoot(), root) {
		t.Fatal("discovering a new worktree changed active repository or draft")
	}
}

func TestRepositoryRemovalRestoresWorkspaceScope(t *testing.T) {
	root, git := gitWorkspace(t)
	linked := filepath.Join(t.TempDir(), "temporary-checkout")
	git("worktree", "add", "-b", "temporary", linked)
	a, tt := sourceApp(t, root)
	until(t, tt, func() bool { return tt.HasExactText("temporary-checkout") })
	click(t, tt, "提交消息")
	tt.Type("original draft")
	click(t, tt, "temporary-checkout")
	until(t, tt, func() bool { return a.git.Peek() != nil && a.git.Peek().Branch == "temporary" })
	click(t, tt, "提交消息")
	tt.Type("other draft")
	git("worktree", "remove", linked)
	refreshSourceControl(tt)
	until(t, tt, func() bool {
		return sameGitTestPath(a.gitRoot(), root) && a.git.Peek() != nil && a.git.Peek().Branch == "main"
	})
	if a.scm.draft.Peek() != "original draft" || tt.HasExactText("temporary-checkout") {
		t.Fatalf("stale selection or draft after removing worktree: %q", tt.Texts())
	}
}

func TestGitRepositoryWorkspaceReset(t *testing.T) {
	root, git := gitWorkspace(t)
	child := filepath.Join(root, "nested")
	initTestChildRepo(t, git, child, "inside")
	other, _ := gitWorkspace(t)
	a, tt := sourceApp(t, root)
	until(t, tt, func() bool { return tt.HasExactText("inside") })
	click(t, tt, "nested")
	until(t, tt, func() bool { return a.git.Peek() != nil && a.git.Peek().Branch == "inside" })
	click(t, tt, "提交消息")
	tt.Type("child draft")
	tt.DropFiles(ui.Point{X: 500, Y: 300}, other)
	until(t, tt, func() bool { return a.root.Peek() == other })
	click(t, tt, "源代码管理")
	until(t, tt, func() bool { return tt.HasExactText("提交消息") })
	if !sameGitTestPath(a.gitRoot(), other) || tt.HasExactText("nested") || a.scm.draft.Peek() != "" || len(a.scm.drafts) != 0 {
		t.Fatalf("retained a repository from the previous workspace: %q", tt.Texts())
	}
}

func TestRepositorySelectionFollowsSavedGitignore(t *testing.T) {
	root, git := gitWorkspace(t)
	write(t, root, ".gitignore", "# no exclusions\n")
	initTestChildRepo(t, git, filepath.Join(root, "cache", "embedded"), "nested")
	a, tt := testApp(t, root)
	doc := openPreferenceFile(t, a, tt, ".gitignore")
	click(t, tt, "源代码管理")
	until(t, tt, func() bool { return tt.HasExactText("embedded") })
	click(t, tt, "embedded")
	until(t, tt, func() bool { return a.git.Peek() != nil && a.git.Peek().Branch == "nested" })
	click(t, tt, "提交消息")
	tt.Type("private draft")
	saveRules := func(rules string) {
		t.Helper()
		tt.ClickAt(a.activeEditor().Bounds().Center())
		tt.Key(ui.Cmd, ui.KeyA)
		tt.Type(rules)
		tt.Key(ui.Cmd, ui.KeyS)
		until(t, tt, func() bool { return !doc.saving.Peek() && !doc.modified() })
	}
	saveRules("/cache/\n")
	until(t, tt, func() bool {
		return a.gitRoot() == root && a.git.Peek() != nil && !tt.HasExactText("存储库")
	})
	if a.scm.draft.Peek() != "" || a.current() != doc {
		t.Fatal("hiding a repository transferred its draft or closed the editor")
	}
	saveRules("# show again\n")
	until(t, tt, func() bool { return tt.HasExactText("embedded") })
	if a.gitRoot() != root {
		t.Fatal("unignoring a directory changed the active repository")
	}
	click(t, tt, "embedded")
	until(t, tt, func() bool { return a.scm.draft.Peek() == "private draft" })
}
