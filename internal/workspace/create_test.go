package workspace

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestCreate(t *testing.T) {
	root := t.TempDir()
	for _, tc := range []struct {
		dir, name string
		folder    bool
	}{
		{"", ".env", false},
		{"", "src", true},
		{"src", "main.go", false},
		{"src", "包/子目录", true},
		{"", "src/包/新建/测试 文件.go", false},
		{"src/包", "子目录/README", false},
	} {
		got, err := Create(root, tc.dir, tc.name, tc.folder)
		if err != nil || got != filepath.Join(tc.dir, tc.name) {
			t.Fatalf("Create(%q, %q) = %q, %v", tc.dir, tc.name, got, err)
		}
		if err := CheckEntry(root, Entry{got, tc.folder}); err != nil {
			t.Fatalf("created %q: %v", got, err)
		}
		if !tc.folder {
			assertContents(t, root, got, "")
		}
	}
}

func TestCreatePreservesExistingItems(t *testing.T) {
	root := t.TempDir()
	write(t, root, "sub/data", "keep")
	for _, name := range []string{"sub", "sub/data", "sub/data/child"} {
		for _, folder := range []bool{false, true} {
			if got, err := Create(root, "", name, folder); err == nil || got != "" {
				t.Fatalf("created %q over an existing entry", name)
			}
		}
	}
	assertContents(t, root, "sub/data", "keep")
}

func TestCreateConcurrent(t *testing.T) {
	root := t.TempDir()
	for _, name := range []string{"file", "a/b/file"} {
		start := make(chan struct{})
		results := make(chan error, 4)
		for range cap(results) {
			go func() {
				<-start
				_, err := Create(root, "", name, false)
				results <- err
			}()
		}
		close(start)
		created := 0
		for range cap(results) {
			if <-results == nil {
				created++
			}
		}
		if created != 1 {
			t.Fatalf("%q created %d times", name, created)
		}
		assertContents(t, root, name, "")
	}
}

func TestCreateRejectsInvalidPaths(t *testing.T) {
	root := t.TempDir()
	write(t, root, ".git/config", "keep")
	invalid := []string{"", " ", ".", "..", "../x", "/x", "a/../x", "a/./x", "a//b", "a/ /b", "a/", "a/b\x00", ".GiT", ".git/config", "a/.GIT/b"}
	if runtime.GOOS == "windows" {
		invalid = append(invalid, `..\x`, "C:new", "NUL", "a./b", "a/b ")
	}
	for _, name := range invalid {
		if _, err := Create(root, "", name, false); err == nil {
			t.Errorf("accepted invalid name %q", name)
		}
	}
	for _, dir := range []string{root, "..", "missing", ".git", "a/.."} {
		if _, err := Create(root, dir, "new", true); err == nil {
			t.Errorf("accepted invalid target %q", dir)
		}
	}
	assertContents(t, root, ".git/config", "keep")
	if items, err := os.ReadDir(root); err != nil || len(items) != 1 || items[0].Name() != ".git" {
		t.Fatalf("invalid input left items behind: %v, %v", items, err)
	}
}

func TestCreateRejectsSymlinks(t *testing.T) {
	root := t.TempDir()
	write(t, root, "dir/data", "keep")
	if err := os.Symlink("dir", filepath.Join(root, "alias")); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	for _, tc := range []struct{ dir, name string }{{"alias", "new"}, {"", "alias/new"}, {"", "alias"}} {
		if _, err := Create(root, tc.dir, tc.name, false); err == nil {
			t.Fatalf("accepted link %q/%q", tc.dir, tc.name)
		}
	}
	if _, err := os.Stat(filepath.Join(root, "dir/new")); !os.IsNotExist(err) {
		t.Fatal("created file via symlink")
	}
}

func TestCreateCleansUpMissingParents(t *testing.T) {
	root := t.TempDir()
	write(t, root, "sub/data", "keep")
	if _, err := Create(root, "sub", "new/child/"+strings.Repeat("x", 300), false); err == nil {
		t.Fatal("created an oversized filename")
	}
	if items, err := os.ReadDir(filepath.Join(root, "sub")); err != nil || len(items) != 1 || items[0].Name() != "data" {
		t.Fatalf("failed creation left items behind: %v, %v", items, err)
	}
}
