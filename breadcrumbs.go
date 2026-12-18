package main

import (
	"context"
	"path/filepath"
	"slices"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"mte/internal/loc"
	"mte/internal/symbols"
	"mte/internal/workspace"
)

var crumbStyle = s.Of(action, s.Height(23), s.MaxWidth(185), s.Gap(5), s.PaddingX(4), s.FontSize(12))

func crumbSeparator() {
	icon(rightIcon, 12).Style(s.TextColor(muted))
}

func (a *app) breadcrumbs(g *editorGroup, view documentView) {
	ui.Show(func() bool { return a.prefs.get(breadcrumbsEnabled, workspaceScope) == "true" }, func() {
		ui.Row().Role(ui.RoleNavigation).Label(loc.Breadcrumbs()).Style(fixedRow, s.Width(s.Fill),
			s.Height(28), s.PaddingX(8), s.Overflow(s.ScrollX)).
			ScrollbarStyle(ui.ScrollbarStyle{TrackWidth: 2, ThumbWidth: 2}).Children(func() {
			d := view.doc
			root, path := a.root.Peek(), a.relative(d.path)
			if !filepath.IsLocal(path) {
				root, path = filepath.Dir(d.path), filepath.Base(d.path)
			}
			var dirs []string
			for dir := filepath.Dir(path); dir != "."; dir = filepath.Dir(dir) {
				dirs = append(dirs, dir)
			}
			for _, dir := range slices.Backward(dirs) {
				a.fileCrumb(g, root, dir, dir, false)
				crumbSeparator()
			}
			if filepath.IsAbs(d.path) {
				a.fileCrumb(g, root, filepath.Dir(path), path, true)
			} else {
				fileMark(path)
				ui.Text(path).Style(single, small)
			}
			if !view.rendered {
				a.symbolCrumbs(g, d)
			}
		})
	})
}

func (a *app) symbolCrumbs(g *editorGroup, d *document) {
	data := d.observeOutline()
	type trail struct{ parent, current symbols.Symbol }
	ui.DynamicOn(func() trail {
		index := data.Get()
		if index == nil {
			return trail{}
		}
		sym := index.at(d.edit.CursorPos())
		return trail{index.parent[sym], sym}
	}, func(path trail) {
		sym := path.current
		if sym.Name == "" {
			return
		}
		crumb := func(row symbols.Symbol) {
			crumbSeparator()
			mark := symbolMark(row.Kind)
			b := ui.ButtonBase().Label(row.Name).Tooltip(mark.label() + " · " + row.Name).KeepFocus().
				Style(crumbStyle).OnClick(func() {
				a.selectGroup(g)
				a.jumpToSymbol(d, row)
			})
			b.Children(func() {
				icon(mark.icon, 15).Style(s.TextColor(mark.color))
				ui.Text(row.Name).Style(single)
			})
			b.ScrollIntoView(ui.ScrollIntoViewOptions{NearestContainer: true})
		}
		if path.parent.Name != "" {
			crumb(path.parent)
		}
		crumb(sym)
	})
}

func (a *app) fileCrumb(g *editorGroup, root, dir, path string, file bool) {
	open := ui.NewSignal(false)
	name := filepath.Base(path)
	button := ui.ButtonBase().Label(name).Tooltip(filepath.Join(root, path)).KeepFocus().Style(crumbStyle).
		OnClick(func() {
			a.selectGroup(g)
			g.focus()
			open.Set(!open.Peek())
		})
	button.Children(func() {
		if file {
			fileMark(path)
		} else {
			button.Style(s.TextColor(muted))
		}
		ui.Text(name).Style(single)
	})
	if file {
		button.ScrollIntoView(ui.ScrollIntoViewOptions{NearestContainer: true})
	}
	ui.Popover(button, open, func(panel ui.Element) {
		panel.Style(s.Width(280), s.Background(panelBG))
		folder := ui.NewSignal(dir)
		ui.DynamicOn(folder.Get, func(rel string) {
			ui.Text(filepath.Base(filepath.Join(root, rel))).Style(small, single, s.Padding(3, 8))
			rules := a.prefs.exclusions.Peek()
			if root != a.root.Peek() {
				rules = nil
			}
			items := ui.NewAsync[struct{}](nil, func(_ context.Context, _ struct{}) ([]workspace.Entry, error) {
				return workspace.ListFiltered(root, rel, rules)
			})
			choose := func(entry workspace.Entry) {
				if entry.Dir {
					folder.Set(entry.Path)
					return
				}
				open.Set(false)
				a.selectGroup(g)
				a.openFile(filepath.Join(root, entry.Path), 0, 0)
			}
			if rel != "." {
				ui.ButtonBase().Style(action, s.Justify(s.Start), s.Height(22), s.PaddingX(9)).Label("..").
					OnClick(func() { folder.Set(filepath.Dir(rel)) }).Children(func() { ui.Text("..") })
			}
			ui.Errored(func(err error, _ func()) { hint(err.Error()) }, func() {
				ui.Loading(func() { hint(loc.FilesLoading()) }, func() {
					ui.Show(func() bool { return len(items.Get()) > 0 }, func() {
						key := func(e workspace.Entry) string { return e.Path }
						list := ui.List(items, key, func(e workspace.Entry, r ui.ListRow) {
							r.Element().OnClick(func() { choose(e) })
							if e.Dir {
								folderMark(e.Path, func() bool { return false })
							} else {
								fileMark(e.Path)
							}
							ui.Text(filepath.Base(e.Path)).Style(single, flex)
							if e.Dir {
								icon(rightIcon, 12)
							}
						}).OnActivate(choose).RowHeight(24).RowStyle(pickRow).
							RowLabel(func(e workspace.Entry) string { return filepath.Base(e.Path) }).
							Label(loc.QuickFiles()).Style(s.Width(s.Fill), s.Height(func() float32 {
							return 24 * float32(min(9, len(items.Get())))
						}))
						list.Focus()
					}, func() { hint(loc.FilesEmptyFolder()) })
				})
			})
		})
	})
}
