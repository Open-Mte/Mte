package app

import (
	"fmt"
	"path/filepath"
	"slices"
	"testing"

	"github.com/egoist/mygo/ui"

	"mte/internal/loc"
)

func testAppOnPlatform(t *testing.T, root, goos string, width, height float32) (*app, *ui.Tester) {
	t.Helper()
	a := newApp(root)
	a.goos = goos
	tt := ui.NewTester(a.view, width, height)
	t.Cleanup(func() {
		if u := tt.Untracked(); len(u) > 0 {
			t.Errorf("untracked reads: %v", u)
		}
		if u := tt.StaticEffects(); len(u) > 0 {
			t.Errorf("static effects: %v", u)
		}
		tt.Close()
	})
	return a, tt
}

func isMenuItemRole(r ui.AccessRole) bool {
	return r == ui.RoleMenuItem || r == ui.RoleMenuItemCheckBox || r == ui.RoleMenuItemRadio
}

// drawnMenuNodes returns the items and separators of the topmost open drawn
// menu (RoleMenu) in order.
func drawnMenuNodes(tt *ui.Tester) []ui.AccessInfo {
	all := tt.AccessAll()
	menuIdx := -1
	var menuBounds ui.Rect
	for i, n := range all {
		if n.Role == ui.RoleMenu {
			menuIdx = i
			menuBounds = n.Bounds
		}
	}
	if menuIdx < 0 {
		return nil
	}
	var out []ui.AccessInfo
	for _, n := range all[menuIdx+1:] {
		if n.Role == ui.RoleMenu {
			break
		}
		if (isMenuItemRole(n.Role) || n.Role == ui.RoleSeparator) &&
			n.Bounds.X >= menuBounds.X-1 && n.Bounds.X+n.Bounds.W <= menuBounds.X+menuBounds.W+1 &&
			n.Bounds.Y >= menuBounds.Y-1 && n.Bounds.Y+n.Bounds.H <= menuBounds.Y+menuBounds.H+1 {
			out = append(out, n)
		}
	}
	return out
}

func openMenuLabels(tt *ui.Tester) []string {
	if tt.SystemMenu() != nil {
		return tt.Menu()
	}
	nodes := drawnMenuNodes(tt)
	if len(nodes) == 0 {
		return nil
	}
	out := make([]string, 0, len(nodes))
	for _, n := range nodes {
		if n.Role == ui.RoleSeparator {
			out = append(out, "-")
		} else {
			out = append(out, n.Name)
		}
	}
	return out
}

func tryChooseMenuItem(tt *ui.Tester, path ...string) error {
	if tt.SystemMenu() != nil {
		return tt.ChooseMenuItem(path...)
	}
	if len(path) == 0 {
		return fmt.Errorf("empty menu path")
	}
	for i, label := range path {
		nodes := drawnMenuNodes(tt)
		if len(nodes) == 0 {
			return fmt.Errorf("no open menu for %q", label)
		}
		var found *ui.AccessInfo
		for j := range nodes {
			if isMenuItemRole(nodes[j].Role) && nodes[j].Name == label {
				found = &nodes[j]
				break
			}
		}
		if found == nil {
			return fmt.Errorf("no menu item %q in %q", label, openMenuLabels(tt))
		}
		if found.Disabled {
			return fmt.Errorf("menu item %q is disabled", label)
		}
		if i < len(path)-1 {
			tt.MoveTo(found.Bounds.Center())
		} else {
			tt.ClickAt(found.Bounds.Center())
		}
	}
	return nil
}

func chooseMenuItem(t *testing.T, tt *ui.Tester, path ...string) {
	t.Helper()
	if err := tryChooseMenuItem(tt, path...); err != nil {
		t.Fatal(err)
	}
}

func closeOpenMenu(tt *ui.Tester) {
	if tt.SystemMenu() != nil {
		tt.CloseMenu()
		return
	}
	for len(drawnMenuNodes(tt)) > 0 {
		tt.Key(0, ui.KeyEscape)
	}
}

func menuItemEnabled(tt *ui.Tester, label string) (found, enabled bool) {
	if sm := tt.SystemMenu(); sm != nil {
		for _, it := range sm.Items {
			if it.Label == label {
				return true, it.Enabled
			}
		}
		return false, false
	}
	for _, n := range drawnMenuNodes(tt) {
		if isMenuItemRole(n.Role) && n.Name == label {
			return true, !n.Disabled
		}
	}
	return false, false
}

func menuItemHasShortcut(tt *ui.Tester, label string, key ui.KeyShortcut) bool {
	if sm := tt.SystemMenu(); sm != nil {
		for _, it := range sm.Items {
			if it.Label == label {
				return it.Accelerator == key.Accelerator()
			}
		}
		return false
	}
	for _, n := range drawnMenuNodes(tt) {
		if isMenuItemRole(n.Role) && n.Name == label {
			return n.KeyShortcuts == key.String()
		}
	}
	return false
}

func menuItemShortcutText(tt *ui.Tester, label string) string {
	if sm := tt.SystemMenu(); sm != nil {
		for _, it := range sm.Items {
			if it.Label == label {
				return it.Accelerator
			}
		}
		return ""
	}
	for _, n := range drawnMenuNodes(tt) {
		if isMenuItemRole(n.Role) && n.Name == label {
			if n.KeyShortcuts != "" {
				return n.KeyShortcuts
			}
			return n.Description
		}
	}
	return ""
}

func TestContextMenuPresentationByPlatform(t *testing.T) {
	t.Run("darwin uses system menus", func(t *testing.T) {
		root := t.TempDir()
		write(t, root, "main.go", "package main\n")
		_, tt := testAppOnPlatform(t, root, "darwin", 1180, 760)
		until(t, tt, func() bool { return tt.HasExactText("main.go") })
		if err := tt.RightClick("main.go"); err != nil {
			t.Fatal(err)
		}
		if tt.SystemMenu() == nil {
			t.Fatal("darwin should use system context menus")
		}
		if len(drawnMenuNodes(tt)) != 0 {
			t.Fatal("darwin should not render a drawn RoleMenu for context menus")
		}
		tt.CloseMenu()
	})

	for _, goos := range []string{"windows", "linux"} {
		t.Run(goos+" uses custom drawn menus", func(t *testing.T) {
			root, _ := gitWorkspace(t)
			write(t, root, "readme.md", "edited line\n")
			a, tt := testAppOnPlatform(t, root, goos, 1180, 760)
			until(t, tt, func() bool { return tt.HasExactText("readme.md") })

			// 1. Explorer context menu is drawn in-window with custom styling and chord hint.
			if err := tt.RightClick("readme.md"); err != nil {
				t.Fatal(err)
			}
			if tt.SystemMenu() != nil {
				t.Fatalf("%s should draw context menus in-window instead of using SystemMenu", goos)
			}
			menu, ok := tt.AccessByRole(ui.RoleMenu, "")
			if !ok {
				t.Fatalf("%s missing drawn RoleMenu on explorer right-click", goos)
			}
			if menu.Bounds.W < 200 {
				t.Fatalf("%s drawn context menu too narrow (%.1f), expected >= 200", goos, menu.Bounds.W)
			}
			labels := openMenuLabels(tt)
			if !slices.Contains(labels, loc.FilesOpenToSide()) || !slices.Contains(labels, loc.CopyRelativePath()) {
				t.Fatalf("%s explorer context menu missing items: %q", goos, labels)
			}
			wantChord := a.keys.text("explorer.copyRelativePath")
			if got := menuItemShortcutText(tt, loc.CopyRelativePath()); got != wantChord || wantChord == "" {
				t.Fatalf("%s Copy Relative Path shortcut hint = %q, want %q", goos, got, wantChord)
			}
			chooseMenuItem(t, tt, loc.CopyPath())
			if got, want := tt.Clipboard(), filepath.Join(root, "readme.md"); got != want {
				t.Fatalf("%s Copy Path copied %q, want %q", goos, got, want)
			}
			if len(drawnMenuNodes(tt)) != 0 {
				t.Fatalf("%s context menu stayed open after choosing item", goos)
			}

			// 2. Open file, verify tab context menu and editor context menu (with no double separator).
			click(t, tt, "readme.md")
			until(t, tt, func() bool { return a.current() != nil && a.current().edit != nil })
			until(t, tt, func() bool { return a.current().edit.DiffBase != nil })

			tab, ok := tt.AccessByRole(ui.RoleTab, "readme.md")
			if !ok {
				t.Fatal("missing editor tab")
			}
			tt.RightClickAt(tab.Bounds.Center())
			if tt.SystemMenu() != nil || !slices.Contains(openMenuLabels(tt), loc.PinTab()) {
				t.Fatalf("%s tab context menu not drawn in-window: %q", goos, openMenuLabels(tt))
			}
			closeOpenMenu(tt)
			if len(drawnMenuNodes(tt)) != 0 {
				t.Fatalf("%s Escape did not close drawn context menu", goos)
			}

			edNode, ok := tt.AccessByRole(ui.RoleTextField, "readme.md")
			if !ok {
				t.Fatalf("missing editor text field: %q", tt.Texts())
			}
			tt.RightClickAt(edNode.Bounds.Center())
			if tt.SystemMenu() != nil {
				t.Fatalf("%s editor context menu used SystemMenu instead of drawn menu", goos)
			}
			edLabels := openMenuLabels(tt)
			if !slices.Contains(edLabels, loc.GitPeekChange()) {
				t.Fatalf("%s editor context menu missing git action %q: %q", goos, loc.GitPeekChange(), edLabels)
			}
			for i := 1; i < len(edLabels); i++ {
				if edLabels[i-1] == "-" && edLabels[i] == "-" {
					t.Fatalf("%s editor context menu has duplicate adjacent separators: %q", goos, edLabels)
				}
			}
			closeOpenMenu(tt)

			// 3. Dropdown .Menu() button (e.g. Search More) also uses drawn menus.
			click(t, tt, loc.Search())
			click(t, tt, loc.SearchMore())
			if tt.SystemMenu() != nil || !slices.Contains(openMenuLabels(tt), loc.SearchPathsMode()) {
				t.Fatalf("%s dropdown menu not drawn in-window: %q", goos, openMenuLabels(tt))
			}
			chooseMenuItem(t, tt, loc.SearchPathsMode())
			if a.mode.Peek() != 0 {
				t.Fatalf("%s choosing dropdown menu item did not switch search mode", goos)
			}
		})
	}
}
