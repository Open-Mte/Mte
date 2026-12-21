package app

import (
	"strconv"
	"strings"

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
	// Only the terminal view moves for maximization. Keep the editor
	// layout and its selections mounted, and retain the divider height.
	normal := func() bool { return p.visible.Get() && !p.maximized.Get() }
	ui.Column().Style(fill, s.Height(s.Fill)).Children(func() {
		ui.SplitVertical(p.height, a.editors, func() {
			ui.Show(normal, a.terminalView)
		}).Second().Collapsed(func() bool { return !normal() }).Reset(terminalHeight).Gap(1).
			Limits(ui.SplitLimits{FirstMin: 132, SecondMin: 108}).
			Style(fill, s.Height(s.Fill), s.Background(line)).Hidden(p.maximized)
		ui.Show(p.maximized, a.terminalView)
	})
}

func (a *app) terminalView() {
	p := &a.terminals
	panel := ui.Column().Role(ui.RoleRegion).Label(loc.Terminal()).
		Style(fill, s.Height(s.Fill), s.Background(canvas), s.Overflow(s.Clip))
	ui.Watch(panel.FocusWithin, func(focused, _ bool) { p.focused.Set(focused) })
	size := panel.Size()
	showList := func() bool {
		groups := p.groups.Get()
		return (len(groups) > 1 || len(groups) == 1 && len(groups[0].panes) > 1) && size.Get().Width >= 600
	}
	panel.Children(func() {
		a.terminalToolbar(showList)
		ui.DynamicOn(p.tab.Get, func(tab bottomPanelTab) {
			switch tab {
			case bottomTabProblems:
				a.problemsPanelView()
			case bottomTabOutput:
				a.outputPanelView()
			default:
				ui.Row().Style(fill, s.Height(0), s.Align(s.Stretch)).Children(func() {
					ui.Box().Style(flex, s.Width(0), s.Overflow(s.Clip)).Children(func() {
						ui.DynamicOn(p.group, func(g *terminalGroup) {
							if g == nil {
								ui.Text(loc.TerminalStarting()).Role(ui.RoleStatus).Style(small, s.Padding(12))
								return
							}
							p.panes(g, 0)
						})
					})
					ui.Show(showList, p.sessionList)
				})
			}
		})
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

func (p *terminalPanel) selectPane(pane *terminalPane) {
	p.tab.Set(bottomTabTerminal)
	p.active.Set(pane)
	p.visible.Set(true)
	// Another group mounts and focuses its own view. Within the same
	// group only the focus changes.
	p.focusOnMount = !pane.view.Valid()
	if !p.focusOnMount {
		pane.view.Focus()
	}
}

func (a *app) terminalToolbar(showList func() bool) {
	p := &a.terminals
	toggleSize := func() {
		p.focusOnMount = true
		p.maximized.Set(!p.maximized.Peek())
	}
	ui.Row().Style(fixedRow, s.Width(s.Fill), s.Height(35), s.PaddingX(10), s.Gap(2)).
		OnPointer(func(e ui.PointerEvent) {
			if e.Kind == ui.PointerPress && e.Button == 0 && e.Clicks == 2 {
				toggleSize()
			}
		}).Children(func() {
		bottomTab := func(tab bottomPanelTab, title string, badge func() string) {
			selected := func() bool { return p.tab.Get() == tab }
			ui.ButtonBase().KeepFocus().Label(title).OnClick(func() { a.showBottomTab(tab) }).
				Style(fixedRow, s.Height(28), s.Justify(s.Center), s.PaddingX(8), s.Gap(5),
					s.BorderWidth(0, 0, 1, 0), s.BorderColor(s.Transparent),
					s.When(selected, s.BorderColor(blue))).Children(func() {
				ui.Text(strings.ToUpper(title)).Style(s.FontSize(12), s.TextColor(muted), s.When(selected, s.TextColor(bright)))
				if badge != nil {
					ui.Show(func() bool { return badge() != "" }, func() {
						ui.Text(badge).Style(s.FontSize(10), s.Padding(1, 5), s.Radius(8), s.Background(hover), s.TextColor(bright))
					})
				}
			})
		}
		bottomTab(bottomTabProblems, loc.LspProblems(), func() string {
			a.lsp.diagRevision.Get()
			e, w := a.lsp.diagnosticsCounts()
			if total := e + w; total > 0 {
				return strconv.Itoa(total)
			}
			return ""
		})
		bottomTab(bottomTabOutput, loc.LspOutput(), nil)
		bottomTab(bottomTabTerminal, loc.Terminal(), nil)
		ui.Box().Style(flex)
		ui.Show(func() bool { return p.tab.Get() == bottomTabProblems }, func() {
			filterBtn := func(mode int, label string) {
				active := func() bool { return p.problemFilter.Get() == mode }
				ui.ButtonBase().KeepFocus().Label(label).OnClick(func() { p.problemFilter.Set(mode) }).
					Style(fixedRow, s.Height(22), s.PaddingX(7), s.Radius(3), s.FontSize(11), s.TextColor(muted),
						s.Hover(s.Background(hover)), s.When(active, s.Background(chosen), s.TextColor(bright))).
					Children(func() { ui.Text(label) })
			}
			filterBtn(0, loc.LspFilterAll())
			filterBtn(1, loc.LspFilterErrors())
			filterBtn(2, loc.LspFilterWarnings())
		})
		ui.Show(func() bool { return p.tab.Get() == bottomTabOutput }, func() {
			a.outputToolbar()
		})
		ui.Show(func() bool { return p.tab.Get() == bottomTabTerminal && p.active.Get() != nil }, func() {
			ui.Show(func() bool { return !showList() }, a.terminalSessionPicker)
			iconButton(stageIcon, loc.NewTerminal(), a.newTerminal).Tooltip(a.keys.hint(loc.NewTerminal(), "workbench.newTerminal"))
			iconButton(splitRightIcon, loc.SplitTerminal(), a.splitTerminal).Tooltip(a.keys.hint(loc.SplitTerminal(), terminalSplitKeyID()))
			iconButton(killTerminalIcon, loc.KillTerminal(), func() { a.removeTerminal(p.active.Peek()) })
			ui.ButtonBase().Label(loc.TerminalMore()).Tooltip(loc.TerminalMore()).Style(tool).Menu(func(m *ui.Menu) {
				a.stylePopupMenu(m)
				if active := p.active.Get(); active != nil {
					a.scopedMenuItem(m, loc.FindInTerminal(), "terminal.find").OnClick(active.Find)
					m.Item(loc.ClearTerminal()).OnClick(active.Clear)
				}
			}).Children(func() { icon(moreGitIcon, 16) })
		})
		ui.Show(p.maximized, func() {
			iconButton(shrinkIcon, loc.RestoreTerminal(), toggleSize)
		}, func() {
			iconButton(expandIcon, loc.MaximizeTerminal(), toggleSize)
		})
		iconButton(closeIcon, loc.HideTerminal(), a.hideTerminal).Tooltip(a.keys.hint(loc.HideTerminal(), "workbench.terminal"))
	})
}

func (pane *terminalPane) label() string {
	return strconv.Itoa(pane.id) + " · " + pane.Title()
}

func (a *app) terminalSessionPicker() {
	p := &a.terminals
	title := func() string {
		if active := p.active.Get(); active != nil {
			return active.label()
		}
		return ""
	}
	ui.ButtonBase().Label(title).Tooltip(title).Style(action, s.Height(25), s.PaddingX(6), s.Gap(5),
		s.NoShrink(false), s.MinWidth(0), s.MaxWidth(190)).Menu(func(m *ui.Menu) {
		a.stylePopupMenu(m)
		for i, g := range p.groups.Get() {
			if i > 0 {
				m.Separator()
			}
			for _, pane := range g.panes {
				m.Item(pane.label()).Radio(p.active.Get() == pane).OnClick(func() { p.selectPane(pane) })
			}
		}
	}).Children(func() {
		icon(terminalIcon, 15)
		ui.Text(title).Style(single, s.FontSize(12))
		icon(downIcon, 12)
	})
}

func (p *terminalPanel) sessionList() {
	ui.Column().Style(s.Width(158), s.NoShrink(true), s.Overflow(s.Scroll),
		s.BorderWidth(0, 0, 0, 1), s.BorderColor(line)).Children(func() {
		ui.For(p.groups, func(g *terminalGroup) *terminalGroup { return g }, func(g *terminalGroup) {
			for i, pane := range g.panes {
				selected := func() bool { return p.active.Get() == pane }
				item := ui.ButtonBase().KeepFocus().Label(pane.label).Tooltip(pane.label).
					Style(fixedRow, s.Justify(s.Start), s.Width(s.Fill), s.Height(25), s.Gap(6), s.PaddingX(9), s.Hover(s.Background(hover)),
						s.When(selected, s.Background(chosen), s.TextColor(bright))).
					OnClick(func() { p.selectPane(pane) }).Children(func() {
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
				ui.Watch(selected, func(on, _ bool) {
					if on {
						item.ScrollIntoView(ui.ScrollIntoViewOptions{NearestContainer: true})
					}
				})
			}
		})
	})
}
