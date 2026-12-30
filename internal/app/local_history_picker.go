package app

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strconv"

	"github.com/egoist/mygo/ui"

	"mte/internal/loc"
	"mte/internal/pathutil"
	"mte/internal/textfile"
	"mte/internal/workspace"
)

type historyState struct {
	restore *ui.Signal[*historyComparison]
	recover *ui.Signal[*historyRecovery]
}

type historyRecovery struct {
	root, path string
	entry      textfile.HistoryEntry
}

// The command has no default shortcut. Use the same keyboard navigation
// and cancellation as the other Quick Picks, including during disk reads.
func (a *app) findHistoryEntry() {
	root, dir, c := a.root.Peek(), a.historyDirectory(), ui.Current()
	if root == "" || dir == "" {
		return
	}
	a.pick(loc.FilesLoading(), nil, nil)
	loading := a.picker.Peek()
	go func() {
		files, err := textfile.HistoryFiles(context.Background(), dir, root)
		c.Post(func() {
			if a.picker.Peek() != loading {
				return
			}
			a.picker.Set(nil)
			if root != a.root.Peek() || dir != a.historyDirectory() {
				return
			}
			if err != nil {
				a.notifyError("", err.Error(), "")
				return
			}
			var items []pickItem
			for _, path := range files {
				if a.historyExcluded(path) {
					continue
				}
				items = append(items, pickItem{ID: path, Title: filepath.Base(path), Detail: a.relative(path), IconPath: path})
			}
			if len(items) == 0 {
				a.notifyInfo("", loc.LocalHistoryEmpty())
				return
			}
			a.pick(loc.HistoryFilePicker(), items, func(path string) { a.pickHistoryVersions(path, nil) })
		})
	}()
}

func (a *app) pickHistoryVersions(path string, doc *document) {
	root, dir, c := a.root.Peek(), a.historyDirectory(), ui.Current()
	a.pick(loc.FilesLoading(), nil, nil)
	loading := a.picker.Peek()
	go func() {
		list := textfile.TimelineHistory
		if doc != nil {
			list = textfile.LocalHistory
		}
		entries, err := list(dir, path)
		c.Post(func() {
			if a.picker.Peek() != loading {
				return
			}
			a.picker.Set(nil)
			if root != a.root.Peek() || dir != a.historyDirectory() {
				return
			}
			if err != nil {
				a.notifyError("", err.Error(), "")
				return
			}
			if len(entries) == 0 {
				a.notifyInfo("", loc.LocalHistoryEmpty())
				return
			}
			items := make([]pickItem, len(entries))
			for i, e := range entries {
				items[i] = pickItem{ID: strconv.Itoa(i), Title: e.Label(), Detail: e.Time.Format(historyStamp) + " · " + formatSize(e.Size)}
			}
			a.pick(loc.HistoryEntryPicker(), items, func(id string) {
				i, _ := strconv.Atoi(id)
				c.Post(func() {
					if root != a.root.Peek() || !a.workbenchReady(false) {
						return
					}
					if doc != nil {
						a.showHistoryVersion(doc, entries[i], false)
					} else {
						a.openHistoryEntry(path, entries[i], false)
					}
				})
			})
		})
	}()
}

func (a *app) historyDocument(path string) *document {
	// The same file may be visible in several groups. Keep the selection
	// in the group whose timeline the user opened.
	if d := a.current(); d != nil && d.edit != nil && !d.isUntitled() && pathutil.Same(d.path, path) {
		return d
	}
	for _, d := range a.tabs.Peek() {
		if d.edit != nil && !d.isUntitled() && pathutil.Same(d.path, path) {
			return d
		}
	}
	return nil
}

func (a *app) openHistoryEntry(path string, entry textfile.HistoryEntry, restore bool) {
	root := a.root.Peek()
	if a.captureHistory(path) == nil || !a.workbenchReady(false) {
		return
	}
	a.load(func(context.Context) (*document, error) {
		rel, err := filepath.Rel(root, path)
		if err != nil || !filepath.IsLocal(rel) {
			return nil, os.ErrInvalid
		}
		return nil, workspace.CheckEntry(root, workspace.Entry{Path: rel})
	}, func(_ *document, err error) {
		if a.root.Peek() != root || !a.workbenchReady(false) || a.captureHistory(path) == nil {
			return
		}
		switch {
		case errors.Is(err, os.ErrNotExist):
			a.historyUI.recover.Set(&historyRecovery{root, path, entry})
		case err != nil:
			a.notifyError("", err.Error(), "")
		default:
			if d := a.historyDocument(path); d != nil {
				a.showHistoryVersion(d, entry, restore)
				return
			}
			a.readDocument(path, fileOpen{loaded: func(d *document) {
				if d == nil || !a.workbenchReady(false) {
					return
				}
				a.addTab(d, 0, 0, false, nil)
				a.showHistoryVersion(d, entry, restore)
			}}, "", nil)
		}
	})
}

func (a *app) historyRecoveryDialog() {
	confirmDialog(a.historyUI.recover, func(r *historyRecovery) confirmation {
		return confirmation{
			body: func() confirmBody {
				return confirmBody{
					message: loc.HistoryConfirmRestore(a.relative(r.path)),
					detail:  loc.LocalHistoryPrevious() + " · " + r.entry.Time.Format(historyStamp) + " · " + formatSize(r.entry.Size),
					warning: true,
				}
			},
			action: loc.HistoryRestore(),
			accept: func() { a.restoreDeleted(r) },
		}
	})
}

func (a *app) restoreDeleted(r *historyRecovery) {
	c := ui.Current()
	if a.root.Peek() != r.root || a.captureHistory(r.path) == nil || a.files.busy {
		a.notifyWarn("", loc.LocalHistoryStale())
		return
	}
	d := a.historyDocument(r.path)
	if d != nil && (d.saving.Peek() || d.modified() || composingText(a.tabs.viewsOf(d))) {
		a.notifyWarn("", loc.LocalHistoryDirty())
		return
	}
	a.stopLoad()
	a.files.busy, a.files.savingTo = true, r.path
	go func() {
		version, _, err := r.entry.Read()
		if err == nil {
			err = version.RestoreDeleted(r.root)
		}
		c.Post(func() {
			a.files.busy, a.files.savingTo = false, ""
			if r.root != a.root.Peek() {
				return
			}
			if err != nil {
				a.notifyError("", err.Error(), "")
				return
			}
			a.reload()
			if d != nil {
				if d.modified() || d.saving.Peek() || a.historyDocument(r.path) != d {
					return
				}
				if group, i := a.tabs.locate(d); group != nil {
					a.activate(group, i, 0, 0)
				}
			}
			a.readDocument(r.path, fileOpen{}, version.Encoding(), d)
		})
	}()
}
