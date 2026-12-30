package app

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"mte/internal/loc"
	"mte/internal/settings"
)

func TestNotificationToastBottomRightVSCodeStyle(t *testing.T) {
	root := t.TempDir()
	store := settings.Store{Dir: t.TempDir()}
	a, tt, c := preferenceApp(t, root, store)

	actionRuns := 0
	secondaryRuns := 0
	title := "未找到语言服务器：typescript-language-server"
	desc := "npm install -g typescript-language-server"
	primaryLabel := "安装 typescript-language-server"
	secondaryLabel := "稍后提醒"

	c.Post(func() {
		a.notify(notificationRequest{
			ID:          "lsp-install:typescript-language-server",
			Severity:    notificationInfo,
			Title:       title,
			Description: desc,
			Source:      "LSP",
			Timeout:     15 * time.Second,
			Actions: []notificationAction{
				{Label: primaryLabel, Primary: true, Run: func() { actionRuns++ }},
				{Label: secondaryLabel, Run: func() { secondaryRuns++ }},
			},
		})
	})
	tt.Frame()

	toastRect, ok := tt.Find(title)
	if !ok {
		t.Fatalf("toast not rendered: %q", tt.Texts())
	}
	if !tt.HasText(desc) || !tt.HasText(primaryLabel) || !tt.HasText(secondaryLabel) || !tt.HasText(loc.NotificationsSource("LSP")) {
		t.Fatalf("toast missing description, source, or actions: %q", tt.Texts())
	}

	// Anchored at the bottom-right corner, above the 25px status bar.
	winW := float32(1100)
	winH := float32(720)
	if sz := c.Size().Peek(); sz.Width > 0 && sz.Height > 0 {
		winW, winH = sz.Width, sz.Height
	}
	rightGap := winW - (toastRect.X + toastRect.W)
	bottomGap := winH - (toastRect.Y + toastRect.H)
	if rightGap < toastRightInset-2 || rightGap > toastRightInset+2 {
		t.Fatalf("toast right gap = %.1f, want ~%.1f (rect=%v win=%.0fx%.0f)", rightGap, toastRightInset, toastRect, winW, winH)
	}
	if bottomGap < toastBottomOffset-2 || bottomGap > toastBottomOffset+2 {
		t.Fatalf("toast bottom gap = %.1f, want ~%.1f (rect=%v win=%.0fx%.0f)", bottomGap, toastBottomOffset, toastRect, winW, winH)
	}
	if toastRect.W < toastWidth-2 || toastRect.W > toastWidth+2 {
		t.Fatalf("toast width = %.1f, want ~%.1f", toastRect.W, toastWidth)
	}

	// Primary action sits to the left of Secondary action in the bottom footer row (VS Code order).
	primaryRect, ok := tt.Find(primaryLabel)
	if !ok {
		t.Fatalf("missing primary button %q", primaryLabel)
	}
	secondaryRect, ok := tt.Find(secondaryLabel)
	if !ok {
		t.Fatalf("missing secondary button %q", secondaryLabel)
	}
	closeRect, ok := tt.Find(loc.Close())
	if !ok {
		t.Fatalf("missing close button %q", loc.Close())
	}
	if primaryRect.Y <= closeRect.Y {
		t.Fatalf("expected action buttons (%v) below header close button (%v)", primaryRect, closeRect)
	}
	if primaryRect.X >= secondaryRect.X {
		t.Fatalf("expected primary action (%v) before secondary action (%v)", primaryRect, secondaryRect)
	}
	if secondaryRect.X+secondaryRect.W < toastRect.X+toastRect.W-20 {
		t.Fatalf("expected right-aligned actions (%v) inside toast (%v)", secondaryRect, toastRect)
	}

	// Surface follows both dark and light workbench themes instead of inverted light-on-dark.
	for _, dark := range []bool{true, false} {
		tt.SetDark(dark)
		checkSurface(t, tt, title, dark)
	}

	// Clicking the primary action button invokes Run and permanently dismisses the notification.
	click(t, tt, primaryLabel)
	if actionRuns != 1 || secondaryRuns != 0 {
		t.Fatalf("actionRuns=%d secondaryRuns=%d, want 1, 0", actionRuns, secondaryRuns)
	}
	if tt.HasText(title) || len(a.notifications.items.Peek()) != 0 {
		t.Fatalf("notification remained after action click: items=%d texts=%q", len(a.notifications.items.Peek()), tt.Texts())
	}

	if u := tt.Untracked(); len(u) > 0 {
		t.Fatalf("untracked signal reads: %v", u)
	}
	if se := tt.StaticEffects(); len(se) > 0 {
		t.Fatalf("static effects: %v", se)
	}
}

func TestNotificationToastStackingAutoHideAndCenterPersistence(t *testing.T) {
	root := t.TempDir()
	store := settings.Store{Dir: t.TempDir()}
	a, tt, c := preferenceApp(t, root, store)

	closed := 0
	c.Post(func() {
		a.notify(notificationRequest{ID: "first", Severity: notificationWarning, Title: "First notice", Source: "Git", Timeout: 5 * time.Second})
		a.notify(notificationRequest{
			ID:          "second",
			Severity:    notificationError,
			Title:       "Second notice",
			Description: "More details",
			Source:      "LSP",
			Timeout:     10 * time.Second,
			OnClose:     func() { closed++ },
		})
	})
	tt.Frame()

	r1, ok1 := tt.Find("First notice")
	r2, ok2 := tt.Find("Second notice")
	if !ok1 || !ok2 {
		t.Fatalf("expected both stacked toasts, got %q", tt.Texts())
	}
	if r1.Y >= r2.Y {
		t.Fatalf("expected older toast above newer toast: first=%v second=%v", r1, r2)
	}
	if diff := (r1.X + r1.W) - (r2.X + r2.W); diff < -1 || diff > 1 {
		t.Fatalf("stacked toasts right edges misaligned: first=%v second=%v", r1, r2)
	}
	if got := a.notifications.unreadCount.Peek(); got != 2 {
		t.Fatalf("unreadCount = %d, want 2", got)
	}

	// Hovering over the toast stack pauses timers.
	if err := tt.Hover("First notice"); err != nil {
		t.Fatalf("hover toast: %v", err)
	}
	tt.Advance(6 * time.Second)
	if !tt.HasText("First notice") {
		t.Fatalf("hovered toast expired while hovered: %q", tt.Texts())
	}
	// Move pointer away (to the status bar bell) so timers resume.
	if err := tt.Hover(loc.Notifications()); err != nil {
		t.Fatalf("hover bell: %v", err)
	}
	tt.Advance(6 * time.Second)
	if tt.HasText("First notice") {
		t.Fatalf("first toast did not auto-hide after timeout: %q", tt.Texts())
	}
	// Auto-hidden toast stays stored in the Notification Center with unread count intact.
	if len(a.notifications.items.Peek()) != 2 || a.notifications.unreadCount.Peek() != 2 {
		t.Fatalf("auto-hidden notification lost from center: items=%d unread=%d", len(a.notifications.items.Peek()), a.notifications.unreadCount.Peek())
	}

	// Clicking × permanently dismisses the notification and triggers OnClose.
	click(t, tt, loc.Close())
	if tt.HasText("Second notice") || closed != 1 {
		t.Fatalf("close button did not dismiss second toast: closed=%d texts=%q", closed, tt.Texts())
	}
	if len(a.notifications.items.Peek()) != 1 || a.notifications.items.Peek()[0].id != "first" {
		t.Fatalf("unexpected remaining center items: %+v", a.notifications.items.Peek())
	}

	// Programmatic dismissal by ID removes it from the Notification Center.
	c.Post(func() { a.dismissNotification("first") })
	tt.Frame()
	if len(a.notifications.items.Peek()) != 0 || a.notifications.unreadCount.Peek() != 0 {
		t.Fatalf("dismissNotification did not clear item: items=%d unread=%d", len(a.notifications.items.Peek()), a.notifications.unreadCount.Peek())
	}
}

func TestNotificationCenterBellExpandClearAndKeyboard(t *testing.T) {
	root := t.TempDir()
	store := settings.Store{Dir: t.TempDir()}
	a, tt, c := preferenceApp(t, root, store)

	// Bell sits at the far right of the status bar even on the welcome screen.
	bellRect, ok := tt.Find(loc.Notifications())
	if !ok {
		t.Fatalf("missing status bar notification bell: %q", tt.Texts())
	}
	winW := c.Size().Peek().Width
	if winW-(bellRect.X+bellRect.W) > 20 {
		t.Fatalf("notification bell not anchored at far right: rect=%v winW=%.0f", bellRect, winW)
	}

	// Opening an empty Notification Center shows "No New Notifications".
	click(t, tt, loc.Notifications())
	if !a.notifications.centerOpen.Peek() || !tt.HasExactText(loc.NotificationsEmpty()) {
		t.Fatalf("empty Notification Center did not open cleanly: open=%v texts=%q", a.notifications.centerOpen.Peek(), tt.Texts())
	}
	// Close via Hide button.
	click(t, tt, loc.NotificationsHide())
	if a.notifications.centerOpen.Peek() {
		t.Fatal("Hide button did not close Notification Center")
	}

	// Publish a long single-line error (collapsed by default) and an actionable info (expanded by default).
	longErr := `Failed to run "go env env,-json,GOMOD": spawn /usr/local/go/bin/go ENOENT`
	c.Post(func() {
		a.notify(notificationRequest{
			ID:       "gopls-update",
			Severity: notificationInfo,
			Title:    "A new version of gopls (v0.25.0) is available.",
			Source:   "Go",
			Actions: []notificationAction{
				{Label: "Always Update", Primary: true},
				{Label: "Update Once"},
			},
		})
		a.notify(notificationRequest{
			ID:       "go-env-err",
			Severity: notificationError,
			Title:    longErr,
			Source:   "Go",
		})
	})
	tt.Frame()

	if len(a.notifications.toasts.Peek()) != 2 || a.notifications.unreadCount.Peek() != 2 {
		t.Fatalf("expected 2 active toasts and 2 unread, got toasts=%d unread=%d", len(a.notifications.toasts.Peek()), a.notifications.unreadCount.Peek())
	}

	// Clicking the bell opens the Notification Center, hides active toasts, and clears unread count.
	click(t, tt, loc.Notifications())
	if !a.notifications.centerOpen.Peek() {
		t.Fatal("Notification Center did not open")
	}
	if len(a.notifications.toasts.Peek()) != 0 {
		t.Fatalf("active toasts should hide while Notification Center is open: %d", len(a.notifications.toasts.Peek()))
	}
	if a.notifications.unreadCount.Peek() != 0 {
		t.Fatalf("opening Notification Center should clear unread count, got %d", a.notifications.unreadCount.Peek())
	}
	if a.notifications.selectedID.Peek() != "" {
		t.Fatalf("mouse-opening center should not force-select a row, got %q", a.notifications.selectedID.Peek())
	}

	// Notification Center panel aligns with the bell at Right(10) and above the 25px status bar.
	hideRect, ok := tt.Find(loc.NotificationsHide())
	if !ok {
		t.Fatalf("missing Hide button in center header: %q", tt.Texts())
	}
	if hideRightGap := winW - (hideRect.X + hideRect.W); hideRightGap < 14 || hideRightGap > 30 {
		t.Fatalf("center header right alignment off: hideRightGap=%.1f (hideRect=%v winW=%.0f)", hideRightGap, hideRect, winW)
	}

	// Newest notification ("go-env-err") sits above older ("gopls-update").
	errRect, ok1 := tt.Find(longErr)
	updRect, ok2 := tt.Find("A new version of gopls (v0.25.0) is available.")
	if !ok1 || !ok2 {
		t.Fatalf("missing notifications inside center: %q", tt.Texts())
	}
	if errRect.Y >= updRect.Y {
		t.Fatalf("expected newest notification above older in center: err=%v upd=%v", errRect, updRect)
	}

	// The long single-line notification starts collapsed; clicking Expand reveals it and toggles to Collapse.
	items := a.notifications.items.Peek()
	if items[0].expanded.Peek() {
		t.Fatal("expected single-line notification without actions/description to start collapsed")
	}
	if !items[1].expanded.Peek() {
		t.Fatal("expected notification with actions to start expanded")
	}
	if items[1].canToggleExpand() {
		t.Fatal("notification with actions should stay expanded without toggle chevron")
	}
	click(t, tt, loc.NotificationsExpand())
	if !items[0].expanded.Peek() {
		t.Fatal("clicking Expand did not expand collapsed notification")
	}

	// Built-in notifications without Source should not render a "来源:" footer, expand chevron, or gear button
	// even if ManageActions are attached.
	c.Post(func() {
		a.notifications.clearAll()
		a.notify(notificationRequest{
			Severity:      notificationError,
			Title:         "无法恢复上次的编辑会话。",
			ManageActions: []notificationAction{{Label: "Reserved action"}},
		})
	})
	tt.Frame()
	if a.notifications.items.Peek()[0].canToggleExpand() {
		t.Fatal("short built-in notification without source should not show expand chevron")
	}
	if tt.HasText(loc.NotificationsSource("MTE")) {
		t.Fatalf("built-in notification should not show MTE source: %q", tt.Texts())
	}
	if _, ok := tt.Find(loc.NotificationsManage()); ok {
		t.Fatal("built-in notification without Source should not show gear button")
	}

	// Sourced notification inside the Notification Center exposes the Manage (gear) menu and copies text cleanly.
	c.Post(func() {
		a.notify(notificationRequest{
			ID:       "go-env-copy",
			Severity: notificationError,
			Title:    longErr,
			Source:   "Go",
		})
	})
	tt.Frame()
	click(t, tt, loc.NotificationsManage())
	click(t, tt, loc.NotificationsCopyText())
	if got := tt.Clipboard(); got != longErr {
		t.Fatalf("center manage menu clipboard = %q, want %q", got, longErr)
	}

	// Clear All removes every notification and switches header to empty state.
	click(t, tt, loc.NotificationsClearAll())
	if len(a.notifications.items.Peek()) != 0 || !tt.HasExactText(loc.NotificationsEmpty()) {
		t.Fatalf("Clear All failed: items=%d texts=%q", len(a.notifications.items.Peek()), tt.Texts())
	}

	// Escape closes the Notification Center popover.
	tt.Key(0, ui.KeyEscape)
	if a.notifications.centerOpen.Peek() {
		t.Fatal("Escape did not close Notification Center")
	}

	if u := tt.Untracked(); len(u) > 0 {
		t.Fatalf("untracked signal reads: %v", u)
	}
	if se := tt.StaticEffects(); len(se) > 0 {
		t.Fatalf("static effects: %v", se)
	}
}

func TestNotificationDoNotDisturbAndManageMenu(t *testing.T) {
	root := t.TempDir()
	store := settings.Store{Dir: t.TempDir()}
	a, tt, c := preferenceApp(t, root, store)

	// Enable global Do Not Disturb via Notification Center header button.
	click(t, tt, loc.Notifications())
	click(t, tt, loc.NotificationsToggleDoNotDisturb())
	if !a.notifications.doNotDisturb.Peek() {
		t.Fatal("Do Not Disturb did not toggle on")
	}
	click(t, tt, loc.NotificationsHide())

	// In DND mode, info & warning notifications do NOT pop up as toasts,
	// while error notifications STILL pop up as toasts (VS Code behavior).
	c.Post(func() {
		a.notifyInfo("Git", "Fetched silently")
		a.notifyWarn("Git", "Warning silently")
	})
	tt.Frame()
	if len(a.notifications.toasts.Peek()) != 0 {
		t.Fatalf("DND should suppress non-error toasts, got %d", len(a.notifications.toasts.Peek()))
	}
	if len(a.notifications.items.Peek()) != 2 || a.notifications.unreadCount.Peek() != 2 {
		t.Fatalf("DND notifications should still record in center: items=%d unread=%d", len(a.notifications.items.Peek()), a.notifications.unreadCount.Peek())
	}

	c.Post(func() {
		a.notifyError("LSP", "Server crashed", "exit code 1")
	})
	tt.Frame()
	if len(a.notifications.toasts.Peek()) != 1 || !tt.HasText("Server crashed") {
		t.Fatalf("error notification should still pop up during DND: toasts=%d texts=%q", len(a.notifications.toasts.Peek()), tt.Texts())
	}

	// Open the notification's Manage (gear) menu: Copy Text copies title + description.
	click(t, tt, loc.NotificationsManage())
	click(t, tt, loc.NotificationsCopyText())
	if got := tt.Clipboard(); got != "Server crashed\nexit code 1" {
		t.Fatalf("clipboard = %q, want %q", got, "Server crashed\nexit code 1")
	}

	// Turn off global DND and silence source "LSP" via the gear menu:
	// the active toast from "LSP" tucks away into the Notification Center rather than staying popped up.
	c.Post(func() { a.notifications.toggleDoNotDisturb() })
	tt.Frame()
	click(t, tt, loc.NotificationsManage())
	click(t, tt, loc.NotificationsSilenceSource("LSP"))
	if !a.notifications.isSourceSilenced("LSP") {
		t.Fatal("expected LSP source to be silenced")
	}
	if tt.HasText("Server crashed") {
		t.Fatalf("silencing LSP should hide its active toast: %q", tt.Texts())
	}

	// Future notifications from silenced source "LSP" (both info and error) do NOT pop up as toasts,
	// but remain stored in the Notification Center when clicking the bottom-right bell.
	c.Post(func() {
		a.notifications.clearAll()
		a.notifyInfo("Git", "Visible Git info")
		a.notifyInfo("LSP", "Silenced LSP info")
		a.notifyError("LSP", "Silenced LSP error", "")
	})
	tt.Frame()
	if tt.HasText("Silenced LSP info") || tt.HasText("Silenced LSP error") || !tt.HasText("Visible Git info") {
		t.Fatalf("source silence failed: texts=%q", tt.Texts())
	}
	if len(a.notifications.items.Peek()) != 3 {
		t.Fatalf("silenced source notifications should still be in center: items=%d", len(a.notifications.items.Peek()))
	}

	// Clicking the bottom-right bell reveals the silenced notifications in the Notification Center,
	// and unsilencing from its gear menu re-enables toast popups.
	click(t, tt, loc.Notifications())
	if !tt.HasText("Silenced LSP info") || !tt.HasText("Silenced LSP error") {
		t.Fatalf("silenced notifications should be visible in Notification Center: %q", tt.Texts())
	}
	click(t, tt, loc.NotificationsManage())
	click(t, tt, loc.NotificationsUnsilenceSource("LSP"))
	if a.notifications.isSourceSilenced("LSP") {
		t.Fatal("expected LSP source to be unsilenced")
	}
	click(t, tt, loc.NotificationsHide())

	c.Post(func() { a.notifyInfo("LSP", "LSP toast restored") })
	tt.Frame()
	if !tt.HasText("LSP toast restored") {
		t.Fatalf("unsilenced LSP notification should pop up again: %q", tt.Texts())
	}
}

func TestNotificationCommandsInPalette(t *testing.T) {
	root := t.TempDir()
	store := settings.Store{Dir: t.TempDir()}
	a, tt, c := preferenceApp(t, root, store)

	c.Post(func() { a.notifyInfo("Git", "Command test notice") })
	tt.Frame()

	// Run "Show Notifications" from the command palette.
	tt.Key(ui.Cmd|ui.Shift, ui.KeyP)
	tt.Type("Show Notifications")
	if !tt.HasText(loc.NotificationsShow()) {
		t.Fatalf("missing Show Notifications command in palette: %q", tt.Texts())
	}
	tt.Key(0, ui.KeyEnter)
	until(t, tt, func() bool { return a.notifications.centerOpen.Peek() })

	// Run "Clear All Notifications" from the command palette.
	tt.Key(ui.Cmd|ui.Shift, ui.KeyP)
	tt.Type("Clear All Notifications")
	tt.Key(0, ui.KeyEnter)
	until(t, tt, func() bool { return len(a.notifications.items.Peek()) == 0 })

	// Run "Toggle Do Not Disturb Mode" from the command palette.
	tt.Key(ui.Cmd|ui.Shift, ui.KeyP)
	tt.Type("Do Not Disturb")
	tt.Key(0, ui.KeyEnter)
	until(t, tt, func() bool { return a.notifications.doNotDisturb.Peek() })
}

func TestNotificationClampsToNarrowWindow(t *testing.T) {
	root := t.TempDir()
	store := settings.Store{Dir: t.TempDir()}
	a := newConfiguredApp(root, store)
	var c *ui.Context
	tt := ui.NewTester(func() {
		c = ui.Current()
		a.view()
	}, 320, 400)
	t.Cleanup(func() {
		a.prefs.wait()
		tt.Close()
	})

	c.Post(func() {
		a.notify(notificationRequest{
			Severity:    notificationInfo,
			Title:       "Narrow window notification",
			Description: "Fits inside the viewport without horizontal clipping",
		})
	})
	tt.Frame()

	r, ok := tt.Find("Narrow window notification")
	if !ok {
		t.Fatalf("missing narrow toast: %q", tt.Texts())
	}
	if r.X < toastRightInset-2 || r.X+r.W > 320-toastRightInset+2 {
		t.Fatalf("narrow toast overflowed viewport: %v", r)
	}

	// Open Notification Center on narrow window and verify it also stays inside bounds.
	click(t, tt, loc.Notifications())
	cr, ok := tt.Find("Narrow window notification")
	if !ok {
		t.Fatalf("missing notification inside narrow center: %q", tt.Texts())
	}
	if cr.X < 0 || cr.X+cr.W > 322 {
		t.Fatalf("narrow Notification Center overflowed viewport: %v", cr)
	}
	if !tt.HasText(loc.Notifications()) {
		t.Fatalf("missing Notification Center header: %q", tt.Texts())
	}
}

func TestNotificationStatePersistenceAndMultiWindowSync(t *testing.T) {
	store := settings.Store{Dir: t.TempDir()}

	// First window enables global Do Not Disturb and silences "LSP".
	a1, tt1, c1 := preferenceApp(t, t.TempDir(), store)
	c1.Post(func() {
		a1.notifications.toggleDoNotDisturb()
		a1.notifications.toggleSourceSilenced("LSP")
	})
	tt1.Frame()
	a1.notifications.waitSave()

	// A new window backed by the same store automatically restores persisted state.
	a2, tt2, c2 := preferenceApp(t, t.TempDir(), store)
	if !a2.notifications.doNotDisturb.Peek() {
		t.Fatal("expected restored DoNotDisturb=true in new window")
	}
	if !a2.notifications.isSourceSilenced("LSP") {
		t.Fatal("expected restored silenced source LSP in new window")
	}
	c2.Post(func() {
		a2.notifyError("LSP", "Silenced across restart", "")
		a2.notifyInfo("Git", "Suppressed by restored DND")
	})
	tt2.Frame()
	if len(a2.notifications.toasts.Peek()) != 0 {
		t.Fatalf("persisted DND/source silence should suppress toasts after restart, got %d", len(a2.notifications.toasts.Peek()))
	}
	if len(a2.notifications.items.Peek()) != 2 {
		t.Fatalf("suppressed notifications should still be stored in center, got %d", len(a2.notifications.items.Peek()))
	}

	// Multi-window sync propagates live changes to sibling windows without disk reload.
	mgr := &windowManager{
		windows:     []*app{a1, a2},
		runOnWindow: func(_ *app, fn func()) { fn() },
	}
	a1.manager, a2.manager = mgr, mgr
	c1.Post(func() {
		a1.notifications.toggleDoNotDisturb()
		a1.notifications.toggleSourceSilenced("Git")
	})
	tt1.Frame()
	a1.notifications.waitSave()

	if a2.notifications.doNotDisturb.Peek() {
		t.Fatal("expected multi-window sync to turn off DoNotDisturb in sibling window")
	}
	if !a2.notifications.isSourceSilenced("Git") {
		t.Fatal("expected multi-window sync to silence Git in sibling window")
	}
}
