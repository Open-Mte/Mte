package app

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
	include, exclude, replace, folder      *ui.Signal[string]
	view                                   *searchView
	history                                searchHistory
	preview                                *ui.Signal[*replacementPreview]
	confirm                                *ui.Signal[*searchReplacementRequest]
}

func (a *app) findInFolder(path string) {
	a.searchOptions.folder.Set(path)
	a.searchOptions.include.Set("")
	a.searchOptions.openOnly.Set(false)
	a.find(1)
}

func newSearchControls() searchControls {
	return searchControls{
		matchCase: ui.NewSignal(false), wholeWord: ui.NewSignal(false), regex: ui.NewSignal(false), openOnly: ui.NewSignal(false),
		details: ui.NewSignal(false), replacing: ui.NewSignal(false), preserveCase: ui.NewSignal(false), busy: ui.NewSignal(false),
		include: ui.NewSignal(""), exclude: ui.NewSignal(""), replace: ui.NewSignal(""), folder: ui.NewSignal(""),
		preview: ui.NewSignal[*replacementPreview](nil), confirm: ui.NewSignal[*searchReplacementRequest](nil),
	}
}

type searchView struct {
	a            *app
	root         string
	controls     *searchControls
	inputs       [searchFieldCount]*ui.TextInputElement
	results      *ui.Signal[*searchResults]
	selected     *ui.Signal[workspace.ContentMatch]
	expanded     *ui.Set[workspace.ContentMatch]
	tree         *ui.TreeElement[workspace.ContentMatch, workspace.ContentMatch]
	queued       bool
	focusDetails bool
	cursors      [searchFieldCount]searchCursor
}

func (v *searchView) query() searchQuery {
	q := searchQuery{text: v.a.query.Get(), paths: v.a.mode.Get() == 0}
	if !q.paths {
		f := v.controls
		q.options = workspace.SearchOptions{MatchCase: f.matchCase.Get(), WholeWord: f.wholeWord.Get(), Regex: f.regex.Get(),
			Include: f.include.Get(), Exclude: f.exclude.Get(), Folder: f.folder.Get(), OpenFilesOnly: f.openOnly.Get()}
	}
	return q
}

func (a *app) searchPane(root string) {
	a.searchPaneIn(root, true, nil)
}

func (a *app) searchPaneIn(root string, showHeader bool, els map[workbenchViewID]ui.Element) {
	v := &searchView{a: a, root: root, controls: &a.searchOptions,
		results: ui.NewSignal(&searchResults{}), selected: ui.NewSignal(workspace.ContentMatch{}), expanded: ui.NewSet[workspace.ContentMatch]()}
	v.controls.view = v
	ui.OnCleanup(func() {
		v.controls.preview.Set(nil)
		v.controls.confirm.Set(nil)
		v.controls.view = nil
	})
	// The search form remains editable while its preview is open.
	ui.Watch(func() bool {
		p := v.controls.preview.Get()
		return p != nil && (!v.controls.replacing.Get() || v.results.Get() != p.results || a.tabs.active.Get() != p.group)
	}, func(stale, _ bool) {
		if stale {
			v.controls.preview.Set(nil)
		}
	})
	if showHeader {
		v.headerIn(els)
	} else {
		v.headerIn(nil)
	}
	v.form()
	v.resultTree()
	v.replaceAllDialog()
	watchSearch(a, root, v.query, v.show)
	a.focusSearch()
}

func (v *searchView) headerIn(els map[workbenchViewID]ui.Element) {
	a := v.a
	hdr := ui.Row().Style(fixedRow, s.Height(36), s.Padding(0, 12, 0, 20), s.Gap(4)).
		ContextMenu(func(m *ui.Menu) {
			a.stylePopupMenu(m)
			a.viewMoveMenu(m, viewSearch)
		})
	a.attachViewDrag(hdr, viewSearch)
	if els != nil {
		els[viewSearch] = hdr
		ui.OnCleanup(func() { delete(els, viewSearch) })
	}
	hdr.Children(func() {
		ui.Text(strings.ToUpper(loc.Search())).Style(single, flex, s.FontSize(12))
		v.historyButton()
		iconButton(refreshIcon, loc.SearchRefresh(), func() { a.refresh.Update(func(n int) int { return n + 1 }) }).Style(searchToolStyle)
		iconButton(clearResultsIcon, loc.SearchClear(), func() {
			v.rememberSearch()
			a.query.Set("")
			v.controls.include.Set("")
			v.controls.exclude.Set("")
			v.controls.replace.Set("")
			v.controls.folder.Set("")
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
			a.stylePopupMenu(m)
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
					a.searchInput = v.field(queryInput, loc.FilesSearchQuery(), func() string {
						if content() {
							return loc.Search()
						}
						return loc.FilesNameOrPath()
					}).Search().OnTextKey(v.key)
					ui.OnCleanup(func() {
						if a.searchInput == v.inputs[queryInput] {
							a.searchInput = nil
						}
					})
					ui.Show(content, func() {
						searchToggle(loc.SearchMatchCase(), f.matchCase, func() { ui.Text("Aa").Style(s.FontSize(13)) }).
							Tooltip(a.keys.hint(loc.SearchMatchCase(), "search.matchCase"))
						searchToggle(loc.SearchWholeWord(), f.wholeWord, func() { ui.Text("ab").Style(s.FontSize(12), s.Underline(true)) }).
							Tooltip(a.keys.hint(loc.SearchWholeWord(), "search.wholeWord"))
						searchToggle(loc.SearchRegex(), f.regex, func() { icon(regexSearchIcon, 16) }).
							Tooltip(a.keys.hint(loc.SearchRegex(), "search.regex"))
					})
				})
				ui.Show(replace, func() {
					ui.Row().Style(fixedRow, s.Width(s.Fill), s.Gap(3)).Children(func() {
						ui.Row().Style(searchFieldStyle, flex, s.Width(0)).Children(func() {
							v.field(replaceInput, loc.CmdReplace(), loc.CmdReplace)
							a.preserveCaseToggle(f.preserveCase, "search.preserveCase")
						})
						iconButton(replaceAllIcon, loc.SearchReplaceAll(), v.askReplaceAll).
							Tooltip(a.keys.hint(loc.SearchReplaceAll(), "search.replaceAll")).
							Disabled(func() bool {
								r := v.results.Get()
								return f.busy.Get() || len(r.hits) == 0 || r.truncated || v.unchanged(r.hits)
							})
					})
				})
			})
		})
		ui.Show(content, func() {
			hasFolder := func() bool { return f.folder.Get() != "" }
			ui.Row().Style(fixedRow, s.Width(s.Fill), s.Height(20), s.MarginTop(3), s.PaddingLeft(18), s.Justify(s.End)).Children(func() {
				ui.Show(hasFolder, func() {
					ui.Text(f.folder).Style(small, single, flex, s.PaddingRight(4)).Tooltip(f.folder)
					iconButton(closeIcon, loc.SearchClearFolder(), func() {
						f.folder.Set("")
						a.focusSearch()
					}).Style(searchToolStyle, s.Height(18))
				}, func() {
					ui.Show(f.details, func() {
						ui.Text(loc.SearchIncludes()).Style(small, single, flex, s.PaddingRight(4))
					})
				})
				iconButton(searchMoreIcon, loc.SearchDetails(), v.toggleDetails).Style(searchToolStyle, s.Height(18),
					s.When(func() bool {
						return !f.details.Get() && (f.include.Get() != "" || f.exclude.Get() != "" || f.openOnly.Get())
					}, s.Background(chosen), s.TextColor(link))).
					Tooltip(a.keys.hint(loc.SearchDetails(), "search.details"))
			})
			ui.Show(f.details, func() {
				ui.Column().Style(s.Width(s.Fill), s.Padding(2, 0, 8, 18), s.Gap(4)).Children(func() {
					ui.Show(hasFolder, func() {
						ui.Text(loc.SearchIncludes()).Style(small)
					})
					ui.Row().Style(searchFieldStyle).Children(func() {
						v.field(includeInput, loc.SearchIncludes(), func() string { return "*.go, src" })
						searchToggle(loc.SearchInOpen(), f.openOnly, func() { icon(filesIcon, 15) })
					})
					ui.Text(loc.SearchExcludes()).Style(small, s.PaddingTop(3))
					ui.Row().Style(searchFieldStyle).Children(func() {
						v.field(excludeInput, loc.SearchExcludes(), func() string { return "**/test/**, *.log" })
					})
				})
			})
		})
	})
	ui.Text(func() string { return v.results.Get().message }).Role(ui.RoleStatus).Style(small, s.Padding(0, 12, 6, 20), s.NoShrink(true)).
		Hidden(func() bool { return v.results.Get().message == "" })
}
