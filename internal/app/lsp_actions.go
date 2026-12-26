package app

import (
	"cmp"
	"encoding/json"
	"slices"
	"strconv"
	"strings"
	"sync"
	"unicode"
	"unicode/utf8"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"

	"mte/internal/loc"
	"mte/internal/lsp"
	"mte/internal/pathutil"
)

type lspRenameState struct {
	doc         *document
	server      *lspManagedServer
	openDoc     *lspOpenDoc
	uri         string
	pos         lsp.Position
	offset      int
	version     uint64
	placeholder string
	inlinePopup bool
}

func (a *app) lspToast(msg string) {
	a.lsp.showToast(a, ui.Toast{Title: msg, Type: "info"})
}

// findLSPReferences queries textDocument/references at the current caret and
// opens an inline peek view (or jumps directly according to preferences).
func (a *app) findLSPReferences(d *document) {
	if d == nil || d.edit == nil {
		return
	}
	a.findLSPReferencesAt(d, d.edit.Cursor())
}

// findLSPReferencesAt queries textDocument/references at offset and opens an
// inline peek view (or jumps directly according to preferences).
func (a *app) findLSPReferencesAt(d *document, offset int) {
	if d == nil || d.edit == nil {
		return
	}
	b, srv, od := a.lsp.readyServerWithCap(d, func(c lsp.ServerCapabilities) bool { return c.References })
	if srv == nil {
		a.lspToast(loc.LspReferencesUnavailable())
		return
	}
	snap := d.edit.Buffer.Snapshot()
	if offset < 0 || offset > snap.Len() {
		return
	}
	originLine := snap.LineOf(offset)
	openSnaps := a.openFileSnapshots()
	reg := a.registry()
	peekCache := a.lsp.peekCache
	pos := snapshotOffsetToLSPPosition(snap, offset, srv.caps.PositionEncoding)

	ctx, cancel, gen := a.lsp.startLane(lspLaneReferences, lspRequestTimeout)
	sess := srv.session
	enc := srv.caps.PositionEncoding
	uri := b.uri
	epoch := a.lsp.epoch
	wake := srv.wake

	go func() {
		defer cancel()
		if err := a.lsp.syncOpenDocLocked(srv, sess, od, snap); err != nil {
			a.lsp.post(func() {
				if a.lsp.laneActive(lspLaneReferences, gen) {
					a.lspToast(loc.LspNoReferences())
				}
			})
			return
		}
		var raw json.RawMessage
		params := lsp.ReferenceParams{
			TextDocument: lsp.TextDocumentIdentifier{URI: uri},
			Position:     pos,
			Context:      lsp.ReferenceContext{IncludeDeclaration: true},
		}
		err := sess.Request(ctx, "textDocument/references", params, &raw)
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
			if !a.lsp.laneActive(lspLaneReferences, gen) || a.lsp.epoch != epoch || srv.wake != wake {
				return
			}
			if err != nil || len(targets) == 0 {
				a.lspToast(loc.LspNoReferences())
				return
			}
			if len(targets) == 1 && isDefinitionAtOrigin(d.path, snap, offset, targets) {
				a.lspToast(loc.LspNoReferences())
				return
			}
			a.presentLSPLocations(d, originLine, lspPeekReferences, gotoMultipleReferences, targets, preloaded)
		})
	}()
}

// startLSPRename prepares a symbol rename via textDocument/prepareRename (when
// supported) and opens the rename dialog pre-populated with the symbol name.
func (a *app) startLSPRename(d *document) {
	if d == nil || d.edit == nil || d.edit.ReadOnly {
		return
	}
	b, srv, od := a.lsp.readyServerWithCap(d, func(c lsp.ServerCapabilities) bool { return c.Rename })
	if srv == nil {
		a.lspToast(loc.LspRenameUnavailable())
		return
	}
	snap := d.edit.Buffer.Snapshot()
	offset := d.edit.Cursor()
	if offset < 0 || offset > snap.Len() {
		return
	}
	ver := snap.Version()
	pos := snapshotOffsetToLSPPosition(snap, offset, srv.caps.PositionEncoding)
	fallbackWord := identifierAtSnapshotOffset(snap, offset)

	if !srv.caps.RenamePrepare {
		a.openLSPRenamePrompt(&lspRenameState{
			doc:         d,
			server:      srv,
			openDoc:     od,
			uri:         b.uri,
			pos:         pos,
			offset:      offset,
			version:     ver,
			placeholder: fallbackWord,
		})
		return
	}

	ctx, cancel, gen := a.lsp.startLane(lspLaneRename, lspRequestTimeout)
	sess := srv.session
	enc := srv.caps.PositionEncoding
	uri := b.uri
	epoch := a.lsp.epoch
	wake := srv.wake

	go func() {
		defer cancel()
		if err := a.lsp.syncOpenDocLocked(srv, sess, od, snap); err != nil {
			a.lsp.post(func() {
				if a.lsp.laneActive(lspLaneRename, gen) {
					a.lspToast(loc.LspRenameFailed(err.Error()))
				}
			})
			return
		}
		var raw json.RawMessage
		params := lsp.TextDocumentPositionParams{
			TextDocument: lsp.TextDocumentIdentifier{URI: uri},
			Position:     pos,
		}
		err := sess.Request(ctx, "textDocument/prepareRename", params, &raw)
		var prep lsp.PrepareRenameResult
		var ok bool
		if err == nil {
			prep, ok, err = lsp.DecodePrepareRename(raw)
		}
		var rangePlaceholder string
		if err == nil && ok && strings.TrimSpace(prep.Placeholder) == "" && prep.Range != nil {
			text := snap.String()
			if idx, idxErr := lsp.NewLineIndex(text); idxErr == nil {
				if s, e1 := idx.PositionToOffset(prep.Range.Start, enc); e1 == nil {
					if e, e2 := idx.PositionToOffset(prep.Range.End, enc); e2 == nil && e > s && e <= len(text) {
						rangePlaceholder = text[s:e]
					}
				}
			}
		}
		a.lsp.post(func() {
			if !a.lsp.laneActive(lspLaneRename, gen) || a.lsp.epoch != epoch || srv.wake != wake {
				return
			}
			if a.currentViewOf(d) == nil || d.edit.Buffer.Version() != ver {
				return
			}
			if err != nil || !ok {
				a.lspToast(loc.LspCannotRenameHere())
				return
			}
			placeholder := strings.TrimSpace(prep.Placeholder)
			if placeholder == "" {
				placeholder = rangePlaceholder
			}
			if placeholder == "" {
				placeholder = fallbackWord
			}
			a.openLSPRenamePrompt(&lspRenameState{
				doc:         d,
				server:      srv,
				openDoc:     od,
				uri:         uri,
				pos:         pos,
				offset:      offset,
				version:     ver,
				placeholder: placeholder,
			})
		})
	}()
}

func (a *app) commitLSPRename(state *lspRenameState, newName string) {
	if state == nil || state.doc == nil || state.server == nil || state.server.session == nil {
		return
	}
	newName = strings.TrimSpace(newName)
	if newName == "" || newName == state.placeholder {
		return
	}
	d := state.doc
	srv := state.server
	od := state.openDoc
	snap := d.edit.Buffer.Snapshot()
	ver := snap.Version()
	if ver != state.version {
		a.lspToast(loc.LspRenameFailed("document changed"))
		return
	}

	ctx, cancel, gen := a.lsp.startLane(lspLaneRename, lspFormatTimeout)
	sess := srv.session
	enc := srv.caps.PositionEncoding
	uri := state.uri
	pos := state.pos
	epoch := a.lsp.epoch
	wake := srv.wake

	go func() {
		defer cancel()
		if err := a.lsp.syncOpenDocLocked(srv, sess, od, snap); err != nil {
			a.lsp.post(func() {
				if a.lsp.laneActive(lspLaneRename, gen) {
					a.lspToast(loc.LspRenameFailed(err.Error()))
				}
			})
			return
		}
		var edit lsp.WorkspaceEdit
		params := lsp.RenameParams{
			TextDocument: lsp.TextDocumentIdentifier{URI: uri},
			Position:     pos,
			NewName:      newName,
		}
		err := sess.Request(ctx, "textDocument/rename", params, &edit)
		a.lsp.post(func() {
			if !a.lsp.laneActive(lspLaneRename, gen) || a.lsp.epoch != epoch || srv.wake != wake {
				return
			}
			if err != nil {
				a.lspToast(loc.LspRenameFailed(err.Error()))
				return
			}
			summary, applyErr := a.applyLSPWorkspaceEdit(edit, enc, srv.spec.root)
			if applyErr != nil {
				a.lspToast(loc.LspRenameFailed(applyErr.Error()))
				return
			}
			if summary.FilesChanged == 0 {
				a.lspToast(loc.LspCannotRenameHere())
				return
			}
			a.lspToast(loc.LspRenamedSummary(strconv.Itoa(summary.FilesChanged), strconv.Itoa(summary.EditsApplied)))
		})
	}()
}

// openLSPRenamePrompt opens a VS Code-style inline rename box anchored directly
// below the caret via ShowPopup when a live window is mounted, falling back to
// the centered dialog state in headless tests.
func (a *app) openLSPRenamePrompt(state *lspRenameState) {
	if state == nil || state.doc == nil || state.doc.edit == nil {
		return
	}
	if a.win == nil {
		a.lsp.renameDialog.Set(state)
		return
	}
	state.inlinePopup = true
	a.lsp.renameDialog.Set(state)
	d := state.doc
	d.edit.ShowPopup(state.offset, func(panel ui.Element) {
		draft := ui.NewSignal(state.placeholder)
		closePopup := func() {
			d.edit.ClosePopup()
			if a.lsp.renameDialog.Peek() == state {
				a.lsp.renameDialog.Set(nil)
			}
			a.activeEditor().Focus()
		}
		submit := func() {
			next := strings.TrimSpace(draft.Peek())
			closePopup()
			if next != "" && next != state.placeholder {
				a.commitLSPRename(state, next)
			}
		}
		panel.Style(
			s.Width(280), s.Padding(8), s.Gap(6), s.Radius(4),
			a.bg(tpHoverCardBG), s.BorderWidth(1), a.border(tpElevatedBorder),
			s.Shadow(s.BoxShadow{Y: 4, Blur: 16, Color: s.RGBA(0, 0, 0, 0.22)}),
		)
		ui.Column().Style(s.Width(s.Fill), s.Gap(5)).
			OnShortcut(0, ui.KeyEscape, closePopup).Children(func() {
			in := ui.TextInputBase(draft).Placeholder(loc.LspRenamePlaceholder()).OnSubmit(submit)
			in.Label(loc.LspRenameSymbol()).FocusRing(false).Style(a.themeStyle(tpPickInput), s.Height(25), s.Font("monospace"))
			in.Focus()
			ui.Text(loc.LspRenameInlineHint()).Style(s.FontSize(11), s.TextColor(pickMuted))
		})
	})
}

// renameDialogView renders the centered symbol rename prompt as fallback when
// inline editor popups are unavailable.
func (a *app) renameDialogView() {
	ui.DynamicOn(a.lsp.renameDialog.Get, func(state *lspRenameState) {
		if state == nil || state.inlinePopup {
			return
		}
		open := ui.NewSignal(true)
		draft := ui.NewSignal(state.placeholder)
		submit := func() {
			next := strings.TrimSpace(draft.Peek())
			open.Set(false)
			if next != "" && next != state.placeholder {
				a.commitLSPRename(state, next)
			}
		}
		quickPickPanel(open, loc.LspRenameSymbol(), func() {
			ui.Column().Style(s.Width(s.Fill), s.Padding(10), s.Gap(8)).
				OnShortcut(0, ui.KeyEscape, func() { open.Set(false) }).Children(func() {
				ui.Text(loc.LspRenamePrompt()).Style(s.FontSize(12), s.TextColor(pickMuted))
				in := ui.TextInputBase(draft).Placeholder(loc.LspRenamePlaceholder()).OnSubmit(submit)
				in.Label(loc.LspRenameSymbol()).FocusRing(false).Style(a.themeStyle(tpPickInput), s.Font("monospace"))
				in.Focus()
				ui.Row().Style(fixedRow, s.Width(s.Fill), s.Gap(8)).Children(func() {
					ui.Box().Style(flex)
					ui.PrimaryButton(loc.LspRenameSymbol()).Style(s.Height(26), s.PaddingX(12), s.Radius(3)).OnClick(submit)
					ui.Button(loc.Cancel()).Style(s.Height(26), s.PaddingX(10), s.Radius(3)).OnClick(func() { open.Set(false) })
				})
			})
		})
		ui.Watch(open.Get, func(shown, _ bool) {
			if !shown && a.lsp.renameDialog.Peek() == state {
				a.lsp.renameDialog.Set(nil)
				if !a.confirm.Peek() && !a.scm.dialogOpen() {
					a.activeEditor().Focus()
				}
			}
		})
	})
}

type lspCodeActionCandidate struct {
	server *lspManagedServer
	action lsp.CodeAction
}

// requestLSPCodeActions queries textDocument/codeAction at the current
// selection across all ready language servers for d (primary + auxiliary
// linters such as oxlint/ruff) and displays a quick-pick list of fixes and
// refactorings.
func (a *app) requestLSPCodeActions(d *document) {
	if d == nil || d.edit == nil || d.edit.ReadOnly {
		return
	}
	sel := d.edit.Selection()
	a.requestLSPCodeActionsAt(d, sel.Start(), sel.End(), nil)
}

// requestLSPCodeActionsAt queries textDocument/codeAction for the buffer range
// [startOff, endOff] (optionally filtered by LSP code action kinds in only)
// and anchors the resulting popup at startOff.
func (a *app) requestLSPCodeActionsAt(d *document, startOff, endOff int, only []string) {
	if d == nil || d.edit == nil || d.edit.ReadOnly {
		return
	}
	var targets []lspReadyTarget
	for _, t := range a.lsp.readyServersFor(d) {
		if t.server.caps.CodeAction {
			targets = append(targets, t)
		}
	}
	if len(targets) == 0 {
		a.lspToast(loc.LspNoCodeActions())
		return
	}
	snap := d.edit.Buffer.Snapshot()
	ver := snap.Version()
	startOff = max(0, min(startOff, snap.Len()))
	endOff = max(startOff, min(endOff, snap.Len()))
	onlyCopy := slices.Clone(only)

	ctx, cancel, gen := a.lsp.startLane(lspLaneCodeAction, lspRequestTimeout)
	epoch := a.lsp.epoch

	// Snapshot per-server request payloads on the UI thread.
	type serverQuery struct {
		target lspReadyTarget
		params lsp.CodeActionParams
		wake   uint64
	}
	var queries []serverQuery
	for _, t := range targets {
		enc := t.server.caps.PositionEncoding
		sPos := snapshotOffsetToLSPPosition(snap, startOff, enc)
		ePos := snapshotOffsetToLSPPosition(snap, endOff, enc)
		reqRange := lsp.Range{Start: sPos, End: ePos}
		var overlapping []lsp.Diagnostic
		for diagURI, diags := range t.server.diagnostics {
			diagPath, ok := lsp.URIPath(diagURI)
			if !ok || !pathutil.Same(diagPath, d.path) {
				continue
			}
			for _, diag := range diags {
				if lspRangesOverlap(diag.Range, reqRange) {
					overlapping = append(overlapping, diag)
				}
			}
		}
		if overlapping == nil {
			overlapping = []lsp.Diagnostic{}
		}
		queries = append(queries, serverQuery{
			target: t,
			wake:   t.server.wake,
			params: lsp.CodeActionParams{
				TextDocument: lsp.TextDocumentIdentifier{URI: t.binding.uri},
				Range:        reqRange,
				Context: lsp.CodeActionContext{
					Diagnostics: overlapping,
					Only:        onlyCopy,
					TriggerKind: 1,
				},
			},
		})
	}
	if len(queries) == 0 {
		cancel()
		return
	}

	go func() {
		defer cancel()
		var (
			mu         sync.Mutex
			wg         sync.WaitGroup
			candidates []lspCodeActionCandidate
		)
		for _, q := range queries {
			q := q
			wg.Add(1)
			go func() {
				defer wg.Done()
				sess := q.target.server.session
				if err := a.lsp.syncOpenDocLocked(q.target.server, sess, q.target.openDoc, snap); err != nil {
					return
				}
				var raw json.RawMessage
				if err := sess.Request(ctx, "textDocument/codeAction", q.params, &raw); err != nil {
					return
				}
				actions, err := lsp.DecodeCodeActions(raw)
				if err != nil || len(actions) == 0 {
					return
				}
				mu.Lock()
				for _, act := range actions {
					candidates = append(candidates, lspCodeActionCandidate{
						server: q.target.server,
						action: act,
					})
				}
				mu.Unlock()
			}()
		}
		wg.Wait()

		// Preferred actions first, then quickfix before refactor/source.
		slices.SortStableFunc(candidates, func(x, y lspCodeActionCandidate) int {
			if x.action.IsPreferred != y.action.IsPreferred {
				if x.action.IsPreferred {
					return -1
				}
				return 1
			}
			return cmp.Compare(codeActionKindRank(x.action.Kind), codeActionKindRank(y.action.Kind))
		})

		a.lsp.post(func() {
			if !a.lsp.laneActive(lspLaneCodeAction, gen) || a.lsp.epoch != epoch {
				return
			}
			if a.currentViewOf(d) == nil || d.edit.Buffer.Version() != ver {
				return
			}
			if len(candidates) == 0 {
				a.lspToast(loc.LspNoCodeActions())
				return
			}
			if a.win != nil {
				a.showLSPCodeActionsPopup(d, startOff, candidates)
				return
			}
			items := make([]pickItem, len(candidates))
			for i, cand := range candidates {
				detail := cand.server.spec.name
				if cand.action.Kind != "" {
					detail = cand.action.Kind + " · " + detail
				}
				items[i] = pickItem{
					ID:     strconv.Itoa(i),
					Title:  cand.action.Title,
					Detail: detail,
				}
			}
			a.pick(loc.LspCodeActions(), items, func(id string) {
				if idx, convErr := strconv.Atoi(id); convErr == nil && idx >= 0 && idx < len(candidates) {
					a.executeLSPCodeAction(candidates[idx])
				}
			})
		})
	}()
}

// showLSPCodeActionsPopup presents VS Code-style Quick Fix / Code Actions
// anchored directly below offset with keyboard navigation.
func (a *app) showLSPCodeActionsPopup(d *document, offset int, candidates []lspCodeActionCandidate) {
	if d == nil || d.edit == nil || len(candidates) == 0 {
		return
	}
	d.hideManagedHover()
	d.edit.ShowPopup(offset, func(panel ui.Element) {
		selected := ui.NewSignal(0)
		closePopup := func() {
			d.edit.ClosePopup()
			a.activeEditor().Focus()
		}
		choose := func(idx int) {
			if idx < 0 || idx >= len(candidates) {
				return
			}
			closePopup()
			a.executeLSPCodeAction(candidates[idx])
		}
		panel.Style(
			s.MinWidth(280), s.MaxWidth(460), s.Padding(4, 0), s.Radius(4), s.Overflow(s.Clip),
			a.bg(tpHoverCardBG), s.BorderWidth(1), a.border(tpElevatedBorder),
			s.Shadow(s.BoxShadow{Y: 4, Blur: 16, Color: s.RGBA(0, 0, 0, 0.24)}),
		)
		var box ui.Element
		ui.Column().Ref(&box).Focusable().FocusRing(false).Style(s.Width(s.Fill)).
			OnKey(func(k ui.KeyEvent) bool {
				if k.Mods != 0 {
					return false
				}
				switch k.Key {
				case ui.KeyEscape:
					closePopup()
					return true
				case ui.KeyDown:
					selected.Update(func(i int) int { return (i + 1) % len(candidates) })
					return true
				case ui.KeyUp:
					selected.Update(func(i int) int { return (i - 1 + len(candidates)) % len(candidates) })
					return true
				case ui.KeyEnter:
					choose(selected.Peek())
					return true
				}
				return false
			}).Children(func() {
			ui.ScrollView().Style(s.Width(s.Fill), s.MaxHeight(240)).Children(func() {
				ui.Column().Style(s.Width(s.Fill)).Children(func() {
					for i, cand := range candidates {
						idx, cand := i, cand
						isSel := func() bool { return selected.Get() == idx }
						detail := cand.server.spec.name
						if cand.action.Kind != "" {
							detail = cand.action.Kind + " · " + detail
						}
						ui.ButtonBase().KeepFocus().Label(cand.action.Title).
							Style(fixedRow, s.Width(s.Fill), s.MinHeight(26), s.Padding(4, 10), s.Gap(8),
								s.Justify(s.Start), a.themeStyle(tpHoverBG),
								s.When(isSel, s.Background(pickSelected))).
							OnHover(func(on bool) {
								if on {
									selected.Set(idx)
								}
							}).
							OnClick(func() { choose(idx) }).
							Children(func() {
								titleStyle := s.Of(single, flex, s.FontSize(12.5), s.TextColor(ink))
								if cand.action.IsPreferred {
									titleStyle = s.Of(titleStyle, s.FontWeight(s.Semibold), s.TextColor(pickStrong))
								}
								ui.Text(cand.action.Title).Style(titleStyle)
								ui.Text(detail).Style(single, s.FontSize(11), s.TextColor(pickMuted))
							})
					}
				})
			})
		})
		box.Focus()
	})
}

// appendLSPEditorMenu appends standard VS Code-ordered LSP navigation and
// refactoring items to an editor context menu when ready servers exist.
func (a *app) appendLSPEditorMenu(m *ui.Menu, d *document) bool {
	if a == nil || d == nil || d.edit == nil {
		return false
	}
	var hasDef, hasTypeDef, hasRef, hasRename, hasFormat bool
	for _, t := range a.lsp.readyServersFor(d) {
		c := t.server.caps
		hasDef = hasDef || c.Definition
		hasTypeDef = hasTypeDef || c.TypeDefinition
		hasRef = hasRef || c.References
		hasRename = hasRename || c.Rename
		hasFormat = hasFormat || c.Formatting || c.RangeFormatting
	}
	if !hasFormat && !d.edit.ReadOnly {
		if langID := a.documentFormatLangID(d); langID != "" {
			if cmd, ok := lookupFormatCommand(a.effectiveFormatConfig().Commands, langID); ok && !strings.EqualFold(strings.TrimSpace(cmd), "off") {
				hasFormat = true
			}
		}
	}
	if !hasDef && !hasTypeDef && !hasRef && !hasRename && !hasFormat {
		return false
	}
	navAdded := false
	if hasDef {
		m.Item(loc.CmdGoToDefinition()).Shortcut(0, ui.KeyF12).OnClick(func() {
			a.goToLSPDefinition(d, d.edit.Cursor(), false)
		})
		navAdded = true
	}
	if hasTypeDef {
		m.Item(loc.LspGoToTypeDefinition()).OnClick(func() {
			a.goToLSPTypeDefinition(d)
		})
		navAdded = true
	}
	if hasRef {
		a.scopedMenuItem(m, loc.LspFindReferences(), "workbench.lsp.references").OnClick(func() {
			a.findLSPReferences(d)
		})
		navAdded = true
	}
	if !d.edit.ReadOnly && (hasRename || hasFormat) {
		if navAdded {
			m.Separator()
		}
		if hasRename {
			a.scopedMenuItem(m, loc.LspRenameSymbol(), "workbench.lsp.rename").OnClick(func() {
				a.startLSPRename(d)
			})
		}
		if hasFormat {
			m.Item(loc.LspFormatDocument()).OnClick(func() {
				a.formatDocument(d, nil)
			})
			if sel := d.edit.Selection(); sel.Start() != sel.End() {
				m.Item(loc.FormatSelection()).OnClick(func() {
					a.formatSelection(d)
				})
			}
		}
	}
	return true
}

func codeActionKindRank(kind string) int {
	switch {
	case strings.HasPrefix(kind, "quickfix"):
		return 0
	case strings.HasPrefix(kind, "refactor"):
		return 1
	case strings.HasPrefix(kind, "source"):
		return 2
	default:
		return 3
	}
}

func (a *app) executeLSPCodeAction(cand lspCodeActionCandidate) {
	srv := cand.server
	if srv == nil || srv.session == nil || srv.state != lspStateReady {
		return
	}
	act := cand.action
	sess := srv.session
	enc := srv.caps.PositionEncoding
	epoch := a.lsp.epoch
	wake := srv.wake

	applyAction := func(resolved lsp.CodeAction) {
		if resolved.Edit != nil {
			if _, err := a.applyLSPWorkspaceEdit(*resolved.Edit, enc, srv.spec.root); err != nil {
				a.lspToast(loc.LspCodeActionFailed(err.Error()))
				return
			}
		}
		if resolved.Command != nil && resolved.Command.Command != "" {
			cmd := *resolved.Command
			ctx, cancel, _ := a.lsp.startLane(lspLaneCodeAction, lspFormatTimeout)
			go func() {
				defer cancel()
				params := lsp.ExecuteCommandParams{
					Command:   cmd.Command,
					Arguments: cmd.Arguments,
				}
				var ignored json.RawMessage
				if err := sess.Request(ctx, "workspace/executeCommand", params, &ignored); err != nil {
					a.lsp.post(func() {
						if a.lsp.epoch == epoch && srv.wake == wake {
							a.lspToast(loc.LspCodeActionFailed(err.Error()))
						}
					})
				}
			}()
		}
	}

	if act.Edit == nil && act.Command == nil && srv.caps.CodeActionResolve && len(act.Raw) > 0 {
		ctx, cancel, gen := a.lsp.startLane(lspLaneCodeAction, lspRequestTimeout)
		go func() {
			defer cancel()
			var resolved lsp.CodeAction
			err := sess.Request(ctx, "codeAction/resolve", act.Raw, &resolved)
			a.lsp.post(func() {
				if !a.lsp.laneActive(lspLaneCodeAction, gen) || a.lsp.epoch != epoch || srv.wake != wake {
					return
				}
				if err != nil {
					a.lspToast(loc.LspCodeActionFailed(err.Error()))
					return
				}
				applyAction(resolved)
			})
		}()
		return
	}
	applyAction(act)
}

// requestLSPSignatureHelp queries textDocument/signatureHelp and renders the
// active function signature and parameter hint in the editor hover card.
func (a *app) requestLSPSignatureHelp(d *document, triggerKind int, triggerChar string) {
	if d == nil || d.edit == nil {
		return
	}
	b, srv, od := a.lsp.readyServerWithCap(d, func(c lsp.ServerCapabilities) bool { return c.SignatureHelp })
	if srv == nil {
		if triggerKind == lsp.SignatureHelpTriggerInvoked {
			a.lspToast(loc.LspNoSignatureHelp())
		}
		return
	}
	snap := d.edit.Buffer.Snapshot()
	offset := d.edit.Cursor()
	if offset < 0 || offset > snap.Len() {
		return
	}
	ver := snap.Version()
	pos := snapshotOffsetToLSPPosition(snap, offset, srv.caps.PositionEncoding)

	ctx, cancel, gen := a.lsp.startLane(lspLaneSignature, lspRequestTimeout)
	sess := srv.session
	uri := b.uri
	epoch := a.lsp.epoch
	wake := srv.wake

	go func() {
		defer cancel()
		if err := a.lsp.syncOpenDocLocked(srv, sess, od, snap); err != nil {
			return
		}
		var help lsp.SignatureHelp
		params := lsp.SignatureHelpParams{
			TextDocument: lsp.TextDocumentIdentifier{URI: uri},
			Position:     pos,
			Context: &lsp.SignatureHelpContext{
				TriggerKind:      triggerKind,
				TriggerCharacter: triggerChar,
			},
		}
		if err := sess.Request(ctx, "textDocument/signatureHelp", params, &help); err != nil {
			return
		}
		md := lsp.FormatSignatureHelpMarkdown(help)
		if md == "" {
			if triggerKind == lsp.SignatureHelpTriggerInvoked {
				a.lsp.post(func() {
					if a.lsp.laneActive(lspLaneSignature, gen) {
						a.lspToast(loc.LspNoSignatureHelp())
					}
				})
			}
			return
		}
		a.lsp.post(func() {
			if !a.lsp.laneActive(lspLaneSignature, gen) || a.lsp.epoch != epoch || srv.wake != wake {
				return
			}
			if a.currentViewOf(d) == nil || d.edit.Buffer.Version() != ver {
				return
			}
			d.showManagedHover(offset, offset, "", func() {
				a.renderLSPHoverMarkdownOptions(md, false)
			}, false, false)
		})
	}()
}

// maybeAutoTriggerSignatureHelp checks whether the character just typed before
// the caret matches any ready server's SignatureHelpTriggerChars (e.g. '(', ',').
func (a *app) maybeAutoTriggerSignatureHelp(d *document) {
	if d == nil || d.edit == nil || d.edit.ReadOnly {
		return
	}
	_, srv, _ := a.lsp.readyServerWithCap(d, func(c lsp.ServerCapabilities) bool {
		return c.SignatureHelp && (len(c.SignatureHelpTriggerChars) > 0 || len(c.SignatureHelpRetriggerChars) > 0)
	})
	if srv == nil {
		return
	}
	snap := d.edit.Buffer.Snapshot()
	offset := d.edit.Cursor()
	if offset <= 0 || offset > snap.Len() {
		return
	}
	r, _ := utf8.DecodeLastRuneInString(snap.Slice(max(0, offset-utf8.UTFMax), offset))
	ch := string(r)
	if slices.Contains(srv.caps.SignatureHelpTriggerChars, ch) || slices.Contains(srv.caps.SignatureHelpRetriggerChars, ch) {
		a.requestLSPSignatureHelp(d, lsp.SignatureHelpTriggerCharacter, ch)
	}
}

func lspRangesOverlap(a, b lsp.Range) bool {
	if a.End.Line < b.Start.Line || (a.End.Line == b.Start.Line && a.End.Character < b.Start.Character) {
		return false
	}
	if b.End.Line < a.Start.Line || (b.End.Line == a.Start.Line && b.End.Character < a.Start.Character) {
		return false
	}
	return true
}

func identifierAtOffset(text string, offset int) string {
	if offset < 0 || offset > len(text) {
		return ""
	}
	isWord := func(r rune) bool {
		return r == '_' || r == '$' || unicode.IsLetter(r) || unicode.IsDigit(r)
	}
	start := offset
	for start > 0 {
		r, sz := utf8.DecodeLastRuneInString(text[:start])
		if !isWord(r) {
			break
		}
		start -= sz
	}
	end := offset
	for end < len(text) {
		r, sz := utf8.DecodeRuneInString(text[end:])
		if !isWord(r) {
			break
		}
		end += sz
	}
	return text[start:end]
}
