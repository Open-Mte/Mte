package app

import (
	"net/http/cgi"
	"net/http/httptest"
	"os"
	"os/exec"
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

func testHTTPRemote(t *testing.T, git func(...string) string) (bare, url string) {
	t.Helper()
	base := t.TempDir()
	bare = filepath.Join(base, "repo.git")
	git("init", "--bare", "-b", "main", bare)
	git("-C", bare, "config", "http.receivepack", "true")
	bin, err := exec.LookPath("git")
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(&cgi.Handler{
		Path: bin, Dir: base, Args: []string{"http-backend"},
		Env: []string{"GIT_PROJECT_ROOT=" + filepath.ToSlash(base), "GIT_HTTP_EXPORT_ALL=1", "GIT_CONFIG_GLOBAL=" + os.DevNull, "GIT_CONFIG_NOSYSTEM=1"},
	})
	t.Cleanup(server.Close)
	t.Setenv("no_proxy", "127.0.0.1")
	return bare, server.URL + "/repo.git"
}

func confirmPublishDialog(t *testing.T, tt *ui.Tester) {
	t.Helper()
	for _, n := range tt.AccessAll() {
		if n.Role == ui.RoleButton && n.Name == loc.GitPublishBranch() && n.Bounds.Y > 200 && n.Bounds.Y < 560 {
			tt.ClickAt(n.Bounds.Center())
			return
		}
	}
	t.Fatalf("missing confirm publish button in dialog: %q", tt.Texts())
}

func TestStatusBarPublishUnpublishedBranch(t *testing.T) {
	root, git := gitWorkspace(t)
	remote, remoteURL := testHTTPRemote(t, git)
	git("remote", "add", "origin", remoteURL)
	git("switch", "-c", "feature")
	// Keep working tree dirty so the Changes primary button stays "提交" rather than "发布分支".
	write(t, root, "dirty.txt", "work in progress\n")

	a, tt := testApp(t, root)
	tt.Resize(1000, 620)
	// Stay on Explorer so only the status bar renders the Publish Branch button.
	until(t, tt, func() bool {
		return a.git.Peek() != nil && a.git.Peek().Branch == "feature" && a.git.Peek().Upstream == "" &&
			tt.HasExactText(loc.SwitchGitBranch()) && tt.HasExactText(loc.GitPublishBranch())
	})

	// Clicking the status bar branch button still opens the branch picker.
	click(t, tt, loc.SwitchGitBranch())
	until(t, tt, func() bool { return a.picker.Peek() != nil })
	tt.Key(0, ui.KeyEscape)

	// Clicking the status bar publish button prompts and pushes the branch to remote.
	click(t, tt, loc.GitPublishBranch())
	until(t, tt, func() bool {
		q := a.scm.question.Peek()
		return q != nil && q.title == loc.GitPublishQuestion("feature")
	})
	confirmPublishDialog(t, tt)
	gitIdle(t, a, tt)
	until(t, tt, func() bool {
		return a.git.Peek() != nil && a.git.Peek().Upstream == "origin/feature" &&
			tt.HasExactText(loc.GitSyncChanges()) && !tt.HasExactText(loc.GitPublishBranch())
	})
	if got := git("-C", remote, "rev-parse", "--verify", "refs/heads/feature"); got == "" {
		t.Fatal("remote branch refs/heads/feature was not created")
	}
	if len(tt.Untracked()) != 0 || len(tt.StaticEffects()) != 0 {
		t.Fatalf("reactivity: %v %v", tt.Untracked(), tt.StaticEffects())
	}
}

func TestRepositoryRowPublishUnpublishedBranch(t *testing.T) {
	root, git := gitWorkspace(t)
	remote, remoteURL := testHTTPRemote(t, git)
	git("remote", "add", "origin", remoteURL)
	git("switch", "-c", "topic")
	write(t, root, "dirty.txt", "pending\n")

	a, tt := sourceApp(t, root)
	tt.Resize(1000, 620)
	until(t, tt, func() bool {
		return a.git.Peek() != nil && a.git.Peek().Branch == "topic" && a.git.Peek().Upstream == "" &&
			tt.HasExactText("提交") && tt.HasExactText(loc.GitPublishBranch())
	})

	// Find the repository row's publish button (top area of the sidebar, above Y=200).
	pubRect, ok := tt.Find(loc.GitPublishBranch())
	if !ok || pubRect.Y >= 200 {
		t.Fatalf("expected repository row publish button near top of sidebar, got ok=%v rect=%v", ok, pubRect)
	}
	tt.ClickAt(pubRect.Center())
	until(t, tt, func() bool {
		q := a.scm.question.Peek()
		return q != nil && q.title == loc.GitPublishQuestion("topic")
	})
	confirmPublishDialog(t, tt)
	gitIdle(t, a, tt)
	until(t, tt, func() bool {
		return a.git.Peek() != nil && a.git.Peek().Upstream == "origin/topic" &&
			tt.HasExactText(loc.GitSyncChanges()) && !tt.HasExactText(loc.GitPublishBranch())
	})
	if got := git("-C", remote, "rev-parse", "--verify", "refs/heads/topic"); got == "" {
		t.Fatal("remote branch refs/heads/topic was not created")
	}

	// Detached HEAD should not show a publish button in either the repository row or status bar.
	git("checkout", "--detach", "HEAD")
	refreshSourceControl(tt)
	until(t, tt, func() bool { return a.git.Peek() != nil && a.git.Peek().Detached })
	if tt.HasExactText(loc.GitPublishBranch()) {
		t.Fatalf("detached HEAD should not show publish button: %q", tt.Texts())
	}
	if len(tt.Untracked()) != 0 || len(tt.StaticEffects()) != 0 {
		t.Fatalf("reactivity: %v %v", tt.Untracked(), tt.StaticEffects())
	}
}
