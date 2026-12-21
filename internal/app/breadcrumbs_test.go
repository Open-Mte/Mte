package app

import (
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"

	"mte/internal/loc"
)

func TestBreadcrumbFolderNavigation(t *testing.T) {
	root := t.TempDir()
	write(t, root, "root.go", "package root")
	write(t, root, "src/a.go", "package main")
	write(t, root, "src/nested/b.go", "package nested")
	write(t, root, "src/node_modules/c.go", "package hidden")
	a, tt := testApp(t, root)
	until(t, tt, func() bool { return tt.HasExactText("src") })
	click(t, tt, "src")
	d := openPreferenceFile(t, a, tt, "a.go")
	tt.Type("// keep\n")
	tt.Key(ui.Cmd, ui.KeyB)

	// Clicking the file crumb opens its parent directory as an inline tree
	// with the current file selected and without a ".." row.
	fileBtn, ok := tt.AccessByRole(ui.RoleButton, "a.go")
	if !ok {
		t.Fatal("file crumb not interactive")
	}
	tt.ClickAt(fileBtn.Bounds.Center())
	until(t, tt, func() bool {
		item, ok := tt.AccessByRole(ui.RoleTreeItem, "a.go")
		return ok && item.Selected
	})
	if tt.HasExactText("..") {
		t.Fatal("breadcrumb tree should not show .. navigation row")
	}
	if _, ok := tt.AccessByRole(ui.RoleTreeItem, "node_modules"); ok {
		t.Fatal("ignored folder shown in breadcrumb")
	}
	nestedRow, ok := tt.AccessByRole(ui.RoleTreeItem, "nested")
	if !ok || nestedRow.Level != 1 {
		t.Fatalf("expected nested folder at level 1, got %+v %v", nestedRow, ok)
	}
	// Clicking a folder expands it inline without replacing its siblings.
	tt.ClickAt(nestedRow.Bounds.Center())
	until(t, tt, func() bool {
		bRow, ok := tt.AccessByRole(ui.RoleTreeItem, "b.go")
		return ok && bRow.Level == 2
	})
	if _, ok := tt.AccessByRole(ui.RoleTreeItem, "a.go"); !ok {
		t.Fatal("expanding folder replaced sibling rows instead of expanding inline")
	}
	bRow, _ := tt.AccessByRole(ui.RoleTreeItem, "b.go")
	tt.ClickAt(bRow.Bounds.Center())
	until(t, tt, func() bool { return a.current().path == filepath.Join(root, "src", "nested", "b.go") })
	if !d.modified() || !a.current().edit.Focused() || !a.hidden.Peek() {
		t.Fatal("file navigation lost draft, focus, or sidebar state", tt.Texts())
	}

	// Clicking a folder crumb opens its parent directory with that folder selected.
	nestedCrumb, ok := tt.AccessByRole(ui.RoleButton, "nested")
	if !ok {
		t.Fatal("nested folder crumb not found")
	}
	tt.ClickAt(nestedCrumb.Bounds.Center())
	until(t, tt, func() bool {
		item, ok := tt.AccessByRole(ui.RoleTreeItem, "nested")
		return ok && item.Selected
	})
	if _, ok := tt.AccessByRole(ui.RoleTreeItem, "a.go"); !ok {
		t.Fatal("folder crumb did not list sibling entries in parent directory")
	}
	if tt.HasExactText("..") {
		t.Fatal("folder crumb picker should not show .. row")
	}
	// Right expands the selected folder inline; Escape restores editor focus.
	tt.Key(0, ui.KeyRight)
	until(t, tt, func() bool {
		bItem, ok := tt.AccessByRole(ui.RoleTreeItem, "b.go")
		return ok && bItem.Level == 2
	})
	tt.Key(0, ui.KeyEscape)
	if !a.current().edit.Focused() {
		t.Fatal("Escape did not restore editor focus")
	}

	// Clicking a top-level folder crumb lists workspace root siblings and supports keyboard activation.
	srcCrumb, ok := tt.AccessByRole(ui.RoleButton, "src")
	if !ok {
		t.Fatal("src folder crumb not found")
	}
	tt.ClickAt(srcCrumb.Bounds.Center())
	until(t, tt, func() bool {
		item, ok := tt.AccessByRole(ui.RoleTreeItem, "src")
		return ok && item.Selected
	})
	if _, ok := tt.AccessByRole(ui.RoleTreeItem, "root.go"); !ok {
		t.Fatal("top-level folder crumb did not list workspace root siblings")
	}
	tt.Key(0, ui.KeyDown)
	tt.Key(0, ui.KeyEnter)
	until(t, tt, func() bool { return a.current().path == filepath.Join(root, "root.go") })
	if !a.current().edit.Focused() {
		t.Fatal("keyboard open from breadcrumb did not focus editor")
	}
}

func TestBreadcrumbCurrentSymbolAndSplit(t *testing.T) {
	a, tt, d := openStatusFile(t, "service.go", "package main\ntype Service struct{}\nfunc (s Service) Start() {\n  return\n}\nfunc (s Service) Close() {}\nfunc Stop() {}")
	d.edit.GoTo(editor.Pos{Line: 3})
	tt.Frame()
	until(t, tt, func() bool { return tt.HasExactText("Start") })
	tt.Key(ui.Cmd, ui.KeyBackslash)
	right := a.current()
	right.edit.GoTo(editor.Pos{Line: 6})
	tt.Frame()
	until(t, tt, func() bool { return tt.HasExactText("Start") && tt.HasExactText("Stop") })

	// Clicking a nested symbol crumb opens the full file symbol tree with
	// ancestors expanded and the clicked symbol selected at its indented level.
	startCrumb, ok := tt.AccessByRole(ui.RoleButton, "Start")
	if !ok {
		t.Fatal("Start symbol crumb not found")
	}
	tt.ClickAt(startCrumb.Bounds.Center())
	until(t, tt, func() bool {
		item, ok := tt.AccessByRole(ui.RoleTreeItem, "Start")
		return ok && item.Selected && item.Level == 2
	})
	if service, ok := tt.AccessByRole(ui.RoleTreeItem, "Service"); !ok || service.Level != 1 {
		t.Fatalf("expected expanded ancestor Service at level 1, got %+v %v", service, ok)
	}
	if closeItem, ok := tt.AccessByRole(ui.RoleTreeItem, "Close"); !ok || closeItem.Level != 2 {
		t.Fatalf("nested symbol crumb did not list sibling method at level 2: %+v %v", closeItem, ok)
	}
	if stop, ok := tt.AccessByRole(ui.RoleTreeItem, "Stop"); !ok || stop.Level != 1 {
		t.Fatalf("nested symbol crumb should keep full top-level hierarchy visible: %+v %v", stop, ok)
	}
	tt.Key(0, ui.KeyEnter)
	if a.current() != d || !d.edit.Focused() || d.edit.CursorPos() != (editor.Pos{Line: 2, Col: len("func (s Service) ")}) || right.edit.CursorPos().Line != 6 {
		t.Fatal("activated symbol changed wrong split", tt.Texts())
	}

	// Clicking a top-level container crumb opens top-level symbols with it selected and expandable inline.
	serviceCrumb, ok := tt.AccessByRole(ui.RoleButton, "Service")
	if !ok {
		t.Fatal("Service symbol crumb not found")
	}
	tt.ClickAt(serviceCrumb.Bounds.Center())
	until(t, tt, func() bool {
		item, ok := tt.AccessByRole(ui.RoleTreeItem, "Service")
		return ok && item.Selected
	})
	if _, ok := tt.AccessByRole(ui.RoleTreeItem, "Stop"); !ok {
		t.Fatal("top-level symbol crumb did not list sibling top-level symbols")
	}
	tt.Key(0, ui.KeyRight)
	until(t, tt, func() bool {
		item, ok := tt.AccessByRole(ui.RoleTreeItem, "Start")
		return ok && item.Level == 2
	})
	serviceRow, _ := tt.AccessByRole(ui.RoleTreeItem, "Service")
	tt.ClickAt(serviceRow.Bounds.Center())
	if d.edit.CursorPos() != (editor.Pos{Line: 1, Col: 5}) || d.modified() || !d.edit.Focused() {
		t.Fatal("container crumb did not navigate", tt.Texts())
	}

	// Escape closes the symbol picker and restores editor focus.
	serviceCrumb, ok = tt.AccessByRole(ui.RoleButton, "Service")
	if !ok {
		t.Fatal("Service symbol crumb disappeared")
	}
	tt.ClickAt(serviceCrumb.Bounds.Center())
	until(t, tt, func() bool {
		item, ok := tt.AccessByRole(ui.RoleTreeItem, "Service")
		return ok && item.Selected
	})
	tt.Key(0, ui.KeyEscape)
	if !d.edit.Focused() {
		t.Fatal("Escape from symbol breadcrumb did not restore editor focus")
	}

	click(t, tt, loc.FileOutline())
	if d.outline.readers != 3 || right.outline.data != d.outline.data {
		t.Fatal("split panes and sidebar do not share extraction")
	}
}

func TestBreadcrumbNestedSymbolHierarchy(t *testing.T) {
	source := `const privateOptions = { cache: 'no-store' as const }
export const h5Api = {
  async getWechatConfig() {
    const result = {
      appid: 'a',
      agentid: 'b',
    }
    return result
  },
  exchangeWechatCode() {},
}
`
	_, tt, d := openStatusFile(t, "index.ts", source)
	d.edit.GoTo(editor.Pos{Line: 3})
	tt.Frame()
	until(t, tt, func() bool {
		_, a := tt.AccessByRole(ui.RoleButton, "h5Api")
		_, b := tt.AccessByRole(ui.RoleButton, "getWechatConfig")
		_, c := tt.AccessByRole(ui.RoleButton, "result")
		return a && b && c
	})
	resultCrumb, _ := tt.AccessByRole(ui.RoleButton, "result")
	tt.ClickAt(resultCrumb.Bounds.Center())
	until(t, tt, func() bool {
		item, ok := tt.AccessByRole(ui.RoleTreeItem, "result")
		return ok && item.Selected && item.Level == 3
	})
	if opts, ok := tt.AccessByRole(ui.RoleTreeItem, "privateOptions"); !ok || opts.Level != 1 {
		t.Fatalf("expected top-level privateOptions at level 1, got %+v %v", opts, ok)
	}
	if api, ok := tt.AccessByRole(ui.RoleTreeItem, "h5Api"); !ok || api.Level != 1 {
		t.Fatalf("expected expanded h5Api at level 1, got %+v %v", api, ok)
	}
	if fn, ok := tt.AccessByRole(ui.RoleTreeItem, "getWechatConfig"); !ok || fn.Level != 2 {
		t.Fatalf("expected expanded getWechatConfig at level 2, got %+v %v", fn, ok)
	}
	if ex, ok := tt.AccessByRole(ui.RoleTreeItem, "exchangeWechatCode"); !ok || ex.Level != 2 {
		t.Fatalf("expected sibling exchangeWechatCode at level 2, got %+v %v", ex, ok)
	}
	// Selected node starts collapsed and expands its properties inline with Right.
	if _, ok := tt.AccessByRole(ui.RoleTreeItem, "appid"); ok {
		t.Fatal("selected symbol should start collapsed")
	}
	tt.Key(0, ui.KeyRight)
	until(t, tt, func() bool {
		item, ok := tt.AccessByRole(ui.RoleTreeItem, "appid")
		return ok && item.Level == 4
	})
	tt.Key(0, ui.KeyEscape)
	if !d.edit.Focused() {
		t.Fatal("Escape did not restore editor focus")
	}
}
