package app

import (
	"encoding/json"
	"fmt"
	"net/url"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
	"github.com/egoist/mygo/ui/markdown"

	"mte/internal/loc"
	"mte/internal/lsp"
)

// requestLSPCompletion queries the document's active language server and merges
// LSP results ahead of local completions. Falls back to localItems when no LSP
// server is ready or the request fails/times out.
func (a *app) requestLSPCompletion(d *document, req editor.CompletionRequest, localItems []editor.Completion) {
	b, srv, od := a.lsp.readyBinding(d)
	if srv == nil || !srv.caps.Completion {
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
	text := snap.String()
	pos, err := lsp.OffsetToPosition(text, req.Offset, srv.caps.PositionEncoding)
	if err != nil {
		d.edit.ShowCompletions(req.Offset-len(req.Prefix), localItems)
		return
	}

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
		if err := a.lsp.syncOpenDocLocked(srv, sess, od, text, req.Version); err != nil {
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
	b, srv, od := a.lsp.readyBinding(d)
	if srv == nil || !srv.caps.Hover {
		return
	}
	snap := d.edit.Buffer.Snapshot()
	if req.Version != snap.Version() || req.Offset < 0 || req.Offset > snap.Len() {
		return
	}
	text := snap.String()
	pos, err := lsp.OffsetToPosition(text, req.Offset, srv.caps.PositionEncoding)
	if err != nil {
		return
	}

	ctx, cancel, gen := a.lsp.startLane(lspLaneHover, lspRequestTimeout)
	sess := srv.session
	enc := srv.caps.PositionEncoding
	uri := b.uri
	epoch := a.lsp.epoch
	wake := srv.wake

	go func() {
		defer cancel()
		if err := a.lsp.syncOpenDocLocked(srv, sess, od, text, req.Version); err != nil {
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
		if content == "" {
			return
		}
		a.lsp.post(func() {
			if !a.lsp.laneActive(lspLaneHover, gen) || a.lsp.epoch != epoch || srv.wake != wake {
				return
			}
			if a.currentViewOf(d) == nil || d.edit.Buffer.Version() != req.Version {
				return
			}
			start, end := req.Offset, req.Offset
			if hover.Range != nil {
				if idx, err := lsp.NewLineIndex(d.edit.Buffer.String()); err == nil {
					if s, err := idx.PositionToOffset(hover.Range.Start, enc); err == nil {
						if e, err := idx.PositionToOffset(hover.Range.End, enc); err == nil && e >= s {
							start, end = s, e
						}
					}
				}
			}
			if isMarkdown {
				d.edit.ShowHover(start, end, "", func() {
					a.renderLSPHoverMarkdown(content)
				})
				return
			}
			d.edit.ShowHover(start, end, content, nil)
		})
	}()
}

func (a *app) renderLSPHoverMarkdown(content string) {
	theme := &markdown.Theme{
		FontSize:            12.5,
		CodeFont:            codeFont.Family,
		LineHeight:          1.45,
		CodeLineHeight:      1.35,
		Text:                ink,
		Muted:               muted,
		Link:                link,
		Strong:              bright,
		Rule:                line,
		BlockSpacing:        0.55,
		CodeBlockBackground: panelBG,
		CodeBlockBorder:     line,
		CodeBlockPadding:    0.5,
		CodeBlockRadius:     4,
	}
	opts := &markdown.Options{
		Theme: theme,
		OnLink: func(dest string) {
			a.openHoverLink(dest)
		},
	}
	ui.Box().Style(s.Width(s.Fill), s.MaxWidth(560), s.MaxHeight(360), s.Overflow(s.Scroll)).Children(func() {
		markdown.View(content, opts).Style(s.Width(s.Fill))
	})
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
		ui.Current().OpenURL(dest)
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

// goToLSPDefinition handles Cmd+Click / F12 via textDocument/definition,
// falling back to findSameName when no LSP server is available or returns empty.
func (a *app) goToLSPDefinition(d *document, offset int, fallbackSameName bool) {
	fallback := func() {
		if fallbackSameName {
			a.findSameName(d.edit, offset)
		} else {
			ui.Current().Toast(loc.LspNoDefinition())
		}
	}
	b, srv, od := a.lsp.readyBinding(d)
	if srv == nil || !srv.caps.Definition {
		fallback()
		return
	}
	snap := d.edit.Buffer.Snapshot()
	if offset < 0 || offset > snap.Len() {
		fallback()
		return
	}
	text := snap.String()
	ver := snap.Version()
	pos, err := lsp.OffsetToPosition(text, offset, srv.caps.PositionEncoding)
	if err != nil {
		fallback()
		return
	}

	ctx, cancel, gen := a.lsp.startLane(lspLaneDefinition, lspRequestTimeout)
	sess := srv.session
	uri := b.uri
	epoch := a.lsp.epoch
	wake := srv.wake

	go func() {
		defer cancel()
		if err := a.lsp.syncOpenDocLocked(srv, sess, od, text, ver); err != nil {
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
		a.lsp.post(func() {
			if !a.lsp.laneActive(lspLaneDefinition, gen) || a.lsp.epoch != epoch || srv.wake != wake {
				return
			}
			if err != nil || len(locs) == 0 {
				fallback()
				return
			}
			a.openLSPLocations(locs)
		})
	}()
}

func (a *app) openLSPLocations(locs []lsp.Location) {
	type resolvedTarget struct {
		path string
		line int
		col  int
	}
	var targets []resolvedTarget
	for _, l := range locs {
		path, ok := lsp.URIPath(l.URI)
		if !ok {
			continue
		}
		targets = append(targets, resolvedTarget{
			path: path,
			line: l.Range.Start.Line + 1,
			col:  l.Range.Start.Character + 1,
		})
	}
	if len(targets) == 0 {
		ui.Current().Toast(loc.LspNoDefinition())
		return
	}
	if len(targets) == 1 {
		t := targets[0]
		a.openFileAt(t.path, t.line, t.col)
		return
	}
	items := make([]pickItem, len(targets))
	for i, t := range targets {
		rel := a.relative(t.path)
		items[i] = pickItem{
			ID:     fmt.Sprintf("%d", i),
			Title:  fmt.Sprintf("%s:%d:%d", filepath.Base(t.path), t.line, t.col),
			Detail: rel,
		}
	}
	a.pick(loc.CmdGoToDefinition(), items, func(id string) {
		for i, t := range targets {
			if fmt.Sprintf("%d", i) == id {
				a.openFileAt(t.path, t.line, t.col)
				return
			}
		}
	})
}

// formatDocumentWithLSP runs textDocument/formatting and applies the returned
// edits as a single undo step. When done is non-nil (e.g., format-on-save),
// done is always invoked once formatting completes or is skipped.
func (a *app) formatDocumentWithLSP(d *document, done func()) {
	finish := func() {
		if done != nil {
			done()
		}
	}
	if d == nil || d.edit == nil || d.edit.ReadOnly || d.saving.Peek() {
		finish()
		return
	}
	b, srv, od := a.lsp.readyBinding(d)
	if srv == nil || !srv.caps.Formatting {
		if done == nil {
			ui.Current().Toast(loc.LspFormatterUnavailable())
		}
		finish()
		return
	}
	snap := d.edit.Buffer.Snapshot()
	text := snap.String()
	ver := snap.Version()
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
		if err := a.lsp.syncOpenDocLocked(srv, sess, od, text, ver); err != nil {
			a.lsp.post(func() {
				if done == nil && a.lsp.laneActive(lspLaneFormat, gen) {
					ui.Current().Toast(loc.LspFormatFailed(err.Error()))
				}
				finish()
			})
			return
		}
		var edits []lsp.TextEdit
		params := lsp.DocumentFormattingParams{
			TextDocument: lsp.TextDocumentIdentifier{URI: uri},
			Options: lsp.FormattingOptions{
				"tabSize":      tabSize,
				"insertSpaces": insertSpaces,
			},
		}
		err := sess.Request(ctx, "textDocument/formatting", params, &edits)
		a.lsp.post(func() {
			if !a.lsp.laneActive(lspLaneFormat, gen) || a.lsp.epoch != epoch || srv.wake != wake {
				finish()
				return
			}
			if err != nil {
				if done == nil {
					ui.Current().Toast(loc.LspFormatFailed(err.Error()))
				}
				finish()
				return
			}
			if a.currentViewOf(d) == nil || d.saving.Peek() || d.edit.Buffer.Version() != ver {
				finish()
				return
			}
			if len(edits) > 0 {
				if applyErr := applyLSPTextEdits(d.edit.Buffer, edits, enc); applyErr != nil {
					if done == nil {
						ui.Current().Toast(loc.LspFormatFailed(applyErr.Error()))
					}
				} else {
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
		ui.Current().Toast(loc.LspNoProblems())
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
