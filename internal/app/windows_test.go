package app

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"mte/internal/languages"
	"mte/internal/loc"
	"mte/internal/settings"
)

type testWindowHarness struct {
	t          *testing.T
	mgr        *windowManager
	testers    map[*app]*ui.Tester
	contexts   map[*app]*ui.Context
	titles     map[*app]string
	winMenus   map[*app]*mygo.Menu
	appMenu    *mygo.Menu
	appMenuSet int
	focused    []*app
	closed     []*app
}

func newTestWindowHarness(t *testing.T, store settings.Store, goos string) *testWindowHarness {
	t.Helper()
	h := newHistory(store)
	mgr := newWindowManager(store, h)
	mgr.goos = goos
	th := &testWindowHarness{
		t:        t,
		mgr:      mgr,
		testers:  make(map[*app]*ui.Tester),
		contexts: make(map[*app]*ui.Context),
		titles:   make(map[*app]string),
		winMenus: make(map[*app]*mygo.Menu),
	}
	mgr.setLocale = func(string) {}
	mgr.setThemeSource = func(mygo.ThemeSource) {}
	mgr.setAppMenu = func(menu *mygo.Menu) {
		th.appMenu = menu
		th.appMenuSet++
	}
	mgr.setDockMenu = func(*mygo.Menu) {}
	mgr.setJumpList = func([]mygo.JumpListTask) error { return nil }
	mgr.focusApp = func() {}
	mgr.setWinTheme = func(*app, mygo.ThemeSource) {}
	mgr.updateTitle = func(a *app, title string) {
		th.titles[a] = title
	}
	mgr.setWinMenu = func(a *app, menu *mygo.Menu) {
		th.winMenus[a] = menu
	}
	mgr.focusWindow = func(a *app) {
		th.focused = append(th.focused, a)
	}
	mgr.closeWindow = func(a *app) {
		th.closed = append(th.closed, a)
		th.closeApp(a)
	}
	mgr.runOnWindow = func(a *app, fn func()) {
		c := th.contexts[a]
		tt := th.testers[a]
		if c == nil || tt == nil {
			return
		}
		c.Post(fn)
		tt.Frame()
	}
	mgr.openWindow = func(a *app, opts mygo.WindowOptions, restoreSession bool, files []string) {
		th.titles[a] = opts.Title
		var c *ui.Context
		tt := ui.NewTester(func() { c = ui.Current(); a.view() }, 1050, 680)
		th.testers[a] = tt
		th.contexts[a] = c
		mgr.syncMenuFor(a)
		c.Post(func() { a.startInitialFiles(restoreSession, files) })
		tt.Frame()
		until(t, tt, func() bool { return !a.sessionBusy() })
	}
	t.Cleanup(func() {
		for _, a := range slices.Clone(mgr.windows) {
			th.closeApp(a)
		}
		mgr.onQuit()
	})
	return th
}

func (th *testWindowHarness) closeApp(a *app) {
	if tt, ok := th.testers[a]; ok {
		delete(th.testers, a)
		delete(th.contexts, a)
		tt.Close()
	}
	th.mgr.onClosed(a)
}

func TestStartWindowsPersistenceAndArgs(t *testing.T) {
	store := settings.Store{Dir: t.TempDir()}
	projA, projB, gone := t.TempDir(), t.TempDir(), filepath.Join(t.TempDir(), "missing")
	write(t, projA, "main.go", "package main")

	h := newHistory(store)
	launches := h.startWindows([]string{projA, projB, filepath.Join(projA, "main.go"), projA}, "")
	if len(launches) != 2 {
		t.Fatalf("expected 2 deduplicated launches, got %d: %+v", len(launches), launches)
	}
	if launches[0].root != projA || len(launches[0].files) != 1 || launches[0].files[0] != filepath.Join(projA, "main.go") {
		t.Fatalf("unexpected launch[0]: %+v", launches[0])
	}
	if launches[1].root != projB || len(launches[1].files) != 0 {
		t.Fatalf("unexpected launch[1]: %+v", launches[1])
	}

	emptyLaunch := h.startWindows([]string{"--new-window"}, "")
	if len(emptyLaunch) != 1 || emptyLaunch[0].root != "" || emptyLaunch[0].restoreSession {
		t.Fatalf("expected fresh empty window for --new-window, got %+v", emptyLaunch)
	}

	h.saveWindows([]string{projA, gone, projB, projA})
	h.wait()

	reloaded := newHistory(store)
	restored := reloaded.startWindows(nil, "")
	if len(restored) != 2 || restored[0].root != projA || restored[1].root != projB {
		t.Fatalf("expected restored [projA, projB], got %+v", restored)
	}
}

func TestMultiWindowOpenSwitchAndDeduplicate(t *testing.T) {
	store := settings.Store{Dir: t.TempDir()}
	projA, projB, projC := t.TempDir(), t.TempDir(), t.TempDir()
	subDir := filepath.Join(projA, "sub")
	if err := os.MkdirAll(subDir, 0o755); err != nil {
		t.Fatal(err)
	}
	write(t, projA, "a.txt", "alpha")
	write(t, projB, "b.txt", "beta")
	write(t, projC, "c.txt", "gamma")

	th := newTestWindowHarness(t, store, "darwin")
	winA := th.mgr.open(projA, nil, true)
	winB := th.mgr.open(projB, nil, true)

	if len(th.mgr.windows) != 2 {
		t.Fatalf("expected 2 windows, got %d", len(th.mgr.windows))
	}
	if th.titles[winA] != windowTitle(projA, winA.titlebarBrand()) || th.titles[winB] != windowTitle(projB, winB.titlebarBrand()) {
		t.Fatalf("unexpected window titles: %q, %q", th.titles[winA], th.titles[winB])
	}

	// Opening projA from winB focuses winA rather than duplicating or switching winB.
	th.focused = nil
	th.contexts[winB].Post(func() { winB.openPath(projA) })
	th.testers[winB].Frame()
	if len(th.mgr.windows) != 2 || winB.root.Peek() != projB {
		t.Fatalf("winB should stay on projB without duplicating winA: roots=%q len=%d", winB.root.Peek(), len(th.mgr.windows))
	}
	if len(th.focused) == 0 || th.focused[len(th.focused)-1] != winA || th.mgr.active != winA {
		t.Fatalf("expected winA to be focused, got focused=%v active=%v", th.focused, th.mgr.active)
	}

	// Cmd+Shift+N opens a new empty window.
	th.testers[winA].Key(ui.Cmd|ui.Shift, ui.KeyN)
	if len(th.mgr.windows) != 3 {
		t.Fatalf("expected 3 windows after Cmd+Shift+N, got %d", len(th.mgr.windows))
	}
	winEmpty := th.mgr.windows[2]
	if winEmpty.root.Peek() != "" || th.titles[winEmpty] != winEmpty.titlebarBrand() {
		t.Fatalf("expected empty window, got root=%q title=%q", winEmpty.root.Peek(), th.titles[winEmpty])
	}

	// Switch Window picker lists open windows and focuses the selected one.
	th.contexts[winB].Post(winB.switchWindowPicker)
	th.testers[winB].Frame()
	if !th.testers[winB].HasExactText(filepath.Base(projA)) || !th.testers[winB].HasExactText(loc.CurrentWindow()) {
		t.Fatalf("switch window picker missing entries: %q", th.testers[winB].Texts())
	}
	click(t, th.testers[winB], filepath.Base(projA))
	if th.mgr.active != winA {
		t.Fatalf("expected switch window picker to focus winA")
	}

	// Open Recent in New Window opens projC in a new window.
	th.mgr.history.remember(projC, true)
	th.contexts[winA].Post(func() { winA.openRecentPicker(true) })
	th.testers[winA].Frame()
	if !th.testers[winA].HasExactText(loc.WindowOpenBadge()) {
		t.Fatalf("open recent picker missing open badge: %q", th.testers[winA].Texts())
	}
	click(t, th.testers[winA], filepath.Base(projC))
	if len(th.mgr.windows) != 4 || th.mgr.windows[3].root.Peek() != projC {
		t.Fatalf("expected projC to open in 4th window, got %d windows", len(th.mgr.windows))
	}

	// Subfolder open in new window works cleanly.
	th.contexts[winA].Post(func() { winA.openInNewWindow(subDir) })
	th.testers[winA].Frame()
	if len(th.mgr.windows) != 5 || th.mgr.windows[4].root.Peek() != subDir {
		t.Fatalf("expected subfolder to open in new window, got %d windows", len(th.mgr.windows))
	}
}

func TestMultiWindowExternalAndSecondInstance(t *testing.T) {
	store := settings.Store{Dir: t.TempDir()}
	projA, projB, projC := t.TempDir(), t.TempDir(), t.TempDir()
	fileA := filepath.Join(projA, "main.go")
	write(t, projA, "main.go", "package main")

	th := newTestWindowHarness(t, store, "darwin")
	winA := th.mgr.open(projA, nil, true)

	// Second instance with another project opens a new window.
	th.mgr.handleSecondInstance([]string{projB}, "")
	if len(th.mgr.windows) != 2 || th.mgr.windows[1].root.Peek() != projB {
		t.Fatalf("expected second instance to open projB in new window, got %d", len(th.mgr.windows))
	}

	// Second instance with a file inside projA focuses winA and opens the file there.
	th.mgr.handleSecondInstance([]string{fileA}, "")
	until(t, th.testers[winA], func() bool { return winA.current() != nil })
	if len(th.mgr.windows) != 2 || th.mgr.active != winA || winA.current().path != fileA {
		t.Fatalf("expected fileA to open in existing winA: windows=%d active=%v cur=%v", len(th.mgr.windows), th.mgr.active == winA, winA.current())
	}

	// Second instance with -n opens a fresh empty window, which external folder opening reuses.
	th.mgr.handleSecondInstance([]string{"-n"}, "")
	if len(th.mgr.windows) != 3 || th.mgr.windows[2].root.Peek() != "" {
		t.Fatalf("expected -n to open empty window, got %d", len(th.mgr.windows))
	}
	emptyWin := th.mgr.windows[2]
	th.mgr.openExternalPath(projC)
	until(t, th.testers[emptyWin], func() bool { return emptyWin.root.Peek() == projC })
	if len(th.mgr.windows) != 3 {
		t.Fatalf("expected empty active window to be reused for projC, got %d windows", len(th.mgr.windows))
	}

	// Closing all windows and activating the app reopens a new window.
	for _, w := range slices.Clone(th.mgr.windows) {
		th.closeApp(w)
	}
	if len(th.mgr.windows) != 0 {
		t.Fatalf("expected 0 windows")
	}
	th.mgr.onActivate(false)
	if len(th.mgr.windows) != 1 || th.mgr.windows[0].root.Peek() != "" {
		t.Fatalf("expected onActivate(false) to open a new empty window, got %d", len(th.mgr.windows))
	}
}

func TestMultiWindowPreferencesAndKeybindingsSync(t *testing.T) {
	store := settings.Store{Dir: t.TempDir()}
	projA, projB := t.TempDir(), t.TempDir()
	write(t, projA, "a.txt", "hello")
	write(t, projB, "b.txt", "world")

	th := newTestWindowHarness(t, store, "darwin")
	winA := th.mgr.open(projA, nil, true)
	winB := th.mgr.open(projB, nil, true)

	// Changing a user preference in winA syncs to winB.
	th.contexts[winA].Post(func() { winA.changePreference(userScope, wordWrap, "true") })
	th.testers[winA].Frame()
	if winB.pref(wordWrap) != "true" {
		t.Fatalf("expected user preference wordWrap=true to sync to winB, got %q", winB.pref(wordWrap))
	}

	// Changing a workspace preference in winA stays isolated to winA.
	th.contexts[winA].Post(func() { winA.changePreference(workspaceScope, fontSize, "18") })
	th.testers[winA].Frame()
	if winA.pref(fontSize) != "18" || winB.pref(fontSize) == "18" {
		t.Fatalf("workspace preference bled across windows: A=%q B=%q", winA.pref(fontSize), winB.pref(fontSize))
	}

	// Changing a keybinding in winA syncs to winB.
	custom := keyOf(ui.Cmd|ui.Alt, ui.KeyN)
	th.contexts[winA].Post(func() {
		if err := winA.applyKeys("workbench.newWindow", []hotkey{custom}); err != nil {
			t.Errorf("applyKeys failed: %v", err)
		}
	})
	th.testers[winA].Frame()
	if got := winB.keys.peek("workbench.newWindow"); !slices.Equal(got, []hotkey{custom}) {
		t.Fatalf("expected keybinding change to sync to winB, got %v", got)
	}
	th.mgr.waitConfig()
}

func TestMultiWindowMenuTracking(t *testing.T) {
	store := settings.Store{Dir: t.TempDir()}
	projA, projB := t.TempDir(), t.TempDir()
	write(t, projA, "a.txt", "alpha")

	// macOS: only the active window updates App.SetMenu, and closing all windows installs emptyMenu.
	th := newTestWindowHarness(t, store, "darwin")
	winA := th.mgr.open(projA, nil, true)
	winB := th.mgr.open(projB, nil, true)
	if th.mgr.active != winB {
		t.Fatalf("expected winB to be active")
	}

	// Verify File menu includes multi-window items.
	if th.appMenu == nil {
		t.Fatal("expected app menu to be installed")
	}
	files := th.appMenu.Items()[1].Submenu
	for _, want := range []struct{ label, acc string }{
		{loc.NewWindow(), "CmdOrCtrl+Shift+N"},
		{loc.OpenFolderNewWindow(), ""},
		{loc.OpenRecent(), ""},
		{loc.CmdCloseWindow(), "CmdOrCtrl+Shift+W"},
	} {
		if !slices.ContainsFunc(files, func(it *mygo.MenuItem) bool {
			return it.Label == want.label && (want.acc == "" || it.Accelerator == want.acc)
		}) {
			t.Fatalf("missing File menu item %q (%q)", want.label, want.acc)
		}
	}

	// Changing state in inactive winA must NOT overwrite the macOS global menu bar.
	before := th.appMenuSet
	th.contexts[winA].Post(winA.newUntitled)
	th.testers[winA].Frame()
	if th.appMenuSet != before {
		t.Fatalf("inactive window overwrote macOS menu bar (%d -> %d)", before, th.appMenuSet)
	}

	// Focusing winA updates the global menu bar.
	th.mgr.onFocus(winA)
	if th.appMenuSet <= before {
		t.Fatalf("focusing winA did not refresh macOS menu bar")
	}

	// Closing all windows installs the no-window macOS menu with New Window.
	th.closeApp(winA)
	th.closeApp(winB)
	if th.appMenu == nil || len(th.appMenu.Items()) != 4 {
		t.Fatalf("expected no-window macOS menu, got %v", th.appMenu)
	}
	if !slices.ContainsFunc(th.appMenu.Items()[1].Submenu, func(it *mygo.MenuItem) bool {
		return it.Label == loc.NewWindow()
	}) {
		t.Fatalf("no-window menu missing New Window item")
	}

	// Linux/Windows: each window gets its own per-window menu.
	thLinux := newTestWindowHarness(t, store, "linux")
	lA := thLinux.mgr.open(projA, nil, true)
	lB := thLinux.mgr.open(projB, nil, true)
	if thLinux.winMenus[lA] == nil || thLinux.winMenus[lB] == nil {
		t.Fatalf("expected per-window menus on Linux")
	}
}

func TestMultiWindowQuitRestoresAllOpenProjects(t *testing.T) {
	store := settings.Store{Dir: t.TempDir()}
	projA, projB := t.TempDir(), t.TempDir()
	write(t, projA, "a.txt", "one")
	write(t, projB, "b.txt", "two")

	th := newTestWindowHarness(t, store, "darwin")
	winA := th.mgr.open(projA, nil, true)
	winB := th.mgr.open(projB, nil, true)

	// Edit a file in each window and finish sessions under a simulated Cmd+Q.
	openPreferenceFile(t, winA, th.testers[winA], "a.txt")
	th.testers[winA].Type("A:")
	openPreferenceFile(t, winB, th.testers[winB], "b.txt")
	th.testers[winB].Type("B:")

	// First OnBeforeQuit captures both open windows.
	th.mgr.onBeforeQuit(&mygo.QuitEvent{})
	th.mgr.continuingQuit = true
	closeSession(t, winA, th.testers[winA], th.contexts[winA])
	th.closeApp(winA)

	// Re-triggered OnBeforeQuit during quit continuation must NOT overwrite [projA, projB] with [projB].
	th.mgr.onBeforeQuit(&mygo.QuitEvent{})
	closeSession(t, winB, th.testers[winB], th.contexts[winB])
	th.closeApp(winB)
	th.mgr.onQuit()

	reloaded := newHistory(store)
	launches := reloaded.startWindows(nil, "")
	if len(launches) != 2 || launches[0].root != projA || launches[1].root != projB {
		t.Fatalf("expected restart to restore [projA, projB], got %+v", launches)
	}

	// Verify each workspace kept its own independent session drafts.
	sA, err := readSession(store, projA)
	if err != nil || sA == nil || len(sA.Files) != 1 || sA.Files[0].Draft == nil || *sA.Files[0].Draft != "A:one" {
		t.Fatalf("projA session mismatch: %+v %v", sA, err)
	}
	sB, err := readSession(store, projB)
	if err != nil || sB == nil || len(sB.Files) != 1 || sB.Files[0].Draft == nil || *sB.Files[0].Draft != "B:two" {
		t.Fatalf("projB session mismatch: %+v %v", sB, err)
	}
}

func TestSecondEmptyWindowDoesNotOverwritePrimaryEmptySession(t *testing.T) {
	store := settings.Store{Dir: t.TempDir()}
	th := newTestWindowHarness(t, store, "darwin")
	first := th.mgr.open("", nil, true)
	second := th.mgr.openNewWindow()

	if !first.sessionEnabled() {
		t.Fatal("first empty window should own empty session")
	}
	if second.sessionEnabled() {
		t.Fatal("second empty window must not overwrite primary empty session")
	}

	th.contexts[first].Post(first.newUntitled)
	th.testers[first].Frame()
	th.testers[first].Type("first draft")
	closeSession(t, first, th.testers[first], th.contexts[first])

	// Second empty window with unsaved draft prompts via guard instead of clobbering first's backup.
	th.contexts[second].Post(second.newUntitled)
	th.testers[second].Frame()
	th.testers[second].Type("second draft")
	closed := false
	th.contexts[second].Post(func() { second.finishSession(func() { closed = true }) })
	th.testers[second].Frame()
	if closed || !second.confirm.Peek() {
		t.Fatal("expected second empty window to prompt for unsaved edits instead of clobbering primary session")
	}

	saved, err := readSession(store, "")
	if err != nil || saved == nil || len(saved.Files) != 1 || saved.Files[0].Draft == nil || *saved.Files[0].Draft != "first draft" {
		t.Fatalf("primary empty session was modified: %+v %v", saved, err)
	}
}

func TestDockAndTaskbarNewWindowMenu(t *testing.T) {
	store := settings.Store{Dir: t.TempDir()}

	// macOS Dock right-click menu provides "New Window" and opens + focuses a new window on click.
	thMac := newTestWindowHarness(t, store, "darwin")
	var dockMenu *mygo.Menu
	appFocused := 0
	thMac.mgr.setDockMenu = func(menu *mygo.Menu) { dockMenu = menu }
	thMac.mgr.focusApp = func() { appFocused++ }
	thMac.mgr.syncTaskbarMenu()
	if dockMenu == nil || len(dockMenu.Items()) != 1 || dockMenu.Items()[0].Label != loc.NewWindow() || dockMenu.Items()[0].Click == nil {
		t.Fatalf("unexpected macOS dock menu: %+v", dockMenu)
	}
	dockMenu.Items()[0].Click(dockMenu.Items()[0], nil)
	if len(thMac.mgr.windows) != 1 || thMac.mgr.windows[0].root.Peek() != "" || appFocused != 1 {
		t.Fatalf("dock New Window click did not open and focus empty window: windows=%d focused=%d", len(thMac.mgr.windows), appFocused)
	}

	// Windows taskbar JumpList registers a "New Window" task launching with --new-window.
	thWin := newTestWindowHarness(t, store, "windows")
	var tasks []mygo.JumpListTask
	thWin.mgr.setJumpList = func(list []mygo.JumpListTask) error {
		tasks = list
		return nil
	}
	thWin.mgr.syncTaskbarMenu()
	if len(tasks) != 1 || tasks[0].Title != loc.NewWindow() || !slices.Equal(tasks[0].Args, []string{"--new-window"}) {
		t.Fatalf("unexpected Windows JumpList tasks: %+v", tasks)
	}
	// Invoking the JumpList task args on a running instance opens a new window.
	thWin.mgr.handleSecondInstance(tasks[0].Args, "")
	if len(thWin.mgr.windows) != 1 || thWin.mgr.windows[0].root.Peek() != "" {
		t.Fatalf("Windows JumpList task did not open a new window: %d", len(thWin.mgr.windows))
	}
}

func TestStartupMenuDedupAndBootLanguagesReuse(t *testing.T) {
	store := settings.Store{Dir: t.TempDir()}
	th := newTestWindowHarness(t, store, "darwin")
	bootLangs, bootErrs := languages.New(store.Dir)
	th.mgr.bootLangs, th.mgr.bootLangErrs = bootLangs, bootErrs

	first := th.mgr.open("", nil, false)
	if first.langs != bootLangs {
		t.Fatal("expected initial window to reuse boot language registry")
	}
	if th.mgr.bootLangs != nil {
		t.Fatal("expected boot language registry to be consumed once")
	}
	beforeFocus := th.appMenuSet
	th.mgr.onFocus(first)
	if th.appMenuSet != beforeFocus {
		t.Fatalf("re-focusing already-active window rebuilt macOS menu (%d -> %d)", beforeFocus, th.appMenuSet)
	}

	second := th.mgr.open("", nil, false)
	if second.langs == bootLangs {
		t.Fatal("expected subsequent window to load fresh language registry")
	}
	beforeSwitch := th.appMenuSet
	th.mgr.onFocus(first)
	if th.appMenuSet <= beforeSwitch {
		t.Fatal("focusing another window did not refresh macOS menu")
	}
}
