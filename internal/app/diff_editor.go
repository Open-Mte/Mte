package app

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"

	"mte/internal/loc"
)

const automaticDiffLayout = -1

var (
	diffArrowIcon = glyph(`<path d="M12 20V4M4 12l8-8 8 8"/>`)
	diffSpaceIcon = glyph(`<path d="M4 10v5h16v-5"/>`)
	diffFoldIcon  = glyph(`<path d="M3 5l6-2 6 2 6-2v16l-6 2-6-2-6 2zM9 3v16M15 5v16"/>`)
)

// The view mode belongs to the window. Automatic layout uses each visible
// editor's own width, including when groups are resized independently.
type diffControls struct {
	layout                     *ui.Signal[int]
	collapse, ignoreWhitespace *ui.Signal[bool]
	panes                      map[*editor.DiffState]ui.Element
}

func newDiffControls() diffControls {
	return diffControls{
		layout:   ui.NewSignal(automaticDiffLayout),
		collapse: ui.NewSignal(false), ignoreWhitespace: ui.NewSignal(false),
		panes: make(map[*editor.DiffState]ui.Element),
	}
}

func automaticInline(width float32) bool { return width > 0 && width <= 900 }

func (a *app) diffViewer(diff *editor.DiffState, onMount func(ui.Element)) {
	f := &a.diffUI
	panel := ui.Column().Style(fill, s.Height(0), s.Overflow(s.Clip))
	f.panes[diff] = panel
	ui.OnCleanup(func() {
		if f.panes[diff] == panel {
			delete(f.panes, diff)
		}
	})
	size := panel.Size()
	diff.Bindings = a.keys.editorKeys.diff
	diff.Wrap = true
	diff.ScrollPastEnd = true
	diff.ExpandUnchanged = !f.collapse.Peek()
	ui.Watch(f.collapse.Get, func(hide, before bool) {
		if hide == before {
			return
		}
		if hide {
			diff.CollapseAll()
		} else {
			diff.ExpandAll()
		}
	})
	type display struct {
		layout           editor.DiffLayout
		ignoreWhitespace bool
	}
	panel.Children(func() {
		ui.DynamicOn(func() display {
			mode := f.layout.Get()
			if mode == automaticDiffLayout {
				mode = int(editor.DiffSplit)
				if automaticInline(size.Get().Width) {
					mode = int(editor.DiffUnified)
				}
			}
			return display{editor.DiffLayout(mode), f.ignoreWhitespace.Get()}
		}, func(d display) {
			diff.Layout = d.layout
			diff.IgnoreWhitespace = d.ignoreWhitespace
			viewer := editor.DiffView(diff).Style(fill, s.Height(0))
			if onMount != nil {
				onMount(viewer)
			}
		})
	})
}

func (a *app) moveDiff(diff *editor.DiffState, step int) {
	if diff == nil || diff.Old == nil {
		return
	}
	hunks := diff.Hunks()
	n := len(hunks)
	if n == 0 {
		return
	}
	i, inside := diff.CurrentHunk()
	if !inside && step < 0 {
		i++
	}
	target := (i + step + n) % n
	diff.GoToHunk(target)
	diff.Focus()
}

func (a *app) diffActions(current func() *editor.DiffState, compact func() bool, extra func(), menu func(*ui.Menu)) {
	f := &a.diffUI
	disabled := func() bool {
		diff := current()
		return diff == nil || diff.Old == nil
	}
	toggleSpaces := func() { f.ignoreWhitespace.Set(!f.ignoreWhitespace.Peek()) }
	toggleFold := func() { f.collapse.Set(!f.collapse.Peek()) }
	iconButton(diffArrowIcon, loc.CmdPrevChange(), func() { a.moveDiff(current(), -1) }).Disabled(disabled)
	iconButton(diffArrowIcon, loc.CmdNextChange(), func() { a.moveDiff(current(), 1) }).Disabled(disabled).Style(s.Rotate(180))
	iconButton(diffSpaceIcon, loc.SearchPreviewSpaces(), toggleSpaces).Checked(f.ignoreWhitespace).Style(s.Checked(s.Background(chosen))).Hidden(compact).Disabled(disabled)
	iconButton(diffFoldIcon, loc.SearchPreviewFold(), toggleFold).Checked(f.collapse).Style(s.Checked(s.Background(chosen))).Hidden(compact).Disabled(disabled)
	if extra != nil {
		extra()
	}
	ui.ButtonBase().Style(tool).Label(loc.SearchPreviewMore()).Tooltip(loc.SearchPreviewMore()).Menu(func(m *ui.Menu) {
		m.Submenu(loc.SearchPreviewLayout(), func(m *ui.Menu) {
			mode := f.layout.Peek()
			auto := loc.GitSplit()
			if panel := f.panes[current()]; panel.Valid() && automaticInline(panel.Size().Peek().Width) {
				auto = loc.GitInline()
			}
			m.Item(loc.GitInline()).Radio(mode == int(editor.DiffUnified)).OnClick(func() { f.layout.Set(int(editor.DiffUnified)) })
			m.Item(loc.GitSplit()).Radio(mode == int(editor.DiffSplit)).OnClick(func() { f.layout.Set(int(editor.DiffSplit)) })
			m.Item(loc.SearchPreviewAuto(auto)).Radio(mode == automaticDiffLayout).OnClick(func() { f.layout.Set(automaticDiffLayout) })
		})
		if compact() {
			m.Item(loc.SearchPreviewSpaces()).Checked(f.ignoreWhitespace.Peek()).Disabled(disabled()).OnClick(toggleSpaces)
			m.Item(loc.SearchPreviewFold()).Checked(f.collapse.Peek()).Disabled(disabled()).OnClick(toggleFold)
		}
		if menu != nil {
			m.Separator()
			menu(m)
		}
	}).Children(func() { icon(searchMoreIcon, 16) })
}
