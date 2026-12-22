package app

import (
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
)

func TestEditorHoverAutoHidesAndUpdatesOnMove(t *testing.T) {
	root := t.TempDir()
	src := "const alpha = 1\nconst beta = 2\n\n\n"
	write(t, root, "hover.ts", src)

	a, tt := testApp(t, root)
	until(t, tt, func() bool { return tt.HasExactText("hover.ts") })
	click(t, tt, "hover.ts")
	until(t, tt, func() bool { return a.current() != nil && a.current().title() == "hover.ts" })
	d := a.current()

	alphaStart := strings.Index(src, "alpha")
	alphaEnd := alphaStart + len("alpha")
	betaStart := strings.Index(src, "beta")
	betaEnd := betaStart + len("beta")

	d.edit.OnHover = func(req editor.HoverRequest) {
		hc := d.ensureHoverController()
		byPtr := hc.isPointerHover(d, req.Offset)
		switch {
		case req.Offset >= alphaStart && req.Offset <= alphaEnd:
			d.showManagedHover(alphaStart, alphaEnd, "info: alpha", nil, byPtr, false)
		case req.Offset >= betaStart && req.Offset <= betaEnd:
			d.showManagedHover(betaStart, betaEnd, "info: beta", nil, byPtr, false)
		default:
			if byPtr && hc.mounted && hc.byPointer {
				d.hideManagedHover()
			}
		}
	}
	d.edit.Refresh()
	tt.Frame()

	edBox := a.activeEditor().Bounds()
	pointAt := func(off int) ui.Point {
		r, ok := d.edit.Rect(off)
		if !ok {
			t.Fatalf("missing rect for offset %d", off)
		}
		return ui.Point{X: edBox.X + r.X + 4, Y: edBox.Y + r.Y + r.H/2}
	}

	// 1. Rest pointer on "alpha" -> hover card opens with "info: alpha" within ~300ms.
	tt.MoveTo(pointAt(alphaStart + 1))
	tt.Advance(350 * time.Millisecond)
	tt.Frame()
	if !tt.HasText("info: alpha") {
		t.Fatalf("expected alpha hover card, got texts: %q", tt.Texts())
	}

	// 2. Move pointer to blank area inside the same editor -> hover closes quickly (~120ms).
	blankLineOff := strings.Index(src, "\n\n") + 1
	rBlank, ok := d.edit.Rect(blankLineOff)
	if !ok {
		t.Fatal("missing rect for blank line")
	}
	tt.MoveTo(ui.Point{X: edBox.X + rBlank.X + 80, Y: edBox.Y + rBlank.Y + rBlank.H/2})
	tt.Advance(160 * time.Millisecond)
	tt.Frame()
	if tt.HasText("info: alpha") {
		t.Fatalf("expected hover card to auto-hide after pointer moved away, still showing: %q", tt.Texts())
	}

	// 3. Open hover on "alpha", then move directly onto "beta" -> old card hides and "info: beta" appears.
	tt.MoveTo(pointAt(alphaStart + 1))
	tt.Advance(350 * time.Millisecond)
	tt.Frame()
	if !tt.HasText("info: alpha") {
		t.Fatalf("expected alpha hover card on second hover, got texts: %q", tt.Texts())
	}

	tt.MoveTo(pointAt(betaStart + 1))
	tt.Advance(160 * time.Millisecond)
	tt.Frame()
	if tt.HasText("info: alpha") {
		t.Fatalf("expected stale alpha hover to close when resting on beta, got: %q", tt.Texts())
	}
	tt.Advance(220 * time.Millisecond)
	tt.Frame()
	if !tt.HasText("info: beta") {
		t.Fatalf("expected new beta hover after moving from alpha to beta, got texts: %q", tt.Texts())
	}

	// 4. Updating hover content while card is already open refreshes immediately.
	a.lsp.post(func() {
		d.showManagedHover(betaStart, betaEnd, "info: gamma", nil, true, false)
	})
	tt.Frame()
	if !tt.HasText("info: gamma") || tt.HasText("info: beta") {
		t.Fatalf("expected already-open hover card to refresh to gamma, got texts: %q", tt.Texts())
	}

	if u := tt.Untracked(); len(u) > 0 {
		t.Fatalf("untracked signal reads: %v", u)
	}
	if se := tt.StaticEffects(); len(se) > 0 {
		t.Fatalf("static effects: %v", se)
	}
}
