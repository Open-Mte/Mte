package main

import (
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
)

func TestEditorFindNavigationAndOptions(t *testing.T) {
	_, tt, d := openStatusFile(t, "words.txt", "cat Cat cats cat")
	tt.Key(ui.Cmd, ui.KeyF)
	tt.Type("cat")
	if !tt.Focused("查找") || !tt.HasExactText("1/4") || tt.HasExactText("全部替换") {
		t.Fatal(tt.Texts())
	}
	click(t, tt, "查找下一个")
	if !tt.Focused("查找") || d.edit.SelectedText() != "Cat" || !tt.HasExactText("2/4") {
		t.Fatal(tt.Texts(), d.edit.SelectedText())
	}
	tt.Key(ui.Shift, ui.KeyEnter)
	if d.edit.SelectedText() != "cat" || !tt.HasExactText("1/4") {
		t.Fatal(tt.Texts())
	}
	click(t, tt, "区分大小写")
	click(t, tt, "全字匹配")
	if !tt.HasExactText("1/2") {
		t.Fatal(tt.Texts())
	}
	click(t, tt, "在选定内容中查找")
	if !tt.HasExactText("1/1") {
		t.Fatal(tt.Texts())
	}
	option := ui.Alt
	if ui.Cmd == ui.Super {
		option |= ui.Cmd
	}
	tt.Key(option, ui.KeyL)
	tt.Key(option, ui.KeyC)
	tt.Key(option, ui.KeyW)
	tt.Key(option, ui.KeyR)
	if !tt.HasExactText("1/4") || !d.edit.FindQuery().Regexp {
		t.Fatal(tt.Texts())
	}
	click(t, tt, "关闭")
	if !d.edit.Focused() || tt.HasExactText("查找") || d.edit.Buffer.Modified() {
		t.Fatal(tt.Texts())
	}
}

func TestEditorFindReplaceAndUndo(t *testing.T) {
	const source = "前缀 x1 x2 x3"
	_, tt, d := openStatusFile(t, "items.txt", source)
	tt.SetLocale("en")
	defer tt.SetLocale("")
	tt.SetDark(true)
	tt.Resize(740, 430)
	tt.Key(ui.Cmd, ui.KeyF)
	click(t, tt, "Use Regular Expression")
	tt.Type("[")
	if b, ok := tt.AccessByRole(ui.RoleButton, "Find Next"); !ok || !b.Disabled || !tt.HasExactText("Invalid regex") {
		t.Fatal(tt.Texts())
	}
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("missing")
	if !tt.HasExactText("No results") {
		t.Fatal(tt.Texts())
	}
	tt.Key(ui.Cmd, ui.KeyF)
	tt.Type("x([0-9])")
	if !tt.HasExactText("1 of 3") {
		t.Fatal(tt.TextInputState(), tt.Texts())
	}
	click(t, tt, "Toggle Replace")
	tt.Key(0, ui.KeyTab)
	if !tt.Focused("Replace") {
		t.Fatal(tt.Texts())
	}
	tt.Type("item-$1")
	click(t, tt, "Replace This Match")
	if got := d.edit.Buffer.String(); got != "前缀 item-1 x2 x3" {
		t.Fatal(got, tt.Texts())
	}
	tt.Key(ui.Cmd, ui.KeyEnter)
	if got := d.edit.Buffer.String(); got != "前缀 item-1 item-2 item-3" || !tt.HasExactText("No results") {
		t.Fatal(got, tt.Texts())
	}
	tt.Key(0, ui.KeyEscape)
	tt.Key(ui.Cmd, ui.KeyZ)
	if got := d.edit.Buffer.String(); got != "前缀 item-1 x2 x3" {
		t.Fatal(got)
	}
	tt.Key(ui.Cmd, ui.KeyZ)
	if got := d.edit.Buffer.String(); got != source || d.edit.Buffer.Modified() {
		t.Fatal(got)
	}
}

func TestEditorFindReadOnlyDiff(t *testing.T) {
	diff := &editor.DiffState{Old: editor.NewBuffer("cat old"), New: editor.NewBuffer("cat new"), Layout: editor.DiffSplit, RenderFindBar: editorFind{app: newApp("")}.render}
	tt := ui.NewTester(func() { editor.DiffView(diff).Style(fill) }, 420, 240)
	defer tt.Close()
	tt.SetLocale("en")
	defer tt.SetLocale("")
	diff.Find("cat")
	tt.Frame()
	if !tt.HasExactText("2 of 2") || tt.HasExactText("Toggle Replace") || tt.HasExactText("Replace All") || tt.HasExactText("Preserve Case") {
		t.Fatal(tt.Texts())
	}
	for _, width := range []float32{420, 1200, 420} {
		tt.Resize(width, 240)
		query, _ := tt.Find("Find")
		closeButton, _ := tt.Find("Close")
		if query.W < 72 || query.X < width/2 || closeButton.X+closeButton.W > width || (query.Y < closeButton.Y-10) != (width == 420) {
			t.Fatalf("width %v: query %v close %v", width, query, closeButton)
		}
	}
	click(t, tt, "Find Previous")
	if !tt.HasExactText("1 of 2") {
		t.Fatal(tt.Texts())
	}
	click(t, tt, "Close")
	if diff.BarOpen() || diff.Old.Modified() || diff.New.Modified() {
		t.Fatal("changed a read-only comparison")
	}
	if issues := tt.Untracked(); len(issues) > 0 {
		t.Fatal(issues)
	}
	if issues := tt.StaticEffects(); len(issues) > 0 {
		t.Fatal(issues)
	}
}

func TestEditorFindReplaceShortcuts(t *testing.T) {
	_, tt, d := openStatusFile(t, "words.txt", "a1 a2 a3")
	tt.SetLocale("en")
	defer tt.SetLocale("")
	tt.Key(ui.Cmd, ui.KeyF)
	tt.Type("a")
	mods, key := ui.Ctrl, ui.KeyH
	if ui.Cmd == ui.Super {
		mods, key = ui.Cmd|ui.Alt, ui.KeyF
	}
	tt.Key(mods, key)
	tt.Frame()
	if !tt.Focused("Replace") {
		t.Fatal("replace not focused", tt.Texts())
	}
	tt.Type("b")
	tt.Key(ui.Shift, ui.KeyTab)
	if !tt.Focused("Find") {
		t.Fatal("find not focused", tt.Texts())
	}
	tt.Key(0, ui.KeyTab)
	tt.Key(0, ui.KeyEnter)
	if d.edit.Buffer.String() != "b1 a2 a3" {
		t.Fatal(d.edit.Buffer.String(), tt.Texts())
	}
	click(t, tt, "Replace All")
	if d.edit.Buffer.String() != "b1 b2 b3" {
		t.Fatal(d.edit.Buffer.String(), tt.Texts())
	}
	click(t, tt, "Toggle Replace")
	if !tt.Focused("Find") {
		t.Fatal("collapse did not focus find", tt.Texts())
	}
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("b")
	tt.Key(ui.Alt, ui.KeyEnter)
	if len(d.edit.Selections()) != 3 || !d.edit.Focused() {
		t.Fatal(d.edit.Selections(), tt.Texts())
	}
}

func TestEditorPreserveCase(t *testing.T) {
	const source = "前缀 CAT Cat cat cAt cats"
	_, tt, d := openStatusFile(t, "words.txt", source)
	tt.Key(ui.Cmd, ui.KeyF)
	tt.Type("cat")
	click(t, tt, "全字匹配")
	click(t, tt, "切换替换")
	tt.Key(0, ui.KeyTab)
	tt.Type("straße")
	if tt.Checked("保留大小写") {
		t.Fatal("preserve case should start off")
	}
	click(t, tt, "保留大小写")
	tt.Key(0, ui.KeyEnter)
	if got := d.edit.Buffer.String(); got != "前缀 STRASSE Cat cat cAt cats" || d.edit.SelectedText() != "Cat" || !tt.Focused("替换") {
		t.Fatal(got, d.edit.SelectedText(), tt.Texts())
	}
	click(t, tt, "替换此匹配项")
	if got := d.edit.Buffer.String(); got != "前缀 STRASSE Straße cat cAt cats" || d.edit.SelectedText() != "cat" {
		t.Fatal(got, d.edit.SelectedText(), tt.Texts())
	}
	tt.Key(ui.Cmd, ui.KeyEnter)
	if got := d.edit.Buffer.String(); got != "前缀 STRASSE Straße straße straße cats" || !tt.Focused("替换") || !tt.HasExactText("无结果") {
		t.Fatal(got, tt.Texts())
	}
	tt.Key(0, ui.KeyEscape)
	tt.Key(ui.Cmd, ui.KeyZ)
	if got := d.edit.Buffer.String(); got != "前缀 STRASSE Straße cat cAt cats" {
		t.Fatal(got)
	}
	tt.Key(ui.Cmd, ui.KeyZ)
	tt.Key(ui.Cmd, ui.KeyZ)
	if got := d.edit.Buffer.String(); got != source || d.modified() {
		t.Fatal(got)
	}
}

func TestEditorPreserveCaseSelection(t *testing.T) {
	_, tt, d := openStatusFile(t, "words.txt", "FOO_bar\nFoo_BAR\nfoo_bar")
	tt.SetLocale("en")
	defer tt.SetLocale("")
	d.edit.Select(0, len("FOO_bar\nFoo_BAR"))
	tt.Key(ui.Cmd, ui.KeyF)
	click(t, tt, "Find in Selection")
	click(t, tt, "Use Regular Expression")
	tt.Type("foo_b.r")
	click(t, tt, "Toggle Replace")
	tt.Key(0, ui.KeyTab)
	tt.Type("next_word")
	option := ui.Alt
	if ui.Cmd == ui.Super {
		option |= ui.Cmd
	}
	tt.Key(option, ui.KeyP)
	if !tt.Checked("Preserve Case") || !tt.HasExactText("1 of 2") {
		t.Fatal(tt.Texts())
	}
	click(t, tt, "Replace All")
	if got := d.edit.Buffer.String(); got != "NEXT_word\nNext_WORD\nfoo_bar" || !tt.Focused("Replace") || !tt.HasExactText("No results") {
		t.Fatal(got, tt.Texts())
	}
	if !tt.Checked("Find in Selection") || !tt.Checked("Preserve Case") {
		t.Fatal(tt.Texts())
	}
	click(t, tt, "Find in Selection")
	tt.Key(ui.Cmd, ui.KeyF)
	tt.Type("next_word")
	click(t, tt, "Preserve Case")
	click(t, tt, "Replace All")
	if got := d.edit.Buffer.String(); got != "next_word\nnext_word\nfoo_bar" {
		t.Fatal(got, tt.Texts())
	}
}

func TestEditorPreserveCaseAdjacentAndCaptures(t *testing.T) {
	_, tt, d := openStatusFile(t, "values.txt", "ABCabcAbC")
	tt.Key(ui.Cmd, ui.KeyF)
	click(t, tt, "使用正则表达式")
	tt.Type("(abc)")
	click(t, tt, "切换替换")
	tt.Key(0, ui.KeyTab)
	tt.Type("$$dog")
	click(t, tt, "保留大小写")
	click(t, tt, "全部替换")
	if got := d.edit.Buffer.String(); got != "$DOG$dog$dog" {
		t.Fatal(got, tt.Texts())
	}
	tt.Key(0, ui.KeyEscape)
	tt.Key(ui.Cmd, ui.KeyZ)
	tt.Key(ui.Cmd, ui.KeyF)
	tt.Type("(abc)")
	tt.Key(0, ui.KeyTab)
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("dog-$1")
	if !tt.Checked("保留大小写") {
		t.Fatal(tt.Texts())
	}
	click(t, tt, "全部替换")
	if got := d.edit.Buffer.String(); got != "dog-ABCdog-abcdog-AbC" {
		t.Fatal(got, tt.Texts())
	}
}

func TestEditorPreserveCaseMovedSelection(t *testing.T) {
	const source = "CAT xx Cat"
	_, tt, d := openStatusFile(t, "words.txt", source)
	tt.Key(ui.Cmd, ui.KeyF)
	tt.Type("cat")
	click(t, tt, "切换替换")
	tt.Key(0, ui.KeyTab)
	tt.Type("dog")
	click(t, tt, "保留大小写")
	d.edit.Select(4, 6)
	tt.Key(0, ui.KeyEnter)
	if d.modified() || d.edit.SelectedText() != "Cat" || d.edit.Buffer.String() != source {
		t.Fatal(d.edit.Buffer.String(), d.edit.SelectedText())
	}
	tt.Key(0, ui.KeyEnter)
	if got := d.edit.Buffer.String(); got != "CAT xx Dog" || d.edit.SelectedText() != "CAT" {
		t.Fatal(got, d.edit.SelectedText())
	}
}
