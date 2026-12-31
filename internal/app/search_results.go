package app

import (
	"fmt"
	"path/filepath"
	"slices"
	"strconv"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"mte/internal/loc"
	"mte/internal/workspace"
)

// A zero line is a file row. A path search has no children, while a text
// search groups occurrences in the order they were found in each file.
type searchResults struct {
	searchBatch
	query  searchQuery
	files  []workspace.ContentMatch
	groups map[string][]workspace.ContentMatch
}

func (v *searchView) show(batch searchBatch) {
	r := &searchResults{searchBatch: batch, query: v.query()}
	if r.query.paths {
		r.files = r.hits
	} else if r.query.text == "" {
		r.message = ""
	} else if len(r.hits) > 0 {
		r.groups = make(map[string][]workspace.ContentMatch)
		for _, m := range r.hits {
			if r.groups[m.Path] == nil {
				r.files = append(r.files, workspace.ContentMatch{Path: m.Path})
			}
			r.groups[m.Path] = append(r.groups[m.Path], m)
		}
		r.message = loc.SearchCount(len(r.files), len(r.hits))
	}
	if r.truncated && !r.query.paths {
		r.message = loc.SearchTooMany(strconv.Itoa(r.limit))
	}
	if r.complete && !r.query.paths && r.query.text != "" && len(r.groups) > 0 {
		var focused workspace.ContentMatch
		if prev := v.controls.highlights.Peek(); prev != nil && prev.root == v.root && prev.query == r.query.text && prev.focused.Line > 0 {
			if slices.Contains(r.groups[prev.focused.Path], prev.focused) {
				focused = prev.focused
			}
		}
		v.controls.setHighlights(&searchHighlightState{
			root:     v.root,
			query:    r.query.text,
			options:  r.query.options,
			files:    r.groups,
			versions: r.docVersions,
			focused:  focused,
		})
	} else if !r.pending {
		v.controls.clearHighlights()
	}
	v.results.Set(r)
	if len(r.groups) > 0 {
		expand := false
		switch v.a.pref(searchCollapseResults) {
		case searchCollapseExpand:
			expand = true
		case searchCollapseAlways:
			expand = false
		default:
			expand = len(r.files) <= 10 && len(r.hits) <= 50
		}
		if expand {
			v.expanded.Replace(r.files...)
		} else {
			v.expanded.Clear()
		}
	} else {
		v.expanded.Clear()
	}
	if len(r.hits) == 0 {
		v.queued = false
		v.selected.Set(workspace.ContentMatch{})
		return
	}
	if r.query.paths || v.tree.Focused() {
		v.selected.Set(r.hits[0])
	} else {
		// Keyboard navigation should visit the first match on the first F4.
		v.selected.Set(workspace.ContentMatch{})
	}
	v.tree.ScrollTo(0, s.Start)
	if v.queued {
		v.queued = false
		v.submit()
	}
}

func (v *searchView) open(m workspace.ContentMatch) {
	if m.Path == "" {
		return
	}
	if m.Line == 0 && !v.results.Peek().query.paths {
		v.expanded.Toggle(m)
		return
	}
	v.selected.Set(m)
	if v.previewMatch(m) {
		return
	}
	v.openSource(m)
}

func (v *searchView) openSource(m workspace.ContentMatch) {
	v.controls.preview.Set(nil)
	v.controls.focusHighlight(m)
	v.rememberSearch()
	v.a.openFile(filepath.Join(v.root, m.Path), m.Line, m.Column)
}

func (v *searchView) submit() {
	if v.results.Peek().pending {
		v.queued = true
		return
	}
	m := v.selected.Peek()
	if m.Line != 0 {
		v.openSource(m)
		return
	}
	v.open(m)
}

func (v *searchView) key(k ui.TextKey) bool {
	if k.Mods != 0 {
		return false
	}
	if k.Key == ui.KeyEscape && v.a.mode.Peek() == 0 && v.a.query.Peek() != "" {
		v.rememberSearch()
		k.SetText("")
		return true
	}
	// Keep path-only navigation independent of text search history.
	if v.a.mode.Peek() != 0 || k.Key != ui.KeyDown && k.Key != ui.KeyUp {
		return false
	}
	hits := v.results.Peek().hits
	i := slices.Index(hits, v.selected.Peek())
	if k.Key == ui.KeyUp {
		i--
	} else {
		i++
	}
	if i >= 0 && i < len(hits) {
		v.selected.Set(hits[i])
		v.tree.ScrollTo(i, 0)
	}
	return true
}

func (v *searchView) resultTree() {
	roots := func() []workspace.ContentMatch { return v.results.Get().files }
	children := func(m workspace.ContentMatch) []workspace.ContentMatch {
		if m.Line != 0 {
			return nil
		}
		return v.results.Get().groups[m.Path]
	}
	key := func(m workspace.ContentMatch) workspace.ContentMatch { return m }
	v.tree = ui.Tree(roots, key, children, v.resultRow).Expanded(v.expanded).Select(v.selected).Indent(10).RowHeight(23).
		RowStyle(s.Of(s.Radius(0), s.Gap(4), s.Padding(0, 10, 0, 5))).
		RowLabel(func(m workspace.ContentMatch) string {
			if m.Line == 0 {
				return m.Path
			}
			return fmt.Sprintf("%s:%d:%d %s", m.Path, m.Line, m.DisplayColumn, m.Text)
		}).Label(loc.SearchResults()).Style(fill, s.Padding(0))
	v.tree.OnKey(func(e ui.KeyEvent) bool {
		if v.a.mode.Peek() == 0 {
			if e.Key == ui.KeyEnter && e.Mods == 0 {
				v.submit()
				return true
			}
			return false
		}
		return v.searchKey(e, searchFieldCount)
	})
	v.inputs[queryInput].Controls(v.tree.Element)
}

func (v *searchView) resultRow(m workspace.ContentMatch, row ui.TreeRow) {
	el := row.Element().Style(v.a.themeStyle(tpHoverBG), s.When(row.Selected, s.Hover())).OnClick(func() { v.open(m) })
	if m.Line == 0 {
		el.Tooltip(m.Path)
		v.a.fileMark(m.Path)
		ui.Text(filepath.Base(m.Path)).Style(single)
		dir := filepath.Dir(m.Path)
		if dir == "." {
			dir = ""
		}
		ui.Text(dir).Style(flex, single, small, s.Width(0), s.When(row.Selected, s.TextColor(pickStrong)))
		if row.HasChildren() {
			v.replaceButton(loc.SearchReplaceFile(), replaceAllIcon, func() []workspace.ContentMatch { return v.results.Peek().groups[m.Path] }).
				Disabled(func() bool {
					return v.controls.busy.Get() || v.results.Get().truncated || v.unchanged(v.results.Get().groups[m.Path])
				})
			ui.Text(func() string { return strconv.Itoa(len(v.results.Get().groups[m.Path])) }).
				Style(s.NoShrink(true), s.FontSize(11), s.Padding(1, 5), s.Radius(9), v.a.fg(tpBadgeFG), v.a.bg(tpBadgeBG))
		}
		return
	}
	v.resultSnippet(el, m)
	ui.Text(":"+strconv.Itoa(m.Line)).Style(small, s.NoShrink(true), s.When(row.Selected, s.TextColor(pickStrong)))
	v.replaceButton(loc.SearchReplaceOne(), replaceHitIcon, func() []workspace.ContentMatch { return []workspace.ContentMatch{m} }).Disabled(func() bool { return v.controls.busy.Get() || v.unchanged([]workspace.ContentMatch{m}) })
}

func (v *searchView) replaceButton(label string, id uiIcon, hits func() []workspace.ContentMatch) ui.Element {
	return iconButton(id, label, func() { v.replaceMatches(hits()) }).Style(s.Width(20), s.Height(20)).TabStop(false).
		Hidden(func() bool { return !v.controls.replacing.Get() })
}
