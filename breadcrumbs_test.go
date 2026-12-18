package main

import (
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"

	"mte/internal/loc"
)

func TestBreadcrumbFolderNavigation(t *testing.T) {
	root := t.TempDir()
	write(t, root, "src/a.go", "package main")
	write(t, root, "src/nested/b.go", "package nested")
	write(t, root, "src/node_modules/c.go", "package hidden")
	a, tt := testApp(t, root)
	until(t, tt, func() bool { return tt.HasExactText("src") })
	click(t, tt, "src")
	d := openPreferenceFile(t, a, tt, "a.go")
	tt.Type("// keep\n")
	tt.Key(ui.Cmd, ui.KeyB)
	click(t, tt, "src")
	until(t, tt, func() bool { return tt.HasExactText("nested") })
	if tt.HasExactText("node_modules") {
		t.Fatal("ignored folder shown in breadcrumb")
	}
	click(t, tt, "nested")
	until(t, tt, func() bool { return tt.HasExactText("b.go") })
	click(t, tt, "b.go")
	until(t, tt, func() bool { return a.current().path == filepath.Join(root, "src", "nested", "b.go") })
	if !d.modified() || !a.current().edit.Focused() || !a.hidden.Peek() {
		t.Fatal("file navigation lost draft, focus, or sidebar state", tt.Texts())
	}
	if file, ok := tt.AccessByRole(ui.RoleButton, "b.go"); ok {
		tt.ClickAt(file.Bounds.Center())
	} else {
		t.Fatal("file crumb not interactive")
	}
	until(t, tt, func() bool { return tt.HasExactText("..") })
	tt.Key(0, ui.KeyEscape)
	if !a.current().edit.Focused() {
		t.Fatal("Escape did not restore editor focus")
	}
}

func TestBreadcrumbCurrentSymbolAndSplit(t *testing.T) {
	a, tt, d := openStatusFile(t, "service.go", "package main\ntype Service struct{}\nfunc (s Service) Start() {\n  return\n}\nfunc Stop() {}")
	d.edit.GoTo(editor.Pos{Line: 3})
	tt.Frame()
	until(t, tt, func() bool { return tt.HasExactText("Start") })
	tt.Key(ui.Cmd, ui.KeyBackslash)
	right := a.current()
	right.edit.GoTo(editor.Pos{Line: 5})
	tt.Frame()
	until(t, tt, func() bool { return tt.HasExactText("Start") && tt.HasExactText("Stop") })
	click(t, tt, "Start")
	if a.current() != d || !d.edit.Focused() || d.edit.CursorPos() != (editor.Pos{Line: 2, Col: len("func (s Service) ")}) || right.edit.CursorPos().Line != 5 {
		t.Fatal("clicked symbol changed wrong split", tt.Texts())
	}
	click(t, tt, "Service")
	if d.edit.CursorPos() != (editor.Pos{Line: 1, Col: 5}) || d.modified() {
		t.Fatal("container crumb did not navigate", tt.Texts())
	}
	click(t, tt, loc.FileOutline())
	if d.outline.readers != 3 || right.outline.data != d.outline.data {
		t.Fatal("split panes and sidebar do not share extraction")
	}
}
