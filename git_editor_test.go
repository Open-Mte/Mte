package main

import (
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"mte/internal/loc"
)

func changedLinesApp(t *testing.T) (*app, *ui.Tester, *document, func(...string) string) {
	t.Helper()
	root, git := gitWorkspace(t)
	write(t, root, "lines.txt", "one\ntwo\nthree\nfour\n")
	git("add", "lines.txt")
	write(t, root, "lines.txt", "ONE\nTWO\nthree\nFOUR\n")
	a, tt := testApp(t, root)
	until(t, tt, func() bool { return a.git.Peek() != nil && tt.HasExactText("lines.txt") })
	click(t, tt, "lines.txt")
	until(t, tt, func() bool { return a.current() != nil && a.current().edit.DiffBase != nil })
	return a, tt, a.current(), git
}

func TestGitEditorGutterAndPartialStage(t *testing.T) {
	a, tt, d, git := changedLinesApp(t)
	st := d.edit
	if got := st.DiffBase.String(); got != "one\ntwo\nthree\nfour\n" {
		t.Fatalf("wrong index: %q", got)
	}
	r, _ := st.Rect(0)
	box := a.activeEditor().Bounds()
	point := ui.Point{X: box.X + st.GutterWidth() - r.H*.8 - 6, Y: box.Y + r.Y + r.H/2}
	tt.ClickAt(point)
	until(t, tt, func() bool { return tt.HasExactText(loc.GitStageHunk()) })
	p := d.gitEdit.preview.Peek()
	if p == nil || p.diff.Old.String() != "one\ntwo\n" || p.diff.New.String() != "ONE\nTWO\n" {
		t.Fatal("wrong first preview")
	}
	click(t, tt, loc.CmdNextChange())
	if got := d.gitEdit.preview.Peek().diff.New.String(); got != "FOUR\n" {
		t.Fatal(got)
	}
	click(t, tt, loc.GitStageHunk())
	gitIdle(t, a, tt)
	until(t, tt, func() bool { return st.DiffBase != nil && strings.HasSuffix(st.DiffBase.String(), "FOUR\n") })
	if got := git("show", ":lines.txt"); got != "one\ntwo\nthree\nFOUR" {
		t.Fatal(got)
	}
	if d.modified() || d.buffer.String() != "ONE\nTWO\nthree\nFOUR\n" {
		t.Fatal("staging modified the working buffer")
	}

	// A selection ending at column zero excludes the following line.
	st.Select(0, 4)
	tt.Frame()
	tt.Key(ui.Cmd|ui.Shift, ui.KeyP)
	tt.Type("stage selected ranges")
	tt.Key(0, ui.KeyEnter)
	until(t, tt, func() bool { return st.DiffBase != nil && strings.HasPrefix(st.DiffBase.String(), "ONE\n") })
	if got := git("show", ":lines.txt"); got != "ONE\ntwo\nthree\nFOUR" {
		t.Fatalf("staged an unselected line: %q", got)
	}
	tt.Type("draft")
	if !d.modified() {
		t.Fatal("editor did not regain focus")
	}
	tt.Key(ui.Cmd|ui.Shift, ui.KeyP)
	tt.Type("peek change")
	tt.Key(0, ui.KeyEnter)
	until(t, tt, func() bool { return tt.HasExactText(loc.GitPreviewUnsaved()) })
	if tt.HasExactText(loc.GitStageHunk()) {
		t.Fatal("dirty preview allowed staging")
	}
}

func TestGitDiffStageBlock(t *testing.T) {
	a, tt, _, git := changedLinesApp(t)
	status := a.git.Peek()
	tt.Key(ui.Cmd|ui.Shift, ui.KeyG)
	until(t, tt, func() bool { return a.git.Peek() != status && tt.HasExactText(workChanges) })
	// Both groups have the same file name. Pick the working change via its command.
	tt.Key(ui.Cmd|ui.Shift, ui.KeyP)
	tt.Type(loc.GitOpenChanges())
	tt.Key(0, ui.KeyEnter)
	until(t, tt, func() bool {
		return a.current() != nil && a.current().diff != nil && tt.HasExactText(loc.GitStageHunk())
	})
	click(t, tt, loc.GitStageHunk())
	gitIdle(t, a, tt)
	if got := git("show", ":lines.txt"); got != "ONE\nTWO\nthree\nfour" {
		t.Fatal(got)
	}
}
