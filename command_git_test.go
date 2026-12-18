package main

import (
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"

	"mte/internal/gitview"
)

func gitPalette(t *testing.T, a *app, d *document) map[string]func() {
	t.Helper()
	var list commandList
	a.gitCommands(&list, d)
	result := make(map[string]func())
	for _, cmd := range list {
		if cmd.run == nil || result[cmd.title] != nil {
			t.Fatalf("missing callback or duplicate Git command %q", cmd.title)
		}
		result[cmd.title] = cmd.run
	}
	return result
}

func TestGitPaletteAvailability(t *testing.T) {
	a := newApp(t.TempDir())
	a.gitError.Set(gitview.ErrNotRepository)
	if gitPalette(t, a, nil)["初始化仓库"] == nil {
		t.Fatal("missing initialization action")
	}
	a.gitError.Set(nil)
	g := &gitview.Status{Branch: "main", Changes: []gitview.Change{
		{Path: "file.go", Status: "M", Staged: true},
		{Path: "file.go", Status: "M"},
	}}
	a.git.Set(g)
	d := &document{path: filepath.Join(a.root.Peek(), "file.go"), edit: &editor.State{Buffer: editor.NewBuffer("draft")}, saving: ui.NewSignal(false)}
	a.tabs.Set([]*document{d})
	commands := gitPalette(t, a, d)
	for _, title := range []string{"创建分支", "切换分支", "发布分支", "暂存所有更改", "取消暂存所有更改", "打开更改", "打开已暂存的更改", "暂存更改", "取消暂存更改", "放弃更改"} {
		if commands[title] == nil {
			t.Errorf("missing %q", title)
		}
	}
	if commands["提交"] != nil || commands["推送"] != nil || commands["拉取"] != nil {
		t.Fatal("empty draft or missing upstream still allowed an operation")
	}
	a.scm.draft.Set("subject")
	g = &gitview.Status{Branch: "main", Upstream: "origin/main", Changes: g.Changes}
	a.git.Set(g)
	commands = gitPalette(t, a, d)
	if commands["推送"] == nil || commands["拉取"] == nil || commands["提交"] == nil || commands["发布分支"] != nil {
		t.Fatal("unexpected commands for a tracked branch")
	}
	d.diverged = true
	commands = gitPalette(t, a, d)
	if commands["同步更改"] != nil || commands["放弃更改"] != nil || commands["暂存所有更改"] != nil || commands["取消暂存更改"] == nil {
		t.Fatal("pending edits should prevent replacing the working copy")
	}
	a.scm.running.Set("提取")
	if len(gitPalette(t, a, d)) != 0 {
		t.Fatal("busy Git state still offers repository actions")
	}
}

func TestGitPaletteDiffAndConfirmation(t *testing.T) {
	// Use a synthetic comparison and stop at the confirmation dialog.
	a := newApp(t.TempDir())
	ch := gitview.Change{Path: "test.go", Status: "M"}
	g := &gitview.Status{Changes: []gitview.Change{ch}}
	a.git.Set(g)
	d := &document{path: filepath.Join(a.root.Peek(), ch.Path), change: ch, status: g,
		diff: &editor.DiffState{Old: editor.NewBuffer("old"), New: editor.NewBuffer("new"), Layout: editor.DiffSplit}}
	a.tabs.Set([]*document{d})
	var c *ui.Context
	tt := ui.NewTester(func() {
		c = ui.Current()
		a.diffPage(d)
		a.gitDialogs()
	}, 900, 500)
	defer tt.Close()
	run := func(title string) {
		t.Helper()
		fn := gitPalette(t, a, d)[title]
		if fn == nil {
			t.Fatalf("missing %q", title)
		}
		c.Post(fn)
		tt.Frame()
	}
	run("切换到行内视图")
	if d.diff.Layout != editor.DiffUnified {
		t.Fatal("palette did not update the diff view")
	}
	run("切换到并排视图")
	if d.diff.Layout != editor.DiffSplit {
		t.Fatal("cannot switch back to split view")
	}
	run("放弃更改")
	if dialog := a.scm.question.Peek(); dialog == nil || !dialog.destructive || !tt.HasText("放弃 “test.go” 的更改？") {
		t.Fatal("discard bypassed confirmation")
	}
	click(t, tt, "取消")
	run("创建分支")
	if !tt.Focused("新分支名称") {
		t.Fatal("create branch did not open the existing name input")
	}
	tt.Key(0, ui.KeyEscape)
}
