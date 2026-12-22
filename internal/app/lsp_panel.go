package app

import (
	"fmt"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"

	"mte/internal/loc"
	"mte/internal/settings"
)

type bottomPanelTab int

const (
	bottomTabTerminal bottomPanelTab = iota
	bottomTabProblems
	bottomTabOutput
)

var (
	diagErrorIcon   = glyph(`<circle cx="12" cy="12" r="9"/><path d="m15 9-6 6m0-6 6 6"/>`)
	diagWarningIcon = glyph(`<path d="M10.3 3.9 1.8 18.4A2 2 0 0 0 3.5 21h17a2 2 0 0 0 1.7-2.6L13.7 3.9a2 2 0 0 0-3.4 0ZM12 9v4m0 4h.01"/>`)
	diagInfoIcon    = glyph(`<circle cx="12" cy="12" r="9"/><path d="M12 16v-4m0-4h.01"/>`)
	diagUpIcon      = glyph(`<path d="M5 15l7-7 7 7"/>`)
	lspStatusIcon   = glyph(`<path d="M13 2 3 14h7l-1 8 10-12h-7l1-8Z"/>`)
)

func (a *app) showBottomTab(tab bottomPanelTab) {
	p := &a.terminals
	p.tab.Set(tab)
	p.visible.Set(true)
	if tab == bottomTabTerminal && p.active.Peek() == nil && p.pending == nil {
		a.newTerminal()
	}
}

func (a *app) toggleProblemsPanel() {
	p := &a.terminals
	if p.visible.Peek() && p.tab.Peek() == bottomTabProblems {
		a.hideTerminal()
		return
	}
	a.showBottomTab(bottomTabProblems)
}

// statusDiagnostics renders VS Code's left-side error & warning counter button.
func (a *app) statusDiagnostics() {
	ui.Show(func() bool {
		return a.lsp.enabled(a)
	}, func() {
		ui.ButtonBase().Style(statusAction, s.Gap(6)).
			Label(loc.LspProblems()).Tooltip(loc.LspProblems()).KeepFocus().
			OnClick(a.toggleProblemsPanel).Children(func() {
			ui.Row().Style(fixedRow, s.Gap(3)).Children(func() {
				icon(diagErrorIcon, 13).Style(s.TextColor(func() s.Color {
					a.lsp.diagRevision.Get()
					errs, _ := a.lsp.diagnosticsCounts()
					if errs > 0 {
						return red
					}
					return muted
				}))
				ui.Text(func() string {
					a.lsp.diagRevision.Get()
					errs, _ := a.lsp.diagnosticsCounts()
					return strconv.Itoa(errs)
				}).Style(s.NoWrap(true))
			})
			ui.Row().Style(fixedRow, s.Gap(3)).Children(func() {
				icon(diagWarningIcon, 13).Style(s.TextColor(func() s.Color {
					a.lsp.diagRevision.Get()
					_, warns := a.lsp.diagnosticsCounts()
					if warns > 0 {
						return amber
					}
					return muted
				}))
				ui.Text(func() string {
					a.lsp.diagRevision.Get()
					_, warns := a.lsp.diagnosticsCounts()
					return strconv.Itoa(warns)
				}).Style(s.NoWrap(true))
			})
		})
	})
}

// statusLSP renders the VS Code-style language server status indicator on the
// right side of the status bar next to the language mode selector.
func (a *app) statusLSP(d *document) {
	ui.Show(func() bool {
		a.lsp.revision.Get()
		st := a.lsp.statusFor(a, d)
		return st.enabled && (st.server != nil || st.missingCmd != "" || st.needsApproval || st.projectDisabled || st.install != nil || st.unsupportedReason != "")
	}, func() {
		ui.ButtonBase().Style(statusAction, s.Gap(4)).
			Label(loc.LspStatus()).
			Tooltip(func() string {
				a.lsp.revision.Get()
				return a.lspStatusTooltip(d)
			}).
			KeepFocus().
			OnClick(func() { a.pickLSPAction(d) }).
			Children(func() {
				icon(lspStatusIcon, 13).Style(s.TextColor(func() s.Color {
					a.lsp.revision.Get()
					st := a.lsp.statusFor(a, d)
					switch {
					case st.missingCmd != "" || st.state == lspStateError || st.needsApproval || st.install != nil || st.unsupportedReason != "":
						return amber
					case st.server != nil && st.state == lspStateReady:
						return link
					default:
						return muted
					}
				}))
				ui.Text(func() string {
					a.lsp.revision.Get()
					st := a.lsp.statusFor(a, d)
					if st.server != nil {
						suffix := ""
						if n := len(st.auxServers); n > 0 {
							suffix = " +" + strconv.Itoa(n)
						}
						switch st.state {
						case lspStateStarting:
							return st.name + "…" + suffix
						case lspStateError:
							return st.name + " !" + suffix
						default:
							return st.name + suffix
						}
					}
					if st.needsApproval && st.name != "" {
						return st.name + " ?"
					}
					if st.projectDisabled && st.name != "" {
						return st.name + " (" + loc.LspDisabledLabel() + ")"
					}
					if st.missingCmd != "" {
						return filepath.Base(st.missingCmd) + " !"
					}
					if st.install != nil && st.install.serverName != "" {
						return st.install.serverName + " !"
					}
					if st.unsupportedReason != "" {
						return "LSP !"
					}
					if st.name == "" {
						return "LSP"
					}
					return st.name
				}).Style(s.NoWrap(true))
			})
	})
}

func (a *app) lspStatusTooltip(d *document) string {
	st := a.lsp.statusFor(a, d)
	if st.server != nil {
		var main string
		switch st.state {
		case lspStateStarting:
			main = loc.LspStarting(st.name)
		case lspStateReady:
			main = loc.LspReady(st.name)
		case lspStateError:
			main = loc.LspErrorStatus(st.name, firstLineSummary(st.errText))
		default:
			main = st.name
		}
		if len(st.auxServers) > 0 {
			names := make([]string, 0, len(st.auxServers))
			for _, aux := range st.auxServers {
				if aux != nil && aux.spec != nil {
					names = append(names, aux.spec.name)
				}
			}
			if len(names) > 0 {
				return main + "  + " + strings.Join(names, ", ")
			}
		}
		return main
	}
	if st.needsApproval && st.pendingSpec != nil {
		return loc.LspOfferTitle(filepath.Base(st.pendingSpec.root), st.pendingSpec.name)
	}
	if st.projectDisabled && st.pendingSpec != nil {
		return loc.LspProjectDisabled(st.pendingSpec.name)
	}
	if st.unsupportedReason != "" {
		return st.unsupportedReason
	}
	if st.missingCmd != "" {
		return loc.LspMissingCommand(st.missingCmd)
	}
	if st.install != nil {
		return loc.LspMissingServer(st.install.serverName) + " — " + st.install.instructions()
	}
	if st.name == "" {
		return loc.LspStatus()
	}
	return st.name
}

func (a *app) pickLSPAction(d *document) {
	st := a.lsp.statusFor(a, d)
	var items []pickItem
	if (st.needsApproval || st.projectDisabled) && st.pendingSpec != nil {
		items = append(items, pickItem{
			ID:     "approve",
			Title:  loc.LspEnableForProject(st.pendingSpec.name),
			Detail: filepath.Base(st.pendingSpec.root),
		})
		if !st.projectDisabled {
			items = append(items,
				pickItem{ID: "ignore", Title: loc.LspIgnoreProject()},
				pickItem{ID: "disable", Title: loc.LspDisableProject()},
			)
		}
	}
	if st.server != nil {
		items = append(items,
			pickItem{ID: "restart", Title: loc.LspRestartServer(), Detail: st.name},
		)
		for i, aux := range st.auxServers {
			if aux == nil || aux.spec == nil {
				continue
			}
			items = append(items, pickItem{
				ID:     fmt.Sprintf("restart-aux:%d", i),
				Title:  loc.LspRestartServer(),
				Detail: aux.spec.name,
			})
		}
		items = append(items,
			pickItem{ID: "disable", Title: loc.LspDisableProject(), Detail: filepath.Base(st.server.spec.root)},
		)
	}
	if st.install != nil {
		if st.install.available() {
			items = append(items, pickItem{
				ID:     "install",
				Title:  loc.LspInstallServer(st.install.serverName),
				Detail: st.install.commandLine(),
			})
		} else {
			items = append(items, pickItem{
				ID:     "install-guide",
				Title:  loc.LspMissingServer(st.install.serverName),
				Detail: st.install.instructions(),
			})
		}
	} else if st.server == nil && st.pendingSpec == nil {
		items = append(items, pickItem{ID: "restart", Title: loc.LspRestartServer(), Detail: st.name})
	}
	items = append(items,
		pickItem{ID: "output", Title: loc.LspShowOutput()},
		pickItem{ID: "problems", Title: loc.LspShowProblems()},
		pickItem{ID: "settings", Title: loc.LspConfigureServers()},
	)
	a.pick(loc.LspStatus(), items, func(id string) {
		switch id {
		case "approve":
			if st.pendingSpec != nil {
				a.lsp.approveAndStart(a, st.pendingSpec)
			}
		case "ignore":
			if st.pendingSpec != nil {
				a.lsp.ignoreProject(a, st.pendingSpec.root)
			}
		case "disable":
			root := ""
			if st.server != nil {
				root = st.server.spec.root
			} else if st.pendingSpec != nil {
				root = st.pendingSpec.root
			}
			a.lsp.disableProject(a, root)
		case "install":
			if st.install != nil {
				a.installLSP(st.install)
			}
		case "install-guide":
			if st.install != nil {
				a.installLSP(st.install)
			}
		case "restart":
			a.lsp.restartForDocument(a, d)
		default:
			if rest, ok := strings.CutPrefix(id, "restart-aux:"); ok {
				if idx, err := strconv.Atoi(rest); err == nil && idx >= 0 && idx < len(st.auxServers) && st.auxServers[idx] != nil {
					a.lsp.restartServer(a, st.auxServers[idx])
				}
			}
		case "output":
			a.showLSPOutputPanel(st.name)
		case "problems":
			a.showBottomTab(bottomTabProblems)
		case "settings":
			a.openSettingsAt(settings.LSPServers)
		}
	})
}

type problemRowKind uint8

const (
	problemRowFile problemRowKind = iota
	problemRowDiag
	problemRowRelated
	problemRowHidden
)

type problemRow struct {
	key       string
	kind      problemRowKind
	hidden    int
	path      string
	count     int
	fileItems []lspProblem
	item      lspProblem
	related   lspProblemRelated
}

func (r problemRow) Equal(other problemRow) bool {
	return r.key == other.key &&
		r.kind == other.kind &&
		r.hidden == other.hidden &&
		r.path == other.path &&
		r.count == other.count &&
		r.item.Equal(other.item) &&
		r.related == other.related &&
		slices.EqualFunc(r.fileItems, other.fileItems, lspProblem.Equal)
}

func (a *app) problemFileDir(path string) string {
	rel := a.relative(path)
	dir := filepath.Dir(rel)
	if dir == "." || dir == "" {
		if root := a.root.Peek(); root != "" {
			return filepath.Base(root)
		}
		return ""
	}
	return dir
}

// problemsPanelView renders the VS Code-style Problems tab inside the bottom panel.
// It tracks only diagRevision + filter + collapse sets and uses keyed ui.For rows
// so switching files or receiving unrelated LSP status/log updates never flickers.
func (a *app) problemsPanelView() {
	p := &a.terminals
	rows := ui.NewMemoFunc(func() []problemRow {
		a.lsp.diagRevision.Get()
		filter := p.problemFilter.Get()
		all, hidden := a.lsp.collectProblems()
		type fileGroup struct {
			path  string
			items []lspProblem
		}
		var groups []fileGroup
		for _, item := range all {
			if filter == 1 && item.Severity != editor.SeverityError {
				continue
			}
			if filter == 2 && item.Severity != editor.SeverityWarning {
				continue
			}
			if len(groups) == 0 || groups[len(groups)-1].path != item.Path {
				groups = append(groups, fileGroup{path: item.Path})
			}
			groups[len(groups)-1].items = append(groups[len(groups)-1].items, item)
		}

		var out []problemRow
		seen := make(map[string]int)
		for _, g := range groups {
			out = append(out, problemRow{
				key:       "file:" + g.path,
				kind:      problemRowFile,
				path:      g.path,
				count:     len(g.items),
				fileItems: g.items,
			})
			if a.lsp.collapsedFiles.Has(g.path) {
				continue
			}
			for _, item := range g.items {
				baseKey := problemBaseKey(item)
				n := seen[baseKey]
				seen[baseKey] = n + 1
				diagKey := fmt.Sprintf("%s#%d", baseKey, n)
				out = append(out, problemRow{
					key:  diagKey,
					kind: problemRowDiag,
					item: item,
				})
				if len(item.Related) > 0 && !a.lsp.collapsedProblems.Has("rel:"+diagKey) {
					for i, rel := range item.Related {
						out = append(out, problemRow{
							key:     fmt.Sprintf("%s:rel:%d", diagKey, i),
							kind:    problemRowRelated,
							item:    item,
							related: rel,
						})
					}
				}
			}
		}
		if hidden > 0 {
			out = append(out, problemRow{
				key:    fmt.Sprintf("hidden:%d", hidden),
				kind:   problemRowHidden,
				hidden: hidden,
			})
		}
		return out
	}, func(a, b []problemRow) bool {
		return slices.EqualFunc(a, b, problemRow.Equal)
	})

	selectableRows := func() []problemRow {
		all := rows.Peek()
		out := make([]problemRow, 0, len(all))
		for _, r := range all {
			if r.kind != problemRowHidden {
				out = append(out, r)
			}
		}
		return out
	}

	selectedRow := func() (problemRow, int, []problemRow) {
		list := selectableRows()
		cur := a.lsp.selectedProblem.Peek()
		for i, r := range list {
			if r.key == cur {
				return r, i, list
			}
		}
		return problemRow{}, -1, list
	}

	copySelected := func() bool {
		r, idx, _ := selectedRow()
		if idx < 0 {
			return false
		}
		switch r.kind {
		case problemRowFile:
			a.copyProblems(r.fileItems)
			return true
		case problemRowDiag:
			a.copyProblems([]lspProblem{r.item})
			return true
		case problemRowRelated:
			if text := formatRelatedCopyJSON(r.related); text != "" {
				ui.Current().WriteClipboard(text)
			}
			return true
		}
		return false
	}

	var listEl ui.Element
	container := ui.Column().Ref(&listEl).Focusable().FocusRing(false).
		Style(fill, s.Height(0), s.Background(canvas), s.Overflow(s.Clip)).
		OnKey(func(k ui.KeyEvent) bool {
			if k.Key == ui.KeyC && (k.Mods == ui.Cmd || k.Mods == ui.Ctrl) {
				return copySelected()
			}
			switch k.Key {
			case ui.KeyDown, ui.KeyUp:
				if k.Mods != 0 {
					return false
				}
				_, idx, list := selectedRow()
				if len(list) == 0 {
					return false
				}
				next := 0
				if idx < 0 {
					if k.Key == ui.KeyUp {
						next = len(list) - 1
					}
				} else if k.Key == ui.KeyDown {
					next = min(idx+1, len(list)-1)
				} else {
					next = max(idx-1, 0)
				}
				r := list[next]
				a.lsp.selectedProblem.Set(r.key)
				switch r.kind {
				case problemRowDiag:
					a.revealFileAt(r.item.Path, r.item.Line, r.item.Column)
				case problemRowRelated:
					if r.related.Path != "" {
						a.revealFileAt(r.related.Path, r.related.Line, r.related.Column)
					}
				}
				return true
			case ui.KeyEnter:
				if k.Mods != 0 {
					return false
				}
				r, idx, _ := selectedRow()
				if idx < 0 {
					return false
				}
				switch r.kind {
				case problemRowFile:
					a.lsp.collapsedFiles.Toggle(r.path)
				case problemRowDiag:
					a.openFileAt(r.item.Path, r.item.Line, r.item.Column)
				case problemRowRelated:
					if r.related.Path != "" {
						a.openFileAt(r.related.Path, r.related.Line, r.related.Column)
					}
				}
				return true
			case ui.KeyLeft:
				if k.Mods != 0 {
					return false
				}
				r, idx, _ := selectedRow()
				if idx < 0 {
					return false
				}
				switch r.kind {
				case problemRowFile:
					a.lsp.collapsedFiles.Add(r.path)
					return true
				case problemRowDiag:
					if strings.Contains(r.item.Message, "\n") {
						a.lsp.collapsedProblems.Add("msg:" + r.key)
					}
					if len(r.item.Related) > 0 {
						a.lsp.collapsedProblems.Add("rel:" + r.key)
					}
					if strings.Contains(r.item.Message, "\n") || len(r.item.Related) > 0 {
						return true
					}
				}
			case ui.KeyRight:
				if k.Mods != 0 {
					return false
				}
				r, idx, _ := selectedRow()
				if idx < 0 {
					return false
				}
				switch r.kind {
				case problemRowFile:
					a.lsp.collapsedFiles.Delete(r.path)
					return true
				case problemRowDiag:
					a.lsp.collapsedProblems.Delete("msg:" + r.key)
					a.lsp.collapsedProblems.Delete("rel:" + r.key)
					return true
				}
			}
			return false
		})

	container.Children(func() {
		ui.ScrollView().Style(fill, s.Height(0)).Children(func() {
			ui.Show(func() bool { return len(rows.Get()) == 0 }, func() {
				ui.Text(loc.LspNoProblems()).Style(small, s.Padding(12))
			})
			ui.For(rows.Get, func(r problemRow) string { return r.key }, func(r problemRow) {
				selected := func() bool { return a.lsp.selectedProblem.Get() == r.key }
				switch r.kind {
				case problemRowHidden:
					ui.Text(loc.LspMoreProblems(strconv.Itoa(r.hidden))).Style(small, s.Padding(8, 12))
				case problemRowFile:
					dir := a.problemFileDir(r.path)
					collapsed := func() bool { return a.lsp.collapsedFiles.Has(r.path) }
					rowEl := ui.ButtonBase().KeepFocus().Label(filepath.Base(r.path)).
						Style(fixedRow, s.Width(s.Fill), s.Height(24), s.Justify(s.Start), s.Padding(0, 12, 0, 8), s.Gap(6),
							s.Hover(s.Background(hover)),
							s.When(selected, s.Background(chosen))).
						OnPointer(func(ev ui.PointerEvent) {
							if ev.Kind == ui.PointerPress && ev.Button == 1 {
								a.lsp.selectedProblem.Set(r.key)
							}
						}).
						OnClick(func() {
							a.lsp.selectedProblem.Set(r.key)
							a.lsp.collapsedFiles.Toggle(r.path)
							listEl.Focus()
						}).
						ContextMenu(func(m *ui.Menu) {
							a.problemContextMenu(m, r.fileItems, "")
						}).
						Children(func() {
							ui.Show(collapsed, func() {
								icon(rightIcon, 12).Style(s.TextColor(muted))
							}, func() {
								icon(downIcon, 12).Style(s.TextColor(muted))
							})
							fileMark(r.path)
							ui.Text(filepath.Base(r.path)).Style(single, s.FontSize(12), s.FontWeight(s.Semibold), s.TextColor(bright))
							if dir != "" {
								ui.Text(dir).Style(single, small)
							}
							ui.Text(strconv.Itoa(r.count)).Style(s.FontSize(10), s.Padding(1, 5), s.Radius(8),
								s.Background(hover), s.TextColor(bright), s.NoShrink(true))
						})
					ui.Watch(selected, func(on, _ bool) {
						if on {
							rowEl.ScrollIntoView(ui.ScrollIntoViewOptions{NearestContainer: true})
						}
					})
				case problemRowDiag:
					item := r.item
					firstLine, restLines, hasMultiLine := strings.Cut(item.Message, "\n")
					sourceCode := formatDiagnosticSourceCode(item.Source, item.Code)
					posLabel := formatProblemPosition(item.Line, item.Column)
					hasRelated := len(item.Related) > 0
					msgCompact := func() bool { return a.lsp.collapsedProblems.Has("msg:" + r.key) }
					relCompact := func() bool { return a.lsp.collapsedProblems.Has("rel:" + r.key) }
					double := false

					leftPad := float32(28)
					if hasRelated {
						leftPad = 14
					}
					rowEl := ui.Row().
						Style(s.Width(s.Fill), s.MinHeight(24), s.Align(s.Start), s.Padding(3, 10, 3, leftPad), s.Gap(6),
							s.Hover(s.Background(hover)),
							s.When(selected, s.Background(chosen))).
						OnPointer(func(ev ui.PointerEvent) {
							if ev.Kind == ui.PointerPress {
								if ev.Button == 1 {
									a.lsp.selectedProblem.Set(r.key)
								} else if ev.Button == 0 {
									double = ev.Clicks >= 2
								}
							}
						}).
						ContextMenu(func(m *ui.Menu) {
							a.problemContextMenu(m, []lspProblem{item}, item.CodeHref)
						}).
						Children(func() {
							if hasRelated {
								ui.ButtonBase().KeepFocus().
									Label(func() string {
										if relCompact() {
											return loc.LspExpandMessage()
										}
										return loc.LspCollapseMessage()
									}).
									Style(action, s.Width(16), s.Height(18), s.MarginTop(1), s.Radius(3)).
									OnClick(func() { a.lsp.collapsedProblems.Toggle("rel:" + r.key) }).
									Children(func() {
										ui.Show(relCompact, func() {
											icon(rightIcon, 11).Style(s.TextColor(muted))
										}, func() {
											icon(downIcon, 11).Style(s.TextColor(muted))
										})
									})
							}
							ui.ButtonBase().KeepFocus().Label(item.Message).
								Style(flex, s.MinWidth(0), s.Direction(s.Horizontal), s.Align(s.Start), s.Justify(s.Start), s.Gap(6)).
								OnClick(func() {
									a.lsp.selectedProblem.Set(r.key)
									if double {
										double = false
										a.openFileAt(item.Path, item.Line, item.Column)
										return
									}
									a.revealFileAt(item.Path, item.Line, item.Column)
									listEl.Focus()
								}).
								Children(func() {
									diagnosticSeverityIcon(item.Severity, 14).Style(s.MarginTop(2))
									ui.Column().Style(flex, s.MinWidth(0), s.Gap(2)).Children(func() {
										ui.Spans(func() []ui.Span {
											textColor := ink
											if selected() {
												textColor = bright
											}
											spans := []ui.Span{{Text: firstLine, Style: s.TextColor(textColor)}}
											if hasMultiLine && msgCompact() {
												spans = append(spans, ui.Span{Text: " …", Style: s.TextColor(muted)})
											}
											if sourceCode != "" {
												spans = append(spans, ui.Span{Text: "  " + sourceCode, Style: s.TextColor(muted)})
											}
											spans = append(spans, ui.Span{Text: "  " + posLabel, Style: s.TextColor(muted)})
											return spans
										}).Style(s.Width(s.Fill), s.FontSize(12), s.LineHeight(1.45))
										if hasMultiLine {
											ui.Show(func() bool { return !msgCompact() }, func() {
												ui.Text(restLines).Style(s.Width(s.Fill), s.FontSize(12), s.LineHeight(1.45),
													s.TextColor(ink), s.When(selected, s.TextColor(bright)))
											})
										}
									})
								})
							if hasMultiLine {
								ui.ButtonBase().KeepFocus().
									Label(func() string {
										if msgCompact() {
											return loc.LspExpandMessage()
										}
										return loc.LspCollapseMessage()
									}).
									Tooltip(func() string {
										if msgCompact() {
											return loc.LspExpandMessage()
										}
										return loc.LspCollapseMessage()
									}).
									Style(action, s.Width(18), s.Height(18), s.MarginTop(1), s.Radius(3)).
									OnClick(func() { a.lsp.collapsedProblems.Toggle("msg:" + r.key) }).
									Children(func() {
										ui.Show(msgCompact, func() {
											icon(downIcon, 11).Style(s.TextColor(muted))
										}, func() {
											icon(diagUpIcon, 11).Style(s.TextColor(muted))
										})
									})
							}
						})
					ui.Watch(selected, func(on, _ bool) {
						if on {
							rowEl.ScrollIntoView(ui.ScrollIntoViewOptions{NearestContainer: true})
						}
					})
				case problemRowRelated:
					rel := r.related
					relName := filepath.Base(rel.Path)
					if relName == "" || relName == "." {
						relName = rel.URI
					}
					relLoc := relName + formatProblemPosition(rel.Line, rel.Column)
					double := false
					rowEl := ui.ButtonBase().KeepFocus().Label(relLoc + ": " + rel.Message).
						Style(s.Width(s.Fill), s.MinHeight(22), s.Direction(s.Horizontal), s.Align(s.Start), s.Justify(s.Start),
							s.Padding(2, 12, 2, 46),
							s.Hover(s.Background(hover)),
							s.When(selected, s.Background(chosen))).
						OnPointer(func(ev ui.PointerEvent) {
							if ev.Kind == ui.PointerPress {
								if ev.Button == 1 {
									a.lsp.selectedProblem.Set(r.key)
								} else if ev.Button == 0 {
									double = ev.Clicks >= 2
								}
							}
						}).
						OnClick(func() {
							a.lsp.selectedProblem.Set(r.key)
							if rel.Path != "" {
								if double {
									double = false
									a.openFileAt(rel.Path, rel.Line, rel.Column)
									return
								}
								a.revealFileAt(rel.Path, rel.Line, rel.Column)
							}
							listEl.Focus()
						}).
						ContextMenu(func(m *ui.Menu) {
							a.relatedProblemContextMenu(m, rel)
						}).
						Children(func() {
							ui.Box().Style(flex, s.MinWidth(0), s.PaddingLeft(10), s.BorderWidth(0, 0, 0, 1), s.BorderColor(line)).Children(func() {
								ui.Spans(func() []ui.Span {
									textColor := ink
									if selected() {
										textColor = bright
									}
									return []ui.Span{
										{Text: relLoc + ": ", Style: s.TextColor(muted)},
										{Text: rel.Message, Style: s.TextColor(textColor)},
									}
								}).Style(s.Width(s.Fill), s.FontSize(12), s.LineHeight(1.4))
							})
						})
					ui.Watch(selected, func(on, _ bool) {
						if on {
							rowEl.ScrollIntoView(ui.ScrollIntoViewOptions{NearestContainer: true})
						}
					})
				}
			})
		})
	})
}

// lspServersEditor renders the structured lsp.servers editor inside Settings,
// allowing users to configure, override, or disable external LSP commands per
// language at user or workspace scope.
func (a *app) lspServersEditor(scope int) {
	a.lspHealthStatusPanel(scope)

	layer := a.prefs.lspServerLayer(scope)
	keys := make([]string, 0, len(layer))
	for k := range layer {
		keys = append(keys, k)
	}
	slices.Sort(keys)

	editing := ui.NewSignal[*string](nil)
	ui.DynamicOn(editing.Get, func(current *string) {
		cancel := func() { editing.Set(nil) }
		ui.Column().Style(s.Width(s.Fill), s.NoShrink(true), s.Gap(2)).Children(func() {
			for _, lang := range keys {
				lang := lang
				cfg := layer[lang]
				if current != nil && *current == lang {
					a.lspServerInput(scope, lang, cfg, cancel)
					continue
				}
				summary := strings.Join(cfg.Command, " ")
				if cfg.IsDisabled() {
					summary = loc.LspDisabledLabel()
				} else if summary == "" {
					summary = loc.AutoDetect()
				}
				ui.Row().Group().Style(fixedRow, s.Width(s.Fill), s.Height(26), s.PaddingX(5), s.Gap(8),
					s.Hover(s.Background(hover)), s.FocusWithin(s.Background(hover))).Children(func() {
					ui.Text(lang).Style(s.NoWrap(true), s.Width(110), s.Font("monospace"), s.FontSize(12), s.FontWeight(s.Semibold), s.TextColor(pickStrong))
					ui.Text(summary).Style(single, flex, s.Font("monospace"), s.FontSize(12), s.TextColor(muted)).Tooltip(summary)
					iconButton(exclusionEditIcon, loc.ExcludeEdit(lang), func() { editing.Set(&lang) }).Style(exclusionTool)
					iconButton(closeIcon, loc.ExcludeRemove(lang), func() { a.saveLSPServerEntry(scope, lang, nil) }).Style(exclusionTool)
				})
			}
			if current == nil {
				ui.Row().Style(fixedRow, s.PaddingTop(6)).Children(func() {
					ui.PrimaryButton(loc.LspAddServer()).Style(s.Height(26), s.Radius(3), s.PaddingX(10)).
						OnClick(func() { editing.Set(new(string)) })
				})
			} else if *current == "" {
				a.lspServerInput(scope, "", settings.LSPServerConfig{}, cancel)
			}
		})
	})
}

func (a *app) lspServerInput(scope int, prevLang string, prevCfg settings.LSPServerConfig, cancel func()) {
	langSig := ui.NewSignal(prevLang)
	cmdSig := ui.NewSignal(strings.Join(prevCfg.Command, " "))
	disabledSig := ui.NewSignal(prevCfg.IsDisabled())
	problem := ui.NewSignal("")
	apply := func() {
		lang := strings.ToLower(strings.TrimSpace(langSig.Peek()))
		if lang == "" {
			problem.Set(loc.LspLanguageRequired())
			return
		}
		cmd := strings.Fields(strings.TrimSpace(cmdSig.Peek()))
		disabled := disabledSig.Peek()
		if !disabled && len(cmd) == 0 {
			problem.Set(loc.LspCommandRequired())
			return
		}
		next := prevCfg
		next.Command = cmd
		if disabled {
			f := false
			next.Enabled = &f
		} else {
			next.Enabled = nil
		}
		if prevLang != "" && prevLang != lang {
			a.saveLSPServerEntry(scope, prevLang, nil)
		}
		a.saveLSPServerEntry(scope, lang, &next)
	}
	ui.Column().Style(s.Width(s.Fill), s.PaddingY(4), s.Gap(6)).OnShortcut(0, ui.KeyEscape, cancel).Children(func() {
		ui.Row().Style(fixedRow, s.Width(s.Fill), s.Gap(6)).Children(func() {
			inLang := ui.TextInputBase(langSig).Placeholder("go / typescript / python").OnSubmit(apply).OnChange(func() { problem.Set("") })
			inLang.Label(loc.StatusLanguage()).FocusRing(false).Style(pickInput, s.Width(140), s.Radius(2), s.Font("monospace"))
			inCmd := ui.TextInputBase(cmdSig).Placeholder("gopls  /  typescript-language-server --stdio").OnSubmit(apply).OnChange(func() { problem.Set("") })
			inCmd.Label(loc.LspServerCommand()).FocusRing(false).Style(pickInput, flex, s.Width(0), s.Radius(2), s.Font("monospace"))
			if prevLang == "" {
				inLang.Focus()
			} else {
				inCmd.Focus()
			}
		})
		ui.Row().Style(fixedRow, s.Width(s.Fill), s.Gap(8)).Children(func() {
			ui.Checkbox(disabledSig, loc.LspDisableForLanguage())
			ui.Box().Style(flex)
			ui.PrimaryButton(loc.ExcludeApply()).Style(s.Height(25), s.PaddingX(10), s.Radius(3)).OnClick(apply)
			ui.Button(loc.Cancel()).Style(s.Height(25), s.PaddingX(10), s.Radius(3)).OnClick(cancel)
		})
		ui.Show(func() bool { return problem.Get() != "" }, func() {
			ui.Text(problem).Role(ui.RoleAlert).Style(small, s.TextColor(red))
		})
	})
}

func (a *app) saveLSPServerEntry(scope int, lang string, cfg *settings.LSPServerConfig) {
	servers := a.prefs.lspServerLayer(scope)
	if cfg == nil {
		delete(servers, lang)
	} else {
		servers[lang] = *cfg
	}
	a.changePreference(scope, settings.LSPServers, settings.FormatLSPServers(servers))
}
