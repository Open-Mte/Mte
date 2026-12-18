package main

import (
	"maps"
	"slices"
	"strconv"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"

	"mte/internal/settings"
	"mte/internal/textfile"
)

const (
	userScope = iota
	workspaceScope
)

const (
	indentMode      = "editor.insertSpaces"
	tabSize         = "editor.tabSize"
	fontSize        = "editor.fontSize"
	wordWrap        = "editor.wordWrap"
	lineNumbers     = "editor.lineNumbers"
	fileEncoding    = "files.encoding"
	fileEOL         = "files.eol"
	defaultLanguage = "files.defaultLanguage"
	colorTheme      = "workbench.colorTheme"
	previewMode     = "workbench.editor.enablePreview"
	sidebarVisible  = "window.showSidebar"
)

type preference struct {
	key, category, title, name, description, initial string
	options                                          []string // nil for checkboxes
}

var preferences = []preference{
	{colorTheme, "工作台", "Color Theme", "颜色主题", "切换编辑器、工作台和弹窗的配色。选择「跟随系统」后，外观会随系统实时切换。", "dark", []string{"light", "dark", "system"}},
	{fontSize, "文本编辑器", "Font Size", "字体大小", "设置编辑区的字体大小，单位为像素。", "14", []string{"10", "11", "12", "13", "14", "15", "16", "17", "18", "19", "20", "22", "24", "26", "28", "32"}},
	{wordWrap, "文本编辑器", "Word Wrap", "自动换行", "长行在编辑器边缘自动折行，不插入换行符。", "false", nil},
	{indentMode, "文本编辑器", "Insert Spaces", "缩进方式", "选择按下 Tab 时插入空格或制表符。自动模式会检测文件内容。", "auto", []string{"auto", "spaces", "tabs"}},
	{tabSize, "文本编辑器", "Tab Size", "制表符宽度", "设置制表符和一级缩进占用的列数。", "auto", []string{"auto", "1", "2", "3", "4", "5", "6", "7", "8"}},
	{lineNumbers, "文本编辑器", "Line Numbers", "行号", "设置行号的显示方式。", "on", []string{"on", "relative", "off"}},
	{fileEncoding, "文件", "Encoding", "文件编码", "打开无 BOM 文件时使用的编码。自动模式优先使用 UTF-8，无法识别时询问。", "auto", encodingOptions()},
	{fileEOL, "文件", "End of Line", "换行符", "设置尚无换行符的文件在首次换行时使用的格式。已有换行符保持原样。", "auto", []string{"auto", "LF", "CRLF", "CR"}},
	{defaultLanguage, "文件", "Default Language", "默认语言", "文件名和首行均无法识别语言时，使用此语言高亮。", "plain", languageOptions()},
	{previewMode, "工作台", "Enable Preview", "预览标签", "单击文件时复用未修改的预览标签。双击或编辑会保留该标签。", "true", nil},
	{sidebarVisible, "窗口", "Show Sidebar", "显示侧边栏", "启动或打开工作区时显示侧边栏。", "true", nil},
}

func encodingOptions() []string {
	out := []string{"auto"}
	for _, enc := range textfile.Encodings {
		out = append(out, string(enc))
	}
	return out
}

func languageOptions() []string {
	out := []string{"plain"}
	for _, l := range editor.Languages() {
		out = append(out, l.Name)
	}
	slices.Sort(out[1:])
	return out
}

func preferenceName(v string) string {
	switch v {
	case "light":
		return "浅色"
	case "dark":
		return "深色"
	case "system":
		return "跟随系统"
	case "auto":
		return "自动检测"
	case "spaces":
		return "空格"
	case "tabs":
		return "制表符"
	case "on":
		return "显示"
	case "off":
		return "隐藏"
	case "relative":
		return "相对行号"
	case "plain":
		return "纯文本"
	}
	return v
}

type preferenceState struct {
	store    settings.Store
	open     *ui.Signal[bool]
	layers   [2]*ui.Signal[settings.Values]
	loadErr  [2]error
	pending  chan struct{}
	saveNote *ui.Signal[string]
}

func newPreferences(store settings.Store, root string) *preferenceState {
	p := &preferenceState{store: store, open: ui.NewSignal(false), saveNote: ui.NewSignal("")}
	p.load(userScope, "")
	p.load(workspaceScope, root)
	return p
}

func (p *preferenceState) load(scope int, root string) {
	v := settings.Values{}
	p.loadErr[scope] = nil
	if p.store.Dir != "" && (scope == userScope || root != "") {
		p.wait()
		var err error
		v, err = p.store.Load(root)
		p.loadErr[scope] = err
		if err != nil {
			v = settings.Values{}
		}
	}
	// Ignore unknown values without changing the user's configuration file.
	for _, def := range preferences {
		if x, ok := v[def.key]; ok {
			valid := slices.Contains(def.options, x)
			if def.options == nil {
				valid = x == "true" || x == "false"
			}
			if !valid {
				delete(v, def.key)
			}
		}
	}
	p.layers[scope] = ui.NewSignalFunc(v, maps.Equal[settings.Values])
}

func (p *preferenceState) value(key string, scope int) string {
	for i := scope; i >= userScope; i-- {
		if x, ok := p.layers[i].Peek()[key]; ok {
			return x
		}
	}
	for _, def := range preferences {
		if def.key == key {
			return def.initial
		}
	}
	return ""
}

func (a *app) pref(key string) string { return a.prefs.value(key, workspaceScope) }

func (p *preferenceState) wait() {
	if p.pending != nil {
		<-p.pending
		p.pending = nil
	}
}

// Keep the UI responsive and order writes, including immediately before
// quitting or reopening a workspace. Each worker sees an immutable snapshot.
func (a *app) changePreference(scope int, key, value string) {
	p := a.prefs
	root := ""
	if scope == workspaceScope {
		root = a.root.Peek()
		if root == "" {
			return
		}
	}
	if p.loadErr[scope] != nil {
		return
	}
	before := a.pref(key)
	next := maps.Clone(p.layers[scope].Peek())
	if value == "" {
		delete(next, key)
	} else {
		next[key] = value
	}
	p.layers[scope].Set(next)
	if a.pref(key) != before {
		a.applyPreference(key)
	}
	if p.store.Dir == "" {
		p.saveNote.Set("仅在本次运行中生效")
		return
	}
	prev, done := p.pending, make(chan struct{})
	p.pending = done
	p.saveNote.Set("正在保存…")
	c := ui.Current()
	go func() {
		if prev != nil {
			<-prev
		}
		err := p.store.Save(root, next)
		close(done)
		c.Post(func() {
			if err != nil {
				c.Toast("设置保存失败 · " + err.Error())
			}
			if p.pending == done {
				if err != nil {
					p.saveNote.Set("保存失败")
				} else {
					p.saveNote.Set("已自动保存")
				}
			}
		})
	}()
}

func (a *app) switchPreferences(root string) {
	previous := a.pref(colorTheme)
	a.prefs.load(workspaceScope, root)
	a.prefs.saveNote.Set("")
	a.hidden.Set(a.pref(sidebarVisible) == "false")
	if a.pref(colorTheme) != previous {
		a.applyTheme()
	}
}

func (a *app) applyPreference(key string) {
	switch key {
	case colorTheme:
		a.applyTheme()
		return
	case sidebarVisible:
		a.hidden.Set(a.pref(sidebarVisible) == "false")
		return
	}
	for _, d := range a.tabs.Peek() {
		if d.edit == nil {
			continue
		}
		switch key {
		case wordWrap:
			d.setWrap(a.pref(wordWrap) == "true")
		case indentMode, tabSize:
			a.configureIndent(d)
		case lineNumbers, fontSize:
			a.configureText(d.edit)
			d.edit.Refresh()
		case previewMode:
			if a.pref(previewMode) == "false" {
				d.preview.Set(false)
			}
		}
	}
}

func (a *app) configureText(st *editor.State) {
	size, _ := strconv.Atoi(a.pref(fontSize))
	st.Font.Size = float32(size)
	switch a.pref(lineNumbers) {
	case "relative":
		st.LineNumbers = editor.LineNumbersRelative
	case "off":
		st.LineNumbers = editor.LineNumbersOff
	default:
		st.LineNumbers = editor.LineNumbersOn
	}
}

func (a *app) configureIndent(d *document) {
	ind := fileIndent(d.edit.Buffer)
	mode, width := a.pref(indentMode), a.pref(tabSize)
	if mode == "auto" && width == "auto" {
		d.edit.Indent, d.edit.TabSize = editor.IndentDetect, 0
		d.indent.Set(ind)
		d.edit.Refresh()
		return
	}
	if mode == "tabs" {
		ind.Style = editor.IndentTabs
	} else if mode == "spaces" {
		ind.Style = editor.IndentSpaces
	}
	if width != "auto" {
		ind.Width, _ = strconv.Atoi(width)
	}
	d.setIndent(ind)
}

func (d *document) setWrap(on bool) {
	d.edit.SoftWrap = on
	d.wrap.Set(on)
	d.edit.Refresh()
}

func (a *app) configureDocument(d, previous *document) {
	st := d.edit
	a.configureText(st)
	if previous == nil {
		st.SoftWrap = a.pref(wordWrap) == "true"
		if st.Buffer.Language() == nil && a.pref(defaultLanguage) != "plain" {
			st.Buffer.SetLanguage(editor.LanguageNamed(a.pref(defaultLanguage)))
		}
		if st.Buffer.LineCount() == 1 {
			for _, e := range endings {
				if e.label == a.pref(fileEOL) {
					d.ending.Set(e.bytes)
				}
			}
		}
	}
	d.wrap = ui.NewSignal(st.SoftWrap)
	d.language = ui.NewSignal(st.Buffer.Language())
	d.indent = ui.NewSignal(editor.Indentation{})
	if previous != nil && previous.edit.Indent != editor.IndentDetect {
		d.indent.Set(previous.indent.Peek())
	} else {
		a.configureIndent(d)
	}
}
