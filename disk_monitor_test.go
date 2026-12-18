package main

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"mte/internal/loc"
	"mte/internal/settings"
	"mte/internal/textfile"
)

func TestAutoSaveDelayAndDraft(t *testing.T) {
	root := t.TempDir()
	write(t, root, "note.txt", "body")
	a, tt, c := preferenceApp(t, root, settings.Store{})
	d := openPreferenceFile(t, a, tt, "note.txt")
	tt.Type("a")
	tt.Advance(2 * time.Second)
	if !d.modified() || a.pref(autoSave) != "off" {
		t.Fatal("auto save must default to off")
	}
	checkBytes(t, d, "body")
	c.Post(func() {
		a.changePreference(workspaceScope, autoSave, "onWindowChange")
		a.toggleAutoSave()
		a.toggleAutoSave()
		a.changePreference(workspaceScope, autoSaveDelay, "500")
	})
	tt.Frame()
	if a.pref(autoSave) != "afterDelay" || a.prefs.value(autoSave, userScope) != "off" {
		t.Fatal("toggling should honor the active workspace override")
	}
	tt.Advance(330 * time.Millisecond)
	tt.Type("b")
	tt.Advance(330 * time.Millisecond)
	checkBytes(t, d, "body")
	tt.Advance(250 * time.Millisecond)
	until(t, tt, func() bool { return !d.saving.Peek() && !d.modified() })
	checkBytes(t, d, "abbody")
	tt.Key(ui.Cmd, ui.KeyN)
	tt.Type("draft")
	tt.Advance(time.Second)
	draft := a.current()
	if !draft.isUntitled() || !draft.modified() || draft.saving.Peek() {
		t.Fatal("delay must not open a Save As dialog for a draft")
	}
	path := filepath.Join(root, "saved.txt")
	a.saveDialog = func(string) (string, error) { return path, nil }
	tt.Key(ui.Cmd, ui.KeyS)
	until(t, tt, func() bool { return a.current().path == path })
	tt.Type(" done")
	tt.Advance(time.Second)
	until(t, tt, func() bool { return !a.current().modified() })
	checkBytes(t, a.current(), "draft done")
}

func TestAutoSaveOnFocusAndWindow(t *testing.T) {
	for _, mode := range []string{"onFocusChange", "onWindowChange"} {
		t.Run(mode, func(t *testing.T) {
			root := t.TempDir()
			write(t, root, "one.txt", "one")
			write(t, root, "two.txt", "two")
			a, tt, c := preferenceApp(t, root, settings.Store{})
			c.Post(func() { a.changePreference(userScope, autoSave, mode) })
			tt.Frame()
			one := openPreferenceFile(t, a, tt, "one.txt")
			tt.Type("X")
			two := openPreferenceFile(t, a, tt, "two.txt")
			if mode == "onFocusChange" {
				until(t, tt, func() bool { return !one.modified() && !one.saving.Peek() })
				checkBytes(t, one, "Xone")
			} else if !one.modified() {
				t.Fatal("onWindowChange should not save on tab switch")
			}
			tt.Type("Y")
			tt.SetWindowActive(false)
			until(t, tt, func() bool { return !hasChanges(a.tabs.Peek()) })
			checkBytes(t, one, "Xone")
			checkBytes(t, two, "Ytwo")
		})
	}
}

func TestExternalReloadAndDeletedFile(t *testing.T) {
	a, tt, d := openStatusFile(t, "data.txt", "before\n")
	tt.Key(ui.Cmd, ui.KeyBackslash)
	if len(a.tabs.viewsOf(d)) != 2 {
		t.Fatal("expected split views")
	}
	write(t, a.root.Peek(), d.title(), "\ufeffafter\r\n")
	tt.Advance(2 * time.Second)
	until(t, tt, func() bool { return d.buffer.String() == "after\n" })
	if d.modified() || d.encoding.Peek() != textfile.UTF8BOM || d.endingLabel() != "CRLF" || a.current().buffer != d.buffer {
		t.Fatal("external reload lost format or split context")
	}
	a.current().edit.Select(0, 0)
	tt.Type("X")
	tt.Key(ui.Cmd, ui.KeyS)
	until(t, tt, func() bool { return !d.modified() && !d.saving.Peek() })
	checkBytes(t, d, "\ufeffXafter\r\n")
	if err := os.Remove(d.path); err != nil {
		t.Fatal(err)
	}
	tt.SetWindowActive(false)
	tt.SetWindowActive(true)
	until(t, tt, func() bool { return d.modified() && tt.HasText(loc.DiskMissing()) })
	if d.buffer.String() != "Xafter\n" {
		t.Fatal("must retain local copy of deleted file")
	}
	a.saveDialog = func(string) (string, error) { return d.path, nil }
	click(t, tt, loc.DiskSaveCopy())
	until(t, tt, func() bool { return !d.saving.Peek() && !d.modified() })
	checkBytes(t, d, "\ufeffXafter\r\n")
}

func TestDiskConflictActions(t *testing.T) {
	for _, action := range []string{"reload", "overwrite", "stale", "dismiss"} {
		t.Run(action, func(t *testing.T) {
			a, tt, d := openStatusFile(t, "test.txt", "base")
			tt.Type("local ")
			write(t, a.root.Peek(), d.title(), "disk")
			tt.Key(ui.Cmd, ui.KeyS)
			until(t, tt, func() bool { return tt.HasText(loc.FilesSaveFailed(d.title())) })
			click(t, tt, loc.DiskCompare())
			until(t, tt, a.disk.dialogOpen)
			diff := a.disk.conflict.Peek().diff
			if diff.Old.String() != "disk" || diff.New.String() != "local base" || diff.Editable {
				t.Fatal("comparison should show disk and editor in that order")
			}
			tt.Resize(740, 430)
			switch action {
			case "dismiss":
				tt.Key(0, ui.KeyEscape)
				if a.disk.dialogOpen() || !d.modified() || d.buffer.String() != "local base" {
					t.Fatal("dismiss lost edits")
				}
				checkBytes(t, d, "disk")
			case "reload":
				click(t, tt, loc.DiskUseVersion())
				until(t, tt, func() bool { return !d.modified() })
				if d.buffer.String() != "disk" {
					t.Fatal("revert did not load disk")
				}
				checkBytes(t, d, "disk")
			case "overwrite":
				click(t, tt, loc.DiskOverwrite())
				until(t, tt, func() bool { return !d.saving.Peek() && !d.modified() })
				checkBytes(t, d, "local base")
			case "stale":
				write(t, a.root.Peek(), d.title(), "changed again")
				click(t, tt, loc.DiskOverwrite())
				until(t, tt, func() bool { return !d.saving.Peek() && tt.HasText(loc.FilesSaveFailed(d.title())) })
				if !d.modified() {
					t.Fatal("stale comparison overwrote newer revision")
				}
				checkBytes(t, d, "changed again")
			}
		})
	}
}

func TestDiskChangedBeforeAutoSave(t *testing.T) {
	root := t.TempDir()
	write(t, root, "note.txt", "before")
	a, tt, c := preferenceApp(t, root, settings.Store{})
	d := openPreferenceFile(t, a, tt, "note.txt")
	c.Post(func() { a.changePreference(userScope, autoSave, "afterDelay") })
	tt.Frame()
	tt.Type("mine ")
	tt.SetWindowActive(false)
	write(t, root, d.title(), "external")
	tt.SetWindowActive(true)
	until(t, tt, func() bool { return tt.HasText(loc.DiskCompare()) })
	tt.Advance(2 * time.Second)
	if !d.modified() || d.buffer.String() != "mine before" || a.disk.dialogOpen() {
		t.Fatal("auto save discarded or replaced edits")
	}
	checkBytes(t, d, "external")
}
