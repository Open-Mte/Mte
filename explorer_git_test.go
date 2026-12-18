package main

import (
	"image"
	"path/filepath"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"mte/internal/gitview"
	"mte/internal/loc"
	"mte/internal/workspace"
)

// Measure the painted name, excluding its file icon and any status badge.
func explorerNameContrast(tt *ui.Tester, img *image.RGBA, name string) int {
	r, ok := tt.Find(name)
	if !ok {
		return 0
	}
	bg := int(img.RGBAAt(int(r.X+r.W)-2, int(r.Y)).G)
	contrast := 0
	for y := int(r.Y); y < int(r.Y+r.H); y++ {
		// Find returns the row bounds. Leave room for one level of indent.
		for x := int(r.X) + 60; x < int(r.X+r.W)-30; x++ {
			delta := int(img.RGBAAt(x, y).G) - bg
			contrast = max(contrast, delta, -delta)
		}
	}
	return contrast
}

func TestExplorerGitIgnoredNames(t *testing.T) {
	root, git := gitWorkspace(t)
	write(t, root, ".gitignore", "build/\n.env.local\n*.work\n")
	write(t, root, "build/output.txt", "generated")
	write(t, root, ".env.local", "secret")
	write(t, root, "tracked.work", "tracked")
	git("add", "-f", ".gitignore", "tracked.work")
	git("commit", "-m", "ignore generated files")
	a, tt := testApp(t, root)
	tt.SetDark(false)
	dim := func(name string) bool {
		contrast := explorerNameContrast(tt, tt.Image(), name)
		return contrast > 45 && contrast < 135
	}
	until(t, tt, func() bool { return tt.HasExactText("build") && dim("build") })
	for _, dark := range []bool{false, true} {
		tt.SetDark(dark)
		img := tt.Image()
		for _, name := range []string{"build", ".env.local", "tracked.work", "readme.md"} {
			got := explorerNameContrast(tt, img, name)
			wantDim := name == "build" || name == ".env.local"
			if got < 45 || (got < 135) != wantDim {
				t.Fatalf("contrast of %q = %d, want dim=%v, dark=%v", name, got, wantDim, dark)
			}
		}
	}
	click(t, tt, "build")
	until(t, tt, func() bool { return tt.HasExactText("output.txt") && dim("output.txt") })
	click(t, tt, "output.txt")
	until(t, tt, func() bool { return a.current() != nil && a.current().edit.Buffer.String() == "generated" })

	// Saving a rule change refreshes the open tree, including expanded folders.
	openPreferenceFile(t, a, tt, ".gitignore")
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("*.work\n")
	tt.Key(ui.Cmd, ui.KeyS)
	until(t, tt, func() bool { return tt.HasExactText("U") && tt.HasExactText("Git · U") && !dim("build") })
	if !tt.HasExactText("output.txt") || dim(".env.local") || dim("output.txt") {
		t.Fatalf("stale ignored entries after saving .gitignore: %q", tt.Texts())
	}

	// A Git refresh on window activation can change the colors without
	// changing the directory listing.
	tt.SetWindowActive(false)
	write(t, root, ".git/info/exclude", "build/\n.env.local\n")
	tt.SetWindowActive(true)
	until(t, tt, func() bool {
		return !tt.HasExactText("U") && dim("build") && dim(".env.local") && dim("output.txt")
	})
}

func TestExplorerGitDecorations(t *testing.T) {
	root, git := gitWorkspace(t)
	path := filepath.Join("src", "edited.txt")
	write(t, root, path, "original\n")
	git("add", "src")
	git("commit", "-m", "add tracked file")
	write(t, root, path, "changed\n")
	write(t, root, "new.txt", "untracked\n")

	// Open only the explorer. The parent must show its status even before
	// the file tree loads any children.
	a, tt := testApp(t, root)
	until(t, tt, func() bool { return tt.HasExactText("U") && tt.HasExactText("Git · M") })
	marker := func(name, label string) ui.Point {
		t.Helper()
		row, ok := tt.AccessByRole(ui.RoleTreeItem, name)
		badge, found := tt.Find(label)
		if !ok || !found || !row.Bounds.Contains(badge.Center()) || badge.Center().X <= row.Bounds.Center().X {
			t.Fatalf("expected %q at right of %q, row=%v badge=%v, UI: %q", label, name, row.Bounds, badge, tt.Texts())
		}
		return badge.Center()
	}
	marker("new.txt", "U")
	tt.ClickAt(marker("src", "Git · M"))
	until(t, tt, func() bool { return tt.HasExactText("edited.txt") })
	tt.RightClickAt(marker("edited.txt", "M"))
	chooseExplorerItem(t, tt, loc.RenameMenu())
	if !tt.Focused(loc.FilesRename("edited.txt")) || tt.HasExactText("M") || a.current() != nil {
		t.Fatalf("rename should replace the file label and its status: %q", tt.Texts())
	}
	marker("new.txt", "U")
	tt.Key(0, ui.KeyEscape)
	marker("edited.txt", "M")

	git("add", ".")
	git("commit", "-m", "clean working tree")
	if err := tt.Hover(loc.FilesWorkspaceFolder()); err != nil {
		t.Fatal(err)
	}
	click(t, tt, loc.Refresh())
	until(t, tt, func() bool { return a.git.Peek() != nil && len(a.git.Peek().Changes) == 0 })
	if tt.HasExactText("M") || tt.HasExactText("U") || tt.HasExactText("Git · M") || !tt.HasExactText("edited.txt") {
		t.Fatalf("refresh should leave clean rows without markers: %q", tt.Texts())
	}
}

func TestExplorerGitIndex(t *testing.T) {
	root := t.TempDir()
	status := &gitview.Status{Changes: []gitview.Change{
		{Path: "src/app.go", Status: "M"},
		{Path: "src/app.go", Status: "A", Staged: true},
		{Path: "src/merge.go", Status: "U"},
		{Path: "src/untracked.go", Status: "?"},
		{Path: "new/sub/file", OldPath: "old/sub/file", Status: "R", Staged: true},
		{Path: "gone/sub/file", Status: "D"},
		{Path: "copies/file", OldPath: "original/file", Status: "C", Staged: true},
		{Path: "excluded/data", Status: "M"},
	}}
	rules, err := workspace.CompileExclusions([]string{"**/excluded/data"})
	if err != nil {
		t.Fatal(err)
	}
	marks := explorerGitIndex(root, filepath.Join(root, "repo"), status, rules)
	file := workspace.Entry{Path: filepath.Join("repo", "src", "app.go")}
	tip := marks[file].tooltip(file)
	if !strings.Contains(tip, loc.GitMarkModified()) || !strings.Contains(tip, loc.GitMarkAdded()) {
		t.Fatalf("missing staged or working tree status: %q", tip)
	}
	for _, tc := range []struct {
		path string
		dir  bool
		want string
	}{
		{"repo/src/app.go", false, "M"},
		{"repo/src/merge.go", false, "!"},
		{"repo/src/untracked.go", false, "U"},
		{"repo/src", true, "!"},
		{"repo", true, "!"},
		{"repo/old", true, "R"},
		{"repo/new/sub", true, "R"},
		{"repo/new/sub/file", false, "R"},
		{"repo/gone", true, "D"},
		{"repo/copies/file", false, "C"},
		{"repo/original", true, ""},
		{"repo/excluded", true, ""},
		{"src/app.go", false, ""},
	} {
		g := marks[workspace.Entry{Path: filepath.FromSlash(tc.path), Dir: tc.dir}]
		var got string
		if mark := g.primary(); mark != nil {
			got = mark.badge
		}
		if got != tc.want {
			t.Errorf("badge for %s = %q, want %q", tc.path, got, tc.want)
		}
	}
	if len(explorerGitIndex(root, filepath.Join(filepath.Dir(root), "outside"), status, nil)) > 0 {
		t.Fatal("an external worktree decorated this workspace")
	}
}
