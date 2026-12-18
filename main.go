package main

import (
	"context"
	"log"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/egoist/mygo"
	_ "github.com/egoist/mygo/locales/zh-Hans"
	"github.com/egoist/mygo/ui"

	"mte/internal/gitview"
	"mte/internal/settings"
)

type panel int

const (
	explorer panel = iota
	search
	source
)

type app struct {
	prefs       *preferenceState
	win         *mygo.Window
	root        *ui.Signal[string]
	panel       *ui.Signal[panel]
	hidden      *ui.Signal[bool]
	width       *ui.Signal[float32]
	expanded    *ui.Set[string]
	query       *ui.Signal[string]
	mode        *ui.Signal[int]
	searchInput *ui.TextInputElement
	git         *ui.Signal[*gitview.Status]
	gitError    *ui.Signal[string]
	cancelGit   context.CancelFunc
	refresh     *ui.Signal[int]

	tabs       *ui.Signal[[]*document]
	index      *ui.Signal[int]
	editor     ui.Element
	loading    *ui.Signal[bool]
	cancelLoad context.CancelFunc
	picker     *ui.Signal[*statusPicker]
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
	prefs := newPreferences(store, root)
	return &app{
		prefs: prefs,
		root:  ui.NewSignal(root), panel: ui.NewSignal(explorer), hidden: ui.NewSignal(prefs.value(sidebarVisible, workspaceScope) == "false"),
		width: ui.NewSignal[float32](252), expanded: ui.NewSet[string](),
		query: ui.NewSignal(""), mode: ui.NewSignal(0), refresh: ui.NewSignal(0),
		git: ui.NewSignal[*gitview.Status](nil), gitError: ui.NewSignal(""),
		tabs: ui.NewSignalFunc([]*document{}, nil), index: ui.NewSignal(0),
		loading: ui.NewSignal(false), picker: ui.NewSignal[*statusPicker](nil),
		confirm: ui.NewSignal(false), question: ui.NewSignal(""),
	}
}

func (a *app) choosePath(folder bool) {
	c := ui.Current()
	title := "打开文件"
	if folder {
		title = "打开文件夹"
	}
	opts := mygo.OpenDialogOptions{Parent: a.win, Title: title, Directory: folder, DefaultPath: a.root.Peek()}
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
		ui.Current().Toast(err.Error())
		return
	}
	if !info.IsDir() {
		if a.root.Peek() == "" {
			a.root.Set(filepath.Dir(path))
			a.switchPreferences(filepath.Dir(path))
		}
		a.openFile(path, 0, 0)
		return
	}
	if path == a.root.Peek() {
		a.reload()
		a.showPanel(explorer)
		return
	}
	a.guard(nil, func() {
		a.stopLoad()
		a.tabs.Set(nil)
		a.index.Set(0)
		a.root.Set(path)
		a.expanded.Clear()
		a.query.Set("")
		a.showPanel(explorer)
		a.switchPreferences(path)
	})
}

func (a *app) showPanel(p panel) {
	a.hidden.Set(false)
	a.panel.Set(p)
	if p == search {
		a.focusSearch()
	}
	if p == source {
		a.readGit()
	}
}

func (a *app) find(mode int) {
	a.mode.Set(mode)
	a.showPanel(search)
}

func (a *app) toggleSidebar() { a.hidden.Set(!a.hidden.Peek()) }

func (a *app) reload() {
	a.refresh.Update(func(n int) int { return n + 1 })
	a.readGit()
}

func (a *app) shortcuts() {
	ui.Shortcut(ui.Cmd, ui.KeyComma, a.openSettings)
	ui.Shortcut(ui.Cmd, ui.KeyO, func() { a.choosePath(false) })
	ui.Shortcut(ui.Cmd|ui.Shift, ui.KeyO, func() { a.choosePath(true) })
	ui.Shortcut(ui.Cmd, ui.KeyS, a.saveCurrent)
	ui.Shortcut(ui.Cmd, ui.KeyW, a.closeCurrent)
	ui.Shortcut(ui.Cmd, ui.KeyP, func() { a.find(0) })
	ui.Shortcut(ui.Cmd|ui.Shift, ui.KeyF, func() { a.find(1) })
	ui.Shortcut(ui.Cmd|ui.Shift, ui.KeyE, func() { a.showPanel(explorer) })
	ui.Shortcut(ui.Cmd|ui.Shift, ui.KeyG, func() { a.showPanel(source) })
	ui.Shortcut(ui.Cmd, ui.KeyB, a.toggleSidebar)
}

// Replace the default macOS file menu so Cmd+W closes a tab first.
func (a *app) menu() *mygo.Menu {
	item := func(label, key string, run func()) *mygo.MenuItem {
		return &mygo.MenuItem{Label: label, Accelerator: "CmdOrCtrl+" + key, Click: func(_ *mygo.MenuItem, _ *mygo.Window) {
			a.win.Update(func() {
				if !a.confirm.Peek() && a.picker.Peek() == nil && !a.prefs.open.Peek() {
					run()
				}
			})
		}}
	}
	return mygo.NewMenu([]*mygo.MenuItem{
		{Role: mygo.RoleAppMenu},
		{Label: "文件", Submenu: []*mygo.MenuItem{
			item("打开文件…", "O", func() { a.choosePath(false) }),
			item("打开文件夹…", "Shift+O", func() { a.choosePath(true) }),
			mygo.Separator(), item("保存", "S", a.saveCurrent), item("关闭标签页", "W", a.closeCurrent),
		}},
		{Role: mygo.RoleEditMenu},
		{Label: "查看", Submenu: []*mygo.MenuItem{
			item("设置…", ",", a.openSettings),
			mygo.Separator(),
			item("资源管理器", "Shift+E", func() { a.showPanel(explorer) }),
			item("按文件名查找", "P", func() { a.find(0) }),
			item("搜索文件内容", "Shift+F", func() { a.find(1) }),
			item("源代码管理", "Shift+G", func() { a.showPanel(source) }),
			item("切换侧边栏", "B", a.toggleSidebar),
			mygo.Separator(), {Role: mygo.RoleToggleFullScreen},
		}}, {Role: mygo.RoleWindowMenu},
	})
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

func startPath() (root, file string) {
	if len(os.Args) > 1 && !strings.HasPrefix(os.Args[1], "-") {
		p, err := filepath.Abs(os.Args[1])
		if err != nil {
			log.Fatal(err)
		}
		if stat, err := os.Stat(p); err == nil && stat.IsDir() {
			return p, ""
		}
		return filepath.Dir(p), p
	}
	// A Finder launch can start at the root of the volume.
	root, _ = os.Getwd()
	home, _ := os.UserHomeDir()
	if root == home || filepath.Dir(root) == root {
		root = ""
	}
	return root, ""
}

func main() {
	root, initial := startPath()
	store, err := settings.Default()
	if err != nil {
		log.Printf("无法使用设置目录：%v", err)
	}
	a := newConfiguredApp(root, store)
	mygo.Theme.SetSource(mygo.ThemeSource(a.pref(colorTheme)))
	mygo.App.OnQuit(a.prefs.wait)
	mygo.App.SetLanguages("zh-Hans")
	mygo.App.WhenReady(func() {
		a.win = mygo.NewWindow(mygo.WindowOptions{
			Title: "MTE", Width: 1180, Height: 760, MinWidth: 740, MinHeight: 430,
			TitleBarStyle: mygo.TitleBarHidden, TitleBarHeight: 38, BackgroundColor: "light-dark(#f8f8f8, #181818)",
			StateKey: "main", Content: ui.View(a.view),
		})
		a.win.OnClose(a.onClose)
		if runtime.GOOS == "darwin" {
			mygo.App.SetMenu(a.menu())
		}
		if initial != "" {
			a.win.Update(func() { a.openPath(initial) })
		}
	})
	if err := mygo.App.Run(); err != nil {
		log.Fatal(err)
	}
}
