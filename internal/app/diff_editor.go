package app

import (
	"strconv"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"

	"mte/internal/loc"
)

const automaticDiffLayout = -1

// Search and local history share the active editor group without adding
// a document to the list of files to save or restore in the next session.
type comparisonEditor interface {
	tab(width func() float32)
	editor()
	actions(compact func() bool)
	close()
}

func (a *app) previewFor(g *editorGroup) comparisonEditor {
	if p := a.searchOptions.preview.Get(); p != nil && p.group == g {
		return p
	}
	if p := a.localHistory.Get(); p != nil && p.group == g {
		return p
	}
	return nil
}

func (a *app) dismissComparison() {
	a.searchOptions.preview.Set(nil)
	a.localHistory.Set(nil)
}

func (a *app) comparisonTab(title, path string, width func() float32, closeTab, focus func()) {
	tab := ui.ButtonBase().Role(ui.RoleTab).Label(title).Tooltip(path).Checked(true).
		Style(fixedRow, s.Height(s.Fill), s.Padding(0, 8, 0, 12), s.Gap(7), s.MaxWidth(width),
			s.TextColor(ink), s.Background(canvas), s.BorderWidth(0, 1, 0, 0), s.BorderColor(s.Palette.Border)).
		OnClick(focus)
	tab.Children(func() {
		ui.Box().Style(s.Position(s.Absolute), s.Top(0), s.Left(0), s.Right(0), s.Height(1), s.Background(blue))
		a.fileMark(path)
		ui.Text(title).Style(single, s.Italic(true))
		ui.ButtonBase().TabStop(false).KeepFocus().Label(loc.CloseTab()).Tooltip(loc.CloseTab()).
			Style(action, s.Width(20), s.Height(20)).OnClick(closeTab).Children(func() { icon(closeIcon, 14) })
	})
	ui.Watch(width, func(_, _ float32) {
		tab.ScrollIntoView(ui.ScrollIntoViewOptions{NearestContainer: true})
	})
}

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
	// A pending first layout or later switch must follow the last navigation.
	if p := a.searchOptions.preview.Peek(); p != nil && p.diff.Peek() == diff {
		p.line.Set(hunks[target].OldStart + 1)
	}
	diff.GoToHunk(target)
	diff.Focus()
}

func (a *app) setDiffHideUnchanged(hide bool) {
	a.diffUI.collapse.Set(hide)
	if a.prefs == nil {
		return
	}
	scope := userScope
	if a.root.Peek() != "" && a.prefs.layers[workspaceScope].Peek()[diffHideUnchanged] != "" {
		scope = workspaceScope
	}
	a.changePreference(scope, diffHideUnchanged, strconv.FormatBool(hide))
}

func (a *app) diffActions(current func() *editor.DiffState, compact func() bool, extra func(), menu func(*ui.Menu)) {
	f := &a.diffUI
	disabled := func() bool {
		diff := current()
		return diff == nil || diff.Old == nil
	}
	toggleSpaces := func() { f.ignoreWhitespace.Set(!f.ignoreWhitespace.Peek()) }
	toggleFold := func() { a.setDiffHideUnchanged(!f.collapse.Peek()) }
	iconButton(diffArrowIcon, loc.CmdPrevChange(), func() { a.moveDiff(current(), -1) }).Disabled(disabled)
	iconButton(diffArrowIcon, loc.CmdNextChange(), func() { a.moveDiff(current(), 1) }).Disabled(disabled).Style(s.Rotate(180))
	iconButton(diffSpaceIcon, loc.SearchPreviewSpaces(), toggleSpaces).Checked(f.ignoreWhitespace).Style(s.Checked(s.Background(s.Palette.Selection))).Hidden(compact).Disabled(disabled)
	iconButton(diffFoldIcon, loc.SearchPreviewFold(), toggleFold).Checked(f.collapse).Style(s.Checked(s.Background(s.Palette.Selection))).Hidden(compact).Disabled(disabled)
	if extra != nil {
		extra()
	}
	ui.ButtonBase().Style(tool).Label(loc.SearchPreviewMore()).Tooltip(loc.SearchPreviewMore()).Menu(func(m *ui.Menu) {
		a.stylePopupMenu(m)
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
