package main

import (
	"cmp"
	"slices"
	"strconv"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"

	"mte/internal/textfile"
)

// Both the status bar and Ctrl+G open MyGo's own navigation bar. Keep its
// preview, keyboard handling and focus restoration, using the picker style.
func renderGoToLine(bar ui.Element, g *editor.GoToLineBar) {
	bar.Style(pickPanel, s.MinWidth(0), s.Padding(6), s.Gap(5))
	g.Input(ui.TextInputBase(g.Text()).Placeholder(g.Range())).
		Label("转到行或列").Style(pickInput).FocusRing(false)
	ui.Text(g.Status()).Style(single, s.FontSize(12), s.TextColor(pickMuted), s.Padding(1, 6, 2, 6))
}

func (a *app) statusActions(d *document) {
	ui.Row().Style(fixedRow, s.Height(s.Fill)).Children(func() {
		button := func(label string, run func()) ui.Element {
			return ui.ButtonBase().Style(action, s.Height(s.Fill), s.PaddingX(7), s.Gap(5), s.Radius(0)).
				Label(label).Tooltip(label).KeepFocus().OnClick(run)
		}
		button("选择缩进", func() { a.pickIndent(d) }).Children(func() {
			ui.Text(func() string { return indentLabel(d.indent.Get()) }).Style(s.NoWrap(true))
		})
		button("选择编码", func() { a.encodingAction(d) }).Disabled(d.saving).Children(func() {
			ui.Text(func() string { return string(d.encoding.Get()) }).Style(s.NoWrap(true))
		})
		button("选择换行符", func() { a.pickEnding(d) }).Disabled(d.saving).Children(func() {
			ui.Text(d.endingLabel).Style(s.NoWrap(true))
		})
		button("选择语言模式", func() { a.pickLanguage(d) }).Children(func() {
			ui.Text("{}").Style(s.Font("monospace"))
			ui.Text(func() string {
				if lang := d.language.Get(); lang != nil {
					return lang.Name
				}
				return "纯文本"
			}).Style(s.NoWrap(true))
		})
	})
}

func (a *app) pickIndent(d *document) {
	cur := d.indent.Peek()
	a.pick("选择操作", []pickItem{
		{ID: "spaces", Title: "使用空格缩进", Detail: "Indent Using Spaces", Group: "更改视图"},
		{ID: "tabs", Title: "使用制表符缩进", Detail: "Indent Using Tabs", Group: "更改视图"},
		{ID: "size", Title: "更改制表符显示大小", Detail: "Change Tab Display Size", Group: "更改视图"},
		{ID: "detect", Title: "从内容中检测缩进方式", Detail: "Detect Indentation from Content", Group: "转换文件"},
		{ID: "toSpaces", Title: "将缩进转换为空格", Detail: "Convert Indentation to Spaces", Group: "转换文件"},
		{ID: "toTabs", Title: "将缩进转换为制表符", Detail: "Convert Indentation to Tabs", Group: "转换文件"},
		{ID: "trim", Title: "裁剪尾随空格", Detail: "Trim Trailing Whitespace", Group: "转换文件"},
	}, func(id string) {
		switch id {
		case "detect":
			d.setIndent(fileIndent(d.edit.Buffer))
		case "trim":
			d.edit.Run(editor.TrimTrailingWhitespace)
		case "tabs", "spaces", "size":
			style, title := editor.IndentSpaces, "选择每级缩进的空格数"
			if id == "tabs" {
				style, title = editor.IndentTabs, "选择制表符宽度"
			} else if id == "size" {
				style, title = cur.Style, "更改制表符显示大小"
			}
			var widths []pickItem
			for n := 1; n <= 8; n++ {
				key := strconv.Itoa(n)
				item := pickItem{ID: key, Title: key}
				if n == cur.Width {
					item.Hint = "当前宽度"
				}
				widths = append(widths, item)
			}
			a.pick(title, widths, func(s string) {
				width, _ := strconv.Atoi(s)
				d.setIndent(editor.Indentation{Style: style, Width: width})
			})
		case "toTabs", "toSpaces":
			cur.Style = editor.IndentSpaces
			if id == "toTabs" {
				cur.Style = editor.IndentTabs
			}
			if err := convertIndent(d.edit, cur); err != nil {
				ui.Current().Toast(err.Error())
				return
			}
			d.setIndent(cur)
		}
	})
}

func (d *document) setIndent(ind editor.Indentation) {
	d.edit.Indent, d.edit.TabSize = ind.Style, ind.Width
	d.indent.Set(ind)
	d.edit.Refresh()
}

var endings = []struct{ label, bytes, detail string }{
	{"LF", "\n", "Linux、macOS"},
	{"CRLF", "\r\n", "Windows"},
	{"CR", "\r", "经典 Mac OS"},
}

func (d *document) endingLabel() string {
	d.edit.Version()
	value := d.ending.Get()
	if value == "" {
		if d.edit.Buffer.MixedLineEndings() {
			return "混合"
		}
		value = d.edit.Buffer.LineEnding()
	}
	for _, e := range endings {
		if e.bytes == value {
			return e.label
		}
	}
	return "LF"
}

// MyGo infers inserted breaks from neighboring lines. With a one-line
// buffer there is no neighbor, so retain the user's explicit choice.
func (d *document) syncEnding() {
	if e := d.ending.Peek(); e != "" {
		buf := d.edit.Buffer
		if buf.LineCount() > 1 && (buf.MixedLineEndings() || buf.LineEnding() != e) {
			buf.SetLineEnding(e)
			d.ending.Notify()
		}
	}
}

func (a *app) pickEnding(d *document) {
	var items []pickItem
	current := d.endingLabel()
	for _, e := range endings {
		item := pickItem{ID: e.bytes, Title: e.label, Detail: e.detail}
		if current == e.label {
			item.Hint = "当前换行符"
		}
		items = append(items, item)
	}
	a.pick("选择换行符", items, func(value string) {
		d.ending.Set(value)
		d.syncEnding()
		d.edit.Refresh()
	})
}

func (a *app) pickLanguage(d *document) {
	items := []pickItem{
		{ID: "auto", Title: "自动检测", Detail: "Auto Detect"},
		{ID: "plain", Title: "纯文本", Detail: "Plain Text", Keywords: "txt"},
	}
	langs := slices.Clone(editor.Languages())
	slices.SortFunc(langs, func(x, y *editor.Language) int { return cmp.Compare(x.Name, y.Name) })
	for _, lang := range langs {
		keys := strings.Join(lang.Extensions, " ")
		item := pickItem{ID: lang.Name, Title: lang.Name, Detail: keys, Keywords: keys}
		if lang == d.language.Peek() {
			item.Hint = "当前语言"
		}
		items = append(items, item)
	}
	a.pick("选择语言模式", items, func(id string) {
		buf := d.edit.Buffer
		var lang *editor.Language
		switch id {
		case "auto":
			lang = editor.LanguageForText(d.path, buf.Line(0))
		case "plain":
		default:
			lang = editor.LanguageNamed(id)
		}
		buf.SetLanguage(lang)
		d.language.Set(lang)
		if d.edit.Indent == editor.IndentDetect {
			d.indent.Set(fileIndent(buf))
		}
		d.edit.Refresh()
	})
}

func (a *app) encodingAction(d *document) {
	a.pick("选择编码操作", []pickItem{
		{ID: "reopen", Title: "通过编码重新打开", Detail: "Reopen with Encoding"},
		{ID: "save", Title: "通过编码保存", Detail: "Save with Encoding"},
	}, func(id string) {
		if id == "save" {
			a.pickEncoding("选择保存编码", d.encoding.Peek(), func(enc textfile.Encoding) {
				a.saveEncoded(d, enc, nil)
			})
			return
		}
		a.pickEncoding("选择重新打开的编码", d.encoding.Peek(), func(enc textfile.Encoding) {
			a.guard(d, func() {
				if a.current() != d {
					return
				}
				pos := d.edit.CursorPos()
				a.readText(d.path, pos.Line+1, pos.Col+1, d.preview.Peek(), enc, d)
			})
		})
	})
}

func (a *app) pickEncoding(title string, current textfile.Encoding, choose func(textfile.Encoding)) {
	items := make([]pickItem, 0, len(textfile.Encodings))
	for _, enc := range textfile.Encodings {
		name := string(enc)
		item := pickItem{ID: name, Title: name}
		if enc == current {
			item.Hint = "当前编码"
		}
		items = append(items, item)
	}
	a.pick(title, items, func(id string) { choose(textfile.Encoding(id)) })
}
