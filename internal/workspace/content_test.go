package workspace

import (
	"context"
	"errors"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"unicode/utf8"
)

func TestSearchContentOccurrences(t *testing.T) {
	root := t.TempDir()
	write(t, root, "a.txt", "\ufeff\t界[K]🍃[k]  \r\n[K]\r\n\r[k]")
	write(t, root, "b.bin", "[k]\x00")
	write(t, root, "c.bin", "[K]\xff")
	write(t, root, "vendor/test.txt", "[k]")
	want := []ContentMatch{
		{Path: "a.txt", Text: "界[K]🍃[k]", Line: 1, Column: 5, DisplayColumn: 3, Start: 3, End: 8, Length: 5},
		{Path: "a.txt", Text: "界[K]🍃[k]", Line: 1, Column: 14, DisplayColumn: 7, Start: 12, End: 15, Length: 3},
		{Path: "a.txt", Text: "[K]", Line: 2, Column: 1, DisplayColumn: 1, End: 3, Length: 3},
		{Path: "a.txt", Text: "[k]", Line: 4, Column: 1, DisplayColumn: 1, End: 3, Length: 3},
	}
	for _, n := range []int{0, 1, len(want), len(want) + 1} {
		got, more, err := SearchContent(t.Context(), root, "[k]", n, nil)
		if err != nil || more != (n < len(want)) || !slices.Equal(got, want[:min(n, len(want))]) {
			t.Fatalf("limit %d: got %+v, more=%v, err=%v", n, got, more, err)
		}
	}
	// The sidebar still reports just the first occurrence on a matching line.
	first, more, err := Search(t.Context(), root, "[k]", true, 3, nil)
	if err != nil || more || len(first) != 3 || first[0].Column != 5 || first[1].Line != 2 {
		t.Fatalf("sidebar: got %+v, more=%v, err=%v", first, more, err)
	}
}

func TestSearchContentPreview(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join("src", "draft.go")
	write(t, root, path, "disk")
	prefix := strings.Repeat("汉字🔎", 10000) + "abc"
	text := "unsaved\n" + prefix + "[gO]" + strings.Repeat("字", 10000) + "\n\t   x   "
	buffers := map[string]func() string{path: func() string { return text }}
	for _, query := range []string{"[go]", "  x  ", strings.Repeat("字", 100)} {
		got, _, err := SearchContent(t.Context(), root, query, 1, buffers)
		if err != nil || len(got) != 1 {
			t.Fatal(err, len(got))
		}
		hit := got[0]
		if hit.Path != path || !utf8.ValidString(hit.Text) || len(hit.Text) > 246 || hit.Start < 0 || hit.End > len(hit.Text) || hit.Start >= hit.End {
			t.Fatalf("invalid preview %+v", hit)
		}
		marked := hit.Text[hit.Start:hit.End]
		if !utf8.ValidString(marked) || !strings.HasPrefix(strings.ToLower(query), strings.ToLower(marked)) || len(query) < 100 && len(marked) != len(query) {
			t.Fatalf("expected %q, got %q in %+v", query, marked, hit)
		}
		if query == "[go]" && (hit.Line != 2 || hit.Column != len(prefix)+1 || hit.DisplayColumn != utf8.RuneCountInString(prefix)+1) {
			t.Fatalf("long line column %+v", hit)
		}
	}
	if got, more, err := SearchContent(t.Context(), root, "disk", 1, buffers); err != nil || more || len(got) != 0 {
		t.Fatalf("disk version should be shadowed: %+v, %v, %v", got, more, err)
	}
}

func TestSearchContentCancellationAndLimit(t *testing.T) {
	root := t.TempDir()
	write(t, root, "file", "test")
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	calls := 0
	buffers := map[string]func() string{"file": func() string { calls++; cancel(); return "test" }}
	if got, more, err := SearchContent(ctx, root, "", 10, buffers); err != nil || more || len(got) != 0 || calls != 0 {
		t.Fatal("empty search read a file")
	}
	if _, _, err := SearchContent(ctx, root, "test", 10, buffers); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancellation ignored: %v", err)
	}
	buffers["file"] = func() string { return strings.Repeat("A", maxBytes) }
	if got, more, err := SearchContent(t.Context(), root, "a", 300, buffers); err != nil || !more || len(got) != 300 || got[299].Column != 300 {
		t.Fatalf("dense matches: %d, %v, %v", len(got), more, err)
	}
}
