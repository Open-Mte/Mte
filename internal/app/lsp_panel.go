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
		return st.enabled && (st.server != nil || st.missingCmd != "")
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
					case st.missingCmd != "" || st.state == lspStateError:
						return amber
					case st.state == lspStateReady:
						return link
					default:
						return muted
					}
				}))
				ui.Text(func() string {
					a.lsp.revision.Get()
					st := a.lsp.statusFor(a, d)
					if st.missingCmd != "" {
						return filepath.Base(st.missingCmd) + " !"
					}
					if st.name == "" {
						return "LSP"
					}
					switch st.state {
					case lspStateStarting:
						return st.name + "…"
					case lspStateError:
						return st.name + " !"
					default:
						return st.name
					}
				}).Style(s.NoWrap(true))
			})
	})
}

func (a *app) lspStatusTooltip(d *document) string {
	st := a.lsp.statusFor(a, d)
	if st.missingCmd != "" {
		return loc.LspMissingCommand(st.missingCmd)
	}
	if st.name == "" {
		return loc.LspStatus()
	}
	switch st.state {
	case lspStateStarting:
		return loc.LspStarting(st.name)
	case lspStateReady:
		return loc.LspReady(st.name)
	case lspStateError:
		return loc.LspErrorStatus(st.name, firstLineSummary(st.errText))
	default:
		return st.name
	}
}

func (a *app) pickLSPAction(d *document) {
	st := a.lsp.statusFor(a, d)
	items := []pickItem{
		{ID: "restart", Title: loc.LspRestartServer(), Detail: st.name},
		{ID: "output", Title: loc.LspShowOutput()},
		{ID: "problems", Title: loc.LspShowProblems()},
		{ID: "settings", Title: loc.LspConfigureServers()},
	}
	a.pick(loc.LspStatus(), items, func(id string) {
		switch id {
		case "restart":
			a.lsp.restartForDocument(a, d)
		case "output":
			a.showLSPOutputPanel(st.name)
		case "problems":
			a.showBottomTab(bottomTabProblems)
		case "settings":
			a.openSettingsAt(settings.LSPServers)
		}
	})
}

type problemRow struct {
	key    string
	isFile bool
	hidden int
	path   string
	item   lspProblem
}

// problemsPanelView renders the VS Code-style Problems tab inside the bottom panel.
// It tracks only diagRevision + filter and uses keyed ui.For rows so switching
// files or receiving unrelated LSP status/log updates never flickers the list.
func (a *app) problemsPanelView() {
	p := &a.terminals
	rows := ui.NewMemoFunc(func() []problemRow {
		a.lsp.diagRevision.Get()
		filter := p.problemFilter.Get()
		all, hidden := a.lsp.collectProblems()
		var out []problemRow
		lastPath := ""
		seen := make(map[string]int)
		for _, item := range all {
			if filter == 1 && item.Severity != editor.SeverityError {
				continue
			}
			if filter == 2 && item.Severity != editor.SeverityWarning {
				continue
			}
			if item.Path != lastPath {
				lastPath = item.Path
				out = append(out, problemRow{
					key:    "file:" + item.Path,
					isFile: true,
					path:   item.Path,
				})
			}
			baseKey := fmt.Sprintf("diag:%s:%d:%d:%d:%s:%s", item.Path, item.Line, item.Column, item.Severity, item.Source, item.Message)
			n := seen[baseKey]
			seen[baseKey] = n + 1
			out = append(out, problemRow{
				key:  fmt.Sprintf("%s#%d", baseKey, n),
				item: item,
			})
		}
		if hidden > 0 {
			out = append(out, problemRow{
				key:    fmt.Sprintf("hidden:%d", hidden),
				hidden: hidden,
			})
		}
		return out
	}, slices.Equal)

	ui.Column().Style(fill, s.Height(0), s.Background(canvas), s.Overflow(s.Clip)).Children(func() {
		ui.ScrollView().Style(fill, s.Height(0)).Children(func() {
			ui.Show(func() bool { return len(rows.Get()) == 0 }, func() {
				ui.Text(loc.LspNoProblems()).Style(small, s.Padding(12))
			})
			ui.For(rows.Get, func(r problemRow) string { return r.key }, func(r problemRow) {
				if r.hidden > 0 {
					ui.Text(loc.LspMoreProblems(strconv.Itoa(r.hidden))).Style(small, s.Padding(8, 12))
					return
				}
				if r.isFile {
					rel := a.relative(r.path)
					ui.Row().Style(fixedRow, s.Width(s.Fill), s.Height(24), s.PaddingX(12), s.Gap(6), s.Background(panelBG)).Children(func() {
						fileMark(r.path)
						ui.Text(filepath.Base(r.path)).Style(single, s.FontSize(12), s.FontWeight(s.Semibold), s.TextColor(bright))
						ui.Text(rel).Style(single, small)
					})
					return
				}
				item := r.item
				ui.ButtonBase().KeepFocus().Label(item.Message).
					Style(action, s.Width(s.Fill), s.Height(24), s.PaddingLeft(28), s.PaddingRight(12), s.Gap(7)).
					OnClick(func() { a.openFileAt(item.Path, item.Line, item.Column) }).
					Children(func() {
						switch item.Severity {
						case editor.SeverityError:
							icon(diagErrorIcon, 13).Style(s.TextColor(red))
						case editor.SeverityWarning:
							icon(diagWarningIcon, 13).Style(s.TextColor(amber))
						default:
							icon(diagInfoIcon, 13).Style(s.TextColor(link))
						}
						ui.Text(item.Message).Style(single, flex, s.FontSize(12), s.TextColor(ink))
						if item.Source != "" {
							ui.Text(item.Source).Style(s.NoWrap(true), small)
						}
						ui.Text(fmt.Sprintf("[%d, %d]", item.Line, item.Column)).Style(s.NoWrap(true), small)
					})
			})
		})
	})
}

// lspServersEditor renders the structured lsp.servers editor inside Settings,
// allowing users to configure, override, or disable external LSP commands per
// language at user or workspace scope.
func (a *app) lspServersEditor(scope int) {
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
