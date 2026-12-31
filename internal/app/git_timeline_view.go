package app

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"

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

const (
	historyScopeAllID  = "scope/all"
	historyScopeAutoID = "scope/auto"
)

func historyRefDisplayName(fullRef string) string {
	switch {
	case strings.HasPrefix(fullRef, "refs/heads/"):
		return strings.TrimPrefix(fullRef, "refs/heads/")
	case strings.HasPrefix(fullRef, "refs/remotes/"):
		return strings.TrimPrefix(fullRef, "refs/remotes/")
	case strings.HasPrefix(fullRef, "refs/tags/"):
		return strings.TrimPrefix(fullRef, "refs/tags/")
	default:
		return fullRef
	}
}

func historyRefPickID(fullRef string) string {
	switch {
	case strings.HasPrefix(fullRef, "refs/heads/"):
		return "branch/" + strings.TrimPrefix(fullRef, "refs/heads/")
	case strings.HasPrefix(fullRef, "refs/remotes/"):
		return "remote/" + strings.TrimPrefix(fullRef, "refs/remotes/")
	case strings.HasPrefix(fullRef, "refs/tags/"):
		return "tag/" + strings.TrimPrefix(fullRef, "refs/tags/")
	default:
		return ""
	}
}

func historyScopeLabel(scope gitview.HistoryScope) string {
	switch scope.Mode {
	case gitview.HistoryAll:
		return loc.GitAll()
	case gitview.HistoryRefs:
		if len(scope.Refs) == 0 {
			return loc.GitAuto()
		}
		first := historyRefDisplayName(scope.Refs[0])
		if len(scope.Refs) == 1 {
			return first
		}
		return fmt.Sprintf("%s +%d", first, len(scope.Refs)-1)
	default:
		return loc.GitAuto()
	}
}

func historyScopeTooltip(scope gitview.HistoryScope) string {
	switch scope.Mode {
	case gitview.HistoryAll:
		return loc.GitHistoryScope() + " · " + loc.GitAll()
	case gitview.HistoryRefs:
		if len(scope.Refs) == 0 {
			return loc.GitHistoryScope() + " · " + loc.GitAuto()
		}
		names := make([]string, len(scope.Refs))
		for i, ref := range scope.Refs {
			names[i] = historyRefDisplayName(ref)
		}
		return loc.GitHistoryScope() + " · " + strings.Join(names, ", ")
	default:
		return loc.GitHistoryScope() + " · " + loc.GitAuto()
	}
}

type commitRefBadgeKind int

const (
	refBadgeHead commitRefBadgeKind = iota
	refBadgeLocal
	refBadgeRemote
	refBadgeTag
)

type commitRefBadge struct {
	kind  commitRefBadgeKind
	label string
	color int
}

func refBadgeIcon(kind commitRefBadgeKind) uiIcon {
	switch kind {
	case refBadgeHead:
		return headIcon
	case refBadgeRemote:
		return remoteIcon
	case refBadgeTag:
		return repoTagIcon
	default:
		return gitIcon
	}
}

func remoteBranchShortName(remoteRef string) string {
	if _, short, ok := strings.Cut(remoteRef, "/"); ok {
		return short
	}
	return remoteRef
}

func buildCommitRefBadges(c *gitview.Commit, g *gitview.Status, laneColor int, includeHead bool, locals, remotes, tags []string) []commitRefBadge {
	var badges []commitRefBadge
	primaryLocal := ""
	if includeHead && c.Head {
		label := "HEAD"
		if g != nil && !g.Detached && g.Branch != "" {
			label = g.Branch
			primaryLocal = g.Branch
		}
		badges = append(badges, commitRefBadge{kind: refBadgeHead, label: label, color: laneColor})
	}
	var extraLocals []string
	for _, b := range locals {
		if primaryLocal != "" && b == primaryLocal {
			continue
		}
		if len(badges) == 0 {
			primaryLocal = b
			badges = append(badges, commitRefBadge{kind: refBadgeLocal, label: b, color: laneColor})
			continue
		}
		extraLocals = append(extraLocals, b)
	}
	hasPrimaryLocal := len(badges) > 0
	var matchingRemotes, otherRemotes []string
	for _, r := range remotes {
		isUpstream := includeHead && c.Head && g != nil && g.Upstream == r
		isSameBranch := primaryLocal != "" && remoteBranchShortName(r) == primaryLocal
		if isUpstream || isSameBranch {
			matchingRemotes = append(matchingRemotes, r)
		} else {
			otherRemotes = append(otherRemotes, r)
		}
	}
	for _, r := range matchingRemotes {
		badges = append(badges, commitRefBadge{kind: refBadgeRemote, label: r, color: laneColor})
	}
	secondaryColor := (laneColor + 1) % graphColorCount
	for _, r := range otherRemotes {
		col := laneColor
		if hasPrimaryLocal {
			col = secondaryColor
		}
		badges = append(badges, commitRefBadge{kind: refBadgeRemote, label: r, color: col})
	}
	for _, b := range extraLocals {
		badges = append(badges, commitRefBadge{kind: refBadgeLocal, label: b, color: laneColor})
	}
	for _, tag := range tags {
		badges = append(badges, commitRefBadge{kind: refBadgeTag, label: tag, color: laneColor})
	}
	return badges
}

func commitRefBadges(c *gitview.Commit, g *gitview.Status, scope gitview.HistoryScope, laneColor int) []commitRefBadge {
	switch scope.Mode {
	case gitview.HistoryAll:
		return buildCommitRefBadges(c, g, laneColor, true, c.LocalBranches, c.RemoteBranches, c.Tags)
	case gitview.HistoryRefs:
		wantLocal := make(map[string]bool)
		wantRemote := make(map[string]bool)
		wantTag := make(map[string]bool)
		for _, ref := range scope.Refs {
			switch {
			case strings.HasPrefix(ref, "refs/heads/"):
				wantLocal[strings.TrimPrefix(ref, "refs/heads/")] = true
			case strings.HasPrefix(ref, "refs/remotes/"):
				wantRemote[strings.TrimPrefix(ref, "refs/remotes/")] = true
			case strings.HasPrefix(ref, "refs/tags/"):
				wantTag[strings.TrimPrefix(ref, "refs/tags/")] = true
			}
		}
		var locals, remotes, tags []string
		for _, b := range c.LocalBranches {
			if wantLocal[b] {
				locals = append(locals, b)
			}
		}
		for _, r := range c.RemoteBranches {
			if wantRemote[r] {
				remotes = append(remotes, r)
			}
		}
		for _, tag := range c.Tags {
			if wantTag[tag] {
				tags = append(tags, tag)
			}
		}
		includeHead := c.Head && g != nil && !g.Detached && wantLocal[g.Branch]
		return buildCommitRefBadges(c, g, laneColor, includeHead, locals, remotes, tags)
	default: // HistoryAuto
		var locals, remotes []string
		if c.Head && g != nil && !g.Detached && g.Branch != "" {
			locals = []string{g.Branch}
		}
		if g != nil && g.Upstream != "" && slices.Contains(c.RemoteBranches, g.Upstream) {
			remotes = []string{g.Upstream}
		}
		return buildCommitRefBadges(c, g, laneColor, c.Head, locals, remotes, nil)
	}
}

func allCommitRefBadges(c *gitview.Commit, g *gitview.Status, laneColor int) []commitRefBadge {
	return buildCommitRefBadges(c, g, laneColor, true, c.LocalBranches, c.RemoteBranches, c.Tags)
}

func (a *app) openTimelineRefPicker(current func() *gitTimeline) {
	show := func(refs []gitview.RefInfo) {
		if a.picker.Peek() != nil || a.quick.open.Peek() || a.prefs.open.Peek() {
			return
		}
		items := make([]pickItem, 0, len(refs)+2)
		items = append(items,
			pickItem{
				ID:       historyScopeAllID,
				Title:    loc.GitAll(),
				Detail:   loc.GitHistoryRefsAllDescription(),
				Keywords: "all 全部",
			},
			pickItem{
				ID:       historyScopeAutoID,
				Title:    loc.GitAuto(),
				Detail:   loc.GitHistoryRefsAutoDescription(),
				Keywords: "auto 自动 current 当前",
			},
		)
		var headBranches, otherBranches, remotes, tags []gitview.RefInfo
		for _, ref := range refs {
			switch ref.Kind {
			case gitview.RefLocalBranch:
				if ref.Head {
					headBranches = append(headBranches, ref)
				} else {
					otherBranches = append(otherBranches, ref)
				}
			case gitview.RefRemoteBranch:
				remotes = append(remotes, ref)
			case gitview.RefTag:
				tags = append(tags, ref)
			}
		}
		for _, ref := range append(headBranches, otherBranches...) {
			items = append(items, pickItem{
				ID:     "branch/" + ref.Name,
				Title:  ref.Name,
				Detail: ref.Hash,
				Group:  loc.GitSubmenuBranch(),
				Icon:   gitIcon,
			})
		}
		for _, ref := range remotes {
			items = append(items, pickItem{
				ID:     "remote/" + ref.Name,
				Title:  ref.Name,
				Detail: ref.Hash,
				Group:  loc.GitRemoteBranches(),
				Icon:   remoteIcon,
			})
		}
		for _, ref := range tags {
			detail := ref.Hash
			if ref.Hash != "" {
				detail = loc.GitHistoryRefTagAt(ref.Hash)
			}
			items = append(items, pickItem{
				ID:     "tag/" + ref.Name,
				Title:  ref.Name,
				Detail: detail,
				Group:  loc.GitSubmenuTags(),
				Icon:   repoTagIcon,
			})
		}
		cur := a.scm.historyScope.Peek()
		var selected []string
		initial := historyScopeAutoID
		switch cur.Mode {
		case gitview.HistoryAll:
			selected = []string{historyScopeAllID}
			initial = historyScopeAllID
		case gitview.HistoryRefs:
			present := make(map[string]bool, len(items))
			for _, it := range items {
				present[it.ID] = true
			}
			for _, ref := range cur.Refs {
				if id := historyRefPickID(ref); id != "" && present[id] {
					selected = append(selected, id)
				}
			}
			if len(selected) > 0 {
				initial = selected[0]
			} else {
				selected = []string{historyScopeAutoID}
			}
		default:
			selected = []string{historyScopeAutoID}
		}
		a.showPicker(&statusPicker{
			title:    loc.GitHistoryRefsPlaceholder(),
			items:    items,
			initial:  initial,
			multi:    true,
			selected: selected,
			onToggle: func(id string, checked *ui.Set[string]) {
				switch id {
				case historyScopeAllID:
					if checked.PeekHas(historyScopeAllID) {
						checked.Replace(historyScopeAutoID)
					} else {
						checked.Replace(historyScopeAllID)
					}
				case historyScopeAutoID:
					checked.Replace(historyScopeAutoID)
				default:
					checked.Delete(historyScopeAllID)
					checked.Delete(historyScopeAutoID)
					checked.Toggle(id)
					if checked.PeekLen() == 0 {
						checked.Replace(historyScopeAutoID)
					}
				}
			},
			onConfirmMulti: func(ids []string) {
				next := gitview.HistoryScope{Mode: gitview.HistoryAuto}
				switch {
				case slices.Contains(ids, historyScopeAllID):
					next = gitview.HistoryScope{Mode: gitview.HistoryAll}
				case len(ids) == 0 || slices.Contains(ids, historyScopeAutoID):
					next = gitview.HistoryScope{Mode: gitview.HistoryAuto}
				default:
					refs := make([]string, 0, len(ids))
					for _, id := range ids {
						if full := refFullSpec(id); full != "" {
							refs = append(refs, full)
						}
					}
					if len(refs) > 0 {
						next = gitview.HistoryScope{Mode: gitview.HistoryRefs, Refs: refs}
					}
				}
				a.setHistoryScope(next)
				if t := current(); t != nil {
					t.limit.Set(historyPage)
				}
			},
		})
	}
	root := a.activeGitRoot()
	if root == "" {
		show(nil)
		return
	}
	var refs []gitview.RefInfo
	a.readGitOp(root, loc.GitReadBranches(), func(ctx context.Context, dir string) error {
		var err error
		refs, err = gitview.CheckoutRefs(ctx, dir)
		return err
	}, func() {
		show(refs)
	})
}

func (a *app) gitTimelineActions(current func() *gitTimeline, status func() *gitview.Status, widthFn func() float32) {
	scope := a.scm.historyScope
	ui.ButtonBase().Label(loc.GitFilterBranches()).
		Tooltip(func() string { return historyScopeTooltip(scope.Get()) }).
		Style(action, s.Height(22), s.PaddingX(4), s.Gap(3)).
		OnClick(func() { a.openTimelineRefPicker(current) }).
		Children(func() {
			icon(gitIcon, 14)
			ui.Text(func() string { return historyScopeLabel(scope.Get()) }).
				Style(small, single, s.MaxWidth(func() float32 { return max(36, min(120, widthFn()-200)) })).
				Hidden(func() bool { return widthFn() < 230 })
		})
	iconButton(headIcon, loc.GitLocateHead(), func() {
		if t := current(); t != nil {
			t.locateHead()
		}
	}).Style(s.Width(22), s.Height(22))
	ui.Show(func() bool {
		return status() != nil && widthFn() >= 210
	}, func() {
		iconButton(fetchIcon, loc.GitFetch(), a.fetchGit).Disabled(a.scm.busy).Style(s.Width(22), s.Height(22))
		iconButton(pullIcon, loc.GitPull(), a.pullGit).Disabled(a.scm.busy).Style(s.Width(22), s.Height(22))
		ui.Show(func() bool {
			g := status()
			return g != nil && g.Upstream != ""
		}, func() {
			iconButton(pushIcon, loc.GitPush(), a.pushGit).Disabled(a.scm.busy).Style(s.Width(22), s.Height(22))
		}, func() {
			ui.Show(func() bool {
				g := status()
				return g != nil && !g.Detached && !g.Unborn
			}, func() {
				iconButton(publishIcon, loc.GitPublishBranch(), func() {
					a.publishGitAt(a.gitRoot(), status())
				}).Disabled(a.scm.busy).Style(s.Width(22), s.Height(22))
			})
		})
	})
	iconButton(refreshIcon, loc.GitRefreshHistory(), func() {
		if t := current(); t != nil {
			t.refresh()
		} else {
			a.refreshGitInteractive()
		}
	}).Disabled(a.scm.busy).Style(s.Width(22), s.Height(22))
	ui.ButtonBase().Style(tool, s.Width(22), s.Height(22)).Label(loc.GitMoreTimelineActions()).Tooltip(loc.GitMore()).Menu(func(m *ui.Menu) {
		a.stylePopupMenu(m)
		g := status()
		root := a.activeGitRoot()
		busy := a.scm.running.Peek() != ""
		hasUpstream := g != nil && g.Upstream != ""
		canPublish := g != nil && g.Upstream == "" && !g.Detached && !g.Unborn
		m.Item(loc.GitFilterBranches()).OnClick(func() { a.openTimelineRefPicker(current) })
		m.Item(loc.GitLocateHead()).OnClick(func() {
			if t := current(); t != nil {
				t.locateHead()
			}
		})
		m.Item(loc.GitCollapseCommits()).OnClick(func() {
			if t := current(); t != nil {
				t.expanded.Clear()
			}
		})
		if root != "" && g != nil {
			action := func(run func()) func() { return a.targetGitAction(root, run) }
			m.Separator()
			m.Item(loc.GitPull()).Disabled(busy || !hasUpstream).OnClick(action(func() { a.pullGitAt(root, g) }))
			m.Item(loc.GitPullRebase()).Disabled(busy || !hasUpstream).OnClick(action(func() { a.pullRebaseAt(root, g) }))
			if hasUpstream {
				m.Item(loc.GitPush()).Disabled(busy).OnClick(action(func() { a.pushGitAt(root, g) }))
			} else {
				m.Item(loc.GitPublishMenu()).Disabled(busy || !canPublish).OnClick(action(func() { a.publishGitAt(root, g) }))
			}
			m.Item(loc.GitSyncMenu()).Disabled(busy || !hasUpstream).OnClick(action(func() { a.syncGitAt(root, g) }))
			m.Separator()
			m.Item(loc.GitFetch()).Disabled(busy).OnClick(action(func() { a.fetchGitAt(root) }))
			m.Item(loc.GitFetchPrune()).Disabled(busy).OnClick(action(func() { a.fetchPruneAt(root) }))
			m.Item(loc.GitFetchAll()).Disabled(busy).OnClick(action(func() { a.fetchAllAt(root) }))
		}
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
	if t.hasMore() || t.app.scm.historyScope.Peek().Mode != gitview.HistoryAuto {
		t.app.setHistoryScope(gitview.HistoryScope{Mode: gitview.HistoryAuto})
		t.limit.Set(historyPage)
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
				t.app.prefetchCommitAvatar(n.commit.AuthorEmail)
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
		t.app.folderMark(ch.Path, r.Expanded)
		ui.Text(n.label).Style(single, flex)
		return
	}
	ui.Box().Style(s.Width(14), s.NoShrink(true))
	t.app.fileMark(ch.Path)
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
		t.buildCommitContextMenu(m, n)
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
	badges := commitRefBadges(c, t.statusPeek(), n.scope, n.graph.color)
	if len(badges) == 0 {
		return
	}
	primary := badges[0]
	primaryColor := primary.color
	ui.Row().Style(fixedRow, s.Height(19), s.PaddingX(5), s.Radius(10), s.Gap(3),
		t.app.bg(func(p *themePalette) s.Color { return p.gitGraph[primaryColor%len(p.gitGraph)] }),
		s.TextColor(s.Palette.AccentText)).Tooltip(primary.label).Children(func() {
		icon(refBadgeIcon(primary.kind), 13)
		ui.Text(primary.label).Style(single, s.MaxWidth(func() float32 {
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
	const maxSecondaryIcons = 2
	secondary := badges[1:]
	shownSecondary := secondary
	if len(shownSecondary) > maxSecondaryIcons {
		shownSecondary = shownSecondary[:maxSecondaryIcons]
	}
	for _, b := range shownSecondary {
		colIdx := b.color
		ui.Row().Style(fixedRow, s.Width(19), s.Height(19), s.Justify(s.Center), s.Radius(10),
			t.app.bg(func(p *themePalette) s.Color { return p.gitGraph[colIdx%len(p.gitGraph)] }),
			s.TextColor(s.Palette.AccentText)).Tooltip(b.label).Children(func() {
			icon(refBadgeIcon(b.kind), 13)
		})
	}
	if extra := len(secondary) - len(shownSecondary); extra > 0 {
		ui.Textf("+%d", extra).Style(small, s.NoShrink(true))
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

const (
	commitAvatarTimeout  = 5 * time.Second
	commitAvatarMaxBytes = 512 << 10
)

func commitAuthorAvatarURL(email string) string {
	email = strings.ToLower(strings.TrimSpace(email))
	if email == "" || email == "not.committed.yet" {
		return ""
	}
	local, domain, ok := strings.Cut(email, "@")
	if !ok || local == "" || domain == "" || strings.ContainsAny(email, " \t\r\n<>") {
		return ""
	}
	if domain == "localhost" || domain == "example.com" || domain == "example.org" ||
		domain == "example.net" || strings.HasSuffix(domain, ".localhost") ||
		strings.HasSuffix(domain, ".invalid") || strings.HasSuffix(domain, ".local") ||
		strings.HasSuffix(domain, ".test") {
		return ""
	}
	if domain == "users.noreply.github.com" {
		if idPart, _, hasPlus := strings.Cut(local, "+"); hasPlus && idPart != "" && strings.Trim(idPart, "0123456789") == "" {
			return "https://avatars.githubusercontent.com/u/" + idPart + "?s=40"
		}
		if isGitHubLogin(local) {
			return "https://github.com/" + local + ".png?size=40"
		}
		return ""
	}
	sum := sha256.Sum256([]byte(email))
	return "https://www.gravatar.com/avatar/" + hex.EncodeToString(sum[:]) + "?s=40&d=404"
}

func isGitHubLogin(s string) bool {
	if s == "" || len(s) > 39 || s[0] == '-' || s[len(s)-1] == '-' {
		return false
	}
	for i := range len(s) {
		c := s[i]
		if !((c >= 'a' && c <= 'z') || (c >= '0' && c <= '9') || c == '-') {
			return false
		}
	}
	return true
}

func (a *app) commitAvatarHTTPClient() *http.Client {
	if a.avatarClient != nil {
		return a.avatarClient
	}
	if a.commitCards.avatarClient == nil {
		client := newSafeRemoteImageClient()
		client.Timeout = commitAvatarTimeout
		a.commitCards.avatarClient = client
	}
	return a.commitCards.avatarClient
}

func (a *app) prefetchCommitAvatar(email string) {
	key := strings.ToLower(strings.TrimSpace(email))
	avatarURL := commitAuthorAvatarURL(key)
	if avatarURL == "" {
		return
	}
	if a.commitCards.avatar(key).loaded || a.commitCards.avatarInFly[key] {
		return
	}
	if a.commitCards.avatarInFly == nil {
		a.commitCards.avatarInFly = make(map[string]bool)
	}
	a.commitCards.avatarInFly[key] = true
	client := a.commitAvatarHTTPClient()
	uiCtx := ui.Current()
	go func() {
		var src ui.ImageSource
		ctx, cancel := context.WithTimeout(context.Background(), commitAvatarTimeout)
		defer cancel()
		if req, err := http.NewRequestWithContext(ctx, http.MethodGet, avatarURL, nil); err == nil {
			req.Header.Set("Accept", "image/*")
			if resp, err := client.Do(req); err == nil {
				defer resp.Body.Close()
				if resp.StatusCode == http.StatusOK {
					if data, err := io.ReadAll(io.LimitReader(resp.Body, commitAvatarMaxBytes+1)); err == nil &&
						len(data) > 0 && len(data) <= commitAvatarMaxBytes {
						if decoded, err := decodeImagePreview("avatar.bin", data); err == nil {
							src = decoded.src
						}
					}
				}
			}
		}
		uiCtx.Post(func() {
			a.commitCards.finishAvatar(key, commitAvatarEntry{loaded: true, src: src})
		})
	}()
}

func (a *app) loadCommitAuthorAvatar(email string) *ui.Signal[ui.ImageSource] {
	key := strings.ToLower(strings.TrimSpace(email))
	entry := a.commitCards.avatar(key)
	sig := ui.NewSignal[ui.ImageSource](entry.src)
	if entry.loaded || commitAuthorAvatarURL(key) == "" {
		return sig
	}
	a.prefetchCommitAvatar(key)
	alive := true
	ui.OnCleanup(func() { alive = false })
	a.commitCards.addAvatarWaiter(key, func(res commitAvatarEntry) {
		if alive && res.src != nil {
			sig.Set(res.src)
		}
	})
	return sig
}

func (a *app) renderCommitAuthorAvatar(email string) {
	avatarSig := a.loadCommitAuthorAvatar(email)
	ui.Show(func() bool { return avatarSig.Get() != nil }, func() {
		ui.Image(avatarSig.Get).Fit(ui.Cover).Style(s.Width(16), s.Height(16), s.Radius(3), s.NoShrink(true))
	}, func() {
		icon(accountIcon, 14).Style(s.TextColor(ink))
	})
}

func (a *app) renderCommitRefBadges(badges []commitRefBadge) {
	ui.Row().Style(s.Width(s.Fill), s.Wrap(true), s.Gap(5)).Children(func() {
		for _, b := range badges {
			colIdx := b.color
			ui.Row().Style(fixedRow, s.Height(20), s.PaddingX(7), s.Radius(10), s.Gap(4),
				a.bg(func(p *themePalette) s.Color { return p.gitGraph[colIdx%len(p.gitGraph)] }),
				s.TextColor(s.Palette.AccentText)).Children(func() {
				icon(refBadgeIcon(b.kind), 13)
				ui.Text(b.label).Style(single, s.FontSize(11.5))
			})
		}
	})
}

type commitCoAuthor struct {
	Name  string
	Email string
}

func parseCommitCoAuthors(body string) []commitCoAuthor {
	if body == "" {
		return nil
	}
	var result []commitCoAuthor
	seen := make(map[string]bool)
	for line := range strings.SplitSeq(body, "\n") {
		trimmed := strings.TrimSpace(line)
		if len(trimmed) <= len("co-authored-by:") || !strings.EqualFold(trimmed[:len("co-authored-by:")], "co-authored-by:") {
			continue
		}
		rest := strings.TrimSpace(trimmed[len("co-authored-by:"):])
		if rest == "" {
			continue
		}
		var name, email string
		if open := strings.LastIndexByte(rest, '<'); open >= 0 {
			if closeIdx := strings.IndexByte(rest[open:], '>'); closeIdx > 1 {
				name = strings.TrimSpace(rest[:open])
				email = strings.TrimSpace(rest[open+1 : open+closeIdx])
			}
		}
		if name == "" {
			name = rest
		}
		key := strings.ToLower(name) + "\x00" + strings.ToLower(email)
		if seen[key] {
			continue
		}
		seen[key] = true
		result = append(result, commitCoAuthor{Name: name, Email: email})
	}
	return result
}

var (
	commitAngleEmailRe = regexp.MustCompile(`<([A-Za-z0-9._%+\-]+@[A-Za-z0-9.\-]+\.[A-Za-z]{2,})>`)
	commitBareURLRe    = regexp.MustCompile(`https?://[^\s<>"'` + "`" + `\]]+`)
	commitIssueRefRe   = regexp.MustCompile(`#(\d{1,7})\b`)
)

func isCommitMarkdownBlockLine(trimmed string) bool {
	if trimmed == "" {
		return true
	}
	if strings.HasPrefix(trimmed, "#") || strings.HasPrefix(trimmed, ">") || strings.HasPrefix(trimmed, "```") {
		return true
	}
	if len(trimmed) >= 2 && (trimmed[0] == '*' || trimmed[0] == '-' || trimmed[0] == '+') && trimmed[1] == ' ' {
		return true
	}
	if isCommitHorizontalRule(trimmed) {
		return true
	}
	// Ordered list item (e.g. "1. foo")
	i := 0
	for i < len(trimmed) && trimmed[i] >= '0' && trimmed[i] <= '9' {
		i++
	}
	return i > 0 && i+1 < len(trimmed) && (trimmed[i] == '.' || trimmed[i] == ')') && trimmed[i+1] == ' '
}

func isCommitHorizontalRule(trimmed string) bool {
	return len(trimmed) >= 3 && strings.Trim(trimmed, "-") == ""
}

func trimTrailingURLPunct(raw string) (cleaned, trailing string) {
	end := len(raw)
	for end > 0 {
		ch := raw[end-1]
		switch ch {
		case '.', ',', ';', ':', '!', '?':
			end--
		case ')':
			if strings.Count(raw[:end], "(") < strings.Count(raw[:end], ")") {
				end--
			} else {
				return raw[:end], raw[end:]
			}
		default:
			return raw[:end], raw[end:]
		}
	}
	return raw[:end], raw[end:]
}

func linkifyCommitPlainSegment(seg string, remote gitview.RemoteCommitLink) string {
	// 1. Replace <email@domain> with a clean clickable mailto link (removing raw angle brackets).
	seg = commitAngleEmailRe.ReplaceAllStringFunc(seg, func(match string) string {
		addr := match[1 : len(match)-1]
		return "[" + addr + "](mailto:" + addr + ")"
	})

	// 2. Linkify bare http(s):// URLs while preserving any markdown links already created.
	var urlOut strings.Builder
	pos := 0
	for pos < len(seg) {
		if seg[pos] == '[' {
			if closeBracket := strings.IndexByte(seg[pos+1:], ']'); closeBracket >= 0 {
				afterBracket := pos + 1 + closeBracket + 1
				if afterBracket < len(seg) && seg[afterBracket] == '(' {
					if closeParen := strings.IndexByte(seg[afterBracket+1:], ')'); closeParen >= 0 {
						end := afterBracket + 1 + closeParen + 1
						urlOut.WriteString(seg[pos:end])
						pos = end
						continue
					}
				}
			}
		}
		loc := commitBareURLRe.FindStringIndex(seg[pos:])
		if loc == nil {
			urlOut.WriteString(seg[pos:])
			break
		}
		start, end := pos+loc[0], pos+loc[1]
		// Do not re-linkify a URL inside a markdown link destination "(https://...)".
		if start > 0 && seg[start-1] == '(' {
			urlOut.WriteString(seg[pos:end])
			pos = end
			continue
		}
		urlOut.WriteString(seg[pos:start])
		cleaned, trailing := trimTrailingURLPunct(seg[start:end])
		urlOut.WriteString("[")
		urlOut.WriteString(cleaned)
		urlOut.WriteString("](")
		urlOut.WriteString(cleaned)
		urlOut.WriteString(")")
		urlOut.WriteString(trailing)
		pos = end
	}
	seg = urlOut.String()

	// 3. Linkify #123 PR/issue references when a recognized remote exists.
	if remote.URL == "" || !strings.Contains(seg, "#") {
		return seg
	}
	var out strings.Builder
	pos = 0
	for pos < len(seg) {
		// Skip already-constructed markdown links "[...](...)".
		if seg[pos] == '[' {
			if closeBracket := strings.IndexByte(seg[pos+1:], ']'); closeBracket >= 0 {
				afterBracket := pos + 1 + closeBracket + 1
				if afterBracket < len(seg) && seg[afterBracket] == '(' {
					if closeParen := strings.IndexByte(seg[afterBracket+1:], ')'); closeParen >= 0 {
						end := afterBracket + 1 + closeParen + 1
						out.WriteString(seg[pos:end])
						pos = end
						continue
					}
				}
			}
		}
		loc := commitIssueRefRe.FindStringSubmatchIndex(seg[pos:])
		if loc == nil {
			out.WriteString(seg[pos:])
			break
		}
		start, end := pos+loc[0], pos+loc[1]
		num := seg[pos+loc[2] : pos+loc[3]]
		validPrefix := start == 0
		if !validPrefix {
			prev := seg[start-1]
			validPrefix = prev == ' ' || prev == '\t' || prev == '(' || prev == '[' || prev == ',' || prev == ':' || prev == '/' || strings.HasSuffix(seg[:start], "（")
		}
		issueURL := ""
		if validPrefix {
			issueURL = gitview.ResolveRemoteIssueURL(remote, num)
		}
		if issueURL == "" {
			out.WriteString(seg[pos:end])
			pos = end
			continue
		}
		out.WriteString(seg[pos:start])
		out.WriteString("[#")
		out.WriteString(num)
		out.WriteString("](")
		out.WriteString(issueURL)
		out.WriteString(")")
		pos = end
	}
	return out.String()
}

func linkifyCommitLine(line string, remote gitview.RemoteCommitLink) string {
	if !strings.ContainsAny(line, "<#:") {
		return line
	}
	var out strings.Builder
	pos := 0
	for pos < len(line) {
		tick := strings.IndexByte(line[pos:], '`')
		if tick < 0 {
			out.WriteString(linkifyCommitPlainSegment(line[pos:], remote))
			break
		}
		out.WriteString(linkifyCommitPlainSegment(line[pos:pos+tick], remote))
		start := pos + tick
		closeTick := strings.IndexByte(line[start+1:], '`')
		if closeTick < 0 {
			out.WriteString(line[start:])
			break
		}
		end := start + 1 + closeTick + 1
		out.WriteString(line[start:end])
		pos = end
	}
	return out.String()
}

func formatCommitMarkdown(text string, remote gitview.RemoteCommitLink) string {
	text = strings.TrimSpace(strings.ReplaceAll(text, "\r\n", "\n"))
	if text == "" {
		return ""
	}
	rawLines := strings.Split(text, "\n")
	out := make([]string, 0, len(rawLines))
	inFence := false
	for i, line := range rawLines {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "```") {
			inFence = !inFence
			out = append(out, line)
			continue
		}
		if inFence {
			out = append(out, line)
			continue
		}
		if isCommitHorizontalRule(trimmed) {
			if len(out) > 0 && strings.TrimSpace(out[len(out)-1]) != "" {
				out = append(out, "")
			}
			out = append(out, "---")
			continue
		}
		formatted := linkifyCommitLine(line, remote)
		// Preserve single line breaks inside trailer/paragraph lines (e.g. Co-authored-by / Agent-Logs-Url).
		if trimmed != "" && !isCommitMarkdownBlockLine(trimmed) && i+1 < len(rawLines) {
			nextTrimmed := strings.TrimSpace(rawLines[i+1])
			if nextTrimmed != "" && !isCommitMarkdownBlockLine(nextTrimmed) {
				formatted += "  "
			}
		}
		out = append(out, formatted)
	}
	return strings.Join(out, "\n")
}

func (a *app) renderCommitMarkdown(content string, fontSize float32, closeCard func()) {
	if content == "" {
		return
	}
	p := a.palette()
	var headings [6]markdown.HeadingStyle
	for i := range headings {
		headings[i] = markdown.HeadingStyle{
			Size:   1.05,
			Weight: s.Semibold,
			Color:  p.bright,
			Top:    0.35,
			Bottom: 0.2,
		}
	}
	theme := &markdown.Theme{
		FontSize:            fontSize,
		CodeFont:            codeFont.Family,
		LineHeight:          1.45,
		CodeLineHeight:      1.4,
		CodeSize:            0.94,
		InlineCodeSize:      0.92,
		Text:                ink,
		Muted:               muted,
		Link:                p.link,
		Strong:              p.bright,
		Code:                p.bright,
		CodeBackground:      p.codeInlineBG,
		Rule:                p.hoverCardDivider,
		BlockSpacing:        0.45,
		Headings:            headings,
		CodeBlockBackground: p.hoverCardBG,
		CodeBlockBorder:     s.RGBA(0, 0, 0, 0),
		CodeBlockPadding:    0.001,
		CodeBlockRadius:     0,
		CodeColors:          hoverMarkdownCodeColorsFor(p.codeTheme),
	}
	opts := &markdown.Options{
		Theme:    theme,
		WrapCode: true,
		OnLink: func(dest string) bool {
			if closeCard != nil {
				closeCard()
			}
			if dest != "" && ui.SafeToOpen(dest) {
				ui.Current().OpenURL(dest)
			}
			return true
		},
	}
	markdown.View(content, opts).Style(s.Width(s.Fill))
}

func (a *app) renderCommitCoAuthors(detailSig *ui.Signal[timelineCommitDetail]) {
	ui.DynamicOn(detailSig.Get, func(d timelineCommitDetail) {
		if !d.ok || d.details.Body == "" {
			return
		}
		coAuthors := parseCommitCoAuthors(d.details.Body)
		if len(coAuthors) == 0 {
			return
		}
		ui.Column().Style(s.Width(s.Fill), s.Gap(4)).Children(func() {
			for _, co := range coAuthors {
				ui.Row().Style(fixedRow, s.Width(s.Fill), s.Gap(5)).Children(func() {
					a.renderCommitAuthorAvatar(co.Email)
					ui.Text(co.Name).Style(single, s.FontSize(12.5), s.FontWeight(s.Semibold), a.fg(tpLink))
					ui.Text("("+loc.GitCoAuthor()+")").Style(single, s.FontSize(12), s.Italic(true), s.TextColor(muted))
				})
			}
		})
	})
}

func (a *app) renderCommitSubject(titleFn func() string, remoteSig *ui.Signal[gitview.RemoteCommitLink], fontSize float32, semibold bool, closeCard func()) {
	ui.DynamicOn(remoteSig.Get, func(remote gitview.RemoteCommitLink) {
		raw := titleFn()
		formatted := linkifyCommitLine(raw, remote)
		if formatted != raw {
			a.renderCommitMarkdown(formatted, fontSize, closeCard)
			return
		}
		attrs := []s.Attr{s.Width(s.Fill), s.FontSize(fontSize), s.LineHeight(1.4), s.TextColor(ink)}
		if semibold {
			attrs = append(attrs, s.FontWeight(s.Semibold))
		}
		ui.Text(titleFn).Selectable().Style(attrs...)
	})
}

type commitHoverCardSpec struct {
	hash          string
	author        string
	authorEmail   string
	date          time.Time
	title         func() string
	refBadges     []commitRefBadge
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
							a.renderCommitAuthorAvatar(spec.authorEmail)
							ui.Row().Style(fixedRow, s.Gap(0)).Children(func() {
								ui.Text(author).Style(single, s.FontSize(12.5), s.FontWeight(s.Semibold), a.fg(tpLink))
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
			a.renderCommitCoAuthors(spec.detail)
			a.renderCommitSubject(spec.title, spec.remote, 13, false, spec.closeCard)
			ui.Show(func() bool {
				d := spec.detail.Get()
				return d.ok && d.details.Body != ""
			}, func() {
				ui.ScrollView().Style(s.Width(s.Fill), s.MaxHeight(260)).Children(func() {
					ui.DynamicOn(func() string {
						d := spec.detail.Get()
						if !d.ok || d.details.Body == "" {
							return ""
						}
						return formatCommitMarkdown(d.details.Body, spec.remote.Get())
					}, func(md string) {
						a.renderCommitMarkdown(md, 12.5, spec.closeCard)
					})
				})
			})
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

		// Section 3: colored reference pills with icons (HEAD, local/remote branches, tags).
		if len(spec.refBadges) > 0 {
			ui.Box().Style(s.Width(s.Fill), s.Height(1), s.Background(s.Palette.Border))
			ui.Box().Style(s.Width(s.Fill), s.Padding(8, 12)).Children(func() {
				a.renderCommitRefBadges(spec.refBadges)
			})
		}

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
					icon(gearIcon, 14).Style(a.fg(tpLink))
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
			authorEmail:   c.AuthorEmail,
			date:          c.Date,
			title:         n.title,
			refBadges:     allCommitRefBadges(c, t.statusPeek(), n.graph.color),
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
								a.renderCommitAuthorAvatar(c.AuthorEmail)
								ui.Row().Style(fixedRow, s.Gap(0)).Children(func() {
									ui.Text(author).Style(single, s.FontSize(12.5), s.FontWeight(s.Semibold), a.fg(tpLink))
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

				a.renderCommitCoAuthors(detailSig)
				a.renderCommitSubject(n.title, remoteSig, 13.5, true, nil)

				ui.Show(func() bool {
					d := detailSig.Get()
					return d.ok && d.details.Body != ""
				}, func() {
					ui.DynamicOn(func() string {
						d := detailSig.Get()
						if !d.ok || d.details.Body == "" {
							return ""
						}
						return formatCommitMarkdown(d.details.Body, remoteSig.Get())
					}, func(md string) {
						a.renderCommitMarkdown(md, 12.5, nil)
					})
				})

				if badges := allCommitRefBadges(c, t.statusPeek(), n.graph.color); len(badges) > 0 {
					a.renderCommitRefBadges(badges)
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
		t.app.folderMark(ch.Path, r.Expanded)
		ui.Text(item.label).Style(single, flex)
		return
	}
	ui.Box().Style(s.Width(14), s.NoShrink(true))
	t.app.fileMark(ch.Path)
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
