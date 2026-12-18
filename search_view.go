package main

import (
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"mte/internal/loc"
	"mte/internal/workspace"
)

var (
	clearResultsIcon    = glyph(`<path d="M3 5h18M3 11h10M3 17h7m5-3 6 6m0-6-6 6"/>`)
	collapseResultsIcon = glyph(`<path d="M7 5V3h14v14h-2"/><rect x="3" y="7" width="14" height="14" rx="1"/><path d="M6 14h8"/>`)
	expandResultsIcon   = glyph(`<path d="M7 5V3h14v14h-2"/><rect x="3" y="7" width="14" height="14" rx="1"/><path d="M6 14h8m-4-4v8"/>`)
	searchMoreIcon      = glyph(`<g fill="currentColor" stroke="none"><circle cx="6" cy="12" r="1.5"/><circle cx="12" cy="12" r="1.5"/><circle cx="18" cy="12" r="1.5"/></g>`)
	replaceAllIcon      = glyph(`<path d="M2 5h8M2 10h8M2 15h8M14 4h2a4 4 0 0 1 4 4v5a4 4 0 0 1-4 4h-3m3-3-3 3 3 3"/>`)
	replaceHitIcon      = glyph(`<path d="M4 6h12a4 4 0 0 1 4 4v2a4 4 0 0 1-4 4H4m5-5-5 5 5 5"/>`)
	regexSearchIcon     = glyph(`<path d="M15 2v12M10 5l10 6m-10 0 10-6"/><circle cx="6" cy="18" r="1.5"/>`)
	searchToolStyle     = s.Of(s.Width(22), s.Height(22), s.Radius(3))
	searchFieldStyle    = s.Of(fixedRow, s.Width(s.Fill), s.Height(26), s.PaddingX(2), s.Radius(3),
		s.Background(s.Palette.Surface), s.BorderWidth(1), s.BorderColor(s.Palette.Border),
		s.FocusWithin(s.BorderColor(s.Palette.Focus)))
	searchToggleStyle = s.Of(action, s.Width(22), s.Height(21), s.Radius(3), s.TextColor(ink),
		s.BorderWidth(1), s.BorderColor(s.Transparent),
		s.Checked(s.Background(chosen), s.BorderColor(blue), s.TextColor(bright)))
)

// Keep the form when the user visits another sidebar panel. The mounted
// view owns its worker, results, keyboard selection and confirmation.
type searchControls struct {
	matchCase, wholeWord, regex, openOnly  *ui.Signal[bool]
	details, replacing, preserveCase, busy *ui.Signal[bool]
	include, exclude, replace              *ui.Signal[string]
}

func newSearchControls() searchControls {
	return searchControls{
		matchCase: ui.NewSignal(false), wholeWord: ui.NewSignal(false), regex: ui.NewSignal(false), openOnly: ui.NewSignal(false),
		details: ui.NewSignal(false), replacing: ui.NewSignal(false), preserveCase: ui.NewSignal(false), busy: ui.NewSignal(false),
		include: ui.NewSignal(""), exclude: ui.NewSignal(""), replace: ui.NewSignal(""),
	}
}

type searchView struct {
	a              *app
	root           string
	controls       *searchControls
	input          *ui.TextInputElement
	results        *ui.Signal[*searchResults]
	selected       *ui.Signal[workspace.ContentMatch]
	expanded       *ui.Set[workspace.ContentMatch]
	tree           *ui.TreeElement[workspace.ContentMatch, workspace.ContentMatch]
	confirm        *ui.Signal[bool]
	confirmMessage *ui.Signal[string]
	confirmed      func()
	queued         bool
}

func (v *searchView) query() searchQuery {
	q := searchQuery{text: v.a.query.Get(), paths: v.a.mode.Get() == 0}
	if !q.paths {
		f := v.controls
		q.options = workspace.SearchOptions{MatchCase: f.matchCase.Get(), WholeWord: f.wholeWord.Get(), Regex: f.regex.Get(),
			Include: f.include.Get(), Exclude: f.exclude.Get(), OpenFilesOnly: f.openOnly.Get()}
	}
	return q
}

func (a *app) searchPane(root string) {
	v := &searchView{a: a, root: root, controls: &a.searchOptions, confirm: ui.NewSignal(false),
		results: ui.NewSignal(&searchResults{}), selected: ui.NewSignal(workspace.ContentMatch{}), expanded: ui.NewSet[workspace.ContentMatch]()}
	v.header()
	v.form()
	v.resultTree()
	v.replacementDialog()
	watchSearch(a, root, v.query, v.show)
	a.focusSearch()
}

func (v *searchView) header() {
	a := v.a
	ui.Row().Style(fixedRow, s.Height(36), s.Padding(0, 12, 0, 20), s.Gap(4)).Children(func() {
		ui.Text(strings.ToUpper(loc.Search())).Style(single, flex, s.FontSize(12))
		iconButton(refreshIcon, loc.SearchRefresh(), func() { a.refresh.Update(func(n int) int { return n + 1 }) }).Style(searchToolStyle)
		iconButton(clearResultsIcon, loc.SearchClear(), func() {
			a.query.Set("")
			v.controls.include.Set("")
			v.controls.exclude.Set("")
			v.controls.replace.Set("")
			a.focusSearch()
		}).Style(searchToolStyle)
		ui.DynamicOn(func() bool { return v.expanded.Len() > 0 || len(v.results.Get().groups) == 0 }, func(open bool) {
			svg, title := expandResultsIcon, loc.SearchExpand()
			if open {
				svg, title = collapseResultsIcon, loc.SearchCollapse()
			}
			iconButton(svg, title, func() {
				if open {
					v.expanded.Clear()
					v.selected.Set(workspace.ContentMatch{})
				} else {
					v.expanded.Replace(v.results.Peek().files...)
				}
			}).Style(searchToolStyle).Disabled(func() bool { return len(v.results.Get().groups) == 0 })
		})
		ui.ButtonBase().Style(action, searchToolStyle).Label(loc.SearchMore()).Tooltip(loc.SearchMore()).Menu(func(m *ui.Menu) {
			m.Item(loc.FindInFiles()).Checked(a.mode.Peek() == 1).OnClick(func() { a.find(1) })
			m.Item(loc.SearchPathsMode()).Checked(a.mode.Peek() == 0).OnClick(func() { a.find(0) })
			m.Separator()
			m.Item(loc.FilesChooseWorkspace()).OnClick(func() { a.choosePath(true) })
		}).Children(func() { icon(searchMoreIcon, 16) })
	})
}

func searchField(text *ui.Signal[string], label string, placeholder func() string) *ui.TextInputElement {
	input := ui.TextInputBase(text).Placeholder(placeholder)
	input.Label(label).FocusRing(false).Style(flex, s.Width(0), s.Height(s.Fill), s.PaddingX(4), s.FontSize(13), s.PlaceholderColor(pickMuted))
	return input
}

func searchToggle(label string, state *ui.Signal[bool], draw func()) ui.Element {
	return ui.ButtonBase().Label(label).Tooltip(label).Style(searchToggleStyle).Checked(state).KeepFocus().
		OnClick(func() { state.Set(!state.Peek()) }).Children(draw)
}

func searchOptionModifier() ui.Modifiers {
	if ui.Cmd == ui.Super {
		return ui.Cmd | ui.Alt
	}
	return ui.Alt
}

func (a *app) preserveCaseToggle(state *ui.Signal[bool], id string) {
	label := loc.SearchPreserveCase()
	searchToggle(label, state, func() {
		ui.Row().Style(s.Align(s.End)).Children(func() {
			ui.Text("A").Style(s.FontSize(13))
			ui.Text("B").Style(s.FontSize(10))
		})
	}).Tooltip(a.keys.hint(label, id))
}

func (v *searchView) form() {
	a, f := v.a, v.controls
	content := func() bool { return a.mode.Get() == 1 }
	replace := func() bool { return content() && f.replacing.Get() }
	toggleDetails := func() {
		if a.mode.Peek() == 1 {
			f.details.Set(!f.details.Peek())
		}
	}
	actions := map[string]func(){
		"search.details": toggleDetails,
		"search.preserveCase": func() {
			if a.mode.Peek() == 1 && f.replacing.Peek() {
				f.preserveCase.Set(!f.preserveCase.Peek())
			}
		},
	}
	field := func(text *ui.Signal[string], label string, placeholder func() string) *ui.TextInputElement {
		in := searchField(text, label, placeholder)
		in.OnKey(func(k ui.KeyEvent) bool { return !in.Composing() && a.scopedKey(k, actions) })
		return in
	}
	ui.Column().Style(s.NoShrink(true), s.Width(s.Fill), s.Padding(2, 12, 0, 2)).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Align(s.Stretch)).Children(func() {
			ui.Show(content, func() {
				ui.ButtonBase().Label(loc.SearchToggleReplace()).Tooltip(loc.SearchToggleReplace()).KeepFocus().
					Style(action, s.Width(18), s.Radius(2)).Checked(f.replacing).
					OnClick(func() { f.replacing.Set(!f.replacing.Peek()) }).Children(func() {
					icon(rightIcon, 15).Style(s.When(f.replacing, s.Rotate(90)))
				})
			}, func() {
				iconButton(searchIcon, loc.FindInFiles(), func() { a.find(1) }).Style(s.Width(18))
			})
			ui.Column().Style(flex, s.Width(0), s.Gap(4)).Children(func() {
				ui.Row().Style(searchFieldStyle).Children(func() {
					v.input = field(a.query, loc.FilesSearchQuery(), func() string {
						if content() {
							return loc.Search()
						}
						return loc.FilesNameOrPath()
					}).Search().OnSubmit(v.submit).OnTextKey(v.key)
					a.searchInput = v.input
					ui.OnCleanup(func() {
						if a.searchInput == v.input {
							a.searchInput = nil
						}
					})
					ui.Show(content, func() {
						searchToggle(loc.SearchMatchCase(), f.matchCase, func() { ui.Text("Aa").Style(s.FontSize(13)) })
						searchToggle(loc.SearchWholeWord(), f.wholeWord, func() { ui.Text("ab").Style(s.FontSize(12), s.Underline(true)) })
						searchToggle(loc.SearchRegex(), f.regex, func() { icon(regexSearchIcon, 16) })
					})
				})
				ui.Show(replace, func() {
					ui.Row().Style(fixedRow, s.Width(s.Fill), s.Gap(3)).Children(func() {
						ui.Row().Style(searchFieldStyle, flex, s.Width(0)).Children(func() {
							field(f.replace, loc.CmdReplace(), loc.CmdReplace).OnSubmit(v.submit)
							a.preserveCaseToggle(f.preserveCase, "search.preserveCase")
						})
						iconButton(replaceAllIcon, loc.SearchReplaceAll(), func() { v.askReplace(v.results.Peek().hits) }).
							Disabled(func() bool { r := v.results.Get(); return f.busy.Get() || len(r.hits) == 0 || r.truncated })
					})
				})
			})
		})
		ui.Show(content, func() {
			ui.Row().Style(fixedRow, s.Width(s.Fill), s.Height(20), s.Justify(s.End)).Children(func() {
				iconButton(searchMoreIcon, loc.SearchDetails(), toggleDetails).Style(searchToolStyle, s.Height(18),
					s.When(func() bool {
						return !f.details.Get() && (f.include.Get() != "" || f.exclude.Get() != "" || f.openOnly.Get())
					}, s.Background(chosen), s.TextColor(link))).
					Tooltip(a.keys.hint(loc.SearchDetails(), "search.details"))
			})
			ui.Show(f.details, func() {
				ui.Column().Style(s.Width(s.Fill), s.Padding(0, 0, 8, 18), s.Gap(4)).Children(func() {
					ui.Text(loc.SearchIncludes()).Style(small)
					ui.Row().Style(searchFieldStyle).Children(func() {
						field(f.include, loc.SearchIncludes(), func() string { return "*.go, src" }).OnSubmit(v.submit)
						searchToggle(loc.SearchInOpen(), f.openOnly, func() { icon(filesIcon, 15) })
					})
					ui.Text(loc.SearchExcludes()).Style(small, s.PaddingTop(3))
					ui.Row().Style(searchFieldStyle).Children(func() {
						field(f.exclude, loc.SearchExcludes(), func() string { return "**/test/**, *.log" }).OnSubmit(v.submit)
					})
				})
			})
		})
	})
	ui.Text(func() string { return v.results.Get().message }).Role(ui.RoleStatus).Style(small, s.Padding(0, 12, 6, 20), s.NoShrink(true)).
		Hidden(func() bool { return v.results.Get().message == "" })
}

func (v *searchView) askReplace(hits []workspace.ContentMatch) {
	if len(hits) == 0 || v.controls.busy.Peek() || v.confirm.Peek() {
		return
	}
	before := v.results.Peek()
	files := 0
	for i, h := range hits {
		if i == 0 || hits[i-1].Path != h.Path {
			files++
		}
	}
	replacement := v.controls.replace.Peek()
	options := before.query.options
	options.PreserveCase = v.controls.preserveCase.Peek()
	message := loc.SearchConfirmText(files, len(hits))
	if replacement == "" {
		message = loc.SearchConfirmDelete(files, len(hits))
	}
	v.confirmMessage.Set(message)
	v.confirmed = func() {
		if v.results.Peek() != before || v.controls.busy.Peek() {
			ui.Current().Toast(loc.SearchReplaceStale())
			return
		}
		v.controls.busy.Set(true)
		v.a.replaceSearchMatches(v.root, before.query.text, replacement, options, hits, func(err error) {
			v.controls.busy.Set(false)
			if err != nil {
				ui.Current().Toast(loc.SearchReplaceFailed(err.Error()))
			}
			v.a.refresh.Update(func(n int) int { return n + 1 })
		})
	}
	v.confirm.Set(true)
}

func (v *searchView) replacementDialog() {
	v.confirmMessage = ui.NewSignal("")
	ui.AlertDialog(v.confirm, loc.SearchConfirmTitle(), v.confirmMessage, ui.AlertButton{Label: loc.Cancel()},
		ui.AlertButton{Label: loc.CmdReplace(), OnClick: func() { v.confirmed() }})
}
