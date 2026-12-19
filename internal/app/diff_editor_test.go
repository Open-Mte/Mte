package app

import (
	"slices"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"

	"mte/internal/loc"
)

func TestGitDiffViewLayoutAndRange(t *testing.T) {
	a, tt, d, git := stagedReview(t)
	diff := d.diff
	if diff.Layout != editor.DiffSplit || !diff.Wrap || !diff.ExpandUnchanged {
		t.Fatal("expected wrapped split view with full context")
	}
	for _, label := range []string{loc.GitInline(), loc.GitSplit(), loc.GitDiffLayout()} {
		if _, ok := tt.Find(label); ok {
			t.Fatalf("%q is still a permanent control", label)
		}
	}
	tab, ok := tt.AccessByRole(ui.RoleTab, d.title())
	more, found := tt.Find(loc.SearchPreviewMore())
	if !ok || !found || tab.Bounds.Center().Y != more.Center().Y {
		t.Fatal("diff actions must share the tab row", tab.Bounds, more)
	}
	body := a.tabs.active.Peek().body.Bounds()
	y := body.Y + float32(diff.LineTop(editor.DiffNew, 1)+diff.LineTop(editor.DiffNew, 2))/2
	tt.ClickAt(ui.Point{X: body.Center().X + 17, Y: y})
	selection, ok := diff.SelectedLines()
	if !ok || selection.Side != editor.DiffNew || selection.Start != 1 || selection.End != 1 {
		t.Fatalf("wrong selection: %+v", selection)
	}
	tt.Resize(820, 560)
	tt.Frame()
	if diff.Layout != editor.DiffUnified {
		t.Fatal("narrow editor did not switch to inline")
	}
	chooseGitDiffLayout(t, tt, loc.GitSplit())
	if diff.Layout != editor.DiffSplit {
		t.Fatal("manual split ignored")
	}
	chooseGitDiffLayout(t, tt, loc.SearchPreviewAuto(loc.GitInline()))
	if diff.Layout != editor.DiffUnified {
		t.Fatal("automatic mode did not restore the current layout")
	}
	if r, active := diff.SelectedLines(); !active || r != selection {
		t.Fatalf("switching layout lost the selection: %+v", r)
	}
	click(t, tt, loc.SearchPreviewMore())
	menu := tt.Menu()
	i := slices.IndexFunc(menu, func(s string) bool { return strings.HasPrefix(s, loc.GitUnstageLines()) })
	if i < 0 || !slices.Contains(menu, loc.GitUnstageChanges()) || slices.Contains(menu, loc.GitStageChanges()) {
		t.Fatal("unexpected staged actions", menu)
	}
	if err := tt.ChooseMenuItem(menu[i]); err != nil {
		t.Fatal(err)
	}
	until(t, tt, func() bool { return a.current() != nil && a.current() != d && a.current().diff != nil })
	if got := git("show", ":patch.txt"); got != "ONE\ntwo\nthree\nFOUR" {
		t.Fatal("layout switch changed the affected range", got)
	}
}

func TestGitDiffViewToolbar(t *testing.T) {
	_, tt, d, _ := stagedReview(t)
	diff := d.diff
	click(t, tt, loc.CmdNextChange())
	if i, inside := diff.CurrentHunk(); !inside || i != 1 {
		t.Fatalf("next change got %d", i)
	}
	click(t, tt, loc.CmdPrevChange())
	if i, inside := diff.CurrentHunk(); !inside || i != 0 {
		t.Fatalf("previous change got %d", i)
	}
	click(t, tt, loc.SearchPreviewFold())
	if diff.ExpandUnchanged {
		t.Fatal("collapse unchanged regions was ignored")
	}
	click(t, tt, loc.SearchPreviewSpaces())
	if !diff.IgnoreWhitespace || diff.ExpandUnchanged {
		t.Fatal("whitespace toggle lost the fold mode")
	}
	click(t, tt, loc.SearchPreviewFold())
	if !diff.ExpandUnchanged {
		t.Fatal("failed to reveal unchanged regions")
	}
}

func TestGitDiffRefreshKeepsFind(t *testing.T) {
	a, tt, d, _ := stagedReview(t)
	tt.Key(ui.Cmd, ui.KeyF)
	tt.Type("three")
	if !tt.Focused(loc.CmdFind()) || !d.diff.BarOpen() {
		t.Fatal("find bar missing", tt.Texts())
	}
	// A new status snapshot is not evidence that either file has changed.
	next := *a.git.Peek()
	a.git.Set(&next)
	tt.Frame()
	until(t, tt, func() bool { return !a.loading.Peek() && (a.current() != d || d.status == &next) })
	if a.current() != d || !d.diff.BarOpen() || !tt.Focused(loc.CmdFind()) || d.diff.FindQuery().Text != "three" {
		t.Fatal("unchanged Git refresh reset the comparison", tt.Texts())
	}
}
