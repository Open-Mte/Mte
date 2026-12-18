package gitview

import (
	"context"
	"errors"
	"maps"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func checkIgnoredPaths(t *testing.T, root string, paths, want []string) {
	t.Helper()
	var entries []string
	for _, path := range paths {
		entries = append(entries, filepath.FromSlash(path))
	}
	expected := make(map[string]bool)
	for _, path := range want {
		expected[filepath.FromSlash(path)] = true
	}
	got, err := IgnoredPaths(t.Context(), root, entries)
	if err != nil || !maps.Equal(got, expected) {
		t.Fatalf("ignored paths in %s = %v, %v; want %v", root, got, err, expected)
	}
}

func TestIgnoredPaths(t *testing.T) {
	root, git, write := repository(t)
	write("src/tracked.log", "")
	git("add", "src/tracked.log")
	write(".gitignore", "/src/build/\n*.log\n!keep.log\n")
	write(".git/info/exclude", "private/\n")
	write("src/.gitignore", ".env.local\n")
	unusual := "临时 文件.log"
	if runtime.GOOS != "windows" {
		unusual = ":临时\n文件.log"
	}
	for _, name := range []string{"src/build/out", "src/.env.local", "src/.env.example", "private/file", "keep.log", unusual} {
		write(name, "")
	}
	paths := []string{"src", "src/build", "src/build/out", "src/.env.local", "src/.env.example", "private", "keep.log", "src/tracked.log", unusual}
	checkIgnoredPaths(t, root, paths, []string{"src/build", "src/build/out", "src/.env.local", "private", unusual})
	checkIgnoredPaths(t, filepath.Join(root, "src"), []string{"build", "build/out", "tracked.log", ".env.local"}, []string{"build", "build/out", ".env.local"})
	write(".gitignore", "")
	checkIgnoredPaths(t, root, paths, []string{"src/.env.local", "private"})
}

func TestIgnoredPathsSeparateIndexes(t *testing.T) {
	root, git, write := repository(t)
	source, init, _ := repository(t)
	init("commit", "--allow-empty", "-m", "initial")
	git("-c", "protocol.file.allow=always", "submodule", "add", source, "vendor/module")
	git("init", "-b", "main", "nested")
	write(".gitignore", "*.parent\nvendor/\n")
	write("root.parent", "")
	for _, dir := range []string{"nested", "vendor/module"} {
		write(dir+"/.gitignore", "*.local\n")
		write(dir+"/src/a.local", "")
		write(dir+"/src/a.parent", "")
	}
	checkIgnoredPaths(t, root, []string{
		"nested/src/a.parent", "nested/src/a.local", "vendor/module/src/a.local",
		"vendor/module", "vendor/module/src/a.parent", "root.parent",
	}, []string{"nested/src/a.local", "vendor/module/src/a.local", "root.parent"})
}

func TestIgnoredPathsPlainWorkspace(t *testing.T) {
	_, git, _ := repository(t)
	root := t.TempDir()
	dir := filepath.Join(root, "project")
	git("init", "-b", "main", dir)
	if err := os.WriteFile(filepath.Join(dir, ".gitignore"), []byte("local.txt\n"), 0644); err != nil {
		t.Fatal(err)
	}
	paths := []string{"local.txt", "project", "project/local.txt"}
	checkIgnoredPaths(t, root, paths, []string{"project/local.txt"})
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := IgnoredPaths(ctx, root, paths); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancellation: %v", err)
	}
	t.Setenv("PATH", "")
	checkIgnoredPaths(t, root, paths, nil)
}
