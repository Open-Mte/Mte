package app

import (
	"path/filepath"
	"testing"

	"github.com/egoist/mygo"

	"mte/internal/settings"
)

func TestBootPreloadMountsCLIFileBeforeFirstFrame(t *testing.T) {
	store := settings.Store{Dir: t.TempDir()}
	dir := t.TempDir()
	file := filepath.Join(dir, "main.go")
	want := "package main\nfunc main() {}\n"
	write(t, dir, "main.go", want)

	th := newTestWindowHarness(t, store, "darwin")
	bp := startBootPreload(store, []string{file}, "")
	if bp == nil {
		t.Fatal("expected boot preload for CLI file")
	}
	bp.wait()
	th.mgr.bootPreload = bp

	var sawRestore bool
	var sawFiles []string
	var tabsAtOpen int
	origOpen := th.mgr.openWindow
	th.mgr.openWindow = func(a *app, opts mygo.WindowOptions, restoreSession bool, files []string) {
		sawRestore = restoreSession
		sawFiles = files
		tabsAtOpen = len(a.tabs.Peek())
		origOpen(a, opts, restoreSession, files)
	}

	w := th.mgr.open(dir, []string{file}, true)
	if sawRestore || len(sawFiles) != 0 {
		t.Fatalf("expected preloaded file to bypass post-mount restore, got restore=%v files=%v", sawRestore, sawFiles)
	}
	if tabsAtOpen != 1 {
		t.Fatalf("expected tab ready before openWindow mount, got %d", tabsAtOpen)
	}
	if cur := w.current(); cur == nil || cur.buffer == nil || cur.buffer.String() != want {
		t.Fatalf("unexpected preloaded document: %+v", cur)
	}
	if cur := w.current(); cur.language.Peek() == nil || cur.language.Peek().Name != "Go" {
		t.Fatalf("expected Go language detected, got %+v", cur.language.Peek())
	}
}

func TestBootPreloadRespectsExistingSession(t *testing.T) {
	store := settings.Store{Dir: t.TempDir()}
	dir := t.TempDir()
	existing := filepath.Join(dir, "keep.txt")
	target := filepath.Join(dir, "open.go")
	write(t, dir, "keep.txt", "saved session tab")
	write(t, dir, "open.go", "package open\n")

	// Seed a persisted session for dir so preload must preserve session restore.
	snap := &workspaceSession{
		Version: 1,
		Root:    dir,
		Files: []sessionFile{
			{Path: existing, Encoding: "UTF-8"},
		},
		Layout: &sessionLayout{
			Active: true,
			Tabs:   []sessionTab{{File: 0}},
		},
	}
	if err := snap.write(store); err != nil {
		t.Fatalf("seed session: %v", err)
	}

	th := newTestWindowHarness(t, store, "darwin")
	bp := startBootPreload(store, []string{target}, "")
	bp.wait()
	th.mgr.bootPreload = bp

	var sawRestore bool
	origOpen := th.mgr.openWindow
	th.mgr.openWindow = func(a *app, opts mygo.WindowOptions, restoreSession bool, files []string) {
		sawRestore = restoreSession
		origOpen(a, opts, restoreSession, files)
	}

	w := th.mgr.open(dir, []string{target}, true)
	if !sawRestore {
		t.Fatal("expected existing session to run normal resumeSession")
	}
	until(t, th.testers[w], func() bool { return len(w.tabs.Peek()) == 2 })
	if cur := w.current(); cur == nil || filepath.Base(cur.path) != "open.go" {
		t.Fatalf("expected CLI file focused after session restore, got %+v", cur)
	}
}
