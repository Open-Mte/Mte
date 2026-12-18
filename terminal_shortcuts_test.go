package main

import (
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestTerminalControlKeys(t *testing.T) {
	a := newApp("")
	for _, key := range []ui.Key{ui.KeyC, ui.KeyD, ui.KeyJ, ui.KeyL, ui.KeyO, ui.KeyP, ui.KeyS, ui.KeyW, ui.KeyBackslash} {
		if a.terminalKey(ui.Ctrl, key) {
			t.Errorf("terminal intercepted shell control key %v", key)
		}
	}
	if !strings.HasSuffix(a.keys.text("workbench.terminal"), "`") || a.keys.text("workbench.newTerminal") == a.keys.text("workbench.terminal") {
		t.Fatal("terminal shortcuts missing or indistinguishable")
	}
}

func TestTerminalShortcuts(t *testing.T) {
	a, tt, d := openStatusFile(t, "notes.txt", "draft")
	sessions := fakeTerminals(a)
	tt.Key(ui.Ctrl, ui.KeyBackquote)
	until(t, tt, func() bool { return tt.Focused("Shell 1") })
	for _, goos := range []string{"windows", "linux"} {
		for _, menu := range a.menu(goos).Items() {
			for _, it := range menu.Submenu {
				switch it.Accelerator {
				case "CmdOrCtrl+O", "CmdOrCtrl+W", "CmdOrCtrl+S", "CmdOrCtrl+P", "CmdOrCtrl+B", "CmdOrCtrl+Shift+F":
					t.Errorf("%s menu intercepted terminal key %q", goos, it.Accelerator)
				}
			}
		}
	}
	tt.Key(ui.Ctrl, ui.KeyW)
	tt.Key(ui.Cmd|ui.Shift, ui.KeyP)
	if a.current() != d || !tt.Focused("搜索命令") {
		t.Fatal("terminal shortcut closed document or missed command palette")
	}
	tt.Key(0, ui.KeyEscape)
	tt.Key(ui.Ctrl|ui.Shift, ui.KeyBackquote)
	until(t, tt, func() bool { return tt.Focused("Shell 2") })
	if ui.Cmd == ui.Super {
		tt.Key(ui.Cmd, ui.KeyBackslash)
	} else {
		tt.Key(ui.Ctrl|ui.Shift, ui.Key5)
	}
	until(t, tt, func() bool { return tt.Focused("Shell 3") })
	if ui.Cmd == ui.Super {
		tt.Key(ui.Cmd, ui.KeyW)
	} else {
		tt.Key(ui.Ctrl, ui.KeyBackquote)
	}
	if !d.edit.Focused() || a.current() != d || len(*sessions) != 3 || len(a.tabs.layout.Peek().groups()) != 1 {
		t.Fatal("terminal actions changed editor groups or failed to return focus")
	}
}
