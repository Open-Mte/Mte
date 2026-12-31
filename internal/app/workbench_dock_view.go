package app

import (
	"slices"
	"strconv"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"mte/internal/gitview"
	"mte/internal/loc"
)

func dockTabDropAt(x float32, views []workbenchViewID, els map[workbenchViewID]ui.Element, moving workbenchViewID) (int, float32) {
	before := len(views)
	var lineX float32
	for i, id := range views {
		el, ok := els[id]
		if !ok || !el.Valid() {
			continue
		}
		r := el.Bounds()
		if x < r.Center().X {
			before, lineX = i, r.X
			break
		}
		lineX = r.X + r.W
	}
	if moving != "" && (before > 0 && views[before-1] == moving || before < len(views) && views[before] == moving) {
		return -1, 0
	}
	return before, lineX
}

func dockSectionDropAt(y float32, views []workbenchViewID, els map[workbenchViewID]ui.Element, moving workbenchViewID) (int, float32) {
	before := len(views)
	var lineY float32
	for i, id := range views {
		el, ok := els[id]
		if !ok || !el.Valid() {
			continue
		}
		r := el.Bounds()
		if y < r.Center().Y {
			before, lineY = i, r.Y
			break
		}
		lineY = r.Y + r.H
	}
	if moving != "" && (before > 0 && views[before-1] == moving || before < len(views) && views[before] == moving) {
		return -1, 0
	}
	return before, lineY
}

func (a *app) dockTabStripDropTarget(strip ui.Element, zone dockZone, els map[workbenchViewID]ui.Element) {
	vdrag := trackViewDrag(strip)
	strip.DrawOver(func(p *ui.Painter, r ui.Rect) {
		if vdrag.view == "" {
			return
		}
		views := a.dock.peekViewsIn(zone)
		if len(views) == 0 {
			p.Fill(r, blue.Alpha(0.16), 0)
			return
		}
		if before, edge := dockTabDropAt(vdrag.at.X, views, els, vdrag.view); before >= 0 {
			left := max(r.X, min(r.X+r.W-2, edge-1))
			p.Fill(ui.Rect{X: left, Y: r.Y + 4, W: 2, H: r.H - 8}, a.palette().link, 1)
		}
	})
	strip.OnDrop(func(id workbenchViewID, at ui.Point) {
		views := a.dock.peekViewsIn(zone)
		if len(views) == 0 {
			a.moveViewToDock(id, zone, 0)
			return
		}
		if before, _ := dockTabDropAt(at.X, views, els, id); before >= 0 {
			a.moveViewToDock(id, zone, before)
		}
	})
}

func (a *app) dockBodyDropTarget(el ui.Element, zone dockZone) {
	vdrag := trackViewDrag(el)
	el.DrawOver(func(p *ui.Painter, r ui.Rect) {
		if vdrag.view == "" || a.dock.peekZoneOf(vdrag.view) == zone {
			return
		}
		p.Fill(r, blue.Alpha(0.14), 0)
		p.Fill(ui.Rect{X: r.X, Y: r.Y, W: r.W, H: 2}, blue, 0)
	})
	el.OnDrop(func(id workbenchViewID, _ ui.Point) {
		if a.dock.peekZoneOf(id) != zone {
			a.moveViewToDock(id, zone, -1)
		}
	})
}

func (a *app) sidebarDropTarget(col ui.Element, zoneFn func() dockZone, els map[workbenchViewID]ui.Element) {
	vdrag := trackViewDrag(col)
	col.DrawOver(func(p *ui.Painter, r ui.Rect) {
		if vdrag.view == "" {
			return
		}
		zone := zoneFn()
		views := a.dock.peekViewsIn(zone)
		if len(views) == 0 {
			p.Fill(r, blue.Alpha(0.14), 0)
			return
		}
		if before, edge := dockSectionDropAt(vdrag.at.Y, views, els, vdrag.view); before >= 0 {
			top := max(r.Y, min(r.Y+r.H-2, edge-1))
			p.Fill(ui.Rect{X: r.X + 4, Y: top, W: max(0, r.W-8), H: 2}, a.palette().link, 1)
		}
	})
	col.OnDrop(func(id workbenchViewID, at ui.Point) {
		zone := zoneFn()
		views := a.dock.peekViewsIn(zone)
		if len(views) == 0 {
			a.moveViewToDock(id, zone, 0)
			return
		}
		if before, _ := dockSectionDropAt(at.Y, views, els, id); before >= 0 {
			a.moveViewToDock(id, zone, before)
		}
	})
}

func (a *app) activityBarDropTarget(btn ui.Element, zone dockZone) {
	vdrag := trackViewDrag(btn)
	btn.DrawOver(func(p *ui.Painter, r ui.Rect) {
		if vdrag.view == "" {
			return
		}
		p.Fill(r, blue.Alpha(0.22), 0)
		p.Fill(ui.Rect{X: r.X, Y: r.Y, W: 2, H: r.H}, blue, 0)
	})
	btn.OnDrop(func(id workbenchViewID, _ ui.Point) {
		a.moveViewToDock(id, zone, -1)
	})
}

func (a *app) layoutButtonDropTarget(btn ui.Element, zoneFn func() dockZone) {
	vdrag := trackViewDrag(btn)
	btn.DrawOver(func(p *ui.Painter, r ui.Rect) {
		if vdrag.view == "" {
			return
		}
		p.Fill(r, blue.Alpha(0.28), 3)
	})
	btn.OnDrop(func(id workbenchViewID, _ ui.Point) {
		a.moveViewToDock(id, zoneFn(), -1)
	})
}

// Edge drop strips mount ONLY while dragging a workbench view so normal
// pointer interactions on the minimap, scrollbars, and edges are never blocked.
// They remain completely invisible until the pointer actually enters the edge.
func (a *app) workbenchEdgeDropZones() {
	ui.Show(func() bool { return a.dock.dragging.Get() != "" && !a.dock.rightVisible.Get() }, func() {
		over := ui.NewSignal(false)
		strip := ui.Column().Label(loc.DockDropRight()).
			Style(s.Position(s.Absolute), s.Top(0), s.Bottom(0), s.Right(0),
				s.Width(32), s.When(over, s.Width(180)),
				s.Justify(s.Center), s.Align(s.Center),
				s.Background(s.Transparent),
				s.When(over, s.Background(blue.Alpha(0.22)), s.BorderWidth(0, 0, 0, 2), s.BorderColor(blue)))
		strip.OnDragOver(func(_ workbenchViewID, isOver bool) { over.Set(isOver) })
		strip.OnDrop(func(id workbenchViewID, _ ui.Point) {
			over.Set(false)
			a.moveViewToDock(id, dockRight, -1)
		})
		strip.Children(func() {
			ui.Show(over.Get, func() {
				ui.Text(loc.DockDropRight()).Style(s.FontSize(12), s.FontWeight(s.Semibold),
					s.Padding(6, 10), s.Radius(6), a.bg(tpPanelBG), a.fg(tpBright),
					s.BorderWidth(1), s.BorderColor(blue))
			})
		})
	})

	ui.Show(func() bool { return a.dock.dragging.Get() != "" && a.hidden.Get() }, func() {
		over := ui.NewSignal(false)
		strip := ui.Column().Label(loc.DockDropLeft()).
			Style(s.Position(s.Absolute), s.Top(0), s.Bottom(0), s.Left(0),
				s.Width(28), s.When(over, s.Width(160)),
				s.Justify(s.Center), s.Align(s.Center),
				s.Background(s.Transparent),
				s.When(over, s.Background(blue.Alpha(0.22)), s.BorderWidth(0, 2, 0, 0), s.BorderColor(blue)))
		strip.OnDragOver(func(_ workbenchViewID, isOver bool) { over.Set(isOver) })
		strip.OnDrop(func(id workbenchViewID, _ ui.Point) {
			over.Set(false)
			a.moveViewToDock(id, panelDockZone(a.panel.Peek()), -1)
		})
		strip.Children(func() {
			ui.Show(over.Get, func() {
				ui.Text(loc.DockDropLeft()).Style(s.FontSize(12), s.FontWeight(s.Semibold),
					s.Padding(6, 10), s.Radius(6), a.bg(tpPanelBG), a.fg(tpBright),
					s.BorderWidth(1), s.BorderColor(blue))
			})
		})
	})
}

func (a *app) bottomEdgeDropZone() {
	ui.Show(func() bool { return a.dock.dragging.Get() != "" && !a.terminals.visible.Get() }, func() {
		over := ui.NewSignal(false)
		strip := ui.Row().Label(loc.DockDropBottom()).
			Style(s.Position(s.Absolute), s.Left(0), s.Right(0), s.Bottom(0),
				s.Height(28), s.When(over, s.Height(96)),
				s.Justify(s.Center), s.Align(s.Center),
				s.Background(s.Transparent),
				s.When(over, s.Background(blue.Alpha(0.22)), s.BorderWidth(2, 0, 0, 0), s.BorderColor(blue)))
		strip.OnDragOver(func(_ workbenchViewID, isOver bool) { over.Set(isOver) })
		strip.OnDrop(func(id workbenchViewID, _ ui.Point) {
			over.Set(false)
			a.moveViewToDock(id, dockBottom, -1)
		})
		strip.Children(func() {
			ui.Show(over.Get, func() {
				ui.Text(loc.DockDropBottom()).Style(s.FontSize(12), s.FontWeight(s.Semibold),
					s.Padding(6, 10), s.Radius(6), a.bg(tpPanelBG), a.fg(tpBright),
					s.BorderWidth(1), s.BorderColor(blue))
			})
		})
	})
}

func (a *app) dockTabBadge(id workbenchViewID) func() string {
	if id != viewProblems {
		return nil
	}
	return func() string {
		a.lsp.diagRevision.Get()
		e, w := a.lsp.diagnosticsCounts()
		if total := e + w; total > 0 {
			return strconv.Itoa(total)
		}
		return ""
	}
}

func (a *app) dockTabButton(zone dockZone, id workbenchViewID, activeFn func() workbenchViewID, onSelect func(workbenchViewID), els map[workbenchViewID]ui.Element) {
	selected := func() bool { return activeFn() == id }
	title := dockViewTitle(id)
	badge := a.dockTabBadge(id)
	btn := ui.ButtonBase().KeepFocus().Label(title).Tooltip(title).
		OnClick(func() { onSelect(id) }).
		ContextMenu(func(m *ui.Menu) {
			a.stylePopupMenu(m)
			a.viewMoveMenu(m, id)
		}).
		Style(fixedRow, s.Height(28), s.Justify(s.Center), s.PaddingX(8), s.Gap(5),
			s.BorderWidth(0, 0, 1, 0), s.BorderColor(s.Transparent),
			a.themeStyle(tpHoverBright),
			s.When(selected, s.BorderColor(blue))).
		Children(func() {
			ui.Text(strings.ToUpper(title)).Style(s.FontSize(12), s.TextColor(muted), a.whenTheme(selected, tpFGBright))
			if badge != nil {
				ui.Show(func() bool { return badge() != "" }, func() {
					ui.Text(badge).Style(s.FontSize(10), s.Padding(1, 5), s.Radius(8), a.bg(tpHover), a.fg(tpBright))
				})
			}
		})
	a.attachViewDrag(btn, id)
	els[id] = btn
	ui.OnCleanup(func() { delete(els, id) })
}

func (a *app) dockModeToggleButton(z dockZone) {
	isTabs := func() bool { return a.dock.modeOf(z) == dockLayoutTabs }
	label := func() string {
		if isTabs() {
			return loc.DockSwitchToStack()
		}
		return loc.DockSwitchToTabs()
	}
	ui.ButtonBase().Style(tool).KeepFocus().Label(label).Tooltip(label).
		OnClick(func() { a.toggleZoneMode(z) }).Children(func() {
		ui.Icon(func() *ui.SVG {
			if isTabs() {
				return dockStackIcon.svg()
			}
			return dockTabsIcon.svg()
		}).Style(s.Width(15), s.Height(15), s.NoShrink(true))
	})
}

// dockTabbedContent renders any dock container (Left, Right, or Bottom) in
// horizontal tab mode: clickable/draggable tabs on the left and the active
// view's full toolbar actions on the right.
func (a *app) dockTabbedContent(z dockZone, containerSize ui.Reader[ui.Size], onDoubleClick func(), trailing func(), withDivider bool) {
	p := &a.terminals
	widthFn := func() float32 { return containerSize.Get().Width }
	showList := func() bool {
		groups := p.groups.Get()
		return (len(groups) > 1 || len(groups) == 1 && len(groups[0].panes) > 1) && widthFn() >= 600
	}
	activeFn := func() workbenchViewID { return a.dock.activeIn(z) }

	headerStyle := s.Of(fixedRow, s.Width(s.Fill), s.Height(35), s.PaddingX(10), s.Gap(2))
	if z == dockRight || isSidebarDock(z) {
		headerStyle = s.Of(fixedRow, s.Width(s.Fill), s.Height(36), s.PaddingX(8), s.Gap(2),
			a.bg(tpPanelBG), s.BorderWidth(0, 0, 1, 0), a.border(tpLine))
	}
	header := ui.Row().Style(headerStyle)
	if onDoubleClick != nil {
		header.OnPointer(func(e ui.PointerEvent) {
			if e.Kind == ui.PointerPress && e.Button == 0 && e.Clicks == 2 {
				onDoubleClick()
			}
		})
	}
	header.Children(func() {
		elements := make(map[workbenchViewID]ui.Element)
		strip := ui.Row().Style(fixedRow, s.Grow(1), s.Width(0), s.Height(s.Fill), s.Overflow(s.ScrollX), s.Gap(2)).
			ScrollbarStyle(ui.ScrollbarStyle{TrackWidth: 2, ThumbWidth: 2})
		a.dockTabStripDropTarget(strip, z, elements)
		strip.Children(func() {
			ui.For(func() []workbenchViewID { return a.dock.viewsIn(z) },
				func(id workbenchViewID) workbenchViewID { return id },
				func(id workbenchViewID) {
					a.dockTabButton(z, id, activeFn, func(v workbenchViewID) {
						a.setZoneActive(z, v)
						a.onViewShown(v)
					}, elements)
				})
		})
		a.dockViewToolbarActions(activeFn, showList, widthFn, withDivider)
		if trailing != nil {
			trailing()
		}
	})

	body := ui.Column().Style(fill, s.Height(0), s.Overflow(s.Clip))
	if z == dockRight {
		// In Right Secondary Sidebar tabbed mode, dropping a view into the bottom
		// 35% of the body when another view is already present stacks them
		// vertically as collapsible accordion sections (like the left sidebar).
		vdrag := trackViewDrag(body)
		stackDrop := func(r ui.Rect, at ui.Point, id workbenchViewID) bool {
			views := a.dock.peekViewsIn(dockRight)
			return len(views) > 0 && !slices.Contains(views, id) && at.Y >= r.Y+r.H*0.65
		}
		body.DrawOver(func(p *ui.Painter, r ui.Rect) {
			if vdrag.view == "" || a.dock.peekZoneOf(vdrag.view) == dockRight {
				return
			}
			if stackDrop(r, vdrag.at, vdrag.view) {
				area := ui.Rect{X: r.X, Y: r.Y + r.H/2, W: r.W, H: r.H / 2}
				p.Fill(area, blue.Alpha(0.2), 0)
				p.Fill(ui.Rect{X: area.X, Y: area.Y, W: area.W, H: 2}, blue, 0)
				return
			}
			p.Fill(r, blue.Alpha(0.14), 0)
			p.Fill(ui.Rect{X: r.X, Y: r.Y, W: r.W, H: 2}, blue, 0)
		})
		body.OnDrop(func(id workbenchViewID, at ui.Point) {
			if a.dock.peekZoneOf(id) == dockRight {
				return
			}
			shouldStack := stackDrop(body.Bounds(), at, id)
			a.moveViewToDock(id, dockRight, -1)
			if shouldStack {
				a.setZoneMode(dockRight, dockLayoutStack)
			}
		})
	} else {
		a.dockBodyDropTarget(body, z)
	}
	body.Children(func() {
		ui.DynamicOn(activeFn, func(active workbenchViewID) {
			if active == "" {
				a.dockEmptyPlaceholder()
				return
			}
			a.dockViewBody(active, z, showList, containerSize)
		})
	})
}

// bottomPanelView renders the unified draggable Bottom Panel (tabbed or stacked).
func (a *app) bottomPanelView() {
	p := &a.terminals
	panel := ui.Column().Role(ui.RoleRegion).Label(func() string {
		if a.dock.bottomActive.Get() == viewTerminal {
			return loc.Terminal()
		}
		return loc.BottomPanel()
	}).Style(fill, s.Height(s.Fill), s.Background(canvas), s.Overflow(s.Clip))
	size := panel.Size()
	toggleSize := func() {
		p.focusOnMount = true
		p.maximized.Set(!p.maximized.Peek())
	}
	trailing := func() {
		ui.Show(p.maximized, func() {
			iconButton(shrinkIcon, loc.RestoreTerminal(), toggleSize)
		}, func() {
			iconButton(expandIcon, loc.MaximizeTerminal(), toggleSize)
		})
		iconButton(closeIcon, loc.HideTerminal(), a.hideTerminal).Tooltip(a.keys.hint(loc.HideTerminal(), "workbench.terminal"))
	}
	panel.Children(func() {
		ui.DynamicOn(func() dockLayoutMode { return a.dock.modeOf(dockBottom) }, func(mode dockLayoutMode) {
			if mode == dockLayoutTabs {
				a.dockTabbedContent(dockBottom, size, toggleSize, trailing, true)
				return
			}
			elements := make(map[workbenchViewID]ui.Element)
			hdr := ui.Row().Style(fixedRow, s.Width(s.Fill), s.Height(35), s.PaddingX(10), s.Gap(2),
				a.bg(tpPanelBG), s.BorderWidth(0, 0, 1, 0), a.border(tpLine)).
				OnPointer(func(e ui.PointerEvent) {
					if e.Kind == ui.PointerPress && e.Button == 0 && e.Clicks == 2 {
						toggleSize()
					}
				})
			hdr.Children(func() {
				ui.Text(strings.ToUpper(loc.BottomPanel())).Style(single, flex, s.FontSize(12), s.TextColor(muted))
				a.dockModeToggleButton(dockBottom)
				trailing()
			})
			col := ui.Column().Style(fill, s.Height(0), a.bg(tpPanelBG), s.Overflow(s.Clip))
			a.sidebarDropTarget(col, func() dockZone { return dockBottom }, elements)
			col.Children(func() {
				ui.DynamicOn(a.root.Get, func(root string) {
					a.sidebarZoneViews(dockBottom, root, elements)
				})
			})
		})
	})
}

// secondarySidebar renders the full-height right-hand Auxiliary Side Bar,
// sharing the exact same tabbed + collapsible accordion mechanism as Left and Bottom.
func (a *app) secondarySidebar() {
	panel := ui.Column().Role(ui.RoleRegion).Label(loc.SecondarySidebar()).
		Style(fill, s.Height(s.Fill), s.Background(canvas), s.Overflow(s.Clip))
	size := panel.Size()
	trailing := func() {
		ui.Show(func() bool { return len(a.dock.viewsIn(dockRight)) > 1 }, func() {
			a.dockModeToggleButton(dockRight)
		})
		iconButton(closeIcon, loc.ToggleSecondarySidebar(), a.toggleSecondarySidebar)
	}
	panel.Children(func() {
		ui.DynamicOn(func() dockLayoutMode { return a.dock.modeOf(dockRight) }, func(mode dockLayoutMode) {
			if mode == dockLayoutTabs {
				a.dockTabbedContent(dockRight, size, nil, trailing, false)
				return
			}
			elements := make(map[workbenchViewID]ui.Element)
			hdr := ui.Row().Style(fixedRow, s.Width(s.Fill), s.Height(36), s.PaddingX(10), s.Gap(2),
				a.bg(tpPanelBG), s.BorderWidth(0, 0, 1, 0), a.border(tpLine))
			hdr.OnDrop(func(id workbenchViewID, _ ui.Point) {
				a.moveViewToDock(id, dockRight, -1)
				a.setZoneMode(dockRight, dockLayoutTabs)
			})
			hdr.Children(func() {
				ui.Text(strings.ToUpper(loc.SecondarySidebar())).Style(single, flex, s.FontSize(12), s.TextColor(muted))
				a.dockModeToggleButton(dockRight)
				iconButton(closeIcon, loc.ToggleSecondarySidebar(), a.toggleSecondarySidebar)
			})
			col := ui.Column().Style(fill, s.Height(0), a.bg(tpPanelBG), s.Overflow(s.Clip))
			a.sidebarDropTarget(col, func() dockZone { return dockRight }, elements)
			col.Children(func() {
				ui.DynamicOn(a.root.Get, func(root string) {
					a.sidebarZoneViews(dockRight, root, elements)
				})
			})
		})
	})
}

func (a *app) dockEmptyPlaceholder() {
	ui.Column().Style(fill, s.Height(0), s.Justify(s.Center), s.Align(s.Center), s.Padding(16)).Children(func() {
		ui.Text(loc.DockEmptyHint()).Style(small)
	})
}

// editorDockedView renders a workbench view inside an editor group tab.
func (a *app) editorDockedView(id workbenchViewID, g *editorGroup) {
	p := &a.terminals
	if id == viewTerminal && a.tabs.active.Peek() == g {
		p.focusOnMount = true
	}
	wrap := ui.Column().Style(fill, s.Height(0), s.Background(canvas), s.Overflow(s.Clip))
	size := wrap.Size()
	showList := func() bool {
		groups := p.groups.Get()
		return (len(groups) > 1 || len(groups) == 1 && len(groups[0].panes) > 1) && size.Get().Width >= 600
	}
	wrap.Children(func() {
		a.dockViewBody(id, dockEditor, showList, size)
	})
}

func (a *app) dockViewToolbarActions(activeFn func() workbenchViewID, showTermList func() bool, widthFn func() float32, withDivider bool) {
	p := &a.terminals
	ui.Show(func() bool { return activeFn() == viewProblems }, func() {
		filterBtn := func(mode int, label string) {
			active := func() bool { return p.problemFilter.Get() == mode }
			ui.ButtonBase().KeepFocus().Label(label).OnClick(func() { p.problemFilter.Set(mode) }).
				Style(fixedRow, s.Height(22), s.PaddingX(7), s.Radius(3), s.FontSize(11), s.TextColor(muted),
					a.themeStyle(tpHoverBG), a.whenTheme(active, tpChosenBright)).
				Children(func() { ui.Text(label) })
		}
		filterBtn(0, loc.LspFilterAll())
		filterBtn(1, loc.LspFilterErrors())
		filterBtn(2, loc.LspFilterWarnings())
	})
	ui.Show(func() bool { return activeFn() == viewOutput }, func() {
		a.outputToolbar()
	})
	ui.Show(func() bool { return activeFn() == viewTerminal && p.active.Get() != nil }, func() {
		a.terminalNewSplitButton()
		ui.Show(func() bool { return !showTermList() }, func() {
			a.terminalSessionPicker()
			iconButton(splitRightIcon, loc.SplitTerminal(), a.splitTerminal).Tooltip(a.keys.hint(loc.SplitTerminal(), terminalSplitKeyID()))
			iconButton(killTerminalIcon, loc.KillTerminal(), func() { a.removeTerminal(p.active.Peek()) })
		})
		ui.ButtonBase().KeepFocus().Label(loc.TerminalMore()).Tooltip(loc.TerminalMore()).Style(tool).Menu(func(m *ui.Menu) {
			a.stylePopupMenu(m)
			if active := p.active.Get(); active != nil {
				a.scopedMenuItem(m, loc.FindInTerminal(), "terminal.find").OnClick(active.Find)
				m.Item(loc.ClearTerminal()).OnClick(active.Clear)
			}
		}).Children(func() { icon(moreGitIcon, 16) })
		if withDivider {
			ui.Box().Style(s.Width(1), s.Height(14), s.Margin(0, 4), a.bg(tpLine))
		}
	})
	ui.Show(func() bool { return activeFn() == viewOutline }, func() {
		a.outlineActions(a.dock.outlineCollapse)
	})
	ui.Show(func() bool { return activeFn() == viewFileTimeline }, func() {
		a.fileTimelineActions(a.dock.fileTimelineLocal, a.dock.fileTimelineGit)
	})
	ui.Show(func() bool { return activeFn() == viewGitRepos }, func() {
		ui.ButtonBase().Label(loc.GitMoreRepositoriesActions()).Tooltip(loc.GitMore()).
			Style(tool, s.Width(23), s.Height(23)).Menu(a.repositoriesMoreMenu).
			Children(func() { icon(moreGitIcon, 15) })
	})
	ui.Show(func() bool { return activeFn() == viewGitChanges }, func() {
		a.changeViewButton()
		iconButton(refreshIcon, loc.CmdRefreshStatus(), a.refreshGitInteractive).Disabled(a.scm.busy).Style(s.Width(23), s.Height(23))
		ui.ButtonBase().Style(tool, s.Width(23), s.Height(23)).Label(loc.GitMoreChangesActions()).Tooltip(loc.GitMore()).Disabled(a.scm.busy).Menu(a.changesMoreMenu).
			Children(func() { icon(moreGitIcon, 15) })
	})
	ui.Show(func() bool { return activeFn() == viewGitTimeline }, func() {
		shown := a.gitStatusMemo()
		ui.Show(func() bool { return shown.Get() != nil }, func() {
			a.gitTimelineActions(func() *gitTimeline { return a.dock.gitTimeline }, shown.Get, widthFn)
		})
	})
}

func (a *app) terminalBody(showList func() bool) {
	p := &a.terminals
	box := ui.Column().Style(fill, s.Height(0), s.Overflow(s.Clip), s.Background(canvas))
	ui.Watch(box.FocusWithin, func(focused, _ bool) { p.focused.Set(focused) })
	box.Children(func() {
		ui.Split(p.listWidth, func() {
			ui.Box().Style(fill, s.Height(s.Fill), s.Overflow(s.Clip), s.Background(canvas)).Children(func() {
				ui.DynamicOn(p.group, func(g *terminalGroup) {
					if g == nil {
						ui.Text(loc.TerminalStarting()).Role(ui.RoleStatus).Style(small, s.Padding(12))
						return
					}
					p.panes(g, 0)
				})
			})
		}, func() {
			ui.Show(showList, a.terminalSessionList)
		}).Second().Collapsed(func() bool { return !showList() }).Reset(terminalListWidth).Gap(1).
			Limits(ui.SplitLimits{FirstMin: 240, SecondMin: 110, SecondMax: 420}).
			Style(fill, s.Height(0), a.bg(tpLine))
	})
}

func (a *app) dockViewBody(id workbenchViewID, zone dockZone, showTermList func() bool, containerSize ui.Reader[ui.Size]) {
	switch id {
	case viewProblems:
		a.problemsPanelView()
	case viewOutput:
		a.outputPanelView()
	case viewTerminal:
		a.terminalBody(showTermList)
	case viewExplorer:
		ui.DynamicOn(a.root.Get, func(root string) {
			if root == "" {
				a.noFolderExplorerSection(false, nil)
				return
			}
			a.fileTreeIn(root, false, nil)
		})
	case viewOutline:
		collapse := a.dock.outlineCollapse
		ui.Column().Style(fill, s.Height(0), a.bg(tpPanelBG)).Children(func() {
			ui.DynamicOn(a.currentView, func(view documentView) {
				if view.doc == nil || view.doc.edit == nil || view.rendered {
					hint(loc.QuickSymbolNoFile())
					return
				}
				a.outlineTree(view.doc, collapse)
			})
		})
	case viewFileTimeline:
		local, git := a.dock.fileTimelineLocal, a.dock.fileTimelineGit
		ui.Column().Style(fill, s.Height(0), a.bg(tpPanelBG)).Children(func() {
			ui.DynamicOn(a.current, func(d *document) {
				if d == nil || d.isUntitled() || d.panelView != "" || d.workspaceTrust {
					hint(loc.HistoryNoFile())
					return
				}
				a.fileTimelineList(d.path, local, git)
			})
		})
	case viewSearch:
		ui.DynamicOn(a.root.Get, func(root string) {
			if root == "" {
				a.noFolderPrompt()
				return
			}
			ui.Column().Style(fill, s.Height(0), a.bg(tpPanelBG)).Children(func() {
				a.searchPaneIn(root, false, nil)
			})
		})
	case viewGitRepos:
		ui.DynamicOn(a.root.Get, func(root string) {
			if root == "" {
				a.noFolderPrompt()
				return
			}
			ui.Column().Style(fill, s.Height(0), a.bg(tpPanelBG)).Children(func() {
				a.repositoryTreeIn(false)
			})
		})
	case viewGitChanges:
		ui.DynamicOn(a.root.Get, func(root string) {
			if root == "" {
				a.noFolderPrompt()
				return
			}
			ui.Column().Style(fill, s.Height(0), a.bg(tpPanelBG)).Children(func() {
				a.gitChangesStandalone()
			})
		})
	case viewGitTimeline:
		ui.DynamicOn(a.root.Get, func(root string) {
			if root == "" {
				a.noFolderPrompt()
				return
			}
			ui.Column().Style(fill, s.Height(0), a.bg(tpPanelBG)).Children(func() {
				a.gitTimelineStandalone()
			})
		})
	}
}

func (a *app) noFolderPrompt() {
	ui.Column().Style(s.Padding(16), s.Gap(14)).Children(func() {
		ui.Text(loc.FilesNoFolderOpen()).Style(s.TextColor(muted))
		ui.PrimaryButton(loc.OpenFolder()).OnClick(func() { a.choosePath(true) })
	})
}

func (a *app) noFolderExplorerSection(showHeader bool, els map[workbenchViewID]ui.Element) {
	collapsed := a.dock.foldSignal(viewExplorer)
	if !showHeader {
		collapsed = ui.NewSignal(false)
		els = nil
	}
	row := ui.Row().Style(fixedRow, s.Width(s.Fill), s.Height(26), a.themeStyle(tpHoverBG)).
		ContextMenu(func(m *ui.Menu) {
			a.stylePopupMenu(m)
			a.viewMoveMenu(m, viewExplorer)
		})
	a.attachViewDrag(row, viewExplorer)
	if els != nil {
		els[viewExplorer] = row
		ui.OnCleanup(func() { delete(els, viewExplorer) })
	}
	row.Children(func() {
		btn := ui.ButtonBase().Style(flex, s.Width(0), s.Height(s.Fill), s.Align(s.Center), s.Justify(s.Start), s.PaddingX(8), s.Gap(5)).
			Label(loc.FilesNoFolderOpened()).OnClick(func() { collapsed.Set(!collapsed.Peek()) }).Children(func() {
			icon(downIcon, 14).Style(s.When(collapsed, s.Rotate(-90)))
			ui.Text(strings.ToUpper(loc.FilesNoFolderOpened())).Style(single, s.FontWeight(s.Bold), s.FontSize(12))
		})
		a.attachViewDrag(btn, viewExplorer)
	})
	ui.Show(func() bool { return !collapsed.Get() }, func() {
		ui.Column().Style(fill, s.Overflow(s.Clip), s.Padding(16), s.Gap(14)).Children(func() {
			ui.Text(loc.FilesNoFolderOpen()).Style(s.TextColor(muted))
			ui.PrimaryButton(loc.OpenFolder()).OnClick(func() { a.choosePath(true) })
		})
	})
}

func (a *app) gitStatusMemo() *ui.Memo[*gitview.Status] {
	var last *gitview.Status
	return ui.NewMemo(func() *gitview.Status {
		if g := a.git.Get(); g != nil {
			last = g
			return g
		}
		if a.gitError.Get() != nil {
			last = nil
		}
		return last
	})
}

func (a *app) gitChangesStandalone() {
	shown := a.gitStatusMemo()
	ui.Show(func() bool { return shown.Get() != nil }, func() {
		a.gitChanges(shown)
	}, func() {
		a.gitEmptyOrError(a.scm.scanning)
	})
}

func (a *app) gitTimelineStandalone() {
	shown := a.gitStatusMemo()
	ui.Show(func() bool { return shown.Get() != nil }, func() {
		t := a.newTimeline()
		t.status, t.statusPeek = shown.Get, shown.Peek
		a.dock.gitTimeline = t
		ui.OnCleanup(func() {
			if a.dock.gitTimeline == t {
				a.dock.gitTimeline = nil
			}
		})
		t.list()
	}, func() {
		a.gitEmptyOrError(a.scm.scanning)
	})
}

func (a *app) gitEmptyOrError(scanning *ui.Signal[bool]) {
	ui.Column().Style(s.Padding(12, 16), s.Gap(12)).Children(func() {
		ui.Text(func() string {
			if err := a.gitError.Get(); err != nil && !scanning.Get() {
				if err == gitview.ErrNotRepository {
					return err.Error()
				}
				return loc.GitReadStatusFailed(err.Error())
			}
			return loc.GitReadingStatus()
		}).Style(small)
		ui.Show(func() bool {
			return !scanning.Get() && a.activeGitRoot() == a.root.Peek() && a.gitError.Get() == gitview.ErrNotRepository
		}, func() {
			ui.PrimaryButton(loc.GitInitRepository()).Disabled(a.scm.busy).OnClick(a.initGit)
		})
	})
}

// sidebarAccordionHeader renders a generic draggable collapsible header for
// non-native sidebar views (e.g. Terminal, Problems, Output dragged into sidebar).
func (a *app) sidebarGenericSection(id workbenchViewID, zone dockZone, els map[workbenchViewID]ui.Element) {
	fold := a.dock.foldSignal(id)
	title := dockViewTitle(id)
	p := &a.terminals
	hdr := ui.Row().Style(fixedRow, s.Height(27), s.PaddingRight(8), s.Gap(2),
		a.themeStyle(tpDockHeaderHover)).
		ContextMenu(func(m *ui.Menu) {
			a.stylePopupMenu(m)
			a.viewMoveMenu(m, id)
		})
	a.attachViewDrag(hdr, id)
	els[id] = hdr
	ui.OnCleanup(func() { delete(els, id) })
	hdrSize := hdr.Size()
	hdr.Children(func() {
		btn := ui.ButtonBase().Label(title).KeepFocus().
			Style(flex, s.Width(0), s.Height(s.Fill), s.Align(s.Center), s.Justify(s.Start), s.PaddingX(8), s.Gap(5)).
			OnClick(func() { fold.Set(!fold.Peek()) }).Children(func() {
			icon(downIcon, 14).Style(s.When(fold, s.Rotate(-90)))
			ui.Text(strings.ToUpper(title)).Style(single, s.FontSize(12), s.FontWeight(s.Bold))
		})
		a.attachViewDrag(btn, id)
		ui.Show(func() bool { return !fold.Get() }, func() {
			a.dockViewToolbarActions(func() workbenchViewID { return id }, func() bool { return false }, func() float32 { return hdrSize.Get().Width }, false)
		})
	})
	ui.Show(func() bool { return !fold.Get() && a.isViewVisible(id) }, func() {
		wrap := ui.Column().Style(fill, s.MinHeight(120), s.Background(canvas), s.Overflow(s.Clip))
		size := wrap.Size()
		showList := func() bool {
			groups := p.groups.Get()
			return (len(groups) > 1 || len(groups) == 1 && len(groups[0].panes) > 1) && size.Get().Width >= 600
		}
		wrap.Children(func() {
			a.dockViewBody(id, zone, showList, size)
		})
	})
}

func (a *app) sidebarZoneViews(z dockZone, root string, els map[workbenchViewID]ui.Element) {
	viewsKey := func() string {
		views := a.dock.viewsIn(z)
		parts := make([]string, len(views))
		for i, id := range views {
			parts[i] = string(id)
		}
		return strings.Join(parts, ",")
	}
	ui.DynamicOn(viewsKey, func(key string) {
		if key == "" {
			a.dockEmptyPlaceholder()
			return
		}
		parts := strings.Split(key, ",")
		views := make([]workbenchViewID, len(parts))
		for i, s := range parts {
			views[i] = workbenchViewID(s)
		}
		if root == "" {
			hasNonWorkspace := slices.ContainsFunc(views, func(id workbenchViewID) bool {
				return id == viewExplorer || id == viewProblems || id == viewOutput || id == viewTerminal || id == viewOutline || id == viewFileTimeline
			})
			if !hasNonWorkspace {
				a.noFolderPrompt()
				return
			}
		}
		for i := 0; i < len(views); i++ {
			id := views[i]
			// Preserve the vertical split divider between Changes and Timeline when adjacent.
			if id == viewGitChanges && i+1 < len(views) && views[i+1] == viewGitTimeline && root != "" {
				a.repositoryPaneIn(a.scm.scanning, els)
				i++
				continue
			}
			switch id {
			case viewExplorer:
				if root == "" {
					a.noFolderExplorerSection(true, els)
				} else {
					a.fileTreeIn(root, true, els)
				}
			case viewOutline:
				a.outlineSectionIn(a.dock.foldSignal(viewOutline), els)
			case viewFileTimeline:
				a.fileTimelineSectionIn(a.dock.foldSignal(viewFileTimeline), els)
			case viewSearch:
				if root == "" {
					a.noFolderPrompt()
				} else {
					a.searchPaneIn(root, true, els)
				}
			case viewGitRepos:
				if root != "" {
					a.repositorySectionIn(els)
				}
			case viewGitChanges:
				if root != "" {
					a.gitChangesAccordionSection(els)
				}
			case viewGitTimeline:
				if root != "" {
					a.gitTimelineAccordionSection(els)
				}
			default:
				a.sidebarGenericSection(id, z, els)
			}
		}
	})
}

func (a *app) gitChangesAccordionSection(els map[workbenchViewID]ui.Element) {
	shown := a.gitStatusMemo()
	fold := a.dock.foldSignal(viewGitChanges)
	hdr := ui.Row().Group().Style(fixedRow, s.Height(26), s.PaddingRight(8), s.Gap(1), a.themeStyle(tpDockHeaderHover)).
		ContextMenu(func(m *ui.Menu) {
			a.stylePopupMenu(m)
			a.viewMoveMenu(m, viewGitChanges)
		})
	a.attachViewDrag(hdr, viewGitChanges)
	els[viewGitChanges] = hdr
	ui.OnCleanup(func() { delete(els, viewGitChanges) })
	hdr.Children(func() {
		a.draggableGitSectionTitle(fold, viewGitChanges, loc.GitWorkspaceChanges(), loc.GitChanges)
		ui.Show(a.hasMultipleRepositories, func() {
			ui.Text(func() string { return a.activeGitRootBase() }).Tooltip(a.activeGitRoot).Style(small, single, s.PaddingRight(4), s.MaxWidth(s.Percent(38)))
		})
		ui.Row().Style(fixedRow, s.Gap(1), s.Opacity(0), s.GroupHover(s.Opacity(1)), s.GroupFocusWithin(s.Opacity(1))).Children(func() {
			a.changeViewButton()
			iconButton(refreshIcon, loc.CmdRefreshStatus(), a.refreshGitInteractive).Disabled(a.scm.busy).Style(s.Width(23), s.Height(23))
			ui.ButtonBase().Style(tool, s.Width(23), s.Height(23)).Label(loc.GitMoreChangesActions()).Tooltip(loc.GitMore()).Disabled(a.scm.busy).Menu(a.changesMoreMenu).
				Children(func() { icon(moreGitIcon, 15) })
		})
		gitProgressBar(a.scm.animating)
	})
	ui.Show(func() bool { return !fold.Get() }, func() {
		ui.Column().Style(fill, s.MinHeight(86)).Children(func() {
			ui.Show(func() bool { return shown.Get() != nil }, func() {
				a.gitChanges(shown)
			}, func() {
				a.gitEmptyOrError(a.scm.scanning)
			})
		})
	})
}

func (a *app) gitTimelineAccordionSection(els map[workbenchViewID]ui.Element) {
	shown := a.gitStatusMemo()
	t := a.newTimeline()
	t.status, t.statusPeek = shown.Get, shown.Peek
	t.headerIn(els)
	ui.Show(func() bool { return !a.scm.hideTimeline.Get() }, func() {
		ui.Column().Style(fill, s.MinHeight(86)).Children(func() {
			ui.Show(func() bool { return shown.Get() != nil }, func() {
				t.list()
			}, func() {
				a.gitEmptyOrError(a.scm.scanning)
			})
		})
	})
}

func (a *app) activeGitRootBase() string {
	root := a.activeGitRoot()
	if i := strings.LastIndexAny(root, `/\`); i >= 0 {
		return root[i+1:]
	}
	return root
}

func (a *app) draggableGitSectionTitle(fold *ui.Signal[bool], id workbenchViewID, label string, title func() string) {
	btn := ui.ButtonBase().Label(label).Style(flex, s.Width(0), s.Height(s.Fill), s.Align(s.Center), s.Justify(s.Start),
		s.PaddingX(8), s.Gap(5)).
		OnClick(func() { fold.Set(!fold.Peek()) }).Children(func() {
		icon(downIcon, 14).Style(s.When(fold, s.Rotate(-90)))
		ui.Text(title).Style(single, s.FontSize(12), s.FontWeight(s.Bold))
	})
	a.attachViewDrag(btn, id)
}
