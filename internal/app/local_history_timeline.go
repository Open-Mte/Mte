package app

import (
	"context"
	"errors"
	"path/filepath"
	"slices"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"mte/internal/gitview"
	"mte/internal/loc"
	"mte/internal/textfile"
)

var localSaveIcon = glyph(`<circle cx="12" cy="12" r="9"/><path d="M12 6v6l4 2"/>`)

// The Explorer follows the active file. The repository-wide graph remains
// independent, and a collapsed timeline performs no file or Git reads.
func (a *app) fileTimelineSection(folded *ui.Signal[bool]) {
	a.fileTimelineSectionIn(folded, nil)
}

func (a *app) fileTimelineSectionIn(folded *ui.Signal[bool], els map[workbenchViewID]ui.Element) {
	local, git := a.dock.fileTimelineLocal, a.dock.fileTimelineGit
	hdr := ui.Row().Style(fixedRow, s.Height(27), s.PaddingRight(8), s.BorderWidth(1, 0, 0, 0), s.BorderColor(line), s.Hover(s.Background(hover))).
		ContextMenu(func(m *ui.Menu) {
			a.stylePopupMenu(m)
			a.viewMoveMenu(m, viewFileTimeline)
		})
	a.attachViewDrag(hdr, viewFileTimeline)
	if els != nil {
		els[viewFileTimeline] = hdr
		ui.OnCleanup(func() { delete(els, viewFileTimeline) })
	}
	hdr.Children(func() {
		a.draggableGitSectionTitle(folded, viewFileTimeline, loc.GitTimeline(), loc.GitTimeline)
		ui.Show(func() bool { return !folded.Get() }, func() {
			a.fileTimelineActions(local, git)
		})
	})
	ui.Show(func() bool { return !folded.Get() && a.isViewVisible(viewFileTimeline) }, func() {
		ui.Column().Style(s.Width(s.Fill), s.Height(s.Percent(31)), s.MaxHeight(360), s.NoShrink(true)).Children(func() {
			ui.DynamicOn(a.current, func(d *document) {
				if d == nil || d.isUntitled() || d.panelView != "" {
					hint(loc.HistoryNoFile())
					return
				}
				a.fileTimelineList(d.path, local, git)
			})
		})
	})
}

func (a *app) fileTimelineActions(local, git *ui.Signal[bool]) {
	button := func(iconSVG *ui.SVG, title string, menu func(*ui.Menu)) {
		ui.ButtonBase().Style(tool, s.Width(23), s.Height(23)).Label(title).Tooltip(title).Menu(func(m *ui.Menu) {
			a.stylePopupMenu(m)
			menu(m)
		}).Children(func() { icon(iconSVG, 15) })
	}
	button(filterIcon, loc.HistoryFilter(), func(m *ui.Menu) {
		m.Item(loc.HistoryGitSource()).Checked(git.Peek()).OnClick(func() { git.Set(!git.Peek()) })
		m.Item(loc.HistorySource()).Checked(local.Peek()).OnClick(func() { local.Set(!local.Peek()) })
	})
	button(moreGitIcon, loc.GitMoreTimelineActions(), func(m *ui.Menu) {
		a.scopedMenuItem(m, loc.HistoryFindEntry(), "workbench.action.localHistory.restoreViaPicker").Disabled(a.historyDirectory() == "").OnClick(a.findHistoryEntry)
		m.Item(loc.Refresh()).OnClick(a.reloadContents)
	})
}

type fileEvent struct {
	when    time.Time
	version textfile.HistoryEntry
	commit  *gitview.Commit
	more    bool
}

func (e *fileEvent) label() string {
	switch {
	case e.more:
		return loc.GitLoadMore()
	case e.commit == nil:
		return e.version.Label()
	case e.commit.Subject == "":
		return loc.GitNoSubject()
	default:
		return e.commit.Subject
	}
}

type fileTimelineQuery struct {
	dir, repo, rel string
	rootOnly       bool
	status         *gitview.Status
	refresh, limit int
}

// Only the chosen commit needs the list of changed files. Load it on
// demand so browsing history does not open a process for every row.
func (a *app) compareTimelineCommit(root, rel string, commit *gitview.Commit) {
	if root != a.gitRoot() || !a.workbenchReady(false) {
		return
	}
	parent := ""
	if len(commit.Parents) > 0 {
		parent = commit.Parents[0]
	}
	// Reuse the file loader so a later click on a local or Git entry
	// cancels an older lookup before it can replace the active preview.
	nested, d := root != a.root.Peek(), a.current()
	a.load(func(ctx context.Context) (*document, error) {
		ctx = a.gitContext(ctx)
		if nested {
			ctx = gitview.AtRoot(ctx)
		}
		changes, err := gitview.CommitFiles(ctx, root, commit.Hash, parent)
		if err != nil {
			return nil, err
		}
		for _, ch := range changes {
			if ch.Path == rel || ch.OldPath == rel {
				return &document{change: ch, commit: commit, parent: parent}, nil
			}
		}
		return nil, loc.Error(loc.GitNoCommitFiles)
	}, func(doc *document, err error) {
		if root != a.gitRoot() || d != a.current() || !a.workbenchReady(false) {
			return
		}
		if err != nil {
			ui.Current().Toast(err.Error())
			return
		}
		a.loadDiff(doc)
	})
}

func (a *app) fileTimelineList(path string, local, git *ui.Signal[bool]) {
	limit := ui.NewSignal(historyPage)
	source := func() fileTimelineQuery {
		q := fileTimelineQuery{refresh: a.refresh.Get(), limit: limit.Get()}
		if local.Get() && a.prefs.get(localHistoryEnabled, workspaceScope) == "true" {
			// Pattern objects merge across both layers.
			a.prefs.layers[userScope].Get()
			a.prefs.layers[workspaceScope].Get()
			if !a.historyExcluded(path) {
				q.dir = a.historyDirectory()
			}
		}
		if git.Get() {
			q.status = a.git.Get()
			q.repo = a.scm.repo.Get()
			if q.repo == "" {
				q.repo = a.root.Get()
			}
			q.rootOnly = q.repo != a.root.Get()
			if rel, err := filepath.Rel(q.repo, path); err == nil && filepath.IsLocal(rel) {
				q.rel = filepath.ToSlash(rel)
			}
		}
		return q
	}
	events := ui.NewAsync(source, func(ctx context.Context, q fileTimelineQuery) ([]*fileEvent, error) {
		var rows []*fileEvent
		if q.dir != "" {
			items, err := textfile.TimelineHistory(q.dir, path)
			if err != nil {
				return nil, err
			}
			for _, e := range items {
				rows = append(rows, &fileEvent{when: e.Time, version: e})
			}
		}
		more := false
		if q.rel != "" && q.status != nil {
			if q.rootOnly {
				ctx = gitview.AtRoot(ctx)
			}
			commits, hasMore, err := gitview.FileHistory(ctx, q.repo, q.rel, q.limit)
			if err != nil && !errors.Is(err, gitview.ErrNotRepository) && len(rows) == 0 {
				return nil, err
			}
			for i := range commits {
				rows = append(rows, &fileEvent{when: commits[i].Date, commit: &commits[i]})
			}
			more = hasMore
		}
		slices.SortStableFunc(rows, func(a, b *fileEvent) int { return b.when.Compare(a.when) })
		if more {
			rows = append(rows, &fileEvent{more: true})
		}
		return rows, nil
	})
	open := func(e *fileEvent) {
		switch {
		case e.more:
			limit.Update(func(n int) int { return n + historyPage })
		case e.commit != nil:
			a.compareTimelineCommit(a.gitRoot(), filepath.ToSlash(a.gitRelative(path)), e.commit)
		default:
			a.openHistoryEntry(path, e.version, false)
		}
	}
	ui.Errored(func(err error, _ func()) { hint(err.Error()) }, func() {
		ui.Loading(func() { hint(loc.FilesLoading()) }, func() {
			ui.Show(func() bool { return len(events.Get()) > 0 }, func() {
				chosenEvent := ui.NewSignal[*fileEvent](nil)
				ui.List(events, func(e *fileEvent) *fileEvent { return e }, func(e *fileEvent, row ui.ListRow) {
					el := row.Element().Style(s.When(row.Selected, s.Hover())).OnClick(func() { open(e) })
					if e.more {
						ui.Text(e.label()).Style(single, s.TextColor(link))
						return
					}
					source, mark, color := loc.HistorySource(), localSaveIcon, link
					if e.commit != nil {
						source, mark, color = loc.HistoryGitSource()+" · "+e.commit.Author, gitIcon, muted
					}
					when := e.when.Local().Format("2006-01-02 15:04:05")
					el.Tooltip(e.label() + "\n" + source + " · " + when).ContextMenu(func(m *ui.Menu) {
						a.stylePopupMenu(m)
						if e.commit == nil {
							m.Item(loc.HistoryCompareFile()).OnClick(func() { open(e) })
							m.Separator()
							d := a.historyDocument(path)
							m.Item(loc.LocalHistoryRestore()).Disabled(d != nil && (!a.canShowLocalHistory(d) || d.modified())).OnClick(func() { a.openHistoryEntry(path, e.version, true) })
						} else {
							m.Item(loc.GitOpenChanges()).OnClick(func() { open(e) })
							m.Item(loc.GitCopyCommitId()).OnClick(func() { ui.Current().WriteClipboard(e.commit.Hash) })
							m.Item(loc.GitCopySubject()).OnClick(func() { ui.Current().WriteClipboard(e.commit.Subject) })
						}
					})
					icon(mark, 15).Style(s.TextColor(color))
					ui.Text(e.label()).Style(single, flex, s.Width(0), s.FontSize(13))
					ui.Text(e.when.Local().Format("01-02 15:04")).Style(small, s.NoShrink(true))
				}).Select(chosenEvent).RowHeight(24).
					RowStyle(s.Of(s.Direction(s.Horizontal), s.Align(s.Center), s.Radius(0), s.PaddingX(10), s.Gap(6), s.TextColor(ink), s.Hover(s.Background(hover)))).
					RowLabel(func(e *fileEvent) string { return e.label() }).OnActivate(open).Label(loc.GitTimeline()).Style(fill, s.Width(s.Fill), s.Padding(0))
			}, func() { hint(loc.HistoryNoEvents()) })
		})
	})
}
