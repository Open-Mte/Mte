package app

import (
	"context"
	"path/filepath"
	"strconv"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"

	"mte/internal/gitview"
	"mte/internal/loc"
)

func (a *app) openConflict(ch gitview.Change) {
	// Open the source even when the extension normally opens a preview.
	a.openFile(filepath.Join(a.gitRoot(), ch.Path), 1, 1)
}

type conflictChoice int

const (
	keepCurrent conflictChoice = iota
	keepIncoming
	keepBoth
	compareSides
)

type conflictScan struct {
	snapshot      editor.Snapshot
	regions       []gitview.Conflict
	broken, large bool
}

// Conflict markers are meaningful only for Git's unmerged paths. Watch
// just those buffers and discard results from superseded edits or tabs.
func (g *gitEditor) watchConflicts() {
	d, st, c := g.doc, g.doc.edit, ui.Current()
	scan := ui.NewSignal[*conflictScan](nil)
	g.conflicts = scan
	clearMarkers := func() {
		st.LineBackgrounds = nil
		g.conflictBlocks = nil
		if d.gitEdit == g {
			g.syncBlocks()
		} else if d.gitEdit == nil || !d.gitEdit.hasBlocks {
			d.syncEditorBlocks()
		}
		st.Refresh()
	}
	ui.OnCleanup(func() {
		// When replacing an inline editor with its three-pane view,
		// the next owner may have decorated the shared state already.
		if d.gitEdit == nil || d.gitEdit == g || d.gitEdit.conflicts == nil {
			clearMarkers()
		}
	})
	ui.Watch(d.contentVersion, func(_, _ uint64) {
		snap := d.buffer.Snapshot()
		result := &conflictScan{snapshot: snap}
		publish := func() {
			scan.Set(result)
			g.decorateConflicts(result)
		}
		if !gitview.CanCompareLines(snap.Len(), snap.LineCount()) {
			result.large = true
			publish()
			return
		}
		// Recreate actions in the same frame as a quick edit or undo.
		// For a longer scan, retire the old version's actions first.
		if snap.Len() <= 64<<10 {
			result.regions, result.broken = gitview.Conflicts(snap.String())
			publish()
			return
		}
		scan.Set(nil)
		clearMarkers()
		ctx, cancel := context.WithCancel(context.Background())
		ui.OnCleanup(cancel)
		go func() {
			if ctx.Err() != nil {
				return
			}
			result.regions, result.broken = gitview.Conflicts(snap.String())
			c.Post(func() {
				if ctx.Err() != nil || d.gitEdit != g || d.buffer.Version() != snap.Version() {
					return
				}
				publish()
			})
		}()
	})
}

func (g *gitEditor) conflictView() {
	g.watchConflicts()
	d := g.doc
	ui.DynamicOn(g.conflicts.Get, func(r *conflictScan) {
		if r == nil {
			return
		}
		ui.Row().Style(fixedRow, s.Height(31), s.PaddingX(8), s.Gap(5), s.Background(panelBG), settingsRule).Children(func() {
			icon(gitIcon, 15).Style(s.TextColor(amber))
			switch {
			case len(r.regions) > 0:
				ui.Text(loc.GitConflictCount(strconv.Itoa(len(r.regions)))).Style(small, single, flex)
				gitTextButton(loc.MergeOpen(), func() { g.a.openMerge(g.change) }).Disabled(g.a.scm.busy)
				iconButton(navBackIcon, loc.GitPreviousConflict(), func() { g.moveConflict(r, -1) })
				iconButton(navForwardIcon, loc.GitNextConflict(), func() { g.moveConflict(r, 1) })
			case r.large:
				ui.Text(loc.GitConflictManual()).Style(small, single, flex)
			case r.broken:
				ui.Text(loc.GitCheckMarkers()).Style(single, flex, s.FontSize(12), s.TextColor(amber))
			default:
				ui.Text(loc.GitConflictsEdited()).Style(single, flex, s.FontSize(12), s.TextColor(green))
				ui.Show(d.dirty, func() {
					gitTextButton(loc.GitSaveResolution(), func() { g.a.save(d, nil) }).Disabled(d.saving)
				}, func() {
					gitTextButton(loc.GitStageChanges(), func() {
						if d.gitEdit == g && d.buffer.Version() == r.snapshot.Version() {
							g.a.stage([]gitview.Change{g.change})
						}
					}).Disabled(func() bool { return d.saving.Get() || g.a.scm.busy() })
				})
			}
			iconButton(diffIcon, loc.GitOpenChanges(), func() { g.a.openDiff(g.change) })
		})
	})
}

func (g *gitEditor) moveConflict(r *conflictScan, direction int) {
	if g.doc.buffer.Version() != r.snapshot.Version() {
		return
	}
	st := g.doc.edit
	line := st.CursorPos().Line
	target := r.regions[0]
	if direction < 0 {
		target = r.regions[len(r.regions)-1]
	}
	for _, h := range r.regions {
		if direction > 0 && h.Start > line {
			target = h
			break
		}
		if direction < 0 && h.End < line {
			target = h
		}
	}
	st.GoTo(editor.Pos{Line: target.Start})
}

func (g *gitEditor) conflictCommands(add func(string, string, func())) {
	if g.doc.merge.Peek() == nil {
		add(loc.MergeOpen(), "open in merge editor resolve in merge editor", func() { g.a.openMerge(g.change) })
	}
	r := g.conflicts.Get()
	if r == nil || len(r.regions) == 0 {
		return
	}
	add(loc.GitPreviousConflict(), "previous merge conflict", func() { g.moveConflict(r, -1) })
	add(loc.GitNextConflict(), "next merge conflict", func() { g.moveConflict(r, 1) })
	if m := g.doc.merge.Peek(); m != nil && m.noChoice() {
		return
	}
	line := g.doc.edit.CursorPos().Line
	for _, h := range r.regions {
		if h.Start <= line && line <= h.End {
			for action, name := range conflictActions {
				if action == int(compareSides) && g.doc.merge.Peek() != nil {
					continue
				}
				add(name(), "merge conflict", func() { g.resolveConflict(r.snapshot, h, conflictChoice(action)) })
			}
			break
		}
	}
}

var conflictActions = [...]func() string{
	keepCurrent: loc.GitAcceptCurrent, keepIncoming: loc.GitAcceptIncoming,
	keepBoth: loc.GitAcceptBoth, compareSides: loc.GitCompareSides,
}

func (g *gitEditor) decorateConflicts(r *conflictScan) {
	st := g.doc.edit
	var blocks []editor.Block
	var backgrounds []editor.LineBackground
	for _, h := range r.regions {
		backgrounds = append(backgrounds,
			editor.LineBackground{First: h.Start, Last: h.CurrentEnd() - 1, Color: themed("#d6f3eb", "#163d35")},
			editor.LineBackground{First: h.Divider, Last: h.End, Color: themed("#e0edff", "#1b3554")})
		if h.Base >= 0 {
			backgrounds = append(backgrounds, editor.LineBackground{First: h.Base, Last: h.Divider - 1, Color: themed("#efefef", "#343434")})
		}
		if g.doc.merge != nil && g.doc.merge.Peek() != nil {
			continue
		}
		blocks = append(blocks, editor.Block{Line: h.Start, Above: true, Height: 25, Interactive: true,
			Key: struct {
				version uint64
				start   int
			}{r.snapshot.Version(), h.Start},
			Label: loc.GitResolveFile(),
			Content: func(el ui.Element, _ editor.Block) {
				el.Style(s.Height(25), s.Direction(s.Horizontal), s.Align(s.Center), s.Overflow(s.ScrollX))
				for choice, label := range conflictActions {
					gitTextButton(label(), func() { g.resolveConflict(r.snapshot, h, conflictChoice(choice)) }).
						Disabled(func() bool { return g.doc.saving.Get() || g.a.scm.busy() })
				}
			}})
	}
	st.LineBackgrounds = backgrounds
	g.conflictBlocks = blocks
	g.syncBlocks()
	st.Refresh()
}

func (g *gitEditor) resolveConflict(snap editor.Snapshot, h gitview.Conflict, choice conflictChoice) {
	d := g.doc
	if d.gitEdit != g || snap.Version() != d.buffer.Version() || d.saving.Peek() || d.edit.ReadOnly ||
		g.a.scm.running.Peek() != "" || composingText(g.a.tabs.viewsOf(d)) {
		return
	}
	if choice == compareSides {
		left := lineRange(snap, h.Start+1, h.CurrentEnd())
		right := lineRange(snap, h.Divider+1, h.End)
		g.peekSeq++
		p := &gitPeek{
			id:    g.peekSeq,
			line:  min(snap.LineCount()-1, h.End),
			title: loc.GitOurs() + "  →  " + loc.GitTheirs(),
			diff:  g.compareText(left, right, editor.DiffSplit),
		}
		g.preview.Set(p)
		g.syncBlocks()
		g.revealPeek(h.Start, p, true)
		return
	}
	// A single undo step. Deleting the marker sections instead of
	// reconstructing text also preserves mixed CRLF/LF in both sides.
	start := snap.LineStart(h.Start)
	end := snap.Len()
	if h.End+1 < snap.LineCount() {
		end = snap.LineStart(h.End + 1)
	}
	first := editor.Edit{Start: start, End: snap.LineStart(h.Start + 1)}
	middle := editor.Edit{Start: snap.LineStart(h.CurrentEnd()), End: snap.LineStart(h.Divider + 1)}
	last := editor.Edit{Start: snap.LineStart(h.End), End: end}
	switch choice {
	case keepCurrent:
		d.buffer.Edit(first, editor.Edit{Start: middle.Start, End: end})
	case keepIncoming:
		d.buffer.Edit(editor.Edit{Start: start, End: middle.End}, last)
	case keepBoth:
		d.buffer.Edit(first, middle, last)
	default:
		return
	}
	g.preview.Set(nil)
	d.refreshBuffer()
	d.edit.Select(start, start)
}
