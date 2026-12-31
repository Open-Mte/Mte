package app

import (
	"fmt"
	"os"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"

	"mte/internal/loc"
)

const (
	titleMenuMinWidth       = 260
	titleMenuMaxWidth       = 320
	titleOverflowMinWidth   = 148
	titleOverflowMaxWidth   = 180
	titlePrefsMinWidth      = 220
	titlePrefsMaxWidth      = 260
	submenuLayerMargin      = 4
	submenuLayerGap         = 2
	recentMenuMinCap        = 200
	recentMenuMaxCap        = 420
	defaultTitleMenuAnchorX = 38
)

var (
	titleMenuButtonStyle = s.Of(
		action,
		s.Height(24),
		s.PaddingX(7),
		s.FontSize(13),
		s.TextColor(ink),
	)
	titleMenuPanelStyle       = s.Of(s.MinWidth(titleMenuMinWidth), s.Padding(4), s.Radius(6))
	titleOverflowPanelStyle   = s.Of(s.MinWidth(titleOverflowMinWidth), s.Padding(4), s.Radius(6))
	titleMenuItemStyle        = popupMenuItemStyle
	titleMenuAlignedItemStyle = s.PaddingLeft(popupMenuAlignedPadLeft)
	titleMenuSepStyle         = popupMenuSepStyle
)

type titleMenuContext struct {
	parentLeft float32
}

type titleMenuEntry struct {
	label     string
	mnemonic  rune
	key       ui.Key
	hasChecks bool
	build     func(*ui.Menu, titleMenuContext)
}

func (e titleMenuEntry) displayLabel() string {
	if e.mnemonic == 0 || isASCII(e.label) {
		return e.label
	}
	return fmt.Sprintf("%s(%c)", e.label, e.mnemonic)
}

func isASCII(str string) bool {
	for i := 0; i < len(str); i++ {
		if str[i] >= 0x80 {
			return false
		}
	}
	return true
}

func (a *app) showsTitlebarMenu() bool {
	return a.usesPopoverMenus()
}

func (a *app) quit() {
	if a.manager != nil && a.manager.quitApp != nil {
		a.manager.quitApp()
		return
	}
	mygo.App.Quit()
}

type titlebarSpec struct {
	visibleMenus   int
	collapseLayout bool
	searchWidth    float32
}

// computeTitlebarLayout computes VS Code-style responsive titlebar collapsing
// for both Windows/Linux (with in-window menus) and macOS (without in-window
// menus), calibrated to the main window minimum width (740px).
//
// On Windows/Linux, wide windows show all menus inline, medium windows overflow
// trailing menus into "⋯", compact windows collapse all menus into a single
// hamburger menu button ("≡", visibleMenus == 0), and small windows (< ~860px,
// including MinWidth 740px) also collapse the three layout toggles into a
// single layout controls popover button.
// On macOS, small windows (< ~860px, including MinWidth 740px) collapse the
// three layout toggles into the same layout controls popover button.
func computeTitlebarLayout(avail float32, showMenu bool, totalMenus int) titlebarSpec {
	if !showMenu {
		if avail <= 0 || avail >= 820 {
			return titlebarSpec{searchWidth: 410}
		}
		if avail >= 760 {
			return titlebarSpec{searchWidth: min(410, max(280, avail-380))}
		}
		return titlebarSpec{
			collapseLayout: true,
			searchWidth:    max(120, min(340, avail-240)),
		}
	}
	if avail <= 0 {
		return titlebarSpec{visibleMenus: totalMenus, searchWidth: 410}
	}
	switch {
	case avail >= 1000:
		return titlebarSpec{visibleMenus: totalMenus, searchWidth: 410}
	case avail >= 860:
		return titlebarSpec{visibleMenus: totalMenus, searchWidth: min(410, max(260, avail-590))}
	case avail >= 780:
		return titlebarSpec{visibleMenus: min(5, totalMenus), searchWidth: min(300, max(220, avail-555))}
	case avail >= 700:
		return titlebarSpec{visibleMenus: 0, searchWidth: min(360, max(240, avail-300))}
	default:
		return titlebarSpec{
			visibleMenus:   0,
			collapseLayout: true,
			searchWidth:    max(120, min(320, avail-240)),
		}
	}
}

// titleMenuLayout computes how many top-level menus fit directly on the
// Windows/Linux title bar (overflowing the rest into a "⋯" or "≡" button) and
// the width of the centered Quick Open pill.
func titleMenuLayout(avail float32, total int) (visible int, searchW float32) {
	spec := computeTitlebarLayout(avail, true, total)
	return spec.visibleMenus, spec.searchWidth
}

func (a *app) titleBrandIcon() {
	ui.Box().Role(ui.RoleImage).Label("MTE").
		Style(fixedRow, s.Width(24), s.Height(24), s.Justify(s.Center), s.MarginRight(4)).Children(func() {
		icon(appIcon, 17).Style(a.fg(tpLink))
	})
}

func (a *app) titleMenus() []titleMenuEntry {
	return []titleMenuEntry{
		{label: loc.File(), mnemonic: 'F', key: ui.KeyF, hasChecks: true, build: a.buildFileMenu},
		{label: loc.CmdEdit(), mnemonic: 'E', key: ui.KeyE, build: func(m *ui.Menu, _ titleMenuContext) { a.buildEditMenu(m) }},
		{label: loc.CmdSelection(), mnemonic: 'S', key: ui.KeyS, build: func(m *ui.Menu, _ titleMenuContext) { a.buildSelectionMenu(m) }},
		{label: loc.View(), mnemonic: 'V', key: ui.KeyV, hasChecks: true, build: func(m *ui.Menu, _ titleMenuContext) { a.buildViewMenu(m) }},
		{label: loc.CmdGo(), mnemonic: 'G', key: ui.KeyG, build: func(m *ui.Menu, _ titleMenuContext) { a.buildGoMenu(m) }},
		{label: loc.Terminal(), mnemonic: 'T', key: ui.KeyT, build: func(m *ui.Menu, _ titleMenuContext) { a.buildTerminalMenu(m) }},
	}
}

func (a *app) buildTitleMenu(entry titleMenuEntry, m *ui.Menu, anchor ui.Element, fromOverflow bool) {
	anchorX := anchor.Bounds().X
	if anchorX <= 0 {
		anchorX = defaultTitleMenuAnchorX
	}
	parentLeft := anchorX
	if fromOverflow {
		parentLeft = anchorX + titleOverflowMinWidth - 5 + submenuLayerGap
	}
	entry.build(m, titleMenuContext{parentLeft: parentLeft})
	m.MaxWidth(titleMenuMaxWidth).Style(s.MinWidth(titleMenuMinWidth))
	if !entry.hasChecks {
		m.ItemStyle(titleMenuAlignedItemStyle)
	}
}

func recentMenuWidthLimits(winW, parentLeft, parentW float32) (minW, maxW float32) {
	if winW <= 0 {
		return recentMenuMinCap, recentMenuMaxCap
	}
	right := winW - submenuLayerMargin - (parentLeft + parentW + submenuLayerGap)
	left := parentLeft - submenuLayerGap - submenuLayerMargin
	room := max(right, left)
	if room <= 0 {
		return 120, 120
	}
	maxW = min(recentMenuMaxCap, room)
	minW = min(recentMenuMinCap, maxW)
	return minW, maxW
}

func (a *app) titleMenuBar(visibleCount *ui.Memo[int]) {
	menus := a.titleMenus()
	opens := make([]*ui.Signal[bool], len(menus)+1)
	for i := range opens {
		opens[i] = ui.NewSignal(false)
	}
	moreIdx := len(menus)
	switchOnHover := func(idx int) func(bool) {
		return func(in bool) {
			if !in {
				return
			}
			for j, sig := range opens {
				if j != idx && sig.Peek() {
					sig.Set(false)
					opens[idx].Set(true)
					return
				}
			}
		}
	}
	openOnly := func(target int) {
		wasOpen := opens[target].Peek()
		for j, sig := range opens {
			if j != target && sig.Peek() {
				sig.Set(false)
			}
		}
		opens[target].Set(!wasOpen)
	}
	for i, entry := range menus {
		if entry.key == 0 {
			continue
		}
		idx := i
		ui.Shortcut(ui.Alt, entry.key, func() {
			if a.terminalFocused() || a.keys.recording.Peek() || !a.workbenchReady(false) {
				return
			}
			target := idx
			if idx >= visibleCount.Peek() {
				target = moreIdx
			}
			openOnly(target)
		})
	}
	ui.Watch(visibleCount.Get, func(n, _ int) {
		for i := n; i < len(menus); i++ {
			if opens[i].Peek() {
				opens[i].Set(false)
			}
		}
		if n >= len(menus) && opens[moreIdx].Peek() {
			opens[moreIdx].Set(false)
		}
	})
	ui.Row().Role(ui.RoleMenuBar).Label(loc.MenuBar()).Style(fixedRow, s.Gap(2)).Children(func() {
		for i, entry := range menus {
			idx := i
			entry := entry
			open := opens[idx]
			display := entry.displayLabel()
			var btn ui.Element
			btn = ui.ButtonBase().Label(display).KeepFocus().
				Hidden(func() bool { return idx >= visibleCount.Get() }).
				Style(titleMenuButtonStyle, a.whenTheme(open.Get, tpTitleMenuOpen)).
				OnHover(switchOnHover(idx)).
				PopoverMenuButton(func(m *ui.Menu) {
					a.buildTitleMenu(entry, m, btn, false)
				}, ui.PopoverMenuButtonOptions{
					Placement: ui.Placement{Side: ui.SideBottom, Align: s.Start, Offset: 2, SwallowOutside: true},
					Open:      open,
					Panel:     titleMenuPanelStyle,
					Item:      titleMenuItemStyle,
					Separator: titleMenuSepStyle,
				}).Children(func() {
				ui.Text(display).Style(s.NoWrap(true))
			})
		}
		moreOpen := opens[moreIdx]
		var moreBtn ui.Element
		moreBtn = ui.ButtonBase().Label(loc.MoreMenus()).Tooltip(func() string {
			if visibleCount.Get() == 0 {
				return loc.MenuBar()
			}
			return loc.MoreMenus()
		}).KeepFocus().
			Hidden(func() bool { return visibleCount.Get() >= len(menus) }).
			Style(tool, s.TextColor(ink), a.whenTheme(moreOpen.Get, tpTitleMenuOpen)).
			OnHover(switchOnHover(moreIdx)).
			PopoverMenuButton(func(m *ui.Menu) {
				m.MaxWidth(titleOverflowMaxWidth)
				start := min(max(visibleCount.Get(), 0), len(menus))
				for _, entry := range menus[start:] {
					entry := entry
					m.Submenu(entry.displayLabel(), func(sub *ui.Menu) {
						a.buildTitleMenu(entry, sub, moreBtn, true)
					})
				}
			}, ui.PopoverMenuButtonOptions{
				Placement: ui.Placement{Side: ui.SideBottom, Align: s.Start, Offset: 2, SwallowOutside: true},
				Open:      moreOpen,
				Panel:     titleOverflowPanelStyle,
				Item:      titleMenuItemStyle,
				Separator: titleMenuSepStyle,
			}).Children(func() {
			ui.Icon(func() *ui.SVG {
				if visibleCount.Get() == 0 {
					return menuIcon.svg()
				}
				return searchMoreIcon.svg()
			}).Style(s.Width(16), s.Height(16), s.NoShrink(true))
		})
	})
}

func (a *app) titleMenuItem(m *ui.Menu, label, id string, disabled bool) *ui.MenuItem {
	it := m.Item(label).Disabled(disabled)
	if hint := a.keys.text(id); hint != "" {
		it.Trailing(hint)
	}
	return it.OnClick(func() { a.runWorkbench(id) })
}

func (a *app) titleEditorMenuItem(m *ui.Menu, label string, cmd editor.Command, enabled bool) {
	it := m.Item(label).Disabled(!enabled)
	if hint := a.keys.text(editorKeyID(cmd)); hint != "" {
		it.Trailing(hint)
	}
	it.OnClick(func() { a.runEditorMenuCommand(cmd) })
}

func (a *app) buildFileMenu(m *ui.Menu, ctx titleMenuContext) {
	actions := a.desktopActions()
	item := func(label, id string) *ui.MenuItem {
		return a.titleMenuItem(m, label, id, actions.disabled(id))
	}
	item(loc.NewUntitled(), "workbench.newUntitled")
	item(loc.NewWindow(), "workbench.newWindow")
	m.Separator()
	item(loc.OpenFileMenu(), "workbench.openFile")
	item(loc.OpenFolderMenu(), "workbench.openFolder")
	item(loc.OpenFolderNewWindow(), "workbench.openFolderNewWindow")
	m.Submenu(loc.OpenRecent(), func(sub *ui.Menu) {
		a.buildRecentMenu(sub, ctx.parentLeft)
	})
	m.Separator()
	item(loc.Save(), "workbench.save")
	item(loc.SaveAs(), "workbench.saveAs")
	item(loc.SaveAll(), "workbench.saveAll")
	m.Separator()
	item(loc.AutoSave(), "workbench.autoSave").Checked(actions.auto)
	m.Submenu(loc.CmdPreferences(), a.buildPreferencesMenu)
	m.Separator()
	item(loc.CloseTab(), "workbench.close")
	item(loc.CloseOthers(), "workbench.closeOthers")
	item(loc.CloseRight(), "workbench.closeRight")
	item(loc.CloseSaved(), "workbench.closeSaved")
	item(loc.CloseAll(), "workbench.closeAll")
	item(loc.ReopenClosed(), "workbench.reopenClosed")
	item(loc.CloseFolder(), "workbench.closeFolder")
	item(loc.CmdCloseWindow(), "workbench.closeWindow")
	m.Separator()
	exit := m.Item(loc.Exit()).OnClick(a.quit)
	if a.platform() == "linux" {
		exit.Trailing("Ctrl+Q")
	}
}

func (a *app) buildPreferencesMenu(m *ui.Menu) {
	m.MaxWidth(titlePrefsMaxWidth).Style(s.MinWidth(titlePrefsMinWidth))
	a.titleMenuItem(m, loc.AppSettings(), "workbench.settings", false)
	a.titleMenuItem(m, loc.KeyboardShortcuts(), "workbench.keys", false)
	m.Item(loc.Snippets()).OnClick(func() {
		if a.canRunMenu(false) {
			a.configureSnippets()
		}
	})
	m.Item(loc.LspConfigureServers()).OnClick(func() {
		if a.canRunMenu(false) {
			a.openSettingsAt(lspServers)
		}
	})
	if a.trust != nil {
		m.Item(loc.WorkspaceTrustManage()).OnClick(func() {
			if a.canRunMenu(false) {
				a.openWorkspaceTrust()
			}
		})
	}
	m.Separator()
	m.Submenu(loc.Themes(), func(sub *ui.Menu) {
		sub.Item(loc.ColorTheme()).OnClick(func() {
			if a.canRunMenu(false) {
				a.openThemePicker()
			}
		})
		sub.Item(loc.FileIconTheme()).OnClick(func() {
			if a.canRunMenu(false) {
				a.openIconThemePicker()
			}
		})
	})
	m.Item(loc.DisplayLanguage()).OnClick(func() {
		if a.canRunMenu(false) {
			a.openSettingsAt(displayLanguage)
		}
	})
	if a.baseStore().Dir != "" {
		m.Separator()
		m.Submenu(loc.Profiles(), a.buildProfilesMenu)
	}
}

func (a *app) buildRecentMenu(m *ui.Menu, parentLeft float32) {
	var winW float32
	if c := ui.Current(); c != nil {
		winW = c.Size().Peek().Width
	}
	minW, maxW := recentMenuWidthLimits(winW, parentLeft, titleMenuMaxWidth)
	m.MaxWidth(maxW).Style(s.MinWidth(minW))
	var paths []string
	if a.history != nil && a.history.recent != nil {
		for _, entry := range a.history.recent.Get() {
			paths = append(paths, entry.Path)
		}
	}
	if len(paths) == 0 {
		m.Item(loc.EmptyHistory()).Disabled(true)
		return
	}
	home, _ := os.UserHomeDir()
	limit := min(10, len(paths))
	for _, p := range paths[:limit] {
		path := p
		m.Item(formatRecentMenuLabel(path, home)).Tooltip(path).OnClick(func() {
			if a.canRunMenu(false) {
				a.openPath(path)
			}
		})
	}
	m.Separator()
	m.Item(loc.MoreEllipsis()).OnClick(func() {
		if a.canRunMenu(false) {
			a.openRecentPicker(false)
		}
	})
	m.Item(loc.ClearHistory()).OnClick(a.clearHistory)
}

func (a *app) buildEditMenu(m *ui.Menu) {
	d := a.current()
	hasCSV := d != nil && d.edit != nil && d.peekKind() == editorCSV
	hasEdit := d != nil && d.edit != nil && !d.showingPreview()
	hasDiff := d != nil && d.diff != nil
	hasDoc := hasEdit || hasDiff || hasCSV
	editable := (hasEdit || hasCSV) && !d.edit.ReadOnly || hasDiff && d.diff.Editable
	var activeBuf *editor.Buffer
	if (hasEdit || hasCSV) && !d.edit.ReadOnly {
		activeBuf = d.edit.Buffer
	} else if hasDiff && d.diff.Editable && d.diff.New != nil {
		activeBuf = d.diff.New
	}
	canUndo := activeBuf != nil && activeBuf.CanUndo()
	canRedo := activeBuf != nil && activeBuf.CanRedo()
	undoLabel := loc.CmdUndo()
	if canUndo {
		if step := activeBuf.UndoName(); step != "" {
			undoLabel = loc.CmdUndoNamed(step)
		}
	}
	redoLabel := loc.CmdRedo()
	if canRedo {
		if step := activeBuf.RedoName(); step != "" {
			redoLabel = loc.CmdRedoNamed(step)
		}
	}

	a.titleEditorMenuItem(m, undoLabel, editor.Undo, canUndo)
	a.titleEditorMenuItem(m, redoLabel, editor.Redo, canRedo)
	m.Separator()
	a.titleEditorMenuItem(m, loc.Cut(), editor.Cut, editable)
	a.titleEditorMenuItem(m, loc.Copy(), editor.Copy, hasDoc)
	a.titleEditorMenuItem(m, loc.Paste(), editor.Paste, editable)
	m.Separator()
	a.titleEditorMenuItem(m, loc.CmdFind(), editor.Find, hasEdit || hasDiff)
	a.titleEditorMenuItem(m, loc.CmdReplace(), editor.FindReplace, hasEdit && !d.edit.ReadOnly || hasDiff && d.diff.Editable)
	m.Separator()
	a.titleMenuItem(m, loc.FindInFiles(), "workbench.find", false)
	a.titleMenuItem(m, loc.KeyReplaceFiles(), "workbench.replace", false)
	m.Separator()
	canLineComment := hasEdit && !d.edit.ReadOnly && d.edit.Buffer.Language() != nil && d.edit.Buffer.Language().LineComment != ""
	canBlockComment := hasEdit && !d.edit.ReadOnly && d.edit.Buffer.Language() != nil && d.edit.Buffer.Language().BlockComment[0] != ""
	a.titleEditorMenuItem(m, loc.CmdToggleComment(), editor.ToggleComment, canLineComment)
	a.titleEditorMenuItem(m, loc.CmdToggleBlockComment(), editor.ToggleBlockComment, canBlockComment)
}

func (a *app) buildSelectionMenu(m *ui.Menu) {
	d := a.current()
	hasCSV := d != nil && d.edit != nil && d.peekKind() == editorCSV
	hasEdit := d != nil && d.edit != nil && !d.showingPreview()
	hasDiff := d != nil && d.diff != nil
	hasDoc := hasEdit || hasDiff
	editable := hasEdit && !d.edit.ReadOnly || hasDiff && d.diff.Editable

	a.titleEditorMenuItem(m, loc.CmdSelectAll(), editor.SelectAll, hasDoc || hasCSV)
	a.titleEditorMenuItem(m, loc.CmdExpandSelection(), editor.SelectLarger, hasDoc)
	a.titleEditorMenuItem(m, loc.CmdShrinkSelection(), editor.SelectSmaller, hasDoc)
	m.Separator()
	a.titleEditorMenuItem(m, loc.CmdDuplicateLinesUp(), editor.DuplicateLinesUp, editable)
	a.titleEditorMenuItem(m, loc.CmdDuplicateLinesDown(), editor.DuplicateLinesDown, editable)
	a.titleEditorMenuItem(m, loc.CmdMoveLinesUp(), editor.MoveLinesUp, editable)
	a.titleEditorMenuItem(m, loc.CmdMoveLinesDown(), editor.MoveLinesDown, editable)
	a.titleEditorMenuItem(m, loc.CmdDuplicateSelection(), editor.DuplicateSelection, editable)
	m.Separator()
	a.titleEditorMenuItem(m, loc.CmdAddCursorAbove(), editor.AddCursorAbove, hasEdit)
	a.titleEditorMenuItem(m, loc.CmdAddCursorBelow(), editor.AddCursorBelow, hasEdit)
	a.titleEditorMenuItem(m, loc.CmdSplitSelection(), editor.SplitSelectionIntoLines, hasEdit)
	a.titleEditorMenuItem(m, loc.CmdSelectNext(), editor.SelectNext, hasEdit)
	a.titleEditorMenuItem(m, loc.CmdSelectPrevious(), editor.SelectPrevious, hasEdit)
	a.titleEditorMenuItem(m, loc.CmdSelectAllMatches(), editor.SelectAllMatches, hasEdit)
}

func (a *app) runEditorMenuCommand(cmd editor.Command) {
	if !a.canRunMenu(false) {
		return
	}
	d := a.current()
	if d == nil {
		return
	}
	if d.edit != nil && d.peekKind() == editorCSV && d.csv != nil {
		c := ui.Current()
		switch cmd {
		case editor.Undo:
			d.csv.undo()
		case editor.Redo:
			d.csv.redo()
		case editor.Cut:
			d.csv.cut(c)
		case editor.Copy:
			d.csv.copy(c)
		case editor.Paste:
			d.csv.paste(c)
		case editor.SelectAll:
			d.csv.selectAll()
		}
		return
	}
	if d.showingPreview() {
		return
	}
	if d.diff != nil {
		d.diff.Focus()
		d.diff.Run(cmd)
		return
	}
	if d.edit != nil {
		a.activeEditor().Focus()
		if cmd == editor.ToggleSoftWrap {
			d.setWrap(!d.edit.SoftWrap)
			return
		}
		d.edit.Run(cmd)
	}
}

func (a *app) buildViewMenu(m *ui.Menu) {
	actions := a.desktopActions()
	item := func(label, id string) *ui.MenuItem {
		return a.titleMenuItem(m, label, id, actions.disabled(id))
	}
	d := a.current()
	hasEdit := d != nil && d.edit != nil && !d.showingPreview()
	pin := loc.PinTab()
	if actions.pinned {
		pin = loc.UnpinTab()
	}
	item(loc.QuickCommands()+"…", "workbench.commands")
	m.Separator()
	item(loc.Explorer(), "workbench.explorer")
	item(loc.Search(), "workbench.find")
	item(loc.SourceControl(), "workbench.git")
	m.Separator()
	item(loc.ToggleSidebar(), "workbench.sidebar")
	item(loc.ToggleTerminal(), "workbench.terminal")
	m.Item(loc.LspShowProblems()).OnClick(func() {
		if a.canRunMenu(false) {
			a.toggleProblemsPanel()
		}
	})
	m.Item(loc.OutputShow()).OnClick(func() {
		if a.canRunMenu(false) {
			a.toggleOutputPanel()
		}
	})
	m.Separator()
	wrap := m.Item(loc.WordWrap()).Disabled(!hasEdit).Checked(hasEdit && d.edit.SoftWrap).OnClick(func() {
		a.runEditorMenuCommand(editor.ToggleSoftWrap)
	})
	if hint := a.keys.text(editorKeyID(editor.ToggleSoftWrap)); hint != "" {
		wrap.Trailing(hint)
	}
	item(pin, "workbench.pin")
	m.Separator()
	item(loc.ToggleAlwaysOnTop(), "workbench.alwaysOnTop").Checked(actions.alwaysOnTop)
	m.Item(loc.CmdFullScreen()).Trailing("F11").Disabled(a.win == nil).OnClick(func() {
		if a.win != nil {
			a.win.ToggleFullScreen()
		}
	})
}

func (a *app) buildGoMenu(m *ui.Menu) {
	actions := a.desktopActions()
	item := func(label, id string) *ui.MenuItem {
		return a.titleMenuItem(m, label, id, actions.disabled(id))
	}
	d := a.current()
	hasTextDoc := d != nil && !d.showingPreview()
	hasEdit := hasTextDoc && d.edit != nil
	item(loc.GoBack(), "workbench.goBack")
	item(loc.GoForward(), "workbench.goForward")
	item(loc.GoLastEdit(), "workbench.lastEdit")
	m.Separator()
	item(loc.QuickFiles(), "workbench.quickOpen")
	m.Item(loc.QuickSymbol()).Disabled(!hasTextDoc).OnClick(func() {
		if a.canRunMenu(false) {
			a.quickMode("@")
		}
	})
	m.Item(loc.QuickWorkspaceSymbol()).Disabled(a.root.Get() == "").OnClick(func() {
		if a.canRunMenu(false) {
			a.quickMode("#")
		}
	})
	a.titleEditorMenuItem(m, loc.CmdGoToDefinition(), editor.GoToDefinition, hasEdit && d.edit.OnDefinition != nil)
	m.Item(loc.LspGoToTypeDefinition()).Disabled(!hasEdit).OnClick(func() {
		if a.canRunMenu(false) {
			a.goToLSPTypeDefinition(d)
		}
	})
	refsItem := m.Item(loc.LspFindReferences()).Disabled(!hasEdit).OnClick(func() {
		if a.canRunMenu(false) {
			a.findLSPReferences(d)
		}
	})
	if hint := a.keys.text("workbench.lsp.references"); hint != "" {
		refsItem.Trailing(hint)
	}
	jump := m.Item(loc.QuickJump()).Disabled(!hasTextDoc).OnClick(func() {
		if a.canRunMenu(false) {
			a.startJump()
		}
	})
	if hint := a.keys.text("editor.goToLine"); hint != "" {
		jump.Trailing(hint)
	}
	m.Separator()
	m.Item(loc.LspNextProblem()).Disabled(!hasEdit).OnClick(func() {
		if a.canRunMenu(false) {
			a.jumpDiagnostic(d, true)
		}
	})
	m.Item(loc.LspPreviousProblem()).Disabled(!hasEdit).OnClick(func() {
		if a.canRunMenu(false) {
			a.jumpDiagnostic(d, false)
		}
	})
}

func (a *app) buildTerminalMenu(m *ui.Menu) {
	actions := a.desktopActions()
	item := func(label, id string) *ui.MenuItem {
		return a.titleMenuItem(m, label, id, actions.disabled(id))
	}
	item(loc.NewTerminal(), "workbench.newTerminal")
	split := m.Item(loc.SplitTerminal()).OnClick(func() {
		if a.canRunMenu(false) {
			a.splitTerminal()
		}
	})
	if hint := a.keys.text("terminal.split"); hint != "" {
		split.Trailing(hint)
	}
	m.Separator()
	item(loc.ToggleTerminal(), "workbench.terminal")
}
