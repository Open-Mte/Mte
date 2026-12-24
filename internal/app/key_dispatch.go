package app

import (
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"

	"mte/internal/loc"
)

func workbenchKeySpecs() []keySpec {
	var list []keySpec
	add := func(group, id, title, aliases string, keys ...hotkey) {
		when := loc.KeyWorkbench()
		if strings.HasPrefix(id, "terminal.") {
			when = loc.KeyTerminal()
		}
		list = append(list, keySpec{id: id, group: group, title: title, aliases: aliases, when: when, defaults: keys})
	}
	add(loc.CmdPreferences(), "workbench.keys", loc.KeyboardShortcuts(), "keyboard shortcuts keybindings", hotkey{
		first: ui.KeyShortcut{Mods: ui.Cmd, Key: ui.KeyK}, second: ui.KeyShortcut{Mods: ui.Cmd, Key: ui.KeyS}})
	add(loc.CmdPreferences(), "workbench.settings", loc.AppSettings(), "open settings preferences", keyOf(ui.Cmd, ui.KeyComma))
	add(loc.File(), "workbench.save", loc.Save(), "save", keyOf(ui.Cmd, ui.KeyS))
	add(loc.File(), "workbench.openFile", loc.OpenFileMenu(), "open file", keyOf(ui.Cmd, ui.KeyO))
	add(loc.File(), "workbench.openFolder", loc.OpenFolderMenu(), "open folder workspace", keyOf(ui.Cmd|ui.Shift, ui.KeyO))
	add(loc.File(), "workbench.openFolderNewWindow", loc.OpenFolderNewWindow(), "open folder in new window 新窗口打开文件夹")
	add(loc.File(), "workbench.openRecent", loc.OpenRecentMenu(), "open recent 打开最近")
	add(loc.File(), "workbench.openRecentNewWindow", loc.OpenRecentNewWindow(), "open recent in new window 在新窗口中打开最近")
	add(loc.Window(), "workbench.newWindow", loc.NewWindow(), "new window 新建窗口", keyOf(ui.Cmd|ui.Shift, ui.KeyN))
	add(loc.Window(), "workbench.switchWindow", loc.SwitchWindow(), "switch window 切换窗口")
	add(loc.Window(), "workbench.closeWindow", loc.CmdCloseWindow(), "close window 关闭窗口", keyOf(ui.Cmd|ui.Shift, ui.KeyW))
	add(loc.File(), "workbench.close", loc.CloseTab(), "close tab", keyOf(ui.Cmd, ui.KeyW))
	add(loc.View(), "workbench.commands", loc.QuickCommands(), "command palette", keyOf(ui.Cmd|ui.Shift, ui.KeyP))
	add(loc.CmdNavigation(), "workbench.quickOpen", loc.QuickFiles(), "quick open", keyOf(ui.Cmd, ui.KeyP))
	add(loc.Search(), "workbench.find", loc.FindInFiles(), "find in files 全局搜索", keyOf(ui.Cmd|ui.Shift, ui.KeyF))
	add(loc.Search(), "workbench.replace", loc.KeyReplaceFiles(), "replace in files", keyOf(ui.Cmd|ui.Shift, ui.KeyH))
	add(loc.Search(), "workbench.nextSearchResult", loc.SearchFocusNextResult(), "focus next search result", keyOf(0, ui.KeyF4))
	add(loc.Search(), "workbench.previousSearchResult", loc.SearchFocusPreviousResult(), "focus previous search result", keyOf(ui.Shift, ui.KeyF4))
	add(loc.View(), "workbench.explorer", loc.ShowExplorer(), "show explorer", keyOf(ui.Cmd|ui.Shift, ui.KeyE))
	add(loc.View(), "workbench.git", loc.CmdShowSource(), "source control git", keyOf(ui.Cmd|ui.Shift, ui.KeyG))
	add(loc.View(), "workbench.sidebar", loc.ToggleSidebar(), "toggle sidebar", keyOf(ui.Cmd, ui.KeyB))
	add(loc.View(), "workbench.secondarySidebar", loc.ToggleSecondarySidebar(), "toggle secondary side bar auxiliary 辅助侧边栏", keyOf(ui.Cmd|ui.Alt, ui.KeyB))
	add(loc.View(), "workbench.splitRight", loc.SplitEditorRight(), "split editor right", keyOf(ui.Cmd, ui.KeyBackslash))
	add(loc.View(), "workbench.splitDown", loc.SplitEditorDown(), "split editor down", keyOf(ui.Cmd|ui.Alt, ui.KeyBackslash))
	for i, key := range []ui.Key{ui.Key1, ui.Key2, ui.Key3} {
		n := strconv.Itoa(i + 1)
		add(loc.View(), "workbench.group"+n, loc.KeyFocusGroup(n), "focus editor group "+n, keyOf(ui.Cmd, key))
	}
	add(loc.View(), "workbench.terminal", loc.ToggleTerminal(), "toggle terminal", keyOf(ui.Ctrl, ui.KeyBackquote))
	add(loc.Terminal(), "workbench.newTerminal", loc.NewTerminal(), "new terminal", keyOf(ui.Ctrl|ui.Shift, ui.KeyBackquote))
	add(loc.CmdEditor(), "workbench.lsp.rename", loc.LspRenameSymbol(), "rename symbol 重命名符号 LSP", keyOf(0, ui.KeyF2))
	add(loc.CmdGo(), "workbench.lsp.typeDefinition", loc.LspGoToTypeDefinition(), "go to type definition 转到类型定义 LSP")
	add(loc.CmdGo(), "workbench.lsp.references", loc.LspFindReferences(), "find all references 查找所有引用 LSP", keyOf(ui.Shift, ui.KeyF12), keyOf(ui.Shift|ui.Alt, ui.KeyF12))
	add(loc.CmdEditor(), "workbench.lsp.codeActions", loc.LspCodeActions(), "code actions quick fix 快速修复 LSP", keyOf(ui.Cmd, ui.KeyPeriod))
	add(loc.CmdEditor(), "workbench.lsp.signatureHelp", loc.LspSignatureHelp(), "parameter hints signature help 参数提示 LSP", keyOf(ui.Cmd|ui.Shift, ui.KeySpace))
	add(loc.Terminal(), "terminal.find", loc.FindInTerminal(), "find in terminal", keyOf(terminalFindMods(), ui.KeyF))
	if ui.Cmd == ui.Ctrl {
		add(loc.Terminal(), "terminal.split", loc.SplitTerminal(), "split terminal", keyOf(ui.Ctrl|ui.Shift, ui.Key5))
	}
	return append(list, fileAndNavigationKeys()...)
}

// A comparison tab owns Close and keeps sidebar navigation available.
// Commands targeting the hidden source document must wait until it returns.
func (a *app) canRunWorkbench(id string) bool {
	if a.searchOptions.preview.Peek() != nil || a.localHistory.Peek() != nil {
		switch id {
		case "workbench.close", "workbench.find", "workbench.replace", "workbench.nextSearchResult",
			"workbench.previousSearchResult", "workbench.explorer", "workbench.git", "workbench.sidebar":
		default:
			return false
		}
	}
	return a.workbenchReady(id == "workbench.commands")
}

func (a *app) runWorkbench(id string) {
	if !a.canRunWorkbench(id) {
		return
	}
	switch id {
	case "workbench.keys":
		a.openKeybindings()
	case "workbench.settings":
		a.openSettings()
	case "workbench.openFile":
		a.choosePath(false)
	case "workbench.openFolder":
		a.choosePath(true)
	case "workbench.openFolderNewWindow":
		a.chooseFolderNewWindow()
	case "workbench.openRecent":
		a.openRecentPicker(false)
	case "workbench.openRecentNewWindow":
		a.openRecentPicker(true)
	case "workbench.newWindow":
		a.openNewWindow()
	case "workbench.switchWindow":
		a.switchWindowPicker()
	case "workbench.closeWindow":
		a.closeCurrentWindow()
	case "workbench.save":
		a.saveCurrent()
	case "workbench.close":
		if !a.terminalFocused() {
			if p := a.previewFor(a.tabs.active.Peek()); p != nil {
				p.close()
				return
			}
		}
		a.closeFocused()
	case "workbench.quickOpen":
		a.quickOpen()
	case "workbench.commands":
		a.showCommands()
	case "workbench.find":
		a.find(1)
	case "workbench.replace":
		a.searchOptions.replacing.Set(true)
		a.find(1)
	case "workbench.nextSearchResult", "workbench.previousSearchResult":
		if v := a.searchOptions.view; v != nil {
			v.moveMatch(id == "workbench.previousSearchResult")
		}
	case "workbench.explorer":
		a.showPanel(explorer)
	case "workbench.git":
		a.showPanel(source)
	case "workbench.sidebar":
		a.toggleSidebar()
	case "workbench.secondarySidebar":
		a.toggleSecondarySidebar()
	case "workbench.splitRight", "workbench.splitDown":
		if a.terminalFocused() {
			a.splitTerminal()
			return
		}
		side := dropRight
		if id == "workbench.splitDown" {
			side = dropBottom
		}
		a.splitEditorTo(a.tabs.active.Peek(), side)
	case "workbench.group1", "workbench.group2", "workbench.group3":
		i := int(id[len(id)-1] - '1')
		groups := a.tabs.layout.Peek().groups()
		if i < len(groups) {
			a.selectGroup(groups[i])
			groups[i].focus()
		}
	case "workbench.terminal":
		a.toggleTerminal()
	case "workbench.newTerminal":
		a.newTerminal()
	case "workbench.lsp.rename":
		if !a.terminalFocused() {
			if d := a.current(); d != nil && d.edit != nil && !d.showingPreview() {
				a.startLSPRename(d)
			}
		}
	case "workbench.lsp.typeDefinition":
		if !a.terminalFocused() {
			if d := a.current(); d != nil && d.edit != nil && !d.showingPreview() {
				a.goToLSPTypeDefinition(d)
			}
		}
	case "workbench.lsp.references":
		if !a.terminalFocused() {
			if d := a.current(); d != nil && d.edit != nil && !d.showingPreview() {
				a.findLSPReferences(d)
			}
		}
	case "workbench.lsp.codeActions":
		if !a.terminalFocused() {
			if d := a.current(); d != nil && d.edit != nil && !d.showingPreview() {
				a.requestLSPCodeActions(d)
			}
		}
	case "workbench.lsp.signatureHelp":
		if !a.terminalFocused() {
			if d := a.current(); d != nil && d.edit != nil && !d.showingPreview() {
				a.requestLSPSignatureHelp(d, 1, "")
			}
		}
	default:
		if run := a.fileAndNavigationAction(id, a.current()); run != nil {
			run()
		}
	}
}

func (k *keymapState) indexBindings() {
	k.global = make(map[hotkey]string)
	k.globalPrefixes = make(map[ui.KeyShortcut]bool)
	k.editorPrefixes = make(map[ui.KeyShortcut]bool)
	k.chords = make(map[hotkey]editor.Command)
	for id, keys := range k.current {
		for _, h := range keys {
			if strings.HasPrefix(id, "workbench.") {
				k.global[h] = id
				if !h.second.IsZero() {
					k.globalPrefixes[h.first] = true
					k.editorPrefixes[h.first] = true
				}
			}
			if !h.second.IsZero() && strings.HasPrefix(id, "editor.") {
				if cmd, ok := editor.CommandNamed(strings.TrimPrefix(id, "editor.")); ok {
					k.chords[h] = cmd
					k.editorPrefixes[h.first] = true
				}
			}
			if !h.second.IsZero() && isGitLineKey(id) {
				k.editorPrefixes[h.first] = true
			}
		}
	}
	k.indexEditorKeys()
}

func (a *app) shortcuts() {
	k := a.keys
	// Register only the strokes that are active now, including when the
	// welcome page has no focused child to receive OnKey.
	type subscription struct {
		version int
		prefix  ui.KeyShortcut
	}
	ui.DynamicOn(func() subscription { return subscription{k.version.Get(), k.prefix.Get()} }, func(s subscription) {
		seen := map[ui.KeyShortcut]bool{}
		for h := range k.global {
			stroke := h.first
			if !s.prefix.IsZero() {
				if h.first != s.prefix {
					continue
				}
				stroke = h.second
			}
			if seen[stroke] {
				continue
			}
			seen[stroke] = true
			ui.Shortcut(stroke.Mods, stroke.Key, func() {
				if !ui.Current().ShortcutRepeated() {
					a.scopedKey(ui.KeyEvent{Mods: stroke.Mods, Key: stroke.Key}, nil)
				}
			})
		}
	})
	ui.Watch(ui.Current().WindowActive().Get, func(on, _ bool) {
		if !on {
			a.endChord()
		}
	})
	ui.OnCleanup(a.endChord)
	if a.win != nil || a.manager != nil {
		// Menu accelerators may win before the focused view, especially on
		// Windows and Linux. Let the recorder or pending chord see those keys.
		type menuState struct {
			sub                 subscription
			terminal, recording bool
			actions             desktopActionState
			historyVersion      int
		}
		initialized := false
		ui.Watch(func() menuState {
			histVer := 0
			if a.history != nil && a.history.version != nil {
				histVer = a.history.version.Get()
			}
			return menuState{subscription{k.version.Get(), k.prefix.Get()}, a.terminalFocused(), k.recording.Get(), a.desktopActions(), histVer}
		}, func(_, _ menuState) {
			if !initialized {
				initialized = true
				if a.manager != nil {
					return
				}
			}
			a.refreshMenu()
		})
	}
}

func (a *app) startChord(stroke ui.KeyShortcut) {
	k := a.keys
	k.prefix.Set(stroke)
	if d := a.current(); d != nil && d.diff != nil {
		k.diff = d
		a.setDiffChord(d, true)
	}
	k.cancel = ui.Current().After(3*time.Second, a.endChord)
}

func (a *app) endChord() {
	k := a.keys
	if k.cancel != nil {
		k.cancel()
		k.cancel = nil
	}
	if k.diff != nil {
		a.setDiffChord(k.diff, false)
		k.diff = nil
	}
	k.prefix.Set(ui.KeyShortcut{})
}

// Give a scoped action priority over a workbench action. A chord keeps
// only its first stroke, never a closure over the previously focused view.
func (a *app) scopedKey(e ui.KeyEvent, actions map[string]func()) bool {
	if e.Key == ui.KeyUnknown {
		return false
	}
	k := a.keys
	stroke := ui.KeyShortcut{Mods: e.Mods, Key: e.Key}
	h := hotkey{first: stroke}
	prefix := k.prefix.Peek()
	if !prefix.IsZero() {
		if e.Repeat {
			return true
		}
		a.endChord()
		h = hotkey{first: prefix, second: stroke}
	}
	starts := false
	for id, action := range actions {
		for _, key := range k.peek(id) {
			if h == key {
				if !e.Repeat {
					action()
				}
				return true
			}
			if key.first == stroke && !key.second.IsZero() {
				starts = true
			}
		}
	}
	if id, ok := k.global[h]; ok && a.canRunWorkbench(id) {
		if !e.Repeat {
			a.runWorkbench(id)
		}
		return true
	}
	if !prefix.IsZero() {
		return true
	}
	if starts || k.globalPrefixes[stroke] && a.workbenchReady(false) {
		if !e.Repeat {
			a.startChord(stroke)
		}
		return true
	}
	return false
}

// Handle chords before the editor consumes the prefix. A second stroke
// may itself be a native menu shortcut, such as Save in Cmd+K Cmd+S.
func (a *app) editorChord(e ui.KeyEvent) bool {
	if e.Key == ui.KeyUnknown {
		return false
	}
	if e.Key == ui.KeyEscape && e.Mods == 0 {
		if d := a.current(); d != nil && d.lspPeek != nil {
			a.closeLSPPeek(d)
			return true
		}
	}
	k := a.keys
	stroke := ui.KeyShortcut{Mods: e.Mods, Key: e.Key}
	if a.gitLineKey(e, stroke) {
		return true
	}
	if first := k.prefix.Peek(); !first.IsZero() {
		if e.Repeat {
			return true
		}
		if cmd, ok := k.chords[hotkey{first: first, second: stroke}]; ok {
			a.endChord()
			if d := a.current(); d != nil {
				if d.edit != nil {
					d.edit.Run(cmd)
				} else if d.diff != nil {
					d.diff.Run(cmd)
				}
			}
			return true
		}
		return a.scopedKey(e, nil)
	}
	// On macOS an Option shortcut may otherwise become text before it
	// reaches a window shortcut.
	if _, bound := k.global[hotkey{first: stroke}]; bound {
		return a.scopedKey(e, nil)
	}
	if k.editorPrefixes[stroke] && a.canRunMenu(false) {
		if !e.Repeat {
			a.startChord(stroke)
		}
		return true
	}
	return false
}

func (a *app) menuAccelerator(id string, terminal bool) string {
	keys := a.keys.peek(id)
	if len(keys) == 0 || !keys[0].second.IsZero() || a.keys.recording.Peek() || !a.keys.prefix.Peek().IsZero() {
		return ""
	}
	if a.mergeOwnsKey(keys[0]) {
		return ""
	}
	stroke := keys[0].first
	if terminal && (stroke.Mods == ui.Cmd || id == "workbench.find") && id != "workbench.terminal" {
		return ""
	}
	acc := keys[0].accelerator()
	if stroke.Mods&ui.Cmd != 0 && id != "workbench.terminal" && id != "workbench.newTerminal" {
		name := "Ctrl+"
		if ui.Cmd == ui.Super {
			name = "Super+"
		}
		acc = strings.Replace(acc, name, "CmdOrCtrl+", 1)
	}
	return acc
}

// MyGo expands the built-in Edit, Window and application menus in NewMenu.
// Clear their accelerators during recording and chord entry as well. A
// remapped editor shortcut must not fall through to the old Edit action.
func (a *app) configureMenuKeys(menu *mygo.Menu) {
	capturing := a.keys.recording.Peek() || !a.keys.prefix.Peek().IsZero()
	editActions := map[mygo.MenuRole]string{
		mygo.RoleUndo: "editor.undo", mygo.RoleRedo: "editor.redo", mygo.RoleSelectAll: "editor.selectAll",
		mygo.RoleCopy: "editor.copy", mygo.RoleCut: "editor.cut", mygo.RolePaste: "editor.paste",
	}
	for _, parent := range menu.Items() {
		for _, item := range parent.Submenu {
			if item.Accelerator == "" {
				continue
			}
			id := editActions[item.Role]
			// A remapped Edit action belongs to the focused editor. Giving
			// its new key to the menu would remap every text input too.
			_, modified := a.keys.overrides[id]
			if capturing || id != "" && modified {
				item.SetAccelerator("")
			}
		}
	}
}
