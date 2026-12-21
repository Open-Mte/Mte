package app

import (
	"slices"

	"github.com/egoist/mygo/ui"

	"mte/internal/loc"
)

func relativePathKey(mods ui.Modifiers) hotkey {
	return hotkey{
		first:  ui.KeyShortcut{Mods: mods, Key: ui.KeyK},
		second: ui.KeyShortcut{Mods: mods | ui.Shift, Key: ui.KeyC},
	}
}

// The tree accepts Control on macOS as well as Command. Keep the two
// shortcuts distinct so changing one never silently changes the other.
func scopedKeySpecs() []keySpec {
	var specs []keySpec
	add := func(group, when, id, title, aliases string, defaults ...hotkey) {
		specs = append(specs, keySpec{id: id, group: group, when: when, title: title, aliases: aliases, defaults: defaults})
	}
	tree := func(id, title, aliases string, keys ...hotkey) {
		add(loc.Explorer(), loc.KeyExplorer(), id, title, aliases, keys...)
	}
	var cut, copyFile, paste, relative []hotkey
	for _, mods := range slices.Compact([]ui.Modifiers{ui.Cmd, ui.Ctrl}) {
		cut = append(cut, keyOf(mods, ui.KeyX))
		copyFile = append(copyFile, keyOf(mods, ui.KeyC))
		paste = append(paste, keyOf(mods, ui.KeyV))
		relative = append(relative, relativePathKey(mods))
	}
	tree("explorer.openToSide", loc.FilesOpenToSide(), "open to the side 在侧边打开", keyOf(ui.Ctrl, ui.KeyEnter))
	tree("explorer.cut", loc.Cut(), "cut file", cut...)
	tree("explorer.copy", loc.Copy(), "copy file", copyFile...)
	tree("explorer.paste", loc.Paste(), "paste file", paste...)
	tree("explorer.copyRelativePath", loc.CopyRelativePath(), "copy relative path", relative...)
	tree("explorer.copyPath", loc.CopyPath(), "copy absolute path", keyOf(ui.Alt|ui.Shift, ui.KeyC))
	tree("explorer.reveal", revealLabel(), "reveal in file manager", keyOf(ui.Alt|ui.Shift, ui.KeyR))
	tree("explorer.findInFolder", loc.SearchInFolder(), "find search in folder", keyOf(ui.Alt|ui.Shift, ui.KeyF))
	tree("explorer.rename", loc.RenameMenu(), "rename file", keyOf(0, ui.KeyF2))
	tree("explorer.delete", loc.Delete(), "delete file", keyOf(0, ui.KeyDelete), keyOf(0, ui.KeyBackspace), keyOf(ui.Cmd, ui.KeyBackspace))

	option := searchOptionModifier()
	find := func(id, title, aliases string, key hotkey) {
		add(loc.CmdFind(), loc.KeyFind(), id, title, aliases, key)
	}
	find("find.matchCase", loc.SearchMatchCase(), "match case", keyOf(option, ui.KeyC))
	find("find.wholeWord", loc.SearchWholeWord(), "whole word", keyOf(option, ui.KeyW))
	find("find.regex", loc.SearchRegex(), "use regular expression", keyOf(option, ui.KeyR))
	find("find.preserveCase", loc.SearchPreserveCase(), "preserve case", keyOf(option, ui.KeyP))
	find("find.selectAll", loc.CmdSelectAllMatches(), "select all matches", keyOf(ui.Alt, ui.KeyEnter))
	find("find.replaceAll", loc.SearchReplaceAll(), "replace all", keyOf(ui.Cmd, ui.KeyEnter))
	if ui.Cmd == ui.Super {
		// Inside the find bar MyGo takes this before Show Source Control.
		find("find.previous", loc.CmdFindPrevious(), "previous match", keyOf(ui.Cmd|ui.Shift, ui.KeyG))
	}

	add(loc.Search(), loc.KeySearch(), "search.details", loc.SearchDetails(), "toggle search details", keyOf(ui.Cmd|ui.Shift, ui.KeyJ))
	add(loc.Search(), loc.KeySearchInput(), "search.previous", loc.SearchHistoryPrevious(), "search history previous", keyOf(0, ui.KeyUp), keyOf(ui.Alt, ui.KeyUp))
	add(loc.Search(), loc.KeySearchInput(), "search.next", loc.SearchHistoryNext(), "search history next", keyOf(0, ui.KeyDown), keyOf(ui.Alt, ui.KeyDown))
	add(loc.Search(), loc.KeySearchInput(), "search.nextInput", loc.SearchFocusNext(), "focus next input", keyOf(ui.Cmd, ui.KeyDown))
	add(loc.Search(), loc.CmdReplace(), "search.closeReplace", loc.SearchCloseReplace(), "close replace widget", keyOf(0, ui.KeyEscape))
	add(loc.Search(), loc.KeySearch(), "search.previousInput", loc.SearchFocusPrevious(), "focus previous input", keyOf(ui.Cmd, ui.KeyUp))
	add(loc.Search(), loc.KeySearch(), "search.matchCase", loc.SearchMatchCase(), "match case", keyOf(option, ui.KeyC))
	add(loc.Search(), loc.KeySearch(), "search.wholeWord", loc.SearchWholeWord(), "whole word", keyOf(option, ui.KeyW))
	add(loc.Search(), loc.KeySearch(), "search.regex", loc.SearchRegex(), "use regular expression", keyOf(option, ui.KeyR))
	add(loc.Search(), loc.KeySearch(), "search.preserveCase", loc.SearchPreserveCase(), "preserve case", keyOf(option, ui.KeyP))
	add(loc.Search(), loc.KeySearch(), "search.replaceAll", loc.SearchReplaceAll(), "replace all", keyOf(ui.Cmd|ui.Alt, ui.KeyEnter))
	add(loc.Search(), loc.KeySearchResult(), "search.replaceSelected", loc.SearchReplaceSelected(), "replace selected", keyOf(ui.Cmd|ui.Shift, ui.Key1))
	add(loc.Search(), loc.KeySearchResult(), "search.replaceFile", loc.SearchReplaceFile(), "replace all in file", keyOf(ui.Cmd|ui.Shift, ui.KeyEnter))
	open := []hotkey{keyOf(0, ui.KeyEnter)}
	if ui.Cmd == ui.Super {
		open = append(open, keyOf(ui.Cmd, ui.KeyDown))
	}
	add(loc.Search(), loc.KeySearchResult(), "search.open", loc.SearchOpenMatch(), "open match", open...)
	add(loc.Search(), loc.KeySearchResult(), "search.openSide", loc.SearchOpenSide(), "open match to side", keyOf(ui.Ctrl, ui.KeyEnter))
	add("Git", loc.KeyGit(), "git.commit", loc.GitCommit(), "commit", keyOf(ui.Cmd, ui.KeyEnter))
	return specs
}

// Native menus support only a single stroke. Omit chords and keys without
// a native accelerator from native menus, while showing them as trailing
// hints in Windows/Linux drawn menus.
func (a *app) scopedMenuItem(m *ui.Menu, label, id string) *ui.MenuItem {
	keys := a.keys.peek(id)
	if len(keys) == 0 {
		return m.Item(label)
	}
	k := keys[0]
	if !k.second.IsZero() || k.first.Accelerator() == "" {
		it := m.Item(label)
		if a.usesPopoverMenus() {
			if hint := k.String(); hint != "" {
				it.Trailing(hint)
			}
		}
		return it
	}
	return m.Item(label).Shortcut(k.first.Mods, k.first.Key)
}
