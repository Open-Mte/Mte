package main

import (
	"slices"
	"testing"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

func TestDesktopMenus(t *testing.T) {
	a := newApp("")
	for _, tc := range []struct{ goos, reveal, trash string }{
		{"darwin", "在 Finder 中显示", "废纸篓"},
		{"windows", "在文件资源管理器中显示", "回收站"},
		{"linux", "在文件管理器中显示", "回收站"},
	} {
		t.Run(tc.goos, func(t *testing.T) {
			if reveal, trash := fileManagerLabels(tc.goos); reveal != tc.reveal || trash != tc.trash {
				t.Fatalf("file manager labels: %q %q", reveal, trash)
			}
			menus := a.menu(tc.goos).Items()
			if tc.goos == "darwin" {
				if len(menus) != 7 || menus[0].Role != mygo.RoleAppMenu || menus[6].Role != mygo.RoleWindowMenu {
					t.Fatal("missing standard macOS menus")
				}
				menus = menus[1:6]
			}
			if len(menus) != 5 || menus[0].Label != "文件" || menus[1].Role != mygo.RoleEditMenu || menus[2].Label != "查看" || menus[3].Label != "转到" || menus[4].Label != "终端" {
				t.Fatal("expected File, Edit, View, Go and Terminal menus")
			}
			files := menus[0].Submenu
			if !slices.ContainsFunc(files, func(it *mygo.MenuItem) bool {
				return it.Label == "关闭标签页" && it.Accelerator == "CmdOrCtrl+W" && it.Click != nil
			}) {
				t.Fatal("missing tab close command")
			}
			quit := slices.ContainsFunc(files, func(it *mygo.MenuItem) bool { return it.Role == mygo.RoleQuit })
			if quit != (tc.goos != "darwin") {
				t.Fatal("Quit belongs in File only on Windows and Linux")
			}
			for _, action := range []struct {
				menu       *mygo.MenuItem
				label, acc string
			}{
				{menus[2], "终端", "Ctrl+`"},
				{menus[4], "新建终端", "Ctrl+Shift+`"},
			} {
				if !slices.ContainsFunc(action.menu.Submenu, func(it *mygo.MenuItem) bool {
					return it.Label == action.label && it.Accelerator == action.acc && it.Click != nil
				}) {
					t.Errorf("missing %s > %s (%s)", action.menu.Label, action.label, action.acc)
				}
			}
		})
	}
}

func TestQuickOpenShortcutHints(t *testing.T) {
	_, tt := testApp(t, t.TempDir())
	tt.Key(ui.Cmd, ui.KeyP)
	for _, hint := range []string{
		ui.ShortcutText(ui.Cmd, ui.KeyP),
		ui.ShortcutText(ui.Cmd|ui.Shift, ui.KeyP),
		ui.ShortcutText(ui.Ctrl, ui.KeyG),
	} {
		if !tt.HasExactText(hint) {
			t.Fatalf("missing %q in quick open: %q", hint, tt.Texts())
		}
	}
	tt.Key(ui.Cmd|ui.Shift, ui.KeyP)
	tt.Type("reveal")
	if !tt.Focused("搜索命令") || !tt.HasExactText(revealLabel()) {
		t.Fatalf("missing file manager command in palette: %q", tt.Texts())
	}
}
