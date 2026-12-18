package main

import (
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"

	"mte/internal/loc"
)

func TestSameNameAtCaret(t *testing.T) {
	st := &editor.State{Buffer: editor.NewBuffer("🌱 $标签_2   123\nTitle with spaces")}
	st.Buffer.SetLanguage(editor.LanguageNamed("ts"))
	for _, offset := range []int{len("🌱 "), len("🌱 $标"), len("🌱 $标签_2")} {
		if name := symbolNameAt(st, offset); name != "$标签_2" {
			t.Fatalf("symbol at byte %d = %q", offset, name)
		}
	}
	for _, offset := range []int{0, len("🌱 $标签_2 "), len("🌱 $标签_2   123")} {
		if name := symbolNameAt(st, offset); name != "" {
			t.Fatalf("unexpected symbol at byte %d = %q", offset, name)
		}
	}
	st.Select(st.Buffer.Len(), st.Buffer.Offset(editor.Pos{Line: 1}))
	if name := symbolNameAt(st, st.Cursor()); name != "Title with spaces" {
		t.Fatalf("reversed selection = %q", name)
	}
	st.Select(0, st.Buffer.Len())
	if name := symbolNameAt(st, st.Cursor()); name != "" {
		t.Fatalf("multi-line selection = %q", name)
	}
}

func TestSameNameWorkspace(t *testing.T) {
	root := t.TempDir()
	write(t, root, "caller.txt", "x.Start标签()")
	write(t, root, "api/service.go", "package api\nfunc Start标签() {}\nfunc start标签() {}\nfunc Start标签Next() {}\n")
	write(t, root, "node_modules/ignore.ts", "function Start标签() {}")
	const disk = "package main\nfunc Old() {}\n"
	const prefix = "func /*名称🌱*/ "
	write(t, root, "draft.go", disk)
	a, tt := testApp(t, root)
	draft := openPreferenceFile(t, a, tt, "draft.go")
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("package main\n" + prefix + "Start标签() {}\n")
	caller := openPreferenceFile(t, a, tt, "caller.txt")
	at := len("x.Start标签")
	caller.edit.Select(at, at)
	tt.Key(0, ui.KeyF12)
	until(t, tt, func() bool { return tt.HasExactText(loc.QuickResultCount(2)) })
	if tt.TextInputState().Text != "#=Start标签" || !tt.HasExactText("api/service.go") || a.current() != caller {
		t.Fatal("expected exact declarations only", tt.Texts())
	}
	tt.Key(0, ui.KeyDown)
	tt.Key(0, ui.KeyEnter)
	until(t, tt, func() bool { return !a.quick.open.Peek() })
	if a.current() != draft || !draft.modified() || draft.edit.CursorPos() != (editor.Pos{Line: 1, Col: len(prefix)}) {
		t.Fatal("expected the unsaved declaration", tt.Texts())
	}
	checkBytes(t, draft, disk)
}

func TestSameNameClickAndCancel(t *testing.T) {
	a, tt, d := openStatusFile(t, "app.go", "package main\nfunc Start() {}\nfunc Started() {}\n")
	start := strings.Index(d.edit.Buffer.String(), "Start")
	d.edit.Select(start, start+len("Start"))
	tt.Key(0, ui.KeyF12)
	tt.Key(0, ui.KeyEnter)
	tt.Key(0, ui.KeyEscape)
	tt.Advance(time.Second)
	if a.quick.open.Peek() || a.loading.Peek() || d.edit.SelectedText() != "Start" {
		t.Fatal("closed lookup accepted a stale result", tt.Texts())
	}
	r, ok := d.edit.Rect(strings.Index(d.edit.Buffer.String(), "Started") + 2)
	if !ok {
		t.Fatal("expected visible declaration")
	}
	bounds := a.activeEditor().Bounds()
	point := ui.Point{X: bounds.X + r.Center().X, Y: bounds.Y + r.Center().Y}
	tt.Press(point, ui.Cmd)
	tt.Release(point)
	tt.HoldModifiers(0)
	until(t, tt, func() bool { return tt.HasExactText(loc.QuickResultCount(1)) })
	if tt.TextInputState().Text != "#=Started" {
		t.Fatal("modifier-click ignored the clicked name", tt.Texts())
	}
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("#=start")
	until(t, tt, func() bool { return tt.HasExactText(loc.QuickNoSymbols()) })
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("#sTrT")
	until(t, tt, func() bool { return tt.HasExactText(loc.QuickResultCount(2)) })
	tt.Key(0, ui.KeyEscape)
	if d.modified() || a.quick.open.Peek() || !d.edit.Focused() {
		t.Fatalf("cancel after fuzzy search: modified=%v, open=%v, focused=%v, UI=%q", d.modified(), a.quick.open.Peek(), d.edit.Focused(), tt.Texts())
	}
}

func TestSameNameWithoutWorkspace(t *testing.T) {
	a, tt := testApp(t, "")
	tt.Key(ui.Cmd, ui.KeyN)
	d := a.current()
	click(t, tt, "纯文本")
	tt.Type("Python")
	tt.Key(0, ui.KeyEnter)
	tt.Type("def load(): pass\ndef LoadAll(): pass\ndef Load(): pass\nLoad()")
	d.edit.Select(d.edit.Buffer.Offset(editor.Pos{Line: 3}), d.edit.Buffer.Len()-2)
	tt.Key(0, ui.KeyF12)
	if tt.TextInputState().Text != "@=Load" {
		t.Fatal(tt.Texts())
	}
	tt.Key(0, ui.KeyEnter)
	until(t, tt, func() bool { return !a.quick.open.Peek() })
	if a.current() != d || d.edit.CursorPos() != (editor.Pos{Line: 2, Col: 4}) || !d.modified() {
		t.Fatal("expected an exact local declaration", tt.Texts())
	}
}
