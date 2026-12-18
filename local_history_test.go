package main

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"

	"mte/internal/loc"
	"mte/internal/settings"
	"mte/internal/textfile"
)

func TestLocalHistorySelectRestoreAndUndo(t *testing.T) {
	root := t.TempDir()
	const original = "\ufeffone\r\ntwo\n"
	write(t, root, "notes.txt", original)
	a, tt, c := preferenceApp(t, root, settings.Store{Dir: t.TempDir()})
	d := openPreferenceFile(t, a, tt, "notes.txt")
	tt.Type("first ")
	c.Post(func() { a.saveEncoded(d, textfile.UTF8, nil) })
	until(t, tt, func() bool { return !d.saving.Peek() && !d.modified() })
	tt.Type("second ")
	tt.Key(ui.Cmd, ui.KeyS)
	until(t, tt, func() bool { return !d.saving.Peek() && !d.modified() })
	checkBytes(t, d, "first second one\r\ntwo\n")
	tt.Key(ui.Cmd, ui.KeyBackslash)
	view := a.current()
	tt.Key(ui.Cmd|ui.Shift, ui.KeyP)
	tt.Type("local history")
	tt.Key(0, ui.KeyEnter)
	until(t, tt, func() bool { return tt.HasText(loc.LocalHistoryRestore()) })
	if a.canRunMenu(false) || !tt.HasText(loc.LocalHistoryPrevious()+" · UTF-8 ·") {
		t.Fatal("wrong default version", tt.Texts())
	}
	tt.Key(0, ui.KeyDown)
	until(t, tt, func() bool { return tt.HasText(loc.LocalHistoryPrevious() + " · UTF-8 BOM ·") })
	tt.Resize(740, 430)
	click(t, tt, loc.LocalHistoryRestore())
	until(t, tt, func() bool { return a.localHistory.Peek() == nil && !view.saving.Peek() })
	checkBytes(t, d, original)
	if d.modified() || view.encoding.Peek() != textfile.UTF8BOM || d.buffer.String() != "one\ntwo\n" || !d.buffer.MixedLineEndings() {
		t.Fatal("restore did not update both views", tt.Texts())
	}
	entries, err := textfile.LocalHistory(a.historyDirectory(), d.path)
	if err != nil || len(entries) != 3 {
		t.Fatal(entries, err)
	}
	if _, s, err := entries[0].Read(); err != nil || s != "first second one\r\ntwo\n" {
		t.Fatal("missing pre-restore version", s, err)
	}
	tt.Key(ui.Cmd, ui.KeyZ)
	if !view.modified() || d.buffer.String() != "first second one\ntwo\n" {
		t.Fatal("restore must be undoable", d.buffer.String(), tt.Texts())
	}
	if len(tt.Untracked()) > 0 || len(tt.StaticEffects()) > 0 {
		t.Fatal(tt.Untracked(), tt.StaticEffects())
	}
}

func TestLocalHistoryDirtyDiskAndDisabled(t *testing.T) {
	root, dir := t.TempDir(), t.TempDir()
	write(t, root, "note.txt", "disk")
	a, tt, c := preferenceApp(t, root, settings.Store{Dir: dir})
	d := openPreferenceFile(t, a, tt, "note.txt")
	open := func() {
		c.Post(func() { a.showLocalHistory(d) })
		until(t, tt, func() bool { return a.localHistory.Peek() == d })
	}
	open()
	until(t, tt, func() bool { return tt.HasText(loc.LocalHistoryEmpty()) })
	tt.Key(0, ui.KeyEscape)
	until(t, tt, func() bool { return a.localHistory.Peek() == nil })
	tt.Type("new ")
	tt.Key(ui.Cmd, ui.KeyS)
	until(t, tt, func() bool { return !d.modified() && !d.saving.Peek() })
	tt.Type("draft ")
	open()
	until(t, tt, func() bool { return tt.HasText(loc.LocalHistoryDirty()) })
	if btn, ok := tt.AccessByRole(ui.RoleButton, loc.LocalHistoryRestore()); !ok || !btn.Disabled {
		t.Fatal("dirty file was restorable", tt.Texts())
	}
	click(t, tt, loc.Cancel())
	tt.Key(ui.Cmd, ui.KeyZ)
	if d.modified() {
		t.Fatal("closing comparison should restore focus")
	}
	open()
	until(t, tt, func() bool { return tt.HasText(loc.LocalHistoryRestore()) })
	write(t, root, "note.txt", "external")
	click(t, tt, loc.LocalHistoryRestore())
	until(t, tt, func() bool { return !d.saving.Peek() && tt.HasText(loc.LocalHistoryStale()) })
	checkBytes(t, d, "external")
	c.Post(func() { a.changePreference(userScope, localHistoryEnabled, "false") })
	tt.Frame()
	if a.canShowLocalHistory(d) || a.historyDirectory() != "" {
		t.Fatal("local history still enabled")
	}
	if files, err := os.ReadDir(filepath.Join(dir, "local-history")); err != nil || len(files) != 1 {
		t.Fatal("failed restore created history", files, err)
	}
}
