package app

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"mte/internal/loc"
)

var (
	terminalIcon     = glyph(`<rect x="2" y="4" width="20" height="16" rx="2"/><path d="m6 9 3 3-3 3m6 0h5"/>`)
	killTerminalIcon = glyph(`<path d="M3 6h18M9 6V3h6v3M5 6l1 15h12l1-15M10 10v7m4-7v7"/>`)
)

func (a *app) editorArea() {
	p := &a.terminals
	// Only the bottom panel view moves for maximization. Keep the editor
	// layout and its selections mounted, and retain the divider height.
	normal := func() bool { return p.visible.Get() && !p.maximized.Get() }
	col := ui.Column().Style(fill, s.Height(s.Fill))
	a.dock.editorAreaEl = col
	col.Children(func() {
		ui.SplitVertical(p.height, a.editors, func() {
			ui.Show(normal, a.bottomPanelView)
		}).Second().Collapsed(func() bool { return !normal() }).Reset(terminalHeight).Gap(1).
			Limits(ui.SplitLimits{FirstMin: 132, SecondMin: 108}).
			Style(fill, s.Height(s.Fill), s.Background(line)).Hidden(p.maximized)
		ui.Show(p.maximized, a.bottomPanelView)
		a.bottomEdgeDropZone()
	})
}

func (p *terminalPanel) panes(g *terminalGroup, i int) {
	draw := func() {
		pane := g.panes[i]
		body := ui.Column().Style(fill, s.Height(s.Fill), s.Overflow(s.Clip), s.Background(canvas))
		ui.Watch(body.FocusWithin, func(focused, _ bool) {
			if focused {
				p.active.Set(pane)
			}
		})
		body.Children(func() {
			pane.view = pane.View().Style(fill, s.Height(s.Fill))
			if p.focusOnMount && pane == p.active.Peek() {
				p.focusOnMount = false
				pane.view.Focus()
			}
		})
	}
	if i+1 == len(g.panes) {
		draw()
		return
	}
	n := float32(len(g.panes) - i)
	ui.SplitPercent(g.widths[i], draw, func() { p.panes(g, i+1) }).
		Reset(100/n).Gap(1).LimitsFunc(func(room float32) ui.SplitLimits {
		minimum := min(140, (room-n+1)/n)
		return ui.SplitLimits{FirstMin: minimum, SecondMin: (n - 1) * minimum}
	}).Style(fill, s.Height(s.Fill), s.Background(line))
}

func (a *app) selectTerminalPane(pane *terminalPane) {
	p := &a.terminals
	p.active.Set(pane)
	z := a.dock.peekZoneOf(viewTerminal)
	switch {
	case z == dockBottom:
		a.syncBottomPanelTab(viewTerminal)
		p.visible.Set(true)
	case z == dockRight:
		a.dock.rightActive.Set(viewTerminal)
		a.dock.rightVisible.Set(true)
	case isSidebarDock(z):
		if sp, ok := dockZonePanel(z); ok {
			a.panel.Set(sp)
			a.hidden.Set(false)
		}
		a.dock.foldSignal(viewTerminal).Set(false)
	case z == dockEditor:
		if g, idx, _ := a.locateEditorView(viewTerminal); g != nil {
			if p.maximized.Peek() {
				p.maximized.Set(false)
			}
			g.index.Set(idx)
			a.tabs.active.Set(g)
		}
	}
	// Another group mounts and focuses its own view. Within the same
	// group only the focus changes.
	p.focusOnMount = !pane.view.Valid()
	if !p.focusOnMount {
		pane.view.Focus()
	}
}

func (pane *terminalPane) label() string {
	return pane.Title()
}

func (pane *terminalPane) tooltip() string {
	if dir := pane.Dir(); dir != "" {
		return pane.label() + " — " + dir
	}
	return pane.label()
}

func (a *app) terminalSessionPicker() {
	p := &a.terminals
	title := func() string {
		if active := p.active.Get(); active != nil {
			return active.label()
		}
		return ""
	}
	tip := func() string {
		if active := p.active.Get(); active != nil {
			return active.tooltip()
		}
		return ""
	}
	ui.ButtonBase().Label(title).Tooltip(tip).Style(action, s.Height(25), s.PaddingX(6), s.Gap(5),
		s.NoShrink(false), s.MinWidth(0), s.MaxWidth(190)).Menu(func(m *ui.Menu) {
		a.stylePopupMenu(m)
		for i, g := range p.groups.Get() {
			if i > 0 {
				m.Separator()
			}
			for _, pane := range g.panes {
				m.Item(pane.label()).Radio(p.active.Get() == pane).OnClick(func() { a.selectTerminalPane(pane) })
			}
		}
	}).Children(func() {
		icon(terminalIcon, 15)
		ui.Text(title).Style(single, s.FontSize(12))
		icon(downIcon, 12)
	})
}

func (a *app) terminalNewSplitButton() {
	ui.Row().Style(fixedRow, s.Height(25), s.Radius(3)).Children(func() {
		ui.ButtonBase().KeepFocus().Label(loc.NewTerminal()).
			Tooltip(a.keys.hint(loc.NewTerminal(), "workbench.newTerminal")).
			Style(action, s.Width(24), s.Height(25), s.Radius(3, 0, 0, 3)).
			OnClick(a.newTerminal).Children(func() { icon(stageIcon, 16) })
		ui.ButtonBase().KeepFocus().Label(loc.TerminalLaunchProfile()).
			Tooltip(loc.TerminalLaunchProfile()).
			Style(action, s.Width(16), s.Height(25), s.Radius(0, 3, 3, 0)).
			Menu(a.terminalProfileMenu).Children(func() { icon(downIcon, 12) })
	})
}

func (a *app) terminalProfileMenu(m *ui.Menu) {
	a.stylePopupMenu(m)
	p := &a.terminals
	a.scopedMenuItem(m, loc.NewTerminal(), "workbench.newTerminal").OnClick(a.newTerminal)
	active := p.active.Get()
	if active != nil {
		a.scopedMenuItem(m, loc.SplitTerminal(), terminalSplitKeyID()).OnClick(a.splitTerminal)
	}
	profiles := a.terminalProfiles()
	if len(profiles) == 0 {
		return
	}
	def := a.defaultTerminalProfile(profiles)
	profileLabel := func(prof terminalProfile) string {
		if prof.id == def.id {
			return loc.TerminalProfileDefault(prof.name)
		}
		return prof.name
	}
	m.Separator()
	for _, prof := range profiles {
		m.Item(profileLabel(prof)).OnClick(func() { a.newTerminalWithProfile(prof) })
	}
	if active != nil {
		m.Separator()
		m.Submenu(loc.TerminalSplitWithProfile(), func(sub *ui.Menu) {
			a.stylePopupMenu(sub)
			for _, prof := range profiles {
				sub.Item(profileLabel(prof)).OnClick(func() { a.splitTerminalWithProfile(prof) })
			}
		})
	}
	m.Separator()
	configured := "auto"
	if a.prefs != nil {
		configured = a.prefs.get(terminalDefaultProfile, workspaceScope)
	}
	m.Submenu(loc.TerminalSelectDefaultProfile(), func(sub *ui.Menu) {
		a.stylePopupMenu(sub)
		sub.Item(loc.AutoDetect()).Radio(configured == "auto").OnClick(func() { a.selectDefaultTerminalProfile("auto") })
		sub.Separator()
		for _, prof := range profiles {
			sub.Item(prof.name).Radio(configured == prof.id).OnClick(func() { a.selectDefaultTerminalProfile(prof.id) })
		}
	})
}

func (a *app) terminalSessionList() {
	p := &a.terminals
	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Background(canvas), s.Overflow(s.Scroll)).Children(func() {
		ui.For(p.groups, func(g *terminalGroup) *terminalGroup { return g }, func(g *terminalGroup) {
			for i, pane := range g.panes {
				selected := func() bool { return p.active.Get() == pane }
				hovered := ui.NewSignal(false)
				row := ui.Row().Style(fixedRow, s.Width(s.Fill), s.Height(26),
					s.BorderWidth(0, 0, 0, 2), s.BorderColor(s.Transparent),
					s.Hover(s.Background(hover)),
					s.When(selected, s.BorderColor(blue), s.Background(chosen), s.TextColor(bright))).
					OnHover(hovered.Set).Children(func() {
					ui.ButtonBase().KeepFocus().Label(pane.label).Tooltip(pane.tooltip).
						Style(fixedRow, flex, s.Width(0), s.Height(s.Fill), s.Justify(s.Start), s.Gap(6), s.Padding(0, 4, 0, 7)).
						OnClick(func() { a.selectTerminalPane(pane) }).Children(func() {
						if len(g.panes) > 1 {
							branch := "├"
							if i == 0 {
								branch = "┌"
							} else if i == len(g.panes)-1 {
								branch = "└"
							}
							ui.Text(branch).Style(small)
						}
						icon(terminalIcon, 15)
						ui.Text(pane.label).Style(single, s.FontSize(12))
					})
					ui.Row().Style(fixedRow, s.Gap(1), s.PaddingRight(4)).Hidden(func() bool { return !hovered.Get() }).Children(func() {
						ui.ButtonBase().KeepFocus().Label(loc.SplitTerminal()).
							Tooltip(a.keys.hint(loc.SplitTerminal(), terminalSplitKeyID())).
							Style(action, searchToolStyle).
							OnClick(func() { a.splitTerminalPane(pane, terminalProfile{}) }).
							Children(func() { icon(splitRightIcon, 14) })
						ui.ButtonBase().KeepFocus().Label(loc.KillTerminal()).
							Tooltip(loc.KillTerminal()).
							Style(action, searchToolStyle).
							OnClick(func() { a.removeTerminal(pane) }).
							Children(func() { icon(killTerminalIcon, 14) })
					})
				})
				ui.Watch(selected, func(on, _ bool) {
					if on {
						row.ScrollIntoView(ui.ScrollIntoViewOptions{NearestContainer: true})
					}
				})
			}
		})
	})
}
