package main

import (
	"slices"
	"strconv"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"mte/internal/loc"
	"mte/internal/symbols"
)

func (a *app) outlineSection(folded *ui.Signal[bool]) {
	ui.Show(func() bool { return a.prefs.get(outlineEnabled, workspaceScope) == "true" }, func() {
		ui.ButtonBase().Label(loc.FileOutline()).KeepFocus().
			Style(action, s.Justify(s.Start), s.Height(27), s.Width(s.Fill), s.PaddingX(8), s.Gap(6),
				s.Radius(0), s.BorderWidth(1, 0, 0, 0), s.BorderColor(line)).
			OnClick(func() { folded.Set(!folded.Peek()) }).Children(func() {
			icon(downIcon, 14).Style(s.When(folded, s.Rotate(-90)))
			ui.Text(loc.FileOutline()).Style(single, s.FontSize(12), s.FontWeight(s.Semibold))
		})
		ui.Show(func() bool { return !folded.Get() && !a.hidden.Get() }, func() {
			ui.Column().Style(s.Width(s.Fill), s.Height(s.Percent(35)), s.MaxHeight(380), s.NoShrink(true)).Children(func() {
				ui.DynamicOn(a.currentView, func(view documentView) {
					if view.doc == nil || view.doc.edit == nil || view.rendered {
						hint(loc.QuickSymbolNoFile())
						return
					}
					a.outlineTree(view.doc)
				})
			})
		})
	})
}

type outlineRows struct {
	roots    []symbols.Symbol
	children map[symbols.Symbol][]symbols.Symbol
	first    symbols.Symbol
}

func filterOutline(index *fileOutline, query string) *outlineRows {
	out := &outlineRows{children: make(map[symbols.Symbol][]symbols.Symbol)}
	if index == nil {
		return out
	}
	query = strings.ToLower(strings.TrimSpace(query))
	// Include the ancestors of a match so same-named members still have
	// their enclosing type, including when only the member name matched.
	include := make(map[symbols.Symbol]bool)
	if query != "" {
		for _, row := range index.rows {
			if strings.Contains(strings.ToLower(row.Container+"."+row.Name), query) {
				if out.first.Name == "" {
					out.first = row
				}
				for cur := row; cur.Name != "" && !include[cur]; cur = index.parent[cur] {
					include[cur] = true
				}
			}
		}
	}
	for _, row := range index.rows {
		if query != "" && !include[row] {
			continue
		}
		if parent, ok := index.parent[row]; ok {
			out.children[parent] = append(out.children[parent], row)
		} else {
			out.roots = append(out.roots, row)
		}
	}
	return out
}

func (a *app) outlineTree(d *document) {
	data := d.observeOutline()
	query := ui.NewSignal("")
	rows := ui.NewMemo(func() *outlineRows { return filterOutline(data.Get(), query.Get()) })
	expanded := ui.NewSet[symbols.Symbol]()
	selected := ui.NewSignal(symbols.Symbol{})
	jump := func(sym symbols.Symbol) { a.jumpToSymbol(d, sym) }
	ui.Row().Style(fixedRow, s.Padding(2, 8, 6), s.Width(s.Fill)).Children(func() {
		input := ui.TextInputBase(query).Placeholder(loc.QuickSearchSymbols()).OnSubmit(func() { jump(selected.Peek()) })
		input.Label(loc.QuickSearchSymbols()).Style(s.Width(s.Fill), s.Height(24), s.PaddingX(6), s.FontSize(12),
			s.Background(s.Palette.Surface), s.BorderWidth(1), s.BorderColor(s.Palette.Border), s.Radius(3))
		input.OnTextKey(func(k ui.TextKey) bool {
			if k.Mods == 0 && k.Key == ui.KeyEscape {
				k.SetText("")
				a.activeEditor().Focus()
				return true
			}
			return false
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
	tree := ui.Tree(roots, key, children, func(sym symbols.Symbol, row ui.TreeRow) {
		mark := symbolMark(sym.Kind)
		r := strconv.Itoa(sym.Line + 1)
		row.Element().Tooltip(mark.label() + " · " + sym.Name + " · " + loc.QuickSymbolLine(r)).OnClick(func() { jump(sym) })
		icon(mark.icon, 15).Style(s.TextColor(mark.color))
		ui.Text(sym.Name).Style(single, flex, s.FontSize(13))
		ui.Text(r).Style(small, s.NoShrink(true))
	}).Expanded(expanded).Select(selected).Indent(12).RowHeight(23).OnActivate(jump).
		RowLabel(func(sym symbols.Symbol) string { return sym.Name }).Label(loc.QuickFileSymbols()).
		Style(fill, s.Padding(0))
	tree.SelectionColor(chosen).SelectionTextColor(ink).RowStyle(s.Of(s.Padding(0, 12, 0, 5), s.Gap(5), s.Radius(0), s.Hover(s.Background(hover))))

	ui.Watch(rows.Get, func(next, _ *outlineRows) {
		expanded.Clear()
		for parent := range next.children {
			expanded.Add(parent)
		}
	})
	visible := ui.NewMemoFunc(func() []symbols.Symbol {
		var list []symbols.Symbol
		var visit func([]symbols.Symbol)
		visit = func(items []symbols.Symbol) {
			for _, row := range items {
				list = append(list, row)
				if expanded.Has(row) {
					visit(children(row))
				}
			}
		}
		visit(roots())
		return list
	}, slices.Equal)
	ui.Watch(func() symbols.Symbol {
		if strings.TrimSpace(query.Get()) != "" {
			return rows.Get().first
		}
		return data.Get().at(d.edit.CursorPos())
	}, func(current, _ symbols.Symbol) {
		selected.Set(current)
		index := data.Peek()
		if index != nil {
			for parent := index.parent[current]; parent.Name != ""; parent = index.parent[parent] {
				expanded.Add(parent)
			}
		}
		if i := slices.Index(visible.Peek(), current); i >= 0 {
			tree.ScrollTo(i, 0)
		}
	})
}
