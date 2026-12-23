package app

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"mte/internal/loc"
	"mte/internal/settings"
	"mte/internal/textfile"
)

func TestUntitledFirstSave(t *testing.T) {
	a, tt := testApp(t, "")
	tt.Key(ui.Cmd, ui.KeyN)
	d := a.current()
	if !d.isUntitled() || d.modified() || d.preview.Peek() || !d.canSave() || !d.edit.Focused() {
		t.Fatal("new text file should be an empty focused editor", tt.Texts())
	}
	tt.Type("package main")
	tt.Key(ui.Cmd, ui.KeyN)
	if !a.current().isUntitled() || d.path == a.current().path || len(a.tabs.Peek()) != 2 || len(a.history.recent.Peek()) != 0 || len(a.quick.recent) != 0 {
		t.Fatal("drafts require distinct labels and must not become recent paths", tt.Texts())
	}
	tt.Key(ui.Cmd, ui.KeyW)
	if a.current() != d || !d.modified() || a.confirm.Peek() {
		t.Fatal("closing an untouched draft should return to the previous one")
	}
	dest := filepath.Join(t.TempDir(), "main.go")
	a.saveDialog = func(defaultName string) (string, error) {
		if filepath.Base(defaultName) != d.path {
			t.Errorf("unexpected suggested name %q", defaultName)
		}
		return dest, nil
	}
	tt.Key(ui.Cmd, ui.KeyS)
	until(t, tt, func() bool { return a.current() != nil && a.current().path == dest && !d.saving.Peek() })
	saved := a.current()
	if saved.isUntitled() || saved.modified() || saved.edit != d.edit || saved.language.Peek() != a.languageNamed("Go") ||
		a.history.recent.Peek()[0].Path != dest || a.quick.recent[0] != dest {
		t.Fatal("draft was not converted into a regular document", tt.Texts())
	}
	checkBytes(t, saved, "package main")
	tt.Key(ui.Cmd, ui.KeyZ)
	if !saved.modified() || saved.edit.Buffer.String() != "" {
		t.Fatal("first save lost undo history or focus")
	}
	tt.Key(ui.Cmd, ui.KeyS)
	until(t, tt, func() bool { return !saved.modified() && !saved.saving.Peek() })
	checkBytes(t, saved, "")
}

func TestSaveAsSharedDocument(t *testing.T) {
	a, tt, d := openStatusFile(t, "old.txt", "\ufeffbody\r\n")
	path := filepath.Join(a.root.Peek(), "new.txt")
	tt.Type("draft ")
	tt.Key(ui.Cmd, ui.KeyBackslash)
	other := a.current()
	other.edit.Select(0, 2)
	a.saveDialog = func(s string) (string, error) {
		if s != d.path {
			t.Errorf("wrong initial path %q", s)
		}
		return path, nil
	}
	tt.Key(ui.Cmd|ui.Shift, ui.KeyS)
	until(t, tt, func() bool { return a.current().path == path && !d.saving.Peek() })
	views := a.tabs.viewsOf(d)
	if len(views) != 2 || views[0].path != path || views[1].path != path || views[0].edit != d.edit ||
		views[1].edit != other.edit || a.current().edit.SelectedText() != "dr" || d.modified() {
		t.Fatal("Save As failed to preserve shared document and view-local state")
	}
	checkBytes(t, d, "\ufeffbody\r\n")
	checkBytes(t, a.current(), "\ufeffdraft body\r\n")
	tt.Type("DR")
	tt.Key(ui.Cmd, ui.KeyS)
	until(t, tt, func() bool { return !a.current().modified() && !a.current().saving.Peek() })
	checkBytes(t, d, "\ufeffbody\r\n")
	checkBytes(t, a.current(), "\ufeffDRaft body\r\n")
}

func TestSaveAllWithSharedDraft(t *testing.T) {
	a, tt, d := openStatusFile(t, "a.txt", "a")
	tt.Type("edited ")
	tt.Key(ui.Cmd, ui.KeyN)
	tt.Type("draft")
	tt.Key(ui.Cmd, ui.KeyBackslash)
	path := filepath.Join(a.root.Peek(), "b.txt")
	calls := make(chan string, 3)
	a.saveDialog = func(s string) (string, error) {
		calls <- s
		return path, nil
	}
	if runtime.GOOS == "darwin" {
		tt.Key(ui.Cmd|ui.Alt, ui.KeyS)
	} else {
		tt.Key(ui.Cmd, ui.KeyK)
		tt.Key(0, ui.KeyS)
	}
	until(t, tt, func() bool { return a.current().path == path && !hasChanges(a.tabs.Peek()) })
	if len(calls) != 1 || filepath.Dir(<-calls) != a.root.Peek() || a.canSaveAll() || len(a.tabs.viewsOf(a.current())) != 2 {
		t.Fatal("expected a single save per resource and no pending edits")
	}
	checkBytes(t, d, "edited a")
	checkBytes(t, a.current(), "draft")
}

func TestDraftSaveDuringClose(t *testing.T) {
	a, tt := testApp(t, t.TempDir())
	tt.Key(ui.Cmd, ui.KeyN)
	tt.Type("unsaved")
	d := a.current()
	dest := filepath.Join(a.root.Peek(), "draft.txt")
	for _, path := range []string{"", filepath.Join(dest, "missing"), dest} {
		a.saveDialog = func(string) (string, error) { return path, nil }
		tt.Key(ui.Cmd, ui.KeyW)
		if !a.confirm.Peek() {
			t.Fatal("missing save confirmation")
		}
		click(t, tt, loc.Save())
		until(t, tt, func() bool { return !a.confirm.Peek() && !d.saving.Peek() })
		if path == dest {
			if a.current() != nil || len(a.tabs.Peek()) != 0 {
				t.Fatal("successful Save As must close the replacement tab", tt.Texts())
			}
		} else if a.current() != d || !d.isUntitled() || !d.modified() || d.edit.Buffer.String() != "unsaved" {
			t.Fatal("cancel or failed save lost edits")
		}
	}
	data, err := os.ReadFile(dest)
	if err != nil || string(data) != "unsaved" {
		t.Fatal("unexpected saved content", string(data), err)
	}
}

func TestSaveAsOpenTargetAndNameCollision(t *testing.T) {
	root := t.TempDir()
	name := loc.UntitledName("1")
	write(t, root, name, "on disk")
	a, tt, c := preferenceApp(t, root, settings.Store{})
	d := openPreferenceFile(t, a, tt, name)
	tt.Key(ui.Cmd, ui.KeyN)
	draft := a.current()
	tt.Type("new")
	a.saveDialog = func(string) (string, error) { return d.path, nil }
	c.Post(a.saveAsCurrent)
	until(t, tt, func() bool { return tt.HasText(loc.SaveTargetOpen(name)) })
	if !draft.isUntitled() || !draft.modified() || d.modified() || d.edit.Buffer.String() != "on disk" {
		t.Fatal("another open buffer was replaced")
	}
	checkBytes(t, d, "on disk")
}

func TestSaveMultipleDraftsCancelClose(t *testing.T) {
	a, tt, c := preferenceApp(t, t.TempDir(), settings.Store{})
	tt.Key(ui.Cmd, ui.KeyN)
	tt.Type("first")
	first := a.current()
	tt.Key(ui.Cmd, ui.KeyN)
	tt.Type("second")
	second := a.current()
	tt.Key(ui.Cmd, ui.KeyN)
	keep := a.current()
	firstPath := filepath.Join(a.root.Peek(), "first.txt")
	canceled := make(chan struct{}, 1)
	a.saveDialog = func(s string) (string, error) {
		if filepath.Base(s) == first.path {
			return firstPath, nil
		}
		canceled <- struct{}{}
		return "", nil
	}
	c.Post(func() { a.closeOthers(keep) })
	until(t, tt, func() bool { return a.confirm.Peek() })
	if len(a.pending) != 2 {
		t.Fatal("both edited drafts require confirmation")
	}
	click(t, tt, loc.SaveAll())
	until(t, tt, func() bool { return len(canceled) != 0 && !second.saving.Peek() })
	if len(a.tabs.Peek()) != 3 || a.current() != keep || first.modified() || !second.modified() || !second.isUntitled() {
		t.Fatal("cancel should leave every tab open and preserve the remaining edits")
	}
	checkBytes(t, a.tabs.Peek()[0], "first")
	if a.tabs.Peek()[0].path != firstPath || second.edit.Buffer.String() != "second" {
		t.Fatal("saved document or pending draft was lost")
	}
}

func TestOpenAndSaveFileAbove8MiB(t *testing.T) {
	body := strings.Repeat("0123456789abcdef\n", (9<<20)/17)
	a, tt, d := openStatusFile(t, "large.txt", body)
	if !tt.HasExactText(formatSize(len(body))) {
		t.Fatalf("missing large file size %q in status bar: %v", formatSize(len(body)), tt.Texts())
	}
	tt.Type("prefix:")
	tt.Key(ui.Cmd, ui.KeyS)
	until(t, tt, func() bool { return !d.modified() && !d.saving.Peek() })
	got, err := os.ReadFile(d.path)
	if err != nil {
		t.Fatal(err)
	}
	want := "prefix:" + body
	if string(got) != want {
		t.Fatalf("saved len = %d, want %d", len(got), len(want))
	}
	if a.current() != d {
		t.Fatal("expected large file tab to remain active")
	}
}

func TestLargeFileAutoDegradationAndPreviewGuard(t *testing.T) {
	// Over largeFileOptimizeLines keeps incremental syntax highlighting while
	// disabling expensive per-line editor features (bracket colors, soft wrap).
	body := strings.Repeat("var x = 1\n", largeFileOptimizeLines+10)
	a := newApp(t.TempDir())
	a.prefs.layers[userScope].Set(settings.Values{wordWrap: "true"})
	d := a.textDocument(filepath.Join(a.root.Peek(), "huge.go"), body, textfile.Untitled(textfile.UTF8))
	a.initTextDocument(d, nil)
	if d.edit.Buffer.Language() == nil || d.edit.Buffer.Language().Name != "Go" {
		t.Fatalf("large file should keep syntax highlighting, got %v", d.edit.Buffer.Language())
	}
	if d.edit.BracketColors {
		t.Fatal("large file should disable bracket colors")
	}
	if d.edit.SoftWrap {
		t.Fatal("large file should disable default soft wrap")
	}

	// Markdown preview > maxMarkdownPreviewBytes (16 MiB) shows the paused hint instead of rendering.
	bigMD := strings.Repeat("# heading\n", maxMarkdownPreviewBytes/10+10)
	mdDoc := a.textDocument(filepath.Join(a.root.Peek(), "big.md"), bigMD, textfile.Untitled(textfile.UTF8))
	a.initTextDocument(mdDoc, nil)
	tt := ui.NewTester(func() {
		a.previewPage(mdDoc)
	}, 640, 400)
	tt.Frame()
	if !tt.HasText(loc.FilesPreviewTooLarge()) {
		t.Fatalf("expected large markdown preview guard hint, got %q", tt.Texts())
	}

	// SVG preview is not restricted by maxMarkdownPreviewBytes.
	bigSVG := `<svg viewBox="0 0 10 10">` + strings.Repeat("<!--pad-->", (maxMarkdownPreviewBytes/10)+10) + `<rect width="10" height="10"/></svg>`
	svgDoc := a.textDocument(filepath.Join(a.root.Peek(), "big.svg"), bigSVG, textfile.Untitled(textfile.UTF8))
	a.initTextDocument(svgDoc, nil)
	svgTT := ui.NewTester(func() {
		a.previewPage(svgDoc)
	}, 640, 400)
	svgTT.Frame()
	if svgTT.HasText(loc.FilesPreviewTooLarge()) {
		t.Fatalf("large SVG preview should not be paused, got %q", svgTT.Texts())
	}
}

func TestSaveEndsUndoGroupAndGoToLineDisablesIME(t *testing.T) {
	a, tt, d := openStatusFile(t, "note.txt", "base\n")
	// Type before save, save immediately, then type again within the 300ms merge window.
	tt.Type("A")
	tt.Key(ui.Cmd, ui.KeyS)
	until(t, tt, func() bool { return !d.modified() && !d.saving.Peek() })
	tt.Type("B")
	if got := d.edit.Buffer.String(); got != "ABbase\n" {
		t.Fatalf("buffer = %q", got)
	}
	// Undo once must revert only the post-save edit ("B"), returning cleanly to saved state.
	tt.Key(ui.Cmd, ui.KeyZ)
	if got := d.edit.Buffer.String(); got != "Abase\n" || d.modified() {
		t.Fatalf("after undo post-save typing: buf=%q modified=%v", got, d.modified())
	}

	// Opening Go To Line (:) disables IME on the Quick Open input; clearing ":" re-enables it.
	tt.Key(ui.Ctrl, ui.KeyG)
	if active, noIME := tt.TextInputActive(); !active || !noIME {
		t.Fatalf("Go To Line input: active=%v noIME=%v, want true/true", active, noIME)
	}
	tt.Key(0, ui.KeyBackspace)
	if active, noIME := tt.TextInputActive(); !active || noIME {
		t.Fatalf("Quick Open file search input: active=%v noIME=%v, want true/false", active, noIME)
	}
	_ = a
}
