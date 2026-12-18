package main

import (
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"

	"mte/internal/settings"
)

func editorPalette(t *testing.T, a *app, d *document) map[string]paletteCommand {
	t.Helper()
	var list commandList
	a.editorCommands(&list, d)
	commands := make(map[string]paletteCommand)
	for _, c := range list {
		if c.run == nil || commands[c.title].run != nil {
			t.Fatalf("invalid or duplicate editor command: %s", c.title)
		}
		commands[c.title] = c
	}
	return commands
}

func TestEditorPaletteCommands(t *testing.T) {
	root := t.TempDir()
	write(t, root, "code.go", "package main\n")
	write(t, root, "notes.txt", "draft")
	a, tt, c := preferenceApp(t, root, settings.Store{})
	d := openPreferenceFile(t, a, tt, "code.go")
	commands := editorPalette(t, a, d)
	if commands["撤销"].run != nil || commands["重做"].run != nil || commands["查找下一个"].run != nil {
		t.Fatal("undo, redo and find history should be empty")
	}
	if commands["切换行注释"].shortcut != ui.ShortcutText(ui.Cmd, ui.KeySlash) {
		t.Fatal("comment binding differs from editor")
	}
	if ui.Cmd == ui.Super && editorShortcuts[editor.FindPrevious] != "" {
		t.Fatal("Find Previous conflicts with Source Control")
	}
	run := func(title string) {
		t.Helper()
		cmd := editorPalette(t, a, d)[title]
		if cmd.run == nil {
			t.Fatalf("missing command %s", title)
		}
		c.Post(cmd.run)
		tt.Frame()
	}
	run("自动换行")
	if !d.edit.SoftWrap || !d.wrap.Peek() || d.modified() {
		t.Fatal("wrap and toolbar must agree without editing the buffer")
	}
	run("切换行注释")
	if d.edit.Buffer.String() != "// package main\n" || !d.modified() || !d.edit.Focused() {
		t.Fatal("comment was not applied in the editor")
	}
	run("撤销")
	if d.modified() || editorPalette(t, a, d)["重做"].run == nil {
		t.Fatal("undo did not make redo available")
	}
	run("全选")
	run("转换为大写")
	if d.edit.Buffer.String() != "PACKAGE MAIN\n" {
		t.Fatal("case conversion missed the selection")
	}
	other := openPreferenceFile(t, a, tt, "notes.txt")
	if editorPalette(t, a, other)["切换行注释"].run != nil {
		t.Fatal("plain text has no comment syntax")
	}
	c.Post(commands["切换行注释"].run)
	tt.Frame()
	if d.edit.Buffer.String() != "PACKAGE MAIN\n" || other.modified() {
		t.Fatal("command from a stale palette mutated a document")
	}
}

func TestReadOnlyEditorPalette(t *testing.T) {
	d := &document{diff: &editor.DiffState{
		Old: editor.NewBuffer("before"), New: editor.NewBuffer("after"),
	}}
	commands := editorPalette(t, newApp(""), d)
	for _, title := range []string{"复制", "查找", "全选", "下一个更改", "上一个更改"} {
		if commands[title].run == nil {
			t.Errorf("missing read-only command %s", title)
		}
	}
	for _, title := range []string{"剪切", "粘贴", "替换", "删除行", "增加缩进", "转换为大写", "裁剪尾随空格"} {
		if commands[title].run != nil {
			t.Errorf("editing command in read-only comparison: %s", title)
		}
	}
}
