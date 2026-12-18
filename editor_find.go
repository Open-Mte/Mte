package main

import (
	"strconv"
	"unicode/utf8"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"

	"mte/internal/loc"
)

var (
	findPreviousIcon  = glyph(`<path d="M12 20V4m-7 7 7-7 7 7"/>`)
	findNextIcon      = glyph(`<path d="M12 4v16m-7-7 7 7 7-7"/>`)
	findSelectionIcon = glyph(`<path d="M3 5h18M3 12h2M3 19h12M8 9h13v6H8z"/>`)
	findButtonStyle   = s.Of(s.Width(22), s.Height(22), s.Disabled(s.Opacity(.45)))
)

type findStatus struct {
	label string
	found bool
}

func editorFindStatus(f *editor.FindBar) findStatus {
	// Status is the editor's change signal, including when the user steps
	// through matches or edits one side of a comparison.
	if f.Status().Get() == "" {
		return findStatus{}
	}
	if f.Invalid().Get() {
		return findStatus{label: loc.EditorFindInvalid()}
	}
	count, current := f.Matches()
	if count == 0 {
		return findStatus{label: loc.EditorFindEmpty()}
	}
	return findStatus{label: loc.EditorFindCount(strconv.Itoa(current+1), strconv.Itoa(count)), found: true}
}

type editorFind struct {
	app          *app
	state        *editor.State
	preserveCase *ui.Signal[bool]
	scope        *editor.State
}

// Keep the fields mounted as the split view narrows, moving the controls
// beneath the query.
func (v editorFind) render(bar ui.Element, f *editor.FindBar) {
	if v.state != nil && f.CanReplace() {
		ui.Effect(func() {
			if !f.InSelection().Get() {
				v.scope = nil
			} else if f.Query().Get() != "" && v.scope == nil {
				// The finder captures its scope on the first non-empty query.
				v.trackScope()
			}
		})
	}
	bar.Label(loc.FindInFile()).Style(s.Width(430), s.MinWidth(0), s.MaxWidth(s.Fill), s.Y(-6),
		s.Padding(3, 4, 3, 2), s.Radius(0, 0, 5, 5), s.BorderWidth(1), s.BorderColor(pickBorder),
		s.Background(panelBG), s.TextColor(ink), s.FontSize(13),
		s.Shadow(s.BoxShadow{Y: 3, Blur: 10, Color: s.RGBA(0, 0, 0, .23)}))
	keys := v.app.keys
	status := ui.NewMemo(func() findStatus { return editorFindStatus(f) })
	disabled := func() bool { return !status.Get().found }
	const controlsWidth = 174
	var query, replacement *ui.TextInputElement
	replace := func() { v.replaceOne(f) }
	replaceAll := func() { v.replaceAll(f, query, replacement) }
	replacing := f.Replacing()
	row := ui.Row().Style(s.Width(s.Fill), s.Align(s.Stretch))
	row.Children(func() {
		if f.CanReplace() {
			label := loc.SearchToggleReplace()
			ui.ButtonBase().Label(label).Tooltip(label).KeepFocus().Expanded(replacing).Style(action, s.Width(18)).
				OnClick(func() {
					replacing.Set(!replacing.Peek())
					if !replacing.Peek() {
						query.Focus()
					}
				}).Children(func() { icon(rightIcon, 16).Style(s.When(replacing, s.Rotate(90))) })
		}
		ui.Column().Style(flex, s.Width(0), s.Gap(4)).Children(func() {
			ui.Row().Style(s.Width(s.Fill), s.Wrap(true), s.Gap(4), s.Align(s.Center), s.Justify(s.End)).Children(func() {
				ui.Row().Style(searchFieldStyle, flex, s.Width(164),
					s.When(f.Invalid(), s.BorderColor(red), s.FocusWithin(s.BorderColor(red)))).Children(func() {
					query = f.QueryInput(searchField(f.Query(), loc.CmdFind(), loc.CmdFind).Search())
					query.Invalid(f.Invalid())
					searchToggle(loc.SearchMatchCase(), f.CaseSensitive(), func() { ui.Text("Aa").Style(s.FontSize(13)) }).
						Tooltip(keys.hint(loc.SearchMatchCase(), "find.matchCase"))
					searchToggle(loc.SearchWholeWord(), f.WholeWord(), func() { ui.Text("ab").Style(s.FontSize(12), s.Underline(true)) }).
						Tooltip(keys.hint(loc.SearchWholeWord(), "find.wholeWord"))
					searchToggle(loc.SearchRegex(), f.Regexp(), func() { icon(regexSearchIcon, 16) }).
						Tooltip(keys.hint(loc.SearchRegex(), "find.regex"))
				})
				ui.Row().Style(fixedRow, s.Width(controlsWidth), s.NoShrink(false), s.MinWidth(0), s.Height(24), s.Gap(1)).Children(func() {
					count := ui.Text(func() string { return status.Get().label }).Role(ui.RoleStatus).Style(single, flex, s.FontSize(12), s.TextAlign(s.Center),
						s.TextColor(ink), s.When(disabled, s.TextColor(red))).Tooltip(func() string {
						if f.Invalid().Get() {
							return loc.SearchBadRegex()
						}
						return f.Status().Get()
					})
					query.ErrorMessage(count)
					iconButton(findPreviousIcon, loc.CmdFindPrevious(), f.Previous).Style(findButtonStyle).Disabled(disabled).
						Tooltip(loc.CmdFindPrevious() + "  " + ui.ShortcutText(ui.Shift, ui.KeyEnter))
					iconButton(findNextIcon, loc.CmdFindNext(), f.Next).Style(findButtonStyle).Disabled(disabled).
						Tooltip(loc.CmdFindNext() + "  " + ui.ShortcutText(0, ui.KeyEnter))
					searchToggle(loc.CmdFindInSelection(), f.InSelection(), func() { icon(findSelectionIcon, 16) }).
						Tooltip(keys.hint(loc.CmdFindInSelection(), "editor.findInSelection"))
					iconButton(closeIcon, loc.Close(), f.Close).Style(findButtonStyle).Tooltip(loc.Close() + "  " + ui.ShortcutText(0, ui.KeyEscape))
				})
			})
			if !f.CanReplace() {
				return
			}
			ui.Row().Hidden(func() bool { return !replacing.Get() }).Style(fixedRow, s.Width(s.Fill), s.Gap(4)).Children(func() {
				ui.Row().Style(searchFieldStyle, flex, s.Width(0)).Children(func() {
					replacement = searchField(f.Replacement(), loc.CmdReplace(), loc.CmdReplace).OnSubmit(replace)
					if v.preserveCase != nil {
						v.app.preserveCaseToggle(v.preserveCase, "find.preserveCase")
					}
				})
				ui.Row().Style(fixedRow, s.Width(controlsWidth), s.MaxWidth(s.Percent(48)), s.Gap(1)).Children(func() {
					iconButton(replaceHitIcon, loc.SearchReplaceOne(), replace).Style(findButtonStyle).Disabled(disabled)
					iconButton(replaceAllIcon, loc.SearchReplaceAll(), replaceAll).Style(findButtonStyle).Disabled(disabled).
						Tooltip(keys.hint(loc.SearchReplaceAll(), "find.replaceAll"))
				})
			})
		})
	})
	v.shortcuts(f, query, replacement, replaceAll)
}

func (v editorFind) shortcuts(f *editor.FindBar, query, replacement *ui.TextInputElement, replaceAll func()) {
	replacing := f.Replacing()
	toggle := func(flag *ui.Signal[bool]) func() {
		return func() { flag.Set(!flag.Peek()) }
	}
	actions := map[string]func(){
		"editor.find": func() {
			query.Focus()
			query.SetTextSelection(0, utf8.RuneCountInString(f.Query().Peek()))
		},
		"editor.findNext":        f.Next,
		"editor.findPrevious":    f.Previous,
		"editor.findInSelection": toggle(f.InSelection()),
		"find.previous":          f.Previous,
		"find.matchCase":         toggle(f.CaseSensitive()),
		"find.wholeWord":         toggle(f.WholeWord()),
		"find.regex":             toggle(f.Regexp()),
		"find.selectAll": func() {
			if query.Focused() {
				f.SelectAll()
			}
		},
	}
	if replacement != nil {
		actions["editor.findReplace"] = func() {
			replacing.Set(true)
			// Wait for the hidden replacement row to become focusable.
			ui.Current().Post(func() {
				if replacement.Valid() && replacing.Peek() {
					replacement.Focus()
				}
			})
		}
		if v.preserveCase != nil {
			actions["find.preserveCase"] = func() {
				if replacing.Peek() {
					v.preserveCase.Set(!v.preserveCase.Peek())
				}
			}
		}
		actions["find.replaceAll"] = func() {
			if replacement.Focused() {
				replaceAll()
			}
		}
	}
	bind := func(in *ui.TextInputElement) {
		in.OnKey(func(k ui.KeyEvent) bool {
			if in.Composing() {
				return false
			}
			if v.app.scopedKey(k, actions) {
				return true
			}
			// A removed Replace All key must not insert a line in the
			// document when the replacement field lets the key bubble up.
			if k.Key == ui.KeyEnter && k.Mods&^ui.Shift != 0 {
				return true
			}
			// MyGo's built-in find bar handles these even if the app
			// removed their bindings. Ignore them after a remap.
			if ui.Cmd == ui.Super {
				return k.Key == ui.KeyG && k.Mods&^ui.Shift == ui.Cmd
			}
			return k.Key == ui.KeyF3 && k.Mods&^ui.Shift == 0
		})
	}
	bind(query)
	if replacement != nil {
		bind(replacement)
		query.OnTextKey(func(k ui.TextKey) bool {
			if k.Key == ui.KeyTab && k.Mods == 0 && replacing.Peek() {
				replacement.Focus()
				return true
			}
			return false
		})
		replacement.OnShortcut(ui.Shift, ui.KeyTab, func() { query.Focus() })
	}
}
