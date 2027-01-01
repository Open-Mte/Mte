// Package app implements the MTE desktop application.
package app

import (
	"context"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"

	"mte/internal/gitview"
	"mte/internal/icontheme"
	"mte/internal/languages"
	"mte/internal/loc"
	"mte/internal/osutil"
	"mte/internal/pathutil"
	"mte/internal/settings"
	"mte/internal/textfile"
	"mte/internal/theme"
)

type panel int

const (
	explorer panel = iota
	search
	source
)

type app struct {
	keys               *keymapState
	langs              *languages.Registry
	editorReg          *editorRegistry
	theme              *themeState
	iconTheme          *iconThemeState
	prefs              *preferenceState
	profiles           *profileState
	history            *openHistory
	localHistory       *ui.Signal[*historyComparison]
	diffUI             diffControls
	historyUI          historyState
	manager            *windowManager
	reclaimer          *memoryReclaimer
	goos               string
	isAdmin            bool
	win                *mygo.Window
	alwaysOnTop        *ui.Signal[bool]
	setLocale          func(string)
	root               *ui.Signal[string]
	panel              *ui.Signal[panel]
	hidden             *ui.Signal[bool]
	timelineFolded     *ui.Signal[bool]
	width              *ui.Signal[float32]
	expanded           *ui.Set[string]
	files              fileOperations
	explorerCommands   func(*commandList)
	query              *ui.Signal[string]
	mode               *ui.Signal[int]
	searchInput        *ui.TextInputElement
	searchOptions      searchControls
	editorPreserveCase *ui.Signal[bool]
	git                *ui.Signal[*gitview.Status]
	gitError           *ui.Signal[error]
	gitHint            bool
	scm                gitControls
	commitCards        commitCardCache
	cancelGit          context.CancelFunc
	refresh            *ui.Signal[int]
	treeRefresh        *ui.Signal[int]
	watchFiles         watchFilesFunc

	tabs                  editorTabs
	focusedAux            *auxWindow
	modalHost             *ui.Signal[*auxWindow]
	auxHooks              *auxWindowHooks
	nativeTabDrag         *bool
	draggedTab            *document
	draggedTabHandled     bool
	terminals             terminalPanel
	dock                  *workbenchDock
	output                *outputManager
	trust                 *workspaceTrustManager
	lsp                   *lspManager
	formatter             *formatterManager
	markdownClient        *http.Client                                // Optional HTTP client override for tests.
	avatarClient          *http.Client                                // Optional HTTP client override for commit avatar tests.
	openVideo             func(path string) (*ui.VideoPlayer, error)  // Optional video opener override for tests.
	openAudio             func(path string) (*audioOpenResult, error) // Optional audio opener override for tests.
	mdImages              *markdownImageStore
	loading               *ui.Signal[bool]
	cancelLoad            context.CancelFunc
	picker                *ui.Signal[*statusPicker]
	quick                 quickOpenState
	confirm               *ui.Signal[bool]
	pending               []*document
	pendingGuard          []*document
	pendingInitialTasks   []cliOpenTask
	saveDialog            func(string) (string, error)
	pickProfileExportPath func(string) (string, error)
	pickProfileImportPath func() (string, error)
	session               sessionState
	nav                   navigationHistory
	disk                  diskMonitor
	notifications         *notificationService
	proceed               func()
	allowClose            bool
	updateAvailable       *ui.Signal[string]
	checkUpdates          func()
	setAutoCheck          func(bool)
	setAutoDownload       func(bool)
}

func newApp(root string) *app {
	return newConfiguredApp(root, settings.Store{})
}

func newConfiguredApp(root string, store settings.Store) *app {
	return newWorkbench(root, newHistory(store))
}

func newWorkbench(root string, history *openHistory) *app {
	return newWorkbenchWithLanguages(root, history, nil, nil)
}

func newWorkbenchWithLanguages(root string, history *openHistory, langs *languages.Registry, langErrs []error) *app {
	output := newOutputManager()
	if langs == nil {
		langs, langErrs = languages.New(history.store.Dir)
	}
	for _, err := range langErrs {
		log.Printf("language override: %v", err)
		output.log(outputChannelApp, outputLevelWarning, "language override: "+err.Error())
	}
	themes, themeErrs := theme.New(history.store.Dir)
	for _, err := range themeErrs {
		log.Printf("theme load: %v", err)
		output.log(outputChannelApp, outputLevelWarning, "theme load: "+err.Error())
	}
	iconThemes, iconThemeErrs := icontheme.New(history.store.Dir, materialArchive)
	for _, err := range iconThemeErrs {
		log.Printf("icon theme load: %v", err)
		output.log(outputChannelApp, outputLevelWarning, "icon theme load: "+err.Error())
	}
	root = pathutil.Spelling(root)
	baseStore := history.store.Base()
	activeProfileID, profileCfg, profileErr := baseStore.ResolveProfile(root)
	if profileErr != nil {
		log.Printf("profiles load: %v", profileErr)
		output.log(outputChannelApp, outputLevelWarning, "profiles load: "+profileErr.Error())
	}
	profileStore := baseStore.ForProfile(activeProfileID)
	prefs := newPreferencesWithIconThemes(profileStore, root, langs, themes, iconThemes)
	if root != "" {
		output.log(outputChannelApp, outputLevelInfo, "workspace: "+root)
	}
	timelineFolded := ui.NewSignal(true)
	scm := newGitControls()
	scm.treeView.Set(prefs.value(scmDefaultViewMode, workspaceScope) == scmViewTree)
	scm.changeSort.Set(parseChangeSort(prefs.value(scmDefaultViewSortKey, workspaceScope)))
	diffUI := newDiffControls()
	diffUI.collapse.Set(prefs.value(diffHideUnchanged, workspaceScope) == "true")
	dock := newWorkbenchDock(profileStore, timelineFolded, &scm)
	terminals := newTerminalPanel()
	if tab, ok := bottomTabForView(dock.bottomActive.Peek()); ok {
		terminals.tab.Set(tab)
	}
	editorReg := newEditorRegistry()
	a := &app{
		keys: newKeymap(profileStore), langs: langs, editorReg: editorReg, prefs: prefs,
		profiles: newProfileState(baseStore, profileCfg, activeProfileID),
		history:  history, quick: newQuickOpenState(),
		isAdmin:      osutil.IsAdmin(),
		localHistory: ui.NewSignal[*historyComparison](nil),
		diffUI:       diffUI,
		historyUI:    historyState{recover: ui.NewSignal[*historyRecovery](nil), restore: ui.NewSignal[*historyComparison](nil)},
		root:         ui.NewSignal(root), panel: ui.NewSignal(explorer), hidden: ui.NewSignal(prefs.value(sidebarVisible, workspaceScope) == "false"),
		timelineFolded: timelineFolded,
		width:          ui.NewSignal[float32](252), expanded: ui.NewSet[string](),
		files: newFileOperations(),
		query: ui.NewSignal(""), mode: ui.NewSignal(1), searchOptions: newSearchControls(), refresh: ui.NewSignal(0), treeRefresh: ui.NewSignal(0),
		editorPreserveCase: ui.NewSignal(false),
		git:                ui.NewSignal[*gitview.Status](nil), gitError: ui.NewSignal[error](nil), scm: scm,
		tabs: newEditorTabsWithRegistry(editorReg), terminals: terminals, dock: dock, output: output, trust: newWorkspaceTrustManager(history.store), lsp: newLSPManager(output, history.store),
		formatter: newFormatterManager(history.store),
		mdImages:  newMarkdownImageStore(),
		loading:   ui.NewSignal(false), picker: ui.NewSignal[*statusPicker](nil),
		modalHost:     ui.NewSignal[*auxWindow](nil),
		alwaysOnTop:   ui.NewSignal(false),
		notifications: newNotificationServiceWithStore(baseStore),
		confirm:       ui.NewSignal(false), updateAvailable: ui.NewSignal(""),
	}
	a.notifications.onStateChange = func(st settings.NotificationState) {
		if a.manager != nil {
			a.manager.syncNotificationState(a, st)
		}
	}
	cc, tc := a.effectiveThemeCustomizations()
	a.theme = newThemeState(themes, a.pref(colorTheme), cc, tc)
	a.iconTheme = newIconThemeState(iconThemes, a.pref(iconTheme))
	a.tabs.onAuxEmpty = func(w *auxWindow) {
		w.allowClose = true
		w.suppressHistory = true
		a.removeAuxWindow(w)
		a.closeAuxWindowHandle(w, a.draggedTab != nil)
	}
	return a
}

func (a *app) registry() *languages.Registry {
	if a != nil && a.langs != nil {
		return a.langs
	}
	return languages.Default()
}

func (a *app) languageForText(path, text string) *editor.Language {
	return a.registry().ForText(path, text)
}

func (a *app) languageNamed(name string) *editor.Language {
	return a.registry().Named(name)
}

func (a *app) allLanguages() []*editor.Language {
	return a.registry().All()
}

func (a *app) openDialogOptions(folder bool) mygo.OpenDialogOptions {
	title := loc.OpenFile()
	if folder {
		title = loc.OpenFolder()
	}
	return mygo.OpenDialogOptions{Parent: a.win, Title: title, ButtonLabel: loc.Open(), Directory: folder, DefaultPath: a.root.Peek()}
}

func (a *app) choosePath(folder bool) {
	c := ui.Current()
	opts := a.openDialogOptions(folder)
	go func() {
		paths, err := mygo.Dialog.Open(opts)
		c.Post(func() {
			if err != nil {
				a.notifyError("", err.Error(), "")
				return
			}
			if len(paths) > 0 {
				a.openPath(paths[0])
			}
		})
	}()
}

func (a *app) isStandaloneFile(path string) bool {
	root := a.root.Peek()
	if root != "" && pathInside(path, root) {
		return false
	}
	if a.manager != nil && a.manager.findContaining(path) != nil {
		return false
	}
	return true
}

func (a *app) openPath(path string) {
	if a.sessionBusy() {
		if !a.session.closing {
			a.session.queued = append(a.session.queued, path)
		}
		return
	}
	info, err := os.Stat(path)
	if err != nil {
		if os.IsNotExist(err) {
			a.history.relocate(path, "")
		}
		a.notifyError("", err.Error(), "")
		return
	}
	if !info.IsDir() {
		if a.root.Peek() == "" && len(a.tabs.Peek()) == 0 {
			dir := filepath.Dir(path)
			if a.manager != nil {
				if existing := a.manager.findByRoot(dir); existing != nil && existing != a {
					a.history.remember(existing.root.Peek(), true)
					a.manager.focus(existing)
					a.manager.runOnWindow(existing, func() { existing.openFile(path, 0, 0) })
					return
				}
			}
			a.leaveSession()
			a.switchWorkspace(dir)
			a.history.remember(a.root.Peek(), true)
			a.resumeSession(path)
			return
		}
		if a.isStandaloneFile(path) {
			a.history.remember(pathutil.Spelling(filepath.Clean(path)), false)
		}
		a.openFile(path, 0, 0)
		return
	}
	if root := a.root.Peek(); pathutil.Same(root, filepath.Clean(path)) {
		a.history.remember(root, true)
		a.reload()
		a.showPanel(explorer)
		return
	}
	if a.manager != nil {
		if existing := a.manager.findByRoot(path); existing != nil && existing != a {
			a.history.remember(existing.root.Peek(), true)
			a.manager.focus(existing)
			return
		}
	}
	a.guard(nil, func() {
		a.stopLoad()
		a.leaveSession()
		a.returnAllEditorViews()
		a.releaseAllTabResources()
		a.closeAllAuxWindows()
		a.tabs.Set(nil)
		a.files.clip.Set(fileClip{})
		a.files.compare = ""
		a.switchWorkspace(path)
		a.history.remember(a.root.Peek(), true)
		a.expanded.Clear()
		a.query.Set("")
		a.showPanel(explorer)
		a.resumeSession("")
	})
}

func (a *app) closeFolder() {
	if a.root.Peek() == "" || a.sessionBusy() {
		return
	}
	a.guard(nil, func() {
		a.stopLoad()
		a.leaveSession()
		a.returnAllEditorViews()
		a.releaseAllTabResources()
		a.closeAllAuxWindows()
		a.tabs.Set(nil)
		a.files.clip.Set(fileClip{})
		a.files.compare = ""
		a.switchWorkspace("")
		if a.manager != nil {
			a.manager.claimEmptySession(a)
			a.manager.syncTitle(a)
			a.manager.syncMenu()
		}
		a.expanded.Clear()
		a.query.Set("")
		a.showPanel(explorer)
	})
}

// Only a workspace change resets Quick Open history and Git state.
// The same workbench can be mounted again when its language changes.
func (a *app) switchWorkspace(path string) {
	prevRoot := a.root.Peek()
	if a.manager != nil && path != "" {
		a.manager.releaseEmptySession(a)
	}
	a.lsp.reset(a)
	a.formatter.reset()
	if a.mdImages != nil {
		a.mdImages.clear()
	}
	a.output.resetWorkspace()
	a.terminals.closeAll()
	root := pathutil.Spelling(path)
	a.root.Set(root)
	if root != "" {
		a.output.log(outputChannelApp, outputLevelInfo, "workspace: "+root)
	}
	a.quick.recent = nil
	a.searchOptions.include.Set("")
	a.searchOptions.folder.Set("")
	a.searchOptions.exclude.Set("")
	a.searchOptions.replace.Set("")
	a.searchOptions.clearHighlights()
	a.git.Set(nil)
	a.gitError.Set(nil)
	a.gitHint = false
	a.resetGitHistoryScopes()
	a.scm.resetRepositories()
	a.scm.draft.Set("")
	a.scm.question.Set(nil)
	a.scm.creating.Set(false)
	a.cancelGitAskpass()
	a.syncWorkspaceProfile(root)
	a.switchPreferences(path)
	if prevRoot != "" && !pathutil.Same(prevRoot, root) {
		a.reclaimWorkspaceMemory()
	}
}

func (a *app) showPanel(p panel) {
	a.hidden.Set(false)
	a.panel.Set(p)
	if p == search {
		a.focusSearch()
	}
	if p == source {
		a.refreshGit()
	}
}

func (a *app) find(mode int) {
	if mode == 1 {
		if seed := a.selectedSearchSeed(); seed != "" {
			a.query.Set(seed)
		}
	}
	a.mode.Set(mode)
	a.revealView(viewSearch)
}

func (a *app) selectedSearchSeed() string {
	g := a.tabs.active.Peek()
	if g == nil || !g.editor.Valid() || !ui.Untrack(g.editor.Focused) {
		return ""
	}
	d := g.current()
	if d == nil || d.edit == nil || d.peekKind() != editorText {
		return ""
	}
	sel := d.edit.SelectedText()
	if sel == "" || len(sel) > 256 || strings.ContainsAny(sel, "\r\n") {
		return ""
	}
	if a.searchOptions.regex.Peek() {
		return regexp.QuoteMeta(sel)
	}
	return sel
}

func (a *app) toggleSidebar() { a.hidden.Set(!a.hidden.Peek()) }

func (a *app) reload() {
	a.quick.resetIndex(a.root.Peek())
	if a.mdImages != nil {
		a.mdImages.clearLocal()
	}
	a.scm.rescan()
	a.reloadContents()
}

// Saving an existing document changes its contents, not the list of paths.
func (a *app) reloadContents() {
	a.refresh.Update(func(n int) int { return n + 1 })
	a.readGit()
}

func (a *app) canRunMenu(allowQuickOpen bool) bool {
	return a.searchOptions.preview.Peek() == nil && a.localHistory.Peek() == nil && a.workbenchReady(allowQuickOpen)
}

func (a *app) workbenchReady(allowQuickOpen bool) bool {
	return a.searchOptions.confirm.Peek() == nil && !a.sessionBusy() && !a.disk.dialogOpen() && !a.keys.open.Peek() && !a.confirm.Peek() && !a.files.confirm.Peek() && !a.scm.dialogOpen() &&
		a.formatter.approval.Peek() == nil &&
		!a.profileDialogOpen() &&
		(a.trust == nil || a.trust.dialog.Peek() == nil) &&
		a.historyUI.restore.Peek() == nil && a.historyUI.recover.Peek() == nil &&
		a.picker.Peek() == nil && !a.prefs.open.Peek() && (allowQuickOpen || !a.quick.open.Peek())
}

func (a *app) toggleAlwaysOnTop() {
	if a.alwaysOnTop == nil {
		return
	}
	next := !a.alwaysOnTop.Peek()
	a.alwaysOnTop.Set(next)
	if a.manager != nil && a.manager.setWinAlwaysOnTop != nil {
		a.manager.setWinAlwaysOnTop(a, next)
	} else if a.win != nil && !a.win.IsDestroyed() {
		a.win.SetAlwaysOnTop(next)
	}
	a.refreshMenu()
}

func (a *app) toggleActiveWindowAlwaysOnTop() {
	if w := a.focusedAux; w != nil && !w.closed {
		w.toggleAlwaysOnTop()
		return
	}
	a.toggleAlwaysOnTop()
}

// With a hidden title bar, MyGo opens the Windows and Linux menus on Alt or F10.
func (a *app) menu(goos string) *mygo.Menu {
	inTerminal := goos != "darwin" && a.terminalFocused()
	actions := a.desktopActions()
	item := func(label, id string) *mygo.MenuItem {
		acc := a.menuAccelerator(id, inTerminal)
		return &mygo.MenuItem{Label: label, Accelerator: acc, Disabled: actions.disabled(id), Click: func(_ *mygo.MenuItem, _ *mygo.Window) {
			if a.manager != nil {
				a.manager.runOnWindow(a, func() { a.runWorkbench(id) })
			} else if a.win != nil {
				a.win.Update(func() { a.runWorkbench(id) })
			}
		}}
	}
	auto := item(loc.AutoSave(), "workbench.autoSave")
	auto.Type, auto.Checked = mygo.MenuItemCheckbox, actions.auto
	alwaysOnTop := item(loc.ToggleAlwaysOnTop(), "workbench.alwaysOnTop")
	alwaysOnTop.Type, alwaysOnTop.Checked = mygo.MenuItemCheckbox, actions.alwaysOnTop
	pin := loc.PinTab()
	if actions.pinned {
		pin = loc.UnpinTab()
	}
	fileMenu := []*mygo.MenuItem{
		item(loc.OpenFileMenu(), "workbench.openFile"),
		item(loc.OpenFolderMenu(), "workbench.openFolder"),
		item(loc.OpenFolderNewWindow(), "workbench.openFolderNewWindow"),
	}
	if a.manager != nil {
		fileMenu = append(fileMenu, a.manager.recentMenuItem(a))
	} else {
		fileMenu = append(fileMenu, (&windowManager{history: a.history, runOnWindow: func(w *app, fn func()) {
			if w.win != nil {
				w.win.Update(fn)
			}
		}}).recentMenuItem(a))
	}
	fileMenu = append(fileMenu,
		mygo.Separator(),
		item(loc.NewUntitled(), "workbench.newUntitled"),
		item(loc.NewWindow(), "workbench.newWindow"),
		item(loc.ReopenClosed(), "workbench.reopenClosed"),
		mygo.Separator(), item(loc.Save(), "workbench.save"),
		item(loc.SaveAs(), "workbench.saveAs"), item(loc.SaveAll(), "workbench.saveAll"), auto,
		mygo.Separator(), item(loc.CloseTab(), "workbench.close"),
		item(loc.CloseOthers(), "workbench.closeOthers"), item(loc.CloseRight(), "workbench.closeRight"),
		item(loc.CloseSaved(), "workbench.closeSaved"), item(loc.CloseAll(), "workbench.closeAll"),
		item(loc.CloseFolder(), "workbench.closeFolder"),
		item(loc.CmdCloseWindow(), "workbench.closeWindow"),
	)
	menus := []*mygo.MenuItem{
		{Label: loc.File(), Submenu: fileMenu},
		{Role: mygo.RoleEditMenu},
		{Label: loc.View(), Submenu: []*mygo.MenuItem{
			item(loc.QuickCommands()+"…", "workbench.commands"),
			item(loc.Settings()+"…", "workbench.settings"),
			item(loc.KeyboardShortcuts()+"…", "workbench.keys"),
			mygo.Separator(),
			item(loc.Explorer(), "workbench.explorer"),
			item(loc.FindByName(), "workbench.quickOpen"),
			item(loc.FindInFiles(), "workbench.find"),
			item(loc.SourceControl(), "workbench.git"),
			item(loc.Terminal(), "workbench.terminal"),
			item(loc.ToggleSidebar(), "workbench.sidebar"),
			item(pin, "workbench.pin"),
			mygo.Separator(), alwaysOnTop, {Role: mygo.RoleToggleFullScreen},
		}},
		{Label: loc.CmdGo(), Submenu: []*mygo.MenuItem{
			item(loc.GoBack(), "workbench.goBack"), item(loc.GoForward(), "workbench.goForward"),
			item(loc.GoLastEdit(), "workbench.lastEdit"),
		}},
		{Label: loc.Terminal(), Submenu: []*mygo.MenuItem{
			item(loc.NewTerminal(), "workbench.newTerminal"),
		}},
	}
	switch goos {
	case "darwin":
		menus = append([]*mygo.MenuItem{{Role: mygo.RoleAppMenu}}, menus...)
		menus = append(menus, &mygo.MenuItem{Role: mygo.RoleWindowMenu})
	case "windows", "linux":
		// RoleWindowMenu binds Ctrl+W to closing the window on these systems.
		// Keep it reserved for closing the current tab.
		menus[0].Submenu = append(menus[0].Submenu, mygo.Separator(), &mygo.MenuItem{Role: mygo.RoleQuit})
	default:
		return nil
	}
	menu := mygo.NewMenu(menus)
	a.configureMenuKeys(menu)
	return menu
}

func (a *app) onClose(e *mygo.CloseEvent) {
	if a.allowClose || (!a.sessionEnabled() && !hasChanges(a.tabs.Peek())) {
		if !e.Quitting {
			a.closeAllAuxWindows()
		}
		return
	}
	e.PreventDefault()
	quit := e.Quitting
	if quit && a.manager != nil {
		a.manager.continuingQuit = true
	}
	a.win.Update(func() {
		a.requestCloseWindow(func() {
			a.allowClose = true
			if quit {
				if a.manager != nil {
					a.manager.quitApp()
				} else {
					mygo.App.Quit()
				}
			} else {
				a.closeAllAuxWindows()
				a.win.Close()
			}
		})
		if quit && a.manager != nil && !a.allowClose && !a.session.closing && !a.confirm.Peek() && !hasSaving(a.tabs.Peek()) {
			a.manager.onQuitCanceled()
		}
	})
}

func (h *openHistory) startPath(args []string) (root, file string) {
	if len(args) > 0 && args[0] != "" && !strings.HasPrefix(args[0], "-") {
		p, err := filepath.Abs(args[0])
		if err != nil {
			log.Fatal(err)
		}
		stat, err := os.Stat(p)
		if err != nil {
			return "", p
		}
		if stat.IsDir() {
			// Explicitly opening a folder moves it to the top. An automatic
			// restore keeps the user's file and folder order intact.
			h.remember(p, true)
			return p, ""
		}
		return filepath.Dir(p), p
	}
	if lastDir := h.lastDir; filepath.IsAbs(lastDir) {
		if stat, err := os.Stat(lastDir); err == nil && stat.IsDir() {
			return lastDir, ""
		}
	}
	// A Finder launch can start at the root of the volume.
	root, _ = os.Getwd()
	home, _ := os.UserHomeDir()
	if pathutil.Same(root, home) || filepath.Dir(root) == root {
		root = ""
	}
	return root, ""
}

func defaultSettingsStore(isDev bool) (settings.Store, error) {
	if isDev {
		return settings.DefaultFor("MTE-Dev")
	}
	return settings.Default()
}

// Run starts MTE and runs its event loop until the application exits.
func Run() {
	if gitview.RunAskpass(os.Args[1:]) {
		return
	}
	if handled, code := runCLIIfNeeded(os.Args[1:]); handled {
		if code != 0 {
			os.Exit(code)
		}
		return
	}
	configureGC()
	if !mygo.App.RequestSingleInstanceLock() {
		return
	}
	store, err := defaultSettingsStore(mygo.IsDev())
	if err != nil {
		log.Printf("无法使用设置目录：%v", err)
	}
	history := newHistory(store)
	mgr := newWindowManager(store, history)
	mgr.reclaimer = newDefaultMemoryReclaimer()
	mgr.preloadBootLanguages(store.Dir)
	bootThemes, _ := theme.New(store.Dir)
	bootIconThemes, _ := icontheme.New(store.Dir, materialArchive)
	bootPrefs := newPreferencesWithIconThemes(store, "", nil, bootThemes, bootIconThemes)
	bootPreferredEnc := textfile.Encoding(bootPrefs.value(fileEncoding, userScope))
	if bootPreferredEnc == "auto" {
		bootPreferredEnc = ""
	}
	mgr.bootPreload = startBootPreload(store, os.Args[1:], bootPreferredEnc)
	bootTheme := themeSourceFor(bootThemes, bootPrefs.value(colorTheme, userScope))
	mgr.themeSource = bootTheme
	mgr.themeSourceSet = true
	mygo.Theme.SetSource(bootTheme)
	// The registered catalogs declare the supported languages. Respect the
	// system's per-app choice until the user selects a language in MTE.
	if lang := bootPrefs.layers[userScope].Peek()[displayLanguage]; lang != "" {
		if lang == "system" {
			lang = ""
		}
		mygo.App.SetLocale(lang)
	}
	mgr.installUpdater(bootPrefs)
	mygo.App.OnSecondInstance(mgr.handleSecondInstance)
	mygo.App.OnBeforeQuit(mgr.onBeforeQuit)
	mygo.App.OnQuitCanceled(mgr.onQuitCanceled)
	mygo.App.OnQuit(mgr.onQuit)
	mygo.App.OnLocaleChanged(func(string) {
		if len(mgr.windows) == 0 {
			mgr.syncMenu()
		}
		mgr.syncTitles()
		mgr.syncTaskbarMenu()
		if mgr.updater != nil {
			mgr.updater.syncTitle(loc.UpdateDialogTitle())
		}
	})
	if runtime.GOOS == "darwin" {
		mygo.App.OnWindowAllClosed(func() {})
		mygo.App.OnActivate(mgr.onActivate)
		mygo.App.OnOpenFile(func(path string) {
			mygo.App.WhenReady(func() { mgr.openExternalPath(path) })
		})
	}
	mygo.App.WhenReady(func() {
		req, _ := parseCLIArgs(os.Args[1:], "")
		waitSess := mgr.wait.start(req.waitFile)
		defer waitSess.donePending()
		if req.cliMode || req.launched {
			mygo.App.Focus()
		}
		restoreLast := bootPrefs.value(restoreWindows, userScope) != "false"
		launches := history.startWindowsFromRequestWithRestore(req, restoreLast)
		for _, launch := range launches {
			mgr.openLaunch(launch, waitSess)
		}
		if runtime.GOOS == "darwin" {
			history.dock = &dockHistory{
				docs:       mygo.App,
				post:       mygo.App.WhenReady,
				clearDelay: dockClearDelay,
			}
			history.dock.sync(history.recent.Peek(), false)
		}
		if len(mgr.windows) == 0 {
			mgr.syncMenu()
		}
		mgr.syncTaskbarMenu()
	})
	if err := mygo.App.Run(); err != nil {
		log.Fatal(err)
	}
}
