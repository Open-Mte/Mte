package app

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"

	"mte/internal/gitview"
	"mte/internal/settings"
)

func TestEditorPathIdentity(t *testing.T) {
	root := t.TempDir()
	write(t, root, "src/Note.txt", "on disk")
	path := filepath.Join(root, "src", "Note.txt")
	alias := filepath.Join(root, "src", "note.txt")
	_, err := os.Stat(alias)
	separate := os.IsNotExist(err)
	if separate {
		write(t, root, "src/note.txt", "other")
	} else if err != nil {
		t.Fatal(err)
	}
	a, tt, c := preferenceApp(t, root, settings.Store{})
	open := func(name string) {
		t.Helper()
		c.Post(func() { a.openFile(name, 0, 0) })
		tt.Frame()
		until(t, tt, func() bool { return !a.loading.Peek() && a.current() != nil })
	}
	open(alias)
	tt.Type("draft ")
	dirty := a.current()
	if !dirty.modified() {
		t.Fatal("missing edit")
	}
	open(path)
	change := []gitview.Change{{Path: "src/Note.txt", Status: "M"}}
	other := []gitview.Change{{Path: "src/note.txt", Status: "M"}}
	if a.unsavedGitFile(other) != dirty {
		t.Fatal("Git missed the nested dirty file")
	}
	if separate {
		if len(a.tabs.Peek()) != 2 || a.current() == dirty || a.unsavedGitFile(change) != nil {
			t.Fatal("distinct files must stay independent on a case-sensitive volume")
		}
		return
	}
	if len(a.tabs.Peek()) != 1 || a.current() != dirty || dirty.path != path || a.unsavedGitFile(change) != dirty {
		t.Fatalf("duplicate or unprotected buffer: tabs=%d path=%q", len(a.tabs.Peek()), dirty.path)
	}
	a.history.remember(path, false)
	a.history.remember(alias, false)
	if len(a.history.recent.Peek()) != 2 { // the workspace and one document
		t.Fatalf("duplicate history: %+v", a.history.recent.Peek())
	}
	tt.Key(ui.Cmd, ui.KeyS)
	until(t, tt, func() bool { return !dirty.modified() && !dirty.saving.Peek() })
	checkBytes(t, dirty, "draft on disk")
}

func TestVolumeRootContainsFiles(t *testing.T) {
	dir := t.TempDir()
	root := filepath.VolumeName(dir) + string(filepath.Separator)
	if !pathInside(dir, root) || pathInside(dir, "") || pathInside(dir+"-other", dir) {
		t.Fatalf("unexpected containment for root %q and directory %q", root, dir)
	}
}

func TestGitCommandsUseRepositoryPaths(t *testing.T) {
	root := t.TempDir()
	write(t, root, "src/docs/note.txt", "disk")
	a, tt, c := preferenceApp(t, root, settings.Store{})
	c.Post(func() { a.openFile(filepath.Join(root, "src", "docs", "note.txt"), 0, 0) })
	until(t, tt, func() bool { return a.current() != nil })
	changes := []gitview.Change{{Path: "src/docs/note.txt", Status: "M"}}
	a.git.Set(&gitview.Status{Branch: "main", Changes: changes})
	cmds := gitPalette(t, a, a.current())
	if cmds["打开更改"] == nil || cmds["暂存更改"] == nil {
		t.Fatal("native path did not match the Git path")
	}
	tt.Type("draft ")
	a.git.Set(&gitview.Status{Branch: "main", Changes: changes})
	cmds = gitPalette(t, a, a.current())
	if cmds["暂存更改"] != nil || cmds["放弃更改"] != nil || cmds["暂存所有更改"] != nil {
		t.Fatal("dirty file was not protected in the command palette")
	}
	if a.unsavedGitFile([]gitview.Change{{Path: "new.txt", OldPath: changes[0].Path, Status: "R"}}) == nil {
		t.Fatal("rename missed the unsaved source")
	}
}
