package app

import (
	"errors"
	"maps"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"

	"mte/internal/settings"
	"mte/internal/workspace"
)

func inspectReplacementsForTest(t *testing.T, a *app, tt *ui.Tester, c *ui.Context, query, replacement string, opts workspace.SearchOptions, hits []workspace.ContentMatch, during func()) (map[string]int, error) {
	t.Helper()
	var counts map[string]int
	var result error
	done := false
	c.Post(func() {
		a.inspectSearchReplacements(t.Context(), a.root.Peek(), query, replacement, opts, hits, func(got map[string]int, err error) {
			if ui.Current() != c || done {
				t.Error("callback on wrong context or repeated")
			}
			counts, result, done = got, err, true
		})
		if during != nil {
			during()
		}
	})
	until(t, tt, func() bool { return done })
	return counts, result
}

func TestSearchInspectReplacements(t *testing.T) {
	root := t.TempDir()
	const first, second, third = "FOO1 foo2\r\n", "Foo3\r\nfoo4\r", "fOO5 fOo6\nFOO7"
	write(t, root, "a.txt", first)
	write(t, root, "b.txt", second)
	write(t, root, "c.txt", third)
	a, tt, c := preferenceApp(t, root, settings.Store{})
	d := openPreferenceFile(t, a, tt, "a.txt")
	tt.Type("FoO0 ")
	const query, replacement = "foo([0-9])", "foo$1"
	opts := workspace.SearchOptions{Regex: true, PreserveCase: true}
	hits, more, err := workspace.SearchWithOptions(t.Context(), root, query, opts, resultLimit, map[string]func() string{"a.txt": d.edit.Buffer.Snapshot().String})
	if err != nil || more || len(hits) != 8 {
		t.Fatal(hits, more, err)
	}
	before := revision(d)
	got, err := inspectReplacementsForTest(t, a, tt, c, query, replacement, opts, hits, nil)
	if err != nil || !maps.Equal(got, map[string]int{"a.txt": 1, "b.txt": 0, "c.txt": 2}) {
		t.Fatalf("counts %v, error %v", got, err)
	}
	if len(a.tabs.Peek()) != 1 || before != revision(d) {
		t.Fatal("inspection opened tabs or changed the unsaved document")
	}
	if err := runSearchReplacement(t, a, tt, c, query, replacement, opts, hits, nil); err != nil {
		t.Fatal(err)
	}
	var raw strings.Builder
	if _, err := d.edit.Buffer.WriteTo(&raw); err != nil || raw.String() != "Foo0 "+first {
		t.Fatalf("live editor %q, error %v", raw.String(), err)
	}
	if len(a.tabs.Peek()) != 2 || a.current().title() != "c.txt" || a.current().edit.Buffer.String() != "foo5 foo6\nFOO7" {
		t.Fatal("applied files disagree with the counts", tt.Texts())
	}
	checkBytes(t, d, first)
	checkBytes(t, a.current(), third)
}

func TestSearchInspectUnchanged(t *testing.T) {
	root := t.TempDir()
	write(t, root, "a.txt", "aaa\r\n")
	a, tt, c := preferenceApp(t, root, settings.Store{})
	opts := workspace.SearchOptions{Regex: true}
	for _, tc := range []struct{ query, replacement string }{
		{"(a+)", "$1"},
		{"^", ""},
		{"aa|(a)", "$1$1$1"}, // Adjacent edits reconstruct the original line.
	} {
		hits, _, err := workspace.SearchWithOptions(t.Context(), root, tc.query, opts, resultLimit, nil)
		if err != nil || len(hits) == 0 {
			t.Fatal(hits, err)
		}
		counts, err := inspectReplacementsForTest(t, a, tt, c, tc.query, tc.replacement, opts, hits, nil)
		if err != nil || !maps.Equal(counts, map[string]int{"a.txt": 0}) {
			t.Fatalf("%+v: counts %v, error %v", tc, counts, err)
		}
		if err := runSearchReplacement(t, a, tt, c, tc.query, tc.replacement, opts, hits, nil); err != nil || len(a.tabs.Peek()) != 0 {
			t.Fatalf("%+v: unchanged file opened or replace failed: %v", tc, err)
		}
	}
}

func TestSearchInspectStale(t *testing.T) {
	root := t.TempDir()
	write(t, root, "a.txt", "cat")
	a, tt, c := preferenceApp(t, root, settings.Store{})
	d := openPreferenceFile(t, a, tt, "a.txt")
	opts := workspace.SearchOptions{}
	hits, _, err := workspace.SearchWithOptions(t.Context(), root, "cat", opts, resultLimit, nil)
	if err != nil || len(hits) != 1 {
		t.Fatal(hits, err)
	}
	counts, err := inspectReplacementsForTest(t, a, tt, c, "cat", "cat", opts, hits, func() {
		d.edit.Buffer.Edit(editor.Edit{Start: 3, End: 3, Text: "!"})
	})
	if !errors.Is(err, errSearchStale) || counts != nil || d.edit.Buffer.String() != "cat!" {
		t.Fatalf("stale inspection: %v, %v", counts, err)
	}
}
