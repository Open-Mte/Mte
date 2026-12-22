package app

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf16"
	"unicode/utf8"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"

	"mte/internal/languages"
	"mte/internal/loc"
	"mte/internal/lsp"
	"mte/internal/pathutil"
)

const (
	lspPeekMaxFileBytes       = 2 << 20  // 2 MiB per previewed file
	lspPeekPreloadMaxFiles    = 16       // max files eagerly prepared per peek
	lspPeekPreloadMaxTotal    = 8 << 20  // 8 MiB combined eager preload
	lspPeekCacheMaxEntries    = 32       // cross-peek LRU buffer cache entries
	lspPeekCacheMaxBytes      = 16 << 20 // 16 MiB total cross-peek cache budget
	lspPeekBlockHeight        = 280
	lspPeekSnippetMaxBytes    = 120
	lspPeekDefaultSplitRatio  = 64
	lspPeekAutoExpandMaxFiles = 20
)

var (
	lspPeekHeaderBG   = themed("#eef5fc", "#1c2838")
	lspPeekLineBG     = themed("#edf5ff", "#243144")
	lspPeekMatchBG    = themed("#ffe39b", "#6b4f1d")
	lspPeekBadgeBG    = themed("#d9d9d9", "#454545")
	lspPeekSelectRing = themed("#005fb8", "#007fd4")
)

type lspPeekKind int

const (
	lspPeekDefinitions lspPeekKind = iota
	lspPeekTypeDefinitions
	lspPeekReferences
)

type lspPeekLocation struct {
	path       string
	line       int // 1-based
	col        int // 1-based UTF-8 column (for editor.Pos / openFileAt)
	rawRange   lsp.Range
	encoding   lsp.PositionEncoding
	startOff   int // precomputed byte offset in target buffer
	endOff     int // precomputed byte end offset in target buffer
	hasOffsets bool
	snippet    string
	matchStart int // byte start inside snippet
	matchEnd   int // byte end inside snippet
}

type lspPeekNode struct {
	path  string
	index int // -1 for file group header, >= 0 index into locations
}

type lspPeekBlockKey struct {
	id int
}

// lspPeekBufferCache keeps recently previewed disk buffers (with warmed
// incremental line-lexer state) across peeks, matching VS Code's TextModel
// reuse so switching and re-opening peek views is instantaneous.
type lspPeekBufferCache struct {
	mu      sync.Mutex
	entries map[string]*lspPeekCacheEntry
	order   []string // oldest first, newest last
	bytes   int64
	langs   map[*editor.Language]*editor.Language
}

type lspPeekCacheEntry struct {
	key     string
	modTime time.Time
	size    int64
	buf     *editor.Buffer
}

func newLSPPeekBufferCache() *lspPeekBufferCache {
	return &lspPeekBufferCache{
		entries: make(map[string]*lspPeekCacheEntry),
		langs:   make(map[*editor.Language]*editor.Language),
	}
}

func (c *lspPeekBufferCache) get(key string, modTime time.Time, size int64) (*editor.Buffer, bool) {
	if c == nil {
		return nil, false
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	ent, ok := c.entries[key]
	if !ok || !ent.modTime.Equal(modTime) || ent.size != size {
		return nil, false
	}
	c.touchLocked(key)
	return ent.buf, true
}

func (c *lspPeekBufferCache) put(key string, modTime time.Time, size int64, buf *editor.Buffer) {
	if c == nil || buf == nil {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if prev, ok := c.entries[key]; ok {
		c.bytes -= prev.size
		prev.modTime = modTime
		prev.size = size
		prev.buf = buf
		c.bytes += size
		c.touchLocked(key)
	} else {
		c.entries[key] = &lspPeekCacheEntry{
			key:     key,
			modTime: modTime,
			size:    size,
			buf:     buf,
		}
		c.order = append(c.order, key)
		c.bytes += size
	}
	for (len(c.entries) > lspPeekCacheMaxEntries || c.bytes > lspPeekCacheMaxBytes) && len(c.order) > 1 {
		evict := c.order[0]
		c.order = c.order[1:]
		if ent, ok := c.entries[evict]; ok {
			c.bytes -= ent.size
			delete(c.entries, evict)
		}
	}
}

func (c *lspPeekBufferCache) touchLocked(key string) {
	for i, k := range c.order {
		if k == key {
			if i == len(c.order)-1 {
				return
			}
			copy(c.order[i:], c.order[i+1:])
			c.order[len(c.order)-1] = key
			return
		}
	}
	c.order = append(c.order, key)
}

// fastLanguage returns a lightweight line-lexer Language derived from base so
// inline peek previews highlight incrementally per viewport instead of running
// a full-file Tree-sitter AST parse on large declaration files like lib.es5.d.ts.
func (c *lspPeekBufferCache) fastLanguage(reg *languages.Registry, path, text string) *editor.Language {
	if reg == nil {
		return editor.LanguageForText(path, text)
	}
	base := reg.ForText(path, text)
	if base == nil {
		return nil
	}
	if _, isHL := base.Tokenizer.(editor.HighlighterFunc); !isHL {
		return base
	}
	if c != nil {
		c.mu.Lock()
		if cached, ok := c.langs[base]; ok {
			c.mu.Unlock()
			return cached
		}
		c.mu.Unlock()
	}
	tok := reg.LineTokenizer(base)
	var fast *editor.Language
	if tok != nil {
		cp := *base
		cp.Tokenizer = tok
		fast = &cp
	} else {
		fast = base
	}
	if c != nil {
		c.mu.Lock()
		c.langs[base] = fast
		c.mu.Unlock()
	}
	return fast
}

func makePeekBuffer(path, text string, reg *languages.Registry, cache *lspPeekBufferCache) *editor.Buffer {
	buf := editor.NewBuffer(text)
	if lang := cache.fastLanguage(reg, path, text); lang != nil {
		buf.SetLanguage(lang)
	}
	return buf
}

type lspPeek struct {
	id        int
	a         *app
	doc       *document
	line      int // 0-based anchor line in host document
	kind      lspPeekKind
	locations []lspPeekLocation
	fileNodes []lspPeekNode
	groups    map[string][]lspPeekNode

	selected     *ui.Signal[lspPeekNode]
	activeIndex  *ui.Signal[int]
	expanded     *ui.Set[lspPeekNode]
	splitRatio   *ui.Signal[float32]
	preview      *editor.State // single persistent mounted preview editor
	previewPath  string        // currently displayed path in preview editor
	previewReady *ui.Signal[bool]
	previewError *ui.Signal[string]
	tree         *ui.TreeElement[lspPeekNode, lspPeekNode]

	buffers      map[string]*editor.Buffer
	loadSeq      int
	closed       bool
	hoverPeek    bool
	hoverPreview bool
	hoverTree    bool
}

var lspPeekSeq int

// openFileSnapshots captures immutable rope snapshots of currently open text
// documents on the UI thread so background goroutines can read live unsaved
// buffer contents without touching UI state.
func (a *app) openFileSnapshots() map[string]editor.Snapshot {
	out := make(map[string]editor.Snapshot)
	for _, d := range a.tabs.Peek() {
		if d == nil || d.diff != nil || d.edit == nil || d.path == "" {
			continue
		}
		key := pathutil.Spelling(d.path)
		if _, exists := out[key]; !exists {
			out[key] = d.edit.Buffer.Snapshot()
		}
	}
	return out
}

// buildLSPPeekLocations resolves raw LSP locations into deduplicated peek
// entries with precomputed byte offsets and snippets, and eagerly builds or
// reuses cached preview Buffers off the UI thread.
func buildLSPPeekLocations(
	locs []lsp.Location,
	encoding lsp.PositionEncoding,
	openSnaps map[string]editor.Snapshot,
	reg *languages.Registry,
	cache *lspPeekBufferCache,
) ([]lspPeekLocation, map[string]*editor.Buffer) {
	type dedupKey struct {
		path string
		line int
		char int
	}
	seen := make(map[dedupKey]bool, len(locs))
	fileSnaps := make(map[string]editor.Snapshot)
	preloaded := make(map[string]*editor.Buffer)
	preloadedBytes := 0

	loadSnap := func(path string) (editor.Snapshot, bool) {
		key := pathutil.Spelling(path)
		if snap, ok := fileSnaps[key]; ok {
			return snap, true
		}
		if snap, ok := openSnaps[key]; ok {
			fileSnaps[key] = snap
			if len(preloaded) < lspPeekPreloadMaxFiles && preloadedBytes+snap.Len() <= lspPeekPreloadMaxTotal {
				buf := makePeekBuffer(path, snap.String(), reg, cache)
				preloaded[key] = buf
				preloadedBytes += snap.Len()
			}
			return snap, true
		}
		info, err := os.Stat(path)
		if err != nil || info.IsDir() || info.Size() > lspPeekMaxFileBytes {
			return editor.Snapshot{}, false
		}
		if buf, ok := cache.get(key, info.ModTime(), info.Size()); ok {
			snap := buf.Snapshot()
			fileSnaps[key] = snap
			preloaded[key] = buf
			return snap, true
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return editor.Snapshot{}, false
		}
		text := string(data)
		buf := makePeekBuffer(path, text, reg, cache)
		cache.put(key, info.ModTime(), info.Size(), buf)
		snap := buf.Snapshot()
		fileSnaps[key] = snap
		if len(preloaded) < lspPeekPreloadMaxFiles && preloadedBytes+len(text) <= lspPeekPreloadMaxTotal {
			preloaded[key] = buf
			preloadedBytes += len(text)
		}
		return snap, true
	}

	out := make([]lspPeekLocation, 0, len(locs))
	for _, l := range locs {
		path, ok := lsp.URIPath(l.URI)
		if !ok || path == "" {
			continue
		}
		clean := filepath.Clean(path)
		spell := pathutil.Spelling(clean)
		dk := dedupKey{path: spell, line: l.Range.Start.Line, char: l.Range.Start.Character}
		if seen[dk] {
			continue
		}
		seen[dk] = true

		item := lspPeekLocation{
			path:     clean,
			line:     l.Range.Start.Line + 1,
			col:      l.Range.Start.Character + 1,
			rawRange: l.Range,
			encoding: encoding,
		}
		if snap, ok := loadSnap(clean); ok {
			populatePeekFromSnapshot(&item, snap)
		}
		out = append(out, item)
	}
	return out, preloaded
}

// lspCharToByteInLine converts an LSP column (UTF-16/UTF-8/UTF-32) into a byte
// offset within a single line without scanning or copying the whole document.
func lspCharToByteInLine(line string, char int, enc lsp.PositionEncoding) int {
	if char <= 0 {
		return 0
	}
	width := 0
	for i, r := range line {
		if width >= char {
			return i
		}
		switch enc {
		case lsp.PositionEncodingUTF8:
			width += utf8.RuneLen(r)
		case lsp.PositionEncodingUTF32:
			width++
		default: // UTF-16
			width += len(utf16.Encode([]rune{r}))
		}
	}
	return len(line)
}

func populatePeekFromSnapshot(item *lspPeekLocation, snap editor.Snapshot) {
	lineCount := snap.LineCount()
	if lineCount == 0 {
		return
	}
	lineIdx := item.rawRange.Start.Line
	if lineIdx < 0 || lineIdx >= lineCount {
		return
	}
	lineStartOff := snap.LineStart(lineIdx)
	rawLine := snap.Line(lineIdx)
	startInLine := lspCharToByteInLine(rawLine, item.rawRange.Start.Character, item.encoding)
	endInLine := startInLine
	if item.rawRange.End.Line == lineIdx && item.rawRange.End.Character > item.rawRange.Start.Character {
		if e := lspCharToByteInLine(rawLine, item.rawRange.End.Character, item.encoding); e > startInLine {
			endInLine = e
		}
	}

	// If LSP gave an empty end range, infer the identifier starting at startInLine.
	if endInLine == startInLine && startInLine < len(rawLine) {
		for endInLine < len(rawLine) {
			r, sz := utf8.DecodeRuneInString(rawLine[endInLine:])
			if !(r == '_' || r == '$' || isIdentifierRune(r, nil)) {
				break
			}
			endInLine += sz
		}
	}

	item.startOff = lineStartOff + startInLine
	item.endOff = lineStartOff + endInLine
	if item.rawRange.End.Line > lineIdx && item.rawRange.End.Line < lineCount {
		endLine := snap.Line(item.rawRange.End.Line)
		item.endOff = snap.LineStart(item.rawRange.End.Line) + lspCharToByteInLine(endLine, item.rawRange.End.Character, item.encoding)
	}
	item.hasOffsets = true
	item.col = utf8.RuneCountInString(rawLine[:startInLine]) + 1

	trimmedLeft := strings.TrimLeft(rawLine, " \t")
	leadBytes := len(rawLine) - len(trimmedLeft)
	snippet := strings.TrimRight(trimmedLeft, " \t")
	mStart := max(0, startInLine-leadBytes)
	mEnd := max(mStart, endInLine-leadBytes)
	if mStart > len(snippet) {
		mStart = len(snippet)
	}
	if mEnd > len(snippet) {
		mEnd = len(snippet)
	}

	// Window very long lines around the match while preserving UTF-8 boundaries.
	if len(snippet) > lspPeekSnippetMaxBytes {
		winStart := max(0, mStart-32)
		for winStart > 0 && !utf8.RuneStart(snippet[winStart]) {
			winStart++
		}
		winEnd := min(len(snippet), winStart+lspPeekSnippetMaxBytes)
		for winEnd > winStart && winEnd < len(snippet) && !utf8.RuneStart(snippet[winEnd]) {
			winEnd--
		}
		prefix := ""
		suffix := ""
		if winStart > 0 {
			prefix = "…"
		}
		if winEnd < len(snippet) {
			suffix = "…"
		}
		snippet = prefix + snippet[winStart:winEnd] + suffix
		mStart = len(prefix) + max(0, mStart-winStart)
		mEnd = len(prefix) + max(0, mEnd-winStart)
		if mStart > len(snippet) {
			mStart = len(snippet)
		}
		if mEnd > len(snippet) {
			mEnd = len(snippet)
		}
	}

	item.snippet = snippet
	item.matchStart = mStart
	item.matchEnd = mEnd
}

// presentLSPLocations applies the user's editor.gotoLocation.multiple* setting
// to definitions, type definitions, and references.
func (a *app) presentLSPLocations(
	d *document,
	originLine int,
	kind lspPeekKind,
	prefKey string,
	targets []lspPeekLocation,
	preloaded map[string]*editor.Buffer,
) {
	if len(targets) == 0 {
		a.showNoLocationsToast(kind)
		return
	}
	if len(targets) == 1 {
		a.closeLSPPeek(d)
		t := targets[0]
		a.openFileAt(t.path, t.line, t.col)
		return
	}
	mode := a.pref(prefKey)
	switch mode {
	case "goto":
		a.closeLSPPeek(d)
		t := targets[0]
		a.openFileAt(t.path, t.line, t.col)
	case "gotoAndPeek":
		a.closeLSPPeek(d)
		t := targets[0]
		a.openFileAndPeek(t, kind, targets, preloaded)
	default: // "peek"
		if d == nil || d.edit == nil {
			t := targets[0]
			a.openFileAt(t.path, t.line, t.col)
			return
		}
		a.openLSPPeek(d, originLine, kind, targets, preloaded)
	}
}

func (a *app) showNoLocationsToast(kind lspPeekKind) {
	switch kind {
	case lspPeekTypeDefinitions:
		a.lspToast(loc.LspNoTypeDefinition())
	case lspPeekReferences:
		a.lspToast(loc.LspNoReferences())
	default:
		a.lspToast(loc.LspNoDefinition())
	}
}

func (a *app) openFileAndPeek(
	target lspPeekLocation,
	kind lspPeekKind,
	targets []lspPeekLocation,
	preloaded map[string]*editor.Buffer,
) {
	clean := filepath.Clean(target.path)
	// If already open in a tab, showFile activates it synchronously without calling loaded.
	for _, tab := range a.tabs.Peek() {
		if tab.diff == nil && pathutil.Same(tab.path, clean) {
			a.openFileAt(clean, target.line, target.col)
			if cur := a.current(); cur != nil && cur.edit != nil && pathutil.Same(cur.path, clean) {
				a.openLSPPeek(cur, max(0, target.line-1), kind, targets, preloaded)
			}
			return
		}
	}
	a.showFile(clean, fileOpen{
		pos: filePosition{line: target.line, characterColumn: target.col},
		loaded: func(dest *document) {
			if dest != nil && dest.edit != nil {
				a.openLSPPeek(dest, max(0, target.line-1), kind, targets, preloaded)
			}
		},
	})
}

func (a *app) closeLSPPeek(d *document) {
	if d == nil || d.lspPeek == nil {
		return
	}
	d.lspPeek.closed = true
	d.lspPeek = nil
	d.syncEditorBlocks()
	if g := a.tabs.active.Peek(); g != nil && g.current() == d && g.editor.Valid() {
		g.editor.Focus()
	}
}

func (a *app) openLSPPeek(
	d *document,
	anchorLine int,
	kind lspPeekKind,
	targets []lspPeekLocation,
	preloaded map[string]*editor.Buffer,
) {
	if d == nil || d.edit == nil || len(targets) == 0 {
		return
	}
	if d.lspPeek != nil {
		d.lspPeek.closed = true
	}
	maxLine := max(0, d.edit.Buffer.LineCount()-1)
	if anchorLine < 0 {
		anchorLine = 0
	}
	if anchorLine > maxLine {
		anchorLine = maxLine
	}

	groups := make(map[string][]lspPeekNode)
	var fileNodes []lspPeekNode
	for i, t := range targets {
		if groups[t.path] == nil {
			fileNodes = append(fileNodes, lspPeekNode{path: t.path, index: -1})
		}
		groups[t.path] = append(groups[t.path], lspPeekNode{path: t.path, index: i})
	}

	expanded := ui.NewSet[lspPeekNode]()
	if len(fileNodes) <= lspPeekAutoExpandMaxFiles {
		expanded.Replace(fileNodes...)
	} else if len(fileNodes) > 0 {
		expanded.Add(fileNodes[0])
	}

	buffers := make(map[string]*editor.Buffer, len(preloaded))
	for k, v := range preloaded {
		buffers[k] = v
	}

	font := codeFont
	if d.edit.Font.Size > 0 {
		font = d.edit.Font
	}

	lspPeekSeq++
	p := &lspPeek{
		id:           lspPeekSeq,
		a:            a,
		doc:          d,
		line:         anchorLine,
		kind:         kind,
		locations:    targets,
		fileNodes:    fileNodes,
		groups:       groups,
		selected:     ui.NewSignal(lspPeekNode{path: targets[0].path, index: 0}),
		activeIndex:  ui.NewSignal(0),
		expanded:     expanded,
		splitRatio:   ui.NewSignal[float32](lspPeekDefaultSplitRatio),
		previewReady: ui.NewSignal(false),
		previewError: ui.NewSignal(""),
		buffers:      buffers,
	}
	p.preview = p.newPreviewState(font)
	d.lspPeek = p
	p.showLocation(0)
	d.syncEditorBlocks()
}

func (p *lspPeek) newPreviewState(font editor.Font) *editor.State {
	st := &editor.State{
		Buffer:          editor.NewBuffer(""),
		Font:            font,
		Theme:           codeTheme,
		Scrollbar:       codeScrollbar,
		LineNumbers:     editor.LineNumbersOn,
		ReadOnly:        true,
		NoFolding:       true,
		NoScrollPastEnd: true,
		NoStickyScroll:  true,
		NoActiveLine:    true,
		CursorShape:     editor.CursorNone,
	}
	st.OnInput = func(e editor.InputEvent) bool {
		if e.Kind == editor.InputKeyDown && e.Key == ui.KeyEscape && e.Mods == 0 {
			p.close()
			return true
		}
		if e.Kind == editor.InputPointerDown && e.Button == 0 && e.Clicks == 2 && e.Mods == 0 {
			path := p.previewPath
			if path == "" {
				return true
			}
			idx := p.activeIndex.Peek()
			line, col := 1, 1
			if idx >= 0 && idx < len(p.locations) {
				line, col = p.locations[idx].line, p.locations[idx].col
			}
			if off, ok := st.OffsetAt(ui.Point{X: e.X, Y: e.Y}); ok {
				pos := st.Buffer.Pos(off)
				line = pos.Line + 1
				snap := st.Buffer.Snapshot()
				lineStart := snap.LineStart(pos.Line)
				if off >= lineStart && off <= snap.Len() {
					col = utf8.RuneCountInString(snap.Slice(lineStart, off)) + 1
				} else {
					col = pos.Col + 1
				}
			}
			p.close()
			p.a.openFileAt(path, line, col)
			return true
		}
		return false
	}
	return st
}

func (p *lspPeek) titleSummary() string {
	count := strconv.Itoa(len(p.locations))
	switch p.kind {
	case lspPeekTypeDefinitions:
		return loc.LspPeekTypeDefinitionsTitle(count)
	case lspPeekReferences:
		return loc.LspReferencesTitle(count)
	default:
		return loc.LspPeekDefinitionsTitle(count)
	}
}

func (p *lspPeek) close() {
	p.a.closeLSPPeek(p.doc)
}

func (p *lspPeek) openLocation(idx int) {
	if idx < 0 || idx >= len(p.locations) {
		return
	}
	t := p.locations[idx]
	p.close()
	p.a.openFileAt(t.path, t.line, t.col)
}

func (p *lspPeek) openCurrent() {
	p.openLocation(p.activeIndex.Peek())
}

func (p *lspPeek) selectIndex(idx int) {
	if len(p.locations) == 0 {
		return
	}
	if idx < 0 {
		idx = len(p.locations) - 1
	} else if idx >= len(p.locations) {
		idx = 0
	}
	t := p.locations[idx]
	fileNode := lspPeekNode{path: t.path, index: -1}
	if !p.expanded.PeekHas(fileNode) {
		p.expanded.Add(fileNode)
	}
	p.selected.Set(lspPeekNode{path: t.path, index: idx})
	p.showLocation(idx)
}

func (p *lspPeek) step(delta int) {
	p.selectIndex(p.activeIndex.Peek() + delta)
}

func (p *lspPeek) refreshHost() {
	if p != nil && !p.closed && p.doc != nil && p.doc.edit != nil {
		p.doc.edit.Refresh()
	}
}

func (p *lspPeek) showLocation(idx int) {
	if idx < 0 || idx >= len(p.locations) || p.closed {
		return
	}
	p.activeIndex.Set(idx)
	p.refreshHost()
	t := &p.locations[idx]
	spell := pathutil.Spelling(t.path)

	if buf, ok := p.buffers[spell]; ok {
		p.applyPreviewBuffer(buf, t)
		return
	}

	// Check live open tabs on UI thread before hitting disk.
	reg := p.a.registry()
	cache := p.a.lsp.peekCache
	for _, tab := range p.a.tabs.Peek() {
		if tab != nil && tab.diff == nil && tab.edit != nil && pathutil.Same(tab.path, t.path) {
			snap := tab.edit.Buffer.Snapshot()
			buf := makePeekBuffer(t.path, snap.String(), reg, cache)
			p.buffers[spell] = buf
			p.applyPreviewBuffer(buf, t)
			return
		}
	}

	// Load and build Buffer off the UI thread (checking cross-peek LRU cache first).
	p.loadSeq++
	seq := p.loadSeq
	c := ui.Current()
	path := t.path
	p.previewReady.Set(false)
	p.previewError.Set("")
	go func() {
		var buf *editor.Buffer
		var loadErr string
		info, err := os.Stat(path)
		if err != nil || info.IsDir() || info.Size() > lspPeekMaxFileBytes {
			loadErr = loc.LspPeekLoadFailed()
		} else if cached, ok := cache.get(spell, info.ModTime(), info.Size()); ok {
			buf = cached
		} else if data, err := os.ReadFile(path); err != nil {
			loadErr = loc.LspPeekLoadFailed()
		} else {
			buf = makePeekBuffer(path, string(data), reg, cache)
			cache.put(spell, info.ModTime(), info.Size(), buf)
		}
		c.Post(func() {
			if p.closed || p.loadSeq != seq || p.doc.lspPeek != p {
				return
			}
			if loadErr != "" || buf == nil {
				p.previewError.Set(loadErr)
				p.previewReady.Set(false)
				p.refreshHost()
				return
			}
			p.buffers[spell] = buf
			p.applyPreviewBuffer(buf, &p.locations[idx])
		})
	}()
}

// applyPreviewBuffer swaps the persistent preview editor's Buffer in place
// using precomputed byte offsets — zero view remount, zero full-file scans.
func (p *lspPeek) applyPreviewBuffer(buf *editor.Buffer, t *lspPeekLocation) {
	if !t.hasOffsets {
		populatePeekFromSnapshot(t, buf.Snapshot())
	}
	st := p.preview
	p.previewPath = t.path
	st.Buffer = buf

	lineCount := buf.LineCount()
	lineIdx := max(0, min(t.line-1, max(0, lineCount-1)))
	st.LineBackgrounds = []editor.LineBackground{{
		First: lineIdx,
		Last:  lineIdx,
		Color: lspPeekLineBG,
	}}

	var textBGs []editor.TextBackground
	targetPos := editor.Pos{Line: lineIdx, Col: 0}
	if t.hasOffsets {
		n := buf.Len()
		sOff := max(0, min(t.startOff, n))
		eOff := max(sOff, min(t.endOff, n))
		targetPos = buf.Pos(sOff)
		if eOff > sOff {
			textBGs = []editor.TextBackground{{
				Start: sOff,
				End:   eOff,
				Color: lspPeekMatchBG,
			}}
		}
	}
	st.TextBackgrounds = textBGs
	p.previewError.Set("")
	p.previewReady.Set(true)
	st.GoTo(targetPos)
	p.refreshHost()
}

func (p *lspPeek) block() editor.Block {
	return editor.Block{
		Line:        p.line,
		Above:       false,
		Height:      lspPeekBlockHeight,
		Interactive: true,
		Key:         lspPeekBlockKey{id: p.id},
		Label:       p.titleSummary(),
		Content: func(el ui.Element, _ editor.Block) {
			p.render(el)
		},
	}
}

func (p *lspPeek) handleHostScroll(e editor.InputEvent) bool {
	if p == nil || p.closed {
		return false
	}
	if !p.hoverPeek && !p.hoverPreview && !p.hoverTree {
		return false
	}
	if p.hoverTree {
		if p.tree != nil && e.DY != 0 {
			p.tree.ScrollBy(e.DY)
		}
		return true
	}
	if p.hoverPreview && p.preview != nil && p.previewReady.Peek() {
		dx, dy := e.DX, e.DY
		if e.Mods&ui.Shift != 0 && dx == 0 {
			dx, dy = dy, 0
		}
		if dy != 0 {
			p.preview.SetScrollY(p.preview.ScrollY() + float64(dy))
		}
		if dx != 0 {
			p.preview.SetScrollX(p.preview.ScrollX() + dx)
		}
		return true
	}
	return true
}

func (p *lspPeek) render(el ui.Element) {
	el.OnHover(func(in bool) { p.hoverPeek = in }).
		OnScroll(func(ui.ScrollEvent) bool { return true }).
		OnShortcut(0, ui.KeyEscape, p.close).
		OnShortcut(0, ui.KeyF4, func() { p.step(1) }).
		OnShortcut(ui.Shift, ui.KeyF4, func() { p.step(-1) }).
		Style(
			s.Width(s.Fill),
			s.Height(lspPeekBlockHeight),
			s.Direction(s.Vertical),
			s.Background(canvas),
			s.BorderWidth(1, 0, 1, 0),
			s.BorderColor(blue),
			s.Overflow(s.Clip),
		)

	p.renderHeader()

	ui.SplitPercent(p.splitRatio, p.renderPreviewPane, p.renderLocationTree).
		Reset(lspPeekDefaultSplitRatio).
		Gap(1).
		LimitsFunc(func(room float32) ui.SplitLimits {
			return ui.SplitLimits{FirstMin: min(200, room*0.35), SecondMin: min(180, room*0.25)}
		}).
		Style(fill, s.Height(0), s.Background(line))

	// ed.elemBox uses a no-op Placer (placedByEditor), so layout changes inside
	// this inline editor.Block must nudge the host editor to re-Place the block.
	ui.Watch(p.splitRatio.Get, func(_, _ float32) {
		p.refreshHost()
	})
}

func (p *lspPeek) renderHeader() {
	c := ui.Current()
	currentLoc := func() (lspPeekLocation, bool) {
		idx := p.activeIndex.Get()
		if idx < 0 || idx >= len(p.locations) {
			return lspPeekLocation{}, false
		}
		return p.locations[idx], true
	}
	ui.Row().Style(
		fixedRow,
		s.Width(s.Fill),
		s.Height(30),
		s.Gap(6),
		s.PaddingX(8),
		s.Background(lspPeekHeaderBG),
		s.BorderWidth(0, 0, 1, 0),
		s.BorderColor(blue.Alpha(0.45)),
	).Children(func() {
		ui.ButtonBase().
			Label(func() string {
				if t, ok := currentLoc(); ok {
					return filepath.Base(t.path)
				}
				return ""
			}).
			Tooltip(func() string {
				if t, ok := currentLoc(); ok {
					return fmt.Sprintf("%s:%d:%d", p.a.relative(t.path), t.line, t.col)
				}
				return ""
			}).
			KeepFocus().
			Style(fixedRow, flex, s.Width(0), s.Justify(s.Start), s.Gap(6), s.Radius(3), s.Padding(2, 4), s.Hover(s.Background(hover))).
			OnClick(p.openCurrent).
			Children(func() {
				ui.Image(func() ui.ImageSource {
					t, ok := currentLoc()
					if !ok {
						return nil
					}
					m := material()
					id := m.fileID(t.path)
					if !c.Theme().Dark {
						id = m.lightID(id)
					}
					return m.image(id)
				}).Style(markSize)
				ui.Text(func() string {
					if t, ok := currentLoc(); ok {
						return filepath.Base(t.path)
					}
					return ""
				}).Style(single, s.FontSize(12), s.FontWeight(s.Semibold), s.TextColor(bright))
				ui.Text(func() string {
					t, ok := currentLoc()
					if !ok {
						return ""
					}
					dir := filepath.Dir(p.a.relative(t.path))
					if dir == "." {
						return ""
					}
					return dir
				}).Hidden(func() bool {
					t, ok := currentLoc()
					if !ok {
						return true
					}
					dir := filepath.Dir(p.a.relative(t.path))
					return dir == "." || dir == ""
				}).Style(single, small, s.MinWidth(0))
				ui.Text("— " + p.titleSummary()).Style(single, small, s.NoShrink(true))
			})
		iconButton(findPreviousIcon, loc.LspPeekPrevious(), func() { p.step(-1) }).Style(s.Width(22), s.Height(22))
		iconButton(findNextIcon, loc.LspPeekNext(), func() { p.step(1) }).Style(s.Width(22), s.Height(22))
		iconButton(fileIcon, loc.LspPeekOpenInEditor(), p.openCurrent).Style(s.Width(22), s.Height(22))
		iconButton(closeIcon, loc.Close(), p.close).Style(s.Width(22), s.Height(22))
	})
}

func (p *lspPeek) renderPreviewPane() {
	ui.Box().Style(fill, s.Height(s.Fill), s.Background(canvas), s.Overflow(s.Clip)).
		OnHover(func(in bool) { p.hoverPreview = in }).Children(func() {
		editor.View(p.preview).
			Hidden(func() bool { return !p.previewReady.Get() }).
			Style(fill, s.Height(s.Fill))
		ui.Show(func() bool { return !p.previewReady.Get() }, func() {
			ui.Box().Style(fill, s.Height(s.Fill), s.Align(s.Center), s.Justify(s.Center), s.Padding(12)).Children(func() {
				ui.Text(func() string {
					if errText := p.previewError.Get(); errText != "" {
						return errText
					}
					return "…"
				}).Style(small)
			})
		})
	})
}

func (p *lspPeek) renderLocationTree() {
	// Route wheel/trackpad scroll directly to the virtualized ui.Tree and keep
	// overscroll contained inside the inline peek block rather than leaking to
	// the host editor.
	ui.Box().Style(fill, s.Height(s.Fill), s.Background(panelBG), s.Overflow(s.Clip)).
		OnHover(func(in bool) { p.hoverTree = in }).
		OnScroll(func(ev ui.ScrollEvent) bool {
			if p.tree != nil && ev.DY != 0 {
				p.tree.ScrollBy(ev.DY)
			}
			return true
		}).Children(func() {
		roots := func() []lspPeekNode { return p.fileNodes }
		children := func(n lspPeekNode) []lspPeekNode {
			if n.index >= 0 {
				return nil
			}
			return p.groups[n.path]
		}
		key := func(n lspPeekNode) lspPeekNode { return n }

		p.tree = ui.Tree(roots, key, children, p.renderTreeRow).
			Expanded(p.expanded).
			Select(p.selected).
			Indent(12).
			RowHeight(24).
			OnActivate(func(n lspPeekNode) {
				if n.index < 0 {
					p.expanded.Toggle(n)
					return
				}
				p.openLocation(n.index)
			}).
			RowLabel(func(n lspPeekNode) string {
				if n.index < 0 {
					return filepath.Base(n.path)
				}
				t := p.locations[n.index]
				if t.snippet != "" {
					return fmt.Sprintf("%s:%d %s", filepath.Base(t.path), t.line, t.snippet)
				}
				return fmt.Sprintf("%s:%d:%d", filepath.Base(t.path), t.line, t.col)
			}).
			Label(p.titleSummary()).
			Style(fill, s.Height(s.Fill), s.Padding(2, 0))

		p.tree.SelectionColor(pickSelected).SelectionTextColor(pickStrong).
			RowStyle(s.Of(s.Radius(0), s.Gap(5), s.Padding(0, 8, 0, 4), s.Hover(s.Background(hover))))

		p.tree.OnKey(func(e ui.KeyEvent) bool {
			if e.Mods == 0 && e.Key == ui.KeyEscape {
				p.close()
				return true
			}
			return false
		})

		ui.Watch(p.selected.Get, func(n, _ lspPeekNode) {
			if n.index >= 0 && n.index != p.activeIndex.Peek() {
				p.showLocation(n.index)
			}
		})

		p.tree.Focus()
	})
}

func (p *lspPeek) renderTreeRow(n lspPeekNode, row ui.TreeRow) {
	el := row.Element().Style(
		s.BorderWidth(1),
		s.BorderColor(s.Transparent),
		s.When(row.Selected, s.BorderColor(lspPeekSelectRing)),
	)
	if n.index < 0 {
		rel := p.a.relative(n.path)
		dir := filepath.Dir(rel)
		if dir == "." {
			dir = ""
		}
		el.Tooltip(rel).OnClick(func() { p.expanded.Toggle(n) })
		fileMark(n.path)
		ui.Text(filepath.Base(n.path)).Style(single, s.FontSize(12), s.FontWeight(s.Semibold), s.TextColor(bright), s.When(row.Selected, s.TextColor(pickStrong)))
		if dir != "" {
			ui.Text(dir).Style(flex, single, s.Width(0), s.FontSize(11), s.TextColor(muted), s.When(row.Selected, s.TextColor(pickStrong)))
		} else {
			ui.Box().Style(flex)
		}
		ui.Text(strconv.Itoa(len(p.groups[n.path]))).Style(
			s.NoShrink(true),
			s.FontSize(11),
			s.Padding(1, 6),
			s.Radius(9),
			s.TextColor(ink),
			s.Background(lspPeekBadgeBG),
		)
		return
	}

	t := p.locations[n.index]
	rel := p.a.relative(t.path)
	el.Tooltip(fmt.Sprintf("%s:%d:%d", rel, t.line, t.col))
	if t.snippet != "" {
		ui.Spans(peekSnippetSpans(t)).Style(flex, single, s.Width(0), s.FontSize(12))
	} else {
		ui.Text(fmt.Sprintf("%s:%d:%d", filepath.Base(t.path), t.line, t.col)).Style(flex, single, s.Width(0), s.FontSize(12))
	}
	ui.Text(":"+strconv.Itoa(t.line)).Style(s.NoShrink(true), s.FontSize(11), s.TextColor(muted), s.When(row.Selected, s.TextColor(pickStrong)))
}

func peekSnippetSpans(t lspPeekLocation) []ui.Span {
	if t.matchStart >= 0 && t.matchEnd > t.matchStart && t.matchEnd <= len(t.snippet) {
		var spans []ui.Span
		if t.matchStart > 0 {
			spans = append(spans, ui.Span{Text: t.snippet[:t.matchStart]})
		}
		spans = append(spans, ui.Span{Text: t.snippet[t.matchStart:t.matchEnd], Style: textHitStyle})
		if t.matchEnd < len(t.snippet) {
			spans = append(spans, ui.Span{Text: t.snippet[t.matchEnd:]})
		}
		return spans
	}
	return []ui.Span{{Text: t.snippet}}
}
