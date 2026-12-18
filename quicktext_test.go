package main

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
)

func TestQuickTextWorkspace(t *testing.T) {
	parent := t.TempDir()
	root := filepath.Join(parent, "project")
	write(t, parent, "outside.txt", "needle")
	write(t, root, "node_modules/ignored.txt", "needle")
	write(t, root, "other/main.txt", "unrelated")
	const prefix = "中文🌱 Needle 中🚀"
	write(t, root, "src/main.txt", "title\r\n"+prefix+"needle\r\n")
	a, tt := testApp(t, root)
	click(t, tt, "快速打开")
	tt.Type("%")
	if !tt.Focused("搜索工作区内容") || !tt.HasText("输入关键词搜索文件内容") {
		t.Fatal(tt.Texts())
	}
	tt.Type("needle")
	tt.Advance(160 * time.Millisecond)
	until(t, tt, func() bool { return tt.HasText("2 条结果") })
	if !tt.HasExactText("行 2，列 5") || !tt.HasExactText("行 2，列 14") {
		t.Fatal("result labels should count characters", tt.Texts())
	}
	// Both hits are on the same line. Choose the second, past multibyte text.
	tt.Key(0, ui.KeyDown)
	tt.Key(0, ui.KeyEnter)
	until(t, tt, func() bool { return a.current() != nil })
	d := a.current()
	if d.path != filepath.Join(root, "src", "main.txt") || d.edit.CursorPos() != (editor.Pos{Line: 1, Col: len(prefix)}) ||
		!tt.HasExactText("行 2，列 14") || a.quick.open.Peek() || a.panel.Peek() != explorer {
		t.Fatalf("wrong content jump: %q %v, %q", d.path, d.edit.CursorPos(), tt.Texts())
	}
}

func TestQuickTextUnsavedTab(t *testing.T) {
	root := t.TempDir()
	write(t, root, "notes.txt", "saved")
	write(t, root, "other.txt", "other")
	a, tt := testApp(t, root)
	d := openPreferenceFile(t, a, tt, "notes.txt")
	tt.Type("draft\n未保存 🌱 目标\n")
	openPreferenceFile(t, a, tt, "other.txt")
	tt.Key(ui.Cmd, ui.KeyP)
	tt.Type("%目标")
	tt.Advance(160 * time.Millisecond)
	until(t, tt, func() bool { return tt.HasText("1 条结果") })
	click(t, tt, "未保存 🌱 目标")
	until(t, tt, func() bool { return !a.quick.open.Peek() })
	if a.current() != d || len(a.tabs.Peek()) != 2 || !d.modified() || !tt.HasExactText("行 2，列 7") {
		t.Fatal("search did not reuse the unsaved buffer", tt.Texts())
	}
	checkBytes(t, d, "saved")
}

func TestQuickTextCancelPending(t *testing.T) {
	root := t.TempDir()
	write(t, root, "current.txt", "first\nsecond")
	write(t, root, "other.txt", "target")
	a, tt := testApp(t, root)
	d := openPreferenceFile(t, a, tt, "current.txt")
	tt.Key(ui.Cmd, ui.KeyP)
	tt.Type("%target")
	tt.Key(0, ui.KeyEnter)
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Key(0, ui.KeyBackspace)
	tt.Advance(160 * time.Millisecond)
	if !tt.Focused("搜索文件名或路径") {
		t.Fatal("clearing the query should restore file search", tt.Texts())
	}
	tt.Type("%target")
	tt.Key(0, ui.KeyEscape)
	tt.Advance(160 * time.Millisecond)
	if a.quick.open.Peek() || a.current() != d || d.modified() || a.loading.Peek() || len(a.tabs.Peek()) != 1 {
		t.Fatal("cancelled search affected the editor", tt.Texts())
	}
}

func TestQuickTextEnterWhileSearching(t *testing.T) {
	root := t.TempDir()
	write(t, root, "a.txt", "unrelated")
	write(t, root, "src/b.txt", "first\rsecond\r你好 [a+b]")
	a, tt := testApp(t, root)
	tt.Key(ui.Cmd|ui.Shift, ui.KeyF)
	tt.Type("unrelated")
	tt.Advance(160 * time.Millisecond)
	until(t, tt, func() bool { return tt.HasExactText("a.txt") })
	tt.Key(ui.Cmd, ui.KeyP)
	click(t, tt, "搜索文本")
	if !tt.Focused("搜索工作区内容") || tt.TextInputState().Text != "%" {
		t.Fatal(tt.Texts())
	}
	tt.Type(" missing")
	tt.Advance(160 * time.Millisecond)
	until(t, tt, func() bool { return tt.HasExactText("0 条结果") })
	tt.Key(0, ui.KeyEnter)
	if !a.quick.open.Peek() || a.current() != nil {
		t.Fatal("zero results opened a file")
	}
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("% [A+B]")
	tt.Key(0, ui.KeyEnter)
	tt.Advance(160 * time.Millisecond)
	until(t, tt, func() bool { return a.current() != nil })
	if d := a.current(); d.title() != "b.txt" || d.edit.CursorPos() != (editor.Pos{Line: 2, Col: len("你好 ")}) || a.quick.open.Peek() || !d.edit.Focused() {
		t.Fatal("queued enter did not open latest literal hit", tt.Texts())
	}
	if a.panel.Peek() != search || a.mode.Peek() != 1 || a.query.Peek() != "unrelated" {
		t.Fatal("quick search overwrote sidebar state")
	}
}

func TestQuickTextWithoutWorkspace(t *testing.T) {
	a, tt := testApp(t, "")
	tt.Key(ui.Cmd, ui.KeyP)
	tt.Type("%abc")
	tt.Advance(160 * time.Millisecond)
	tt.Key(0, ui.KeyEnter)
	if !tt.HasExactText("请先打开文件夹") || !a.quick.open.Peek() || a.current() != nil || a.loading.Peek() {
		t.Fatal(tt.Texts())
	}
	tt.Key(0, ui.KeyEscape)
}
