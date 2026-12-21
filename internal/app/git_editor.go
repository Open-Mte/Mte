package app

import (
	"cmp"
	"context"
	"path/filepath"
	"strconv"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"

	"mte/internal/gitview"
	"mte/internal/loc"
	"mte/internal/pathutil"
	"mte/internal/textfile"
)

// Only visible text views own a comparison. A new status, a different
// repository, or an unmount invalidates both the base and any pending peek.
type gitEditor struct {
	a           *app
	doc         *document
	root        string
	change      gitview.Change
	base        *ui.Signal[*gitBase]
	conflicts   *ui.Signal[*conflictScan]
	preview     *ui.Signal[*gitPeek]
	lineMarkers bool
	request     int
}

type gitBase struct {
	raw string
	buf *editor.Buffer
}

type gitPeek struct {
	diff     *editor.DiffState
	title    string
	previous func()
	next     func()
	stage    func()
}

func (a *app) bindGitEditor(d *document) {
	if d.isUntitled() || d.edit.ReadOnly {
		return
	}
	type target struct {
		status  *gitview.Status
		pending bool
		root    string
		change  gitview.Change
	}
	// Follow the size threshold without reloading the index on each edit.
	smallFile := ui.NewMemo(func() bool {
		d.contentVersion()
		return gitview.CanCompareLines(d.buffer.Len(), d.buffer.LineCount())
	})
	ui.DynamicOn(func() target {
		status := a.git.Get()
		root := cmp.Or(a.scm.repo.Get(), a.root.Get())
		if root == "" {
			return target{}
		}
		path := filepath.ToSlash(a.gitRelative(d.path))
		if !filepath.IsLocal(path) {
			return target{}
		}
		if status == nil {
			if a.gitError.Get() != nil || !a.gitHint ||
				a.prefs.get(gitLineMarkers, workspaceScope) != "true" || !smallFile.Get() ||
				(d.encoding.Get() != textfile.UTF8 && d.encoding.Get() != textfile.UTF8BOM) {
				return target{}
			}
			return target{pending: true, root: root}
		}
		ch := gitview.Change{Path: path}
		folded := pathutil.Fold(path)
		for _, row := range status.Changes {
			if !row.Staged && (row.Path == path || pathutil.Fold(row.Path) == folded && pathutil.Same(filepath.Join(root, row.Path), d.path)) {
				ch = row
				break
			}
		}
		if ch.Status == "U" {
			if a.prefs.get(mergeActions, workspaceScope) != "true" {
				return target{}
			}
		} else if a.prefs.get(gitLineMarkers, workspaceScope) != "true" || !smallFile.Get() ||
			(d.encoding.Get() != textfile.UTF8 && d.encoding.Get() != textfile.UTF8BOM) ||
			(ch.Status != "" && ch.Status != "M" && ch.Status != "?") {
			return target{}
		}
		return target{status: status, root: root, change: ch}
	}, func(t target) {
		if t.status == nil && !t.pending {
			return
		}
		prev := d.gitEdit
		g := &gitEditor{a: a, doc: d, root: t.root, change: t.change,
			base: ui.NewSignal[*gitBase](nil), preview: ui.NewSignal[*gitPeek](nil)}
		d.gitEdit = g
		ui.OnCleanup(func() {
			if d.gitEdit == g {
				d.gitEdit = nil
			}
		})
		if t.pending {
			g.reserveColumn(prev)
			return
		}
		ui.Watch(d.contentVersion, func(_, _ uint64) {
			g.request++
			g.preview.Set(nil)
		})
		if t.change.Status == "U" {
			g.conflictView()
		} else {
			g.watchBase(prev)
		}
		ui.DynamicOn(g.preview.Get, g.peekView)
	})
}

func (g *gitEditor) clearLineMarkers() {
	d, st := g.doc, g.doc.edit
	// DynamicOn mounts the replacement branch before disposing the old one.
	// Only clear shared editor state when no replacement owns line markers.
	if d.gitEdit == nil || d.gitEdit == g || !d.gitEdit.lineMarkers {
		st.ChangeColumn, st.DiffBase, st.ContextMenu, st.OnInput = false, nil, nil, nil
		st.Refresh()
	}
}

func (g *gitEditor) reserveColumn(prev *gitEditor) {
	st := g.doc.edit
	g.lineMarkers = true
	st.ChangeColumn = true
	if prev != nil && prev.root != g.root {
		st.DiffBase = nil
	}
	st.ContextMenu, st.OnInput = nil, nil
	st.Refresh()
	ui.OnCleanup(g.clearLineMarkers)
}

func (g *gitEditor) watchBase(prev *gitEditor) {
	d, st := g.doc, g.doc.edit
	g.lineMarkers = true
	st.ChangeColumn = true
	sameFile := prev != nil && prev.lineMarkers && prev.root == g.root && prev.change.Path == g.change.Path
	var prevBase *gitBase
	if sameFile {
		prevBase = prev.base.Peek()
	} else {
		st.DiffBase = nil
	}
	st.OnInput = g.gutterPress
	st.ContextMenu = func(menu *ui.Menu) {
		if g.base.Peek() == nil {
			return
		}
		menu.Separator()
		g.lineCommands(func(title, _, id string, run func()) {
			if id == "" {
				menu.Item(title).OnClick(run)
			} else {
				g.a.scopedMenuItem(menu, title, id).OnClick(run)
			}
		})
	}
	st.Refresh()
	ui.OnCleanup(g.clearLineMarkers)
	set := func(base *gitBase) {
		g.base.Set(base)
		if st.DiffBase != base.buf {
			st.DiffBase = base.buf
			st.Refresh()
		}
	}
	if g.change.Status == "?" {
		if prevBase != nil && prev.change.Status == "?" {
			set(prevBase)
		} else {
			set(&gitBase{buf: editor.NewBuffer("")})
		}
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	ui.OnCleanup(cancel)
	c, workspace := ui.Current(), g.a.root.Peek()
	if workspace != g.root {
		ctx = gitview.AtRoot(ctx)
	}
	go func() {
		var raw string
		err := checkGitTarget(ctx, workspace, g.root)
		if err == nil {
			raw, err = gitview.IndexText(ctx, g.root, g.change.Path)
		}
		if ctx.Err() != nil {
			return
		}
		if err != nil {
			c.Post(func() {
				if ctx.Err() == nil && d.gitEdit == g && st.DiffBase != nil {
					st.DiffBase = nil
					st.Refresh()
				}
			})
			return // Ignored, non-text, over limit, or no stage-zero entry.
		}
		base := prevBase
		if base == nil || base.raw != raw {
			base = &gitBase{raw, editor.NewBuffer(strings.TrimPrefix(raw, "\uFEFF"))}
		}
		c.Post(func() {
			if ctx.Err() == nil && d.gitEdit == g {
				set(base)
			}
		})
	}()
}

// MyGo's OnGutterClick claims the entire line-number column. Handle just
// the change strip so normal line selection, dragging and folding still work.
func (g *gitEditor) gutterPress(e editor.InputEvent) bool {
	st := g.doc.edit
	if e.Kind != editor.InputPointerDown || e.Button != 0 || e.Mods != 0 || st.DiffBase == nil || e.X >= st.GutterWidth() {
		return false
	}
	offset, ok := st.OffsetAt(ui.Point{X: st.GutterWidth() + 1, Y: e.Y})
	if !ok {
		return false
	}
	r, ok := st.Rect(offset)
	edge := st.GutterWidth()
	if !st.NoFolding {
		edge -= r.H * .8
	}
	if !ok || e.X < edge-11 || e.X >= edge {
		return false
	}
	g.peekLine(st.Buffer.Snapshot().LineOf(offset))
	return true
}

func (g *gitEditor) lineCommands(add func(string, string, string, func())) {
	if g.base.Get() == nil {
		return
	}
	d := g.doc
	add(loc.GitPeekChange(), "peek change diff", "", func() { g.peekLine(d.edit.CursorPos().Line) })
	if g.change.Status != "M" {
		return
	}
	if !d.dirty() {
		if d.edit.Selection().Empty() {
			add(loc.GitStageHunk(), "stage hunk", "", func() { g.applySelection("", d.edit.Selection()) })
		}
		add(loc.GitStageLines(), "stage selected ranges", stageRanges, func() { g.applySelection(stageRanges, d.edit.Selection()) })
	}
	if !d.edit.ReadOnly {
		add(loc.GitRevertLines(), "revert selected ranges", revertRanges, func() { g.applySelection(revertRanges, d.edit.Selection()) })
	}
}

func hunkAt(hunks []editor.DiffHunk, line int, snap editor.Snapshot) int {
	count := snap.LineCount()
	for i, h := range hunks {
		if h.NewStart <= line && line < h.NewEnd ||
			h.NewStart == h.NewEnd && line == min(count-1, h.NewStart) {
			return i
		}
	}
	// MyGo marks a newly added final newline on the trailing empty
	// editor line. Git attaches that newline to the previous line.
	if line == count-1 && snap.Line(line) == "" && len(hunks) > 0 && hunks[len(hunks)-1].NewEnd == line {
		return len(hunks) - 1
	}
	return -1
}

func snapshotBytes(snap editor.Snapshot) string {
	var b strings.Builder
	b.Grow(snap.Len())
	snap.WriteTo(&b)
	return b.String()
}

// Build explicit ranges only on demand. MyGo updates the indicators as
// edits arrive, without starting a Git process or scanning the workspace.
func (g *gitEditor) compareLines(ready func(*gitBase, editor.Snapshot, string, []editor.DiffHunk)) {
	d, base := g.doc, g.base.Peek()
	if d.gitEdit != g || base == nil {
		return
	}
	g.request++
	id, snap, c := g.request, d.buffer.Snapshot(), ui.Current()
	go func() {
		raw := snapshotBytes(snap)
		hunks := gitview.LineChanges(base.raw, raw)
		c.Post(func() {
			if d.gitEdit == g && g.request == id && d.buffer.Version() == snap.Version() {
				ready(base, snap, raw, hunks)
			}
		})
	}()
}

func (g *gitEditor) applySelection(id string, sel editor.Selection) {
	g.compareLines(func(base *gitBase, snap editor.Snapshot, raw string, hunks []editor.DiffHunk) {
		line := snap.LineOf(sel.Start())
		if id == "" {
			i := hunkAt(hunks, line, snap)
			if i < 0 {
				ui.Current().Toast(loc.GitNoLineChange())
				return
			}
			hunks = hunks[i : i+1]
		} else {
			hunks = gitview.SelectedLines(hunks, line, snap.LineOf(max(sel.Start(), sel.End()-1))+1)
		}
		if id == revertRanges {
			g.a.revertLines(g.doc, base.raw, raw, hunks)
			return
		}
		g.a.stageLines(g.root, g.change, base.raw, raw, hunks)
	})
}

func (a *app) stageLines(root string, ch gitview.Change, before, after string, hunks []editor.DiffHunk) {
	if root != a.gitRoot() {
		return
	}
	if len(hunks) == 0 {
		ui.Current().Toast(loc.GitNoLineChange())
		return
	}
	if ch.Staged {
		a.runGit(loc.GitUnstageLines(), false, func(ctx context.Context, root string) error {
			return gitview.UnstageHunks(ctx, root, ch, before, after, hunks)
		}, nil)
	} else if ch.Status == "M" && a.savedForGit([]gitview.Change{ch}) {
		a.runGit(loc.GitStageLines(), false, func(ctx context.Context, root string) error {
			return gitview.StageHunks(ctx, root, ch.Path, before, after, hunks)
		}, nil)
	}
}

func lineRange(snap editor.Snapshot, start, end int) string {
	offset := func(i int) int {
		if i >= snap.LineCount() {
			return snap.Len()
		}
		return snap.LineStart(i)
	}
	return snap.Slice(offset(start), offset(end))
}

func (g *gitEditor) peekLine(line int) {
	g.compareLines(func(base *gitBase, snap editor.Snapshot, raw string, hunks []editor.DiffHunk) {
		i := hunkAt(hunks, line, snap)
		if i < 0 {
			g.preview.Set(nil)
			ui.Current().Toast(loc.GitNoLineChange())
			return
		}
		var show func(int)
		show = func(i int) {
			h := hunks[i]
			old := lineRange(base.buf.Snapshot(), h.OldStart, h.OldEnd)
			now := lineRange(snap, h.NewStart, h.NewEnd)
			p := &gitPeek{diff: g.compareText(old, now, editor.DiffUnified),
				title: loc.GitChangePosition(strconv.Itoa(i+1), strconv.Itoa(len(hunks)))}
			if len(hunks) > 1 {
				p.previous = func() { show((i + len(hunks) - 1) % len(hunks)) }
				p.next = func() { show((i + 1) % len(hunks)) }
			}
			if g.change.Status == "M" {
				p.stage = func() {
					if g.doc.gitEdit == g && g.doc.buffer.Version() == snap.Version() {
						g.a.stageLines(g.root, g.change, base.raw, raw, []editor.DiffHunk{h})
					}
				}
			}
			g.preview.Set(p)
			g.doc.edit.GoTo(editor.Pos{Line: min(h.NewStart, snap.LineCount()-1)})
		}
		show(i)
	})
}

func (g *gitEditor) compareText(left, right string, layout editor.DiffLayout) *editor.DiffState {
	old, now := editor.NewBuffer(left), editor.NewBuffer(right)
	old.SetLanguage(g.doc.language.Peek())
	now.SetLanguage(g.doc.language.Peek())
	return g.a.newDiff(old, now, layout)
}

func gitTextButton(label string, run func()) ui.Element {
	return ui.ButtonBase().KeepFocus().Label(label).Style(action, s.Height(22), s.PaddingX(5), s.TextColor(link),
		s.Disabled(s.TextColor(muted))).OnClick(run).Children(func() {
		ui.Text(label).Style(single, s.FontSize(12))
	})
}

func (g *gitEditor) peekView(p *gitPeek) {
	if p == nil {
		return
	}
	rows := max(p.diff.Old.LineCount(), p.diff.New.LineCount())
	if p.diff.Layout == editor.DiffUnified {
		rows = p.diff.Old.LineCount() + p.diff.New.LineCount()
	}
	ui.Column().Style(s.Height(s.Percent(38)), s.MaxHeight(float32(44+min(rows, 11)*22)), s.BorderWidth(1, 0, 1, 0), s.BorderColor(blue)).Children(func() {
		ui.Row().Style(fixedRow, s.Height(30), s.Gap(4), s.PaddingX(7), s.Background(panelBG)).Children(func() {
			icon(diffIcon, 15).Style(s.TextColor(link))
			ui.Text(p.title).Style(small, single, flex)
			if p.previous != nil {
				iconButton(navBackIcon, loc.CmdPrevChange(), p.previous)
				iconButton(navForwardIcon, loc.CmdNextChange(), p.next)
			}
			if p.stage != nil {
				ui.Show(g.doc.dirty, func() { ui.Text(loc.GitPreviewUnsaved()).Style(single, small) }, func() {
					gitTextButton(loc.GitStageHunk(), p.stage).Disabled(func() bool { return g.a.scm.busy() || g.doc.saving.Get() })
				})
			}
			iconButton(closeIcon, loc.Close(), func() { g.preview.Set(nil) })
		})
		editor.DiffView(p.diff).Style(fill, s.Height(0))
	})
}

// Both kinds of live comparison are immutable. Never read the working
// file to unstage a block from the displayed HEAD → index comparison.
func (a *app) diffStageActions(d *document) {
	diff, ch, root := d.diff, d.change, a.gitRoot()
	if !canPatchDiff(d) {
		return
	}
	id, block, ranges, glyph := stageRanges, loc.GitStageHunk(), loc.GitStageLines(), stageIcon
	if ch.Staged {
		id, block, ranges, glyph = unstageRanges, loc.GitUnstageHunk(), loc.GitUnstageLines(), unstageIcon
	}
	r, ok := diff.SelectedLines()
	selected := ui.NewSignal(ok && r.Side == editor.DiffNew)
	diff.LineSelection = true
	diff.OnLineSelection = func(r editor.DiffLineRange) {
		selected.Set(r.Side == editor.DiffNew)
	}
	diff.HunkActions = true
	diff.RenderHunkActions = func(_ ui.Element, target *editor.DiffHunkActions) {
		gitTextButton(block, func() {
			if root == a.gitRoot() {
				a.applyDiffLines(d, id, []editor.DiffHunk{target.Hunk})
			}
		}).Style(s.Background(s.Palette.Surface), s.Height(18), s.BorderWidth(1), s.BorderColor(s.Palette.Border)).
			Disabled(a.scm.busy)
	}
	// Only present the range shortcut while the right side has a selection.
	ui.Show(selected, func() {
		iconButton(glyph, ranges, func() {
			if r, ok := diff.SelectedLines(); ok && r.Side == editor.DiffNew && root == a.gitRoot() {
				a.applyDiffLines(d, id, gitview.SelectedLines(diff.Hunks(), r.Start, r.End+1))
			}
		}).Tooltip(a.keys.hint(ranges, id)).Disabled(a.scm.busy)
	})
}
