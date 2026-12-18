package main

import (
	"context"
	"log"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"mte/internal/gitview"
	"mte/internal/loc"
	"mte/internal/pathutil"
	"mte/internal/settings"
)

type panel int

const (
	explorer panel = iota
	search
	source
)

type app struct {
	prefs              *preferenceState
	history            *openHistory
	win                *mygo.Window
	setLocale          func(string)
	root               *ui.Signal[string]
	panel              *ui.Signal[panel]
	hidden             *ui.Signal[bool]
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
	scm                gitControls
	cancelGit          context.CancelFunc
	refresh            *ui.Signal[int]

	tabs       editorTabs
	loading    *ui.Signal[bool]
	cancelLoad context.CancelFunc
	picker     *ui.Signal[*statusPicker]
	quick      quickOpenState
	confirm    *ui.Signal[bool]
	question   *ui.Signal[string]
	pending    []*document
	pendingTab *document
	proceed    func()
	allowClose bool
}

func newApp(root string) *app {
	return newConfiguredApp(root, settings.Store{})
}

func newConfiguredApp(root string, store settings.Store) *app {
	return newWorkbench(root, newHistory(store))
}

func newWorkbench(root string, history *openHistory) *app {
	prefs := newPreferences(history.store, root)
	root = pathutil.Spelling(root)
	return &app{
		prefs: prefs, history: history, quick: newQuickOpenState(),
		root: ui.NewSignal(root), panel: ui.NewSignal(explorer), hidden: ui.NewSignal(prefs.value(sidebarVisible, workspaceScope) == "false"),
		width: ui.NewSignal[float32](252), expanded: ui.NewSet[string](),
		files: newFileOperations(),
		query: ui.NewSignal(""), mode: ui.NewSignal(1), searchOptions: newSearchControls(), refresh: ui.NewSignal(0),
		editorPreserveCase: ui.NewSignal(false),
		git:                ui.NewSignal[*gitview.Status](nil), gitError: ui.NewSignal[error](nil), scm: newGitControls(),
		tabs:    newEditorTabs(),
		loading: ui.NewSignal(false), picker: ui.NewSignal[*statusPicker](nil),
		confirm: ui.NewSignal(false), question: ui.NewSignal(""),
	}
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
				c.Toast(err.Error())
				return
			}
			if len(paths) > 0 {
				a.openPath(paths[0])
			}
		})
	}()
}

func (a *app) openPath(path string) {
	info, err := os.Stat(path)
	if err != nil {
		if os.IsNotExist(err) {
			a.history.relocate(path, "")
		}
		ui.Current().Toast(err.Error())
		return
	}
	if !info.IsDir() {
		if a.root.Peek() == "" {
			a.switchWorkspace(filepath.Dir(path))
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
	a.guard(nil, func() {
		a.stopLoad()
		a.tabs.Set(nil)
		a.files.clip.Set(fileClip{})
		a.switchWorkspace(path)
		a.expanded.Clear()
		a.query.Set("")
		a.showPanel(explorer)
	})
}

// Only a workspace change resets Quick Open history and Git state.
// The same workbench can be mounted again when its language changes.
func (a *app) switchWorkspace(path string) {
	a.root.Set(pathutil.Spelling(path))
	a.quick.recent = nil
	a.searchOptions.include.Set("")
	a.searchOptions.exclude.Set("")
	a.searchOptions.replace.Set("")
	a.git.Set(nil)
	a.gitError.Set(nil)
	a.scm.resetRepositories()
	a.scm.draft.Set("")
	a.scm.question.Set(nil)
	a.scm.creating.Set(false)
	a.switchPreferences(path)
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
	a.mode.Set(mode)
	a.showPanel(search)
}

func (a *app) toggleSidebar() { a.hidden.Set(!a.hidden.Peek()) }

func (a *app) reload() {
	a.quick.resetIndex(a.root.Peek())
	a.scm.rescan()
	a.reloadContents()
}

// Saving an existing document changes its contents, not the list of paths.
func (a *app) reloadContents() {
	a.refresh.Update(func(n int) int { return n + 1 })
	a.readGit()
}

func (a *app) shortcuts() {
	ui.Shortcut(ui.Cmd, ui.KeyComma, a.openSettings)
	ui.Shortcut(ui.Cmd, ui.KeyO, func() { a.choosePath(false) })
	ui.Shortcut(ui.Cmd|ui.Shift, ui.KeyO, func() { a.choosePath(true) })
	ui.Shortcut(ui.Cmd, ui.KeyS, a.saveCurrent)
	ui.Shortcut(ui.Cmd, ui.KeyW, a.closeCurrent)
	split := func() {
		if !ui.Current().ShortcutRepeated() && a.canRunMenu(false) {
			a.splitEditor(a.tabs.active.Peek())
		}
	}
	ui.Shortcut(ui.Cmd, ui.KeyBackslash, split)
	ui.Shortcut(ui.Cmd|ui.Alt, ui.KeyBackslash, split)
	for i, key := range []ui.Key{ui.Key1, ui.Key2, ui.Key3} {
		ui.Shortcut(ui.Cmd, key, func() {
			if !a.canRunMenu(false) {
				return
			}
			// Resolve the current layout, including splits added or moved since startup.
			groups := a.tabs.layout.Peek().groups()
			if i < len(groups) {
				a.selectGroup(groups[i])
				groups[i].focus()
			}
		})
	}
	ui.Shortcut(ui.Cmd, ui.KeyP, a.quickOpen)
	ui.Shortcut(ui.Cmd|ui.Shift, ui.KeyP, a.showCommands)
	ui.Shortcut(ui.Cmd|ui.Shift, ui.KeyF, func() { a.find(1) })
	ui.Shortcut(ui.Cmd|ui.Shift, ui.KeyH, func() {
		a.searchOptions.replacing.Set(true)
		a.find(1)
	})
	ui.Shortcut(ui.Cmd|ui.Shift, ui.KeyE, func() { a.showPanel(explorer) })
	ui.Shortcut(ui.Cmd|ui.Shift, ui.KeyG, func() { a.showPanel(source) })
	ui.Shortcut(ui.Cmd, ui.KeyB, a.toggleSidebar)
}

func (a *app) canRunMenu(allowQuickOpen bool) bool {
	return !a.confirm.Peek() && !a.files.confirm.Peek() && !a.scm.dialogOpen() &&
		a.picker.Peek() == nil && !a.prefs.open.Peek() && (allowQuickOpen || !a.quick.open.Peek())
}

// With a hidden title bar, MyGo opens the Windows and Linux menus on Alt or F10.
func (a *app) menu(goos string) *mygo.Menu {
	item := func(label, key string, run func()) *mygo.MenuItem {
		return &mygo.MenuItem{Label: label, Accelerator: "CmdOrCtrl+" + key, Click: func(_ *mygo.MenuItem, _ *mygo.Window) {
			a.win.Update(func() {
				if a.canRunMenu(key == "Shift+P") {
					run()
				}
			})
		}}
	}
	menus := []*mygo.MenuItem{
		{Label: loc.File(), Submenu: []*mygo.MenuItem{
			item(loc.OpenFileMenu(), "O", func() { a.choosePath(false) }),
			item(loc.OpenFolderMenu(), "Shift+O", func() { a.choosePath(true) }),
			mygo.Separator(), item(loc.Save(), "S", a.saveCurrent), item(loc.CloseTab(), "W", a.closeCurrent),
		}},
		{Role: mygo.RoleEditMenu},
		{Label: loc.View(), Submenu: []*mygo.MenuItem{
			item(loc.QuickCommands()+"…", "Shift+P", a.showCommands),
			item(loc.Settings()+"…", ",", a.openSettings),
			mygo.Separator(),
			item(loc.Explorer(), "Shift+E", func() { a.showPanel(explorer) }),
			item(loc.FindByName(), "P", a.quickOpen),
			item(loc.FindInFiles(), "Shift+F", func() { a.find(1) }),
			item(loc.SourceControl(), "Shift+G", func() { a.showPanel(source) }),
			item(loc.ToggleSidebar(), "B", a.toggleSidebar),
			mygo.Separator(), {Role: mygo.RoleToggleFullScreen},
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
	return mygo.NewMenu(menus)
}

func (a *app) onClose(e *mygo.CloseEvent) {
	if a.allowClose || !hasChanges(a.tabs.Peek()) {
		return
	}
	e.PreventDefault()
	quit := e.Quitting
	a.win.Update(func() {
		a.guard(nil, func() {
			a.allowClose = true
			if quit {
				mygo.App.Quit()
			} else {
				a.win.Close()
			}
		})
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

func main() {
	store, err := settings.Default()
	if err != nil {
		log.Printf("无法使用设置目录：%v", err)
	}
	history := newHistory(store)
	root, initial := history.startPath(os.Args[1:])
	a := newWorkbench(root, history)
	mygo.Theme.SetSource(mygo.ThemeSource(a.pref(colorTheme)))
	mygo.App.OnQuit(a.prefs.wait)
	mygo.App.OnQuit(history.wait)
	// The registered catalogs declare the supported languages. Respect the
	// system's per-app choice until the user selects a language in MTE.
	a.setLocale = mygo.App.SetLocale
	if a.prefs.layers[userScope].Peek()[displayLanguage] != "" {
		a.applyPreference(displayLanguage)
	}
	mygo.App.WhenReady(func() {
		a.win = mygo.NewWindow(mygo.WindowOptions{
			Title: "MTE", Width: 1180, Height: 760, MinWidth: 740, MinHeight: 430,
			TitleBarStyle: mygo.TitleBarHidden, TitleBarHeight: 38, BackgroundColor: "light-dark(#f8f8f8, #181818)",
			StateKey: "main", Content: ui.View(a.view),
		})
		a.win.OnClose(a.onClose)
		if runtime.GOOS == "darwin" {
			history.dock = &dockHistory{docs: mygo.App, post: a.win.Update}
			if recent := history.recent.Peek(); len(recent) > 0 {
				history.dock.sync(recent, false)
			}
		}
		updateMenu := func(string) {
			if menu := a.menu(runtime.GOOS); menu != nil {
				mygo.App.SetMenu(menu)
			}
		}
		updateMenu(mygo.App.Locale())
		mygo.App.OnLocaleChanged(updateMenu)
		if initial != "" {
			a.win.Update(func() { a.openPath(initial) })
		}
	})
	if runtime.GOOS == "darwin" {
		mygo.App.OnOpenFile(a.openFromDock)
	}
	if err := mygo.App.Run(); err != nil {
		log.Fatal(err)
	}
}
