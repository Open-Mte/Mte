package app

import (
	"runtime"

	"github.com/egoist/mygo/ui"

	"mte/internal/loc"
)

// The same command IDs drive native accelerators, user overrides, the
// palette and the tab context menu. An unbound command is still assignable.
func fileAndNavigationKeys() []keySpec {
	var specs []keySpec
	add := func(group, id, title, alias string, key hotkey) {
		spec := keySpec{id: id, group: group, title: title, when: loc.KeyWorkbench(), aliases: alias}
		if !key.first.IsZero() {
			spec.defaults = []hotkey{key}
		}
		specs = append(specs, spec)
	}
	chord := func(mods ui.Modifiers, k ui.Key) hotkey {
		h := keyOf(ui.Cmd, ui.KeyK)
		h.second = ui.KeyShortcut{Mods: mods, Key: k}
		return h
	}
	back, forward := keyOf(ui.Alt, ui.KeyLeft), keyOf(ui.Alt, ui.KeyRight)
	saveAll := chord(0, ui.KeyS)
	var others hotkey
	switch runtime.GOOS {
	case "darwin":
		back, forward = keyOf(ui.Ctrl, ui.KeyMinus), keyOf(ui.Ctrl|ui.Shift, ui.KeyMinus)
		saveAll = keyOf(ui.Cmd|ui.Alt, ui.KeyS)
		others = keyOf(ui.Cmd|ui.Alt, ui.KeyT)
	case "linux":
		back, forward = keyOf(ui.Ctrl|ui.Alt, ui.KeyMinus), keyOf(ui.Ctrl|ui.Shift, ui.KeyMinus)
	}
	add(loc.File(), "workbench.newUntitled", loc.NewUntitled(), "new text file untitled 未命名", keyOf(ui.Cmd, ui.KeyN))
	add(loc.File(), "workbench.saveAs", loc.SaveAs(), "save as", keyOf(ui.Cmd|ui.Shift, ui.KeyS))
	add(loc.File(), "workbench.saveAll", loc.SaveAll(), "save all 保存全部", saveAll)
	add(loc.File(), "workbench.autoSave", loc.AutoSave(), "toggle auto save", hotkey{})
	add(loc.File(), "workbench.localHistory", loc.ShowLocalHistory(), "local history restore version 恢复版本", hotkey{})
	add(loc.File(), "workbench.action.localHistory.restoreViaPicker", loc.HistoryFindEntry(), "local history find entry to restore 还原已删除文件", hotkey{})
	add(loc.CmdNavigation(), "workbench.goBack", loc.GoBack(), "go back", back)
	add(loc.CmdNavigation(), "workbench.goForward", loc.GoForward(), "go forward", forward)
	add(loc.CmdNavigation(), "workbench.lastEdit", loc.GoLastEdit(), "go to last edit location", chord(ui.Cmd, ui.KeyQ))
	add(loc.View(), "workbench.pin", loc.PinTab(), "pin editor unpin tab 取消固定", chord(ui.Shift, ui.KeyEnter))
	add(loc.View(), "workbench.closeOthers", loc.CloseOthers(), "close other editors", others)
	add(loc.View(), "workbench.closeRight", loc.CloseRight(), "close editors to the right", hotkey{})
	add(loc.View(), "workbench.reopenClosed", loc.ReopenClosed(), "reopen closed editor 恢复标签页", keyOf(ui.Cmd|ui.Shift, ui.KeyT))
	return specs
}

func (a *app) fileAndNavigationAction(id string, d *document) func() {
	switch id {
	case "workbench.newUntitled":
		return a.newUntitled
	case "workbench.saveAs":
		if d != nil && d.canSaveAs() {
			return a.saveAsCurrent
		}
	case "workbench.saveAll":
		if a.canSaveAll() {
			return a.saveAll
		}
	case "workbench.autoSave":
		return a.toggleAutoSave
	case "workbench.localHistory":
		if a.canShowLocalHistory(d) {
			return func() { a.showLocalHistory(d) }
		}
	case "workbench.action.localHistory.restoreViaPicker":
		if a.root.Get() != "" && a.prefs.store.Dir != "" && a.prefs.get(localHistoryEnabled, workspaceScope) == "true" {
			return a.findHistoryEntry
		}
	case "workbench.goBack":
		if a.canGoBack() {
			return a.goBack
		}
	case "workbench.goForward":
		if a.canGoForward() {
			return a.goForward
		}
	case "workbench.lastEdit":
		if a.canGoLastEdit() {
			return a.goLastEdit
		}
	case "workbench.reopenClosed":
		if a.canReopenClosed() {
			return a.reopenClosed
		}
	case "workbench.pin":
		if d != nil {
			return func() { a.togglePin(d) }
		}
	case "workbench.closeOthers":
		if d != nil && a.canCloseOthers(d) {
			return func() { a.closeOthers(d) }
		}
	case "workbench.closeRight":
		if d != nil && a.canCloseRight(d) {
			return func() { a.closeRight(d) }
		}
	}
	return nil
}

func (a *app) fileAndNavigationCommands(cmds *commandList, d *document) {
	for _, cmd := range fileAndNavigationKeys() {
		if run := a.fileAndNavigationAction(cmd.id, d); run != nil {
			if cmd.id == "workbench.pin" && d.isPinned() {
				cmd.title = loc.UnpinTab()
			}
			cmds.add(cmd.group, cmd.title, cmd.aliases, a.keys.text(cmd.id), run)
		}
	}
}

// Rebuild the desktop menu only when the set of available actions changes,
// not every time the user types or moves the cursor.
type desktopActionState struct {
	merging bool
	navActions
	auto, hasTab, pinned, save, saveAs, saveAll, others, right bool
}

func (a *app) desktopActions() desktopActionState {
	d := a.current()
	return desktopActionState{
		merging:    a.currentView().merge != nil,
		navActions: a.nav.actions(), auto: a.prefs.get(autoSave, workspaceScope) != "off",
		hasTab: d != nil, pinned: d.isPinned(),
		save: d.canSave(), saveAs: d.canSaveAs(), saveAll: a.canSaveAll(),
		others: d != nil && a.canCloseOthers(d), right: d != nil && a.canCloseRight(d),
	}
}

func (s desktopActionState) disabled(id string) bool {
	switch id {
	case "workbench.save":
		return !s.save
	case "workbench.saveAs":
		return !s.saveAs
	case "workbench.saveAll":
		return !s.saveAll
	case "workbench.pin":
		return !s.hasTab
	case "workbench.closeOthers":
		return !s.others
	case "workbench.closeRight":
		return !s.right
	case "workbench.goBack":
		return !s.back
	case "workbench.goForward":
		return !s.forward
	case "workbench.lastEdit":
		return !s.lastEdit
	case "workbench.reopenClosed":
		return !s.reopen
	}
	return false
}
