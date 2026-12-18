package main

import (
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"

	"mte/internal/loc"
	"mte/internal/settings"
)

func TestEditorKeyCatalog(t *testing.T) {
	commands := make(map[string]bool)
	bindings := make(map[hotkey]string)
	for _, spec := range editorKeySpecs() {
		if commands[spec.id] || spec.title == "" || spec.group == "" {
			t.Fatalf("duplicate or incomplete editor command: %+v", spec)
		}
		commands[spec.id] = true
		for _, h := range spec.defaults {
			if other := bindings[h]; other != "" {
				t.Fatalf("%s and %s share %v", other, spec.id, h)
			}
			bindings[h] = spec.id
		}
	}
	for cmd := editor.NoCommand + 1; cmd.String() != "unknown"; cmd++ {
		if !commands[editorKeyID(cmd)] {
			t.Errorf("missing editor command %v", cmd)
		}
	}
	for _, b := range editor.DefaultBindings() {
		h := editorHotkey(b)
		want := editorKeyID(b.Command)
		if h == keyOf(ui.Cmd|ui.Shift, ui.KeyG) || h == keyOf(ui.Cmd|ui.Shift, ui.KeyH) {
			want = ""
		}
		if bindings[h] != want {
			t.Errorf("binding %v: got %q, want %q", h, bindings[h], want)
		}
	}
}

func TestRemapOpenEditorViews(t *testing.T) {
	root := t.TempDir()
	write(t, root, "one.go", "package one")
	write(t, root, "two.go", "package two")
	a, tt, c := preferenceApp(t, root, settings.Store{})
	first := openPreferenceFile(t, a, tt, "one.go")
	tt.Key(ui.Cmd, ui.KeyBackslash)
	other := a.current()
	if first == other {
		t.Fatal("missing split")
	}
	change := func(h hotkey) {
		t.Helper()
		var err error
		c.Post(func() { err = a.changeKey(keyRow{id: editorKeyID(editor.ToggleComment), index: 0}, h) })
		tt.Frame()
		if err != nil {
			t.Fatal(err)
		}
	}
	key := keyOf(ui.Cmd, ui.KeyF6)
	change(key)
	if got := editorPalette(t, a, other)[loc.CmdToggleComment()].shortcut; got != key.String() {
		t.Fatalf("stale palette shortcut %q", got)
	}
	tt.Key(ui.Cmd, ui.KeySlash)
	if first.modified() {
		t.Fatal("old shortcut still ran")
	}
	tt.Key(ui.Cmd, ui.KeyF6)
	if !first.modified() {
		t.Fatal("new shortcut missed the focused copy")
	}
	tt.Key(ui.Cmd, ui.Key1)
	tt.Key(ui.Cmd, ui.KeyF6)
	if first.edit.Buffer.String() != "package one" {
		t.Fatal("new shortcut missed the original view")
	}
	next := openPreferenceFile(t, a, tt, "two.go")
	tt.Key(ui.Cmd, ui.KeyF6)
	if !next.modified() {
		t.Fatal("new document used old bindings")
	}
	change(hotkey{})
	tt.Key(ui.Cmd, ui.KeySlash)
	tt.Key(ui.Cmd, ui.KeyF6)
	if next.edit.Buffer.String() != "// package two" {
		t.Fatal("removing a shortcut re-enabled a default")
	}
}

func TestRemapDiffFindChord(t *testing.T) {
	a := newApp("")
	d := &document{diff: a.newDiff(editor.NewBuffer("old"), editor.NewBuffer("new"), editor.DiffSplit)}
	a.tabs.Set([]*document{d})
	tt := ui.NewTester(func() { a.diffPage(d) }, 850, 500)
	defer tt.Close()
	row := keyRow{id: editorKeyID(editor.Find), index: 0}
	// The prefix is shared with Keyboard Shortcuts. The second stroke
	// would normally be consumed by the focused diff side as Select All.
	h := keyOf(ui.Cmd, ui.KeyK)
	h.second = ui.KeyShortcut{Mods: ui.Cmd, Key: ui.KeyA}
	if err := a.changeKey(row, h); err != nil {
		t.Fatal(err)
	}
	tt.Key(ui.Cmd, ui.KeyF)
	tt.Key(ui.Cmd, ui.KeyK)
	if d.diff.BarOpen() {
		t.Fatal("old key or first stroke opened Find")
	}
	tt.Key(ui.Cmd, ui.KeyA)
	if !d.diff.BarOpen() {
		t.Fatal("chord did not open Find on a mounted comparison")
	}
	tt.Key(0, ui.KeyEscape)
	if d.diff.BarOpen() {
		t.Fatal("find bar did not close")
	}
	if err := a.resetKey(row); err != nil {
		t.Fatal(err)
	}
	tt.Key(ui.Cmd, ui.KeyF)
	if !d.diff.BarOpen() {
		t.Fatal("reset did not restore Find")
	}
}
