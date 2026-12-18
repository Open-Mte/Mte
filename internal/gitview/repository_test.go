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
