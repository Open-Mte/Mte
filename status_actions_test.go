package main

import (
	"os"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"

	"mte/internal/textfile"
)

func openStatusFile(t *testing.T, name, text string) (*app, *ui.Tester, *document) {
	t.Helper()
	root := t.TempDir()
	write(t, root, name, text)
	a, tt := testApp(t, root)
	until(t, tt, func() bool { return tt.HasExactText(name) })
	click(t, tt, name)
	until(t, tt, func() bool { return a.current() != nil })
	return a, tt, a.current()
}

func checkBytes(t *testing.T, d *document, want string) {
	t.Helper()
	b, err := os.ReadFile(d.path)
	if err != nil || string(b) != want {
		t.Fatalf("read %q, %v, want %q", b, err, want)
	}
}

func TestPickIndent(t *testing.T) {
	_, tt, d := openStatusFile(t, "config.yaml", "a:\n  b: ok\n")
	click(t, tt, "空格: 2")
	click(t, tt, "使用制表符缩进")
	click(t, tt, "4")
	if !tt.HasExactText("制表符: 4") || d.modified() {
		t.Fatalf("selecting tab settings: %q", tt.Texts())
	}
	tt.Key(0, ui.KeyTab)
	if d.edit.Buffer.Line(0) != "\ta:" {
		t.Fatalf("tab was not applied: %q", d.edit.Buffer.String())
	}
	tt.Key(ui.Cmd, ui.KeyZ)
	click(t, tt, "制表符: 4")
	click(t, tt, "使用空格缩进")
	click(t, tt, "2")
	tt.Key(0, ui.KeyTab)
	if d.edit.Buffer.Line(0) != "  a:" {
		t.Fatalf("spaces were not applied: %q", d.edit.Buffer.String())
	}
	tt.Key(ui.Cmd, ui.KeyZ)
	click(t, tt, "空格: 2")
	click(t, tt, "将缩进转换为制表符")
	if d.edit.Buffer.Line(1) != "\tb: ok" || !d.modified() {
		t.Fatal(d.edit.Buffer.String())
	}
	tt.Key(ui.Cmd, ui.KeyZ)
	if d.modified() {
		t.Fatal("conversion undo failed")
	}
	click(t, tt, "制表符: 2")
	click(t, tt, "从内容中检测缩进方式")
	if !tt.HasExactText("空格: 2") {
		t.Fatal(tt.Texts())
	}
}

func TestPickTabSizeAndCancel(t *testing.T) {
	const text = "\tfirst\n\t\tsecond\n"
	a, tt, d := openStatusFile(t, "tabs.txt", text)
	click(t, tt, "制表符: 4")
	click(t, tt, "更改制表符显示大小")
	// The first row is 1. Move to 3 and back to 2 before accepting.
	tt.Key(0, ui.KeyDown)
	tt.Key(0, ui.KeyDown)
	tt.Key(0, ui.KeyUp)
	tt.Key(0, ui.KeyEnter)
	if !tt.HasExactText("制表符: 2") || d.edit.TabSize != 2 || d.edit.Indent != editor.IndentTabs ||
		d.edit.Buffer.String() != text || d.modified() {
		t.Fatalf("tab width should change without converting indentation: %q", tt.Texts())
	}

	click(t, tt, "制表符: 2")
	tt.Type("zzzzzz")
	tt.Key(0, ui.KeyDown)
	tt.Key(0, ui.KeyEnter)
	if !tt.HasExactText("没有匹配的选项") || tt.HasExactText("使用空格缩进") {
		t.Fatalf("empty search accepted a stale option: %q", tt.Texts())
	}
	tt.Key(0, ui.KeyEscape)
	if a.picker.Peek() != nil || !tt.HasExactText("制表符: 2") || d.modified() {
		t.Fatalf("escape should cancel without changes: %q", tt.Texts())
	}
}

func TestPickTrimTrailingWhitespace(t *testing.T) {
	const text = "\tfirst  \n\tsecond\t\n \t\nend "
	a, tt, d := openStatusFile(t, "trim.txt", text)
	click(t, tt, "选择缩进")
	tt.Type("Trim Trailing Whitespace")
	if !tt.HasExactText("裁剪尾随空格") || tt.HasExactText("使用空格缩进") {
		t.Fatalf("English detail did not filter actions: %q", tt.Texts())
	}
	tt.Key(0, ui.KeyEnter)
	if a.picker.Peek() != nil || d.edit.Buffer.String() != "\tfirst\n\tsecond\n\nend" || !d.modified() {
		t.Fatalf("trimmed text: %q", d.edit.Buffer.String())
	}
	tt.Key(ui.Cmd, ui.KeyZ)
	if d.edit.Buffer.String() != text || d.modified() {
		t.Fatalf("one undo should restore all trailing whitespace: %q", d.edit.Buffer.String())
	}
}

func TestPickLanguage(t *testing.T) {
	a, tt, d := openStatusFile(t, "doc.txt", "let x = 1\n")
	click(t, tt, "纯文本")
	tt.Type("TypeScript")
	tt.Key(0, ui.KeyEnter)
	if a.picker.Peek() != nil || d.edit.Buffer.Language() != editor.LanguageNamed("TypeScript") || !tt.HasExactText("TypeScript") || d.modified() {
		t.Fatalf("language not set: %q", tt.Texts())
	}
	click(t, tt, "TypeScript")
	tt.Key(0, ui.KeyEscape)
	if a.picker.Peek() != nil || d.edit.Buffer.Language().Name != "TypeScript" {
		t.Fatal("escape changed mode")
	}
	click(t, tt, "TypeScript")
	click(t, tt, "自动检测")
	if d.edit.Buffer.Language() != nil || !tt.HasExactText("纯文本") {
		t.Fatalf("auto mode: %q", tt.Texts())
	}
}

func TestPickLineEnding(t *testing.T) {
	_, tt, d := openStatusFile(t, "file.txt", "a\nb\n")
	click(t, tt, "LF")
	click(t, tt, "CRLF")
	if !tt.HasExactText("CRLF") || !tt.HasText("未保存") || !tt.HasExactText("6 B") {
		t.Fatal(tt.Texts())
	}
	checkBytes(t, d, "a\nb\n")
	tt.Key(ui.Cmd, ui.KeyS)
	until(t, tt, func() bool { return !d.saving.Peek() && !d.modified() })
	checkBytes(t, d, "a\r\nb\r\n")
	click(t, tt, "CRLF")
	click(t, tt, "LF")
	click(t, tt, "LF")
	click(t, tt, "CRLF")
	if d.modified() || tt.HasText("未保存") {
		t.Fatal("reverting EOL left dirty mark")
	}
}

func TestSingleLineEnding(t *testing.T) {
	_, tt, d := openStatusFile(t, "empty.txt", "")
	click(t, tt, "LF")
	tt.Type("cr")
	tt.Key(0, ui.KeyEnter)
	if d.ending.Peek() != "\r" {
		t.Fatal("exact CR match should come before CRLF")
	}
	click(t, tt, "CR")
	click(t, tt, "CRLF")
	tt.Type("text\n")
	tt.Key(ui.Cmd, ui.KeyS)
	until(t, tt, func() bool { return !d.saving.Peek() && !d.modified() })
	checkBytes(t, d, "text\r\n")
}

func TestPickEncoding(t *testing.T) {
	a, tt, d := openStatusFile(t, "file.txt", "中文\n")
	click(t, tt, "UTF-8")
	click(t, tt, "通过编码保存")
	click(t, tt, "GBK")
	until(t, tt, func() bool { return !d.saving.Peek() && tt.HasExactText("5 B") })
	checkBytes(t, d, "\xd6\xd0\xce\xc4\n")
	if !tt.HasExactText("GBK") || d.modified() || d.preview.Peek() {
		t.Fatal(tt.Texts())
	}
	click(t, tt, "GBK")
	click(t, tt, "通过编码重新打开")
	click(t, tt, "UTF-8")
	until(t, tt, func() bool { return !a.loading.Peek() })
	if a.current() != d || d.encoding.Peek() != textfile.GBK {
		t.Fatal("failed reopen lost the original tab")
	}
	tt.Type("改")
	click(t, tt, "GBK")
	click(t, tt, "通过编码重新打开")
	click(t, tt, "GB18030")
	click(t, tt, "取消")
	if d.edit.Buffer.String() != "改中文\n" {
		t.Fatalf("edit lost: %q", d.edit.Buffer.String())
	}
	click(t, tt, "GBK")
	click(t, tt, "通过编码重新打开")
	click(t, tt, "GB18030")
	click(t, tt, "不保存")
	until(t, tt, func() bool { return a.current() != d })
	d = a.current()
	if d.encoding.Peek() != textfile.GB18030 || d.edit.Buffer.String() != "中文\n" || len(a.tabs.Peek()) != 1 {
		t.Fatal(tt.Texts())
	}
	click(t, tt, "GB18030")
	click(t, tt, "通过编码保存")
	click(t, tt, "UTF-8 BOM")
	until(t, tt, func() bool { return !d.saving.Peek() && tt.HasExactText("10 B") })
	checkBytes(t, d, "\ufeff中文\n")
}

func TestChooseLegacyEncodingOnOpen(t *testing.T) {
	root := t.TempDir()
	write(t, root, "gbk.txt", "\xd6\xd0\xce\xc4")
	a, tt := testApp(t, root)
	until(t, tt, func() bool { return tt.HasExactText("gbk.txt") })
	click(t, tt, "gbk.txt")
	until(t, tt, func() bool { return a.picker.Peek() != nil })
	click(t, tt, "GBK")
	until(t, tt, func() bool { return a.current() != nil })
	if a.current().edit.Buffer.String() != "中文" {
		t.Fatal("legacy text decoded incorrectly")
	}
}
