package gitview

import (
	"context"
	"net/http"
	"net/http/cgi"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"

	"mte/internal/loc"
)

func TestMain(m *testing.M) {
	if RunAskpass(os.Args[1:]) {
		return
	}
	os.Exit(m.Run())
}

func TestParseAskpassPrompt(t *testing.T) {
	cases := []struct {
		name        string
		raw         string
		kind        AskpassKind
		host        string
		keyPath     string
		fingerprint string
	}{
		{
			name: "https username",
			raw:  "Username for 'https://github.com': ",
			kind: AskpassText,
			host: "https://github.com",
		},
		{
			name: "https password",
			raw:  "Password for 'https://alice@github.com': ",
			kind: AskpassSecret,
			host: "https://alice@github.com",
		},
		{
			name:    "ssh passphrase for key",
			raw:     "Enter passphrase for key '/Users/demo/.ssh/id_ed25519': ",
			kind:    AskpassSecret,
			keyPath: "/Users/demo/.ssh/id_ed25519",
		},
		{
			name:    "ssh passphrase without key word",
			raw:     "Enter passphrase for '/Users/demo/.ssh/id_rsa':",
			kind:    AskpassSecret,
			keyPath: "/Users/demo/.ssh/id_rsa",
		},
		{
			name:        "ssh host authenticity",
			raw:         "The authenticity of host 'github.com (20.200.245.247)' can't be established.\nED25519 key fingerprint is SHA256:+DiY3wvvV6TuJJhbpZisF/zLDA0zPMSvHdkr4UvCOqU.\nAre you sure you want to continue connecting (yes/no/[fingerprint])? ",
			kind:        AskpassConfirm,
			host:        "github.com (20.200.245.247)",
			fingerprint: "SHA256:+DiY3wvvV6TuJJhbpZisF/zLDA0zPMSvHdkr4UvCOqU",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := ParseAskpassPrompt(tc.raw)
			if got.Kind != tc.kind || got.Host != tc.host || got.KeyPath != tc.keyPath || got.Fingerprint != tc.fingerprint {
				t.Fatalf("ParseAskpassPrompt(%q) = %+v", tc.raw, got)
			}
		})
	}
}

func TestRemoteHTTPAskpass(t *testing.T) {
	dir, git, write := repository(t)
	base := t.TempDir()
	bare := filepath.Join(base, "repo.git")
	git("init", "--bare", "-b", "main", bare)
	git("-C", bare, "config", "http.receivepack", "true")
	gitPath, err := exec.LookPath("git")
	if err != nil {
		t.Fatal(err)
	}
	backend := &cgi.Handler{
		Path: gitPath, Dir: base, Args: []string{"http-backend"},
		Env: []string{"GIT_PROJECT_ROOT=" + filepath.ToSlash(base), "GIT_HTTP_EXPORT_ALL=1", "GIT_CONFIG_GLOBAL=" + os.DevNull, "GIT_CONFIG_NOSYSTEM=1"},
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		user, pass, ok := r.BasicAuth()
		if !ok || user != "alice" || pass != "s3cr3t" {
			w.Header().Set("WWW-Authenticate", `Basic realm="MTE Test"`)
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		backend.ServeHTTP(w, r)
	}))
	defer server.Close()
	t.Setenv("no_proxy", "127.0.0.1")

	git("remote", "add", "origin", server.URL+"/repo.git")
	write("file", "one")
	git("add", ".")
	git("commit", "-m", "one")

	// Headless call without askpass fails fast without hanging.
	if err := Publish(t.Context(), dir); err == nil {
		t.Fatal("expected auth failure without askpass")
	}

	// Cancelled askpass returns the dedicated cancellation message.
	cancelCtx := WithAskpass(t.Context(), func(context.Context, AskpassRequest) (string, bool) {
		return "", false
	})
	if err := Publish(cancelCtx, dir); err == nil || err.Error() != loc.GitAuthenticationCancelled() {
		t.Fatalf("cancelled askpass: got %v, want %q", err, loc.GitAuthenticationCancelled())
	}

	// Integrated askpass answers username (text) and password (secret).
	var mu sync.Mutex
	var seen []AskpassRequest
	authCtx := WithAskpass(t.Context(), func(_ context.Context, req AskpassRequest) (string, bool) {
		mu.Lock()
		seen = append(seen, req)
		mu.Unlock()
		if req.Kind == AskpassSecret {
			return "s3cr3t", true
		}
		return "alice", true
	})
	if err := Publish(authCtx, dir); err != nil {
		t.Fatalf("publish with askpass: %v", err)
	}
	if len(seen) < 2 || seen[0].Kind != AskpassText || seen[1].Kind != AskpassSecret {
		t.Fatalf("unexpected askpass prompts: %+v", seen)
	}
	if err := Fetch(authCtx, dir); err != nil {
		t.Fatalf("fetch with askpass: %v", err)
	}
}

func TestRemoteRespectsCoreSSHCommand(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX shell test helper")
	}
	dir, git, write := repository(t)
	base := t.TempDir()
	bare := filepath.Join(base, "repo.git")
	git("init", "--bare", "-b", "main", bare)
	write("file", "ssh-ok")
	git("add", ".")
	git("commit", "-m", "one")
	git("push", bare, "main:main")

	marker := filepath.Join(base, "ssh_env.txt")
	script := filepath.Join(base, "fake-ssh.sh")
	body := `#!/bin/sh
set -eu
printf 'GIT_SSH_COMMAND=%s\nSSH_ASKPASS=%s\nSSH_ASKPASS_REQUIRE=%s\n' "${GIT_SSH_COMMAND:-}" "${SSH_ASKPASS:-}" "${SSH_ASKPASS_REQUIRE:-}" > "$MARKER_FILE"
if [ -n "${SSH_ASKPASS:-}" ] && [ -x "${SSH_ASKPASS}" ]; then
  PASS=$("$SSH_ASKPASS" "Enter passphrase for key '/tmp/id_test': ")
  printf 'PASSPHRASE=%s\n' "$PASS" >> "$MARKER_FILE"
fi
# Git invokes: <ssh> host "git-upload-pack 'repo'"
shift
exec git-upload-pack "$BARE_REPO"
`
	if err := os.WriteFile(script, []byte(body), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("MARKER_FILE", marker)
	t.Setenv("BARE_REPO", bare)
	if old, ok := os.LookupEnv("GIT_SSH_COMMAND"); ok {
		t.Cleanup(func() { _ = os.Setenv("GIT_SSH_COMMAND", old) })
		_ = os.Unsetenv("GIT_SSH_COMMAND")
	}

	git("remote", "add", "origin", "git@example.invalid:org/repo.git")
	globalCfg := filepath.Join(base, "gitconfig")
	t.Setenv("GIT_CONFIG_GLOBAL", globalCfg)
	git("config", "--global", "core.sshCommand", script)

	// 1. Integrated askpass preserves global core.sshCommand and invokes SSH_ASKPASS.
	ctx := WithAskpass(t.Context(), func(_ context.Context, req AskpassRequest) (string, bool) {
		if req.Kind != AskpassSecret || req.KeyPath != "/tmp/id_test" {
			t.Errorf("unexpected ssh askpass request: %+v", req)
		}
		return "unlock-key", true
	})
	if err := Fetch(ctx, dir); err != nil {
		t.Fatalf("fetch with core.sshCommand: %v", err)
	}
	data, err := os.ReadFile(marker)
	if err != nil {
		t.Fatal(err)
	}
	text := string(data)
	if !strings.Contains(text, "GIT_SSH_COMMAND=\n") {
		t.Fatalf("GIT_SSH_COMMAND was unexpectedly overridden: %q", text)
	}
	if !strings.Contains(text, "SSH_ASKPASS_REQUIRE=force\n") || !strings.Contains(text, "PASSPHRASE=unlock-key\n") {
		t.Fatalf("SSH_ASKPASS did not run cleanly: %q", text)
	}

	// 2. External askpass mode preserves user SSH_ASKPASS and does not force ours.
	t.Setenv("SSH_ASKPASS", "/custom/user-askpass")
	t.Setenv("SSH_ASKPASS_REQUIRE", "prefer")
	if err := Fetch(WithoutIntegratedAskpass(t.Context()), dir); err != nil {
		t.Fatalf("fetch with external askpass: %v", err)
	}
	data, err = os.ReadFile(marker)
	if err != nil {
		t.Fatal(err)
	}
	text = string(data)
	if !strings.Contains(text, "SSH_ASKPASS=/custom/user-askpass\n") || !strings.Contains(text, "SSH_ASKPASS_REQUIRE=prefer\n") {
		t.Fatalf("external askpass env was overridden: %q", text)
	}
}
