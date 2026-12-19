package app

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"

	"mte/internal/loc"
	"mte/internal/settings"
)

func TestUntitledFirstSave(t *testing.T) {
	a, tt := testApp(t, "")
	tt.Key(ui.Cmd, ui.KeyN)
	d := a.current()
	if !d.isUntitled() || d.modified() || d.preview.Peek() || !d.canSave() || !d.edit.Focused() {
		t.Fatal("new text file should be an empty focused editor", tt.Texts())
	}
	tt.Type("package main")
	tt.Key(ui.Cmd, ui.KeyN)
	if !a.current().isUntitled() || d.path == a.current().path || len(a.tabs.Peek()) != 2 || len(a.history.recent.Peek()) != 0 || len(a.quick.recent) != 0 {
		t.Fatal("drafts require distinct labels and must not become recent paths", tt.Texts())
	}
	tt.Key(ui.Cmd, ui.KeyW)
	if a.current() != d || !d.modified() || a.confirm.Peek() {
		t.Fatal("closing an untouched draft should return to the previous one")
	}
	dest := filepath.Join(t.TempDir(), "main.go")
	a.saveDialog = func(defaultName string) (string, error) {
		if filepath.Base(defaultName) != d.path {
			t.Errorf("unexpected suggested name %q", defaultName)
		}
		return dest, nil
	}
	tt.Key(ui.Cmd, ui.KeyS)
	until(t, tt, func() bool { return a.current() != nil && a.current().path == dest && !d.saving.Peek() })
	saved := a.current()
	if saved.isUntitled() || saved.modified() || saved.edit != d.edit || saved.language.Peek() != editor.LanguageNamed("Go") ||
		a.history.recent.Peek()[0].Path != dest || a.quick.recent[0] != dest {
		t.Fatal("draft was not converted into a regular document", tt.Texts())
	}
	checkBytes(t, saved, "package main")
	tt.Key(ui.Cmd, ui.KeyZ)
	if !saved.modified() || saved.edit.Buffer.String() != "" {
		t.Fatal("first save lost undo history or focus")
	}
	tt.Key(ui.Cmd, ui.KeyS)
	until(t, tt, func() bool { return !saved.modified() && !saved.saving.Peek() })
	checkBytes(t, saved, "")
}

func TestSaveAsSharedDocument(t *testing.T) {
	a, tt, d := openStatusFile(t, "old.txt", "\ufeffbody\r\n")
	path := filepath.Join(a.root.Peek(), "new.txt")
	tt.Type("draft ")
	tt.Key(ui.Cmd, ui.KeyBackslash)
	other := a.current()
	other.edit.Select(0, 2)
	a.saveDialog = func(s string) (string, error) {
		if s != d.path {
			t.Errorf("wrong initial path %q", s)
		}
		return path, nil
	}
	tt.Key(ui.Cmd|ui.Shift, ui.KeyS)
	until(t, tt, func() bool { return a.current().path == path && !d.saving.Peek() })
	views := a.tabs.viewsOf(d)
	if len(views) != 2 || views[0].path != path || views[1].path != path || views[0].edit != d.edit ||
		views[1].edit != other.edit || a.current().edit.SelectedText() != "dr" || d.modified() {
		t.Fatal("Save As failed to preserve shared document and view-local state")
	}
	checkBytes(t, d, "\ufeffbody\r\n")
	checkBytes(t, a.current(), "\ufeffdraft body\r\n")
	tt.Type("DR")
	tt.Key(ui.Cmd, ui.KeyS)
	until(t, tt, func() bool { return !a.current().modified() && !a.current().saving.Peek() })
	checkBytes(t, d, "\ufeffbody\r\n")
	checkBytes(t, a.current(), "\ufeffDRaft body\r\n")
}

func TestSaveAllWithSharedDraft(t *testing.T) {
	a, tt, d := openStatusFile(t, "a.txt", "a")
	tt.Type("edited ")
	tt.Key(ui.Cmd, ui.KeyN)
	tt.Type("draft")
	tt.Key(ui.Cmd, ui.KeyBackslash)
	path := filepath.Join(a.root.Peek(), "b.txt")
	calls := make(chan string, 3)
	a.saveDialog = func(s string) (string, error) {
		calls <- s
		return path, nil
	}
	if runtime.GOOS == "darwin" {
		tt.Key(ui.Cmd|ui.Alt, ui.KeyS)
	} else {
		tt.Key(ui.Cmd, ui.KeyK)
		tt.Key(0, ui.KeyS)
	}
	until(t, tt, func() bool { return a.current().path == path && !hasChanges(a.tabs.Peek()) })
	if len(calls) != 1 || filepath.Dir(<-calls) != a.root.Peek() || a.canSaveAll() || len(a.tabs.viewsOf(a.current())) != 2 {
		t.Fatal("expected a single save per resource and no pending edits")
	}
	checkBytes(t, d, "edited a")
	checkBytes(t, a.current(), "draft")
}

func TestDraftSaveDuringClose(t *testing.T) {
	a, tt := testApp(t, t.TempDir())
	tt.Key(ui.Cmd, ui.KeyN)
	tt.Type("unsaved")
	d := a.current()
	dest := filepath.Join(a.root.Peek(), "draft.txt")
	for _, path := range []string{"", filepath.Join(dest, "missing"), dest} {
		a.saveDialog = func(string) (string, error) { return path, nil }
		tt.Key(ui.Cmd, ui.KeyW)
		if !a.confirm.Peek() {
			t.Fatal("missing save confirmation")
		}
		click(t, tt, loc.Save())
		until(t, tt, func() bool { return !a.confirm.Peek() && !d.saving.Peek() })
		if path == dest {
			if a.current() != nil || len(a.tabs.Peek()) != 0 {
				t.Fatal("successful Save As must close the replacement tab", tt.Texts())
			}
		} else if a.current() != d || !d.isUntitled() || !d.modified() || d.edit.Buffer.String() != "unsaved" {
			t.Fatal("cancel or failed save lost edits")
		}
	}
	data, err := os.ReadFile(dest)
	if err != nil || string(data) != "unsaved" {
		t.Fatal("unexpected saved content", string(data), err)
	}
}

func TestSaveAsOpenTargetAndNameCollision(t *testing.T) {
	root := t.TempDir()
	name := loc.UntitledName("1")
	write(t, root, name, "on disk")
	a, tt, c := preferenceApp(t, root, settings.Store{})
	d := openPreferenceFile(t, a, tt, name)
	tt.Key(ui.Cmd, ui.KeyN)
	draft := a.current()
	tt.Type("new")
	a.saveDialog = func(string) (string, error) { return d.path, nil }
	c.Post(a.saveAsCurrent)
	until(t, tt, func() bool { return tt.HasText(loc.SaveTargetOpen(name)) })
	if !draft.isUntitled() || !draft.modified() || d.modified() || d.edit.Buffer.String() != "on disk" {
		t.Fatal("another open buffer was replaced")
	}
	checkBytes(t, d, "on disk")
}

func TestSaveMultipleDraftsCancelClose(t *testing.T) {
	a, tt, c := preferenceApp(t, t.TempDir(), settings.Store{})
	tt.Key(ui.Cmd, ui.KeyN)
	tt.Type("first")
	first := a.current()
	tt.Key(ui.Cmd, ui.KeyN)
	tt.Type("second")
	second := a.current()
	tt.Key(ui.Cmd, ui.KeyN)
	keep := a.current()
	firstPath := filepath.Join(a.root.Peek(), "first.txt")
	canceled := make(chan struct{}, 1)
	a.saveDialog = func(s string) (string, error) {
		if filepath.Base(s) == first.path {
			return firstPath, nil
		}
		canceled <- struct{}{}
		return "", nil
	}
	c.Post(func() { a.closeOthers(keep) })
	until(t, tt, func() bool { return a.confirm.Peek() })
	if len(a.pending) != 2 {
		t.Fatal("both edited drafts require confirmation")
	}
	click(t, tt, loc.SaveAll())
	until(t, tt, func() bool { return len(canceled) != 0 && !second.saving.Peek() })
	if len(a.tabs.Peek()) != 3 || a.current() != keep || first.modified() || !second.modified() || !second.isUntitled() {
		t.Fatal("cancel should leave every tab open and preserve the remaining edits")
	}
	checkBytes(t, a.tabs.Peek()[0], "first")
	if a.tabs.Peek()[0].path != firstPath || second.edit.Buffer.String() != "second" {
		t.Fatal("saved document or pending draft was lost")
	}
}
