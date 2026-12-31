package app

import (
	"context"
	"errors"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/transfer"
	"github.com/egoist/mygo/ui"

	"mte/internal/loc"
	"mte/internal/workspace"
)

func (a *app) sidebar() {
	elements := make(map[workbenchViewID]ui.Element)
	zoneFn := func() dockZone { return panelDockZone(a.panel.Peek()) }
	col := ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), a.bg(tpPanelBG))
	a.sidebarDropTarget(col, zoneFn, elements)
	size := col.Size()
	col.Children(func() {
		ui.Row().Hidden(func() bool {
			z := panelDockZone(a.panel.Get())
			return a.dock.modeOf(z) == dockLayoutTabs ||
				(a.panel.Get() == search && a.root.Get() != "" && slices.Equal(a.dock.viewsIn(dockSearch), []workbenchViewID{viewSearch}))
		}).Style(fixedRow, s.Height(36), s.Padding(0, 8, 0, 20), s.Gap(4)).Children(func() {
			ui.Text(func() string {
				return strings.ToUpper([]string{loc.Explorer(), loc.Search(), loc.SourceControl()}[a.panel.Get()])
			}).Style(single, s.FontSize(12))
			ui.Box().Style(flex)
			ui.Show(func() bool { return a.panel.Get() != source }, func() {
				iconButton(openIcon, loc.FilesChooseWorkspace(), func() { a.choosePath(true) }).Style(searchToolStyle)
			}, func() {
				ui.Show(func() bool { return a.root.Get() != "" }, func() {
					ui.ButtonBase().Label(loc.GitViewsAndMoreActions()).Tooltip(loc.GitViewsAndMoreActions()).
						Style(tool, s.Width(23), s.Height(23), s.TextColor(muted)).Menu(a.scmViewsMenu).
						Children(func() { icon(moreGitIcon, 15) })
				})
			})
		})
		ui.DynamicOn(a.root.Get, func(root string) {
			ui.DynamicOn(a.panel.Get, func(p panel) {
				z := panelDockZone(p)
				ui.DynamicOn(func() dockLayoutMode { return a.dock.modeOf(z) }, func(mode dockLayoutMode) {
					if mode == dockLayoutTabs {
						a.dockTabbedContent(z, size, nil, nil, false)
						return
					}
					a.sidebarZoneViews(z, root, elements)
				})
			})
		})
	})
}

func hint(message string) { ui.Text(message).Style(small, s.Padding(12, 16)) }

type directoryRequest struct {
	dirs        []string
	refresh     int
	treeRefresh int
	gitScan     int
	exclusions  *workspace.Exclusions
}

type explorerRevealState struct {
	doc        *document
	autoReveal bool
}

var explorerRevealScroll = ui.Animation{Spring: ui.SpringOptions{Duration: 320 * time.Millisecond}}

func allParentsLoaded(expanded *ui.Set[string], reqDirs []string, path string) bool {
	for dir := filepath.Dir(path); dir != "."; dir = filepath.Dir(dir) {
		if expanded.PeekHas(dir) && !slices.Contains(reqDirs, dir) {
			return false
		}
	}
	return true
}

func (t *treeActions) bindDropTarget(el ui.Element, target workspace.Entry, autoExpand bool) {
	c := ui.Current()
	dir := explorerDropTargetDir(target)
	var (
		hovering    bool
		copying     bool
		expandTimer *time.Timer
	)
	stopExpand := func() {
		if expandTimer != nil {
			expandTimer.Stop()
			expandTimer = nil
		}
	}
	clearHighlight := func() {
		if t.dropTarget != nil && t.dropTarget.Peek().active && t.dropTarget.Peek().dir == dir {
			t.dropTarget.Set(explorerDropHighlight{})
		}
	}
	ui.OnCleanup(func() {
		stopExpand()
		if hovering {
			hovering = false
			clearHighlight()
		}
	})
	el.OnDropOperation(func(drag explorerFileDrag, offer transfer.Offer) transfer.Operation {
		nextCopy := offer.Suggested == transfer.Copy
		if !canDropExplorerEntries(t.root, drag, dir, nextCopy) {
			if hovering {
				clearHighlight()
			}
			return transfer.None
		}
		copying = nextCopy
		if hovering && t.dropTarget != nil {
			t.dropTarget.Set(explorerDropHighlight{active: true, dir: dir, copying: copying})
		}
		if copying {
			return transfer.Copy
		}
		return transfer.Move
	})
	el.OnDragOver(func(_ explorerFileDrag, over bool) {
		hovering = over
		if !over {
			stopExpand()
			clearHighlight()
			return
		}
		if t.dropTarget != nil {
			t.dropTarget.Set(explorerDropHighlight{active: true, dir: dir, copying: copying})
		}
		if autoExpand && target.Dir && target.Path != "" && !t.app.expanded.PeekHas(target.Path) {
			stopExpand()
			path := target.Path
			root := t.root
			expandTimer = time.AfterFunc(500*time.Millisecond, func() {
				c.Post(func() {
					if t.app.root.Peek() == root && t.dropTarget != nil &&
						t.dropTarget.Peek().active && t.dropTarget.Peek().dir == path {
						t.app.expanded.Add(path)
					}
				})
			})
		}
	})
	el.OnDrop(func(drag explorerFileDrag, _ ui.Point) {
		hovering = false
		stopExpand()
		clearHighlight()
		if !canDropExplorerEntries(t.root, drag, dir, copying) {
			return
		}
		t.dropEntries(drag.entries, dir, copying)
	})
}

func (t *treeActions) rootHeader(collapsed *ui.Signal[bool], menu func(*ui.Menu), els map[workbenchViewID]ui.Element) {
	hovered := ui.NewSignal(false)
	fullMenu := func(m *ui.Menu) {
		menu(m)
		m.Separator()
		t.app.viewMoveMenu(m, viewExplorer)
	}
	isRootDrop := func() bool {
		return t.dropTarget != nil && t.dropTarget.Get().active && t.dropTarget.Get().dir == ""
	}
	row := ui.Row().Style(fixedRow, s.Width(s.Fill), s.Height(26), t.app.themeStyle(tpHoverBG),
		s.When(isRootDrop, s.Background(blue.Alpha(0.24)))).
		OnHover(hovered.Set).ContextMenu(fullMenu)
	t.app.attachViewDrag(row, viewExplorer)
	t.bindDropTarget(row, workspace.Entry{Dir: true}, false)
	if els != nil {
		els[viewExplorer] = row
		ui.OnCleanup(func() { delete(els, viewExplorer) })
	}
	row.Children(func() {
		btn := ui.ButtonBase().Style(flex, s.Width(0), s.Height(s.Fill), s.Align(s.Center), s.Justify(s.Start), s.PaddingX(8), s.Gap(5)).
			Label(loc.FilesWorkspaceFolder()).Tooltip(t.root).OnClick(func() { collapsed.Set(!collapsed.Peek()) }).Children(func() {
			icon(downIcon, 14).Style(s.When(collapsed, s.Rotate(-90)))
			ui.Text(strings.ToUpper(filepath.Base(t.root))).Style(single, s.FontWeight(s.Bold), s.FontSize(12))
		})
		t.app.attachViewDrag(btn, viewExplorer)
		ui.Row().Style(fixedRow, s.Gap(2), s.PaddingRight(8)).Hidden(func() bool { return !hovered.Get() }).Children(func() {
			iconButton(newFileIcon, loc.FilesNewFileMenu(), func() { t.startCreate("", false) }).Style(searchToolStyle)
			iconButton(newFolderIcon, loc.FilesNewFolderMenu(), func() { t.startCreate("", true) }).Style(searchToolStyle)
			iconButton(refreshIcon, loc.Refresh(), t.app.reload).Style(searchToolStyle)
			iconButton(collapseResultsIcon, loc.SearchCollapse(), func() {
				t.app.expanded.Clear()
				t.selectOnly("")
			}).Style(searchToolStyle)
		})
	})
}

func (a *app) fileTree(root string) {
	a.fileTreeIn(root, true, nil)
}

func (a *app) fileTreeIn(root string, showHeader bool, els map[workbenchViewID]ui.Element) {
	c := ui.Current()
	collapsed := a.dock.foldSignal(viewExplorer)
	if !showHeader {
		collapsed = ui.NewSignal(false)
	}
	selected := ui.NewSignal("")
	chosen := ui.NewSet[string]()
	actions := &treeActions{
		app: a, root: root, selected: selected, chosen: chosen, renaming: ui.NewSignal(""),
		creating:   ui.NewSignal[*createDraft](nil),
		dropTarget: ui.NewSignal(explorerDropHighlight{}),
	}
	rootMenu := actions.menu(workspace.Entry{Dir: true})
	if showHeader {
		actions.rootHeader(collapsed, rootMenu, els)
	} else {
		actions.rootHeader(collapsed, rootMenu, nil)
	}

	// An empty non-nil child list gives folders a disclosure arrow before
	// their first expansion. Only read directories the user has opened.
	type contents map[string][]workspace.Entry
	files := ui.NewSignalFunc(contents{}, nil)
	actions.files = func() map[string][]workspace.Entry { return files.Peek() }
	ignored := ui.NewSignalFunc(map[string]bool(nil), maps.Equal)
	var checked contents
	var published directoryRequest
	var treeOpened string
	message := ui.NewSignal(loc.FilesLoading())
	scrollToRevealed := func(path string, align s.Alignment) {
		c.Post(func() {
			if actions.tree == nil || !actions.tree.Valid() || actions.creating.Peek() != nil || a.pref(explorerAutoReveal) != "true" {
				return
			}
			d := ui.Untrack(a.current)
			if d == nil || d.isUntitled() || d.panelView != "" || a.relative(d.path) != path {
				return
			}
			if index := actions.rowIndex(files.Peek(), path); index >= 0 {
				actions.tree.ScrollTo(index, align, explorerRevealScroll)
			}
		})
	}
	ui.WatchFunc(func() directoryRequest {
		return directoryRequest{a.expanded.Keys(), a.refresh.Get(), a.treeRefresh.Get(), a.scm.scan.Get(), a.prefs.exclusions.Get()}
	}, func(req, _ directoryRequest) {
		ctx, cancel := context.WithCancel(context.Background())
		ui.OnCleanup(cancel)
		// An expansion may cancel a refresh. Reuse only the cache that
		// actually reached the tree, and only under the same rules.
		cache := contents{}
		prevFiles, prevMessage := files.Peek(), message.Peek()
		reuse := published.refresh == req.refresh && published.treeRefresh == req.treeRefresh && published.exclusions == req.exclusions
		treeOnly := !reuse && published.refresh == req.refresh && published.exclusions == req.exclusions && published.gitScan == req.gitScan
		if reuse {
			cache = maps.Clone(prevFiles)
		}
		hadChecked := checked != nil && len(checked) == len(prevFiles)
		if !reuse || published.gitScan != req.gitScan {
			checked = nil
		}
		previous, matches := checked, ignored.Peek()
		go func() {
			var issue string
			var missing []string
			for _, dir := range append(req.dirs, "") {
				if ctx.Err() != nil {
					return
				}
				if _, ok := cache[dir]; ok || dir != "" && req.exclusions.Hidden(dir, true) {
					continue
				}
				rows, err := workspace.ListFiltered(root, dir, req.exclusions)
				if err != nil {
					if dir != "" && errors.Is(err, os.ErrNotExist) {
						missing = append(missing, dir)
						continue
					}
					issue = err.Error()
					continue
				}
				cache[dir] = rows
			}
			if treeOnly && issue == "" && len(missing) == 0 && prevMessage == "" && maps.EqualFunc(prevFiles, cache, slices.Equal) {
				c.Post(func() {
					if ctx.Err() == nil {
						published = req
						if hadChecked {
							checked = prevFiles
						}
						if path := actions.pendingReveal; path != "" && allParentsLoaded(a.expanded, req.dirs, path) {
							actions.pendingReveal = ""
						}
					}
				})
				if hadChecked {
					return
				}
				next := explorerIgnored(ctx, root, cache, nil, matches)
				c.Post(func() {
					if ctx.Err() == nil {
						checked = cache
						ignored.Set(next)
					}
				})
				return
			}
			c.Post(func() {
				if ctx.Err() != nil {
					return
				}
				prev := files.Peek()
				published = req
				files.Set(cache)
				for _, dir := range missing {
					a.expanded.Delete(dir)
				}
				if draft := actions.creating.Peek(); draft != nil {
					if _, ok := prev[draft.parent]; !ok {
						if index := actions.draftRowIndex(cache, draft); index >= 0 {
							actions.tree.ScrollTo(index, 0)
						}
					}
				}
				if path := actions.created; path != "" {
					actions.created = ""
					if index := actions.rowIndex(cache, path); index >= 0 && selected.Peek() == path {
						actions.tree.ScrollTo(index, 0)
					}
				}
				if path := actions.pendingReveal; path != "" {
					if index := actions.rowIndex(cache, path); index >= 0 {
						actions.pendingReveal = ""
						if actions.creating.Peek() == nil && a.pref(explorerAutoReveal) == "true" {
							scrollToRevealed(path, s.Center)
						}
					} else if allParentsLoaded(a.expanded, req.dirs, path) {
						actions.pendingReveal = ""
					}
				}
				if len(cache[""]) == 0 && issue == "" {
					issue = loc.FilesEmptyFolder()
				}
				message.Set(issue)
			})
			// Publish files before waiting for Git. Only reuse checks that
			// finished, so rapid expansions cannot lose a pending directory.
			if previous != nil && len(previous) == len(cache) {
				return
			}
			next := explorerIgnored(ctx, root, cache, previous, matches)
			c.Post(func() {
				if ctx.Err() == nil {
					checked = cache
					ignored.Set(next)
				}
			})
		}()
	}, nil)
	ui.Text(message).Style(small, s.Padding(10, 16)).ContextMenu(rootMenu).Hidden(func() bool {
		return collapsed.Get() || message.Get() == "" || actions.creating.Get() != nil
	})
	open := func(entry workspace.Entry, preview bool) {
		actions.selectOnly(entry.Path)
		if entry.Dir {
			a.expanded.Toggle(entry.Path)
		} else {
			cur := ui.Untrack(a.current)
			if cur == nil || cur.isUntitled() || cur.panelView != "" || a.relative(cur.path) != entry.Path {
				treeOpened = entry.Path
			}
			a.showFile(filepath.Join(root, entry.Path), fileOpen{temporary: preview})
		}
	}
	lookup := func(path string) workspace.Entry {
		dir := filepath.Dir(path)
		if dir == "." {
			dir = ""
		}
		for _, e := range files.Get()[dir] {
			if e.Path == path {
				return e
			}
		}
		return workspace.Entry{Dir: true}
	}
	// New folders appear before sibling folders; new files appear after
	// sibling folders and before sibling files, matching VS Code. Its empty
	// path cannot collide with an entry read from disk.
	rows := func(dir string) []workspace.Entry {
		items := files.Get()[dir]
		if draft := actions.creating.Get(); draft != nil && draft.parent == dir {
			return insertDraft(items, draft.folder)
		}
		return items
	}
	children := func(e workspace.Entry) []workspace.Entry {
		if !e.Dir {
			return nil
		}
		if e.Path == "" {
			return []workspace.Entry{}
		}
		if kids := rows(e.Path); kids != nil {
			return kids
		}
		return []workspace.Entry{}
	}
	gitMarks := ui.NewMemoFunc(func() map[workspace.Entry]explorerGitStatus {
		return explorerGitIndex(root, a.scm.repo.Get(), a.git.Get(), a.prefs.exclusions.Get())
	}, nil)
	rowMenu := false
	isRootDrop := func() bool {
		h := actions.dropTarget.Get()
		return h.active && h.dir == ""
	}
	tree := ui.Tree(func() []workspace.Entry { return rows("") }, func(e workspace.Entry) string { return e.Path }, children,
		func(e workspace.Entry, r ui.TreeRow) {
			rowLabel := filepath.Base(e.Path)
			rowStyle := a.treeRowStyle(r.Selected)
			if e.Path == "" {
				rowLabel = createLabel(e.Dir)
				rowStyle = a.bg(tpHover)
			}
			isDropDir := func() bool {
				h := actions.dropTarget.Get()
				return e.Path != "" && h.active && h.dir == e.Path
			}
			isInDropDir := func() bool {
				h := actions.dropTarget.Get()
				return e.Path != "" && h.active && h.dir != "" && entryParentDir(e.Path) == h.dir
			}
			// Label each row directly instead of using Tree.RowLabel, whose
			// built-in type-ahead intercepts typing keys from inline inputs.
			// The input's own text menu must not focus the tree and submit the draft.
			r.Element().Label(rowLabel).Style(rowStyle,
				s.When(isInDropDir, s.Background(blue.Alpha(0.12))),
				s.When(isDropDir, s.Background(blue.Alpha(0.26)))).OnMenuPress(func(ui.Point) {
				rowMenu = true
				if !chosen.PeekHas(e.Path) {
					actions.selectOnly(e.Path)
				} else {
					selected.Set(e.Path)
				}
			})
			if e.Path == "" {
				actions.createInput(lookup)
				return
			}
			actions.bindDropTarget(r.Element(), e, e.Dir)
			status := func() explorerGitStatus {
				g := gitMarks.Get()[e]
				g.ignored = ignored.Get()[e.Path]
				return g
			}
			double := false
			var pressMods ui.Modifiers
			r.Element().Tooltip(func() string { return status().tooltip(e) }).ContextMenu(actions.menu(e)).OnPointer(func(ev ui.PointerEvent) {
				if ev.Kind == ui.PointerPress {
					double = ev.Clicks == 2
					pressMods = ev.Mods
				}
			}).OnClick(func() {
				if pressMods&(ui.Cmd|ui.Shift) != 0 {
					double, pressMods = false, 0
					return
				}
				if !double || !e.Dir {
					open(e, !double)
				}
				double, pressMods = false, 0
			})
			if e.Dir {
				a.folderMark(e.Path, r.Expanded)
			} else {
				a.fileMark(e.Path)
			}
			actions.name(e, r, status)
		}).Expanded(a.expanded).Select(selected).SelectMany(chosen).Indent(14).RowHeight(24).
		RowStyle(s.Of(s.Radius(0), s.Padding(0, 8), s.Gap(5))).
		Label(loc.FilesTree()).Style(fill, s.Padding(0), s.When(isRootDrop, s.Background(blue.Alpha(0.08))))
	actions.bindDropTarget(tree.Element, workspace.Entry{Dir: true}, false)
	draggedEntries := func(indices []int) []workspace.Entry {
		if len(indices) == 0 {
			return nil
		}
		var visible []workspace.Entry
		var walk func(items []workspace.Entry)
		walk = func(items []workspace.Entry) {
			for _, it := range items {
				visible = append(visible, it)
				if kids := children(it); kids != nil && a.expanded.PeekHas(it.Path) {
					walk(kids)
				}
			}
		}
		ui.Untrack(func() int {
			walk(rows(""))
			return 0
		})
		entries := make([]workspace.Entry, 0, len(indices))
		for _, idx := range indices {
			if idx < 0 || idx >= len(visible) {
				continue
			}
			e := visible[idx]
			if e.Path == "" {
				continue
			}
			entries = append(entries, e)
		}
		return topLevelEntries(entries)
	}
	tree.DragRows(func(indices []int) any {
		entries := draggedEntries(indices)
		if len(entries) == 0 {
			return nil
		}
		paths := make([]string, 0, len(entries))
		for _, e := range entries {
			if !e.Dir {
				paths = append(paths, filepath.Join(root, e.Path))
			}
		}
		return explorerFileDrag{root: root, entries: entries, paths: paths}
	}).DragLabel(func(indices []int) string {
		entries := draggedEntries(indices)
		if len(entries) == 0 {
			return ""
		}
		return filepath.Base(entries[0].Path)
	})
	tree.SelectionColor(s.Transparent).SelectionTextColor(ink)
	// Scrollbars(false) would cancel a thumb drag that crosses the divider.
	setScrollbar := func(inside bool) {
		bar := ui.ScrollbarStyle{TrackWidth: 6, ThumbWidth: 6, Flush: true}
		if !inside {
			bar.Thumb = s.Transparent
		}
		tree.ScrollbarStyle(bar)
	}
	setScrollbar(false)
	tree.OnHover(setScrollbar)
	tree.Hidden(collapsed)
	actions.tree = tree
	ui.Watch(func() explorerRevealState {
		return explorerRevealState{
			doc:        a.current(),
			autoReveal: a.prefs.get(explorerAutoReveal, workspaceScope) == "true",
		}
	}, func(next, _ explorerRevealState) {
		openedFromTree := treeOpened
		treeOpened = ""
		if !next.autoReveal {
			actions.pendingReveal = ""
			return
		}
		d := next.doc
		if d != nil && !d.isUntitled() && d.panelView == "" && !d.workspaceTrust && d.multiDiff == nil {
			path := a.relative(d.path)
			if filepath.IsLocal(path) {
				align := s.Center
				if openedFromTree == path {
					align = 0
				}
				expandedChanged := false
				for dir := filepath.Dir(path); dir != "."; dir = filepath.Dir(dir) {
					if !a.expanded.PeekHas(dir) {
						a.expanded.Add(dir)
						expandedChanged = true
					}
				}
				if !(chosen.PeekLen() > 1 && chosen.PeekHas(path)) {
					actions.selectOnly(path)
				}
				if actions.creating.Peek() == nil {
					if index := actions.rowIndex(files.Peek(), path); index >= 0 {
						actions.pendingReveal = ""
						if expandedChanged {
							scrollToRevealed(path, align)
						} else {
							tree.ScrollTo(index, align, explorerRevealScroll)
						}
					} else {
						actions.pendingReveal = path
					}
				}
				return
			}
			actions.pendingReveal = ""
			if chosen.PeekLen() > 1 && chosen.PeekHas(path) {
				return
			}
			actions.selectOnly(path)
		} else {
			actions.pendingReveal = ""
			actions.selectOnly("")
		}
	})
	ui.Watch(func() bool { return a.expanded.Has("") }, func(has, _ bool) {
		if has {
			a.expanded.Delete("")
		}
	})
	ui.Watch(actions.creating.Get, func(draft, _ *createDraft) {
		if draft != nil {
			collapsed.Set(false)
			if draft.parent != "" {
				a.expanded.Add(draft.parent)
			}
			if index := actions.draftRowIndex(files.Peek(), draft); index >= 0 {
				tree.ScrollTo(index, 0)
			}
		}
	})
	tree.OnMenuPress(func(ui.Point) {
		// The row's menu press runs before the tree's, including on its arrow.
		if !rowMenu {
			actions.selectOnly("")
			tree.Focus()
		}
		rowMenu = false
	}).ContextMenu(rootMenu)
	selectedEntry := func() workspace.Entry { return lookup(selected.Get()) }
	actions.shortcuts(selectedEntry, func(e workspace.Entry) { open(e, false) })
	actions.bindCommands(selectedEntry, collapsed, func(path string) {
		if index := actions.rowIndex(files.Peek(), path); index >= 0 {
			tree.ScrollTo(index, 0)
			actions.renaming.Set(path)
		}
	})
	actions.deleteConfirmation()
}

// focusOrAutoFocus moves keyboard focus to el immediately when it is visible,
// or schedules AutoFocus for the start of the frame if an enclosing Collapsed
// Split has not yet flushed its Hidden(false) update in the current batch.
func focusOrAutoFocus(el ui.Element) {
	if !el.Valid() {
		return
	}
	el.Focus()
	if !ui.Untrack(el.Focused) {
		el.AutoFocus()
	}
}

func (a *app) focusSearch() {
	if in := a.searchInput; in != nil && in.Valid() {
		in.SetTextSelection(0, utf8.RuneCountInString(a.query.Peek()))
		focusOrAutoFocus(in.Element)
	}
}
