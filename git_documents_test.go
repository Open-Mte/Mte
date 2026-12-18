package main

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"

	"mte/internal/settings"
	"mte/internal/textfile"
)

func TestRefreshGitDocuments(t *testing.T) {
	root := t.TempDir()
	write(t, root, "gone.txt", "gone")
	write(t, root, "same.txt", "unchanged\r\n")
	write(t, root, "note.txt", "\ufefffirst\r\nold\r\n")
	a, tt, c := preferenceApp(t, root, settings.Store{})
	open := func(name string) *document {
		c.Post(func() { a.openFile(filepath.Join(root, name), 0, 0) })
		until(t, tt, func() bool { return a.current() != nil && a.current().title() == name })
		return a.current()
	}
	gone := open("gone.txt")
	same := open("same.txt")
	tt.Type("x")
	tt.Key(ui.Cmd, ui.KeyZ)
	note := open("note.txt")
	click(t, tt, "自动换行")
	note.edit.GoTo(editor.Pos{Col: 2})
	if err := os.Remove(gone.path); err != nil {
		t.Fatal(err)
	}
	write(t, root, "note.txt", "first\nnew\n")
	done := false
	c.Post(func() { a.refreshGitDocuments(root, func() { done = true }) })
	until(t, tt, func() bool { return done })
	if len(a.tabs.Peek()) != 2 || a.tabs.Peek()[0] != same || a.current() != note || !same.edit.Buffer.CanRedo() {
		t.Fatal("unexpected tab, selection or undo history change")
	}
	if note.modified() || note.edit.Buffer.String() != "first\nnew\n" ||
		note.encoding.Peek() != textfile.UTF8 || !tt.HasExactText("LF") ||
		!note.edit.SoftWrap || note.edit.Cursor() != 2 {
		t.Fatalf("incorrect document after refresh: %q, %v", note.edit.Buffer.String(), tt.Texts())
	}
	tt.Type("!")
	tt.Key(ui.Cmd, ui.KeyS)
	until(t, tt, func() bool { return !note.modified() && !note.saving.Peek() })
	if b, err := os.ReadFile(note.path); err != nil || string(b) != "fi!rst\nnew\n" {
		t.Fatalf("save after refresh: %q, %v", b, err)
	}
	if len(tt.Untracked()) > 0 || len(tt.StaticEffects()) > 0 {
		t.Fatalf("untracked reads %v, static effects %v", tt.Untracked(), tt.StaticEffects())
	}
}

func TestRefreshGitDocumentsProtectsEdits(t *testing.T) {
	root := t.TempDir()
	write(t, root, "dirty.txt", "before")
	write(t, root, "late.txt", "during")
	a, tt, c := preferenceApp(t, root, settings.Store{})
	dirty := openPreferenceFile(t, a, tt, "dirty.txt")
	tt.Type("edit ")
	late := openPreferenceFile(t, a, tt, "late.txt")
	write(t, root, "dirty.txt", "on disk")
	if err := os.Remove(late.path); err != nil {
		t.Fatal(err)
	}
	done := false
	c.Post(func() {
		a.refreshGitDocuments(root, func() { done = true })
		late.edit.Insert("edit ")
	})
	until(t, tt, func() bool { return done })
	if len(a.tabs.Peek()) != 2 || a.current() != late ||
		dirty.edit.Buffer.String() != "edit before" || late.edit.Buffer.String() != "edit during" ||
		!dirty.modified() || !late.modified() {
		t.Fatal("lost an edit made before or during the refresh")
	}
}

func TestReadGitDocumentRejectsReplacedDirectory(t *testing.T) {
	root, other := t.TempDir(), t.TempDir()
	write(t, other, "outside.txt", "outside")
	if err := os.Symlink(other, filepath.Join(root, "src")); err != nil {
		t.Skip(err)
	}
	if _, _, err := readGitDocument(root, filepath.Join(root, "src", "outside.txt"), ""); err == nil {
		t.Fatal("followed a symlink introduced by a checkout")
	}
}
