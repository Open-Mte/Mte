package main

import (
	"slices"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"

	"mte/internal/loc"
	"mte/internal/replacecase"
)

func (v editorFind) literal(f *editor.FindBar) (string, bool) {
	if v.preserveCase == nil || !v.preserveCase.Peek() || f.Replacement().Peek() == "" {
		return "", false
	}
	return replacecase.Literal(f.Replacement().Peek(), f.Regexp().Peek())
}

func (v editorFind) replaceOne(f *editor.FindBar) {
	value, preserve := v.literal(f)
	if !preserve {
		f.Replace()
		return
	}
	st := v.state
	if count, _ := f.Matches(); count == 0 || st.ReadOnly {
		return
	}

	// The selection may have moved since the last search. Ask the finder
	// for the first hit at or after its start before modifying any text.
	selected := st.Selection()
	start, end := selected.Start(), selected.End()
	st.Select(start, start)
	f.Next()
	hit := st.Selection()
	if hit.Start() != start || hit.End() != end {
		st.Select(end, end)
		f.Next()
		return
	}
	text := st.Buffer.Slice(start, end)
	value = replacecase.Apply(text, value)
	if value != text {
		st.Buffer.Edit(editor.Edit{Start: start, End: end, Text: value})
	}
	at := start + len(value)
	st.Select(at, at)
	f.Next()
}

func (v editorFind) replaceAll(f *editor.FindBar, query, replacement *ui.TextInputElement) {
	if v.scope != nil && f.InSelection().Peek() {
		defer v.restoreScope(f, v.scope.Selections(), v.state.Buffer.Version())
	}
	value, preserve := v.literal(f)
	if !preserve {
		f.ReplaceAll()
		return
	}
	st := v.state
	count, current := f.Matches()
	if count == 0 || st.ReadOnly {
		return
	}
	hits := v.matchRanges(f, current, query, replacement)
	if len(hits) != count {
		return
	}
	snapshot := st.Buffer.Snapshot()
	edits := make([]editor.Edit, 0, count)
	remaining := 8 << 20 // Same replacement budget as workspace search.
	for _, hit := range hits {
		start, end := hit.Start(), hit.End()
		text := snapshot.Slice(start, end)
		with := replacecase.Apply(text, value)
		if with == text {
			continue
		}
		remaining -= len(with)
		if remaining < 0 {
			ui.Current().Toast(loc.SearchReplaceTooLarge())
			return
		}
		edits = append(edits, editor.Edit{Start: start, End: end, Text: with})
	}
	if len(edits) > 0 {
		// Invalidate once instead of remapping every match through every edit.
		st.SetFindQuery(st.FindQuery())
		st.Buffer.Edit(edits...)
		st.Refresh()
	}
}

// Find selects individual hits as the query changes. Keep the original
// ranges in an unmounted view of the same buffer so they follow edits
// independently of the visible selections.
func (v *editorFind) trackScope() {
	ranges := slices.DeleteFunc(ui.Untrack(v.state.Selections), editor.Selection.Empty)
	if len(ranges) != 0 {
		v.scope = &editor.State{Buffer: v.state.Buffer}
		v.scope.SetSelections(ranges...)
	}
}

func (v editorFind) restoreScope(f *editor.FindBar, before []editor.Selection, version uint64) {
	if v.state.Buffer.Version() == version {
		return
	}
	after := v.scope.Selections()
	if len(after) != len(before) {
		return
	}
	// MyGo moves the start past any text replacing the very first hit.
	// The gaps outside the searched ranges never change during Replace All.
	// Keep those gaps and use the editor's mapped ends, even for captures
	// and Unicode substitutions whose byte lengths differ between hits.
	delta, changed := 0, false
	for i, old := range before {
		start, end := old.Start()+delta, after[i].End()
		changed = changed || start != after[i].Start()
		after[i] = editor.Selection{Anchor: start, Head: end}
		delta = end - old.End()
	}
	if !changed {
		return
	}
	// The finder snapshots selections when switching the option on. Flush
	// the pending editor update first, then apply both transitions within
	// this event and capture the scope before moving the caret.
	v.state.SetSelections(after...)
	ui.Flush()
	f.InSelection().Set(false)
	ui.Flush()
	f.InSelection().Set(true)
	ui.Flush()
	f.Matches()
	// Start the next query at the first replacement, not just after it.
	start := after[0].Start()
	v.state.Select(start, start)
}

// SelectAll exposes the finder's exact ranges, including language-specific
// word boundaries and the original selection scope. It also closes the bar,
// so restore it and the active input within the same UI event.
func (v editorFind) matchRanges(f *editor.FindBar, current int, inputs ...*ui.TextInputElement) []editor.Selection {
	for _, input := range inputs {
		if input.Focused() {
			start, end := input.TextSelection()
			defer func() {
				input.Focus(ui.FocusOptions{PreventScroll: true})
				input.SetTextSelection(start, end)
			}()
			break
		}
	}
	st := v.state
	before, primary := st.Selections(), st.Selection()
	f.SelectAll()
	hits := st.Selections()
	st.Run(editor.UndoSelection) // Discard the temporary multi-cursor selection.
	at := primary.Start()
	if current >= 0 && current < len(hits) {
		at = hits[current].Start()
	}
	st.Select(at, at)
	st.Find(f.Query().Peek())
	if len(before) > 1 {
		i := slices.Index(before, primary)
		before[i], before[len(before)-1] = before[len(before)-1], primary
	}
	if len(before) > 1 || st.Selection() != primary {
		st.SetSelections(before...)
	}
	return hits
}
