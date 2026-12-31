package app

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"

	"mte/internal/gitview"
	"mte/internal/loc"
	"mte/internal/settings"
)

func gitWorkspace(t *testing.T) (string, func(...string) string) {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git unavailable")
	}
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	root := t.TempDir()
	git := func(args ...string) string {
		t.Helper()
		cmd := exec.CommandContext(t.Context(), "git", args...)
		cmd.Dir = root
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git %q: %v, %s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	git("init", "-b", "main")
	git("config", "user.name", "MTE Test")
	git("config", "user.email", "test@example.invalid")
	write(t, root, "readme.md", "base\n")
	git("add", ".")
	git("commit", "-m", "base")
	return root, git
}

func sourceApp(t *testing.T, root string) (*app, *ui.Tester) {
	t.Helper()
	a, tt := testApp(t, root)
	tt.Key(ui.Cmd|ui.Shift, ui.KeyG)
	until(t, tt, func() bool { return tt.HasText("提交消息") && !a.scm.scanning.Peek() })
	return a, tt
}

func TestGitPanelHeaderActions(t *testing.T) {
	_, tt := testApp(t, t.TempDir())
	check := func(visible bool) {
		t.Helper()
		if visible {
			if err := tt.Hover(loc.FilesWorkspaceFolder()); err != nil {
				t.Fatal(err)
			}
		}
		for _, label := range []string{loc.FilesChooseWorkspace(), loc.Refresh()} {
			if tt.HasExactText(label) != visible {
				t.Fatalf("expected %q visible=%v, UI: %q", label, visible, tt.Texts())
			}
		}
	}
	check(true)
	tt.Key(ui.Cmd|ui.Shift, ui.KeyG)
	check(false)
	tt.Key(ui.Cmd|ui.Shift, ui.KeyE)
	check(true)
}

// Invoking Source Control again refreshes Git without remounting the panel.
func refreshSourceControl(tt *ui.Tester) {
	tt.Key(ui.Cmd|ui.Shift, ui.KeyG)
}

func gitIdle(t *testing.T, a *app, tt *ui.Tester) {
	t.Helper()
	until(t, tt, func() bool { return a.scm.running.Peek() == "" && !a.loading.Peek() })
}

func TestGitPanelStageCommit(t *testing.T) {
	root, git := gitWorkspace(t)
	write(t, root, "readme.md", "staged\n")
	write(t, root, "src/new.go", "untracked")
	a, tt := sourceApp(t, root)
	click(t, tt, "提交消息")
	tt.Type("update docs")
	if err := tt.Hover("readme.md"); err != nil {
		t.Fatal(err)
	}
	click(t, tt, "暂存更改")
	gitIdle(t, a, tt)
	if !tt.HasExactText(indexChanges) || a.current() != nil || git("diff", "--cached", "--name-only") != "readme.md" {
		t.Fatalf("stage from row: %q", tt.Texts())
	}
	write(t, root, "readme.md", "working\n")
	before := a.git.Peek()
	refreshSourceControl(tt)
	until(t, tt, func() bool { return a.git.Peek() != before })
	if a.scm.draft.Peek() != "update docs" {
		t.Fatal("lost draft during refresh")
	}
	click(t, tt, "提交消息")
	tt.Key(ui.Cmd, ui.KeyEnter)
	gitIdle(t, a, tt)
	if got := git("log", "-1", "--format=%s"); got != "update docs" || git("show", "HEAD:readme.md") != "staged" ||
		len(a.git.Peek().Changes) != 2 || a.scm.draft.Peek() != "" {
		t.Fatalf("commit used wrong changes or message: %q %q", got, tt.Texts())
	}
	click(t, tt, "暂存所有更改")
	gitIdle(t, a, tt)
	if got := git("diff", "--cached", "--name-only"); got != "readme.md\nsrc/new.go" {
		t.Fatalf("stage all: %q", got)
	}
	click(t, tt, "取消暂存所有更改")
	gitIdle(t, a, tt)
	if got := git("diff", "--cached", "--name-only"); got != "" {
		t.Fatalf("unstage all: %q", got)
	}
}

func TestGitPanelDiffAndSmartCommit(t *testing.T) {
	root, git := gitWorkspace(t)
	write(t, root, "readme.md", "v2\n")
	a, tt := sourceApp(t, root)
	tt.Resize(1380, 800)
	click(t, tt, "readme.md")
	gitIdle(t, a, tt)
	chooseGitDiffLayout(t, tt, loc.GitInline())
	click(t, tt, loc.SearchPreviewMore())
	chooseExplorerItem(t, tt, loc.GitStageChanges())
	gitIdle(t, a, tt)
	if d := a.current(); d == nil || !d.change.Staged || d.diff == nil || d.diff.Layout != editor.DiffUnified {
		t.Fatalf("did not follow stage: %q", tt.Texts())
	}
	checkGitDiffTab(t, tt, a.current(), loc.GitHeadToIndex())
	click(t, tt, loc.SearchPreviewMore())
	chooseExplorerItem(t, tt, loc.GitUnstageChanges())
	gitIdle(t, a, tt)
	if d := a.current(); d == nil || d.change.Staged || d.diff == nil || d.diff.Layout != editor.DiffUnified {
		t.Fatalf("did not follow unstage: %q", tt.Texts())
	}
	checkGitDiffTab(t, tt, a.current(), loc.GitIndexToWorktree())
	click(t, tt, "提交消息")
	tt.Type("subject\n\nbody")
	click(t, tt, "提交")
	if !tt.HasExactText("没有可提交的暂存更改。\n\n是否要暂存所有更改并直接提交?") {
		t.Fatalf("missing stage and commit prompt: %q", tt.Texts())
	}
	click(t, tt, "取消")
	if got := git("diff", "--cached", "--name-only"); got != "" {
		t.Fatalf("staged without confirmation: %s", got)
	}
	click(t, tt, "提交")
	click(t, tt, "是")
	gitIdle(t, a, tt)
	if git("log", "-1", "--format=%B") != "subject\n\nbody" || a.git.Peek() == nil || len(a.git.Peek().Changes) != 0 || a.current() != nil {
		t.Fatalf("commit all: %q", tt.Texts())
	}
}

func TestGitDiscardQuestion(t *testing.T) {
	removed := gitview.Change{Path: "pkg/old.go", Status: "D"}
	alsoRemoved := gitview.Change{Path: "other.go", Status: "D"}
	modified := gitview.Change{Path: "pkg/file.go", Status: "M"}
	untracked := []gitview.Change{{Path: "one.go", Status: "?"}, {Path: "two.go", Status: "?"}}
	for _, tc := range []struct {
		tracked, untracked     []gitview.Change
		title, message, accept string
	}{
		{[]gitview.Change{removed}, nil, "是否确实要还原“old.go”?", "", "还原文件"},
		{[]gitview.Change{removed, alsoRemoved}, nil, "是否确定要还原全部 2 个文件?", "", "还原所有 2 文件"},
		{[]gitview.Change{removed, modified}, nil, "是否确实要放弃 2 个文件中的全部更改?", loc.GitDiscardAllWarning(), "放弃所有 2 个文件"},
		{nil, untracked, "是否确实要删除 2 个未跟踪的文件?", "您可以从回收站还原这些文件。", loc.FilesMoveToTrash(trashName())},
	} {
		q := discardQuestion(tc.tracked, tc.untracked)
		if q.title != tc.title || q.message != tc.message || q.accept != tc.accept {
			t.Errorf("unexpected prompt for %q: %+v", tc.title, q)
		}
	}
	if got := loc.In("en").GitDiscardOne("file.go"); got != "Are you sure you want to discard changes in 'file.go'?" {
		t.Fatalf("quoted file name: %q", got)
	}
}

func TestGitPanelDiscardSingle(t *testing.T) {
	root, git := gitWorkspace(t)
	write(t, root, "readme.md", "working\n")
	write(t, root, "new.txt", "new")
	a, tt := sourceApp(t, root)
	trashDir := t.TempDir()
	a.files.trash = func(path string) error { return os.Rename(path, filepath.Join(trashDir, filepath.Base(path))) }
	open := func(name, action string) {
		t.Helper()
		explorerMenu(t, tt, name)
		chooseExplorerItem(t, tt, "放弃更改…")
		if !tt.Focused(action) {
			t.Fatalf("expected focus on %q: %q", action, tt.Texts())
		}
	}
	open("readme.md", "放弃文件")
	tt.Key(0, ui.KeyEscape)
	data, err := os.ReadFile(filepath.Join(root, "readme.md"))
	if a.scm.dialogOpen() || a.scm.running.Peek() != "" || err != nil || string(data) != "working\n" {
		t.Fatalf("cancelled discard: %q, %v", data, err)
	}
	open("readme.md", "放弃文件")
	tt.Key(0, ui.KeyEnter)
	gitIdle(t, a, tt)
	if a.scm.dialogOpen() || git("status", "--porcelain") != "?? new.txt" {
		t.Fatal("Enter did not discard only the tracked change")
	}
	open("new.txt", loc.FilesMoveToTrash(trashName()))
	tt.Key(0, ui.KeyEnter)
	gitIdle(t, a, tt)
	data, err = os.ReadFile(filepath.Join(trashDir, "new.txt"))
	if a.scm.dialogOpen() || err != nil || string(data) != "new" || git("status", "--porcelain") != "" {
		t.Fatalf("Enter did not trash the untracked file: %q, %v", data, err)
	}
}

func TestGitPanelDiscard(t *testing.T) {
	root, git := gitWorkspace(t)
	write(t, root, "readme.md", "staged\n")
	git("add", "readme.md")
	write(t, root, "readme.md", "working\n")
	write(t, root, "new.txt", "new")
	a, tt := sourceApp(t, root)
	trashDir := t.TempDir()
	a.files.trash = func(path string) error { return os.Rename(path, filepath.Join(trashDir, filepath.Base(path))) }
	if err := tt.RightClick("new.txt"); err != nil {
		t.Fatal(err)
	}
	chooseMenuItem(t, tt, "放弃更改…")
	if !tt.HasExactText("是否确实要删除以下未跟踪的文件： 'new.txt'？") || !tt.Focused(loc.FilesMoveToTrash(trashName())) {
		t.Fatalf("missing untracked file prompt: %q", tt.Texts())
	}
	tt.Key(0, ui.KeyEscape)
	if a.scm.dialogOpen() || a.scm.running.Peek() != "" || len(a.git.Peek().Changes) != 3 ||
		git("status", "--porcelain") != "MM readme.md\n?? new.txt" {
		t.Fatal("discard not cancelled")
	}
	if err := tt.Hover(workChanges); err != nil {
		t.Fatal(err)
	}
	click(t, tt, "放弃所有更改")
	if q := a.scm.question.Peek(); q == nil || !strings.Contains(q.message, loc.GitRestoreTracked(1)) ||
		!strings.Contains(q.message, loc.GitTrashUntracked(1, trashName())) {
		t.Fatalf("missing mixed discard consequences: %q", tt.Texts())
	}
	if !tt.Focused("放弃所有 2 个文件") {
		t.Fatal("expected focus on discard all")
	}
	tt.Key(0, ui.KeyEnter)
	gitIdle(t, a, tt)
	data, err := os.ReadFile(filepath.Join(trashDir, "new.txt"))
	if err != nil || string(data) != "new" || git("status", "--porcelain") != "M  readme.md" {
		t.Fatalf("discard: %q %v %q", data, err, tt.Texts())
	}
}

func TestGitPanelBranchPicker(t *testing.T) {
	root, git := gitWorkspace(t)
	a, tt := sourceApp(t, root)
	click(t, tt, "更多 Git 操作")
	chooseMenuItem(t, tt, "分支", "创建分支…")
	tt.Type("work/test")
	tt.Key(0, ui.KeyEnter)
	gitIdle(t, a, tt)
	if git("branch", "--show-current") != "work/test" || !tt.HasExactText("work/test") {
		t.Fatalf("branch creation: %q", tt.Texts())
	}
	git("tag", "v1.0.0")
	click(t, tt, "切换分支")
	until(t, tt, func() bool {
		if a.scm.running.Peek() != "" || tt.HasExactText("正在读取分支…") {
			t.Fatalf("opening branch picker set busy state: running=%q", a.scm.running.Peek())
		}
		return a.picker.Peek() != nil
	})
	if !tt.HasText("MTE Test") || !tt.HasText("v1.0.0") || !tt.HasText("创建新分支…") || !tt.HasText("创建新分支依据…") || !tt.HasText("签出已分离…") {
		t.Fatalf("branch picker missing VS Code actions, author metadata or tag: %q", tt.Texts())
	}
	createRow, ok1 := tt.Find("创建新分支…")
	branchRow, ok2 := tt.Find("main")
	if !ok1 || !ok2 || createRow.H >= branchRow.H {
		t.Fatalf("expected compact action row vs two-line branch row: create=%v branch=%v", createRow.H, branchRow.H)
	}
	tt.Type("main")
	tt.Key(0, ui.KeyEnter)
	gitIdle(t, a, tt)
	if git("branch", "--show-current") != "main" || a.git.Peek().Branch != "main" {
		t.Fatalf("branch switch: %q", tt.Texts())
	}
}

func TestGitPanelInitAndRetry(t *testing.T) {
	root := t.TempDir()
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git unavailable")
	}
	write(t, root, "new.txt", "new")
	a, tt := testApp(t, root)
	click(t, tt, "源代码管理")
	until(t, tt, func() bool { return tt.HasText("初始化仓库") })
	click(t, tt, "初始化仓库")
	click(t, tt, "取消")
	if _, err := os.Stat(filepath.Join(root, ".git")); !os.IsNotExist(err) {
		t.Fatal("initialized without confirmation")
	}
	click(t, tt, "初始化仓库")
	click(t, tt, "初始化")
	gitIdle(t, a, tt)
	if a.git.Peek() == nil || !a.git.Peek().Unborn {
		t.Fatalf("init: %q", tt.Texts())
	}
	cmd := exec.CommandContext(t.Context(), "git", "config", "commit.gpgSign", "true")
	cmd.Dir = root
	if err := cmd.Run(); err != nil {
		t.Fatal(err)
	}
	click(t, tt, "提交消息")
	tt.Type("initial")
	click(t, tt, "暂存所有更改")
	gitIdle(t, a, tt)
	click(t, tt, "提交")
	gitIdle(t, a, tt)
	if a.scm.draft.Peek() != "initial" || !tt.HasText("提交失败") || !tt.HasExactText(indexChanges) {
		t.Fatalf("commit retry: %q", tt.Texts())
	}
}

func TestGitPanelProtectDirtyEditor(t *testing.T) {
	root, git := gitWorkspace(t)
	write(t, root, "readme.md", "saved")
	a, tt := testApp(t, root)
	until(t, tt, func() bool { return tt.HasExactText("readme.md") })
	click(t, tt, "readme.md")
	until(t, tt, func() bool { return a.current() != nil })
	tt.Type("un")
	click(t, tt, "源代码管理")
	until(t, tt, func() bool { return tt.HasExactText(workChanges) })
	click(t, tt, "暂存所有更改")
	gitIdle(t, a, tt)
	if err := tt.Hover(workChanges); err != nil {
		t.Fatal(err)
	}
	click(t, tt, "放弃所有更改")
	if a.scm.dialogOpen() || a.current().edit.Buffer.String() != "unsaved" || git("diff", "--cached", "--name-only") != "" {
		t.Fatal("unintended discard or stage")
	}
}

func TestGitPanelRefreshFocus(t *testing.T) {
	root, _ := gitWorkspace(t)
	write(t, root, "readme.md", "changed")
	a, tt := sourceApp(t, root)
	click(t, tt, "readme.md")
	gitIdle(t, a, tt)
	click(t, tt, "提交消息")
	tt.Type("draft")
	before := a.git.Peek()
	tt.SetWindowActive(false)
	tt.SetWindowActive(true)
	until(t, tt, func() bool { return a.git.Peek() != before })
	gitIdle(t, a, tt)
	tt.Type(" more")
	if a.scm.draft.Peek() != "draft more" {
		t.Fatalf("commit input lost focus on refresh: %q", tt.Texts())
	}
}

func TestGitPanelRechecksBranchBeforeCommit(t *testing.T) {
	root, git := gitWorkspace(t)
	write(t, root, "readme.md", "draft")
	a, tt := sourceApp(t, root)
	click(t, tt, "提交消息")
	tt.Type("commit on main")
	click(t, tt, "提交")
	git("switch", "-c", "elsewhere")
	click(t, tt, "是")
	gitIdle(t, a, tt)
	if git("log", "-1", "--format=%s") != "base" || git("diff", "--cached", "--name-only") != "" ||
		a.git.Peek().Branch != "elsewhere" || a.scm.draft.Peek() != "commit on main" {
		t.Fatal("staged or committed after an external branch switch")
	}
}

func TestGitPanelVSCodeAlignment(t *testing.T) {
	root, git := gitWorkspace(t)
	write(t, root, ".github/workflows/ci.yml", "name: ci\n")
	a, tt := sourceApp(t, root)
	until(t, tt, func() bool { return tt.HasExactText("ci.yml") })

	// Single repository shows the Repositories section with dirty branch marker,
	// untracked files use VS Code's U badge instead of ?, and commit split button exists.
	for _, want := range []string{"存储库", "main*", "更改", "U", "更多提交操作", "视图和更多操作…"} {
		if !tt.HasExactText(want) {
			t.Fatalf("missing %q in Source Control UI: %q", want, tt.Texts())
		}
	}
	if tt.HasExactText("?") {
		t.Fatalf("untracked file should use U badge instead of ?: %q", tt.Texts())
	}

	// Clicking Commit with an empty message stays enabled, focuses input, and prompts.
	click(t, tt, "提交")
	if !tt.Focused("提交消息") || !tt.HasText("请输入提交消息") {
		t.Fatalf("empty commit click should focus input and toast: %q", tt.Texts())
	}

	// Commit split dropdown exposes VS Code commit actions.
	click(t, tt, "更多提交操作")
	chooseMenuItem(t, tt, "提交（全部）")
	until(t, tt, func() bool { return a.scm.prompt.Peek() != nil })
	tt.Type("add ci")
	tt.Key(0, ui.KeyEnter)
	gitIdle(t, a, tt)
	if git("log", "-1", "--format=%s") != "add ci" || !tt.HasExactText("main") || tt.HasExactText("main*") {
		t.Fatalf("commit split menu or dirty marker update failed: %q", tt.Texts())
	}

	// Views menu can hide and restore the Repositories section.
	click(t, tt, "视图和更多操作…")
	chooseMenuItem(t, tt, "存储库")
	if tt.HasExactText("存储库") {
		t.Fatalf("expected Repositories section hidden: %q", tt.Texts())
	}
	click(t, tt, "视图和更多操作…")
	chooseMenuItem(t, tt, "存储库")
	if !tt.HasExactText("存储库") {
		t.Fatalf("expected Repositories section restored: %q", tt.Texts())
	}
	if len(tt.Untracked()) != 0 || len(tt.StaticEffects()) != 0 {
		t.Fatalf("reactivity: %v %v", tt.Untracked(), tt.StaticEffects())
	}
}

func TestGitPanelRemoteStatusAndSyncAnimation(t *testing.T) {
	root, git := gitWorkspace(t)
	remote := t.TempDir()
	git("-C", remote, "init", "--bare", "-b", "main")
	git("remote", "add", "origin", remote)

	a, tt := sourceApp(t, root)
	tt.Resize(1000, 620)
	// Clean unpublished branch shows Publish Branch primary button.
	until(t, tt, func() bool { return tt.HasExactText("发布分支") })

	// Push and set upstream, then create two remote commits behind and verify 2↓ 0↑ and "同步更改 2↓".
	git("push", "-u", "origin", "main")
	other := t.TempDir()
	git("clone", remote, other)
	git("-C", other, "config", "user.name", "Other")
	git("-C", other, "config", "user.email", "other@example.invalid")
	write(t, other, "remote1.txt", "one\n")
	git("-C", other, "add", ".")
	git("-C", other, "commit", "-m", "remote 1")
	write(t, other, "remote2.txt", "two\n")
	git("-C", other, "add", ".")
	git("-C", other, "commit", "-m", "remote 2")
	git("-C", other, "push", "origin", "main")
	git("fetch", "origin")

	refreshSourceControl(tt)
	until(t, tt, func() bool {
		return tt.HasExactText("2↓ 0↑") && tt.HasExactText("同步更改 2↓")
	})

	// While a Git operation is running, spinning icon + progress bar animate smoothly.
	a.scm.runningRoot.Set(root)
	a.scm.running.Set(loc.GitSyncChanges())
	tt.Advance(50 * time.Millisecond)
	_ = tt.Image()
	tt.Advance(150 * time.Millisecond)
	_ = tt.Image()
	if !tt.HasExactText("正在同步更改…") {
		t.Fatalf("expected running sync label: %q", tt.Texts())
	}
	a.scm.running.Set("")
	a.scm.runningRoot.Set("")
	tt.Advance(20 * time.Millisecond)

	// Local modification switches primary button back to Commit split button.
	write(t, root, "local.txt", "dirty\n")
	refreshSourceControl(tt)
	until(t, tt, func() bool {
		return tt.HasExactText("提交") && tt.HasExactText("更多提交操作") && tt.HasExactText("2↓ 0↑")
	})

	// Separate status bar branch and sync buttons work independently even when remote updates exist (2↓ 0↑).
	// Switch to Explorer so only the status bar buttons are present.
	tt.Key(ui.Cmd|ui.Shift, ui.KeyE)
	until(t, tt, func() bool { return !tt.HasExactText("提交") })
	click(t, tt, loc.SwitchGitBranch())
	until(t, tt, func() bool { return a.picker.Peek() != nil })
	tt.Key(0, ui.KeyEscape)

	click(t, tt, loc.GitSyncChanges())
	if a.scm.question.Peek() == nil || a.scm.question.Peek().title != loc.GitSyncQuestion("origin/main") {
		t.Fatalf("expected status bar sync button to trigger sync confirmation: %+v", a.scm.question.Peek())
	}
	click(t, tt, "取消")

	// After pulling remote commits (0↓ 0↑), the status bar sync button still triggers sync confirmation.
	git("merge", "--ff-only", "origin/main")
	tt.SetWindowActive(false)
	tt.SetWindowActive(true)
	until(t, tt, func() bool { return a.git.Peek() != nil && a.git.Peek().Behind == 0 && a.git.Peek().Ahead == 0 })
	click(t, tt, loc.GitSyncChanges())
	if a.scm.question.Peek() == nil || a.scm.question.Peek().title != loc.GitSyncQuestion("origin/main") {
		t.Fatalf("expected status bar sync button to work at 0↓ 0↑: %+v", a.scm.question.Peek())
	}
	click(t, tt, "取消")
	if len(tt.Untracked()) != 0 || len(tt.StaticEffects()) != 0 {
		t.Fatalf("reactivity: %v %v", tt.Untracked(), tt.StaticEffects())
	}
}

func TestGitSyncDontRemindPreference(t *testing.T) {
	root, git := gitWorkspace(t)
	remote, remoteURL := testHTTPRemote(t, git)
	git("remote", "add", "origin", remoteURL)
	git("push", "-u", "origin", "main")

	write(t, root, "one.txt", "first\n")
	git("add", ".")
	git("commit", "-m", "local 1")

	store := settings.Store{Dir: t.TempDir()}
	a, tt, c := preferenceApp(t, root, store)
	tt.Key(ui.Cmd|ui.Shift, ui.KeyG)
	until(t, tt, func() bool { return tt.HasExactText("同步更改 1↑") })

	// Checking "不再提醒" and canceling must not persist the preference or sync.
	click(t, tt, loc.GitSyncChanges())
	if a.scm.question.Peek() == nil || !tt.Focused(loc.GitOk()) || !tt.HasExactText(loc.DoNotRemindAgain()) || tt.Checked(loc.DoNotRemindAgain()) {
		t.Fatalf("expected focused sync confirmation with unchecked don't-remind option: %q", tt.Texts())
	}
	click(t, tt, loc.DoNotRemindAgain())
	if !tt.Checked(loc.DoNotRemindAgain()) {
		t.Fatal("could not check the don't-remind option")
	}
	tt.Key(0, ui.KeyEscape)
	a.prefs.wait()
	if saved, err := store.Load(""); err != nil || saved[gitConfirmSync] != "" || a.pref(gitConfirmSync) != "true" {
		t.Fatalf("cancel changed git.confirmSync preference: %v, %v", saved, err)
	}
	if got := git("-C", remote, "log", "-1", "--format=%s"); got != "base" {
		t.Fatalf("cancel pushed commit: remote head = %q", got)
	}

	// Checking "不再提醒" and confirming persists git.confirmSync=false and runs sync.
	click(t, tt, loc.GitSyncChanges())
	if tt.Checked(loc.DoNotRemindAgain()) {
		t.Fatal("checkbox should reset to unchecked on next prompt")
	}
	click(t, tt, loc.DoNotRemindAgain())
	click(t, tt, loc.GitOk())
	gitIdle(t, a, tt)
	until(t, tt, func() bool { return a.git.Peek() != nil && a.git.Peek().Ahead == 0 && a.git.Peek().Behind == 0 })
	a.prefs.wait()
	if saved, err := store.Load(""); err != nil || saved[gitConfirmSync] != "false" || a.pref(gitConfirmSync) != "false" {
		t.Fatalf("confirmation did not persist git.confirmSync=false: %v, %v", saved, err)
	}
	if got := git("-C", remote, "log", "-1", "--format=%s"); got != "local 1" {
		t.Fatalf("sync did not push first commit: remote head = %q", got)
	}

	// Next click from Source Control sync button runs automatically without confirmation.
	write(t, root, "two.txt", "second\n")
	git("add", ".")
	git("commit", "-m", "local 2")
	refreshSourceControl(tt)
	until(t, tt, func() bool { return tt.HasExactText("同步更改 1↑") })

	click(t, tt, loc.GitSyncChanges())
	if a.scm.question.Peek() != nil {
		t.Fatalf("sync still prompted after opting out: %+v", a.scm.question.Peek())
	}
	gitIdle(t, a, tt)
	until(t, tt, func() bool { return a.git.Peek() != nil && a.git.Peek().Ahead == 0 })
	if got := git("-C", remote, "log", "-1", "--format=%s"); got != "local 2" {
		t.Fatalf("auto sync from panel did not push commit: remote head = %q", got)
	}

	// Status bar sync (syncGitAt) also runs automatically without confirmation.
	write(t, root, "three.txt", "third\n")
	git("add", ".")
	git("commit", "-m", "local 3")
	refreshSourceControl(tt)
	until(t, tt, func() bool { return a.git.Peek() != nil && a.git.Peek().Ahead == 1 })
	tt.Key(ui.Cmd|ui.Shift, ui.KeyE)
	until(t, tt, func() bool { return !tt.HasExactText("同步更改 1↑") })

	click(t, tt, loc.GitSyncChanges())
	if a.scm.question.Peek() != nil {
		t.Fatalf("status bar sync still prompted after opting out: %+v", a.scm.question.Peek())
	}
	gitIdle(t, a, tt)
	until(t, tt, func() bool { return a.git.Peek() != nil && a.git.Peek().Ahead == 0 })
	if got := git("-C", remote, "log", "-1", "--format=%s"); got != "local 3" {
		t.Fatalf("auto sync from status bar did not push commit: remote head = %q", got)
	}

	// Re-enabling the preference restores the confirmation dialog.
	c.Post(func() { a.changePreference(userScope, gitConfirmSync, "true") })
	tt.Frame()
	click(t, tt, loc.GitSyncChanges())
	if a.scm.question.Peek() == nil || a.scm.question.Peek().title != loc.GitSyncQuestion("origin/main") {
		t.Fatalf("re-enabling git.confirmSync did not restore confirmation: %+v", a.scm.question.Peek())
	}
	click(t, tt, loc.Cancel())
	if len(tt.Untracked()) != 0 || len(tt.StaticEffects()) != 0 {
		t.Fatalf("reactivity: %v %v", tt.Untracked(), tt.StaticEffects())
	}
}

func TestGitCommitPlaceholderSingleLineEllipsis(t *testing.T) {
	root, git := gitWorkspace(t)
	const branch = "perf-editor-pane-with-a-very-long-branch-name"
	git("checkout", "-b", branch)
	a, tt := sourceApp(t, root)
	want := loc.GitCommitHintBranch(a.keys.text("git.commit"), branch)
	until(t, tt, func() bool { return tt.HasExactText(want) })

	inputBox, ok := tt.Find(loc.GitCommitMessage())
	if !ok {
		t.Fatalf("missing commit input: %q", tt.Texts())
	}
	hintBox, ok := tt.Find(want)
	if !ok {
		t.Fatalf("missing commit placeholder overlay: %q", tt.Texts())
	}
	if hintBox.H >= inputBox.H {
		t.Fatalf("placeholder wrapped or exceeded input height: hint=%+v input=%+v", hintBox, inputBox)
	}
	if hintBox.X < inputBox.X || hintBox.X+hintBox.W > inputBox.X+inputBox.W {
		t.Fatalf("placeholder overflowed input horizontally: hint=%+v input=%+v", hintBox, inputBox)
	}
	// Clicking through the overlay focuses the underlying TextArea.
	tt.ClickAt(hintBox.Center())
	if !tt.Focused(loc.GitCommitMessage()) {
		t.Fatal("clicking commit placeholder did not focus commit input")
	}
	tt.Type("hello")
	if tt.HasExactText(want) {
		t.Fatal("placeholder stayed visible after typing")
	}
	a.scm.draft.Set("")
	tt.Frame()
	if !tt.HasExactText(want) {
		t.Fatal("placeholder did not reappear after clearing draft")
	}
	if len(tt.Untracked()) != 0 || len(tt.StaticEffects()) != 0 {
		t.Fatalf("reactivity: %v %v", tt.Untracked(), tt.StaticEffects())
	}
}
