package app

import (
	"context"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"mte/internal/loc"
)

func watchTestApp(t *testing.T, root string) (*app, *ui.Tester, <-chan struct{}) {
	t.Helper()
	a := newApp(root)
	ready := make(chan struct{})
	var once sync.Once
	a.watchFiles = func(ctx context.Context, path string, opts mygo.FileWatchOptions) (*mygo.FileWatcher, error) {
		opts.Debounce = 20 * time.Millisecond
		opts.MaxDelay = 60 * time.Millisecond
		w, err := mygo.WatchFiles(ctx, path, opts)
		if err == nil {
			once.Do(func() { close(ready) })
		}
		return w, err
	}
	tt := ui.NewTester(a.view, 1050, 680)
	t.Cleanup(func() {
		if u := tt.Untracked(); len(u) > 0 {
			t.Errorf("untracked reads: %v", u)
		}
		if u := tt.StaticEffects(); len(u) > 0 {
			t.Errorf("static effects: %v", u)
		}
		tt.Close()
	})
	return a, tt, ready
}

func waitReady(t *testing.T, ch <-chan struct{}) {
	t.Helper()
	select {
	case <-ch:
	case <-time.After(4 * time.Second):
		t.Fatal("timeout waiting for workspace watcher to start")
	}
}

func TestWorkspaceWatchExplorerCreateDeleteAndSubdirRemoval(t *testing.T) {
	root := t.TempDir()
	write(t, root, "src/main.go", "package main\n")
	a, tt, ready := watchTestApp(t, root)
	waitReady(t, ready)
	until(t, tt, func() bool { return tt.HasText("src") })
	click(t, tt, "src")
	until(t, tt, func() bool { return tt.HasText("main.go") })

	// Creating files outside the app appears in both root and expanded folders.
	write(t, root, "added.txt", "hello")
	write(t, root, "src/helper.go", "package main\n")
	until(t, tt, func() bool { return tt.HasText("added.txt") && tt.HasText("helper.go") })

	// Removing a file updates the explorer automatically.
	if err := os.Remove(filepath.Join(root, "added.txt")); err != nil {
		t.Fatal(err)
	}
	until(t, tt, func() bool { return !tt.HasText("added.txt") })

	// Removing an expanded folder removes it cleanly without showing an error.
	if err := os.RemoveAll(filepath.Join(root, "src")); err != nil {
		t.Fatal(err)
	}
	until(t, tt, func() bool { return !tt.HasText("src") && !a.expanded.PeekHas("src") })
	if !tt.HasText(loc.FilesEmptyFolder()) {
		t.Fatalf("expected empty folder hint after removing all entries, UI: %q", tt.Texts())
	}
}

func TestWorkspaceWatchReloadsOpenFileWithoutPollingDelay(t *testing.T) {
	root := t.TempDir()
	write(t, root, "note.txt", "before")
	a, tt, ready := watchTestApp(t, root)
	waitReady(t, ready)
	until(t, tt, func() bool { return tt.HasText("note.txt") })
	click(t, tt, "note.txt")
	until(t, tt, func() bool { return a.current() != nil && a.current().title() == "note.txt" })
	d := a.current()

	// Do not advance the virtual clock; reload should be triggered by WatchFiles.
	write(t, root, "note.txt", "after")
	until(t, tt, func() bool { return d.buffer.String() == "after" })
	if d.modified() {
		t.Fatal("externally reloaded clean document must remain unmodified")
	}
}

func TestWorkspaceWatchIgnoresExcludedDirectories(t *testing.T) {
	root := t.TempDir()
	write(t, root, "keep.txt", "ok")
	write(t, root, "node_modules/pkg/index.js", "module.exports = 1\n")
	a, tt, ready := watchTestApp(t, root)
	waitReady(t, ready)
	until(t, tt, func() bool { return tt.HasText("keep.txt") })

	// Flush any pre-watch setup events (macOS FSEvents can deliver fixture
	// writes from just before FSEventStreamStart in HintsOnly mode) by
	// observing a post-start non-excluded write and waiting for it to settle.
	warm := a.treeRefresh.Peek()
	write(t, root, "ready.txt", "ready")
	until(t, tt, func() bool { return a.treeRefresh.Peek() > warm && tt.HasText("ready.txt") })
	quietDeadline := time.Now().Add(2 * time.Second)
	for {
		settled := a.treeRefresh.Peek()
		time.Sleep(100 * time.Millisecond)
		tt.Frame()
		if a.treeRefresh.Peek() == settled {
			break
		}
		if time.Now().After(quietDeadline) {
			t.Fatalf("workspace watcher did not settle before excluded write: refreshes=%d", a.treeRefresh.Peek())
		}
	}

	before := a.treeRefresh.Peek()
	write(t, root, "node_modules/pkg/extra.js", "module.exports = 2\n")
	time.Sleep(150 * time.Millisecond)
	tt.Frame()
	if got := a.treeRefresh.Peek(); got != before {
		t.Fatalf("excluded directory triggered tree refresh: before=%d after=%d", before, got)
	}
}

func TestWorkspaceWatchIgnoresCollapsedDirectoryStaleCache(t *testing.T) {
	root := t.TempDir()
	write(t, root, "sub/a.txt", "a")
	a, tt, ready := watchTestApp(t, root)
	waitReady(t, ready)
	until(t, tt, func() bool { return tt.HasText("sub") })

	// Expand and then collapse "sub" so it was previously cached.
	click(t, tt, "sub")
	until(t, tt, func() bool { return tt.HasText("a.txt") })
	click(t, tt, "sub")
	until(t, tt, func() bool { return !tt.HasText("a.txt") })

	before := a.treeRefresh.Peek()
	write(t, root, "sub/b.txt", "b")
	until(t, tt, func() bool { return a.treeRefresh.Peek() > before })

	// Re-expanding "sub" must show the externally created file instead of stale cache.
	click(t, tt, "sub")
	until(t, tt, func() bool { return tt.HasText("b.txt") })
}
