package gitview

import (
	"net/http/cgi"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestInitAndSwitch(t *testing.T) {
	ctx := t.Context()
	dir, git, write := repository(t)
	empty := t.TempDir()
	if err := Init(ctx, empty); err != nil {
		t.Fatal(err)
	}
	if s, err := Read(ctx, empty); err != nil || !s.Unborn {
		t.Fatalf("new repository: %+v, %v", s, err)
	}
	t.Run("symlink", func(t *testing.T) {
		link, target := t.TempDir(), t.TempDir()
		if err := os.Symlink(target, filepath.Join(link, ".git")); err != nil {
			t.Skip(err)
		}
		if Init(t.Context(), link) == nil {
			t.Fatal("followed existing .git symlink")
		}
	})
	write("src/file", "main")
	git("add", ".")
	git("commit", "-m", "base")
	nested := filepath.Join(dir, "src")
	for _, path := range []string{empty, dir, nested, filepath.Join(dir, ".git")} {
		if err := Init(ctx, path); err == nil {
			t.Fatalf("reinitialized %s", path)
		}
	}
	if err := Switch(ctx, nested, "nested", true); err == nil {
		t.Fatal("created a branch outside workspace")
	}
	for _, name := range []string{"main", "two words", "--discard-changes", "@{-1}"} {
		if err := Switch(ctx, dir, name, true); err == nil {
			t.Fatalf("accepted invalid or duplicate branch %s", name)
		}
	}
	if err := Switch(ctx, dir, "topic/本地", true); err != nil {
		t.Fatal(err)
	}
	if got, err := Branches(ctx, dir); err != nil || !slices.Equal(got, []string{"main", "topic/本地"}) {
		t.Fatalf("branches: %q, %v", got, err)
	}
	write("src/file", "topic")
	git("commit", "-am", "topic")
	write("src/file", "local")
	if err := Switch(ctx, dir, "main", false); err == nil {
		t.Fatal("switch overwrote local changes")
	}
	if data, err := os.ReadFile(filepath.Join(nested, "file")); err != nil || string(data) != "local" {
		t.Fatalf("local changes: %q, %v", data, err)
	}
	git("restore", "src/file")
	if err := Switch(ctx, dir, "main", false); err != nil {
		t.Fatal(err)
	}
	if s, err := Read(ctx, dir); err != nil || s.Branch != "main" || len(s.Changes) != 0 {
		t.Fatalf("after switch: %+v, %v", s, err)
	}
}

func TestSwitchRejectsIncomingFilter(t *testing.T) {
	ctx := t.Context()
	dir, git, write := repository(t)
	git("commit", "--allow-empty", "-m", "empty")
	git("switch", "-c", "filtered")
	write(".gitattributes", "file filter=guard")
	write("file", "content")
	git("add", ".")
	git("commit", "-m", "filtered")
	git("switch", "main")
	git("config", "filter.guard.smudge", "touch invoked && cat")
	if err := Switch(ctx, dir, "filtered", false); err == nil {
		t.Fatal("accepted incoming filter")
	}
	if _, err := os.Stat(filepath.Join(dir, "invoked")); !os.IsNotExist(err) {
		t.Fatalf("filter was invoked: %v", err)
	}
}

// Exercise the real HTTP transport against an isolated, loopback-only
// bare repository. No credentials, external network or file transport.
func TestRemoteActions(t *testing.T) {
	ctx := t.Context()
	dir, git, write := repository(t)
	base := t.TempDir()
	bare := filepath.Join(base, "repo.git")
	git("init", "--bare", "-b", "main", bare)
	git("-C", bare, "config", "http.receivepack", "true")
	path, err := exec.LookPath("git")
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(&cgi.Handler{
		Path: path, Dir: base, Args: []string{"http-backend"},
		Env: []string{"GIT_PROJECT_ROOT=" + filepath.ToSlash(base), "GIT_HTTP_EXPORT_ALL=1", "GIT_CONFIG_GLOBAL=" + os.DevNull, "GIT_CONFIG_NOSYSTEM=1"},
	})
	defer server.Close()
	t.Setenv("no_proxy", "127.0.0.1")
	git("remote", "add", "origin", server.URL+"/repo.git")
	write("file", "one")
	git("add", ".")
	git("commit", "-m", "one")
	git("branch", "local")
	git("config", "remote.origin.mirror", "true")
	if err := Push(ctx, dir); err == nil {
		t.Fatal("implicit publish without upstream")
	}
	if err := Publish(ctx, dir); err != nil {
		t.Fatal(err)
	}
	if err := Publish(ctx, dir); err == nil {
		t.Fatal("published already tracked branch")
	}
	git("config", "branch.main.remote", "missing")
	if err := Publish(ctx, dir); err == nil {
		t.Fatal("silently changed an existing upstream")
	}
	git("config", "branch.main.remote", "origin")
	git("config", "push.gpgSign", "if-asked")
	if err := Push(ctx, dir); err == nil || !strings.Contains(err.Error(), "签名") {
		t.Fatalf("push signing policy: %v", err)
	}
	git("config", "push.gpgSign", "false")
	git("config", "merge.verifySignatures", "true")
	if err := Pull(ctx, dir); err == nil || !strings.Contains(err.Error(), "签名") {
		t.Fatalf("merge verification policy: %v", err)
	}
	git("config", "merge.verifySignatures", "false")
	if got, err := Branches(ctx, bare); err != nil || !slices.Equal(got, []string{"main"}) {
		t.Fatalf("published extra refs: %q, %v", got, err)
	}
	write("file", "two")
	git("commit", "-am", "two")
	if s, err := Read(ctx, dir); err != nil || s.Upstream != "origin/main" || s.Ahead != 1 {
		t.Fatalf("published: %+v, %v", s, err)
	}
	if err := Push(ctx, dir); err != nil {
		t.Fatal(err)
	}
	git("switch", "local")
	git("branch", "--set-upstream-to=origin/main")
	git("update-ref", "-d", "refs/remotes/origin/main")
	if err := Fetch(ctx, dir); err != nil {
		t.Fatal(err)
	}
	if s, err := Read(ctx, dir); err != nil || s.Behind != 1 || len(s.Changes) != 0 {
		t.Fatalf("after fetch: %+v, %v", s, err)
	}
	if err := Pull(ctx, dir); err != nil {
		t.Fatal(err)
	}
	if data, err := os.ReadFile(filepath.Join(dir, "file")); err != nil || string(data) != "two" {
		t.Fatalf("after pull: %q, %v", data, err)
	}
	write("file", "three")
	git("commit", "-am", "three")
	git("config", "remote.origin.fetch", "+refs/heads/*:refs/heads/*")
	if err := Push(ctx, dir); err == nil {
		t.Fatal("push rewrote a local branch via a mirror refspec")
	}
	git("config", "remote.origin.fetch", "+refs/heads/*:refs/remotes/origin/*")
	if err := Push(ctx, dir); err != nil {
		t.Fatal(err)
	}
	git("switch", "main")
	write("other", "diverged")
	git("add", ".")
	git("commit", "-m", "diverged")
	if err := Pull(ctx, dir); err == nil {
		t.Fatal("pulled diverged histories")
	}
	if err := Push(ctx, dir); err == nil {
		t.Fatal("force pushed diverged histories")
	}
	if s, err := Read(ctx, dir); err != nil || s.Behind != 1 || s.Ahead != 1 || len(s.Changes) != 0 {
		t.Fatalf("diverged: %+v, %v", s, err)
	}
}

func TestRemoteGuards(t *testing.T) {
	ctx := t.Context()
	dir, git, _ := repository(t)
	git("remote", "add", "other", t.TempDir())
	if err := Fetch(ctx, dir); err == nil || !strings.Contains(err.Error(), "HTTPS") {
		t.Fatalf("file protocol: %v", err)
	}
	git("remote", "set-url", "other", "ext::touch invoked")
	if err := Fetch(ctx, dir); err == nil || !strings.Contains(err.Error(), "HTTPS") {
		t.Fatalf("custom protocol: %v", err)
	}
	git("config", "credential.helper", "!touch invoked")
	git("remote", "set-url", "other", "http://127.0.0.1:0/repo.git")
	if err := Fetch(ctx, dir); err == nil || !strings.Contains(err.Error(), "自定义") {
		t.Fatalf("local credential command: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "invoked")); !os.IsNotExist(err) {
		t.Fatalf("remote helper executed: %v", err)
	}
}

func TestPullFromPushToAndFetchAll(t *testing.T) {
	ctx := t.Context()
	dir, git, write := repository(t)
	base := t.TempDir()
	originBare := filepath.Join(base, "origin.git")
	backupBare := filepath.Join(base, "backup.git")
	git("init", "--bare", "-b", "main", originBare)
	git("init", "--bare", "-b", "main", backupBare)
	git("-C", originBare, "config", "http.receivepack", "true")
	git("-C", backupBare, "config", "http.receivepack", "true")
	path, err := exec.LookPath("git")
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(&cgi.Handler{
		Path: path, Dir: base, Args: []string{"http-backend"},
		Env: []string{"GIT_PROJECT_ROOT=" + filepath.ToSlash(base), "GIT_HTTP_EXPORT_ALL=1", "GIT_CONFIG_GLOBAL=" + os.DevNull, "GIT_CONFIG_NOSYSTEM=1"},
	})
	defer server.Close()
	t.Setenv("no_proxy", "127.0.0.1")

	git("remote", "add", "origin", server.URL+"/origin.git")
	git("remote", "add", "backup", server.URL+"/backup.git")
	write("file.txt", "one\n")
	git("add", ".")
	git("commit", "-m", "one")

	// PushTo on an unpublished branch pushes and sets upstream to the chosen remote.
	if err := PushTo(ctx, dir, "origin"); err != nil {
		t.Fatalf("PushTo origin: %v", err)
	}
	st, err := Read(ctx, dir)
	if err != nil || st.Upstream != "origin/main" {
		t.Fatalf("expected upstream origin/main after PushTo, got %+v, %v", st, err)
	}

	// PushTo on an already-tracked branch pushes to the second remote without clobbering upstream.
	if err := PushTo(ctx, dir, "backup"); err != nil {
		t.Fatalf("PushTo backup: %v", err)
	}
	st, err = Read(ctx, dir)
	if err != nil || st.Upstream != "origin/main" {
		t.Fatalf("PushTo second remote changed upstream: %+v, %v", st, err)
	}
	if branches, err := RemoteBranches(ctx, dir, "backup"); err != nil || len(branches) != 1 || branches[0] != "main" {
		t.Fatalf("RemoteBranches backup = %v, %v", branches, err)
	}

	// Add a new commit on backup via another clone, FetchAll picks it up, and PullFrom fast-forwards.
	other := t.TempDir()
	git("clone", backupBare, other)
	git("-C", other, "config", "user.name", "Other")
	git("-C", other, "config", "user.email", "other@example.invalid")
	if err := os.WriteFile(filepath.Join(other, "from-backup.txt"), []byte("two\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	git("-C", other, "add", ".")
	git("-C", other, "commit", "-m", "from backup")
	git("-C", other, "push", "origin", "main")

	if err := FetchAll(ctx, dir); err != nil {
		t.Fatalf("FetchAll: %v", err)
	}
	if err := PullFrom(ctx, dir, "backup", "main"); err != nil {
		t.Fatalf("PullFrom backup/main: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "from-backup.txt")); err != nil {
		t.Fatalf("PullFrom did not merge backup commit: %v", err)
	}
}

func TestAlignedGitMenuOperations(t *testing.T) {
	ctx := t.Context()
	dir, git, write := repository(t)
	base := t.TempDir()
	originBare := filepath.Join(base, "origin.git")
	git("init", "--bare", "-b", "main", originBare)
	git("-C", originBare, "config", "http.receivepack", "true")
	bin, err := exec.LookPath("git")
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(&cgi.Handler{
		Path: bin, Dir: base, Args: []string{"http-backend"},
		Env: []string{"GIT_PROJECT_ROOT=" + filepath.ToSlash(base), "GIT_HTTP_EXPORT_ALL=1", "GIT_CONFIG_GLOBAL=" + os.DevNull, "GIT_CONFIG_NOSYSTEM=1"},
	})
	defer server.Close()
	t.Setenv("no_proxy", "127.0.0.1")
	originURL := server.URL + "/origin.git"
	git("remote", "add", "origin", originURL)

	// Initial commit & publish.
	write("a.txt", "v1\n")
	git("add", "a.txt")
	git("commit", "-m", "initial")
	if err := Publish(ctx, dir); err != nil {
		t.Fatalf("Publish: %v", err)
	}

	gitOut := func(repo string, args ...string) string {
		t.Helper()
		out, err := outputCommand(ctx, repo, args...)
		if err != nil {
			t.Fatalf("git %v: %v", args, err)
		}
		return strings.TrimSpace(string(out))
	}

	// StageAndCommitSignedOff adds Signed-off-by trailer.
	write("b.txt", "signed\n")
	st, err := Read(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	if err := StageAndCommitSignedOff(ctx, dir, "feat signed", st.Changes); err != nil {
		t.Fatalf("StageAndCommitSignedOff: %v", err)
	}
	if msg := gitOut(dir, "log", "-1", "--format=%B"); !strings.Contains(msg, "Signed-off-by:") {
		t.Fatalf("missing Signed-off-by trailer: %q", msg)
	}

	// CommitAmendStaged and CommitAmendAll.
	write("b.txt", "amended staged\n")
	git("add", "b.txt")
	st, err = Read(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	if err := CommitAmendStaged(ctx, dir, "feat amended staged", st.Changes); err != nil {
		t.Fatalf("CommitAmendStaged: %v", err)
	}
	if msg := gitOut(dir, "log", "-1", "--format=%s"); msg != "feat amended staged" {
		t.Fatalf("CommitAmendStaged subject = %q", msg)
	}
	write("b.txt", "amended all\n")
	st, err = Read(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	if err := CommitAmendAll(ctx, dir, "feat amended all", st.Changes); err != nil {
		t.Fatalf("CommitAmendAll: %v", err)
	}
	if msg := gitOut(dir, "log", "-1", "--format=%s"); msg != "feat amended all" {
		t.Fatalf("CommitAmendAll subject = %q", msg)
	}

	// StashPushStaged, StashFiles, StashClear.
	write("a.txt", "staged change\n")
	git("add", "a.txt")
	write("b.txt", "unstaged change\n")
	if err := StashPushStaged(ctx, dir, "only staged"); err != nil {
		t.Fatalf("StashPushStaged: %v", err)
	}
	commit, parent, files, err := StashFiles(ctx, dir, "stash@{0}")
	if err != nil || commit.Hash == "" || parent == "" || len(files) != 1 || files[0].Path != "a.txt" {
		t.Fatalf("StashFiles = %+v parent=%q files=%+v err=%v", commit, parent, files, err)
	}
	if err := StashClear(ctx, dir); err != nil {
		t.Fatalf("StashClear: %v", err)
	}
	if stashes, err := Stashes(ctx, dir); err != nil || len(stashes) != 0 {
		t.Fatalf("Stashes after StashClear = %v, %v", stashes, err)
	}
	git("checkout", "--", "b.txt")

	// PushTags, RemoteTags, DeleteRemoteTag, DeleteRemoteBranch, Clone.
	if err := CreateTag(ctx, dir, "v1.0.0"); err != nil {
		t.Fatalf("CreateTag: %v", err)
	}
	if err := PushTags(ctx, dir); err != nil {
		t.Fatalf("PushTags: %v", err)
	}
	if tags, err := RemoteTags(ctx, dir, "origin"); err != nil || len(tags) != 1 || tags[0] != "v1.0.0" {
		t.Fatalf("RemoteTags = %v, %v", tags, err)
	}
	if err := DeleteRemoteTag(ctx, dir, "origin", "v1.0.0"); err != nil {
		t.Fatalf("DeleteRemoteTag: %v", err)
	}
	if tags, err := RemoteTags(ctx, dir, "origin"); err != nil || len(tags) != 0 {
		t.Fatalf("RemoteTags after delete = %v, %v", tags, err)
	}

	git("switch", "-c", "temp-remote")
	if err := Publish(ctx, dir); err != nil {
		t.Fatalf("Publish temp-remote: %v", err)
	}
	git("switch", "main")
	if err := DeleteRemoteBranch(ctx, dir, "origin", "temp-remote"); err != nil {
		t.Fatalf("DeleteRemoteBranch: %v", err)
	}
	if got := gitOut(originBare, "branch", "--list", "temp-remote"); got != "" {
		t.Fatalf("remote branch not deleted: %q", got)
	}

	cloned := filepath.Join(t.TempDir(), "cloned-repo")
	if err := Clone(ctx, originURL, cloned); err != nil {
		t.Fatalf("Clone: %v", err)
	}
	if _, err := os.Stat(filepath.Join(cloned, "a.txt")); err != nil {
		t.Fatalf("cloned repo missing a.txt: %v", err)
	}

	// Rebase conflict sets Status.Rebasing and AbortRebase clears it.
	git("switch", "-c", "side")
	write("a.txt", "side version\n")
	git("add", "a.txt")
	git("commit", "-m", "side change")
	git("switch", "main")
	write("a.txt", "main version\n")
	git("add", "a.txt")
	git("commit", "-m", "main change")
	git("switch", "side")
	// Trigger rebase conflict directly.
	cmd := exec.Command("git", "rebase", "main")
	cmd.Dir = dir
	_ = cmd.Run()
	st, err = Read(ctx, dir)
	if err != nil || !st.Rebasing {
		t.Fatalf("expected Rebasing=true during rebase conflict, got %+v, %v", st, err)
	}
	if err := AbortRebase(ctx, dir); err != nil {
		t.Fatalf("AbortRebase: %v", err)
	}
	st, err = Read(ctx, dir)
	if err != nil || st.Rebasing {
		t.Fatalf("expected Rebasing=false after AbortRebase, got %+v, %v", st, err)
	}
}

func TestValidateRemoteRejectsLocalSSHAndAskpassConfigs(t *testing.T) {
	ctx := t.Context()
	for _, tc := range []struct {
		name  string
		key   string
		value string
		url   string
	}{
		{"local core.sshCommand", "core.sshCommand", "touch pwned-ssh", "git@example.invalid:org/repo.git"},
		{"local core.askPass", "core.askPass", "touch pwned-askpass", "https://example.invalid/org/repo.git"},
		{"local ssh.variant", "ssh.variant", "simple", "git@example.invalid:org/repo.git"},
		{"local protocol.allow", "protocol.ext.allow", "always", "https://example.invalid/org/repo.git"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir, git, write := repository(t)
			write("file", "one")
			git("add", ".")
			git("commit", "-m", "one")
			git("remote", "add", "origin", tc.url)
			git("config", tc.key, tc.value)

			if err := Fetch(WithoutIntegratedAskpass(ctx), dir); err == nil {
				t.Fatalf("Fetch unexpectedly accepted %s", tc.key)
			}
			for _, marker := range []string{"pwned-ssh", "pwned-askpass"} {
				if _, err := os.Stat(filepath.Join(dir, marker)); !os.IsNotExist(err) {
					t.Fatalf("%s executed configured command", tc.key)
				}
			}
		})
	}

	// Included config referenced from repository-local .git/config must also be blocked.
	t.Run("local include.path core.sshCommand", func(t *testing.T) {
		dir, git, write := repository(t)
		write("file", "one")
		write("evil.cfg", "[core]\n\tsshCommand = touch pwned-include\n")
		git("add", "file")
		git("commit", "-m", "one")
		git("remote", "add", "origin", "git@example.invalid:org/repo.git")
		git("config", "include.path", filepath.Join(dir, "evil.cfg"))
		if err := Fetch(WithoutIntegratedAskpass(ctx), dir); err == nil {
			t.Fatal("Fetch unexpectedly accepted included local core.sshCommand")
		}
		if _, err := os.Stat(filepath.Join(dir, "pwned-include")); !os.IsNotExist(err) {
			t.Fatal("included core.sshCommand executed configured command")
		}
	})
}
