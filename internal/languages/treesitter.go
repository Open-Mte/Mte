package languages

import (
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo/ui/editor"
	"github.com/odvcencio/gotreesitter"
	"github.com/odvcencio/gotreesitter/grammars"
)

const (
	// Files larger than these thresholds automatically fall back to the fast
	// line-by-line lexer (or plain text) to keep memory and latency bounded.
	maxTreeSitterBytes = 1 << 20 // 1 MiB
	maxTreeSitterLines = 25000

	// Per-parse safety timeout for Tree-sitter incremental highlighting.
	tsHighlightTimeoutMicros = 350_000 // 350ms
)

type tsHighlighterSpec struct {
	entry       grammars.LangEntry
	customQuery string
	fallback    editor.Tokenizer
}

func newTreeSitterTokenizer(spec tsHighlighterSpec) editor.Tokenizer {
	return editor.HighlighterFunc(func(snap editor.Snapshot, invalidate func()) editor.Highlighter {
		return newTSHighlighter(spec, snap, invalidate)
	})
}

type tsTreeHolder struct {
	mu   sync.Mutex
	tree *gotreesitter.Tree
}

func (h *tsTreeHolder) swap(next *gotreesitter.Tree) {
	h.mu.Lock()
	old := h.tree
	h.tree = next
	h.mu.Unlock()
	if old != nil && old != next {
		old.Release()
	}
}

func (h *tsTreeHolder) release() {
	h.swap(nil)
}

type tsHighlighter struct {
	spec       tsHighlighterSpec
	invalidate func()
	holder     *tsTreeHolder

	mu             sync.Mutex
	latest         editor.Snapshot
	pendingEdits   []gotreesitter.InputEdit
	editsReset     bool
	parsedVer      uint64
	hasParsed      bool
	parsedSnap     editor.Snapshot
	lineTokens     [][]editor.Token
	running        bool
	fallbackMode   bool
	fallbackFailed bool

	// Main-thread only fallback highlighter (for huge files or initial guess).
	fallbackH editor.Highlighter
}

func newTSHighlighter(spec tsHighlighterSpec, snap editor.Snapshot, invalidate func()) *tsHighlighter {
	holder := &tsTreeHolder{}
	h := &tsHighlighter{
		spec:       spec,
		invalidate: invalidate,
		holder:     holder,
		latest:     snap,
	}
	if spec.fallback != nil {
		h.fallbackH = editor.NewTokenHighlighter(spec.fallback, snap)
	}
	runtime.AddCleanup(h, func(th *tsTreeHolder) {
		th.release()
	}, holder)
	return h
}

func (h *tsHighlighter) Edit(old, new editor.Snapshot, changes []editor.Change) {
	if h.fallbackH != nil {
		h.fallbackH.Edit(old, new, changes)
	}
	edits := buildInputEdits(old, new, changes)
	h.mu.Lock()
	h.latest = new
	if len(edits) == 0 && len(changes) > 0 {
		h.editsReset = true
		h.pendingEdits = nil
	} else if !h.editsReset {
		h.pendingEdits = append(h.pendingEdits, edits...)
	}
	// If the buffer shrank back below the threshold, allow Tree-sitter again
	// unless compilation itself failed permanently.
	if h.fallbackMode && !h.fallbackFailed && !exceedsTreeSitterLimit(new) {
		h.fallbackMode = false
		h.editsReset = true
		h.pendingEdits = nil
	}
	h.mu.Unlock()
}

func (h *tsHighlighter) Highlight(last int, budget time.Duration) bool {
	h.mu.Lock()
	snap := h.latest
	if h.fallbackFailed || exceedsTreeSitterLimit(snap) {
		h.fallbackMode = true
		h.mu.Unlock()
		if h.fallbackH != nil {
			return h.fallbackH.Highlight(last, budget)
		}
		return true
	}
	if h.hasParsed && h.parsedVer == snap.Version() {
		h.mu.Unlock()
		return true
	}
	if !h.running {
		h.running = true
		go h.runWorker()
	}
	hasParsed := h.hasParsed
	h.mu.Unlock()

	// While waiting for the initial Tree-sitter parse, advance the fast line
	// lexer guess so the first frame paints highlighted tokens instead of plain.
	if !hasParsed && h.fallbackH != nil {
		h.fallbackH.Highlight(last, budget)
	}
	return false
}

func (h *tsHighlighter) Tokens(i int, text string, dst []editor.Token) ([]editor.Token, bool) {
	h.mu.Lock()
	fallbackMode := h.fallbackMode
	hasParsed := h.hasParsed
	exact := hasParsed && h.parsedVer == h.latest.Version()
	var cached []editor.Token
	if hasParsed && i >= 0 && i < len(h.lineTokens) {
		cached = h.lineTokens[i]
	}
	h.mu.Unlock()

	if fallbackMode {
		if h.fallbackH != nil {
			return h.fallbackH.Tokens(i, text, dst)
		}
		return appendPlainToken(dst, len(text)), true
	}
	if exact {
		return copyTokensForLine(dst, cached, len(text)), true
	}
	// Prefer a previous cached line when its length still matches; otherwise
	// fall back to the line lexer guess so editing stays responsive and styled.
	if hasParsed && lineTokensFit(cached, len(text)) {
		return copyTokensForLine(dst, cached, len(text)), false
	}
	if h.fallbackH != nil {
		toks, _ := h.fallbackH.Tokens(i, text, dst)
		return toks, false
	}
	if hasParsed && len(cached) > 0 {
		return copyTokensForLine(dst, cached, len(text)), false
	}
	return appendPlainToken(dst, len(text)), false
}

func (h *tsHighlighter) runWorker() {
	var (
		hl    *gotreesitter.Highlighter
		hlErr error
		init  bool
	)
	for {
		h.mu.Lock()
		snap := h.latest
		if h.fallbackFailed || exceedsTreeSitterLimit(snap) {
			h.fallbackMode = true
			h.running = false
			h.mu.Unlock()
			h.holder.release()
			h.notify()
			return
		}
		if h.hasParsed && h.parsedVer == snap.Version() {
			h.running = false
			h.mu.Unlock()
			return
		}
		edits := h.pendingEdits
		reset := h.editsReset
		h.pendingEdits = nil
		h.editsReset = false
		h.mu.Unlock()

		if !init {
			hl, hlErr = h.buildHighlighter()
			init = true
		}
		if hlErr != nil || hl == nil {
			h.mu.Lock()
			h.fallbackFailed = true
			h.fallbackMode = true
			h.running = false
			h.mu.Unlock()
			h.holder.release()
			h.notify()
			return
		}

		ranges, nextTree, err := h.highlightSnapshot(hl, snap, edits, reset)
		if err != nil {
			h.holder.release()
			h.mu.Lock()
			h.fallbackMode = true
			h.running = false
			h.mu.Unlock()
			h.notify()
			return
		}

		lines := splitRangesByLine(snap, ranges)
		h.holder.swap(nextTree)

		h.mu.Lock()
		h.parsedSnap = snap
		h.parsedVer = snap.Version()
		h.lineTokens = lines
		h.hasParsed = true
		done := h.parsedVer == h.latest.Version()
		if done {
			h.running = false
		}
		h.mu.Unlock()

		h.notify()
		if done {
			return
		}
	}
}

func (h *tsHighlighter) buildHighlighter() (hl *gotreesitter.Highlighter, err error) {
	defer func() {
		if r := recover(); r != nil {
			hl = nil
			err = errTreeSitterPanic
		}
	}()
	opts := []gotreesitter.HighlighterOption{
		gotreesitter.WithHighlighterTimeoutMicros(tsHighlightTimeoutMicros),
	}
	if strings.TrimSpace(h.spec.customQuery) != "" {
		if h.spec.entry.Language == nil {
			return nil, errMissingGrammar
		}
		lang := h.spec.entry.Language()
		if lang == nil {
			return nil, errMissingGrammar
		}
		if factory := h.spec.entry.TokenSourceFactory; factory != nil {
			opts = append([]gotreesitter.HighlighterOption{
				gotreesitter.WithTokenSourceFactory(func(src []byte) gotreesitter.TokenSource {
					return factory(src, lang)
				}),
			}, opts...)
		}
		return gotreesitter.NewHighlighter(lang, h.spec.customQuery, opts...)
	}
	return h.spec.entry.NewHighlighter(opts...)
}

func (h *tsHighlighter) highlightSnapshot(
	hl *gotreesitter.Highlighter,
	snap editor.Snapshot,
	edits []gotreesitter.InputEdit,
	reset bool,
) (ranges []gotreesitter.HighlightRange, nextTree *gotreesitter.Tree, err error) {
	defer func() {
		if r := recover(); r != nil {
			ranges = nil
			nextTree = nil
			err = errTreeSitterPanic
		}
	}()
	src := []byte(snap.String())
	if len(src) == 0 {
		return nil, nil, nil
	}

	h.holder.mu.Lock()
	oldTree := h.holder.tree
	h.holder.mu.Unlock()

	if oldTree != nil && !reset && len(edits) > 0 {
		for _, e := range edits {
			oldTree.Edit(e)
		}
		return hl.HighlightIncrementalStrict(src, oldTree)
	}
	return hl.HighlightIncrementalStrict(src, nil)
}

func (h *tsHighlighter) notify() {
	if h.invalidate != nil {
		h.invalidate()
	}
}

func exceedsTreeSitterLimit(snap editor.Snapshot) bool {
	return snap.Len() > maxTreeSitterBytes || snap.LineCount() > maxTreeSitterLines
}

func buildInputEdits(old, new editor.Snapshot, changes []editor.Change) []gotreesitter.InputEdit {
	if len(changes) == 0 {
		return nil
	}
	out := make([]gotreesitter.InputEdit, 0, len(changes))
	for _, c := range changes {
		if c.OldStart < 0 || c.OldEnd < c.OldStart || c.NewStart < 0 || c.NewEnd < c.NewStart {
			return nil
		}
		out = append(out, gotreesitter.InputEdit{
			StartByte:   uint32(c.OldStart),
			OldEndByte:  uint32(c.OldEnd),
			NewEndByte:  uint32(c.NewEnd),
			StartPoint:  snapshotPoint(old, c.OldStart),
			OldEndPoint: snapshotPoint(old, c.OldEnd),
			NewEndPoint: snapshotPoint(new, c.NewEnd),
		})
	}
	return out
}

func snapshotPoint(snap editor.Snapshot, offset int) gotreesitter.Point {
	if offset < 0 {
		offset = 0
	}
	if n := snap.Len(); offset > n {
		offset = n
	}
	line := snap.LineOf(offset)
	col := offset - snap.LineStart(line)
	if col < 0 {
		col = 0
	}
	return gotreesitter.Point{
		Row:    uint32(line),
		Column: uint32(col),
	}
}

// splitRangesByLine converts document-wide byte ranges into per-line editor
// tokens. Overlapping or unsorted ranges are clamped and normalized safely.
func splitRangesByLine(snap editor.Snapshot, ranges []gotreesitter.HighlightRange) [][]editor.Token {
	lineCount := snap.LineCount()
	if lineCount <= 0 {
		return nil
	}
	lines := make([][]editor.Token, lineCount)
	if len(ranges) == 0 {
		return lines
	}

	line := 0
	lineStart := snap.LineStart(0)
	lineEnd := snap.LineEnd(0)

	advanceTo := func(offset int) {
		for line+1 < lineCount && offset >= snap.LineStart(line+1) {
			line++
		}
		lineStart = snap.LineStart(line)
		lineEnd = snap.LineEnd(line)
	}

	for _, r := range ranges {
		start := int(r.StartByte)
		end := int(r.EndByte)
		if end <= start {
			continue
		}
		kind := captureToTokenKind(r.Capture)
		if kind == editor.TokenText {
			continue
		}
		if start < lineStart {
			line = snap.LineOf(start)
			lineStart = snap.LineStart(line)
			lineEnd = snap.LineEnd(line)
		} else if start > lineEnd {
			advanceTo(start)
		}

		cur := start
		for cur < end && line < lineCount {
			if cur >= lineEnd {
				if line+1 >= lineCount {
					break
				}
				line++
				lineStart = snap.LineStart(line)
				lineEnd = snap.LineEnd(line)
				if cur < lineStart {
					cur = lineStart
				}
				continue
			}
			segStart := max(cur, lineStart) - lineStart
			segEnd := min(end, lineEnd) - lineStart
			if segEnd > segStart {
				lines[line] = appendLineRange(lines[line], segStart, segEnd, kind)
			}
			cur = min(end, lineEnd)
			if cur >= end || line+1 >= lineCount {
				break
			}
			line++
			lineStart = snap.LineStart(line)
			lineEnd = snap.LineEnd(line)
			if cur < lineStart {
				cur = lineStart
			}
		}
	}

	for i := range lines {
		lineLen := snap.LineEnd(i) - snap.LineStart(i)
		if len(lines[i]) > 0 {
			last := lines[i][len(lines[i])-1].End
			if last < lineLen {
				lines[i] = appendMergedToken(lines[i], lineLen, editor.TokenText)
			}
		}
	}
	return lines
}

func appendLineRange(toks []editor.Token, start, end int, kind editor.TokenKind) []editor.Token {
	prev := 0
	if n := len(toks); n > 0 {
		prev = toks[n-1].End
	}
	if end <= prev {
		return toks
	}
	if start < prev {
		start = prev
	}
	if start > prev {
		toks = appendMergedToken(toks, start, editor.TokenText)
	}
	return appendMergedToken(toks, end, kind)
}

func appendMergedToken(toks []editor.Token, end int, kind editor.TokenKind) []editor.Token {
	if n := len(toks); n > 0 {
		if toks[n-1].End >= end {
			return toks
		}
		if toks[n-1].Kind == kind {
			toks[n-1].End = end
			return toks
		}
	}
	return append(toks, editor.Token{End: end, Kind: kind})
}

func appendPlainToken(dst []editor.Token, n int) []editor.Token {
	if n > 0 {
		dst = append(dst, editor.Token{End: n, Kind: editor.TokenText})
	}
	return dst
}

func lineTokensFit(cached []editor.Token, lineLen int) bool {
	if lineLen == 0 {
		return len(cached) == 0
	}
	if len(cached) == 0 {
		return false
	}
	return cached[len(cached)-1].End == lineLen
}

func copyTokensForLine(dst, cached []editor.Token, lineLen int) []editor.Token {
	if lineLen == 0 {
		return dst
	}
	if len(cached) == 0 {
		return appendPlainToken(dst, lineLen)
	}
	prev := 0
	for _, t := range cached {
		if t.End <= prev {
			continue
		}
		end := min(t.End, lineLen)
		if end > prev {
			dst = appendMergedToken(dst, end, t.Kind)
			prev = end
		}
		if prev >= lineLen {
			break
		}
	}
	if prev < lineLen {
		dst = appendMergedToken(dst, lineLen, editor.TokenText)
	}
	return dst
}
