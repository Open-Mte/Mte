package app

import (
	"path/filepath"
	"slices"
	"testing"

	"github.com/egoist/mygo/ui"

	"mte/internal/loc"
	"mte/internal/settings"
)

func TestDragTerminalBetweenBottomRightAndEditor(t *testing.T) {
	a, tt, d := openStatusFile(t, "a.go", "package main\n")
	sessions := fakeTerminals(a)
	const width, height = 1280, 760
	tt.Resize(width, height)

	// Open integrated terminal in bottom panel.
	tt.Key(ui.Ctrl, ui.KeyBackquote)
	if len(*sessions) != 1 || a.dock.peekZoneOf(viewTerminal) != dockBottom {
		t.Fatalf("expected terminal in bottom dock, got zone=%s sessions=%d", a.dock.peekZoneOf(viewTerminal), len(*sessions))
	}

	// Drag Terminal tab to the right edge -> docks into Right Secondary Sidebar (full height).
	termTab, ok := tt.AccessByRole(ui.RoleButton, loc.Terminal())
	if !ok {
		t.Fatal("missing bottom terminal tab")
	}
	tt.Drag(termTab.Bounds.Center(), ui.Point{X: width - 10, Y: height / 2})
	if a.dock.peekZoneOf(viewTerminal) != dockRight || !a.dock.rightVisible.Peek() {
		t.Fatalf("expected terminal docked in right sidebar, zone=%s visible=%v", a.dock.peekZoneOf(viewTerminal), a.dock.rightVisible.Peek())
	}
	if len(*sessions) != 1 || (*sessions)[0].closed != 0 {
		t.Fatalf("dragging terminal to right sidebar must preserve the shell: sessions=%d closed=%d", len(*sessions), (*sessions)[0].closed)
	}
	// Problems & Output remain in Bottom Panel.
	if a.dock.peekZoneOf(viewProblems) != dockBottom || a.dock.peekZoneOf(viewOutput) != dockBottom {
		t.Fatalf("expected problems and output to stay in bottom panel: %v", a.dock.zones.Peek())
	}
	rightRegion, ok := tt.AccessByRole(ui.RoleRegion, loc.SecondarySidebar())
	if !ok || rightRegion.Bounds.W < 180 {
		t.Fatalf("secondary sidebar not rendered: ok=%v bounds=%+v", ok, rightRegion.Bounds)
	}

	// Drag Terminal tab from Right Secondary Sidebar onto Editor body right split zone.
	termTabRight, ok := tt.AccessByRole(ui.RoleButton, loc.Terminal())
	if !ok {
		t.Fatal("missing right-sidebar terminal tab")
	}
	edBody := a.tabs.active.Peek().body.Bounds()
	tt.Drag(termTabRight.Bounds.Center(), ui.Point{X: edBody.X + edBody.W - 10, Y: edBody.Center().Y})
	if a.dock.peekZoneOf(viewTerminal) != dockEditor {
		t.Fatalf("expected terminal in editor area, got zone=%s", a.dock.peekZoneOf(viewTerminal))
	}
	if a.dock.rightVisible.Peek() {
		t.Fatal("emptied right sidebar should auto-collapse")
	}
	if len(a.tabs.layout.Peek().groups()) != 2 {
		t.Fatalf("expected editor to split into 2 groups, got %d", len(a.tabs.layout.Peek().groups()))
	}
	if (*sessions)[0].closed != 0 {
		t.Fatal("moving terminal into editor must preserve the shell")
	}

	// Closing the terminal editor tab returns it to Bottom Panel without killing the shell.
	// On macOS Cmd+W closes the focused terminal editor tab; on Windows/Linux Ctrl+W belongs
	// to the shell, so close it via the editor tab's close button.
	if ui.Cmd == ui.Super {
		tt.Key(ui.Cmd, ui.KeyW)
	} else {
		click(t, tt, loc.CloseNamed(loc.Terminal()))
	}
	if a.dock.peekZoneOf(viewTerminal) != dockBottom {
		t.Fatalf("closing terminal editor tab should return it to bottom dock, got %s", a.dock.peekZoneOf(viewTerminal))
	}
	if len(a.tabs.layout.Peek().groups()) != 1 || (*sessions)[0].closed != 0 {
		t.Fatalf("expected single editor group and living shell, groups=%d closed=%d", len(a.tabs.layout.Peek().groups()), (*sessions)[0].closed)
	}

	// Drag Terminal from Bottom Panel onto Editor tab bar to dock as a sibling tab,
	// then drag it back out to Bottom Panel.
	tt.Key(ui.Ctrl, ui.KeyBackquote)
	termTabBottom, ok := tt.AccessByRole(ui.RoleButton, loc.Terminal())
	if !ok {
		t.Fatal("missing bottom terminal tab after return")
	}
	fileTab := dragBounds(t, tt, ui.RoleTab, d)
	tt.Drag(termTabBottom.Bounds.Center(), ui.Point{X: fileTab.X + fileTab.W - 4, Y: fileTab.Center().Y})
	if a.dock.peekZoneOf(viewTerminal) != dockEditor || len(a.tabs.layout.Peek().groups()) != 1 {
		t.Fatalf("expected terminal tab in same editor group, zone=%s groups=%d", a.dock.peekZoneOf(viewTerminal), len(a.tabs.layout.Peek().groups()))
	}
	edTermTab, ok := tt.AccessByRole(ui.RoleTab, loc.Terminal())
	if !ok {
		t.Fatal("missing editor tab for terminal")
	}
	bottomBtn, ok := tt.AccessByRole(ui.RoleButton, loc.ToggleTerminal())
	if !ok {
		t.Fatal("missing bottom panel layout button")
	}
	tt.Drag(edTermTab.Bounds.Center(), bottomBtn.Bounds.Center())
	if a.dock.peekZoneOf(viewTerminal) != dockBottom || !a.terminals.visible.Peek() {
		t.Fatalf("dropping terminal tab on bottom layout button failed: zone=%s visible=%v", a.dock.peekZoneOf(viewTerminal), a.terminals.visible.Peek())
	}
	if (*sessions)[0].closed != 0 {
		t.Fatal("shell should still be alive after round-trip drags")
	}
	if untracked := tt.Untracked(); len(untracked) > 0 {
		t.Fatalf("untracked signal reads: %v", untracked)
	}
	if static := tt.StaticEffects(); len(static) > 0 {
		t.Fatalf("static effects: %v", static)
	}
}

func TestDragSidebarSectionsAndProblemsAcrossContainers(t *testing.T) {
	_, git := gitWorkspace(t)
	root := t.TempDir()
	write(t, root, "main.go", "package main\nfunc Hello() {}\n")
	git("-C", root, "init", "-b", "main")
	git("-C", root, "add", "main.go")
	git("-C", root, "-c", "user.name=MTE Test", "-c", "user.email=test@example.invalid", "commit", "-m", "initial commit")

	a, tt := testApp(t, root)
	const width, height = 1280, 760
	tt.Resize(width, height)
	d := openPreferenceFile(t, a, tt, "main.go")

	// Switch to Source Control so Repositories, Changes, and Timeline are visible.
	click(t, tt, loc.SourceControl())
	until(t, tt, func() bool {
		return a.git.Peek() != nil && tt.HasExactText("initial commit")
	})

	// 1. Drag Repositories section from left sidebar to right edge -> Secondary Sidebar.
	reposBtn, ok := tt.AccessByRole(ui.RoleButton, loc.GitRepositories())
	if !ok {
		t.Fatal("missing Repositories section header")
	}
	tt.Drag(reposBtn.Bounds.Center(), ui.Point{X: width - 10, Y: height / 2})
	if a.dock.peekZoneOf(viewGitRepos) != dockRight || !a.dock.rightVisible.Peek() {
		t.Fatalf("expected Repositories in right sidebar, zone=%s visible=%v", a.dock.peekZoneOf(viewGitRepos), a.dock.rightVisible.Peek())
	}

	// 2. Drag Git Timeline section from left sidebar to Bottom Panel edge -> Bottom Panel.
	timelineBtn, ok := tt.AccessByRole(ui.RoleButton, loc.GitTimeline())
	if !ok {
		t.Fatal("missing Git Timeline section header")
	}
	tt.Drag(timelineBtn.Bounds.Center(), ui.Point{X: width / 2, Y: height - 35})
	if a.dock.peekZoneOf(viewGitTimeline) != dockBottom || !a.terminals.visible.Peek() {
		t.Fatalf("expected Git Timeline in bottom panel, zone=%s visible=%v", a.dock.peekZoneOf(viewGitTimeline), a.terminals.visible.Peek())
	}
	for _, want := range []struct {
		role  ui.AccessRole
		label string
	}{
		{ui.RoleMenuButton, loc.GitFilterBranches()},
		{ui.RoleButton, loc.GitLocateHead()},
		{ui.RoleButton, loc.GitRefreshHistory()},
		{ui.RoleMenuButton, loc.GitMoreTimelineActions()},
	} {
		if _, ok := tt.AccessByRole(want.role, want.label); !ok {
			t.Fatalf("moved Git Timeline lost toolbar action %q (%v)", want.label, want.role)
		}
	}

	_ = d
	// 3. Drag Git Changes section into Editor area center -> Editor Tab.
	changesBtn, ok := tt.AccessByRole(ui.RoleButton, loc.GitWorkspaceChanges())
	if !ok {
		t.Fatal("missing Git Changes section header")
	}
	tt.Drag(changesBtn.Bounds.Center(), a.activeEditor().Bounds().Center())
	if a.dock.peekZoneOf(viewGitChanges) != dockEditor {
		t.Fatalf("expected Git Changes in editor area, got %s", a.dock.peekZoneOf(viewGitChanges))
	}

	// 4. Drag Problems tab from Bottom Panel onto Explorer Activity Bar icon -> Explorer Sidebar.
	problemsTab, ok := tt.AccessByRole(ui.RoleButton, loc.LspProblems())
	if !ok {
		t.Fatal("missing Problems tab in bottom panel")
	}
	explorerIcon, ok := tt.AccessByRole(ui.RoleButton, loc.Explorer())
	if !ok {
		t.Fatal("missing Explorer activity bar button")
	}
	tt.Drag(problemsTab.Bounds.Center(), explorerIcon.Bounds.Center())
	if a.dock.peekZoneOf(viewProblems) != dockExplorer || a.panel.Peek() != explorer {
		t.Fatalf("expected Problems in explorer sidebar, zone=%s panel=%v", a.dock.peekZoneOf(viewProblems), a.panel.Peek())
	}

	// 5. Drag Outline from Explorer Sidebar into Right Secondary Sidebar and verify it stays usable
	// even when the Primary Sidebar is hidden.
	outlineBtn, ok := tt.AccessByRole(ui.RoleButton, loc.FileOutline())
	if !ok {
		t.Fatal("missing Outline header in explorer")
	}
	rightRegion, ok := tt.AccessByRole(ui.RoleRegion, loc.SecondarySidebar())
	if !ok {
		t.Fatal("missing Secondary Sidebar region")
	}
	tt.Drag(outlineBtn.Bounds.Center(), rightRegion.Bounds.Center())
	if a.dock.peekZoneOf(viewOutline) != dockRight {
		t.Fatalf("expected Outline in right sidebar, got %s", a.dock.peekZoneOf(viewOutline))
	}
	if _, ok := tt.AccessByRole(ui.RoleButton, loc.OutlineCollapseAll()); !ok {
		t.Fatal("moved Outline lost collapse-all action")
	}
	if _, ok := tt.AccessByRole(ui.RoleMenuButton, loc.OutlineMoreActions()); !ok {
		t.Fatal("moved Outline lost more-actions menu")
	}
	// Toggle Right Secondary Sidebar to vertical accordion (stack) mode and back.
	click(t, tt, loc.DockSwitchToStack())
	if a.dock.peekModeOf(dockRight) != dockLayoutStack {
		t.Fatalf("expected right sidebar in stack mode, got %s", a.dock.peekModeOf(dockRight))
	}
	if _, ok := tt.AccessByRole(ui.RoleButton, loc.FileOutline()); !ok {
		t.Fatal("expected collapsible Outline header in stacked right sidebar")
	}
	click(t, tt, loc.DockSwitchToTabs())
	if a.dock.peekModeOf(dockRight) != dockLayoutTabs {
		t.Fatalf("expected right sidebar back in tabs mode, got %s", a.dock.peekModeOf(dockRight))
	}
	a.toggleSidebar()
	if !a.hidden.Peek() {
		t.Fatal("expected primary sidebar to hide")
	}
	if !ui.Untrack(func() bool { return a.isViewVisible(viewOutline) }) {
		t.Fatal("Outline in right sidebar should remain visible when primary sidebar is hidden")
	}

	// 6. Reset all view locations restores defaults cleanly.
	a.resetAllViewLocations()
	if a.dock.peekZoneOf(viewGitRepos) != dockSource ||
		a.dock.peekZoneOf(viewGitChanges) != dockSource ||
		a.dock.peekZoneOf(viewGitTimeline) != dockSource ||
		a.dock.peekZoneOf(viewProblems) != dockBottom ||
		a.dock.peekZoneOf(viewOutline) != dockExplorer ||
		a.dock.rightVisible.Peek() {
		t.Fatalf("resetAllViewLocations did not restore defaults: %v", a.dock.zones.Peek())
	}
}

func TestDockReorderAndPersistence(t *testing.T) {
	store := settings.Store{Dir: filepath.Join(t.TempDir(), "config")}
	root := t.TempDir()
	a := newConfiguredApp(root, store)
	fakeTerminals(a)
	tt := ui.NewTester(a.view, 1200, 720)

	// Open bottom panel and reorder Terminal before Problems.
	a.showBottomTab(bottomTabProblems)
	tt.Frame()
	termBtn, ok := tt.AccessByRole(ui.RoleButton, loc.Terminal())
	if !ok {
		t.Fatal("missing terminal tab")
	}
	probBtn, ok := tt.AccessByRole(ui.RoleButton, loc.LspProblems())
	if !ok {
		t.Fatal("missing problems tab")
	}
	tt.Drag(termBtn.Bounds.Center(), ui.Point{X: probBtn.Bounds.X + 4, Y: probBtn.Bounds.Center().Y})
	wantBottom := []workbenchViewID{viewTerminal, viewProblems, viewOutput}
	if got := a.dock.peekViewsIn(dockBottom); !slices.Equal(got, wantBottom) {
		t.Fatalf("expected bottom tabs %v, got %v (term=%+v prob=%+v)", wantBottom, got, termBtn.Bounds, probBtn.Bounds)
	}

	// Move Output to Secondary Sidebar in stack mode and wait for async layout save.
	a.moveViewToDock(viewOutput, dockRight, -1)
	a.setZoneMode(dockRight, dockLayoutStack)
	if a.dock.savePending != nil {
		<-a.dock.savePending
	}

	// Reload into a fresh app using the same settings store.
	a2 := newConfiguredApp(root, store)
	if a2.dock.peekZoneOf(viewOutput) != dockRight || !a2.dock.rightVisible.Peek() || a2.dock.peekModeOf(dockRight) != dockLayoutStack {
		t.Fatalf("persisted right sidebar layout did not restore: zone=%s visible=%v mode=%s", a2.dock.peekZoneOf(viewOutput), a2.dock.rightVisible.Peek(), a2.dock.peekModeOf(dockRight))
	}
	wantBottom2 := []workbenchViewID{viewTerminal, viewProblems}
	if got := a2.dock.peekViewsIn(dockBottom); !slices.Equal(got, wantBottom2) {
		t.Fatalf("persisted bottom tab order did not restore: got %v want %v", got, wantBottom2)
	}
}
