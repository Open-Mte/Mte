package app

import (
	"cmp"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"mte/internal/loc"
	"mte/internal/symbols"
)

const (
	outlineSortPosition = "position"
	outlineSortName     = "name"
	outlineSortCategory = "category"
)

var outlineMatchBG = themed("#fef0c7", "#4d3e1e")

func (a *app) setOutlinePreference(key, value string) {
	scope := userScope
	if a.root.Peek() != "" && a.prefs.layers[workspaceScope].Peek()[key] != "" {
		scope = workspaceScope
	}
	a.changePreference(scope, key, value)
}

func (a *app) outlineSection(folded *ui.Signal[bool]) {
	a.outlineSectionIn(folded, nil)
}

func (a *app) outlineSectionIn(folded *ui.Signal[bool], els map[workbenchViewID]ui.Element) {
	collapse := a.dock.outlineCollapse
	ui.Show(func() bool { return a.prefs.get(outlineEnabled, workspaceScope) == "true" }, func() {
		hdr := ui.Row().Style(fixedRow, s.Height(27), s.PaddingRight(8), s.Gap(2),
			s.BorderWidth(1, 0, 0, 0), s.BorderColor(line), s.Hover(s.Background(hover))).
			ContextMenu(func(m *ui.Menu) {
				a.stylePopupMenu(m)
				a.viewMoveMenu(m, viewOutline)
			})
		a.attachViewDrag(hdr, viewOutline)
		if els != nil {
			els[viewOutline] = hdr
			ui.OnCleanup(func() { delete(els, viewOutline) })
		}
		hdr.Children(func() {
			btn := ui.ButtonBase().Label(loc.FileOutline()).KeepFocus().
				Style(flex, s.Width(0), s.Height(s.Fill), s.Align(s.Center), s.Justify(s.Start), s.PaddingX(8), s.Gap(5)).
				OnClick(func() { folded.Set(!folded.Peek()) }).Children(func() {
				icon(downIcon, 14).Style(s.When(folded, s.Rotate(-90)))
				ui.Text(loc.FileOutline()).Style(single, s.FontSize(12), s.FontWeight(s.Bold))
			})
			a.attachViewDrag(btn, viewOutline)
			ui.Show(func() bool { return !folded.Get() }, func() {
				a.outlineActions(collapse)
			})
		})
		ui.Show(func() bool { return !folded.Get() && a.isViewVisible(viewOutline) }, func() {
			ui.Column().Style(s.Width(s.Fill), s.Height(s.Percent(35)), s.MaxHeight(380), s.NoShrink(true)).Children(func() {
				ui.DynamicOn(a.currentView, func(view documentView) {
					if view.doc == nil || view.doc.edit == nil || view.rendered {
						hint(loc.QuickSymbolNoFile())
						return
					}
					a.outlineTree(view.doc, collapse)
				})
			})
		})
	})
}

func (a *app) outlineActions(collapse *ui.Signal[int]) {
	iconButton(collapseResultsIcon, loc.OutlineCollapseAll(), func() {
		collapse.Update(func(n int) int { return n + 1 })
	}).KeepFocus().Style(s.Width(23), s.Height(23))
	ui.ButtonBase().Style(tool, s.Width(23), s.Height(23)).KeepFocus().
		Label(loc.OutlineMoreActions()).Tooltip(loc.OutlineMoreActions()).
		Menu(func(m *ui.Menu) {
			a.stylePopupMenu(m)
			follow := a.pref(outlineFollowCursor) == "true"
			filter := a.pref(outlineFilterOnType) == "true"
			order := a.pref(outlineSortOrder)
			m.Item(loc.OutlineFollowCursor()).Checked(follow).OnClick(func() {
				a.setOutlinePreference(outlineFollowCursor, strconv.FormatBool(!follow))
			})
			m.Item(loc.OutlineFilterOnType()).Checked(filter).OnClick(func() {
				a.setOutlinePreference(outlineFilterOnType, strconv.FormatBool(!filter))
			})
			m.Separator()
			for _, opt := range []struct {
				label string
				value string
			}{
				{loc.OutlineSortByPosition(), outlineSortPosition},
				{loc.OutlineSortByName(), outlineSortName},
				{loc.OutlineSortByCategory(), outlineSortCategory},
			} {
				m.Item(opt.label).Checked(order == opt.value).OnClick(func() {
					a.setOutlinePreference(outlineSortOrder, opt.value)
				})
			}
		}).Children(func() { icon(moreGitIcon, 15) })
}

type outlineRows struct {
	roots    []symbols.Symbol
	children map[symbols.Symbol][]symbols.Symbol
	matches  []symbols.Symbol
	matched  map[symbols.Symbol]bool
	first    symbols.Symbol
}

func filterOutline(index *fileOutline, query string) *outlineRows {
	return buildOutlineRows(index, query, true, outlineSortPosition)
}

func buildOutlineRows(index *fileOutline, query string, filterOnType bool, sortOrder string) *outlineRows {
	out := &outlineRows{children: make(map[symbols.Symbol][]symbols.Symbol)}
	if index == nil {
		return out
	}
	query = strings.ToLower(strings.TrimSpace(query))
	include := make(map[symbols.Symbol]bool)
	if query != "" {
		out.matched = make(map[symbols.Symbol]bool)
		for _, row := range index.rows {
			target := row.Name
			if row.Container != "" {
				target = row.Container + "." + row.Name
			}
			if strings.Contains(strings.ToLower(target), query) {
				out.matched[row] = true
				for cur := row; cur.Name != "" && !include[cur]; cur = index.parent[cur] {
					include[cur] = true
				}
			}
		}
	}
	for _, row := range index.rows {
		if query != "" && filterOnType && !include[row] {
			continue
		}
		if parent, ok := index.parent[row]; ok {
			out.children[parent] = append(out.children[parent], row)
		} else {
			out.roots = append(out.roots, row)
		}
	}
	if sortOrder != "" && sortOrder != outlineSortPosition {
		cmpSym := outlineComparator(sortOrder)
		slices.SortStableFunc(out.roots, cmpSym)
		for parent, kids := range out.children {
			slices.SortStableFunc(kids, cmpSym)
			out.children[parent] = kids
		}
	}
	if query != "" {
		var collect func([]symbols.Symbol)
		collect = func(items []symbols.Symbol) {
			for _, sym := range items {
				if out.matched[sym] {
					out.matches = append(out.matches, sym)
				}
				collect(out.children[sym])
			}
		}
		collect(out.roots)
		if len(out.matches) > 0 {
			out.first = out.matches[0]
		}
	}
	return out
}

func outlineComparator(order string) func(a, b symbols.Symbol) int {
	compareName := func(a, b symbols.Symbol) int {
		if c := cmp.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name)); c != 0 {
			return c
		}
		if c := cmp.Compare(a.Name, b.Name); c != 0 {
			return c
		}
		if c := cmp.Compare(a.Line, b.Line); c != 0 {
			return c
		}
		return cmp.Compare(a.Column, b.Column)
	}
	if order == outlineSortCategory {
		return func(a, b symbols.Symbol) int {
			if c := cmp.Compare(symbolCategoryRank(a.Kind), symbolCategoryRank(b.Kind)); c != 0 {
				return c
			}
			return compareName(a, b)
		}
	}
	return compareName
}

func symbolCategoryRank(kind string) int {
	switch kind {
	case "namespace":
		return 1
	case "class":
		return 2
	case "interface":
		return 3
	case "struct":
		return 4
	case "enum":
		return 5
	case "type":
		return 6
	case "method":
		return 7
	case "function":
		return 8
	case "property":
		return 9
	case "field":
		return 10
	case "constant":
		return 11
	case "variable":
		return 12
	case "heading":
		return 13
	default:
		return 14
	}
}

func outlineRowIndex(r *outlineRows, expanded *ui.Set[symbols.Symbol], target symbols.Symbol) int {
	if r == nil || target.Name == "" {
		return -1
	}
	idx := 0
	var walk func([]symbols.Symbol) bool
	walk = func(items []symbols.Symbol) bool {
		for _, sym := range items {
			if sym == target {
				return true
			}
			idx++
			if expanded.PeekHas(sym) && walk(r.children[sym]) {
				return true
			}
		}
		return false
	}
	if walk(r.roots) {
		return idx
	}
	return -1
}

func outlineTypedChar(k ui.KeyEvent) string {
	if k.Mods&^ui.Shift != 0 {
		return ""
	}
	shift := k.Mods&ui.Shift != 0
	switch {
	case k.Key >= ui.KeyA && k.Key <= ui.KeyZ:
		base := rune('a' + k.Key - ui.KeyA)
		if shift {
			base = rune('A' + k.Key - ui.KeyA)
		}
		return string(base)
	case k.Key >= ui.Key0 && k.Key <= ui.Key9:
		if shift {
			if k.Key == ui.Key4 {
				return "$"
			}
			return ""
		}
		return string(rune('0' + k.Key - ui.Key0))
	case k.Key == ui.KeyMinus:
		if shift {
			return "_"
		}
		return "-"
	case k.Key == ui.KeyPeriod && !shift:
		return "."
	default:
		return ""
	}
}

type outlineCursorState struct {
	query        string
	filterOnType bool
	follow       bool
	cursor       symbols.Symbol
	firstMatch   symbols.Symbol
}

func (a *app) outlineTree(d *document, collapse *ui.Signal[int]) {
	data := d.observeOutline()
	query := ui.NewSignal("")
	filterOpen := ui.NewSignal(false)
	followCursor := func() bool { return a.prefs.get(outlineFollowCursor, workspaceScope) == "true" }
	filterOnType := func() bool { return a.prefs.get(outlineFilterOnType, workspaceScope) == "true" }
	sortOrder := func() string { return a.prefs.get(outlineSortOrder, workspaceScope) }

	rows := ui.NewMemo(func() *outlineRows {
		return buildOutlineRows(data.Get(), query.Get(), filterOnType(), sortOrder())
	})
	expanded := ui.NewSet[symbols.Symbol]()
	selected := ui.NewSignal(symbols.Symbol{})
	treeFocused := ui.NewSignal(false)
	reveal := func(sym symbols.Symbol, focus bool) { a.revealSymbol(d, sym, focus) }
	jump := func(sym symbols.Symbol) { reveal(sym, true) }

	var tree *ui.TreeElement[symbols.Symbol, symbols.Symbol]
	var filterInput *ui.TextInputElement

	expandAncestors := func(sym symbols.Symbol) {
		index := data.Peek()
		if index == nil || sym.Name == "" {
			return
		}
		for parent := index.parent[sym]; parent.Name != ""; parent = index.parent[parent] {
			expanded.Add(parent)
		}
	}
	scrollToSymbol := func(sym symbols.Symbol) {
		if tree == nil || sym.Name == "" {
			return
		}
		if i := outlineRowIndex(rows.Peek(), expanded, sym); i >= 0 {
			tree.ScrollTo(i, 0)
		}
	}
	closeFilter := func(focusTree bool) {
		query.Set("")
		filterOpen.Set(false)
		if focusTree && tree != nil && tree.Valid() {
			tree.Focus()
		}
	}
	openFilter := func(ch string) {
		if ch != "" {
			query.Set(query.Peek() + ch)
		}
		if !filterOpen.Peek() {
			filterOpen.Set(true)
			return
		}
		if filterInput != nil && filterInput.Valid() {
			n := utf8.RuneCountInString(query.Peek())
			if ch == "" {
				filterInput.SetTextSelection(0, n)
			} else {
				filterInput.SetTextSelection(n, n)
			}
			filterInput.Focus()
		}
	}
	stepMatch := func(forward bool) {
		r := rows.Peek()
		list := r.matches
		if len(list) == 0 {
			return
		}
		i := slices.Index(list, selected.Peek())
		var next symbols.Symbol
		switch {
		case i < 0 && forward:
			next = list[0]
		case i < 0:
			next = list[len(list)-1]
		case forward:
			next = list[(i+1)%len(list)]
		default:
			next = list[(i-1+len(list))%len(list)]
		}
		selected.Set(next)
		expandAncestors(next)
		scrollToSymbol(next)
	}

	matchBadge := func() string {
		r := rows.Get()
		if len(r.matches) == 0 {
			return "0"
		}
		if i := slices.Index(r.matches, selected.Get()); i >= 0 {
			return strconv.Itoa(i+1) + "/" + strconv.Itoa(len(r.matches))
		}
		return strconv.Itoa(len(r.matches))
	}

	ui.Show(filterOpen.Get, func() {
		ui.OnCleanup(func() { filterInput = nil })
		ui.Row().Style(fixedRow, s.Width(s.Fill), s.Padding(3, 8, 5, 8)).Children(func() {
			ui.Row().Style(fixedRow, flex, s.Height(24), s.PaddingX(5), s.Gap(3),
				s.Background(s.Palette.Surface), s.BorderWidth(1), s.BorderColor(s.Palette.Border), s.Radius(3),
				s.FocusWithin(s.BorderColor(s.Palette.Focus))).Children(func() {
				in := ui.TextInputBase(query).Placeholder(loc.QuickSearchSymbols()).OnSubmit(func() {
					jump(selected.Peek())
				})
				filterInput = in
				in.Label(loc.QuickSearchSymbols()).Style(flex, s.Width(0), s.Height(s.Fill), s.FontSize(12), s.PlaceholderColor(muted)).FocusRing(false)
				in.OnTextKey(func(k ui.TextKey) bool {
					switch {
					case k.Mods == ui.Cmd && k.Key == ui.KeyF:
						in.SetTextSelection(0, utf8.RuneCountInString(query.Peek()))
						return true
					case k.Mods == 0 && k.Key == ui.KeyEscape:
						closeFilter(true)
						return true
					case k.Mods == 0 && (k.Key == ui.KeyDown || k.Key == ui.KeyUp):
						stepMatch(k.Key == ui.KeyDown)
						return true
					}
					return false
				})
				in.Focus()
				if pos := utf8.RuneCountInString(query.Peek()); pos > 0 {
					in.SetTextSelection(pos, pos)
				}
				ui.Text(matchBadge).Style(s.FontSize(11), s.NoShrink(true),
					s.TextColor(func() s.Color {
						if len(rows.Get().matches) == 0 {
							return red
						}
						return muted
					})).Hidden(func() bool { return strings.TrimSpace(query.Get()) == "" })
				ui.ButtonBase().Label(loc.OutlineFilterOnType()).Tooltip(loc.OutlineFilterOnType()).KeepFocus().
					Checked(filterOnType).
					Style(action, s.Width(18), s.Height(18), s.Radius(3), s.Checked(s.Background(chosen), s.TextColor(link))).
					OnClick(func() {
						a.setOutlinePreference(outlineFilterOnType, strconv.FormatBool(a.pref(outlineFilterOnType) != "true"))
					}).Children(func() { icon(filterIcon, 12) })
				ui.ButtonBase().Label(loc.Close()).Tooltip(loc.Close()).KeepFocus().
					Style(action, s.Width(18), s.Height(18), s.Radius(3)).
					OnClick(func() { closeFilter(true) }).Children(func() { icon(closeIcon, 12) })
			})
		})
	})

	message := ui.NewMemo(func() string {
		switch index := data.Get(); {
		case index == nil:
			return loc.QuickLoadingSymbols()
		case index.tooLarge:
			return loc.OutlineTooLarge()
		case len(index.rows) == 0:
			return loc.QuickEmptySymbols()
		case len(rows.Get().roots) == 0:
			return loc.QuickNoSymbols()
		default:
			return ""
		}
	})
	ui.Text(message).Style(small, s.Padding(4, 10)).Role(ui.RoleStatus).Hidden(func() bool { return message.Get() == "" })

	roots := func() []symbols.Symbol { return rows.Get().roots }
	children := func(sym symbols.Symbol) []symbols.Symbol { return rows.Get().children[sym] }
	key := func(sym symbols.Symbol) symbols.Symbol { return sym }
	tree = ui.Tree(roots, key, children, func(sym symbols.Symbol, row ui.TreeRow) {
		mark := symbolMark(sym.Kind)
		r := strconv.Itoa(sym.Line + 1)
		double := false
		matched := func() bool {
			return !filterOnType() && rows.Get().matched[sym] && !row.Selected()
		}
		row.Element().Style(s.When(matched, s.Background(outlineMatchBG))).
			Tooltip(mark.label() + " · " + sym.Name + " · " + loc.QuickSymbolLine(r)).
			OnPointer(func(ev ui.PointerEvent) {
				if ev.Kind == ui.PointerPress {
					double = ev.Clicks == 2
				}
			}).
			OnClick(func() {
				if !double {
					reveal(sym, false)
				}
				double = false
			})
		icon(mark.icon, 15).Style(s.TextColor(mark.color))
		ui.Text(sym.Name).Style(single, flex, s.FontSize(13))
		ui.Text(r).Style(small, s.NoShrink(true),
			s.When(func() bool { return row.Selected() && treeFocused.Get() }, s.TextColor(s.Palette.AccentText)))
	}).Expanded(expanded).Select(selected).Indent(12).RowHeight(23).OnActivate(jump).
		RowLabel(func(sym symbols.Symbol) string { return sym.Name }).Label(loc.QuickFileSymbols()).
		Style(fill, s.Padding(0))
	tree.RowStyle(s.Of(s.Padding(0, 12, 0, 5), s.Gap(5), s.Radius(0), s.Hover(s.Background(hover))))
	tree.OnFocus(treeFocused.Set)
	tree.OnKey(func(k ui.KeyEvent) bool {
		switch {
		case k.Mods == ui.Cmd && k.Key == ui.KeyF:
			openFilter("")
			return true
		case k.Mods == 0 && k.Key == ui.KeyEscape:
			if filterOpen.Peek() || query.Peek() != "" {
				closeFilter(true)
			} else {
				a.activeEditor().Focus()
			}
			return true
		case k.Mods == 0 && k.Key == ui.KeySpace:
			reveal(selected.Peek(), false)
			return true
		case k.Mods == 0 && k.Key == ui.KeyBackspace && filterOpen.Peek():
			if q := query.Peek(); q != "" {
				_, size := utf8.DecodeLastRuneInString(q)
				query.Set(q[:len(q)-size])
			}
			if filterInput != nil && filterInput.Valid() {
				n := utf8.RuneCountInString(query.Peek())
				filterInput.SetTextSelection(n, n)
				filterInput.Focus()
			}
			return true
		}
		if ch := outlineTypedChar(k); ch != "" {
			openFilter(ch)
			return true
		}
		return false
	})

	seenParents := make(map[symbols.Symbol]bool)
	ui.Watch(data.Get, func(index, _ *fileOutline) {
		if index == nil {
			clear(seenParents)
			expanded.Clear()
			return
		}
		activeParents := make(map[symbols.Symbol]bool)
		for _, parent := range index.parent {
			activeParents[parent] = true
		}
		for p := range seenParents {
			if !activeParents[p] {
				delete(seenParents, p)
				expanded.Delete(p)
			}
		}
		for p := range activeParents {
			if !seenParents[p] {
				seenParents[p] = true
				expanded.Add(p)
			}
		}
	})

	lastCollapse := collapse.Peek()
	ui.Watch(collapse.Get, func(n, _ int) {
		if n == lastCollapse {
			return
		}
		lastCollapse = n
		expanded.Clear()
		if index := data.Peek(); index != nil {
			cur := selected.Peek()
			root := cur
			for p := index.parent[root]; p.Name != ""; p = index.parent[p] {
				root = p
			}
			if root != cur {
				selected.Set(root)
			}
		}
	})

	ui.Watch(func() outlineCursorState {
		q := strings.TrimSpace(query.Get())
		if q != "" {
			return outlineCursorState{
				query:        q,
				filterOnType: filterOnType(),
				firstMatch:   rows.Get().first,
			}
		}
		follow := followCursor()
		if !follow {
			return outlineCursorState{}
		}
		return outlineCursorState{
			follow: true,
			cursor: data.Get().at(d.edit.CursorPos()),
		}
	}, func(next, prev outlineCursorState) {
		if next.query != "" {
			r := rows.Peek()
			if next.filterOnType {
				for parent := range r.children {
					expanded.Add(parent)
				}
			}
			target := next.firstMatch
			if prev.query == next.query && r.matched[selected.Peek()] {
				target = selected.Peek()
			}
			selected.Set(target)
			expandAncestors(target)
			scrollToSymbol(target)
			return
		}
		if !next.follow {
			return
		}
		selected.Set(next.cursor)
		expandAncestors(next.cursor)
		scrollToSymbol(next.cursor)
	})
}
