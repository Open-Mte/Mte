package main

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"slices"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"

	"mte/internal/gitview"
	"mte/internal/textfile"
)

// A tab owns its buffer, undo history, selections and scroll position.
// Only the selected tab mounts a view.
type document struct {
	path     string
	file     *textfile.File
	edit     *editor.State
	indent   *ui.Signal[editor.Indentation]
	wrap     *ui.Signal[bool]
	language *ui.Signal[*editor.Language]
	encoding *ui.Signal[textfile.Encoding]
	ending   *ui.Signal[string]
	saving   *ui.Signal[bool]
	preview  *ui.Signal[bool]
	diverged bool
	change   gitview.Change
	status   *gitview.Status
	diff     *editor.DiffState
}

func (d *document) title() string {
	name := filepath.Base(d.path)
	if d.diff != nil {
		if d.change.Staged {
			return name + "（暂存区）"
		}
		return name + "（工作区）"
	}
	return name
}

func (d *document) dirty() bool {
	if d.edit == nil {
		return false
	}
	d.edit.Version()
	d.ending.Get() // A line-ending change does not bump MyGo's text version.
	d.saving.Get() // MarkSaved does not itself change the buffer version.
	return d.modified()
}

// If a save finished after more typing, the buffer's last MarkSaved no
// longer describes the disk, even if the user undoes back to that version.
func (d *document) modified() bool {
	return d.edit != nil && (d.diverged || d.edit.Buffer.Modified())
}

func hasChanges(docs []*document) bool {
	return slices.ContainsFunc(docs, func(d *document) bool {
		return d.edit != nil && (d.saving.Peek() || d.modified())
	})
}

func (a *app) current() *document {
	tabs, i := a.tabs.Get(), a.index.Get()
	if i < 0 || i >= len(tabs) {
		return nil
	}
	return tabs[i]
}

func (a *app) stopLoad() {
	if a.cancelLoad != nil {
		a.cancelLoad()
		a.cancelLoad = nil
	}
	a.loading.Set(false)
}

func (a *app) load(build func(context.Context) (*document, error), finish func(*document, error)) {
	a.stopLoad()
	ctx, cancel := context.WithCancel(context.Background())
	a.cancelLoad = cancel
	a.loading.Set(true)
	c := ui.Current()
	go func() {
		doc, err := build(ctx)
		c.Post(func() {
			if ctx.Err() != nil {
				return
			}
			a.stopLoad()
			finish(doc, err)
		})
	}()
}

func (a *app) addTab(doc *document, line, col int, preview bool, replace *document) {
	doc.preview = ui.NewSignal(preview)
	tabs := slices.Clone(a.tabs.Peek())
	// Reuse a slot only after loading succeeded and the old buffer is clean,
	// or when the user explicitly requested reopening this document.
	i := -1
	switch {
	case replace != nil:
		i = slices.Index(tabs, replace)
		if i < 0 {
			return
		}
	case doc.diff != nil:
		i = slices.IndexFunc(tabs, func(d *document) bool { return d.diff != nil })
	case preview:
		i = slices.IndexFunc(tabs, func(d *document) bool {
			return d.preview.Peek() && !d.saving.Peek() && !d.modified()
		})
	}
	if i < 0 {
		i = len(tabs)
		tabs = append(tabs, doc)
	} else {
		tabs[i] = doc
	}
	a.tabs.Set(tabs)
	a.activate(i, line, col)
}

func (a *app) activate(index, line, col int) {
	d := a.tabs.Peek()[index]
	same := a.index.Peek() == index
	a.index.Set(index)
	if d.edit != nil && line > 0 {
		d.edit.GoTo(editor.Pos{Line: line - 1, Col: max(0, col-1)})
	}
	if same && d.edit != nil {
		a.editor.Focus()
	}
}

func (a *app) openFile(path string, line, col int) {
	a.showFile(path, line, col, false)
}

func (a *app) showFile(path string, line, col int, preview bool) {
	a.stopLoad()
	for i, d := range a.tabs.Peek() {
		if d.path == path && d.edit != nil {
			if !preview {
				d.preview.Set(false)
			}
			a.activate(i, line, col)
			return
		}
	}
	a.readText(path, line, col, preview && a.pref(previewMode) == "true", "", nil)
}

func (a *app) readText(path string, line, col int, preview bool, enc textfile.Encoding, old *document) {
	preferred := textfile.Encoding(a.pref(fileEncoding))
	if preferred == "auto" {
		preferred = ""
	}
	var version uint64
	var ending string
	if old != nil {
		version, ending = old.edit.Buffer.Version(), old.ending.Peek()
	}
	a.load(func(ctx context.Context) (*document, error) {
		text, f, err := textfile.OpenPreferred(path, enc, preferred)
		if err != nil {
			return nil, err
		}
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		buf := editor.NewBuffer(text)
		buf.SetLanguage(editor.LanguageForText(path, text))
		st := &editor.State{Buffer: buf, Label: filepath.Base(path), Theme: codeTheme, Font: codeFont,
			BracketColors: true, GutterDigits: 3, GutterPadding: 10, Indent: editor.IndentDetect,
			Bindings: appKeys, Scrollbar: codeScrollbar, RenderGoToLine: renderGoToLine}
		return &document{path: path, file: f, edit: st}, nil
	}, func(doc *document, err error) {
		if enc == "" && errors.Is(err, textfile.ErrEncoding) {
			a.pickEncoding("选择打开编码 · "+filepath.Base(path), "", func(chosen textfile.Encoding) {
				a.readText(path, line, col, preview, chosen, nil)
			})
			return
		}
		if err != nil {
			ui.Current().Toast(err.Error())
			return
		}
		if old != nil {
			if a.current() != old || old.saving.Peek() || old.edit.Buffer.Version() != version || old.ending.Peek() != ending {
				ui.Current().Toast("文件状态已变化，已取消重新打开")
				return
			}
			doc.edit.SoftWrap = old.edit.SoftWrap
			doc.edit.Buffer.SetLanguage(old.language.Peek())
			doc.edit.Indent, doc.edit.TabSize = old.edit.Indent, old.edit.TabSize
		}
		doc.saving = ui.NewSignal(false)
		doc.encoding = ui.NewSignal(doc.file.Encoding())
		doc.ending = ui.NewSignal("")
		a.configureDocument(doc, old)
		a.addTab(doc, line, col, preview, old)
	})
}

func (a *app) saveCurrent() {
	if d := a.current(); d != nil && d.modified() {
		a.save(d, nil)
	}
}

// The disk writer sees a consistent snapshot. Edits made during a slow save
// remain dirty and cannot be discarded by a pending close.
func (a *app) save(d *document, done func()) {
	a.saveEncoded(d, d.encoding.Peek(), done)
}

func (a *app) saveEncoded(d *document, enc textfile.Encoding, done func()) {
	if d.saving.Peek() {
		return
	}
	d.saving.Set(true)
	snap := d.edit.Buffer.Snapshot()
	c := ui.Current()
	go func() {
		err := d.file.SaveAs(snap, enc)
		c.Post(func() {
			d.saving.Set(false)
			if err != nil {
				c.AddToast(ui.Toast{Title: "保存失败 · " + d.title(), Description: err.Error(), Type: "error"})
				return
			}
			d.encoding.Set(enc)
			a.reload()
			if d.edit.Buffer.Version() != snap.Version() {
				d.diverged = true
				c.Toast("保存期间有新修改，请再次保存")
				return
			}
			d.diverged = false
			d.edit.Buffer.MarkSaved()
			if done != nil {
				done()
			}
		})
	}()
}

func (a *app) closeCurrent() {
	if d := a.current(); d != nil {
		a.closeTab(d)
	} else if a.win != nil {
		a.win.Close()
	}
}

func (a *app) closeTab(d *document) {
	a.guard(d, func() {
		a.stopLoad()
		tabs := slices.Clone(a.tabs.Peek())
		i := slices.Index(tabs, d)
		if i < 0 {
			return
		}
		index := a.index.Peek()
		if i < index {
			index--
		}
		tabs = slices.Delete(tabs, i, i+1)
		a.tabs.Set(tabs)
		a.index.Set(max(0, min(index, len(tabs)-1)))
	})
}

// A nil target protects the whole workspace, including any tabs edited
// while a previously confirmed save was still in progress.
func (a *app) guard(target *document, proceed func()) {
	if a.confirm.Peek() {
		return
	}
	docs := a.tabs.Peek()
	if target != nil {
		docs = []*document{target}
	}
	var dirty []*document
	for _, d := range docs {
		if d.edit == nil {
			continue
		}
		if d.saving.Peek() {
			ui.Current().Toast("正在保存，请稍后重试")
			return
		}
		if d.modified() {
			dirty = append(dirty, d)
		}
	}
	if len(dirty) == 0 {
		proceed()
		return
	}
	a.stopLoad()
	a.pending = dirty
	a.pendingTab = target
	a.proceed = proceed
	msg := fmt.Sprintf("有 %d 个文件尚未保存。", len(dirty))
	if len(dirty) == 1 {
		msg = "“" + dirty[0].title() + "”尚未保存。"
	}
	a.question.Set(msg + "放弃修改后将无法恢复。")
	a.confirm.Set(true)
}

func (a *app) confirmation() {
	ui.Watch(a.confirm.Get, func(open, _ bool) {
		if !open {
			a.pending = nil
			a.pendingTab = nil
			a.proceed = nil
		}
	})
	ui.AlertDialog(a.confirm, "保存更改？", a.question,
		ui.AlertButton{Label: "不保存", Destructive: true, OnClick: func() { a.proceed() }},
		ui.AlertButton{Label: "取消"},
		ui.AlertButton{Label: "保存", OnClick: func() {
			pending, target, proceed := a.pending, a.pendingTab, a.proceed
			var next func()
			next = func() {
				for _, d := range pending {
					if d.modified() {
						a.save(d, next)
						return
					}
				}
				a.guard(target, proceed)
			}
			next()
		}})
}
