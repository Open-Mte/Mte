package app

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"

	"mte/internal/loc"
)

func init() {
	// Keep UI tests deterministic and identical between developer machines and
	// CI: do not auto-start host LSP binaries or mount live OS file watchers
	// unless a test explicitly configures a.lsp.envFunc or a.watchFiles.
	defaultLSPEnv = func() []string { return []string{"PATH="} }
	defaultWatchFiles = nil
}

func testApp(t *testing.T, root string) (*app, *ui.Tester) {
	t.Helper()
	a := newApp(root)
	tt := ui.NewTester(a.view, 1050, 680)
	t.Cleanup(func() {
		if u := tt.Untracked(); len(u) > 0 {
			t.Errorf("untracked reads: %v", u)
		}
		if u := tt.StaticEffects(); len(u) > 0 {
			t.Errorf("static effects: %v", u)
		}
		tt.Close()
	})
	return a, tt
}

func write(t *testing.T, root, path, text string) {
	t.Helper()
	p := filepath.Join(root, path)
	if err := os.MkdirAll(filepath.Dir(p), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(text), 0644); err != nil {
		t.Fatal(err)
	}
}

func click(t *testing.T, tt *ui.Tester, label string) {
	t.Helper()
	if err := tt.Click(label); err != nil {
		t.Fatalf("%v, UI: %q", err, tt.Texts())
	}
}

// Drive the virtual clock and process the real file workers' posted results.
// Pause briefly between polls so slow CI goroutines do not spin thousands of
// virtual frames (16ms each) and prematurely expire toasts or trigger timer storms.
func until(t *testing.T, tt *ui.Tester, ready func() bool) {
	t.Helper()
	deadline := time.Now().Add(4 * time.Second)
	for !ready() {
		if time.Now().After(deadline) {
			t.Fatalf("timeout, UI: %q", tt.Texts())
		}
		time.Sleep(time.Millisecond)
		tt.Frame()
	}
}

func TestEditSaveAndClose(t *testing.T) {
	root := t.TempDir()
	write(t, root, "src/a.go", "\ufeffpackage main\r\n")
	write(t, root, "b.txt", "other")
	a, tt := testApp(t, root)
	until(t, tt, func() bool { return tt.HasText("src") })
	click(t, tt, "src")
	until(t, tt, func() bool { return tt.HasText("a.go") })
	click(t, tt, "a.go")
	until(t, tt, func() bool { return a.current() != nil })
	d := a.current()
	if d.edit.Buffer.Language().Name != "Go" || !tt.HasText("CRLF") {
		t.Fatalf("failed preview: %q", tt.Texts())
	}
	tt.Type("// 你好\n")
	if !tt.HasText("未保存") || !tt.HasText("行 2，列 1") {
		t.Fatalf("dirty state: %q", tt.Texts())
	}
	tt.Key(ui.Cmd, ui.KeyZ)
	if d.edit.Buffer.Modified() || tt.HasText("未保存") {
		t.Fatal("undo did not clear unsaved state")
	}
	tt.Key(ui.Cmd|ui.Shift, ui.KeyZ)
	click(t, tt, "b.txt")
	until(t, tt, func() bool { return len(a.tabs.Peek()) == 2 })
	tt.Key(ui.Cmd, ui.KeyW)
	if a.current() != d || !d.edit.Buffer.Modified() {
		t.Fatal("lost edit on tab change")
	}
	tt.Key(ui.Cmd, ui.KeyS)
	until(t, tt, func() bool { return !d.saving.Peek() && !d.edit.Buffer.Modified() })
	data, err := os.ReadFile(d.path)
	if err != nil || string(data) != "\ufeff// 你好\r\npackage main\r\n" {
		t.Fatalf("save: %q, %v", data, err)
	}
	if tt.HasText("未保存") {
		t.Fatal("dirty marker after save")
	}
	tt.Type("X")
	tt.Key(ui.Cmd, ui.KeyW)
	click(t, tt, "取消")
	if a.current() != d || !d.edit.Buffer.Modified() {
		t.Fatal("cancel lost edits")
	}
	click(t, tt, "关闭 a.go")
	click(t, tt, "不保存")
	if a.current() != nil || !tt.HasText("按文件名查找") {
		t.Fatal("expected welcome")
	}
}

func TestEditorToolbarShortcuts(t *testing.T) {
	text := strings.Repeat("long line ", 40)
	_, tt, d := openStatusFile(t, "note.txt", text)
	for _, name := range []string{loc.FindInFile(), loc.WordWrap(), loc.Save()} {
		if _, ok := tt.AccessByRole(ui.RoleButton, name); ok {
			t.Errorf("unexpected editor button %q", name)
		}
	}
	toggleWrap := func() {
		if ui.Cmd == ui.Super {
			tt.Key(ui.Cmd, ui.KeyK)
			tt.Key(0, ui.KeyZ)
		} else {
			tt.Key(ui.Alt, ui.KeyZ)
		}
	}
	if d.edit.MaxScrollX() <= 0 {
		t.Fatal("expected the long line to overflow")
	}
	toggleWrap()
	if d.edit.MaxScrollX() != 0 {
		t.Fatal("wrap shortcut did not fit the line to the editor")
	}
	toggleWrap()
	if d.edit.MaxScrollX() <= 0 || d.modified() || d.edit.Buffer.String() != text {
		t.Fatal("toggling wrap should restore horizontal scrolling without editing the file")
	}
}

func TestSearchAndJump(t *testing.T) {
	root := t.TempDir()
	write(t, root, "pkg/foo.go", "package foo\n// 中文 Needle\n")
	write(t, root, "pkg/bar.go", "package bar")
	a, tt := testApp(t, root)
	tt.Key(ui.Cmd, ui.KeyP)
	tt.Type("FOO.")
	tt.Advance(150 * time.Millisecond)
	until(t, tt, func() bool { return tt.HasText("1 条结果") })
	tt.Key(0, ui.KeyEnter)
	until(t, tt, func() bool { return a.current() != nil })
	d := a.current()
	if d.title() != "foo.go" {
		t.Fatal(d.title())
	}
	tt.Key(ui.Cmd|ui.Shift, ui.KeyF)
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("needle")
	tt.Advance(150 * time.Millisecond)
	until(t, tt, func() bool { return tt.HasText("// 中文 Needle") })
	click(t, tt, "// 中文 Needle")
	if got := d.edit.CursorPos(); got != (editor.Pos{Line: 1, Col: len("// 中文 ")}) || len(a.tabs.Peek()) != 1 || !tt.HasText("行 2，列 7") {
		t.Fatalf("failed search jump: %v, %q", got, tt.Texts())
	}
	d.edit.GoTo(editor.Pos{})
	tt.Type("// new line\n")
	until(t, tt, func() bool { return tt.HasExactText(":3") })
	click(t, tt, "// 中文 Needle")
	if d.edit.CursorPos().Line != 2 || !d.modified() {
		t.Fatal("search did not follow unsaved lines")
	}
	tt.Key(ui.Cmd, ui.KeyB)
	if !a.hidden.Peek() {
		t.Fatal("sidebar remains visible")
	}
	tt.Key(ui.Cmd|ui.Shift, ui.KeyE)
	tt.Resize(740, 430)
	until(t, tt, func() bool { return tt.HasText("文件树") })
	tt.Key(ui.Cmd, ui.KeyF)
	tt.Type("Needle")
	if count, _ := d.edit.FindMatches(); count != 1 {
		t.Fatalf("find count: %d", count)
	}
}

func TestGitDiff(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git unavailable")
	}
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	root := t.TempDir()
	write(t, root, "file.go", "package old\n")
	for _, args := range [][]string{{"init", "-b", "test"}, {"add", "file.go"}, {"-c", "user.name=test", "-c", "user.email=test@example.invalid", "commit", "-m", "base"}} {
		cmd := exec.CommandContext(t.Context(), "git", args...)
		cmd.Dir = root
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatal(err, string(out))
		}
	}
	write(t, root, "file.go", "package newer\n")
	a, tt := testApp(t, root)
	tt.Resize(1380, 800)
	click(t, tt, "源代码管理")
	until(t, tt, func() bool { return tt.HasText("Git 更改") && tt.HasText("file.go") })
	click(t, tt, "file.go")
	until(t, tt, func() bool { return a.current() != nil })
	d := a.current()
	if d.diff == nil || d.diff.Editable || !tt.HasText("只读差异") {
		t.Fatalf("diff: %q", tt.Texts())
	}
	tt.Key(ui.Cmd, ui.KeyF)
	if !d.diff.BarOpen() || !tt.Focused("查找") {
		t.Fatal("find shortcut did not open the diff search bar")
	}
	tt.Key(0, ui.KeyEscape)
	chooseGitDiffLayout(t, tt, loc.GitInline())
	refresh := func() {
		t.Helper()
		click(t, tt, loc.SearchPreviewMore())
		chooseExplorerItem(t, tt, loc.GitRefreshDiff())
	}
	tt.Type("x")
	if d.diff.Layout != editor.DiffUnified || d.diff.New.String() != "package newer\n" || d.diff.Old.String() != "package old\n" {
		t.Fatal("diff text or layout")
	}
	if err := os.Remove(filepath.Join(root, "file.go")); err != nil {
		t.Fatal(err)
	}
	refresh()
	until(t, tt, func() bool { return a.current() != nil && a.current().change.Status == "D" })
	if a.current().diff.New.Len() != 0 || a.current().diff.Layout != editor.DiffUnified {
		t.Fatal("deletion refresh")
	}
	write(t, root, "file.go", "package restored\n")
	refresh()
	until(t, tt, func() bool { return a.current() != nil && a.current().diff.New.String() == "package restored\n" })
	click(t, tt, "打开工作区文件")
	until(t, tt, func() bool { return a.current().edit != nil })
	if len(a.tabs.Peek()) != 2 {
		t.Fatal("expected diff and editor tabs")
	}
	tt.Key(ui.Cmd, ui.KeyW)
	write(t, root, "file.go", "package old\n")
	refresh()
	until(t, tt, func() bool { return a.current() == nil && a.git.Peek() != nil && len(a.git.Peek().Changes) == 0 })
}

func TestExternalChangeAndWorkspaceGuard(t *testing.T) {
	root := t.TempDir()
	next := t.TempDir()
	write(t, root, "note.txt", "original")
	a, tt := testApp(t, root)
	until(t, tt, func() bool { return tt.HasText("note.txt") })
	click(t, tt, "note.txt")
	until(t, tt, func() bool { return a.current() != nil })
	tt.Type("edit")
	write(t, root, "note.txt", "changed")
	tt.Key(ui.Cmd, ui.KeyS)
	until(t, tt, func() bool { return tt.HasText("保存失败") })
	if !a.current().edit.Buffer.Modified() {
		t.Fatal("unsaved edits lost")
	}
	tt.DropFiles(ui.Point{X: 560, Y: 340}, next)
	click(t, tt, "取消")
	if a.root.Peek() != root {
		t.Fatal("switched on cancel")
	}
	tt.DropFiles(ui.Point{X: 560, Y: 340}, next)
	click(t, tt, "不保存")
	if a.root.Peek() != next || a.current() != nil {
		t.Fatal("failed to switch")
	}
}

func TestSaveCleanPreview(t *testing.T) {
	for _, action := range []string{"shortcut", "palette"} {
		t.Run(action, func(t *testing.T) {
			root := t.TempDir()
			write(t, root, "a.txt", "first")
			write(t, root, "b.txt", "second")
			a, tt := testApp(t, root)
			d := openPreferenceFile(t, a, tt, "a.txt")
			if !d.preview.Peek() || d.modified() {
				t.Fatal("expected an unmodified preview")
			}
			before, err := os.Stat(d.path)
			if err != nil {
				t.Fatal(err)
			}
			switch action {
			case "shortcut":
				tt.Key(ui.Cmd, ui.KeyS)
			case "palette":
				tt.Key(ui.Cmd|ui.Shift, ui.KeyP)
				tt.Type("save")
				if _, ok := tt.AccessByRole(ui.RoleListItem, "文件：保存"); !ok {
					t.Fatal("missing Save command for preview")
				}
				tt.Key(0, ui.KeyEnter)
				until(t, tt, func() bool { return !a.quick.open.Peek() && !d.preview.Peek() })
			}
			if a.current() != d || d.preview.Peek() || d.modified() || d.saving.Peek() {
				t.Fatal("save should keep the clean tab open without starting a write")
			}
			if after, err := os.Stat(d.path); err != nil || !os.SameFile(before, after) || !before.ModTime().Equal(after.ModTime()) {
				t.Fatal("save rewrote an unmodified file", err)
			}
			if d.canSave() {
				t.Fatal("save should be disabled after keeping an unmodified tab open")
			}
			next := openPreferenceFile(t, a, tt, "b.txt")
			if len(a.tabs.Peek()) != 2 || a.tabs.Peek()[0] != d || !next.preview.Peek() {
				t.Fatal("opening the next preview replaced the saved tab")
			}
		})
	}
}

func TestPreviewPinAndSaveAll(t *testing.T) {
	root := t.TempDir()
	next := t.TempDir()
	for _, p := range []string{"a.txt", "b.txt", "c.txt"} {
		write(t, root, p, p)
	}
	a, tt := testApp(t, root)
	until(t, tt, func() bool { return tt.HasText("a.txt") })
	selectFile := func(path string) *document {
		t.Helper()
		click(t, tt, path)
		until(t, tt, func() bool { return a.current() != nil && a.current().title() == path })
		return a.current()
	}
	first := selectFile("a.txt")
	if !first.preview.Peek() {
		t.Fatal("single click should preview")
	}
	b := selectFile("b.txt")
	if len(a.tabs.Peek()) != 1 || !b.preview.Peek() {
		t.Fatal("preview was not reused")
	}
	pos, ok := tt.Find("b.txt")
	if !ok {
		t.Fatal("missing file")
	}
	tt.ClickCount(pos.Center(), 2)
	if b.preview.Peek() {
		t.Fatal("double click should pin")
	}
	tt.Type("B")
	c := selectFile("c.txt")
	tt.Type("C")
	if c.preview.Peek() || len(a.tabs.Peek()) != 2 {
		t.Fatal("edit should pin preview")
	}
	tt.DropFiles(ui.Point{X: 500, Y: 300}, next)
	click(t, tt, loc.SaveAll())
	until(t, tt, func() bool { return a.root.Peek() == next })
	for _, path := range []string{"b.txt", "c.txt"} {
		data, err := os.ReadFile(filepath.Join(root, path))
		if err != nil || string(data) != map[string]string{"b.txt": "Bb.txt", "c.txt": "Cc.txt"}[path] {
			t.Fatal("save before switch", path, string(data), err)
		}
	}
	if len(a.tabs.Peek()) != 0 || len(a.pending) != 0 {
		t.Fatal("tabs retained")
	}
}

func TestGuardRechecksCleanTabs(t *testing.T) {
	root, next := t.TempDir(), t.TempDir()
	write(t, root, "a.txt", "a")
	write(t, root, "b.txt", "b")
	a, tt := testApp(t, root)
	until(t, tt, func() bool { return tt.HasText("a.txt") })
	click(t, tt, "a.txt")
	until(t, tt, func() bool { return a.current() != nil })
	tt.Type("edited")
	click(t, tt, "b.txt")
	until(t, tt, func() bool { return len(a.tabs.Peek()) == 2 })
	b := a.current()
	tt.DropFiles(ui.Point{X: 500, Y: 300}, next)
	if len(a.pending) != 1 || a.pending[0] == b {
		t.Fatal("wrong initial save list")
	}
	// Introduce an edit outside the original save list before the
	// completion callback. The workspace switch must ask again.
	b.edit.Insert("keep")
	click(t, tt, "保存")
	until(t, tt, func() bool { return a.confirm.Peek() && len(a.pending) == 1 && a.pending[0] == b })
	click(t, tt, "取消")
	if a.root.Peek() != root || b.edit.Buffer.String() != "keepb" {
		t.Fatal("lost intervening edit")
	}
}
