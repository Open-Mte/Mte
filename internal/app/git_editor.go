package app

import (
	"cmp"
	"context"
	"crypto/sha256"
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
	a              *app
	doc            *document
	root           string
	change         gitview.Change
	base           *ui.Signal[*gitBase]
	conflicts      *ui.Signal[*conflictScan]
	conflictBlocks []editor.Block
	preview        *ui.Signal[*gitPeek]
	hasBlocks      bool
	lineMarkers    bool
	gutterActive   bool
	request        int
	peekSeq        int
}

type gitBase struct {
	sum    [sha256.Size]byte
	hasBOM bool
	buf    *editor.Buffer
}

func newGitBase(raw string, sum [sha256.Size]byte) *gitBase {
	trimmed, hasBOM := strings.CutPrefix(raw, "\uFEFF")
	return &gitBase{
		sum:    sum,
		hasBOM: hasBOM,
		buf:    editor.NewBuffer(trimmed),
	}
}

func (b *gitBase) rawText() string {
	if b == nil || b.buf == nil {
		return ""
	}
	snap := b.buf.Snapshot()
	n := snap.Len()
	if b.hasBOM {
		n += len("\uFEFF")
	}
	var out strings.Builder
	out.Grow(n)
	if b.hasBOM {
		out.WriteString("\uFEFF")
	}
	snap.WriteTo(&out)
	return out.String()
}

type gitPeek struct {
	id       int
	line     int
	above    bool
	diff     *editor.DiffState
	title    string
	previous func()
	next     func()
	stage    func()
	revert   func()
}

type gitPeekBlockKey struct {
	id int
}

func (a *app) bindGitEditor(d *document) {
	if d.isUntitled() || d.edit.ReadOnly {
		return
	}
	type target struct {
		ready   bool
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
		return target{ready: true, root: root, change: ch}
	}, func(t target) {
		if !t.ready && !t.pending {
			return
		}
		prev := d.gitEdit
		g := &gitEditor{a: a, doc: d, root: t.root, change: t.change,
			base: ui.NewSignal[*gitBase](nil), preview: ui.NewSignal[*gitPeek](nil)}
		d.gitEdit = g
		if prev != nil && prev.hasBlocks {
			g.hasBlocks = true
		}
		ui.OnCleanup(func() {
			if d.gitEdit == g {
				d.gitEdit = nil
				if g.hasBlocks {
					g.hasBlocks = false
					d.syncEditorBlocks()
				}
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
		ui.Watch(g.preview.Get, func(_, _ *gitPeek) {
			g.syncBlocks()
		})
	})
}

func (g *gitEditor) clearLineMarkers() {
	d, st := g.doc, g.doc.edit
	g.gutterActive = false
	// DynamicOn mounts the replacement branch before disposing the old one.
	// Only clear shared editor state when no replacement owns line markers.
	if d.gitEdit == nil || d.gitEdit == g || !d.gitEdit.lineMarkers {
		st.ChangeColumn, st.DiffBase, st.ContextMenu = false, nil, nil
		d.syncEditorInput()
		st.Refresh()
	}
}

func (g *gitEditor) reserveColumn(prev *gitEditor) {
	st := g.doc.edit
	g.lineMarkers = true
	g.gutterActive = false
	st.ChangeColumn = true
	if prev != nil && prev.root != g.root {
		st.DiffBase = nil
	}
	st.ContextMenu = nil
	g.doc.syncEditorInput()
	st.Refresh()
	ui.OnCleanup(g.clearLineMarkers)
}

func (g *gitEditor) watchBase(prev *gitEditor) {
	d, st := g.doc, g.doc.edit
	g.lineMarkers = true
	g.gutterActive = true
	st.ChangeColumn = true
	sameFile := prev != nil && prev.lineMarkers && prev.root == g.root && prev.change.Path == g.change.Path
	var prevBase *gitBase
	if sameFile {
		prevBase = prev.base.Peek()
	} else {
		st.DiffBase = nil
	}
	d.syncEditorInput()
	st.ContextMenu = func(menu *ui.Menu) {
		addedLSP := g.a.appendLSPEditorMenu(menu, d)
		if g.base.Peek() == nil {
			return
		}
		type lineMenuItem struct {
			title, id string
			run       func()
		}
		var items []lineMenuItem
		g.lineCommands(func(title, _, id string, run func()) {
			items = append(items, lineMenuItem{title: title, id: id, run: run})
		})
		if len(items) == 0 {
			return
		}
		if addedLSP {
			menu.Separator()
		}
		menu.Submenu(loc.GitChanges(), func(sub *ui.Menu) {
			for _, it := range items {
				if it.id == "" {
					sub.Item(it.title).OnClick(it.run)
				} else {
					g.a.scopedMenuItem(sub, it.title, it.id).OnClick(it.run)
				}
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
			set(&gitBase{sum: sha256.Sum256(nil), buf: editor.NewBuffer("")})
		}
		return
	}
	c, workspace := ui.Current(), g.a.root.Peek()
	var cancelRead context.CancelFunc
	ui.OnCleanup(func() {
		if cancelRead != nil {
			cancelRead()
		}
	})
	ui.Watch(g.a.git.Get, func(status, _ *gitview.Status) {
		if status == nil {
			return
		}
		if cancelRead != nil {
			cancelRead()
		}
		ctx, cancel := context.WithCancel(context.Background())
		ctx = g.a.gitContext(ctx)
		cancelRead = cancel
		if workspace != g.root {
			ctx = gitview.AtRoot(ctx)
		}
		go func() {
			var raw string
			var rawSum [sha256.Size]byte
			err := checkGitTarget(ctx, workspace, g.root)
			if err == nil {
				raw, err = gitview.IndexText(ctx, g.root, g.change.Path)
			}
			if ctx.Err() != nil {
				return
			}
			if err == nil {
				rawSum = sha256.Sum256([]byte(raw))
			}
			if err != nil {
				c.Post(func() {
					if ctx.Err() != nil || d.gitEdit != g {
						return
					}
					if g.base.Peek() != nil {
						g.base.Set(nil)
					}
					if g.preview.Peek() != nil {
						g.preview.Set(nil)
					}
					if st.DiffBase != nil {
						st.DiffBase = nil
						st.Refresh()
					}
				})
				return // Ignored, non-text, over limit, or no stage-zero entry.
			}
			c.Post(func() {
				if ctx.Err() != nil || d.gitEdit != g {
					return
				}
				cur := g.base.Peek()
				if cur != nil && cur.sum == rawSum {
					if st.DiffBase != cur.buf {
						st.DiffBase = cur.buf
						st.Refresh()
					}
					return
				}
				base := prevBase
				if base == nil || base.sum != rawSum {
					base = newGitBase(raw, rawSum)
				}
				set(base)
				if cur != nil {
					g.preview.Set(nil)
				}
			})
		}()
	})
}

// MyGo's OnGutterClick claims the entire line-number column. Handle just
// the change strip so normal line selection, dragging and folding still work.
func (g *gitEditor) gutterPress(e editor.InputEvent) bool {
	if e.Kind == editor.InputKeyDown && e.Key == ui.KeyEscape && e.Mods == 0 && g.preview.Peek() != nil {
		g.preview.Set(nil)
		return true
	}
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
	g.peekLineAt(st.Buffer.Snapshot().LineOf(offset), true)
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
func (g *gitEditor) compareLines(ready func(*gitBase, string, editor.Snapshot, string, []editor.DiffHunk)) {
	d, base := g.doc, g.base.Peek()
	if d.gitEdit != g || base == nil {
		return
	}
	g.request++
	id, snap, c := g.request, d.buffer.Snapshot(), ui.Current()
	go func() {
		baseRaw := base.rawText()
		raw := snapshotBytes(snap)
		hunks := gitview.LineChanges(baseRaw, raw)
		c.Post(func() {
			if d.gitEdit == g && g.request == id && d.buffer.Version() == snap.Version() {
				ready(base, baseRaw, snap, raw, hunks)
			}
		})
	}()
}

func (g *gitEditor) applySelection(id string, sel editor.Selection) {
	g.compareLines(func(base *gitBase, baseRaw string, snap editor.Snapshot, raw string, hunks []editor.DiffHunk) {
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
			g.a.revertLines(g.doc, baseRaw, raw, hunks)
			return
		}
		g.a.stageLines(g.root, g.change, baseRaw, raw, hunks)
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

func peekAnchor(h editor.DiffHunk, lineCount int) (line int, above bool) {
	if lineCount <= 0 {
		return 0, false
	}
	if h.NewEnd > h.NewStart {
		return min(lineCount-1, max(0, h.NewEnd-1)), false
	}
	if h.NewStart <= 0 {
		return 0, true
	}
	return min(lineCount-1, h.NewStart-1), false
}

func (g *gitEditor) peekLine(line int) {
	g.peekLineAt(line, false)
}

func (g *gitEditor) peekLineAt(line int, toggle bool) {
	g.compareLines(func(base *gitBase, baseRaw string, snap editor.Snapshot, raw string, hunks []editor.DiffHunk) {
		i := hunkAt(hunks, line, snap)
		if i < 0 {
			g.preview.Set(nil)
			ui.Current().Toast(loc.GitNoLineChange())
			return
		}
		var show func(int, bool)
		show = func(i int, fromGutter bool) {
			h := hunks[i]
			anchorLine, above := peekAnchor(h, snap.LineCount())
			if fromGutter {
				if cur := g.preview.Peek(); cur != nil && cur.line == anchorLine && cur.above == above {
					g.preview.Set(nil)
					return
				}
			}
			old := lineRange(base.buf.Snapshot(), h.OldStart, h.OldEnd)
			now := lineRange(snap, h.NewStart, h.NewEnd)
			g.peekSeq++
			p := &gitPeek{
				id:    g.peekSeq,
				line:  anchorLine,
				above: above,
				diff:  g.compareText(old, now, editor.DiffUnified),
				title: loc.GitChangePosition(strconv.Itoa(i+1), strconv.Itoa(len(hunks))),
			}
			if len(hunks) > 1 {
				p.previous = func() { show((i+len(hunks)-1)%len(hunks), false) }
				p.next = func() { show((i+1)%len(hunks), false) }
			}
			if g.change.Status == "M" {
				p.stage = func() {
					if g.doc.gitEdit == g && g.doc.buffer.Version() == snap.Version() {
						g.a.stageLines(g.root, g.change, baseRaw, raw, []editor.DiffHunk{h})
					}
				}
				if !g.doc.edit.ReadOnly {
					p.revert = func() {
						if g.doc.gitEdit == g && g.doc.buffer.Version() == snap.Version() {
							g.a.revertLines(g.doc, baseRaw, raw, []editor.DiffHunk{h})
						}
					}
				}
			}
			g.preview.Set(p)
			g.syncBlocks()
			g.revealPeek(min(h.NewStart, snap.LineCount()-1), p, fromGutter)
		}
		show(i, toggle)
	})
}

func (g *gitEditor) revealPeek(startLine int, p *gitPeek, keepVisible bool) {
	st := g.doc.edit
	if p == nil {
		return
	}
	viewH := st.ViewportHeight()
	if !keepVisible || viewH <= 0 {
		st.GoTo(editor.Pos{Line: startLine})
		return
	}
	top := st.LineTop(startLine)
	anchorTop := st.LineTop(p.line)
	lineH := float64(max(18, st.Font.Size*1.45))
	peekH := float64(g.peekHeight(p))
	bottom := anchorTop + lineH + peekH
	if p.above {
		bottom = anchorTop + lineH
	}
	scrollY := st.ScrollY()
	if top < scrollY || bottom > scrollY+viewH {
		target := bottom - viewH + 16
		if target > top-lineH {
			target = top - lineH
		}
		st.SetScrollY(max(0, target))
	}
}

func (g *gitEditor) compareText(left, right string, layout editor.DiffLayout) *editor.DiffState {
	old, now := editor.NewBuffer(left), editor.NewBuffer(right)
	old.SetLanguage(g.doc.language.Peek())
	now.SetLanguage(g.doc.language.Peek())
	return g.a.newDiff(old, now, layout)
}

func (a *app) gitTextButton(label string, run func()) ui.Element {
	return ui.ButtonBase().KeepFocus().Label(label).Style(action, s.Height(22), s.PaddingX(5), a.fg(tpLink),
		s.Disabled(s.TextColor(muted))).OnClick(run).Children(func() {
		ui.Text(label).Style(single, s.FontSize(12))
	})
}

const peekMaxRows = 12

func diffRowCount(d *editor.DiffState) int {
	count := func(b *editor.Buffer) int {
		if b.Len() == 0 {
			return 0
		}
		n := b.LineCount()
		if n >= 2 && b.Snapshot().LineStart(n-1) == b.Len() {
			return n - 1
		}
		return n
	}
	oldN, newN := count(d.Old), count(d.New)
	if d.Layout == editor.DiffUnified {
		return max(1, oldN+newN)
	}
	return max(1, max(oldN, newN))
}

func (g *gitEditor) peekHeight(p *gitPeek) float32 {
	rows := min(diffRowCount(p.diff), peekMaxRows)
	lineH := max(float32(18), g.doc.edit.Font.Size*1.45)
	return 32 + float32(rows)*lineH
}

func (g *gitEditor) syncBlocks() {
	if g.doc.gitEdit != g {
		return
	}
	g.doc.syncEditorBlocks()
}

func (g *gitEditor) peekBlock(p *gitPeek) editor.Block {
	fit := diffRowCount(p.diff) <= peekMaxRows
	p.diff.FitContent = fit
	h := g.peekHeight(p)
	return editor.Block{
		Line:        p.line,
		Above:       p.above,
		Height:      h,
		Interactive: true,
		Key:         gitPeekBlockKey{id: p.id},
		Label:       p.title,
		Content: func(el ui.Element, _ editor.Block) {
			g.renderPeekBlock(el, p, h, fit)
		},
	}
}

func (g *gitEditor) renderPeekBlock(el ui.Element, p *gitPeek, height float32, fit bool) {
	style := s.Of(s.Width(s.Fill), s.Direction(s.Vertical),
		s.Background(canvas), s.BorderWidth(1, 0, 1, 0), s.BorderColor(blue),
		s.Overflow(s.Clip))
	if !fit {
		style = s.Of(style, s.Height(height))
	}
	el.OnShortcut(0, ui.KeyEscape, func() { g.preview.Set(nil) }).Style(style)
	ui.Row().Style(fixedRow, s.Height(30), s.Gap(4), s.PaddingX(8),
		g.a.bg(tpLSPPeekHeaderBG),
		s.BorderWidth(0, 0, 1, 0), s.BorderColor(blue.Alpha(0.45))).Children(func() {
		icon(diffIcon, 15).Style(g.a.fg(tpLink))
		if name := filepath.Base(g.doc.path); name != "" && name != "." {
			ui.Text(name).Style(single, s.FontSize(12), s.FontWeight(s.Semibold), g.a.fg(tpBright))
		}
		ui.Text(p.title).Style(small, single, flex)
		if p.stage != nil {
			ui.Show(g.doc.dirty, func() { ui.Text(loc.GitPreviewUnsaved()).Style(single, small) }, func() {
				iconButton(stageIcon, loc.GitStageHunk(), p.stage).Disabled(func() bool { return g.a.scm.busy() || g.doc.saving.Get() })
			})
		}
		if p.revert != nil {
			iconButton(discardIcon, loc.CmdRevertHunk(), p.revert).Disabled(func() bool { return g.a.scm.busy() || g.doc.saving.Get() })
		}
		if p.next != nil {
			iconButton(findNextIcon, loc.CmdNextChange(), p.next)
			iconButton(findPreviousIcon, loc.CmdPrevChange(), p.previous)
		}
		iconButton(closeIcon, loc.Close(), func() { g.preview.Set(nil) })
	})
	if fit {
		editor.DiffView(p.diff).Style(s.Width(s.Fill))
	} else {
		editor.DiffView(p.diff).Style(fill, s.Height(0))
	}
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
		a.gitTextButton(block, func() {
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
