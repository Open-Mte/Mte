package app

import (
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui/editor"

	"mte/internal/lsp"
)

const (
	lspHighlightDebounce = 120 * time.Millisecond
	lspInlayDebounce     = 140 * time.Millisecond
	lspSemanticDebounce  = 160 * time.Millisecond
)

func (a *app) clearLSPDocumentHighlights(d *document) {
	if d == nil || d.edit == nil || len(d.edit.TextBackgrounds) == 0 {
		return
	}
	d.edit.TextBackgrounds = nil
	d.edit.Refresh()
}

// requestLSPDocumentHighlights queries textDocument/documentHighlight at the
// caret and applies VS Code-style read/write occurrence backgrounds.
func (a *app) requestLSPDocumentHighlights(d *document) {
	if d == nil || d.edit == nil {
		return
	}
	b, srv, od := a.lsp.readyServerWithCap(d, func(c lsp.ServerCapabilities) bool { return c.DocumentHighlight })
	if srv == nil {
		a.clearLSPDocumentHighlights(d)
		return
	}
	snap := d.edit.Buffer.Snapshot()
	offset := d.edit.Cursor()
	if offset < 0 || offset > snap.Len() {
		a.clearLSPDocumentHighlights(d)
		return
	}
	ver := snap.Version()
	if identifierAtSnapshotOffset(snap, offset) == "" {
		a.clearLSPDocumentHighlights(d)
		return
	}
	pos := snapshotOffsetToLSPPosition(snap, offset, srv.caps.PositionEncoding)

	ctx, cancel, gen := a.lsp.startLane(lspLaneHighlight, lspRequestTimeout)
	sess := srv.session
	enc := srv.caps.PositionEncoding
	uri := b.uri
	epoch := a.lsp.epoch
	wake := srv.wake
	readBG := a.palette().lspHighlightReadBG
	writeBG := a.palette().lspHighlightWriteBG

	go func() {
		defer cancel()
		if err := a.lsp.syncOpenDocLocked(srv, sess, od, snap); err != nil {
			return
		}
		var highlights []lsp.DocumentHighlight
		params := lsp.TextDocumentPositionParams{
			TextDocument: lsp.TextDocumentIdentifier{URI: uri},
			Position:     pos,
		}
		if err := sess.Request(ctx, "textDocument/documentHighlight", params, &highlights); err != nil {
			return
		}
		var bgs []editor.TextBackground
		if len(highlights) > 0 {
			bgs = convertLSPHighlightsWithColors(snap.String(), highlights, enc, readBG, writeBG)
		}
		a.lsp.post(func() {
			if !a.lsp.laneActive(lspLaneHighlight, gen) || a.lsp.epoch != epoch || srv.wake != wake {
				return
			}
			if a.currentViewOf(d) == nil || d.edit.Buffer.Version() != ver || d.edit.Cursor() != offset {
				return
			}
			if slices.Equal(d.edit.TextBackgrounds, bgs) {
				return
			}
			d.edit.TextBackgrounds = bgs
			d.edit.Refresh()
		})
	}()
}

func convertLSPHighlights(text string, highlights []lsp.DocumentHighlight, enc lsp.PositionEncoding) []editor.TextBackground {
	p := defaultPaletteFor(mygo.ThemeSystem)
	return convertLSPHighlightsWithColors(text, highlights, enc, p.lspHighlightReadBG, p.lspHighlightWriteBG)
}

func convertLSPHighlightsWithColors(text string, highlights []lsp.DocumentHighlight, enc lsp.PositionEncoding, readBG, writeBG s.Color) []editor.TextBackground {
	if len(highlights) == 0 {
		return nil
	}
	idx, err := lsp.NewLineIndex(text)
	if err != nil {
		return nil
	}
	out := make([]editor.TextBackground, 0, len(highlights))
	for _, h := range highlights {
		start, err := idx.PositionToOffset(h.Range.Start, enc)
		if err != nil {
			continue
		}
		end, err := idx.PositionToOffset(h.Range.End, enc)
		if err != nil || end <= start {
			continue
		}
		bg := readBG
		if h.Kind == lsp.DocumentHighlightWrite {
			bg = writeBG
		}
		out = append(out, editor.TextBackground{Start: start, End: end, Color: bg})
	}
	return out
}

// requestLSPInlayHints queries textDocument/inlayHint for the visible viewport
// (plus surrounding buffer lines) and merges them cleanly with Git blame inlays.
func (a *app) requestLSPInlayHints(d *document) {
	if d == nil || d.edit == nil {
		return
	}
	if a.prefs.get(lspInlayHintsEnabled, workspaceScope) == "false" {
		d.setLSPInlays(nil)
		return
	}
	b, srv, od := a.lsp.readyServerWithCap(d, func(c lsp.ServerCapabilities) bool { return c.InlayHint })
	if srv == nil {
		d.setLSPInlays(nil)
		return
	}
	snap := d.edit.Buffer.Snapshot()
	ver := snap.Version()
	lineCount := snap.LineCount()
	if lineCount <= 0 {
		d.setLSPInlays(nil)
		return
	}

	first, last := d.edit.VisibleLines()
	if last <= first {
		first = 0
		last = min(lineCount-1, 200)
	} else {
		first = max(0, first-40)
		last = min(lineCount-1, last+40)
	}
	reqRange := lsp.Range{
		Start: lsp.Position{Line: first, Character: 0},
		End:   lsp.Position{Line: last + 1, Character: 0},
	}

	ctx, cancel, gen := a.lsp.startLane(lspLaneInlay, lspRequestTimeout)
	sess := srv.session
	enc := srv.caps.PositionEncoding
	uri := b.uri
	epoch := a.lsp.epoch
	wake := srv.wake
	inlayCol := a.palette().lspInlay

	go func() {
		defer cancel()
		if err := a.lsp.syncOpenDocLocked(srv, sess, od, snap); err != nil {
			return
		}
		var hints []lsp.InlayHint
		params := lsp.InlayHintParams{
			TextDocument: lsp.TextDocumentIdentifier{URI: uri},
			Range:        reqRange,
		}
		if err := sess.Request(ctx, "textDocument/inlayHint", params, &hints); err != nil {
			return
		}
		var inlays []editor.Inlay
		if len(hints) > 0 {
			inlays = convertLSPInlayHintsWithColor(snap.String(), hints, enc, inlayCol)
		}
		a.lsp.post(func() {
			if !a.lsp.laneActive(lspLaneInlay, gen) || a.lsp.epoch != epoch || srv.wake != wake {
				return
			}
			if a.currentViewOf(d) == nil || d.edit.Buffer.Version() != ver {
				return
			}
			d.setLSPInlays(inlays)
		})
	}()
}

func convertLSPInlayHints(text string, hints []lsp.InlayHint, enc lsp.PositionEncoding) []editor.Inlay {
	return convertLSPInlayHintsWithColor(text, hints, enc, defaultPaletteFor(mygo.ThemeSystem).lspInlay)
}

func convertLSPInlayHintsWithColor(text string, hints []lsp.InlayHint, enc lsp.PositionEncoding, color s.Color) []editor.Inlay {
	if len(hints) == 0 {
		return nil
	}
	idx, err := lsp.NewLineIndex(text)
	if err != nil {
		return nil
	}
	out := make([]editor.Inlay, 0, len(hints))
	for _, h := range hints {
		label := lsp.InlayHintLabel(h.Label)
		if strings.TrimSpace(label) == "" {
			continue
		}
		off, err := idx.PositionToOffset(h.Position, enc)
		if err != nil {
			continue
		}
		if h.PaddingLeft && !strings.HasPrefix(label, " ") {
			label = " " + label
		}
		if h.PaddingRight && !strings.HasSuffix(label, " ") {
			label = label + " "
		}
		out = append(out, editor.Inlay{
			Offset: off,
			Text:   label,
			Suffix: h.Kind != lsp.InlayHintKindParameter,
			Color:  color,
		})
	}
	return out
}

// requestLSPSemanticTokens queries textDocument/semanticTokens/full and applies
// decoded token color overrides across all open views of d.
func (a *app) requestLSPSemanticTokens(d *document) {
	if d == nil || d.edit == nil {
		return
	}
	if !a.palette().semanticHighlighting {
		for _, v := range a.tabs.viewsOf(d) {
			if v.edit != nil && len(v.edit.SemanticTokens) > 0 {
				v.edit.SemanticTokens = nil
				v.edit.Refresh()
			}
		}
		return
	}
	b, srv, od := a.lsp.readyServerWithCap(d, func(c lsp.ServerCapabilities) bool { return c.SemanticTokensFull })
	if srv == nil {
		for _, v := range a.tabs.viewsOf(d) {
			if v.edit != nil && len(v.edit.SemanticTokens) > 0 {
				v.edit.SemanticTokens = nil
				v.edit.Refresh()
			}
		}
		return
	}
	snap := d.edit.Buffer.Snapshot()
	ver := snap.Version()

	ctx, cancel, gen := a.lsp.startLane(lspLaneSemantic, lspFormatTimeout)
	sess := srv.session
	enc := srv.caps.PositionEncoding
	legend := srv.caps.SemanticTokenTypes
	uri := b.uri
	epoch := a.lsp.epoch
	wake := srv.wake

	go func() {
		defer cancel()
		if err := a.lsp.syncOpenDocLocked(srv, sess, od, snap); err != nil {
			return
		}
		var result lsp.SemanticTokens
		params := lsp.SemanticTokensParams{
			TextDocument: lsp.TextDocumentIdentifier{URI: uri},
		}
		if err := sess.Request(ctx, "textDocument/semanticTokens/full", params, &result); err != nil {
			return
		}
		var tokens []editor.SemanticToken
		if len(result.Data) > 0 {
			tokens = decodeLSPSemanticTokens(snap.String(), result.Data, legend, enc)
		}
		a.lsp.post(func() {
			if !a.lsp.laneActive(lspLaneSemantic, gen) || a.lsp.epoch != epoch || srv.wake != wake {
				return
			}
			for _, v := range a.tabs.viewsOf(d) {
				if v.edit == nil || v.edit.Buffer.Version() != ver {
					continue
				}
				if slices.Equal(v.edit.SemanticTokens, tokens) {
					continue
				}
				v.edit.SemanticTokens = tokens
				v.edit.Refresh()
			}
		})
	}()
}

// decodeLSPSemanticTokens decodes LSP 3.17 relative 5-tuple semantic token
// arrays [deltaLine, deltaStart, length, tokenType, tokenModifiers] into
// editor byte ranges mapped to the editor's token palette.
func decodeLSPSemanticTokens(text string, data []uint32, legend []string, enc lsp.PositionEncoding) []editor.SemanticToken {
	if len(data) < 5 || len(legend) == 0 {
		return nil
	}
	idx, err := lsp.NewLineIndex(text)
	if err != nil {
		return nil
	}
	out := make([]editor.SemanticToken, 0, len(data)/5)
	line, col := 0, 0
	for i := 0; i+4 < len(data); i += 5 {
		dLine := int(data[i])
		dStart := int(data[i+1])
		length := int(data[i+2])
		typeIdx := int(data[i+3])
		if dLine > 0 {
			line += dLine
			col = dStart
		} else {
			col += dStart
		}
		if length <= 0 || typeIdx < 0 || typeIdx >= len(legend) {
			continue
		}
		kind, ok := mapLSPSemanticTokenKind(legend[typeIdx])
		if !ok {
			continue
		}
		start, err := idx.PositionToOffset(lsp.Position{Line: line, Character: col}, enc)
		if err != nil {
			continue
		}
		end, err := idx.PositionToOffset(lsp.Position{Line: line, Character: col + length}, enc)
		if err != nil || end <= start {
			continue
		}
		out = append(out, editor.SemanticToken{Start: start, End: end, Kind: kind})
	}
	return out
}

func mapLSPSemanticTokenKind(tokenType string) (editor.TokenKind, bool) {
	switch tokenType {
	case "namespace", "type", "class", "enum", "interface", "struct", "typeParameter":
		return editor.TokenType, true
	case "function", "method":
		return editor.TokenFunction, true
	case "property":
		return editor.TokenProperty, true
	case "enumMember":
		return editor.TokenConstant, true
	case "variable", "parameter", "event":
		return editor.TokenVariable, true
	case "macro", "decorator":
		return editor.TokenMeta, true
	case "keyword", "modifier":
		return editor.TokenKeyword, true
	case "comment":
		return editor.TokenComment, true
	case "string":
		return editor.TokenString, true
	case "number":
		return editor.TokenNumber, true
	case "regexp":
		return editor.TokenRegexp, true
	case "operator":
		return editor.TokenOperator, true
	default:
		return editor.TokenText, false
	}
}
