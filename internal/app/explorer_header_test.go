package app

import (
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"

	"mte/internal/loc"
)

func TestExplorerRootHover(t *testing.T) {
	root := filepath.Join(t.TempDir(), "long-workspace-name-that-needs-to-shrink")
	write(t, root, "existing.txt", "keep")
	a, tt := testApp(t, root)
	until(t, tt, func() bool { return tt.HasExactText("existing.txt") })
	labels := []string{loc.FilesNewFileMenu(), loc.FilesNewFolderMenu(), loc.Refresh(), loc.SearchCollapse()}
	for _, width := range []float32{190, 252, 520} {
		a.width.Set(width)
		tt.Frame()
		if err := tt.Hover(loc.FilesWorkspaceFolder()); err != nil {
			t.Fatal(err)
		}
		title, _ := tt.Find(loc.FilesWorkspaceFolder())
		right := title.X + title.W
		for _, label := range labels {
			if err := tt.Hover(label); err != nil {
				t.Fatal(err)
			}
			button, ok := tt.Find(label)
			if !ok || button.Center().Y != title.Center().Y || button.X < right || button.X+button.W > title.X+width {
				t.Fatalf("width %v: %q at %v does not fit beside %v", width, label, button, title)
			}
			right = button.X + button.W
		}
		if err := tt.Hover("existing.txt"); err != nil {
			t.Fatal(err)
		}
		for _, label := range labels {
			if tt.HasExactText(label) {
				t.Fatalf("button %q visible outside root row", label)
			}
		}
	}
}

func TestExplorerRootActions(t *testing.T) {
	root := t.TempDir()
	write(t, root, "src/lib/file.go", "package lib")
	a, tt := testApp(t, root)
	until(t, tt, func() bool { return tt.HasExactText("src") })
	press := func(label string) {
		t.Helper()
		if err := tt.Hover(loc.FilesWorkspaceFolder()); err != nil {
			t.Fatal(err)
		}
		click(t, tt, label)
	}
	click(t, tt, "src")
	until(t, tt, func() bool { return tt.HasExactText("lib") })
	click(t, tt, "lib")
	until(t, tt, func() bool { return tt.HasExactText("file.go") })
	write(t, root, "src/lib/new.go", "package lib")
	press(loc.Refresh())
	until(t, tt, func() bool { return tt.HasExactText("new.go") })
	press(loc.SearchCollapse())
	if a.expanded.PeekLen() != 0 || !tt.HasExactText("src") || tt.HasExactText("lib") {
		t.Fatalf("expected only top-level entries: %q", tt.Texts())
	}

	click(t, tt, loc.FilesWorkspaceFolder())
	press(loc.FilesNewFolderMenu())
	tt.Type("docs")
	tt.Key(0, ui.KeyEnter)
	until(t, tt, func() bool { return !a.files.busy && tt.HasExactText("docs") })
	press(loc.FilesNewFileMenu())
	tt.Type("note.md")
	tt.Key(0, ui.KeyEnter)
	until(t, tt, func() bool { return a.current() != nil })
	if a.current().path != filepath.Join(root, "note.md") {
		t.Fatalf("created in wrong directory: %s", a.current().path)
	}
}
