package app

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
	// Exactly the pre-edit baseline and the last successful save. A failed
	// restore must not add either a third entry or a duplicate baseline.
	if files, err := os.ReadDir(filepath.Join(dir, "local-history")); err != nil || len(files) != 2 {
		t.Fatal("failed restore created history", files, err)
	}
}

func TestLocalHistoryPreferencesAndExclusions(t *testing.T) {
	root := t.TempDir()
	store := settings.Store{Dir: t.TempDir()}
	if err := store.Save("", settings.Values{localHistoryExclude: `{"**/*.secret":true}`}); err != nil {
		t.Fatal(err)
	}
	if err := store.Save(root, settings.Values{localHistorySize: "512", localHistoryCount: "5", localHistoryWindow: "0", localHistoryExclude: `{"folder/ignored":true}`}); err != nil {
		t.Fatal(err)
	}
	a, _, _ := preferenceApp(t, root, store)
	p := a.captureHistory(filepath.Join(root, "note.txt"))
	if p == nil || p.MaxSize != 512<<10 || p.MaxEntries != 5 || p.MergeWindow != 0 {
		t.Fatal(p)
	}
	for _, f := range []string{"doc.secret", "folder/ignored", "folder/doc.secret", ".git/config"} {
		if a.captureHistory(filepath.Join(root, f)) != nil {
			t.Fatal("missed exclusion", f)
		}
	}
}

func TestLocalHistoryNumericPreferences(t *testing.T) {
	root := t.TempDir()
	store := settings.Store{Dir: t.TempDir()}
	if err := store.Save("", settings.Values{localHistorySize: "4097", localHistoryCount: "oops", localHistoryWindow: "-1"}); err != nil {
		t.Fatal(err)
	}
	a, tt, c := preferenceApp(t, root, store)
	if a.pref(localHistorySize) != "256" || a.pref(localHistoryCount) != "50" || a.pref(localHistoryWindow) != "10" {
		t.Fatal("invalid settings should fall back to defaults")
	}
	c.Post(func() { a.openSettingsAt(localHistoryCount) })
	tt.Frame()
	box, ok := tt.AccessByRole(ui.RoleGroup, loc.LocalHistoryCount())
	if !ok {
		t.Fatal("missing history count input", tt.Texts())
	}
	tt.ClickAt(ui.Point{X: box.Bounds.X + 20, Y: box.Bounds.Center().Y})
	for _, tc := range []struct{ value, want string }{
		{"1", "1"}, {"513", "1"}, {"512", "512"}, {"0", "512"}, {"bad", "512"}, {"73", "73"},
	} {
		tt.Key(ui.Cmd, ui.KeyA)
		tt.Type(tc.value)
		if actual := a.pref(localHistoryCount); actual != tc.want {
			t.Fatalf("%q: got %s, want %s", tc.value, actual, tc.want)
		}
	}
	a.prefs.wait()
	if got := newConfiguredApp(root, store).pref(localHistoryCount); got != "73" {
		t.Fatal("did not persist custom count", got)
	}
	if len(tt.Untracked()) > 0 || len(tt.StaticEffects()) > 0 {
		t.Fatal(tt.Untracked(), tt.StaticEffects())
	}
}
