package app

import (
	"slices"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"

	"mte/internal/gitview"
	"mte/internal/loc"
)

func (a *app) navigationButtons() {
	iconButton(navBackIcon, loc.GoBack(), a.goBack).Tooltip(a.keys.hint(loc.GoBack(), "workbench.goBack")).
		Disabled(func() bool { return !a.canGoBack() }).Style(s.Disabled(s.TextColor(muted.Alpha(.45))))
	iconButton(navForwardIcon, loc.GoForward(), a.goForward).Tooltip(a.keys.hint(loc.GoForward(), "workbench.goForward")).
		Disabled(func() bool { return !a.canGoForward() }).Style(s.Disabled(s.TextColor(muted.Alpha(.45))))
}

func (d *document) isPinned() bool { return d != nil && d.pinned != nil && d.pinned.Get() }

// The first unpinned slot is also the insertion point after all pins.
// The moving tab has already been taken out of tabs.
func tabSlot(tabs []*document, pinned bool, index int) int {
	boundary := 0
	for boundary < len(tabs) && tabs[boundary].isPinned() {
		boundary++
	}
	if pinned {
		return min(boundary, max(index, 0))
	}
	return max(boundary, min(index, len(tabs)))
}

func (a *app) togglePin(d *document) {
	g, i := a.tabs.locate(d)
	if g == nil {
		return
	}
	current := g.current()
	tabs := slices.Delete(slices.Clone(g.tabs.Peek()), i, i+1)
	if d.pinned == nil {
		d.pinned = ui.NewSignal(false)
	}
	d.pinned.Set(!d.pinned.Peek())
	d.preview.Set(false)
	// Both pinning and unpinning insert at the boundary.
	tabs = slices.Insert(tabs, tabSlot(tabs, true, len(tabs)), d)
	g.tabs.Set(tabs)
	g.index.Set(slices.Index(tabs, current))
}

func (a *app) tabMenu(d *document) func(*ui.Menu) {
	return func(m *ui.Menu) {
		a.stylePopupMenu(m)
		a.scopedMenuItem(m, loc.Close(), "workbench.close").OnClick(func() { a.closeTab(d) })
		a.scopedMenuItem(m, loc.CloseOthers(), "workbench.closeOthers").Disabled(!a.canCloseOthers(d)).OnClick(func() { a.closeOthers(d) })
		a.scopedMenuItem(m, loc.CloseRight(), "workbench.closeRight").Disabled(!a.canCloseRight(d)).OnClick(func() { a.closeRight(d) })
		a.scopedMenuItem(m, loc.CloseSaved(), "workbench.closeSaved").Disabled(!a.canCloseSaved(d)).OnClick(func() { a.closeSaved(d) })
		a.scopedMenuItem(m, loc.CloseAll(), "workbench.closeAll").Disabled(!a.canCloseAll(d)).OnClick(func() { a.closeAll(d) })
		m.Separator()
		label := loc.PinTab()
		if d.isPinned() {
			label = loc.UnpinTab()
		}
		a.scopedMenuItem(m, label, "workbench.pin").OnClick(func() { a.togglePin(d) })
		if a.canReopenEditorWith(d) {
			m.Item(loc.ReopenEditorWith()).OnClick(func() { a.pickEditorForTab(d) })
		}
		if d.panelView != "" {
			m.Separator()
			a.viewMoveMenu(m, d.panelView)
		} else {
			m.Separator()
			a.scopedMenuItem(m, loc.MoveIntoNewWindow(), "workbench.moveTabToNewWindow").
				Disabled(!a.canMoveTabToNewWindow(d)).
				OnClick(func() { a.moveTabToNewWindow(d) })
			if g, _ := a.tabs.locate(d); a.tabs.windowOf(g) != nil {
				a.scopedMenuItem(m, loc.MoveToMainWindow(), "workbench.moveTabToMainWindow").
					OnClick(func() { a.moveTabToMainWindow(d) })
			}
		}
		if a.canShowLocalHistory(d) {
			a.scopedMenuItem(m, loc.ShowLocalHistory(), "workbench.localHistory").OnClick(func() { a.showLocalHistory(d) })
		}
		m.Separator()
		a.scopedMenuItem(m, loc.ReopenClosed(), "workbench.reopenClosed").Disabled(!a.canReopenClosed()).OnClick(a.reopenClosed)
	}
}

func (a *app) tabAction(d *document, active func() bool) {
	ui.Show(d.isPinned, func() {
		ui.ButtonBase().KeepFocus().TabStop(false).Label(loc.UnpinTab()).Tooltip(a.keys.hint(loc.UnpinTab(), "workbench.pin")).
			Style(action, s.Width(20), s.Height(20)).OnClick(func() { a.togglePin(d) }).Children(func() {
			icon(pinnedIcon, 14)
			ui.Show(d.dirty, func() {
				ui.Box().Label(loc.Unsaved()).Style(s.Position(s.Absolute), s.Top(1), s.Right(1), s.Width(6), s.Height(6), s.Radius(3), s.Background(ink))
			})
		})
	}, func() {
		hovered := ui.NewSignal(false)
		ui.ButtonBase().TabStop(false).KeepFocus().Label(loc.CloseNamed(d.title())).Tooltip(loc.Close()).
			OnHover(hovered.Set).
			Style(action, s.Width(20), s.Height(20), s.Opacity(0), s.GroupHover(s.Opacity(1)),
				s.When(func() bool { return active() || d.dirty() }, s.Opacity(1))).
			OnClick(func() { a.closeTab(d) }).Children(func() {
			ui.Show(func() bool { return d.dirty() && !hovered.Get() }, func() {
				ui.Box().Label(loc.Unsaved()).Style(s.Width(8), s.Height(8), s.Radius(4), s.Background(ink))
			}, func() { icon(closeIcon, 14) })
		})
	})
}

// A context menu may belong to an inactive tab, even in another split.
func (a *app) closeTargets(keep *document, right bool) []*document {
	g, at := a.tabs.locate(keep)
	if g == nil {
		return nil
	}
	var docs []*document
	for i, d := range g.tabs.Get() {
		if i != at && (!right || i > at) && !d.isPinned() {
			docs = append(docs, d)
		}
	}
	return docs
}

func (a *app) closeSavedTargets(ref *document) []*document {
	g, _ := a.tabs.locate(ref)
	if g == nil {
		return nil
	}
	var docs []*document
	for _, d := range g.tabs.Get() {
		if !d.isPinned() && !d.dirty() {
			docs = append(docs, d)
		}
	}
	return docs
}

func (a *app) closeAllTargets(ref *document) []*document {
	g, _ := a.tabs.locate(ref)
	if g == nil {
		return nil
	}
	var docs []*document
	for _, d := range g.tabs.Get() {
		if !d.isPinned() {
			docs = append(docs, d)
		}
	}
	return docs
}

func (a *app) canCloseOthers(d *document) bool { return len(a.closeTargets(d, false)) != 0 }
func (a *app) canCloseRight(d *document) bool  { return len(a.closeTargets(d, true)) != 0 }
func (a *app) canCloseSaved(d *document) bool  { return len(a.closeSavedTargets(d)) != 0 }
func (a *app) canCloseAll(d *document) bool    { return len(a.closeAllTargets(d)) != 0 }
func (a *app) closeOthers(d *document)         { a.closeViews(a.closeTargets(d, false)) }
func (a *app) closeRight(d *document)          { a.closeViews(a.closeTargets(d, true)) }
func (a *app) closeSaved(d *document)          { a.closeViews(a.closeSavedTargets(d)) }
func (a *app) closeAll(d *document)            { a.closeViews(a.closeAllTargets(d)) }

// All targets belong to one group. Ask once before changing any tab or
// selection. A file open in another group keeps its own view and edits.
func (a *app) closeViews(docs []*document) {
	if len(docs) == 0 {
		return
	}
	last := make([]*document, 0, len(docs))
	for _, d := range docs {
		if d.edit != nil && len(a.tabs.viewsOf(d)) == 1 {
			last = append(last, d)
		}
	}
	a.guardMany(last, func() {
		a.stopLoad()
		var releasedBytes int64
		// Remove from right to left so reopen can restore the original order.
		for _, target := range slices.Backward(docs) {
			d := a.currentViewOf(target)
			if d == nil {
				continue
			}
			if g, i := a.tabs.locate(d); g != nil {
				if d.panelView != "" {
					g.remove(i)
					a.tabs.closeEmpty(g)
					a.returnEditorView(d.panelView)
					continue
				}
				if d.textModel == nil || len(a.tabs.viewsOf(d)) == 1 {
					releasedBytes += docMemoryBytes(d)
				}
				a.rememberClosed(g, i, d)
				g.remove(i)
				d.releaseResources()
				a.tabs.closeEmpty(g)
				if a.manager != nil {
					a.manager.wait.onDocClosed(a, d)
				}
			}
		}
		if releasedBytes > 0 {
			a.reclaimMemory(releasedBytes)
		}
	})
}

type closedTab struct {
	navLocation
	index  int
	pinned bool
	anchor editor.Pos
	x      float32
	y      float64
	repo        string
	change      gitview.Change
	commit      *gitview.Commit
	parent      string
	comparePath string
}

func (a *app) rememberClosed(g *editorGroup, index int, d *document) {
	if d.workspaceTrust {
		return
	}
	if d.isUntitled() && len(a.tabs.viewsOf(d)) == 1 {
		// There is no backing file to reopen. In particular, do not let
		// a new draft reusing the same Untitled-N name inherit its history.
		a.relocateNavigation(d.path, "")
		return
	}
	t := closedTab{navLocation: locationOf(g, d), index: index, pinned: d.isPinned()}
	if d.edit != nil {
		t.anchor = d.buffer.Pos(d.edit.Selection().Anchor)
		t.x, t.y = d.edit.ScrollX(), d.edit.ScrollY()
	}
	if d.diff != nil || d.isGitPreview() {
		if d.isFileCompare() {
			t.comparePath = d.comparePath
		} else {
			t.repo, t.change, t.commit, t.parent = a.gitRoot(), d.change, d.commit, d.parent
		}
	}
	n := &a.nav
	const maxClosed = 20
	if len(n.closed) == maxClosed {
		n.closed = slices.Delete(n.closed, 0, 1)
	}
	n.closed = append(n.closed, t)
	n.update()
}

func (a *app) reopenClosed() {
	n := &a.nav
	for len(n.closed) > 0 {
		i := len(n.closed) - 1
		tab := n.closed[i]
		n.closed = slices.Delete(n.closed, i, i+1)
		n.update()
		if tab.comparePath != "" {
			a.openFileCompare(tab.comparePath, tab.path)
			return
		}
		if tab.repo != "" {
			if tab.repo != a.gitRoot() {
				continue
			}
			if tab.commit != nil {
				a.openCommitDiff(tab.commit, tab.parent, tab.change)
			} else {
				a.openDiff(tab.change)
			}
			return
		}
		a.visitLocation(tab.navLocation, &tab, func(*document) {})
		return
	}
}
