//go:build (darwin && !ios) || (linux && !android) || windows

package workspace

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"testing"
)

func TestRenameExclusiveConcurrent(t *testing.T) {
	root := t.TempDir()
	r, err := os.OpenRoot(root)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	type result struct {
		src string
		err error
	}
	start := make(chan struct{})
	names := []string{"a", "b", "c", "d"}
	results := make(chan result, len(names))
	for _, name := range names {
		write(t, root, name, name)
		go func() {
			<-start
			results <- result{name, renameExclusive(r, name, "dest")}
		}()
	}
	close(start)
	var winners []string
	for range names {
		res := <-results
		if res.err == nil {
			winners = append(winners, res.src)
		} else if !errors.Is(res.err, fs.ErrExist) {
			t.Errorf("rename %q: %v", res.src, res.err)
		}
	}
	if len(winners) != 1 {
		t.Fatalf("expected one successful rename, got %v", winners)
	}
	assertContents(t, root, "dest", winners[0])
	for _, name := range names {
		if name != winners[0] {
			assertContents(t, root, name, name)
		}
	}
}

// Exercise the fallback even on filesystems that allow direct case changes.
func TestRenameCase(t *testing.T) {
	root := t.TempDir()
	write(t, root, "folder/file", "data")
	dir, err := os.Open(root)
	if err != nil {
		t.Fatal(err)
	}
	defer dir.Close()
	if err := renameCase(dir, "folder", "Folder"); err != nil {
		t.Fatal(err)
	}
	if items, err := os.ReadDir(root); err != nil || len(items) != 1 || items[0].Name() != "Folder" {
		t.Fatalf("after renaming: %v, %v", items, err)
	}
	assertContents(t, root, "Folder/file", "data")
}

func TestRenameCasePreservesDistinctEntries(t *testing.T) {
	root := t.TempDir()
	write(t, root, "file", "data")
	if _, err := os.Stat(filepath.Join(root, "File")); err == nil {
		t.Skip("case-insensitive directory")
	}
	write(t, root, "File", "other")
	if _, err := Rename(root, Entry{Path: "file"}, "File"); err == nil {
		t.Fatal("overwrote another entry")
	}
	assertContents(t, root, "file", "data")
	assertContents(t, root, "File", "other")
}
