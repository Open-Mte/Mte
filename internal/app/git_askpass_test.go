package app

import (
	"net/http"
	"net/http/cgi"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/egoist/mygo/ui"

	"mte/internal/gitview"
	"mte/internal/loc"
	"mte/internal/settings"
)

func TestMain(m *testing.M) {
	if gitview.RunAskpass(os.Args[1:]) {
		return
	}
	os.Exit(m.Run())
}

func TestGitAskpassDialogs(t *testing.T) {
	root, _ := gitWorkspace(t)
	a := newApp(root)
	var c *ui.Context
	tt := ui.NewTester(func() {
		c = ui.Current()
		a.view()
	}, 1050, 680)
	t.Cleanup(tt.Close)
	tt.Key(ui.Cmd|ui.Shift, ui.KeyG)
	until(t, tt, func() bool { return tt.HasText("提交消息") })

	// 1. SSH passphrase prompt (Enter submits secret).
	done := make(chan gitAskpassReply, 1)
	go func() {
		v, ok := a.promptGitAskpass(c, t.Context(), gitview.ParseAskpassPrompt("Enter passphrase for key '/Users/demo/.ssh/id_ed25519': "))
		done <- gitAskpassReply{value: v, ok: ok}
	}()
	until(t, tt, func() bool { return a.scm.askpass.Peek() != nil })
	if !tt.HasText("/Users/demo/.ssh/id_ed25519") {
		t.Fatalf("missing key path in passphrase dialog: %q", tt.Texts())
	}
	tt.Type("my-passphrase")
	tt.Key(0, ui.KeyEnter)
	res := <-done
	if !res.ok || res.value != "my-passphrase" {
		t.Fatalf("passphrase submit: %+v", res)
	}
	until(t, tt, func() bool { return a.scm.askpass.Peek() == nil })

	// 2. Escape cancels prompt cleanly.
	go func() {
		v, ok := a.promptGitAskpass(c, t.Context(), gitview.ParseAskpassPrompt("Username for 'https://github.com': "))
		done <- gitAskpassReply{value: v, ok: ok}
	}()
	until(t, tt, func() bool { return a.scm.askpass.Peek() != nil })
	tt.Key(0, ui.KeyEscape)
	res = <-done
	if res.ok || res.value != "" {
		t.Fatalf("escape should cancel: %+v", res)
	}
	until(t, tt, func() bool { return a.scm.askpass.Peek() == nil })

	// 3. SSH host authenticity confirmation (Down + Enter selects "no").
	hostPrompt := "The authenticity of host 'github.com (20.200.245.247)' can't be established.\nED25519 key fingerprint is SHA256:abc123.\nAre you sure you want to continue connecting (yes/no/[fingerprint])? "
	go func() {
		v, ok := a.promptGitAskpass(c, t.Context(), gitview.ParseAskpassPrompt(hostPrompt))
		done <- gitAskpassReply{value: v, ok: ok}
	}()
	until(t, tt, func() bool { return a.scm.askpass.Peek() != nil })
	if !tt.HasText("SHA256:abc123") || !tt.HasExactText(loc.GitYes()) || !tt.HasExactText(loc.GitNo()) {
		t.Fatalf("missing host confirm details: %q", tt.Texts())
	}
	tt.Key(0, ui.KeyDown)
	tt.Key(0, ui.KeyEnter)
	res = <-done
	if !res.ok || res.value != "no" {
		t.Fatalf("host confirm down+enter: %+v", res)
	}
	until(t, tt, func() bool { return a.scm.askpass.Peek() == nil })

	// 4. SSH host authenticity confirmation (Enter selects default "yes").
	go func() {
		v, ok := a.promptGitAskpass(c, t.Context(), gitview.ParseAskpassPrompt(hostPrompt))
		done <- gitAskpassReply{value: v, ok: ok}
	}()
	until(t, tt, func() bool { return a.scm.askpass.Peek() != nil })
	tt.Key(0, ui.KeyEnter)
	res = <-done
	if !res.ok || res.value != "yes" {
		t.Fatalf("host confirm enter: %+v", res)
	}
	until(t, tt, func() bool { return a.scm.askpass.Peek() == nil })

	if issues := tt.Untracked(); len(issues) > 0 {
		t.Fatal(issues)
	}
	if issues := tt.StaticEffects(); len(issues) > 0 {
		t.Fatal(issues)
	}
}

func TestGitSyncHTTPAskpassEndToEnd(t *testing.T) {
	root, git := gitWorkspace(t)
	base := t.TempDir()
	bare := filepath.Join(base, "repo.git")
	git("init", "--bare", "-b", "main", bare)
	git("-C", bare, "config", "http.receivepack", "true")
	git("push", bare, "main:main")

	gitPath, err := exec.LookPath("git")
	if err != nil {
		t.Fatal(err)
	}
	backend := &cgi.Handler{
		Path: gitPath, Dir: base, Args: []string{"http-backend"},
		Env: []string{"GIT_PROJECT_ROOT=" + filepath.ToSlash(base), "GIT_HTTP_EXPORT_ALL=1", "GIT_CONFIG_GLOBAL=" + os.DevNull, "GIT_CONFIG_NOSYSTEM=1"},
	}
	var authRequests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		user, pass, ok := r.BasicAuth()
		if !ok || user != "alice" || pass != "s3cr3t" {
			authRequests.Add(1)
			w.Header().Set("WWW-Authenticate", `Basic realm="MTE Sync"`)
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		backend.ServeHTTP(w, r)
	}))
	defer server.Close()
	t.Setenv("no_proxy", "127.0.0.1")

	git("remote", "add", "origin", server.URL+"/repo.git")
	git("fetch", bare, "main:refs/remotes/origin/main")
	git("branch", "--set-upstream-to=origin/main", "main")
	write(t, root, "readme.md", "synced\n")
	git("add", "readme.md")
	git("commit", "-m", "sync commit")

	a, tt := sourceApp(t, root)
	until(t, tt, func() bool { return a.git.Peek() != nil && a.git.Peek().Ahead == 1 })
	click(t, tt, loc.GitSyncChanges())
	click(t, tt, loc.GitOk())

	// Pull prompts once for username and once for password; Push reuses them via syncWithCachedAskpass.
	until(t, tt, func() bool {
		p := a.scm.askpass.Peek()
		return p != nil && p.req.Kind == gitview.AskpassText
	})
	tt.Type("alice")
	tt.Key(0, ui.KeyEnter)

	until(t, tt, func() bool {
		p := a.scm.askpass.Peek()
		return p != nil && p.req.Kind == gitview.AskpassSecret
	})
	tt.Type("s3cr3t")
	tt.Key(0, ui.KeyEnter)

	gitIdle(t, a, tt)
	if a.git.Peek() == nil || a.git.Peek().Ahead != 0 {
		t.Fatalf("sync did not push commit: %+v, UI: %q", a.git.Peek(), tt.Texts())
	}
	if got := git("-C", bare, "log", "-1", "--format=%s"); got != "sync commit" {
		t.Fatalf("remote head = %q", got)
	}
	if authRequests.Load() < 2 {
		t.Fatalf("expected HTTP auth challenges during pull and push, got %d", authRequests.Load())
	}
	if a.scm.askpass.Peek() != nil {
		t.Fatal("askpass dialog still open after sync")
	}
}

func TestGitIntegratedAskPassSetting(t *testing.T) {
	root := t.TempDir()
	store := settings.Store{Dir: t.TempDir()}
	a, tt, _ := preferenceApp(t, root, store)
	if a.pref(gitIntegratedAskPass) != "true" {
		t.Fatalf("default git.useIntegratedAskPass = %q", a.pref(gitIntegratedAskPass))
	}
	click(t, tt, "管理")
	click(t, tt, "应用设置")
	tt.Type("askpass")
	if !tt.HasExactText(loc.GitIntegratedAskPass()) {
		t.Fatalf("setting not found in search: %q", tt.Texts())
	}
	click(t, tt, loc.GitIntegratedAskPass())
	if a.pref(gitIntegratedAskPass) != "false" {
		t.Fatalf("toggling setting failed: %q", a.pref(gitIntegratedAskPass))
	}
	if !strings.Contains(loc.GitIntegratedAskPassDescription(), "SSH") {
		t.Fatalf("unexpected description: %q", loc.GitIntegratedAskPassDescription())
	}
}
