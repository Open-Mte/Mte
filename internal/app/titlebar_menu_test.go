package app

import (
	"testing"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"mte/internal/loc"
)

func TestTitlebarMenuVisibilityByPlatform(t *testing.T) {
	t.Run("darwin", func(t *testing.T) {
		_, tt := testAppOnPlatform(t, t.TempDir(), "darwin", 1180, 760)
		tt.SetTitleBar(ui.TitleBar{Height: 38, Left: 78, Bottom: 30})
		if _, ok := tt.AccessByRole(ui.RoleImage, "MTE"); ok {
			t.Fatal("macOS titlebar should not show the top-left app icon")
		}
		if _, ok := tt.AccessByRole(ui.RoleMenuBar, loc.MenuBar()); ok {
			t.Fatal("macOS titlebar should not show the in-window menu bar")
		}
	})

	for _, goos := range []string{"windows", "linux"} {
		t.Run(goos, func(t *testing.T) {
			_, tt := testAppOnPlatform(t, t.TempDir(), goos, 1180, 760)
			tt.SetTitleBar(ui.TitleBar{Height: 38, Right: 138, Bottom: 38})

			if _, ok := tt.AccessByRole(ui.RoleImage, "MTE"); !ok {
				t.Fatalf("%s titlebar missing top-left app icon", goos)
			}
			iconRect, ok := tt.Find("MTE")
			if !ok || iconRect.Y < 0 || iconRect.Y+iconRect.H > 38 || iconRect.X >= 40 {
				t.Fatalf("%s app icon not in top-left titlebar: %v", goos, iconRect)
			}
			if _, ok := tt.AccessByRole(ui.RoleMenuBar, loc.MenuBar()); !ok {
				t.Fatalf("%s titlebar missing menu bar", goos)
			}

			expected := []string{
				loc.File() + "(F)",
				loc.CmdEdit() + "(E)",
				loc.CmdSelection() + "(S)",
				loc.View() + "(V)",
				loc.CmdGo() + "(G)",
				loc.Terminal() + "(T)",
			}
			prevRight := iconRect.X + iconRect.W
			for _, label := range expected {
				r, ok := tt.Find(label)
				if !ok {
					t.Fatalf("%s titlebar missing %q menu", goos, label)
				}
				if r.Y < 0 || r.Y+r.H > 38 {
					t.Fatalf("%s menu %q outside titlebar: %v", goos, label, r)
				}
				if r.X < prevRight-1 {
					t.Fatalf("%s menu %q (%v) overlaps previous item ending at %.1f", goos, label, r, prevRight)
				}
				prevRight = r.X + r.W
			}
			if _, ok := tt.Find(loc.MoreMenus()); ok {
				t.Fatalf("%s wide titlebar should not show overflow menu button", goos)
			}
		})
	}
}

func TestTitlebarMenuDisplayLabel(t *testing.T) {
	if got := (titleMenuEntry{label: "File", mnemonic: 'F'}).displayLabel(); got != "File" {
		t.Fatalf("English menu label should omit mnemonic suffix: got %q", got)
	}
	if got := (titleMenuEntry{label: "文件", mnemonic: 'F'}).displayLabel(); got != "文件(F)" {
		t.Fatalf("Chinese menu label should include mnemonic suffix: got %q", got)
	}
}

func TestTitlebarMenuActionsMnemonicsAndHoverSwitch(t *testing.T) {
	root := t.TempDir()
	write(t, root, "main.go", "package main\n")

	a := newApp(root)
	a.goos = "windows"
	quitCalled := false
	a.manager = &windowManager{
		goos:        "windows",
		history:     a.history,
		quitApp:     func() { quitCalled = true },
		updateTitle: func(*app, string) {},
		setWinMenu:  func(*app, *mygo.Menu) {},
		setWinTheme: func(*app, mygo.ThemeSource) {},
		runOnWindow: func(_ *app, fn func()) { fn() },
	}
	tt := ui.NewTester(a.view, 1180, 760)
	t.Cleanup(func() {
		if u := tt.Untracked(); len(u) > 0 {
			t.Errorf("untracked reads: %v", u)
		}
		if u := tt.StaticEffects(); len(u) > 0 {
			t.Errorf("static effects: %v", u)
		}
		tt.Close()
	})
	tt.SetTitleBar(ui.TitleBar{Height: 38, Right: 138, Bottom: 38})
	until(t, tt, func() bool { return tt.HasText("main.go") })

	// Alt+F opens File menu with Preferences submenu, Recent submenu, New, Save, Auto Save, Exit.
	tt.Key(ui.Alt, ui.KeyF)
	for _, want := range []string{loc.NewUntitled(), loc.OpenRecent(), loc.AutoSave(), loc.CmdPreferences(), loc.Exit()} {
		if !tt.HasExactText(want) {
			t.Fatalf("File menu missing %q: %q", want, tt.Texts())
		}
	}
	click(t, tt, loc.NewUntitled())
	if a.current() == nil || !a.current().isUntitled() {
		t.Fatal("File > New Text File did not open an untitled document")
	}

	// Type in editor, use Selection > Select All, then Edit > Undo.
	tt.Type("hello")
	if a.current().edit.Buffer.String() != "hello" {
		t.Fatalf("unexpected buffer content: %q", a.current().edit.Buffer.String())
	}
	click(t, tt, loc.CmdSelection()+"(S)")
	if !tt.HasExactText(loc.CmdSelectAll()) || !tt.HasExactText(loc.CmdExpandSelection()) {
		t.Fatalf("Selection menu missing expected items: %q", tt.Texts())
	}
	click(t, tt, loc.CmdSelectAll())
	sel := a.current().edit.Selection()
	if sel.Start() != 0 || sel.End() != len("hello") {
		t.Fatalf("Selection > Select All did not select full buffer: %+v", sel)
	}

	undoStep := a.current().edit.Buffer.UndoName()
	wantUndo := loc.CmdUndo()
	if undoStep != "" {
		wantUndo = loc.CmdUndoNamed(undoStep)
	}
	click(t, tt, loc.CmdEdit()+"(E)")
	if !tt.HasExactText(wantUndo) || !tt.HasExactText(loc.FindInFiles()) {
		t.Fatalf("Edit menu missing expected items (%q): %q", wantUndo, tt.Texts())
	}
	click(t, tt, wantUndo)
	if a.current().edit.Buffer.String() != "" {
		t.Fatalf("Edit > Undo did not undo edit, got %q", a.current().edit.Buffer.String())
	}

	// Open File menu, hover over View to switch menus, then toggle sidebar.
	click(t, tt, loc.File()+"(F)")
	if !tt.HasExactText(loc.NewUntitled()) {
		t.Fatal("File menu did not open")
	}
	if err := tt.Hover(loc.View() + "(V)"); err != nil {
		t.Fatalf("hover View menu: %v", err)
	}
	if !tt.HasExactText(loc.ToggleSidebar()) {
		t.Fatalf("hovering View while File was open did not switch menus: %q", tt.Texts())
	}
	if a.hidden.Peek() {
		t.Fatal("expected sidebar visible initially")
	}
	click(t, tt, loc.ToggleSidebar())
	if !a.hidden.Peek() {
		t.Fatal("View > Toggle Sidebar did not hide sidebar")
	}

	// File > Exit should invoke quitApp.
	click(t, tt, loc.File()+"(F)")
	click(t, tt, loc.Exit())
	if !quitCalled {
		t.Fatal("File > Exit did not call quit")
	}
}

func TestTitlebarMenuOverflowOnNarrowWindow(t *testing.T) {
	_, tt := testAppOnPlatform(t, t.TempDir(), "windows", 740, 430)
	tt.SetTitleBar(ui.TitleBar{Height: 38, Right: 138, Bottom: 38})

	moreRect, ok := tt.Find(loc.MoreMenus())
	if !ok {
		t.Fatal("expected overflow menu button on narrow 740px Windows window")
	}
	searchRect, ok := tt.Find(loc.QuickOpen())
	if !ok {
		t.Fatal("missing quick open button")
	}
	backRect, ok := tt.Find(loc.GoBack())
	if !ok {
		t.Fatal("missing back navigation button")
	}
	fwdRect, ok := tt.Find(loc.GoForward())
	if !ok {
		t.Fatal("missing forward navigation button")
	}
	if moreRect.X+moreRect.W > backRect.X {
		t.Fatalf("overflow menu (%v) overlaps back button (%v)", moreRect, backRect)
	}
	if fwdRect.X+fwdRect.W > searchRect.X {
		t.Fatalf("forward button (%v) overlaps search button (%v)", fwdRect, searchRect)
	}
	if searchRect.X+searchRect.W > 740-138 {
		t.Fatalf("search button (%v) overlaps right window controls", searchRect)
	}
	if _, ok := tt.Find(loc.Terminal() + "(T)"); ok {
		t.Fatal("Terminal menu should have overflowed on narrow window")
	}

	click(t, tt, loc.MoreMenus())
	if !tt.HasExactText(loc.CmdGo()+"(G)") || !tt.HasExactText(loc.Terminal()+"(T)") {
		t.Fatalf("overflow menu missing collapsed menus: %q", tt.Texts())
	}
}
