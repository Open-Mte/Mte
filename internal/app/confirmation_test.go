package app

import (
	"math"
	"runtime"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"mte/internal/loc"
)

func TestConfirmationLayoutAndDismissal(t *testing.T) {
	open := ui.NewSignal(true)
	text := ui.NewSignal(confirmBody{message: loc.FilesUnsavedOne("catalog.go"), detail: loc.FilesUnsavedLoss(), warning: true})
	tt := ui.NewTester(func() {
		confirmDialog(open, func(bool) confirmation {
			return confirmation{
				body: text.Get, action: loc.Save(),
				accept:  func() { t.Fatal("saved on dismissal") },
				discard: func() { t.Fatal("discarded on dismissal") },
			}
		})
	}, 860, 560)
	defer tt.Close()
	panel, ok := tt.AccessByRole(ui.RoleAlertDialog, "是否要保存对 catalog.go 的更改?")
	if !ok || panel.Bounds.W != 498 || panel.Bounds.H != 142 || !tt.HasExactText("如果不保存，你的更改将丢失。") {
		t.Fatalf("save dialog: %+v %q", panel, tt.Texts())
	}
	labels := []string{loc.FilesDontSave(), loc.Cancel(), loc.Save()}
	if runtime.GOOS == "windows" {
		labels = []string{loc.Save(), loc.FilesDontSave(), loc.Cancel()}
	}
	var right float32
	for _, label := range labels {
		b, ok := tt.AccessByRole(ui.RoleButton, label)
		if !ok || b.Bounds.H != 26 || right > 0 && !dialogNear(b.Bounds.X-right, 8) || b.Bounds.Y+b.Bounds.H != panel.Bounds.Y+panel.Bounds.H-13 {
			t.Fatalf("unexpected action row: %s %+v", label, b)
		}
		right = b.Bounds.X + b.Bounds.W
	}
	if !dialogNear(panel.Bounds.X+panel.Bounds.W-right, 13) {
		t.Fatal("button row lost its trailing margin")
	}
	tt.ClickAt(ui.Point{X: 5, Y: 5})
	if !open.Peek() {
		t.Fatal("backdrop dismissed the prompt")
	}
	text.Set(confirmBody{message: strings.Repeat("file.go\n", 30)})
	tt.Resize(400, 280)
	long, ok := tt.AccessByRole(ui.RoleAlertDialog, "")
	cancel, button := tt.AccessByRole(ui.RoleButton, loc.Cancel())
	if !ok || long.Bounds.W > 360 || long.Bounds.H > 252 || !button || cancel.Bounds.Y+cancel.Bounds.H > long.Bounds.Y+long.Bounds.H {
		t.Fatalf("long text displaced actions: %+v, %+v", long, cancel)
	}
	tt.Key(0, ui.KeyEscape)
	if open.Peek() {
		t.Fatal("Escape did not dismiss the dialog")
	}
	open.Set(true)
	tt.Frame()
	click(t, tt, loc.CloseDialog())
	if open.Peek() {
		t.Fatal("close did not cancel")
	}
}

func TestConfirmationFocusAndEnter(t *testing.T) {
	request := ui.NewSignal(1)
	checking := ui.NewSignal(true)
	var accepted []int
	tt := ui.NewTester(func() {
		confirmDialog(request, func(id int) confirmation {
			q := confirmation{
				body:   func() confirmBody { return confirmBody{message: loc.SearchConfirmWith(2, 5, "dog")} },
				action: loc.CmdReplace(),
				accept: func() {
					if request.Peek() != 0 {
						t.Fatal("the callback ran before the request was cleared")
					}
					accepted = append(accepted, id)
				},
			}
			if id != 3 {
				q.disabled = checking.Get
			}
			return q
		})
	}, 820, 580)
	defer tt.Close()
	if panel, ok := tt.AccessByRole(ui.RoleAlertDialog, ""); !ok || panel.Bounds.W != 498 || panel.Bounds.H != 120 {
		t.Fatalf("unexpected single-line prompt size: %+v", panel.Bounds)
	}
	if b, ok := tt.AccessByRole(ui.RoleButton, loc.CmdReplace()); !ok || !b.Disabled {
		t.Fatal("preflight should disable replacement")
	}
	tt.Key(0, ui.KeyEnter)
	if request.Peek() != 1 {
		t.Fatal("Enter dismissed a pending request")
	}
	checking.Set(false)
	tt.Frame()
	if !tt.Focused(loc.CmdReplace()) {
		t.Fatal("ready action did not receive focus")
	}
	tt.Key(0, ui.KeyLeft)
	if !tt.Focused(loc.Cancel()) {
		t.Fatal("arrow key did not move focus to cancel")
	}
	tt.Key(0, ui.KeyEnter)
	if request.Peek() != 0 || len(accepted) != 0 {
		t.Fatal("Enter on Cancel ran the action")
	}
	checking.Set(true)
	request.Set(4)
	tt.Frame()
	tt.Key(0, ui.KeyTab)
	if !tt.Focused(loc.Cancel()) {
		t.Fatal("Tab did not skip the disabled action")
	}
	checking.Set(false)
	tt.Frame()
	if !tt.Focused(loc.Cancel()) {
		t.Fatal("preflight stole focus from Cancel")
	}
	tt.Key(0, ui.KeyEscape)
	if request.Peek() != 0 {
		t.Fatal("Escape did not cancel the replacement")
	}
	request.Set(2)
	tt.Frame()
	tt.Key(0, ui.KeyEnter)
	if request.Peek() != 0 || len(accepted) != 1 || accepted[0] != 2 {
		t.Fatalf("Enter did not confirm the current request: %v", accepted)
	}
	request.Set(3)
	tt.Frame()
	if !tt.Focused(loc.CmdReplace()) {
		t.Fatal("synchronous dialog should focus the primary action")
	}
	tt.Key(0, ui.KeyEnter)
	if request.Peek() != 0 || len(accepted) != 2 || accepted[1] != 3 {
		t.Fatal("Enter did not activate the focused primary button")
	}
}

func TestConfirmationCheckboxNavigation(t *testing.T) {
	open, skip := ui.NewSignal(true), ui.NewSignal(false)
	action := loc.FilesMoveToTrash(trashName())
	tt := ui.NewTester(func() {
		confirmDialog(open, func(bool) confirmation {
			return confirmation{
				body: func() confirmBody {
					return confirmBody{message: loc.FilesConfirmDelete("file.go"), detail: trashRecoveryDetail(1), dontAsk: skip}
				},
				action: action,
				accept: func() { t.Fatal("checkbox navigation confirmed deletion") },
			}
		})
	}, 800, 600)
	defer tt.Close()
	if panel, ok := tt.AccessByRole(ui.RoleAlertDialog, ""); !ok || panel.Bounds.W != 498 || panel.Bounds.H < 175 || panel.Bounds.H >= 176 {
		t.Fatalf("unexpected delete prompt size: %+v", panel.Bounds)
	}
	labels := []string{loc.DoNotAskAgain(), loc.Cancel(), action}
	if runtime.GOOS == "windows" {
		labels = []string{loc.Cancel(), loc.DoNotAskAgain(), action}
	}
	for _, key := range []ui.Key{ui.KeyTab, ui.KeyRight} {
		for _, label := range labels {
			tt.Key(0, key)
			if !tt.Focused(label) {
				t.Fatalf("key %v did not move focus to %q: %v", key, label, tt.AccessAll())
			}
			if label == loc.DoNotAskAgain() {
				was := skip.Peek()
				tt.Key(0, ui.KeySpace)
				if !open.Peek() || skip.Peek() == was {
					t.Fatal("Space did not toggle the checkbox")
				}
			}
		}
	}
}

// The browser rounds fractional line heights to 1/64 CSS px.
func dialogNear(got, want float32) bool {
	return math.Abs(float64(got-want)) < 0.05
}

func TestConfirmationContentGeometry(t *testing.T) {
	skip := ui.NewSignal(false)
	text := ui.NewSignal(confirmBody{message: loc.FilesConfirmDelete("pricing.md"), detail: trashRecoveryDetail(1), dontAsk: skip})
	open := ui.NewSignal(true)
	tt := ui.NewTester(func() {
		confirmDialog(open, func(bool) confirmation {
			return confirmation{body: text.Get, action: loc.FilesMoveToTrash(trashName())}
		})
	}, 1280, 800)
	defer tt.Close()
	check := func(role ui.AccessRole, label string, x, y float32) {
		t.Helper()
		panel, ok := tt.AccessByRole(ui.RoleAlertDialog, "")
		item, found := tt.AccessByRole(role, label)
		if !ok || !found || !dialogNear(item.Bounds.X-panel.Bounds.X, x) || !dialogNear(item.Bounds.Y-panel.Bounds.Y, y) {
			t.Fatalf("%q should start at (%g,%g) within %+v, got %+v", label, x, y, panel.Bounds, item.Bounds)
		}
	}
	check(ui.RoleButton, loc.CloseDialog(), 467, 9)
	check(ui.RoleText, text.Peek().message, 57, 34.9)
	check(ui.RoleText, text.Peek().detail, 57, 59)
	check(ui.RoleCheckBox, loc.DoNotAskAgain(), 57, 94)
	if runtime.GOOS == "darwin" {
		check(ui.RoleButton, loc.FilesMoveToTrash(trashName()), 395, 136.2)
	}
	// Remove the checkbox and check multi-line flow independently of font wrapping.
	for _, lines := range []int{2, 3} {
		text.Set(confirmBody{message: strings.Repeat("file.go\n", lines-1) + "file.go", detail: loc.FilesUnsavedLoss(), warning: true})
		tt.Frame()
		check(ui.RoleText, text.Peek().message, 57, 33)
		check(ui.RoleText, text.Peek().detail, 57, 33+float32(lines)*18.2+4)
		if _, ok := tt.AccessByRole(ui.RoleCheckBox, ""); ok {
			t.Fatal("obsolete checkbox after the prompt changed")
		}
	}
}

func TestConfirmationFooterCheckboxLayoutAndNavigation(t *testing.T) {
	open, skip := ui.NewSignal(true), ui.NewSignal(false)
	tt := ui.NewTester(func() {
		confirmDialog(open, func(bool) confirmation {
			return confirmation{
				body: func() confirmBody {
					return confirmBody{
						message: loc.GitSyncQuestion("origin/main"),
						detail:  loc.GitSyncMessage(),
						warning: true,
					}
				},
				action:      loc.GitOk(),
				accept:      func() { t.Fatal("checkbox navigation confirmed action") },
				footerCheck: skip,
				footerLabel: loc.DoNotRemindAgain(),
			}
		})
	}, 860, 560)
	defer tt.Close()

	panel, ok := tt.AccessByRole(ui.RoleAlertDialog, "")
	if !ok || panel.Bounds.W != 498 || panel.Bounds.H != 142 {
		t.Fatalf("unexpected footer checkbox dialog bounds: %+v", panel.Bounds)
	}
	chk, ok := tt.AccessByRole(ui.RoleCheckBox, loc.DoNotRemindAgain())
	if !ok || chk.Checked {
		t.Fatalf("missing unchecked footer checkbox: %+v %q", chk, tt.Texts())
	}
	cancelBtn, ok := tt.AccessByRole(ui.RoleButton, loc.Cancel())
	if !ok {
		t.Fatalf("missing cancel button: %q", tt.Texts())
	}
	okBtn, ok := tt.AccessByRole(ui.RoleButton, loc.GitOk())
	if !ok {
		t.Fatalf("missing ok button: %q", tt.Texts())
	}
	// Checkbox aligns on the left with the dialog icon inset (8 padding + 1 border + 12 row padding = 21),
	// stays to the left of the buttons, and vertically centers with the action buttons.
	if !dialogNear(chk.Bounds.X-panel.Bounds.X, 21) {
		t.Fatalf("footer checkbox left inset = %.2f, want 21 (panel=%+v chk=%+v)", chk.Bounds.X-panel.Bounds.X, panel.Bounds, chk.Bounds)
	}
	leftBtn := cancelBtn
	if okBtn.Bounds.X < leftBtn.Bounds.X {
		leftBtn = okBtn
	}
	if chk.Bounds.X+chk.Bounds.W >= leftBtn.Bounds.X {
		t.Fatalf("footer checkbox overlaps buttons: chk=%+v btn=%+v", chk.Bounds, leftBtn.Bounds)
	}
	chkMidY := chk.Bounds.Y + chk.Bounds.H/2
	btnMidY := okBtn.Bounds.Y + okBtn.Bounds.H/2
	if !dialogNear(chkMidY, btnMidY) {
		t.Fatalf("footer checkbox center Y = %.2f, button center Y = %.2f", chkMidY, btnMidY)
	}

	labels := []string{loc.DoNotRemindAgain(), loc.Cancel(), loc.GitOk()}
	if runtime.GOOS == "windows" {
		labels = []string{loc.Cancel(), loc.DoNotRemindAgain(), loc.GitOk()}
	}
	for _, key := range []ui.Key{ui.KeyTab, ui.KeyRight} {
		for _, label := range labels {
			tt.Key(0, key)
			if !tt.Focused(label) {
				t.Fatalf("key %v did not move focus to %q: %v", key, label, tt.AccessAll())
			}
			if label == loc.DoNotRemindAgain() {
				was := skip.Peek()
				tt.Key(0, ui.KeySpace)
				if !open.Peek() || skip.Peek() == was {
					t.Fatal("Space did not toggle the footer checkbox")
				}
			}
		}
	}
	if len(tt.Untracked()) != 0 || len(tt.StaticEffects()) != 0 {
		t.Fatalf("reactivity: %v %v", tt.Untracked(), tt.StaticEffects())
	}
}
