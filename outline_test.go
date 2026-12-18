package main

import (
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"

	"mte/internal/loc"
)

func TestOutlineFilterJumpAndFollow(t *testing.T) {
	_, tt, d := openStatusFile(t, "service.go", "package main\ntype 服务 struct{ Port int }\nfunc (s *服务) Start() {\n}\nfunc Stop() {}\n")
	tt.Type("// draft\n")
	click(t, tt, loc.FileOutline())
	until(t, tt, func() bool { return tt.HasExactText("Start") })
	start, ok := tt.AccessByRole(ui.RoleTreeItem, "Start")
	if !ok || start.Level != 2 || start.Offscreen {
		t.Fatalf("method missing under receiver: %+v, %q", start, tt.Texts())
	}
	tt.ClickAt(start.Bounds.Center())
	if d.edit.CursorPos() != (editor.Pos{Line: 3, Col: len("func (s *服务) ")}) || !d.edit.Focused() {
		t.Fatal("outline did not focus the live Unicode declaration", tt.Texts())
	}
	d.edit.GoTo(editor.Pos{Line: 5})
	tt.Frame()
	if stop, ok := tt.AccessByRole(ui.RoleTreeItem, "Stop"); !ok || !stop.Selected {
		t.Fatalf("outline did not follow cursor: %+v", stop)
	}
	click(t, tt, loc.QuickSearchSymbols())
	tt.Type("stAr")
	if _, ok := tt.AccessByRole(ui.RoleTreeItem, "Stop"); ok {
		t.Fatal("nonmatching method still present in outline", tt.Texts())
	}
	if start, ok := tt.AccessByRole(ui.RoleTreeItem, "Start"); !ok || start.Level != 2 {
		t.Fatal("filter lost method or parent", tt.Texts())
	}
	tt.Key(0, ui.KeyEnter)
	if d.edit.CursorPos().Line != 3 || !d.edit.Focused() {
		t.Fatal("filter Enter missing or focused wrong symbol")
	}
	click(t, tt, loc.QuickSearchSymbols())
	tt.Key(0, ui.KeyEscape)
	if _, ok := tt.AccessByRole(ui.RoleTreeItem, "Port"); !ok {
		t.Fatal("Escape did not reset outline")
	}
	click(t, tt, loc.FileOutline())
	if _, ok := tt.AccessByRole(ui.RoleTreeItem, "Port"); ok || d.outline.readers != 1 {
		t.Fatal("folding did not release the outline view")
	}
	tt.Key(ui.Cmd, ui.KeyZ)
	if d.modified() {
		t.Fatal("navigation altered undo")
	}
}

func TestOutlineBoundedAndOptional(t *testing.T) {
	a, tt, d := openStatusFile(t, "huge.go", "package main\nfunc Demo() {}\n"+strings.Repeat("\n", outlineMaxLines))
	if d.outline.data == nil || !d.outline.data.Peek().tooLarge {
		t.Fatal("large document reached automatic symbol extraction")
	}
	click(t, tt, loc.FileOutline())
	if !tt.HasText(loc.OutlineTooLarge()) {
		t.Fatal("large document limit missing from outline", tt.Texts())
	}
	a.changePreference(workspaceScope, breadcrumbsEnabled, "false")
	tt.Frame()
	if _, ok := tt.AccessByRole(ui.RoleNavigation, loc.Breadcrumbs()); ok || d.outline.readers != 1 {
		t.Fatal("breadcrumbs and outline are not independent")
	}
	a.changePreference(workspaceScope, outlineEnabled, "false")
	tt.Frame()
	if tt.HasExactText(loc.FileOutline()) || d.outline.readers != 0 || d.outline.data != nil {
		t.Fatal("disabled navigation retained a symbol watcher")
	}
}

func TestOutlineKeepsRowsDuringTyping(t *testing.T) {
	a, tt, d := openStatusFile(t, "app.go", "package main\nfunc Start() {}\n")
	click(t, tt, loc.FileOutline())
	until(t, tt, func() bool { return tt.HasExactText("Start") })
	index := d.outline.data.Peek()
	d.edit.Select(0, 0)
	tt.Type("// draft\n")
	if d.outline.data.Peek() != index || !tt.HasExactText("Start") {
		t.Fatal("typing cleared the tree before the new snapshot was ready")
	}
	a.jumpToSymbol(d, index.rows[0])
	if d.edit.Cursor() != len("// draft\n") {
		t.Fatal("navigated to a stale declaration")
	}
	until(t, tt, func() bool { return d.outline.published.version == d.buffer.Version() })
	a.jumpToSymbol(d, d.outline.data.Peek().rows[0])
	if d.edit.CursorPos() != (editor.Pos{Line: 2, Col: 5}) {
		t.Fatal(d.edit.CursorPos())
	}
}
