package app

import (
	"slices"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"mte/internal/loc"
)

type pickItem struct {
	ID, Title, Detail, Subtitle, Keywords string
	Group, Hint, IconPath                 string
	Icon                                  uiIcon
}

type statusPicker struct {
	title          string
	items          []pickItem
	choose         func(string)
	initial        string
	onPreview      func(string)
	onCancel       func()
	multi          bool
	selected       []string
	onToggle       func(id string, checked *ui.Set[string])
	onConfirmMulti func([]string)
}

func (a *app) showPicker(p *statusPicker) {
	a.setModalHost(a.focusedAux)
	a.picker.Set(p)
}

func (a *app) pick(title string, items []pickItem, choose func(string)) {
	a.showPicker(&statusPicker{title: title, items: items, choose: choose})
}

var (
	pickMuted       = s.Palette.TextMuted
	pickBorder      = s.Palette.Border
	pickSelected    = s.Palette.Selection
	pickStrong      = s.Palette.Text
	pickPanelShadow = s.BoxShadow{Y: 6, Blur: 26, Color: s.RGBA(0, 0, 0, 0.24)}
	pickPanel       = s.Of(s.Width(602), s.MaxWidth(s.Fill), s.Background(s.Palette.Inverse),
		s.Radius(6), s.Overflow(s.Clip), s.BorderWidth(1), s.BorderColor(pickBorder),
		s.Shadow(pickPanelShadow))
	pickInputBox = s.Of(s.Width(s.Fill), s.Padding(6, 6, 4, 6), s.NoShrink(true))
	pickInput    = s.Of(s.Width(s.Fill), s.Height(26), s.PaddingX(6), s.Radius(3),
		s.FontSize(13), s.TextColor(ink), s.Background(s.Palette.Surface),
		s.BorderWidth(1), s.BorderColor(s.Palette.Focus), s.NoShrink(true))
	pickRowLayout = s.Of(s.Direction(s.Horizontal), s.Align(s.Center), s.PaddingX(8), s.Gap(6),
		s.Radius(3), s.TextColor(ink))
	pickListPad      = s.Padding(2, 6, 6, 6)
	pickListUnderPad = s.Padding(0, 6, 6, 6)
	pickScrollbar    = ui.ScrollbarStyle{TrackWidth: 6, ThumbWidth: 6, Flush: true}
)

func (a *app) pickEmptyRow(text func() string) {
	ui.Box().Style(s.Width(s.Fill), pickListPad, s.NoShrink(true)).Children(func() {
		ui.Row().Style(fixedRow, s.Width(s.Fill), s.Height(24), s.PaddingX(8), s.Radius(3), s.FontSize(13),
			a.themeStyle(tpListActiveSel)).Children(func() {
			ui.Text(text).Role(ui.RoleStatus).Style(single)
		})
	})
}

const pickPanelTop float32 = 6

// Center navigation and settings pickers near the top of the window over the
// command center, independent of the editor's position and the sidebar width.
func quickPickPanel(open *ui.Signal[bool], title string, content func()) {
	ui.DialogBase(open, func(back, panel ui.Element) {
		back.Style(s.Justify(s.Start), s.Align(s.Center), s.Padding(pickPanelTop, 12, 10, 12))
		panel.Label(title).Style(pickPanel)
		ui.Column().Style(s.Width(s.Fill), s.FontSize(13), s.TextColor(ink)).Children(content)
	})
}

func (a *app) pickerView() {
	a.pickerViewFor(nil)
}

func (a *app) pickerViewFor(host *auxWindow) {
	ui.DynamicOn(func() *statusPicker {
		if !a.isModalHost(host) {
			return nil
		}
		return a.picker.Get()
	}, func(p *statusPicker) {
		if p == nil {
			return
		}
		open := ui.NewSignal(true)
		committed := false
		restoreFocus := func() {
			if a.picker.Peek() == nil && !a.confirm.Peek() && !a.scm.dialogOpen() &&
				!a.prefs.open.Peek() && !a.keys.open.Peek() && !a.quick.open.Peek() {
				a.activeEditor().Focus()
			}
		}
		quickPickPanel(open, p.title, func() {
			finish := func() {
				committed = true
				open.Set(false)
				if a.picker.Peek() == p {
					a.picker.Set(nil)
				}
			}
			p.content(a, func(id string) {
				finish()
				if p.choose != nil {
					p.choose(id)
				}
				restoreFocus()
			}, func(ids []string) {
				finish()
				if p.onConfirmMulti != nil {
					p.onConfirmMulti(ids)
				}
				restoreFocus()
			})
		})
		ui.Watch(open.Get, func(shown, _ bool) {
			if !shown && a.picker.Peek() == p {
				if !committed && p.onCancel != nil {
					p.onCancel()
				}
				a.picker.Set(nil)
				restoreFocus()
			}
		})
	})
}

// Keep exact and contiguous matches ahead of fuzzy matches, while retaining
// the original order within each group of settings.
func (p *statusPicker) filter(query string) []pickItem {
	query = strings.TrimSpace(strings.ToLower(query))
	if query == "" {
		return p.items
	}
	terms := strings.Fields(query)
	var exact, matches, fuzzy []pickItem
	for _, it := range p.items {
		if strings.EqualFold(it.Title, query) {
			exact = append(exact, it)
			continue
		}
		haystack := strings.ToLower(strings.Join([]string{it.Title, it.Detail, it.Subtitle, it.Keywords, it.Group}, " "))
		partial, ok := false, true
		for _, term := range terms {
			if strings.Contains(haystack, term) {
				continue
			}
			partial = true
			ok = fuzzyMatch(haystack, term)
			if !ok {
				break
			}
		}
		if !ok {
			continue
		}
		if partial {
			fuzzy = append(fuzzy, it)
		} else {
			matches = append(matches, it)
		}
	}
	return append(append(exact, matches...), fuzzy...)
}

func (p *statusPicker) content(a *app, choose func(string), confirmMulti func([]string)) {
	query := ui.NewSignal("")
	results := ui.NewMemoFunc(func() []pickItem { return p.filter(query.Get()) }, slices.Equal)
	chosen := ui.NewSignal("")
	var checked *ui.Set[string]
	if p.multi {
		checked = ui.NewSet(p.selected...)
	} else {
		checked = ui.NewSet[string]()
	}
	toggle := func(id string) {
		if p.onToggle != nil {
			p.onToggle(id, checked)
			return
		}
		checked.Toggle(id)
	}
	submitMulti := func() {
		ids := make([]string, 0, len(p.items))
		for _, it := range p.items {
			if checked.PeekHas(it.ID) {
				ids = append(ids, it.ID)
			}
		}
		confirmMulti(ids)
	}
	twoLine := slices.ContainsFunc(p.items, func(it pickItem) bool { return it.Subtitle != "" })
	const (
		compactHeight float32 = 24
		actionHeight  float32 = 26
		richHeight    float32 = 44
	)
	key := func(it pickItem) string { return it.ID }
	var list *ui.ListElement[pickItem, string]
	var input *ui.TextInputElement
	ui.Box().Style(pickInputBox).Children(func() {
		makeInput := func(extra ...s.Attr) {
			input = ui.TextInputBase(query).Placeholder(p.title).OnSubmit(func() {
				if p.multi {
					submitMulti()
					return
				}
				if id := chosen.Peek(); id != "" {
					choose(id)
				}
			}).OnTextKey(func(k ui.TextKey) bool {
				if p.multi && k.Mods == 0 && k.Key == ui.KeySpace && query.Peek() == "" {
					if id := chosen.Peek(); id != "" {
						toggle(id)
					}
					return true
				}
				return movePick(k, results.Peek(), key, chosen, list)
			})
			attrs := append([]s.Attr{a.themeStyle(tpPickInput)}, extra...)
			input.Label(p.title).Role(ui.RoleComboBox).Style(attrs...).FocusRing(false).Focus()
			input.AutoComplete(ui.AutoCompleteList).HasPopup(ui.PopupListBox)
		}
		if p.multi {
			ui.Row().Style(fixedRow, s.Width(s.Fill), s.Gap(6)).Children(func() {
				makeInput(flex, s.Width(0))
				ui.ButtonBase().Label(loc.QuickPickConfirm()).
					Style(fixedRow, s.Height(26), s.PaddingX(10), s.Radius(3), s.NoShrink(true),
						s.Background(s.Palette.Accent), s.TextColor(s.Palette.AccentText),
						s.Hover(s.Opacity(0.9))).
					OnClick(submitMulti).
					Children(func() {
						ui.Text(loc.QuickPickConfirm()).Style(single, s.FontSize(12.5), s.FontWeight(s.Medium))
					})
			})
		} else {
			makeInput()
		}
	})
	list = ui.List(results, key, func(it pickItem, row ui.ListRow) {
		r := row.Element().Style(a.listRowStyle(row.Selected)).OnClick(func() {
			if p.multi {
				chosen.Set(it.ID)
				toggle(it.ID)
				return
			}
			choose(it.ID)
		})
		if twoLine {
			if it.Subtitle != "" {
				r.Style(s.Height(richHeight))
			} else {
				r.Style(s.Height(actionHeight))
			}
		}
		if desc := strings.TrimSpace(it.Detail + " " + it.Subtitle); desc != "" {
			r.Description(desc)
		}
		ui.Effect(func() {
			if row.Selected() {
				input.ActiveDescendant(r)
			}
		})
		firstInGroup := func() bool {
			i, items := row.Index(), results.Get()
			return i == 0 || i > 0 && i < len(items) && items[i-1].Group != it.Group
		}
		if it.Group != "" {
			ui.Show(func() bool { return row.Index() > 0 && firstInGroup() }, func() {
				ui.Box().Style(s.Position(s.Absolute), s.Top(0), s.Left(0), s.Right(0), s.Height(1), s.Background(pickBorder))
			})
		}
		if p.multi {
			isChecked := func() bool { return checked.Has(it.ID) }
			ui.Box().Style(
				s.Width(15), s.Height(15), s.Radius(3), s.NoShrink(true),
				s.Align(s.Center), s.Justify(s.Center), s.BorderWidth(1),
				s.BorderColor(func() s.Color {
					if isChecked() {
						return blue
					}
					return pickBorder
				}),
				s.Background(func() s.Color {
					if isChecked() {
						return blue
					}
					return s.Palette.Surface
				}),
			).Children(func() {
				ui.Show(isChecked, func() {
					icon(confirmCheckIcon, 11).Style(s.TextColor(s.Palette.AccentText))
				})
			})
		}
		renderTitle := func() {
			if it.Icon != "" {
				icon(it.Icon, 14).Style(s.NoShrink(true), s.TextColor(pickMuted), s.When(row.Selected, s.TextColor(pickStrong)))
			} else if it.IconPath != "" {
				a.fileMark(it.IconPath)
			}
			ui.Text(it.Title).Style(single, s.FontSize(13), s.When(it.Detail == "", flex))
			if it.Detail != "" {
				ui.Text(it.Detail).Style(single, flex, s.FontSize(12), s.TextColor(pickMuted), s.When(row.Selected, s.TextColor(pickStrong)))
			}
		}
		if it.Subtitle != "" {
			ui.Column().Style(flex, s.Width(0), s.Justify(s.Center), s.Gap(2)).Children(func() {
				ui.Row().Style(fixedRow, s.Width(s.Fill), s.Gap(6)).Children(renderTitle)
				ui.Text(it.Subtitle).Style(single, s.Width(s.Fill), s.FontSize(12), s.TextColor(pickMuted), s.When(row.Selected, s.TextColor(pickStrong)))
			})
		} else {
			renderTitle()
		}
		if it.Group != "" {
			ui.Show(firstInGroup, func() {
				ui.Text(it.Group).Style(s.NoShrink(true), s.FontSize(11), s.TextColor(pickMuted), s.When(row.Selected, s.TextColor(pickStrong)))
			})
		}
		if it.Hint != "" {
			ui.Text(it.Hint).Style(s.FontSize(12), s.NoShrink(true), s.TextColor(pickMuted), s.When(row.Selected, s.TextColor(pickStrong)))
		}
	}).Select(chosen).KeepFocus().SelectionColor(s.Transparent).SelectionTextColor(ink).
		RowStyle(pickRowLayout).
		RowLabel(func(it pickItem) string { return it.Title }).Label(loc.QuickChoices())
	if !twoLine {
		list.RowHeight(compactHeight)
	}
	size := ui.Current().Size()
	list.ScrollbarStyle(pickScrollbar).Style(s.Width(s.Fill),
		s.When(func() bool { return len(results.Get()) > 0 }, pickListPad),
		s.Height(func() float32 {
			available := size.Get().Height - pickPanelTop - 64
			items := results.Get()
			if len(items) == 0 {
				return 0
			}
			if !twoLine {
				return min(max(0, available), float32(min(16, len(items)))*compactHeight+8)
			}
			var total float32 = 8
			for _, it := range items {
				if it.Subtitle != "" {
					total += richHeight
				} else {
					total += actionHeight
				}
				if total >= 420 {
					total = 420
					break
				}
			}
			return min(max(0, available), total)
		}))
	input.Controls(list.Element)
	firstRun := true
	previewReady := false
	ui.Watch(query.Get, func(_, _ string) {
		items := results.Peek()
		if firstRun {
			firstRun = false
			if p.initial != "" {
				for i, it := range items {
					if it.ID == p.initial {
						chosen.Set(it.ID)
						list.ScrollTo(i, s.Center)
						previewReady = true
						return
					}
				}
			}
		}
		if len(items) > 0 {
			chosen.Set(items[0].ID)
			list.ScrollTo(0, s.Start)
		} else {
			chosen.Set("")
			input.ActiveDescendant(ui.Element{})
		}
		previewReady = true
	})
	if p.onPreview != nil {
		ui.Watch(chosen.Get, func(id, prev string) {
			if previewReady && id != "" && id != prev {
				p.onPreview(id)
			}
		})
	}
	ui.Show(func() bool { return len(results.Get()) == 0 }, func() {
		a.pickEmptyRow(loc.QuickNoChoices)
	})
}

// The search field keeps keyboard focus while arrows navigate the list.
func movePick[T any, K comparable](k ui.TextKey, items []T, key func(T) K, chosen *ui.Signal[K], list *ui.ListElement[T, K]) bool {
	if k.Mods != 0 {
		return false
	}
	step := 0
	switch k.Key {
	case ui.KeyUp:
		step = -1
	case ui.KeyDown:
		step = 1
	case ui.KeyPageUp:
		step = -7
	case ui.KeyPageDown:
		step = 7
	default:
		return false
	}

	if len(items) == 0 {
		return true
	}
	i := slices.IndexFunc(items, func(it T) bool { return key(it) == chosen.Peek() })
	i = max(0, min(len(items)-1, i+step))
	chosen.Set(key(items[i]))
	list.ScrollTo(i, 0)
	return true
}

func fuzzyMatch(text, term string) bool {
	for _, r := range term {
		i := strings.IndexRune(text, r)
		if i < 0 {
			return false
		}
		text = text[i+len(string(r)):]
	}
	return true
}
