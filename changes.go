package main

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"path/filepath"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"

	"mte/internal/gitview"
	"mte/internal/loc"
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
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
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
	if a.gitRoot() != a.root.Peek() && (err != nil || status.Subfolder) {
		if err == nil || errors.Is(err, gitview.ErrNotRepository) {
			err = loc.Error(loc.GitRepositoryMissing)
		}
		a.scm.rescan()
	}
	a.gitError.Set(err)
	if err != nil {
		a.git.Set(nil)
		return
	}
	a.git.Set(&status)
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
	root := a.gitRoot()
	nested := root != a.root.Peek()
	layout := editor.DiffSplit
	if d := a.current(); d != nil && d.diff != nil {
		layout = d.diff.Layout
	}
	a.load(func(ctx context.Context) (*document, error) {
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
		before, after := editor.NewBuffer(old), editor.NewBuffer(newText)
		before.SetLanguage(editor.LanguageForText(cmp.Or(ch.OldPath, ch.Path), old))
		after.SetLanguage(editor.LanguageForText(ch.Path, newText))
		doc.path = filepath.Join(root, ch.Path)
		doc.diff = a.newDiff(before, after, layout)
		return doc, nil
	}, func(doc *document, err error) {
		if root != a.gitRoot() {
			return
		}
		if err != nil {
			ui.Current().Toast(err.Error())
			return
		}
		a.addTab(doc, 0, 0, false, nil)
	})
}

func (a *app) newDiff(before, after *editor.Buffer, layout editor.DiffLayout) *editor.DiffState {
	return &editor.DiffState{Old: before, New: after, Layout: layout, Font: codeFont, Theme: codeTheme,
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
			a.openDiff(other)
			return
		}
		a.closeTab(d)
		ui.Current().Toast(loc.GitNoMatchingChanges(d.title()))
	})
}

func (a *app) diffPage(d *document) {
	if d.commit == nil {
		a.watchLiveDiff(d)
	}
	diff := d.diff
	diff.Bindings = a.keys.editorKeys.diff
	if d.diffLayout == nil {
		d.diffLayout = ui.NewSignal(int(diff.Layout))
	}
	layout := d.diffLayout
	ui.Row().Style(fixedRow, s.Height(40), s.PaddingX(10), s.Gap(10), s.BorderWidth(0, 0, 1, 0), s.BorderColor(line)).Children(func() {
		ui.Text(func() string {
			switch {
			case d.commit != nil:
				return cmp.Or(shortCommitHash(d.parent), loc.GitEmptyTree()) + " → " + shortCommitHash(d.commit.Hash)
			case d.change.Staged:
				return loc.GitHeadToIndex()
			case d.change.Status == "?":
				return loc.GitUntrackedToWorktree()
			case d.change.Status == "U":
				return loc.GitConflictToWorktree()
			}
			return loc.GitIndexToWorktree()
		}).Style(small, single)
		ui.Text(func() string { n, _ := diff.Stats(); return fmt.Sprintf("+%d", n) }).Style(s.TextColor(green))
		ui.Text(func() string { _, n := diff.Stats(); return fmt.Sprintf("−%d", n) }).Style(s.TextColor(red))
		if d.commit != nil {
			ui.Text(d.commit.Subject).Style(small, single, flex).Tooltip(d.commit.Hash + "\n" + d.commit.Subject)
		} else {
			ui.Box().Style(flex)
		}
		ui.Segmented(layout, loc.GitSplit(), loc.GitInline()).Label(loc.GitDiffLayout())
		if d.commit != nil {
			return
		}
		if d.change.Staged {
			iconButton(unstageIcon, loc.GitUnstageChanges(), func() { a.unstage([]gitview.Change{d.change}) }).Disabled(a.scm.busy)
		} else {
			a.diffStageActions(d)
		}
		if d.change.Status != "D" {
			if d.change.Status == "U" && a.pref(mergeActions) == "true" {
				gitTextButton(loc.GitResolveFile(), func() { a.openConflict(d.change) })
			} else {
				iconButton(fileIcon, loc.GitOpenWorkingFile(), func() { a.openFile(d.path, 0, 0) })
			}
		}
		iconButton(refreshIcon, loc.GitRefreshDiff(), a.readGit)
	})
	ui.DynamicOn(layout.Get, func(mode int) {
		diff.Layout = editor.DiffLayout(mode)
		editor.DiffView(diff).Style(fill).OnKey(a.editorChord)
		// A status refresh can remount the comparison in the background.
		if ui.Untrack(a.current) == d && !ui.Untrack(a.scm.input.Focused) {
			diff.Focus()
		}
	})
}
