package app

import (
	"context"
	"slices"
	"strconv"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"

	"mte/internal/loc"
	"mte/internal/symbols"
)

type symbolRow struct {
	symbols.Symbol
	target string // GoToLineBar expects one-based character positions.
}

func (d *document) symbolBuffer() *editor.Buffer {
	if d == nil || d.showingPreview() {
		return nil
	}
	if d.edit != nil {
		return d.edit.Buffer
	}
	if d.diff.ActiveSide() == editor.DiffOld {
		return d.diff.Old
	}
	return d.diff.New
}

func symbolRows(ctx context.Context, lang *editor.Language, src editor.Snapshot) []symbolRow {
	var rows []symbolRow
	symbols.ScanPositions(ctx, lang, src, func(sym symbols.Symbol, column int) {
		rows = append(rows, symbolRow{sym, strconv.Itoa(sym.Line+1) + ":" + strconv.Itoa(column)})
	})
	return rows
}

// Both symbol pickers preserve declaration order for equally good matches.
func filterSymbols[T any](ctx context.Context, rows []T, query string, symbol func(T) symbols.Symbol) []T {
	term, exact := strings.CutPrefix(strings.TrimSpace(query), "=")
	q := strings.ToLower(term)
	if q == "" && !exact {
		return rows
	}
	qualified := strings.Contains(q, ".")
	var groups [4][]T
	for i, row := range rows {
		if i%256 == 0 && ctx.Err() != nil {
			return nil
		}
		r := symbol(row)
		if exact {
			if r.Name == term {
				groups[0] = append(groups[0], row)
			}
			continue
		}
		name := strings.ToLower(r.Name)
		if qualified && r.Container != "" {
			name = strings.ToLower(r.Container) + "." + name
		}
		rank := 0
		switch {
		case name == q:
		case strings.HasPrefix(name, q):
			rank = 1
		case strings.Contains(name, q):
			rank = 2
		default:
			if !fuzzyMatch(name, q) {
				continue
			}
			rank = 3
		}
		groups[rank] = append(groups[rank], row)
	}
	return slices.Concat(groups[:]...)
}

func (a *app) symbolInput(query *ui.Signal[string], input *ui.TextInputElement) {
	buf := ui.Untrack(func() *editor.Buffer { return a.current().symbolBuffer() })
	if buf == nil {
		input.OnSubmit(nil).OnTextKey(nil)
		ui.Text(loc.QuickSymbolNoFile()).Role(ui.RoleStatus).Style(small, s.Padding(3, 10))
		return
	}
	q := &a.quick
	c := ui.Current()
	ctx, cancel := context.WithCancel(context.Background())
	ui.OnCleanup(cancel)
	message := ui.NewSignal(loc.QuickLoadingSymbols())
	items := ui.NewSignalFunc([]symbolRow(nil), slices.Equal)
	selected := ui.NewSignal("")
	loading, queued := true, false
	var all []symbolRow
	key := func(row symbolRow) string { return row.target }
	accept := func(id string) {
		if loading {
			queued = true
			return
		}
		if id == "" {
			return
		}
		selected.Set(id)
		// Let MyGo apply the preview before committing a clicked row,
		// which may differ from the row selected with the arrow keys.
		c.Post(func() {
			if ctx.Err() == nil && selected.Peek() == id {
				if g := q.jump.Peek(); g != nil && g.Text().Peek() == id {
					q.acceptJump()
				}
			}
		})
	}
	var list *ui.ListElement[symbolRow, string]
	input.OnSubmit(func() { accept(selected.Peek()) }).OnTextKey(func(k ui.TextKey) bool {
		return movePick(k, items.Peek(), key, selected, list)
	})
	ui.Watch(q.jump.Get, func(g, _ *editor.GoToLineBar) {
		if g != nil {
			ui.Watch(selected.Get, func(id, _ string) { g.Text().Set(id) })
		}
	})
	list = ui.List(items, key, func(row symbolRow, r ui.ListRow) {
		r.Element().Style(s.When(r.Selected, s.Hover())).OnClick(func() { accept(row.target) })
		mark := symbolMark(row.Kind)
		icon(mark.icon, 15).Style(s.TextColor(mark.color))
		ui.Text(row.Name).Style(single, s.MaxWidth(s.Percent(60)))
		ui.Text(row.Container).Style(single, flex, small)
		ui.Text(mark.label).Style(small, s.NoShrink(true))
		ui.Text(loc.QuickSymbolLine(strconv.Itoa(row.Line+1))).Style(small, s.NoShrink(true))
	}).Select(selected).KeepFocus().SelectionColor(pickSelected).SelectionTextColor(pickStrong).
		RowHeight(24).RowStyle(s.Of(pickRow, s.Gap(7))).RowLabel(func(row symbolRow) string { return row.Name }).Label(loc.QuickFileSymbols())
	size, bar := c.Size(), c.TitleBar()
	list.ScrollbarStyle(pickScrollbar).Style(s.Width(s.Fill), s.PaddingBottom(4), s.Height(func() float32 {
		n := len(items.Get())
		if n == 0 {
			return 0
		}
		return min(24*float32(min(16, n))+4, max(0, size.Get().Height-max(38, bar.Get().Height)-80))
	}))
	ui.Text(message).Role(ui.RoleStatus).Style(single, small, s.Padding(3, 10)).Hidden(func() bool { return message.Get() == "" })
	refresh := func() {
		rows := filterSymbols(ctx, all, strings.TrimPrefix(query.Peek(), "@"), func(r symbolRow) symbols.Symbol { return r.Symbol })
		items.Set(rows)
		switch {
		case len(all) == 0:
			message.Set(loc.QuickEmptySymbols())
		case len(rows) == 0:
			selected.Set("")
			message.Set(loc.QuickNoSymbols())
		default:
			message.Set("")
			selected.Set(rows[0].target)
			list.ScrollTo(0, s.Start)
		}
	}
	ui.Watch(query.Get, func(_, _ string) {
		queued = false
		if !loading {
			refresh()
		}
	})
	// Snapshot the live editor once per @ session, never re-read the file
	// from disk or re-parse it on each keystroke.
	src, lang := buf.Snapshot(), buf.Language()
	go func() {
		rows := symbolRows(ctx, lang, src)
		c.Post(func() {
			if ctx.Err() != nil {
				return
			}
			loading = false
			all = rows
			refresh()
			if queued {
				accept(selected.Peek())
			}
		})
	}()
}

type symbolStyle struct {
	label func() string
	icon  *ui.SVG
	color s.Color
}

var (
	methodIcon   = glyph(`<path d="M3 7l9-5 9 5v10l-9 5-9-5zM3 7l9 5 9-5m-9 5v10"/>`)
	typeIcon     = glyph(`<rect x="3" y="3" width="7" height="7" rx="1"/><rect x="14" y="14" width="7" height="7" rx="1"/><path d="M6.5 10v7.5H14M14 3h7v7h-7z"/>`)
	fieldIcon    = glyph(`<path d="M7 5H4v14h3M17 5h3v14h-3"/><circle cx="12" cy="12" r="3"/>`)
	headingIcon  = glyph(`<path d="M10 3L6 21M18 3l-4 18M4 9h17M3 15h17"/>`)
	purple       = themed("#7b36a8", "#c586c0")
	symbolStyles = map[string]symbolStyle{
		"function": {loc.QuickFunction, methodIcon, purple}, "method": {loc.QuickMethod, methodIcon, purple},
		"class": {loc.QuickClass, typeIcon, amber}, "struct": {loc.QuickStruct, typeIcon, amber},
		"interface": {loc.QuickInterface, typeIcon, link}, "type": {loc.QuickType, typeIcon, green},
		"enum": {loc.QuickEnum, typeIcon, amber}, "namespace": {loc.QuickNamespace, codeIcon, amber},
		"variable": {loc.QuickVariable, fieldIcon, link}, "constant": {loc.QuickConstant, fieldIcon, link},
		"field": {loc.QuickField, fieldIcon, link}, "property": {loc.QuickProperty, fieldIcon, link},
		"heading": {loc.QuickHeading, headingIcon, link},
	}
)

func symbolMark(kind string) symbolStyle {
	if m, ok := symbolStyles[kind]; ok {
		return m
	}
	return symbolStyle{loc.QuickOtherSymbol, codeIcon, muted}
}
