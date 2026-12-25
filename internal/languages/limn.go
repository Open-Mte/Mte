package languages

import (
	"cmp"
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
	maxLimnWindowBytes = 512 << 10 // 512 KiB

	// limnCheckpointStride stores a line-start checkpoint at least every N lines
	// (plus early-stop frontier lines), keeping checkpoint memory small on very
	// large files while bounding backtrack rescans to fewer than N lines.
	limnCheckpointStride = 64

	// maxLimnCachedLines bounds the number of lines whose token slices stay
	// resident in memory. Evicted lines are re-scanned on demand from their
	// nearest checkpoint in Tokens.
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

func newLazyLimnTokenizer(spec *limnBuiltinSpec) editor.Tokenizer {
	return editor.HighlighterFunc(func(snap editor.Snapshot, _ func()) editor.Highlighter {
		return newLimnHighlighter(spec.registry(), spec.load(), spec.dynamicEmbeds, snap)
	})
}

type limnCP struct {
	line int
	cp   limn.Checkpoint
}

// limnHighlighter implements MyGo's editor.Highlighter synchronously using
// limn's bytecode scanner and sparse line-start Checkpoints for O(changed lines)
// incremental highlighting, including embedded languages (Vue, Astro, Markdown).
type limnHighlighter struct {
	reg         *limn.Registry
	dynKind     dynamicEmbedKind
	grammar     *limn.Grammar
	text        editor.Snapshot
	restarts    []int
	checkpoints []limnCP               // sorted by line; segment starts implicitly use zero Checkpoint
	lineToks    map[int][]editor.Token // bounded sparse cache of tokenized lines
	cachedLines int                    // count of entries in lineToks with len(toks) > 0
	frontier    int                    // lines [0, frontier) have up-to-date tokens and start states
	confirmed   int                    // lines [0, confirmed) had valid start states before pending edits
	dirty       int                    // highest line index touched by an edit since last full sync (-1 if none)
}

func newLimnHighlighter(reg *limn.Registry, g *limn.Grammar, dynKind dynamicEmbedKind, snap editor.Snapshot) *limnHighlighter {
	return &limnHighlighter{
		reg:      reg,
		dynKind:  dynKind,
		grammar:  g,
		text:     snap,
		restarts: snap.Restarts(),
		lineToks: make(map[int][]editor.Token),
		dirty:    -1,
	}
}

func (h *limnHighlighter) registryFor(text string) *limn.Registry {
	if h.dynKind != embedNone {
		return sharedDynamicEmbeds.ensure(h.dynKind, text)
	}
	return h.reg
}

func (h *limnHighlighter) Edit(old, new editor.Snapshot, changes []editor.Change) {
	h.text = new
	h.restarts = new.Restarts()
	newLines := new.LineCount()

	if len(changes) == 0 {
		h.frontier = 0
		h.confirmed = 0
		h.dirty = newLines - 1
		clear(h.lineToks)
		h.cachedLines = 0
		h.checkpoints = h.checkpoints[:0]
		return
	}

	for _, c := range changes {
		oldLine, oldEndLine := old.LineOf(c.OldStart), old.LineOf(c.OldEnd)
		newLine, newEndLine := new.LineOf(c.NewStart), new.LineOf(c.NewEnd)
		removed, added := oldEndLine-oldLine, newEndLine-newLine
		delta := added - removed
		delHi := newLine + removed

		// Update bounded token cache in O(len(lineToks)).
		if delta == 0 {
			for line := newLine; line <= delHi; line++ {
				if toks, ok := h.lineToks[line]; ok {
					if len(toks) > 0 {
						h.cachedLines--
					}
					delete(h.lineToks, line)
				}
			}
		} else if len(h.lineToks) > 0 {
			next := make(map[int][]editor.Token, len(h.lineToks))
			cached := 0
			for line, toks := range h.lineToks {
				if line >= newLine && line <= delHi {
					continue
				}
				if line > delHi {
					line += delta
				}
				next[line] = toks
				if len(toks) > 0 {
					cached++
				}
			}
			h.lineToks = next
			h.cachedLines = cached
		}

		// Update sparse checkpoints: line newLine's start state is still valid,
		// lines in (newLine, delHi] were deleted, and lines > delHi shift by delta.
		if len(h.checkpoints) > 0 {
			write := 0
			for _, cp := range h.checkpoints {
				if cp.line <= newLine {
					h.checkpoints[write] = cp
					write++
					continue
				}
				if cp.line <= delHi {
					continue
				}
				cp.line += delta
				h.checkpoints[write] = cp
				write++
			}
			h.checkpoints = h.checkpoints[:write]
		}

		h.frontier = min(h.frontier, newLine)
		if oldEndLine < h.confirmed {
			h.confirmed += delta
		} else {
			h.confirmed = min(h.confirmed, newLine)
		}
		if h.dirty > oldEndLine {
			h.dirty += delta
		}
		h.dirty = max(h.dirty, newEndLine)
	}

	h.clampToLines(newLines)
}

func (h *limnHighlighter) clampToLines(n int) {
	if n <= 0 {
		h.frontier = 0
		h.confirmed = 0
		h.dirty = -1
		clear(h.lineToks)
		h.cachedLines = 0
		h.checkpoints = h.checkpoints[:0]
		return
	}
	for len(h.checkpoints) > 0 && h.checkpoints[len(h.checkpoints)-1].line >= n {
		h.checkpoints = h.checkpoints[:len(h.checkpoints)-1]
	}
	for line, toks := range h.lineToks {
		if line >= n {
			if len(toks) > 0 {
				h.cachedLines--
			}
			delete(h.lineToks, line)
		}
	}
	h.frontier = max(0, min(h.frontier, n))
	h.confirmed = max(h.frontier, min(h.confirmed, n))
	if h.dirty >= n {
		h.dirty = n - 1
	}
}

func (h *limnHighlighter) checkpointIndex(line int) (int, bool) {
	return slices.BinarySearchFunc(h.checkpoints, line, func(c limnCP, target int) int {
		return cmp.Compare(c.line, target)
	})
}

func (h *limnHighlighter) checkpointAtOrBefore(line, segStart int) (int, limn.Checkpoint) {
	if line <= segStart || len(h.checkpoints) == 0 {
		return segStart, limn.Checkpoint{}
	}
	idx, found := h.checkpointIndex(line)
	if !found {
		idx--
	}
	if idx >= 0 && h.checkpoints[idx].line > segStart {
		return h.checkpoints[idx].line, h.checkpoints[idx].cp
	}
	return segStart, limn.Checkpoint{}
}

func (h *limnHighlighter) checkpointAt(line, segStart int) (limn.Checkpoint, bool) {
	if line == segStart {
		return limn.Checkpoint{}, true
	}
	if len(h.checkpoints) == 0 {
		return limn.Checkpoint{}, false
	}
	idx, found := h.checkpointIndex(line)
	if !found {
		return limn.Checkpoint{}, false
	}
	return h.checkpoints[idx].cp, true
}

func (h *limnHighlighter) setCheckpoint(line, segStart int, cp limn.Checkpoint) {
	if line <= segStart {
		return
	}
	n := len(h.checkpoints)
	if n == 0 || h.checkpoints[n-1].line < line {
		h.checkpoints = append(h.checkpoints, limnCP{line: line, cp: cp})
		return
	}
	if h.checkpoints[n-1].line == line {
		h.checkpoints[n-1].cp = cp
		return
	}
	idx, found := h.checkpointIndex(line)
	if found {
		h.checkpoints[idx].cp = cp
		return
	}
	h.checkpoints = slices.Insert(h.checkpoints, idx, limnCP{line: line, cp: cp})
}

func (h *limnHighlighter) clearCheckpointsRange(fromExclusive, toExclusive int) {
	if toExclusive <= fromExclusive+1 || len(h.checkpoints) == 0 {
		return
	}
	if h.checkpoints[len(h.checkpoints)-1].line <= fromExclusive {
		return
	}
	if h.checkpoints[0].line >= toExclusive {
		return
	}
	start, _ := h.checkpointIndex(fromExclusive + 1)
	if start >= len(h.checkpoints) || h.checkpoints[start].line >= toExclusive {
		return
	}
	end, _ := h.checkpointIndex(toExclusive)
	h.checkpoints = slices.Delete(h.checkpoints, start, end)
}

func (h *limnHighlighter) setLineTokens(line int, toks []editor.Token) {
	if old, ok := h.lineToks[line]; ok && len(old) > 0 {
		h.cachedLines--
	}
	h.lineToks[line] = toks
	if len(toks) > 0 {
		h.cachedLines++
	}
}

func (h *limnHighlighter) deleteLineTokens(line int) {
	if old, ok := h.lineToks[line]; ok {
		if len(old) > 0 {
			h.cachedLines--
		}
		delete(h.lineToks, line)
	}
}

func (h *limnHighlighter) evictTokensFarFrom(center int) {
	if len(h.lineToks) <= maxLimnCachedLines {
		return
	}
	lo, hi := center-limnKeepRadius, center+limnKeepRadius
	for j, toks := range h.lineToks {
		if j >= lo && j <= hi {
			continue
		}
		if len(toks) > 0 {
			h.cachedLines--
		}
		delete(h.lineToks, j)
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
	h.clampToLines(n)
	last = min(max(last, 0), n-1)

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
		frontierLine := min(h.frontier, segEnd-1)
		resumeLine, resumeCP := h.checkpointAtOrBefore(frontierLine, segStart)

		baseOffset := h.text.LineStart(resumeLine)
		windowEndLine := h.pickWindowEnd(resumeLine, frontierLine, target, segEnd-1, baseOffset)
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

func (h *limnHighlighter) pickWindowEnd(resumeLine, frontierLine, target, segLast, baseOffset int) int {
	wantLine := min(segLast, max(target+64, frontierLine))
	capBytes := maxLimnWindowBytes
	minEnd := resumeLine
	if resumeLine < frontierLine {
		// Backtracked past a multi-line token that crossed a previous window edge.
		// Guarantee forward progress past frontierLine and grow the span smoothly.
		minEnd = min(segLast, frontierLine)
		already := h.text.LineEnd(minEnd) - baseOffset
		capBytes = max(capBytes, already*2)
	}
	if h.text.LineEnd(wantLine)-baseOffset <= capBytes {
		return wantLine
	}
	// Binary search for the furthest line within capBytes so jumping to the
	// end of a huge file never copies the whole tail into a contiguous string.
	lo, hi := minEnd, wantLine
	for lo < hi {
		mid := lo + (hi-lo+1)/2
		if h.text.LineEnd(mid)-baseOffset <= capBytes {
			lo = mid
		} else {
			hi = mid - 1
		}
	}
	return lo
}

func (h *limnHighlighter) scanSegmentWindow(
	resumeLine, windowEndLine, target, segStart, segEnd, baseOffset int,
	resumeCP limn.Checkpoint,
	tail string,
	startTime time.Time,
	budget time.Duration,
) {
	keepLo, keepHi := target-limnKeepRadius, target+limnKeepRadius
	curLine := resumeLine
	curLineStart := h.text.LineStart(curLine)
	curLineEnd := h.text.LineEnd(curLine)
	clearedThrough := resumeLine - 1
	lastStoredCPLine := resumeLine
	lastAnyCPLine := resumeLine
	converged := false
	stoppedEarly := false

	clearUpTo := func(line int) {
		for clearedThrough < line {
			clearedThrough++
			if clearedThrough >= keepLo && clearedThrough <= keepHi {
				h.setLineTokens(clearedThrough, emptyLimnTokens)
			} else {
				h.deleteLineTokens(clearedThrough)
			}
		}
	}

	cpLineCursor := resumeLine

	limn.ScanFrom(
		tail,
		baseOffset,
		resumeCP,
		h.grammar,
		h.registryFor(tail),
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
					if curLine >= keepLo && curLine <= keepHi && curLineEnd-curLineStart <= maxLimnLineBytes {
						relStart := segS - curLineStart
						relEnd := segE - curLineStart
						prev := h.lineToks[curLine]
						wasEmpty := len(prev) == 0
						updated := appendLimnToken(prev, relStart, relEnd, kind)
						h.lineToks[curLine] = updated
						if wasEmpty && len(updated) > 0 {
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
			lastAnyCPLine = cpLineCursor

			// If we passed the last edited line and the scanner state matches
			// a previously confirmed checkpoint at this line, the rest of the
			// confirmed prefix in this segment is unchanged.
			if cpLineCursor > h.dirty && cpLineCursor < h.confirmed {
				if prevCP, ok := h.checkpointAt(cpLineCursor, segStart); ok && prevCP == cp {
					h.clearCheckpointsRange(lastStoredCPLine, cpLineCursor)
					converged = true
					h.frontier = min(h.confirmed, segEnd)
					return false
				}
			}

			stop := cpLineCursor > target || (budget > 0 && time.Since(startTime) > budget)
			if stop || cpLineCursor-lastStoredCPLine >= limnCheckpointStride || cpLineCursor == windowEndLine+1 {
				h.clearCheckpointsRange(lastStoredCPLine, cpLineCursor)
				h.setCheckpoint(cpLineCursor, segStart, cp)
				lastStoredCPLine = cpLineCursor
			}
			h.frontier = cpLineCursor

			if stop {
				stoppedEarly = true
				return false
			}
			return true
		},
	)

	if !converged && !stoppedEarly {
		clearUpTo(windowEndLine)
		nextLine := windowEndLine + 1
		h.clearCheckpointsRange(lastStoredCPLine, min(nextLine+1, segEnd))
		if nextLine < segEnd && lastAnyCPLine < nextLine {
			// Reached end of capped window without a checkpoint on nextLine
			// (e.g. inside a multi-line token); ensure next pass backtracks.
			h.clearCheckpointsRange(lastStoredCPLine, nextLine+1)
		}
		h.frontier = nextLine
	}
	h.evictTokensFarFrom(target)
}

func (h *limnHighlighter) rescanSingleLine(i int, text string) {
	n := h.text.LineCount()
	segStart, segEnd := h.segmentBounds(i, n)
	cpLine, cp := h.checkpointAtOrBefore(i, segStart)

	if cpLine == i {
		toks := emptyLimnTokens
		limn.ScanFrom(text, 0, cp, h.grammar, h.registryFor(text), func(tok limn.Token) {
			s, e := max(0, int(tok.Start)), min(len(text), int(tok.End))
			if s < e {
				toks = appendLimnToken(toks, s, e, limnKindToEditor(tok.Kind))
			}
		}, nil)
		h.setLineTokens(i, toks)
		h.evictTokensFarFrom(i)
		return
	}

	// Rescan and cache the small stride block containing i so neighboring
	// visible lines in an evicted region hit cache in O(1).
	blockEnd := min(segEnd-1, min(h.frontier-1, max(i, cpLine+limnCheckpointStride-1)))
	baseOffset := h.text.LineStart(cpLine)
	for blockEnd > i && h.text.LineEnd(blockEnd)-baseOffset > maxLimnWindowBytes {
		blockEnd = i + (blockEnd-i)/2
	}
	spanEnd := h.text.LineEnd(blockEnd)
	span := h.text.Slice(baseOffset, spanEnd)

	curLine := cpLine
	curLineStart := h.text.LineStart(curLine)
	curLineEnd := h.text.LineEnd(curLine)
	clearedThrough := cpLine - 1
	clearUpTo := func(line int) {
		for clearedThrough < line {
			clearedThrough++
			h.setLineTokens(clearedThrough, emptyLimnTokens)
		}
	}

	limn.ScanFrom(span, baseOffset, cp, h.grammar, h.registryFor(span), func(tok limn.Token) {
		tokStart, tokEnd := int(tok.Start), int(tok.End)
		if tokStart >= tokEnd {
			return
		}
		kind := limnKindToEditor(tok.Kind)
		for tokStart < tokEnd && curLine <= blockEnd {
			for curLine < blockEnd && tokStart > curLineEnd {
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
					prev := h.lineToks[curLine]
					wasEmpty := len(prev) == 0
					updated := appendLimnToken(prev, segS-curLineStart, segE-curLineStart, kind)
					h.lineToks[curLine] = updated
					if wasEmpty && len(updated) > 0 {
						h.cachedLines++
					}
				}
			}
			if tokEnd > curLineEnd {
				tokStart = curLineEnd + 1
				if curLine == blockEnd {
					break
				}
				curLine++
				curLineStart = h.text.LineStart(curLine)
				curLineEnd = h.text.LineEnd(curLine)
			} else {
				break
			}
		}
	}, nil)
	clearUpTo(blockEnd)
	h.evictTokensFarFrom(i)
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
	if i < 0 || i >= h.text.LineCount() || i >= h.frontier {
		return dst, false
	}
	if len(text) == 0 {
		return dst, true
	}
	if len(text) > maxLimnLineBytes {
		return append(dst, editor.Token{End: len(text), Kind: editor.TokenText}), true
	}
	cached, ok := h.lineToks[i]
	if !ok {
		h.rescanSingleLine(i, text)
		cached = h.lineToks[i]
	}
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
