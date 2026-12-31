package app

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"

	"mte/internal/gitview"
	"mte/internal/loc"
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
	for _, label := range []string{"刷新存储库", "刷新存储库 · other-checkout", "刷新存储库 · embedded"} {
		if !tt.HasExactText(label) {
			t.Fatalf("missing repository refresh action %q: %q", label, tt.Texts())
		}
	}
	click(t, tt, "存储库")
	if tt.HasExactText("other-checkout") || tt.HasExactText("embedded") || tt.HasExactText("切换分支") || !tt.HasExactText("提交消息") {
		t.Fatalf("collapsing repositories should hide repository list and header: %q", tt.Texts())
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
		return a.gitRoot() == root && a.git.Peek() != nil && !tt.HasExactText("embedded")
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

func TestGitRepositorySwitchUpdatesInPlace(t *testing.T) {
	_, git := gitWorkspace(t)
	root := t.TempDir()
	alpha := filepath.Join(root, "alpha")
	beta := filepath.Join(root, "beta")
	for _, repo := range []struct{ dir, branch string }{{alpha, "alpha"}, {beta, "beta"}} {
		write(t, repo.dir, "readme.md", repo.branch+" base\n")
		git("-C", repo.dir, "init", "-b", repo.branch)
		git("-C", repo.dir, "add", "readme.md")
		git("-C", repo.dir, "-c", "user.name=MTE Test", "-c", "user.email=test@example.invalid", "commit", "-m", repo.branch+" commit")
	}

	a, tt := testApp(t, root)
	tt.Resize(1200, 900)
	click(t, tt, "源代码管理")
	until(t, tt, func() bool {
		return tt.HasExactText("alpha") && tt.HasExactText("beta") &&
			tt.HasExactText("alpha commit") && a.git.Peek() != nil && len(a.git.Peek().Changes) == 0
	})
	if tt.HasExactText("没有待显示的更改") {
		t.Fatalf("unexpected empty-changes text: %q", tt.Texts())
	}

	input := a.scm.input
	if !input.Valid() {
		t.Fatal("commit input not mounted")
	}
	timelineBefore, ok := tt.Find("时间线")
	if !ok {
		t.Fatal("timeline header not found")
	}

	// Even when the repository has no changes, the changes/timeline divider is draggable.
	divider, ok := tt.Find("分隔条")
	if !ok {
		t.Fatal("changes/timeline divider not found")
	}
	tt.Drag(divider.Center(), ui.Point{X: divider.Center().X, Y: divider.Center().Y - 60})
	timelineDragged, ok := tt.Find("时间线")
	if !ok || timelineDragged.Y >= timelineBefore.Y {
		t.Fatalf("clean repository divider was not draggable: before=%v after=%v", timelineBefore.Y, timelineDragged.Y)
	}
	timelineBefore = timelineDragged

	switchAndCheck := func(dir, wantCommit, oldCommit string) {
		t.Helper()
		click(t, tt, filepath.Base(dir))
		until(t, tt, func() bool {
			if a.scm.input != input || !input.Valid() {
				t.Fatal("switching repositories remounted the Source Control pane")
			}
			if tt.HasExactText("正在读取仓库状态…") || tt.HasExactText("正在读取提交历史…") {
				t.Fatalf("switching repositories flashed loading state: %q", tt.Texts())
			}
			if tt.HasExactText("没有待显示的更改") {
				t.Fatalf("unexpected empty-changes text: %q", tt.Texts())
			}
			now, ok := tt.Find("时间线")
			if !ok || now.Y != timelineBefore.Y {
				t.Fatalf("timeline header jumped from Y=%v to %v (ok=%v)", timelineBefore.Y, now.Y, ok)
			}
			return sameGitTestPath(a.gitRoot(), dir) && a.git.Peek() != nil &&
				tt.HasExactText(wantCommit) && !tt.HasExactText(oldCommit)
		})
	}

	switchAndCheck(beta, "beta commit", "alpha commit")
	switchAndCheck(alpha, "alpha commit", "beta commit")
	if len(tt.Untracked()) != 0 || len(tt.StaticEffects()) != 0 {
		t.Fatalf("reactivity: %v %v", tt.Untracked(), tt.StaticEffects())
	}
}

func TestWorktreeRemovalUpdatesAutomatically(t *testing.T) {
	root, git := gitWorkspace(t)
	removed := filepath.Join(t.TempDir(), "wt-remove")
	deleted := filepath.Join(t.TempDir(), "wt-delete")
	git("worktree", "add", "-b", "branch-remove", removed)
	git("worktree", "add", "-b", "branch-delete", deleted)

	a, tt := sourceApp(t, root)
	until(t, tt, func() bool {
		return tt.HasExactText("wt-remove") && tt.HasExactText("wt-delete")
	})

	git("worktree", "remove", removed)
	until(t, tt, func() bool {
		return !tt.HasExactText("wt-remove") && tt.HasExactText("wt-delete")
	})

	if err := os.RemoveAll(deleted); err != nil {
		t.Fatal(err)
	}
	until(t, tt, func() bool {
		return !tt.HasExactText("wt-delete") && len(a.scm.repos.Peek()) == 1 && sameGitTestPath(a.gitRoot(), root)
	})
	if len(tt.Untracked()) != 0 || len(tt.StaticEffects()) != 0 {
		t.Fatalf("reactivity: %v %v", tt.Untracked(), tt.StaticEffects())
	}
}

func TestUnselectedRepositoryMenuAndConsistentChangesTitle(t *testing.T) {
	_, git := gitWorkspace(t)
	root := t.TempDir()
	alpha := filepath.Join(root, "alpha")
	beta := filepath.Join(root, "beta")
	initTestChildRepo(t, git, alpha, "alpha")
	initTestChildRepo(t, git, beta, "beta")

	a, tt := testApp(t, root)
	tt.Resize(1200, 900)
	click(t, tt, "源代码管理")
	until(t, tt, func() bool {
		return tt.HasExactText("alpha") && tt.HasExactText("beta") &&
			sameGitTestPath(a.gitRoot(), alpha) && a.git.Peek() != nil && tt.HasExactText("工作区更改")
	})

	// Folding workspace changes must keep its title consistent.
	click(t, tt, "工作区更改")
	if !tt.HasExactText("工作区更改") {
		t.Fatalf("folding workspace changes altered its title: %q", tt.Texts())
	}
	click(t, tt, "工作区更改")

	// Open the full Git menu on unselected repository "beta" and create a branch directly on it.
	click(t, tt, "更多 Git 操作 · beta")
	chooseMenuItem(t, tt, "分支", "创建分支…")
	until(t, tt, func() bool { return a.scm.prompt.Peek() != nil })
	tt.Type("beta-feat")
	tt.Key(0, ui.KeyEnter)
	gitIdle(t, a, tt)
	if got := git("-C", beta, "branch", "--show-current"); got != "beta-feat" {
		t.Fatalf("unselected repo branch = %q, want beta-feat", got)
	}
	if !sameGitTestPath(a.gitRoot(), alpha) || git("-C", alpha, "branch", "--show-current") != "alpha" {
		t.Fatalf("running action on unselected repo changed active repo: root=%q", a.gitRoot())
	}

	// Create a tag directly on unselected repo "beta".
	click(t, tt, "更多 Git 操作 · beta")
	chooseMenuItem(t, tt, "标记", "创建标记…")
	until(t, tt, func() bool { return a.scm.prompt.Peek() != nil })
	tt.Type("v0.1.0")
	tt.Key(0, ui.KeyEnter)
	gitIdle(t, a, tt)
	if got := git("-C", beta, "tag", "-l", "v0.1.0"); got != "v0.1.0" {
		t.Fatalf("tag not created on unselected repo: %q", got)
	}

	// Show Git Output from the menu opens the bottom output panel on the Git channel.
	click(t, tt, "更多 Git 操作 · beta")
	chooseMenuItem(t, tt, "显示 Git 输出")
	until(t, tt, func() bool {
		return a.terminals.visible.Peek() && a.terminals.tab.Peek() == bottomTabOutput && a.output.selected.Peek() == outputChannelGit
	})
	if len(tt.Untracked()) != 0 || len(tt.StaticEffects()) != 0 {
		t.Fatalf("reactivity: %v %v", tt.Untracked(), tt.StaticEffects())
	}
}

func TestRepositoriesHeaderMoreMenuSort(t *testing.T) {
	_, git := gitWorkspace(t)
	root := t.TempDir()
	// Directory path "a/zebra" sorts before "b/alpha" by path, while "alpha" sorts before "zebra" by name.
	zebra := filepath.Join(root, "a", "zebra")
	alpha := filepath.Join(root, "b", "alpha")
	initTestChildRepo(t, git, zebra, "zebra")
	initTestChildRepo(t, git, alpha, "alpha")

	_, tt := testApp(t, root)
	tt.Resize(1200, 900)
	click(t, tt, "源代码管理")
	until(t, tt, func() bool { return tt.HasExactText("zebra") && tt.HasExactText("alpha") })

	// Repositories header "..." menu offers VS Code's 3 sort options.
	click(t, tt, "更多存储库操作")
	chooseMenuItem(t, tt, "按路径排序")
	until(t, tt, func() bool {
		z, ok1 := tt.Find("zebra")
		a, ok2 := tt.Find("alpha")
		return ok1 && ok2 && z.Y < a.Y
	})

	click(t, tt, "更多存储库操作")
	chooseMenuItem(t, tt, "按名称排序")
	until(t, tt, func() bool {
		z, ok1 := tt.Find("zebra")
		a, ok2 := tt.Find("alpha")
		return ok1 && ok2 && a.Y < z.Y
	})

	click(t, tt, "更多存储库操作")
	chooseMenuItem(t, tt, "按发现时间排序")
	if len(tt.Untracked()) != 0 || len(tt.StaticEffects()) != 0 {
		t.Fatalf("reactivity: %v %v", tt.Untracked(), tt.StaticEffects())
	}
}

func TestRepositoryMoreMenuSurvivesMetadataUpdate(t *testing.T) {
	root, _ := gitWorkspace(t)
	for _, goos := range []string{"linux", "windows"} {
		t.Run(goos, func(t *testing.T) {
			a, tt := testAppOnPlatform(t, root, goos, 1050, 680)
			tt.Key(ui.Cmd|ui.Shift, ui.KeyG)
			until(t, tt, func() bool { return tt.HasText("提交消息") && !a.scm.scanning.Peek() })

			// Simulate the pre-discovery fallback row (Hash == ""), open the drawn
			// popover menu, then deliver the discovered repository metadata (with
			// HEAD Hash and a sibling repository) while the menu is open.
			a.scm.repos.Set(nil)
			tt.Frame()
			click(t, tt, loc.GitMoreActions())

			a.scm.repos.Set([]gitview.Repository{
				{
					Path:   a.gitRoot(),
					Branch: "main",
					Hash:   "0123456789abcdef0123456789abcdef01234567",
				},
				{
					Path:   filepath.Join(a.gitRoot(), "sibling"),
					Branch: "dev",
					Hash:   "abcdef0123456789abcdef0123456789abcdef01",
				},
			})
			tt.Frame()

			chooseMenuItem(t, tt, loc.GitSubmenuBranch(), loc.GitCreateMenu())
			until(t, tt, func() bool { return a.scm.prompt.Peek() != nil })
		})
	}
}
