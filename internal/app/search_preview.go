package app

import (
	"context"
	"path/filepath"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"

	"mte/internal/loc"
	"mte/internal/workspace"
)

// A result opens a temporary, read-only diff of that file. Applying edits
// is a separate sidebar action and never changes the preview buffers.
type replacementPreview struct {
	view    *searchView
	group   *editorGroup
	results *searchResults
	path    string
	hits    []workspace.ContentMatch
	diff    *ui.Signal[*editor.DiffState]
	failure *ui.Signal[string]
	line    *ui.Signal[int] // Requested source line, one-based.
}

func (v *searchView) previewMatch(m workspace.ContentMatch) bool {
	f, r := v.controls, v.results.Peek()
	if !f.replacing.Peek() || f.replace.Peek() == "" || m.Line == 0 || r.query.paths {
		f.preview.Set(nil)
		return false
	}
	if p := f.preview.Peek(); p != nil && p.results == r && p.path == m.Path {
		p.line.Set(m.Line)
		return true
	}
	v.rememberSearch()
	group := v.a.tabs.active.Peek()
	if v.a.terminals.maximized.Peek() {
		v.a.restoreEditorArea(group)
	}
	v.a.localHistory.Set(nil)
	f.preview.Set(&replacementPreview{
		view: v, group: group, results: r, path: m.Path, hits: r.groups[m.Path], line: ui.NewSignal(m.Line),
		diff: ui.NewSignal[*editor.DiffState](nil), failure: ui.NewSignal(""),
	})
	return true
}

func (p *replacementPreview) close() {
	if f := p.view.controls; f.preview.Peek() == p {
		f.preview.Set(nil)
		p.view.tree.Focus()
	}
}

// Keep the selected file open while typing. Each new value cancels the
// previous plan, so a late worker cannot show a stale replacement.
func (p *replacementPreview) watchPreview() {
	v := p.view
	type draft struct {
		text     string
		preserve bool
	}
	ui.Watch(func() draft {
		return draft{v.controls.replace.Get(), v.controls.preserveCase.Get()}
	}, func(d, _ draft) {
		ctx, cancel := context.WithCancel(context.Background())
		ui.OnCleanup(cancel)
		p.failure.Set("")
		p.diff.Set(nil)
		opts := p.results.query.options
		opts.PreserveCase = d.preserve
		v.a.planSearchReplacements(ctx, v.root, p.results.query.text, d.text, opts, p.hits, previewReplacements, func(targets []*searchReplacement, err error) {
			if err != nil {
				p.failure.Set(err.Error())
				return
			}
			diff := targets[0].diff
			if diff == nil {
				diff = &editor.DiffState{}
			}
			p.diff.Set(diff)
		})
	})
}

func (p *replacementPreview) followMatch(diff *editor.DiffState, viewer ui.Element) {
	// Center the actual result line after a layout switch. Wrapped lines and
	// inline deletions can put it many rows below the start of its hunk.
	type location struct{ hunk, line int }
	size := viewer.Size()
	ui.Watch(func() location {
		if size.Get().Width > 0 {
			line := p.line.Get() - 1
			for i, h := range diff.Hunks() {
				if h.OldStart <= line && line < h.OldEnd {
					return location{i, line}
				}
			}
		}
		return location{-1, 0}
	}, func(pos, _ location) {
		if pos.hunk < 0 {
			return
		}
		diff.GoToHunk(pos.hunk)
		y := diff.LineTop(editor.DiffOld, pos.line) - diff.ViewportHeight()/2
		diff.SetScrollY(max(0, y))
	})
}

func (p *replacementPreview) editor() {
	p.watchPreview()
	panel := ui.Column().Role(ui.RoleRegion).Label(loc.SearchPreview()).OnShortcut(0, ui.KeyEscape, p.close).
		Style(fill, s.Height(0), s.Overflow(s.Clip), s.Background(canvas), s.TextColor(ink))
	panel.Children(func() {
		ui.DynamicOn(p.diff.Get, func(diff *editor.DiffState) {
			switch {
			case diff == nil:
				ui.Text(func() string {
					if err := p.failure.Get(); err != "" {
						return err
					}
					return loc.SearchPreviewLoading()
				}).Role(ui.RoleStatus).Style(fill, s.Padding(16), s.When(func() bool { return p.failure.Get() != "" }, s.TextColor(red)))
			case diff.Old == nil:
				ui.Column().Style(fill, s.Align(s.Center), s.Justify(s.Center), s.Gap(12)).Children(func() {
					icon(diffIcon, 32).Style(s.TextColor(muted))
					ui.Text(loc.SearchPreviewUnchanged()).Role(ui.RoleStatus).Style(s.TextColor(muted))
				})
			default:
				p.view.a.diffViewer(diff, func(viewer ui.Element) { p.followMatch(diff, viewer) })
			}
		})
	})
}

func (p *replacementPreview) tab(width func() float32) {
	name := filepath.Base(p.path)
	title := name + " ↔ " + name + " (" + loc.SearchPreview() + ")"
	p.view.a.comparisonTab(title, p.path, width, p.close, func() {
		if diff := p.diff.Peek(); diff != nil && diff.Old != nil {
			diff.Focus()
		}
	})
}

func (p *replacementPreview) actions(compact func() bool) {
	p.view.a.diffActions(p.diff.Get, compact, func() {
		iconButton(splitRightIcon, loc.SearchOpenSide(), func() {
			p.view.openToSide(p.match())
		}).Hidden(compact)
	}, func(m *ui.Menu) {
		m.Item(loc.GitOpenWorkingFile()).OnClick(func() { p.view.openSource(p.match()) })
		m.Item(loc.CloseTab()).OnClick(p.close)
	})
}

func (p *replacementPreview) match() workspace.ContentMatch {
	line := p.line.Peek()
	if hit := p.view.selected.Peek(); hit.Path == p.path && hit.Line == line {
		return hit
	}
	for _, hit := range p.hits {
		if hit.Line == line {
			return hit
		}
	}
	return p.hits[0]
}
