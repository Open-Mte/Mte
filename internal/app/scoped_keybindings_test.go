package app

import (
	"path/filepath"
	"slices"
	"testing"

	"github.com/egoist/mygo/ui"

	"mte/internal/loc"
)

func remapScopedKey(t *testing.T, a *app, tt *ui.Tester, id string, next hotkey) {
	t.Helper()
	if err := a.changeKey(keyRow{id: id, index: 0}, next); err != nil {
		t.Fatalf("change %s to %v: %v", id, next, err)
	}
	tt.Frame()
}

func TestExplorerRemappedShortcut(t *testing.T) {
	root := t.TempDir()
	write(t, root, "note.txt", "original")
	a, tt := testApp(t, root)
	until(t, tt, func() bool { return tt.HasExactText("note.txt") })
	key := keyOf(ui.Cmd, ui.KeyF6)
	remapScopedKey(t, a, tt, "explorer.copyPath", key)
	menu := explorerMenu(t, tt, "note.txt")
	pos := slices.Index(menu, loc.CopyPath())
	if pos < 0 || !menuItemHasShortcut(tt, loc.CopyPath(), key.first) {
		t.Fatal("explorer context menu kept the old shortcut")
	}
	closeOpenMenu(tt)
	tt.SetClipboard("before")
	tt.Key(ui.Alt|ui.Shift, ui.KeyC)
	if tt.Clipboard() != "before" {
		t.Fatal("previous Copy Path shortcut still active")
	}
	tt.Key(ui.Cmd, ui.KeyF6)
	if tt.Clipboard() != filepath.Join(root, "note.txt") {
		t.Fatal("new Copy Path shortcut missed the tree selection")
	}
	chord := keyOf(ui.Cmd, ui.KeyK)
	chord.second = ui.KeyShortcut{Key: ui.KeyF6}
	remapScopedKey(t, a, tt, "explorer.copyPath", chord)
	menu = explorerMenu(t, tt, "note.txt")
	pos = slices.Index(menu, loc.CopyPath())
	if a.usesPopoverMenus() {
		if pos < 0 || menuItemShortcutText(tt, loc.CopyPath()) != chord.String() {
			t.Fatalf("drawn explorer context menu missing chord hint: got %q, want %q", menuItemShortcutText(tt, loc.CopyPath()), chord.String())
		}
	} else if pos < 0 || menuItemShortcutText(tt, loc.CopyPath()) != "" {
		t.Fatalf("chord shortcut polluted explorer context menu: %q", menu)
	}
	closeOpenMenu(tt)
	remapScopedKey(t, a, tt, "explorer.copyPath", hotkey{})
	tt.SetClipboard("after")
	tt.Key(ui.Cmd, ui.KeyF6)
	if tt.Clipboard() != "after" {
		t.Fatal("removed Copy Path shortcut still active")
	}
}

func TestSearchAndFindRemappedShortcuts(t *testing.T) {
	a, tt, d := openStatusFile(t, "note.txt", "cat Cat")
	tt.Key(ui.Cmd, ui.KeyF)
	tt.Type("cat")
	chord := keyOf(ui.Cmd, ui.KeyK)
	chord.second = ui.KeyShortcut{Key: ui.KeyF6}
	remapScopedKey(t, a, tt, "find.matchCase", chord)
	remapScopedKey(t, a, tt, "search.details", chord)
	tt.Key(searchOptionModifier(), ui.KeyC)
	tt.Key(ui.Cmd, ui.KeyK)
	if tt.Checked(loc.SearchMatchCase()) {
		t.Fatal("old key or first stroke toggled Match Case")
	}
	tt.Key(0, ui.KeyF6)
	if !tt.Checked(loc.SearchMatchCase()) || !tt.HasExactText("1/1") || a.searchOptions.details.Peek() {
		t.Fatal("find shortcut missed its target", tt.Texts())
	}
	click(t, tt, loc.SearchToggleReplace())
	tt.Key(0, ui.KeyTab)
	tt.Type("dog")
	remapScopedKey(t, a, tt, "find.replaceAll", keyOf(ui.Cmd, ui.KeyF7))
	tt.Key(ui.Cmd, ui.KeyEnter)
	if d.modified() {
		t.Fatal("old Replace All shortcut still active")
	}
	tt.Key(ui.Cmd, ui.KeyF7)
	if d.edit.Buffer.String() != "dog Cat" {
		t.Fatal("new Replace All shortcut missed the replacement field")
	}
	tt.Key(0, ui.KeyEscape)
	tt.Key(ui.Cmd|ui.Shift, ui.KeyF)
	tt.Key(ui.Cmd|ui.Shift, ui.KeyJ)
	if a.searchOptions.details.Peek() {
		t.Fatal("old search details shortcut still active")
	}
	tt.Key(ui.Cmd, ui.KeyK)
	tt.Key(0, ui.KeyF6)
	if !a.searchOptions.details.Peek() || !tt.HasExactText(loc.SearchIncludes()) {
		t.Fatal("shared key did not act in the sidebar", tt.Texts())
	}
}

func TestGitCommitRemappedShortcut(t *testing.T) {
	root, _ := gitWorkspace(t)
	write(t, root, "readme.md", "changed")
	a, tt := sourceApp(t, root)
	click(t, tt, loc.GitCommitMessage())
	tt.Type("new message")
	remapScopedKey(t, a, tt, "git.commit", keyOf(ui.Cmd, ui.KeyF7))
	tt.Key(ui.Cmd, ui.KeyEnter)
	if a.scm.dialogOpen() {
		t.Fatal("old commit shortcut still active")
	}
	tt.Key(ui.Cmd, ui.KeyF7)
	if !a.scm.dialogOpen() || !tt.HasExactText(loc.GitStageCommitQuestion()) || !tt.HasExactText(loc.GitYes()) {
		t.Fatal("new commit shortcut did not request confirmation", tt.Texts())
	}
	click(t, tt, loc.Cancel())
}

func TestFindNavigationRemappedShortcut(t *testing.T) {
	a, tt, _ := openStatusFile(t, "matches.txt", "cat Cat cAt")
	tt.Key(ui.Cmd, ui.KeyF)
	tt.Type("cat")
	next := a.keys.peek("editor.findNext")[0].first
	previous := "editor.findPrevious"
	if ui.Cmd == ui.Super {
		previous = "find.previous"
	}
	prev := a.keys.peek(previous)[0].first
	tt.Key(prev.Mods, prev.Key)
	if !tt.HasExactText("3/3") || a.panel.Peek() != explorer {
		t.Fatal("previous shortcut did not stay in Find", tt.Texts())
	}
	remapScopedKey(t, a, tt, "editor.findNext", keyOf(ui.Cmd, ui.KeyF6))
	tt.Key(next.Mods, next.Key)
	if !tt.HasExactText("3/3") {
		t.Fatal("MyGo's original shortcut still moved to the next match")
	}
	tt.Key(ui.Cmd, ui.KeyF6)
	if !tt.HasExactText("1/3") {
		t.Fatal("Find did not follow the editor shortcut", tt.Texts())
	}
}
