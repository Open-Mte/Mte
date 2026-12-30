package app

import (
	"encoding/json"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
	"github.com/egoist/mygo/ui/markdown"

	"mte/internal/loc"
	"mte/internal/lsp"
	"mte/internal/pathutil"
)

// requestLSPCompletion queries the document's active language server and merges
// LSP results ahead of local completions. Falls back to localItems when no LSP
// server is ready or the request fails/times out.
func (a *app) requestLSPCompletion(d *document, req editor.CompletionRequest, localItems []editor.Completion) {
	b, srv, od := a.lsp.readyServerWithCap(d, func(c lsp.ServerCapabilities) bool { return c.Completion })
	if srv == nil {
		d.edit.ShowCompletions(req.Offset-len(req.Prefix), localItems)
		return
	}

	triggerKind := lsp.CompletionTriggerInvoked
	triggerChar := ""
	if !req.Explicit && req.Prefix == "" && req.Offset > 0 {
		src := d.edit.Buffer.Snapshot()
		if req.Offset <= src.Len() {
			r, _ := utf8.DecodeLastRuneInString(src.Slice(max(0, req.Offset-utf8.UTFMax), req.Offset))
			ch := string(r)
			if slices.Contains(srv.caps.CompletionTriggerChars, ch) {
				triggerKind = lsp.CompletionTriggerCharacter
				triggerChar = ch
			} else {
				d.edit.ShowCompletions(req.Offset-len(req.Prefix), localItems)
				return
			}
		}
	}

	snap := d.edit.Buffer.Snapshot()
	if req.Version != snap.Version() || req.Offset < len(req.Prefix) || req.Offset > snap.Len() {
		return
	}
	pos := snapshotOffsetToLSPPosition(snap, req.Offset, srv.caps.PositionEncoding)

	if len(localItems) > 0 {
		d.edit.ShowCompletions(req.Offset-len(req.Prefix), localItems)
	}

	ctx, cancel, gen := a.lsp.startLane(lspLaneCompletion, lspRequestTimeout)
	sess := srv.session
	enc := srv.caps.PositionEncoding
	uri := b.uri
	epoch := a.lsp.epoch
	wake := srv.wake

	go func() {
		defer cancel()
		if err := a.lsp.syncOpenDocLocked(srv, sess, od, snap); err != nil {
			a.lsp.post(func() {
				if !a.lsp.laneActive(lspLaneCompletion, gen) || a.lsp.epoch != epoch || d.edit.Buffer.Version() != req.Version {
					return
				}
				d.edit.ShowCompletions(req.Offset-len(req.Prefix), localItems)
			})
			return
		}
		var raw json.RawMessage
		params := lsp.CompletionParams{
			TextDocument: lsp.TextDocumentIdentifier{URI: uri},
			Position:     pos,
			Context:      &lsp.CompletionContext{TriggerKind: triggerKind, TriggerCharacter: triggerChar},
		}
		err := sess.Request(ctx, "textDocument/completion", params, &raw)
		var list lsp.CompletionList
		if err == nil {
			list, err = lsp.DecodeCompletionResult(raw)
		}
		a.lsp.post(func() {
			if !a.lsp.laneActive(lspLaneCompletion, gen) || a.lsp.epoch != epoch || srv.wake != wake {
				return
			}
			if a.currentViewOf(d) == nil || d.edit.Buffer.Version() != req.Version {
				return
			}
			if err != nil || len(list.Items) == 0 {
				d.edit.ShowCompletions(req.Offset-len(req.Prefix), localItems)
				return
			}
			merged := mergeLSPCompletions(lspCompletionItems(d.edit.Buffer, req, list.Items, enc), localItems)
			d.edit.ShowCompletions(req.Offset-len(req.Prefix), merged)
		})
	}()
}

func mergeLSPCompletions(lspItems, localItems []editor.Completion) []editor.Completion {
	if len(lspItems) == 0 {
		return localItems
	}
	if len(lspItems) > maxSuggestions {
		lspItems = lspItems[:maxSuggestions]
	}
	if len(localItems) == 0 {
		return lspItems
	}
	seen := make(map[string]bool, len(lspItems))
	out := make([]editor.Completion, 0, min(maxSuggestions, len(lspItems)+len(localItems)))
	for _, item := range lspItems {
		seen[item.Label] = true
		out = append(out, item)
	}
	for _, item := range localItems {
		if len(out) >= maxSuggestions {
			break
		}
		if !seen[item.Label] {
			seen[item.Label] = true
			out = append(out, item)
		}
	}
	return out
}

// requestLSPHover handles editor.State.OnHover via textDocument/hover.
func (a *app) requestLSPHover(d *document, req editor.HoverRequest) {
	if a.prefs.get(lspHoverEnabled, workspaceScope) == "false" {
		return
	}
	b, srv, od := a.lsp.readyServerWithCap(d, func(c lsp.ServerCapabilities) bool { return c.Hover })
	if srv == nil {
		return
	}
	snap := d.edit.Buffer.Snapshot()
	if req.Version != snap.Version() || req.Offset < 0 || req.Offset > snap.Len() {
		return
	}
	pos := snapshotOffsetToLSPPosition(snap, req.Offset, srv.caps.PositionEncoding)

	ctx, cancel, gen := a.lsp.startLane(lspLaneHover, lspRequestTimeout)
	sess := srv.session
	enc := srv.caps.PositionEncoding
	uri := b.uri
	epoch := a.lsp.epoch
	wake := srv.wake
	hc := d.ensureHoverController()
	byPointer := hc.isPointerHover(d, req.Offset)

	go func() {
		defer cancel()
		if err := a.lsp.syncOpenDocLocked(srv, sess, od, snap); err != nil {
			return
		}
		var hover lsp.Hover
		params := lsp.TextDocumentPositionParams{
			TextDocument: lsp.TextDocumentIdentifier{URI: uri},
			Position:     pos,
		}
		if err := sess.Request(ctx, "textDocument/hover", params, &hover); err != nil {
			return
		}
		content, isMarkdown := lsp.HoverMarkdown(hover.Contents)
		a.lsp.post(func() {
			if !a.lsp.laneActive(lspLaneHover, gen) || a.lsp.epoch != epoch || srv.wake != wake {
				return
			}
			if a.currentViewOf(d) == nil || d.edit.Buffer.Version() != req.Version {
				return
			}
			if content == "" {
				if byPointer && hc.mounted && hc.byPointer && !editorHasDiagnosticsAt(d.edit, req.Offset) {
					d.hideManagedHover()
				}
				return
			}
			bufText := d.edit.Buffer.String()
			start, end := req.Offset, req.Offset
			if hover.Range != nil {
				if idx, err := lsp.NewLineIndex(bufText); err == nil {
					if s, err := idx.PositionToOffset(hover.Range.Start, enc); err == nil {
						if e, err := idx.PositionToOffset(hover.Range.End, enc); err == nil && e >= s {
							start, end = s, e
						}
					}
				}
			}
			if end <= start {
				start, end = identifierSpanAtOffset(bufText, req.Offset)
			}
			if byPointer && hc.pointerIn && !hc.overCard && !editorPointInRange(d.edit, hc.lastX, hc.lastY, start, end, false) {
				return
			}
			if isMarkdown {
				d.showManagedHover(start, end, "", func() {
					a.renderLSPHoverMarkdown(content)
				}, byPointer, false)
				return
			}
			d.showManagedHover(start, end, "", func() {
				a.renderLSPHoverPlaintext(content)
			}, byPointer, false)
		})
	}()
}

// hoverMarkdownCodeColors derives markdown syntax colors directly from MTE's
// editor codeTheme so hover code blocks match the editor's active palette
// across all languages.
func hoverMarkdownCodeColors() *markdown.CodeColors {
	return hoverMarkdownCodeColorsFor(defaultPaletteFor(mygo.ThemeSystem).codeTheme)
}

func hoverMarkdownCodeColorsFor(ct *editor.Theme) *markdown.CodeColors {
	if ct == nil {
		ct = defaultPaletteFor(mygo.ThemeSystem).codeTheme
	}
	cc := &markdown.CodeColors{Text: ct.Text}
	for i := range cc.Tokens {
		ts := ct.Tokens[i]
		cc.Tokens[i] = markdown.TokenStyle{
			Color:  ts.Color,
			Bold:   ts.Bold,
			Italic: ts.Italic,
		}
	}
	return cc
}

func hoverCodeCopyButton(b *markdown.CodeBlockView) ui.Element {
	copied := ui.NewSignal(false)
	var cancel func()
	ui.OnCleanup(func() {
		if cancel != nil {
			cancel()
		}
	})
	return ui.ButtonBase().KeepFocus().Label(loc.Copy()).Tooltip(loc.Copy()).Style(
		s.Width(20), s.Height(20), s.NoShrink(true), s.Align(s.Center), s.Justify(s.Center),
		s.Radius(4), s.Cursor(s.CursorPointer),
		s.Background(s.Transparent), s.BorderWidth(1), s.BorderColor(s.Transparent),
		s.TextColor(muted),
		s.Hover(s.Background(s.Palette.SurfaceHover), s.BorderColor(s.Palette.Border), s.TextColor(ink)),
		s.Pressed(s.Background(s.Palette.SurfacePressed), s.BorderColor(s.Palette.Border), s.TextColor(ink)),
	).OnClick(func() {
		code := strings.TrimRight(b.Code(), "\r\n")
		if code == "" {
			return
		}
		c := ui.Current()
		c.WriteClipboard(code)
		copied.Set(true)
		if cancel != nil {
			cancel()
		}
		cancel = c.After(1500*time.Millisecond, func() {
			copied.Set(false)
		})
	}).Children(func() {
		ui.Show(copied, func() {
			icon(hoverCheckIcon, 12).Style(s.TextColor(green))
		}, func() {
			icon(hoverCopyIcon, 12)
		})
	})
}

func normalizeHoverFenceLang(info string) string {
	lang := strings.TrimSpace(info)
	if lang == "" {
		return ""
	}
	// Preserve any extra info words if present, normalizing only the language token.
	first, rest, hasRest := strings.Cut(lang, " ")
	switch strings.ToLower(first) {
	case "typescriptreact":
		first = "tsx"
	case "javascriptreact":
		first = "jsx"
	case "ts-vue":
		first = "typescript"
	case "plaintext", "text", "txt":
		first = ""
	}
	if hasRest && first != "" {
		return first + " " + rest
	}
	return first
}

func isHoverThematicBreakLine(line string) bool {
	trimmed := strings.TrimSpace(line)
	if len(trimmed) < 3 {
		return false
	}
	ch := trimmed[0]
	if ch != '-' && ch != '_' && ch != '*' {
		return false
	}
	count := 0
	for i := 0; i < len(trimmed); i++ {
		if trimmed[i] == ch {
			count++
		} else if trimmed[i] != ' ' && trimmed[i] != '\t' {
			return false
		}
	}
	return count >= 3
}

// normalizeHoverMarkdown cleans up cross-LSP Markdown formatting quirks:
// normalizes CRLF, maps LSP-only fence aliases (e.g. typescriptreact -> tsx),
// trims blank lines inside fenced code blocks, and strips stray outer rules.
func normalizeHoverMarkdown(content string) string {
	content = strings.ReplaceAll(content, "\r\n", "\n")
	content = strings.ReplaceAll(content, "\r", "\n")
	lines := strings.Split(content, "\n")

	out := make([]string, 0, len(lines))
	inFence := false
	var fenceChar byte
	fenceLen := 0
	var fenceOpen string
	var fenceBody []string

	flushFence := func(closeLine string) {
		start := 0
		for start < len(fenceBody) && strings.TrimSpace(fenceBody[start]) == "" {
			start++
		}
		end := len(fenceBody)
		for end > start && strings.TrimSpace(fenceBody[end-1]) == "" {
			end--
		}
		out = append(out, fenceOpen)
		out = append(out, fenceBody[start:end]...)
		if closeLine != "" {
			out = append(out, closeLine)
		}
		inFence = false
		fenceChar = 0
		fenceLen = 0
		fenceOpen = ""
		fenceBody = nil
	}

	for _, raw := range lines {
		trimmed := strings.TrimLeft(raw, " \t")
		if !inFence {
			if len(trimmed) >= 3 && (trimmed[0] == '`' || trimmed[0] == '~') {
				ch := trimmed[0]
				n := 0
				for n < len(trimmed) && trimmed[n] == ch {
					n++
				}
				info := trimmed[n:]
				if n >= 3 && (ch == '~' || !strings.ContainsRune(info, '`')) {
					inFence = true
					fenceChar = ch
					fenceLen = n
					lang := normalizeHoverFenceLang(info)
					fenceOpen = strings.Repeat(string(ch), n) + lang
					fenceBody = nil
					continue
				}
			}
			out = append(out, raw)
			continue
		}

		// Inside a fenced code block: check for closing fence.
		if len(trimmed) >= fenceLen && trimmed[0] == fenceChar {
			n := 0
			for n < len(trimmed) && trimmed[n] == fenceChar {
				n++
			}
			if n >= fenceLen && strings.TrimSpace(trimmed[n:]) == "" {
				flushFence(strings.Repeat(string(fenceChar), n))
				continue
			}
		}
		fenceBody = append(fenceBody, raw)
	}
	if inFence {
		flushFence("")
	}

	for len(out) > 0 && (strings.TrimSpace(out[0]) == "" || isHoverThematicBreakLine(out[0])) {
		out = out[1:]
	}
	for len(out) > 0 && (strings.TrimSpace(out[len(out)-1]) == "" || isHoverThematicBreakLine(out[len(out)-1])) {
		out = out[:len(out)-1]
	}
	return strings.Join(out, "\n")
}

// renderLSPHoverMarkdown renders LSP hover Markdown aligned with VS Code:
// editor-matched syntax colors, flush-left code blocks without language headers
// or nested borders, and a compact top-right icon-only copy button on code blocks.
func (a *app) renderLSPHoverMarkdown(content string) {
	a.renderLSPHoverMarkdownOptions(content, true)
}

func (a *app) renderLSPHoverMarkdownOptions(content string, allowCodeCopy bool) {
	content = normalizeHoverMarkdown(content)
	if content == "" {
		return
	}
	p := a.palette()
	var headings [6]markdown.HeadingStyle
	sizes := [6]float32{1.15, 1.1, 1.05, 1.0, 0.95, 0.9}
	for i := range headings {
		headings[i] = markdown.HeadingStyle{
			Size:   sizes[i],
			Weight: s.Semibold,
			Color:  p.bright,
			Top:    0.45,
			Bottom: 0.25,
		}
	}
	theme := &markdown.Theme{
		FontSize:            13,
		CodeFont:            codeFont.Family,
		LineHeight:          1.38,
		CodeLineHeight:      1.38,
		CodeSize:            1.0,
		InlineCodeSize:      0.94,
		Text:                ink,
		Muted:               muted,
		Link:                p.link,
		Strong:              p.bright,
		Code:                p.bright,
		CodeBackground:      p.codeInlineBG,
		Rule:                p.hoverCardDivider,
		BlockSpacing:        0.35,
		Headings:            headings,
		CodeBlockBackground: p.hoverCardBG,
		CodeBlockBorder:     s.RGBA(0, 0, 0, 0),
		CodeBlockPadding:    0.001, // non-zero so markdown.Theme resolve does not fall back to 0.85em
		CodeBlockRadius:     0,
		CodeColors:          hoverMarkdownCodeColorsFor(p.codeTheme),
	}
	opts := &markdown.Options{
		Theme:    theme,
		WrapCode: true,
		CodeBlock: func(b *markdown.CodeBlockView) {
			if !allowCodeCopy {
				b.Body().Style(s.Width(s.Fill))
				return
			}
			ui.Row().Style(s.Width(s.Fill), s.Align(s.Start), s.Gap(8)).Children(func() {
				b.Body().Style(flex, s.MinWidth(0))
				hoverCodeCopyButton(b)
			})
		},
		OnLink: func(dest string) bool {
			a.openHoverLink(dest)
			return true
		},
	}
	a.renderLSPHoverContainer(func() {
		markdown.View(content, opts).Style(s.Width(s.Fill))
	})
}

// renderLSPHoverPlaintext renders plaintext LSP hover payloads with the exact
// same typography, wrapping, and bounds as Markdown hover cards so all language
// servers share a uniform VS Code hover appearance.
func (a *app) renderLSPHoverPlaintext(content string) {
	content = strings.TrimSpace(strings.ReplaceAll(strings.ReplaceAll(content, "\r\n", "\n"), "\r", "\n"))
	if content == "" {
		return
	}
	a.renderLSPHoverContainer(func() {
		ui.Text(content).Selectable().Style(
			s.Width(s.Fill), s.Font(codeFont.Family), s.FontSize(13), s.LineHeight(1.45), s.TextColor(ink),
		)
	})
}

func (a *app) renderLSPHoverContainer(body func()) {
	if a.lsp.hoverInDiagCard {
		ui.Box().Style(s.Width(s.Fill), s.Height(1), a.bg(tpHoverCardDivider))
		ui.Box().Style(s.Width(s.Fill), s.Padding(6, 10), s.MaxWidth(600), s.MaxHeight(360), s.Overflow(s.Scroll)).Children(body)
		return
	}
	ui.Box().Style(s.Width(s.Fill), s.MaxWidth(580), s.MaxHeight(360), s.Overflow(s.Scroll)).Children(body)
}

func (a *app) openHoverLink(dest string) {
	u, err := url.Parse(dest)
	if err != nil {
		return
	}
	switch strings.ToLower(u.Scheme) {
	case "file":
		if path, ok := lsp.URIPath(dest); ok {
			line, col := parseFileLinkFragment(u.Fragment)
			a.openFileAt(path, line, col)
		}
	case "http", "https", "mailto":
		if ui.SafeToOpen(dest) {
			ui.Current().OpenURL(dest)
		}
	}
}

func parseFileLinkFragment(fragment string) (line, col int) {
	f := strings.TrimPrefix(strings.TrimPrefix(fragment, "L"), "l")
	if f == "" {
		return 0, 0
	}
	rowStr, colStr, _ := strings.Cut(f, ",")
	if strings.Contains(rowStr, ":") {
		rowStr, colStr, _ = strings.Cut(rowStr, ":")
	}
	if idx := strings.IndexByte(rowStr, '-'); idx >= 0 {
		rowStr = rowStr[:idx]
	}
	if n, err := strconv.Atoi(rowStr); err == nil && n > 0 {
		line = n
	}
	if n, err := strconv.Atoi(colStr); err == nil && n > 0 {
		col = n
	}
	return line, col
}

// isDefinitionAtOrigin reports whether every resolved target points back to the
// same file and symbol location where Go to Definition was invoked, matching
// VS Code's alternativeDefinitionCommand trigger (falling back to Go to References
// when Cmd+Click / F12 is invoked on a symbol's own definition).
func isDefinitionAtOrigin(docPath string, snap editor.Snapshot, offset int, targets []lspPeekLocation) bool {
	if docPath == "" || len(targets) == 0 || offset < 0 || offset > snap.Len() {
		return false
	}
	originLine := snap.LineOf(offset)
	lineStart := snap.LineStart(originLine)
	rawLine := snap.Line(originLine)
	wordStart, wordEnd := identifierSpanAt(rawLine, offset-lineStart)
	absWordStart := lineStart + wordStart
	absWordEnd := lineStart + wordEnd

	for _, t := range targets {
		if !pathutil.Same(t.path, docPath) {
			return false
		}
		if t.hasOffsets {
			if offset >= t.startOff && offset <= t.endOff {
				continue
			}
			if absWordEnd > absWordStart && t.startOff <= absWordEnd && t.endOff >= absWordStart {
				continue
			}
		}
		if t.line-1 == originLine && absWordEnd > absWordStart {
			if t.col >= 1 {
				// Convert 1-based rune column on the same line to byte offset.
				colOff := 0
				runes := 0
				for i := range rawLine {
					if runes == t.col-1 {
						colOff = i
						break
					}
					runes++
					colOff = len(rawLine)
				}
				if colOff >= wordStart && colOff <= wordEnd {
					continue
				}
			}
		}
		return false
	}
	return true
}

func identifierSpanAt(line string, byteOff int) (start, end int) {
	if byteOff < 0 {
		byteOff = 0
	}
	if byteOff > len(line) {
		byteOff = len(line)
	}
	isWord := func(r rune) bool {
		return r == '_' || r == '$' || isIdentifierRune(r, nil)
	}
	start, end = byteOff, byteOff
	for start > 0 {
		r, sz := utf8.DecodeLastRuneInString(line[:start])
		if !isWord(r) {
			break
		}
		start -= sz
	}
	for end < len(line) {
		r, sz := utf8.DecodeRuneInString(line[end:])
		if !isWord(r) {
			break
		}
		end += sz
	}
	return start, end
}

// goToLSPDefinition handles Cmd+Click / F12 via textDocument/definition,
// falling back to textDocument/references when already on the definition itself
// (matching VS Code's alternativeDefinitionCommand) or to findSameName when no
// LSP server is available or returns empty.
func (a *app) goToLSPDefinition(d *document, offset int, fallbackSameName bool) {
	fallback := func() {
		if fallbackSameName {
			a.findSameName(d.edit, offset)
		} else {
			a.notifyInfo("LSP", loc.LspNoDefinition())
		}
	}
	b, srv, od := a.lsp.readyServerWithCap(d, func(c lsp.ServerCapabilities) bool { return c.Definition })
	if srv == nil {
		fallback()
		return
	}
	snap := d.edit.Buffer.Snapshot()
	if offset < 0 || offset > snap.Len() {
		fallback()
		return
	}
	originLine := snap.LineOf(offset)
	openSnaps := a.openFileSnapshots()
	reg := a.registry()
	peekCache := a.lsp.peekCache
	pos := snapshotOffsetToLSPPosition(snap, offset, srv.caps.PositionEncoding)

	ctx, cancel, gen := a.lsp.startLane(lspLaneDefinition, lspRequestTimeout)
	sess := srv.session
	enc := srv.caps.PositionEncoding
	uri := b.uri
	epoch := a.lsp.epoch
	wake := srv.wake

	go func() {
		defer cancel()
		if err := a.lsp.syncOpenDocLocked(srv, sess, od, snap); err != nil {
			a.lsp.post(func() {
				if a.lsp.laneActive(lspLaneDefinition, gen) && a.lsp.epoch == epoch {
					fallback()
				}
			})
			return
		}
		var raw json.RawMessage
		params := lsp.TextDocumentPositionParams{
			TextDocument: lsp.TextDocumentIdentifier{URI: uri},
			Position:     pos,
		}
		err := sess.Request(ctx, "textDocument/definition", params, &raw)
		var locs []lsp.Location
		if err == nil {
			locs, err = lsp.DecodeLocations(raw)
		}
		var targets []lspPeekLocation
		var preloaded map[string]*editor.Buffer
		if err == nil && len(locs) > 0 {
			targets, preloaded = buildLSPPeekLocations(locs, enc, openSnaps, reg, peekCache)
		}
		a.lsp.post(func() {
			if !a.lsp.laneActive(lspLaneDefinition, gen) || a.lsp.epoch != epoch || srv.wake != wake {
				return
			}
			if err != nil || len(targets) == 0 {
				fallback()
				return
			}
			if isDefinitionAtOrigin(d.path, snap, offset, targets) && srv.caps.References {
				a.findLSPReferencesAt(d, offset)
				return
			}
			a.presentLSPLocations(d, originLine, lspPeekDefinitions, gotoMultipleDefinitions, targets, preloaded)
		})
	}()
}

// goToLSPTypeDefinition queries textDocument/typeDefinition at the current
// caret and navigates or opens an inline peek view according to preferences.
func (a *app) goToLSPTypeDefinition(d *document) {
	if d == nil || d.edit == nil {
		return
	}
	b, srv, od := a.lsp.readyServerWithCap(d, func(c lsp.ServerCapabilities) bool { return c.TypeDefinition })
	if srv == nil {
		a.lspToast(loc.LspNoTypeDefinition())
		return
	}
	snap := d.edit.Buffer.Snapshot()
	offset := d.edit.Cursor()
	if offset < 0 || offset > snap.Len() {
		a.lspToast(loc.LspNoTypeDefinition())
		return
	}
	originLine := snap.LineOf(offset)
	openSnaps := a.openFileSnapshots()
	reg := a.registry()
	peekCache := a.lsp.peekCache
	pos := snapshotOffsetToLSPPosition(snap, offset, srv.caps.PositionEncoding)

	ctx, cancel, gen := a.lsp.startLane(lspLaneTypeDefinition, lspRequestTimeout)
	sess := srv.session
	enc := srv.caps.PositionEncoding
	uri := b.uri
	epoch := a.lsp.epoch
	wake := srv.wake

	go func() {
		defer cancel()
		if err := a.lsp.syncOpenDocLocked(srv, sess, od, snap); err != nil {
			a.lsp.post(func() {
				if a.lsp.laneActive(lspLaneTypeDefinition, gen) && a.lsp.epoch == epoch {
					a.lspToast(loc.LspNoTypeDefinition())
				}
			})
			return
		}
		var raw json.RawMessage
		params := lsp.TextDocumentPositionParams{
			TextDocument: lsp.TextDocumentIdentifier{URI: uri},
			Position:     pos,
		}
		err := sess.Request(ctx, "textDocument/typeDefinition", params, &raw)
		var locs []lsp.Location
		if err == nil {
			locs, err = lsp.DecodeLocations(raw)
		}
		var targets []lspPeekLocation
		var preloaded map[string]*editor.Buffer
		if err == nil && len(locs) > 0 {
			targets, preloaded = buildLSPPeekLocations(locs, enc, openSnaps, reg, peekCache)
		}
		a.lsp.post(func() {
			if !a.lsp.laneActive(lspLaneTypeDefinition, gen) || a.lsp.epoch != epoch || srv.wake != wake {
				return
			}
			if err != nil || len(targets) == 0 {
				a.lspToast(loc.LspNoTypeDefinition())
				return
			}
			a.presentLSPLocations(d, originLine, lspPeekTypeDefinitions, gotoMultipleTypeDefinitions, targets, preloaded)
		})
	}()
}

func (a *app) openLSPLocations(locs []lsp.Location) {
	openSnaps := a.openFileSnapshots()
	targets, preloaded := buildLSPPeekLocations(locs, lsp.PositionEncodingUTF16, openSnaps, a.registry(), a.lsp.peekCache)
	d := a.current()
	originLine := 0
	if d != nil && d.edit != nil {
		originLine = d.edit.Buffer.Snapshot().LineOf(d.edit.Cursor())
	}
	a.presentLSPLocations(d, originLine, lspPeekDefinitions, gotoMultipleDefinitions, targets, preloaded)
}

// formatDocumentWithLSP runs textDocument/formatting and applies the returned
// edits as a single undo step. When done is non-nil (e.g., format-on-save),
// done is always invoked once formatting completes or is skipped.
func (a *app) formatDocumentWithLSP(d *document, done func()) {
	a.formatRangeWithLSP(d, -1, -1, done)
}

// formatRangeWithLSP formats either the whole document (when rangeStart < 0)
// or the selected byte range [rangeStart, rangeEnd). When formatting a
// selection, it uses textDocument/rangeFormatting if supported by the server,
// and falls back to textDocument/formatting filtered strictly to the selected
// line range (e.g., for gopls which only advertises full-document formatting).
func (a *app) formatRangeWithLSP(d *document, rangeStart, rangeEnd int, done func()) {
	finish := func() {
		if done != nil {
			done()
		}
	}
	if d == nil || d.edit == nil || d.edit.ReadOnly || d.saving.Peek() {
		finish()
		return
	}
	isSelection := rangeStart >= 0 && rangeEnd > rangeStart
	var (
		b   *lspModelBinding
		srv *lspManagedServer
		od  *lspOpenDoc
	)
	useRangeMethod := false
	if isSelection {
		b, srv, od = a.lsp.readyServerWithCap(d, func(c lsp.ServerCapabilities) bool { return c.RangeFormatting })
		if srv != nil {
			useRangeMethod = true
		}
	}
	if srv == nil {
		b, srv, od = a.lsp.readyServerWithCap(d, func(c lsp.ServerCapabilities) bool { return c.Formatting })
	}
	if srv == nil {
		if done == nil {
			a.notifyInfo("LSP", loc.LspFormatterUnavailable())
		}
		finish()
		return
	}
	snap := d.edit.Buffer.Snapshot()
	ver := snap.Version()
	snapText := snap.String()
	ind := d.indent.Peek()
	tabSize := ind.Width
	if tabSize <= 0 {
		tabSize = 4
	}
	insertSpaces := ind.Style != editor.IndentTabs

	ctx, cancel, gen := a.lsp.startLane(lspLaneFormat, lspFormatTimeout)
	sess := srv.session
	enc := srv.caps.PositionEncoding
	uri := b.uri
	epoch := a.lsp.epoch
	wake := srv.wake

	go func() {
		defer cancel()
		if err := a.lsp.syncOpenDocLocked(srv, sess, od, snap); err != nil {
			a.lsp.post(func() {
				if done == nil && a.lsp.laneActive(lspLaneFormat, gen) {
					a.notifyError("LSP", loc.LspFormatFailed(err.Error()), "")
				}
				finish()
			})
			return
		}
		opts := lsp.FormattingOptions{
			"tabSize":      tabSize,
			"insertSpaces": insertSpaces,
		}
		var (
			edits []lsp.TextEdit
			err   error
		)
		if useRangeMethod {
			startPos, posErr := lsp.OffsetToPosition(snapText, rangeStart, enc)
			var endPos lsp.Position
			if posErr == nil {
				endPos, posErr = lsp.OffsetToPosition(snapText, rangeEnd, enc)
			}
			if posErr != nil {
				err = posErr
			} else {
				params := lsp.DocumentRangeFormattingParams{
					TextDocument: lsp.TextDocumentIdentifier{URI: uri},
					Range:        lsp.Range{Start: startPos, End: endPos},
					Options:      opts,
				}
				err = sess.Request(ctx, "textDocument/rangeFormatting", params, &edits)
			}
		} else {
			params := lsp.DocumentFormattingParams{
				TextDocument: lsp.TextDocumentIdentifier{URI: uri},
				Options:      opts,
			}
			err = sess.Request(ctx, "textDocument/formatting", params, &edits)
		}

		// When falling back to full-document formatting for a selection, apply
		// the server edits to an off-thread buffer copy and slice the diff
		// strictly to [rangeStart, rangeEnd] so unselected lines never change.
		var filteredEdits []editor.Edit
		useFiltered := false
		if err == nil && isSelection && !useRangeMethod && len(edits) > 0 {
			probe := editor.NewBuffer(snapText)
			if applyErr := applyLSPTextEdits(probe, edits, enc); applyErr == nil {
				filteredEdits = computeFormatSelectionEdits(snapText, probe.String(), rangeStart, rangeEnd)
				useFiltered = true
			} else {
				err = applyErr
			}
		}

		a.lsp.post(func() {
			if !a.lsp.laneActive(lspLaneFormat, gen) || a.lsp.epoch != epoch || srv.wake != wake {
				finish()
				return
			}
			if err != nil {
				if done == nil {
					a.notifyError("LSP", loc.LspFormatFailed(err.Error()), "")
				}
				finish()
				return
			}
			if a.currentViewOf(d) == nil || d.saving.Peek() || d.edit.Buffer.Version() != ver {
				finish()
				return
			}
			stepName := loc.LspFormatDocument()
			if isSelection {
				stepName = loc.FormatSelection()
			}
			if useFiltered {
				if len(filteredEdits) > 0 {
					d.edit.Buffer.Edit(filteredEdits...)
					d.edit.Buffer.NameStep(stepName)
					for _, v := range a.tabs.viewsOf(d) {
						v.refreshBuffer()
					}
					a.lsp.notifyBufferChanged(a, d)
				}
			} else if len(edits) > 0 {
				if applyErr := applyLSPTextEdits(d.edit.Buffer, edits, enc); applyErr != nil {
					if done == nil {
						a.notifyError("LSP", loc.LspFormatFailed(applyErr.Error()), "")
					}
				} else {
					d.edit.Buffer.NameStep(stepName)
					for _, v := range a.tabs.viewsOf(d) {
						v.refreshBuffer()
					}
					a.lsp.notifyBufferChanged(a, d)
				}
			}
			finish()
		})
	}()
}

// jumpDiagnostic navigates to the next or previous diagnostic in the active editor.
func (a *app) jumpDiagnostic(d *document, next bool) {
	if d == nil || d.edit == nil {
		return
	}
	diags := d.edit.Diagnostics()
	if len(diags) == 0 {
		a.notifyInfo("LSP", loc.LspNoProblems())
		return
	}
	slices.SortFunc(diags, func(a, b editor.Diagnostic) int {
		if a.Start != b.Start {
			if a.Start < b.Start {
				return -1
			}
			return 1
		}
		if a.End < b.End {
			return -1
		}
		if a.End > b.End {
			return 1
		}
		return 0
	})
	cursor := d.edit.Cursor()
	target := diags[0]
	if next {
		found := false
		for _, diag := range diags {
			if diag.Start > cursor {
				target = diag
				found = true
				break
			}
		}
		if !found {
			target = diags[0]
		}
	} else {
		found := false
		for i := len(diags) - 1; i >= 0; i-- {
			if diags[i].Start < cursor {
				target = diags[i]
				found = true
				break
			}
		}
		if !found {
			target = diags[len(diags)-1]
		}
	}
	pos := d.edit.Buffer.Pos(target.Start)
	d.edit.GoTo(pos)
	if g, _ := a.tabs.locate(d); g != nil {
		a.nav.record(locationOf(g, d), true)
		g.focus()
	}
}
