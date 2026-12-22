package app

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/egoist/mygo/ui"

	"mte/internal/settings"
)

func TestStartPath(t *testing.T) {
	last, cwd := t.TempDir(), t.TempDir()
	write(t, cwd, "project/a.go", "package a")
	t.Chdir(cwd)
	cwd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	project := filepath.Join(cwd, "project")
	file := filepath.Join(project, "a.go")
	for _, tc := range []struct {
		args              []string
		saved, root, file string
	}{
		{nil, last, last, ""},
		{[]string{"-psn_0_1"}, last, last, ""},
		{[]string{"./project"}, last, project, ""},
		{[]string{"project/a.go"}, last, project, file},
		{nil, "", cwd, ""},
		{nil, file, cwd, ""},
		{nil, filepath.Join(last, "gone"), cwd, ""},
	} {
		h := newHistory(settings.Store{})
		h.lastDir = tc.saved
		root, file := h.startPath(tc.args)
		if root != tc.root || file != tc.file {
			t.Errorf("args=%q last=%q: got (%q, %q), want (%q, %q)", tc.args, tc.saved, root, file, tc.root, tc.file)
		}
	}
	t.Setenv("HOME", cwd)
	t.Setenv("USERPROFILE", cwd)
	if root, file := newHistory(settings.Store{}).startPath(nil); root != "" || file != "" {
		t.Fatalf("opened home without history: %q, %q", root, file)
	}
	h := newHistory(settings.Store{})
	h.remember(project, true)
	h.remember(file, false)
	h.startPath([]string{project})
	if got := h.recent.Peek(); len(got) != 2 || got[0].Path != project {
		t.Fatalf("explicit folder not promoted: %v", got)
	}
}

func TestWelcomeHistoryAcrossRestarts(t *testing.T) {
	first, second, externalDir := t.TempDir(), t.TempDir(), t.TempDir()
	store := settings.Store{Dir: t.TempDir()}
	write(t, first, "note.txt", "one")
	write(t, externalDir, "scratch.txt", "outside")
	outside := filepath.Join(externalDir, "scratch.txt")
	a, tt, _ := preferenceApp(t, first, store)
	openPreferenceFile(t, a, tt, "note.txt")
	// Opening a file inside the current workspace must not pollute app-level history.
	if got := a.history.recent.Peek(); len(got) != 1 || got[0].Path != first {
		t.Fatalf("workspace file recorded in recent history: %v", got)
	}
	tt.DropFiles(ui.Point{X: 500, Y: 300}, outside)
	until(t, tt, func() bool { return a.current() != nil && a.current().path == outside })
	tt.Type("edit")
	tt.DropFiles(ui.Point{X: 500, Y: 300}, second)
	click(t, tt, "取消")
	if a.history.lastDir != first || len(a.history.recent.Peek()) != 2 {
		t.Fatalf("cancelled switch recorded: %v", a.history.recent.Peek())
	}
	tt.DropFiles(ui.Point{X: 500, Y: 300}, second)
	click(t, tt, "不保存")
	if !tt.HasExactText("最近打开") || a.history.lastDir != second {
		t.Fatalf("missing history after switching: %q", tt.Texts())
	}
	click(t, tt, "重新打开 "+first)
	click(t, tt, "重新打开 "+outside)
	until(t, tt, func() bool { return a.current() != nil })
	if a.current().path != outside || a.current().preview.Peek() {
		t.Fatal("history did not reopen the selected file")
	}
	a.history.wait()
	h := newHistory(store)
	root, initial := h.startPath(nil)
	want := []settings.RecentPath{{Path: outside}, {Path: first, Dir: true}, {Path: second, Dir: true}}
	if root != first || initial != "" || !slices.Equal(h.recent.Peek(), want) {
		t.Fatalf("restart got %q, %q, %v", root, initial, h.recent.Peek())
	}

	restarted := newWorkbench(root, h)
	view := ui.NewTester(restarted.view, 1050, 680)
	defer view.Close()
	if !slices.Equal(h.recent.Peek(), want) || restarted.current() != nil {
		t.Fatal("restoring the directory reordered history or opened an editor")
	}
	for _, size := range []ui.Size{{Width: 1050, Height: 680}, {Width: 740, Height: 430}} {
		view.Resize(size.Width, size.Height)
		view.Frame()
		actions, left := view.Find("打开文件…")
		row, right := view.Find("重新打开 " + outside)
		if !left || !right || row.X < actions.X+actions.W || row.X+row.W > size.Width || row.Y+row.H > size.Height {
			t.Fatalf("history outside welcome area: %v, %v at %v", actions, row, size)
		}
	}
	click(t, view, "重新打开 "+second)
	if restarted.root.Peek() != second || h.recent.Peek()[0].Path != second {
		t.Fatal("recent folder did not become the current workspace")
	}
	if err := os.Remove(outside); err != nil {
		t.Fatal(err)
	}
	click(t, view, "重新打开 "+outside)
	if view.HasExactText("重新打开 "+outside) || restarted.root.Peek() != second || restarted.current() != nil {
		t.Fatal("stale history entry was retained or changed the workspace")
	}
	if len(view.Untracked()) != 0 || len(view.StaticEffects()) != 0 {
		t.Fatalf("invalid bindings: %v, %v", view.Untracked(), view.StaticEffects())
	}
}

func TestRecentHistoryGranularity(t *testing.T) {
	root, otherDir := t.TempDir(), t.TempDir()
	write(t, root, "a.txt", "alpha")
	write(t, root, "b.txt", "beta")
	write(t, otherDir, "standalone.txt", "outside")
	standalone := filepath.Join(otherDir, "standalone.txt")

	a, tt, c := preferenceApp(t, root, settings.Store{})
	openPreferenceFile(t, a, tt, "a.txt")
	openPreferenceFile(t, a, tt, "b.txt")
	// Switching tabs inside the workspace must not add files to recent history.
	openPreferenceFile(t, a, tt, "a.txt")
	openPreferenceFile(t, a, tt, "b.txt")
	if got := a.history.recent.Peek(); !slices.Equal(got, []settings.RecentPath{{Path: root, Dir: true}}) {
		t.Fatalf("workspace files polluted recent history: %+v", got)
	}
	if len(a.quick.recent) != 2 {
		t.Fatalf("workspace files missing from quick open recent: %v", a.quick.recent)
	}

	// Explicitly opening a file outside the workspace records it as a standalone entry.
	c.Post(func() { a.openPath(standalone) })
	until(t, tt, func() bool { return a.current() != nil && a.current().path == standalone })
	want := []settings.RecentPath{{Path: standalone}, {Path: root, Dir: true}}
	if got := a.history.recent.Peek(); !slices.Equal(got, want) {
		t.Fatalf("standalone file history: got %+v, want %+v", got, want)
	}

	// Switching between workspace and standalone tabs must not churn recent history.
	openPreferenceFile(t, a, tt, "a.txt")
	click(t, tt, "standalone.txt")
	until(t, tt, func() bool { return a.current() != nil && a.current().path == standalone })
	if got := a.history.recent.Peek(); !slices.Equal(got, want) {
		t.Fatalf("tab switch reordered recent history: %+v", got)
	}

	// Save As inside workspace does not record; Save As outside workspace does.
	inWorkspaceDest := filepath.Join(root, "copy.txt")
	a.saveDialog = func(string) (string, error) { return inWorkspaceDest, nil }
	openPreferenceFile(t, a, tt, "a.txt")
	tt.Key(ui.Cmd|ui.Shift, ui.KeyS)
	until(t, tt, func() bool { return a.current() != nil && a.current().path == inWorkspaceDest && !a.current().saving.Peek() })
	if got := a.history.recent.Peek(); !slices.Equal(got, want) {
		t.Fatalf("in-workspace Save As polluted recent history: %+v", got)
	}

	outsideDest := filepath.Join(otherDir, "exported.txt")
	a.saveDialog = func(string) (string, error) { return outsideDest, nil }
	tt.Key(ui.Cmd|ui.Shift, ui.KeyS)
	until(t, tt, func() bool { return a.current() != nil && a.current().path == outsideDest && !a.current().saving.Peek() })
	want = []settings.RecentPath{{Path: outsideDest}, {Path: standalone}, {Path: root, Dir: true}}
	if got := a.history.recent.Peek(); !slices.Equal(got, want) {
		t.Fatalf("outside Save As missing from recent history: got %+v, want %+v", got, want)
	}
}

func TestHistoryLimitAndRelocation(t *testing.T) {
	store := settings.Store{Dir: t.TempDir()}
	root := t.TempDir()
	h := newHistory(store)
	t.Cleanup(h.wait)
	h.remember(root, true)
	for i := range historyLimit + 2 {
		h.remember(filepath.Join(root, fmt.Sprint(i)), false)
	}
	h.remember(filepath.Join(root, "src/file.txt"), false)
	h.remember(filepath.Join(root, "src-other/file.txt"), false)
	h.relocate(filepath.Join(root, "src"), filepath.Join(root, "lib"))
	h.wait()
	got, err := store.LoadHistory()
	if err != nil || got.LastDir != root || len(got.Recent) != historyLimit ||
		got.Recent[0].Path != filepath.Join(root, "src-other/file.txt") || got.Recent[1].Path != filepath.Join(root, "lib/file.txt") {
		t.Fatalf("saved history: %v, %v", got, err)
	}
	h.relocate(filepath.Join(root, "lib"), "")
	if len(h.recent.Peek()) != historyLimit-1 {
		t.Fatal("deleted subtree retained")
	}
}
