package main

import (
	"testing"

	"github.com/egoist/mygo/ui"

	"mte/internal/settings"
)

func TestCommandPaletteEditor(t *testing.T) {
	a, tt, d := openStatusFile(t, "app.go", "package main")
	tt.Key(ui.Cmd, ui.KeyA)
	click(t, tt, "快速打开")
	tt.Type(">uppercase")
	if !tt.Focused("搜索命令") || !tt.HasExactText("转换为大写") {
		t.Fatal(tt.Texts())
	}
	tt.Key(0, ui.KeyEnter)
	until(t, tt, func() bool { return d.modified() })
	if a.quick.open.Peek() || d.edit.Buffer.String() != "PACKAGE MAIN" {
		t.Fatal("command missed editor selection", tt.Texts())
	}
	tt.Key(ui.Cmd|ui.Shift, ui.KeyP)
	if !tt.Focused("搜索命令") || tt.TextInputState().Text != ">" {
		t.Fatal(tt.Texts())
	}
	tt.Type("撤销")
	click(t, tt, "撤销")
	until(t, tt, func() bool { return !d.modified() })
	if d.edit.Buffer.String() != "package main" {
		t.Fatal("undo did not affect editor")
	}
	tt.Key(ui.Cmd, ui.KeyP)
	click(t, tt, "显示并运行命令")
	tt.Type("自动换行")
	click(t, tt, "自动换行")
	until(t, tt, func() bool { return d.wrap.Peek() })
	if !d.edit.SoftWrap || d.modified() {
		t.Fatal("wrap did not use the editor state")
	}
	tt.Key(ui.Cmd, ui.KeyP)
	tt.Type(">toggle comment")
	tt.Key(0, ui.KeyEnter)
	until(t, tt, func() bool { return d.modified() })
	tt.Key(ui.Cmd, ui.KeyP)
	tt.Type(">save")
	tt.Key(0, ui.KeyEnter)
	until(t, tt, func() bool { return !d.saving.Peek() && !d.modified() })
	checkBytes(t, d, "// package main")
}

func TestCommandPaletteNavigation(t *testing.T) {
	a, tt, d := openStatusFile(t, "app.go", "package main\nfunc Start() {}\n")
	tt.Key(ui.Cmd, ui.KeyP)
	tt.Type(">转到行")
	tt.Key(0, ui.KeyEnter)
	until(t, tt, func() bool { return tt.Focused("转到行或列") })
	tt.Type("2")
	tt.Key(0, ui.KeyEnter)
	if d.edit.CursorPos().Line != 1 {
		t.Fatal("go to command did not jump")
	}
	tt.Key(ui.Cmd, ui.KeyP)
	tt.Type(">symbol")
	tt.Key(0, ui.KeyEnter)
	until(t, tt, func() bool { return tt.Focused("搜索当前文件的符号") && tt.HasExactText("Start") })
	tt.Key(ui.Cmd|ui.Shift, ui.KeyP)
	if tt.TextInputState().Text != ">" || !tt.Focused("搜索命令") {
		t.Fatal(tt.Texts())
	}
	tt.Key(0, ui.KeyBackspace)
	if !tt.Focused("搜索文件名或路径") {
		t.Fatal(tt.Texts())
	}
	tt.Type(">不存在的测试命令")
	tt.Key(0, ui.KeyEnter)
	if !a.quick.open.Peek() || !tt.HasExactText("没有匹配的命令") {
		t.Fatal(tt.Texts())
	}
	tt.Key(0, ui.KeyEscape)
	if a.quick.open.Peek() || d.modified() || d.edit.CursorPos().Line != 1 {
		t.Fatal("Escape ran an action or moved cursor")
	}
	tt.Key(ui.Cmd|ui.Shift, ui.KeyP)
	tt.Type("选择缩进")
	tt.Key(0, ui.KeyEnter)
	until(t, tt, func() bool { return tt.HasExactText("使用空格缩进") })
	tt.Key(0, ui.KeyEscape)
	tt.Key(ui.Cmd, ui.KeyP)
	tt.Type(">设置")
	tt.Key(0, ui.KeyEnter)
	until(t, tt, func() bool { return a.prefs.open.Peek() && tt.Focused("搜索设置") })
}

func TestCommandPaletteContext(t *testing.T) {
	root := t.TempDir()
	write(t, root, "note.txt", "old")
	a, tt, c := preferenceApp(t, root, settings.Store{})
	tt.Key(ui.Cmd|ui.Shift, ui.KeyP)
	tt.Type("自动换行")
	if !tt.HasExactText("没有匹配的命令") {
		t.Fatal("editing without an active file", tt.Texts())
	}
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type(">切换侧边栏")
	tt.Key(0, ui.KeyEnter)
	until(t, tt, func() bool { return a.hidden.Peek() })
	tt.Key(ui.Cmd, ui.KeyB)
	d := openPreferenceFile(t, a, tt, "note.txt")
	tt.Type("draft")
	c.Post(func() {
		seen := map[string]bool{}
		for _, cmd := range a.availableCommands() {
			if cmd.title == "" || cmd.run == nil || seen[cmd.id()] {
				t.Error("invalid or duplicate command", cmd.id())
			}
			seen[cmd.id()] = true
		}
	})
	tt.Frame()
	tt.Key(ui.Cmd, ui.KeyP)
	tt.Type(">关闭标签页")
	tt.Key(0, ui.KeyEnter)
	until(t, tt, func() bool { return a.confirm.Peek() })
	click(t, tt, "取消")
	if d != a.current() || !d.modified() {
		t.Fatal("close did not respect unsaved changes")
	}
}

func TestCommandSearchRanking(t *testing.T) {
	var list commandList
	list.add("查看", "切换行号", "toggleLineNumbers 显示行号", "", func() {})
	list.add("Git", "刷新状态", "refresh status", "", func() {})
	list.add("编辑", "复制", "copy", ui.ShortcutText(ui.Cmd, ui.KeyC), func() {})
	list.add("资源管理器", "复制", "copy file 复制文件", "", func() {})
	list.add("编辑", "切换行注释", "toggleComment Toggle Line Comment", "", func() {})
	for q, want := range map[string]string{
		"> Git": "Git：刷新状态", ">git: refresh": "Git：刷新状态",
		">复制": "编辑：复制", ">资源管理器 复制": "资源管理器：复制",
		">toggle line comment": "编辑：切换行注释", ">切注": "编辑：切换行注释",
		">" + ui.ShortcutText(ui.Cmd, ui.KeyC): "编辑：复制",
	} {
		got := list.filter(q)
		if len(got) == 0 || got[0].id() != want {
			t.Fatalf("%q got %v want %q", q, got, want)
		}
	}
	if got := list.filter(">git"); len(got) != 1 {
		t.Fatal("unrelated commands leaked into Git results", got)
	}
}

func TestCommandPaletteKeyboardAndTheme(t *testing.T) {
	a, tt, d := openStatusFile(t, "main.go", "package main\n")
	tt.Key(ui.Cmd|ui.Shift, ui.KeyP)
	tt.Type("行注释")
	checkSurface(t, tt, "可用命令", false)
	tt.SetDark(true)
	checkSurface(t, tt, "可用命令", true)
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type(">设置")
	tt.Key(0, ui.KeyEscape)
	if a.prefs.open.Peek() || d.modified() {
		t.Fatal("escape ran a command")
	}
	tt.Key(ui.Cmd, ui.KeyP)
	tt.Type(">主题")
	tt.Key(0, ui.KeyEnter)
	until(t, tt, func() bool { return a.prefs.open.Peek() })
	if !tt.HasExactText("颜色主题") || tt.HasExactText("字体大小") {
		t.Fatal("theme setting not focused", tt.Texts())
	}
	tt.Key(0, ui.KeyEscape)
	tt.Key(ui.Cmd|ui.Shift, ui.KeyP)
	tt.Type("注释")
	tt.Key(0, ui.KeyDown)
	tt.Key(0, ui.KeyEnter)
	until(t, tt, func() bool { return d.modified() })
	if d.edit.Buffer.String() == "// package main\n" {
		t.Fatal("down arrow did not change the selected command")
	}
}
