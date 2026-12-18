package workspace

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestQuickFilesRanking(t *testing.T) {
	root := t.TempDir()
	for _, name := range []string{
		"a/f_b_a_r.go", "b/myFBar.go", "c/FBar.go", "d/fbar.go", "e/FBar",
		"fbarDir/config.go", "src/配置文件.go", "other/bar.go",
	} {
		write(t, root, name, "\x00fbar")
	}
	idx, err := NewQuickIndex(t.Context(), root)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		query string
		limit int
		want  []string
		more  bool
	}{
		{"FBAR", 6, []string{"e/FBar", "c/FBar.go", "d/fbar.go", "b/myFBar.go", "fbarDir/config.go", "a/f_b_a_r.go"}, false},
		{"fbar", 2, []string{"e/FBar", "c/FBar.go"}, true},
		{" C/fBar.GO ", 1, []string{"c/FBar.go"}, false},
		{"sr/配文", 1, []string{"src/配置文件.go"}, false},
		{"件配", 1, nil, false},
		{"", 2, []string{"a/f_b_a_r.go", "b/myFBar.go"}, true},
		{"", 0, nil, true},
	} {
		got, more, err := idx.Search(t.Context(), tc.query, tc.limit)
		for i := range got {
			got[i] = filepath.ToSlash(got[i])
		}
		if err != nil || more != tc.more || !slices.Equal(got, tc.want) {
			t.Errorf("query=%q limit=%d: got %q, more=%v, err=%v", tc.query, tc.limit, got, more, err)
		}
	}
}

func TestQuickIndexSnapshot(t *testing.T) {
	root := t.TempDir()
	write(t, root, "Old.go", "")
	idx, err := NewQuickIndex(t.Context(), root)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(filepath.Join(root, "Old.go"), filepath.Join(root, "New.go")); err != nil {
		t.Fatal(err)
	}
	got, more, err := idx.Search(t.Context(), "go", 300)
	if err != nil || more || !slices.Equal(got, []string{"Old.go"}) {
		t.Fatalf("cached search: %q, more=%v, err=%v", got, more, err)
	}
	got, more, err = QuickFiles(t.Context(), root, "go", 300)
	if err != nil || more || !slices.Equal(got, []string{"New.go"}) {
		t.Fatalf("fresh search: %q, more=%v, err=%v", got, more, err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, _, err := idx.Search(ctx, "go", 300); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled cached search: %v", err)
	}
}

func TestQuickIndexSearchBeyondLimit(t *testing.T) {
	idx := &QuickIndex{}
	for i := range 301 {
		idx.add(fmt.Sprintf("g%03d.go", i))
	}
	idx.add("z/go")
	target := filepath.Join("z", "go")
	for _, query := range []string{"", "g", "go"} {
		got, more, err := idx.Search(t.Context(), query, 300)
		if err != nil || !more || len(got) != 300 {
			t.Fatalf("query %q: count=%d, more=%v, err=%v", query, len(got), more, err)
		}
		if query != "go" && slices.Contains(got, target) {
			t.Fatalf("late match broke a tie for %q", query)
		}
		if query == "go" && got[0] != target {
			t.Fatalf("missing late exact match: first=%q", got[0])
		}
	}
}

func BenchmarkQuickIndex100K(b *testing.B) {
	idx := &QuickIndex{}
	extensions := []string{"go", "ts", "json", "md"}
	for i := range 100_000 {
		idx.add(fmt.Sprintf("src/Module%03d/UserService%06d.%s", i/1000, i, extensions[i%len(extensions)]))
	}
	for _, query := range []string{"go", "usrvc", "missing"} {
		b.Run(query, func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				if _, _, err := idx.Search(b.Context(), query, 300); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}

func TestQuickFilesTraversal(t *testing.T) {
	root := t.TempDir()
	for _, name := range []string{".git/config", "node_modules/lib.go", "build/output.go", "src/app.go"} {
		write(t, root, name, "")
	}
	if err := os.Symlink("src", filepath.Join(root, "alias")); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	got, more, err := QuickFiles(t.Context(), root, "", 1)
	if err != nil || more || !slices.Equal(got, []string{filepath.Join("src", "app.go")}) {
		t.Fatalf("got %q, more=%v, err=%v", got, more, err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, _, err := QuickFiles(ctx, root, "go", 3); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancellation: %v", err)
	}
}
