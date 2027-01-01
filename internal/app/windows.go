package app

import (
	"log"
	"maps"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"mte/internal/languages"
	"mte/internal/loc"
	"mte/internal/pathutil"
	"mte/internal/settings"
	"mte/internal/textfile"
)

type windowLaunch struct {
	root           string
	files          []string
	fileTargets    []cliFileTarget
	diffs          []cliDiffTarget
	stdinFiles     []string
	restoreSession bool
}

type windowManager struct {
	store             settings.Store
	history           *openHistory
	wait              *waitTracker
	windows           []*app
	active            *app
	emptySessionOwner *app
	continuingQuit    bool
	pendingConfig     chan struct{}
	goos              string
	availableUpdate   string
	updater           *updateService
	reclaimer         *memoryReclaimer
	bootLangs         *languages.Registry
	bootLangErrs      []error
	bootLangsDone     chan struct{}
	bootPreload       *bootPreload
	themeSource       mygo.ThemeSource
	themeSourceSet    bool
	appMenuSynced     bool

	setLocale       func(string)
	setAppMenu      func(*mygo.Menu)
	setDockMenu     func(*mygo.Menu)
	setJumpList     func([]mygo.JumpListTask) error
	focusApp        func()
	setThemeSource  func(mygo.ThemeSource)
	quitApp         func()
	checkUpdates    func()
	setAutoCheck    func(bool)
	setAutoDownload func(bool)
	chooseFolder    func(parent *mygo.Window, defaultPath string, done func(string))

	// Hooks overridden in headless tests.
	openWindow        func(a *app, opts mygo.WindowOptions, restoreSession bool, files []string)
	focusWindow       func(a *app)
	closeWindow       func(a *app)
	updateTitle       func(a *app, title string)
	setWinMenu        func(a *app, menu *mygo.Menu)
	setWinTheme       func(a *app, mode mygo.ThemeSource)
	setWinAlwaysOnTop func(a *app, on bool)
	runOnWindow       func(a *app, fn func())
}

func newWindowManager(store settings.Store, history *openHistory) *windowManager {
	m := &windowManager{
		store:          store,
		history:        history,
		wait:           newWaitTracker(),
		goos:           runtime.GOOS,
		setLocale:      mygo.App.SetLocale,
		setAppMenu:     mygo.App.SetMenu,
		setDockMenu:    mygo.App.Dock.SetMenu,
		setJumpList:    mygo.App.JumpList.SetTasks,
		focusApp:       mygo.App.Focus,
		setThemeSource: mygo.Theme.SetSource,
		quitApp:        mygo.App.Quit,
	}
	m.chooseFolder = func(parent *mygo.Window, defaultPath string, done func(string)) {
		opts := mygo.OpenDialogOptions{
			Parent:      parent,
			Title:       loc.OpenFolder(),
			ButtonLabel: loc.Open(),
			Directory:   true,
			DefaultPath: defaultPath,
		}
		go func() {
			paths, err := mygo.Dialog.Open(opts)
			if err != nil || len(paths) == 0 {
				return
			}
			mygo.App.WhenReady(func() { done(paths[0]) })
		}()
	}
	m.openWindow = func(a *app, opts mygo.WindowOptions, restoreSession bool, files []string) {
		opts.Content = ui.View(a.view)
		a.win = mygo.NewWindow(opts)
		a.win.OnClose(a.onClose)
		a.win.OnFocus(func() {
			a.onMainWindowFocus()
			m.onFocus(a)
		})
		a.win.OnClosed(func() { m.onClosed(a) })
		m.syncTheme(a)
		m.syncMenuFor(a)
		if restoreSession || len(files) > 0 || len(a.pendingInitialTasks) > 0 {
			a.win.Update(func() {
				a.startInitialFiles(restoreSession, files)
			})
		}
	}
	m.focusWindow = func(a *app) {
		if a == nil || a.win == nil || a.win.IsDestroyed() {
			return
		}
		a.win.Restore()
		a.win.Show()
		a.win.Focus()
	}
	m.closeWindow = func(a *app) {
		if a == nil || a.win == nil || a.win.IsDestroyed() {
			return
		}
		a.win.Close()
	}
	m.updateTitle = func(a *app, title string) {
		if a != nil && a.win != nil && !a.win.IsDestroyed() {
			a.win.SetTitle(title)
		}
	}
	m.setWinMenu = func(a *app, menu *mygo.Menu) {
		if a != nil && a.win != nil && !a.win.IsDestroyed() {
			a.win.SetMenu(menu)
		}
	}
	m.setWinTheme = func(a *app, mode mygo.ThemeSource) {
		// On macOS, SetWindowButtonsTheme is a no-op in MyGo's darwin backend,
		// but calling it enters w.do -> w.settleShow and prematurely shows the
		// window before the first Metal frame is rendered.
		if runtime.GOOS == "darwin" {
			return
		}
		if a != nil && a.win != nil && !a.win.IsDestroyed() {
			a.win.SetWindowButtonsTheme(mode)
		}
	}
	m.setWinAlwaysOnTop = func(a *app, on bool) {
		if a != nil && a.win != nil && !a.win.IsDestroyed() {
			a.win.SetAlwaysOnTop(on)
		}
	}
	m.runOnWindow = func(a *app, fn func()) {
		if a == nil || a.win == nil || a.win.IsDestroyed() {
			return
		}
		a.win.Update(fn)
	}
	return m
}

func windowTitle(root, brand string) string {
	if root != "" {
		return filepath.Base(root) + " — " + brand
	}
	return brand
}

func parseLaunchArgs(args []string, workingDir string) (paths []string, newWindow bool) {
	req, _ := parseCLIArgs(args, workingDir)
	for _, t := range req.targets {
		paths = append(paths, t.path)
	}
	return paths, req.windowMode == cliWindowNew
}

func (h *openHistory) startWindows(args []string, workingDir string) []windowLaunch {
	req, _ := parseCLIArgs(args, workingDir)
	return h.startWindowsFromRequest(req)
}

func (m *windowManager) windowOptions(root string) mygo.WindowOptions {
	opts := mygo.WindowOptions{
		// Title is set once the app exists: the admin brand lives on it.
		Width:           1180,
		Height:          760,
		MinWidth:        740,
		MinHeight:       430,
		TitleBarStyle:   mygo.TitleBarHidden,
		TitleBarHeight:  38,
		BackgroundColor: "light-dark(#f8f8f8, #181818)",
	}
	if len(m.windows) == 0 {
		opts.StateKey = "main"
		return opts
	}
	if m.active != nil && m.active.win != nil && !m.active.win.IsDestroyed() &&
		!m.active.win.IsFullScreen() && !m.active.win.IsMaximized() {
		b := m.active.win.Bounds()
		if b.Width >= opts.MinWidth && b.Height >= opts.MinHeight {
			opts.Width, opts.Height = b.Width, b.Height
			x, y := b.X+28, b.Y+28
			if work := mygo.Screen.DisplayMatching(b).WorkArea; work.Width > 0 && work.Height > 0 {
				if x+opts.Width > work.X+work.Width {
					x = work.X + 28
				}
				if y+opts.Height > work.Y+work.Height {
					y = work.Y + 28
				}
				x = max(work.X, x)
				y = max(work.Y, y)
			}
			opts.Position = &mygo.Point{X: x, Y: y}
		}
	}
	return opts
}

func (m *windowManager) findByRoot(root string) *app {
	if root == "" {
		return nil
	}
	clean := filepath.Clean(root)
	for _, w := range m.windows {
		if r := w.root.Peek(); r != "" && pathutil.Same(r, clean) {
			return w
		}
	}
	return nil
}

func (m *windowManager) findContaining(path string) *app {
	clean := filepath.Clean(path)
	var best *app
	bestLen := -1
	for _, w := range m.windows {
		r := w.root.Peek()
		if r != "" && pathInside(clean, r) && len(r) > bestLen {
			best = w
			bestLen = len(r)
		}
	}
	return best
}

func (m *windowManager) ownsEmptySession(a *app) bool {
	return m.emptySessionOwner == a
}

func (m *windowManager) claimEmptySession(a *app) {
	if m.emptySessionOwner == nil {
		m.emptySessionOwner = a
	}
}

func (m *windowManager) releaseEmptySession(a *app) {
	if m.emptySessionOwner == a {
		m.emptySessionOwner = nil
	}
}

func (m *windowManager) open(root string, files []string, restoreSession bool) *app {
	tasks := make([]cliOpenTask, len(files))
	for i, f := range files {
		tasks[i] = cliOpenTask{file: cliFileTarget{path: f}}
	}
	return m.openWithTasks(root, tasks, restoreSession)
}

func (m *windowManager) openWithTasks(root string, tasks []cliOpenTask, restoreSession bool) *app {
	if root != "" {
		root = pathutil.Spelling(filepath.Clean(root))
		if existing := m.findByRoot(root); existing != nil {
			m.focus(existing)
			if len(tasks) > 0 {
				m.dispatchCLITasks(existing, tasks)
			}
			return existing
		}
	} else if m.emptySessionOwner != nil {
		restoreSession = false
	}

	m.waitConfig()
	opts := m.windowOptions(root)
	langs, langErrs := m.takeBootLanguages()
	a := newWorkbenchWithLanguages(root, m.history, langs, langErrs)
	a.manager = m
	a.setLocale = m.setLocale
	opts.Title = windowTitle(root, a.titlebarBrand())
	if m.availableUpdate != "" {
		a.updateAvailable.Set(m.availableUpdate)
	}
	if m.store.Dir != "" {
		a.session.busy = ui.NewSignal(false)
	}
	if root == "" && restoreSession {
		m.claimEmptySession(a)
	}
	m.windows = append(m.windows, a)
	m.active = a
	if root != "" || len(tasks) > 0 || len(m.history.recent.Peek()) > 0 {
		go a.iconTheme.prewarm()
	}
	restoreSession, tasks = m.applyReadyBootPreloadTasks(a, root, restoreSession, tasks)
	a.pendingInitialTasks = tasks
	files := make([]string, 0, len(tasks))
	for _, t := range tasks {
		if t.file.path != "" {
			files = append(files, t.file.path)
		}
	}
	m.openWindow(a, opts, restoreSession, files)
	return a
}

// applyReadyBootPreloadTasks consumes already-finished boot session/file preloads
// before window mount so the very first rendered frame displays the target
// file directly without flashing the welcome screen or an "Opening..." dialog.
func (m *windowManager) applyReadyBootPreloadTasks(a *app, root string, restoreSession bool, tasks []cliOpenTask) (bool, []cliOpenTask) {
	if m.bootPreload == nil {
		return restoreSession, tasks
	}
	if restoreSession && a.sessionEnabled() && a.session.pending == nil {
		bs, ok := m.bootPreload.tryTakeReadySession(root)
		if !ok || bs.err != nil || bs.snapshot != nil {
			return restoreSession, tasks
		}
		if root == a.gitRoot() && a.git.Peek() == nil && a.gitError.Peek() == nil {
			a.gitHint = bs.maybeGit
		}
		restoreSession = false
	}
	if restoreSession || len(tasks) != 1 || tasks[0].file.path == "" || tasks[0].diff.left != "" || tasks[0].stdinFile != "" {
		return restoreSession, tasks
	}
	task := tasks[0]
	pre := m.bootPreload.takeFile(task.file.path, a.preferredEncoding(), true)
	if pre == nil || pre.err != nil || pre.buffer == nil || pre.file == nil {
		return restoreSession, tasks
	}
	if a.isStandaloneFile(pre.path) {
		a.history.remember(pre.path, false)
	}
	pre.buffer.SetLanguage(a.languageForText(pre.path, pre.head))
	pre.head = ""
	doc := &document{
		path:      pre.path,
		textModel: &textModel{file: pre.file, buffer: pre.buffer},
		edit:      a.textEditor(pre.path, pre.buffer),
	}
	a.initTextDocument(doc, nil)
	if task.file.line == 0 {
		if target := a.resolveEditorForPath(pre.path); a.editorRegistry().isTextBacked(target, pre.path) {
			doc.setEditorKind(target)
		}
	}
	pos := filePosition{line: task.file.line, characterColumn: task.file.col}
	a.addTab(doc, pos.line, pos.column(pre.buffer), false, nil)
	if task.wait != nil {
		task.wait.trackDoc(a, doc)
		task.wait.donePending()
	}
	a.reclaimAfterFileLoad(doc.file, docMemoryBytes(doc))
	return false, nil
}

func (m *windowManager) takeBootFile(path string, preferred textfile.Encoding) *bootFilePreload {
	if m == nil || m.bootPreload == nil {
		return nil
	}
	return m.bootPreload.takeFile(path, preferred, false)
}

func (m *windowManager) preloadBootLanguages(configDir string) {
	done := make(chan struct{})
	m.bootLangsDone = done
	go func() {
		defer close(done)
		m.bootLangs, m.bootLangErrs = languages.New(configDir)
	}()
}

func (m *windowManager) takeBootLanguages() (*languages.Registry, []error) {
	if m.bootLangsDone != nil {
		<-m.bootLangsDone
		m.bootLangsDone = nil
	}
	langs, errs := m.bootLangs, m.bootLangErrs
	m.bootLangs, m.bootLangErrs = nil, nil
	return langs, errs
}

func (m *windowManager) openNewWindow() *app {
	return m.open("", nil, false)
}

func (m *windowManager) focus(a *app) {
	if a == nil {
		return
	}
	m.active = a
	m.focusWindow(a)
	m.syncMenu()
	m.syncTheme(a)
}

func (m *windowManager) openInNewWindow(path string) *app {
	info, err := os.Stat(path)
	if err != nil {
		if os.IsNotExist(err) {
			m.history.relocate(path, "")
		}
		return nil
	}
	if info.IsDir() {
		w := m.open(path, nil, true)
		m.history.remember(w.root.Peek(), true)
		return w
	}
	if owner := m.findContaining(path); owner != nil {
		m.focus(owner)
		m.runOnWindow(owner, func() { owner.openPath(path) })
		return owner
	}
	w := m.open(filepath.Dir(path), []string{path}, true)
	m.history.remember(w.root.Peek(), true)
	return w
}

func (m *windowManager) openExternalPath(path string) {
	info, err := os.Stat(path)
	if err != nil {
		if os.IsNotExist(err) {
			m.history.relocate(path, "")
		}
		return
	}
	if info.IsDir() {
		if existing := m.findByRoot(path); existing != nil {
			m.history.remember(existing.root.Peek(), true)
			m.focus(existing)
			return
		}
		if m.active != nil && m.active.isEmptyReusable() {
			target := m.active
			m.focus(target)
			m.runOnWindow(target, func() {
				if target.canRunMenu(false) {
					target.openPath(path)
				}
			})
			return
		}
		w := m.open(path, nil, true)
		m.history.remember(w.root.Peek(), true)
		return
	}
	if owner := m.findContaining(path); owner != nil {
		m.focus(owner)
		m.runOnWindow(owner, func() {
			if owner.canRunMenu(false) {
				owner.openPath(path)
			}
		})
		return
	}
	if m.active != nil {
		target := m.active
		m.focus(target)
		m.runOnWindow(target, func() {
			if target.canRunMenu(false) {
				target.openPath(path)
			}
		})
		return
	}
	w := m.open(filepath.Dir(path), []string{path}, true)
	m.history.remember(w.root.Peek(), true)
}

func (m *windowManager) handleSecondInstance(args []string, workingDir string) {
	req, err := parseCLIArgs(args, workingDir)
	if err != nil {
		return
	}
	m.handleCLIRequest(req)
}

func (m *windowManager) onActivate(hasVisibleWindows bool) {
	if !hasVisibleWindows && len(m.windows) == 0 {
		m.openNewWindow()
	}
}

func (m *windowManager) onFocus(a *app) {
	if !slices.Contains(m.windows, a) {
		return
	}
	changed := m.active != a
	m.active = a
	m.syncTheme(a)
	if m.goos == "darwin" && (changed || !m.appMenuSynced) {
		m.syncMenu()
	}
}

func (m *windowManager) openRoots() []string {
	roots := make([]string, 0, len(m.windows))
	for _, w := range m.windows {
		roots = append(roots, w.root.Peek())
	}
	return roots
}

func (m *windowManager) onBeforeQuit(e *mygo.QuitEvent) {
	if !m.continuingQuit && len(m.windows) > 0 {
		m.history.saveWindows(m.openRoots())
	}
}

func (m *windowManager) onQuitCanceled() {
	if !m.continuingQuit {
		return
	}
	// If no window is actively closing or showing a confirmation dialog,
	// the quit was cancelled rather than paused for async session saving.
	for _, w := range m.windows {
		if w.session.closing || w.confirm.Peek() || hasSaving(w.tabs.Peek()) {
			return
		}
	}
	m.continuingQuit = false
}

func (m *windowManager) onClosed(a *app) {
	a.closeAllAuxWindows()
	m.wait.onWindowClosed(a)
	// If the last window closed individually (not via Cmd+Q), remember it so
	// the next launch restores that workspace instead of an empty list.
	if !m.continuingQuit && len(m.windows) == 1 && m.windows[0] == a {
		m.history.saveWindows([]string{a.root.Peek()})
	}
	m.releaseEmptySession(a)
	if i := slices.Index(m.windows, a); i >= 0 {
		m.windows = slices.Delete(m.windows, i, i+1)
	}
	if m.active == a {
		if len(m.windows) > 0 {
			m.active = m.windows[len(m.windows)-1]
		} else {
			m.active = nil
		}
	}
	if a.session.pending != nil {
		<-a.session.pending
	}
	a.searchOptions.history.wait()
	a.dock.waitSave()
	a.prefs.wait()
	m.syncMenu()
	if m.active != nil {
		m.syncTheme(m.active)
	}
	if len(m.windows) == 0 && m.goos != "darwin" && m.updater != nil {
		m.updater.closeWindow()
	}
	if !m.continuingQuit && (len(m.windows) > 0 || m.goos == "darwin") {
		m.reclaimer.ScheduleForced()
	}
}

func (m *windowManager) onQuit() {
	m.wait.releaseAll()
	if m.reclaimer != nil {
		m.reclaimer.Stop()
	}
	if m.updater != nil {
		m.updater.shutdown()
	}
	if m.bootLangsDone != nil {
		<-m.bootLangsDone
		m.bootLangsDone = nil
	}
	if m.bootPreload != nil {
		m.bootPreload.wait()
		m.bootPreload = nil
	}
	m.waitConfig()
	m.history.wait()
	for _, w := range m.windows {
		if w.session.pending != nil {
			<-w.session.pending
		}
		w.prefs.wait()
		w.dock.waitSave()
		w.notifications.waitSave()
		w.searchOptions.history.wait()
		w.lsp.reset(nil)
	}
}

func (m *windowManager) syncTitle(a *app) {
	if a == nil {
		return
	}
	brand := a.titlebarBrand()
	root := a.root.Peek()
	m.updateTitle(a, windowTitle(root, brand))
	if a.tabs.aux == nil {
		return
	}
	for _, w := range a.tabs.aux.Peek() {
		if w != nil && w.win != nil && !w.win.IsDestroyed() {
			w.win.SetTitle(auxWindowTitle(root, w.current(), brand))
		}
	}
}

func (m *windowManager) syncTitles() {
	for _, w := range m.windows {
		m.syncTitle(w)
	}
}

func (m *windowManager) syncTheme(a *app) {
	if a == nil {
		return
	}
	mode := a.themeSource()
	m.setWinTheme(a, mode)
	a.syncAuxThemes(mode)
	if a == m.active && m.setThemeSource != nil && (!m.themeSourceSet || m.themeSource != mode) {
		m.themeSource = mode
		m.themeSourceSet = true
		m.setThemeSource(mode)
	}
	if a == m.active && m.updater != nil {
		m.updater.syncTheme(mode)
	}
}

func (m *windowManager) syncMenuFor(a *app) {
	if a == nil {
		return
	}
	if m.goos == "darwin" {
		if a == m.active && m.setAppMenu != nil {
			if menu := a.menu(m.goos); menu != nil {
				m.appMenuSynced = true
				m.setAppMenu(menu)
			}
		}
		return
	}
	if menu := a.menu(m.goos); menu != nil {
		m.setWinMenu(a, menu)
	}
}

func (m *windowManager) syncMenu() {
	if m.goos == "darwin" {
		if m.setAppMenu == nil {
			return
		}
		if m.active != nil {
			if menu := m.active.menu(m.goos); menu != nil {
				m.appMenuSynced = true
				m.setAppMenu(menu)
			}
			return
		}
		if menu := m.emptyMenu(m.goos); menu != nil {
			m.appMenuSynced = true
			m.setAppMenu(menu)
		}
		return
	}
	for _, w := range m.windows {
		m.syncMenuFor(w)
	}
}

func (m *windowManager) emptyMenu(goos string) *mygo.Menu {
	if goos != "darwin" {
		return nil
	}
	fileItems := []*mygo.MenuItem{
		{Label: loc.NewWindow(), Accelerator: "CmdOrCtrl+Shift+N", Click: func(_ *mygo.MenuItem, _ *mygo.Window) {
			m.openNewWindow()
		}},
		mygo.Separator(),
		{Label: loc.OpenFileMenu(), Accelerator: "CmdOrCtrl+O", Click: func(_ *mygo.MenuItem, _ *mygo.Window) {
			w := m.openNewWindow()
			m.runOnWindow(w, func() { w.choosePath(false) })
		}},
		{Label: loc.OpenFolderMenu(), Accelerator: "CmdOrCtrl+Shift+O", Click: func(_ *mygo.MenuItem, _ *mygo.Window) {
			m.chooseFolder(nil, m.history.lastDir, func(path string) {
				w := m.open(path, nil, true)
				m.history.remember(w.root.Peek(), true)
			})
		}},
		m.recentMenuItem(nil),
	}
	return mygo.NewMenu([]*mygo.MenuItem{
		{Role: mygo.RoleAppMenu},
		{Label: loc.File(), Submenu: fileItems},
		{Role: mygo.RoleEditMenu},
		{Role: mygo.RoleWindowMenu},
	})
}

func (m *windowManager) dockMenu() *mygo.Menu {
	return mygo.NewMenu([]*mygo.MenuItem{
		{Label: loc.NewWindow(), Click: func(_ *mygo.MenuItem, _ *mygo.Window) {
			w := m.openNewWindow()
			if m.focusApp != nil {
				m.focusApp()
			}
			m.focus(w)
		}},
	})
}

func (m *windowManager) jumpListTasks() []mygo.JumpListTask {
	return []mygo.JumpListTask{
		{Title: loc.NewWindow(), Args: []string{"--new-window"}},
	}
}

func (m *windowManager) syncTaskbarMenu() {
	switch m.goos {
	case "darwin":
		if m.setDockMenu != nil {
			m.setDockMenu(m.dockMenu())
		}
	case "windows":
		if m.setJumpList != nil {
			if err := m.setJumpList(m.jumpListTasks()); err != nil {
				log.Printf("设置任务栏菜单失败：%v", err)
			}
		}
	}
}

func (m *windowManager) recentMenuItem(owner *app) *mygo.MenuItem {
	recent := m.history.recent.Peek()
	var items []*mygo.MenuItem
	home, _ := os.UserHomeDir()
	limit := min(10, len(recent))
	for _, entry := range recent[:limit] {
		path := entry.Path
		label := formatRecentMenuLabel(path, home)
		items = append(items, &mygo.MenuItem{
			Label: label,
			Click: func(_ *mygo.MenuItem, _ *mygo.Window) {
				if owner != nil {
					m.runOnWindow(owner, func() {
						if owner.canRunMenu(false) {
							owner.openPath(path)
						}
					})
				} else {
					m.openExternalPath(path)
				}
			},
		})
	}
	if len(items) == 0 {
		items = append(items, &mygo.MenuItem{Label: loc.EmptyHistory(), Disabled: true})
	} else {
		items = append(items, mygo.Separator())
		if owner != nil {
			items = append(items, &mygo.MenuItem{
				Label: loc.MoreEllipsis(),
				Click: func(_ *mygo.MenuItem, _ *mygo.Window) {
					m.runOnWindow(owner, func() {
						if owner.canRunMenu(false) {
							owner.openRecentPicker(false)
						}
					})
				},
			})
		}
		items = append(items, &mygo.MenuItem{
			Label: loc.ClearHistory(),
			Click: func(_ *mygo.MenuItem, _ *mygo.Window) {
				if owner != nil {
					m.runOnWindow(owner, owner.clearHistory)
				} else {
					m.history.update(m.history.lastDir, nil, false)
					m.syncMenu()
				}
			},
		})
	}
	return &mygo.MenuItem{Label: loc.OpenRecent(), Submenu: items}
}

func formatRecentMenuLabel(path, home string) string {
	dir := filepath.Dir(path)
	if home != "" && pathInside(dir, home) {
		dir = "~" + strings.TrimPrefix(dir, home)
	}
	if dir == "." || dir == "" {
		return filepath.Base(path)
	}
	return filepath.Base(path) + " — " + dir
}

func (m *windowManager) enqueueConfigWrite(write func() error, after func(error)) chan struct{} {
	prev, done := m.pendingConfig, make(chan struct{})
	m.pendingConfig = done
	go func() {
		if prev != nil {
			<-prev
		}
		err := write()
		close(done)
		if after != nil {
			after(err)
		}
	}()
	return done
}

func (m *windowManager) waitConfig() {
	if m.pendingConfig != nil {
		<-m.pendingConfig
		m.pendingConfig = nil
	}
}

func (m *windowManager) syncUserPreference(source *app, key string, values settings.Values) {
	sourceProfile := source.peekActiveProfileID()
	for _, w := range m.windows {
		if w == source || w.peekActiveProfileID() != sourceProfile {
			continue
		}
		target := w
		snapshot := maps.Clone(values)
		m.runOnWindow(target, func() {
			target.applyRemoteUserPreference(key, snapshot)
		})
	}
}

func (m *windowManager) syncKeymap(source *app, id string, list []hotkey, overrides settings.Keybindings) {
	sourceProfile := source.peekActiveProfileID()
	for _, w := range m.windows {
		if w == source || w.peekActiveProfileID() != sourceProfile {
			continue
		}
		target := w
		keysCopy := slices.Clone(list)
		overridesCopy := maps.Clone(overrides)
		m.runOnWindow(target, func() {
			target.applyRemoteKeymap(id, keysCopy, overridesCopy)
		})
	}
}

func (m *windowManager) syncProfiles(source *app, cfg settings.ProfilesConfig, modifiedProfileID, deletedProfileID string) {
	for _, w := range m.windows {
		if w == source {
			continue
		}
		target := w
		snapshot := cfg.Clone()
		m.runOnWindow(target, func() {
			target.applyRemoteProfiles(snapshot, modifiedProfileID, deletedProfileID)
		})
	}
}

func (m *windowManager) syncWorkspaceTrust(source *app, policy settings.WorkspaceTrustPolicy) {
	for _, w := range m.windows {
		if w == source {
			continue
		}
		target := w
		snapshot := policy.Clone()
		m.runOnWindow(target, func() {
			target.applyRemoteWorkspaceTrust(snapshot)
		})
	}
}

func (m *windowManager) syncNotificationState(source *app, state settings.NotificationState) {
	for _, w := range m.windows {
		if w == source {
			continue
		}
		target := w
		snapshot := state.Clone()
		m.runOnWindow(target, func() {
			if target.notifications != nil {
				target.notifications.applyRemoteState(snapshot)
			}
		})
	}
}

func (a *app) isEmptyReusable() bool {
	return a.root.Peek() == "" && len(a.tabs.Peek()) == 0
}

func (a *app) startInitialFiles(restoreSession bool, files []string) {
	if len(a.pendingInitialTasks) > 0 {
		tasks := a.pendingInitialTasks
		a.pendingInitialTasks = nil
		a.startInitialLaunch(restoreSession, tasks)
		return
	}
	if restoreSession {
		initial := ""
		if len(files) > 0 {
			initial = files[0]
		}
		a.resumeSession(initial)
		if len(files) > 1 {
			if a.sessionBusy() {
				a.session.queued = append(a.session.queued, files[1:]...)
			} else {
				for _, f := range files[1:] {
					a.openPath(f)
				}
			}
		}
		return
	}
	for _, f := range files {
		a.openPath(f)
	}
}

func (a *app) openNewWindow() {
	if a.manager != nil {
		a.manager.openNewWindow()
	}
}

func (a *app) openInNewWindow(path string) {
	if a.manager == nil {
		a.openPath(path)
		return
	}
	if a.manager.openInNewWindow(path) == nil {
		if _, err := os.Stat(path); err != nil {
			a.notifyError("", err.Error(), "")
		}
	}
}

func (a *app) chooseFolderNewWindow() {
	if a.manager == nil {
		a.choosePath(true)
		return
	}
	c := ui.Current()
	opts := a.openDialogOptions(true)
	go func() {
		paths, err := mygo.Dialog.Open(opts)
		c.Post(func() {
			if err != nil {
				a.notifyError("", err.Error(), "")
				return
			}
			if len(paths) > 0 {
				a.openInNewWindow(paths[0])
			}
		})
	}()
}

func (a *app) closeCurrentWindow() {
	if w := a.focusedAux; w != nil && !w.closed {
		if a.auxHooks != nil && a.auxHooks.close != nil {
			a.closeAuxWindowHandle(w, false)
		} else if w.win != nil && !w.win.IsDestroyed() {
			w.win.Close()
		}
		return
	}
	if a.manager != nil {
		a.manager.closeWindow(a)
		return
	}
	if a.win != nil {
		a.win.Close()
	}
}

func (a *app) refreshMenu() {
	if a.manager != nil {
		a.manager.syncMenuFor(a)
		return
	}
	if a.win != nil {
		if menu := a.menu(runtime.GOOS); menu != nil {
			mygo.App.SetMenu(menu)
		}
	}
}

func (a *app) switchWindowPicker() {
	if a.manager == nil || len(a.manager.windows) == 0 {
		return
	}
	home, _ := os.UserHomeDir()
	windows := slices.Clone(a.manager.windows)
	items := make([]pickItem, 0, len(windows))
	for i, w := range windows {
		root := w.root.Peek()
		title := loc.EmptyWindow()
		detail := ""
		if root != "" {
			title = filepath.Base(root)
			detail = root
			if home != "" && pathInside(detail, home) {
				detail = "~" + strings.TrimPrefix(detail, home)
			}
		}
		hint := ""
		if w == a {
			hint = loc.CurrentWindow()
		}
		items = append(items, pickItem{
			ID:       strconv.Itoa(i),
			Title:    title,
			Detail:   detail,
			Keywords: root,
			Hint:     hint,
		})
	}
	a.pick(loc.SwitchWindow(), items, func(id string) {
		i, err := strconv.Atoi(id)
		if err != nil || i < 0 || i >= len(windows) {
			return
		}
		if a.manager != nil && slices.Contains(a.manager.windows, windows[i]) {
			a.manager.focus(windows[i])
		}
	})
}

func (a *app) openRecentPicker(newWindow bool) {
	recent := a.history.recent.Peek()
	if len(recent) == 0 {
		a.notifyInfo("", loc.EmptyHistory())
		return
	}
	home, _ := os.UserHomeDir()
	items := make([]pickItem, 0, len(recent))
	for _, entry := range recent {
		dir := filepath.Dir(entry.Path)
		if home != "" && pathInside(dir, home) {
			dir = "~" + strings.TrimPrefix(dir, home)
		}
		hint := ""
		if entry.Dir && a.manager != nil && a.manager.findByRoot(entry.Path) != nil {
			hint = loc.WindowOpenBadge()
		} else if entry.Dir && pathutil.Same(a.root.Peek(), entry.Path) {
			hint = loc.CurrentWindow()
		}
		iconPath := entry.Path
		if entry.Dir {
			iconPath = ""
		}
		items = append(items, pickItem{
			ID:       entry.Path,
			Title:    filepath.Base(entry.Path),
			Detail:   dir,
			Keywords: entry.Path,
			Hint:     hint,
			IconPath: iconPath,
		})
	}
	title := loc.OpenRecentMenu()
	if newWindow {
		title = loc.OpenRecentNewWindow()
	}
	a.pick(title, items, func(path string) {
		if newWindow {
			a.openInNewWindow(path)
		} else {
			a.openPath(path)
		}
	})
}
