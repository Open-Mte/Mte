package app

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"

	"mte/internal/settings"
)

func TestWelcomeClearHistory(t *testing.T) {
	for _, size := range []ui.Size{{Width: 1050, Height: 680}, {Width: 740, Height: 430}} {
		t.Run(fmt.Sprintf("%gx%g", size.Width, size.Height), func(t *testing.T) {
			testWelcomeClearHistory(t, size)
		})
	}
}

func testWelcomeClearHistory(t *testing.T, size ui.Size) {
	root, outsideDir := t.TempDir(), t.TempDir()
	store := settings.Store{Dir: t.TempDir()}
	write(t, root, "note.txt", "keep this")
	write(t, outsideDir, "scratch.txt", "outside")
	path := filepath.Join(root, "note.txt")
	outside := filepath.Join(outsideDir, "scratch.txt")
	a, tt, c := preferenceApp(t, root, store)
	tt.Resize(size.Width, size.Height)
	layout := func() [2]ui.Rect {
		t.Helper()
		button, left := tt.Find("打开文件…")
		title, right := tt.Find("最近打开")
		if !left || !right || title.X < button.X+button.W {
			t.Fatalf("expected two welcome columns: button=%v title=%v", button, title)
		}
		return [2]ui.Rect{button, title}
	}
	openPreferenceFile(t, a, tt, "note.txt")
	c.Post(func() { a.openPath(outside) })
	until(t, tt, func() bool { return a.current() != nil && a.current().path == outside })
	tt.Key(ui.Cmd, ui.KeyW)
	tt.Key(ui.Cmd, ui.KeyW)
	tt.Frame() // Apply the remounted page's measured width before taking the baseline.
	before := layout()
	if tt.HasExactText("重新打开 "+path) || !tt.HasExactText("重新打开 "+outside) || !tt.HasExactText("重新打开 "+root) || tt.HasExactText("暂无历史记录") {
		t.Fatalf("expected workspace folder and standalone file only: %q", tt.Texts())
	}

	click(t, tt, "清除历史记录")
	if after := layout(); after != before {
		t.Fatalf("clearing history moved the welcome columns: %v -> %v", before, after)
	}
	if tt.HasExactText("清除历史记录") || !tt.HasExactText("暂无历史记录") || len(a.history.recent.Peek()) != 0 {
		t.Fatalf("expected empty recent list without a clear button: %q", tt.Texts())
	}
	if a.root.Peek() != root || a.history.lastDir != root || a.current() != nil {
		t.Fatal("clearing history changed the workspace")
	}
	a.history.wait()
	h, err := store.LoadHistory()
	if err != nil || h.LastDir != root || len(h.Recent) != 0 {
		t.Fatalf("saved history: %+v, %v", h, err)
	}
	if data, err := os.ReadFile(path); err != nil || string(data) != "keep this" {
		t.Fatalf("clearing history changed the file: %q, %v", data, err)
	}

	// The file stays searchable, but no longer appears under recent files.
	tt.Key(ui.Cmd, ui.KeyP)
	until(t, tt, func() bool { return tt.HasExactText("工作区文件") })
	if _, ok := tt.AccessByRole(ui.RoleListItem, "note.txt"); !ok || len(a.quick.recent) != 0 {
		t.Fatalf("expected note.txt in workspace results and no Quick Open history: %q", tt.Texts())
	}
	tt.Key(0, ui.KeyEscape)
	openPreferenceFile(t, a, tt, "note.txt")
	tt.Key(ui.Cmd, ui.KeyW)
	tt.Frame()
	if !tt.HasExactText("暂无历史记录") || tt.HasExactText("重新打开 "+path) {
		t.Fatalf("workspace file repopulated recent history: %q", tt.Texts())
	}
	c.Post(func() { a.openPath(outside) })
	until(t, tt, func() bool { return a.current() != nil && a.current().path == outside })
	tt.Key(ui.Cmd, ui.KeyW)
	tt.Frame()
	if layout() != before || tt.HasExactText("暂无历史记录") || !tt.HasExactText("清除历史记录") ||
		!tt.HasExactText("重新打开 "+outside) || tt.HasExactText("重新打开 "+root) {
		t.Fatalf("expected only the reopened standalone file: %q", tt.Texts())
	}
	if len(tt.Untracked()) != 0 || len(tt.StaticEffects()) != 0 {
		t.Fatal(tt.Untracked(), tt.StaticEffects())
	}
}
