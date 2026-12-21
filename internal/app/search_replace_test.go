package app

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"

	"mte/internal/settings"
	"mte/internal/textfile"
	"mte/internal/workspace"
)

// The extra action, if any, runs after the UI hands snapshots to the worker
// but before the UI processes its response, without relying on timing.
func runSearchReplacement(t *testing.T, a *app, tt *ui.Tester, c *ui.Context, query, replacement string, opts workspace.SearchOptions, hits []workspace.ContentMatch, during func()) error {
	t.Helper()
	var result error
	done := false
	c.Post(func() {
		a.replaceSearchMatches(a.root.Peek(), query, replacement, opts, hits, func(err error) {
			if ui.Current() != c || done {
				t.Error("callback on wrong context or repeated")
			}
			result, done = err, true
		})
		if during != nil {
			during()
		}
	})
	until(t, tt, func() bool { return done })
	return result
}

func TestSearchReplaceSelectedMatches(t *testing.T) {
	root := t.TempDir()
	const first, second = "x1 x2 x3\n", "\ufeff前 x4 x5\r\nx6\r"
	write(t, root, "a.txt", first)
	write(t, root, "b.txt", second)
	a, tt, c := preferenceApp(t, root, settings.Store{})
	d := openPreferenceFile(t, a, tt, "a.txt")
	tt.Type("draft ")
	const query = `x([0-9])`
	opts := workspace.SearchOptions{Regex: true}
	hits, more, err := workspace.SearchWithOptions(t.Context(), root, query, opts, resultLimit, map[string]func() string{"a.txt": d.edit.Buffer.Snapshot().String})
	if err != nil || more || len(hits) != 6 {
		t.Fatalf("search: %v %v %v", hits, more, err)
	}
	// Leave the second occurrence in the live editor unchanged.
	hits = append(hits[:1], hits[2:]...)
	if err = runSearchReplacement(t, a, tt, c, query, "item-$1", opts, hits, nil); err != nil {
		t.Fatal(err)
	}
	if len(a.tabs.Peek()) != 2 || a.tabs.Peek()[0] != d || !d.modified() || d.preview.Peek() || d.edit.Buffer.String() != "draft item-1 x2 item-3\n" {
		t.Fatal("live editor was replaced or lost edits", tt.Texts())
	}
	b := a.tabs.Peek()[1]
	if b.encoding.Peek() != textfile.UTF8BOM || !b.modified() || b.preview.Peek() || b.edit.Buffer.String() != "前 item-4 item-5\nitem-6\n" {
		t.Fatal("new tab", tt.Texts())
	}
	checkBytes(t, d, first)
	checkBytes(t, b, second)
	if !d.edit.Buffer.Undo() || d.edit.Buffer.String() != "draft "+first || !d.edit.Buffer.Undo() || d.modified() {
		t.Fatal("replacement was not a single undo step on top of the previous edits")
	}
	if !b.edit.Buffer.Undo() || b.modified() || !b.edit.Buffer.Redo() {
		t.Fatal("closed file did not keep its original undo state")
	}
	// Saving explicitly should still use the source encoding and mixed endings.
	tt.Key(ui.Cmd, ui.KeyS)
	until(t, tt, func() bool { return !b.modified() && !b.saving.Peek() })
	checkBytes(t, b, "\ufeff前 item-4 item-5\r\nitem-6\r")
}

func TestSearchReplaceStaleBatch(t *testing.T) {
	root := t.TempDir()
	write(t, root, "a.txt", "cat")
	write(t, root, "b.txt", "cat old")
	a, tt, c := preferenceApp(t, root, settings.Store{})
	// Pause the background disk poller so slow file I/O does not advance
	// the virtual clock past its poll interval and auto-reload a.txt.
	tt.SetWindowActive(false)
	d := openPreferenceFile(t, a, tt, "a.txt")
	hits, _, err := workspace.SearchWithOptions(t.Context(), root, "cat", workspace.SearchOptions{}, resultLimit, nil)
	if err != nil || len(hits) != 2 {
		t.Fatal(hits, err)
	}
	replace := func(during func()) error {
		return runSearchReplacement(t, a, tt, c, "cat", "dog", workspace.SearchOptions{}, hits, during)
	}
	// The same match at the same position with a changed preview is stale.
	write(t, root, "b.txt", "cat new")
	if err := replace(nil); !errors.Is(err, errSearchStale) || d.modified() || len(a.tabs.Peek()) != 1 {
		t.Fatalf("partial or stale replacement: %v", err)
	}
	// The changed line need not be visible in the matching preview.
	write(t, root, "b.txt", "cat old\nmore text")
	if err := replace(nil); !errors.Is(err, errSearchStale) || d.modified() || len(a.tabs.Peek()) != 1 {
		t.Fatalf("accepted a stale file with an identical preview: %v", err)
	}
	write(t, root, "b.txt", "cat old")
	write(t, root, "a.txt", "external update")
	if err := replace(nil); !errors.Is(err, textfile.ErrChanged) || d.modified() {
		t.Fatalf("used an editor whose file changed on disk: %v", err)
	}
	write(t, root, "a.txt", "cat")
	d.saving.Set(true)
	if err := replace(nil); err == nil {
		t.Fatal("replaced a saving document")
	}
	d.saving.Set(false)
	d.edit.ReadOnly = true
	if err := replace(nil); err == nil {
		t.Fatal("replaced a read-only editor")
	}
	d.edit.ReadOnly = false
	if err := replace(func() { d.edit.Buffer.Edit(editor.Edit{Start: 3, End: 3, Text: "!"}) }); !errors.Is(err, errSearchStale) || d.edit.Buffer.String() != "cat!" || len(a.tabs.Peek()) != 1 {
		t.Fatalf("late replacement changed user edits: %v", err)
	}
	checkBytes(t, d, "cat")
}

func TestSearchReplaceWorkspaceChanged(t *testing.T) {
	root, next := t.TempDir(), t.TempDir()
	write(t, root, "a.txt", "cat")
	write(t, next, "a.txt", "cat")
	a, tt, c := preferenceApp(t, root, settings.Store{})
	hits, _, err := workspace.SearchWithOptions(t.Context(), root, "cat", workspace.SearchOptions{}, 1, nil)
	if err != nil || len(hits) != 1 {
		t.Fatal(hits, err)
	}
	err = runSearchReplacement(t, a, tt, c, "cat", "", workspace.SearchOptions{}, hits, func() { a.openPath(next) })
	if !errors.Is(err, errSearchStale) || a.root.Peek() != next || len(a.tabs.Peek()) != 0 {
		t.Fatal("late replacement after switching workspace", err)
	}
}

func TestSearchReplaceClosedReadOnly(t *testing.T) {
	root := t.TempDir()
	write(t, root, "a.txt", "cat cat")
	a, tt, c := preferenceApp(t, root, settings.Store{})
	hits, _, err := workspace.SearchWithOptions(t.Context(), root, "cat", workspace.SearchOptions{}, resultLimit, nil)
	if err != nil || len(hits) != 2 {
		t.Fatal(hits, err)
	}
	replace := func() error {
		return runSearchReplacement(t, a, tt, c, "cat", "", workspace.SearchOptions{}, hits[1:], nil)
	}
	path := filepath.Join(root, "a.txt")
	if err := os.Chmod(path, 0444); err != nil {
		t.Fatal(err)
	}
	if err := replace(); err == nil || len(a.tabs.Peek()) != 0 {
		t.Fatal("opened a read-only file for editing")
	}
	if err := os.Chmod(path, 0644); err != nil {
		t.Fatal(err)
	}
	if err := replace(); err != nil || len(a.tabs.Peek()) != 1 || a.current().edit.Buffer.String() != "cat " {
		t.Fatalf("single deletion failed: %v", err)
	}
	checkBytes(t, a.current(), "cat cat")
}
