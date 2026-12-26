package app

import (
	"fmt"
	"math"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"mte/internal/loc"
	"mte/internal/settings"
)

func explorerRowInView(tt *ui.Tester, name string) bool {
	tree, ok := tt.Find(loc.FilesTree())
	if !ok || tree.H <= 0 {
		return false
	}
	row, ok := tt.AccessByRole(ui.RoleTreeItem, name)
	if !ok {
		return false
	}
	r := row.Bounds
	return r.H > 0 && r.X >= tree.X-1 && r.X+r.W <= tree.X+tree.W+1 && r.Y >= tree.Y-1 && r.Y+r.H <= tree.Y+tree.H+1
}

func TestExplorerAutoRevealScrollsOnTabSwitch(t *testing.T) {
	root := t.TempDir()
	for i := range 60 {
		write(t, root, fmt.Sprintf("file-%02d.txt", i), fmt.Sprintf("content %02d\n", i))
	}
	write(t, root, "zz/sub/deep.txt", "deep content\n")

	a, tt, c := preferenceApp(t, root, settings.Store{})
	until(t, tt, func() bool { return explorerRowInView(tt, "file-00.txt") })
	if explorerRowInView(tt, "file-59.txt") {
		t.Fatal("expected file-59.txt to start below the explorer viewport")
	}

	// Open two files at opposite ends of the explorer tree.
	c.Post(func() { a.showFile(filepath.Join(root, "file-00.txt"), fileOpen{}) })
	until(t, tt, func() bool { return a.current() != nil && a.current().title() == "file-00.txt" })
	c.Post(func() { a.showFile(filepath.Join(root, "file-59.txt"), fileOpen{}) })
	until(t, tt, func() bool { return a.current() != nil && a.current().title() == "file-59.txt" })
	until(t, tt, func() bool { return explorerRowInView(tt, "file-59.txt") })
	if explorerRowInView(tt, "file-00.txt") {
		t.Fatal("expected explorer to scroll down away from file-00.txt")
	}

	// Switching tabs back to file-00.txt smoothly glides the explorer back to the top.
	g := a.tabs.active.Peek()
	c.Post(func() { g.index.Set(0) })
	tt.Frame()
	if explorerRowInView(tt, "file-00.txt") {
		t.Fatal("expected smooth scroll to take more than one frame to reach file-00.txt")
	}
	until(t, tt, func() bool { return explorerRowInView(tt, "file-00.txt") })
	if explorerRowInView(tt, "file-59.txt") {
		t.Fatal("expected explorer to scroll up away from file-59.txt")
	}

	// Switching tabs back to file-59.txt scrolls down again.
	c.Post(func() { g.index.Set(1) })
	until(t, tt, func() bool { return explorerRowInView(tt, "file-59.txt") })

	// Switching to a file in the middle of the tree centers it vertically in the viewport.
	c.Post(func() { a.showFile(filepath.Join(root, "file-30.txt"), fileOpen{}) })
	until(t, tt, func() bool { return a.current() != nil && a.current().title() == "file-30.txt" })
	tt.Advance(time.Second)
	tt.Frame()
	treeRect, _ := tt.Find(loc.FilesTree())
	row30, ok := tt.AccessByRole(ui.RoleTreeItem, "file-30.txt")
	if !ok {
		t.Fatal("expected file-30.txt to be visible in explorer")
	}
	treeMid := treeRect.Y + treeRect.H/2
	rowMid := row30.Bounds.Y + row30.Bounds.H/2
	if math.Abs(float64(rowMid-treeMid)) > float64(row30.Bounds.H) {
		t.Fatalf("expected file-30.txt centered in explorer: rowMid=%.1f treeMid=%.1f", rowMid, treeMid)
	}

	// Clicking a visible file directly in the explorer keeps it under the cursor instead of re-centering.
	row35Before, ok := tt.AccessByRole(ui.RoleTreeItem, "file-35.txt")
	if !ok {
		t.Fatal("expected file-35.txt to be visible below file-30.txt")
	}
	tt.ClickAt(row35Before.Bounds.Center())
	until(t, tt, func() bool { return a.current() != nil && a.current().title() == "file-35.txt" })
	tt.Advance(time.Second)
	tt.Frame()
	row35After, ok := tt.AccessByRole(ui.RoleTreeItem, "file-35.txt")
	if !ok || math.Abs(float64(row35After.Bounds.Y-row35Before.Bounds.Y)) > 1 {
		t.Fatalf("clicking in explorer moved row from %.1f to %.1f", row35Before.Bounds.Y, row35After.Bounds.Y)
	}

	// Opening a file inside unexpanded nested folders expands them and scrolls to it.
	c.Post(func() { a.showFile(filepath.Join(root, "zz", "sub", "deep.txt"), fileOpen{}) })
	until(t, tt, func() bool { return a.current() != nil && a.current().title() == "deep.txt" })
	until(t, tt, func() bool { return explorerRowInView(tt, "deep.txt") })
	if !a.expanded.PeekHas("zz") || !a.expanded.PeekHas(filepath.Join("zz", "sub")) {
		t.Fatal("expected ancestor folders to auto-expand")
	}

	// Switching tabs while another sidebar panel is active still reveals once returning to Explorer.
	c.Post(func() {
		a.panel.Set(search)
		g.index.Set(0)
	})
	tt.Frame()
	c.Post(func() { a.panel.Set(explorer) })
	until(t, tt, func() bool { return explorerRowInView(tt, "file-00.txt") })

	// Switching active split editor group reveals the active group's file.
	c.Post(func() { a.openFileToSide(filepath.Join(root, "file-59.txt")) })
	until(t, tt, func() bool { return a.current() != nil && a.current().title() == "file-59.txt" })
	until(t, tt, func() bool { return explorerRowInView(tt, "file-59.txt") })
	groups := a.tabs.layout.Peek().groups()
	if len(groups) != 2 {
		t.Fatalf("expected 2 split editor groups, got %d", len(groups))
	}
	c.Post(func() { a.selectGroup(groups[0]) })
	until(t, tt, func() bool { return explorerRowInView(tt, "file-00.txt") })
	if issues := tt.Untracked(); len(issues) > 0 {
		t.Fatal(issues)
	}
	if issues := tt.StaticEffects(); len(issues) > 0 {
		t.Fatal(issues)
	}
}

func TestExplorerAutoRevealDisabledPreference(t *testing.T) {
	root := t.TempDir()
	store := settings.Store{Dir: t.TempDir()}
	for i := range 60 {
		write(t, root, fmt.Sprintf("file-%02d.txt", i), fmt.Sprintf("content %02d\n", i))
	}
	write(t, root, "zz/sub/deep.txt", "deep content\n")

	a, tt, c := preferenceApp(t, root, store)
	until(t, tt, func() bool { return explorerRowInView(tt, "file-00.txt") })

	// Open three tabs while auto-reveal is still enabled, then return to file-00.txt and collapse zz.
	c.Post(func() { a.showFile(filepath.Join(root, "file-00.txt"), fileOpen{}) })
	until(t, tt, func() bool { return a.current() != nil && a.current().title() == "file-00.txt" })
	c.Post(func() { a.showFile(filepath.Join(root, "file-59.txt"), fileOpen{}) })
	until(t, tt, func() bool { return a.current() != nil && a.current().title() == "file-59.txt" })
	c.Post(func() { a.showFile(filepath.Join(root, "zz", "sub", "deep.txt"), fileOpen{}) })
	until(t, tt, func() bool { return a.current() != nil && a.current().title() == "deep.txt" })
	until(t, tt, func() bool { return explorerRowInView(tt, "deep.txt") })

	g := a.tabs.active.Peek()
	c.Post(func() {
		g.index.Set(0)
		a.expanded.Clear()
	})
	until(t, tt, func() bool { return explorerRowInView(tt, "file-00.txt") })

	// Disable explorer.autoReveal through the Settings UI.
	click(t, tt, "管理")
	click(t, tt, "应用设置")
	tt.Type("explorer.autoReveal")
	if !tt.HasExactText(loc.ExplorerAutoReveal()) {
		t.Fatalf("missing auto-reveal setting in dialog: %q", tt.Texts())
	}
	click(t, tt, loc.ExplorerAutoReveal())
	if a.pref(explorerAutoReveal) != "false" {
		t.Fatalf("expected explorer.autoReveal=false, got %q", a.pref(explorerAutoReveal))
	}
	click(t, tt, "关闭设置")
	until(t, tt, func() bool { return a.prefs.saveNote.Peek() == loc.Saved() })

	// Switching to file-59.txt and deep.txt must NOT scroll or expand folders when disabled.
	c.Post(func() { g.index.Set(1) })
	tt.Frame()
	tt.Frame()
	if !explorerRowInView(tt, "file-00.txt") || explorerRowInView(tt, "file-59.txt") {
		t.Fatal("explorer scrolled while explorer.autoReveal was disabled")
	}

	c.Post(func() { g.index.Set(2) })
	tt.Frame()
	tt.Frame()
	if a.expanded.PeekHas("zz") || !explorerRowInView(tt, "file-00.txt") || explorerRowInView(tt, "deep.txt") {
		t.Fatal("explorer expanded or scrolled while explorer.autoReveal was disabled")
	}

	// Re-enabling explorer.autoReveal in workspace scope immediately reveals the active file.
	c.Post(func() { a.changePreference(workspaceScope, explorerAutoReveal, "true") })
	until(t, tt, func() bool { return explorerRowInView(tt, "deep.txt") })
	if !a.expanded.PeekHas("zz") || !a.expanded.PeekHas(filepath.Join("zz", "sub")) {
		t.Fatal("expected re-enabling explorer.autoReveal to expand ancestors")
	}

	// Preference persists across restart.
	a.prefs.wait()
	restarted := newConfiguredApp(root, store)
	if restarted.pref(explorerAutoReveal) != "true" {
		t.Fatalf("workspace override did not persist: %q", restarted.pref(explorerAutoReveal))
	}
	if restarted.prefs.value(explorerAutoReveal, userScope) != "false" {
		t.Fatalf("user preference did not persist: %q", restarted.prefs.value(explorerAutoReveal, userScope))
	}
	if issues := tt.Untracked(); len(issues) > 0 {
		t.Fatal(issues)
	}
	if issues := tt.StaticEffects(); len(issues) > 0 {
		t.Fatal(issues)
	}
}
