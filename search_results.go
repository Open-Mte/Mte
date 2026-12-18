package main

import (
	"fmt"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"mte/internal/loc"
	"mte/internal/replacecase"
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
		r.message = loc.SearchTooMany(strconv.Itoa(resultLimit))
	}
	v.results.Set(r)
	if len(r.groups) > 0 {
		v.expanded.Replace(r.files...)
	} else {
		v.expanded.Clear()
	}
	if len(r.hits) == 0 {
		v.queued = false
		v.selected.Set(workspace.ContentMatch{})
		return
	}
	v.selected.Set(r.hits[0])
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
	v.rememberSearch()
	v.a.openFile(filepath.Join(v.root, m.Path), m.Line, m.Column)
}

func (v *searchView) submit() {
	if v.results.Peek().pending {
		v.queued = true
		return
	}
	v.open(v.selected.Peek())
}

func (v *searchView) key(k ui.TextKey) bool {
	if k.Mods != 0 {
		return false
	}
	if k.Key == ui.KeyEscape && v.a.query.Peek() != "" {
		v.rememberSearch()
		k.SetText("")
		return true
	}
	if k.Key != ui.KeyDown && k.Key != ui.KeyUp {
		return false
	}
	// Navigate only visible matches while the input retains focus. The
	// tree handles its own arrow keys when focused directly.
	r := v.results.Peek()
	visible := make([]workspace.ContentMatch, 0, len(r.files)+len(r.hits))
	for _, file := range r.files {
		visible = append(visible, file)
		if v.expanded.PeekHas(file) {
			visible = append(visible, r.groups[file.Path]...)
		}
	}
	step := 1
	if k.Key == ui.KeyUp {
		step = -1
	}
	i := slices.Index(visible, v.selected.Peek())
	if i < 0 && step < 0 {
		i = len(visible)
	}
	for i += step; i >= 0 && i < len(visible); i += step {
		m := visible[i]
		if m.Line == 0 && v.expanded.PeekHas(m) {
			continue
		}
		v.selected.Set(m)
		v.tree.ScrollTo(i, 0)
		break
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
		RowLabel(func(m workspace.ContentMatch) string {
			if m.Line == 0 {
				return m.Path
			}
			return fmt.Sprintf("%s:%d:%d %s", m.Path, m.Line, m.DisplayColumn, m.Text)
		}).Label(loc.SearchResults()).Style(fill, s.Padding(0))
	v.tree.RowStyle(s.Of(s.Radius(0), s.Gap(4), s.Padding(0, 10, 0, 5), s.Hover(s.Background(hover))))
	v.tree.OnShortcut(0, ui.KeyEnter, v.submit)
	v.input.Controls(v.tree.Element)
}

func (v *searchView) resultRow(m workspace.ContentMatch, row ui.TreeRow) {
	el := row.Element().OnClick(func() { v.open(m) })
	if m.Line == 0 {
		el.Tooltip(m.Path)
		fileMark(m.Path)
		ui.Text(filepath.Base(m.Path)).Style(single)
		dir := filepath.Dir(m.Path)
		if dir == "." {
			dir = ""
		}
		ui.Text(dir).Style(flex, single, small, s.Width(0), s.When(row.Selected, s.TextColor(pickStrong)))
		if row.HasChildren() {
			v.replaceButton(loc.SearchReplaceFile(), replaceAllIcon, func() []workspace.ContentMatch { return v.results.Peek().groups[m.Path] }).
				Disabled(func() bool { return v.controls.busy.Get() || v.results.Get().truncated })
			ui.Text(func() string { return strconv.Itoa(len(v.results.Get().groups[m.Path])) }).
				Style(s.NoShrink(true), s.FontSize(11), s.Padding(1, 5), s.Radius(9), s.TextColor(ink), s.Background(themed("#d9d9d9", "#454545")))
		}
		return
	}
	el.Tooltip(fmt.Sprintf("%s:%d:%d\n%s", m.Path, m.Line, m.DisplayColumn, m.Text))
	// Keep the highlighted occurrence in view in a narrow sidebar, even
	// when the preview supplied by the scanner contains a long prefix.
	c := ui.Current()
	prefix := strings.ReplaceAll(m.Text[:m.Start], "\t", " ")
	suffix := strings.ReplaceAll(m.Text[m.End:], "\t", " ")
	match := m.Text[m.Start:m.End]
	matched := match
	if matched == "" {
		matched = "│"
	}
	layout := c.ShapeText(prefix, s.FontSize(13), 0)
	matchWidth := c.ShapeText(matched, s.Of(s.FontSize(13), s.FontWeight(s.Semibold)), 0).Width
	ui.Spans(func() []ui.Span {
		left := prefix
		available := v.a.width.Get() - 78
		if v.controls.replacing.Get() {
			available -= 24
		}
		if layout.Width+matchWidth > available {
			keep := min(available/2, max(0, available-matchWidth-16))
			index := layout.IndexAt(layout.Width-keep, 0)
			left = "…" + string(layout.Runes[index:])
		}
		spans := []ui.Span{{Text: left}, {Text: matched, Style: textHitStyle}}
		if v.controls.replacing.Get() {
			value, literal := replacecase.Literal(v.controls.replace.Get(), v.results.Get().query.options.Regex)
			preserve := v.controls.preserveCase.Get()
			// A truncated preview doesn't tell us the case of the entire match.
			if literal && (!preserve || len(match) == m.Length) {
				if preserve {
					value = replacecase.Apply(match, value)
				}
				spans[1].Style = s.Of(s.Background(themed("#ffd6d6", "#6a3335")), s.Strikethrough(true))
				spans = append(spans, ui.Span{Text: value, Style: s.Of(s.Background(themed("#cce9cb", "#234c36")))})
			}
		}
		return append(spans, ui.Span{Text: suffix})
	}).Style(single, flex, s.Width(0), s.FontSize(13))
	ui.Text(":"+strconv.Itoa(m.Line)).Style(small, s.NoShrink(true), s.When(row.Selected, s.TextColor(pickStrong)))
	v.replaceButton(loc.SearchReplaceOne(), replaceHitIcon, func() []workspace.ContentMatch { return []workspace.ContentMatch{m} }).Disabled(v.controls.busy)
}

func (v *searchView) replaceButton(label string, svg *ui.SVG, hits func() []workspace.ContentMatch) ui.Element {
	return iconButton(svg, label, func() { v.askReplace(hits()) }).Style(s.Width(20), s.Height(20)).TabStop(false).
		Hidden(func() bool { return !v.controls.replacing.Get() })
}
