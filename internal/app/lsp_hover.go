package app

import (
	"encoding/json"
	"fmt"
	"path/filepath"
	"strconv"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"

	"mte/internal/loc"
	"mte/internal/lsp"
	"mte/internal/pathutil"
)

var (
	hoverCardBG     = themed("#f3f3f3", "#252526")
	hoverCardFooter = themed("#ececec", "#202021")
	hoverCardBorder = themed("#c8c8c8", "#454545")
)

func diagnosticSeverityIcon(sev editor.Severity, size float32) ui.Element {
	switch sev {
	case editor.SeverityError:
		return icon(diagErrorIcon, size).Style(s.TextColor(red))
	case editor.SeverityWarning:
		return icon(diagWarningIcon, size).Style(s.TextColor(amber))
	default:
		return icon(diagInfoIcon, size).Style(s.TextColor(link))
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
	if docHref != "" {
		m.Separator()
		m.Item(loc.LspOpenDocumentation()).OnClick(func() { ui.Current().OpenURL(docHref) })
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

func hoverActionButton(label string, run func()) ui.Element {
	return ui.ButtonBase().KeepFocus().Label(label).
		Style(action, s.Height(22), s.PaddingX(5), s.Radius(3), s.TextColor(link)).
		OnClick(run).Children(func() {
		ui.Text(label).Style(single, s.FontSize(12))
	})
}

// renderEditorHover renders the editor hover popover aligned with VS Code:
// full selectable multi-line diagnostic messages with severity icon, inline
// source/code, related locations, right-click Copy/Copy Message menu, and an
// action footer with View Problem and Copy actions.
func (a *app) renderEditorHover(d *document, panel ui.Element, h *editor.HoverCard) {
	diags := h.Diagnostics()
	if len(diags) == 0 {
		panel.Style(s.Padding(8), s.Gap(6), s.MaxWidth(600),
			s.Background(hoverCardBG), s.BorderWidth(1), s.BorderColor(hoverCardBorder), s.Radius(4))
		if text := h.Text(); text != "" {
			ui.Text(text).Style(s.Font(h.Font().Family), s.FontSize(h.Font().Size), s.TextColor(h.Theme().Text)).Selectable()
		}
		h.Content()
		return
	}

	problems := a.resolveHoverDiagnostics(d, diags)
	panel.Style(s.Padding(0), s.Gap(0), s.MinWidth(260), s.MaxWidth(620),
		s.Background(hoverCardBG), s.BorderWidth(1), s.BorderColor(hoverCardBorder), s.Radius(4), s.Overflow(s.Clip))

	ui.ScrollView().Style(s.Width(s.Fill), s.MaxHeight(320)).Children(func() {
		ui.Column().Style(s.Width(s.Fill)).Children(func() {
			for i, prob := range problems {
				prob := prob
				if i > 0 {
					ui.Box().Style(s.Width(s.Fill), s.Height(1), s.Background(line))
				}
				ui.Row().Style(s.Width(s.Fill), s.Align(s.Start), s.Gap(8), s.Padding(8, 12)).
					ContextMenu(func(m *ui.Menu) {
						a.problemContextMenu(m, []lspProblem{prob}, prob.CodeHref)
					}).Children(func() {
					diagnosticSeverityIcon(prob.Severity, 14).Style(s.MarginTop(2))
					ui.Column().Style(flex, s.MinWidth(0), s.Gap(4)).Children(func() {
						spans := []ui.Span{{Text: prob.Message, Style: s.TextColor(ink)}}
						if meta := formatDiagnosticSourceCode(prob.Source, prob.Code); meta != "" {
							spans = append(spans, ui.Span{Text: "  " + meta, Style: s.TextColor(muted)})
						}
						ui.Spans(spans).Selectable().Style(s.Width(s.Fill), s.FontSize(12.5), s.LineHeight(1.45))

						if prob.CodeHref != "" {
							href := prob.CodeHref
							ui.Row().Style(fixedRow, s.Width(s.Fill)).Children(func() {
								ui.ButtonBase().KeepFocus().Label(href).Tooltip(href).
									Style(action, s.Height(20), s.PaddingX(3), s.Radius(3), s.TextColor(link)).
									OnClick(func() { ui.Current().OpenURL(href) }).
									Children(func() {
										ui.Text(href).Style(single, s.FontSize(11.5))
									})
							})
						}

						if len(prob.Related) > 0 {
							ui.Column().Style(s.Width(s.Fill), s.Gap(3), s.PaddingLeft(8), s.BorderWidth(0, 0, 0, 1), s.BorderColor(line)).Children(func() {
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
													Style(action, s.Height(20), s.PaddingX(3), s.Radius(3), s.TextColor(link)).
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

	ui.Box().Style(s.Width(s.Fill), s.Height(1), s.Background(line))
	ui.Row().Style(fixedRow, s.Width(s.Fill), s.Gap(6), s.Padding(4, 10), s.Background(hoverCardFooter)).Children(func() {
		hoverActionButton(loc.LspViewProblem(), func() {
			a.showProblemInPanel(problems[0])
		})
		hoverActionButton(loc.LspCopyMessage(), func() {
			a.copyProblemMessages(problems)
		})
		hoverActionButton(loc.Copy(), func() {
			a.copyProblems(problems)
		})
	})

	if text := h.Text(); text != "" {
		ui.Box().Style(s.Width(s.Fill), s.Height(1), s.Background(line))
		ui.Box().Style(s.Width(s.Fill), s.Padding(8, 12)).Children(func() {
			ui.Text(text).Style(s.Font(h.Font().Family), s.FontSize(h.Font().Size), s.TextColor(h.Theme().Text)).Selectable()
		})
	}
	h.Content()
}
