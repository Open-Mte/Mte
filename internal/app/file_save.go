package app

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strconv"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"

	"mte/internal/loc"
	"mte/internal/pathutil"
	"mte/internal/textfile"
)

func (d *document) isUntitled() bool {
	return d != nil && d.textModel != nil && d.file != nil && d.file.IsUntitled()
}

func (a *app) untitledDocument(name, text string, enc textfile.Encoding) *document {
	return a.textDocument(name, text, textfile.Untitled(enc))
}

func (a *app) newUntitled() {
	a.newUntitledWithText("")
}

func (a *app) newUntitledWithText(text string) *document {
	a.stopLoad()
	used := make(map[string]bool)
	for _, d := range a.tabs.Peek() {
		if d.isUntitled() {
			used[d.path] = true
		}
	}
	for n := 1; ; n++ {
		name := loc.UntitledName(strconv.Itoa(n))
		if !used[name] {
			d := a.untitledDocument(name, text, a.preferredEncoding())
			a.initTextDocument(d, nil)
			a.addTab(d, 0, 0, false, nil)
			return d
		}
	}
}

func (d *document) canSaveAs() bool {
	return d != nil && d.edit != nil && !d.edit.ReadOnly && !d.saving.Get()
}

func (a *app) canSaveAll() bool {
	return slices.ContainsFunc(a.tabs.Get(), func(d *document) bool {
		return d.canSaveAs() && d.dirty()
	})
}

func (a *app) saveAll() {
	var dirty []*document
	for _, d := range a.tabs.Peek() {
		if d.edit != nil && !d.edit.ReadOnly && !d.saving.Peek() && d.modified() {
			dirty = append(dirty, d)
		}
	}
	a.saveDocuments(dirty, nil)
}

// Advance only on successful, up-to-date saves. A canceled dialog or failed
// write must never reach the callback that closes the tabs or workspace.
func (a *app) saveDocuments(docs []*document, done func()) {
	for i, original := range docs {
		if !original.modified() || original.saving.Peek() {
			continue
		}
		// The initial view may have moved or closed while saving an earlier
		// file. Save the same shared buffer once, only while still open.
		if views := a.tabs.viewsOf(original); len(views) > 0 {
			a.save(views[0], func() { a.saveDocuments(docs[i+1:], done) })
			return
		}
	}
	if done != nil {
		done()
	}
}

func (a *app) saveAsCurrent() {
	if d := a.current(); d.canSaveAs() {
		a.saveAs(d, d.encoding.Peek(), nil)
	}
}

func (a *app) saveAs(d *document, enc textfile.Encoding, done func()) {
	if !d.canSaveAs() {
		return
	}
	c := ui.Current()
	if a.files.busy {
		c.Toast(loc.FilesSaveBusy())
		return
	}
	path := d.path
	if d.isUntitled() {
		dir := a.root.Peek()
		if dir == "" {
			dir, _ = os.UserHomeDir()
		}
		path = filepath.Join(dir, d.path)
	}
	choose := a.saveDialog
	if choose == nil {
		parent, title := a.win, loc.SaveAs()
		choose = func(name string) (string, error) {
			return mygo.Dialog.Save(mygo.SaveDialogOptions{Parent: parent, Title: title, DefaultPath: name, CreateDirectories: true})
		}
	}
	d.saving.Set(true)
	go func() {
		name, err := choose(path)
		if err == nil && name != "" {
			name, err = filepath.Abs(name)
			if err == nil {
				name = pathutil.Spelling(name)
			}
		}
		c.Post(func() {
			d.saving.Set(false)
			if err != nil {
				c.Toast(err.Error())
				return
			}
			if name == "" || len(a.tabs.viewsOf(d)) == 0 {
				return
			}
			if a.files.busy {
				c.Toast(loc.FilesSaveBusy())
				return
			}
			if pathutil.Same(d.path, name) {
				name = d.path
			}
			for _, other := range a.tabs.Peek() {
				if other.diff == nil && other.textModel != d.textModel && pathutil.Same(other.path, name) {
					c.Toast(loc.SaveTargetOpen(filepath.Base(name)))
					return
				}
			}
			// Reserve the destination until its new view is installed. This
			// also prevents a pending read from opening a second, stale copy.
			a.stopLoad()
			a.files.busy, a.files.savingTo = true, name
			a.writeDocument(d, enc, name, done)
		})
	}()
}

// The worker owns an immutable snapshot. A blank target saves in place.
// Additional edits remain dirty and cannot be discarded by a pending close.
func (a *app) writeDocument(d *document, enc textfile.Encoding, target string, done func()) {
	a.writeVersion(d, enc, target, done, nil)
}

func (a *app) writeVersion(d *document, enc textfile.Encoding, target string, done func(), restore *historyPreview) {
	d.saving.Set(true)
	snap, original := d.edit.Buffer.Snapshot(), d.file
	dir := a.historyDirectory()
	path := d.path
	if target != "" {
		path = target
	}
	history := a.captureHistory(path)
	c := ui.Current()
	go func() {
		var file *textfile.File
		var err error

		if restore != nil {
			err = restore.version.RestoreWithHistory(original, history)
		} else {
			file, err = original.SaveWithHistory(target, snap, enc, history)
		}
		var historyErr error
		if err == nil {
			historyErr = history.Archive(dir, restore != nil)
		}
		c.Post(func() {
			if target != "" {
				a.files.busy, a.files.savingTo = false, ""
			}
			d.saving.Set(false)
			if err != nil {
				if errors.Is(err, textfile.ErrChanged) && restore != nil {
					c.Toast(loc.LocalHistoryStale())
				} else if errors.Is(err, textfile.ErrChanged) && (target == "" || target == d.path) {
					a.saveConflict(d)
				} else {
					c.AddToast(ui.Toast{Title: loc.FilesSaveFailed(d.title()), Description: err.Error(), Type: "error"})
				}
				return
			}
			if historyErr != nil {
				c.Toast(loc.LocalHistoryUnavailable(historyErr.Error()))
			}
			d.preview.Set(false)
			d.encoding.Set(enc)
			if target != "" {
				a.adoptSavePath(d, target, file)
				a.reload()
			} else {
				if filepath.Base(d.path) == ".gitignore" {
					a.scm.rescan()
				}
				a.reloadContents()
			}
			if d.edit.Buffer.Version() != snap.Version() {
				d.diverged = false
				d.edit.Buffer.MarkSavedAt(snap)
				c.Toast(loc.FilesChangedDuringSave())
				return
			}
			if restore != nil {
				d.ending.Set("")
				d.buffer.EditWithLineEndings(editor.Edit{End: d.buffer.Len(), Text: restore.text})
				for _, v := range a.tabs.viewsOf(d) {
					v.refreshBuffer()
				}
			}
			d.diverged = false
			d.edit.Buffer.MarkSaved()
			d.edit.Buffer.EndGroup()
			if target != "" {
				a.lsp.reconcile(a)
			}
			a.lsp.notifySaved(a, d)
			if done != nil {
				done()
			}
		})
	}()
}

// A new identity refreshes the tab label, file icon and breadcrumbs. Keep
// the same editor and undo history in every view, just as for a rename.
func (a *app) adoptSavePath(d *document, target string, file *textfile.File) {
	d.file = file
	for _, g := range a.tabs.layout.Peek().groups() {
		if view := g.viewOf(d); view != nil {
			tabs := slices.Clone(g.tabs.Peek())
			view.preview.Set(false)
			tabs[slices.Index(tabs, view)] = view.moved(target, a.registry())
			g.tabs.Set(tabs)
		}
	}
	if target != d.path {
		a.relocateNavigation(d.path, target)
	}
	if a.isStandaloneFile(target) {
		a.history.remember(target, false)
	}
}

// The editor instance stays attached to the same view across Save As.
// Separate split views of a shared buffer have different editor instances.
func (a *app) currentViewOf(d *document) *document {
	for view := range a.tabs.views {
		if d == view || d.edit != nil && view.edit == d.edit {
			return view
		}
	}
	return nil
}
