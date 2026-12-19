package app

import (
	"fmt"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"

	"mte/internal/settings"
)

func TestExplorerPaletteRenameOffscreen(t *testing.T) {
	root := t.TempDir()
	for i := range 60 {
		write(t, root, fmt.Sprintf("item%02d.txt", i), "")
	}
	a, tt := testApp(t, root)
	until(t, tt, func() bool { return tt.HasExactText("item00.txt") })
	tt.DropFiles(ui.Point{X: 500, Y: 300}, filepath.Join(root, "item59.txt"))
	until(t, tt, func() bool { return a.current() != nil })
	tt.Key(ui.Cmd, ui.KeyP)
	tt.Type(">重命名")
	tt.Key(0, ui.KeyEnter)
	until(t, tt, func() bool { return tt.Focused("重命名 item59.txt") })
	tt.Key(0, ui.KeyEscape)
	if a.current().title() != "item59.txt" || a.files.busy {
		t.Fatal("cancel should preserve the selected file")
	}
}

func TestExplorerPaletteCommands(t *testing.T) {
	root := t.TempDir()
	write(t, root, "src/文 件.go", "package main")
	a, tt, c := preferenceApp(t, root, settings.Store{})
	until(t, tt, func() bool { return tt.HasExactText("src") })
	commands := func() map[string]func() {
		t.Helper()
		runs := map[string]func(){}
		c.Post(func() {
			if a.explorerCommands == nil {
				return
			}
			var list commandList
			a.explorerCommands(&list)
			for _, cmd := range list {
				runs[cmd.title] = cmd.run
			}
		})
		tt.Frame()
		return runs
	}
	run := func(title string) {
		t.Helper()
		fn := commands()[title]
		if fn == nil {
			t.Fatalf("missing command %q", title)
		}
		c.Post(fn)
		tt.Frame()
	}
	blank := commands()
	if blank["删除"] != nil || blank["重命名…"] != nil || blank["粘贴"] != nil || blank["复制路径"] == nil {
		t.Fatal("invalid commands for the workspace root")
	}
	click(t, tt, "src")
	openPreferenceFile(t, a, tt, "文 件.go")
	tt.Type("draft ")
	run("复制相对路径")
	if tt.Clipboard() != filepath.Join("src", "文 件.go") {
		t.Fatal(tt.Clipboard())
	}
	run("复制")
	if commands()["粘贴"] == nil {
		t.Fatal("copied file should enable paste")
	}
	run("重命名…")
	if !tt.Focused("重命名 文 件.go") {
		t.Fatal(tt.Texts())
	}
	tt.Key(0, ui.KeyEscape)
	// Select the directory without changing the active editor.
	click(t, tt, "src")
	run("删除")
	if !a.files.confirm.Peek() || !tt.HasExactText("你正在删除文件夹 src，但其中 1 个文件中有未保存的更改。是否要继续?") ||
		!tt.HasExactText("如果不保存，你的更改将丢失。") {
		t.Fatal(tt.Texts())
	}
	click(t, tt, "取消")
	if !a.current().modified() || a.files.busy {
		t.Fatal("cancel changed the dirty document")
	}
	stale := commands()["删除"]
	c.Post(func() { a.showPanel(search) })
	tt.Frame()
	if a.explorerCommands != nil {
		t.Fatal("an unmounted tree still provides commands")
	}
	c.Post(stale)
	tt.Frame()
	if a.files.confirm.Peek() {
		t.Fatal("stale action still targets a previous tree")
	}
}
