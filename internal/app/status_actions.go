package app

import (
	"cmp"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"

	"mte/internal/loc"
	"mte/internal/textfile"
)

func lineTarget(text string, current, count int) (string, string) {
	value := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(text), ":"))
	row, col, _ := strings.Cut(value, ":")
	row, col = strings.TrimSpace(row), strings.TrimSpace(col)
	n, err := strconv.Atoi(row)
	if strings.HasPrefix(row, "+") || strings.HasPrefix(row, "-") {
		n += current
	}
	if err != nil || n < 1 || n > count {
		return "", loc.QuickEnterLine(strconv.Itoa(count))
	}
	line := strconv.Itoa(n)
	if col == "" {
		return line, loc.QuickGoLine(line)
	}
	column, err := strconv.Atoi(col)
	if err != nil || column < 1 {
		return "", loc.QuickEnterColumn()
	}
	col = strconv.Itoa(column)
	return line + ":" + col, loc.QuickGoLocation(line, col)
}

var statusAction = s.Of(action, s.Height(s.Fill), s.Padding(0, 7, 1, 7), s.Gap(5), s.Radius(0))

func (a *app) statusActions(d *document) {
	ui.Row().Style(fixedRow, s.Height(s.Fill)).Children(func() {
		button := func(label string, run func()) ui.Element {
			return ui.ButtonBase().Style(statusAction).
				Label(label).Tooltip(label).KeepFocus().OnClick(run)
		}
		st := d.edit
		buf := st.Buffer
		a.statusBlame(d)
		button(loc.GoToLine(), func() { st.Run(editor.GoToLine) }).Children(func() {
			ui.Text(func() string {
				p := st.CursorPos()
				col := utf8.RuneCountInString(buf.Slice(st.Cursor()-p.Col, st.Cursor()))
				return loc.Location(strconv.Itoa(p.Line+1), strconv.Itoa(col+1))
			}).Style(s.NoWrap(true))
		})
		button(loc.StatusIndent(), func() { a.pickIndent(d) }).Children(func() {
			ui.Text(func() string { return indentLabel(d.indent.Get()) }).Style(s.NoWrap(true))
		})
		button(loc.StatusEncoding(), func() { a.encodingAction(d) }).Disabled(d.saving).Children(func() {
			ui.Text(func() string { return string(d.encoding.Get()) }).Style(s.NoWrap(true))
		})
		button(loc.StatusEnding(), func() { a.pickEnding(d) }).Disabled(d.saving).Children(func() {
			ui.Text(d.endingLabel).Style(s.NoWrap(true))
		})
		a.statusLSP(d)
		button(loc.StatusLanguage(), func() { a.pickLanguage(d) }).Children(func() {
			ui.Text("{}").Style(s.Font("monospace"))
			ui.Text(func() string {
				if lang := d.language.Get(); lang != nil {
					return lang.Name
				}
				return loc.PlainText()
			}).Style(s.NoWrap(true))
		})
	})
}

func indentActions() []pickItem {
	en := loc.In("en")
	return []pickItem{
		{ID: "spaces", Title: loc.StatusIndentSpaces(), Keywords: en.StatusIndentSpaces(), Group: loc.StatusView()},
		{ID: "tabs", Title: loc.StatusIndentTabs(), Keywords: en.StatusIndentTabs(), Group: loc.StatusView()},
		{ID: "size", Title: loc.StatusChangeWidth(), Keywords: en.StatusChangeWidth(), Group: loc.StatusView()},
		{ID: "detect", Title: loc.StatusDetectIndent(), Keywords: en.StatusDetectIndent(), Group: loc.StatusConvert()},
		{ID: "toSpaces", Title: loc.StatusConvertSpaces(), Keywords: en.StatusConvertSpaces(), Group: loc.StatusConvert()},
		{ID: "toTabs", Title: loc.StatusConvertTabs(), Keywords: en.StatusConvertTabs(), Group: loc.StatusConvert()},
		{ID: "trim", Title: loc.CmdTrimTrailingWhitespace(), Keywords: en.CmdTrimTrailingWhitespace(), Group: loc.StatusConvert()},
	}
}

func (a *app) pickIndent(d *document) {
	a.pick(loc.StatusAction(), indentActions(), func(id string) { a.runIndent(d, id) })
}

func (a *app) runIndent(d *document, id string) {
	cur := d.indent.Peek()
	switch id {
	case "detect":
		d.setIndent(fileIndent(d.edit.Buffer))
	case "trim":
		d.edit.Run(editor.TrimTrailingWhitespace)
	case "tabs", "spaces", "size":
		style, title := editor.IndentSpaces, loc.StatusIndentWidth()
		if id == "tabs" {
			style, title = editor.IndentTabs, loc.StatusTabWidth()
		} else if id == "size" {
			style, title = cur.Style, loc.StatusChangeWidth()
		}
		var widths []pickItem
		for n := 1; n <= 8; n++ {
			key := strconv.Itoa(n)
			item := pickItem{ID: key, Title: key}
			if n == cur.Width {
				item.Hint = loc.StatusCurrentWidth()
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
}

func (d *document) setIndent(ind editor.Indentation) {
	d.edit.Indent, d.edit.TabSize = ind.Style, ind.Width
	d.indent.Set(ind)
	d.edit.Refresh()
}

var endings = []struct {
	label, bytes string
	detail       func() string
}{
	{"LF", "\n", loc.StatusLinuxMac},
	{"CRLF", "\r\n", loc.StatusWindows},
	{"CR", "\r", loc.StatusClassic},
}

// An empty result represents mixed line endings. Keep file size calculations
// independent of the localized status label.
func (d *document) endingBytes() string {
	d.contentVersion()
	value := d.ending.Get()
	if value == "" {
		if d.edit.Buffer.MixedLineEndings() {
			return ""
		}
		value = d.edit.Buffer.LineEnding()
	}
	return value
}

func (d *document) endingLabel() string {
	value := d.endingBytes()
	if value == "" {
		return loc.StatusMixed()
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
	current := d.endingBytes()
	for _, e := range endings {
		item := pickItem{ID: e.bytes, Title: e.label, Detail: e.detail()}
		if current == e.bytes {
			item.Hint = loc.StatusCurrentEnding()
		}
		items = append(items, item)
	}
	a.pick(loc.StatusEnding(), items, func(value string) {
		d.ending.Set(value)
		d.syncEnding()
		d.edit.Refresh()
	})
}

func languageIconPath(lang *editor.Language) string {
	if len(lang.Extensions) > 0 {
		return "file" + lang.Extensions[0]
	}
	if len(lang.Filenames) > 0 {
		return lang.Filenames[0]
	}
	return lang.Name
}

func (a *app) pickLanguage(d *document) {
	en := loc.In("en")
	items := []pickItem{
		{ID: "auto", Title: loc.AutoDetect(), Keywords: en.AutoDetect()},
		{ID: "plain", Title: loc.PlainText(), Keywords: en.PlainText() + " txt", IconPath: "plain.txt"},
	}
	langs := slices.Clone(a.allLanguages())
	slices.SortFunc(langs, func(x, y *editor.Language) int { return cmp.Compare(x.Name, y.Name) })
	for _, lang := range langs {
		keys := strings.Join(lang.Extensions, " ")
		item := pickItem{ID: lang.Name, Title: lang.Name, Detail: keys, Keywords: keys, IconPath: languageIconPath(lang)}
		if lang == d.language.Peek() {
			item.Hint = loc.StatusCurrentLanguage()
		}
		items = append(items, item)
	}
	a.pick(loc.StatusLanguage(), items, func(id string) {
		buf := d.edit.Buffer
		var lang *editor.Language
		switch id {
		case "auto":
			lang = a.languageForText(d.path, buf.Line(0))
		case "plain":
		default:
			lang = a.languageNamed(id)
		}
		buf.SetLanguage(lang)
		d.language.Set(lang)
		for _, view := range a.tabs.viewsOf(d) {
			if view.edit.Indent == editor.IndentDetect {
				view.indent.Set(fileIndent(buf))
			}
			view.edit.Refresh()
		}
	})
}

func encodingActions() []pickItem {
	en := loc.In("en")
	return []pickItem{
		{ID: "reopen", Title: loc.StatusReopen(), Keywords: en.StatusReopen()},
		{ID: "save", Title: loc.StatusSave(), Keywords: en.StatusSave()},
	}
}

func (a *app) encodingAction(d *document) {
	if d.isUntitled() {
		a.runEncoding(d, "save")
		return
	}
	a.pick(loc.StatusEncodingAction(), encodingActions(), func(id string) { a.runEncoding(d, id) })
}

func (a *app) runEncoding(d *document, id string) {
	if id == "save" {
		a.pickEncoding(loc.StatusSaveEncoding(), d.encoding.Peek(), func(enc textfile.Encoding) {
			a.saveEncoded(d, enc, nil)
		})
		return
	}
	if d.isUntitled() {
		return
	}
	a.pickEncoding(loc.StatusReopenEncoding(), d.encoding.Peek(), func(enc textfile.Encoding) {
		a.guard(d, func() {
			if a.current() != d {
				return
			}
			pos := d.edit.CursorPos()
			opt := fileOpen{pos: filePosition{line: pos.Line + 1, byteColumn: pos.Col + 1}, temporary: d.preview.Peek()}
			a.readDocument(d.path, opt, enc, d)
		})
	})
}

func (a *app) pickEncoding(title string, current textfile.Encoding, choose func(textfile.Encoding)) {
	items := make([]pickItem, 0, len(textfile.Encodings))
	for _, enc := range textfile.Encodings {
		name := string(enc)
		item := pickItem{ID: name, Title: name}
		if enc == current {
			item.Hint = loc.StatusCurrentEncoding()
		}
		items = append(items, item)
	}
	a.pick(title, items, func(id string) { choose(textfile.Encoding(id)) })
}
