package app

import (
	"path/filepath"
	"runtime"
	"slices"
	"strings"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"mte/internal/languages"
	"mte/internal/loc"
	"mte/internal/pathutil"
	"mte/internal/workspace"
)

type fileOperations struct {
	clip     *ui.Signal[fileClip]
	confirm  *ui.Signal[bool]
	compare  string
	busy     bool
	moving   string
	savingTo string
	reveal   func(string)
	openPath func(string) error
	trash    func(string) error
}

func newFileOperations() fileOperations {
	return fileOperations{
		clip: ui.NewSignalFunc(fileClip{}, fileClip.equal), confirm: ui.NewSignal(false),
		reveal: mygo.Shell.ShowItemInFolder, openPath: mygo.Shell.OpenPath, trash: mygo.Shell.TrashItem,
	}
}

func pathInside(path, parent string) bool {
	return pathutil.Contains(path, parent)
}

func (t *treeActions) reveal(e workspace.Entry) {
	t.app.files.reveal(filepath.Join(t.root, e.Path))
}

func (t *treeActions) rename(e workspace.Entry, name string) {
	t.change(e, true, func() (string, error) {
		return workspace.Rename(t.root, e, name)
	})
}

type explorerDropHighlight struct {
	active  bool
	dir     string
	copying bool
}

func entryParentDir(relPath string) string {
	if relPath == "" {
		return ""
	}
	dir := filepath.Dir(relPath)
	if dir == "." {
		return ""
	}
	return dir
}

func explorerDropTargetDir(e workspace.Entry) string {
	if e.Dir {
		return e.Path
	}
	return entryParentDir(e.Path)
}

// canDropExplorerEntries reports whether drag can be moved (or copied when
// copying is true) into targetDir ("" for the workspace root).
func canDropExplorerEntries(root string, drag explorerFileDrag, targetDir string, copying bool) bool {
	if root == "" || drag.root != root || len(drag.entries) == 0 {
		return false
	}
	hasMovable := false
	for _, e := range drag.entries {
		if e.Path == "" {
			continue
		}
		if e.Dir && targetDir != "" && pathInside(targetDir, e.Path) {
			return false
		}
		if copying || entryParentDir(e.Path) != targetDir {
			hasMovable = true
		}
	}
	return hasMovable
}

func (t *treeActions) dropEntries(entries []workspace.Entry, dir string, copying bool) {
	items := topLevelEntries(entries)
	if len(items) == 0 {
		return
	}
	move := !copying
	if move {
		filtered := make([]workspace.Entry, 0, len(items))
		for _, e := range items {
			if e.Dir && dir != "" && pathInside(dir, e.Path) {
				return
			}
			if entryParentDir(e.Path) != dir {
				filtered = append(filtered, e)
			}
		}
		items = filtered
		if len(items) == 0 {
			return
		}
	} else {
		for _, e := range items {
			if e.Dir && dir != "" && pathInside(dir, e.Path) {
				return
			}
		}
	}
	t.changeBatch(items, move, func(e workspace.Entry) (string, error) {
		return workspace.Paste(t.root, e, dir, move)
	})
}

func (t *treeActions) paste(target workspace.Entry) {
	clip := t.clipboard()
	if len(clip.entries) == 0 {
		return
	}
	dir := target.Path
	if !target.Dir {
		dir = filepath.Dir(dir)
	}
	t.changeBatch(clip.entries, clip.cut, func(e workspace.Entry) (string, error) {
		return workspace.Paste(t.root, e, dir, clip.cut)
	})
}

func (t *treeActions) askDelete(e workspace.Entry) {
	t.askDeleteMany([]workspace.Entry{e})
}

func (t *treeActions) askDeleteMany(entries []workspace.Entry) {
	items := topLevelEntries(entries)
	if len(items) == 0 {
		return
	}
	if t.app.pref(confirmDelete) == "false" && ui.Untrack(func() int { return t.unsavedInMany(items) }) == 0 {
		t.moveManyToTrash(items)
		return
	}
	t.deleting = items
	t.app.files.confirm.Set(true)
}

// Unsaved changes require their own warning even when the regular
// Move to Trash confirmation is turned off.
func (t *treeActions) unsavedInMany(entries []workspace.Entry) int {
	seen := make(map[*textModel]bool)
	for _, d := range t.app.tabs.Get() {
		if d.edit == nil || !d.dirty() || seen[d.textModel] {
			continue
		}
		for _, e := range entries {
			if pathInside(d.path, filepath.Join(t.root, e.Path)) {
				seen[d.textModel] = true
				break
			}
		}
	}
	return len(seen)
}

func (t *treeActions) moveManyToTrash(entries []workspace.Entry) {
	trash := t.app.files.trash
	t.changeBatch(entries, true, func(e workspace.Entry) (string, error) {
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
		items := slices.Clone(t.deleting)
		skip := ui.NewSignal(false)
		return confirmation{
			body: func() confirmBody {
				if len(items) == 1 {
					e := items[0]
					name := filepath.Base(e.Path)
					if n := t.unsavedInMany(items); n > 0 {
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
				}
				if n := t.unsavedInMany(items); n > 0 {
					return confirmBody{message: loc.FilesDeleteDirtyMany(len(items), n), detail: loc.FilesUnsavedLoss(), warning: true}
				}
				return confirmBody{message: loc.FilesConfirmDeleteMany(len(items)), detail: trashRecoveryDetail(len(items)), dontAsk: skip}
			},
			action: loc.FilesMoveToTrash(trashName()),
			accept: func() {
				if skip.Peek() && ui.Untrack(func() int { return t.unsavedInMany(items) }) == 0 {
					scope := userScope
					if a.prefs.layers[workspaceScope].Peek()[confirmDelete] != "" {
						scope = workspaceScope
					}
					a.changePreference(scope, confirmDelete, "false")
				}
				t.moveManyToTrash(items)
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
	t.changeBatch([]workspace.Entry{e}, move, func(workspace.Entry) (string, error) { return run() })
}

func (t *treeActions) changeBatch(entries []workspace.Entry, move bool, run func(workspace.Entry) (string, error)) {
	a, c := t.app, ui.Current()
	items := topLevelEntries(entries)
	if a.root.Peek() != t.root || len(items) == 0 {
		return
	}
	if a.files.busy {
		a.notifyWarn("", loc.FileBusy())
		return
	}
	var dirty map[*textModel]fileRevision
	if move {
		dirty = make(map[*textModel]fileRevision)
		for _, d := range a.tabs.Peek() {
			if d.edit == nil {
				continue
			}
			affected := slices.ContainsFunc(items, func(e workspace.Entry) bool {
				return pathInside(d.path, filepath.Join(t.root, e.Path))
			})
			if !affected {
				continue
			}
			if d.saving.Peek() {
				a.notifyWarn("", loc.SavingBusy())
				return
			}
			if d.modified() {
				dirty[d.textModel] = revision(d)
			}
		}
		if len(items) == 1 {
			a.files.moving = filepath.Join(t.root, items[0].Path)
		} else {
			a.files.moving = t.root
		}
	}
	type result struct {
		entry workspace.Entry
		dst   string
		err   error
	}
	a.files.busy = true
	go func() {
		results := make([]result, len(items))
		for i, e := range items {
			dst, err := run(e)
			results[i] = result{entry: e, dst: dst, err: err}
		}
		c.Post(func() {
			a.files.busy, a.files.moving = false, ""
			if a.root.Peek() != t.root {
				return
			}
			var dests []string
			changed := false
			for _, r := range results {
				if r.err != nil {
					a.notifyError("", loc.FilesOperationFailed(filepath.Base(r.entry.Path)), r.err.Error())
					continue
				}
				changed = true
				if move {
					if slices.ContainsFunc(a.files.clip.Peek().entries, func(item workspace.Entry) bool {
						return pathInside(item.Path, r.entry.Path)
					}) {
						a.files.clip.Set(fileClip{})
					}
					srcFull := filepath.Join(t.root, r.entry.Path)
					if pathInside(a.files.compare, srcFull) {
						if r.dst == "" {
							a.files.compare = ""
						} else {
							a.files.compare = filepath.Join(t.root, r.dst) + strings.TrimPrefix(a.files.compare, srcFull)
						}
					}
					if r.dst != r.entry.Path {
						t.relocate(r.entry.Path, r.dst, dirty)
					}
				}
				if r.dst != "" {
					for dir := filepath.Dir(r.dst); dir != "."; dir = filepath.Dir(dir) {
						a.expanded.Add(dir)
					}
					dests = append(dests, r.dst)
				}
			}
			if !changed {
				return
			}
			if len(dests) > 0 {
				if t.chosen != nil {
					t.chosen.Replace(dests...)
				}
				t.selected.Set(dests[len(dests)-1])
			} else {
				t.selectOnly("")
			}
			a.reload()
		})
	}()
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
			t.selectOnly(dst)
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
	for _, g := range a.tabs.peekAllGroups() {
		old, current := g.tabs.Peek(), g.index.Peek()
		index := current
		tabs := make([]*document, 0, len(old))
		for i, d := range old {
			affected := pathInside(d.path, from) || d.isFileCompare() && pathInside(d.comparePath, from)
			if d.commit != nil || !affected {
				tabs = append(tabs, d)
				continue
			}
			if to == "" || d.diff != nil || d.isGitPreview() {
				// The confirmation only covered edits made before the trash request.
				if before, ok := dirty[d.textModel]; d.modified() && (!ok || before != revision(d)) {
					a.notifyWarn("", loc.FilesDeletedWhileEditing(d.title()))
					tabs = append(tabs, d)
					continue
				}
				if i < current {
					index--
				}
				d.releaseResources()
				continue
			}
			tabs = append(tabs, d.moved(to+strings.TrimPrefix(d.path, from), a.registry(), a.editorRegistry()))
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
				t.selectOnly(selected)
				t.tree.Focus()
			}
		})
	}
}

func (d *document) moved(path string, langs *languages.Registry, editors *editorRegistry) *document {
	moved := *d
	moved.gitEdit = nil
	moved.blame = ui.NewSignal[*gitBlameData](nil)
	moved.blameOwner = nil
	moved.merge = ui.NewSignal[*mergeEditor](nil)
	moved.path = path
	if moved.video != nil {
		moved.video.close()
		v := newVideoPreview(path, moved.video.size)
		moved.video = v
		moved.custom = v
	}
	if moved.edit == nil {
		return &moved
	}
	kind := d.peekKind()
	if isPreviewEditorKind(kind) && !editors.matchesPath(kind, path) {
		moved.editorKind = ui.NewSignal(editorText)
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
