package app

import (
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"

	"mte/internal/loc"
)

func TestStatusBarGitFollowsActiveEditorRepo(t *testing.T) {
	_, git := gitWorkspace(t)
	root := t.TempDir()
	alpha := filepath.Join(root, "alpha")
	beta := filepath.Join(root, "beta")
	initTestChildRepo(t, git, alpha, "branch-alpha")
	initTestChildRepo(t, git, beta, "branch-beta")
	write(t, alpha, "alpha.md", "alpha file\n")
	write(t, beta, "beta.md", "beta file\n")
	git("-C", alpha, "add", "alpha.md")
	git("-C", alpha, "-c", "user.name=MTE Test", "-c", "user.email=test@example.invalid", "commit", "-m", "add alpha.md")
	git("-C", beta, "add", "beta.md")
	git("-C", beta, "-c", "user.name=MTE Test", "-c", "user.email=test@example.invalid", "commit", "-m", "add beta.md")
	git("-C", beta, "branch", "beta-alt")

	a, tt := testApp(t, root)
	tt.Resize(1200, 800)

	// Without ever opening Source Control, multi-repo discovery runs on startup,
	// populating a.scm.repos and initial Git status / status bar automatically.
	until(t, tt, func() bool {
		return len(a.scm.repos.Peek()) == 2 && a.git.Peek() != nil && tt.HasExactText("branch-alpha*")
	})

	// Still on Explorer (never opened Source Control), opening a file inside "beta"
	// immediately switches the status bar to beta's repository name and branch.
	until(t, tt, func() bool { return tt.HasExactText("beta") })
	click(t, tt, "beta")
	until(t, tt, func() bool { return tt.HasExactText("beta.md") })
	click(t, tt, "beta.md")
	until(t, tt, func() bool {
		repo, g := a.statusBarGitPeek()
		return g != nil && sameGitTestPath(repo, beta) && g.Branch == "branch-beta" &&
			tt.HasExactText("branch-beta*")
	})

	// Open Source Control (alpha was auto-selected at startup). Because "beta/beta.md" is
	// the active editor tab, the status bar keeps showing "beta" until the user explicitly
	// clicks a repository in Source Control.
	click(t, tt, "源代码管理")
	until(t, tt, func() bool {
		return tt.HasExactText("alpha") && tt.HasExactText("beta") && sameGitTestPath(a.gitRoot(), alpha)
	})
	repo, g := a.statusBarGitPeek()
	if g == nil || !sameGitTestPath(repo, beta) || g.Branch != "branch-beta" {
		t.Fatalf("status bar should follow active file repo beta, got repo=%q status=%+v", repo, g)
	}

	// Explicitly clicking "alpha" in Source Control switches the status bar to "alpha"
	// without unmounting/flickering the status bar Git button during the switch.
	click(t, tt, "alpha")
	if !tt.HasExactText(loc.SwitchGitBranch()) {
		t.Fatalf("status bar Git item unmounted/flickered during repo switch: %q", tt.Texts())
	}
	until(t, tt, func() bool {
		r, st := a.statusBarGitPeek()
		return st != nil && sameGitTestPath(r, alpha) && st.Branch == "branch-alpha"
	})

	// Clicking back into the open editor ("beta/beta.md") returns the status bar to "beta".
	tt.ClickAt(a.activeEditor().Bounds().Center())
	until(t, tt, func() bool {
		r, st := a.statusBarGitPeek()
		return st != nil && sameGitTestPath(r, beta) && st.Branch == "branch-beta"
	})

	// Clicking the status bar branch item switches "beta"'s branch, leaving "alpha" untouched.
	git("-C", beta, "checkout", "--", "readme.md")
	tt.SetWindowActive(false)
	tt.SetWindowActive(true)
	until(t, tt, func() bool {
		_, st := a.statusBarGitPeek()
		return st != nil && len(st.Changes) == 0
	})
	click(t, tt, loc.SwitchGitBranch())
	until(t, tt, func() bool { return a.picker.Peek() != nil })
	tt.Type("beta-alt")
	tt.Key(0, ui.KeyEnter)
	gitIdle(t, a, tt)
	if got := git("-C", beta, "branch", "--show-current"); got != "beta-alt" {
		t.Fatalf("status bar branch switch acted on wrong repo: beta branch=%q", got)
	}
	if got := git("-C", alpha, "branch", "--show-current"); got != "branch-alpha" {
		t.Fatalf("switching beta from status bar affected alpha: %q", got)
	}
	until(t, tt, func() bool {
		_, st := a.statusBarGitPeek()
		return st != nil && st.Branch == "beta-alt"
	})

	// Opening a file inside "alpha" switches the status bar to "alpha" (matching SCM).
	tt.Key(ui.Cmd|ui.Shift, ui.KeyE)
	until(t, tt, func() bool { return tt.HasExactText("alpha") })
	click(t, tt, "alpha")
	until(t, tt, func() bool { return tt.HasExactText("alpha.md") })
	click(t, tt, "alpha.md")
	until(t, tt, func() bool {
		r, st := a.statusBarGitPeek()
		return st != nil && sameGitTestPath(r, alpha) && st.Branch == "branch-alpha"
	})
	if len(tt.Untracked()) != 0 || len(tt.StaticEffects()) != 0 {
		t.Fatalf("reactivity: %v %v", tt.Untracked(), tt.StaticEffects())
	}
}
