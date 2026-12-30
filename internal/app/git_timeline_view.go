package app

import (
	"context"
	"path/filepath"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"mte/internal/gitview"
	"mte/internal/loc"
)

const (
	timelineHoverDelay          = 400 * time.Millisecond
	timelineHoverPrefetchDelay  = 120 * time.Millisecond
	timelineHoverSwitchDelay    = 60 * time.Millisecond
	timelineHoverFollowDelay    = 160 * time.Millisecond
	timelineHoverCloseDelay     = 200 * time.Millisecond
	timelineHoverMinSideRoom    = 300
	timelineHoverArrowHalf      = 6
	timelineHoverArrowDepth     = 6
	timelineSplitMinWidth       = 600
	timelineEditorSplitMinWidth = 540
	timelineDetailDefaultWidth  = 340
)

func shouldUseTimelineSplitLayout(zone dockZone, width float32) bool {
	if zone == dockEditor {
		return width >= timelineEditorSplitMinWidth
	}
	return width >= timelineSplitMinWidth
}

// chooseTimelineHoverPlacement picks the hover card side from the timeline's
// dock zone and available horizontal room so sidebars open toward the editor
// without covering neighboring commits, while bottom or full-width views open
// above the hovered row aligned to the pointer's horizontal position. Offset
// is 0 because renderCommitHoverCardPanel keeps the pointer caret inside the
// panel's 6 DIP transparent padding, leaving no hover dead-zone between the
// row and the card.
func chooseTimelineHoverPlacement(zone dockZone, winW float32, treeRect ui.Rect, leftSidebarW, rightSidebarW float32) ui.Placement {
	top := ui.Placement{Side: ui.SideTop, Align: s.Center, Offset: 0}
	right := ui.Placement{Side: ui.SideRight, Align: s.Center, Offset: 0}
	left := ui.Placement{Side: ui.SideLeft, Align: s.Center, Offset: 0}
	if zone == dockBottom {
		return top
	}
	var leftRoom, rightRoom float32
	if treeRect.W > 0 {
		leftRoom = treeRect.X
		rightRoom = winW - (treeRect.X + treeRect.W)
	} else {
		switch {
		case isSidebarDock(zone):
			const activityBarW = 48
			if leftSidebarW > 0 && winW > activityBarW+leftSidebarW {
				leftRoom = activityBarW
				rightRoom = winW - (activityBarW + leftSidebarW)
			}
		case zone == dockRight:
			if rightSidebarW > 0 && winW > rightSidebarW {
				leftRoom = winW - rightSidebarW
			}
		}
	}
	minRoom := float32(timelineHoverMinSideRoom)
	if zone == dockEditor {
		minRoom = 340
	}
	switch {
	case zone == dockRight:
		if leftRoom >= minRoom {
			return left
		}
		if rightRoom >= minRoom {
			return right
		}
		return top
	default:
		if rightRoom >= minRoom {
			return right
		}
		if leftRoom >= minRoom {
			return left
		}
		return top
	}
}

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
	hdr := ui.Row().Group().Style(fixedRow, s.Height(26), s.PaddingRight(8), s.Gap(1), a.themeStyle(tpDockHeaderHover)).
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
	ui.Show(a.scm.hideTimeline, func() {
		ui.Show(func() bool { return !fold.Get() }, func() { a.gitChanges(shown) }, func() { ui.Box().Style(flex) })
		t.headerIn(els)
	}, func() {
		ui.Show(fold, func() {
			t.headerIn(els)
			t.list()
		}, func() {
			split := ui.SplitVertical(a.dock.gitTimelineHeight, func() { a.gitChanges(shown) }, func() {
				t.headerIn(els)
				t.list()
			}).Second().Reset(defaultGitTimelineHeight).Limits(ui.SplitLimits{FirstMin: 86, SecondMin: 86})
			split.Style(fill)
		})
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
	hdr := ui.Row().Style(fixedRow, s.Height(26), s.PaddingRight(8), s.Gap(1), a.bg(tpPanelBG),
		a.themeStyle(tpDockHeaderHover)).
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
	t.app.notifyInfo("Git", loc.GitNoBranchCommits())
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
			if !t.peekSplit() && t.expanded.PeekHas(n.key) && visit(ui.Untrack(n.children)) {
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
	wrap := ui.Column().Style(fill, s.Height(0), s.Overflow(s.Clip))
	wrapSize := wrap.Size()
	splitMode := ui.NewMemo(func() bool {
		w := wrapSize.Get().Width
		zone := dockSource
		if t.app.dock != nil {
			zone = t.app.dock.zoneOf(viewGitTimeline)
		}
		return shouldUseTimelineSplitLayout(zone, w)
	})
	activeCommit := ui.NewMemo(func() *timelineNode {
		rows := t.rows.Get()
		sel := t.selected.Get()
		if i := strings.IndexByte(sel, '/'); i >= 0 {
			sel = sel[:i]
		}
		var first *timelineNode
		for _, row := range rows {
			if row.kind != commitRow {
				continue
			}
			if first == nil {
				first = row
			}
			if sel != "" && row.key == sel {
				return row
			}
		}
		return first
	})
	t.splitMode = splitMode
	t.activeCommit = activeCommit
	t.watch()
	ui.Watch(splitMode.Get, func(split, _ bool) {
		if split {
			t.closeHover()
		}
	})

	detailWidth := ui.NewSignal[float32](timelineDetailDefaultWidth)
	if t.app.dock != nil && t.app.dock.timelineDetailWidth != nil {
		detailWidth = t.app.dock.timelineDetailWidth
	}

	leftPane := func() {
		col := ui.Column().Style(fill, s.Height(s.Fill), t.app.bg(tpPanelBG), s.Overflow(s.Clip))
		t.listSize = col.Size()
		col.Children(func() {
			ui.Text(func() string {
				if message := t.message.Get(); message != nil {
					return message()
				}
				return ""
			}).Style(small, s.Padding(9, 12)).Hidden(func() bool { return t.message.Get() == nil })
			children := func(n *timelineNode) []*timelineNode {
				if n.kind == commitRow && splitMode.Get() {
					return nil
				}
				return n.children()
			}
			// TreeBase omits Tree's scroll clipping. Keep overscan rows below the toolbar.
			tree := ui.TreeBase(t.rows, func(n *timelineNode) string { return n.key }, children, t.row).
				RowHeight(26).Select(t.selected).Expanded(t.expanded).RowLabel((*timelineNode).title).
				RowStyle(s.Of(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(4), s.Padding(0, 11, 0, 5), s.Radius(0))).
				Label(loc.GitHistoryGraph()).Style(fill, s.Padding(0), s.Overflow(s.Scroll))
			tree.SelectionColor(s.Transparent).SelectionTextColor(ink)
			t.tree = tree
			winSize := ui.Current().Size()
			t.hoverPlace = ui.NewMemo(func() ui.Placement {
				winW := winSize.Get().Width
				zone := dockSource
				var rightW float32
				if t.app.dock != nil {
					zone = t.app.dock.zoneOf(viewGitTimeline)
					if t.app.dock.rightWidth != nil {
						rightW = t.app.dock.rightWidth.Get()
					}
				}
				return chooseTimelineHoverPlacement(zone, winW, tree.Bounds(), t.app.width.Get(), rightW)
			})
			tree.NearEnd(historyNearEnd).EndReached(func(int) { t.loadMore() })
			tree.OnActivate(t.activate)
			ui.OnCleanup(t.closeHover)
			ui.Watch(t.hoverPlace.Get, func(place, _ ui.Placement) {
				cur := t.hovered.Peek()
				if cur.node != nil && cur.el.Valid() && cur.place != place {
					cur.place = place
					t.hovered.Set(cur)
				}
			})
			ui.DynamicOn(t.hovered.Get, func(hc timelineHoverTarget) {
				if hc.node == nil || !hc.el.Valid() {
					return
				}
				if hc.place.Side == ui.SideTop || hc.place.Side == ui.SideBottom {
					rb := hc.el.Bounds()
					if rb.W > 0 && rb.H > 0 {
						anchorX := rb.X + rb.W/2
						if hc.hasPointer {
							anchorX = hc.pointerX
						}
						if rb.W > 40 {
							anchorX = max(rb.X+20, min(rb.X+rb.W-20, anchorX))
						}
						var anchor ui.Element
						ui.Overlay(func() {
							anchor = ui.Box().Style(
								s.Position(s.Absolute),
								s.Left(anchorX), s.Top(rb.Y),
								s.Width(1), s.Height(rb.H),
							).PassThrough(true)
						})
						place := hc.place
						place.Align = s.Center
						ui.AttachTo(anchor, place, func(panel ui.Element) {
							panel.AccessHidden(true).OnHover(t.onHoverCard)
							ui.Shortcut(0, ui.KeyEscape, t.closeHover)
							t.renderCommitHoverCard(hc.node, anchor, panel)
						})
						return
					}
				}
				ui.AttachTo(hc.el, hc.place, func(panel ui.Element) {
					panel.AccessHidden(true).OnHover(t.onHoverCard)
					ui.Shortcut(0, ui.KeyEscape, t.closeHover)
					t.renderCommitHoverCard(hc.node, hc.el, panel)
				})
			})
			ui.Watch(t.app.current, func(d, _ *document) {
				if d != nil && d.commit != nil && d.path == filepath.Join(t.root, d.change.Path) {
					if t.peekSplit() {
						t.selected.Set(d.commit.Hash)
						t.detailSelectedFile.Set(d.commit.Hash + "/" + d.change.Path)
					} else {
						t.selected.Set(d.commit.Hash + "/" + d.change.Path)
					}
				}
			})
		})
	}

	rightPane := func() {
		ui.Column().Style(fill, s.Height(s.Fill), t.app.bg(tpPanelBG), s.Overflow(s.Clip)).Children(func() {
			ui.Show(splitMode.Get, func() {
				t.renderDetailPane(wrapSize)
			})
		})
	}

	wrap.Children(func() {
		ui.Split(detailWidth, leftPane, rightPane).Second().
			Collapsed(func() bool { return !splitMode.Get() }).
			Reset(timelineDetailDefaultWidth).Gap(1).
			LimitsFunc(func(room float32) ui.SplitLimits {
				if room <= 0 {
					return ui.SplitLimits{FirstMin: 240, SecondMin: 220}
				}
				return ui.SplitLimits{
					FirstMin:  min(280, room*0.48),
					SecondMin: min(240, room*0.32),
					SecondMax: max(220, room*0.58),
				}
			}).
			Style(fill, s.Height(s.Fill), t.app.bg(tpLine))
	})
}

func (t *gitTimeline) currentHoverPlacement() ui.Placement {
	if t.hoverPlace != nil {
		return t.hoverPlace.Peek()
	}
	return ui.Placement{Side: ui.SideTop, Align: s.Center, Offset: 0}
}

func (t *gitTimeline) onPointerCommitRow(n *timelineNode, el ui.Element, windowX float32) {
	t.hoverPointerX = windowX
	t.hoverPointerValid = true
	cur := t.hovered.Peek()
	if cur.node != n || (cur.place.Side != ui.SideTop && cur.place.Side != ui.SideBottom) {
		return
	}
	// Keep the card steady while the pointer moves within the card's horizontal
	// reach so the user can move up into it; re-anchor once the pointer moves
	// well past the current anchor along a wide bottom-panel row.
	dx := windowX - cur.pointerX
	if dx < 0 {
		dx = -dx
	}
	if cur.hasPointer && dx < 160 {
		if t.hoverFollowStop != nil {
			t.hoverFollowStop()
			t.hoverFollowStop = nil
		}
		return
	}
	if t.hoverFollowStop != nil {
		t.hoverFollowStop()
		t.hoverFollowStop = nil
	}
	c := ui.Current()
	t.hoverFollowStop = c.After(timelineHoverFollowDelay, func() {
		t.hoverFollowStop = nil
		if t.hoverRowNode != n || !el.Valid() || t.hoverInCard {
			return
		}
		latest := t.hovered.Peek()
		if latest.node != n {
			return
		}
		latest.pointerX = t.hoverPointerX
		latest.hasPointer = t.hoverPointerValid
		t.hovered.Set(latest)
	})
}

func (t *gitTimeline) onHoverCommitRow(n *timelineNode, el ui.Element, in bool) {
	if in && t.peekSplit() {
		return
	}
	c := ui.Current()
	if in {
		if t.hoverCloseStop != nil {
			t.hoverCloseStop()
			t.hoverCloseStop = nil
		}
		if t.hoverPrefetchStop != nil {
			t.hoverPrefetchStop()
			t.hoverPrefetchStop = nil
		}
		if t.hoverOpenStop != nil {
			t.hoverOpenStop()
			t.hoverOpenStop = nil
		}
		if t.hoverFollowStop != nil {
			t.hoverFollowStop()
			t.hoverFollowStop = nil
		}
		t.hoverRowNode = n
		t.hoverRowEl = el
		if t.hovered.Peek().node == n {
			return
		}
		warm := t.hovered.Peek().node != nil
		delay := timelineHoverDelay
		if warm {
			delay = timelineHoverSwitchDelay
		} else {
			// Debounce on-demand prefetch so sweeping the pointer across rows
			// spawns zero git processes while resting on a row loads before open.
			t.hoverPrefetchStop = c.After(timelineHoverPrefetchDelay, func() {
				t.hoverPrefetchStop = nil
				if t.hoverRowNode != n || !el.Valid() {
					return
				}
				t.app.prefetchCommitHoverData(t.root, n.commit.Hash, n.parent)
			})
		}
		t.hoverOpenStop = c.After(delay, func() {
			t.hoverOpenStop = nil
			if t.hoverRowNode != n || !el.Valid() {
				return
			}
			t.hovered.Set(timelineHoverTarget{
				node:       n,
				el:         el,
				place:      t.currentHoverPlacement(),
				pointerX:   t.hoverPointerX,
				hasPointer: t.hoverPointerValid,
			})
		})
		return
	}
	if t.hoverRowNode == n {
		t.hoverRowNode = nil
		t.hoverRowEl = ui.Element{}
		if t.hoverPrefetchStop != nil {
			t.hoverPrefetchStop()
			t.hoverPrefetchStop = nil
		}
		if t.hoverOpenStop != nil {
			t.hoverOpenStop()
			t.hoverOpenStop = nil
		}
		if t.hoverFollowStop != nil {
			t.hoverFollowStop()
			t.hoverFollowStop = nil
		}
		if t.hovered.Peek().node != nil && !t.hoverInCard {
			t.scheduleHoverClose(c)
		}
	}
}

func (t *gitTimeline) onHoverCard(in bool) {
	t.hoverInCard = in
	if in {
		if t.hoverCloseStop != nil {
			t.hoverCloseStop()
			t.hoverCloseStop = nil
		}
		return
	}
	if t.hoverRowNode == nil && t.hovered.Peek().node != nil {
		t.scheduleHoverClose(ui.Current())
	}
}

func (t *gitTimeline) scheduleHoverClose(c *ui.Context) {
	if t.hoverCloseStop != nil {
		t.hoverCloseStop()
		t.hoverCloseStop = nil
	}
	t.hoverCloseStop = c.After(timelineHoverCloseDelay, func() {
		t.hoverCloseStop = nil
		if t.hoverInCard || t.hoverRowNode != nil {
			return
		}
		t.hovered.Set(timelineHoverTarget{})
	})
}

func (t *gitTimeline) activate(n *timelineNode) {
	t.closeHover()
	if t.root != t.app.gitRoot() {
		return
	}
	switch n.kind {
	case commitRow:
		if t.peekSplit() {
			t.selected.Set(n.key)
			return
		}
		t.expanded.Toggle(n.key)
		if t.expanded.PeekHas(n.key) {
			// Keep the commit in view with space for the first files beneath it.
			if i := t.index(n.key); i >= 0 {
				_, last := t.tree.Visible()
				if i+3 >= last {
					t.tree.ScrollTo(i, s.Start)
				}
			}
		}
	case folderRow:
		t.expanded.Toggle(n.key)
	case fileRow:
		t.app.openCommitDiff(n.commit, n.parent, n.change)
	}
}

func (t *gitTimeline) row(n *timelineNode, r ui.TreeRow) {
	selected := func() bool {
		return r.Selected() || (t.isSplit() && n.kind == commitRow && t.selected.Get() == "" && t.activeCommit != nil && t.activeCommit.Get() == n)
	}
	el := r.Element().Style(t.app.treeRowStyle(selected)).OnClick(func() { t.activate(n) })
	if n.notice != nil || n.kind == commitRow && n.label == "" {
		// RowLabel runs at placement. Keep accessible text in sync in place.
		el.Label(n.title)
	}
	n.graph.draw(t.app, n.kind != commitRow)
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
	guide := ui.Box().Style(s.Width(indent), s.Height(26), s.NoShrink(true)).Draw(func(p *ui.Painter, b ui.Rect) {
		col := t.app.palette().line
		for x := b.X + 10; x < b.X+indent; x += 12 {
			p.Line(x, b.Y, x, b.Y+b.H, 1, col)
		}
	})
	ui.Watch(t.app.theme.sig.Get, func(_, prev *themePalette) {
		if prev != nil {
			guide.Repaint()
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
	color := tpAmber
	switch ch.Status {
	case "A":
		color = tpGreen
	case "D":
		color = tpRed
	case "R", "C":
		color = tpLink
	}
	ui.Text(ch.Status).Style(s.NoShrink(true), t.app.fg(color), s.FontWeight(s.Semibold))
	el.ContextMenu(func(m *ui.Menu) {
		t.app.stylePopupMenu(m)
		m.Item(loc.GitOpenChanges()).OnClick(func() { t.activate(n) })
		m.Item(loc.CopyRelativePath()).OnClick(func() { ui.Current().WriteClipboard(filepath.FromSlash(ch.Path)) })
	})
}

func (t *gitTimeline) commitLine(n *timelineNode, el ui.Element) {
	c := n.commit
	el.OnHover(func(in bool) {
		t.onHoverCommitRow(n, el, in)
	}).OnPointerMove(func(x, _ float32) {
		t.onPointerCommitRow(n, el, el.Bounds().X+x)
	})
	ui.OnCleanup(func() {
		if t.hoverRowNode == n {
			t.hoverRowNode = nil
			t.hoverRowEl = ui.Element{}
			if t.hoverPrefetchStop != nil {
				t.hoverPrefetchStop()
				t.hoverPrefetchStop = nil
			}
			if t.hoverOpenStop != nil {
				t.hoverOpenStop()
				t.hoverOpenStop = nil
			}
		}
		if t.hovered.Peek().node == n {
			t.closeHover()
		}
	})
	el.ContextMenu(func(m *ui.Menu) {
		t.closeHover()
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
				t.closeHover()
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
	colorIdx := n.graph.color
	ui.Row().Style(fixedRow, s.Height(19), s.PaddingX(5), s.Radius(10), s.Gap(3),
		t.app.bg(func(p *themePalette) s.Color { return p.gitGraph[colorIdx%len(p.gitGraph)] }),
		s.TextColor(s.Palette.AccentText)).Children(func() {
		if c.Head {
			icon(headIcon, 13)
		}
		ui.Text(ref).Style(single, s.MaxWidth(func() float32 {
			w := float32(0)
			if t.listSize != nil {
				w = t.listSize.Get().Width
			}
			if w <= 0 {
				w = t.app.width.Get()
			}
			return min(280, w*0.28)
		}), s.FontSize(12))
	})
	if c.HasRemote {
		ui.Row().Style(fixedRow, s.Height(18), s.PaddingX(3), s.Radius(10), t.app.bg(tpPurple),
			s.TextColor(s.Palette.AccentText)).Children(func() {
			icon(remoteIcon, 13)
		})
	} else if len(c.Refs) > 1 {
		ui.Textf("+%d", len(c.Refs)-1).Style(small, s.NoShrink(true))
	}
}

func formatCommitHoverTime(date, now time.Time) string {
	if date.IsZero() {
		return ""
	}
	ago := formatRelativeTime(date, now)
	abs := date.Local().Format(loc.GitCommitDateLayout())
	if ago == "" {
		return abs
	}
	return ago + " (" + abs + ")"
}

type commitHoverCardSpec struct {
	hash          string
	author        string
	date          time.Time
	title         func() string
	refs          []string
	compareParent string
	detail        *ui.Signal[timelineCommitDetail]
	remote        *ui.Signal[gitview.RemoteCommitLink]
	closeCard     func()
	viewCommit    func()
	openSettings  func()
}

func (a *app) prefetchCommitHoverData(root, hash, parent string) {
	if root == "" {
		return
	}
	detailKey := commitDetailKey{root: root, hash: hash, parent: parent}
	needDetails := hash != "" && !a.commitCards.detail(detailKey).loaded && !a.commitCards.detailInFly[detailKey]
	_, hasRemotes := a.commitCards.remotesFor(root)
	needRemotes := !hasRemotes && !a.commitCards.remoteInFly[root]
	if !needDetails && !needRemotes {
		return
	}
	if needDetails {
		if a.commitCards.detailInFly == nil {
			a.commitCards.detailInFly = make(map[commitDetailKey]bool)
		}
		a.commitCards.detailInFly[detailKey] = true
	}
	if needRemotes {
		if a.commitCards.remoteInFly == nil {
			a.commitCards.remoteInFly = make(map[string]bool)
		}
		a.commitCards.remoteInFly[root] = true
	}
	scope := context.Background()
	if root != a.root.Peek() {
		scope = gitview.AtRoot(scope)
	}
	ctx := a.gitContext(scope)
	uiCtx := ui.Current()
	go func() {
		var (
			details   gitview.CommitDetails
			detailErr error
			remotes   []gitview.Remote
			remoteErr error
		)
		if needDetails {
			details, detailErr = gitview.ReadCommitDetails(ctx, root, hash, parent)
		}
		if needRemotes {
			remotes, remoteErr = gitview.Remotes(ctx, root)
		}
		uiCtx.Post(func() {
			if needDetails {
				a.commitCards.finishDetail(detailKey, timelineCommitDetail{
					loaded:  true,
					ok:      detailErr == nil,
					details: details,
				})
			}
			if needRemotes {
				a.commitCards.finishRemotes(root, remotes, remoteErr == nil)
			}
		})
	}()
}

func (a *app) loadCommitHoverData(root, hash, parent string, refs []string) (*ui.Signal[timelineCommitDetail], *ui.Signal[gitview.RemoteCommitLink]) {
	a.prefetchCommitHoverData(root, hash, parent)
	detailKey := commitDetailKey{root: root, hash: hash, parent: parent}
	detailSig := ui.NewSignal(a.commitCards.detail(detailKey))
	var initialRemote gitview.RemoteCommitLink
	hasRemotes := false
	if root != "" && hash != "" {
		if remotes, ok := a.commitCards.remotesFor(root); ok {
			hasRemotes = true
			initialRemote = gitview.ResolveRemoteCommitLink(remotes, refs, hash)
		}
	}
	remoteSig := ui.NewSignal(initialRemote)
	needDetails := !detailSig.Peek().loaded && root != "" && hash != ""
	needRemotes := !hasRemotes && root != "" && hash != ""
	if needDetails || needRemotes {
		alive := true
		ui.OnCleanup(func() { alive = false })
		if needDetails {
			a.commitCards.addDetailWaiter(detailKey, func(res timelineCommitDetail) {
				if alive {
					detailSig.Set(res)
				}
			})
		}
		if needRemotes {
			a.commitCards.addRemoteWaiter(root, func(remotes []gitview.Remote) {
				if alive {
					remoteSig.Set(gitview.ResolveRemoteCommitLink(remotes, refs, hash))
				}
			})
		}
	}
	return detailSig, remoteSig
}

func renderCommitHoverCardPanel(panel, trigger ui.Element, body func()) {
	const pad = float32(timelineHoverArrowDepth)
	panel.Style(s.Padding(pad), s.Gap(0))
	ui.Box().Style(
		s.Padding(0), s.Gap(0),
		s.Background(s.Palette.Inverse),
		s.BorderWidth(1), s.BorderColor(s.Palette.Border),
		s.Radius(6), s.Overflow(s.Clip),
		s.Shadow(s.BoxShadow{Y: 4, Blur: 14, Color: s.RGBA(0, 0, 0, 0.3)}),
	).Children(body)
	if trigger.Valid() {
		ui.Box().Style(s.Position(s.Absolute), s.Top(0), s.Left(0), s.Width(s.Fill), s.Height(s.Fill)).
			PassThrough(true).
			Draw(func(p *ui.Painter, b ui.Rect) {
				card := ui.Rect{X: b.X + pad, Y: b.Y + pad, W: b.W - 2*pad, H: b.H - 2*pad}
				drawCommitHoverArrow(p, card, trigger.Bounds(), panel.AttachedPlacement().Side)
			})
	}
}

func drawCommitHoverArrow(p *ui.Painter, card, trigger ui.Rect, side ui.Side) {
	if card.W <= 0 || card.H <= 0 {
		return
	}
	const (
		half  = float32(timelineHoverArrowHalf)
		depth = float32(timelineHoverArrowDepth)
		pad   = float32(14)
	)
	var fill, border ui.Path
	border.Cap(ui.RoundCap).Join(ui.MiterJoin)
	switch side {
	case ui.SideRight:
		cy := card.Y + card.H/2
		if trigger.H > 0 {
			cy = trigger.Y + trigger.H/2
		}
		if card.H > 2*pad {
			cy = max(card.Y+pad, min(card.Y+card.H-pad, cy))
		}
		fill.MoveTo(card.X+1.5, cy-half).LineTo(card.X-depth, cy).LineTo(card.X+1.5, cy+half).Close()
		border.MoveTo(card.X+0.5, cy-half).LineTo(card.X-depth, cy).LineTo(card.X+0.5, cy+half)
	case ui.SideLeft:
		cy := card.Y + card.H/2
		if trigger.H > 0 {
			cy = trigger.Y + trigger.H/2
		}
		if card.H > 2*pad {
			cy = max(card.Y+pad, min(card.Y+card.H-pad, cy))
		}
		right := card.X + card.W
		fill.MoveTo(right-1.5, cy-half).LineTo(right+depth, cy).LineTo(right-1.5, cy+half).Close()
		border.MoveTo(right-0.5, cy-half).LineTo(right+depth, cy).LineTo(right-0.5, cy+half)
	case ui.SideTop:
		cx := card.X + card.W/2
		if trigger.W > 0 {
			cx = trigger.X + trigger.W/2
		}
		if card.W > 2*pad {
			cx = max(card.X+pad, min(card.X+card.W-pad, cx))
		}
		bottom := card.Y + card.H
		fill.MoveTo(cx-half, bottom-1.5).LineTo(cx, bottom+depth).LineTo(cx+half, bottom-1.5).Close()
		border.MoveTo(cx-half, bottom-0.5).LineTo(cx, bottom+depth).LineTo(cx+half, bottom-0.5)
	case ui.SideBottom:
		cx := card.X + card.W/2
		if trigger.W > 0 {
			cx = trigger.X + trigger.W/2
		}
		if card.W > 2*pad {
			cx = max(card.X+pad, min(card.X+card.W-pad, cx))
		}
		fill.MoveTo(cx-half, card.Y+1.5).LineTo(cx, card.Y-depth).LineTo(cx+half, card.Y+1.5).Close()
		border.MoveTo(cx-half, card.Y+0.5).LineTo(cx, card.Y-depth).LineTo(cx+half, card.Y+0.5)
	default:
		return
	}
	p.FillPath(&fill, s.Palette.Inverse)
	p.StrokePath(&border, 1, s.Palette.Border)
}

func (a *app) renderCommitHoverCardBody(spec commitHoverCardSpec) {
	now := time.Now()
	ui.Column().Style(s.Width(s.Fill), s.MinWidth(260), s.MaxWidth(520)).Children(func() {
		// Section 1: author, relative + formatted timestamp, commit subject, optional body/refs.
		ui.Column().Style(s.Width(s.Fill), s.Padding(10, 12), s.Gap(7)).Children(func() {
			author := strings.TrimSpace(spec.author)
			when := formatCommitHoverTime(spec.date, now)
			if author != "" || when != "" {
				ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Wrap(true), s.Gap(5)).Children(func() {
					if author != "" {
						ui.Row().Style(fixedRow, s.Gap(5)).Children(func() {
							icon(accountIcon, 14).Style(s.TextColor(ink))
							ui.Row().Style(fixedRow, s.Gap(0)).Children(func() {
								ui.Text(author).Style(single, s.FontSize(12.5), a.fg(tpLink))
								if when != "" {
									ui.Text(",").Style(single, s.FontSize(12.5), s.TextColor(ink))
								}
							})
						})
					}
					if when != "" {
						ui.Row().Style(fixedRow, s.Gap(4), s.When(author != "", s.MarginLeft(2))).Children(func() {
							icon(searchHistoryIcon, 13.5).Style(s.TextColor(ink))
							ui.Text(when).Style(single, s.FontSize(12.5), s.TextColor(ink))
						})
					}
				})
			}
			ui.Text(spec.title).Selectable().Style(s.Width(s.Fill), s.FontSize(13), s.LineHeight(1.4), s.TextColor(ink))
			ui.Show(func() bool {
				d := spec.detail.Get()
				return d.ok && d.details.Body != ""
			}, func() {
				ui.ScrollView().Style(s.Width(s.Fill), s.MaxHeight(140)).Children(func() {
					ui.Text(func() string { return spec.detail.Get().details.Body }).Selectable().
						Style(s.Width(s.Fill), s.FontSize(12), s.LineHeight(1.4), s.TextColor(muted))
				})
			})
			if len(spec.refs) > 0 {
				ui.Row().Style(s.Width(s.Fill), s.Wrap(true), s.Gap(4), s.PaddingTop(1)).Children(func() {
					for _, ref := range spec.refs {
						ui.Row().Style(fixedRow, s.Height(18), s.PaddingX(6), s.Radius(9),
							s.Background(s.Palette.Surface), s.BorderWidth(1), s.BorderColor(s.Palette.Border)).Children(func() {
							ui.Text(ref).Style(single, s.FontSize(11), s.TextColor(ink))
						})
					}
				})
			}
			if spec.compareParent != "" {
				ui.Text(func() string { return loc.GitCompareParent(shortCommitHash(spec.compareParent)) }).
					Style(single, s.FontSize(11.5), s.TextColor(muted))
			}
		})

		// Section 2: diff summary (files changed, insertions(+), deletions(-)).
		ui.Show(func() bool {
			d := spec.detail.Get()
			return d.ok && d.details.Files > 0
		}, func() {
			ui.Box().Style(s.Width(s.Fill), s.Height(1), s.Background(s.Palette.Border))
			ui.Box().Style(s.Width(s.Fill), s.Padding(8, 12)).Children(func() {
				ui.DynamicOn(spec.detail.Get, func(d timelineCommitDetail) {
					if !d.ok || d.details.Files <= 0 {
						return
					}
					ui.RichText(func() {
						ui.Text(loc.GitCommitChangedFiles(d.details.Files)).Style(s.TextColor(ink))
						if d.details.Insertions > 0 {
							ui.Text(", ").Style(s.TextColor(ink))
							ui.Text(loc.GitCommitInsertions(d.details.Insertions)).Style(s.TextColor(green))
						}
						if d.details.Deletions > 0 {
							ui.Text(", ").Style(s.TextColor(ink))
							ui.Text(loc.GitCommitDeletions(d.details.Deletions)).Style(s.TextColor(red))
						}
					}).Style(s.Width(s.Fill), s.FontSize(12.5), s.LineHeight(1.35))
				})
			})
		})

		// Section 3: commit hash copy button + optional remote link + optional actions.
		ui.Box().Style(s.Width(s.Fill), s.Height(1), s.Background(s.Palette.Border))
		ui.Row().Style(fixedRow, s.Width(s.Fill), s.Wrap(true), s.Gap(6), s.Padding(6, 9)).Children(func() {
			copied := ui.NewSignal(false)
			var cancelCopied func()
			ui.OnCleanup(func() {
				if cancelCopied != nil {
					cancelCopied()
				}
			})
			ui.ButtonBase().KeepFocus().Label(loc.GitCopyCommitId()).
				Style(fixedRow, s.Gap(5), s.Height(24), s.PaddingX(3), s.Radius(4),
					a.fg(tpLink), s.Cursor(s.CursorPointer),
					s.Hover(s.Background(s.Palette.SurfaceHover)),
					s.Pressed(s.Background(s.Palette.SurfacePressed))).
				OnClick(func() {
					cur := ui.Current()
					cur.WriteClipboard(spec.hash)
					copied.Set(true)
					if cancelCopied != nil {
						cancelCopied()
					}
					cancelCopied = cur.After(1500*time.Millisecond, func() {
						copied.Set(false)
					})
				}).Children(func() {
				icon(gitCommitIcon, 14).Style(a.fg(tpLink))
				ui.Text(shortCommitHash(spec.hash)).Style(single, s.FontSize(12.5), a.fg(tpLink))
				ui.Show(copied, func() {
					icon(hoverCheckIcon, 13).Style(s.TextColor(green))
				}, func() {
					icon(hoverCopyIcon, 13).Style(a.fg(tpLink))
				})
			})

			ui.Show(func() bool { return spec.remote.Get().URL != "" }, func() {
				ui.Box().Style(s.Width(1), s.Height(13), s.NoShrink(true), s.Background(s.Palette.Border))
				ui.ButtonBase().KeepFocus().
					Label(func() string { return loc.GitOpenOnRemote(spec.remote.Get().Provider) }).
					Style(fixedRow, s.Gap(5), s.Height(24), s.PaddingX(4), s.Radius(4),
						a.fg(tpLink), s.Cursor(s.CursorPointer),
						s.Hover(s.Background(s.Palette.SurfaceHover)),
						s.Pressed(s.Background(s.Palette.SurfacePressed))).
					OnClick(func() {
						url := spec.remote.Peek().URL
						if spec.closeCard != nil {
							spec.closeCard()
						}
						if url != "" && ui.SafeToOpen(url) {
							ui.Current().OpenURL(url)
						}
					}).Children(func() {
					ui.Show(func() bool { return spec.remote.Get().Provider == "GitHub" }, func() {
						icon(githubIcon, 14).Style(a.fg(tpLink))
					}, func() {
						icon(remoteIcon, 14).Style(a.fg(tpLink))
					})
					ui.Text(func() string { return loc.GitOpenOnRemote(spec.remote.Get().Provider) }).
						Style(single, s.FontSize(12.5), a.fg(tpLink))
				})
			})

			if spec.viewCommit != nil {
				ui.Box().Style(s.Width(1), s.Height(13), s.NoShrink(true), s.Background(s.Palette.Border))
				ui.ButtonBase().KeepFocus().Label(loc.GitBlameViewCommit()).
					Style(fixedRow, s.Gap(4), s.Height(24), s.PaddingX(4), s.Radius(4),
						a.fg(tpLink), s.Cursor(s.CursorPointer),
						s.Hover(s.Background(s.Palette.SurfaceHover)),
						s.Pressed(s.Background(s.Palette.SurfacePressed))).
					OnClick(func() {
						if spec.closeCard != nil {
							spec.closeCard()
						}
						spec.viewCommit()
					}).Children(func() {
					ui.Text(loc.GitBlameViewCommit()).Style(single, s.FontSize(12.5), a.fg(tpLink))
				})
			}

			if spec.openSettings != nil {
				ui.Box().Style(s.Width(1), s.Height(13), s.NoShrink(true), s.Background(s.Palette.Border))
				ui.ButtonBase().KeepFocus().Label(loc.Settings()).
					Style(fixedRow, s.Justify(s.Center), s.Width(24), s.Height(24), s.Radius(4),
						a.fg(tpLink), s.Cursor(s.CursorPointer),
						s.Hover(s.Background(s.Palette.SurfaceHover)),
						s.Pressed(s.Background(s.Palette.SurfacePressed))).
					OnClick(func() {
						if spec.closeCard != nil {
							spec.closeCard()
						}
						spec.openSettings()
					}).Children(func() {
					icon(manageIcon, 14).Style(a.fg(tpLink))
				})
			}
		})
	})
}

func (t *gitTimeline) renderCommitHoverCard(n *timelineNode, trigger, panel ui.Element) {
	c := n.commit
	detailSig, remoteSig := t.app.loadCommitHoverData(t.root, c.Hash, n.parent, c.Refs)
	compareParent := ""
	if len(c.Parents) > 1 {
		compareParent = n.parent
	}
	renderCommitHoverCardPanel(panel, trigger, func() {
		t.app.renderCommitHoverCardBody(commitHoverCardSpec{
			hash:          c.Hash,
			author:        c.Author,
			date:          c.Date,
			title:         n.title,
			refs:          c.Refs,
			compareParent: compareParent,
			detail:        detailSig,
			remote:        remoteSig,
			closeCard:     t.closeHover,
		})
	})
}

func (t *gitTimeline) parentOptions(m *ui.Menu, n *timelineNode) {
	for i, hash := range n.commit.Parents {
		m.Item(loc.GitParent(i+1, shortCommitHash(hash))).Checked(hash == n.parent).
			OnClick(func() { t.compareParent(n, hash) })
	}
}

func (t *gitTimeline) renderDetailPane(containerSize ui.Reader[ui.Size]) {
	a := t.app
	maxInfoHeight := func() float32 {
		h := containerSize.Get().Height
		if h > 0 {
			return max(96, min(280, h*0.48))
		}
		return 240
	}
	ui.DynamicOn(t.activeCommit.Get, func(n *timelineNode) {
		if n == nil {
			ui.Box().Style(fill, s.Height(s.Fill))
			return
		}
		c := n.commit
		detailSig, remoteSig := a.loadCommitHoverData(t.root, c.Hash, n.parent, c.Refs)
		now := time.Now()

		// Top section: commit metadata, subject, optional body, refs, and quick actions.
		ui.ScrollView().Style(s.Width(s.Fill), s.MaxHeight(maxInfoHeight), s.NoShrink(true)).Children(func() {
			ui.Column().Style(s.Width(s.Fill), s.Padding(12, 14), s.Gap(8)).Children(func() {
				author := strings.TrimSpace(c.Author)
				when := formatCommitHoverTime(c.Date, now)
				if author != "" || when != "" {
					ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Wrap(true), s.Gap(5)).Children(func() {
						if author != "" {
							ui.Row().Style(fixedRow, s.Gap(5)).Children(func() {
								icon(accountIcon, 14).Style(s.TextColor(ink))
								ui.Row().Style(fixedRow, s.Gap(0)).Children(func() {
									ui.Text(author).Style(single, s.FontSize(12.5), a.fg(tpLink))
									if when != "" {
										ui.Text(",").Style(single, s.FontSize(12.5), s.TextColor(ink))
									}
								})
							})
						}
						if when != "" {
							ui.Row().Style(fixedRow, s.Gap(4), s.When(author != "", s.MarginLeft(2))).Children(func() {
								icon(searchHistoryIcon, 13.5).Style(s.TextColor(ink))
								ui.Text(when).Style(single, s.FontSize(12.5), s.TextColor(ink))
							})
						}
					})
				}

				ui.Text(n.title).Selectable().Style(s.Width(s.Fill), s.FontSize(13.5), s.FontWeight(s.Semibold), s.LineHeight(1.4), s.TextColor(ink))

				ui.Show(func() bool {
					d := detailSig.Get()
					return d.ok && d.details.Body != ""
				}, func() {
					ui.Text(func() string { return detailSig.Get().details.Body }).Selectable().
						Style(s.Width(s.Fill), s.FontSize(12), s.LineHeight(1.45), s.TextColor(muted))
				})

				refs := c.Refs
				if len(refs) == 0 && c.Head {
					refs = []string{"HEAD"}
				}
				if len(refs) > 0 {
					ui.Row().Style(s.Width(s.Fill), s.Wrap(true), s.Gap(4)).Children(func() {
						for _, ref := range refs {
							ui.Row().Style(fixedRow, s.Height(18), s.PaddingX(6), s.Radius(9),
								s.Background(s.Palette.Surface), s.BorderWidth(1), s.BorderColor(s.Palette.Border)).Children(func() {
								ui.Text(ref).Style(single, s.FontSize(11), s.TextColor(ink))
							})
						}
					})
				}

				ui.Row().Style(fixedRow, s.Width(s.Fill), s.Wrap(true), s.Gap(6)).Children(func() {
					copied := ui.NewSignal(false)
					var cancelCopied func()
					ui.OnCleanup(func() {
						if cancelCopied != nil {
							cancelCopied()
						}
					})
					ui.ButtonBase().KeepFocus().Label(loc.GitCopyCommitId()).
						Style(fixedRow, s.Gap(5), s.Height(24), s.PaddingX(3), s.Radius(4),
							a.fg(tpLink), s.Cursor(s.CursorPointer),
							s.Hover(s.Background(s.Palette.SurfaceHover)),
							s.Pressed(s.Background(s.Palette.SurfacePressed))).
						OnClick(func() {
							cur := ui.Current()
							cur.WriteClipboard(c.Hash)
							copied.Set(true)
							if cancelCopied != nil {
								cancelCopied()
							}
							cancelCopied = cur.After(1500*time.Millisecond, func() {
								copied.Set(false)
							})
						}).Children(func() {
						icon(gitCommitIcon, 14).Style(a.fg(tpLink))
						ui.Text(shortCommitHash(c.Hash)).Style(single, s.FontSize(12.5), a.fg(tpLink))
						ui.Show(copied, func() {
							icon(hoverCheckIcon, 13).Style(s.TextColor(green))
						}, func() {
							icon(hoverCopyIcon, 13).Style(a.fg(tpLink))
						})
					})

					ui.Show(func() bool { return remoteSig.Get().URL != "" }, func() {
						ui.Box().Style(s.Width(1), s.Height(13), s.NoShrink(true), s.Background(s.Palette.Border))
						ui.ButtonBase().KeepFocus().
							Label(func() string { return loc.GitOpenOnRemote(remoteSig.Get().Provider) }).
							Style(fixedRow, s.Gap(5), s.Height(24), s.PaddingX(4), s.Radius(4),
								a.fg(tpLink), s.Cursor(s.CursorPointer),
								s.Hover(s.Background(s.Palette.SurfaceHover)),
								s.Pressed(s.Background(s.Palette.SurfacePressed))).
							OnClick(func() {
								if url := remoteSig.Peek().URL; url != "" && ui.SafeToOpen(url) {
									ui.Current().OpenURL(url)
								}
							}).Children(func() {
							ui.Show(func() bool { return remoteSig.Get().Provider == "GitHub" }, func() {
								icon(githubIcon, 14).Style(a.fg(tpLink))
							}, func() {
								icon(remoteIcon, 14).Style(a.fg(tpLink))
							})
							ui.Text(func() string { return loc.GitOpenOnRemote(remoteSig.Get().Provider) }).
								Style(single, s.FontSize(12.5), a.fg(tpLink))
						})
					})

					if len(c.Parents) > 1 {
						ui.Box().Style(s.Width(1), s.Height(13), s.NoShrink(true), s.Background(s.Palette.Border))
						ui.ButtonBase().KeepFocus().Label(loc.GitChooseParent()).
							Tooltip(loc.GitCompareParent(shortCommitHash(n.parent))).
							Style(fixedRow, s.Gap(4), s.Height(24), s.PaddingX(4), s.Radius(4),
								s.TextColor(muted), s.Cursor(s.CursorPointer),
								s.Hover(s.Background(s.Palette.SurfaceHover), s.TextColor(ink)),
								s.Pressed(s.Background(s.Palette.SurfacePressed))).
							Menu(func(m *ui.Menu) {
								a.stylePopupMenu(m)
								t.parentOptions(m, n)
							}).Children(func() {
							icon(diffIcon, 14)
							ui.Text(loc.GitCompareParent(shortCommitHash(n.parent))).Style(single, s.FontSize(12))
						})
					}
				})
			})
		})

		// Divider and changed-files section header with diff stats summary.
		ui.Box().Style(s.Width(s.Fill), s.Height(1), s.NoShrink(true), a.bg(tpLine))
		ui.Row().Style(fixedRow, s.Width(s.Fill), s.Height(28), s.PaddingX(14), s.Gap(6)).Children(func() {
			ui.DynamicOn(detailSig.Get, func(d timelineCommitDetail) {
				if d.ok && d.details.Files > 0 {
					ui.RichText(func() {
						ui.Text(loc.GitCommitChangedFiles(d.details.Files)).Style(s.TextColor(ink))
						if d.details.Insertions > 0 {
							ui.Text(", ").Style(s.TextColor(ink))
							ui.Text(loc.GitCommitInsertions(d.details.Insertions)).Style(s.TextColor(green))
						}
						if d.details.Deletions > 0 {
							ui.Text(", ").Style(s.TextColor(ink))
							ui.Text(loc.GitCommitDeletions(d.details.Deletions)).Style(s.TextColor(red))
						}
					}).Style(single, flex, s.FontSize(12))
					return
				}
				ui.Text(loc.GitChanges()).Style(small, single, s.FontWeight(s.Semibold))
			})
		})

		// Bottom section: changed files tree for the selected commit.
		fileTree := ui.TreeBase(n.files.Get, func(item *timelineNode) string { return item.key }, (*timelineNode).children, t.detailFileRow).
			RowHeight(24).Select(t.detailSelectedFile).Expanded(t.detailExpanded).RowLabel((*timelineNode).title).
			RowStyle(s.Of(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(4), s.Padding(0, 12, 0, 10), s.Radius(0))).
			Label(loc.GitChangesTree()).Style(fill, s.Height(0), s.Padding(0), s.Overflow(s.Scroll))
		fileTree.SelectionColor(s.Transparent).SelectionTextColor(ink)
		fileTree.OnActivate(t.activateDetailFile)
	})
}

func (t *gitTimeline) activateDetailFile(item *timelineNode) {
	if t.root != t.app.gitRoot() {
		return
	}
	switch item.kind {
	case folderRow:
		t.detailExpanded.Toggle(item.key)
	case fileRow:
		t.app.openCommitDiff(item.commit, item.parent, item.change)
	}
}

func (t *gitTimeline) detailFileRow(item *timelineNode, r ui.TreeRow) {
	el := r.Element().Style(t.app.treeRowStyle(r.Selected)).OnClick(func() { t.activateDetailFile(item) })
	if item.notice != nil {
		el.Label(item.title)
	}
	if item.kind == noteRow {
		ui.Text(item.title).Style(small, single, s.PaddingX(4)).Tooltip(item.title)
		return
	}
	ch := item.change
	tip := filepath.FromSlash(ch.Path)
	if ch.OldPath != "" {
		tip = filepath.FromSlash(ch.OldPath) + " → " + tip
	}
	el.Tooltip(tip)
	indent := float32(min(6, r.Depth()) * 12)
	if indent > 0 {
		guide := ui.Box().Style(s.Width(indent), s.Height(24), s.NoShrink(true)).Draw(func(p *ui.Painter, b ui.Rect) {
			col := t.app.palette().line
			for x := b.X + 7; x < b.X+indent; x += 12 {
				p.Line(x, b.Y, x, b.Y+b.H, 1, col)
			}
		})
		ui.Watch(t.app.theme.sig.Get, func(_, prev *themePalette) {
			if prev != nil {
				guide.Repaint()
			}
		})
	}
	if item.kind == folderRow {
		r.Arrow().Style(s.Width(14), s.Height(24), s.Justify(s.Center), s.NoShrink(true)).Children(func() {
			icon(downIcon, 14).Style(s.When(func() bool { return !r.Expanded() }, s.Rotate(-90)))
		})
		folderMark(ch.Path, r.Expanded)
		ui.Text(item.label).Style(single, flex)
		return
	}
	ui.Box().Style(s.Width(14), s.NoShrink(true))
	fileMark(ch.Path)
	ui.Text(item.label).Style(single, flex, s.Strikethrough(ch.Status == "D"))
	color := tpAmber
	switch ch.Status {
	case "A":
		color = tpGreen
	case "D":
		color = tpRed
	case "R", "C":
		color = tpLink
	}
	ui.Text(ch.Status).Style(s.NoShrink(true), t.app.fg(color), s.FontWeight(s.Semibold))
	el.ContextMenu(func(m *ui.Menu) {
		t.app.stylePopupMenu(m)
		m.Item(loc.GitOpenChanges()).OnClick(func() { t.activateDetailFile(item) })
		m.Item(loc.CopyRelativePath()).OnClick(func() { ui.Current().WriteClipboard(filepath.FromSlash(ch.Path)) })
	})
}
