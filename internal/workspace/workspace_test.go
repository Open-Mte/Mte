package workspace

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"unicode/utf8"
)

func write(t *testing.T, root, path, text string) {
	t.Helper()
	name := filepath.Join(root, path)
	if err := os.MkdirAll(filepath.Dir(name), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(name, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestList(t *testing.T) {
	root := t.TempDir()
	for _, name := range []string{".git/config", "README", "src/main.go", "vendor/pkg/lib.go", ".env"} {
		write(t, root, name, "")
	}
	got, err := List(root, "")
	want := []Entry{{"src", true}, {"vendor", true}, {".env", false}, {"README", false}}
	if err != nil || !slices.Equal(got, want) {
		t.Fatalf("root = %v, %v", got, err)
	}
	got, err = List(root, "src")
	if err != nil || !slices.Equal(got, []Entry{{filepath.Join("src", "main.go"), false}}) {
		t.Fatalf("src = %v, %v", got, err)
	}
	for _, invalid := range []string{root, "../", ".git", "missing", "src/../src", "README"} {
		if _, err := List(root, invalid); err == nil {
			t.Fatalf("listed invalid directory %q", invalid)
		}
	}
}

func TestSkipLinks(t *testing.T) {
	root := t.TempDir()
	write(t, root, "src/lib/file", "go")
	if err := os.Symlink("src", filepath.Join(root, "alias")); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	if err := os.Symlink(filepath.Join("src", "lib", "file"), filepath.Join(root, "linked")); err != nil {
		t.Fatal(err)
	}
	got, err := List(root, "")
	if err != nil || !slices.Equal(got, []Entry{{"src", true}}) {
		t.Fatalf("list = %v, %v", got, err)
	}
	if _, err := List(root, filepath.Join("alias", "lib")); err == nil {
		t.Fatal("followed linked directory")
	}
	matches, _, err := Search(t.Context(), root, "go", true, 3, nil)
	if err != nil || len(matches) != 1 || matches[0].Path != filepath.Join("src", "lib", "file") {
		t.Fatalf("search = %v, %v", matches, err)
	}
}

func TestSearchPaths(t *testing.T) {
	root := t.TempDir()
	for _, dir := range []string{"node_modules", "vendor", "dist", ".git", ".venv", "build", "target", "__pycache__", ".next", "out"} {
		write(t, root, dir+"/main.go", "hidden")
	}
	write(t, root, "src/Main.go", "visible")
	write(t, root, "main_test.go", "visible")
	all, more, err := Search(t.Context(), root, "", false, 2, nil)
	if err != nil || more || len(all) != 2 {
		t.Fatalf("all = %v, %t, %v", all, more, err)
	}
	first, more, err := Search(t.Context(), root, "main", false, 1, nil)
	if err != nil || !more || !slices.Equal(first, all[:1]) {
		t.Fatalf("first = %v, %t, %v", first, more, err)
	}
	match, more, err := Search(t.Context(), root, "SRC/Ma", false, 1, nil)
	if err != nil || more || !slices.Equal(match, []Match{{Path: filepath.Join("src", "Main.go")}}) {
		t.Fatalf("relative = %v, %t, %v", match, more, err)
	}
}

func TestSearchText(t *testing.T) {
	root := t.TempDir()
	write(t, root, "a.txt", "line\r\n界K[Go] [GO]\r\n  [go] \nG\n")
	write(t, root, "b.txt", "[Go]\n\x00")
	write(t, root, "c.txt", "[Go]\n\xff")
	write(t, root, "large.txt", "[Go]")
	if err := os.Truncate(filepath.Join(root, "large.txt"), (8<<20)+1); err != nil {
		t.Fatal(err)
	}
	got, more, err := Search(t.Context(), root, "[go]", true, 3, nil)
	want := []Match{{"a.txt", 2, 7, "界K[Go] [GO]"}, {"a.txt", 3, 3, "[go]"}}
	if err != nil || more || !slices.Equal(got, want) {
		t.Fatalf("matches = %v, %t, %v", got, more, err)
	}
	got, more, err = Search(t.Context(), root, "[go]", true, 1, nil)
	if err != nil || !more || !slices.Equal(got, want[:1]) {
		t.Fatalf("limit = %v, %t, %v", got, more, err)
	}
	got, more, err = Search(t.Context(), root, "", true, 1, nil)
	if err != nil || more || len(got) != 0 {
		t.Fatalf("empty = %v, %t, %v", got, more, err)
	}
}

func TestSearchEditorSnapshots(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join("src", "main.go")
	write(t, root, "a", "needle old")
	write(t, root, path, "disk\nneedle")
	write(t, root, "z", "\ufeffneedle end")
	calls := 0
	buffers := map[string]func() string{
		path: func() string {
			calls++
			return "\ufeffneedle\ninserted\n界Needle"
		},
		"z": nil,
	}
	got, more, err := Search(t.Context(), root, "main", false, 10, buffers)
	if calls != 0 || err != nil || more || !slices.Equal(got, []Match{{Path: path}}) {
		t.Fatalf("path match = %v, calls = %d, %v", got, calls, err)
	}
	got, more, err = Search(t.Context(), root, "needle", true, 10, buffers)
	want := []Match{{"a", 1, 1, "needle old"}, {path, 1, 4, "\ufeffneedle"}, {path, 3, 4, "界Needle"}, {"z", 1, 1, "needle end"}}
	if calls != 1 || err != nil || more || !slices.Equal(got, want) {
		t.Fatalf("text matches = %v, calls = %d, %v", got, calls, err)
	}
}

func TestEmptyAndOversizedSnapshotsDoNotFallBackToDisk(t *testing.T) {
	root := t.TempDir()
	write(t, root, "empty", "needle")
	write(t, root, "large", "needle")
	buffers := map[string]func() string{
		"empty": func() string { return "" },
		"large": func() string { return "needle" + strings.Repeat("x", maxBytes) },
	}
	got, more, err := Search(t.Context(), root, "needle", true, 10, buffers)
	if err != nil || more || len(got) != 0 {
		t.Fatalf("unexpected matches = %v, %v", got, err)
	}
}

func TestEditorPositions(t *testing.T) {
	root := t.TempDir()
	write(t, root, "file", "\ufeffone\rtwo\r\n三ONE\n\nOne")
	got, _, err := Search(t.Context(), root, "one", true, 10, nil)
	want := []Match{{"file", 1, 1, "one"}, {"file", 3, 4, "三ONE"}, {"file", 5, 1, "One"}}
	if err != nil || !slices.Equal(got, want) {
		t.Fatalf("editor positions = %v, %v", got, err)
	}
}

func TestLongLine(t *testing.T) {
	root := t.TempDir()
	before := strings.Repeat("界", 30000) + "x"
	write(t, root, "long", before+"needle"+strings.Repeat("字", 30000))
	got, _, err := Search(t.Context(), root, "needle", true, 10, nil)
	if err != nil || len(got) != 1 || got[0].Column != len(before)+1 {
		t.Fatalf("match = %v, %v", got, err)
	}
	if s := got[0].Text; !utf8.ValidString(s) || len(s) > 246 || !strings.Contains(s, "needle") {
		t.Fatalf("invalid preview %q", s)
	}
}

func TestCanceledAndMissingRoot(t *testing.T) {
	root := t.TempDir()
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, _, err := Search(ctx, root, "a", true, 10, nil); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled = %v", err)
	}
	if _, _, err := Search(t.Context(), filepath.Join(root, "missing"), "a", false, 1, nil); !os.IsNotExist(err) {
		t.Fatalf("missing = %v", err)
	}
}
