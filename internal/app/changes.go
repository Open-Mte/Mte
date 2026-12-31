package app

import (
	"cmp"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"

	"mte/internal/gitview"
	"mte/internal/loc"
	"mte/internal/pathutil"
)

func (a *app) readGit() {
	if a.scm.running.Peek() != "" {
		return
	}
	if a.cancelGit != nil {
		a.cancelGit()
	}
	workspace, root := a.root.Peek(), a.gitRoot()
	if root == "" {
		a.scm.refreshing.Set(false)
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	ctx = a.gitContext(ctx)
	if root != workspace {
		ctx = gitview.AtRoot(ctx)
	}
	a.cancelGit = cancel
	c := ui.Current()
	a.gitError.Set(nil)
	go func() {
		var status gitview.Status
		err := checkGitTarget(ctx, workspace, root)
		if err == nil {
			status, err = gitview.Read(ctx, root)
		}
		c.Post(func() {
			if ctx.Err() != nil || root != a.gitRoot() {
				return
			}
			a.showGitStatus(status, err)
		})
	}()
}

func (a *app) showGitStatus(status gitview.Status, err error) {
	a.scm.refreshing.Set(false)
	if a.gitRoot() != a.root.Peek() && (err != nil || status.Subfolder) {
		if err == nil || errors.Is(err, gitview.ErrNotRepository) {
			err = loc.Error(loc.GitRepositoryMissing)
		}
		a.scm.rescan()
	}
	a.gitError.Set(err)
	a.gitHint = err == nil
	if err != nil {
		a.git.Set(nil)
		return
	}
	a.git.Set(&status)
	a.commitCards.invalidateRemotes(a.gitRoot())
	a.updateRepositoryRef(status)
}

func (a *app) openDiff(ch gitview.Change) {
	a.loadDiff(&document{change: ch, status: a.git.Peek()})
}

func shortCommitHash(hash string) string {
	return hash[:min(7, len(hash))]
}

func (a *app) openCommitDiff(commit *gitview.Commit, parent string, ch gitview.Change) {
	if commit != nil {
		a.loadDiff(&document{change: ch, commit: commit, parent: parent})
	}
}

func (a *app) loadDiff(doc *document) {
	if isNonTextPreviewable(doc.change.Path) {
		a.loadGitPreview(doc)
		return
	}
	workspace := a.root.Peek()
	root := cmp.Or(doc.repoRoot, a.gitRoot())
	nested := doc.repoRoot != "" || root != workspace
	// A repository scan can finish while the first comparison is opening.
	// Re-read both sides, but keep the mounted editor (and its find bar,
	// selection and scroll position) when the underlying bytes are unchanged.
	current := a.current()
	refresh := doc.commit == nil && current != nil && current.diff != nil && current.commit == nil &&
		current.change == doc.change && current.status != doc.status && current.path == filepath.Join(root, doc.change.Path)
	var previousOld, previousNew editor.Snapshot
	if refresh {
		previousOld, previousNew = current.diff.Old.Snapshot(), current.diff.New.Snapshot()
	}
	a.load(func(ctx context.Context) (*document, error) {
		ctx = a.gitContext(ctx)
		if nested {
			ctx = gitview.AtRoot(ctx)
		}
		ch := doc.change
		var old, newText string
		var err error
		if doc.commit != nil {
			old, newText, err = gitview.CompareCommit(ctx, root, doc.commit.Hash, doc.parent, ch)
		} else {
			old, newText, err = gitview.Compare(ctx, root, ch)
		}
		if err != nil {
			return nil, fmt.Errorf("%s · %w", loc.GitPreviewFailed(ch.Path), err)
		}
		if refresh && snapshotBytes(previousOld) == old && snapshotBytes(previousNew) == newText {
			return current, nil
		}
		before, after := editor.NewBuffer(old), editor.NewBuffer(newText)
		before.SetLanguage(a.languageForText(cmp.Or(ch.OldPath, ch.Path), old))
		after.SetLanguage(a.languageForText(ch.Path, newText))
		doc.path = filepath.Join(root, ch.Path)
		doc.diff = a.newDiff(before, after, editor.DiffSplit)
		doc.revealFirstHunk = true
		return doc, nil
	}, func(loaded *document, err error) {
		if doc.repoRoot != "" {
			if workspace != a.root.Peek() {
				return
			}
		} else if root != a.gitRoot() {
			return
		}
		if err != nil {
			a.notifyError("Git", err.Error(), "")
			return
		}
		if refresh && loaded == current {
			current.status = doc.status
			return
		}
		a.addTab(loaded, 0, 0, false, nil)
	})
}

func (a *app) loadGitPreview(doc *document) {
	workspace := a.root.Peek()
	root := cmp.Or(doc.repoRoot, a.gitRoot())
	nested := doc.repoRoot != "" || root != workspace
	ch := doc.change
	fullPath := filepath.Join(root, ch.Path)
	// Working-tree files that exist on disk open directly in the file previewer.
	if doc.commit == nil && !ch.Staged && ch.Status != "D" && ch.Status != "U" {
		a.openFile(fullPath, 0, 0)
		return
	}
	current := a.current()
	refresh := doc.commit == nil && current != nil && current.isGitPreview() && current.commit == nil &&
		current.change == ch && current.status != doc.status && current.path == fullPath
	var previousSum [sha256.Size]byte
	if refresh && current.image != nil {
		previousSum = current.image.sum
	}
	openDisk := false
	a.load(func(ctx context.Context) (*document, error) {
		ctx = a.gitContext(ctx)
		if nested {
			ctx = gitview.AtRoot(ctx)
		}
		if doc.commit == nil && ch.Status == "U" {
			if _, err := os.Lstat(fullPath); err == nil {
				openDisk = true
				return nil, nil
			} else if !errors.Is(err, os.ErrNotExist) {
				return nil, fmt.Errorf("%s · %w", loc.GitPreviewFailed(ch.Path), err)
			}
		}
		var data []byte
		var err error
		if doc.commit != nil {
			data, err = gitview.CommitPreviewBytes(ctx, root, doc.commit.Hash, doc.parent, ch)
		} else {
			data, err = gitview.PreviewBytes(ctx, root, ch)
		}
		if err != nil {
			return nil, fmt.Errorf("%s · %w", loc.GitPreviewFailed(ch.Path), err)
		}
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		if refresh && sha256.Sum256(data) == previousSum {
			return current, nil
		}
		img, err := decodeImagePreview(ch.Path, data)
		if err != nil {
			return nil, fmt.Errorf("%s · %w", loc.GitPreviewFailed(ch.Path), err)
		}
		doc.path = fullPath
		doc.image = img
		return doc, nil
	}, func(loaded *document, err error) {
		if doc.repoRoot != "" {
			if workspace != a.root.Peek() {
				return
			}
		} else if root != a.gitRoot() {
			return
		}
		if err != nil {
			a.notifyError("Git", err.Error(), "")
			return
		}
		if openDisk {
			a.openFile(fullPath, 0, 0)
			return
		}
		if refresh && loaded == current {
			current.status = doc.status
			return
		}
		a.addTab(loaded, 0, 0, false, nil)
	})
}

func (a *app) newDiff(before, after *editor.Buffer, layout editor.DiffLayout) *editor.DiffState {
	return &editor.DiffState{Old: before, New: after, Layout: layout, Font: codeFont, Theme: a.codeTheme(),
		RenderFindBar: editorFind{app: a}.render, RenderGoToLine: a.renderGoToLine}
}

func (a *app) watchLiveDiff(d *document) {
	// Refresh from the latest index status, not the old tab's A/D/R flags.
	// A visible comparison can stay mounted while another group is active.
	ui.Watch(func() *gitview.Status {
		if a.current() != d {
			return nil
		}
		return a.git.Get()
	}, func(status, _ *gitview.Status) {
		if status == nil || status == d.status || a.loading.Peek() {
			return
		}
		var other gitview.Change
		for _, ch := range status.Changes {
			if ch.Path == d.change.Path {
				if ch.Staged == d.change.Staged {
					a.openDiff(ch)
					return
				}
				other = ch
			}
		}
		// Follow a file moved to the other group by stage or unstage.
		if other.Path != "" {
			if d.isGitPreview() && !other.Staged && other.Status != "D" && other.Status != "U" {
				a.closeTab(d)
			}
			a.openDiff(other)
			return
		}
		a.closeTab(d)
		a.notifyInfo("Git", loc.GitNoMatchingChanges(d.title()))
	})
}

func (d *document) tabDescription() string {
	if d.panelView != "" {
		return dockViewTitle(d.panelView)
	}
	if d.workspaceTrust {
		return loc.WorkspaceTrustTabTitle()
	}
	if d.diff == nil && !d.isGitPreview() {
		return d.path
	}
	var base string
	switch {
	case d.isFileCompare():
		added, removed := d.diff.Stats()
		return fmt.Sprintf("%s ↔ %s\n+%d  −%d", d.comparePath, d.path, added, removed)
	case d.commit != nil:
		base = cmp.Or(shortCommitHash(d.parent), loc.GitEmptyTree()) + " → " + shortCommitHash(d.commit.Hash) + " · " + d.commit.Subject
	case d.change.Staged:
		base = loc.GitHeadToIndex()
	case d.change.Status == "?":
		base = loc.GitUntrackedToWorktree()
	case d.change.Status == "U":
		base = loc.GitConflictToWorktree()
	default:
		base = loc.GitIndexToWorktree()
	}
	if d.diff == nil {
		return fmt.Sprintf("%s\n%s", d.path, base)
	}
	added, removed := d.diff.Stats()
	return fmt.Sprintf("%s\n%s  +%d  −%d", d.path, base, added, removed)
}

func (a *app) diffPage(d *document) {
	if d.commit == nil && !d.isFileCompare() {
		a.watchLiveDiff(d)
	}
	a.diffViewer(d.diff, func(viewer ui.Element) {
		viewer.OnKey(a.editorChord)
		// Background refreshes must not steal focus from the commit field.
		if ui.Untrack(a.current) == d && !ui.Untrack(a.scm.input.Focused) {
			d.diff.Focus()
		}
		if d.revealFirstHunk {
			a.revealFirstDiffHunk(d, viewer)
		}
	})
}

func (a *app) revealFirstDiffHunk(d *document, viewer ui.Element) {
	size := viewer.Size()
	ui.Watch(func() bool {
		w := size.Get().Width
		if w <= 0 {
			return false
		}
		if a.diffUI.layout.Get() == automaticDiffLayout && automaticInline(w) != (d.diff.Layout == editor.DiffUnified) {
			return false
		}
		return !d.diff.Comparing()
	}, func(ready, _ bool) {
		if !ready || !d.revealFirstHunk {
			return
		}
		d.revealFirstHunk = false
		if d.diff.ActiveSide() == editor.DiffNew && d.diff.ScrollY() == 0 && d.diff.Cursor() == 0 && len(d.diff.Hunks()) > 0 {
			d.diff.GoToHunk(0)
		}
	})
}

func (a *app) gitDiffActions(g *editorGroup, d *document, narrower func(float32) bool) {
	compact := func() bool { return narrower(420) }
	live := d.commit == nil && !d.isFileCompare()
	open := func() { a.openFile(d.path, 0, 0) }
	resolve := live && d.change.Status == "U" && a.pref(mergeActions) == "true"
	a.diffActions(func() *editor.DiffState { return d.diff }, compact, func() {
		if live {
			a.diffStageActions(d)
			if resolve {
				iconButton(codeIcon, loc.GitResolveFile(), func() { a.openConflict(d.change) }).Hidden(compact)
			} else if d.change.Status != "D" {
				iconButton(fileIcon, loc.GitOpenWorkingFile(), open).Hidden(compact)
			}
		}
		ui.Show(func() bool { return !compact() }, func() { a.splitEditorButton(g) })
	}, func(m *ui.Menu) {
		if live {
			if resolve {
				m.Item(loc.GitResolveFile()).OnClick(func() { a.openConflict(d.change) })
			}
			if d.change.Status != "D" {
				m.Item(loc.GitOpenWorkingFile()).OnClick(open)
			}
			m.Item(loc.GitRefreshDiff()).OnClick(a.readGit)
			a.gitDiffMenu(m, d)
			m.Separator()
		} else if d.isFileCompare() {
			m.Item(loc.GitRefreshDiff()).OnClick(func() { a.openFileCompare(d.comparePath, d.path) })
			m.Separator()
		}
		m.Item(loc.SplitEditorRight()).OnClick(func() { a.splitEditorTo(g, dropRight) })
		m.Item(loc.CloseTab()).OnClick(func() { a.closeTab(d) })
	})
}

// Repository actions belong to the live comparison. A historical path can
// be identical to a modified path in the workspace and must never stage it.
func (a *app) gitDiffMenu(m *ui.Menu, d *document) {
	if d.commit != nil || d.isFileCompare() || d.diff.ActiveSide() != editor.DiffNew {
		return
	}
	root, change := a.gitRoot(), d.change
	valid := func() bool {
		return a.current() == d && a.gitRoot() == root && pathutil.Same(d.path, filepath.Join(root, change.Path)) && !a.scm.busy() && !a.files.busy
	}
	m.Separator()
	label := loc.GitStageChanges()
	if change.Staged {
		label = loc.GitUnstageChanges()
	}
	m.Item(label).Disabled(!valid()).OnClick(func() {
		if !valid() {
			return
		}
		if change.Staged {
			a.unstage([]gitview.Change{change})
		} else {
			a.stage([]gitview.Change{change})
		}
	})
	if !canPatchDiff(d) {
		return
	}
	add := func(label, id string) {
		a.scopedMenuItem(m, label, id).Disabled(!valid()).OnClick(func() {
			if valid() {
				a.runGitLineKey(d, id)
			}
		})
	}
	if change.Staged {
		add(loc.GitUnstageLines(), unstageRanges)
	} else {
		add(loc.GitStageLines(), stageRanges)
		add(loc.GitRevertLines(), revertRanges)
	}
}
