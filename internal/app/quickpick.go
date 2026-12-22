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
	Icon                                  *ui.SVG
}

type statusPicker struct {
	title  string
	items  []pickItem
	choose func(string)
}

func (a *app) pick(title string, items []pickItem, choose func(string)) {
	a.picker.Set(&statusPicker{title, items, choose})
}

var (
	pickMuted    = themed("#767676", "#ababab")
	pickBorder   = themed("#e3e3e3", "#414141")
	pickSelected = themed("#e8e8e8", "#04395e")
	pickStrong   = themed("#101010", "#f1f1f1")
	pickPanel = s.Of(s.Width(602), s.MaxWidth(s.Fill), s.Background(themed("#f8f8f8", "#252526")),
		s.Radius(6), s.Overflow(s.Clip), s.BorderWidth(1), s.BorderColor(pickBorder),
		s.Shadow(s.BoxShadow{Y: 6, Blur: 26, Color: s.RGBA(0, 0, 0, 0.24)}))
	pickInputBox = s.Of(s.Width(s.Fill), s.Padding(6, 6, 4, 6), s.NoShrink(true))
	pickInput    = s.Of(s.Width(s.Fill), s.Height(26), s.PaddingX(6), s.Radius(3),
		s.FontSize(13), s.TextColor(ink), s.PlaceholderColor(pickMuted), s.Background(s.Palette.Surface),
		s.BorderWidth(1), s.BorderColor(s.Palette.Focus), s.NoShrink(true))
	pickRow = s.Of(s.Direction(s.Horizontal), s.Align(s.Center), s.PaddingX(10), s.Gap(6),
		s.Radius(0), s.TextColor(ink), s.Hover(s.Background(themed("#efefef", "#303033"))))
	pickScrollbar = ui.ScrollbarStyle{TrackWidth: 6, ThumbWidth: 6, Flush: true}
)

// Center navigation and settings pickers below the window controls,
// independent of the editor's position and the sidebar width.
func quickPickPanel(open *ui.Signal[bool], title string, content func()) {
	bar := ui.Current().TitleBar()
	ui.DialogBase(open, func(back, panel ui.Element) {
		back.Style(s.Justify(s.Start), s.Align(s.Center), s.Padding(0, 12, 10, 12),
			s.PaddingTop(func() float32 { return max(38, bar.Get().Height) + 6 }))
		panel.Label(title).Style(pickPanel)
		ui.Column().Style(s.Width(s.Fill), s.FontSize(13), s.TextColor(ink)).Children(content)
	})
}

func (a *app) pickerView() {
	ui.DynamicOn(a.picker.Get, func(p *statusPicker) {
		if p == nil {
			return
		}
		open := ui.NewSignal(true)
		quickPickPanel(open, p.title, func() {
			p.content(func(id string) {
				open.Set(false)
				p.choose(id)
			})
		})
		ui.Watch(open.Get, func(shown, _ bool) {
			if !shown && a.picker.Peek() == p {
				a.picker.Set(nil)
				if !a.confirm.Peek() && !a.scm.dialogOpen() {
					a.activeEditor().Focus()
				}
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

func (p *statusPicker) content(choose func(string)) {
	query := ui.NewSignal("")
	results := ui.NewMemoFunc(func() []pickItem { return p.filter(query.Get()) }, slices.Equal)
	chosen := ui.NewSignal("")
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
		input = ui.TextInputBase(query).Placeholder(p.title).OnSubmit(func() {
			if id := chosen.Peek(); id != "" {
				choose(id)
			}
		}).OnTextKey(func(k ui.TextKey) bool {
			return movePick(k, results.Peek(), key, chosen, list)
		})
		input.Label(p.title).Role(ui.RoleComboBox).Style(pickInput).FocusRing(false).Focus()
		input.AutoComplete(ui.AutoCompleteList).HasPopup(ui.PopupListBox)
	})
	list = ui.List(results, key, func(it pickItem, row ui.ListRow) {
		r := row.Element().Style(s.When(row.Selected, s.Hover())).OnClick(func() { choose(it.ID) })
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
		renderTitle := func() {
			if it.Icon != nil {
				icon(it.Icon, 14).Style(s.NoShrink(true), s.TextColor(pickMuted), s.When(row.Selected, s.TextColor(pickStrong)))
			} else if it.IconPath != "" {
				fileMark(it.IconPath)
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
	}).Select(chosen).KeepFocus().SelectionColor(pickSelected).SelectionTextColor(pickStrong).
		RowStyle(pickRow).RowLabel(func(it pickItem) string { return it.Title }).Label(loc.QuickChoices())
	if !twoLine {
		list.RowHeight(compactHeight)
	}
	size, bar := ui.Current().Size(), ui.Current().TitleBar()
	list.ScrollbarStyle(pickScrollbar).Style(s.Width(s.Fill), s.PaddingBottom(4), s.Height(func() float32 {
		available := size.Get().Height - max(38, bar.Get().Height) - 64
		items := results.Get()
		if len(items) == 0 {
			return 0
		}
		if !twoLine {
			return min(max(0, available), float32(min(16, len(items)))*compactHeight+4)
		}
		var total float32 = 4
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
	ui.Watch(query.Get, func(_, _ string) {
		if items := results.Peek(); len(items) > 0 {
			chosen.Set(items[0].ID)
			list.ScrollTo(0, s.Start)
		} else {
			chosen.Set("")
			input.ActiveDescendant(ui.Element{})
		}
	})
	ui.Show(func() bool { return len(results.Get()) == 0 }, func() {
		ui.Text(loc.QuickNoChoices()).Role(ui.RoleStatus).Style(s.Padding(6, 11), s.TextColor(pickMuted))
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
