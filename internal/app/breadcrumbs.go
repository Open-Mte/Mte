package app

import (
	"context"
	"maps"
	"path/filepath"
	"slices"
	"strconv"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"

	"mte/internal/loc"
	"mte/internal/symbols"
	"mte/internal/workspace"
)

const (
	crumbRowHeight = 23
	crumbMaxRows   = 13
)

func crumbSeparator() {
	icon(rightIcon, 12).Style(s.TextColor(muted))
}

func (a *app) breadcrumbs(g *editorGroup, view documentView) {
	ui.Show(func() bool { return !a.isCompactGroup(g) && a.prefs.get(breadcrumbsEnabled, workspaceScope) == "true" }, func() {
		ui.Row().Role(ui.RoleNavigation).Label(loc.Breadcrumbs()).Style(fixedRow, s.Width(s.Fill),
			s.Height(24), s.PaddingX(8), s.Gap(6)).Children(func() {
			ui.Row().Style(fixedRow, flex, s.Width(0), s.Height(s.Fill), s.Overflow(s.ScrollX)).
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
					a.fileCrumb(g, root, dir, false)
					crumbSeparator()
				}
				if filepath.IsAbs(d.path) {
					a.fileCrumb(g, root, path, true)
				} else {
					ui.Row().Style(fixedRow, s.Gap(4), s.PaddingX(3)).Children(func() {
						a.fileMark(path)
						ui.Text(path).Style(single, small)
					})
				}
				if !view.rendered {
					a.symbolCrumbs(g, d)
				}
			})
			a.breadcrumbOpenWithButton(g, view)
		})
	})
}

func (a *app) breadcrumbOpenWithButton(g *editorGroup, view documentView) {
	d := view.doc
	if !a.canReopenEditorWith(d) {
		return
	}
	reg := a.editorRegistry()
	currentLabel := func() string {
		k := d.kind()
		if k == editorBinaryNotice {
			return loc.FilesOpenWith()
		}
		return reg.labelFor(k)
	}
	ui.ButtonBase().Label(loc.EditorSwitchOpenWith()).Tooltip(loc.EditorSwitchOpenWith()).KeepFocus().
		Style(a.themeStyle(tpCrumbStyle), s.NoShrink(true), s.PaddingX(5), s.Gap(3)).
		OnPressInside(func() {
			if !ui.Untrack(g.body.FocusWithin) {
				a.selectGroup(g)
				g.focus()
			}
		}).
		PopoverMenuButton(func(m *ui.Menu) {
			a.selectGroup(g)
			assoc := a.effectiveEditorAssociations()
			defID := reg.resolve(d.path, assoc)
			available := reg.availableFor(d.path, assoc)
			pattern := defaultAssociationPattern(d.path)
			_, hasCustom := assoc[pattern]

			curKind := d.peekKind()
			var activeID editorID
			if curKind != editorBinaryNotice {
				activeID = curKind
			}
			forceTextOnSelect := curKind == editorBinaryNotice

			for _, spec := range available {
				spec := spec
				item := m.Item(spec.Label()).Checked(activeID != "" && spec.ID == activeID).OnClick(func() {
					a.reopenTabWithEditor(d, spec.ID, forceTextOnSelect && spec.ID == editorText)
				})
				if spec.ID == defID && len(available) > 1 {
					item.Trailing(loc.EditorBadgeDefault())
				}
			}
			m.Separator()
			m.Submenu(loc.EditorSetDefaultFor(pattern), func(sub *ui.Menu) {
				a.stylePopupMenu(sub)
				scope := userScope
				if a.root.Peek() != "" {
					if _, wsHas := a.prefs.editorAssociationsLayer(workspaceScope)[pattern]; wsHas {
						scope = workspaceScope
					}
				}
				for _, spec := range available {
					spec := spec
					sub.Item(spec.Label()).Checked(spec.ID == defID).OnClick(func() {
						a.setEditorAssociation(scope, "", pattern, spec.ID)
						a.reopenTabWithEditor(d, spec.ID, forceTextOnSelect && spec.ID == editorText)
					})
				}
				if hasCustom {
					sub.Separator()
					sub.Item(loc.EditorResetDefaultFor(pattern)).OnClick(func() {
						a.setEditorAssociation(scope, "", pattern, "")
						nextID := a.resolveEditorForPath(d.path)
						a.reopenTabWithEditor(d, nextID, false)
					})
				}
			})
		}, ui.PopoverMenuButtonOptions{
			Placement: ui.Placement{Side: ui.SideBottom, Align: s.End, Offset: 2},
			Panel:     s.Of(s.MinWidth(188), s.Padding(4), s.Radius(8), s.Shadow(manageMenuShadow(a.platform()))),
			Item:      s.Of(s.Height(26), s.Radius(5), s.FontSize(12)),
			Separator: popupMenuSepStyle,
		}).Children(func() {
		ui.Text(currentLabel).Style(single, s.FontSize(12))
		icon(downIcon, 12).Style(s.TextColor(muted))
	})
}

func symbolTrail(index *fileOutline, pos editor.Pos) []symbols.Symbol {
	if index == nil {
		return nil
	}
	sym := index.at(pos)
	if sym.Name == "" {
		return nil
	}
	var chain []symbols.Symbol
	for cur := sym; cur.Name != "" && !slices.Contains(chain, cur); cur = index.parent[cur] {
		chain = append(chain, cur)
	}
	slices.Reverse(chain)
	return chain
}

func (a *app) symbolCrumbs(g *editorGroup, d *document) {
	data := d.observeOutline()
	trail := ui.NewMemoFunc(func() []symbols.Symbol {
		return symbolTrail(data.Get(), d.edit.CursorPos())
	}, slices.Equal)
	ui.For(trail, func(sym symbols.Symbol) symbols.Symbol { return sym }, func(row symbols.Symbol) {
		crumbSeparator()
		a.symbolCrumb(g, d, data, row)
	})
}

func (a *app) symbolCrumb(g *editorGroup, d *document, data *ui.Signal[*fileOutline], sym symbols.Symbol) {
	open := ui.NewSignal(false)
	mark := symbolMark(sym.Kind)
	button := ui.ButtonBase().Label(sym.Name).Tooltip(mark.label()+" · "+sym.Name).KeepFocus().
		Style(a.themeStyle(tpCrumbStyle), s.TextColor(ink), a.whenTheme(open.Get, tpFGBright)).OnClick(func() {
		a.selectGroup(g)
		g.focus()
		open.Set(!open.Peek())
	})
	button.Children(func() {
		icon(mark.icon, 15).Style(a.fg(mark.color))
		ui.Text(sym.Name).Style(single)
	})
	button.ScrollIntoView(ui.ScrollIntoViewOptions{NearestContainer: true})
	ui.Popover(button, open, func(panel ui.Element) {
		panel.Style(a.themeStyle(tpCrumbPanel))
		a.symbolCrumbPicker(g, d, open, data, sym)
	}, ui.Placement{Side: ui.SideBottom, Align: s.Start, Offset: 2, SwallowOutside: true})
}

func (a *app) symbolCrumbPicker(g *editorGroup, d *document, open *ui.Signal[bool], data *ui.Signal[*fileOutline], current symbols.Symbol) {
	rows := ui.NewMemo(func() *outlineRows { return filterOutline(data.Get(), "") })
	var ancestors []symbols.Symbol
	if index := data.Peek(); index != nil {
		for parent := index.parent[current]; parent.Name != "" && !slices.Contains(ancestors, parent); parent = index.parent[parent] {
			ancestors = append(ancestors, parent)
		}
	}
	expanded := ui.NewSet(ancestors...)

	rootItems := func() []symbols.Symbol { return rows.Get().roots }
	visibleSymbols := ui.NewMemoFunc(func() []symbols.Symbol {
		outline := rows.Get()
		var list []symbols.Symbol
		var walk func([]symbols.Symbol)
		walk = func(items []symbols.Symbol) {
			for _, sym := range items {
				list = append(list, sym)
				if expanded.Has(sym) {
					walk(outline.children[sym])
				}
			}
		}
		walk(outline.roots)
		return list
	}, slices.Equal)

	initialSelected := current
	if list := visibleSymbols.Peek(); len(list) > 0 && !slices.Contains(list, current) {
		initialSelected = list[0]
	}
	selected := ui.NewSignal(initialSelected)
	children := func(sym symbols.Symbol) []symbols.Symbol {
		kids := rows.Get().children[sym]
		if len(kids) == 0 {
			return nil
		}
		return kids
	}
	jump := func(sym symbols.Symbol) {
		open.Set(false)
		a.selectGroup(g)
		a.jumpToSymbol(d, sym)
	}

	ui.Show(func() bool { return len(rootItems()) > 0 }, func() {
		tree := ui.Tree(
			rootItems,
			func(sym symbols.Symbol) symbols.Symbol { return sym },
			children,
			func(sym symbols.Symbol, r ui.TreeRow) {
				mark := symbolMark(sym.Kind)
				line := strconv.Itoa(sym.Line + 1)
				r.Element().Tooltip(mark.label() + " · " + sym.Name + " · " + loc.QuickSymbolLine(line)).
					Style(a.listFocusRowStyle(r.Selected)).
					OnClick(func() { jump(sym) })
				icon(mark.icon, 15).Style(a.fg(mark.color))
				ui.Text(sym.Name).Style(single, flex, s.FontSize(13))
			},
		).Expanded(expanded).Select(selected).Indent(14).RowHeight(crumbRowHeight).
			RowStyle(s.Of(s.Radius(0), s.Padding(0, 8, 0, 4), s.Gap(5), s.BorderWidth(1), s.BorderColor(s.Transparent))).
			OnActivate(jump).RowLabel(func(sym symbols.Symbol) string { return sym.Name }).
			Label(loc.QuickFileSymbols()).Style(s.Width(s.Fill), s.Padding(0), s.Height(func() float32 {
			return crumbRowHeight * float32(min(crumbMaxRows, len(visibleSymbols.Get())))
		}))
		tree.SelectionColor(s.Transparent).SelectionTextColor(ink)
		tree.ScrollbarStyle(ui.ScrollbarStyle{TrackWidth: 6, ThumbWidth: 6, Flush: true})
		if idx := slices.Index(visibleSymbols.Peek(), selected.Peek()); idx >= 0 {
			tree.ScrollTo(idx, s.Center)
		}
		tree.Focus()
	}, func() {
		hint(loc.QuickEmptySymbols())
	})
}

func (a *app) fileCrumb(g *editorGroup, root, path string, file bool) {
	open := ui.NewSignal(false)
	name := filepath.Base(path)
	attrs := make([]s.Attr, 0, 3)
	attrs = append(attrs, a.themeStyle(tpCrumbStyle))
	if file {
		attrs = append(attrs, s.TextColor(ink))
	}
	attrs = append(attrs, a.whenTheme(open.Get, tpFGBright))
	button := ui.ButtonBase().Label(name).Tooltip(filepath.Join(root, path)).KeepFocus().Style(attrs...).
		OnClick(func() {
			a.selectGroup(g)
			g.focus()
			open.Set(!open.Peek())
		})
	button.Children(func() {
		if file {
			a.fileMark(path)
		}
		ui.Text(name).Style(single)
	})
	if file {
		button.ScrollIntoView(ui.ScrollIntoViewOptions{NearestContainer: true})
	}
	ui.Popover(button, open, func(panel ui.Element) {
		panel.Style(a.themeStyle(tpCrumbPanel))
		a.fileCrumbPicker(g, open, root, filepath.Dir(path), path)
	}, ui.Placement{Side: ui.SideBottom, Align: s.Start, Offset: 2, SwallowOutside: true})
}

func (a *app) fileCrumbPicker(g *editorGroup, open *ui.Signal[bool], root, baseDir, current string) {
	c := ui.Current()
	inWorkspace := root == a.root.Peek()
	var rules *workspace.Exclusions
	if inWorkspace {
		rules = a.prefs.exclusions.Peek()
	}

	type dirContents map[string][]workspace.Entry
	expanded := ui.NewSet[string]()
	selected := ui.NewSignal(current)
	files := ui.NewSignalFunc(dirContents{}, nil)
	ignored := ui.NewSignalFunc(map[string]bool(nil), maps.Equal)
	loading := ui.NewSignal(true)
	issue := ui.NewSignal("")

	var checked dirContents
	ui.WatchFunc(expanded.Keys, func(dirs, _ []string) {
		ctx, cancel := context.WithCancel(context.Background())
		ui.OnCleanup(cancel)
		cache := maps.Clone(files.Peek())
		var missing []string
		for _, dir := range append([]string{baseDir}, dirs...) {
			if _, ok := cache[dir]; ok {
				continue
			}
			if dir != baseDir && rules != nil && rules.Hidden(dir, true) {
				continue
			}
			missing = append(missing, dir)
		}
		if len(missing) == 0 {
			return
		}
		previous, matches := checked, ignored.Peek()
		go func() {
			var errMsg string
			for _, dir := range missing {
				if ctx.Err() != nil {
					return
				}
				if _, ok := cache[dir]; ok {
					continue
				}
				rows, err := workspace.ListFiltered(root, dir, rules)
				if err != nil {
					if dir == baseDir {
						errMsg = err.Error()
					} else {
						cache[dir] = []workspace.Entry{}
					}
					continue
				}
				cache[dir] = rows
			}
			c.Post(func() {
				if ctx.Err() != nil {
					return
				}
				firstLoad := loading.Peek()
				files.Set(cache)
				issue.Set(errMsg)
				if firstLoad && errMsg == "" {
					rootRows := cache[baseDir]
					if len(rootRows) > 0 && !slices.ContainsFunc(rootRows, func(e workspace.Entry) bool { return e.Path == current }) {
						selected.Set(rootRows[0].Path)
					}
				}
				loading.Set(false)
			})
			if !inWorkspace || errMsg != "" {
				return
			}
			next := explorerIgnored(ctx, root, cache, previous, matches)
			c.Post(func() {
				if ctx.Err() == nil {
					checked = cache
					ignored.Set(next)
				}
			})
		}()
	}, nil)

	activate := func(entry workspace.Entry) {
		if entry.Dir {
			expanded.Toggle(entry.Path)
			return
		}
		open.Set(false)
		a.selectGroup(g)
		a.openFile(filepath.Join(root, entry.Path), 0, 0)
	}

	ui.Show(func() bool { return issue.Get() != "" }, func() {
		ui.Text(issue).Style(small, s.Padding(10, 14))
	}, func() {
		ui.Show(loading.Get, func() {
			hint(loc.FilesLoading())
		}, func() {
			ui.Show(func() bool { return len(files.Get()[baseDir]) > 0 }, func() {
				visibleCount := ui.NewMemo(func() int {
					cache := files.Get()
					var count func(dir string) int
					count = func(dir string) int {
						n := 0
						for _, e := range cache[dir] {
							n++
							if e.Dir && expanded.Has(e.Path) {
								n += count(e.Path)
							}
						}
						return n
					}
					return count(baseDir)
				})
				children := func(e workspace.Entry) []workspace.Entry {
					if !e.Dir {
						return nil
					}
					if kids, ok := files.Get()[e.Path]; ok {
						return kids
					}
					return []workspace.Entry{}
				}
				tree := ui.Tree(
					func() []workspace.Entry { return files.Get()[baseDir] },
					func(e workspace.Entry) string { return e.Path },
					children,
					func(e workspace.Entry, r ui.TreeRow) {
						double := false
						r.Element().Style(a.listFocusRowStyle(r.Selected)).
							OnPointer(func(ev ui.PointerEvent) {
								if ev.Kind == ui.PointerPress {
									double = ev.Clicks == 2
								}
							}).OnClick(func() {
							if !double || !e.Dir {
								activate(e)
							}
							double = false
						})
						if e.Dir {
							a.folderMark(e.Path, r.Expanded)
						} else {
							a.fileMark(e.Path)
						}
						isIgnored := func() bool { return ignored.Get()[e.Path] && !r.Selected() }
						ui.Text(filepath.Base(e.Path)).Style(single, flex, s.FontSize(13),
							a.whenTheme(isIgnored, tpFGDisabled))
					},
				).Expanded(expanded).Select(selected).Indent(14).RowHeight(crumbRowHeight).
					RowStyle(s.Of(s.Radius(0), s.Padding(0, 8, 0, 4), s.Gap(5), s.BorderWidth(1), s.BorderColor(s.Transparent))).
					OnActivate(activate).RowLabel(func(e workspace.Entry) string { return filepath.Base(e.Path) }).
					Label(loc.QuickFiles()).Style(s.Width(s.Fill), s.Padding(0), s.Height(func() float32 {
					return crumbRowHeight * float32(min(crumbMaxRows, visibleCount.Get()))
				}))
				tree.SelectionColor(s.Transparent).SelectionTextColor(ink)
				tree.ScrollbarStyle(ui.ScrollbarStyle{TrackWidth: 6, ThumbWidth: 6, Flush: true})
				if target := selected.Peek(); target != "" {
					if idx := slices.IndexFunc(files.Peek()[baseDir], func(e workspace.Entry) bool { return e.Path == target }); idx >= 0 {
						tree.ScrollTo(idx, s.Center)
					}
				}
				tree.Focus()
			}, func() {
				hint(loc.FilesEmptyFolder())
			})
		})
	})
}
