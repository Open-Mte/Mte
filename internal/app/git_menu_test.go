package app

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"mte/internal/loc"
)

func openSubmenuLabels(t *testing.T, tt *ui.Tester, submenu string) []string {
	t.Helper()
	if sm := tt.SystemMenu(); sm != nil {
		for _, it := range sm.Items {
			if it.Label == submenu && it.Submenu != nil {
				out := make([]string, 0, len(it.Submenu.Items))
				for _, sub := range it.Submenu.Items {
					if sub.Label == "" {
						out = append(out, "-")
					} else {
						out = append(out, sub.Label)
					}
				}
				return out
			}
		}
		t.Fatalf("missing submenu %q in system menu", submenu)
	}
	for _, n := range drawnMenuNodes(tt) {
		if isMenuItemRole(n.Role) && n.Name == submenu {
			tt.MoveTo(n.Bounds.Center())
			return openMenuLabels(tt)
		}
	}
	t.Fatalf("missing submenu %q in %q", submenu, openMenuLabels(tt))
	return nil
}

func submenuItemEnabled(t *testing.T, tt *ui.Tester, submenu, item string) (found, enabled bool) {
	t.Helper()
	if sm := tt.SystemMenu(); sm != nil {
		for _, it := range sm.Items {
			if it.Label == submenu && it.Submenu != nil {
				for _, sub := range it.Submenu.Items {
					if sub.Label == item {
						return true, sub.Enabled
					}
				}
				return false, false
			}
		}
		return false, false
	}
	for _, n := range drawnMenuNodes(tt) {
		if isMenuItemRole(n.Role) && n.Name == submenu {
			tt.MoveTo(n.Bounds.Center())
			return menuItemEnabled(tt, item)
		}
	}
	return false, false
}

func TestGitMenuStructureAlignment(t *testing.T) {
	root, git := gitWorkspace(t)
	_, originURL := testHTTPRemote(t, git)
	git("remote", "add", "origin", originURL)

	a, tt := sourceApp(t, root)
	tt.Resize(1000, 620)
	until(t, tt, func() bool { return a.git.Peek() != nil && a.git.Peek().Branch == "main" })

	click(t, tt, loc.GitMoreActions())
	gotTop := openMenuLabels(tt)
	wantTop := []string{
		loc.GitPull(),
		loc.GitPush(),
		loc.GitClone(),
		loc.GitCheckoutTo(),
		loc.GitFetch(),
		"-",
		loc.GitCommit(),
		loc.GitChanges(),
		loc.GitSubmenuPullPush(),
		loc.GitSubmenuBranch(),
		loc.GitSubmenuRemote(),
		loc.GitSubmenuStash(),
		loc.GitSubmenuTags(),
		loc.GitSubmenuWorktrees(),
		"-",
		loc.GitViewHistory(),
		loc.GitShowOutput(),
		"-",
		loc.CopyPath(),
	}
	if !slices.Equal(gotTop, wantTop) {
		t.Fatalf("top menu mismatch:\ngot:  %q\nwant: %q", gotTop, wantTop)
	}
	closeOpenMenu(tt)

	checks := []struct {
		submenu string
		want    []string
	}{
		{
			submenu: loc.GitCommit(),
			want: []string{
				loc.GitCommit(),
				loc.GitCommitStaged(),
				loc.GitCommitAll(),
				loc.GitUndoLastCommit(),
				loc.GitAbortRebase(),
				"-",
				loc.GitCommitAmend(),
				loc.GitCommitAmendStaged(),
				loc.GitCommitAmendAll(),
				"-",
				loc.GitCommitSignedOff(),
				loc.GitCommitStagedSignedOff(),
				loc.GitCommitAllSignedOff(),
			},
		},
		{
			submenu: loc.GitChanges(),
			want: []string{
				loc.GitStageAll(),
				loc.GitUnstageAll(),
				"-",
				loc.GitDiscardAllMenu(),
			},
		},
		{
			submenu: loc.GitSubmenuPullPush(),
			want: []string{
				loc.GitSyncMenu(),
				"-",
				loc.GitPull(),
				loc.GitPullRebase(),
				loc.GitPullFrom(),
				"-",
				loc.GitPushMenu(),
				loc.GitPushTo(),
				"-",
				loc.GitFetch(),
				loc.GitFetchPrune(),
				loc.GitFetchAll(),
			},
		},
		{
			submenu: loc.GitSubmenuBranch(),
			want: []string{
				loc.GitMergeBranch(),
				loc.GitRebaseBranch(),
				"-",
				loc.GitCreateMenu(),
				loc.GitCreateNewBranchFrom(),
				"-",
				loc.GitRenameBranch(),
				loc.GitDeleteBranch(),
				loc.GitDeleteRemoteBranch(),
				"-",
				loc.GitPublishMenu(),
			},
		},
		{
			submenu: loc.GitSubmenuRemote(),
			want: []string{
				loc.GitAddRemote(),
				loc.GitRemoveRemote(),
			},
		},
		{
			submenu: loc.GitSubmenuStash(),
			want: []string{
				loc.GitStash(),
				loc.GitStashIncludeUntracked(),
				loc.GitStashStaged(),
				"-",
				loc.GitStashApplyLatest(),
				loc.GitStashApply(),
				"-",
				loc.GitStashPopLatest(),
				loc.GitStashPop(),
				"-",
				loc.GitStashDrop(),
				loc.GitStashDropAll(),
				"-",
				loc.GitStashView(),
			},
		},
		{
			submenu: loc.GitSubmenuTags(),
			want: []string{
				loc.GitCreateTag(),
				loc.GitDeleteTag(),
				loc.GitDeleteRemoteTag(),
				"-",
				loc.GitPushTags(),
			},
		},
		{
			submenu: loc.GitSubmenuWorktrees(),
			want: []string{
				loc.GitCreateWorktree(),
				loc.GitDeleteWorktree(),
				loc.GitPruneWorktrees(),
			},
		},
	}

	for _, tc := range checks {
		click(t, tt, loc.GitMoreActions())
		got := openSubmenuLabels(t, tt, tc.submenu)
		if !slices.Equal(got, tc.want) {
			t.Fatalf("submenu %q mismatch:\ngot:  %q\nwant: %q", tc.submenu, got, tc.want)
		}
		closeOpenMenu(tt)
	}

	// Verify key enabled states on an unpublished, non-rebasing branch:
	// - Abort Rebase is disabled.
	// - Push inside Pull, Push is enabled (matches top-level Push).
	// - Publish Branch… appears only in Branch (enabled before publishing) and not in Pull, Push.
	click(t, tt, loc.GitMoreActions())
	if found, enabled := submenuItemEnabled(t, tt, loc.GitCommit(), loc.GitAbortRebase()); !found || enabled {
		t.Fatalf("Abort Rebase should be disabled when not rebasing: found=%v enabled=%v", found, enabled)
	}
	closeOpenMenu(tt)

	click(t, tt, loc.GitMoreActions())
	if found, enabled := submenuItemEnabled(t, tt, loc.GitSubmenuPullPush(), loc.GitPushMenu()); !found || !enabled {
		t.Fatalf("Pull, Push -> Push should be enabled on unpublished local branch: found=%v enabled=%v", found, enabled)
	}
	closeOpenMenu(tt)

	click(t, tt, loc.GitMoreActions())
	if found, _ := submenuItemEnabled(t, tt, loc.GitSubmenuPullPush(), loc.GitPublishMenu()); found {
		t.Fatal("Pull, Push should not duplicate Publish Branch…")
	}
	closeOpenMenu(tt)

	click(t, tt, loc.GitMoreActions())
	if found, enabled := submenuItemEnabled(t, tt, loc.GitSubmenuBranch(), loc.GitPublishMenu()); !found || !enabled {
		t.Fatalf("Branch -> Publish Branch… should be enabled on unpublished branch: found=%v enabled=%v", found, enabled)
	}
	closeOpenMenu(tt)

	if len(tt.Untracked()) != 0 || len(tt.StaticEffects()) != 0 {
		t.Fatalf("reactivity: %v %v", tt.Untracked(), tt.StaticEffects())
	}
}

func TestGitMenuCommitAmendSignedOffAndAbortRebase(t *testing.T) {
	root, git := gitWorkspace(t)
	a, tt := sourceApp(t, root)
	tt.Resize(1000, 620)
	until(t, tt, func() bool { return a.git.Peek() != nil && a.git.Peek().Branch == "main" })

	// 1. Commit (Signed Off) with unstaged file prompts to stage and adds Signed-off-by.
	write(t, root, "note.txt", "v1\n")
	refreshSourceControl(tt)
	until(t, tt, func() bool { return tt.HasExactText("note.txt") })
	click(t, tt, "提交消息")
	tt.Type("signed plain")
	click(t, tt, loc.GitMoreActions())
	chooseMenuItem(t, tt, loc.GitCommit(), loc.GitCommitSignedOff())
	until(t, tt, func() bool { return a.scm.question.Peek() != nil })
	click(t, tt, loc.GitYes())
	gitIdle(t, a, tt)
	if msg := git("log", "-1", "--format=%B"); !strings.Contains(msg, "signed plain") || !strings.Contains(msg, "Signed-off-by:") {
		t.Fatalf("Commit (Signed Off) failed: %q", msg)
	}

	// 2. Commit All (Signed Off) stages and commits with Signed-off-by.
	write(t, root, "note.txt", "v2\n")
	refreshSourceControl(tt)
	until(t, tt, func() bool { return tt.HasExactText("note.txt") })
	click(t, tt, "提交消息")
	tt.Type("signed all")
	click(t, tt, loc.GitMoreActions())
	chooseMenuItem(t, tt, loc.GitCommit(), loc.GitCommitAllSignedOff())
	gitIdle(t, a, tt)
	if msg := git("log", "-1", "--format=%B"); !strings.Contains(msg, "signed all") || !strings.Contains(msg, "Signed-off-by:") {
		t.Fatalf("Commit All (Signed Off) failed: %q", msg)
	}

	// 3. Commit Staged (Amend) amends staged changes into HEAD.
	write(t, root, "note.txt", "v3 staged\n")
	git("add", "note.txt")
	refreshSourceControl(tt)
	until(t, tt, func() bool { return tt.HasExactText("note.txt") })
	click(t, tt, loc.GitMoreActions())
	chooseMenuItem(t, tt, loc.GitCommit(), loc.GitCommitAmendStaged())
	until(t, tt, func() bool { return a.scm.prompt.Peek() != nil })
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("amended staged")
	tt.Key(0, ui.KeyEnter)
	gitIdle(t, a, tt)
	if got := git("log", "-1", "--format=%s"); got != "amended staged" {
		t.Fatalf("Commit Staged (Amend) subject = %q", got)
	}

	// 4. Commit All (Amend) stages working tree changes and amends HEAD.
	write(t, root, "note.txt", "v4 all\n")
	refreshSourceControl(tt)
	until(t, tt, func() bool { return tt.HasExactText("note.txt") })
	click(t, tt, loc.GitMoreActions())
	chooseMenuItem(t, tt, loc.GitCommit(), loc.GitCommitAmendAll())
	until(t, tt, func() bool { return a.scm.prompt.Peek() != nil })
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("amended all")
	tt.Key(0, ui.KeyEnter)
	gitIdle(t, a, tt)
	if got := git("log", "-1", "--format=%s"); got != "amended all" {
		t.Fatalf("Commit All (Amend) subject = %q", got)
	}

	// 5. Abort Rebase becomes enabled during a rebase conflict and aborts it cleanly.
	git("switch", "-c", "side")
	write(t, root, "note.txt", "side conflict\n")
	git("add", "note.txt")
	git("commit", "-m", "side change")
	git("switch", "main")
	write(t, root, "note.txt", "main conflict\n")
	git("add", "note.txt")
	git("commit", "-m", "main change")
	git("switch", "side")
	cmd := exec.Command("git", "rebase", "main")
	cmd.Dir = root
	_ = cmd.Run()

	refreshSourceControl(tt)
	until(t, tt, func() bool { return a.git.Peek() != nil && a.git.Peek().Rebasing })
	click(t, tt, loc.GitMoreActions())
	if found, enabled := submenuItemEnabled(t, tt, loc.GitCommit(), loc.GitAbortRebase()); !found || !enabled {
		t.Fatalf("Abort Rebase should be enabled during rebase: found=%v enabled=%v", found, enabled)
	}
	closeOpenMenu(tt)

	click(t, tt, loc.GitMoreActions())
	chooseMenuItem(t, tt, loc.GitCommit(), loc.GitAbortRebase())
	until(t, tt, func() bool { return a.scm.question.Peek() != nil && a.scm.question.Peek().title == loc.GitAbortRebaseQuestion() })
	for _, n := range tt.AccessAll() {
		if n.Role == ui.RoleButton && n.Name == loc.GitAbortRebase() && n.Bounds.Y > 200 && n.Bounds.Y < 560 {
			tt.ClickAt(n.Bounds.Center())
			break
		}
	}
	gitIdle(t, a, tt)
	until(t, tt, func() bool { return a.git.Peek() != nil && !a.git.Peek().Rebasing && a.git.Peek().Branch == "side" })

	if len(tt.Untracked()) != 0 || len(tt.StaticEffects()) != 0 {
		t.Fatalf("reactivity: %v %v", tt.Untracked(), tt.StaticEffects())
	}
}

func TestGitMenuBranchCreateFromPublishAndClonePrompt(t *testing.T) {
	root, git := gitWorkspace(t)
	originBare, originURL := testHTTPRemote(t, git)
	git("remote", "add", "origin", originURL)

	a, tt := sourceApp(t, root)
	tt.Resize(1000, 620)
	until(t, tt, func() bool { return a.git.Peek() != nil && a.git.Peek().Branch == "main" })

	// 1. Branch -> Create Branch From… creates and checks out a branch from main.
	click(t, tt, loc.GitMoreActions())
	chooseMenuItem(t, tt, loc.GitSubmenuBranch(), loc.GitCreateNewBranchFrom())
	until(t, tt, func() bool { return a.picker.Peek() != nil && tt.HasExactText("main") })
	click(t, tt, "main")
	until(t, tt, func() bool { return a.scm.prompt.Peek() != nil })
	tt.Type("from-main")
	tt.Key(0, ui.KeyEnter)
	gitIdle(t, a, tt)
	until(t, tt, func() bool { return a.git.Peek() != nil && a.git.Peek().Branch == "from-main" })

	// 2. Pull, Push -> Push on unpublished branch triggers publish confirmation.
	click(t, tt, loc.GitMoreActions())
	chooseMenuItem(t, tt, loc.GitSubmenuPullPush(), loc.GitPushMenu())
	until(t, tt, func() bool {
		q := a.scm.question.Peek()
		return q != nil && q.title == loc.GitPublishQuestion("from-main")
	})
	click(t, tt, loc.Cancel())

	// 3. Branch -> Publish Branch… publishes the branch and then disables Publish Branch….
	click(t, tt, loc.GitMoreActions())
	chooseMenuItem(t, tt, loc.GitSubmenuBranch(), loc.GitPublishMenu())
	until(t, tt, func() bool {
		q := a.scm.question.Peek()
		return q != nil && q.title == loc.GitPublishQuestion("from-main")
	})
	confirmPublishDialog(t, tt)
	gitIdle(t, a, tt)
	until(t, tt, func() bool { return a.git.Peek() != nil && a.git.Peek().Upstream == "origin/from-main" })
	if got := git("-C", originBare, "rev-parse", "--verify", "refs/heads/from-main"); got == "" {
		t.Fatal("Branch -> Publish Branch… did not push from-main to origin")
	}

	click(t, tt, loc.GitMoreActions())
	if found, enabled := submenuItemEnabled(t, tt, loc.GitSubmenuBranch(), loc.GitPublishMenu()); !found || enabled {
		t.Fatalf("Branch -> Publish Branch… should be disabled after publishing: found=%v enabled=%v", found, enabled)
	}
	closeOpenMenu(tt)

	// 4. Top-level Clone… opens the clone repository URL prompt.
	click(t, tt, loc.GitMoreActions())
	chooseMenuItem(t, tt, loc.GitClone())
	until(t, tt, func() bool { return a.scm.prompt.Peek() != nil && a.scm.prompt.Peek().title == loc.GitCloneUrlTitle() })
	tt.Key(0, ui.KeyEscape)

	if len(tt.Untracked()) != 0 || len(tt.StaticEffects()) != 0 {
		t.Fatalf("reactivity: %v %v", tt.Untracked(), tt.StaticEffects())
	}
}

func TestPullPushSubmenuPullFromPushToAndFetchAll(t *testing.T) {
	root, git := gitWorkspace(t)
	originBare, originURL := testHTTPRemote(t, git)
	backupBare, backupURL := testHTTPRemote(t, git)
	git("remote", "add", "origin", originURL)
	git("remote", "add", "backup", backupURL)

	a, tt := sourceApp(t, root)
	tt.Resize(1000, 620)
	until(t, tt, func() bool { return a.git.Peek() != nil && a.git.Peek().Branch == "main" })

	// 1. Push to… picks a remote ("backup") and pushes the current branch there.
	click(t, tt, loc.GitMoreActions())
	chooseMenuItem(t, tt, loc.GitSubmenuPullPush(), loc.GitPushTo())
	until(t, tt, func() bool { return a.picker.Peek() != nil && tt.HasExactText("backup") })
	click(t, tt, "backup")
	until(t, tt, func() bool {
		q := a.scm.question.Peek()
		return q != nil && q.title == loc.GitPushToQuestion("main", "backup")
	})
	for _, n := range tt.AccessAll() {
		if n.Role == ui.RoleButton && n.Name == loc.GitPush() && n.Bounds.Y > 200 && n.Bounds.Y < 560 {
			tt.ClickAt(n.Bounds.Center())
			break
		}
	}
	gitIdle(t, a, tt)
	until(t, tt, func() bool { return a.git.Peek() != nil && a.git.Peek().Upstream == "backup/main" })
	if got := git("-C", backupBare, "rev-parse", "--verify", "refs/heads/main"); got == "" {
		t.Fatal("Push to… did not push main to backup remote")
	}

	// Push a commit to origin from another clone, then Fetch From All Remotes.
	other := t.TempDir()
	git("clone", backupBare, other)
	git("-C", other, "config", "user.name", "Other")
	git("-C", other, "config", "user.email", "other@example.invalid")
	git("-C", other, "remote", "add", "dest", originBare)
	write(t, other, "remote-only.txt", "hello\n")
	git("-C", other, "add", ".")
	git("-C", other, "commit", "-m", "origin commit")
	git("-C", other, "push", "dest", "main")

	// 2. Fetch From All Remotes fetches refs/remotes/origin/main.
	click(t, tt, loc.GitMoreActions())
	chooseMenuItem(t, tt, loc.GitSubmenuPullPush(), loc.GitFetchAll())
	gitIdle(t, a, tt)
	if got := git("rev-parse", "--verify", "refs/remotes/origin/main"); got == "" {
		t.Fatal("Fetch From All Remotes did not fetch origin/main")
	}

	// 3. Pull from… picks remote "origin" and branch "origin/main", pulling remote-only.txt.
	click(t, tt, loc.GitMoreActions())
	chooseMenuItem(t, tt, loc.GitSubmenuPullPush(), loc.GitPullFrom())
	until(t, tt, func() bool { return a.picker.Peek() != nil && tt.HasExactText("origin") })
	click(t, tt, "origin")
	until(t, tt, func() bool { return a.picker.Peek() != nil && tt.HasExactText("origin/main") })
	click(t, tt, "origin/main")
	gitIdle(t, a, tt)
	if _, err := os.Stat(filepath.Join(root, "remote-only.txt")); err != nil {
		t.Fatalf("Pull from… did not merge origin/main: %v", err)
	}
	if len(tt.Untracked()) != 0 || len(tt.StaticEffects()) != 0 {
		t.Fatalf("reactivity: %v %v", tt.Untracked(), tt.StaticEffects())
	}
}

func TestAlignedGitMenuActions(t *testing.T) {
	if got := cloneFolderName("https://github.com/org/demo.git/"); got != "demo" {
		t.Fatalf("cloneFolderName = %q", got)
	}
	if got := cloneFolderName("git@github.com:org/demo.git"); got != "demo" {
		t.Fatalf("cloneFolderName scp = %q", got)
	}

	root, git := gitWorkspace(t)
	originBare, originURL := testHTTPRemote(t, git)
	git("remote", "add", "origin", originURL)
	git("push", "-u", "origin", "main")

	a, tt := sourceApp(t, root)
	tt.Resize(1000, 620)
	until(t, tt, func() bool { return a.git.Peek() != nil && a.git.Peek().Upstream == "origin/main" })

	// Commit Staged (Signed Off) via Commit submenu.
	write(t, root, "signed.txt", "hello\n")
	git("add", "signed.txt")
	refreshSourceControl(tt)
	until(t, tt, func() bool { return tt.HasExactText("signed.txt") })
	click(t, tt, "提交消息")
	tt.Type("signed commit")
	click(t, tt, loc.GitMoreActions())
	chooseMenuItem(t, tt, loc.GitCommit(), loc.GitCommitStagedSignedOff())
	gitIdle(t, a, tt)
	if msg := git("log", "-1", "--format=%B"); !strings.Contains(msg, "Signed-off-by:") {
		t.Fatalf("missing Signed-off-by in commit: %q", msg)
	}

	// Stash (Staged), View Stash…, Drop All Stashes… via Stash submenu.
	write(t, root, "signed.txt", "staged edit\n")
	git("add", "signed.txt")
	refreshSourceControl(tt)
	until(t, tt, func() bool { return tt.HasExactText("signed.txt") })
	click(t, tt, loc.GitMoreActions())
	chooseMenuItem(t, tt, loc.GitSubmenuStash(), loc.GitStashStaged())
	until(t, tt, func() bool { return a.scm.prompt.Peek() != nil })
	tt.Type("wip staged")
	tt.Key(0, ui.KeyEnter)
	gitIdle(t, a, tt)

	click(t, tt, loc.GitMoreActions())
	chooseMenuItem(t, tt, loc.GitSubmenuStash(), loc.GitStashView())
	until(t, tt, func() bool { return a.picker.Peek() != nil && tt.HasText("wip staged") })
	tt.Key(0, ui.KeyEnter)
	until(t, tt, func() bool { return a.picker.Peek() != nil && tt.HasExactText("signed.txt") })
	tt.Key(0, ui.KeyEnter)
	gitIdle(t, a, tt)
	if d := a.current(); d == nil || d.diff == nil || d.change.Path != "signed.txt" {
		t.Fatalf("View Stash… did not open diff for signed.txt: %+v", d)
	}

	click(t, tt, loc.GitMoreActions())
	chooseMenuItem(t, tt, loc.GitSubmenuStash(), loc.GitStashDropAll())
	until(t, tt, func() bool { return a.scm.question.Peek() != nil })
	click(t, tt, loc.Delete())
	gitIdle(t, a, tt)
	if out := git("stash", "list"); out != "" {
		t.Fatalf("Drop All Stashes… left stashes: %q", out)
	}

	// Push Tags and Delete Remote Tag… via Tags submenu.
	git("tag", "v2.0.0")
	click(t, tt, loc.GitMoreActions())
	chooseMenuItem(t, tt, loc.GitSubmenuTags(), loc.GitPushTags())
	until(t, tt, func() bool { return a.scm.question.Peek() != nil })
	for _, n := range tt.AccessAll() {
		if n.Role == ui.RoleButton && n.Name == loc.GitPushTags() && n.Bounds.Y > 200 && n.Bounds.Y < 560 {
			tt.ClickAt(n.Bounds.Center())
			break
		}
	}
	gitIdle(t, a, tt)
	if got := git("-C", originBare, "tag", "--list", "v2.0.0"); got != "v2.0.0" {
		t.Fatalf("Push Tags did not push v2.0.0: %q", got)
	}

	click(t, tt, loc.GitMoreActions())
	chooseMenuItem(t, tt, loc.GitSubmenuTags(), loc.GitDeleteRemoteTag())
	until(t, tt, func() bool { return a.picker.Peek() != nil && tt.HasExactText("origin") })
	click(t, tt, "origin")
	until(t, tt, func() bool { return a.picker.Peek() != nil && tt.HasExactText("v2.0.0") })
	click(t, tt, "v2.0.0")
	until(t, tt, func() bool { return a.scm.question.Peek() != nil })
	click(t, tt, loc.Delete())
	gitIdle(t, a, tt)
	if got := git("-C", originBare, "tag", "--list", "v2.0.0"); got != "" {
		t.Fatalf("Delete Remote Tag… did not delete v2.0.0: %q", got)
	}

	// Delete Remote Branch… via Branch submenu.
	git("switch", "-c", "to-delete")
	git("push", "-u", "origin", "to-delete")
	git("switch", "main")
	refreshSourceControl(tt)
	until(t, tt, func() bool { return a.git.Peek() != nil && a.git.Peek().Branch == "main" })
	click(t, tt, loc.GitMoreActions())
	chooseMenuItem(t, tt, loc.GitSubmenuBranch(), loc.GitDeleteRemoteBranch())
	until(t, tt, func() bool { return a.picker.Peek() != nil && tt.HasExactText("origin/to-delete") })
	click(t, tt, "origin/to-delete")
	until(t, tt, func() bool { return a.scm.question.Peek() != nil })
	click(t, tt, loc.Delete())
	gitIdle(t, a, tt)
	if got := git("-C", originBare, "branch", "--list", "to-delete"); got != "" {
		t.Fatalf("Delete Remote Branch… did not delete to-delete: %q", got)
	}

	if len(tt.Untracked()) != 0 || len(tt.StaticEffects()) != 0 {
		t.Fatalf("reactivity: %v %v", tt.Untracked(), tt.StaticEffects())
	}
}
