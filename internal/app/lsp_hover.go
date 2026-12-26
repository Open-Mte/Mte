package app

import (
	"encoding/json"
	"fmt"
	"path/filepath"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"

	"mte/internal/loc"
	"mte/internal/lsp"
	"mte/internal/pathutil"
)

func (a *app) diagnosticSeverityIcon(sev editor.Severity, size float32) ui.Element {
	switch sev {
	case editor.SeverityError:
		return icon(diagErrorIcon, size).Style(s.TextColor(red))
	case editor.SeverityWarning:
		return icon(diagWarningIcon, size).Style(s.TextColor(s.Palette.Warning))
	default:
		return icon(diagInfoIcon, size).Style(a.fg(tpInfo))
	}
}

func formatDiagnosticSourceCode(source, code string) string {
	source = strings.TrimSpace(source)
	code = strings.TrimSpace(code)
	switch {
	case source != "" && code != "":
		return source + "(" + code + ")"
	case source != "":
		return source
	default:
		return code
	}
}

func formatProblemPosition(line, col int) string {
	return loc.LspProblemPosition(strconv.Itoa(max(1, line)), strconv.Itoa(max(1, col)))
}

func problemBaseKey(item lspProblem) string {
	return fmt.Sprintf("diag:%s:%d:%d:%d:%s:%s:%s",
		item.Path, item.Line, item.Column, item.Severity, item.Source, item.Code, item.Message)
}

func vscodeMarkerSeverity(sev editor.Severity) int {
	switch sev {
	case editor.SeverityError:
		return 8
	case editor.SeverityWarning:
		return 4
	case editor.SeverityInfo:
		return 2
	case editor.SeverityHint:
		return 1
	default:
		return 8
	}
}

type vscodeProblemCopyCode struct {
	Value  string `json:"value"`
	Target string `json:"target"`
}

type vscodeProblemRelatedCopy struct {
	StartLineNumber int    `json:"startLineNumber"`
	StartColumn     int    `json:"startColumn"`
	EndLineNumber   int    `json:"endLineNumber"`
	EndColumn       int    `json:"endColumn"`
	Message         string `json:"message"`
	Resource        string `json:"resource"`
}

type vscodeProblemCopy struct {
	Resource           string                     `json:"resource,omitempty"`
	Owner              string                     `json:"owner,omitempty"`
	Code               any                        `json:"code,omitempty"`
	Severity           int                        `json:"severity"`
	Message            string                     `json:"message"`
	Source             string                     `json:"source,omitempty"`
	StartLineNumber    int                        `json:"startLineNumber"`
	StartColumn        int                        `json:"startColumn"`
	EndLineNumber      int                        `json:"endLineNumber"`
	EndColumn          int                        `json:"endColumn"`
	RelatedInformation []vscodeProblemRelatedCopy `json:"relatedInformation,omitempty"`
}

// formatProblemsCopyJSON formats one or more problems in VS Code's Problems
// panel Copy JSON format so pasting into bug reports or chat matches VS Code.
func formatProblemsCopyJSON(items []lspProblem) string {
	if len(items) == 0 {
		return ""
	}
	entries := make([]vscodeProblemCopy, 0, len(items))
	for _, item := range items {
		resource := item.Path
		if resource == "" {
			resource = item.URI
		}
		endLine := max(item.EndLine, item.Line)
		endCol := item.EndColumn
		if endLine == item.Line && endCol < item.Column {
			endCol = item.Column
		}
		var code any
		if item.Code != "" {
			if item.CodeHref != "" {
				code = vscodeProblemCopyCode{Value: item.Code, Target: item.CodeHref}
			} else {
				code = item.Code
			}
		}
		var related []vscodeProblemRelatedCopy
		if len(item.Related) > 0 {
			related = make([]vscodeProblemRelatedCopy, 0, len(item.Related))
			for _, rel := range item.Related {
				relRes := rel.Path
				if relRes == "" {
					relRes = rel.URI
				}
				rEndLine := max(rel.EndLine, rel.Line)
				rEndCol := rel.EndColumn
				if rEndLine == rel.Line && rEndCol < rel.Column {
					rEndCol = rel.Column
				}
				related = append(related, vscodeProblemRelatedCopy{
					StartLineNumber: max(1, rel.Line),
					StartColumn:     max(1, rel.Column),
					EndLineNumber:   max(1, rEndLine),
					EndColumn:       max(1, rEndCol),
					Message:         rel.Message,
					Resource:        relRes,
				})
			}
		}
		entries = append(entries, vscodeProblemCopy{
			Resource:           resource,
			Owner:              item.Owner,
			Code:               code,
			Severity:           vscodeMarkerSeverity(item.Severity),
			Message:            item.Message,
			Source:             item.Source,
			StartLineNumber:    max(1, item.Line),
			StartColumn:        max(1, item.Column),
			EndLineNumber:      max(1, endLine),
			EndColumn:          max(1, endCol),
			RelatedInformation: related,
		})
	}
	data, err := json.MarshalIndent(entries, "", "\t")
	if err != nil {
		return formatProblemsCopyMessages(items)
	}
	return string(data)
}

func formatProblemsCopyMessages(items []lspProblem) string {
	var parts []string
	for _, item := range items {
		if msg := strings.TrimSpace(item.Message); msg != "" {
			parts = append(parts, msg)
		}
	}
	return strings.Join(parts, "\n")
}

func formatRelatedCopyJSON(rel lspProblemRelated) string {
	resource := rel.Path
	if resource == "" {
		resource = rel.URI
	}
	endLine := max(rel.EndLine, rel.Line)
	endCol := rel.EndColumn
	if endLine == rel.Line && endCol < rel.Column {
		endCol = rel.Column
	}
	entry := vscodeProblemRelatedCopy{
		StartLineNumber: max(1, rel.Line),
		StartColumn:     max(1, rel.Column),
		EndLineNumber:   max(1, endLine),
		EndColumn:       max(1, endCol),
		Message:         rel.Message,
		Resource:        resource,
	}
	data, err := json.MarshalIndent(entry, "", "\t")
	if err != nil {
		return rel.Message
	}
	return string(data)
}

func (a *app) copyProblems(items []lspProblem) {
	if text := formatProblemsCopyJSON(items); text != "" {
		ui.Current().WriteClipboard(text)
	}
}

func (a *app) copyProblemMessages(items []lspProblem) {
	if text := formatProblemsCopyMessages(items); text != "" {
		ui.Current().WriteClipboard(text)
	}
}

func (a *app) problemContextMenu(m *ui.Menu, items []lspProblem, docHref string) {
	a.stylePopupMenu(m)
	m.Item(loc.Copy()).Shortcut(ui.Cmd, ui.KeyC).OnClick(func() { a.copyProblems(items) })
	m.Item(loc.LspCopyMessage()).OnClick(func() { a.copyProblemMessages(items) })
	docHref = strings.TrimSpace(docHref)
	if docHref != "" && ui.SafeToOpen(docHref) {
		m.Separator()
		m.Item(loc.LspOpenDocumentation()).OnClick(func() {
			if ui.SafeToOpen(docHref) {
				ui.Current().OpenURL(docHref)
			}
		})
	}
}

func (a *app) relatedProblemContextMenu(m *ui.Menu, rel lspProblemRelated) {
	a.stylePopupMenu(m)
	m.Item(loc.Copy()).Shortcut(ui.Cmd, ui.KeyC).OnClick(func() {
		if text := formatRelatedCopyJSON(rel); text != "" {
			ui.Current().WriteClipboard(text)
		}
	})
	m.Item(loc.LspCopyMessage()).OnClick(func() {
		if rel.Message != "" {
			ui.Current().WriteClipboard(rel.Message)
		}
	})
}

func (a *app) resolveHoverDiagnostics(d *document, diags []editor.Diagnostic) []lspProblem {
	if len(diags) == 0 {
		return nil
	}
	var candidates []lspProblem
	var path, uri string
	if d != nil {
		path = d.path
		if path != "" {
			uri = lsp.FileURI(path)
			candidates = a.lsp.diagnosticsForPath(path)
		}
	}
	used := make([]bool, len(candidates))
	out := make([]lspProblem, 0, len(diags))
	for _, edDiag := range diags {
		startLine, startCol := 1, 1
		endLine, endCol := 1, 1
		if d != nil && d.edit != nil && d.edit.Buffer != nil {
			sp := d.edit.Buffer.Pos(edDiag.Start)
			ep := d.edit.Buffer.Pos(edDiag.End)
			startLine, startCol = sp.Line+1, sp.Col+1
			endLine, endCol = ep.Line+1, ep.Col+1
		}
		normMsg := normalizeDiagnosticMessage(edDiag.Message)
		best := -1
		bestDist := int(^uint(0) >> 1)
		for i, c := range candidates {
			if used[i] {
				continue
			}
			if c.Severity != edDiag.Severity || c.Source != edDiag.Source || c.Message != normMsg {
				continue
			}
			dl := c.Line - startLine
			if dl < 0 {
				dl = -dl
			}
			dc := c.Column - startCol
			if dc < 0 {
				dc = -dc
			}
			dist := dl*10000 + dc
			if dist < bestDist {
				bestDist = dist
				best = i
			}
		}
		if best >= 0 {
			used[best] = true
			out = append(out, candidates[best])
			continue
		}
		out = append(out, lspProblem{
			Path:      path,
			URI:       uri,
			Owner:     edDiag.Source,
			Line:      startLine,
			Column:    startCol,
			EndLine:   endLine,
			EndColumn: endCol,
			Severity:  edDiag.Severity,
			Message:   normMsg,
			Source:    edDiag.Source,
		})
	}
	return out
}

func (a *app) problemRowKeyFor(target lspProblem) string {
	all, _ := a.lsp.collectProblems()
	seen := make(map[string]int)
	for _, item := range all {
		base := problemBaseKey(item)
		n := seen[base]
		seen[base] = n + 1
		key := fmt.Sprintf("%s#%d", base, n)
		if pathutil.Same(item.Path, target.Path) &&
			item.Line == target.Line &&
			item.Column == target.Column &&
			item.Severity == target.Severity &&
			item.Source == target.Source &&
			item.Code == target.Code &&
			item.Message == target.Message {
			return key
		}
	}
	return fmt.Sprintf("%s#0", problemBaseKey(target))
}

func (a *app) showProblemInPanel(target lspProblem) {
	filter := a.terminals.problemFilter.Peek()
	if (filter == 1 && target.Severity != editor.SeverityError) ||
		(filter == 2 && target.Severity != editor.SeverityWarning) {
		a.terminals.problemFilter.Set(0)
	}
	if target.Path != "" {
		a.lsp.collapsedFiles.Delete(target.Path)
	}
	key := a.problemRowKeyFor(target)
	a.lsp.collapsedProblems.Delete("msg:" + key)
	a.lsp.collapsedProblems.Delete("rel:" + key)
	a.lsp.selectedProblem.Set(key)
	a.showBottomTab(bottomTabProblems)
}

func (a *app) hoverActionButton(label string, shortcut func() string, run func()) ui.Element {
	return ui.ButtonBase().KeepFocus().Label(label).
		Style(fixedRow, s.Justify(s.Center), s.Height(22), a.fg(tpLink), s.Cursor(s.CursorPointer)).
		OnClick(run).Children(func() {
		if shortcut != nil {
			ui.Text(func() string {
				if key := shortcut(); key != "" {
					return label + " (" + key + ")"
				}
				return label
			}).Style(single, s.FontSize(12))
			return
		}
		ui.Text(label).Style(single, s.FontSize(12))
	})
}

const (
	editorHoverHideDelay    = 120 * time.Millisecond
	editorHoverDefaultDelay = 300 * time.Millisecond
)

// editorHoverController tracks pointer-initiated hover cards on a mounted
// document view so moving away within the editor hides stale cards after a
// brief grace period and hovering onto a new symbol refreshes card content
// even when MyGo's popover stays open.
type editorHoverController struct {
	rev           *ui.Signal[int]
	mounted       bool
	hasDiags      bool
	byPointer     bool
	allowTrailing bool
	start         int
	end           int
	overCard      bool
	pointerIn     bool
	lastX, lastY  float32
	lastOff       int
	hideTimer     func()
	rearmTimer    func()
	rearmOff      int
}

func (d *document) ensureHoverController() *editorHoverController {
	if d == nil {
		return nil
	}
	if d.hover == nil {
		d.hover = &editorHoverController{
			rev:     ui.NewSignal(0),
			lastOff: -1,
			rearmOff: -1,
		}
	}
	return d.hover
}

func (hc *editorHoverController) cancelHide() {
	if hc.hideTimer != nil {
		hc.hideTimer()
		hc.hideTimer = nil
	}
}

func (hc *editorHoverController) cancelRearm() {
	if hc.rearmTimer != nil {
		hc.rearmTimer()
		hc.rearmTimer = nil
	}
	hc.rearmOff = -1
}

func (hc *editorHoverController) reset() {
	hc.cancelHide()
	hc.cancelRearm()
	hc.mounted = false
	hc.overCard = false
	hc.pointerIn = false
	hc.lastOff = -1
}

func (hc *editorHoverController) onUnmounted() {
	hc.mounted = false
	hc.overCard = false
	hc.hasDiags = false
	hc.cancelHide()
}

func (hc *editorHoverController) isPointerHover(d *document, offset int) bool {
	if d == nil || d.edit == nil || !hc.pointerIn {
		return false
	}
	off, ok := d.edit.OffsetAt(ui.Point{X: hc.lastX, Y: hc.lastY})
	if !ok {
		return false
	}
	diff := off - offset
	if diff < 0 {
		diff = -diff
	}
	return diff <= 1
}

func (d *document) showManagedHover(start, end int, text string, build func(), byPointer, allowTrailing bool) {
	if d == nil || d.edit == nil {
		return
	}
	hc := d.ensureHoverController()
	hc.cancelHide()
	hc.cancelRearm()
	hc.start = start
	hc.end = end
	hc.byPointer = byPointer
	hc.allowTrailing = allowTrailing
	hc.hasDiags = editorHasDiagnosticsAt(d.edit, start)
	d.edit.ShowHover(start, end, text, build)
	hc.rev.Set(hc.rev.Peek() + 1)
}

func (d *document) hideManagedHover() {
	if d == nil || d.edit == nil || d.hover == nil {
		return
	}
	hc := d.hover
	hc.cancelHide()
	hc.cancelRearm()
	if !hc.mounted {
		return
	}
	hasDiags := hc.hasDiags
	hc.mounted = false
	hc.overCard = false
	hc.hasDiags = false
	if hasDiags {
		d.edit.Run(editor.Cancel)
	} else {
		d.edit.ShowHover(0, 0, "", nil)
	}
}

func (hc *editorHoverController) scheduleHide(c *ui.Context, d *document) {
	if hc == nil || c == nil || d == nil || !hc.mounted || !hc.byPointer || hc.overCard || hc.hideTimer != nil {
		return
	}
	oldStart, oldEnd := hc.start, hc.end
	hc.hideTimer = c.After(editorHoverHideDelay, func() {
		hc.hideTimer = nil
		if !hc.mounted || !hc.byPointer || hc.overCard {
			return
		}
		if hc.pointerIn && d.edit != nil && editorPointInRange(d.edit, hc.lastX, hc.lastY, hc.start, hc.end, hc.allowTrailing) {
			return
		}
		d.hideManagedHover()
		// Closing MyGo's hover clears MyGo's pending armHover timer. If the
		// pointer is already resting on another word inside the editor, arm a
		// follow-up hover request for that new offset.
		if hc.pointerIn && d.edit != nil && !d.edit.NoPointerHover {
			if off, ok := editorPointTextOffset(d.edit, hc.lastX, hc.lastY); ok && (off < oldStart || off > oldEnd) {
				hc.scheduleRearm(c, d, off)
			}
		}
	})
}

func (hc *editorHoverController) scheduleRearm(c *ui.Context, d *document, off int) {
	if hc == nil || c == nil || d == nil || d.edit == nil || d.edit.OnHover == nil {
		return
	}
	hc.cancelRearm()
	delay := d.edit.HoverDelay
	if delay <= 0 {
		delay = editorHoverDefaultDelay
	}
	wait := max(50*time.Millisecond, delay-editorHoverHideDelay)
	hc.rearmOff = off
	ver := d.edit.Buffer.Version()
	hc.rearmTimer = c.After(wait, func() {
		hc.rearmTimer = nil
		target := hc.rearmOff
		hc.rearmOff = -1
		if !hc.pointerIn || d.edit == nil || d.edit.NoPointerHover || d.edit.OnHover == nil {
			return
		}
		if d.edit.Buffer.Version() != ver {
			return
		}
		curOff, ok := editorPointTextOffset(d.edit, hc.lastX, hc.lastY)
		if !ok || curOff != target {
			return
		}
		d.edit.OnHover(editor.HoverRequest{Offset: target, Version: ver})
	})
}

func (d *document) onEditorPointerMove(c *ui.Context, x, y float32) {
	if d == nil || d.edit == nil {
		return
	}
	hc := d.ensureHoverController()
	hc.pointerIn = true
	hc.lastX, hc.lastY = x, y
	if off, ok := editorPointTextOffset(d.edit, x, y); ok {
		if hc.rearmTimer != nil && off != hc.rearmOff {
			hc.cancelRearm()
		}
		hc.lastOff = off
	} else {
		hc.cancelRearm()
		hc.lastOff = -1
	}
	if !hc.mounted || !hc.byPointer {
		return
	}
	if editorPointInRange(d.edit, x, y, hc.start, hc.end, hc.allowTrailing) {
		hc.cancelHide()
		return
	}
	hc.scheduleHide(c, d)
}

func editorHasDiagnosticsAt(st *editor.State, off int) bool {
	if st == nil {
		return false
	}
	for _, diag := range st.Diagnostics() {
		if off >= diag.Start && off <= max(diag.End, diag.Start+1) {
			return true
		}
	}
	return false
}

func editorPointTextOffset(st *editor.State, x, y float32) (int, bool) {
	if st == nil || st.Buffer == nil || x < st.GutterWidth() {
		return -1, false
	}
	off, ok := st.OffsetAt(ui.Point{X: x, Y: y})
	if !ok {
		return -1, false
	}
	r, ok := st.Rect(off)
	if !ok {
		return -1, false
	}
	if y < r.Y || y > r.Y+r.H {
		return -1, false
	}
	snap := st.Buffer.Snapshot()
	line := snap.LineOf(off)
	if off == snap.LineEnd(line) && x > r.X+r.W+10 {
		return -1, false
	}
	return off, true
}

func editorPointInRange(st *editor.State, x, y float32, start, end int, allowTrailing bool) bool {
	if st == nil || st.Buffer == nil || x < st.GutterWidth() {
		return false
	}
	n := st.Buffer.Len()
	start = max(0, min(start, n))
	end = max(start, min(end, n))
	sr, ok1 := st.Rect(start)
	er, ok2 := st.Rect(end)
	if !ok1 || !ok2 {
		return false
	}
	const pad = 4
	if y < sr.Y-2 || y > er.Y+er.H+2 {
		return false
	}
	if sr.Y == er.Y {
		if allowTrailing && start == end {
			return x >= sr.X-pad
		}
		return x >= sr.X-pad && x <= er.X+er.W+pad
	}
	off, ok := st.OffsetAt(ui.Point{X: x, Y: y})
	return ok && off >= start && off <= end
}

func identifierSpanAtOffset(text string, offset int) (int, int) {
	if offset < 0 || offset > len(text) {
		return offset, offset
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
	return start, end
}

// renderEditorHover renders the editor hover popover aligned with VS Code:
// full selectable multi-line diagnostic messages with severity icon, inline
// source/code, related locations, right-click Copy/Copy Message menu, and an
// action footer with View Problem and Copy actions.
func (a *app) renderEditorHover(d *document, panel ui.Element, h *editor.HoverCard) {
	hc := d.ensureHoverController()
	c := ui.Current()
	if hc != nil {
		hc.mounted = true
		ui.OnCleanup(hc.onUnmounted)
	}

	panel.Style(s.Padding(0), s.Gap(0), s.MaxWidth(620),
		a.bg(tpHoverCardBG), s.BorderWidth(1), a.border(tpElevatedBorder), s.Radius(5), s.Overflow(s.Clip),
		s.Shadow(s.BoxShadow{Y: 4, Blur: 14, Color: s.RGBA(0, 0, 0, 0.28)}))

	renderBody := func() {
		diags := h.Diagnostics()
		if hc != nil {
			hc.hasDiags = len(diags) > 0
			rStart, rEnd := h.Range()
			if len(diags) > 0 && (rStart != hc.start || rEnd != hc.end) {
				hc.start, hc.end = rStart, rEnd
				if hc.pointerIn && d != nil && d.edit != nil {
					hc.byPointer = editorPointInRange(d.edit, hc.lastX, hc.lastY, rStart, rEnd, false)
				}
			}
		}
		if len(diags) == 0 {
			if hc != nil && hc.allowTrailing && h.Text() == "" {
				h.Content()
				return
			}
			ui.Column().Style(s.Width(s.Fill), s.Padding(6, 10), s.Gap(6), s.MaxWidth(600)).Children(func() {
				if text := h.Text(); text != "" {
					ui.Text(text).Style(s.Font(h.Font().Family), s.FontSize(h.Font().Size), s.TextColor(h.Theme().Text)).Selectable()
				}
				h.Content()
			})
			return
		}

		problems := a.resolveHoverDiagnostics(d, diags)
		diagStart, diagEnd := diags[0].Start, diags[0].End
		for _, dg := range diags[1:] {
			if dg.Start < diagStart {
				diagStart = dg.Start
			}
			if dg.End > diagEnd {
				diagEnd = dg.End
			}
		}
		ui.Column().Style(s.Width(s.Fill), s.MinWidth(260), s.MaxWidth(620)).Children(func() {
			ui.ScrollView().Style(s.Width(s.Fill), s.MaxHeight(320)).Children(func() {
				ui.Column().Style(s.Width(s.Fill)).Children(func() {
					for i, prob := range problems {
						prob := prob
						if i > 0 {
							ui.Box().Style(s.Width(s.Fill), s.Height(1), a.bg(tpHoverCardDivider))
						}
						ui.Row().Style(s.Width(s.Fill), s.Align(s.Start), s.Gap(7), s.Padding(6, 10)).
							ContextMenu(func(m *ui.Menu) {
								a.problemContextMenu(m, []lspProblem{prob}, prob.CodeHref)
							}).Children(func() {
							a.diagnosticSeverityIcon(prob.Severity, 14).Style(s.AlignSelf(s.Start), s.MarginTop(2))
							ui.Column().Style(flex, s.MinWidth(0), s.Gap(4)).Children(func() {
								source := strings.TrimSpace(prob.Source)
								code := strings.TrimSpace(prob.Code)
								href := strings.TrimSpace(prob.CodeHref)
								safeHref := href != "" && ui.SafeToOpen(href)
								ui.RichText(func() {
									ui.Text(prob.Message).Style(s.TextColor(ink))
									switch {
									case source != "" && code != "":
										ui.Text("  " + source + "(").Style(s.TextColor(muted))
										if safeHref {
											ui.Text(code).Tooltip(href).
												Style(a.fg(tpLink), s.Underline(true), s.Cursor(s.CursorPointer)).
												OnClick(func() {
													if ui.SafeToOpen(href) {
														ui.Current().OpenURL(href)
													}
												})
										} else {
											ui.Text(code).Style(s.TextColor(muted))
										}
										ui.Text(")").Style(s.TextColor(muted))
									case code != "":
										ui.Text("  ").Style(s.TextColor(muted))
										if safeHref {
											ui.Text(code).Tooltip(href).
												Style(a.fg(tpLink), s.Underline(true), s.Cursor(s.CursorPointer)).
												OnClick(func() {
													if ui.SafeToOpen(href) {
														ui.Current().OpenURL(href)
													}
												})
										} else {
											ui.Text(code).Style(s.TextColor(muted))
										}
									case source != "":
										ui.Text("  " + source).Style(s.TextColor(muted))
									}
								}).Selectable().Style(s.Width(s.Fill), s.FontSize(12.5), s.LineHeight(1.4))

								if safeHref && code == "" {
									ui.Row().Style(fixedRow, s.Width(s.Fill)).Children(func() {
										ui.ButtonBase().KeepFocus().Label(href).Tooltip(href).
											Style(action, s.Height(20), s.PaddingX(3), s.Radius(3), a.fg(tpLink)).
											OnClick(func() {
												if ui.SafeToOpen(href) {
													ui.Current().OpenURL(href)
												}
											}).
											Children(func() {
												ui.Text(href).Style(single, s.FontSize(11.5))
											})
									})
								}

								if len(prob.Related) > 0 {
									ui.Column().Style(s.Width(s.Fill), s.Gap(3), s.PaddingLeft(8), s.BorderWidth(0, 0, 0, 1), a.border(tpHoverCardDivider)).Children(func() {
										for _, rel := range prob.Related {
											rel := rel
											relName := filepath.Base(rel.Path)
											if relName == "" || relName == "." {
												relName = rel.URI
											}
											locLabel := relName + formatProblemPosition(rel.Line, rel.Column)
											ui.Row().Style(s.Width(s.Fill), s.Align(s.Start), s.Gap(6)).
												ContextMenu(func(m *ui.Menu) { a.relatedProblemContextMenu(m, rel) }).
												Children(func() {
													if rel.Path != "" {
														ui.ButtonBase().KeepFocus().Label(locLabel).
															Style(action, s.Height(20), s.PaddingX(3), s.Radius(3), a.fg(tpLink)).
															OnClick(func() { a.openFileAt(rel.Path, rel.Line, rel.Column) }).
															Children(func() { ui.Text(locLabel).Style(s.NoWrap(true), s.FontSize(11.5)) })
													} else {
														ui.Text(locLabel).Style(s.NoWrap(true), s.FontSize(11.5), s.TextColor(muted))
													}
													if rel.Message != "" {
														ui.Text(rel.Message).Selectable().Style(flex, s.MinWidth(0), s.FontSize(12), s.LineHeight(1.4), s.TextColor(muted))
													}
												})
										}
									})
								}
							})
						})
					}
				})
			})

			if text := h.Text(); text != "" {
				ui.Box().Style(s.Width(s.Fill), s.Height(1), a.bg(tpHoverCardDivider))
				ui.Box().Style(s.Width(s.Fill), s.Padding(6, 10)).Children(func() {
					ui.Text(text).Style(s.Font(h.Font().Family), s.FontSize(h.Font().Size), s.TextColor(h.Theme().Text)).Selectable()
				})
			}
			prevInDiag := a.lsp.hoverInDiagCard
			a.lsp.hoverInDiagCard = true
			h.Content()
			a.lsp.hoverInDiagCard = prevInDiag

			ui.Box().Style(s.Width(s.Fill), s.Height(1), a.bg(tpHoverCardDivider))
			ui.Row().Style(fixedRow, s.Width(s.Fill), s.Gap(12), s.Padding(3, 10), a.bg(tpHoverCardFooter)).Children(func() {
				a.hoverActionButton(loc.LspViewProblem(), nil, func() {
					a.showProblemInPanel(problems[0])
				})
				if d != nil && d.edit != nil && !d.edit.ReadOnly {
					if _, srv, _ := a.lsp.readyServerWithCap(d, func(c lsp.ServerCapabilities) bool { return c.CodeAction }); srv != nil {
						a.hoverActionButton(loc.LspQuickFix(), func() string { return a.keys.text("workbench.lsp.codeActions") }, func() {
							a.requestLSPCodeActionsAt(d, diagStart, diagEnd, []string{"quickfix"})
						})
					}
				}
				a.hoverActionButton(loc.LspCopyMessage(), nil, func() {
					a.copyProblemMessages(problems)
				})
				a.hoverActionButton(loc.Copy(), nil, func() {
					a.copyProblems(problems)
				})
			})
		})
	}

	wrapper := ui.Box().Style(s.Width(s.Fill))
	if hc != nil {
		wrapper.OnHover(func(in bool) {
			hc.overCard = in
			if in {
				hc.cancelHide()
			} else if hc.byPointer {
				hc.scheduleHide(c, d)
			}
		})
		wrapper.Children(func() {
			ui.DynamicOn(hc.rev.Get, func(_ int) {
				renderBody()
			})
		})
		return
	}
	wrapper.Children(renderBody)
}
