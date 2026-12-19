package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"

	"mte/internal/loc"
)

func stagedReview(t *testing.T) (*app, *ui.Tester, *document, func(...string) string) {
	t.Helper()
	root, git := gitWorkspace(t)
	write(t, root, "patch.txt", "one\ntwo\nthree\nfour\n")
	git("add", ".")
	git("commit", "-m", "base")
	write(t, root, "patch.txt", "ONE\nTWO\nthree\nFOUR\n")
	git("add", ".")
	write(t, root, "patch.txt", "unstaged copy\n")
	a, tt := testApp(t, root)
	tt.Resize(1380, 800)
	openPreferenceFile(t, a, tt, "patch.txt")
	until(t, tt, func() bool { return a.git.Peek() != nil && len(a.git.Peek().Changes) == 2 })
	tt.Key(ui.Cmd|ui.Shift, ui.KeyP)
	tt.Type(loc.CmdOpenStaged())
	tt.Key(0, ui.KeyEnter)
	until(t, tt, func() bool {
		return a.current() != nil && a.current().diff != nil && tt.HasExactText(loc.GitUnstageHunk())
	})
	return a, tt, a.current(), git
}

func TestGitUnstageBlockAndRangeShortcut(t *testing.T) {
	a, tt, d, git := stagedReview(t)
	if tt.HasExactText(loc.GitStageHunk()) {
		t.Fatal("working action offered on staged comparison")
	}
	body := a.tabs.active.Peek().body.Bounds()
	y := body.Y + float32(d.diff.LineTop(editor.DiffNew, 1)+d.diff.LineTop(editor.DiffNew, 2))/2
	tt.ClickAt(ui.Point{X: body.X + 90, Y: y})
	if d.diff.ActiveSide() != editor.DiffOld {
		t.Fatal("not on the HEAD side")
	}
	tt.Key(ui.Cmd, ui.KeyK)
	tt.Key(ui.Cmd, ui.KeyN)
	if a.current() != d || a.scm.busy() || git("show", ":patch.txt") != "ONE\nTWO\nthree\nFOUR" {
		t.Fatal("unstage must only run on the right side of the diff")
	}
	tt.ClickAt(ui.Point{X: body.Center().X + 80, Y: y})
	tt.ClickAt(ui.Point{X: body.Center().X + 17, Y: y})
	if r, ok := d.diff.SelectedLines(); !ok || r != (editor.DiffLineRange{Side: editor.DiffNew, Start: 1, End: 1}) {
		t.Fatalf("selection %+v; body=%v y=%v", r, body, y)
	}
	if !tt.HasExactText(loc.GitUnstageLines()) {
		t.Fatal("no selected-lines button", tt.Texts())
	}
	tt.Key(ui.Cmd, ui.KeyK)
	tt.Key(ui.Cmd, ui.KeyN)
	until(t, tt, func() bool {
		return a.current() != nil && a.current() != d && a.current().diff != nil && tt.HasExactText(loc.GitUnstageHunk())
	})
	if got := git("show", ":patch.txt"); got != "ONE\ntwo\nthree\nFOUR" {
		t.Fatal("wrong unstage selection", got)
	}
	click(t, tt, loc.GitUnstageHunk())
	gitIdle(t, a, tt)
	if got := git("show", ":patch.txt"); got != "one\ntwo\nthree\nFOUR" {
		t.Fatal("wrong unstage block", got)
	}
	if raw, err := os.ReadFile(d.path); err != nil || string(raw) != "unstaged copy\n" {
		t.Fatalf("changed disk %q %v", raw, err)
	}
}

func TestGitStageAndRevertRangeShortcuts(t *testing.T) {
	a, tt, d, git := changedLinesApp(t)
	d.edit.Select(0, 4)
	tt.Frame()
	tt.Key(ui.Cmd, ui.KeyK)
	tt.Key(ui.Cmd|ui.Alt, ui.KeyS)
	until(t, tt, func() bool { return d.edit.DiffBase != nil && strings.HasPrefix(d.edit.DiffBase.String(), "ONE\n") })
	if got := git("show", ":lines.txt"); got != "ONE\ntwo\nthree\nfour" {
		t.Fatal("wrong stage selection", got)
	}
	tt.Key(ui.Cmd, ui.KeyK)
	tt.Key(ui.Cmd, ui.KeyN)
	if a.current() != d || len(a.tabs.Peek()) != 1 {
		t.Fatal("unstage shortcut escaped its scope")
	}
	d.edit.Select(4, 8)
	tt.Frame()
	tt.Key(ui.Cmd, ui.KeyK)
	tt.Key(ui.Cmd, ui.KeyR)
	until(t, tt, func() bool { return d.modified() })
	if got := d.buffer.String(); got != "ONE\ntwo\nthree\nFOUR\n" {
		t.Fatal("wrong revert selection", got)
	}
	if got := git("show", ":lines.txt"); got != "ONE\ntwo\nthree\nfour" {
		t.Fatal("revert changed index", got)
	}
	if raw, err := os.ReadFile(filepath.Join(a.root.Peek(), "lines.txt")); err != nil || string(raw) != "ONE\nTWO\nthree\nFOUR\n" {
		t.Fatalf("changed disk %q %v", raw, err)
	}
	tt.Key(ui.Cmd, ui.KeyZ)
	if d.modified() || d.buffer.String() != "ONE\nTWO\nthree\nFOUR\n" {
		t.Fatal("revert was not one undo step")
	}
}

func TestGitRevertFromWorkingDiff(t *testing.T) {
	a, tt, d, _ := changedLinesApp(t)
	tt.Key(ui.Cmd|ui.Shift, ui.KeyP)
	tt.Type(loc.GitOpenChanges())
	tt.Key(0, ui.KeyEnter)
	until(t, tt, func() bool {
		return a.current() != nil && a.current().diff != nil && tt.HasExactText(loc.GitStageHunk())
	})
	diff := a.current().diff
	diff.SetSelectedLines(editor.DiffLineRange{Side: editor.DiffNew, Start: 1, End: 1}, true)
	tt.Key(ui.Cmd, ui.KeyK)
	tt.Key(ui.Cmd, ui.KeyR)
	until(t, tt, func() bool { return a.current() == d && d.modified() })
	if d.buffer.String() != "ONE\ntwo\nthree\nFOUR\n" {
		t.Fatal(d.buffer.String())
	}
	tt.Key(ui.Cmd, ui.KeyZ)
	if d.modified() {
		t.Fatal("working diff restore not undoable")
	}
}

func TestGitRevertRejectsStaleIndex(t *testing.T) {
	a, tt, d, git := changedLinesApp(t)
	old := d.buffer.String()
	git("add", "lines.txt")
	d.edit.Select(0, 4)
	tt.Frame()
	tt.Key(ui.Cmd, ui.KeyK)
	tt.Key(ui.Cmd, ui.KeyR)
	until(t, tt, func() bool { return tt.HasExactText(loc.GitIndexChanged()) })
	if d.buffer.String() != old || d.modified() || a.current() != d {
		t.Fatal("reverted against stale index")
	}
}
