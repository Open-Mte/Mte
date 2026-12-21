package app

import (
	"path/filepath"
	"runtime"
	"strings"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"mte/internal/languages"
	"mte/internal/loc"
	"mte/internal/workspace"
)

type fileOperations struct {
	clip     *ui.Signal[fileClip]
	confirm  *ui.Signal[bool]
	busy     bool
	moving   string
	savingTo string
	reveal   func(string)
	trash    func(string) error
}

func newFileOperations() fileOperations {
	return fileOperations{
		clip: ui.NewSignal(fileClip{}), confirm: ui.NewSignal(false),
		reveal: mygo.Shell.ShowItemInFolder, trash: mygo.Shell.TrashItem,
	}
}

func pathInside(path, parent string) bool {
	if parent == "" || !strings.HasPrefix(path, parent) {
		return false
	}
	// Volume roots already end with a separator.
	return len(path) == len(parent) || parent[len(parent)-1] == filepath.Separator || path[len(parent)] == filepath.Separator
}

func (t *treeActions) reveal(e workspace.Entry) {
	t.app.files.reveal(filepath.Join(t.root, e.Path))
}

func (t *treeActions) rename(e workspace.Entry, name string) {
	t.change(e, true, func() (string, error) {
		return workspace.Rename(t.root, e, name)
	})
}

func (t *treeActions) paste(target workspace.Entry) {
	clip := t.clipboard()
	if clip.Path == "" {
		return
	}
	dir := target.Path
	if !target.Dir {
		dir = filepath.Dir(dir)
	}
	t.change(clip.Entry, clip.cut, func() (string, error) {
		return workspace.Paste(t.root, clip.Entry, dir, clip.cut)
	})
}

func (t *treeActions) askDelete(e workspace.Entry) {
	if t.app.pref(confirmDelete) == "false" && ui.Untrack(func() int { return t.unsavedIn(e) }) == 0 {
		t.moveToTrash(e)
		return
	}
	t.deleting = e
	t.app.files.confirm.Set(true)
}

// Unsaved changes require their own warning even when the regular
// Move to Trash confirmation is turned off.
func (t *treeActions) unsavedIn(e workspace.Entry) int {
	src := filepath.Join(t.root, e.Path)
	n := 0
	for _, d := range t.app.tabs.Get() {
		if pathInside(d.path, src) && d.dirty() {
			n++
		}
	}
	return n
}

func (t *treeActions) moveToTrash(e workspace.Entry) {
	trash := t.app.files.trash
	t.change(e, true, func() (string, error) {
		if err := workspace.CheckEntry(t.root, e); err != nil {
			return "", err
		}
		return "", trash(filepath.Join(t.root, e.Path))
	})
}

func trashRecoveryDetail(count int) string {
	if runtime.GOOS == "windows" {
		return loc.FilesRecoverableBin(count)
	}
	return loc.FilesRecoverable(count)
}

func (t *treeActions) deleteConfirmation() {
	a := t.app
	ui.OnCleanup(func() { a.files.confirm.Set(false) })
	confirmDialog(a.files.confirm, func(bool) confirmation {
		e := t.deleting
		name := filepath.Base(e.Path)
		skip := ui.NewSignal(false)
		return confirmation{
			body: func() confirmBody {
				if n := t.unsavedIn(e); n > 0 {
					message := loc.FilesDeleteDirty(name)
					if e.Dir {
						message = loc.FilesDeleteDirtyFolder(name, n)
					}
					return confirmBody{message: message, detail: loc.FilesUnsavedLoss(), warning: true}
				}
				message := loc.FilesConfirmDelete(name)
				if e.Dir {
					message = loc.FilesDeleteFolder(name)
				}
				return confirmBody{message: message, detail: trashRecoveryDetail(1), dontAsk: skip}
			},
			action: loc.FilesMoveToTrash(trashName()),
			accept: func() {
				if skip.Peek() && ui.Untrack(func() int { return t.unsavedIn(e) }) == 0 {
					scope := userScope
					if a.prefs.layers[workspaceScope].Peek()[confirmDelete] != "" {
						scope = workspaceScope
					}
					a.changePreference(scope, confirmDelete, "false")
				}
				t.moveToTrash(e)
			},
		}
	})
}

type fileRevision struct {
	version uint64
	ending  string
}

func revision(d *document) fileRevision {
	return fileRevision{d.edit.Buffer.Version(), d.ending.Peek()}
}

// Run one filesystem mutation at a time. A move (including trash) and a
// save must never race to replace the same path.
func (t *treeActions) change(e workspace.Entry, move bool, run func() (string, error)) {
	a, c := t.app, ui.Current()
	if a.root.Peek() != t.root || e.Path == "" {
		return
	}
	if a.files.busy {
		c.Toast(loc.FileBusy())
		return
	}
	var dirty map[*textModel]fileRevision
	if move {
		src := filepath.Join(t.root, e.Path)
		dirty = make(map[*textModel]fileRevision)
		for _, d := range a.tabs.Peek() {
			if !pathInside(d.path, src) || d.edit == nil {
				continue
			}
			if d.saving.Peek() {
				c.Toast(loc.SavingBusy())
				return
			}
			if d.modified() {
				dirty[d.textModel] = revision(d)
			}
		}
		a.files.moving = src
	}
	t.runChange(run, func(dst string, err error) {
		if err != nil {
			c.AddToast(ui.Toast{Title: loc.FilesOperationFailed(filepath.Base(e.Path)), Description: err.Error(), Type: "error"})
			return
		}
		if move {
			if pathInside(a.files.clip.Peek().Path, e.Path) {
				a.files.clip.Set(fileClip{})
			}
			if dst != e.Path {
				t.relocate(e.Path, dst, dirty)
			}
		}
	})
}

// All tree operations share the same busy state and invalidate the file
// index only after the write succeeds.
func (t *treeActions) runChange(run func() (string, error), done func(string, error)) {
	a, c := t.app, ui.Current()
	a.files.busy = true
	go func() {
		dst, err := run()
		c.Post(func() {
			a.files.busy, a.files.moving = false, ""
			if a.root.Peek() != t.root {
				return
			}
			done(dst, err)
			if err != nil {
				return
			}
			for dir := filepath.Dir(dst); dir != "."; dir = filepath.Dir(dir) {
				a.expanded.Add(dir)
			}
			t.selected.Set(dst)
			a.reload()
		})
	}()
}

// relocate follows a moved subtree. Replacing the document identity
// refreshes path-dependent tab labels and breadcrumbs while retaining the
// editor, including unsaved edits, selections and undo history.
func (t *treeActions) relocate(from, to string, dirty map[*textModel]fileRevision) {
	a := t.app
	a.stopLoad()
	for _, path := range a.expanded.PeekKeys() {
		if pathInside(path, from) {
			a.expanded.Delete(path)
			if to != "" {
				a.expanded.Add(to + strings.TrimPrefix(path, from))
			}
		}
	}
	from = filepath.Join(t.root, from)
	selected := to
	if to != "" {
		to = filepath.Join(t.root, to)
	}
	a.history.relocate(from, to)
	a.relocateNavigation(from, to)
	recent := a.quick.recent[:0]
	for _, p := range a.quick.recent {
		if pathInside(p, from) {
			if to == "" {
				continue
			}
			p = to + strings.TrimPrefix(p, from)
		}
		recent = append(recent, p)
	}
	a.quick.recent = recent
	active := a.current()
	for _, g := range a.tabs.layout.Peek().groups() {
		old, current := g.tabs.Peek(), g.index.Peek()
		index := current
		tabs := make([]*document, 0, len(old))
		for i, d := range old {
			if d.commit != nil || !pathInside(d.path, from) {
				tabs = append(tabs, d)
				continue
			}
			if to == "" || d.diff != nil {
				// The confirmation only covered edits made before the trash request.
				if before, ok := dirty[d.textModel]; d.modified() && (!ok || before != revision(d)) {
					ui.Current().Toast(loc.FilesDeletedWhileEditing(d.title()))
					tabs = append(tabs, d)
					continue
				}
				if i < current {
					index--
				}
				continue
			}
			tabs = append(tabs, d.moved(to+strings.TrimPrefix(d.path, from), a.registry()))
		}
		g.tabs.Set(tabs)
		g.index.Set(max(0, min(index, len(tabs)-1)))
		a.tabs.closeEmpty(g)
	}
	// Mounting the moved editor takes focus and selects its file. Restore
	// the tree's focus and selection, which may instead be its parent.
	if selected != "" && t.tree.Focused() && active != a.current() {
		ui.Current().Post(func() {
			if t.tree.Valid() && !a.hidden.Peek() && a.activeEditor().Focused() {
				t.selected.Set(selected)
				t.tree.Focus()
			}
		})
	}
}

func (d *document) moved(path string, langs *languages.Registry) *document {
	moved := *d
	moved.gitEdit = nil
	moved.merge = ui.NewSignal[*mergeEditor](nil)
	moved.path = path
	if moved.image != nil {
		return &moved
	}
	if !isMarkdown(path) && !isSVG(path) {
		moved.rendered = ui.NewSignal(false)
	}
	moved.file.Relocate(path)
	moved.edit.Label = filepath.Base(path)
	buf := moved.edit.Buffer
	if moved.language.Peek() == langs.ForText(d.path, buf.Line(0)) {
		lang := langs.ForText(path, buf.Line(0))
		buf.SetLanguage(lang)
		moved.language.Set(lang)
	}
	return &moved
}
