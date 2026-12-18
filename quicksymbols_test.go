package main

import (
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestQuickSymbols(t *testing.T) {
	root := t.TempDir()
	write(t, root, "app.go", "package main\n\ntype Server struct{}\nfunc (s Server) Start() {}\nfunc Stop() {}\n")
	write(t, root, "other.go", "package main\nfunc Other() {}\n")
	a, tt := testApp(t, root)
	d := openPreferenceFile(t, a, tt, "app.go")
	tt.Type("// draft\n")
	click(t, tt, "快速打开")
	tt.Type("@")
	until(t, tt, func() bool { return tt.HasExactText("Start") })
	if !tt.Focused("搜索当前文件的符号") || tt.HasExactText("Other") || !tt.HasExactText("第 5 行") || !tt.HasExactText("方法") {
		t.Fatal(tt.Texts())
	}
	tt.Type("st")
	if tt.HasExactText("第 4 行") || !tt.HasExactText("Stop") {
		t.Fatal(tt.Texts())
	}
	tt.Key(0, ui.KeyDown)
	tt.Key(0, ui.KeyEnter)
	until(t, tt, func() bool { return !a.quick.open.Peek() })
	if !tt.HasExactText("行 6，列 6") || a.current() != d || !d.modified() {
		t.Fatal(tt.Texts())
	}
	tt.Key(ui.Cmd, ui.KeyP)
	click(t, tt, "转到编辑器中的符号")
	if tt.TextInputState().Text != "@" {
		t.Fatal(tt.TextInputState().Text)
	}
	until(t, tt, func() bool { return tt.HasExactText("Start") })
	click(t, tt, "Start")
	until(t, tt, func() bool { return !a.quick.open.Peek() })
	if !tt.HasExactText("行 5，列 17") {
		t.Fatal(tt.Texts())
	}
	tt.Key(ui.Cmd, ui.KeyZ)
	if d.modified() {
		t.Fatal("symbol jump corrupted undo")
	}
}

func TestSymbolModeSwitchAndCancel(t *testing.T) {
	a, tt, d := openStatusFile(t, "app.py", "class Example:\n    def run(self): pass\n"+strings.Repeat("\n", 100)+"async def load_result(): pass\n")
	tt.Key(ui.Ctrl, ui.KeyG)
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("@ldr")
	until(t, tt, func() bool { return tt.HasExactText("load_result") })
	if d.edit.ScrollY() == 0 {
		t.Fatal("selected symbol did not preview")
	}
	tt.Key(0, ui.KeyEscape)
	if d.edit.ScrollY() != 0 || d.edit.Cursor() != 0 || d.modified() {
		t.Fatal("preview wasn't cancelled")
	}
	tt.Key(ui.Cmd, ui.KeyP)
	tt.Type("@NotFound")
	until(t, tt, func() bool { return tt.HasText("没有匹配的符号") })
	tt.Key(0, ui.KeyEnter)
	if !a.quick.open.Peek() {
		t.Fatal("no result should keep picker open")
	}
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("@")
	tt.Key(0, ui.KeyBackspace)
	if !tt.Focused("搜索文件名或路径") || tt.TextInputState().Text != "" {
		t.Fatal(tt.Texts())
	}
	tt.Type("@")
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type(":2:4")
	tt.Key(0, ui.KeyEnter)
	if !tt.HasExactText("行 2，列 4") || d.modified() {
		t.Fatal(tt.Texts())
	}
}

func TestSymbolUnicodeAndPendingEnter(t *testing.T) {
	a, tt, d := openStatusFile(t, "sample.ts", "// saved\n")
	tt.Type("const 标签 = '🌱'; export const onClick = () => {}\n")
	tt.Key(ui.Cmd, ui.KeyP)
	tt.Type("@onclick")
	tt.Key(0, ui.KeyEnter)
	until(t, tt, func() bool { return !a.quick.open.Peek() })
	if d.edit.Cursor() != len("const 标签 = '🌱'; export const ") || !d.modified() {
		t.Fatal("did not jump to Unicode position", tt.Texts())
	}
	checkBytes(t, d, "// saved\n")
}

func TestSymbolQualification(t *testing.T) {
	a, tt, d := openStatusFile(t, "service.go", "package main\ntype Service struct{ Port int }\ntype Server interface{ Start() }\nfunc (s *Service) Start() {}\n")
	tt.Key(ui.Cmd, ui.KeyP)
	tt.Type("@st")
	until(t, tt, func() bool { return tt.HasExactText("Start") })
	if tt.HasExactText("Port") || !tt.HasExactText("第 3 行") || !tt.HasExactText("第 4 行") {
		t.Fatal("unqualified search should only test the member name", tt.Texts())
	}
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("@Service.Start")
	tt.Key(0, ui.KeyEnter)
	until(t, tt, func() bool { return !a.quick.open.Peek() })
	if d.edit.CursorPos().Line != 3 || d.modified() {
		t.Fatal("wrong method selected")
	}
}

func TestSymbolEmpty(t *testing.T) {
	root := t.TempDir()
	write(t, root, "notes.txt", "no symbols")
	a, tt := testApp(t, root)
	tt.Key(ui.Cmd, ui.KeyP)
	tt.Type("@")
	tt.Key(0, ui.KeyEnter)
	if !tt.HasExactText("请先打开文件，再搜索符号。") || !a.quick.open.Peek() {
		t.Fatal(tt.Texts())
	}
	tt.Key(0, ui.KeyEscape)
	d := openPreferenceFile(t, a, tt, "notes.txt")
	tt.Key(ui.Cmd, ui.KeyP)
	tt.Type("@")
	until(t, tt, func() bool { return tt.HasText("当前文件中没有可用的符号") })
	tt.Key(0, ui.KeyEnter)
	tt.Key(0, ui.KeyEscape)
	if a.current() != d || d.modified() || a.quick.open.Peek() {
		t.Fatal(tt.Texts())
	}
}
