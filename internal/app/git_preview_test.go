package app

import (
	"bytes"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"

	"mte/internal/gitview"
	"mte/internal/loc"
	"mte/internal/settings"
)

func testPNGBytes(t *testing.T, width, height int) []byte {
	t.Helper()
	var buf bytes.Buffer
	if err := png.Encode(&buf, image.NewRGBA(image.Rect(0, 0, width, height))); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func writeBytes(t *testing.T, root, rel string, data []byte) {
	t.Helper()
	full := filepath.Join(root, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(full), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(full, data, 0644); err != nil {
		t.Fatal(err)
	}
}

func TestGitImageChangesOpenPreviewDirectly(t *testing.T) {
	root, git := gitWorkspace(t)
	writeBytes(t, root, "old.png", testPNGBytes(t, 2, 2))
	writeBytes(t, root, "edited.png", testPNGBytes(t, 2, 2))
	write(t, root, "diagram.svg", `<svg viewBox="0 0 2 2"><rect width="2" height="2"/></svg>`)
	git("add", ".")
	git("commit", "-m", "add assets")

	if err := os.Remove(filepath.Join(root, "old.png")); err != nil {
		t.Fatal(err)
	}
	writeBytes(t, root, "edited.png", testPNGBytes(t, 4, 3))
	git("add", "edited.png")
	writeBytes(t, root, "edited.png", testPNGBytes(t, 6, 5))
	writeBytes(t, root, "website/assets/icon.png", testPNGBytes(t, 8, 4))
	write(t, root, "diagram.svg", `<svg viewBox="0 0 4 4"><rect width="4" height="4"/></svg>`)
	writeBytes(t, root, "blob.bin", []byte("bin\x00data"))

	a, tt, c := preferenceApp(t, root, settings.Store{})
	tt.Resize(1280, 900)
	tt.Key(ui.Cmd|ui.Shift, ui.KeyG)
	until(t, tt, func() bool { return tt.HasText("提交消息") && tt.HasExactText("icon.png") && tt.HasExactText("old.png") })
	// Collapse the timeline so every row in the changes list is clickable without scrolling.
	click(t, tt, "时间线")
	run := func(fn func()) {
		t.Helper()
		c.Post(fn)
		tt.Frame()
		gitIdle(t, a, tt)
	}

	// Clicking an untracked PNG opens the file directly in the image previewer.
	click(t, tt, "icon.png")
	gitIdle(t, a, tt)
	iconDoc := a.current()
	if iconDoc == nil || iconDoc.diff != nil || iconDoc.image == nil || iconDoc.isGitPreview() ||
		iconDoc.title() != "icon.png" || iconDoc.image.width != 8 || iconDoc.image.height != 4 {
		t.Fatalf("untracked png preview: doc=%+v", iconDoc)
	}
	if !tt.HasExactText("8 × 4 px") || !tt.HasExactText(loc.FilesImagePreview()) {
		t.Fatalf("missing image status info: %q", tt.Texts())
	}

	// Clicking the same working-tree image again reuses the existing tab.
	click(t, tt, "icon.png")
	gitIdle(t, a, tt)
	if len(a.tabs.Peek()) != 1 || a.current() != iconDoc {
		t.Fatalf("expected existing image tab to be reused, got %d tabs", len(a.tabs.Peek()))
	}

	// Clicking a deleted PNG previews the version from the index without diffing.
	click(t, tt, "old.png")
	gitIdle(t, a, tt)
	deletedDoc := a.current()
	if deletedDoc == nil || deletedDoc.diff != nil || deletedDoc.image == nil || !deletedDoc.isGitPreview() ||
		deletedDoc.title() != loc.FilesWorkingTreeTab("old.png") ||
		deletedDoc.image.width != 2 || deletedDoc.image.height != 2 {
		t.Fatalf("deleted png preview: doc=%+v", deletedDoc)
	}

	// Staged and working-tree versions of the same modified PNG open independently.
	stagedCh := gitview.Change{Path: "edited.png", Status: "M", Staged: true}
	workCh := gitview.Change{Path: "edited.png", Status: "M"}
	run(func() { a.openDiff(workCh) })
	workDoc := a.current()
	if workDoc == nil || workDoc.diff != nil || workDoc.image == nil || workDoc.isGitPreview() ||
		workDoc.title() != "edited.png" || workDoc.image.width != 6 || workDoc.image.height != 5 {
		t.Fatalf("working tree modified png preview: doc=%+v", workDoc)
	}

	run(func() { a.openDiff(stagedCh) })
	stagedDoc := a.current()
	if stagedDoc == nil || stagedDoc.diff != nil || stagedDoc.image == nil || !stagedDoc.isGitPreview() ||
		stagedDoc.title() != loc.FilesStagedTab("edited.png") ||
		stagedDoc.image.width != 4 || stagedDoc.image.height != 3 {
		t.Fatalf("staged modified png preview: doc=%+v", stagedDoc)
	}
	if len(a.tabs.Peek()) != 3 {
		t.Fatalf("expected icon.png, edited.png, and staged preview slot; got %d tabs", len(a.tabs.Peek()))
	}

	// Unstaging the active staged PNG transitions to the working-tree preview tab without leaving a stale tab.
	run(func() { a.unstage([]gitview.Change{stagedCh}) })
	until(t, tt, func() bool { return a.current() == workDoc })
	for _, tab := range a.tabs.Peek() {
		if tab.isGitPreview() && tab.change.Path == "edited.png" {
			t.Fatalf("stale staged image preview remained open after unstage: %+v", tab)
		}
	}

	// Text-based SVG still opens as a normal text diff.
	click(t, tt, "diagram.svg")
	gitIdle(t, a, tt)
	svgDoc := a.current()
	if svgDoc == nil || svgDoc.diff == nil || svgDoc.change.Path != "diagram.svg" {
		t.Fatalf("expected SVG to open text diff, got %+v", svgDoc)
	}

	// Unsupported binary files still fall back to the binary diff error without opening a tab.
	beforeTabs := len(a.tabs.Peek())
	click(t, tt, "blob.bin")
	gitIdle(t, a, tt)
	if len(a.tabs.Peek()) != beforeTabs || a.current() != svgDoc {
		t.Fatalf("unsupported binary should not open a tab: tabs=%d current=%+v", len(a.tabs.Peek()), a.current())
	}

	if len(tt.Untracked()) != 0 || len(tt.StaticEffects()) != 0 {
		t.Fatalf("reactivity: %v %v", tt.Untracked(), tt.StaticEffects())
	}
}

func TestGitCommitImagePreview(t *testing.T) {
	root, git := gitWorkspace(t)
	writeBytes(t, root, "banner.png", testPNGBytes(t, 3, 2))
	writeBytes(t, root, "removed.png", testPNGBytes(t, 5, 4))
	git("add", ".")
	git("commit", "-m", "first images")
	first := &gitview.Commit{Hash: git("rev-parse", "HEAD"), Subject: "first images"}

	writeBytes(t, root, "banner.png", testPNGBytes(t, 7, 6))
	git("rm", "removed.png")
	git("commit", "-am", "second images")
	second := &gitview.Commit{Hash: git("rev-parse", "HEAD"), Subject: "second images", Parents: []string{first.Hash}}

	// Deleting banner.png on disk must not break commit preview.
	if err := os.Remove(filepath.Join(root, "banner.png")); err != nil {
		t.Fatal(err)
	}

	a, tt, c := preferenceApp(t, root, settings.Store{})
	tt.Resize(1200, 800)
	until(t, tt, func() bool { return a.git.Peek() != nil })
	run := func(fn func()) {
		t.Helper()
		c.Post(fn)
		tt.Frame()
		gitIdle(t, a, tt)
	}

	run(func() { a.openCommitDiff(second, first.Hash, gitview.Change{Path: "banner.png", Status: "M"}) })
	d := a.current()
	if d == nil || d.diff != nil || d.image == nil || !d.isGitPreview() || d.commit != second ||
		d.title() != loc.FilesCommitTab("banner.png", second.Hash[:7]) ||
		d.image.width != 7 || d.image.height != 6 {
		t.Fatalf("commit modified image preview: %+v", d)
	}
	checkGitDiffTab(t, tt, d, first.Hash[:7]+" → "+second.Hash[:7])

	// Previewing a deleted image in the commit shows the parent's image in the history slot.
	run(func() { a.openCommitDiff(second, first.Hash, gitview.Change{Path: "removed.png", Status: "D"}) })
	del := a.current()
	if del == nil || del.diff != nil || del.image == nil || !del.isGitPreview() || del.commit != second ||
		del.image.width != 5 || del.image.height != 4 {
		t.Fatalf("commit deleted image preview: %+v", del)
	}
	if len(a.tabs.Peek()) != 1 {
		t.Fatalf("expected commit previews to reuse the history slot, got %d tabs", len(a.tabs.Peek()))
	}

	// Status refresh must keep immutable historical image previews intact.
	before := a.git.Peek()
	c.Post(a.readGit)
	until(t, tt, func() bool { return a.git.Peek() != before })
	if a.current() != del || del.image.width != 5 || del.image.height != 4 {
		t.Fatal("status refresh altered historical image preview")
	}

	if len(tt.Untracked()) != 0 || len(tt.StaticEffects()) != 0 {
		t.Fatalf("reactivity: %v %v", tt.Untracked(), tt.StaticEffects())
	}
}
