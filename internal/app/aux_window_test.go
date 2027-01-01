package app

import (
	"image"
	"testing"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/transfer"
	"github.com/egoist/mygo/ui"

	"mte/internal/loc"
)

type auxTestHarness struct {
	t           *testing.T
	testers     map[*auxWindow]*ui.Tester
	opts        map[*auxWindow]mygo.WindowOptions
	moved       map[*auxWindow]mygo.Point
	closed      map[*auxWindow]bool
	bounds      map[*auxWindow]mygo.Rectangle
	alwaysOnTop map[*auxWindow]bool
}

func attachAuxHarness(t *testing.T, a *app) *auxTestHarness {
	t.Helper()
	h := &auxTestHarness{
		t:           t,
		testers:     make(map[*auxWindow]*ui.Tester),
		opts:        make(map[*auxWindow]mygo.WindowOptions),
		moved:       make(map[*auxWindow]mygo.Point),
		closed:      make(map[*auxWindow]bool),
		bounds:      make(map[*auxWindow]mygo.Rectangle),
		alwaysOnTop: make(map[*auxWindow]bool),
	}
	a.auxHooks = &auxWindowHooks{
		open: func(w *auxWindow, opts mygo.WindowOptions) {
			h.opts[w] = opts
			width, height := opts.Width, opts.Height
			if width <= 0 {
				width = 900
			}
			if height <= 0 {
				height = 640
			}
			x, y := 100, 100
			if opts.Position != nil {
				x, y = opts.Position.X, opts.Position.Y
			}
			h.bounds[w] = mygo.Rectangle{X: x, Y: y, Width: width, Height: height}
			tt := ui.NewTester(w.view, float32(width), float32(height))
			h.testers[w] = tt
			t.Cleanup(func() {
				if tt := h.testers[w]; tt != nil {
					delete(h.testers, w)
					tt.Close()
				}
			})
		},
		focus: func(w *auxWindow) {
			w.onFocus()
		},
		close: func(w *auxWindow) {
			h.closed[w] = true
			if tt := h.testers[w]; tt != nil {
				delete(h.testers, w)
				tt.Close()
			}
		},
		move: func(w *auxWindow, pos mygo.Point) {
			h.moved[w] = pos
			b := h.bounds[w]
			b.X, b.Y = pos.X, pos.Y
			h.bounds[w] = b
		},
		bounds: func(w *auxWindow) (mygo.Rectangle, bool) {
			b, ok := h.bounds[w]
			return b, ok && !h.closed[w]
		},
		setAlwaysOnTop: func(w *auxWindow, on bool) {
			h.alwaysOnTop[w] = on
		},
	}
	return h
}

func doubleClickAt(tt *ui.Tester, pt ui.Point) {
	tt.PressButton(pt, 0, 1)
	tt.ReleaseButton(pt, 0)
	tt.PressButton(pt, 0, 2)
	tt.ReleaseButton(pt, 0)
}

func TestDoubleClickTabBarCreatesUntitled(t *testing.T) {
	root := t.TempDir()
	write(t, root, "a.txt", "alpha")
	write(t, root, "b.txt", "beta")
	a, tt := testApp(t, root)
	tt.Resize(1200, 680)

	first := openPreferenceFile(t, a, tt, "a.txt")
	if !first.preview.Peek() {
		t.Fatal("expected initial file to open as preview")
	}
	// Double-clicking the tab itself un-previews it and must NOT create an untitled tab.
	firstTab := dragBounds(t, tt, ui.RoleTab, first)
	doubleClickAt(tt, firstTab.Center())
	if first.preview.Peek() {
		t.Fatal("double-clicking a preview tab did not pin it out of preview")
	}
	if len(a.tabs.Peek()) != 1 {
		t.Fatalf("double-clicking a tab created an unexpected extra tab: got %d", len(a.tabs.Peek()))
	}

	// Double-clicking the blank area to the right of the tab creates a blank untitled text editor.
	blank := ui.Point{X: firstTab.X + firstTab.W + 120, Y: firstTab.Center().Y}
	doubleClickAt(tt, blank)
	cur := a.current()
	if cur == nil || !cur.isUntitled() || cur.edit == nil {
		t.Fatalf("expected new untitled text editor after double-clicking tab bar, got %v", cur)
	}
	tt.Type("hello blank")
	if cur.edit.Buffer.String() != "hello blank" {
		t.Fatalf("new untitled editor did not receive focus/input, got %q", cur.edit.Buffer.String())
	}

	// Split right and verify double-clicking the left group's blank tab strip targets the left group.
	second := openPreferenceFile(t, a, tt, "b.txt")
	body := dragBounds(t, tt, ui.RoleTextField, second)
	tt.Drag(dragBounds(t, tt, ui.RoleTab, second).Center(), ui.Point{X: 1190, Y: body.Center().Y})
	groups := a.tabs.layout.Peek().groups()
	if len(groups) != 2 {
		t.Fatalf("expected 2 groups after split, got %d", len(groups))
	}
	leftGroup, rightGroup := groups[0], groups[1]
	if a.tabs.active.Peek() != rightGroup {
		t.Fatal("expected right group active after split")
	}
	// Click blank space in left group's tab bar (just to the right of Untitled-1 tab).
	untitledTab := dragBounds(t, tt, ui.RoleTab, cur)
	leftBlank := ui.Point{X: untitledTab.X + untitledTab.W + 40, Y: untitledTab.Center().Y}
	doubleClickAt(tt, leftBlank)
	if a.tabs.active.Peek() != leftGroup {
		t.Fatal("double-clicking left group's tab bar did not activate left group")
	}
	if d := leftGroup.current(); d == nil || !d.isUntitled() || d == cur {
		t.Fatalf("expected a second untitled tab in left group, got %v", d)
	}
	if len(rightGroup.tabs.Peek()) != 1 {
		t.Fatalf("right group tab count changed unexpectedly: %d", len(rightGroup.tabs.Peek()))
	}
	if u := tt.Untracked(); len(u) != 0 {
		t.Fatalf("untracked signal reads: %v", u)
	}
	if se := tt.StaticEffects(); len(se) != 0 {
		t.Fatalf("static effects: %v", se)
	}
}

func TestTabTearOutAndMergeBack(t *testing.T) {
	root := t.TempDir()
	write(t, root, "a.txt", "alpha")
	write(t, root, "b.txt", "beta")
	a, tt := testApp(t, root)
	tt.Resize(1200, 680)
	h := attachAuxHarness(t, a)

	first := openPreferenceFile(t, a, tt, "a.txt")
	tt.Key(ui.Cmd, ui.KeyS)
	second := openPreferenceFile(t, a, tt, "b.txt")
	tt.Type("edited ")

	// Drag b.txt outside the main window to tear it out into an auxiliary window.
	tt.Drag(dragBounds(t, tt, ui.RoleTab, second).Center(), ui.Point{X: -40, Y: 120})
	auxList := a.tabs.aux.Peek()
	if len(auxList) != 1 {
		t.Fatalf("expected 1 auxiliary window after tear-out, got %d", len(auxList))
	}
	w := auxList[0]
	auxTT := h.testers[w]
	if auxTT == nil {
		t.Fatal("auxiliary window view was not mounted")
	}
	auxTT.Frame()
	tt.Frame()

	// Main window keeps a.txt; aux window owns b.txt with its unsaved edits & undo stack.
	if len(a.tabs.layout.Peek().groups()[0].tabs.Peek()) != 1 || a.tabs.layout.Peek().groups()[0].tabs.Peek()[0] != first {
		t.Fatal("main window did not retain a.txt alone")
	}
	if w.current() != second {
		t.Fatalf("aux window current = %v, want b.txt", w.current())
	}
	if second.edit.Buffer.String() != "edited beta" || !second.modified() {
		t.Fatalf("tear-out lost unsaved edit: %q modified=%v", second.edit.Buffer.String(), second.modified())
	}
	// Global a.tabs.Peek() sees documents across main + aux windows.
	if len(a.tabs.Peek()) != 2 {
		t.Fatalf("expected a.tabs.Peek() to include aux window tabs, got %d", len(a.tabs.Peek()))
	}

	// Undo & redo work inside the auxiliary window.
	auxTT.Key(ui.Cmd, ui.KeyZ)
	if second.modified() || second.edit.Buffer.String() != "beta" {
		t.Fatalf("undo in aux window failed: %q modified=%v", second.edit.Buffer.String(), second.modified())
	}
	auxTT.Key(ui.Cmd|ui.Shift, ui.KeyZ)
	if !second.modified() || second.edit.Buffer.String() != "edited beta" {
		t.Fatalf("redo in aux window failed: %q modified=%v", second.edit.Buffer.String(), second.modified())
	}

	// Double-clicking the blank area of the aux window's tab bar creates an untitled tab inside the aux window.
	auxTab := dragBounds(t, auxTT, ui.RoleTab, second)
	doubleClickAt(auxTT, ui.Point{X: auxTab.X + auxTab.W + 120, Y: auxTab.Center().Y})
	if cur := w.current(); cur == nil || !cur.isUntitled() {
		t.Fatalf("expected new untitled tab in aux window, got %v", cur)
	}
	auxTT.Type("aux draft")
	if w.current().edit.Buffer.String() != "aux draft" {
		t.Fatalf("typing in aux untitled tab failed: %q", w.current().edit.Buffer.String())
	}

	if u := auxTT.Untracked(); len(u) != 0 {
		t.Fatalf("aux window untracked signal reads: %v", u)
	}
	if se := auxTT.StaticEffects(); len(se) != 0 {
		t.Fatalf("aux window static effects: %v", se)
	}

	// Clicking the Merge into Main Window titlebar button merges all aux tabs back and closes the aux window.
	click(t, auxTT, loc.MergeWindowIntoMain())
	tt.Frame()
	if len(a.tabs.aux.Peek()) != 0 || !h.closed[w] {
		t.Fatalf("merge into main did not close aux window: aux=%d closed=%v", len(a.tabs.aux.Peek()), h.closed[w])
	}
	mainTabs := a.tabs.layout.Peek().groups()[0].tabs.Peek()
	if len(mainTabs) != 3 {
		t.Fatalf("expected 3 merged tabs in main window, got %d", len(mainTabs))
	}
	if u := tt.Untracked(); len(u) != 0 {
		t.Fatalf("main window untracked signal reads: %v", u)
	}
	if se := tt.StaticEffects(); len(se) != 0 {
		t.Fatalf("main window static effects: %v", se)
	}
}

func TestTearOutLastMainTabShowsWelcomeAndMovesBack(t *testing.T) {
	root := t.TempDir()
	write(t, root, "only.txt", "solo")
	a, tt := testApp(t, root)
	tt.Resize(1200, 680)
	h := attachAuxHarness(t, a)

	only := openPreferenceFile(t, a, tt, "only.txt")
	if !a.canMoveTabToNewWindow(only) {
		t.Fatal("expected single main tab to be detachable into a new window")
	}
	w := a.moveTabToNewWindow(only)
	tt.Frame()
	if w == nil || len(a.tabs.aux.Peek()) != 1 {
		t.Fatal("failed to open auxiliary window for sole main tab")
	}
	// Main window has no tabs left and should display the Welcome screen.
	if a.tabs.hasMainTabs() {
		t.Fatal("expected main window to have no tabs after detaching its only tab")
	}
	if !tt.HasExactText(loc.NewUntitled()) {
		t.Fatal("expected Welcome screen when main window has 0 tabs")
	}
	// Sole tab inside an auxiliary window cannot be detached again.
	if a.canMoveTabToNewWindow(only) {
		t.Fatal("sole tab in an auxiliary window should not allow Move into New Window")
	}

	// Move back to main window via action.
	a.moveTabToMainWindow(only)
	tt.Frame()
	if len(a.tabs.aux.Peek()) != 0 || !h.closed[w] {
		t.Fatal("expected aux window to close when its only tab moved back to main")
	}
	if !a.tabs.hasMainTabs() || a.current() != only {
		t.Fatal("expected only.txt back in main window")
	}
}

func TestNativeTabDragDataTearOutAndReposition(t *testing.T) {
	root := t.TempDir()
	write(t, root, "a.txt", "alpha")
	write(t, root, "b.txt", "beta")
	a, tt := testApp(t, root)
	native := true
	a.nativeTabDrag = &native
	tt.Resize(1200, 680)
	h := attachAuxHarness(t, a)

	openPreferenceFile(t, a, tt, "a.txt")
	tt.Key(ui.Cmd, ui.KeyS)
	second := openPreferenceFile(t, a, tt, "b.txt")

	tabCenter := dragBounds(t, tt, ui.RoleTab, second).Center()
	tt.PressButton(tabCenter, 0, 1)
	tt.MoveTo(ui.Point{X: tabCenter.X + 20, Y: tabCenter.Y + 20})
	dd := tt.DataDrag()
	if dd == nil {
		t.Fatal("expected native DataDrag to start when nativeTabDrag is enabled")
	}
	if dd.Local != second {
		t.Fatalf("expected DataDrag local payload to be dragged document, got %#v", dd.Local)
	}
	if !dd.Options.NoCancelAnimation {
		t.Fatal("expected native tab drag to disable cancel snap-back animation")
	}
	if dd.Options.Preview == nil {
		t.Fatal("expected native tab drag to provide a tab preview image")
	}
	if b := dd.Options.Preview.Bounds(); b.Dx() <= 0 || b.Dy() <= 0 {
		t.Fatalf("expected non-empty tab drag preview bounds, got %v", b)
	} else if !dd.Options.Hotspot.In(b) {
		t.Fatalf("expected tab drag hotspot %v within preview bounds %v", dd.Options.Hotspot, b)
	}
	// Escape cancels without detaching.
	tt.FinishDataDrag(transfer.Result{Canceled: true, Escaped: true, Point: image.Point{X: 1600, Y: 400}})
	tt.ReleaseButton(ui.Point{X: tabCenter.X + 20, Y: tabCenter.Y + 20}, 0)
	if len(a.tabs.aux.Peek()) != 0 {
		t.Fatal("escaped drag should not tear out a window")
	}

	// Drag again and release outside all windows -> detaches at drop screen point.
	tt.PressButton(tabCenter, 0, 1)
	tt.MoveTo(ui.Point{X: tabCenter.X + 20, Y: tabCenter.Y + 20})
	if tt.DataDrag() == nil {
		t.Fatal("expected second native DataDrag")
	}
	dropPt := image.Point{X: 1600, Y: 400}
	tt.FinishDataDrag(transfer.Result{Canceled: true, Escaped: false, Point: dropPt})
	tt.ReleaseButton(ui.Point{X: tabCenter.X + 20, Y: tabCenter.Y + 20}, 0)
	if len(a.tabs.aux.Peek()) != 1 {
		t.Fatalf("expected 1 aux window after releasing outside, got %d", len(a.tabs.aux.Peek()))
	}
	w := a.tabs.aux.Peek()[0]
	opts := h.opts[w]
	if opts.Position == nil || opts.Position.X != dropPt.X-opts.Width/2 || opts.Position.Y != dropPt.Y-18 {
		t.Fatalf("unexpected aux window position: %+v for drop %v (size %dx%d)", opts.Position, dropPt, opts.Width, opts.Height)
	}

	// Dragging the sole tab of an aux window outside repositions the aux window instead of creating another.
	newPt := mygo.Point{X: 2000, Y: 500}
	got := a.detachTabAt(second, &newPt)
	if got != w || len(a.tabs.aux.Peek()) != 1 {
		t.Fatalf("expected sole aux tab detach to keep existing aux window, got %d windows", len(a.tabs.aux.Peek()))
	}
	if moved, ok := h.moved[w]; !ok || moved.X != newPt.X-opts.Width/2 || moved.Y != newPt.Y-18 {
		t.Fatalf("expected aux window repositioned, got %+v (ok=%v)", moved, ok)
	}
}

func TestAuxWindowCloseGuardAndWorkspaceSwitch(t *testing.T) {
	root, other := t.TempDir(), t.TempDir()
	write(t, root, "dirty.txt", "before")
	write(t, root, "clean.txt", "clean")
	a, tt := testApp(t, root)
	tt.Resize(1200, 680)
	h := attachAuxHarness(t, a)

	dirty := openPreferenceFile(t, a, tt, "dirty.txt")
	tt.Type("mod ")
	w := a.moveTabToNewWindow(dirty)
	tt.Frame()

	// Closing aux window with unsaved sole view prevents close and prompts confirmation.
	ev := &mygo.CloseEvent{}
	w.onClose(ev)
	tt.Frame()
	if !a.confirm.Peek() {
		t.Fatal("expected confirmation dialog when closing aux window with unsaved changes")
	}
	// Cancel dialog, then verify clean aux window closes on workspace switch.
	a.confirm.Set(false)
	tt.Frame()

	// Save dirty doc, then switch workspace -> aux window must close cleanly.
	tt.Key(ui.Cmd, ui.KeyS)
	until(t, tt, func() bool { return !dirty.saving.Peek() && !dirty.modified() })
	a.openPath(other)
	tt.Frame()
	if len(a.tabs.aux.Peek()) != 0 || !h.closed[w] {
		t.Fatalf("switching workspace did not close aux window: aux=%d closed=%v", len(a.tabs.aux.Peek()), h.closed[w])
	}
}

func TestSessionCapturesAndRestoresAuxWindows(t *testing.T) {
	root := t.TempDir()
	write(t, root, "main.txt", "main")
	write(t, root, "aux.txt", "aux")
	a, tt := testApp(t, root)
	tt.Resize(1200, 680)
	attachAuxHarness(t, a)

	openPreferenceFile(t, a, tt, "main.txt")
	tt.Key(ui.Cmd, ui.KeyS)
	auxDoc := openPreferenceFile(t, a, tt, "aux.txt")
	tt.Type("draft ")
	a.moveTabToNewWindow(auxDoc)
	tt.Frame()

	snap := a.captureSession(false)
	if snap == nil || len(snap.Aux) != 1 {
		t.Fatalf("expected session snapshot to capture 1 aux layout, got %+v", snap)
	}
	// Materialize pending snapshots as write() does.
	for i := range snap.Files {
		if snap.Files[i].pending != nil {
			text := snap.Files[i].pending.String()
			snap.Files[i].Draft = &text
			snap.Files[i].pending = nil
		}
	}

	b, ttB := testApp(t, root)
	docs, missing := b.loadSessionFiles(snap)
	if missing != 0 {
		t.Fatalf("unexpected missing session files: %d", missing)
	}
	b.restoreTabs(snap, docs)
	ttB.Frame()
	if len(b.tabs.Peek()) != 2 {
		t.Fatalf("expected both main and aux tabs restored, got %d", len(b.tabs.Peek()))
	}
	foundAuxDraft := false
	for _, d := range b.tabs.Peek() {
		if d.title() == "aux.txt" && d.edit.Buffer.String() == "draft aux" {
			foundAuxDraft = true
		}
	}
	if !foundAuxDraft {
		t.Fatal("restored session lost aux window draft content")
	}
}

func TestAuxWindowCrossWindowTransfersAndContextMenu(t *testing.T) {
	root := t.TempDir()
	write(t, root, "a.txt", "alpha")
	write(t, root, "b.txt", "beta")
	write(t, root, "c.txt", "gamma")
	a, tt := testApp(t, root)
	tt.Resize(1200, 680)
	h := attachAuxHarness(t, a)

	first := openPreferenceFile(t, a, tt, "a.txt")
	tt.Key(ui.Cmd, ui.KeyS)
	second := openPreferenceFile(t, a, tt, "b.txt")
	tt.Key(ui.Cmd, ui.KeyS)
	third := openPreferenceFile(t, a, tt, "c.txt")

	// Move b.txt and c.txt into separate auxiliary windows.
	w1 := a.moveTabToNewWindow(second)
	w2 := a.moveTabToNewWindow(third)
	tt.Frame()
	if len(a.tabs.aux.Peek()) != 2 {
		t.Fatalf("expected 2 auxiliary windows, got %d", len(a.tabs.aux.Peek()))
	}

	// Move c.txt from w2 into w1's tab strip -> w2 becomes empty and closes automatically.
	w1Group := w1.layout.Peek().groups()[0]
	a.transferTab(third, w1Group, dropTab, 0, false)
	tt.Frame()
	if len(a.tabs.aux.Peek()) != 1 || !h.closed[w2] {
		t.Fatalf("moving sole tab out of w2 did not close w2: aux=%d closed=%v", len(a.tabs.aux.Peek()), h.closed[w2])
	}
	if tabs := w1Group.tabs.Peek(); len(tabs) != 2 || tabs[0] != third || tabs[1] != second {
		t.Fatalf("unexpected tab order in w1: %v", tabs)
	}

	// Split inside w1 and verify closing the split tab collapses w1's layout without closing w1.
	a.splitEditorTo(w1Group, dropRight)
	if len(w1.layout.Peek().groups()) != 2 {
		t.Fatalf("expected 2 groups in w1 after split, got %d", len(w1.layout.Peek().groups()))
	}
	splitGroup := w1.layout.Peek().groups()[1]
	a.closeTab(splitGroup.current())
	if len(w1.layout.Peek().groups()) != 1 || h.closed[w1] {
		t.Fatalf("closing split tab in w1 failed: groups=%d closed=%v", len(w1.layout.Peek().groups()), h.closed[w1])
	}

	// Tab from another workspace (*app) cannot be transferred into this app.
	otherApp, _ := testApp(t, t.TempDir())
	otherGroup := otherApp.tabs.mainActiveGroup()
	otherApp.transferTab(first, otherGroup, dropCenter, -1, false)
	if len(otherGroup.tabs.Peek()) != 0 {
		t.Fatal("transferTab accepted a document owned by another workspace window")
	}

	// Closing the last two tabs in w1 closes w1 automatically.
	a.closeTab(third)
	a.closeTab(second)
	tt.Frame()
	if len(a.tabs.aux.Peek()) != 0 || !h.closed[w1] {
		t.Fatalf("closing last tab in w1 did not close w1: aux=%d closed=%v", len(a.tabs.aux.Peek()), h.closed[w1])
	}
	if a.current() != first {
		t.Fatalf("expected main window active document a.txt, got %v", a.current())
	}
}

func TestAuxWindowTitlebarQuickOpenAndAlwaysOnTop(t *testing.T) {
	root := t.TempDir()
	write(t, root, "a.txt", "alpha")
	write(t, root, "b.txt", "beta")
	a, tt := testApp(t, root)
	tt.Resize(1200, 680)
	h := attachAuxHarness(t, a)

	openPreferenceFile(t, a, tt, "a.txt")
	tt.Key(ui.Cmd, ui.KeyS)
	second := openPreferenceFile(t, a, tt, "b.txt")
	w := a.moveTabToNewWindow(second)
	auxTT := h.testers[w]
	if auxTT == nil {
		t.Fatal("missing auxiliary window tester")
	}
	auxTT.Frame()
	tt.Frame()

	// Navigation buttons sit directly beside the centered Quick Open button (not stuck to the left edge).
	navBack, ok := auxTT.Find(loc.GoBack())
	if !ok {
		t.Fatal("missing GoBack button in aux titlebar")
	}
	searchBtn, ok := auxTT.Find(loc.QuickOpen())
	if !ok {
		t.Fatal("missing QuickOpen button in aux titlebar")
	}
	if navBack.X < 50 || searchBtn.X-(navBack.X+navBack.W) > 60 {
		t.Fatalf("expected navigation buttons beside centered search bar, got navBack=%+v search=%+v", navBack, searchBtn)
	}

	// Clicking Quick Open in the aux window opens it inside the aux window (not the main window).
	click(t, auxTT, loc.QuickOpen())
	auxTT.Frame()
	tt.Frame()
	if !a.quick.open.Peek() || a.modalHost.Peek() != w {
		t.Fatalf("expected Quick Open hosted in aux window, open=%v host=%v", a.quick.open.Peek(), a.modalHost.Peek() == w)
	}
	if _, ok := auxTT.Find(loc.QuickSearchFiles()); !ok {
		t.Fatal("Quick Open input did not render inside the auxiliary window")
	}
	if _, ok := tt.Find(loc.QuickSearchFiles()); ok {
		t.Fatal("Quick Open input should not render in the main window while hosted in aux window")
	}
	auxTT.Key(0, ui.KeyEscape)
	auxTT.Frame()
	if a.quick.open.Peek() {
		t.Fatal("Escape did not close Quick Open in aux window")
	}

	// Always on Top toggle updates state and invokes window hook.
	click(t, auxTT, loc.ToggleAlwaysOnTop())
	if !w.alwaysOnTop.Peek() || !h.alwaysOnTop[w] {
		t.Fatal("ToggleAlwaysOnTop did not enable always-on-top")
	}
	click(t, auxTT, loc.ToggleAlwaysOnTop())
	if w.alwaysOnTop.Peek() || h.alwaysOnTop[w] {
		t.Fatal("ToggleAlwaysOnTop did not disable always-on-top")
	}

	// Statusbar picker opens inside the auxiliary window too.
	click(t, auxTT, loc.StatusEnding())
	auxTT.Frame()
	tt.Frame()
	if a.picker.Peek() == nil || a.modalHost.Peek() != w {
		t.Fatal("expected statusbar picker hosted in aux window")
	}
	auxTT.Key(0, ui.KeyEscape)
	auxTT.Frame()
	if a.picker.Peek() != nil {
		t.Fatal("Escape did not close statusbar picker in aux window")
	}

	// Compact mode hides tab bar, breadcrumbs, status bar, search bar, and navigation buttons,
	// while keeping the editor functional and toggling back cleanly.
	click(t, auxTT, loc.ToggleCompactMode())
	auxTT.Frame()
	if !w.compact.Peek() {
		t.Fatal("ToggleCompactMode did not enable compact mode")
	}
	if _, ok := auxTT.Find(loc.QuickOpen()); ok {
		t.Fatal("QuickOpen button should be hidden in compact mode")
	}
	if _, ok := auxTT.AccessByRole(ui.RoleTab, second.title()); ok {
		t.Fatal("tab bar should be hidden in compact mode")
	}
	if _, ok := auxTT.Find(loc.Breadcrumbs()); ok {
		t.Fatal("breadcrumbs should be hidden in compact mode")
	}
	if _, ok := auxTT.Find(loc.StatusEnding()); ok {
		t.Fatal("status bar should be hidden in compact mode")
	}
	// Main window remains unaffected by auxiliary window compact mode.
	if _, ok := tt.Find(loc.QuickOpen()); !ok {
		t.Fatal("main window should remain unaffected by aux compact mode")
	}
	click(t, auxTT, loc.ToggleCompactMode())
	auxTT.Frame()
	if w.compact.Peek() {
		t.Fatal("ToggleCompactMode did not exit compact mode")
	}
	if _, ok := auxTT.Find(loc.QuickOpen()); !ok {
		t.Fatal("QuickOpen button did not return after exiting compact mode")
	}
	if _, ok := auxTT.AccessByRole(ui.RoleTab, second.title()); !ok {
		t.Fatal("tab bar did not return after exiting compact mode")
	}
	if _, ok := auxTT.Find(loc.StatusEnding()); !ok {
		t.Fatal("status bar did not return after exiting compact mode")
	}

	if u := auxTT.Untracked(); len(u) != 0 {
		t.Fatalf("aux window untracked signal reads: %v", u)
	}
	if se := auxTT.StaticEffects(); len(se) != 0 {
		t.Fatalf("aux window static effects: %v", se)
	}
}

func TestAuxWindowHidesMenuBarOnWindowsAndLinux(t *testing.T) {
	for _, goos := range []string{"windows", "linux"} {
		t.Run(goos, func(t *testing.T) {
			root := t.TempDir()
			write(t, root, "a.txt", "alpha")
			write(t, root, "b.txt", "beta")
			a, tt := testAppOnPlatform(t, root, goos, 1180, 680)
			tt.SetTitleBar(ui.TitleBar{Height: 38, Right: 138, Bottom: 38})
			h := attachAuxHarness(t, a)

			openPreferenceFile(t, a, tt, "a.txt")
			tt.Key(ui.Cmd, ui.KeyS)
			second := openPreferenceFile(t, a, tt, "b.txt")
			w := a.moveTabToNewWindow(second)
			auxTT := h.testers[w]
			if auxTT == nil {
				t.Fatal("missing auxiliary window tester")
			}
			auxTT.SetTitleBar(ui.TitleBar{Height: 38, Right: 138, Bottom: 38})
			auxTT.Frame()

			if _, ok := auxTT.AccessByRole(ui.RoleMenuBar, loc.MenuBar()); ok {
				t.Fatalf("%s aux window should hide titlebar menu bar", goos)
			}
			for _, label := range []string{loc.File() + "(F)", loc.CmdEdit() + "(E)", loc.View() + "(V)"} {
				if _, ok := auxTT.Find(label); ok {
					t.Fatalf("%s aux window should not show menu %q", goos, label)
				}
			}
			if _, ok := auxTT.AccessByRole(ui.RoleImage, "MTE"); !ok {
				t.Fatalf("%s aux window missing brand icon", goos)
			}
			if _, ok := auxTT.Find(loc.QuickOpen()); !ok {
				t.Fatalf("%s aux window missing Quick Open pill", goos)
			}
			if _, ok := auxTT.Find(loc.MergeWindowIntoMain()); !ok {
				t.Fatalf("%s aux window missing merge button", goos)
			}
			if u := auxTT.Untracked(); len(u) != 0 {
				t.Fatalf("aux window untracked signal reads: %v", u)
			}
			if se := auxTT.StaticEffects(); len(se) != 0 {
				t.Fatalf("aux window static effects: %v", se)
			}
		})
	}
}

// Closing a dirty tab dragged into its own window prompts once, in that
// window: "Don't Save" closes the host in the same call chain, so the
// dialog cleanup must not light up the main window with a second prompt.
func TestAuxCloseGuardPromptsOnce(t *testing.T) {
	root := t.TempDir()
	write(t, root, "dirty.txt", "before")
	a, tt := testApp(t, root)
	tt.Resize(1200, 680)
	h := attachAuxHarness(t, a)

	dirty := openPreferenceFile(t, a, tt, "dirty.txt")
	tt.Type("mod ")
	w := a.moveTabToNewWindow(dirty)
	tt.Frame()

	w.onClose(&mygo.CloseEvent{})
	tt.Frame()
	wt := h.testers[w]
	if wt == nil {
		t.Fatal("aux window lost its tester")
	}
	wt.Frame()
	if !a.confirm.Peek() {
		t.Fatal("expected confirmation dialog when closing aux window with unsaved changes")
	}
	unsaved := loc.FilesUnsavedOne(dirty.title())
	if tt.HasText(unsaved) {
		t.Fatalf("main window shows the dialog too: %q", tt.Texts())
	}
	if !wt.HasText(unsaved) {
		t.Fatalf("dialog should belong to the aux window: %q", wt.Texts())
	}

	// "Don't Save" runs proceed synchronously and destroys the aux
	// window in the same call chain: the dialog cleanup must not depend
	// on a watch of the dying window, or the main window lights up with
	// a second prompt.
	click(t, wt, loc.FilesDontSave())
	until(t, tt, func() bool {
		if tester := h.testers[w]; tester != nil {
			tester.Frame()
		}
		return h.closed[w]
	})
	tt.Frame()
	if a.confirm.Peek() {
		t.Fatal("confirm stayed open after the aux window closed")
	}
	if tt.HasText(unsaved) {
		t.Fatalf("main window prompted again after handling the dialog: %q", tt.Texts())
	}
}
