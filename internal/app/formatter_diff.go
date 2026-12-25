package app

import (
	"strings"

	"github.com/egoist/mygo/ui/editor"
)

const formatterMaxMyersD = 2000

// computeFormatEdits computes minimal non-overlapping byte edits to transform
// oldText into newText so cursor position, selection, and scroll offset stay
// as stable as possible during formatting. Returns nil when texts match.
func computeFormatEdits(oldText, newText string) []editor.Edit {
	if oldText == newText {
		return nil
	}
	oldLines, oldOffsets := splitLinesWithOffsets(oldText)
	newLines, _ := splitLinesWithOffsets(newText)

	// Trim identical leading and trailing lines first.
	prefix := 0
	for prefix < len(oldLines) && prefix < len(newLines) && oldLines[prefix] == newLines[prefix] {
		prefix++
	}
	oldEnd := len(oldLines)
	newEnd := len(newLines)
	for oldEnd > prefix && newEnd > prefix && oldLines[oldEnd-1] == newLines[newEnd-1] {
		oldEnd--
		newEnd--
	}

	midOld := oldLines[prefix:oldEnd]
	midNew := newLines[prefix:newEnd]

	if len(midOld) == 0 {
		pos := oldOffsets[prefix]
		return []editor.Edit{{Start: pos, End: pos, Text: strings.Join(midNew, "")}}
	}
	if len(midNew) == 0 {
		return []editor.Edit{{Start: oldOffsets[prefix], End: oldOffsets[oldEnd], Text: ""}}
	}

	hunks, ok := myersLineHunks(midOld, midNew, formatterMaxMyersD)
	if !ok {
		// Fall back to a single byte-trimmed replacement for massive rewrites.
		start := oldOffsets[prefix]
		end := oldOffsets[oldEnd]
		return trimSingleEdit(oldText, start, end, strings.Join(midNew, ""))
	}

	edits := make([]editor.Edit, 0, len(hunks))
	for _, h := range hunks {
		if h.oldEnd-h.oldStart == h.newEnd-h.newStart {
			for i := 0; i < h.oldEnd-h.oldStart; i++ {
				start := oldOffsets[prefix+h.oldStart+i]
				end := oldOffsets[prefix+h.oldStart+i+1]
				edits = append(edits, trimSingleEdit(oldText, start, end, midNew[h.newStart+i])...)
			}
			continue
		}
		start := oldOffsets[prefix+h.oldStart]
		end := oldOffsets[prefix+h.oldEnd]
		var rep strings.Builder
		for _, line := range midNew[h.newStart:h.newEnd] {
			rep.WriteString(line)
		}
		edits = append(edits, trimSingleEdit(oldText, start, end, rep.String())...)
	}
	return edits
}

func trimSingleEdit(oldText string, start, end int, replacement string) []editor.Edit {
	orig := oldText[start:end]
	if orig == replacement {
		return nil
	}
	// Trim common UTF-8-safe byte prefix and suffix (respecting rune boundaries).
	pre := commonPrefixUTF8(orig, replacement)
	orig = orig[pre:]
	replacement = replacement[pre:]
	start += pre

	suf := commonSuffixUTF8(orig, replacement)
	end -= suf
	replacement = replacement[:len(replacement)-suf]

	if start == end && replacement == "" {
		return nil
	}
	return []editor.Edit{{Start: start, End: end, Text: replacement}}
}

func commonPrefixUTF8(a, b string) int {
	n := min(len(a), len(b))
	i := 0
	for i < n && a[i] == b[i] {
		i++
	}
	// Back up if we landed in the middle of a multi-byte UTF-8 rune.
	for i > 0 && (a[i-1]&0xC0) == 0x80 && i < len(a) && (a[i]&0xC0) == 0x80 {
		i--
	}
	if i < len(a) && (a[i]&0xC0) == 0x80 {
		for i > 0 && (a[i]&0xC0) == 0x80 {
			i--
		}
	}
	return i
}

func commonSuffixUTF8(a, b string) int {
	n := min(len(a), len(b))
	i := 0
	for i < n && a[len(a)-1-i] == b[len(b)-1-i] {
		i++
	}
	// Ensure suffix starts on a UTF-8 rune boundary in both strings.
	for i > 0 && ((a[len(a)-i]&0xC0) == 0x80 || (b[len(b)-i]&0xC0) == 0x80) {
		i--
	}
	return i
}

// splitLinesWithOffsets splits s into lines preserving trailing newlines and
// returns the byte offset of each line plus a final sentinel len(s).
func splitLinesWithOffsets(s string) ([]string, []int) {
	if s == "" {
		return nil, []int{0}
	}
	lines := make([]string, 0, strings.Count(s, "\n")+1)
	offsets := make([]int, 0, cap(lines)+1)
	start := 0
	for i := 0; i < len(s); i++ {
		if s[i] == '\n' {
			lines = append(lines, s[start:i+1])
			offsets = append(offsets, start)
			start = i + 1
		}
	}
	if start < len(s) {
		lines = append(lines, s[start:])
		offsets = append(offsets, start)
	}
	offsets = append(offsets, len(s))
	return lines, offsets
}

type lineHunk struct {
	oldStart, oldEnd int
	newStart, newEnd int
}

// myersLineHunks computes minimal edit hunks between a and b using Myers'
// O(ND) diff algorithm. Returns ok=false if edit distance exceeds maxD.
func myersLineHunks(a, b []string, maxD int) ([]lineHunk, bool) {
	n, m := len(a), len(b)
	limit := min(n+m, maxD)
	offset := limit
	v := make([]int, 2*limit+1)
	trace := make([][]int, 0, min(limit+1, 64))

	foundD := -1
	for d := 0; d <= limit; d++ {
		snap := make([]int, 2*d+1)
		for k := -d; k <= d; k += 2 {
			var x int
			if k == -d || (k != d && v[offset+k-1] < v[offset+k+1]) {
				x = v[offset+k+1]
			} else {
				x = v[offset+k-1] + 1
			}
			y := x - k
			for x < n && y < m && a[x] == b[y] {
				x++
				y++
			}
			v[offset+k] = x
			snap[k+d] = x
			if x >= n && y >= m {
				foundD = d
				break
			}
		}
		trace = append(trace, snap)
		if foundD >= 0 {
			break
		}
	}
	if foundD < 0 {
		return nil, false
	}

	// Backtrack to collect (oldIdx, newIdx) edit operations in reverse order.
	type step struct {
		del bool // true: delete from a; false: insert from b
		x   int
		y   int
	}
	steps := make([]step, 0, foundD)
	x, y := n, m
	for d := foundD; d > 0; d-- {
		prev := trace[d-1]
		k := x - y
		var prevK int
		if k == -d || (k != d && prev[k-1+(d-1)] < prev[k+1+(d-1)]) {
			prevK = k + 1
		} else {
			prevK = k - 1
		}
		prevX := prev[prevK+(d-1)]
		prevY := prevX - prevK
		for x > prevX && y > prevY {
			x--
			y--
		}
		if x == prevX {
			// Inserted b[prevY]
			steps = append(steps, step{del: false, x: prevX, y: prevY})
		} else {
			// Deleted a[prevX]
			steps = append(steps, step{del: true, x: prevX, y: prevY})
		}
		x, y = prevX, prevY
	}

	// Reverse steps into ascending order and coalesce adjacent edits into hunks.
	for i, j := 0, len(steps)-1; i < j; i, j = i+1, j-1 {
		steps[i], steps[j] = steps[j], steps[i]
	}
	var hunks []lineHunk
	for _, st := range steps {
		var h lineHunk
		if st.del {
			h = lineHunk{oldStart: st.x, oldEnd: st.x + 1, newStart: st.y, newEnd: st.y}
		} else {
			h = lineHunk{oldStart: st.x, oldEnd: st.x, newStart: st.y, newEnd: st.y + 1}
		}
		if len(hunks) > 0 {
			last := &hunks[len(hunks)-1]
			if h.oldStart <= last.oldEnd && h.newStart <= last.newEnd {
				if h.oldEnd > last.oldEnd {
					last.oldEnd = h.oldEnd
				}
				if h.newEnd > last.newEnd {
					last.newEnd = h.newEnd
				}
				continue
			}
		}
		hunks = append(hunks, h)
	}
	return hunks, true
}

// normalizeFormatterLineEndings converts formatted stdout to match the
// document's line ending style (LF, CRLF, or CR) so external tools that always
// emit LF do not create spurious whole-file diffs.
func normalizeFormatterLineEndings(text string, ending []byte) string {
	eol := string(ending)
	if eol != "\r\n" && eol != "\r" {
		// Default LF: normalize any accidental CRLF from Windows tools to LF.
		if strings.Contains(text, "\r\n") {
			return strings.ReplaceAll(text, "\r\n", "\n")
		}
		return text
	}
	// First normalize to LF, then convert to target EOL.
	norm := strings.ReplaceAll(text, "\r\n", "\n")
	norm = strings.ReplaceAll(norm, "\r", "\n")
	if eol == "\r\n" {
		return strings.ReplaceAll(norm, "\n", "\r\n")
	}
	return strings.ReplaceAll(norm, "\n", "\r")
}

// selectionLineByteRange expands a non-empty byte selection [start, end) to
// full line boundaries [lineStart, lineEnd] in text. If end lands at column 0
// of a following line, that trailing line is excluded.
func selectionLineByteRange(text string, start, end int) (int, int) {
	if start > end {
		start, end = end, start
	}
	if start < 0 {
		start = 0
	}
	if end > len(text) {
		end = len(text)
	}
	if start >= end {
		return start, end
	}
	// Expand start backward to the beginning of its line.
	lineStart := start
	for lineStart > 0 && text[lineStart-1] != '\n' {
		lineStart--
	}
	// If end is at column 0 of a new line (right after '\n'), stop there.
	lineEnd := end
	if lineEnd > lineStart && text[lineEnd-1] != '\n' {
		for lineEnd < len(text) && text[lineEnd] != '\n' {
			lineEnd++
		}
		if lineEnd < len(text) && text[lineEnd] == '\n' {
			lineEnd++
		}
	}
	return lineStart, lineEnd
}

// computeFormatSelectionEdits computes minimal edits to transform oldText into
// newText restricted strictly to the selected line byte range [rangeStart, rangeEnd].
func computeFormatSelectionEdits(oldText, newText string, rangeStart, rangeEnd int) []editor.Edit {
	if oldText == newText || rangeStart >= rangeEnd {
		return nil
	}
	oldLines, oldOffsets := splitLinesWithOffsets(oldText)
	newLines, _ := splitLinesWithOffsets(newText)

	// Map byte bounds [rangeStart, rangeEnd] to old line indices [selStartLine, selEndLine).
	selStartLine := 0
	for selStartLine < len(oldLines) && oldOffsets[selStartLine+1] <= rangeStart {
		selStartLine++
	}
	selEndLine := selStartLine
	for selEndLine < len(oldLines) && oldOffsets[selEndLine] < rangeEnd {
		selEndLine++
	}
	if selStartLine >= selEndLine {
		return nil
	}

	prefix := 0
	for prefix < len(oldLines) && prefix < len(newLines) && oldLines[prefix] == newLines[prefix] {
		prefix++
	}
	oldEnd := len(oldLines)
	newEnd := len(newLines)
	for oldEnd > prefix && newEnd > prefix && oldLines[oldEnd-1] == newLines[newEnd-1] {
		oldEnd--
		newEnd--
	}

	midOld := oldLines[prefix:oldEnd]
	midNew := newLines[prefix:newEnd]
	hunks, ok := myersLineHunks(midOld, midNew, formatterMaxMyersD)
	if !ok {
		return filterEditsWithinRange(computeFormatEdits(oldText, newText), rangeStart, rangeEnd)
	}

	edits := make([]editor.Edit, 0, len(hunks))
	for _, h := range hunks {
		hoStart, hoEnd := prefix+h.oldStart, prefix+h.oldEnd
		hnStart, hnEnd := prefix+h.newStart, prefix+h.newEnd
		if hoEnd <= selStartLine || hoStart >= selEndLine {
			// Pure insertion inside selection bounds (hoStart == hoEnd) is allowed
			// only when strictly inside [selStartLine, selEndLine).
			if !(hoStart == hoEnd && hoStart >= selStartLine && hoStart < selEndLine) {
				continue
			}
		}
		if hoEnd-hoStart == hnEnd-hnStart {
			for i := 0; i < hoEnd-hoStart; i++ {
				lineIdx := hoStart + i
				if lineIdx < selStartLine || lineIdx >= selEndLine {
					continue
				}
				edits = append(edits, trimSingleEdit(oldText, oldOffsets[lineIdx], oldOffsets[lineIdx+1], newLines[hnStart+i])...)
			}
			continue
		}
		// Peel unmodified-scope leading/trailing lines when a multi-line hunk
		// crosses the selection boundary so lines outside selection stay intact.
		if hoStart < selStartLine {
			peel := min(selStartLine-hoStart, hnEnd-hnStart)
			hoStart += peel
			hnStart += peel
		}
		if hoEnd > selEndLine {
			peel := min(hoEnd-selEndLine, hnEnd-hnStart)
			hoEnd -= peel
			hnEnd -= peel
		}
		if hoStart > hoEnd || hnStart > hnEnd || hoStart < selStartLine || hoEnd > selEndLine {
			continue
		}
		var rep strings.Builder
		for _, line := range newLines[hnStart:hnEnd] {
			rep.WriteString(line)
		}
		edits = append(edits, trimSingleEdit(oldText, oldOffsets[hoStart], oldOffsets[hoEnd], rep.String())...)
	}
	return filterEditsWithinRange(edits, rangeStart, rangeEnd)
}

// filterEditsWithinRange keeps only edits strictly contained within
// [rangeStart, rangeEnd] so formatting a selection never mutates lines outside
// the user's selected region.
func filterEditsWithinRange(edits []editor.Edit, rangeStart, rangeEnd int) []editor.Edit {
	if len(edits) == 0 || rangeStart >= rangeEnd {
		return nil
	}
	out := make([]editor.Edit, 0, len(edits))
	for _, e := range edits {
		if e.Start >= rangeStart && e.End <= rangeEnd {
			out = append(out, e)
		}
	}
	return out
}
