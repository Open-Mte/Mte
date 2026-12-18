package main

import (
	"context"
	"errors"
	"path/filepath"
	"slices"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"

	"mte/internal/gitview"
	"mte/internal/loc"
	"mte/internal/pathutil"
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
	preview  *ui.Signal[bool] // Temporary tab, independent of its content.
	rendered *ui.Signal[bool] // Show the text buffer as Markdown or SVG.
	external *ui.Signal[uint64]
	image    *imagePreview // Raster images have no text buffer.
	diverged bool
	change   gitview.Change
	status   *gitview.Status
	commit   *gitview.Commit
	parent   string
	diff     *editor.DiffState
}

func (d *document) title() string {
	name := filepath.Base(d.path)
	if d.commit != nil {
		return loc.FilesCommitTab(name, shortCommitHash(d.commit.Hash))
	}
	if d.diff != nil {
		if d.change.Staged {
			return loc.FilesStagedTab(name)
		}
		return loc.FilesWorkingTreeTab(name)
	}
	return name
}

// State.Version only notifies bindings while the source editor is mounted.
// A Git reload or workspace replacement can also change a preview's buffer.
func (d *document) contentVersion() uint64 {
	d.external.Get()
	return d.edit.Version()
}

func (d *document) refreshBuffer() {
	d.edit.Refresh()
	d.external.Set(d.edit.Buffer.Version())
}

func (d *document) dirty() bool {
	if d.edit == nil {
		return false
	}
	d.contentVersion()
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
	case doc.commit != nil:
		// Browsing history must not replace the live comparison and vice versa.
		i = slices.IndexFunc(tabs, func(d *document) bool { return d.commit != nil })
	case doc.diff != nil:
		i = slices.IndexFunc(tabs, func(d *document) bool { return d.diff != nil && d.commit == nil })
	case preview:
		i = slices.IndexFunc(tabs, func(d *document) bool {
			return d.preview.Peek() && (d.edit == nil || !d.saving.Peek() && !d.modified())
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
	if d.diff == nil {
		a.history.remember(d.path, false)
	}
	same := a.index.Peek() == index
	a.index.Set(index)
	if d.edit != nil && line > 0 {
		d.edit.GoTo(editor.Pos{Line: line - 1, Col: max(0, col-1)})
	}
	if same && d.edit != nil && !d.rendered.Peek() {
		a.editor.Focus()
	}
}

func (a *app) openFile(path string, line, col int) {
	a.showFile(path, fileOpen{pos: filePosition{line: line, byteColumn: col}})
}

// Search results carry byte columns. Quick Open counts characters, so defer
// conversion until we have the decoded buffer (including any unsaved edits).
type filePosition struct {
	line, byteColumn, characterColumn int // one-based, zero if unspecified
}

func (p filePosition) column(buf *editor.Buffer) int {
	if p.characterColumn == 0 {
		return p.byteColumn
	}
	if p.characterColumn <= 1 || p.line < 1 || p.line > buf.LineCount() {
		return 1
	}
	text := buf.Line(p.line - 1)
	for i := range text {
		if p.characterColumn == 1 {
			return i + 1
		}
		p.characterColumn--
	}
	return len(text) + 1
}

func (a *app) openFileAt(path string, line, column int) {
	a.showFile(path, fileOpen{pos: filePosition{line: line, characterColumn: column}})
}

type fileOpen struct {
	pos       filePosition
	temporary bool
	render    bool
}

func (a *app) showFile(path string, opt fileOpen) {
	a.stopLoad()
	path = filepath.Clean(path)
	// SVG remains editable. A search hit must land in the source.
	if isSVG(path) && opt.pos.line == 0 {
		opt.render = true
	}
	for i, d := range a.tabs.Peek() {
		if d.diff == nil && pathutil.Same(d.path, path) {
			if !opt.temporary {
				d.preview.Set(false)
			}
			col := 0
			if d.edit != nil {
				d.rendered.Set(opt.render)
				col = opt.pos.column(d.edit.Buffer)
			}
			a.activate(i, opt.pos.line, col)
			return
		}
	}
	opt.temporary = opt.temporary && a.pref(previewMode) == "true"
	a.readDocument(path, opt, "", nil)
}

func (a *app) preferredEncoding() textfile.Encoding {
	preferred := textfile.Encoding(a.pref(fileEncoding))
	if preferred == "auto" {
		return ""
	}
	return preferred
}

func (a *app) textDocument(path, text string, f *textfile.File) *document {
	buf := editor.NewBuffer(text)
	buf.SetLanguage(editor.LanguageForText(path, text))
	st := &editor.State{Buffer: buf, Label: filepath.Base(path), Theme: codeTheme, Font: codeFont,
		BracketColors: true, GutterDigits: 3, GutterPadding: 10, Indent: editor.IndentDetect,
		Bindings: appKeys, Scrollbar: codeScrollbar, RenderGoToLine: a.renderGoToLine}
	st.RenderFindBar = editorFind{state: st, preserveCase: a.editorPreserveCase}.render
	return &document{path: path, file: f, edit: st}
}

func (a *app) initTextDocument(doc, old *document) {
	doc.rendered = ui.NewSignal(false)
	doc.external = ui.NewSignal(doc.edit.Buffer.Version())
	doc.saving = ui.NewSignal(false)
	doc.encoding = ui.NewSignal(doc.file.Encoding())
	doc.ending = ui.NewSignal("")
	a.configureDocument(doc, old)
}

func (a *app) readDocument(path string, opt fileOpen, enc textfile.Encoding, old *document) {
	preferred := a.preferredEncoding()
	var version uint64
	var ending string
	if old != nil {
		version, ending = old.edit.Buffer.Version(), old.ending.Peek()
	}
	a.load(func(ctx context.Context) (*document, error) {
		// Use the same spelling as the tree and search index for unsaved
		// buffers, moves and saves, even when opened via a command-line alias.
		path := pathutil.Spelling(path)
		if old == nil && isImagePath(path) && !isSVG(path) {
			img, err := readImage(path)
			if err != nil {
				return nil, err
			}
			return &document{path: path, image: img}, nil
		}
		text, f, err := textfile.OpenPreferred(path, enc, preferred)
		if err != nil {
			return nil, err
		}
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return a.textDocument(path, text, f), nil
	}, func(doc *document, err error) {
		if enc == "" && errors.Is(err, textfile.ErrEncoding) {
			a.pickEncoding(loc.FilesChooseEncoding(filepath.Base(path)), "", func(chosen textfile.Encoding) {
				a.readDocument(path, opt, chosen, nil)
			})
			return
		}
		if err != nil {
			ui.Current().Toast(err.Error())
			return
		}
		if doc.image != nil {
			a.addTab(doc, 0, 0, opt.temporary, nil)
			return
		}
		if old != nil {
			if a.current() != old || old.saving.Peek() || old.edit.Buffer.Version() != version || old.ending.Peek() != ending {
				ui.Current().Toast(loc.FilesReopenCanceled())
				return
			}
			doc.edit.SoftWrap = old.edit.SoftWrap
			doc.edit.Buffer.SetLanguage(old.language.Peek())
			doc.edit.Indent, doc.edit.TabSize = old.edit.Indent, old.edit.TabSize
		}
		a.initTextDocument(doc, old)
		doc.rendered.Set(opt.render)
		a.addTab(doc, opt.pos.line, opt.pos.column(doc.edit.Buffer), opt.temporary, old)
	})
}

func (d *document) canSave() bool {
	return d.edit != nil && !d.saving.Get() && (d.preview.Get() || d.dirty())
}

func (a *app) saveCurrent() {
	d := a.current()
	if d == nil || !d.canSave() {
		return
	}
	if !d.modified() {
		// Saving a clean preview only keeps the tab open.
		d.preview.Set(false)
		return
	}
	a.save(d, nil)
}

// The disk writer sees a consistent snapshot. Edits made during a slow save
// remain dirty and cannot be discarded by a pending close.
func (a *app) save(d *document, done func()) {
	a.saveEncoded(d, d.encoding.Peek(), done)
}

func (a *app) saveEncoded(d *document, enc textfile.Encoding, done func()) {
	if pathInside(d.path, a.files.moving) {
		ui.Current().Toast(loc.FilesSaveBusy())
		return
	}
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
				c.AddToast(ui.Toast{Title: loc.FilesSaveFailed(d.title()), Description: err.Error(), Type: "error"})
				return
			}
			d.preview.Set(false)
			d.encoding.Set(enc)
			if filepath.Base(d.path) == ".gitignore" {
				a.scm.rescan()
			}
			a.reloadContents()
			if d.edit.Buffer.Version() != snap.Version() {
				d.diverged = true
				c.Toast(loc.FilesChangedDuringSave())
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
			ui.Current().Toast(loc.SavingBusy())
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
	if len(dirty) == 1 {
		a.question.Set(loc.FilesUnsavedOne(dirty[0].title()))
	} else {
		a.question.Set(loc.FilesUnsavedMany(len(dirty)))
	}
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
	ui.AlertDialog(a.confirm, loc.FilesSaveChanges(), a.question,
		ui.AlertButton{Label: loc.FilesDontSave(), Destructive: true, OnClick: func() { a.proceed() }},
		ui.AlertButton{Label: loc.Cancel()},
		ui.AlertButton{Label: loc.Save(), OnClick: func() {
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
