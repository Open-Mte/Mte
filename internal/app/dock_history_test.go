package app

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"
)

type testRecentDocuments struct {
	paths  []string
	clears int
}

func (d *testRecentDocuments) AddRecentDocument(path string) error {
	d.paths = slices.DeleteFunc(d.paths, func(p string) bool { return p == path })
	d.paths = append([]string{path}, d.paths...)
	return nil
}

func (d *testRecentDocuments) ClearRecentDocuments() error {
	d.clears++
	d.paths = nil
	return nil
}

func TestDockHistory(t *testing.T) {
	root := t.TempDir()
	write(t, root, "notes.txt", "notes")
	file := filepath.Join(root, "notes.txt")
	a := newApp(root)
	h := a.history
	h.remember(root, true)
	h.remember(filepath.Join(root, "missing"), false)
	h.remember(file, false)
	// Even if local storage looked identical before startup, native Dock sync
	// must rebuild the system list rather than skipping on revision 1.
	docs := testRecentDocuments{paths: []string{"/stale/entry"}}
	queue := make(chan func(), 4)
	next := func() func() {
		t.Helper()
		select {
		case update := <-queue:
			return update
		case <-time.After(5 * time.Second):
			t.Fatal("no Dock update")
			return nil
		}
	}
	h.dock = &dockHistory{docs: &docs, post: func(fn func()) { queue <- fn }}
	h.dock.sync(h.recent.Peek(), false)
	next()()
	if docs.clears != 1 || !slices.Equal(docs.paths, []string{file, root}) {
		t.Fatalf("initial Dock history: clears=%d paths=%q", docs.clears, docs.paths)
	}

	folder := t.TempDir()
	h.remember(folder, true)
	h.remember(folder, true)
	if !slices.Equal(docs.paths, []string{folder, file, root}) {
		t.Fatalf("after opening folder: %q", docs.paths)
	}
	renamed := filepath.Join(root, "renamed.txt")
	if err := os.Rename(file, renamed); err != nil {
		t.Fatal(err)
	}
	h.relocate(file, renamed)
	next()()
	if !slices.Equal(docs.paths, []string{folder, renamed, root}) {
		t.Fatalf("after renaming: %q", docs.paths)
	}

	h.relocate(root, "")
	lateUpdate := next()
	a.clearHistory()
	lateUpdate()
	if len(docs.paths) != 0 || len(h.recent.Peek()) != 0 {
		t.Fatal("late update restored cleared history")
	}
}

func TestDockHistoryClearDelay(t *testing.T) {
	rootA, rootB := t.TempDir(), t.TempDir()
	a := newApp(rootA)
	h := a.history
	h.remember(rootA, true)
	h.remember(rootB, true)

	var docs testRecentDocuments
	queue := make(chan func(), 8)
	next := func() func() {
		t.Helper()
		select {
		case update := <-queue:
			return update
		case <-time.After(5 * time.Second):
			t.Fatal("no Dock update")
			return nil
		}
	}
	h.dock = &dockHistory{
		docs:       &docs,
		post:       func(fn func()) { queue <- fn },
		clearDelay: 15 * time.Millisecond,
	}

	// Startup sync clears first, then populates after clearDelay.
	h.dock.sync(h.recent.Peek(), false)
	next()() // runs clear and schedules delayed add
	if docs.clears != 1 || len(docs.paths) != 0 || !h.dock.pending {
		t.Fatalf("expected cleared pending state before delay: clears=%d paths=%q pending=%v", docs.clears, docs.paths, h.dock.pending)
	}
	next()() // delayed addAll
	if h.dock.pending || !slices.Equal(docs.paths, []string{rootB, rootA}) {
		t.Fatalf("after clearDelay: pending=%v paths=%q", h.dock.pending, docs.paths)
	}

	// Clearing followed immediately by opening a folder must not race into fast add.
	folder := t.TempDir()
	a.clearHistory()
	if !h.dock.pending || len(docs.paths) != 0 {
		t.Fatalf("clear should guard immediate adds: pending=%v paths=%q", h.dock.pending, docs.paths)
	}
	h.remember(folder, true)
	if len(docs.paths) != 0 {
		t.Fatalf("remember raced with pending clear: %q", docs.paths)
	}
	// Drain queued callbacks until the rebuild finishes.
	for h.dock.pending {
		next()()
	}
	if !slices.Equal(docs.paths, []string{folder}) {
		t.Fatalf("rebuilt Dock history after clear+open: %q", docs.paths)
	}
}
