package app

import (
	"fmt"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"mte/internal/replacecase"
	"mte/internal/workspace"
)

const resultChangeGap = 7

var (
	resultFont    = s.FontSize(13)
	resultRemoved = s.Of(s.Background(themed("#ffd6d6", "#6a3335")), s.TextColor(themed("#632127", "#ffe8e8")), s.Radius(2), s.Strikethrough(true))
	resultAdded   = s.Of(s.Background(themed("#cce9cb", "#234c36")), s.TextColor(themed("#164426", "#e1ffeb")), s.Radius(2), s.MarginLeft(resultChangeGap))
)

type resultChange struct {
	text    string
	changed bool
}

func (v *searchView) resultChange(m workspace.ContentMatch) (resultChange, bool) {
	if !v.controls.replacing.Get() {
		return resultChange{}, false
	}
	match := m.Text[m.Start:m.End]
	value, literal := replacecase.Literal(v.controls.replace.Get(), v.results.Get().query.options.Regex)
	clipped := len(match) < m.Length
	preserve := v.controls.preserveCase.Get()
	// Only the full preview can expand captures or determine the case and
	// equality of a clipped match with a replacement of the same length.
	if !literal || clipped && (preserve || len(value) == m.Length) {
		return resultChange{}, false
	}
	if preserve {
		value = replacecase.Apply(match, value)
	}
	return resultChange{value, clipped || value != match}, true
}

// Do not guess about captures or clipped matches. The replacement planner
// checks those against the full file before applying any edits.
func (v *searchView) unchanged(hits []workspace.ContentMatch) bool {
	for _, hit := range hits {
		if edit, known := v.resultChange(hit); !known || edit.changed {
			return false
		}
	}
	return true
}

func (v *searchView) resultSnippet(row ui.Element, m workspace.ContentMatch) {
	change := ui.NewMemo(func() resultChange { change, _ := v.resultChange(m); return change })
	tip := fmt.Sprintf("%s:%d:%d\n%s", m.Path, m.Line, m.DisplayColumn, m.Text)
	row.Tooltip(func() string {
		if edit := change.Get(); edit.changed {
			return tip + "\n→ " + m.Text[:m.Start] + edit.text + m.Text[m.End:]
		}
		return tip
	})
	// The remaining width varies with indentation, line digits and row actions.
	cell := ui.Row().Style(flex, s.Width(0), s.Align(s.Center))
	size, c := cell.Size(), ui.Current()
	cell.Children(func() {
		ui.Spans(func() []ui.Span {
			return resultSpans(c, m, change.Get(), size.Get().Width)
		}).Style(single, s.Width(s.Fill), resultFont)
	})
}

func resultSpans(c *ui.Context, m workspace.ContentMatch, edit resultChange, width float32) []ui.Span {
	old := ui.Span{Text: m.Text[m.Start:m.End], Style: textHitStyle}
	if old.Text == "" {
		old.Text = "│"
	}
	if edit.changed {
		old.Style = resultRemoved
	}
	words := []ui.Span{old}
	if edit.changed && edit.text != "" {
		words = append(words, ui.Span{Text: edit.text, Style: resultAdded})
	}
	// Leave one pixel for rounding the cell's edges during layout.
	width = max(0, width-1)
	room := width - c.ShapeRichText(words, resultFont, 0).Width
	if room < 0 && len(words) == 2 {
		// Split evenly, giving a short word's unused space to the other word.
		budget := max(0, width-resultChangeGap)
		a := c.ShapeText(old.Text, resultFont, 0).Width
		b := c.ShapeText(edit.text, resultFont, 0).Width
		left := min(a, max(budget/2, budget-b))
		words[0].Text = clipResultWord(c, old.Text, left)
		words[1].Text = clipResultWord(c, edit.text, budget-left)
		return words
	}

	// Clip context first. Reserve the trailing ellipsis so the native
	// single-line layout never removes the end of a replacement.
	prefix := strings.ReplaceAll(m.Text[:m.Start], "\t", " ")
	suffix := strings.ReplaceAll(m.Text[m.End:], "\t", " ")
	dots := c.ShapeText("…", resultFont, 0).Width
	if suffix != "" && room >= dots {
		room -= dots
		words = append(words, ui.Span{Text: suffix})
	}
	if prefix == "" || room < dots {
		return words
	}
	layout := c.ShapeRichText([]ui.Span{{Text: prefix}}, resultFont, 0)
	if layout.Width > room {
		start := layout.IndexAt(layout.Width-room+dots, 0)
		if x, _, _ := layout.Caret(start); layout.Width-x+dots > room {
			start = layout.NextBoundary(start)
		}
		prefix = "…" + string(layout.Runes[start:])
	}
	return append([]ui.Span{{Text: prefix}}, words...)
}

func clipResultWord(c *ui.Context, text string, width float32) string {
	layout := c.ShapeText(text, s.Of(resultFont, single), max(1, width))
	if layout.Truncated {
		return string(layout.Runes[:layout.Lines[0].End]) + "…"
	}
	return text
}
