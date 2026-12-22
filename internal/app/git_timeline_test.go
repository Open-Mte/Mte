package app

import (
	"bytes"
	"fmt"
	"testing"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"mte/internal/gitview"
)

func TestTimelineExpandAndCompare(t *testing.T) {
	root, git := gitWorkspace(t)
	const name = "src/ui/forms/view.ts"
	write(t, root, name, "before\n")
	git("add", ".")
	git("commit", "-m", "add view")
	write(t, root, name, "after\n")
	write(t, root, "src/server/run.go", "package main\n")
	git("add", ".")
	git("commit", "-m", "update view")
	hash := git("rev-parse", "HEAD")
	write(t, root, name, "index\n")
	git("add", ".")
	write(t, root, name, "working\n")
	a, tt := sourceApp(t, root)
	click(t, tt, "工作区更改")
	until(t, tt, func() bool { return tt.HasExactText("update view") })
	click(t, tt, "update view")
	until(t, tt, func() bool { return tt.HasExactText("ui / forms") })
	if !tt.HasExactText("view.ts") || !tt.HasExactText("run.go") {
		t.Fatalf("missing children %q", tt.Texts())
	}
	click(t, tt, "ui / forms")
	if tt.HasExactText("view.ts") || !tt.HasExactText("run.go") {
		t.Fatal("collapsing a folder hid unrelated files")
	}
	click(t, tt, "ui / forms")
	click(t, tt, "view.ts")
	gitIdle(t, a, tt)
	d := a.current()
	if d == nil || d.commit == nil || d.commit.Hash != hash || d.change.Path != name ||
		d.diff.Old.String() != "before\n" || d.diff.New.String() != "after\n" {
		t.Fatalf("wrong comparison: %q", tt.Texts())
	}
	click(t, tt, "时间线")
	if tt.HasExactText("提交历史和分支图") {
		t.Fatal("timeline did not collapse")
	}
	click(t, tt, "时间线")
	until(t, tt, func() bool { return tt.HasExactText("view.ts") })
	if err := tt.RightClick("add view"); err != nil {
		t.Fatal(err)
	}
	chooseMenuItem(t, tt, "复制提交 ID")
	if got := tt.Clipboard(); got != git("rev-parse", "HEAD^") {
		t.Fatalf("wrong commit ID %q", got)
	}
	click(t, tt, "更多时间线操作")
	chooseMenuItem(t, tt, "折叠所有提交")
	if tt.HasExactText("view.ts") || tt.HasExactText("run.go") {
		t.Fatal("commit trees did not collapse")
	}
	if git("show", ":"+name) != "index" || git("status", "--porcelain") != "MM "+name {
		t.Fatal("viewing history modified the working tree")
	}
}

func TestTimelineMergeParents(t *testing.T) {
	root, git := gitWorkspace(t)
	git("switch", "-c", "topic")
	write(t, root, "other.txt", "feature")
	git("add", ".")
	git("commit", "-m", "feature change")
	second := git("rev-parse", "HEAD")
	git("switch", "main")
	write(t, root, "main.txt", "primary")
	git("add", ".")
	git("commit", "-m", "primary change")
	git("merge", "--no-ff", "topic", "-m", "merge topic")
	a, tt := sourceApp(t, root)
	until(t, tt, func() bool { return tt.HasExactText("merge topic") })
	click(t, tt, "merge topic")
	until(t, tt, func() bool { return tt.HasExactText("other.txt") })
	if tt.HasExactText("main.txt") {
		t.Fatal("unexpected file compared to first parent")
	}
	click(t, tt, "选择父提交")
	chooseMenuItem(t, tt, "父提交 2 · "+shortCommitHash(second))
	until(t, tt, func() bool { return tt.HasExactText("main.txt") })
	if tt.HasExactText("other.txt") {
		t.Fatal("first parent's files still visible")
	}
	click(t, tt, "main.txt")
	gitIdle(t, a, tt)
	if d := a.current(); d == nil || d.parent != second || d.diff.Old.Len() != 0 || d.diff.New.String() != "primary" {
		t.Fatalf("wrong merge comparison: %q", tt.Texts())
	}
}

func TestTimelineScopeAndRefresh(t *testing.T) {
	root, git := gitWorkspace(t)
	git("switch", "-c", "side")
	git("commit", "--allow-empty", "-m", "only on side")
	git("switch", "main")
	a, tt := sourceApp(t, root)
	until(t, tt, func() bool { return tt.HasExactText("only on side") })
	click(t, tt, "筛选分支")
	chooseMenuItem(t, tt, "当前分支")
	until(t, tt, func() bool { return tt.HasExactText("base") && !tt.HasExactText("only on side") })
	click(t, tt, "定位当前提交")
	tt.Key(0, ui.KeyEnter)
	until(t, tt, func() bool { return tt.HasExactText("readme.md") })
	git("commit", "--allow-empty", "-m", "new empty commit")
	click(t, tt, "刷新提交历史")
	until(t, tt, func() bool { return tt.HasExactText("new empty commit") && tt.HasExactText("readme.md") })
	click(t, tt, "new empty commit")
	until(t, tt, func() bool { return tt.HasExactText("此提交在工作区内没有文件更改") })
	if a.git.Peek().Branch != "main" || git("branch", "--show-current") != "main" {
		t.Fatal("filter changed the checked out branch")
	}
}

func TestTimelineKeysAndFolderCompaction(t *testing.T) {
	rev := &timelineRevision{commit: &gitview.Commit{Hash: "abc"}}
	nodes, dirs := commitTree(rev, []gitview.Change{{Path: "test.ts"}, {Path: "a/b/c/test.ts"}, {Path: "x/test.ts"}, {Path: "x/z/new"}})
	if len(dirs) != 3 || len(nodes) != 3 || nodes[0].label != "a / b / c" || nodes[0].change.Path != "a/b/c" ||
		nodes[1].label != "x" || nodes[2].label != "test.ts" || nodes[0].folders[0].key == nodes[1].folders[1].key {
		t.Fatalf("unexpected hierarchy: %v %v", dirs, nodes)
	}
}

func TestTimelineLoadMore(t *testing.T) {
	root, git := gitWorkspace(t)
	const extra = 20
	for i := 1; i < extra; i++ {
		git("commit", "--allow-empty", "-m", fmt.Sprintf("commit %d", i))
	}
	write(t, root, "next.txt", "new")
	git("add", ".")
	git("commit", "-m", "latest commit")
	a := newApp(root)
	g, err := gitview.Read(t.Context(), root)
	if err != nil {
		t.Fatal(err)
	}
	a.git.Set(&g)
	history := a.newTimeline()
	history.limit.Set(18)
	tt := ui.NewTester(func() {
		ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Background(panelBG)).Children(func() {
			history.header()
			history.list()
		})
	}, 300, 177)
	defer tt.Close()
	until(t, tt, func() bool { return tt.HasExactText("latest commit") && history.hasMore() })
	if tt.HasExactText("加载更多提交…") {
		t.Fatal("manual load-more row should not be shown")
	}
	click(t, tt, "更多时间线操作")
	labels := openMenuLabels(tt)
	for _, label := range labels {
		if label == "加载更多提交" {
			t.Fatalf("manual load-more menu item should not be shown: %q", labels)
		}
	}
	closeOpenMenu(tt)
	click(t, tt, "latest commit")
	until(t, tt, func() bool { return tt.HasExactText("next.txt") })
	if len(history.rows.Peek()) != 18 {
		t.Fatalf("first page was not limited: got %d rows", len(history.rows.Peek()))
	}
	list := history.tree.Bounds()
	tt.MoveTo(list.Center())
	tt.Scroll(list.Center(), 0, 26)
	tt.Frame()
	if history.limit.Peek() != 18 {
		t.Fatalf("small scroll loaded more too early: limit=%d", history.limit.Peek())
	}
	tt.Scroll(list.Center(), 0, 220)
	until(t, tt, func() bool { return !history.hasMore() && len(history.rows.Peek()) == extra+1 })
	tt.Scroll(list.Center(), 0, 500)
	until(t, tt, func() bool { return tt.HasExactText("base") })
	if tt.HasExactText("加载更多提交…") {
		t.Fatal("manual load-more row appeared after auto-load")
	}
	tt.Scroll(list.Center(), 0, -1000)
	until(t, tt, func() bool { return tt.HasExactText("next.txt") })
	if len(tt.Untracked()) > 0 || len(tt.StaticEffects()) > 0 {
		t.Fatalf("reactivity: %v %v", tt.Untracked(), tt.StaticEffects())
	}
}

func TestTimelineScrollClipsRowsBelowHeader(t *testing.T) {
	a := newApp(t.TempDir())
	history := a.newTimeline()
	var commits []gitview.Commit
	for i := range 24 {
		commits = append(commits, gitview.Commit{
			Hash: fmt.Sprint(i), Parents: []string{fmt.Sprint(i + 1)},
			Subject: fmt.Sprintf("commit %d: a long subject across the toolbar", i),
		})
	}
	history.update(commits, buildGitGraph(commits), false)
	tt := ui.NewTester(func() {
		ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Background(panelBG)).Children(func() {
			history.header()
			history.list()
		})
	}, 380, 230)
	defer tt.Close()
	for _, dark := range []bool{false, true} {
		tt.SetDark(dark)
		list := history.tree.Bounds()
		tt.MoveTo(list.Center())
		before := tt.Image()
		top, _ := history.tree.Visible()
		tt.Scroll(list.Center(), 0, 46)
		if next, _ := history.tree.Visible(); next <= top {
			t.Fatalf("history did not scroll: %d -> %d", top, next)
		}
		after := tt.Image()
		end := int(list.Y) * before.Stride
		if end == 0 || !bytes.Equal(before.Pix[:end], after.Pix[:end]) {
			t.Fatalf("scroll painted a commit over the timeline toolbar (dark=%v)", dark)
		}
		click(t, tt, "筛选分支")
		if len(openMenuLabels(tt)) == 0 {
			t.Fatal("timeline rows intercepted the filter button")
		}
		closeOpenMenu(tt)
	}
	if len(tt.Untracked()) != 0 || len(tt.StaticEffects()) != 0 {
		t.Fatalf("reactivity: %v %v", tt.Untracked(), tt.StaticEffects())
	}
}
