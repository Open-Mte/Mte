package app

import (
	"fmt"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"mte/internal/loc"
	"mte/internal/workspace"
)

func (a *app) textInput(query *ui.Signal[string], input *ui.TextInputElement) {
	c := ui.Current()
	root := a.root.Peek()
	results := ui.NewSignalFunc([]workspace.ContentMatch(nil), slices.Equal)
	selected := ui.NewSignal(workspace.ContentMatch{})
	summary := ui.NewSignal("")
	var pending, queued bool
	accept := func(hit workspace.ContentMatch) {
		if pending {
			queued = true
			return
		}
		if hit.Path == "" || !a.quick.open.Peek() || root != a.root.Peek() {
			return
		}
		a.quick.open.Set(false)
		a.openFile(filepath.Join(root, hit.Path), hit.Line, hit.Column)
	}
	key := func(hit workspace.ContentMatch) workspace.ContentMatch { return hit }
	var list *ui.ListElement[workspace.ContentMatch, workspace.ContentMatch]
	input.OnSubmit(func() { accept(selected.Peek()) }).OnTextKey(func(k ui.TextKey) bool {
		return movePick(k, results.Peek(), key, selected, list)
	})
	ui.Show(func() bool { return len(results.Get()) == 0 }, func() {
		ui.Show(func() bool { return summary.Get() != "" }, func() {
			a.pickEmptyRow(summary.Get)
		})
	}, func() {
		ui.Text(summary).Role(ui.RoleStatus).Style(single, small, s.Padding(2, 10))
	})
	list = ui.List(results, key, func(hit workspace.ContentMatch, row ui.ListRow) {
		item := row.Element().Style(a.listRowStyle(row.Selected)).OnClick(func() { accept(hit) }).Tooltip(hit.Path)
		ui.Effect(func() {
			if row.Selected() {
				input.ActiveDescendant(item)
			}
		})
		ui.Column().Style(flex, s.Gap(2)).Children(func() {
			ui.Row().Style(fixedRow, s.Gap(6)).Children(func() {
				a.fileMark(hit.Path)
				ui.Text(filepath.Base(hit.Path)).Style(single, s.MaxWidth(s.Percent(48)))
				dir := filepath.Dir(hit.Path)
				if dir == "." {
					dir = ""
				}
				detail := s.Of(small, s.When(row.Selected, s.TextColor(pickStrong)))
				ui.Text(dir).Style(single, detail, flex)
				ui.Text(loc.Location(strconv.Itoa(hit.Line), strconv.Itoa(hit.DisplayColumn))).Style(detail, s.NoShrink(true))
			})
			ui.Spans([]ui.Span{
				{Text: hit.Text[:hit.Start]},
				{Text: hit.Text[hit.Start:hit.End], Style: a.palette().textHitStyle},
				{Text: hit.Text[hit.End:]},
			}).Style(single, s.PaddingLeft(22), s.FontSize(12))
		})
	}).Select(selected).KeepFocus().SelectionColor(s.Transparent).SelectionTextColor(ink).
		RowStyle(s.Of(pickRowLayout, s.PaddingRight(17))).
		RowHeight(43).RowLabel(func(hit workspace.ContentMatch) string {
		return fmt.Sprintf("%s:%d:%d %s", hit.Path, hit.Line, hit.DisplayColumn, hit.Text)
	}).Label(loc.QuickContentResults())
	input.Controls(list.Element)
	ui.OnCleanup(func() { input.ActiveDescendant(ui.Element{}); input.Controls(ui.Element{}) })
	size := c.Size()
	list.ScrollbarStyle(pickScrollbar).Style(s.Width(s.Fill),
		s.When(func() bool { return len(results.Get()) > 0 }, pickListUnderPad),
		s.Height(func() float32 {
			available := size.Get().Height - pickPanelTop - 100
			n := min(8, len(results.Get()), max(0, int(available/43)))
			if n == 0 {
				return 0
			}
			return 43*float32(n) + 6
		}))
	watchSearch(a, root, func() searchQuery {
		return searchQuery{text: strings.TrimPrefix(strings.TrimPrefix(query.Get(), "%"), " "), quick: true}
	}, func(batch searchBatch) {
		rows := batch.hits
		pending = batch.pending
		summary.Set(batch.message)
		results.Set(rows)
		if len(rows) == 0 {
			queued = false
			selected.Set(workspace.ContentMatch{})
			input.ActiveDescendant(ui.Element{})
			return
		}
		selected.Set(rows[0])
		list.ScrollTo(0, s.Start)
		if queued {
			accept(rows[0])
		}
	})
}
