package app

import (
	"slices"

	"github.com/egoist/mygo/plugins/terminal"
	"github.com/egoist/mygo/ui"

	"mte/internal/loc"
)

// A session owns its PTY independently of the view showing it. Changing
// groups, hiding the panel or rebuilding the UI must leave the shell alive.
type terminalSession interface {
	View() ui.Element
	Close()
	Title() string
	Dir() string
	Clear()
	Find()
}

type terminalPane struct {
	terminalSession
	view ui.Element
}

type terminalGroup struct {
	panes  []*terminalPane
	widths []*ui.Signal[float32]
}

func newTerminalGroup(panes []*terminalPane) *terminalGroup {
	g := &terminalGroup{panes: panes}
	for n := len(panes); n > 1; n-- {
		g.widths = append(g.widths, ui.NewSignal(100/float32(n)))
	}
	return g
}

const (
	terminalHeight    = 250
	terminalListWidth = 158
)

type terminalPanel struct {
	groups                      *ui.Signal[[]*terminalGroup]
	active                      *ui.Signal[*terminalPane]
	tab                         *ui.Signal[bottomPanelTab]
	problemFilter               *ui.Signal[int]
	visible, maximized, focused *ui.Signal[bool]
	height, listWidth           *ui.Signal[float32]
	focusOnMount                bool
	pending                     *terminalPane
	start                       func(dir string, profile terminalProfile, onExit func()) (terminalSession, error)
	runCommand                  func(dir, title string, command, env []string, onExit func(int)) (terminalSession, error)
	detectProfiles              func() []terminalProfile
}

func newTerminalPanel() terminalPanel {
	return terminalPanel{
		groups:        ui.NewSignalFunc[[]*terminalGroup](nil, nil),
		active:        ui.NewSignal[*terminalPane](nil),
		tab:           ui.NewSignal(bottomTabTerminal),
		problemFilter: ui.NewSignal(0),
		visible:       ui.NewSignal(false), maximized: ui.NewSignal(false), focused: ui.NewSignal(false),
		height:    ui.NewSignal[float32](terminalHeight),
		listWidth: ui.NewSignal[float32](terminalListWidth),
	}
}

func (p *terminalPanel) group() *terminalGroup {
	active := p.active.Get()
	for _, g := range p.groups.Get() {
		if slices.Contains(g.panes, active) {
			return g
		}
	}
	return nil
}

func (a *app) terminalFocused() bool {
	return a.isViewVisible(viewTerminal) && a.terminals.focused.Get()
}

func (a *app) hideViewContainer(id workbenchViewID) {
	z := a.dock.peekZoneOf(id)
	switch {
	case z == dockBottom:
		a.hideTerminal()
	case z == dockRight:
		a.dock.rightVisible.Set(false)
		if id == viewTerminal {
			a.terminals.focused.Set(false)
		}
		a.tabs.active.Peek().focus()
	case isSidebarDock(z):
		a.hidden.Set(true)
		if id == viewTerminal {
			a.terminals.focused.Set(false)
		}
		a.tabs.active.Peek().focus()
	case z == dockEditor:
		if id == viewTerminal {
			a.terminals.focused.Set(false)
		}
		if g, _, d := a.locateEditorView(id); g != nil && d != nil {
			for i, tab := range g.tabs.Peek() {
				if tab != d {
					g.index.Set(i)
					g.focus()
					return
				}
			}
		}
	}
}

func (a *app) toggleTerminal() {
	p := &a.terminals
	if a.terminalFocused() || p.pending != nil {
		p.pending = nil
		a.hideViewContainer(viewTerminal)
	} else if active := p.active.Peek(); active != nil {
		a.selectTerminalPane(active)
	} else {
		a.revealView(viewTerminal)
	}
}

func (a *app) toggleTerminalPanel() {
	if a.terminals.visible.Peek() || a.terminals.pending != nil {
		a.hideTerminal()
		return
	}
	views := a.dock.peekViewsIn(dockBottom)
	if len(views) > 0 {
		active := a.dock.bottomActive.Peek()
		if !slices.Contains(views, active) {
			active = views[0]
			a.syncBottomPanelTab(active)
		}
		a.terminals.visible.Set(true)
		a.onViewShown(active)
		return
	}
	a.terminals.visible.Set(true)
}

func (a *app) hideTerminal() {
	p := &a.terminals
	p.pending = nil
	p.visible.Set(false)
	p.focused.Set(false)
	group := a.tabs.active.Peek()
	if p.maximized.Peek() {
		a.restoreEditorArea(group)
	} else {
		group.focus()
	}
}

func (a *app) restoreEditorArea(group *editorGroup) {
	// The maximized panel hides the editor until the next layout.
	p := &a.terminals
	p.focusOnMount = false
	p.maximized.Set(false)
	ui.Current().Post(func() {
		if !p.maximized.Peek() && !a.terminalFocused() && a.canRunMenu(false) && a.tabs.active.Peek() == group {
			group.focus()
		}
	})
}

func (a *app) newTerminal() { a.newTerminalWithProfile(terminalProfile{}) }

func (a *app) newTerminalWithProfile(profile terminalProfile) {
	a.openTerminalProfile(a.root.Peek(), profile, nil)
}

func (a *app) splitTerminal() {
	a.splitTerminalWithProfile(terminalProfile{})
}

func (a *app) splitTerminalWithProfile(profile terminalProfile) {
	if active := a.terminals.active.Peek(); active != nil {
		a.splitTerminalPane(active, profile)
	}
}

func (a *app) splitTerminalPane(target *terminalPane, profile terminalProfile) {
	if target == nil {
		return
	}
	a.openTerminalProfile(target.Dir(), profile, target)
}

func (a *app) openTerminal(dir string, split bool) {
	var target *terminalPane
	if split {
		target = a.terminals.active.Peek()
	}
	a.openTerminalProfile(dir, terminalProfile{}, target)
}

func (a *app) openTerminalProfile(dir string, profile terminalProfile, splitTarget *terminalPane) {
	p := &a.terminals
	if p.pending != nil {
		return
	}
	if profile.path == "" && profile.id == "" {
		profile = a.activeDefaultTerminalProfile(a.terminalProfiles())
	}
	pane := &terminalPane{}
	start := func() {
		session, err := p.start(dir, profile, func() { a.removeTerminal(pane) })
		if err != nil {
			a.terminalError(err)
			return
		}
		pane.terminalSession = session
		groups := slices.Clone(p.groups.Peek())
		inserted := false
		if splitTarget != nil {
			for i, g := range groups {
				if at := slices.Index(g.panes, splitTarget); at >= 0 {
					groups[i] = newTerminalGroup(slices.Insert(slices.Clone(g.panes), at+1, pane))
					inserted = true
					break
				}
			}
		}
		if !inserted {
			groups = append(groups, newTerminalGroup([]*terminalPane{pane}))
		}
		p.groups.Set(groups)
		a.selectTerminalPane(pane)
	}
	if p.start != nil {
		start()
		return
	}
	// With go run the first lookup may download libghostty-vt. Do this
	// outside the UI thread and discard requests from a previous workspace.
	p.pending = pane
	if a.dock.peekZoneOf(viewTerminal) == dockBottom {
		a.syncBottomPanelTab(viewTerminal)
		p.visible.Set(true)
	} else if a.dock.peekZoneOf(viewTerminal) == dockRight {
		a.dock.rightActive.Set(viewTerminal)
		a.dock.rightVisible.Set(true)
	}
	c := ui.Current()
	go func() {
		_, err := terminal.LibraryPath()
		c.Post(func() {
			if p.pending != pane {
				return
			}
			p.pending = nil
			if err != nil {
				a.terminalError(err)
				return
			}
			p.start = a.startTerminal
			start()
		})
	}()
}

func (a *app) runTerminalCommand(dir, title string, command, env []string, onExit func(int)) {
	if len(command) == 0 {
		return
	}
	p := &a.terminals
	pane := &terminalPane{}
	start := func() {
		runner := p.runCommand
		if runner == nil {
			runner = a.startCommandTerminal
		}
		session, err := runner(dir, title, command, env, onExit)
		if err != nil {
			a.terminalError(err)
			return
		}
		pane.terminalSession = session
		groups := slices.Clone(p.groups.Peek())
		groups = append(groups, newTerminalGroup([]*terminalPane{pane}))
		p.groups.Set(groups)
		a.selectTerminalPane(pane)
	}
	if p.runCommand != nil || p.start != nil {
		start()
		return
	}
	p.pending = pane
	if a.dock.peekZoneOf(viewTerminal) == dockBottom {
		a.syncBottomPanelTab(viewTerminal)
		p.visible.Set(true)
	} else if a.dock.peekZoneOf(viewTerminal) == dockRight {
		a.dock.rightActive.Set(viewTerminal)
		a.dock.rightVisible.Set(true)
	}
	c := ui.Current()
	go func() {
		_, err := terminal.LibraryPath()
		c.Post(func() {
			if p.pending != pane {
				return
			}
			p.pending = nil
			if err != nil {
				a.terminalError(err)
				return
			}
			p.start = a.startTerminal
			start()
		})
	}()
}

func (a *app) terminalError(err error) {
	if a.output != nil && err != nil {
		a.output.log(outputChannelApp, outputLevelError, "terminal: "+err.Error())
	}
	if a.terminals.active.Peek() == nil {
		a.hideTerminal()
	}
	a.notifyError("", loc.TerminalFailed(err.Error()), "")
}

func (a *app) removeTerminal(pane *terminalPane) {
	p := &a.terminals
	groups := slices.Clone(p.groups.Peek())
	for i, g := range groups {
		j := slices.Index(g.panes, pane)
		if j < 0 {
			continue
		}
		panes := slices.Delete(slices.Clone(g.panes), j, j+1)
		if len(panes) > 0 {
			groups[i] = newTerminalGroup(panes)
		} else {
			groups = slices.Delete(groups, i, i+1)
		}
		if p.group() == g {
			// A shell can exit while the user is typing in the editor.
			p.focusOnMount = a.terminalFocused()
		}
		p.groups.Set(groups)
		if len(groups) == 0 {
			p.active.Set(nil)
			if a.dock.peekZoneOf(viewTerminal) == dockBottom {
				if a.terminalFocused() {
					a.hideTerminal()
				} else {
					p.visible.Set(false)
					p.maximized.Set(false)
				}
			} else if a.terminalFocused() {
				a.hideViewContainer(viewTerminal)
			}
		} else if p.active.Peek() == pane {
			next := groups[min(i, len(groups)-1)].panes
			p.active.Set(next[min(j, len(next)-1)])
		}
		pane.Close()
		return
	}
}

func (p *terminalPanel) closeAll() {
	p.pending = nil
	p.focusOnMount = false
	p.visible.Set(false)
	p.maximized.Set(false)
	p.focused.Set(false)
	groups := p.groups.Peek()
	p.groups.Set(nil)
	p.active.Set(nil)
	for _, g := range groups {
		for _, pane := range g.panes {
			pane.Close()
		}
	}
}

func (a *app) terminalCommands(cmds *commandList) {
	p := &a.terminals
	cmds.add(loc.View(), loc.ToggleTerminal(), "toggle terminal 切换集成终端", a.keys.text("workbench.terminal"), a.toggleTerminal)
	cmds.add(loc.Terminal(), loc.NewTerminal(), "new terminal create integrated terminal", a.keys.text("workbench.newTerminal"), a.newTerminal)
	if active := p.active.Get(); active != nil {
		cmds.add(loc.Terminal(), loc.SplitTerminal(), "split terminal", a.keys.text(terminalSplitKeyID()), a.splitTerminal)
		cmds.add(loc.Terminal(), loc.KillTerminal(), "kill terminal", "", func() { a.removeTerminal(active) })
		cmds.add(loc.Terminal(), loc.ClearTerminal(), "clear terminal", "", active.Clear)
		if p.visible.Get() {
			cmds.add(loc.Terminal(), loc.FindInTerminal(), "find in terminal", a.keys.text("terminal.find"), active.Find)
		}
	}
}
