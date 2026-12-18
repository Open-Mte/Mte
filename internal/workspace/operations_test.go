package workspace

import (
	"net"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"testing"
)

func assertContents(t *testing.T, root, name, expected string) {
	t.Helper()
	got, err := os.ReadFile(filepath.Join(root, name))
	if err != nil || string(got) != expected {
		t.Fatalf("%s = %q, %v, want %q", name, got, err, expected)
	}
}

func TestEntryChecks(t *testing.T) {
	root := t.TempDir()
	write(t, root, "d/f", "data")
	write(t, root, ".GiT/config", "git")
	for _, e := range []Entry{{"d", true}, {"d/f", false}} {
		if err := CheckEntry(root, e); err != nil {
			t.Fatal(err)
		}
	}
	for _, e := range []Entry{
		{"", true}, {".", true}, {root, true}, {"../d", true}, {"d/../d", true},
		{".GiT", true}, {".GiT/config", false},
		{"d", false}, {"d/f", true}, {"missing", false},
	} {
		if err := CheckEntry(root, e); err == nil {
			t.Errorf("accepted invalid entry %+v", e)
		}
		if _, err := Rename(root, e, "changed"); err == nil {
			t.Errorf("renamed invalid entry %+v", e)
		}
	}
	for _, dir := range []string{"d/f", "missing", ".GiT", root, "../x", "d/../d"} {
		if _, err := Paste(root, Entry{"d/f", false}, dir, false); err == nil {
			t.Errorf("accepted invalid destination %q", dir)
		}
	}
	assertContents(t, root, "d/f", "data")
}

func TestEntrySymlink(t *testing.T) {
	root := t.TempDir()
	write(t, root, "d/f", "data")
	if err := os.Symlink("d", filepath.Join(root, "alias")); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	for _, e := range []Entry{{"alias", true}, {"alias/f", false}} {
		if err := CheckEntry(root, e); err == nil {
			t.Errorf("accepted link %+v", e)
		}
		if _, err := Rename(root, e, "changed"); err == nil {
			t.Errorf("renamed link %+v", e)
		}
	}
	if _, err := Paste(root, Entry{"d/f", false}, "alias", false); err == nil {
		t.Fatal("accepted symlink destination")
	}
	assertContents(t, root, "d/f", "data")
}

func TestRenameAndMove(t *testing.T) {
	root := t.TempDir()
	write(t, root, "dir/file.txt", "original")
	write(t, root, "dir/other", "existing")
	write(t, root, "file.txt", "occupied")
	file := Entry{"dir/file.txt", false}
	invalid := []string{"", " ", ".", "..", "../new", "/new", "a/b", "a/", "b\x00c", ".GIT", "other"}
	if runtime.GOOS == "windows" {
		invalid = append(invalid, `..\new`, `d\file`, `C:new`, "NUL", "file.", "file ", "file?", "new\nname", "a|b")
	}
	for _, name := range invalid {
		if _, err := Rename(root, file, name); err == nil {
			t.Errorf("accepted name %q", name)
		}
	}
	if _, err := Paste(root, file, "", true); err == nil {
		t.Fatal("overwrote existing file")
	}
	assertContents(t, root, "dir/other", "existing")
	assertContents(t, root, "file.txt", "occupied")
	if got, err := Paste(root, file, "dir", true); err != nil || got != filepath.FromSlash(file.Path) {
		t.Fatalf("paste in place = %q, %v", got, err)
	}
	renamed := filepath.Join("dir", "File.txt")
	if got, err := Rename(root, file, "File.txt"); err != nil || got != renamed {
		t.Fatalf("case-only rename = %q, %v", got, err)
	}
	if items, err := List(root, "dir"); err != nil || !slices.Contains(items, Entry{renamed, false}) {
		t.Fatalf("case-only rename did not change spelling: %v, %v", items, err)
	}
	if got, err := Rename(root, Entry{"dir", true}, "目录"); err != nil || got != "目录" {
		t.Fatalf("folder rename = %q, %v", got, err)
	}
	if got, err := Paste(root, Entry{"目录/other", false}, "", true); err != nil || got != "other" {
		t.Fatalf("move to root = %q, %v", got, err)
	}
	assertContents(t, root, "目录/File.txt", "original")
	assertContents(t, root, "other", "existing")
	if _, err := os.Lstat(filepath.Join(root, "目录/other")); !os.IsNotExist(err) {
		t.Fatal("move left source in place")
	}
}

func TestPasteCopies(t *testing.T) {
	root := t.TempDir()
	write(t, root, "dir.v1/sub/f.txt", "data")
	write(t, root, "dir.v1/.git/config", "git")
	write(t, root, ".env", "value")
	write(t, root, "f.txt", "occupied")
	if err := os.Chmod(filepath.Join(root, "dir.v1/sub/f.txt"), 0o755); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		src       Entry
		dir, want string
	}{
		{Entry{"dir.v1/sub/f.txt", false}, "", "f copy.txt"},
		{Entry{"dir.v1/sub/f.txt", false}, "", "f copy 2.txt"},
		{Entry{"f copy 2.txt", false}, "", "f copy 3.txt"},
		{Entry{".env", false}, "", ".env copy"},
		{Entry{"dir.v1", true}, "", "dir.v1 copy"},
		{Entry{"dir.v1", true}, "", "dir.v1 copy 2"},
		{Entry{"f.txt", false}, "dir.v1", filepath.Join("dir.v1", "f.txt")},
	} {
		if got, err := Paste(root, tc.src, tc.dir, false); err != nil || got != tc.want {
			t.Fatalf("Paste(%v, %q) = %q, %v, want %q", tc.src, tc.dir, got, err, tc.want)
		}
	}
	assertContents(t, root, "f.txt", "occupied")
	assertContents(t, root, "dir.v1/f.txt", "occupied")
	assertContents(t, root, "f copy 3.txt", "data")
	assertContents(t, root, "dir.v1 copy/sub/f.txt", "data")
	if info, err := os.Stat(filepath.Join(root, "dir.v1 copy/sub/f.txt")); err != nil || runtime.GOOS != "windows" && info.Mode()&0o100 == 0 {
		t.Fatal("lost executable permission")
	}
	if _, err := os.Lstat(filepath.Join(root, "dir.v1 copy/.git")); !os.IsNotExist(err) {
		t.Fatal("copied .git")
	}
}

func TestPasteSymlink(t *testing.T) {
	root, external := t.TempDir(), t.TempDir()
	write(t, root, "dir/f", "data")
	if err := os.Symlink(external, filepath.Join(root, "dir/link")); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	if _, err := Paste(root, Entry{"dir", true}, "", false); err != nil {
		t.Fatal(err)
	}
	if target, err := os.Readlink(filepath.Join(root, "dir copy/link")); err != nil || target != external {
		t.Fatalf("copied link = %q, %v", target, err)
	}
}

func TestPasteDirectory(t *testing.T) {
	root := t.TempDir()
	write(t, root, "src/sub/f", "data")
	write(t, root, "dest/f", "other")
	e := Entry{"src", true}
	for _, cut := range []bool{true, false} {
		for _, dir := range []string{"src", "src/sub", "SRC/sub"} {
			if _, err := Paste(root, e, dir, cut); err == nil {
				t.Fatalf("pasted source into %q", dir)
			}
		}
	}
	if got, err := Paste(root, e, "dest", true); err != nil || got != filepath.Join("dest", "src") {
		t.Fatalf("folder move = %q, %v", got, err)
	}
	assertContents(t, root, "dest/src/sub/f", "data")
	if _, err := os.Lstat(filepath.Join(root, "src")); !os.IsNotExist(err) {
		t.Fatal("move left source in place")
	}
}

func TestFailedCopy(t *testing.T) {
	root := t.TempDir()
	write(t, root, "src/a", "file")
	socket, err := net.Listen("unix", filepath.Join(root, "src/z"))
	if err != nil {
		t.Skipf("unix sockets unavailable: %v", err)
	}
	defer socket.Close()
	if _, err := Paste(root, Entry{"src", true}, "", false); err == nil {
		t.Fatal("copied a special file")
	}
	if items, err := os.ReadDir(root); err != nil || len(items) != 1 || items[0].Name() != "src" {
		t.Fatalf("incomplete copy left behind: %v, %v", items, err)
	}
	assertContents(t, root, "src/a", "file")
}
