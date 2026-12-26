package app

import (
	"math"
	"path/filepath"
	"slices"

	"github.com/egoist/mygo/ui"

	"mte/internal/pathutil"
	"mte/internal/workspace"
)

type searchInput int

const (
	queryInput searchInput = iota
	replaceInput
	includeInput
	excludeInput
	searchFieldCount
)

func searchKeyScope(id string) int {
	const input, result = 1, 2
	switch id {
	case "search.previous", "search.next", "search.nextInput", "search.closeReplace":
		return input
	case "search.open", "search.openSide", "search.replaceSelected", "search.replaceFile":
		return result
	default:
		return input | result
	}
}

func (v *searchView) value(which searchInput) *ui.Signal[string] {
	return [...]*ui.Signal[string]{v.a.query, v.controls.replace, v.controls.include, v.controls.exclude}[which]
}

func (v *searchView) field(which searchInput, label string, placeholder func() string) *ui.TextInputElement {
	field := v.a.searchField(v.value(which), label, placeholder)
	v.inputs[which] = field
	field.OnKey(func(e ui.KeyEvent) bool {
		if field.Composing() || v.a.mode.Peek() == 0 {
			return false
		}
		return v.searchKey(e, which)
	})
	field.OnSubmit(func() {
		if v.a.mode.Peek() == 0 {
			v.submit()
			return
		}
		v.rememberSearch()
		v.a.refresh.Update(func(n int) int { return n + 1 })
	})
	if which == includeInput && v.focusDetails {
		v.focusDetails = false
		field.SetTextSelection(0, math.MaxInt).Focus()
	}
	return field
}

func (v *searchView) toggleDetails() {
	details := v.controls.details
	if details.Peek() {
		v.a.focusSearch()
	} else {
		v.focusDetails = true
	}
	details.Set(!details.Peek())
}

// Only mounted inputs take part in keyboard navigation. The list follows
// the last visible field, including file filters when details are expanded.
func (v *searchView) moveFocus(from searchInput, step searchInput) {
	for i := from + step; i >= 0 && i < searchFieldCount; i += step {
		if field := v.inputs[i]; field != nil && field.Valid() {
			field.SetTextSelection(0, math.MaxInt).Focus()
			return
		}
	}
	if step > 0 && len(v.results.Peek().hits) != 0 {
		if v.selected.Peek().Path == "" {
			first := v.results.Peek().hits[0]
			file := workspace.ContentMatch{Path: first.Path}
			if !v.expanded.PeekHas(file) {
				first = file
			}
			v.selected.Set(first)
		}
		v.tree.Focus()
	}
}

func (v *searchView) askReplaceSelected() {
	m, r := v.selected.Peek(), v.results.Peek()
	if m.Line == 0 {
		if !r.truncated {
			v.replaceMatches(r.groups[m.Path])
		}
	} else {
		v.replaceMatches([]workspace.ContentMatch{m})
	}
}

// The search box and the tree intentionally share some keys. Build the
// eligible commands before resolving an override or a two-stroke chord.
func (v *searchView) searchKey(e ui.KeyEvent, source searchInput) bool {
	f := v.controls
	if p := f.preview.Peek(); p != nil && e.Key == ui.KeyEscape && e.Mods == 0 {
		p.close()
		return true
	}
	actions := map[string]func(){
		"search.details":   v.toggleDetails,
		"search.matchCase": func() { f.matchCase.Set(!f.matchCase.Peek()) },
		"search.wholeWord": func() { f.wholeWord.Set(!f.wholeWord.Peek()) },
		"search.regex":     func() { f.regex.Set(!f.regex.Peek()) },
	}
	if f.replacing.Peek() {
		actions["search.preserveCase"] = func() { f.preserveCase.Set(!f.preserveCase.Peek()) }
		actions["search.replaceAll"] = v.askReplaceAll
	}
	if source != searchFieldCount {
		actions["search.nextInput"] = func() { v.moveFocus(source, 1) }
		if source == replaceInput {
			actions["search.closeReplace"] = func() {
				f.replacing.Set(false)
				v.a.focusSearch()
			}
		}
		if source != queryInput {
			actions["search.previousInput"] = func() { v.moveFocus(source, -1) }
		}
		if f.history.root != "" {
			actions["search.previous"] = func() { v.recallSearch(source, 1) }
			actions["search.next"] = func() { v.recallSearch(source, -1) }
		}
	} else {
		m := v.selected.Peek()
		actions["search.open"] = v.submit
		actions["search.openSide"] = func() { v.openToSide(m) }
		if f.replacing.Peek() {
			actions["search.replaceSelected"] = v.askReplaceSelected
			if m.Line == 0 {
				actions["search.replaceFile"] = v.askReplaceSelected
			}
		}
		r := v.results.Peek()
		if len(r.hits) == 0 || m.Path == "" || m == r.files[0] || m == r.hits[0] {
			actions["search.previousInput"] = func() { v.moveFocus(source, -1) }
		}
	}
	if v.a.scopedKey(e, actions) {
		return true
	}
	if e.Key == ui.KeyEscape && e.Mods == 0 && source != replaceInput {
		// Escape cancels a running search without deleting the query.
		if r := v.results.Peek(); r.cancel != nil {
			r.cancel()
			v.show(searchBatch{})
			v.a.focusSearch()
			return true
		}
		return source == queryInput
	}
	if e.Key == ui.KeyTab && f.replacing.Peek() {
		if source == queryInput && e.Mods == 0 {
			v.moveFocus(source, 1)
			return true
		}
		if source == replaceInput && e.Mods == ui.Shift {
			v.moveFocus(source, -1)
			return true
		}
	}
	return false
}

func (v *searchView) moveMatch(previous bool) {
	r := v.results.Peek()
	if len(r.hits) == 0 || r.query.paths {
		return
	}
	hits := r.hits
	i := slices.Index(hits, v.selected.Peek())
	if previous {
		if i <= 0 {
			i = len(hits)
		}
		i--
	} else {
		i = (i + 1) % len(hits)
	}
	match := hits[i]
	v.expanded.Add(workspace.ContentMatch{Path: match.Path})
	row := 0
	for _, file := range r.files {
		row++
		if file.Path == match.Path {
			row += slices.Index(r.groups[file.Path], match)
			break
		}
		if v.expanded.PeekHas(file) {
			row += len(r.groups[file.Path])
		}
	}
	v.tree.ScrollTo(row, 0)
	v.open(match)
}

// Keep the source group's selection intact. Wait for a successful read
// before adding a pane and reuse a live buffer if the file is already open.
func (v *searchView) openToSide(m workspace.ContentMatch) {
	if m.Path == "" {
		return
	}
	v.controls.preview.Set(nil)
	a := v.a
	src := a.tabs.active.Peek()
	path := filepath.Join(v.root, m.Path)
	v.rememberSearch()
	a.stopLoad()
	open := func(d *document) {
		if d == nil || a.root.Peek() != v.root || a.tabs.active.Peek() != src {
			return
		}
		groups := a.tabs.layout.Peek().groups()
		var dest *editorGroup
		if i := slices.Index(groups, src); i >= 0 && i+1 < len(groups) {
			dest = groups[i+1]
		} else if src.current() != nil {
			dest = a.addEditorGroup(src, dropRight)
		} else {
			dest = src
		}
		a.selectGroup(dest)
		if existing := dest.viewOf(d); existing != nil {
			existing.preview.Set(false)
			if existing.edit != nil {
				existing.rendered.Set(false)
			}
			a.activate(dest, slices.Index(dest.tabs.Peek(), existing), m.Line, m.Column)
			return
		}
		if d.edit != nil {
			d.rendered.Set(false)
		}
		a.addTab(d, m.Line, m.Column, false, nil)
	}
	for _, d := range a.tabs.Peek() {
		if d.diff == nil && !d.isUntitled() && pathutil.Same(d.path, path) {
			open(a.copyView(d))
			return
		}
	}
	a.readDocument(path, fileOpen{loaded: open}, "", nil)
}
