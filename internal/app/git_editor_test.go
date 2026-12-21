package app

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"

	"mte/internal/gitview"
	"mte/internal/loc"
	"mte/internal/settings"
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

func TestGitResolveConflictInEditor(t *testing.T) {
	root, git := gitWorkspace(t)
	git("config", "merge.conflictStyle", "diff3")
	git("switch", "-c", "incoming")
	write(t, root, "readme.md", "incoming\n")
	git("commit", "-am", "theirs")
	git("switch", "main")
	write(t, root, "readme.md", "local\n")
	git("commit", "-am", "ours")
	cmd := exec.CommandContext(t.Context(), "git", "merge", "incoming")
	cmd.Dir = root
	if cmd.Run() == nil {
		t.Fatal("expected a merge conflict")
	}
	status, err := gitview.Read(t.Context(), root)
	if err != nil || len(status.Changes) != 1 || status.Changes[0].Status != "U" {
		t.Fatalf("missing conflict: %v %v", status, err)
	}
	if err := gitview.Stage(t.Context(), root, status.Changes); err == nil || err.Error() != loc.GitCheckMarkers() {
		t.Fatalf("accepted markers: %v", err)
	}
	a, tt := sourceApp(t, root)
	until(t, tt, func() bool { return tt.HasExactText(conflicts) })
	click(t, tt, "readme.md")
	until(t, tt, func() bool { return tt.HasExactText(loc.GitAcceptBoth()) })
	d := a.current()
	original := d.buffer.String()
	click(t, tt, loc.GitCompareSides())
	p := d.gitEdit.preview.Peek()
	if p == nil || p.diff.Old.String() != "local\n" || p.diff.New.String() != "incoming\n" {
		t.Fatal("wrong conflict comparison")
	}
	click(t, tt, loc.GitAcceptBoth())
	if got := d.buffer.String(); got != "local\nincoming\n" {
		t.Fatalf("accepted both = %q", got)
	}
	tt.Key(ui.Cmd, ui.KeyZ)
	until(t, tt, func() bool { return d.buffer.String() == original && tt.HasExactText(loc.GitAcceptIncoming()) })
	click(t, tt, loc.GitAcceptIncoming())
	if got := d.buffer.String(); got != "incoming\n" {
		t.Fatalf("accepted incoming = %q", got)
	}
	until(t, tt, func() bool { return tt.HasExactText(loc.GitSaveResolution()) })
	click(t, tt, loc.GitSaveResolution())
	until(t, tt, func() bool { return !d.modified() && !d.saving.Peek() && tt.HasExactText(loc.GitConflictsEdited()) })
	tt.MoveTo(ui.Point{X: 0, Y: 0})
	click(t, tt, loc.GitStageChanges())
	until(t, tt, func() bool { return tt.HasExactText(loc.GitMarkResolved("readme.md")) })
	click(t, tt, loc.GitYes())
	gitIdle(t, a, tt)
	if got := git("ls-files", "-u"); got != "" {
		t.Fatal(got)
	}
	data, err := os.ReadFile(filepath.Join(root, "readme.md"))
	if err != nil || string(data) != "incoming\n" || git("show", ":readme.md") != "incoming" {
		t.Fatalf("wrong result %q %v", data, err)
	}
}

func TestGitConflictResolutionPreservesEndings(t *testing.T) {
	const source = "lead\n<<<<<<< HEAD\r\nmine\r\n||||||| base\noriginal\n=======\ntheirs\n>>>>>>> branch\r\ntail"
	for choice, want := range map[conflictChoice]string{
		keepCurrent: "lead\nmine\r\ntail", keepIncoming: "lead\ntheirs\ntail", keepBoth: "lead\nmine\r\ntheirs\ntail",
	} {
		a := newApp(t.TempDir())
		d := a.untitledDocument("conflict", source, "")
		a.initTextDocument(d, nil)
		g := &gitEditor{a: a, doc: d, preview: ui.NewSignal[*gitPeek](nil)}
		d.gitEdit = g
		snap := d.buffer.Snapshot()
		regions, _ := gitview.Conflicts(snap.String())
		g.resolveConflict(snap, regions[0], choice)
		g.resolveConflict(snap, regions[0], choice) // A stale button is harmless.
		if got := snapshotBytes(d.buffer.Snapshot()); got != want {
			t.Fatalf("choice %v produced %q", choice, got)
		}
		d.edit.Run(editor.Undo)
		if got := snapshotBytes(d.buffer.Snapshot()); got != source {
			t.Fatalf("undo lost text: %q", got)
		}
	}
}

func TestGitEditorWindowReactivateKeepsGutterAndHandlers(t *testing.T) {
	a, tt, d, git := changedLinesApp(t)
	st := d.edit
	gutterW := st.GutterWidth()
	beforeStatus := a.git.Peek()
	beforeBase := st.DiffBase

	checkSteady := func(stage string) {
		t.Helper()
		if got := st.GutterWidth(); got != gutterW {
			t.Fatalf("%s: gutter width shifted from %v to %v (ChangeColumn=%v, DiffBase=%v)", stage, gutterW, got, st.ChangeColumn, st.DiffBase != nil)
		}
		if !st.ChangeColumn || st.DiffBase == nil || st.OnInput == nil || st.ContextMenu == nil {
			t.Fatalf("%s: lost line marker state (ChangeColumn=%v, DiffBase=%v, OnInput=%v, ContextMenu=%v)",
				stage, st.ChangeColumn, st.DiffBase != nil, st.OnInput != nil, st.ContextMenu != nil)
		}
	}
	checkSteady("initial")

	// Hiding and switching back to the window triggers a Git status refresh.
	// Gutter width, diff base, and interactive handlers must not drop on any frame.
	tt.SetWindowActive(false)
	tt.Frame()
	checkSteady("inactive")
	tt.SetWindowActive(true)
	until(t, tt, func() bool {
		checkSteady("reactivate")
		return a.git.Peek() != beforeStatus && d.gitEdit != nil && d.gitEdit.base.Peek() != nil
	})
	if st.DiffBase != beforeBase {
		t.Fatal("unchanged index content should reuse the existing DiffBase buffer")
	}

	// Clicking the change strip in the gutter must still work after reactivation.
	r, _ := st.Rect(0)
	box := a.activeEditor().Bounds()
	point := ui.Point{X: box.X + st.GutterWidth() - r.H*.8 - 6, Y: box.Y + r.Y + r.H/2}
	tt.ClickAt(point)
	until(t, tt, func() bool { return tt.HasExactText(loc.GitStageHunk()) })
	tt.Key(0, ui.KeyEscape)

	// Removing the file from the index and ignoring it must clear stale DiffBase
	// without shifting the reserved change column.
	write(t, a.root.Peek(), ".gitignore", "lines.txt\n")
	git("rm", "-f", "--cached", "lines.txt")
	ignoredBefore := a.git.Peek()
	tt.SetWindowActive(false)
	tt.Frame()
	tt.SetWindowActive(true)
	until(t, tt, func() bool {
		if got := st.GutterWidth(); got != gutterW {
			t.Fatalf("ignored refresh shifted gutter width from %v to %v", gutterW, got)
		}
		return a.git.Peek() != ignoredBefore && st.DiffBase == nil
	})

	// Disabling line markers must clear all shared editor state cleanly.
	a.changePreference(workspaceScope, gitLineMarkers, "false")
	tt.Frame()
	if st.ChangeColumn || st.DiffBase != nil || st.OnInput != nil || st.ContextMenu != nil {
		t.Fatalf("disabling line markers left stale state: ChangeColumn=%v DiffBase=%v OnInput=%v ContextMenu=%v",
			st.ChangeColumn, st.DiffBase != nil, st.OnInput != nil, st.ContextMenu != nil)
	}
}

func TestGitEditorInitialOpenReservesGutter(t *testing.T) {
	t.Run("git repository", func(t *testing.T) {
		root, git := gitWorkspace(t)
		write(t, root, "app.go", "package main\nfunc main() {}\n")
		git("add", "app.go")
		git("commit", "-m", "add app")

		store := settings.Store{Dir: t.TempDir()}
		a, tt, c := sessionApp(t, root, store, "")
		until(t, tt, func() bool { return a.git.Peek() != nil && tt.HasExactText("app.go") })
		click(t, tt, "app.go")
		until(t, tt, func() bool { return a.current() != nil && a.current().edit.DiffBase != nil })
		closeSession(t, a, tt, c)

		// Restore the session on a fresh app while Git status is still pending.
		b := newConfiguredApp(root, store)
		b.session.busy = ui.NewSignal(false)
		var ctx *ui.Context
		view := ui.NewTester(func() { ctx = ui.Current(); b.view() }, 1050, 680)
		t.Cleanup(func() {
			if v := view.Untracked(); len(v) != 0 {
				t.Errorf("untracked %v", v)
			}
			if v := view.StaticEffects(); len(v) != 0 {
				t.Errorf("static effects %v", v)
			}
			view.Close()
			if done := b.session.pending; done != nil {
				<-done
			}
			b.prefs.wait()
		})
		// Hold off initial readGit until after the session tab has mounted so
		// we deterministically exercise the cold-start pending-Git path.
		ctx.Post(func() {
			if b.cancelGit != nil {
				b.cancelGit()
			}
			b.git.Set(nil)
			b.gitError.Set(nil)
			b.resumeSession("")
		})
		view.Frame()
		until(t, view, func() bool { return !b.sessionBusy() && b.current() != nil })
		d := b.current()
		st := d.edit
		if b.git.Peek() != nil {
			t.Fatal("expected Git status to still be pending on initial restore")
		}
		if !st.ChangeColumn {
			t.Fatal("cold start in Git repo did not reserve ChangeColumn before status arrived")
		}
		gutterW := st.GutterWidth()

		ctx.Post(func() { b.readGit() })
		view.Frame()
		until(t, view, func() bool {
			if got := st.GutterWidth(); got != gutterW {
				t.Fatalf("cold-start Git status shifted gutter from %v to %v", gutterW, got)
			}
			return b.git.Peek() != nil && st.DiffBase != nil
		})
	})

	t.Run("non-git folder", func(t *testing.T) {
		root := t.TempDir()
		write(t, root, "note.txt", "plain file\n")
		a := newApp(root)
		var ctx *ui.Context
		tt := ui.NewTester(func() { ctx = ui.Current(); a.view() }, 1050, 680)
		t.Cleanup(func() {
			if v := tt.Untracked(); len(v) != 0 {
				t.Errorf("untracked %v", v)
			}
			if v := tt.StaticEffects(); len(v) != 0 {
				t.Errorf("static effects %v", v)
			}
			tt.Close()
		})
		ctx.Post(func() {
			if a.cancelGit != nil {
				a.cancelGit()
			}
			a.git.Set(nil)
			a.gitError.Set(nil)
			a.openFile(filepath.Join(root, "note.txt"), 0, 0)
		})
		tt.Frame()
		until(t, tt, func() bool { return a.current() != nil })
		st := a.current().edit
		if st.ChangeColumn {
			t.Fatal("non-git folder reserved ChangeColumn unnecessarily")
		}
		gutterW := st.GutterWidth()
		ctx.Post(func() { a.readGit() })
		tt.Frame()
		until(t, tt, func() bool {
			if got := st.GutterWidth(); got != gutterW {
				t.Fatalf("non-git status resolution shifted gutter from %v to %v", gutterW, got)
			}
			return a.gitError.Peek() != nil
		})
	})
}

func TestGitEditorPeekInlineBelowLineAndScrolls(t *testing.T) {
	root, git := gitWorkspace(t)
	var baseLines, newLines []string
	for i := range 60 {
		line := "line " + strings.Repeat("x", 4) + "\n"
		if i == 10 {
			baseLines = append(baseLines, "old line 10\n")
			newLines = append(newLines, "new line 10\n")
		} else {
			baseLines = append(baseLines, line)
			newLines = append(newLines, line)
		}
	}
	write(t, root, "long.txt", strings.Join(baseLines, ""))
	git("add", "long.txt")
	git("commit", "-m", "add long")
	write(t, root, "long.txt", strings.Join(newLines, ""))

	a, tt := testApp(t, root)
	until(t, tt, func() bool { return a.git.Peek() != nil && tt.HasExactText("long.txt") })
	click(t, tt, "long.txt")
	until(t, tt, func() bool { return a.current() != nil && a.current().edit.DiffBase != nil })

	d := a.current()
	st := d.edit
	snap := d.buffer.Snapshot()
	line10Off := snap.LineStart(10)
	line11Off := snap.LineStart(11)
	r10, ok := st.Rect(line10Off)
	if !ok {
		t.Fatal("line 10 rect unavailable")
	}
	box := a.activeEditor().Bounds()
	gutterPt := ui.Point{X: box.X + st.GutterWidth() - r10.H*.8 - 6, Y: box.Y + r10.Y + r10.H/2}
	tt.ClickAt(gutterPt)
	until(t, tt, func() bool { return tt.HasExactText(loc.GitStageHunk()) })
	tt.Frame()

	// The peek widget must be inserted inside the editor directly below line 10,
	// pushing line 11 down below the peek block (not docked at the top above the editor),
	// and fit tightly to its 2 unified diff rows (1 old + 1 new) without extra blank space.
	r10After, ok10 := st.Rect(line10Off)
	r11After, ok11 := st.Rect(line11Off)
	if !ok10 || !ok11 {
		t.Fatalf("missing line rects after peek: ok10=%v ok11=%v", ok10, ok11)
	}
	stageRect, ok := tt.Find(loc.GitStageHunk())
	if !ok {
		t.Fatal("stage hunk button not found")
	}
	stageY := stageRect.Y
	line10Bottom := box.Y + r10After.Y + r10After.H
	line11Top := box.Y + r11After.Y
	if stageY < line10Bottom-2 {
		t.Fatalf("peek header is above line 10 instead of below it: stageY=%v line10Bottom=%v editorTop=%v", stageY, line10Bottom, box.Y)
	}
	if line11Top <= stageY+20 {
		t.Fatalf("line 11 was not pushed below inline peek block: line11Top=%v stageY=%v", line11Top, stageY)
	}
	peekBlockH := line11Top - line10Bottom
	maxTightH := float32(34) + 2*r10After.H + 6
	if peekBlockH > maxTightH {
		t.Fatalf("inline peek has extra blank space: blockH=%v want <= %v (lineH=%v)", peekBlockH, maxTightH, r10After.H)
	}

	// Window blur -> focus triggers a Git refresh, which must keep the open inline peek intact.
	beforeStatus := a.git.Peek()
	tt.SetWindowActive(false)
	tt.Frame()
	tt.SetWindowActive(true)
	until(t, tt, func() bool { return a.git.Peek() != beforeStatus })
	tt.Frame()
	if d.gitEdit.preview.Peek() == nil || !tt.HasExactText(loc.GitStageHunk()) || !tt.HasExactText(loc.CmdRevertHunk()) {
		t.Fatalf("inline peek disappeared after window reactivate: preview=%v texts=%q", d.gitEdit.preview.Peek(), tt.Texts())
	}

	// Scrolling the editor moves the inline peek widget along with the document.
	scrollBefore := st.ScrollY()
	st.SetScrollY(scrollBefore + 60)
	tt.Frame()
	stageRectScrolled, ok := tt.Find(loc.GitStageHunk())
	if !ok {
		t.Fatal("stage hunk button disappeared after small scroll")
	}
	if delta := stageY - stageRectScrolled.Y; delta < 55 || delta > 65 {
		t.Fatalf("inline peek did not scroll with editor: beforeY=%v afterY=%v delta=%v", stageY, stageRectScrolled.Y, delta)
	}

	// Escape closes the inline peek when the editor is focused.
	tt.Key(0, ui.KeyEscape)
	until(t, tt, func() bool { return d.gitEdit.preview.Peek() == nil && !tt.HasExactText(loc.GitStageHunk()) })

	// Clicking the gutter opens it again, and clicking the same gutter toggles it closed.
	r10Now, _ := st.Rect(line10Off)
	togglePt := ui.Point{X: box.X + st.GutterWidth() - r10Now.H*.8 - 6, Y: box.Y + r10Now.Y + r10Now.H/2}
	tt.ClickAt(togglePt)
	until(t, tt, func() bool { return d.gitEdit.preview.Peek() != nil && tt.HasExactText(loc.GitStageHunk()) })
	tt.ClickAt(togglePt)
	until(t, tt, func() bool { return d.gitEdit.preview.Peek() == nil && !tt.HasExactText(loc.GitStageHunk()) })

	// Clicking Revert Change in the inline peek reverts only this hunk with undo support.
	tt.ClickAt(togglePt)
	until(t, tt, func() bool { return tt.HasExactText(loc.CmdRevertHunk()) })
	click(t, tt, loc.CmdRevertHunk())
	until(t, tt, func() bool { return strings.Contains(d.buffer.String(), "old line 10\n") })
	if d.gitEdit.preview.Peek() != nil {
		t.Fatal("peek did not close after reverting hunk")
	}
	tt.Key(ui.Cmd, ui.KeyZ)
	until(t, tt, func() bool { return strings.Contains(d.buffer.String(), "new line 10\n") })
}
