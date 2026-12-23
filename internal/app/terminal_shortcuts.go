package app

import "github.com/egoist/mygo/ui"

// The shell owns its control keys. Only terminal actions and explicit
// workbench bindings reserved for the terminal go before the shell.
func (a *app) terminalKey(mods ui.Modifiers, key ui.Key) bool {
	stroke := ui.KeyShortcut{Mods: mods, Key: key}
	if a.keys.prefix.Peek().IsZero() && (mods == ui.Ctrl || ui.Cmd == ui.Ctrl && mods == ui.Ctrl|ui.Shift && key == ui.KeyF) {
		reserved := false
		for _, id := range []string{"workbench.terminal", "workbench.newTerminal", "workbench.commands", "terminal.find", "terminal.split"} {
			for _, h := range a.keys.peek(id) {
				if h.first == stroke {
					reserved = true
				}
			}
		}
		if !reserved {
			return false
		}
	}
	return a.scopedKey(ui.KeyEvent{Mods: mods, Key: key}, map[string]func(){
		"terminal.split": a.splitTerminal,
		"terminal.find": func() {
			if active := a.terminals.active.Peek(); active != nil {
				active.Find()
			}
		},
	})
}

func (a *app) closeFocused() {
	if a.terminalFocused() {
		if a.dock.peekZoneOf(viewTerminal) == dockEditor {
			a.closeCurrent()
			return
		}
		a.hideViewContainer(viewTerminal)
		return
	}
	a.closeCurrent()
}

// macOS splits the focused area with the same command in both views.
// Ctrl+Backslash belongs to the shell on Windows and Linux.
func terminalSplitKeyID() string {
	if ui.Cmd == ui.Super {
		return "workbench.splitRight"
	}
	return "terminal.split"
}
