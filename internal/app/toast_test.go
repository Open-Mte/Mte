package app

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"mte/internal/loc"
	"mte/internal/settings"
)

func TestToastBottomRightVSCodeStyle(t *testing.T) {
	root := t.TempDir()
	store := settings.Store{Dir: t.TempDir()}
	_, tt, c := preferenceApp(t, root, store)

	actionRuns := 0
	title := "未找到语言服务器：typescript-language-server"
	desc := "npm install -g typescript-language-server"
	actionLabel := "安装 typescript-language-server"

	c.Post(func() {
		c.AddToast(ui.Toast{
			ID:          "lsp-install:typescript-language-server",
			Title:       title,
			Description: desc,
			Type:        "info",
			Action:      actionLabel,
			Timeout:     15 * time.Second,
			OnAction:    func() { actionRuns++ },
		})
	})
	tt.Frame()

	toastRect, ok := tt.Find(title)
	if !ok {
		t.Fatalf("toast not rendered: %q", tt.Texts())
	}
	if !tt.HasText(desc) || !tt.HasText(actionLabel) {
		t.Fatalf("toast missing description or action: %q", tt.Texts())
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

	// Action button sits in the bottom-right row below the message.
	actionRect, ok := tt.Find(actionLabel)
	if !ok {
		t.Fatalf("missing action button %q", actionLabel)
	}
	closeRect, ok := tt.Find(loc.Close())
	if !ok {
		t.Fatalf("missing close button %q", loc.Close())
	}
	if actionRect.Y <= closeRect.Y {
		t.Fatalf("expected action button (%v) below header close button (%v)", actionRect, closeRect)
	}
	if actionRect.X+actionRect.W < toastRect.X+toastRect.W-20 {
		t.Fatalf("expected right-aligned action button (%v) inside toast (%v)", actionRect, toastRect)
	}

	// Surface follows both dark and light workbench themes instead of inverted light-on-dark.
	for _, dark := range []bool{true, false} {
		tt.SetDark(dark)
		checkSurface(t, tt, title, dark)
	}

	// Clicking the action button invokes OnAction and closes the toast.
	click(t, tt, actionLabel)
	if actionRuns != 1 {
		t.Fatalf("actionRuns = %d, want 1", actionRuns)
	}
	if tt.HasText(title) {
		t.Fatalf("toast remained visible after action click: %q", tt.Texts())
	}

	if u := tt.Untracked(); len(u) > 0 {
		t.Fatalf("untracked signal reads: %v", u)
	}
	if se := tt.StaticEffects(); len(se) > 0 {
		t.Fatalf("static effects: %v", se)
	}
}

func TestToastCloseButtonAndStacking(t *testing.T) {
	root := t.TempDir()
	store := settings.Store{Dir: t.TempDir()}
	_, tt, c := preferenceApp(t, root, store)

	c.Post(func() {
		c.AddToast(ui.Toast{ID: "first", Title: "First notice", Type: "warning", Timeout: 10 * time.Second})
		c.AddToast(ui.Toast{ID: "second", Title: "Second notice", Description: "More details", Type: "error", Timeout: 10 * time.Second})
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

	// Close button dismisses a single toast.
	c.Post(func() { c.CloseToast("first") })
	tt.Frame()
	if tt.HasText("First notice") || !tt.HasText("Second notice") {
		t.Fatalf("unexpected toasts after closing first: %q", tt.Texts())
	}
	click(t, tt, loc.Close())
	if tt.HasText("Second notice") {
		t.Fatalf("close button did not dismiss toast: %q", tt.Texts())
	}
}

func TestToastClampsToNarrowWindow(t *testing.T) {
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
		c.AddToast(ui.Toast{
			Title:       "Narrow window notification",
			Description: "Fits inside the viewport without horizontal clipping",
			Type:        "info",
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
}
