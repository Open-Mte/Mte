package languages

import (
	"slices"
	"time"

	"ekesti.dev/limn"
	"github.com/egoist/mygo/ui/editor"
)

const (
	// maxLimnLineBytes caps per-line token caching for minified single lines,
	// matching MyGo's editor rendering guard while still advancing scanner state.
	maxLimnLineBytes = 16 << 10 // 16 KiB

	// maxLimnWindowBytes caps how much rope text is copied into a contiguous
	// string per incremental ScanFrom window on very large files.
	maxLimnWindowBytes = 2 << 20 // 2 MiB

	// maxLimnCachedLines bounds the number of lines whose token slices stay
	// resident in memory. Evicted lines are re-scanned on demand from their
	// line-start checkpoint in Tokens.
	maxLimnCachedLines = 4096
	limnKeepRadius     = 1024
)

var emptyLimnTokens = []editor.Token{}

var limnTokenKinds = [limn.KindCount]editor.TokenKind{
	limn.Plain:       editor.TokenText,
	limn.Keyword:     editor.TokenKeyword,
	limn.Type:        editor.TokenType,
	limn.Constant:    editor.TokenConstant,
	limn.Number:      editor.TokenNumber,
	limn.String:      editor.TokenString,
	limn.Escape:      editor.TokenEscape,
	limn.Comment:     editor.TokenComment,
	limn.Func:        editor.TokenFunction,
	limn.Variable:    editor.TokenVariable,
	limn.Property:    editor.TokenProperty,
	limn.Operator:    editor.TokenOperator,
	limn.Punctuation: editor.TokenPunctuation,
	limn.Section:     editor.TokenHeading,
	limn.Inserted:    editor.TokenInserted,
	limn.Deleted:     editor.TokenDeleted,
	limn.Error:       editor.TokenInvalid,
}

func limnKindToEditor(k limn.TokenKind) editor.TokenKind {
	if int(k) < len(limnTokenKinds) {
		return limnTokenKinds[k]
	}
	return editor.TokenText
}

func newLimnTokenizer(reg *limn.Registry, g *limn.Grammar) editor.Tokenizer {
	return editor.HighlighterFunc(func(snap editor.Snapshot, _ func()) editor.Highlighter {
		return newLimnHighlighter(reg, g, snap)
	})
}

type limnLineState struct {
	hasCP bool
	cp    limn.Checkpoint
}

// limnHighlighter implements MyGo's editor.Highlighter synchronously using
// limn's bytecode scanner and line-start Checkpoints for O(changed lines)
// incremental highlighting, including embedded languages (Vue, Astro, Markdown).
type limnHighlighter struct {
	reg         *limn.Registry
	grammar     *limn.Grammar
	text        editor.Snapshot
	restarts    []int
	states      []limnLineState
	lineToks    [][]editor.Token
	cachedLines int // count of lines with len(lineToks[i]) > 0
	frontier    int // lines [0, frontier) have up-to-date tokens and start states
	confirmed   int // lines [0, confirmed) had valid start states before pending edits
	dirty       int // highest line index touched by an edit since last full sync (-1 if none)
}

func newLimnHighlighter(reg *limn.Registry, g *limn.Grammar, snap editor.Snapshot) *limnHighlighter {
	n := snap.LineCount()
	states := make([]limnLineState, max(1, n))
	states[0] = limnLineState{hasCP: true}
	restarts := snap.Restarts()
	for _, r := range restarts {
		if r >= 0 && r < len(states) {
			states[r] = limnLineState{hasCP: true}
		}
	}
	return &limnHighlighter{
		reg:      reg,
		grammar:  g,
		text:     snap,
		restarts: restarts,
		states:   states,
		lineToks: make([][]editor.Token, max(1, n)),
		dirty:    -1,
	}
}

func (h *limnHighlighter) Edit(old, new editor.Snapshot, changes []editor.Change) {
	h.text = new
	h.restarts = new.Restarts()

	if len(changes) == 0 {
		h.frontier = 0
		h.confirmed = 0
		h.dirty = new.LineCount() - 1
		clear(h.lineToks)
		h.cachedLines = 0
		h.resetRestarts()
		return
	}

	for _, c := range changes {
		oldLine, oldEndLine := old.LineOf(c.OldStart), old.LineOf(c.OldEnd)
		newLine, newEndLine := new.LineOf(c.NewStart), new.LineOf(c.NewEnd)
		removed, added := oldEndLine-oldLine, newEndLine-newLine

		if from := newLine + 1; from <= len(h.states) {
			if delEnd := min(len(h.states), from+removed); from < delEnd {
				for j := from; j < delEnd; j++ {
					if len(h.lineToks[j]) > 0 {
						h.cachedLines--
					}
				}
				h.states = slices.Delete(h.states, from, delEnd)
				h.lineToks = slices.Delete(h.lineToks, from, delEnd)
			}
			if added > 0 {
				h.states = slices.Insert(h.states, from, make([]limnLineState, added)...)
				h.lineToks = slices.Insert(h.lineToks, from, make([][]editor.Token, added)...)
			}
		}
		if newLine >= 0 && newLine < len(h.lineToks) {
			if len(h.lineToks[newLine]) > 0 {
				h.cachedLines--
			}
			h.lineToks[newLine] = nil
		}

		h.frontier = min(h.frontier, newLine)
		if oldEndLine < h.confirmed {
			h.confirmed += added - removed
		} else {
			h.confirmed = min(h.confirmed, newLine)
		}
		if h.dirty > oldEndLine {
			h.dirty += added - removed
		}
		h.dirty = max(h.dirty, newEndLine)
	}
	h.resetRestarts()
}

func (h *limnHighlighter) resetRestarts() {
	if len(h.states) > 0 {
		h.states[0] = limnLineState{hasCP: true}
	}
	for _, r := range h.restarts {
		if r >= 0 && r < len(h.states) {
			h.states[r] = limnLineState{hasCP: true}
		}
	}
}

func (h *limnHighlighter) ensureCapacity(n int) {
	if len(h.states) > n {
		for j := n; j < len(h.lineToks); j++ {
			if len(h.lineToks[j]) > 0 {
				h.cachedLines--
			}
		}
		h.states = h.states[:n]
		h.lineToks = h.lineToks[:n]
	} else if len(h.states) < n {
		grow := n - len(h.states)
		h.states = append(h.states, make([]limnLineState, grow)...)
		h.lineToks = append(h.lineToks, make([][]editor.Token, grow)...)
	}
	h.resetRestarts()
}

func (h *limnHighlighter) evictTokensFarFrom(center int) {
	if h.cachedLines <= maxLimnCachedLines {
		return
	}
	lo, hi := center-limnKeepRadius, center+limnKeepRadius
	for j := range h.lineToks {
		if j >= lo && j <= hi {
			continue
		}
		if h.lineToks[j] != nil {
			if len(h.lineToks[j]) > 0 {
				h.cachedLines--
			}
			h.lineToks[j] = nil
		}
	}
}

// segmentBounds returns the hunk segment [segStart, segEnd) containing line.
// For regular documents (no Restarts), this is [0, n).
func (h *limnHighlighter) segmentBounds(line, n int) (segStart, segEnd int) {
	segStart, segEnd = 0, n
	if len(h.restarts) == 0 {
		return segStart, segEnd
	}
	idx, found := slices.BinarySearch(h.restarts, line)
	if found {
		segStart = h.restarts[idx]
		if idx+1 < len(h.restarts) && h.restarts[idx+1] < n {
			segEnd = h.restarts[idx+1]
		}
		return segStart, segEnd
	}
	if idx > 0 {
		segStart = h.restarts[idx-1]
	}
	if idx < len(h.restarts) && h.restarts[idx] < n {
		segEnd = h.restarts[idx]
	}
	return segStart, segEnd
}

func (h *limnHighlighter) Highlight(last int, budget time.Duration) bool {
	n := h.text.LineCount()
	if n <= 0 {
		return true
	}
	h.ensureCapacity(n)
	last = min(max(last, 0), n-1)

	h.frontier = max(0, min(h.frontier, n))
	h.confirmed = max(h.frontier, min(h.confirmed, n))

	if h.frontier > last {
		if h.frontier > h.dirty {
			h.dirty = -1
		}
		return true
	}

	startTime := time.Now()
	for h.frontier <= last {
		segStart, segEnd := h.segmentBounds(h.frontier, n)
		target := min(last, segEnd-1)

		// Backtrack to the closest safe checkpoint at or before frontier in this segment.
		resumeLine := min(h.frontier, segEnd-1)
		for resumeLine > segStart && !h.states[resumeLine].hasCP {
			resumeLine--
		}
		resumeCP := h.states[resumeLine].cp
		if resumeLine == segStart {
			resumeCP = limn.Checkpoint{}
		}

		baseOffset := h.text.LineStart(resumeLine)
		windowEndLine := h.pickWindowEnd(resumeLine, target, segEnd-1, baseOffset)
		sliceEndByte := h.text.LineEnd(windowEndLine)
		if windowEndLine+1 < segEnd {
			// Include the '\n' after windowEndLine so limn can emit the checkpoint
			// at the start of windowEndLine+1 when scanning up to the window edge.
			sliceEndByte = h.text.LineStart(windowEndLine + 1)
		}

		tail := h.text.Slice(baseOffset, sliceEndByte)
		h.scanSegmentWindow(resumeLine, windowEndLine, target, segStart, segEnd, baseOffset, resumeCP, tail, startTime, budget)

		if h.frontier <= last && time.Since(startTime) > budget {
			break
		}
	}

	h.confirmed = max(h.confirmed, h.frontier)
	if h.frontier > h.dirty {
		h.dirty = -1
	}
	return h.frontier > last
}

func (h *limnHighlighter) pickWindowEnd(resumeLine, target, segLast, baseOffset int) int {
	if h.text.LineEnd(segLast)-baseOffset <= maxLimnWindowBytes {
		return segLast
	}
	// Cap slice size on very large files while covering at least target + 64 lines.
	endLine := min(segLast, target+64)
	for endLine < segLast && h.text.LineEnd(endLine)-baseOffset < maxLimnWindowBytes {
		next := min(segLast, endLine+256)
		if h.text.LineEnd(next)-baseOffset > maxLimnWindowBytes {
			break
		}
		endLine = next
	}
	return endLine
}

func (h *limnHighlighter) scanSegmentWindow(
	resumeLine, windowEndLine, target, segStart, segEnd, baseOffset int,
	resumeCP limn.Checkpoint,
	tail string,
	startTime time.Time,
	budget time.Duration,
) {
	curLine := resumeLine
	curLineStart := h.text.LineStart(curLine)
	curLineEnd := h.text.LineEnd(curLine)
	clearedThrough := resumeLine - 1
	lastCPLine := resumeLine
	converged := false
	stoppedEarly := false

	clearUpTo := func(line int) {
		for clearedThrough < line {
			clearedThrough++
			if len(h.lineToks[clearedThrough]) > 0 {
				h.cachedLines--
			}
			h.lineToks[clearedThrough] = emptyLimnTokens
		}
	}
	clearCPBetween := func(fromExclusive, toExclusive int) {
		for l := fromExclusive + 1; l < toExclusive; l++ {
			if l != segStart {
				h.states[l] = limnLineState{}
			}
		}
	}

	cpLineCursor := resumeLine

	limn.ScanFrom(
		tail,
		baseOffset,
		resumeCP,
		h.grammar,
		h.reg,
		func(tok limn.Token) {
			tokStart, tokEnd := int(tok.Start), int(tok.End)
			if tokStart >= tokEnd {
				return
			}
			kind := limnKindToEditor(tok.Kind)
			for tokStart < tokEnd && curLine <= windowEndLine {
				for curLine < windowEndLine && tokStart > curLineEnd {
					curLine++
					curLineStart = h.text.LineStart(curLine)
					curLineEnd = h.text.LineEnd(curLine)
				}
				if tokStart > curLineEnd {
					break
				}
				segS := max(tokStart, curLineStart)
				segE := min(tokEnd, curLineEnd)
				if segS < segE {
					clearUpTo(curLine)
					if curLineEnd-curLineStart <= maxLimnLineBytes {
						relStart := segS - curLineStart
						relEnd := segE - curLineStart
						wasEmpty := len(h.lineToks[curLine]) == 0
						h.lineToks[curLine] = appendLimnToken(h.lineToks[curLine], relStart, relEnd, kind)
						if wasEmpty && len(h.lineToks[curLine]) > 0 {
							h.cachedLines++
						}
					}
				}
				if tokEnd > curLineEnd {
					tokStart = curLineEnd + 1
					if curLine == windowEndLine {
						break
					}
					curLine++
					curLineStart = h.text.LineStart(curLine)
					curLineEnd = h.text.LineEnd(curLine)
				} else {
					break
				}
			}
		},
		func(absOff int, cp limn.Checkpoint) bool {
			// Locate the line whose LineStart equals absOff.
			maxLine := min(windowEndLine+1, segEnd-1)
			for cpLineCursor < maxLine && h.text.LineStart(cpLineCursor) < absOff {
				cpLineCursor++
			}
			if cpLineCursor > maxLine || h.text.LineStart(cpLineCursor) != absOff {
				return true
			}
			if cpLineCursor <= resumeLine {
				return true
			}

			clearUpTo(cpLineCursor - 1)
			clearCPBetween(lastCPLine, cpLineCursor)

			// If we passed the last edited line and the scanner state matches
			// the previously confirmed checkpoint at this line, the rest of the
			// confirmed prefix in this segment is unchanged.
			if cpLineCursor > h.dirty && cpLineCursor < h.confirmed &&
				h.states[cpLineCursor].hasCP && h.states[cpLineCursor].cp == cp {
				converged = true
				h.frontier = min(h.confirmed, segEnd)
				return false
			}

			h.states[cpLineCursor] = limnLineState{hasCP: true, cp: cp}
			lastCPLine = cpLineCursor
			h.frontier = cpLineCursor

			if cpLineCursor > target || (budget > 0 && time.Since(startTime) > budget) {
				stoppedEarly = true
				return false
			}
			return true
		},
	)

	if !converged && !stoppedEarly {
		clearUpTo(windowEndLine)
		clearCPBetween(lastCPLine, windowEndLine+1)
		nextLine := windowEndLine + 1
		if nextLine < segEnd && lastCPLine < nextLine {
			// Reached end of capped window without a checkpoint on nextLine
			// (e.g. inside a multi-line token); ensure next pass backtracks.
			h.states[nextLine] = limnLineState{}
		}
		h.frontier = nextLine
	}
	h.evictTokensFarFrom(target)
}

func (h *limnHighlighter) rescanSingleLine(i int, text string) {
	n := h.text.LineCount()
	segStart, _ := h.segmentBounds(i, n)
	cpLine := i
	for cpLine > segStart && !h.states[cpLine].hasCP {
		cpLine--
	}
	cp := h.states[cpLine].cp
	if cpLine == segStart {
		cp = limn.Checkpoint{}
	}

	toks := emptyLimnTokens
	if cpLine == i {
		limn.ScanFrom(text, 0, cp, h.grammar, h.reg, func(tok limn.Token) {
			s, e := max(0, int(tok.Start)), min(len(text), int(tok.End))
			if s < e {
				toks = appendLimnToken(toks, s, e, limnKindToEditor(tok.Kind))
			}
		}, nil)
	} else {
		baseOffset := h.text.LineStart(cpLine)
		lineStart := h.text.LineStart(i)
		lineEnd := h.text.LineEnd(i)
		span := h.text.Slice(baseOffset, lineEnd)
		limn.ScanFrom(span, baseOffset, cp, h.grammar, h.reg, func(tok limn.Token) {
			s, e := max(int(tok.Start), lineStart), min(int(tok.End), lineEnd)
			if s < e {
				toks = appendLimnToken(toks, s-lineStart, e-lineStart, limnKindToEditor(tok.Kind))
			}
		}, nil)
	}
	h.lineToks[i] = toks
	if len(toks) > 0 {
		h.cachedLines++
		h.evictTokensFarFrom(i)
	}
}

func appendLimnToken(dst []editor.Token, start, end int, kind editor.TokenKind) []editor.Token {
	if end <= start {
		return dst
	}
	prevEnd := 0
	if n := len(dst); n > 0 {
		prevEnd = dst[n-1].End
	}
	if start > prevEnd {
		dst = appendOrMergeToken(dst, start, editor.TokenText)
	}
	if end <= prevEnd {
		return dst
	}
	return appendOrMergeToken(dst, end, kind)
}

func appendOrMergeToken(dst []editor.Token, end int, kind editor.TokenKind) []editor.Token {
	if n := len(dst); n > 0 {
		if end <= dst[n-1].End {
			return dst
		}
		if dst[n-1].Kind == kind {
			dst[n-1].End = end
			return dst
		}
	}
	return append(dst, editor.Token{End: end, Kind: kind})
}

func (h *limnHighlighter) Tokens(i int, text string, dst []editor.Token) ([]editor.Token, bool) {
	if i < 0 || i >= h.text.LineCount() || i >= h.frontier || i >= len(h.lineToks) {
		return dst, false
	}
	if len(text) == 0 {
		return dst, true
	}
	if len(text) > maxLimnLineBytes {
		return append(dst, editor.Token{End: len(text), Kind: editor.TokenText}), true
	}
	if h.lineToks[i] == nil {
		h.rescanSingleLine(i, text)
	}
	cached := h.lineToks[i]
	if len(cached) == 0 {
		return append(dst, editor.Token{End: len(text), Kind: editor.TokenText}), true
	}
	lastEnd := 0
	for _, tok := range cached {
		end := min(tok.End, len(text))
		if end <= lastEnd {
			continue
		}
		dst = append(dst, editor.Token{End: end, Kind: tok.Kind})
		lastEnd = end
		if lastEnd == len(text) {
			break
		}
	}
	if lastEnd < len(text) {
		dst = appendOrMergeToken(dst, len(text), editor.TokenText)
	}
	return dst, true
}
