package main

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
)

func TestQuickWorkspaceSymbols(t *testing.T) {
	root := t.TempDir()
	write(t, root, "client/service.go", "package client\nfunc Stop() {}\nfunc Start() {}\n")
	const prefix = "func /*标签🌱*/ "
	write(t, root, "server/service.go", "package server\r\n"+prefix+"Start() {}\r\n")
	a, tt := testApp(t, root)
	click(t, tt, "快速打开")
	tt.Type("#")
	until(t, tt, func() bool { return tt.HasExactText("Stop") && tt.HasExactText("server/service.go") })
	if !tt.Focused("搜索工作区的符号") || !tt.HasExactText("Start") || a.current() != nil {
		t.Fatal(tt.Texts())
	}
	tt.Type("sTrT")
	until(t, tt, func() bool {
		return !tt.HasExactText("Stop") && tt.HasExactText("client/service.go") && tt.HasExactText("server/service.go")
	})
	if !tt.HasExactText("行 2，列 14") {
		t.Fatal("expected a character column in the picker", tt.Texts())
	}
	tt.Key(0, ui.KeyDown)
	tt.Key(0, ui.KeyEnter)
	until(t, tt, func() bool { return a.current() != nil })
	d := a.current()
	if d.path != filepath.Join(root, "server", "service.go") || d.edit.CursorPos() != (editor.Pos{Line: 1, Col: len(prefix)}) ||
		a.quick.open.Peek() || !d.edit.Focused() || len(a.tabs.Peek()) != 1 {
		t.Fatal("wrong jump for same-name declarations", d.path, d.edit.CursorPos(), tt.Texts())
	}
}

func TestQuickWorkspaceSymbolsUnsavedTab(t *testing.T) {
	root := t.TempDir()
	const saved = "package main\nfunc Old() {}\n"
	write(t, root, "app.go", saved)
	write(t, root, "other.go", "package main\nfunc Reset() {}\n")
	a, tt := testApp(t, root)
	d := openPreferenceFile(t, a, tt, "app.go")
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("package main\ntype Service struct{}\nfunc (s Service) Reset() {}\n")
	openPreferenceFile(t, a, tt, "other.go")
	tt.Key(ui.Cmd, ui.KeyP)
	click(t, tt, "转到工作区中的符号")
	if tt.TextInputState().Text != "#" {
		t.Fatal(tt.TextInputState().Text)
	}
	tt.Type("Service.Reset")
	until(t, tt, func() bool { return tt.HasExactText("Reset") && tt.HasExactText("Service") })
	click(t, tt, "Reset")
	until(t, tt, func() bool { return !a.quick.open.Peek() })
	if a.current() != d || len(a.tabs.Peek()) != 2 || !d.modified() || !tt.HasExactText("行 3，列 18") {
		t.Fatal("expected the method in the existing unsaved tab", tt.Texts())
	}
	checkBytes(t, d, saved)
}

func TestQuickWorkspaceSymbolsSwitchModes(t *testing.T) {
	root := t.TempDir()
	write(t, root, "local.go", "package main\nfunc Local() {}\n")
	write(t, root, "remote.go", "package main\nfunc Remote() {}\n")
	a, tt := testApp(t, root)
	d := openPreferenceFile(t, a, tt, "local.go")
	tt.Key(ui.Cmd, ui.KeyP)
	tt.Type("@Remote")
	until(t, tt, func() bool { return tt.HasText("没有匹配的符号") })
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("#Remote")
	until(t, tt, func() bool { return tt.HasExactText("Remote") })
	tt.Type("Missing")
	until(t, tt, func() bool { return tt.HasText("没有匹配的符号") })
	tt.Key(0, ui.KeyEnter)
	if !a.quick.open.Peek() || a.loading.Peek() {
		t.Fatal("empty results must not open a stale match")
	}
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type(":2:3")
	tt.Key(0, ui.KeyEnter)
	if a.quick.open.Peek() || a.current() != d || !tt.HasExactText("行 2，列 3") {
		t.Fatal(tt.Texts())
	}
}

func TestQuickWorkspaceSymbolsEarlyEnter(t *testing.T) {
	root := t.TempDir()
	// Exercise asynchronous ranking. A later exact match must outrank earlier prefixes.
	write(t, root, "a.go", "package main\n"+strings.Repeat("func LaunchNext() {}\n", 5100))
	write(t, root, "z.go", "package main\nfunc Launch() {}\n")
	a, tt := testApp(t, root)
	tt.Key(ui.Cmd, ui.KeyP)
	tt.Type("#launch")
	tt.Key(0, ui.KeyEnter)
	until(t, tt, func() bool { return a.current() != nil })
	if a.current().title() != "z.go" || !tt.HasExactText("行 2，列 6") || a.quick.open.Peek() {
		t.Fatal("expected the best match across all files", tt.Texts())
	}
}

func TestQuickWorkspaceSymbolsReopen(t *testing.T) {
	root := t.TempDir()
	write(t, root, "src/client.py", "def original(): pass\n")
	a, tt := testApp(t, root)
	tt.Key(ui.Cmd, ui.KeyP)
	tt.Type(">转到工作区中的符号")
	tt.Key(0, ui.KeyEnter)
	until(t, tt, func() bool { return tt.HasExactText("original") })
	if tt.TextInputState().Text != "#" {
		t.Fatal(tt.TextInputState().Text)
	}
	tt.Key(0, ui.KeyBackspace)
	if !tt.Focused("搜索文件名或路径") {
		t.Fatal(tt.Texts())
	}
	tt.Key(0, ui.KeyEscape)
	write(t, root, "src/client.py", "def updated(): pass\n")
	tt.Key(ui.Cmd, ui.KeyP)
	tt.Type("#")
	until(t, tt, func() bool { return tt.HasExactText("updated") })
	if tt.HasExactText("original") || a.current() != nil {
		t.Fatal("reopening # left stale declarations or opened a tab", tt.Texts())
	}
	tt.Key(0, ui.KeyEscape)
}

func TestQuickWorkspaceSymbolsNoFolder(t *testing.T) {
	a, tt := testApp(t, "")
	tt.Key(ui.Cmd, ui.KeyP)
	tt.Type("#start")
	tt.Key(0, ui.KeyEnter)
	if !tt.HasExactText("请先打开文件夹") || !a.quick.open.Peek() || a.current() != nil {
		t.Fatal(tt.Texts())
	}
	tt.Key(0, ui.KeyEscape)
}
