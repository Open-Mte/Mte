package app

import (
	"slices"
	"strings"
	"unicode/utf8"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"mte/internal/loc"
)

var (
	keyboardIcon   = glyph(`<rect x="1.5" y="4.5" width="21" height="15" rx="2"/><path d="M5 9h.4m3 0h.4m3 0h.4m3 0h.4m3 0h.4M5 12.25h.4m3 0h.4m3 0h.4m3 0h.4m3 0h.4M8 15.5h8"/>`)
	keyResetIcon   = glyph(`<path d="M3 4v6h6M3 10a9 9 0 1 1 2 8"/>`)
	keyRecordIcon  = glyph(`<circle cx="12" cy="12" r="9"/><circle cx="12" cy="12" r="4" fill="currentColor" stroke="none"/>`)
	keyWhenCell    = s.Of(single, s.Width(s.Percent(18)), s.PaddingRight(8))
	keyBindingCell = s.Of(single, s.Width(s.Percent(28)), s.PaddingRight(8))
	keySourceCell  = s.Of(single, s.Width(60))
)

// Match both the platform's label (⌘K ⌘S) and the keys one can type
// (cmd+k cmd+s). Quotes require the entire binding, including both strokes.
var keySearchAliases = strings.NewReplacer("cmd+", "super+", "command+", "super+", "option+", "alt+", "control+", "ctrl+", "win+", "super+")

func filterKeybindings(rows []keyRow, search string, modified bool) []keyRow {
	search = strings.ToLower(strings.TrimSpace(search))
	if search == "" && !modified {
		return rows
	}
	search = strings.TrimPrefix(search, "@keybinding:")
	exact := len(search) >= 2 && search[0] == '"' && search[len(search)-1] == '"'
	query := keySearchAliases.Replace(strings.Trim(search, `"`))
	if strings.Contains(query, "+") {
		if key, ok := parseHotkey(query); ok {
			query = strings.ToLower(key.accelerator())
		}
	}
	terms := strings.Fields(query)
	var results []keyRow
	for _, r := range rows {
		if modified && !r.modified {
			continue
		}
		text, accelerator := strings.ToLower(r.binding.String()), strings.ToLower(r.binding.accelerator())
		if exact {
			if text == query || accelerator == query {
				results = append(results, r)
			}
			continue
		}
		haystack := strings.ToLower(strings.Join([]string{r.group, r.title, r.id, r.when, r.aliases, text, accelerator}, " "))
		matches := true
		for _, term := range terms {
			switch {
			case term == "@source:user":
				matches = r.modified
			case term == "@source:default":
				matches = !r.modified
			case strings.HasPrefix(term, "@command:"):
				matches = strings.EqualFold(strings.TrimPrefix(term, "@command:"), r.id)
			default:
				matches = strings.Contains(haystack, term)
			}
			if !matches {
				break
			}
		}
		if matches {
			results = append(results, r)
		}
	}
	return results
}

func (a *app) openKeybindings() {
	if a.canRunMenu(false) {
		a.keys.open.Set(true)
	}
}

func (a *app) keybindingsView() {
	size, bar := ui.Current().Size(), ui.Current().TitleBar()
	ui.DialogBase(a.keys.open, func(back, panel ui.Element) {
		large := ui.NewSignal(false)
		closePanel := func() { a.keys.open.Set(false) }
		back.Style(s.Background(s.RGBA(0, 0, 0, 0.48)))
		panel.Label(loc.KeyboardShortcuts()).OnShortcut(0, ui.KeyEscape, closePanel).Style(s.Dynamic(func() s.Attr {
			v, top := size.Get(), max(38, bar.Get().Height)
			w, h := min(1152, max(692, v.Width*0.9)), min(v.Height-top*2-8, 786)
			var y float32
			if large.Get() {
				w, h, y = v.Width-12, v.Height-top-12, top/2
			}
			return s.Of(s.Width(w), s.Height(h), s.Y(y))
		}), s.Background(canvas), s.BorderWidth(1), s.BorderColor(pickBorder), s.Radius(9), s.Overflow(s.Clip),
			s.Shadow(s.BoxShadow{Y: 9, Blur: 36, Color: s.RGBA(0, 0, 0, .25)}), s.TextColor(ink), s.FontSize(13))
		ui.Row().Style(fixedRow, s.Height(34), s.PaddingX(10), s.Gap(5), settingsRule, s.Background(panelBG)).Children(func() {
			icon(keyboardIcon, 16)
			ui.Text(loc.KeyboardShortcuts()).Style(s.FontWeight(s.Semibold), s.TextColor(pickStrong))
			ui.Box().Style(flex)
			ui.DynamicOn(large.Get, func(full bool) {
				svg, title := expandIcon, loc.MaximizeSettings()
				if full {
					svg, title = shrinkIcon, loc.RestoreSettings()
				}
				settingsTool(svg, title, func() { large.Set(!full) })
			})
			settingsTool(closeIcon, loc.KeyClose(), closePanel)
		})
		ui.Column().Style(fill, s.Padding(14, 20, 12, 20), s.Height(0)).Children(func() {
			if err := a.keys.loadErr; err != nil {
				ui.Text(err.Error()).Role(ui.RoleAlert).Style(s.TextColor(red), s.PaddingBottom(8))
			}
			a.keybindingList(panel)
		})
	})
}

type keySelection struct {
	id    string
	index int
}

func keyIdentity(r keyRow) keySelection { return keySelection{r.id, r.index} }

func (a *app) keybindingList(panel ui.Element) {
	query := ui.NewSignal("")
	modified, record := ui.NewSignal(false), ui.NewSignal(false)
	editing := ui.NewSignal[*keyRow](nil)
	selected := ui.NewSignal(keySelection{})
	rows := ui.NewMemoFunc(a.keyRows, slices.Equal)
	results := ui.NewMemoFunc(func() []keyRow {
		return filterKeybindings(rows.Get(), query.Get(), modified.Get())
	}, slices.Equal)
	ui.Watch(func() bool { return record.Get() || editing.Get() != nil }, func(on, _ bool) { a.keys.recording.Set(on) })
	ui.OnCleanup(func() { a.keys.recording.Set(false) })

	edit := func(r keyRow) {
		record.Set(false)
		editing.Set(&r)
	}
	remove := func(r keyRow) {
		if err := a.changeKey(r, hotkey{}); err != nil {
			ui.Current().Toast(err.Error())
		}
	}
	reset := func(r keyRow) {
		if err := a.resetKey(r); err != nil {
			ui.Current().Toast(err.Error())
		}
	}
	current := func() (keyRow, bool) {
		for _, r := range results.Peek() {
			if keyIdentity(r) == selected.Peek() {
				return r, true
			}
		}
		return keyRow{}, false
	}
	var input *ui.TextInputElement
	var list *ui.ListElement[keyRow, keySelection]
	selectQuery := func() {
		input.SetTextSelection(0, utf8.RuneCountInString(query.Peek())).Focus()
	}
	showSame := func(binding hotkey) {
		editing.Set(nil)
		record.Set(false)
		modified.Set(false)
		// A conflicting prefix may be used only by two-stroke shortcuts.
		if slices.ContainsFunc(rows.Peek(), func(r keyRow) bool { return r.binding == binding }) {
			query.Set(`"` + binding.String() + `"`)
		} else {
			query.Set(strokeName(binding.first, true))
		}
		selectQuery()
	}
	var recorded hotkey
	ui.Row().Style(fixedRow, s.Height(30), s.PaddingX(4), s.Gap(2), s.MarginBottom(11), s.Radius(3),
		s.Background(s.Palette.Surface), s.BorderWidth(1), s.BorderColor(s.Palette.Border), s.FocusWithin(s.BorderColor(s.Palette.Focus))).Children(func() {
		icon(searchIcon, 15).Style(s.TextColor(muted), s.MarginX(4))
		input = ui.TextInputBase(query).Placeholder(loc.KeySearchPlaceholder()).ReadOnly(record).InputMethod(func() bool {
			return !record.Get()
		})
		input.Label(loc.KeySearchPlaceholder()).Style(flex, s.Height(s.Fill), s.FontSize(13), s.PlaceholderColor(pickMuted)).FocusRing(false).Focus()
		input.OnKey(func(k ui.KeyEvent) bool {
			if !record.Peek() {
				return false
			}
			switch {
			case k.Key == ui.KeyUnknown || k.Repeat:
			case k.Mods == 0 && (k.Key == ui.KeyEscape || k.Key == ui.KeyEnter):
				record.Set(false)
				selectQuery()
			default:
				recorded = recordKey(recorded, k)
				query.Set(`"` + recorded.String() + `"`)
			}
			return true
		}).OnFocus(func(on bool) {
			if !on {
				record.Set(false)
			}
		})
		input.OnSubmit(func() {
			if r, ok := current(); ok {
				edit(r)
			}
		}).OnTextKey(func(k ui.TextKey) bool {
			if k.Mods == 0 && k.Key == ui.KeyDown && len(results.Peek()) > 0 {
				list.Focus()
				return true
			}
			return false
		})
		settingsTool(closeIcon, loc.ClearSearch(), func() {
			recorded = hotkey{}
			query.Set("")
			input.Focus()
		}).KeepFocus().Hidden(func() bool { return query.Get() == "" })
		settingsTool(keyRecordIcon, loc.KeyRecord(), func() {
			record.Set(!record.Peek())
			recorded = hotkey{}
			selectQuery()
		}).KeepFocus().Checked(record).Style(s.Checked(s.Background(chosen), s.TextColor(red)))
		settingsTool(filterIcon, loc.KeyModified(), func() { modified.Set(!modified.Peek()) }).
			Checked(modified).Style(s.Checked(s.Background(chosen), s.TextColor(link)))
	})
	panel.OnShortcut(ui.Cmd, ui.KeyF, selectQuery)

	ui.Row().Style(fixedRow, s.PaddingX(6), s.Height(29), s.FontWeight(s.Semibold), settingsRule, s.TextColor(bright)).Children(func() {
		ui.Text(loc.KeyCommand()).Style(flex, s.PaddingLeft(29))
		ui.Text(loc.KeyBinding()).Style(keyBindingCell)
		ui.Text(loc.KeyWhen()).Style(keyWhenCell)
		ui.Text(loc.KeySource()).Style(keySourceCell)
		ui.Box().Style(s.Width(25))
	})
	ui.Text(loc.KeyEmpty()).Role(ui.RoleStatus).Style(s.Padding(12), s.TextColor(muted)).
		Hidden(func() bool { return len(results.Get()) > 0 })
	width := panel.Size()
	compact := func() bool { return width.Get().Width < 800 }
	list = ui.List(results, keyIdentity, func(r keyRow, row ui.ListRow) {
		row.Element().Group().Style(s.When(row.Selected, s.Hover())).ContextMenu(func(m *ui.Menu) {
			a.stylePopupMenu(m)
			m.Item(loc.KeyEdit()).OnClick(func() { edit(r) })
			if r.binding != (hotkey{}) {
				m.Item(loc.KeyAdd()).OnClick(func() { added := r; added.index = -1; edit(added) })
				m.Item(loc.KeyRemove()).OnClick(func() { remove(r) })
			}
			m.Item(loc.KeyReset()).Disabled(!r.modified).OnClick(func() { reset(r) })
			if r.binding != (hotkey{}) {
				m.Separator()
				m.Item(loc.KeySame()).OnClick(func() { showSame(r.binding) })
			}
		})
		actions := s.Of(s.Opacity(0), s.GroupHover(s.Opacity(1)), s.When(row.Selected, s.Opacity(1)))
		iconButton(exclusionEditIcon, loc.KeyEdit(), func() { edit(r) }).TabStop(false).Style(actions, s.MarginRight(4))
		ui.Row().Style(flex, s.Align(s.Center), s.PaddingRight(8)).Tooltip(loc.CmdGroup(r.group) + r.title).Children(func() {
			ui.Text(loc.CmdGroup(r.group)).Style(single, s.MarginRight(3), s.TextColor(muted)).Hidden(compact)
			ui.Text(r.title).Style(single)
		})
		ui.Row().Style(keyBindingCell, s.Align(s.Center), s.Gap(4), s.Overflow(s.Clip)).Tooltip(r.binding.String()).Children(func() {
			keyCaps(r.binding)
		})
		ui.Text(r.when).Style(keyWhenCell, s.TextColor(muted)).Tooltip(r.when)
		if r.modified {
			ui.Text(loc.User()).Style(keySourceCell, s.TextColor(link))
			iconButton(keyResetIcon, loc.KeyReset(), func() { reset(r) }).TabStop(false)
		} else {
			ui.Text(loc.KeyDefault()).Style(keySourceCell, s.TextColor(muted))
			ui.Box().Style(s.Width(25))
		}
	}).Select(selected).OnActivate(edit).RowLabel(func(r keyRow) string { return loc.CmdGroup(r.group) + r.title }).
		SelectionColor(chosen).SelectionTextColor(bright).
		RowHeight(30).RowStyle(s.Of(fixedRow, s.Direction(s.Horizontal), s.Radius(0), s.PaddingX(6), s.Gap(0), settingsRowHover)).
		Label(loc.KeyboardShortcuts()).Style(fill, s.Height(0))
	list.OnKey(func(k ui.KeyEvent) bool {
		if k.Mods != 0 || (k.Key != ui.KeyDelete && k.Key != ui.KeyBackspace) {
			return false
		}
		if r, ok := current(); ok && !k.Repeat && r.binding != (hotkey{}) {
			remove(r)
		}
		return true
	})
	input.Controls(list.Element)
	ui.WatchFunc(results.Get, func(items, _ []keyRow) {
		if len(items) == 0 {
			selected.Set(keySelection{})
		} else if _, ok := current(); !ok {
			selected.Set(keyIdentity(items[0]))
			list.ScrollTo(0, s.Start)
		}
	}, slices.Equal)
	a.keybindingRecorder(editing, showSame)
}

func keyCaps(binding hotkey) {
	for _, key := range strings.Fields(binding.String()) {
		ui.Text(key).Style(single, s.FontSize(12), s.TextColor(ink), s.Radius(3), s.Padding(1, 5),
			s.Background(panelBG), s.BorderWidth(1, 1, 2, 1), s.BorderColor(s.Palette.Border))
	}
}

func recordKey(prev hotkey, k ui.KeyEvent) hotkey {
	stroke := ui.KeyShortcut{Mods: k.Mods, Key: k.Key}
	if prev.first.IsZero() || !prev.second.IsZero() {
		return hotkey{first: stroke}
	}
	return hotkey{first: prev.first, second: stroke}
}

func (a *app) keybindingRecorder(editing *ui.Signal[*keyRow], showSame func(hotkey)) {
	ui.DialogFor(editing, func(r *keyRow, panel ui.Element) {
		draft := ui.NewSignal(hotkey{})
		problem := ui.NewSignal("")
		retry := false
		conflict := ui.NewMemo(func() string {
			if k := draft.Get(); !k.first.IsZero() {
				return a.keyConflict(*r, k)
			}
			return ""
		})
		panel.Label(loc.KeyEdit()).Style(s.Width(446), s.Padding(18), s.Gap(10), s.Background(canvas), s.TextColor(ink), s.FontSize(13)).
			Focusable().FocusRing(false).OnKey(func(k ui.KeyEvent) bool {
			switch {
			case k.Key == ui.KeyUnknown || k.Repeat:
			case k.Mods == 0 && k.Key == ui.KeyEscape:
				editing.Set(nil)
			case k.Mods == 0 && k.Key == ui.KeyEnter && !draft.Peek().first.IsZero():
				retry = true
				if conflict.Peek() == "" {
					if err := a.changeKey(*r, draft.Peek()); err != nil {
						problem.Set(err.Error())
					} else {
						editing.Set(nil)
					}
				}
			default:
				if retry {
					retry = false
					draft.Set(hotkey{})
				}
				problem.Set("")
				draft.Set(recordKey(draft.Peek(), k))
			}
			return true
		}).Focus()
		ui.Text(loc.CmdGroup(r.group)+r.title).Style(single, s.FontWeight(s.Semibold), s.TextColor(bright))
		ui.Text(loc.KeyPrompt()).Style(s.TextColor(muted))
		ui.Row().Style(fixedRow, s.Justify(s.Center), s.Height(40), s.Gap(6), s.Background(s.Palette.Surface),
			s.BorderWidth(1), s.BorderColor(s.Palette.Focus), s.Radius(3)).Children(func() {
			ui.DynamicOn(draft.Get, func(binding hotkey) {
				if binding.first.IsZero() {
					ui.Text(loc.KeyWaiting()).Style(s.TextColor(pickMuted))
					return
				}
				keyCaps(binding)
			})
		})
		ui.Show(func() bool { return conflict.Get() != "" }, func() {
			ui.ButtonBase().KeepFocus().OnClick(func() { showSame(draft.Peek()) }).Children(func() {
				ui.Text(func() string { return loc.KeyConflict(conflict.Get()) }).Style(s.TextColor(link))
			})
		})
		ui.Text(problem).Role(ui.RoleAlert).Style(s.TextColor(red)).Hidden(func() bool { return problem.Get() == "" })
	})
}
