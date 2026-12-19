package app

import (
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"

	"mte/internal/gitview"
	"mte/internal/loc"
	"mte/internal/settings"
)

func checkGitDiffTab(t *testing.T, tt *ui.Tester, d *document, comparison string) {
	t.Helper()
	tab, ok := tt.AccessByRole(ui.RoleTab, d.title())
	if !ok || !strings.Contains(tab.Description, comparison) || tt.HasExactText(comparison) {
		t.Fatalf("expected %q in the diff tab tooltip only, got %q", comparison, tab.Description)
	}
	if d.commit != nil && !strings.Contains(tab.Description, d.commit.Subject) {
		t.Fatalf("missing commit subject %q in %q", d.commit.Subject, tab.Description)
	}
}

func chooseGitDiffLayout(t *testing.T, tt *ui.Tester, layout string) {
	t.Helper()
	click(t, tt, loc.SearchPreviewMore())
	if err := tt.ChooseMenuItem(loc.SearchPreviewLayout(), layout); err != nil {
		t.Fatal(err)
	}
}

func TestCommitDiffIsIndependentOfLiveChanges(t *testing.T) {
	root, git := gitWorkspace(t)
	base := &gitview.Commit{Hash: git("rev-parse", "HEAD"), Subject: "base"}
	write(t, root, "readme.md", "committed\n")
	git("commit", "-am", "second")
	next := &gitview.Commit{Hash: git("rev-parse", "HEAD"), Subject: "second", Parents: []string{base.Hash}}
	write(t, root, "readme.md", "index\n")
	git("add", "readme.md")
	write(t, root, "readme.md", "disk\n")
	a, tt, c := preferenceApp(t, root, settings.Store{})
	tt.Resize(1380, 800)
	until(t, tt, func() bool { return a.git.Peek() != nil })
	run := func(fn func()) {
		t.Helper()
		c.Post(fn)
		tt.Frame()
		gitIdle(t, a, tt)
	}
	file := gitview.Change{Path: "readme.md", Status: "M"}
	run(func() { a.openDiff(file) })
	live := a.current()
	if live == nil || live.diff.New.String() != "disk\n" {
		t.Fatalf("live comparison: %q", tt.Texts())
	}
	run(func() { a.openCommitDiff(next, base.Hash, file) })
	d := a.current()
	if d == nil || d.commit != next || d.diff.Editable || d.diff.Old.String() != "base\n" || d.diff.New.String() != "committed\n" {
		t.Fatalf("wrong history comparison: %q", tt.Texts())
	}
	checkGitDiffTab(t, tt, d, base.Hash[:7]+" → "+next.Hash[:7])
	if !tt.HasExactText("readme.md（" + next.Hash[:7] + "）") {
		t.Fatalf("missing historical revisions: %q", tt.Texts())
	}
	cmds := gitPalette(t, a, d)
	for _, title := range []string{"暂存更改", "取消暂存更改", "放弃更改", "打开工作区文件", "刷新差异", "打开已暂存的更改"} {
		if cmds[title] != nil || tt.HasExactText(title) {
			t.Fatalf("history exposes live action %q", title)
		}
	}
	chooseGitDiffLayout(t, tt, loc.GitInline())
	tt.Type("ignored")
	git("restore", "--staged", "readme.md")
	git("restore", "readme.md")
	before := a.git.Peek()
	c.Post(a.readGit)
	until(t, tt, func() bool { return a.git.Peek() != before })
	if a.current() != d || d.diff.Layout != editor.DiffUnified || d.diff.New.String() != "committed\n" {
		t.Fatal("status refresh changed the historical comparison")
	}
	run(func() { a.openCommitDiff(base, "", gitview.Change{Path: file.Path, Status: "A"}) })
	first := a.current()
	if first == nil || first.commit != base || first.diff.Old.Len() != 0 || first.diff.New.String() != "base\n" ||
		first.diff.Layout != editor.DiffUnified {
		t.Fatalf("wrong initial comparison: %q", tt.Texts())
	}
	checkGitDiffTab(t, tt, first, loc.GitEmptyTree()+" → "+base.Hash[:7])
	if len(a.tabs.Peek()) != 2 || a.tabs.Peek()[0] != live {
		t.Fatal("history replaced live diff or opened a duplicate tab")
	}
	if len(tt.Untracked()) != 0 || len(tt.StaticEffects()) != 0 {
		t.Fatalf("reactivity: %v %v", tt.Untracked(), tt.StaticEffects())
	}
}
