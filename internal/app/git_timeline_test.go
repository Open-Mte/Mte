package app

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"mte/internal/gitview"
	"mte/internal/loc"
	"mte/internal/settings"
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
	a.scm.historyScope.Set(gitview.HistoryScope{Mode: gitview.HistoryAll})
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
	chooseMenuItem(t, tt, "复制提交哈希")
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
	git("tag", "v0.1.0")
	git("switch", "-c", "side")
	git("commit", "--allow-empty", "-m", "only on side")
	git("switch", "-c", "extra")
	git("commit", "--allow-empty", "-m", "only on extra")
	git("switch", "main")
	a, tt := sourceApp(t, root)
	// Default scope is Auto: shows current branch (main) without unrelated branches,
	// and toolbar shows Auto + Fetch / Pull / Publish Branch / Refresh.
	until(t, tt, func() bool { return tt.HasExactText("base") && tt.HasExactText(loc.GitAuto()) })
	if tt.HasExactText("only on side") || tt.HasExactText("only on extra") {
		t.Fatalf("default auto scope leaked other branches: %q", tt.Texts())
	}
	for _, want := range []string{loc.GitFetch(), loc.GitPull(), loc.GitPublishBranch(), loc.GitRefreshHistory()} {
		if !tt.HasExactText(want) {
			t.Fatalf("missing timeline toolbar action %q: %q", want, tt.Texts())
		}
	}

	// Open the multi-select ref picker and switch to All.
	click(t, tt, "筛选分支")
	until(t, tt, func() bool {
		return a.picker.Peek() != nil && tt.HasExactText(loc.GitHistoryRefsAllDescription()) &&
			tt.HasExactText(loc.GitHistoryRefsAutoDescription()) && tt.HasExactText("side") && tt.HasExactText("v0.1.0")
	})
	click(t, tt, loc.GitAll())
	click(t, tt, loc.QuickPickConfirm())
	until(t, tt, func() bool {
		return tt.HasExactText(loc.GitAll()) && tt.HasExactText("only on side") && tt.HasExactText("only on extra")
	})

	// Multi-select specific refs ("side" + "v0.1.0") automatically unchecks All.
	click(t, tt, "筛选分支")
	until(t, tt, func() bool { return a.picker.Peek() != nil && tt.HasExactText("side") })
	click(t, tt, "side")
	click(t, tt, "v0.1.0")
	click(t, tt, loc.QuickPickConfirm())
	until(t, tt, func() bool {
		return tt.HasExactText("side +1") && tt.HasExactText("only on side") && !tt.HasExactText("only on extra")
	})

	// Switch back to Auto via the ref picker.
	click(t, tt, "筛选分支")
	until(t, tt, func() bool { return a.picker.Peek() != nil && tt.HasExactText(loc.GitAuto()) })
	click(t, tt, loc.GitAuto())
	click(t, tt, loc.QuickPickConfirm())
	until(t, tt, func() bool {
		return tt.HasExactText(loc.GitAuto()) && tt.HasExactText("base") && !tt.HasExactText("only on side")
	})

	// More Timeline Actions menu exposes filter, locate, collapse, pull/publish/fetch actions.
	click(t, tt, loc.GitMoreTimelineActions())
	moreLabels := openMenuLabels(tt)
	for _, want := range []string{loc.GitFilterBranches(), loc.GitLocateHead(), loc.GitCollapseCommits(), loc.GitPull(), loc.GitPublishMenu(), loc.GitFetch(), loc.GitFetchPrune(), loc.GitFetchAll()} {
		if !strings.Contains(strings.Join(moreLabels, "\n"), want) {
			t.Fatalf("more timeline menu missing %q: %q", want, moreLabels)
		}
	}
	closeOpenMenu(tt)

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
		ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Background(defaultPaletteFor(mygo.ThemeSystem).panelBG)).Children(func() {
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
		ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Background(defaultPaletteFor(mygo.ThemeSystem).panelBG)).Children(func() {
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
		click(t, tt, "更多时间线操作")
		if len(openMenuLabels(tt)) == 0 {
			t.Fatal("timeline rows intercepted the more actions button")
		}
		closeOpenMenu(tt)
	}
	if len(tt.Untracked()) != 0 || len(tt.StaticEffects()) != 0 {
		t.Fatalf("reactivity: %v %v", tt.Untracked(), tt.StaticEffects())
	}
}

func TestTimelineCommitHoverCard(t *testing.T) {
	root, git := gitWorkspace(t)
	git("remote", "add", "origin", "https://github.com/Open-Mte/Mte.git")
	write(t, root, "readme.md", "line1\nline2\nline3\n")
	git("add", ".")
	git("commit", "-m", "fix(explorer): 修复 treeOnly 刷新取消进行中忽略状态检查的竞态", "-m", "detailed commit body")
	hash := git("rev-parse", "HEAD")
	short := shortCommitHash(hash)

	a := newApp(root)
	g, err := gitview.Read(t.Context(), root)
	if err != nil {
		t.Fatal(err)
	}
	a.git.Set(&g)
	history := a.newTimeline()
	tt := ui.NewTester(func() {
		ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Background(defaultPaletteFor(mygo.ThemeSystem).panelBG)).Children(func() {
			history.header()
			history.list()
		})
	}, 520, 320)
	defer tt.Close()

	const subject = "fix(explorer): 修复 treeOnly 刷新取消进行中忽略状态检查的竞态"
	until(t, tt, func() bool { return tt.HasExactText(subject) })
	rowEl, ok := tt.Find(subject)
	if !ok {
		t.Fatal("commit row not found")
	}
	rowPos := rowEl.Center()

	tt.MoveTo(rowPos)
	tt.Advance(timelineHoverDelay + 50*time.Millisecond)

	// Card should show short hash, stats (insertions & deletions), commit body, and GitHub link.
	until(t, tt, func() bool {
		return tt.HasExactText(short) && tt.HasExactText("在 GitHub 上打开") && tt.HasExactText("detailed commit body")
	})
	joined := strings.Join(tt.Texts(), "\n")
	if !strings.Contains(joined, "已更改 1 个文件") || !strings.Contains(joined, "行插入(+)") || !strings.Contains(joined, "行删除(-)") {
		t.Fatalf("missing diff stats in hover card: %q", joined)
	}

	// Clicking the short-hash copy action writes the full SHA to clipboard.
	click(t, tt, short)
	if got := tt.Clipboard(); got != hash {
		t.Fatalf("copied hash = %q, want %q", got, hash)
	}

	// Clicking the commit row dismisses the hover card and expands the commit.
	tt.ClickAt(rowPos)
	tt.Advance(50 * time.Millisecond)
	if tt.HasExactText("在 GitHub 上打开") {
		t.Fatalf("hover card stayed open after clicking row: %q", tt.Texts())
	}
	until(t, tt, func() bool { return tt.HasExactText("readme.md") })

	if len(tt.Untracked()) != 0 || len(tt.StaticEffects()) != 0 {
		t.Fatalf("reactivity: %v %v", tt.Untracked(), tt.StaticEffects())
	}
}

func TestTimelineCommitHoverCardLocalAndSwitch(t *testing.T) {
	root, git := gitWorkspace(t)
	git("commit", "--allow-empty", "-m", "empty local commit")
	emptyHash := git("rev-parse", "HEAD")
	baseHash := git("rev-parse", "HEAD^")

	a := newApp(root)
	g, err := gitview.Read(t.Context(), root)
	if err != nil {
		t.Fatal(err)
	}
	a.git.Set(&g)
	history := a.newTimeline()
	tt := ui.NewTester(func() {
		ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Background(defaultPaletteFor(mygo.ThemeSystem).panelBG)).Children(func() {
			// Reserve space above the timeline (matching the Changes section) so
			// SideTop places commit hover cards above the hovered row.
			ui.Box().Style(s.Width(s.Fill), s.Height(150))
			history.header()
			history.list()
		})
	}, 480, 320)
	defer tt.Close()

	until(t, tt, func() bool { return tt.HasExactText("empty local commit") && tt.HasExactText("base") })
	emptyRow, ok := tt.Find("empty local commit")
	if !ok {
		t.Fatal("empty commit row not found")
	}
	baseRow, ok := tt.Find("base")
	if !ok {
		t.Fatal("base commit row not found")
	}

	// Hover empty commit without remote: shows short hash, no remote link, no diff-stats section.
	tt.MoveTo(emptyRow.Center())
	tt.Advance(timelineHoverDelay + 50*time.Millisecond)
	emptyShort := shortCommitHash(emptyHash)
	until(t, tt, func() bool { return tt.HasExactText(emptyShort) })
	joined := strings.Join(tt.Texts(), "\n")
	if strings.Contains(joined, "在 GitHub 上打开") || strings.Contains(joined, "已更改") {
		t.Fatalf("unexpected remote or stats on empty local commit: %q", joined)
	}

	// Moving to another commit opens the second card and closes the first.
	tt.MoveTo(baseRow.Center())
	tt.Advance(timelineHoverDelay + 50*time.Millisecond)
	baseShort := shortCommitHash(baseHash)
	until(t, tt, func() bool { return tt.HasExactText(baseShort) })
	if tt.HasExactText(emptyShort) {
		t.Fatalf("previous hover card remained open alongside new card: %q", tt.Texts())
	}

	if len(tt.Untracked()) != 0 || len(tt.StaticEffects()) != 0 {
		t.Fatalf("reactivity: %v %v", tt.Untracked(), tt.StaticEffects())
	}
}

func TestChooseTimelineHoverPlacement(t *testing.T) {
	// Left primary sidebar with room on right -> opens to the right.
	if got := chooseTimelineHoverPlacement(dockSource, 1200, ui.Rect{X: 48, Y: 200, W: 280, H: 400}, 280, 320); got.Side != ui.SideRight {
		t.Fatalf("left sidebar side = %v, want SideRight", got.Side)
	}
	// Right secondary sidebar with room on left -> opens to the left.
	if got := chooseTimelineHoverPlacement(dockRight, 1200, ui.Rect{X: 880, Y: 40, W: 320, H: 600}, 280, 320); got.Side != ui.SideLeft {
		t.Fatalf("right sidebar side = %v, want SideLeft", got.Side)
	}
	// Bottom panel -> opens above.
	if got := chooseTimelineHoverPlacement(dockBottom, 1200, ui.Rect{X: 328, Y: 520, W: 872, H: 240}, 280, 320); got.Side != ui.SideTop {
		t.Fatalf("bottom panel side = %v, want SideTop", got.Side)
	}
	// Narrow full-width timeline with no horizontal room -> falls back to above.
	if got := chooseTimelineHoverPlacement(dockSource, 480, ui.Rect{X: 0, Y: 26, W: 480, H: 300}, 280, 320); got.Side != ui.SideTop {
		t.Fatalf("narrow timeline side = %v, want SideTop", got.Side)
	}
	// Left split in editor area with room on right -> opens to the right.
	if got := chooseTimelineHoverPlacement(dockEditor, 1200, ui.Rect{X: 328, Y: 40, W: 420, H: 600}, 280, 320); got.Side != ui.SideRight {
		t.Fatalf("left editor split side = %v, want SideRight", got.Side)
	}
	// Full-width editor tab -> opens above.
	if got := chooseTimelineHoverPlacement(dockEditor, 1200, ui.Rect{X: 328, Y: 40, W: 872, H: 600}, 280, 320); got.Side != ui.SideTop {
		t.Fatalf("full editor side = %v, want SideTop", got.Side)
	}
}

func TestTimelineHoverCardOpensToSideInWorkbench(t *testing.T) {
	root, git := gitWorkspace(t)
	write(t, root, "file.txt", "hello\n")
	git("add", "file.txt")
	git("commit", "-m", "side-placed commit")
	hash := git("rev-parse", "HEAD")
	short := shortCommitHash(hash)

	a, tt := sourceApp(t, root)
	until(t, tt, func() bool { return tt.HasExactText("side-placed commit") })
	rowRect, ok := tt.Find("side-placed commit")
	if !ok {
		t.Fatal("commit row not found")
	}

	// Default left primary sidebar -> card should appear to the RIGHT of the commit row.
	tt.MoveTo(rowRect.Center())
	tt.Advance(timelineHoverDelay + 50*time.Millisecond)
	until(t, tt, func() bool { return tt.HasExactText(short) })
	cardRect, ok := tt.Find(short)
	if !ok {
		t.Fatal("short hash not found in hover card")
	}
	if cardRect.X <= rowRect.X+rowRect.W {
		t.Fatalf("expected left-sidebar hover card to open to the right of row: row=%v card=%v", rowRect, cardRect)
	}

	// Move timeline to right secondary sidebar -> card should appear to the LEFT of the commit row.
	tt.MoveTo(ui.Point{X: 1, Y: 1})
	tt.Advance(timelineHoverCloseDelay + 50*time.Millisecond)
	a.moveViewToDock(viewGitTimeline, dockRight, 0)
	tt.Frame()
	until(t, tt, func() bool { return tt.HasExactText("side-placed commit") })
	rightRow, ok := tt.Find("side-placed commit")
	if !ok {
		t.Fatal("commit row not found in right sidebar")
	}
	tt.MoveTo(rightRow.Center())
	tt.Advance(timelineHoverDelay + 50*time.Millisecond)
	until(t, tt, func() bool { return tt.HasExactText(short) })
	leftCard, ok := tt.Find(short)
	if !ok {
		t.Fatal("short hash not found in right-sidebar hover card")
	}
	if leftCard.X+leftCard.W >= rightRow.X {
		t.Fatalf("expected right-sidebar hover card to open to the left of row: row=%v card=%v", rightRow, leftCard)
	}

	if len(tt.Untracked()) != 0 || len(tt.StaticEffects()) != 0 {
		t.Fatalf("reactivity: %v %v", tt.Untracked(), tt.StaticEffects())
	}
}

func TestTimelineHoverCardSeamlessSwitchAndPrefetch(t *testing.T) {
	root, git := gitWorkspace(t)
	git("remote", "add", "origin", "https://github.com/Open-Mte/Mte.git")
	write(t, root, "a.txt", "alpha\n")
	git("add", "a.txt")
	git("commit", "-m", "commit alpha")
	alphaHash := git("rev-parse", "HEAD")
	alphaShort := shortCommitHash(alphaHash)

	write(t, root, "b.txt", "beta1\nbeta2\n")
	git("add", "b.txt")
	git("commit", "-m", "commit beta")
	betaHash := git("rev-parse", "HEAD")
	betaShort := shortCommitHash(betaHash)

	_, tt := sourceApp(t, root)
	until(t, tt, func() bool { return tt.HasExactText("commit alpha") && tt.HasExactText("commit beta") })
	betaRow, ok := tt.Find("commit beta")
	if !ok {
		t.Fatal("commit beta not found")
	}
	alphaRow, ok := tt.Find("commit alpha")
	if !ok {
		t.Fatal("commit alpha not found")
	}

	// Hovering commit beta starts prefetch immediately; once opened, card should
	// have both diff stats and GitHub link ready without blank-gap flicker.
	tt.MoveTo(betaRow.Center())
	tt.Advance(timelineHoverDelay + 20*time.Millisecond)
	until(t, tt, func() bool {
		return tt.HasExactText(betaShort) && tt.HasExactText("在 GitHub 上打开") && strings.Contains(strings.Join(tt.Texts(), "\n"), "已更改 1 个文件")
	})

	// Moving to adjacent commit alpha must keep a card continuously visible at
	// every step (no blank close-then-reopen flicker) and switch smoothly to alpha.
	tt.MoveTo(alphaRow.Center())
	for _, step := range []time.Duration{20 * time.Millisecond, 20 * time.Millisecond, 40 * time.Millisecond, 40 * time.Millisecond} {
		tt.Advance(step)
		if !tt.HasExactText(betaShort) && !tt.HasExactText(alphaShort) {
			t.Fatalf("hover card blinked off between adjacent commit rows: %q", tt.Texts())
		}
	}
	until(t, tt, func() bool { return tt.HasExactText(alphaShort) && !tt.HasExactText(betaShort) })

	if len(tt.Untracked()) != 0 || len(tt.StaticEffects()) != 0 {
		t.Fatalf("reactivity: %v %v", tt.Untracked(), tt.StaticEffects())
	}
}

func TestTimelineBottomPanelFollowsPointerX(t *testing.T) {
	root, git := gitWorkspace(t)
	write(t, root, "a.txt", "alpha\n")
	git("add", "a.txt")
	git("commit", "-m", "bottom panel commit")
	hash := git("rev-parse", "HEAD")
	short := shortCommitHash(hash)

	a, tt := sourceApp(t, root)
	// Keep bottom panel below timelineSplitMinWidth (560 < 600) so it stays in
	// single-column mode where wide rows use pointer-following SideTop hover cards.
	tt.Resize(860, 680)
	a.moveViewToDock(viewGitTimeline, dockBottom, 0)
	tt.Frame()
	until(t, tt, func() bool { return tt.HasExactText("bottom panel commit") })
	rowRect, ok := tt.Find("bottom panel commit")
	if !ok {
		t.Fatal("commit row not found in bottom panel")
	}

	// Hover near the right half of the wide bottom-panel row.
	rightX := rowRect.X + 420
	tt.MoveTo(ui.Point{X: rightX, Y: rowRect.Y + rowRect.H/2})
	tt.Advance(timelineHoverDelay + 50*time.Millisecond)
	until(t, tt, func() bool { return tt.HasExactText(short) })
	cardRight, ok := tt.Find(short)
	if !ok {
		t.Fatal("card not found when hovering right half")
	}

	// Move pointer far to the left on the same row; card should re-anchor leftward.
	leftX := rowRect.X + 80
	tt.MoveTo(ui.Point{X: leftX, Y: rowRect.Y + rowRect.H/2})
	tt.Advance(timelineHoverFollowDelay + 50*time.Millisecond)
	tt.Frame()
	cardLeft, ok := tt.Find(short)
	if !ok {
		t.Fatal("card not found after moving pointer leftward")
	}
	if cardRight.X <= cardLeft.X+80 {
		t.Fatalf("expected bottom-panel card to follow pointer X: leftCard=%v rightCard=%v", cardLeft, cardRight)
	}

	if len(tt.Untracked()) != 0 || len(tt.StaticEffects()) != 0 {
		t.Fatalf("reactivity: %v %v", tt.Untracked(), tt.StaticEffects())
	}
}

func TestTimelineEditorSplitLayout(t *testing.T) {
	root, git := gitWorkspace(t)
	git("remote", "add", "origin", "https://github.com/Open-Mte/Mte.git")
	write(t, root, "src/a.go", "package a\n")
	git("add", ".")
	git("commit", "-m", "commit alpha", "-m", "alpha detailed body")
	alphaHash := git("rev-parse", "HEAD")
	alphaShort := shortCommitHash(alphaHash)

	write(t, root, "src/ui/b.go", "package ui\n")
	write(t, root, "docs/c.md", "# docs\n")
	git("add", ".")
	git("commit", "-m", "commit beta", "-m", "beta detailed body")
	betaHash := git("rev-parse", "HEAD")
	betaShort := shortCommitHash(betaHash)

	a, tt := sourceApp(t, root)
	a.moveViewToEditor(viewGitTimeline, nil, dropCenter, -1)
	tt.Frame()

	// Left pane shows commits; right pane auto-displays the top commit's info (top) and files (bottom).
	until(t, tt, func() bool {
		return tt.HasExactText("commit beta") &&
			tt.HasExactText("beta detailed body") &&
			tt.HasExactText(betaShort) &&
			tt.HasExactText("在 GitHub 上打开") &&
			tt.HasExactText("b.go") &&
			tt.HasExactText("c.md")
	})

	graphBounds := a.dock.gitTimeline.tree.Bounds()
	betaBodyRect, ok := tt.Find("beta detailed body")
	if !ok {
		t.Fatal("missing commit body in right detail pane")
	}
	bFileRect, ok := tt.Find("b.go")
	if !ok {
		t.Fatal("missing changed file in right detail pane")
	}
	if betaBodyRect.X < graphBounds.X+graphBounds.W {
		t.Fatalf("expected commit info to the right of graph: graph=%v info=%v", graphBounds, betaBodyRect)
	}
	if bFileRect.X < graphBounds.X+graphBounds.W {
		t.Fatalf("expected changed files to the right of graph: graph=%v file=%v", graphBounds, bFileRect)
	}
	if bFileRect.Y <= betaBodyRect.Y+betaBodyRect.H {
		t.Fatalf("expected changed files below commit info: info=%v file=%v", betaBodyRect, bFileRect)
	}

	// Clicking short hash in detail pane copies the full commit SHA.
	click(t, tt, betaShort)
	if got := tt.Clipboard(); got != betaHash {
		t.Fatalf("copied hash = %q, want %q", got, betaHash)
	}

	// Selecting another commit on the left switches the right detail pane without inline expansion.
	click(t, tt, "commit alpha")
	until(t, tt, func() bool {
		return tt.HasExactText("alpha detailed body") &&
			tt.HasExactText(alphaShort) &&
			tt.HasExactText("a.go") &&
			!tt.HasExactText("b.go")
	})
	aFileRect, ok := tt.Find("a.go")
	if !ok || aFileRect.X < graphBounds.X+graphBounds.W {
		t.Fatalf("expected a.go in right detail pane, not inline in graph: graph=%v file=%v", graphBounds, aFileRect)
	}

	// Clicking a file in the bottom-right tree opens its commit diff in the editor.
	click(t, tt, "a.go")
	gitIdle(t, a, tt)
	d := a.current()
	if d == nil || d.commit == nil || d.commit.Hash != alphaHash || d.change.Path != "src/a.go" || d.diff.New.String() != "package a\n" {
		t.Fatalf("unexpected diff opened from detail file tree: %+v", d)
	}
}

func TestTimelineWideWidthSwitchesToSplitAndBack(t *testing.T) {
	root, git := gitWorkspace(t)
	write(t, root, "pkg/item.go", "package pkg\n")
	git("add", ".")
	git("commit", "-m", "wide toggle commit", "-m", "wide toggle body")

	a := newApp(root)
	g, err := gitview.Read(t.Context(), root)
	if err != nil {
		t.Fatal(err)
	}
	a.git.Set(&g)
	history := a.newTimeline()
	tt := ui.NewTester(func() {
		ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Background(defaultPaletteFor(mygo.ThemeSystem).panelBG)).Children(func() {
			history.header()
			history.list()
		})
	}, 460, 420)
	defer tt.Close()

	// Narrow width (< 600): single-column mode without detail pane.
	until(t, tt, func() bool { return tt.HasExactText("wide toggle commit") })
	if tt.HasExactText("wide toggle body") || tt.HasExactText("item.go") {
		t.Fatalf("detail pane should not show in narrow mode: %q", tt.Texts())
	}

	// Widening (>= 600) switches to left-right split layout automatically.
	tt.Resize(760, 420)
	tt.Frame()
	until(t, tt, func() bool { return tt.HasExactText("wide toggle body") && tt.HasExactText("item.go") })
	graphBounds := history.tree.Bounds()
	fileRect, ok := tt.Find("item.go")
	if !ok || fileRect.X < graphBounds.X+graphBounds.W {
		t.Fatalf("expected file tree on right when widened: graph=%v file=%v", graphBounds, fileRect)
	}

	// Narrowing back collapses the right detail pane cleanly.
	tt.Resize(460, 420)
	tt.Frame()
	if tt.HasExactText("wide toggle body") {
		t.Fatalf("detail pane should hide after narrowing: %q", tt.Texts())
	}
	if len(tt.Untracked()) != 0 || len(tt.StaticEffects()) != 0 {
		t.Fatalf("reactivity: %v %v", tt.Untracked(), tt.StaticEffects())
	}
}

func TestTimelineSplitMergeParents(t *testing.T) {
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
	a.moveViewToEditor(viewGitTimeline, nil, dropCenter, -1)
	tt.Frame()

	until(t, tt, func() bool { return tt.HasExactText("merge topic") && tt.HasExactText("other.txt") })
	if tt.HasExactText("main.txt") {
		t.Fatal("unexpected file compared to first parent")
	}

	// Switch merge parent using the detail pane's parent switcher.
	click(t, tt, "对比父提交 "+shortCommitHash(git("rev-parse", "HEAD^1")))
	chooseMenuItem(t, tt, "父提交 2 · "+shortCommitHash(second))
	until(t, tt, func() bool { return tt.HasExactText("main.txt") && !tt.HasExactText("other.txt") })
}

func TestTimelineRefBadgeScalesWithListWidth(t *testing.T) {
	root, git := gitWorkspace(t)
	const branch = "perf-editor-pane-long-branch"
	git("switch", "-c", branch)
	write(t, root, "x.go", "package x\n")
	git("add", ".")
	git("commit", "-m", "branch badge width check")
	git("switch", "main")

	a, tt := sourceApp(t, root)
	a.scm.historyScope.Set(gitview.HistoryScope{Mode: gitview.HistoryAll})
	tt.Resize(1400, 720)
	until(t, tt, func() bool { return tt.HasExactText(branch) })
	narrowRef, ok := tt.Find(branch)
	if !ok {
		t.Fatalf("branch %q not found in narrow sidebar", branch)
	}

	// Moving to the wide editor area widens the list pane so the branch badge
	// expands well beyond the narrow sidebar cap (and past the old 110px limit).
	a.moveViewToEditor(viewGitTimeline, nil, dropCenter, -1)
	tt.Frame()
	until(t, tt, func() bool { return tt.HasExactText("branch badge width check") })
	graphBounds := a.dock.gitTimeline.tree.Bounds()
	wideRef, ok := tt.Find(branch)
	if !ok {
		t.Fatalf("branch %q not found in editor timeline", branch)
	}
	if wideRef.X < graphBounds.X || wideRef.X >= graphBounds.X+graphBounds.W {
		t.Fatalf("expected ref badge inside left graph pane: graph=%v ref=%v", graphBounds, wideRef)
	}
	if wideRef.W <= narrowRef.W+40 || wideRef.W <= 120 {
		t.Fatalf("expected ref badge to expand with timeline list width: narrow=%v wide=%v", narrowRef, wideRef)
	}
}

func TestGitTimelineHeightDefaultAndPersistence(t *testing.T) {
	root, _ := gitWorkspace(t)
	store := settings.Store{Dir: t.TempDir()}

	a := newConfiguredApp(root, store)
	a.panel.Set(source)
	tt := ui.NewTester(a.view, 1050, 1200)
	t.Cleanup(func() {
		tt.Close()
		if done := a.dock.savePending; done != nil {
			<-done
		}
		a.prefs.wait()
	})
	until(t, tt, func() bool { return a.git.Peek() != nil && tt.HasExactText("时间线") })

	// On a tall window, timeline defaults to a bounded height instead of consuming
	// almost the entire sidebar height.
	hdr, ok := tt.Find("时间线")
	if !ok {
		t.Fatal("timeline header not found")
	}
	if timelineH := 1200 - hdr.Y; timelineH > 400 {
		t.Fatalf("default timeline height too tall on 1200px window: got %.1f (header Y=%.1f)", timelineH, hdr.Y)
	}

	// Dragging the changes/timeline divider updates height, survives switching
	// sidebar views, and persists across restart.
	divider, ok := tt.Find("分隔条")
	if !ok {
		t.Fatal("changes/timeline divider not found")
	}
	before := a.dock.gitTimelineHeight.Peek()
	tt.Drag(divider.Center(), ui.Point{X: divider.Center().X, Y: divider.Center().Y - 80})
	after := a.dock.gitTimelineHeight.Peek()
	if after <= before+40 {
		t.Fatalf("dragging divider up did not increase timeline height: before=%.1f after=%.1f", before, after)
	}

	// Switch away to Explorer and back: height must be preserved.
	a.panel.Set(explorer)
	tt.Frame()
	a.panel.Set(source)
	tt.Frame()
	if got := a.dock.gitTimelineHeight.Peek(); got != after {
		t.Fatalf("timeline height reset after panel switch: got %.1f want %.1f", got, after)
	}

	// Debounced persistence writes the resized height to workbench_layout.json.
	tt.Advance(500 * time.Millisecond)
	tt.Frame()
	if done := a.dock.savePending; done != nil {
		<-done
	}
	restarted := newConfiguredApp(root, store)
	if got := restarted.dock.gitTimelineHeight.Peek(); got != after {
		t.Fatalf("timeline height did not persist across restart: got %.1f want %.1f", got, after)
	}
}

func TestTimelineCommitContextMenuActions(t *testing.T) {
	root, git := gitWorkspace(t)
	bare := t.TempDir()
	git("init", "--bare", bare)
	git("remote", "add", "origin", bare)
	git("remote", "add", "gh", "https://github.com/Open-Mte/Mte.git")
	git("push", "-u", "origin", "main")
	baseHash := git("rev-parse", "HEAD")

	git("switch", "-c", "feat-pick")
	write(t, root, "pick.txt", "picked content\n")
	git("add", ".")
	git("commit", "-m", "feat: add pick", "-m", "detailed pick body")
	pickHash := git("rev-parse", "HEAD")

	git("switch", "main")
	write(t, root, "main.txt", "main content\n")
	git("add", ".")
	git("commit", "-m", "chore: main work")

	a, tt := sourceApp(t, root)
	a.scm.historyScope.Set(gitview.HistoryScope{Mode: gitview.HistoryAll})
	click(t, tt, "工作区更改")
	until(t, tt, func() bool {
		if !tt.HasExactText("feat: add pick") || !tt.HasExactText("chore: main work") {
			return false
		}
		_, ok := a.commitCards.remotesFor(root)
		return ok
	})

	rightClickCommit := func(subject string) {
		t.Helper()
		until(t, tt, func() bool {
			tt.MoveTo(ui.Point{X: 1, Y: 1})
			closeOpenMenu(tt)
			tt.Frame()
			if err := tt.RightClick(subject); err != nil {
				return false
			}
			return len(openMenuLabels(tt)) > 0
		})
	}
	chooseCommitMenu := func(subject string, path ...string) {
		t.Helper()
		until(t, tt, func() bool {
			rightClickCommit(subject)
			if err := tryChooseMenuItem(tt, path...); err != nil {
				closeOpenMenu(tt)
				return false
			}
			return true
		})
	}

	// On main (tracking origin/main): Compare with Remote is enabled, Compare with Merge Base is disabled.
	rightClickCommit("feat: add pick")
	labels := openMenuLabels(tt)
	for _, want := range []string{
		loc.GitOpenChanges(),
		loc.GitOpenOnRemote("GitHub"),
		loc.GitCheckout(),
		loc.GitCheckoutDetachedCommit(),
		loc.GitCreateMenu(),
		loc.GitDeleteBranchSubmenu(),
		loc.GitCreateTag(),
		loc.GitCherryPick(),
		loc.GitCompareWithRemote(),
		loc.GitCompareWithMergeBase(),
		loc.GitCompareAgainst(),
		loc.GitCopyCommitHash(),
		loc.GitCopyCommitMessage(),
	} {
		if !strings.Contains(strings.Join(labels, "\n"), want) {
			t.Fatalf("commit context menu missing %q: %q", want, labels)
		}
	}
	if found, enabled := menuItemEnabled(tt, loc.GitCompareWithRemote()); !found || !enabled {
		t.Fatalf("on main with upstream, Compare with Remote = (found=%v, enabled=%v), want (true, true)", found, enabled)
	}
	if found, enabled := menuItemEnabled(tt, loc.GitCompareWithMergeBase()); !found || enabled {
		t.Fatalf("on main tracking origin/main, Compare with Merge Base = (found=%v, enabled=%v), want (true, false)", found, enabled)
	}

	// Copy Commit Message copies full message (subject + body).
	chooseMenuItem(t, tt, loc.GitCopyCommitMessage())
	until(t, tt, func() bool { return tt.Clipboard() == "feat: add pick\n\ndetailed pick body" })

	// Open Changes opens a multi-file diff editor tab directly (no file picker).
	chooseCommitMenu("feat: add pick", loc.GitOpenChanges())
	gitIdle(t, a, tt)
	until(t, tt, func() bool {
		d := a.current()
		return d != nil && d.multiDiff != nil && d.multiDiff.target != nil &&
			d.multiDiff.target.Hash == pickHash && len(d.multiDiff.entries) == 1 &&
			d.multiDiff.entries[0].change.Path == "pick.txt" &&
			d.multiDiff.entries[0].state.Peek().diff != nil
	})
	if a.picker.Peek() != nil {
		t.Fatal("Open Changes should open multi-file diff tab directly without a file picker")
	}

	// Compare with Remote opens a multi-file diff editor tab directly comparing origin/main -> feat-pick.
	a.closeCurrent()
	tt.Frame()
	chooseCommitMenu("feat: add pick", loc.GitCompareWithRemote())
	gitIdle(t, a, tt)
	until(t, tt, func() bool {
		d := a.current()
		return d != nil && d.multiDiff != nil && d.multiDiff.baseHash == baseHash &&
			d.multiDiff.target != nil && d.multiDiff.target.Hash == pickHash &&
			len(d.multiDiff.entries) == 1 && d.multiDiff.entries[0].change.Path == "pick.txt" &&
			d.multiDiff.entries[0].state.Peek().diff != nil
	})

	// Create Tag at commit, then verify Delete Tag submenu removes it.
	chooseCommitMenu("feat: add pick", loc.GitCreateTag())
	until(t, tt, func() bool { return a.scm.prompt.Peek() != nil })
	tt.Type("v0.9-pick")
	tt.Key(0, ui.KeyEnter)
	gitIdle(t, a, tt)
	if got := git("rev-parse", "refs/tags/v0.9-pick"); got != pickHash {
		t.Fatalf("tag v0.9-pick points to %q, want %q", got, pickHash)
	}
	until(t, tt, func() bool {
		rightClickCommit("feat: add pick")
		found := strings.Contains(strings.Join(openMenuLabels(tt), "\n"), loc.GitDeleteTagSubmenu())
		closeOpenMenu(tt)
		return found
	})
	chooseCommitMenu("feat: add pick", loc.GitDeleteTagSubmenu(), "v0.9-pick")
	until(t, tt, func() bool { return a.scm.question.Peek() != nil })
	click(t, tt, loc.Delete())
	gitIdle(t, a, tt)
	if tags := git("tag", "--list", "v0.9-pick"); tags != "" {
		t.Fatalf("Delete Tag submenu did not remove v0.9-pick: %q", tags)
	}
	until(t, tt, func() bool {
		rightClickCommit("feat: add pick")
		found := strings.Contains(strings.Join(openMenuLabels(tt), "\n"), loc.GitDeleteTagSubmenu())
		closeOpenMenu(tt)
		return !found
	})

	// Checkout feat-pick via Checkout submenu (no upstream -> Compare with Remote disabled, Compare with Merge Base enabled).
	chooseCommitMenu("feat: add pick", loc.GitCheckout(), "feat-pick")
	gitIdle(t, a, tt)
	if got := git("branch", "--show-current"); got != "feat-pick" {
		t.Fatalf("Checkout submenu did not switch to feat-pick: got %q", got)
	}
	until(t, tt, func() bool {
		rightClickCommit("feat: add pick")
		_, remoteOn := menuItemEnabled(tt, loc.GitCompareWithRemote())
		_, baseOn := menuItemEnabled(tt, loc.GitCompareWithMergeBase())
		closeOpenMenu(tt)
		return !remoteOn && baseOn
	})

	// Compare with Merge Base on feat-pick opens multi-file diff tab comparing origin/main (baseHash) -> feat-pick (pickHash).
	a.closeCurrent()
	tt.Frame()
	chooseCommitMenu("feat: add pick", loc.GitCompareWithMergeBase())
	gitIdle(t, a, tt)
	until(t, tt, func() bool {
		d := a.current()
		return d != nil && d.multiDiff != nil && d.multiDiff.baseHash == baseHash &&
			d.multiDiff.target != nil && d.multiDiff.target.Hash == pickHash &&
			len(d.multiDiff.entries) == 1 && d.multiDiff.entries[0].change.Path == "pick.txt" &&
			d.multiDiff.entries[0].state.Peek().diff != nil
	})

	// Trying to delete the currently active branch does not delete it and does not open confirmation.
	chooseCommitMenu("feat: add pick", loc.GitDeleteBranchSubmenu(), "feat-pick")
	tt.Frame()
	if a.scm.question.Peek() != nil {
		t.Fatal("deleting active branch should show info notification instead of confirmation")
	}
	if got := git("branch", "--show-current"); got != "feat-pick" {
		t.Fatalf("active branch unexpectedly changed: %q", got)
	}

	// Checkout (Detached) detaches HEAD to base commit.
	chooseCommitMenu("base", loc.GitCheckoutDetachedCommit())
	gitIdle(t, a, tt)
	if got := git("rev-parse", "HEAD"); got != baseHash {
		t.Fatalf("Checkout (Detached) HEAD = %q, want %q", got, baseHash)
	}
	if got := git("branch", "--show-current"); got != "" {
		t.Fatalf("expected detached HEAD, still on branch %q", got)
	}

	// Create Branch from base commit.
	chooseCommitMenu("base", loc.GitCreateMenu())
	until(t, tt, func() bool { return a.scm.prompt.Peek() != nil })
	tt.Type("from-base")
	tt.Key(0, ui.KeyEnter)
	gitIdle(t, a, tt)
	if got := git("branch", "--show-current"); got != "from-base" {
		t.Fatalf("Create Branch did not switch to from-base: got %q", got)
	}
	until(t, tt, func() bool { return tt.HasExactText("from-base") })

	// Checkout main via Checkout submenu on chore: main work.
	chooseCommitMenu("chore: main work", loc.GitCheckout(), "main")
	gitIdle(t, a, tt)
	if got := git("branch", "--show-current"); got != "main" {
		t.Fatalf("Checkout submenu did not switch to main: got %q", got)
	}

	// Delete Branch submenu removes non-current branch from-base on base commit after confirmation.
	chooseCommitMenu("base", loc.GitDeleteBranchSubmenu(), "from-base")
	until(t, tt, func() bool { return a.scm.question.Peek() != nil })
	click(t, tt, loc.Delete())
	gitIdle(t, a, tt)
	if branches := git("branch", "--list", "from-base"); branches != "" {
		t.Fatalf("Delete Branch did not remove from-base: %q", branches)
	}

	// Cherry-pick feat: add pick onto main.
	chooseCommitMenu("feat: add pick", loc.GitCherryPick())
	gitIdle(t, a, tt)
	pickedBytes, err := os.ReadFile(filepath.Join(root, "pick.txt"))
	if err != nil || string(pickedBytes) != "picked content\n" {
		t.Fatalf("cherry-pick did not apply pick.txt: %q, %v", string(pickedBytes), err)
	}

	if len(tt.Untracked()) != 0 || len(tt.StaticEffects()) != 0 {
		t.Fatalf("reactivity: %v %v", tt.Untracked(), tt.StaticEffects())
	}
}

func TestMultiDiffTabRendersMultipleFilesAndCollapseAll(t *testing.T) {
	root, git := gitWorkspace(t)
	write(t, root, "a.go", "package a\n")
	write(t, root, "sub/b.go", "package b\n")
	write(t, root, "sub/c.txt", strings.Repeat("hello\n", 160))
	git("add", ".")
	git("commit", "-m", "multi file commit")

	a, tt := sourceApp(t, root)
	click(t, tt, "工作区更改")
	until(t, tt, func() bool { return tt.HasExactText("multi file commit") })

	if err := tt.RightClick("multi file commit"); err != nil {
		t.Fatal(err)
	}
	chooseMenuItem(t, tt, loc.GitOpenChanges())
	gitIdle(t, a, tt)

	until(t, tt, func() bool {
		d := a.current()
		if d == nil || d.multiDiff == nil || len(d.multiDiff.entries) != 3 {
			return false
		}
		for _, e := range d.multiDiff.entries {
			if !e.state.Peek().loaded {
				return false
			}
		}
		return true
	})
	d := a.current()
	if a.picker.Peek() != nil {
		t.Fatal("multi-file Open Changes should not show file picker")
	}
	for _, e := range d.multiDiff.entries {
		diff := e.state.Peek().diff
		if diff == nil || !diff.FitContent || !diff.NoScrollbars || diff.ExpandUnchanged {
			t.Fatalf("multi-diff entry %q should use FitContent, NoScrollbars, and collapsed unchanged regions by default", e.change.Path)
		}
	}
	for _, name := range []string{"a.go", "b.go", "c.txt"} {
		if !tt.HasExactText(name) {
			t.Fatalf("multi-diff view missing file %q: %q", name, tt.Texts())
		}
	}

	// Collapse All hides all entries; Expand All restores them.
	click(t, tt, loc.GitMultiDiffCollapseAll())
	if !d.multiDiff.allCollapsed() {
		t.Fatal("Collapse All did not collapse all multi-diff entries")
	}
	click(t, tt, loc.GitMultiDiffExpandAll())
	if d.multiDiff.allCollapsed() {
		t.Fatal("Expand All did not expand multi-diff entries")
	}

	// Verify sticky file header stays pinned at top of the multi-diff viewport while scrolling through a tall file.
	bHeaderBefore, ok := tt.Find("sub/b.go")
	if !ok {
		t.Fatal("sub/b.go header not found")
	}
	cHeaderBefore, ok := tt.Find("sub/c.txt")
	if !ok {
		t.Fatal("sub/c.txt header not found")
	}
	topY := a.tabs.active.Peek().body.Bounds().Y
	// Scroll down into sub/c.txt (160 added lines) so a.go and sub/b.go scroll off while sub/c.txt sticks to the top.
	scrollPt := ui.Point{X: cHeaderBefore.Center().X, Y: cHeaderBefore.Center().Y + 40}
	for range 6 {
		tt.Scroll(scrollPt, 0, 240)
	}
	tt.Frame()
	if d.multiDiff.scroll.Y() <= 0 {
		t.Fatalf("multi-diff scroll did not move: scrollY = %.1f", d.multiDiff.scroll.Y())
	}
	cHeaderAfter, ok := tt.Find("sub/c.txt")
	if !ok {
		t.Fatal("sub/c.txt header not found after scroll")
	}
	if delta := cHeaderAfter.Y - topY; delta < -2 || delta > 2 {
		t.Fatalf("sticky sub/c.txt header Y = %.1f, want pinned near top %.1f (was %.1f; sub/b.go was %.1f; scrollY=%.1f)",
			cHeaderAfter.Y, topY, cHeaderBefore.Y, bHeaderBefore.Y, d.multiDiff.scroll.Y())
	}
	// Scroll back to top so a.go is visible for clicking Open File.
	for range 8 {
		tt.Scroll(scrollPt, 0, -240)
	}
	tt.Frame()

	// Clicking Open File on a file header opens the file at that commit read-only (not a single-file diff).
	click(t, tt, loc.OpenFile())
	until(t, tt, func() bool {
		cur := a.current()
		return cur != nil && cur.edit != nil && cur.edit.ReadOnly && cur.diff == nil && cur.multiDiff == nil &&
			cur.commit != nil && cur.isGitPreview() && cur.buffer.String() == "package a\n"
	})

	if len(tt.Untracked()) != 0 || len(tt.StaticEffects()) != 0 {
		t.Fatalf("reactivity: %v %v", tt.Untracked(), tt.StaticEffects())
	}
}

func TestCommitRefBadgesRules(t *testing.T) {
	allScope := gitview.HistoryScope{Mode: gitview.HistoryAll}
	autoScope := gitview.HistoryScope{Mode: gitview.HistoryAuto}

	// 1. Local branch only -> single local badge.
	localOnly := &gitview.Commit{LocalBranches: []string{"feature"}}
	got := commitRefBadges(localOnly, nil, allScope, 2)
	want := []commitRefBadge{{kind: refBadgeLocal, label: "feature", color: 2}}
	if !slices.Equal(got, want) {
		t.Fatalf("local-only badges = %+v, want %+v", got, want)
	}

	// 2. Local + matching remote branch -> local badge + matching-color remote badge.
	localAndRemote := &gitview.Commit{
		LocalBranches:  []string{"abstract_notification_service"},
		RemoteBranches: []string{"origin/abstract_notification_service"},
	}
	got = commitRefBadges(localAndRemote, nil, allScope, 3)
	want = []commitRefBadge{
		{kind: refBadgeLocal, label: "abstract_notification_service", color: 3},
		{kind: refBadgeRemote, label: "origin/abstract_notification_service", color: 3},
	}
	if !slices.Equal(got, want) {
		t.Fatalf("local+remote badges = %+v, want %+v", got, want)
	}

	// 3. Remote-only branch (no local branch) -> single remote badge (cloud icon inside pill, no duplicate).
	remoteOnly := &gitview.Commit{
		RemoteBranches: []string{"origin/feat/pagedfile"},
		HasRemote:      true,
	}
	got = commitRefBadges(remoteOnly, nil, allScope, 1)
	want = []commitRefBadge{{kind: refBadgeRemote, label: "origin/feat/pagedfile", color: 1}}
	if !slices.Equal(got, want) {
		t.Fatalf("remote-only badges = %+v, want %+v", got, want)
	}
	// In Auto mode, unrelated remote-only commits show no badge.
	if gotAuto := commitRefBadges(remoteOnly, &gitview.Status{Branch: "feat/issue-24"}, autoScope, 1); len(gotAuto) != 0 {
		t.Fatalf("auto mode leaked unrelated remote badge: %+v", gotAuto)
	}

	// 4. HEAD + unrelated remote (origin/main) + other local (main) -> HEAD, distinct-color remote, local.
	headMulti := &gitview.Commit{
		Head:           true,
		LocalBranches:  []string{"feat/issue-24", "main"},
		RemoteBranches: []string{"origin/main"},
	}
	status := &gitview.Status{Branch: "feat/issue-24"}
	got = commitRefBadges(headMulti, status, allScope, 0)
	want = []commitRefBadge{
		{kind: refBadgeHead, label: "feat/issue-24", color: 0},
		{kind: refBadgeRemote, label: "origin/main", color: 1},
		{kind: refBadgeLocal, label: "main", color: 0},
	}
	if !slices.Equal(got, want) {
		t.Fatalf("HEAD+remote+local badges = %+v, want %+v", got, want)
	}

	// 5. Tag-only commit -> single tag badge.
	tagOnly := &gitview.Commit{Tags: []string{"v0.1.8"}}
	got = commitRefBadges(tagOnly, nil, allScope, 0)
	want = []commitRefBadge{{kind: refBadgeTag, label: "v0.1.8", color: 0}}
	if !slices.Equal(got, want) {
		t.Fatalf("tag-only badges = %+v, want %+v", got, want)
	}
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (fn roundTripFunc) RoundTrip(req *http.Request) (*http.Response, error) { return fn(req) }

func TestCommitAuthorAvatarURLAndHoverCard(t *testing.T) {
	if got := commitAuthorAvatarURL("31614024+MaLuns@users.noreply.github.com"); got != "https://avatars.githubusercontent.com/u/31614024?s=40" {
		t.Fatalf("github numeric noreply URL = %q", got)
	}
	if got := commitAuthorAvatarURL("Octocat@users.noreply.github.com"); got != "https://github.com/octocat.png?size=40" {
		t.Fatalf("github login noreply URL = %q", got)
	}
	if got := commitAuthorAvatarURL("dev@openmte.dev"); !strings.HasPrefix(got, "https://www.gravatar.com/avatar/") || !strings.HasSuffix(got, "?s=40&d=404") {
		t.Fatalf("gravatar URL = %q", got)
	}
	for _, skip := range []string{"", "not.committed.yet", "tests@example.com", "a@localhost", "invalid"} {
		if got := commitAuthorAvatarURL(skip); got != "" {
			t.Fatalf("commitAuthorAvatarURL(%q) = %q, want empty", skip, got)
		}
	}

	var pngBuf bytes.Buffer
	img := image.NewRGBA(image.Rect(0, 0, 2, 2))
	img.Set(0, 0, color.RGBA{R: 0x33, G: 0x88, B: 0xff, A: 0xff})
	if err := png.Encode(&pngBuf, img); err != nil {
		t.Fatal(err)
	}
	pngBytes := pngBuf.Bytes()

	root, git := gitWorkspace(t)
	git("config", "user.email", "31614024+MaLuns@users.noreply.github.com")
	write(t, root, "a.txt", "hello\n")
	git("add", ".")
	git("commit", "-m", "avatar commit")
	git("tag", "v0.2.0")

	var requestedURL string
	a := newApp(root)
	a.avatarClient = &http.Client{
		Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
			requestedURL = req.URL.String()
			return &http.Response{
				StatusCode: http.StatusOK,
				Header:     http.Header{"Content-Type": []string{"image/png"}},
				Body:       io.NopCloser(bytes.NewReader(pngBytes)),
			}, nil
		}),
	}
	g, err := gitview.Read(t.Context(), root)
	if err != nil {
		t.Fatal(err)
	}
	a.git.Set(&g)
	history := a.newTimeline()
	tt := ui.NewTester(func() {
		ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Background(defaultPaletteFor(mygo.ThemeSystem).panelBG)).Children(func() {
			history.header()
			history.list()
		})
	}, 520, 320)
	defer tt.Close()

	until(t, tt, func() bool { return tt.HasExactText("avatar commit") })
	rowEl, ok := tt.Find("avatar commit")
	if !ok {
		t.Fatal("commit row not found")
	}
	tt.MoveTo(rowEl.Center())
	tt.Advance(timelineHoverDelay + 50*time.Millisecond)
	until(t, tt, func() bool {
		return tt.HasExactText("v0.2.0") && a.commitCards.avatar("31614024+maluns@users.noreply.github.com").src != nil
	})
	if requestedURL != "https://avatars.githubusercontent.com/u/31614024?s=40" {
		t.Fatalf("requested avatar URL = %q", requestedURL)
	}
	if len(tt.Untracked()) != 0 || len(tt.StaticEffects()) != 0 {
		t.Fatalf("reactivity: %v %v", tt.Untracked(), tt.StaticEffects())
	}
}

func TestCommitMessageCoAuthorsAndMarkdownFormatting(t *testing.T) {
	body := strings.Join([]string{
		"* feat(app): 抽象消息通知服务",
		"",
		"Co-authored-by: copilot-swe-agent[bot] <198982749+Copilot@users.noreply.github.com>",
		"Agent-Logs-Url: https://github.com/copilot/tasks/5af626cb",
		"---------",
		"Co-authored-by: copilot-swe-agent[bot] <198982749+Copilot@users.noreply.github.com>",
	}, "\n")

	coAuthors := parseCommitCoAuthors(body)
	wantCo := []commitCoAuthor{{Name: "copilot-swe-agent[bot]", Email: "198982749+Copilot@users.noreply.github.com"}}
	if !slices.Equal(coAuthors, wantCo) {
		t.Fatalf("coAuthors = %+v, want %+v", coAuthors, wantCo)
	}

	remote := gitview.RemoteCommitLink{
		Provider: "GitHub",
		URL:      "https://github.com/Open-Mte/Mte/commit/c8de8e6000000000000000000000000000000000",
	}
	subj := linkifyCommitLine("feat(app): 抽象消息通知服务 (#21) `keep #99`", remote)
	if !strings.Contains(subj, "[#21](https://github.com/Open-Mte/Mte/issues/21)") || !strings.Contains(subj, "`keep #99`") {
		t.Fatalf("formatted subject = %q", subj)
	}

	md := formatCommitMarkdown(body, remote)
	for _, want := range []string{
		"[198982749+Copilot@users.noreply.github.com](mailto:198982749+Copilot@users.noreply.github.com)",
		"[https://github.com/copilot/tasks/5af626cb](https://github.com/copilot/tasks/5af626cb)",
		"\n\n---\n",
	} {
		if !strings.Contains(md, want) {
			t.Fatalf("formatted body missing %q:\n%s", want, md)
		}
	}

	// Render a squash commit with Co-authored-by in hover card and verify Co-author header appears.
	root, git := gitWorkspace(t)
	git("remote", "add", "origin", "https://github.com/Open-Mte/Mte.git")
	write(t, root, "note.txt", "hi\n")
	git("add", ".")
	git("commit", "-m", "feat(app): squash pr (#21)", "-m", body)

	a := newApp(root)
	a.avatarClient = &http.Client{
		Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
			return &http.Response{StatusCode: http.StatusNotFound, Body: io.NopCloser(strings.NewReader(""))}, nil
		}),
	}
	g, err := gitview.Read(t.Context(), root)
	if err != nil {
		t.Fatal(err)
	}
	a.git.Set(&g)
	history := a.newTimeline()
	tt := ui.NewTester(func() {
		ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Background(defaultPaletteFor(mygo.ThemeSystem).panelBG)).Children(func() {
			history.header()
			history.list()
		})
	}, 520, 420)
	defer tt.Close()

	until(t, tt, func() bool { return tt.HasExactText("feat(app): squash pr (#21)") })
	rowEl, ok := tt.Find("feat(app): squash pr (#21)")
	if !ok {
		t.Fatal("squash commit row not found")
	}
	tt.MoveTo(rowEl.Center())
	tt.Advance(timelineHoverDelay + 50*time.Millisecond)
	until(t, tt, func() bool {
		return tt.HasExactText("copilot-swe-agent[bot]") && tt.HasExactText("("+loc.GitCoAuthor()+")")
	})
	if len(tt.Untracked()) != 0 || len(tt.StaticEffects()) != 0 {
		t.Fatalf("reactivity: %v %v", tt.Untracked(), tt.StaticEffects())
	}
}

func TestTimelineScopePersistenceAcrossRestartAndDeletedRef(t *testing.T) {
	root, git := gitWorkspace(t)
	git("switch", "-c", "side")
	git("commit", "--allow-empty", "-m", "side commit")
	git("switch", "-c", "ephemeral")
	git("commit", "--allow-empty", "-m", "ephemeral commit")
	git("switch", "main")
	store := settings.Store{Dir: t.TempDir()}

	// 1. Switch to All with 0 open editor tabs, close session, and verify persistence.
	a1, tt1, c1 := sessionApp(t, root, store, "")
	a1.panel.Set(source)
	tt1.Frame()
	until(t, tt1, func() bool { return tt1.HasExactText("base") && tt1.HasExactText(loc.GitAuto()) })
	click(t, tt1, loc.GitFilterBranches())
	until(t, tt1, func() bool { return a1.picker.Peek() != nil && tt1.HasExactText(loc.GitAll()) })
	click(t, tt1, loc.GitAll())
	click(t, tt1, loc.QuickPickConfirm())
	until(t, tt1, func() bool { return tt1.HasExactText(loc.GitAll()) && tt1.HasExactText("side commit") })
	closeSession(t, a1, tt1, c1)

	saved, err := readSession(store, root)
	if err != nil || saved == nil || saved.GitHistoryScopes[filepath.Clean(root)].Mode != "all" {
		t.Fatalf("saved session missing All history scope: snap=%+v err=%v", saved, err)
	}

	// 2. Restart restores All automatically; then select specific ref "ephemeral" and save.
	a2, tt2, c2 := sessionApp(t, root, store, "")
	a2.panel.Set(source)
	tt2.Frame()
	until(t, tt2, func() bool {
		return tt2.HasExactText(loc.GitAll()) && tt2.HasExactText("side commit") && tt2.HasExactText("ephemeral commit")
	})
	click(t, tt2, loc.GitFilterBranches())
	until(t, tt2, func() bool { return a2.picker.Peek() != nil && tt2.HasExactText("ephemeral") })
	click(t, tt2, "ephemeral")
	click(t, tt2, loc.QuickPickConfirm())
	until(t, tt2, func() bool {
		return tt2.HasExactText("ephemeral") && tt2.HasExactText("ephemeral commit") && !tt2.HasExactText(loc.GitAll())
	})
	closeSession(t, a2, tt2, c2)

	// 3. Delete "ephemeral" outside the app, restart -> falls back gracefully to Auto.
	git("branch", "-D", "ephemeral")
	a3, tt3, c3 := sessionApp(t, root, store, "")
	a3.panel.Set(source)
	tt3.Frame()
	until(t, tt3, func() bool {
		return tt3.HasExactText(loc.GitAuto()) && tt3.HasExactText("base") && !tt3.HasExactText("ephemeral commit")
	})
	if got := a3.scm.historyScope.Peek(); got.Mode != gitview.HistoryAuto {
		t.Fatalf("expected fallback to Auto after deleted ref, got %+v", got)
	}

	// 4. Switching back to Auto with no open tabs removes the session file cleanly on close.
	closeSession(t, a3, tt3, c3)
	if after, err := readSession(store, root); err != nil || after != nil {
		t.Fatalf("expected clean session removal after fallback to Auto: snap=%+v err=%v", after, err)
	}

	// 5. Per-repo scope map keeps independent scopes for multiple repositories.
	a4 := newConfiguredApp(root, store)
	repoA := filepath.Join(root, "repo-a")
	repoB := filepath.Join(root, "repo-b")
	a4.setHistoryScopeFor(repoA, gitview.HistoryScope{Mode: gitview.HistoryAll})
	a4.setHistoryScopeFor(repoB, gitview.HistoryScope{Mode: gitview.HistoryRefs, Refs: []string{"refs/heads/dev"}})
	snapScopes := a4.snapshotGitHistoryScopes()
	a4.resetGitHistoryScopes()
	if got := a4.historyScopeFor(repoA); got.Mode != gitview.HistoryAuto {
		t.Fatalf("reset did not clear repoA scope: %+v", got)
	}
	a4.restoreGitHistoryScopes(snapScopes)
	if got := a4.historyScopeFor(repoA); got.Mode != gitview.HistoryAll {
		t.Fatalf("repoA restored scope = %+v, want All", got)
	}
	if got := a4.historyScopeFor(repoB); got.Mode != gitview.HistoryRefs || !slices.Equal(got.Refs, []string{"refs/heads/dev"}) {
		t.Fatalf("repoB restored scope = %+v, want [refs/heads/dev]", got)
	}
}

func TestTimelineAutoScrollsOnNewCommitPushAndRefresh(t *testing.T) {
	root, git := gitWorkspace(t)
	remote := filepath.Join(t.TempDir(), "remote.git")
	git("init", "--bare", remote)
	git("remote", "add", "origin", remote)
	for i := 1; i <= 24; i++ {
		git("commit", "--allow-empty", "-m", fmt.Sprintf("commit %02d", i))
	}
	git("push", "-u", "origin", "main")

	a := newApp(root)
	g, err := gitview.Read(t.Context(), root)
	if err != nil {
		t.Fatal(err)
	}
	a.git.Set(&g)
	history := a.newTimeline()
	tt := ui.NewTester(func() {
		ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Background(defaultPaletteFor(mygo.ThemeSystem).panelBG)).Children(func() {
			history.header()
			history.list()
		})
	}, 360, 220)
	defer tt.Close()

	until(t, tt, func() bool { return tt.HasExactText("commit 24") })
	if first, _ := history.tree.Visible(); first != 0 {
		t.Fatalf("initial first visible row = %d, want 0", first)
	}

	// 1. New commit while at the top must stay at row 0 and display the new commit
	// immediately (rather than letting virtual list anchor-pinning hide it above).
	git("commit", "--allow-empty", "-m", "brand new commit")
	g2, err := gitview.Read(t.Context(), root)
	if err != nil {
		t.Fatal(err)
	}
	a.git.Set(&g2)
	until(t, tt, func() bool {
		first, _ := history.tree.Visible()
		return first == 0 && tt.HasExactText("brand new commit")
	})

	// 2. Scroll down into older commits; an unchanged status refresh (like saving a file)
	// must NOT yank the viewport back to the top.
	history.tree.ScrollTo(12, s.Start)
	tt.Frame()
	if first, _ := history.tree.Visible(); first < 8 {
		t.Fatalf("failed to scroll down: first=%d", first)
	}
	gSame, err := gitview.Read(t.Context(), root)
	if err != nil {
		t.Fatal(err)
	}
	a.git.Set(&gSame)
	tt.Advance(50 * time.Millisecond)
	until(t, tt, func() bool { return len(history.rows.Peek()) == 26 })
	if first, _ := history.tree.Visible(); first < 8 {
		t.Fatalf("unchanged history refresh yanked scroll back to top: first=%d", first)
	}

	// 3. Pushing updates HEAD's remote refs (origin/main) and scrolls HEAD back into view.
	git("push", "origin", "main")
	gPushed, err := gitview.Read(t.Context(), root)
	if err != nil {
		t.Fatal(err)
	}
	a.git.Set(&gPushed)
	until(t, tt, func() bool {
		first, _ := history.tree.Visible()
		return first == 0 && tt.HasExactText("brand new commit")
	})

	// 4. Scroll down again and click the explicit Refresh History button:
	// must reload history and scroll back to top even when scrolled down.
	history.tree.ScrollTo(12, s.Start)
	tt.Frame()
	if first, _ := history.tree.Visible(); first < 8 {
		t.Fatalf("failed to scroll down before refresh: first=%d", first)
	}
	git("commit", "--allow-empty", "-m", "after manual refresh")
	click(t, tt, loc.GitRefreshHistory())
	until(t, tt, func() bool {
		first, _ := history.tree.Visible()
		return first == 0 && tt.HasExactText("after manual refresh")
	})

	if len(tt.Untracked()) != 0 || len(tt.StaticEffects()) != 0 {
		t.Fatalf("reactivity: %v %v", tt.Untracked(), tt.StaticEffects())
	}
}
