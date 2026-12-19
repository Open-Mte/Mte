package app

import (
	"os"
	"os/exec"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"

	"mte/internal/loc"
)

func mergeTestApp(t *testing.T) (*app, *ui.Tester, *document, *mergeEditor, func(...string) string) {
	t.Helper()
	root, git := gitWorkspace(t)
	git("switch", "-c", "incoming")
	write(t, root, "readme.md", "incoming\n")
	git("commit", "-am", "theirs")
	git("switch", "main")
	write(t, root, "readme.md", "current\n")
	git("commit", "-am", "ours")
	cmd := exec.CommandContext(t.Context(), "git", "merge", "incoming")
	cmd.Dir = root
	if cmd.Run() == nil {
		t.Fatal("expected conflict")
	}
	write(t, root, "unrelated.txt", "not selected")
	a, tt := sourceApp(t, root)
	tt.Resize(1170, 780)
	until(t, tt, func() bool { return tt.HasExactText(conflicts) })
	click(t, tt, "readme.md")
	until(t, tt, func() bool { return tt.HasExactText(loc.MergeOpen()) })
	d := a.current()
	click(t, tt, loc.MergeOpen())
	until(t, tt, func() bool { return d.merge.Peek() != nil && tt.HasExactText(loc.MergeResult()) })
	return a, tt, d, d.merge.Peek(), git
}

func TestMergeEditorInputsAndComplete(t *testing.T) {
	a, tt, d, m, git := mergeTestApp(t)
	if m.incoming.Buffer.String() != "incoming\n" || m.current.Buffer.String() != "current\n" || m.base.Buffer.String() != "base\n" {
		t.Fatal("incorrect stage mapping")
	}
	if m.left.Bounds().X >= m.right.Bounds().X || m.result.Bounds().Y <= m.left.Bounds().Y || m.result.Bounds().H < 100 || m.left.Bounds().H < 100 {
		t.Fatalf("invalid layout: left=%v right=%v result=%v", m.left.Bounds(), m.right.Bounds(), m.result.Bounds())
	}
	if a.menuAccelerator("workbench.reopenClosed", false) != "" {
		t.Fatal("menu captured merge shortcut")
	}
	original := d.buffer.String()
	tt.Key(ui.Cmd, ui.KeyEnter)
	if d.buffer.String() != original || !m.blocked() || git("ls-files", "-u") == "" {
		t.Fatal("unresolved merge was changed")
	}
	tt.Key(ui.Cmd|ui.Shift, ui.KeyT)
	if !m.incoming.Focused() {
		t.Fatalf("left input did not receive focus, UI: %q", tt.Texts())
	}
	tt.Type("ignored")
	tt.Key(ui.Cmd|ui.Shift, ui.KeyT)
	if !m.current.Focused() || m.incoming.Buffer.String() != "incoming\n" {
		t.Fatal("input not read-only or switch failed")
	}
	click(t, tt, loc.MergeShowBase())
	if !tt.HasExactText(loc.MergeBase()) {
		t.Fatal("missing ancestor")
	}
	click(t, tt, loc.MergeHideBase())
	click(t, tt, loc.GitAcceptBoth())
	if d.buffer.String() != "current\nincoming\n" {
		t.Fatal(d.buffer.String())
	}
	tt.Key(ui.Cmd, ui.KeyZ)
	until(t, tt, func() bool { return d.buffer.String() == original && m.blocked() })
	click(t, tt, loc.GitAcceptIncoming())
	d.edit.GoTo(editor.Pos{Line: 0, Col: len("incoming")})
	tt.Type(" edited")
	if d.buffer.String() != "incoming edited\n" {
		t.Fatal(d.buffer.String())
	}
	tt.Key(ui.Cmd, ui.KeyEnter)
	until(t, tt, func() bool { return d.merge.Peek() == nil })
	gitIdle(t, a, tt)
	if got := git("show", ":readme.md"); got != "incoming edited" {
		t.Fatal(got)
	}
	if git("ls-files", "-u") != "" || git("ls-files", "--", "unrelated.txt") != "" || git("log", "-1", "--format=%s") != "ours" {
		t.Fatal("wrong paths staged or merge committed")
	}
	if a.menuAccelerator("workbench.reopenClosed", false) == "" {
		t.Fatal("menu binding missing on exit")
	}
	if len(tt.Untracked()) > 0 || len(tt.StaticEffects()) > 0 {
		t.Fatal(tt.Untracked(), tt.StaticEffects())
	}
}

func TestMergeEditorStaleIndex(t *testing.T) {
	_, tt, d, m, git := mergeTestApp(t)
	raw, err := os.ReadFile(d.path)
	if err != nil {
		t.Fatal(err)
	}
	click(t, tt, loc.GitAcceptCurrent())
	git("reset", "--quiet", "HEAD", "--", "readme.md")
	tt.Key(ui.Cmd, ui.KeyEnter)
	until(t, tt, func() bool { return tt.HasText(loc.GitFileStatusChanged()) })
	if got, err := os.ReadFile(d.path); err != nil || string(got) != string(raw) || !d.modified() || d.merge.Peek() != m {
		t.Fatal("stale merge changed working tree")
	}
	click(t, tt, loc.MergeReturn())
	if d.merge.Peek() != nil || !strings.Contains(d.buffer.String(), "current") || !d.modified() {
		t.Fatal("return lost pending result")
	}
}

func TestMergeEditorScopeAndOverrides(t *testing.T) {
	a, tt, d, m, _ := mergeTestApp(t)
	if len(d.edit.LineBackgrounds) != 2 || len(m.current.LineBackgrounds) != 1 || len(m.incoming.LineBackgrounds) != 1 {
		t.Fatal("remount lost conflict highlights")
	}
	// Avoid a global Ctrl/Cmd+N opening an untitled file when a
	// merge-only two-stroke override owns the same first stroke.
	key := keyOf(ui.Cmd, ui.KeyN)
	key.second = ui.KeyShortcut{Mods: ui.Cmd, Key: ui.KeyT}
	if err := a.changeKey(keyRow{id: mergeSwitchID, index: 0}, key); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.menuAccelerator("workbench.newUntitled", false) != "" || a.menuAccelerator("workbench.reopenClosed", false) == "" {
		t.Fatal("native accelerators did not follow the remap")
	}
	tt.Key(ui.Cmd, ui.KeyN)
	tt.Key(ui.Cmd, ui.KeyT)
	if !m.incoming.Focused() || a.current() != d {
		t.Fatal("merge chord was not handled in its editor")
	}
	click(t, tt, loc.MergeReturn())
	tt.Key(ui.Cmd, ui.KeyN)
	if a.current() == d || !a.current().isUntitled() {
		t.Fatal("merge chord escaped into the workbench")
	}
	tt.Key(ui.Cmd, ui.KeyW)
	if a.current() != d {
		t.Fatal("lost original file")
	}
	if a.pref(mergeByDefault) != "false" {
		t.Fatal("default should be inline")
	}
	a.changePreference(userScope, mergeByDefault, "true")
	tt.Frame()
	click(t, tt, "readme.md")
	until(t, tt, func() bool { return d.merge.Peek() != nil && tt.HasExactText(loc.MergeResult()) })
}

func TestMergeEditorManualChangeAndExternalWrite(t *testing.T) {
	_, tt, d, m, git := mergeTestApp(t)
	d.edit.GoTo(editor.Pos{Line: 1})
	tt.Type("different ")
	until(t, tt, func() bool { return m.manual.Peek() })
	if !m.noChoice() {
		t.Fatal("would accept content different from the read-only input")
	}
	tt.Key(ui.Cmd, ui.KeyZ)
	until(t, tt, func() bool { return !m.noChoice() })
	click(t, tt, loc.GitAcceptIncoming())
	if err := os.WriteFile(d.path, []byte("external\n"), 0644); err != nil {
		t.Fatal(err)
	}
	tt.Key(ui.Cmd, ui.KeyEnter)
	until(t, tt, func() bool { return tt.HasExactText(loc.DiskCompare()) })
	got, err := os.ReadFile(d.path)
	if err != nil || string(got) != "external\n" || git("ls-files", "-u") == "" || d.merge.Peek() != m {
		t.Fatal("external version overwritten or staged")
	}
}
