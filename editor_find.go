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

// Read-only comparisons share the search row with text editors.
func renderEditorFind(bar ui.Element, f *editor.FindBar) {
	editorFind{}.render(bar, f)
}

type editorFind struct {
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
					searchToggle(loc.SearchMatchCase(), f.CaseSensitive(), func() { ui.Text("Aa").Style(s.FontSize(13)) })
					searchToggle(loc.SearchWholeWord(), f.WholeWord(), func() { ui.Text("ab").Style(s.FontSize(12), s.Underline(true)) })
					searchToggle(loc.SearchRegex(), f.Regexp(), func() { icon(regexSearchIcon, 16) })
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
					searchToggle(loc.CmdFindInSelection(), f.InSelection(), func() { icon(findSelectionIcon, 16) })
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
						preserveCaseToggle(v.preserveCase)
					}
				})
				ui.Row().Style(fixedRow, s.Width(controlsWidth), s.MaxWidth(s.Percent(48)), s.Gap(1)).Children(func() {
					iconButton(replaceHitIcon, loc.SearchReplaceOne(), replace).Style(findButtonStyle).Disabled(disabled)
					iconButton(replaceAllIcon, loc.SearchReplaceAll(), replaceAll).Style(findButtonStyle).Disabled(disabled).
						Tooltip(loc.SearchReplaceAll() + "  " + ui.ShortcutText(ui.Cmd, ui.KeyEnter))
				})
			})
		})
	})
	v.shortcuts(row, f, query, replacement, replaceAll)
}

func (v editorFind) shortcuts(row ui.Element, f *editor.FindBar, query, replacement *ui.TextInputElement, replaceAll func()) {
	replacing := f.Replacing()
	row.OnShortcut(ui.Cmd, ui.KeyF, func() {
		query.Focus()
		query.SetTextSelection(0, utf8.RuneCountInString(f.Query().Peek()))
	})
	option := searchOptionModifier()
	toggle := func(flag *ui.Signal[bool]) func() {
		return func() { flag.Set(!flag.Peek()) }
	}
	row.OnShortcut(option, ui.KeyL, toggle(f.InSelection()))
	row.OnShortcut(option, ui.KeyC, toggle(f.CaseSensitive()))
	row.OnShortcut(option, ui.KeyW, toggle(f.WholeWord()))
	row.OnShortcut(option, ui.KeyR, toggle(f.Regexp()))
	// Single-line inputs submit Enter and Shift+Enter only. Handle
	// modified Enter here before it reaches the editor underneath.
	query.OnTextKey(func(k ui.TextKey) bool {
		switch {
		case k.Key == ui.KeyEnter && k.Mods == ui.Alt:
			f.SelectAll()
		case k.Key == ui.KeyEnter && k.Mods == ui.Cmd:
			return true // Keep the editor from inserting a line break.
		case k.Key == ui.KeyTab && k.Mods == 0 && replacement != nil && replacing.Peek():
			replacement.Focus()
		default:
			return false
		}
		return true
	})
	if replacement == nil {
		return
	}
	if v.preserveCase != nil {
		row.OnShortcut(option, ui.KeyP, func() {
			if replacing.Peek() {
				v.preserveCase.Set(!v.preserveCase.Peek())
			}
		})
	}
	// The editor's replace shortcut should also work while typing in Find.
	mods, key := ui.Ctrl, ui.KeyH
	if ui.Cmd == ui.Super {
		mods, key = ui.Cmd|ui.Alt, ui.KeyF
	}
	row.OnShortcut(mods, key, func() {
		replacing.Set(true)
		// Wait for the hidden replacement row to become focusable.
		ui.Current().Post(func() {
			if replacement.Valid() && replacing.Peek() {
				replacement.Focus()
			}
		})
	})
	replacement.OnTextKey(func(k ui.TextKey) bool {
		switch {
		case k.Key == ui.KeyEnter && k.Mods == ui.Cmd:
			replaceAll()
		case k.Key == ui.KeyTab && k.Mods == ui.Shift:
			query.Focus()
		default:
			return false
		}
		return true
	})
}
