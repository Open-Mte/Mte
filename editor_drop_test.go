package main

import (
	"testing"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func TestEditorDropAt(t *testing.T) {
	body := ui.Rect{X: 220, Y: 60, W: 600, H: 400}
	docs := []*document{{}, {}}
	other := &document{}
	for _, tc := range []struct {
		x, y float32 // Relative to the target group.
		want editorDrop
	}{
		{-1, 200, dropNone},
		{60, 200, dropLeft},
		{540, 200, dropRight},
		{300, 40, dropTop},
		{300, 360, dropBottom},
		{199, 10, dropLeft},
		{401, 390, dropRight},
		{200, 10, dropTop},
		{400, 390, dropBottom},
		{61, 41, dropCenter},
		{539, 359, dropCenter},
	} {
		at := ui.Point{X: body.X + tc.x, Y: body.Y + tc.y}
		if got := editorDropAt(body, at, docs, other, false); got != tc.want {
			t.Errorf("drop at %v: got %v, want %v", at, got, tc.want)
		}
		if got := editorDropAt(body, at, docs[:1], docs[0], false); got != dropNone {
			t.Errorf("only tab at %v: got %v", at, got)
		}
		want := tc.want
		if want == dropCenter {
			want = dropNone
		}
		if got := editorDropAt(body, at, docs[:1], docs[0], true); got != want {
			t.Errorf("copy only tab at %v: got %v, want %v", at, got, want)
		}
	}
	if editorDropAt(body, body.Center(), docs, docs[0], false) != dropNone ||
		editorDropAt(body, ui.Point{X: body.X + 1, Y: body.Center().Y}, docs, docs[0], false) != dropLeft {
		t.Fatal("a tab can split its own group but cannot merge into itself")
	}
}

func TestTabDropAt(t *testing.T) {
	docs := []*document{{}, {}, {}}
	tabs := make(map[*document]ui.Element)
	tt := ui.NewTester(func() {
		ui.Row().Style(s.PaddingLeft(20)).Children(func() {
			for i, width := range []int{100, 60, 80} {
				tabs[docs[i]] = ui.Box().Style(s.Width(width), s.Height(36))
			}
		})
	}, 320, 100)
	defer tt.Close()
	other := &document{}
	for _, tc := range []struct {
		x      float32
		d      *document
		before int
		edge   float32
	}{
		{69, docs[1], 0, 20},
		{70, other, 1, 120},
		{150, other, 2, 180},
		{300, docs[1], 3, 260},
		{130, docs[1], -1, 0},
		{170, docs[1], -1, 0},
	} {
		before, edge := tabDropAt(tc.x, docs, tabs, tc.d)
		if before != tc.before || edge != tc.edge {
			t.Errorf("x=%v: slot %d at %v, want %d at %v", tc.x, before, edge, tc.before, tc.edge)
		}
	}
}

func TestEditorDropFeedback(t *testing.T) {
	a := new(app)
	d := &document{}
	g := newEditorGroup([]*document{{}})
	tt := ui.NewTester(func() {
		ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Background(canvas)).Children(func() {
			ui.Box().Style(s.Width(60), s.Height(30)).Drag(d)
			body := ui.Box().Style(fill)
			a.editorDropTarget(body, g)
		})
	}, 400, 230)
	defer tt.Close()
	plain := tt.Image().RGBAAt(100, 180)
	check := func(left, right bool) {
		t.Helper()
		img := tt.Image()
		if (img.RGBAAt(100, 180) != plain) != left || (img.RGBAAt(300, 180) != plain) != right {
			t.Fatalf("unexpected drop feedback, want left=%t right=%t", left, right)
		}
	}
	tt.PressButton(ui.Point{X: 30, Y: 15}, 0, 1)
	tt.MoveTo(ui.Point{X: 390, Y: 130})
	check(false, true)
	tt.MoveTo(ui.Point{X: 200, Y: 130})
	check(true, true)
	tt.Key(0, ui.KeyEscape)
	check(false, false)

	// A single tab can split its group only as a copy. The feedback must
	// follow the modifier even if the pointer never moves again.
	g.tabs.Set([]*document{d})
	tt.PressButton(ui.Point{X: 30, Y: 15}, 0, 1)
	tt.MoveTo(ui.Point{X: 390, Y: 130})
	check(false, false)
	tt.HoldModifiers(testCopyModifier())
	check(false, true)
	img := tt.Image()
	if img.RGBAAt(300, 130) == img.RGBAAt(304, 134) {
		t.Fatal("missing copy indicator")
	}
	tt.HoldModifiers(0)
	check(false, false)
	tt.Key(0, ui.KeyEscape)
}
