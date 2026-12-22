package app

import (
	"context"
	"errors"
	"os/exec"
	"sync/atomic"
	"testing"
	"time"
)

func TestGitAutofetchAndAutorefreshSettings(t *testing.T) {
	root, git := gitWorkspace(t)
	remote := t.TempDir()
	git("-C", remote, "init", "--bare", "-b", "main")
	git("remote", "add", "origin", remote)
	git("push", "-u", "origin", "main")

	other := t.TempDir()
	git("clone", remote, other)
	git("-C", other, "config", "user.name", "Other")
	git("-C", other, "config", "user.email", "other@example.invalid")
	write(t, other, "upstream.txt", "from remote\n")
	git("-C", other, "add", ".")
	git("-C", other, "commit", "-m", "remote commit")
	git("-C", other, "push", "origin", "main")

	a, tt := sourceApp(t, root)
	tt.Resize(1000, 620)
	until(t, tt, func() bool { return a.git.Peek() != nil && !a.scm.refreshing.Peek() })

	if a.pref(gitAutofetch) != "false" || a.pref(gitAutofetchPeriod) != "180" || a.pref(gitAutorefresh) != "true" {
		t.Fatalf("unexpected defaults: autofetch=%q period=%q autorefresh=%q",
			a.pref(gitAutofetch), a.pref(gitAutofetchPeriod), a.pref(gitAutorefresh))
	}

	// Verify all three settings are searchable in the Settings dialog.
	a.openSettingsAt("git.auto")
	for _, want := range []string{"Git 自动提取", "Git 自动提取间隔（秒）", "Git 自动刷新"} {
		if !tt.HasExactText(want) {
			t.Fatalf("missing setting %q in Settings UI: %q", want, tt.Texts())
		}
	}
	a.prefs.open.Set(false)

	// Hook autofetch to run a local git fetch against the bare test remote so we can
	// verify scheduling, mode propagation, and status update deterministically.
	var calls atomic.Int32
	var lastMode atomic.Value
	a.scm.autoFetchRun = func(ctx context.Context, dir, mode string) error {
		calls.Add(1)
		lastMode.Store(mode)
		cmd := exec.CommandContext(ctx, "git", "fetch", "origin")
		cmd.Dir = dir
		return cmd.Run()
	}

	// Disabled by default: advancing past default period does not fetch.
	tt.Advance(200 * time.Second)
	if calls.Load() != 0 {
		t.Fatalf("autofetch ran while disabled: %d", calls.Load())
	}

	// Enable autofetch with 10s period and verify remote behind status appears.
	a.changePreference(workspaceScope, gitAutofetchPeriod, "10")
	a.changePreference(workspaceScope, gitAutofetch, "true")
	tt.Frame()
	tt.Advance(10 * time.Second)
	until(t, tt, func() bool {
		return calls.Load() >= 1 && tt.HasExactText("1↓ 0↑") && tt.HasExactText("同步更改 1↓")
	})
	if got, _ := lastMode.Load().(string); got != "true" {
		t.Fatalf("autofetch mode = %q, want true", got)
	}

	// Switching to "all" passes mode="all" and stays silent on fetch errors.
	a.scm.autoFetchRun = func(ctx context.Context, dir, mode string) error {
		calls.Add(1)
		lastMode.Store(mode)
		return errors.New("offline")
	}
	beforeCalls := calls.Load()
	a.changePreference(workspaceScope, gitAutofetch, "all")
	tt.Frame()
	tt.Advance(10 * time.Second)
	until(t, tt, func() bool { return calls.Load() > beforeCalls && !a.scm.refreshing.Peek() })
	if got, _ := lastMode.Load().(string); got != "all" {
		t.Fatalf("autofetch mode = %q, want all", got)
	}
	if tt.HasText("offline") {
		t.Fatalf("background autofetch should not show error toast: %q", tt.Texts())
	}

	// Disabling autofetch stops further scheduled fetches.
	a.changePreference(workspaceScope, gitAutofetch, "false")
	stoppedCalls := calls.Load()
	tt.Advance(30 * time.Second)
	if calls.Load() != stoppedCalls {
		t.Fatalf("autofetch kept firing after disabling: before=%d after=%d", stoppedCalls, calls.Load())
	}

	// Disabling git.autorefresh prevents window-focus auto-refresh.
	a.changePreference(workspaceScope, gitAutorefresh, "false")
	write(t, root, "untracked.txt", "hello\n")
	before := a.git.Peek()
	tt.SetWindowActive(false)
	tt.SetWindowActive(true)
	tt.Advance(200 * time.Millisecond)
	if a.git.Peek() != before || tt.HasExactText("untracked.txt") {
		t.Fatalf("git.autorefresh=false still refreshed on window focus")
	}

	// Manual refresh still works even when git.autorefresh is false.
	refreshSourceControl(tt)
	until(t, tt, func() bool { return tt.HasExactText("untracked.txt") })
	if len(tt.Untracked()) != 0 || len(tt.StaticEffects()) != 0 {
		t.Fatalf("reactivity: %v %v", tt.Untracked(), tt.StaticEffects())
	}
}
