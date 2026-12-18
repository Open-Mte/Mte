package main

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"
)

type testRecentDocuments struct {
	paths []string
}

func (d *testRecentDocuments) RecentDocuments() []string { return slices.Clone(d.paths) }

func (d *testRecentDocuments) AddRecentDocument(path string) error {
	d.paths = append([]string{path}, d.paths...)
	return nil
}

func (d *testRecentDocuments) ClearRecentDocuments() error {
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
	var docs testRecentDocuments
	queue := make(chan func(), 1)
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
	if !slices.Equal(docs.paths, []string{file, root}) {
		t.Fatalf("initial Dock history: %q", docs.paths)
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
