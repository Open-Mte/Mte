package app

import (
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"

	"mte/internal/loc"
)

func waitReplacementReady(t *testing.T, tt *ui.Tester) {
	t.Helper()
	until(t, tt, func() bool {
		b, ok := tt.AccessByRole(ui.RoleButton, loc.CmdReplace())
		_, dialog := tt.AccessByRole(ui.RoleAlertDialog, "")
		return dialog && ok && !b.Disabled
	})
}

func waitPreviewFile(t *testing.T, tt *ui.Tester, a *app, path string) *replacementPreview {
	t.Helper()
	p := a.searchOptions.preview.Peek()
	if p == nil || p.path != path {
		t.Fatalf("missing preview for %q: %v", path, tt.Texts())
	}
	until(t, tt, func() bool { return p.diff.Peek() != nil || p.failure.Peek() != "" })
	if p.failure.Peek() != "" {
		t.Fatal(p.failure.Peek())
	}
	return p
}

func TestSearchPreviewUnchanged(t *testing.T) {
	root := t.TempDir()
	write(t, root, "a.txt", "items")
	write(t, root, "b.txt", "items")
	a, tt := testApp(t, root)
	tt.Key(ui.Cmd|ui.Shift, ui.KeyH)
	tt.Type("items")
	waitSearch(t, tt, loc.SearchCount(2, 2))
	click(t, tt, loc.CmdReplace())
	tt.Type("items")
	click(t, tt, "a.txt:1:1 items")
	waitPreviewFile(t, tt, a, "a.txt")
	if !tt.HasExactText(loc.SearchPreviewUnchanged()) {
		t.Fatal(tt.Texts())
	}
	if b, ok := tt.AccessByRole(ui.RoleButton, loc.SearchReplaceAll()); !ok || !b.Disabled {
		t.Fatal("Replace All allowed an unchanged replacement")
	}
	// Row actions are drawn within the tree item's accessible label.
	for _, action := range []string{loc.SearchReplaceOne(), loc.SearchReplaceFile()} {
		bounds, ok := tt.Find(action)
		if !ok {
			t.Fatalf("missing %q", action)
		}
		tt.ClickAt(bounds.Center())
		if a.searchOptions.busy.Peek() || a.searchOptions.preview.Peek() == nil || len(a.tabs.Peek()) != 0 {
			t.Fatalf("%s submitted an unchanged replacement", action)
		}
	}
	tt.Key(ui.Cmd|ui.Alt, ui.KeyEnter)
	if a.searchOptions.busy.Peek() || a.searchOptions.confirm.Peek() != nil || len(a.tabs.Peek()) != 0 {
		t.Fatal("unchanged preview affected an editor")
	}
}

func TestSearchPreviewMixedChanges(t *testing.T) {
	root := t.TempDir()
	write(t, root, "a.txt", "cat")
	write(t, root, "b.txt", "cat CAT")
	a, tt := testApp(t, root)
	tt.Key(ui.Cmd|ui.Shift, ui.KeyH)
	tt.Type("cat")
	waitSearch(t, tt, loc.SearchCount(2, 3))
	click(t, tt, loc.CmdReplace())
	tt.Type("cat")
	click(t, tt, "a.txt:1:1 cat")
	p := waitPreviewFile(t, tt, a, "a.txt")
	click(t, tt, loc.SearchReplaceAll())
	waitReplacementReady(t, tt)
	if !tt.HasExactText(loc.SearchConfirmWith(1, 1, "cat")) {
		t.Fatal("the confirmation must count only actual changes", tt.Texts())
	}
	tt.Key(0, ui.KeyEscape)
	if a.searchOptions.confirm.Peek() != nil || a.searchOptions.preview.Peek() != p || !tt.HasExactText(loc.SearchPreviewUnchanged()) {
		t.Fatal("cancel should return to the same preview", tt.Texts())
	}
	click(t, tt, loc.SearchReplaceAll())
	waitReplacementReady(t, tt)
	click(t, tt, loc.CmdReplace())
	until(t, tt, func() bool { return a.current() != nil && !a.searchOptions.busy.Peek() })
	if d := a.current(); d.title() != "b.txt" || len(a.tabs.Peek()) != 1 || d.edit.Buffer.String() != "cat cat" {
		t.Fatal("unexpected changed documents", tt.Texts())
	}
}

func TestSearchPreviewInEditor(t *testing.T) {
	root := t.TempDir()
	write(t, root, "a.txt", "red red")
	a, tt := testApp(t, root)
	tt.Resize(1202, 760) // 901 pixels left for the editor.
	tt.Key(ui.Cmd|ui.Shift, ui.KeyH)
	tt.Type("red")
	waitSearch(t, tt, loc.SearchCount(1, 2))
	click(t, tt, loc.CmdReplace())
	tt.Type("blue")
	click(t, tt, "a.txt:1:1 red red")
	p := waitPreviewFile(t, tt, a, "a.txt")
	side, ok := tt.Find(loc.FilesSearchQuery())
	panel, found := tt.Find(loc.SearchPreview())
	if !ok || !found || panel.X < side.X+side.W || len(p.hits) != 2 || p.diff.Peek().New.String() != "blue blue" {
		t.Fatal("expected a whole-file preview beside the search sidebar", tt.Texts())
	}
	if !tt.HasExactText("a.txt ↔ a.txt ("+loc.SearchPreview()+")") || !tt.Focused(loc.SearchResults()) {
		t.Fatal("missing preview tab or unexpected focus", tt.Texts())
	}
	for _, label := range []string{loc.GitInline(), loc.GitSplit(), loc.Cancel(), "确认替换", "1 / 1"} {
		if _, ok := tt.Find(label); ok {
			t.Fatalf("unexpected permanent control %q", label)
		}
	}
	diff := p.diff.Peek()
	if diff.Layout != editor.DiffSplit || !diff.Wrap || !diff.ExpandUnchanged {
		t.Fatal("wide preview should wrap both sides and show full context")
	}
	a.width.Set(253)
	tt.Frame()
	if diff.Layout != editor.DiffUnified {
		t.Fatal("comparison did not switch to inline at 900px")
	}
	tt.Resize(740, 430)
	choose := func(name string) {
		t.Helper()
		click(t, tt, loc.SearchPreviewMore())
		if err := tt.ChooseMenuItem(loc.SearchPreviewLayout(), name); err != nil {
			t.Fatal(err)
		}
	}
	choose(loc.GitSplit())
	if diff.Layout != editor.DiffSplit || !diff.Wrap {
		t.Fatal("manual split did not take effect")
	}
	choose(loc.SearchPreviewAuto(loc.GitInline()))
	if diff.Layout != editor.DiffUnified {
		t.Fatal("automatic view did not follow the narrow editor")
	}
	click(t, tt, loc.CmdReplace())
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("gold")
	until(t, tt, func() bool { return p.diff.Peek() != nil && p.diff.Peek() != diff })
	if p.diff.Peek().New.String() != "gold gold" || !tt.Focused(loc.CmdReplace()) {
		t.Fatal("editing the replacement did not update the preview in place")
	}
	tt.Key(ui.Cmd, ui.KeyW)
	if a.searchOptions.preview.Peek() != nil || len(a.tabs.Peek()) != 0 {
		t.Fatal("closing preview changed a source document")
	}
}

func TestSearchPreviewNavigateFile(t *testing.T) {
	root := t.TempDir()
	write(t, root, "a.txt", "red\n1\n2\n3\n4\n5\n6\n7\n8\nred")
	write(t, root, "b.txt", "red")
	a, tt := testApp(t, root)
	tt.Key(ui.Cmd|ui.Shift, ui.KeyH)
	tt.Type("red")
	waitSearch(t, tt, loc.SearchCount(2, 3))
	click(t, tt, loc.CmdReplace())
	tt.Type("blue")
	click(t, tt, "a.txt:1:1 red")
	p := waitPreviewFile(t, tt, a, "a.txt")
	diff := p.diff.Peek()
	click(t, tt, loc.CmdNextChange())
	if i, inside := diff.CurrentHunk(); !inside || i != 1 {
		t.Fatal("next change did not jump to the second hunk", i)
	}
	tt.Resize(1320, 720)
	tt.Frame()
	if i, inside := diff.CurrentHunk(); !inside || i != 1 || p.match().Line != 10 {
		t.Fatal("layout switch restored the previous match after navigation", i)
	}
	click(t, tt, loc.CmdPrevChange())
	if i, inside := diff.CurrentHunk(); !inside || i != 0 {
		t.Fatal("previous change did not return to the first hunk", i)
	}
	click(t, tt, loc.SearchPreviewFold())
	if diff.ExpandUnchanged {
		t.Fatal("unchanged regions were not collapsed")
	}
	click(t, tt, "a.txt:10:1 red")
	if i, inside := diff.CurrentHunk(); !inside || i != 1 || a.searchOptions.preview.Peek() != p {
		t.Fatalf("expected the second change in the same diff, got %d, inside=%v", i, inside)
	}
	tt.Key(0, ui.KeyF4)
	waitPreviewFile(t, tt, a, "b.txt")
	tt.Key(0, ui.KeyEscape)
	if a.searchOptions.preview.Peek() != nil || a.current() != nil {
		t.Fatal("Escape from the search results did not close the preview")
	}
}

func TestSearchPreviewOpenSource(t *testing.T) {
	root := t.TempDir()
	write(t, root, "a.txt", "red red")
	a, tt := testApp(t, root)
	tt.Key(ui.Cmd|ui.Shift, ui.KeyH)
	tt.Type("red")
	waitSearch(t, tt, loc.SearchCount(1, 2))
	click(t, tt, loc.CmdReplace())
	tt.Type("gold")
	click(t, tt, "a.txt:1:5 red red")
	waitPreviewFile(t, tt, a, "a.txt")
	tt.Key(0, ui.KeyEnter)
	until(t, tt, func() bool { return a.current() != nil })
	d := a.current()
	if a.searchOptions.preview.Peek() != nil || d.edit.Cursor() != 4 || d.modified() {
		t.Fatal("Enter should open the source at the selected match")
	}
	tt.Type("x")
	waitSearch(t, tt, loc.SearchCount(1, 2))
	click(t, tt, "a.txt:1:1 red xred")
	waitPreviewFile(t, tt, a, "a.txt")
	tab, ok := tt.AccessByRole(ui.RoleTab, "a.txt")
	if !ok {
		t.Fatal("missing source tab")
	}
	tt.ClickAt(tab.Bounds.Center())
	if a.searchOptions.preview.Peek() != nil || a.current() != d || d.edit.Buffer.String() != "red xred" {
		t.Fatal("returning to the source tab lost the draft", tt.Texts())
	}
}

func TestSearchPreviewKeepMatchOnLayoutChange(t *testing.T) {
	root := t.TempDir()
	write(t, root, "a.txt", strings.Repeat("a fairly long line that will be wrapped in a narrow pane\n", 20)+"red")
	a, tt := testApp(t, root)
	tt.Resize(740, 430)
	tt.Key(ui.Cmd|ui.Shift, ui.KeyH)
	tt.Type("red")
	waitSearch(t, tt, loc.SearchCount(1, 1))
	click(t, tt, loc.CmdReplace())
	tt.Type("blue")
	click(t, tt, "a.txt:21:1 red")
	d := waitPreviewFile(t, tt, a, "a.txt").diff.Peek()
	visible := func() bool { y := d.LineTop(editor.DiffOld, 20) - d.ScrollY(); return y >= 0 && y < d.ViewportHeight() }
	tt.Frame()
	if !visible() {
		t.Fatal("inline preview did not show the match", d.ScrollY(), d.LineTop(editor.DiffOld, 20), d.ViewportHeight())
	}
	click(t, tt, loc.SearchPreviewMore())
	if err := tt.ChooseMenuItem(loc.SearchPreviewLayout(), loc.GitSplit()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !visible() {
		t.Fatal("switching to split scrolled the match offscreen", d.ScrollY(), d.LineTop(editor.DiffOld, 20), d.ViewportHeight())
	}
}
