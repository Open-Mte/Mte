package app

import (
	"slices"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"

	"mte/internal/loc"
	"mte/internal/settings"
)

func chooseOutlineAction(t *testing.T, tt *ui.Tester, label string) {
	t.Helper()
	click(t, tt, loc.OutlineMoreActions())
	if err := tt.ChooseMenuItem(label); err != nil {
		t.Fatal(err)
	}
}

func outlineItemOrder(tt *ui.Tester, names ...string) []string {
	type entry struct {
		name string
		y    float32
	}
	var found []entry
	for _, name := range names {
		if item, ok := tt.AccessByRole(ui.RoleTreeItem, name); ok {
			found = append(found, entry{name: name, y: item.Bounds.Y})
		}
	}
	slices.SortFunc(found, func(a, b entry) int {
		if a.y < b.y {
			return -1
		}
		if a.y > b.y {
			return 1
		}
		return 0
	})
	out := make([]string, len(found))
	for i, e := range found {
		out[i] = e.name
	}
	return out
}

func TestOutlineFilterJumpAndFollow(t *testing.T) {
	_, tt, d := openStatusFile(t, "service.go", "package main\ntype 服务 struct{ Port int }\nfunc (s *服务) Start() {\n}\nfunc Stop() {}\n")
	tt.Type("// draft\n")
	click(t, tt, loc.FileOutline())
	until(t, tt, func() bool { return tt.HasExactText("Start") })
	if _, ok := tt.Find(loc.QuickSearchSymbols()); ok {
		t.Fatal("outline filter input should stay hidden until typing or find")
	}
	start, ok := tt.AccessByRole(ui.RoleTreeItem, "Start")
	if !ok || start.Level != 2 || start.Offscreen {
		t.Fatalf("method missing under receiver: %+v, %q", start, tt.Texts())
	}
	tt.ClickAt(start.Bounds.Center())
	if d.edit.CursorPos() != (editor.Pos{Line: 3, Col: len("func (s *服务) ")}) {
		t.Fatalf("outline did not reveal the live Unicode declaration: %+v", d.edit.CursorPos())
	}
	if d.edit.Focused() {
		t.Fatal("single click in outline should keep focus in outline tree")
	}
	tt.Key(0, ui.KeyEnter)
	if !d.edit.Focused() {
		t.Fatal("Enter in outline did not focus editor")
	}
	d.edit.GoTo(editor.Pos{Line: 5})
	tt.Frame()
	if stop, ok := tt.AccessByRole(ui.RoleTreeItem, "Stop"); !ok || !stop.Selected {
		t.Fatalf("outline did not follow cursor: %+v", stop)
	}
	// Focus outline tree and start typing to trigger Filter on Type.
	stop, _ := tt.AccessByRole(ui.RoleTreeItem, "Stop")
	tt.ClickAt(stop.Bounds.Center())
	tt.Key(0, ui.KeyS)
	tt.Type("tAr")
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
	if _, ok := tt.Find(loc.QuickSearchSymbols()); ok {
		t.Fatal("Escape did not dismiss outline filter input")
	}
	tt.Key(0, ui.KeyEscape)
	if !d.edit.Focused() {
		t.Fatal("second Escape did not return focus to editor")
	}
	click(t, tt, loc.FileOutline())
	if _, ok := tt.AccessByRole(ui.RoleTreeItem, "Port"); ok || d.outline.readers != 1 {
		t.Fatal("folding did not release the outline view")
	}
	tt.Key(ui.Cmd, ui.KeyZ)
	if d.modified() {
		t.Fatal("navigation altered undo")
	}
	if issues := tt.Untracked(); len(issues) > 0 {
		t.Fatal("untracked signal reads:", issues)
	}
	if issues := tt.StaticEffects(); len(issues) > 0 {
		t.Fatal("static effects:", issues)
	}
}

func TestOutlineCollapseAllAndFollowCursor(t *testing.T) {
	_, tt, d := openStatusFile(t, "service.go", "package main\ntype 服务 struct{\n\tPort int\n}\nfunc (s *服务) Start() {}\nfunc Stop() {}\n")
	click(t, tt, loc.FileOutline())
	until(t, tt, func() bool { return tt.HasExactText("Start") })

	d.edit.GoTo(editor.Pos{Line: 4})
	tt.Frame()
	if start, ok := tt.AccessByRole(ui.RoleTreeItem, "Start"); !ok || !start.Selected {
		t.Fatalf("expected Start selected before collapse: %+v", start)
	}

	click(t, tt, loc.OutlineCollapseAll())
	if _, ok := tt.AccessByRole(ui.RoleTreeItem, "Start"); ok {
		t.Fatal("collapse all did not collapse child symbols")
	}
	if svc, ok := tt.AccessByRole(ui.RoleTreeItem, "服务"); !ok || !svc.Selected {
		t.Fatalf("collapse all should lift selection to collapsed root: %+v", svc)
	}

	// Moving cursor to another symbol re-expands when Follow Cursor is enabled.
	d.edit.GoTo(editor.Pos{Line: 2})
	tt.Frame()
	if port, ok := tt.AccessByRole(ui.RoleTreeItem, "Port"); !ok || !port.Selected {
		t.Fatalf("follow cursor did not re-expand for Port: %+v", port)
	}

	// Disable Follow Cursor via More Actions menu.
	chooseOutlineAction(t, tt, loc.OutlineFollowCursor())
	d.edit.GoTo(editor.Pos{Line: 5})
	tt.Frame()
	if port, ok := tt.AccessByRole(ui.RoleTreeItem, "Port"); !ok || !port.Selected {
		t.Fatalf("outline followed cursor while disabled: %+v", port)
	}

	// Collapse all and move cursor into Start: stays collapsed while Follow Cursor is off.
	click(t, tt, loc.OutlineCollapseAll())
	d.edit.GoTo(editor.Pos{Line: 4})
	tt.Frame()
	if _, ok := tt.AccessByRole(ui.RoleTreeItem, "Start"); ok {
		t.Fatal("outline expanded while follow cursor was disabled")
	}

	// Re-enable Follow Cursor: immediately syncs to Start.
	chooseOutlineAction(t, tt, loc.OutlineFollowCursor())
	if start, ok := tt.AccessByRole(ui.RoleTreeItem, "Start"); !ok || !start.Selected {
		t.Fatalf("re-enabling follow cursor did not sync to Start: %+v", start)
	}
	if issues := tt.Untracked(); len(issues) > 0 {
		t.Fatal("untracked signal reads:", issues)
	}
	if issues := tt.StaticEffects(); len(issues) > 0 {
		t.Fatal("static effects:", issues)
	}
}

func TestOutlineFilterOnTypeToggle(t *testing.T) {
	src := "package main\nfunc alpha() {}\nfunc beta() {}\ntype Box struct{\n\tbetaField int\n}\nfunc gamma() {}\n"
	_, tt, d := openStatusFile(t, "filter.go", src)
	click(t, tt, loc.FileOutline())
	until(t, tt, func() bool { return tt.HasExactText("betaField") })

	// Turn Filter on Type off (highlight mode).
	chooseOutlineAction(t, tt, loc.OutlineFilterOnType())

	alpha, ok := tt.AccessByRole(ui.RoleTreeItem, "alpha")
	if !ok {
		t.Fatal("alpha missing")
	}
	tt.ClickAt(alpha.Bounds.Center())
	tt.Key(0, ui.KeyB)
	tt.Type("eta")

	// All rows remain visible in highlight mode, and badge tracks matches.
	if _, ok := tt.AccessByRole(ui.RoleTreeItem, "alpha"); !ok {
		t.Fatal("highlight mode should keep non-matching symbols visible")
	}
	if _, ok := tt.AccessByRole(ui.RoleTreeItem, "gamma"); !ok {
		t.Fatal("highlight mode should keep gamma visible")
	}
	if !tt.HasExactText("1/2") {
		t.Fatalf("expected 1/2 match badge: %q", tt.Texts())
	}
	if beta, ok := tt.AccessByRole(ui.RoleTreeItem, "beta"); !ok || !beta.Selected {
		t.Fatalf("expected first match beta selected: %+v", beta)
	}

	// Step to next match with Down arrow and jump with Enter.
	tt.Key(0, ui.KeyDown)
	if !tt.HasExactText("2/2") {
		t.Fatalf("expected 2/2 match badge after Down: %q", tt.Texts())
	}
	if field, ok := tt.AccessByRole(ui.RoleTreeItem, "betaField"); !ok || !field.Selected {
		t.Fatalf("expected betaField selected after Down: %+v", field)
	}
	tt.Key(0, ui.KeyEnter)
	if d.edit.CursorPos().Line != 4 || !d.edit.Focused() {
		t.Fatalf("Enter did not jump to betaField: pos=%+v focused=%v", d.edit.CursorPos(), d.edit.Focused())
	}

	// Toggle Filter on Type back on from the filter bar button: non-matches hide immediately.
	click(t, tt, loc.OutlineFilterOnType())
	if _, ok := tt.AccessByRole(ui.RoleTreeItem, "alpha"); ok {
		t.Fatal("toggling filter-on-type on did not hide non-matching symbols")
	}
	if field, ok := tt.AccessByRole(ui.RoleTreeItem, "betaField"); !ok || !field.Selected {
		t.Fatalf("toggling filter-on-type should preserve selected match: %+v", field)
	}

	click(t, tt, loc.Close())
	if _, ok := tt.Find(loc.QuickSearchSymbols()); ok {
		t.Fatal("close button did not dismiss filter bar")
	}
	if _, ok := tt.AccessByRole(ui.RoleTreeItem, "gamma"); !ok {
		t.Fatal("closing filter bar did not restore all symbols")
	}
}

func TestOutlineSortModesAndPersistence(t *testing.T) {
	root := t.TempDir()
	store := settings.Store{Dir: t.TempDir()}
	src := strings.Join([]string{
		"package main",
		"const Zebra = 1",
		"func delta() {}",
		"type Beta struct {",
		"\tzField int",
		"\taField int",
		"}",
		"func (b *Beta) yMethod() {}",
		"func (b *Beta) aMethod() {}",
		"var alpha = 2",
	}, "\n") + "\n"
	write(t, root, "sort.go", src)
	a, tt, _ := preferenceApp(t, root, store)
	openPreferenceFile(t, a, tt, "sort.go")
	click(t, tt, loc.FileOutline())
	until(t, tt, func() bool { return tt.HasExactText("aMethod") })

	// Default sort: Position.
	gotPos := outlineItemOrder(tt, "Zebra", "delta", "Beta", "alpha")
	if !slices.Equal(gotPos, []string{"Zebra", "delta", "Beta", "alpha"}) {
		t.Fatalf("position root order = %v", gotPos)
	}
	gotKidsPos := outlineItemOrder(tt, "zField", "aField", "yMethod", "aMethod")
	if !slices.Equal(gotKidsPos, []string{"zField", "aField", "yMethod", "aMethod"}) {
		t.Fatalf("position child order = %v", gotKidsPos)
	}

	// Sort By: Name.
	chooseOutlineAction(t, tt, loc.OutlineSortByName())
	gotName := outlineItemOrder(tt, "Zebra", "delta", "Beta", "alpha")
	if !slices.Equal(gotName, []string{"alpha", "Beta", "delta", "Zebra"}) {
		t.Fatalf("name root order = %v", gotName)
	}
	gotKidsName := outlineItemOrder(tt, "zField", "aField", "yMethod", "aMethod")
	if !slices.Equal(gotKidsName, []string{"aField", "aMethod", "yMethod", "zField"}) {
		t.Fatalf("name child order = %v", gotKidsName)
	}

	// Collapse All, then switch to Category: Beta must remain collapsed.
	click(t, tt, loc.OutlineCollapseAll())
	chooseOutlineAction(t, tt, loc.OutlineSortByCategory())
	if _, ok := tt.AccessByRole(ui.RoleTreeItem, "aMethod"); ok {
		t.Fatal("changing sort order should preserve collapsed nodes")
	}
	gotCat := outlineItemOrder(tt, "Zebra", "delta", "Beta", "alpha")
	if !slices.Equal(gotCat, []string{"Beta", "delta", "Zebra", "alpha"}) {
		t.Fatalf("category root order = %v", gotCat)
	}

	// Expand Beta with Right arrow and verify children category order (methods before fields).
	beta, _ := tt.AccessByRole(ui.RoleTreeItem, "Beta")
	tt.ClickAt(beta.Bounds.Center())
	tt.Key(0, ui.KeyRight)
	gotKidsCat := outlineItemOrder(tt, "zField", "aField", "yMethod", "aMethod")
	if !slices.Equal(gotKidsCat, []string{"aMethod", "yMethod", "aField", "zField"}) {
		t.Fatalf("category child order = %v", gotKidsCat)
	}

	// Toggle follow cursor & filter on type and verify persistence across restart.
	chooseOutlineAction(t, tt, loc.OutlineFollowCursor())
	chooseOutlineAction(t, tt, loc.OutlineFilterOnType())
	a.prefs.wait()

	restarted := newConfiguredApp(root, store)
	if restarted.pref(outlineSortOrder) != outlineSortCategory ||
		restarted.pref(outlineFollowCursor) != "false" ||
		restarted.pref(outlineFilterOnType) != "false" {
		t.Fatalf("outline preferences did not survive restart: sort=%q follow=%q filter=%q",
			restarted.pref(outlineSortOrder), restarted.pref(outlineFollowCursor), restarted.pref(outlineFilterOnType))
	}
	if issues := tt.Untracked(); len(issues) > 0 {
		t.Fatal("untracked signal reads:", issues)
	}
	if issues := tt.StaticEffects(); len(issues) > 0 {
		t.Fatal("static effects:", issues)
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
