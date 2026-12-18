package workspace

import (
	"os"
	"path/filepath"
	"testing"
)

func TestSearchFolderLiteralWithOpenBuffers(t *testing.T) {
	root := t.TempDir()
	const dir = "[source], docs"
	name := filepath.Join(dir, "lib", "a.go")
	write(t, root, name, "on disk")
	write(t, root, dir+"/lib/b.txt", "query")
	write(t, root, dir+"/lib/ignored.go", "query")
	write(t, root, "other/"+dir+"/a.go", "query")
	buffers := map[string]func() string{
		name:                                func() string { return "draft query" },
		filepath.Join(dir+"-other", "b.go"): func() string { t.Fatal("read sibling buffer"); return "" },
	}
	rules, err := CompileExclusions([]string{"ignored.go"})
	if err != nil {
		t.Fatal(err)
	}
	for _, open := range []bool{false, true} {
		opts := SearchOptions{Folder: dir, Exclusions: rules, Include: "*.go", OpenFilesOnly: open}
		hits, more, err := SearchWithOptions(t.Context(), root, "query", opts, 5, buffers)
		if err != nil || more || len(hits) != 1 || hits[0].Path != name || hits[0].Column != 7 {
			t.Fatal(hits, more, err)
		}
	}
}

func TestSearchFolderRejectsUnsafeOrExcludedDirectories(t *testing.T) {
	root := t.TempDir()
	write(t, root, "vendor/lib/file", "query")
	write(t, root, ".git/lib/file", "query")
	write(t, root, "code/lib/file", "query")
	for _, dir := range []string{"vendor/lib", ".git/lib", "../outside"} {
		hits, _, err := SearchWithOptions(t.Context(), root, "query", SearchOptions{Folder: filepath.FromSlash(dir)}, 5, nil)
		if len(hits) > 0 || dir == "../outside" && err == nil {
			t.Fatal(hits, err)
		}
	}
	if err := os.Symlink(filepath.Join(root, "code"), filepath.Join(root, "alias")); err != nil {
		t.Skip(err)
	}
	if hits, _, err := SearchWithOptions(t.Context(), root, "query", SearchOptions{Folder: filepath.Join("alias", "lib")}, 5, nil); len(hits) > 0 || err == nil {
		t.Fatal("followed symlink", hits, err)
	}
}
