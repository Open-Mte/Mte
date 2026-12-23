package app

import (
	"path/filepath"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"mte/internal/gitview"
	"mte/internal/loc"
)

var (
	repoIcon   = glyph(`<path d="M6 3h13v15H6a2 2 0 1 0 0 4h13M4 20V5a2 2 0 0 1 2-2M8 16v6l2-1 2 1v-6"/>`)
	headIcon   = glyph(`<circle cx="12" cy="12" r="10"/><circle cx="12" cy="12" r="5"/><circle cx="12" cy="12" r="1"/>`)
	remoteIcon = glyph(`<path d="M7 18h11a4.5 4.5 0 0 0 .6-9 7 7 0 0 0-13.4 1.3A4 4 0 0 0 7 18Z"/>`)
	fetchIcon  = glyph(`<path d="M12 2v2m0 3v2m0 3v2M7 9l5 5 5-5M2 19h7m6 0h7"/><circle cx="12" cy="19" r="3"/>`)
	pullIcon   = glyph(`<path d="M12 2v12M7 9l5 5 5-5M2 19h7m6 0h7"/><circle cx="12" cy="19" r="3"/>`)
	pushIcon   = glyph(`<path d="M12 14V2M7 7l5-5 5 5M2 19h7m6 0h7"/><circle cx="12" cy="19" r="3"/>`)
)

func (a *app) showGitHistory() {
	a.scm.hideTimeline.Set(false)
	a.revealView(viewGitTimeline)
}

func (a *app) gitSections(shown *ui.Memo[*gitview.Status]) {
	a.gitSectionsIn(shown, nil)
}

func (a *app) gitSectionsIn(shown *ui.Memo[*gitview.Status], els map[workbenchViewID]ui.Element) {
	t := a.newTimeline()
	t.status, t.statusPeek = shown.Get, shown.Peek
	fold := a.scm.hideChanges
	hdr := ui.Row().Group().Style(fixedRow, s.Height(26), s.PaddingRight(8), s.Gap(1), s.BorderWidth(1, 0, 0, 0), s.BorderColor(line), s.Hover(s.Background(hover))).
		ContextMenu(func(m *ui.Menu) {
			a.stylePopupMenu(m)
			a.viewMoveMenu(m, viewGitChanges)
		})
	a.attachViewDrag(hdr, viewGitChanges)
	if els != nil {
		els[viewGitChanges] = hdr
		ui.OnCleanup(func() { delete(els, viewGitChanges) })
	}
	hdr.Children(func() {
		a.draggableGitSectionTitle(fold, viewGitChanges, loc.GitWorkspaceChanges(), loc.GitChanges)
		// Keep the commit target visible even if its row scrolls out of view.
		ui.Show(a.hasMultipleRepositories, func() {
			ui.Text(func() string { return filepath.Base(a.activeGitRoot()) }).Tooltip(a.activeGitRoot).Style(small, single, s.PaddingRight(4), s.MaxWidth(s.Percent(38)))
		})
		ui.Row().Style(fixedRow, s.Gap(1), s.Opacity(0), s.GroupHover(s.Opacity(1)), s.GroupFocusWithin(s.Opacity(1))).Children(func() {
			a.changeViewButton()
			iconButton(refreshIcon, loc.CmdRefreshStatus(), a.refreshGitInteractive).Disabled(a.scm.busy).Style(s.Width(23), s.Height(23))
			ui.ButtonBase().Style(tool, s.Width(23), s.Height(23)).Label(loc.GitMoreChangesActions()).Tooltip(loc.GitMore()).Disabled(a.scm.busy).Menu(a.changesMoreMenu).
				Children(func() { icon(moreGitIcon, 15) })
		})
		gitProgressBar(a.scm.animating)
	})
	height := ui.NewSignal[float32](235)
	ui.Show(a.scm.hideTimeline, func() {
		ui.Show(func() bool { return !fold.Get() }, func() { a.gitChanges(shown) }, func() { ui.Box().Style(flex) })
		t.headerIn(els)
	}, func() {
		split := ui.SplitVertical(height, func() { a.gitChanges(shown) }, func() {
			t.headerIn(els)
			t.list()
		}).Collapsed(fold).Reset(235).Limits(ui.SplitLimits{FirstMin: 86, SecondMin: 86})
		split.Style(fill)
	})
}

func gitSectionTitle(fold *ui.Signal[bool], label string, title func() string) {
	ui.ButtonBase().Label(label).Style(flex, s.Width(0), s.Height(s.Fill), s.Align(s.Center), s.Justify(s.Start),
		s.PaddingX(8), s.Gap(5)).
		OnClick(func() { fold.Set(!fold.Peek()) }).Children(func() {
		icon(downIcon, 14).Style(s.When(fold, s.Rotate(-90)))
		ui.Text(title).Style(single, s.FontSize(12), s.FontWeight(s.Bold))
	})
}

func (t *gitTimeline) header() {
	t.headerIn(nil)
}

func (t *gitTimeline) headerIn(els map[workbenchViewID]ui.Element) {
	a := t.app
	hdr := ui.Row().Style(fixedRow, s.Height(26), s.PaddingRight(8), s.Gap(1), s.Background(panelBG),
		s.BorderWidth(1, 0, 0, 0), s.BorderColor(line), s.Hover(s.Background(hover))).
		ContextMenu(func(m *ui.Menu) {
			a.stylePopupMenu(m)
			a.viewMoveMenu(m, viewGitTimeline)
		})
	a.attachViewDrag(hdr, viewGitTimeline)
	if els != nil {
		els[viewGitTimeline] = hdr
		ui.OnCleanup(func() { delete(els, viewGitTimeline) })
	}
	hdr.Children(func() {
		a.draggableGitSectionTitle(a.scm.hideTimeline, viewGitTimeline, loc.GitTimeline(), loc.GitTimeline)
		ui.Show(func() bool { return !a.scm.hideTimeline.Get() }, func() {
			a.gitTimelineActions(func() *gitTimeline { return t }, t.status, a.width.Get)
		})
	})
}

func (a *app) gitTimelineActions(current func() *gitTimeline, status func() *gitview.Status, widthFn func() float32) {
	all := a.scm.allBranches
	ui.ButtonBase().Label(loc.GitFilterBranches()).Tooltip(loc.GitHistoryScope()).Style(action, s.Height(23), s.PaddingX(4), s.Gap(3)).
		Menu(func(m *ui.Menu) {
			for _, option := range []struct {
				name string
				all  bool
			}{{loc.GitAllBranches(), true}, {loc.GitCurrentBranch(), false}} {
				m.Item(option.name).Checked(option.all == all.Peek()).OnClick(func() {
					all.Set(option.all)
					if t := current(); t != nil {
						t.limit.Set(historyPage)
					}
				})
			}
		}).Children(func() {
		icon(gitIcon, 14)
		ui.Text(func() string {
			if all.Get() {
				return loc.GitAll()
			}
			return loc.GitCurrent()
		}).Style(small).Hidden(func() bool { return widthFn() < 215 })
	})
	iconButton(headIcon, loc.GitLocateHead(), func() {
		if t := current(); t != nil {
			t.locateHead()
		}
	}).Style(s.Width(23), s.Height(23))
	ui.Show(func() bool {
		g := status()
		return g != nil && g.Upstream != "" && widthFn() >= 305
	}, func() {
		iconButton(fetchIcon, loc.GitFetch(), a.fetchGit).Disabled(a.scm.busy)
		iconButton(pullIcon, loc.GitPull(), a.pullGit).Disabled(a.scm.busy)
		iconButton(pushIcon, loc.GitPush(), a.pushGit).Disabled(a.scm.busy)
	})
	iconButton(refreshIcon, loc.GitRefreshHistory(), a.readGit).Style(s.Width(23), s.Height(23))
	ui.ButtonBase().Style(tool, s.Width(23), s.Height(23)).Label(loc.GitMoreTimelineActions()).Tooltip(loc.GitMore()).Menu(func(m *ui.Menu) {
		a.stylePopupMenu(m)
		m.Item(loc.GitCollapseCommits()).OnClick(func() {
			if t := current(); t != nil {
				t.expanded.Clear()
			}
		})
	}).Children(func() { icon(moreGitIcon, 15) })
}

func (t *gitTimeline) hasMore() bool { return t.more }

func (t *gitTimeline) loadMore() {
	if t.root != t.app.gitRoot() || !t.more || t.limit.Peek() > t.loadedLimit {
		return
	}
	t.limit.Update(func(n int) int { return n + historyPage })
}

func (t *gitTimeline) locateHead() {
	if t.root != t.app.gitRoot() {
		return
	}
	for _, row := range t.rows.Peek() {
		if row.kind == commitRow && row.commit.Head {
			t.selected.Set(row.key)
			t.tree.Focus()
			t.tree.ScrollTo(t.index(row.key), s.Center)
			return
		}
	}
	if t.hasMore() {
		t.app.scm.allBranches.Set(false)
		t.tree.ScrollTo(0, s.Start)
		return
	}
	ui.Current().Toast(loc.GitNoBranchCommits())
}

// Resolve a row's on-screen index through just the expanded subtrees.
func (t *gitTimeline) index(key string) int {
	i := 0
	var visit func([]*timelineNode) bool
	visit = func(rows []*timelineNode) bool {
		for _, n := range rows {
			if n.key == key {
				return true
			}
			i++
			if t.expanded.PeekHas(n.key) && visit(ui.Untrack(n.children)) {
				return true
			}
		}
		return false
	}
	if visit(t.rows.Peek()) {
		return i
	}
	return -1
}

func (t *gitTimeline) list() {
	t.watch()
	ui.Text(func() string {
		if message := t.message.Get(); message != nil {
			return message()
		}
		return ""
	}).Style(small, s.Padding(9, 12)).Hidden(func() bool { return t.message.Get() == nil })
	// TreeBase omits Tree's scroll clipping. Keep overscan rows below the toolbar.
	tree := ui.TreeBase(t.rows, func(n *timelineNode) string { return n.key }, (*timelineNode).children, t.row).
		RowHeight(26).Select(t.selected).Expanded(t.expanded).RowLabel((*timelineNode).title).
		Label(loc.GitHistoryGraph()).Style(fill, s.Padding(0), s.Overflow(s.Scroll))
	t.tree = tree
	tree.SelectionColor(themed("#e4e8f2", "#37373d")).SelectionTextColor(ink).
		RowStyle(s.Of(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(4), s.Padding(0, 11, 0, 5),
			s.Radius(0), s.Hover(s.Background(hover)))).
		NearEnd(historyNearEnd).EndReached(func(int) { t.loadMore() })
	tree.OnActivate(t.activate)
	ui.Watch(t.app.current, func(d, _ *document) {
		if d != nil && d.commit != nil && d.path == filepath.Join(t.root, d.change.Path) {
			t.selected.Set(d.commit.Hash + "/" + d.change.Path)
		}
	})
}

func (t *gitTimeline) activate(n *timelineNode) {
	if t.root != t.app.gitRoot() {
		return
	}
	switch n.kind {
	case commitRow, folderRow:
		t.expanded.Toggle(n.key)
		if n.kind == commitRow && t.expanded.PeekHas(n.key) {
			// Keep the commit in view with space for the first files beneath it.
			if i := t.index(n.key); i >= 0 {
				_, last := t.tree.Visible()
				if i+3 >= last {
					t.tree.ScrollTo(i, s.Start)
				}
			}
		}
	case fileRow:
		t.app.openCommitDiff(n.commit, n.parent, n.change)
	}
}

func (t *gitTimeline) row(n *timelineNode, r ui.TreeRow) {
	el := r.Element().Style(s.When(r.Selected, s.Hover())).OnClick(func() { t.activate(n) })
	if n.notice != nil || n.kind == commitRow && n.label == "" {
		// RowLabel runs at placement. Keep accessible text in sync in place.
		el.Label(n.title)
	}
	n.graph.draw(n.kind != commitRow)
	if n.kind == commitRow {
		t.commitLine(n, el)
		return
	}
	if n.kind == noteRow {
		ui.Text(n.title).Style(small, single).Tooltip(n.title)
		return
	}
	ch := n.change
	tip := filepath.FromSlash(ch.Path)
	if ch.OldPath != "" {
		tip = filepath.FromSlash(ch.OldPath) + " → " + tip
	}
	el.Tooltip(tip)
	indent := float32(min(4, r.Depth()-1) * 12)
	ui.Box().Style(s.Width(indent), s.Height(26), s.NoShrink(true)).Draw(func(p *ui.Painter, b ui.Rect) {
		for x := b.X + 10; x < b.X+indent; x += 12 {
			p.Line(x, b.Y, x, b.Y+b.H, 1, line)
		}
	})
	if n.kind == folderRow {
		r.Arrow().Style(s.Width(14), s.Height(24), s.Justify(s.Center), s.NoShrink(true)).Children(func() {
			icon(downIcon, 14).Style(s.When(func() bool { return !r.Expanded() }, s.Rotate(-90)))
		})
		folderMark(ch.Path, r.Expanded)
		ui.Text(n.label).Style(single, flex)
		return
	}
	ui.Box().Style(s.Width(14), s.NoShrink(true))
	fileMark(ch.Path)
	ui.Text(n.label).Style(single, flex, s.Strikethrough(ch.Status == "D"))
	color := amber
	switch ch.Status {
	case "A":
		color = green
	case "D":
		color = red
	case "R", "C":
		color = link
	}
	ui.Text(ch.Status).Style(s.NoShrink(true), s.TextColor(color), s.FontWeight(s.Semibold))
	el.ContextMenu(func(m *ui.Menu) {
		t.app.stylePopupMenu(m)
		m.Item(loc.GitOpenChanges()).OnClick(func() { t.activate(n) })
		m.Item(loc.CopyRelativePath()).OnClick(func() { ui.Current().WriteClipboard(filepath.FromSlash(ch.Path)) })
	})
}

func (t *gitTimeline) commitLine(n *timelineNode, el ui.Element) {
	c := n.commit
	tip := func() string {
		text := n.title() + "\n" + c.Author + " · " + c.Date.Local().Format("2006-01-02 15:04:05") + "\n" + c.Hash
		if len(c.Refs) > 0 {
			text += "\n" + strings.Join(c.Refs, " · ")
		}
		if len(c.Parents) > 1 {
			text += "\n" + loc.GitCompareParent(shortCommitHash(n.parent))
		}
		return text
	}
	el.Tooltip(tip).ContextMenu(func(m *ui.Menu) {
		t.app.stylePopupMenu(m)
		m.Item(loc.GitCopyCommitId()).OnClick(func() { ui.Current().WriteClipboard(c.Hash) })
		m.Item(loc.GitCopySubject()).OnClick(func() { ui.Current().WriteClipboard(c.Subject) })
		if len(c.Parents) > 1 {
			m.Separator()
			t.parentOptions(m, n)
		}
	})
	ui.Text(n.title).Style(single, s.When(c.Head, s.FontWeight(s.Semibold)))
	ui.Text(c.Author).Style(small, single, flex, s.Width(0))
	if len(c.Parents) > 1 {
		ui.ButtonBase().Label(loc.GitChooseParent()).Tooltip(loc.GitCompareParent(shortCommitHash(n.parent))).
			Style(action, s.Width(18), s.Height(19)).Menu(func(m *ui.Menu) {
				t.app.stylePopupMenu(m)
				t.parentOptions(m, n)
			}).
			Children(func() { icon(diffIcon, 14) })
	}
	if len(c.Refs) == 0 && !c.Head {
		return
	}
	ref := "HEAD"
	if len(c.Refs) > 0 {
		ref = c.Refs[0]
	}
	if g := t.statusPeek(); c.Head && g != nil && !g.Detached {
		ref = g.Branch
	}
	color := graphColors[n.graph.color]
	ui.Row().Style(fixedRow, s.Height(19), s.PaddingX(5), s.Radius(10), s.Gap(3), s.Background(color),
		s.TextColor(themed("#ffffff", "#171717"))).Children(func() {
		if c.Head {
			icon(headIcon, 13)
		}
		ui.Text(ref).Style(single, s.MaxWidth(func() float32 { return min(110, t.app.width.Get()*0.28) }), s.FontSize(12))
	})
	if c.HasRemote {
		ui.Row().Style(fixedRow, s.Height(18), s.PaddingX(3), s.Radius(10), s.Background(themed("#683797", "#7447ad")),
			s.TextColor(s.Hex("#ffffff"))).Children(func() {
			icon(remoteIcon, 13)
		})
	} else if len(c.Refs) > 1 {
		ui.Textf("+%d", len(c.Refs)-1).Style(small, s.NoShrink(true))
	}
}

func (t *gitTimeline) parentOptions(m *ui.Menu, n *timelineNode) {
	for i, hash := range n.commit.Parents {
		m.Item(loc.GitParent(i+1, shortCommitHash(hash))).Checked(hash == n.parent).
			OnClick(func() { t.compareParent(n, hash) })
	}
}
