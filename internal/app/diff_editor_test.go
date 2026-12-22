package app

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"

	"mte/internal/gitview"
	"mte/internal/loc"
	"mte/internal/settings"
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
	menu := openMenuLabels(tt)
	i := slices.Index(menu, loc.GitUnstageLines())
	if i < 0 || !slices.Contains(menu, loc.GitUnstageChanges()) || slices.Contains(menu, loc.GitStageChanges()) {
		t.Fatal("unexpected staged actions", menu)
	}
	chooseMenuItem(t, tt, menu[i])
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

func TestGitDiffOpensAtFirstChange(t *testing.T) {
	makeLines := func(edits map[int]string) string {
		var b strings.Builder
		for i := range 120 {
			if line, ok := edits[i]; ok {
				b.WriteString(line)
			} else {
				fmt.Fprintf(&b, "line %03d", i+1)
			}
			b.WriteByte('\n')
		}
		return b.String()
	}
	root, git := gitWorkspace(t)
	write(t, root, "long.txt", makeLines(nil))
	git("add", "long.txt")
	git("commit", "-m", "base long")
	base := &gitview.Commit{Hash: git("rev-parse", "HEAD"), Subject: "base long"}

	write(t, root, "long.txt", makeLines(map[int]string{80: "COMMIT 081", 110: "COMMIT 111"}))
	git("commit", "-am", "edit long")
	second := &gitview.Commit{Hash: git("rev-parse", "HEAD"), Subject: "edit long", Parents: []string{base.Hash}}

	write(t, root, "long.txt", makeLines(map[int]string{
		75:  "WORKING 076",
		80:  "COMMIT 081",
		105: "WORKING 106",
		110: "COMMIT 111",
	}))

	a, tt, c := preferenceApp(t, root, settings.Store{})
	tt.Resize(1380, 600)
	until(t, tt, func() bool { return a.git.Peek() != nil })
	run := func(fn func()) {
		t.Helper()
		c.Post(fn)
		tt.Frame()
		gitIdle(t, a, tt)
	}
	inView := func(diff *editor.DiffState, line int) bool {
		top := diff.LineTop(editor.DiffNew, line)
		y := diff.ScrollY()
		return top >= y && top <= y+diff.ViewportHeight()
	}

	file := gitview.Change{Path: "long.txt", Status: "M"}
	run(func() { a.openDiff(file) })
	d := a.current()
	if d == nil || d.diff == nil {
		t.Fatal("working diff did not open")
	}
	until(t, tt, func() bool { return d.diff.ScrollY() > 0 })
	if i, inside := d.diff.CurrentHunk(); !inside || i != 0 || d.diff.CursorPos().Line != 75 {
		t.Fatalf("expected caret at first hunk line 75, got hunk=(%d,%v) pos=%+v", i, inside, d.diff.CursorPos())
	}
	if !inView(d.diff, 75) {
		t.Fatalf("first hunk not visible: top=%v scroll=%v height=%v", d.diff.LineTop(editor.DiffNew, 75), d.diff.ScrollY(), d.diff.ViewportHeight())
	}

	// Next change moves to hunk 1, and switching tabs or layout keeps it there.
	click(t, tt, loc.CmdNextChange())
	if i, inside := d.diff.CurrentHunk(); !inside || i != 1 || d.diff.CursorPos().Line != 105 {
		t.Fatalf("expected caret at second hunk line 105, got hunk=(%d,%v) pos=%+v", i, inside, d.diff.CursorPos())
	}
	openPreferenceFile(t, a, tt, "long.txt")
	tab, ok := tt.AccessByRole(ui.RoleTab, d.title())
	if !ok {
		t.Fatal("diff tab missing")
	}
	tt.ClickAt(tab.Bounds.Center())
	tt.Frame()
	if i, inside := d.diff.CurrentHunk(); !inside || i != 1 {
		t.Fatalf("switching tabs reset diff hunk to (%d,%v)", i, inside)
	}
	chooseGitDiffLayout(t, tt, loc.GitInline())
	if i, inside := d.diff.CurrentHunk(); !inside || i != 1 {
		t.Fatalf("switching layout reset diff hunk to (%d,%v)", i, inside)
	}
	chooseGitDiffLayout(t, tt, loc.SearchPreviewAuto(loc.GitSplit()))
	if i, inside := d.diff.CurrentHunk(); !inside || i != 1 {
		t.Fatalf("restoring auto layout reset diff hunk to (%d,%v)", i, inside)
	}

	// Splitting does not re-trigger jumping back to the first hunk.
	c.Post(func() { a.splitEditorTo(a.tabs.active.Peek(), dropRight) })
	tt.Frame()
	tt.Frame()
	splitDoc := a.current()
	if splitDoc == nil || splitDoc == d || splitDoc.diff == nil {
		t.Fatal("split diff did not open")
	}
	if splitDoc.revealFirstHunk || splitDoc.diff.CursorPos().Line == 75 {
		t.Fatalf("split diff jumped to first hunk: reveal=%v pos=%+v", splitDoc.revealFirstHunk, splitDoc.diff.CursorPos())
	}
	tt.Key(ui.Cmd, ui.KeyW)
	tt.Frame()

	// Narrow window (auto switches split -> inline) still reveals the first hunk on commit diffs.
	tt.Resize(820, 560)
	tt.Frame()
	run(func() { a.openCommitDiff(second, base.Hash, file) })
	commitDoc := a.current()
	if commitDoc == nil || commitDoc.commit != second || commitDoc.diff == nil {
		t.Fatal("commit diff did not open")
	}
	until(t, tt, func() bool {
		return commitDoc.diff.Layout == editor.DiffUnified && commitDoc.diff.ScrollY() > 0
	})
	if i, inside := commitDoc.diff.CurrentHunk(); !inside || i != 0 || commitDoc.diff.CursorPos().Line != 80 {
		t.Fatalf("expected commit diff at first hunk line 80, got hunk=(%d,%v) pos=%+v", i, inside, commitDoc.diff.CursorPos())
	}
	if !inView(commitDoc.diff, 80) {
		t.Fatalf("commit diff first hunk not visible: top=%v scroll=%v height=%v", commitDoc.diff.LineTop(editor.DiffNew, 80), commitDoc.diff.ScrollY(), commitDoc.diff.ViewportHeight())
	}
	if len(tt.Untracked()) != 0 || len(tt.StaticEffects()) != 0 {
		t.Fatalf("reactivity: %v %v", tt.Untracked(), tt.StaticEffects())
	}
}
