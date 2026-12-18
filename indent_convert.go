package main

import (
	"errors"
	"io"
	"strings"

	"github.com/egoist/mygo/ui/editor"

	"mte/internal/loc"
)

// convertIndent changes leading whitespace only. Each tab advances to the
// next tab stop, so partial levels and mixed indentation retain alignment.
func convertIndent(st *editor.State, target editor.Indentation) error {
	const maxBytes = 8 << 20 // Same limit as textfile.Save.
	if st == nil || st.Buffer == nil || st.ReadOnly {
		return errors.New(loc.StatusIndentReadOnly())
	}
	if target.Width <= 0 || target.Width > maxBytes ||
		(target.Style != editor.IndentTabs && target.Style != editor.IndentSpaces) {
		return errors.New(loc.StatusIndentInvalid())
	}

	snap := st.Buffer.Snapshot()
	size, err := snap.WriteTo(io.Discard) // Include CRLF bytes in the expansion budget.
	if err != nil {
		return err
	}
	// Millions of short lines would make per-line undo records much larger
	// than the file. Coalesce nearby changes, except at selection endpoints
	// where the editor needs a precise edit to remap the caret.
	var protected map[int]bool
	block := 0
	if snap.LineCount() > 4096 {
		block = 4096
		protected = make(map[int]bool)
		for _, sel := range st.Selections() {
			protected[snap.LineOf(sel.Anchor)] = true
			protected[snap.LineOf(sel.Head)] = true
		}
	}
	text := snap.String()
	var edits []editor.Edit
	var out strings.Builder
	start, end := -1, 0
	flush := func() {
		if start >= 0 {
			edits = append(edits, editor.Edit{Start: start, End: end, Text: out.String()})
			out.Reset()
			start = -1
		}
	}
	offset, lineNo := 0, 0
	for line := range strings.SplitSeq(text, "\n") {
		if offset-start >= block || protected[lineNo] {
			flush()
		}
		lead := line[:len(line)-len(strings.TrimLeft(line, " \t"))]
		columns := 0
		for i := range len(lead) {
			if lead[i] == '\t' {
				columns += target.Width - columns%target.Width
			} else {
				columns++
			}
		}
		tabs := 0
		if target.Style == editor.IndentTabs {
			tabs = columns / target.Width
		}
		spaces := columns - tabs*target.Width
		size += int64(tabs + spaces - len(lead))
		if target.Style == editor.IndentSpaces && size > maxBytes {
			return errors.New(loc.StatusIndentLarge())
		}
		prefix := strings.Repeat("\t", tabs) + strings.Repeat(" ", spaces)
		if prefix != lead {
			if start < 0 {
				start = offset
			} else {
				out.WriteString(text[end:offset])
			}
			out.WriteString(prefix)
			end = offset + len(lead)
			if protected[lineNo] {
				flush()
			}
		}
		offset += len(line) + 1
		lineNo++
	}
	flush()
	// A single Edit keeps the original line endings and undoes in one step.
	st.Buffer.Edit(edits...)
	return nil
}
