package app

import (
	"os"
	"path/filepath"
	"runtime/debug"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"mte/internal/settings"
)

func TestConfigureGCRespectsEnv(t *testing.T) {
	t.Run("unset applies default", func(t *testing.T) {
		t.Setenv("GOGC", "")
		prev, applied := configureGC()
		if !applied {
			t.Fatal("expected configureGC to apply when GOGC is unset")
		}
		defer debug.SetGCPercent(prev)
		if got := debug.SetGCPercent(defaultGCPercent); got != defaultGCPercent {
			t.Fatalf("active GOGC = %d, want %d", got, defaultGCPercent)
		}
	})

	t.Run("explicit env preserved", func(t *testing.T) {
		t.Setenv("GOGC", "200")
		if _, applied := configureGC(); applied {
			t.Fatal("configureGC must not override an explicit GOGC env var")
		}
	})
}

func TestMemoryReclaimerThresholdDebounceAndCooldown(t *testing.T) {
	var runs atomic.Int32
	done := make(chan struct{}, 4)
	r := newMemoryReclaimer(20*time.Millisecond, 80*time.Millisecond, func() {
		runs.Add(1)
		done <- struct{}{}
	})
	defer r.Stop()

	// Below threshold: ignored.
	r.Schedule(reclaimMinBytes - 1)
	select {
	case <-done:
		t.Fatal("reclaim ran for release below reclaimMinBytes")
	case <-time.After(40 * time.Millisecond):
	}

	// Burst of releases coalesces into a single reclaim.
	r.Schedule(reclaimMinBytes)
	r.Schedule(reclaimMinBytes * 2)
	r.ScheduleForced()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for coalesced reclaim")
	}
	if got := runs.Load(); got != 1 {
		t.Fatalf("coalesced runs = %d, want 1", got)
	}

	// Scheduling immediately after a run respects cooldown.
	start := time.Now()
	r.ScheduleForced()
	select {
	case <-done:
		if elapsed := time.Since(start); elapsed < 50*time.Millisecond {
			t.Fatalf("reclaim fired too early (%v), expected cooldown", elapsed)
		}
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for post-cooldown reclaim")
	}
	if got := runs.Load(); got != 2 {
		t.Fatalf("total runs = %d, want 2", got)
	}

	// Stop cancels a pending timer.
	r.ScheduleForced()
	r.Stop()
	select {
	case <-done:
		t.Fatal("reclaim ran after Stop")
	case <-time.After(120 * time.Millisecond):
	}
}

func TestMemoryReclaimerHooksOnCloseAndWorkspaceSwitch(t *testing.T) {
	root1 := t.TempDir()
	root2 := t.TempDir()
	write(t, root1, "small.txt", "hello\n")

	var runs atomic.Int32
	done := make(chan struct{}, 4)
	a, tt, c := preferenceApp(t, root1, settings.Store{})
	a.reclaimer = newMemoryReclaimer(10*time.Millisecond, 10*time.Millisecond, func() {
		runs.Add(1)
		done <- struct{}{}
	})
	defer a.reclaimer.Stop()

	// Closing a small tab must not trigger OS memory reclamation.
	c.Post(func() { a.openFile(filepath.Join(root1, "small.txt"), 0, 0) })
	until(t, tt, func() bool { return a.current() != nil && filepath.Base(a.current().path) == "small.txt" })
	c.Post(func() { a.closeTab(a.current()) })
	until(t, tt, func() bool { return a.current() == nil })
	select {
	case <-done:
		t.Fatal("closing a small file unexpectedly triggered reclaim")
	case <-time.After(40 * time.Millisecond):
	}

	// Opening a large file (>= 4 MiB) triggers background reclamation after its
	// async SHA-256 digest completes, and closing it triggers reclamation again.
	bigPath := filepath.Join(root1, "big.log")
	if err := os.WriteFile(bigPath, []byte(strings.Repeat("x", int(reclaimMinBytes))), 0o644); err != nil {
		t.Fatal(err)
	}
	c.Post(func() { a.openFile(bigPath, 0, 0) })
	until(t, tt, func() bool { return a.current() != nil && filepath.Base(a.current().path) == "big.log" })
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("opening a large file did not trigger post-load reclaim")
	}

	beforeClose := runs.Load()
	c.Post(func() { a.closeTab(a.current()) })
	until(t, tt, func() bool { return a.current() == nil })
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("closing a large tab did not trigger reclaim")
	}
	if runs.Load() <= beforeClose {
		t.Fatalf("expected reclaim count to advance after closing large tab: before=%d after=%d", beforeClose, runs.Load())
	}

	// Switching to a different workspace triggers background reclamation.
	if err := os.WriteFile(filepath.Join(root2, "README.md"), []byte("# two\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	before := runs.Load()
	c.Post(func() { a.switchWorkspace(root2) })
	tt.Frame()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("switching workspace did not trigger reclaim")
	}
	if runs.Load() <= before {
		t.Fatalf("expected reclaim count to advance after workspace switch: before=%d after=%d", before, runs.Load())
	}
}
