package app

import (
	"image"
	"path/filepath"
	"runtime"
	"slices"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/transfer"
	"github.com/egoist/mygo/ui"

	"mte/internal/loc"
)

const mteTabDragFormat transfer.Format = "application/x-mte-tab"

// auxWindow is a VS Code-style auxiliary editor window owned by a main
// workbench (*app). It shares the main window's workspace, settings, theme,
// LSP, Git, and document models while hosting its own split editor layout.
type auxWindow struct {
	owner           *app
	win             *mygo.Window
	ctx             *ui.Context
	layout          *ui.Signal[*editorLayout]
	active          *ui.Signal[*editorGroup]
	alwaysOnTop     *ui.Signal[bool]
	compact         *ui.Signal[bool]
	allowClose      bool
	suppressHistory bool
	closed          bool
}

// auxWindowHooks lets headless tests intercept native auxiliary window creation,
// focus, movement, bounds queries, always-on-top, and closure.
type auxWindowHooks struct {
	open           func(w *auxWindow, opts mygo.WindowOptions)
	focus          func(w *auxWindow)
	close          func(w *auxWindow)
	move           func(w *auxWindow, pos mygo.Point)
	bounds         func(w *auxWindow) (mygo.Rectangle, bool)
	setAlwaysOnTop func(w *auxWindow, on bool)
}

func auxWindowTitle(root string, d *document) string {
	name := ""
	if d != nil {
		name = d.title()
	}
	base := ""
	if root != "" {
		base = filepath.Base(root)
	}
	switch {
	case name != "" && base != "":
		return name + " — " + base + " — MTE"
	case name != "":
		return name + " — MTE"
	case base != "":
		return base + " — MTE"
	default:
		return "MTE"
	}
}

func (w *auxWindow) current() *document {
	if w == nil || w.active == nil {
		return nil
	}
	g := w.active.Get()
	if g == nil {
		return nil
	}
	return g.current()
}

func (w *auxWindow) currentView() documentView {
	if w == nil || w.active == nil {
		return documentView{}
	}
	g := w.active.Get()
	if g == nil {
		return documentView{}
	}
	return g.currentView()
}

func (w *auxWindow) docs() []*document {
	if w == nil || w.layout == nil {
		return nil
	}
	var docs []*document
	for _, g := range w.layout.Peek().groups() {
		docs = append(docs, g.tabs.Peek()...)
	}
	return docs
}

func (w *auxWindow) view() {
	a := w.owner
	c := ui.Current()
	w.ctx = c
	if a.usesPopoverMenus() {
		c.SetMenuPresentation(ui.PopoverMenus)
	} else {
		c.SetMenuPresentation(ui.SystemMenus)
	}
	if a.theme != nil {
		applyPaletteToContext(c, a.theme.sig.Peek())
		ui.Watch(a.theme.sig.Get, func(next, _ *themePalette) {
			if next != nil {
				applyPaletteToContext(c, next)
			}
		})
	}
	a.bindWindowShortcuts()
	ui.Watch(func() string {
		return auxWindowTitle(a.root.Get(), w.current())
	}, func(title, _ string) {
		if w.win != nil && !w.win.IsDestroyed() {
			w.win.SetTitle(title)
		}
	})
	ui.OnCleanup(func() {
		if w.ctx == c {
			w.ctx = nil
		}
	})
	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), a.bg(tpPanelBG), s.TextColor(ink)).OnFileDrop(func(files []string) {
		if len(files) > 0 {
			if g := w.active.Peek(); g != nil {
				a.selectGroup(g)
			}
			a.openPath(files[0])
		}
	}).Children(func() {
		w.titlebar()
		ui.Column().Style(fill, s.Height(0), s.MinWidth(0), s.Background(canvas)).Children(func() {
			ui.DynamicOn(w.layout.Get, a.editorLayout)
		})
		ui.Show(func() bool { return !w.compact.Get() }, w.statusbar)
	})
	a.pickerViewFor(w)
	a.quickOpenDialogFor(w)
	a.confirmationFor(w)
	a.notificationsToastsOverlayFor(w)
}

func (w *auxWindow) toggleAlwaysOnTop() {
	if w == nil || w.closed {
		return
	}
	next := !w.alwaysOnTop.Peek()
	w.alwaysOnTop.Set(next)
	if a := w.owner; a != nil && a.auxHooks != nil && a.auxHooks.setAlwaysOnTop != nil {
		a.auxHooks.setAlwaysOnTop(w, next)
		return
	}
	if w.win != nil && !w.win.IsDestroyed() {
		w.win.SetAlwaysOnTop(next)
	}
}

func (w *auxWindow) toggleCompact() {
	if w == nil || w.closed {
		return
	}
	w.compact.Set(!w.compact.Peek())
}

func (a *app) isCompactGroup(g *editorGroup) bool {
	if g == nil || a.tabs.aux == nil {
		return false
	}
	for _, w := range a.tabs.aux.Get() {
		if w.compact != nil && slices.Contains(w.layout.Get().groups(), g) {
			return w.compact.Get()
		}
	}
	return false
}

func (w *auxWindow) titlebar() {
	a := w.owner
	bar := ui.Current().TitleBar()
	showMenu := a.showsTitlebarMenu()
	row := ui.Row().DragWindow().Style(fixedRow, s.Width(s.Fill), a.bg(tpTitleBarBG), a.fg(tpTitleBarFG),
		s.BorderWidth(0, 0, 1, 0), a.border(tpLine),
		s.Dynamic(func() s.Attr {
			b := bar.Get()
			return s.Of(s.Height(max(38, b.Height)), s.Padding(0, b.Right+10, 0, b.Left+10))
		}))
	size := row.Size()
	menuCount := 0
	if showMenu {
		menuCount = len(a.titleMenus())
	}
	layout := ui.NewMemo(func() titlebarSpec {
		width := size.Get().Width
		avail := float32(0)
		if width > 0 {
			b := bar.Get()
			avail = max(0, width-b.Left-b.Right-20)
		}
		return computeTitlebarLayout(avail, showMenu, menuCount)
	})
	var visibleMenus *ui.Memo[int]
	if showMenu {
		visibleMenus = ui.NewMemo(func() int { return layout.Get().visibleMenus })
	}
	row.Children(func() {
		leftStyle := s.Of(flex, s.Width(0), s.Align(s.Center), s.Gap(2), s.PaddingRight(8))
		rightStyle := s.Of(flex, s.Width(0), s.Align(s.Center), s.Justify(s.End), s.Gap(2), s.PaddingLeft(8))
		searchStyle := s.Dynamic(func() s.Attr { return s.Width(s.Length(layout.Get().searchWidth)) })
		if showMenu {
			leftStyle = s.Of(s.Grow(1), s.NoShrink(true), s.Align(s.Center), s.Gap(2), s.PaddingRight(8))
			rightStyle = s.Of(s.Grow(1), s.NoShrink(true), s.Align(s.Center), s.Justify(s.End), s.Gap(2), s.PaddingLeft(8))
		}
		ui.Row().Style(leftStyle).Children(func() {
			ui.Show(func() bool { return !w.compact.Get() }, func() {
				if showMenu {
					a.titleBrandIcon()
					a.titleMenuBar(visibleMenus)
					ui.Box().Style(flex, s.MinWidth(8))
				} else {
					ui.Box().Style(flex)
				}
				a.navigationButtons()
			})
		})
		ui.Show(w.compact.Get, func() {
			ui.Text(func() string {
				d := w.current()
				root := a.root.Get()
				name := ""
				if d != nil {
					name = d.title()
				}
				if name != "" && root != "" {
					return name + "  —  " + filepath.Base(root)
				}
				if name != "" {
					return name
				}
				if root != "" {
					return filepath.Base(root) + "  —  MTE"
				}
				return "MTE"
			}).Style(single, s.FontSize(12), s.FontWeight(s.Medium))
		}, func() {
			ui.ButtonBase().Style(fixedRow, s.Justify(s.Center), searchStyle, s.Height(25), s.Gap(7), s.Radius(6), a.themeStyle(tpSearchBtn)).
				Label(loc.QuickOpen()).Tooltip(a.keys.hint(loc.FindByName(), "workbench.quickOpen")).KeepFocus().
				OnClick(func() {
					w.onFocus()
					a.quickOpen()
				}).Children(func() {
				icon(searchIcon, 14).Style(s.Opacity(0.75))
				ui.Text(func() string {
					if root := a.root.Get(); root != "" {
						return filepath.Base(root) + "  —  MTE"
					}
					if d := w.current(); d != nil {
						return d.title() + "  —  MTE"
					}
					return "MTE"
				}).Style(single, s.FontSize(12))
			})
		})
		ui.Row().Style(rightStyle).Children(func() {
			iconButton(mergeWindowIcon, loc.MergeWindowIntoMain(), func() {
				a.mergeAuxWindowIntoMain(w)
			}).Tooltip(loc.MergeWindowIntoMain())
			ui.ButtonBase().Style(tool, a.whenTheme(w.compact.Get, tpTitleMenuOpen)).
				KeepFocus().Label(loc.ToggleCompactMode()).Tooltip(loc.ToggleCompactMode()).
				OnClick(w.toggleCompact).Children(func() {
				ui.Icon(func() *ui.SVG {
					if w.compact.Get() {
						return shrinkIcon.svg()
					}
					return expandIcon.svg()
				}).Style(s.Width(15), s.Height(15), s.NoShrink(true))
			})
			ui.ButtonBase().Style(tool, a.whenTheme(w.alwaysOnTop.Get, tpTitleMenuOpen),
				s.Dynamic(func() s.Attr {
					if w.alwaysOnTop.Get() {
						return s.TextColor(a.palette().link)
					}
					return s.Attr{}
				})).
				KeepFocus().Label(loc.ToggleAlwaysOnTop()).Tooltip(loc.ToggleAlwaysOnTop()).
				OnClick(w.toggleAlwaysOnTop).Children(func() {
				icon(pinnedIcon, 15)
			})
		})
	})
}

func (w *auxWindow) statusbar() {
	a := w.owner
	ui.Row().Style(fixedRow, s.Height(25), s.Padding(0, 10, 0, 10), s.Gap(14), s.FontSize(12),
		a.bg(tpStatusBarBG), a.fg(tpStatusBarFG), s.BorderWidth(1, 0, 0, 0), a.border(tpLine)).Children(func() {
		ui.Text(loc.Opening()).Hidden(func() bool { return !a.loading.Get() })
		ui.DynamicOn(w.currentView, func(view documentView) {
			if view.doc == nil || view.kind == editorPanelView {
				ui.Box().Style(flex)
				return
			}
			a.editorRegistry().paneFor(view.kind).RenderStatus(a, view.doc)
		})
		a.statusNotificationsFor(w)
	})
}

func (w *auxWindow) onFocus() {
	a := w.owner
	if w.closed || !slices.Contains(a.tabs.aux.Peek(), w) {
		return
	}
	a.focusedAux = w
	if a.notifications != nil {
		a.notifications.toastHost.Set(w)
	}
	if g := w.active.Peek(); g != nil {
		a.selectGroup(g)
	}
	if a.manager != nil {
		a.manager.onFocus(a)
	}
}

func (w *auxWindow) onClose(e *mygo.CloseEvent) {
	a := w.owner
	if w.allowClose || w.closed {
		return
	}
	if e.Quitting {
		if a.allowClose || (!a.sessionEnabled() && !hasChanges(a.tabs.Peek())) {
			return
		}
		e.PreventDefault()
		a.onClose(e)
		return
	}
	docs := w.docs()
	last := make([]*document, 0, len(docs))
	for _, d := range docs {
		if d.edit != nil && len(a.tabs.viewsOf(d)) == 1 {
			last = append(last, d)
		}
	}
	if !hasChanges(last) {
		return
	}
	e.PreventDefault()
	run := func() {
		w.onFocus()
		a.guardMany(last, func() {
			w.allowClose = true
			a.closeAuxWindowHandle(w, false)
		})
	}
	if w.win != nil && !w.win.IsDestroyed() {
		w.win.Update(run)
	} else {
		run()
	}
}

func (w *auxWindow) onClosed() {
	if w.closed {
		return
	}
	w.closed = true
	a := w.owner
	var releasedBytes int64
	for _, g := range w.layout.Peek().groups() {
		tabs := g.tabs.Peek()
		for i := len(tabs) - 1; i >= 0; i-- {
			d := tabs[i]
			if d.textModel == nil || len(a.tabs.viewsOf(d)) == 1 {
				releasedBytes += docMemoryBytes(d)
			}
			if !w.suppressHistory && !a.allowClose {
				a.rememberClosed(g, i, d)
			}
			d.releaseResources()
			if a.manager != nil {
				a.manager.wait.onDocClosed(a, d)
			}
		}
		g.tabs.Set(nil)
	}
	a.removeAuxWindow(w)
	if releasedBytes > 0 {
		a.reclaimMemory(releasedBytes)
	}
}

func (a *app) usesNativeTabDrag() bool {
	if a.nativeTabDrag != nil {
		return *a.nativeTabDrag
	}
	return a.win != nil
}

func (a *app) attachTabDrag(tab ui.Element, d *document) {
	tab.Drag(d).OnDragMissed(func(at ui.Point) {
		if a.usesNativeTabDrag() {
			return
		}
		if isOutsideCurrentWindow(at) {
			a.detachTabAt(d, nil)
		}
	})
	if !a.usesNativeTabDrag() {
		return
	}
	tab.DragDataFrom(func() transfer.Data {
		a.draggedTab = d
		a.draggedTabHandled = false
		return transfer.New(transfer.NewItem(transfer.Bytes(mteTabDragFormat, []byte(d.title()))))
	}, transfer.DragOptions{
		Operations:        transfer.Move | transfer.Copy,
		LocalOperations:   transfer.Move | transfer.Copy,
		NoCancelAnimation: true,
		Done: func(res transfer.Result) {
			handled := a.draggedTab == d && a.draggedTabHandled
			if a.draggedTab == d {
				a.draggedTab = nil
				a.draggedTabHandled = false
			}
			if handled || res.Err != nil || !res.Canceled || res.Escaped {
				return
			}
			if a.pointInOwnWindow(res.Point) {
				return
			}
			pt := mygo.Point{X: res.Point.X, Y: res.Point.Y}
			a.detachTabAt(d, &pt)
		},
	})
}

func isOutsideCurrentWindow(at ui.Point) bool {
	sz := ui.Current().Size().Peek()
	if sz.Width <= 0 || sz.Height <= 0 {
		return false
	}
	return at.X < 0 || at.Y < 0 || at.X > sz.Width || at.Y > sz.Height
}

func rectContainsPoint(r mygo.Rectangle, pt image.Point) bool {
	if r.Width <= 0 || r.Height <= 0 {
		return false
	}
	return pt.X >= r.X && pt.X < r.X+r.Width && pt.Y >= r.Y && pt.Y < r.Y+r.Height
}

func (a *app) pointInOwnWindow(pt image.Point) bool {
	if a.win != nil && !a.win.IsDestroyed() {
		if rectContainsPoint(a.win.Bounds(), pt) {
			return true
		}
	}
	for _, w := range a.tabs.aux.Peek() {
		if b, ok := a.auxWindowBounds(w); ok && rectContainsPoint(b, pt) {
			return true
		}
	}
	return false
}

func (a *app) auxWindowBounds(w *auxWindow) (mygo.Rectangle, bool) {
	if w == nil || w.closed {
		return mygo.Rectangle{}, false
	}
	if a.auxHooks != nil && a.auxHooks.bounds != nil {
		return a.auxHooks.bounds(w)
	}
	if w.win != nil && !w.win.IsDestroyed() {
		return w.win.Bounds(), true
	}
	return mygo.Rectangle{}, false
}

func (a *app) canMoveTabToNewWindow(d *document) bool {
	if d == nil || d.panelView != "" {
		return false
	}
	source, _ := a.tabs.locate(d)
	if source == nil {
		return false
	}
	if w := a.tabs.windowOf(source); w != nil {
		if len(w.layout.Peek().groups()) == 1 && len(source.tabs.Peek()) == 1 {
			return false
		}
	}
	return true
}

func (a *app) moveTabToNewWindow(d *document) *auxWindow {
	return a.detachTabAt(d, nil)
}

func (a *app) moveTabToMainWindow(d *document) {
	if d == nil || d.panelView != "" {
		return
	}
	source, _ := a.tabs.locate(d)
	if source == nil || a.tabs.windowOf(source) == nil {
		return
	}
	target := a.tabs.mainActiveGroup()
	if target == nil {
		return
	}
	a.transferTab(d, target, dropCenter, -1, false)
	a.focusMainWindow()
}

func (a *app) mergeAuxWindowIntoMain(w *auxWindow) {
	if w == nil || w.closed {
		return
	}
	target := a.tabs.mainActiveGroup()
	if target == nil {
		return
	}
	var moved []*document
	for _, g := range w.layout.Peek().groups() {
		moved = append(moved, slices.Clone(g.tabs.Peek())...)
	}
	activeDoc := w.current()
	for _, d := range moved {
		a.transferTab(d, target, dropCenter, -1, false)
	}
	if activeDoc != nil {
		if g, i := a.tabs.locate(activeDoc); g != nil {
			g.index.Set(i)
			a.selectGroup(g)
			g.focus()
		}
	}
	a.focusMainWindow()
}

func (a *app) detachTabAt(d *document, screenPt *mygo.Point) *auxWindow {
	if d == nil || d.panelView != "" {
		return nil
	}
	source, from := a.tabs.locate(d)
	if source == nil {
		return nil
	}
	if srcAux := a.tabs.windowOf(source); srcAux != nil {
		if len(srcAux.layout.Peek().groups()) == 1 && len(source.tabs.Peek()) == 1 {
			if screenPt != nil {
				a.moveAuxWindowToDrop(srcAux, *screenPt)
			}
			a.focusAuxWindow(srcAux)
			return srcAux
		}
	}
	a.stopLoad()
	a.closeLSPPeek(d)
	d.preview.Set(false)
	source.remove(from)
	a.tabs.closeEmpty(source)
	return a.openAuxWindowFor(d, screenPt)
}

func (a *app) auxWindowOptions(doc *document, screenPt *mygo.Point) mygo.WindowOptions {
	opts := mygo.WindowOptions{
		Title:           auxWindowTitle(a.root.Peek(), doc),
		Width:           900,
		Height:          640,
		MinWidth:        420,
		MinHeight:       300,
		TitleBarStyle:   mygo.TitleBarHidden,
		TitleBarHeight:  38,
		BackgroundColor: "light-dark(#f8f8f8, #181818)",
	}
	var refBounds mygo.Rectangle
	hasRef := false
	if a.focusedAux != nil {
		refBounds, hasRef = a.auxWindowBounds(a.focusedAux)
	}
	if !hasRef && a.win != nil && !a.win.IsDestroyed() && !a.win.IsFullScreen() && !a.win.IsMaximized() {
		refBounds, hasRef = a.win.Bounds(), true
	}
	if hasRef && refBounds.Width >= opts.MinWidth && refBounds.Height >= opts.MinHeight {
		opts.Width = min(960, max(opts.MinWidth, refBounds.Width*3/4))
		opts.Height = min(700, max(opts.MinHeight, refBounds.Height*3/4))
	}
	if screenPt != nil {
		x := screenPt.X - opts.Width/2
		y := screenPt.Y - 18
		pos := a.clampAuxWindowPos(mygo.Point{X: x, Y: y}, opts.Width, opts.Height, *screenPt)
		opts.Position = &pos
		return opts
	}
	if hasRef {
		pos := a.clampAuxWindowPos(mygo.Point{X: refBounds.X + 36, Y: refBounds.Y + 36}, opts.Width, opts.Height, mygo.Point{X: refBounds.X + refBounds.Width/2, Y: refBounds.Y + refBounds.Height/2})
		opts.Position = &pos
	}
	return opts
}

func (a *app) clampAuxWindowPos(pos mygo.Point, width, height int, anchor mygo.Point) mygo.Point {
	if a.win == nil {
		return pos
	}
	work := mygo.Screen.DisplayNearestPoint(anchor).WorkArea
	if work.Width <= 0 || work.Height <= 0 {
		return pos
	}
	x, y := pos.X, pos.Y
	if x+width > work.X+work.Width {
		x = work.X + work.Width - width
	}
	if y+height > work.Y+work.Height {
		y = work.Y + work.Height - height
	}
	x = max(work.X, x)
	y = max(work.Y, y)
	return mygo.Point{X: x, Y: y}
}

func (a *app) openAuxWindowFor(doc *document, screenPt *mygo.Point) *auxWindow {
	g := newEditorGroup([]*document{doc})
	g.editors = a.editorRegistry()
	w := &auxWindow{
		owner:       a,
		layout:      ui.NewSignal(&editorLayout{group: g}),
		active:      ui.NewSignal(g),
		alwaysOnTop: ui.NewSignal(false),
		compact:     ui.NewSignal(false),
	}
	a.tabs.aux.Set(append(slices.Clone(a.tabs.aux.Peek()), w))
	a.focusedAux = w
	a.tabs.active.Set(g)
	opts := a.auxWindowOptions(doc, screenPt)
	if a.auxHooks != nil && a.auxHooks.open != nil {
		a.auxHooks.open(w, opts)
		return w
	}
	if a.win == nil {
		return w
	}
	opts.Content = ui.View(w.view)
	w.win = mygo.NewWindow(opts)
	w.win.OnClose(w.onClose)
	w.win.OnFocus(w.onFocus)
	w.win.OnClosed(w.onClosed)
	a.syncAuxWindowChrome(w)
	return w
}

func (a *app) syncAuxWindowChrome(w *auxWindow) {
	if w == nil || w.win == nil || w.win.IsDestroyed() {
		return
	}
	if runtime.GOOS != "darwin" {
		w.win.SetWindowButtonsTheme(a.themeSource())
		if menu := a.menu(a.platform()); menu != nil {
			w.win.SetMenu(menu)
		}
	}
}

func (a *app) syncAuxThemes(mode mygo.ThemeSource) {
	if runtime.GOOS == "darwin" {
		return
	}
	for _, w := range a.tabs.aux.Peek() {
		if w != nil && w.win != nil && !w.win.IsDestroyed() {
			w.win.SetWindowButtonsTheme(mode)
		}
	}
}

func (a *app) syncAuxMenus(goos string) {
	if goos == "darwin" {
		return
	}
	for _, w := range a.tabs.aux.Peek() {
		if w != nil && w.win != nil && !w.win.IsDestroyed() {
			if menu := a.menu(goos); menu != nil {
				w.win.SetMenu(menu)
			}
		}
	}
}

func (a *app) moveAuxWindowToDrop(w *auxWindow, screenPt mygo.Point) {
	if w == nil || w.closed {
		return
	}
	width, height := 900, 640
	if b, ok := a.auxWindowBounds(w); ok && b.Width > 0 && b.Height > 0 {
		width, height = b.Width, b.Height
	}
	pos := a.clampAuxWindowPos(
		mygo.Point{X: screenPt.X - width/2, Y: screenPt.Y - 18},
		width, height,
		screenPt,
	)
	if a.auxHooks != nil && a.auxHooks.move != nil {
		a.auxHooks.move(w, pos)
		return
	}
	if w.win != nil && !w.win.IsDestroyed() {
		w.win.SetPosition(pos.X, pos.Y)
	}
}

func (a *app) focusAuxWindow(w *auxWindow) {
	if w == nil || w.closed {
		return
	}
	a.focusedAux = w
	if a.auxHooks != nil && a.auxHooks.focus != nil {
		a.auxHooks.focus(w)
		return
	}
	if w.win != nil && !w.win.IsDestroyed() {
		w.win.Restore()
		w.win.Show()
		w.win.Focus()
	}
}

func (a *app) focusMainWindow() {
	a.focusedAux = nil
	if a.manager != nil {
		a.manager.focus(a)
		return
	}
	if a.win != nil && !a.win.IsDestroyed() {
		a.win.Restore()
		a.win.Show()
		a.win.Focus()
	}
}

func (a *app) focusGroupWindow(g *editorGroup) {
	if w := a.tabs.windowOf(g); w != nil {
		a.focusAuxWindow(w)
		return
	}
	a.focusMainWindow()
}

func (a *app) onMainWindowFocus() {
	a.focusedAux = nil
	if a.notifications != nil {
		a.notifications.toastHost.Set(nil)
	}
	if a.tabs.windowOf(a.tabs.active.Peek()) != nil {
		if main := a.tabs.mainActiveGroup(); main != nil {
			a.tabs.active.Set(main)
		}
	}
}

func (a *app) removeAuxWindow(w *auxWindow) {
	if w == nil {
		return
	}
	list := a.tabs.aux.Peek()
	if i := slices.Index(list, w); i >= 0 {
		a.tabs.aux.Set(slices.Delete(slices.Clone(list), i, i+1))
	}
	if a.focusedAux == w {
		a.focusedAux = nil
	}
	if a.modalHost != nil && a.modalHost.Peek() == w {
		a.quick.open.Set(false)
		a.picker.Set(nil)
		a.modalHost.Set(nil)
	}
	if a.notifications != nil {
		if a.notifications.centerHost.Peek() == w {
			a.notifications.closeCenter()
		}
		if a.notifications.toastHost.Peek() == w {
			a.notifications.toastHost.Set(nil)
		}
	}
	if a.tabs.windowOf(a.tabs.active.Peek()) == w || !a.tabs.containsGroup(a.tabs.active.Peek()) {
		if main := a.tabs.mainActiveGroup(); main != nil {
			a.tabs.active.Set(main)
		}
	}
}

func (a *app) closeAuxWindowHandle(w *auxWindow, deferNative bool) {
	if w == nil {
		return
	}
	if a.auxHooks != nil && a.auxHooks.close != nil {
		a.auxHooks.close(w)
		w.onClosed()
		return
	}
	if w.win == nil || w.win.IsDestroyed() {
		w.onClosed()
		return
	}
	if deferNative {
		win := w.win
		mygo.App.WhenReady(func() {
			if !win.IsDestroyed() {
				win.Close()
			}
		})
		return
	}
	w.win.Close()
}

func (a *app) closeAllAuxWindows() {
	for _, w := range slices.Clone(a.tabs.aux.Peek()) {
		w.allowClose = true
		w.suppressHistory = true
		a.removeAuxWindow(w)
		a.closeAuxWindowHandle(w, false)
	}
}
