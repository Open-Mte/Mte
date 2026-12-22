package app

import (
	"errors"
	"path/filepath"
	"strconv"
	"testing"

	"github.com/egoist/mygo/ui"

	"mte/internal/loc"
)

type fakeTerminal struct {
	a                      *app
	dir, title             string
	profile                terminalProfile
	exit                   func()
	closed, cleared, found int
}

func (f *fakeTerminal) View() ui.Element {
	return ui.Box().Focusable().Label(f.title).OnKey(func(e ui.KeyEvent) bool {
		return f.a.terminalKey(e.Mods, e.Key) || e.Mods&ui.Ctrl != 0
	})
}

func (f *fakeTerminal) Title() string { return f.title }
func (f *fakeTerminal) Dir() string   { return f.dir }
func (f *fakeTerminal) Close()        { f.closed++ }
func (f *fakeTerminal) Clear()        { f.cleared++ }
func (f *fakeTerminal) Find()         { f.found++ }

func fakeTerminals(a *app) *[]*fakeTerminal {
	var sessions []*fakeTerminal
	a.terminals.start = func(dir string, profile terminalProfile, onExit func()) (terminalSession, error) {
		f := &fakeTerminal{a: a, dir: dir, profile: profile, exit: onExit, title: "Shell " + strconv.Itoa(len(sessions)+1)}
		sessions = append(sessions, f)
		return f, nil
	}
	return &sessions
}

func TestTerminalPanel(t *testing.T) {
	a, tt, d := openStatusFile(t, "file.go", "package test")
	sessions := fakeTerminals(a)
	quick, ok := tt.AccessByRole(ui.RoleButton, loc.QuickOpen())
	sidebarBtn, hasSidebar := tt.AccessByRole(ui.RoleButton, loc.ToggleSidebar())
	panelBtn, hasPanel := tt.AccessByRole(ui.RoleButton, loc.ToggleTerminal())
	if !ok || !hasSidebar || !hasPanel || sidebarBtn.Bounds.X <= quick.Bounds.X+quick.Bounds.W || panelBtn.Bounds.X <= sidebarBtn.Bounds.X {
		t.Fatalf("layout controls should sit to the right of quick open: quick=%+v sidebar=%+v panel=%+v", quick, sidebarBtn, panelBtn)
	}
	click(t, tt, loc.ToggleSidebar())
	if !a.hidden.Peek() {
		t.Fatal("titlebar sidebar toggle did not hide sidebar")
	}
	click(t, tt, loc.ToggleSidebar())
	if a.hidden.Peek() {
		t.Fatal("titlebar sidebar toggle did not restore sidebar")
	}
	editor := a.activeEditor()
	before := editor.Bounds()
	tt.Key(ui.Ctrl, ui.KeyBackquote)
	p := &a.terminals
	if len(*sessions) != 1 || (*sessions)[0].dir != a.root.Peek() || !tt.Focused("Shell 1") || !a.terminalFocused() {
		t.Fatalf("terminal did not start in the workspace or gain focus: %q", tt.Texts())
	}
	tt.ClickAt(editor.Bounds().Center())
	if !d.edit.Focused() {
		t.Fatal("editor did not take focus")
	}
	click(t, tt, loc.ToggleTerminal())
	if p.visible.Peek() || !d.edit.Focused() {
		t.Fatal("titlebar panel toggle should hide the visible terminal even from the editor")
	}
	click(t, tt, loc.ToggleTerminal())
	if !p.visible.Peek() || !tt.Focused("Shell 1") {
		t.Fatal("titlebar panel toggle did not reopen the terminal")
	}
	tt.ClickAt(editor.Bounds().Center())
	if !d.edit.Focused() {
		t.Fatal("editor did not take focus")
	}
	tt.Key(ui.Ctrl, ui.KeyBackquote)
	if !tt.Focused("Shell 1") || len(*sessions) != 1 {
		t.Fatal("toggle from the editor should focus the visible terminal")
	}
	tt.Key(ui.Ctrl, ui.KeyBackquote)
	if p.visible.Peek() || !d.edit.Focused() || (*sessions)[0].closed != 0 {
		t.Fatal("toggle from the shell should hide it without terminating it")
	}
	tt.Key(ui.Ctrl, ui.KeyBackquote)
	panel, ok := tt.AccessByRole(ui.RoleRegion, loc.Terminal())
	if !ok || panel.Bounds.Y <= before.Y || panel.Bounds.H != terminalHeight || editor.Bounds().H >= before.H {
		t.Fatalf("terminal layout: %+v, editor %v → %v", panel, before, editor.Bounds())
	}
	pos := ui.Point{X: panel.Bounds.X + 60, Y: panel.Bounds.Y - 1}
	tt.Drag(pos, ui.Point{X: pos.X, Y: pos.Y - 44})
	h := p.height.Peek()
	if h < terminalHeight+40 {
		t.Fatalf("divider didn't move: %v", h)
	}
	click(t, tt, loc.MaximizeTerminal())
	if !p.maximized.Peek() || p.active.Peek().view.Bounds().H <= h || !tt.Focused("Shell 1") {
		t.Fatalf("maximization lost shell: %v, %q", p.active.Peek().view.Bounds(), tt.Texts())
	}
	click(t, tt, loc.RestoreTerminal())
	if !tt.Focused("Shell 1") || p.height.Peek() != h || !editor.Valid() {
		t.Fatal("restore must retain panel height and editor")
	}
	click(t, tt, loc.HideTerminal())
	if !d.edit.Focused() || editor.Bounds() != before || (*sessions)[0].closed != 0 || a.terminalFocused() {
		t.Fatal("hiding the terminal must restore the editor and preserve the process")
	}
	tt.Key(ui.Ctrl, ui.KeyBackquote)
	if len(*sessions) != 1 || !tt.Focused("Shell 1") {
		t.Fatal("reopening created a new shell or lost focus")
	}
	click(t, tt, loc.MaximizeTerminal())
	click(t, tt, loc.KillTerminal())
	tt.Frame()
	if p.visible.Peek() || p.active.Peek() != nil || (*sessions)[0].closed != 1 || !d.edit.Focused() {
		t.Fatal("killing the only shell must dismiss the panel")
	}
}

func TestTerminalFolderAndBackgroundExit(t *testing.T) {
	root := t.TempDir()
	write(t, root, filepath.Join("sub dir", "note.txt"), "text")
	write(t, root, "file.go", "package test")
	a, tt := testApp(t, root)
	d := openPreferenceFile(t, a, tt, "file.go")
	sessions := fakeTerminals(a)
	explorerMenu(t, tt, "sub dir")
	chooseExplorerItem(t, tt, loc.OpenInTerminal())
	click(t, tt, loc.SplitTerminal())
	if len(*sessions) != 2 || (*sessions)[0].dir != filepath.Join(root, "sub dir") || (*sessions)[1].dir != (*sessions)[0].dir {
		t.Fatal("the explorer launch and its split must use the selected directory")
	}
	tt.ClickAt(a.activeEditor().Bounds().Center())
	(*sessions)[1].exit()
	tt.Frame()
	if !d.edit.Focused() || !a.terminals.visible.Peek() || (*sessions)[1].closed != 1 {
		t.Fatal("background exit stole focus from editor or dismissed the other shell")
	}
}

func TestTerminalGroups(t *testing.T) {
	a, tt := testApp(t, t.TempDir())
	sessions := fakeTerminals(a)
	tt.Key(ui.Ctrl, ui.KeyBackquote)
	click(t, tt, loc.NewTerminal())
	if tt.HasExactText(loc.SplitTerminal()) || tt.HasExactText(loc.KillTerminal()) {
		t.Fatal("toolbar split and kill buttons should hide when the session list is visible")
	}
	hoverTerminalRow(t, tt, "Shell 2")
	click(t, tt, loc.SplitTerminal())
	p := &a.terminals
	if len(*sessions) != 3 || len(p.groups.Peek()) != 2 || len(p.group().panes) != 2 || !tt.Focused("Shell 3") {
		t.Fatal("new terminal and split should create two groups", tt.Texts())
	}
	left, right := p.group().panes[0], p.group().panes[1]
	if left.view.Bounds().X >= right.view.Bounds().X || left.view.Bounds().W < 100 {
		t.Fatal("bad split geometry", left.view.Bounds(), right.view.Bounds())
	}
	clickTerminalRow(t, tt, "Shell 2")
	if p.active.Peek() != left || !tt.Focused("Shell 2") {
		t.Fatal("split didn't receive focus")
	}
	clickTerminalRow(t, tt, "Shell 1")
	if !tt.Focused("Shell 1") || left.view.Valid() || right.view.Valid() {
		t.Fatal("group switch must only show the active group")
	}
	(*sessions)[1].exit()
	tt.Frame()
	if !tt.Focused("Shell 1") || (*sessions)[1].closed != 1 {
		t.Fatal("an inactive shell exit moved focus")
	}
	clickTerminalRow(t, tt, "Shell 3")
	tt.Resize(740, 430)
	tt.Frame() // The size binding collapses the list on the next layout.
	if !tt.Focused("Shell 3") || p.active.Peek().view.Bounds().W < 350 {
		t.Fatal("narrow window did not collapse the session list", tt.Focused("Shell 3"), p.active.Peek().view.Bounds(), tt.Texts())
	}
	click(t, tt, loc.KillTerminal())
	if (*sessions)[2].closed != 1 || !tt.Focused("Shell 1") {
		t.Fatal("killing one shell should switch to its neighbor")
	}
	click(t, tt, loc.HideTerminal())
	(*sessions)[0].exit()
	tt.Frame()
	if p.visible.Peek() || len(p.groups.Peek()) != 0 || (*sessions)[0].closed != 1 {
		t.Fatal("hidden session didn't finish")
	}
}

func TestTerminalCommandsAndCleanup(t *testing.T) {
	a, tt := testApp(t, t.TempDir())
	sessions := fakeTerminals(a)
	command := func(name string) {
		tt.Key(ui.Cmd|ui.Shift, ui.KeyP)
		tt.Type(name)
		tt.Key(0, ui.KeyEnter)
		tt.Frame()
	}
	command("new terminal")
	until(t, tt, func() bool { return tt.Focused("Shell 1") })
	command("toggle terminal")
	until(t, tt, func() bool { return !a.terminals.visible.Peek() })
	command("切换终端")
	until(t, tt, func() bool { return tt.Focused("Shell 1") })
	command("clear terminal")
	command("find in terminal")
	if (*sessions)[0].cleared != 1 || (*sessions)[0].found != 1 {
		t.Fatal("command targeted the wrong session")
	}
	command("split terminal")
	click(t, tt, loc.HideTerminal())
	a.openPath(t.TempDir())
	tt.Frame()
	if len(*sessions) != 2 || (*sessions)[0].closed != 1 || (*sessions)[1].closed != 1 || a.terminals.active.Peek() != nil {
		t.Fatal("workspace switch must clean up all sessions")
	}
	a.terminals.start = func(string, terminalProfile, func()) (terminalSession, error) { return nil, errors.New("unavailable") }
	tt.Key(ui.Ctrl, ui.KeyBackquote)
	if a.terminals.visible.Peek() || len(a.terminals.groups.Peek()) != 0 {
		t.Fatal("failed launch left an empty panel")
	}
}

func TestTerminalMaximizedOpenDocument(t *testing.T) {
	root := t.TempDir()
	write(t, root, "index.md", "existing")
	write(t, root, "draft.txt", "new")
	a, tt := testApp(t, root)
	sessions := fakeTerminals(a)
	first := openPreferenceFile(t, a, tt, "index.md")
	tt.Key(ui.Ctrl, ui.KeyBackquote)
	for _, file := range []string{"index.md", "draft.txt"} {
		click(t, tt, loc.MaximizeTerminal())
		click(t, tt, file)
		until(t, tt, func() bool {
			d := a.current()
			return d != nil && filepath.Base(d.path) == file && d.edit.Focused()
		})
		if !a.terminals.visible.Peek() || a.terminals.maximized.Peek() || len(*sessions) != 1 || (*sessions)[0].closed != 0 {
			t.Fatal("opening a file should reveal it above the running terminal")
		}
		if file == "index.md" && first != a.current() {
			t.Fatal("opening the same file replaced its editor")
		}
	}
}

func TestTerminalWindowLifetime(t *testing.T) {
	a := newApp(t.TempDir())
	sessions := fakeTerminals(a)
	tt := ui.NewTester(a.view, 1050, 680)
	tt.Key(ui.Ctrl, ui.KeyBackquote)
	click(t, tt, loc.NewTerminal())
	tt.SetLocale("en")
	if !tt.HasExactText("Launch Profile…") || len(*sessions) != 2 || (*sessions)[0].closed != 0 || (*sessions)[1].closed != 0 {
		t.Error("locale change must preserve active and background terminals")
	}
	tt.SetLocale("")
	click(t, tt, loc.HideTerminal())
	tt.Close()
	for _, session := range *sessions {
		if session.closed != 1 {
			t.Fatal("closing the window should terminate each hidden session exactly once")
		}
	}
}
