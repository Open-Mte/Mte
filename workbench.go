package main

import (
	"fmt"
	"path/filepath"
	"strings"
	"unicode/utf8"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
)

func (a *app) view() {
	a.applyTheme()
	a.shortcuts()
	ui.Watch(a.root.Get, func(root, _ string) {
		a.git.Set(nil)
		a.readGit()
	})
	ui.OnCleanup(func() {
		if a.cancelLoad != nil {
			a.cancelLoad()
		}
		if a.cancelGit != nil {
			a.cancelGit()
		}
	})
	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Background(panelBG), s.TextColor(ink)).OnFileDrop(func(files []string) {
		if len(files) > 0 {
			a.openPath(files[0])
		}
	}).Children(func() {
		a.titlebar()
		ui.Row().Style(fill, s.Align(s.Stretch)).Children(func() {
			a.activityBar()
			ui.Split(a.width, a.sidebar, a.editors).Collapsed(a.hidden).Reset(252).
				Limits(ui.SplitLimits{FirstMin: 190, FirstMax: 520, SecondMin: 420}).Gap(1).
				Style(flex, s.Height(s.Fill), s.Background(line))
		})
		a.statusbar()
	})
	a.pickerView()
	a.settingsView()
	a.confirmation()
}

func (a *app) titlebar() {
	bar := ui.Current().TitleBar()
	ui.Row().DragWindow().Style(fixedRow, s.Width(s.Fill), s.BorderWidth(0, 0, 1, 0), s.BorderColor(line),
		s.Dynamic(func() s.Attr {
			b := bar.Get()
			return s.Of(s.Height(max(38, b.Height)), s.Padding(0, b.Right+10, 0, b.Left+10))
		})).Children(func() {
		ui.Row().Style(flex, s.Width(0), s.Align(s.Center)).Children(func() {
			iconButton(layoutIcon, "切换侧边栏", a.toggleSidebar)
		})
		ui.ButtonBase().Style(action, s.Width(410), s.Height(25), s.Gap(7), s.Radius(6), s.Background(themed("#ffffff", "#242424")),
			s.BorderWidth(1), s.BorderColor(themed("#d4d4d4", "#3c3c3c")), s.Hover(s.BorderColor(themed("#a8a8a8", "#555555")))).
			Label("快速打开").Tooltip("按文件名查找  " + ui.ShortcutText(ui.Cmd, ui.KeyP)).OnClick(func() { a.find(0) }).Children(func() {
			icon(searchIcon, 14).Style(s.TextColor(muted))
			ui.Text(func() string {
				if root := a.root.Get(); root != "" {
					return filepath.Base(root) + "  —  MTE"
				}
				return "MTE"
			}).Style(single, s.FontSize(12))
		})
		ui.Row().Style(flex, s.Width(0), s.Align(s.Center), s.PaddingLeft(7)).Children(func() {
			iconButton(settingsIcon, "设置", a.openSettings).Tooltip("设置  " + ui.ShortcutText(ui.Cmd, ui.KeyComma))
		})
	})
}

func (a *app) activityBar() {
	ui.Column().Style(s.Width(48), s.NoShrink(true), s.BorderWidth(0, 1, 0, 0), s.BorderColor(line)).Children(func() {
		for _, it := range []struct {
			p     panel
			label string
			svg   *ui.SVG
			key   ui.Key
		}{
			{explorer, "资源管理器", filesIcon, ui.KeyE}, {search, "搜索", searchIcon, ui.KeyF}, {source, "源代码管理", gitIcon, ui.KeyG},
		} {
			on := func() bool { return !a.hidden.Get() && a.panel.Get() == it.p }
			ui.ButtonBase().Label(it.label).Tooltip(it.label+"  "+ui.ShortcutText(ui.Cmd|ui.Shift, it.key)).
				Style(fixedRow, s.Width(s.Fill), s.Height(48), s.Justify(s.Center), s.TextColor(muted),
					s.BorderWidth(0, 0, 0, 2), s.BorderColor(s.Transparent), s.PaddingRight(2), s.Hover(s.TextColor(bright)),
					s.When(on, s.BorderColor(blue), s.TextColor(bright))).
				OnClick(func() {
					if on() {
						a.hidden.Set(true)
					} else if it.p == search {
						a.find(1)
					} else {
						a.showPanel(it.p)
					}
				}).Children(func() {
				icon(it.svg, 24)
				if it.p == source {
					ui.Show(func() bool { g := a.git.Get(); return g != nil && len(g.Changes) > 0 }, func() {
						ui.Box().Style(s.Position(s.Absolute), s.Bottom(3), s.Right(3), s.MinWidth(17), s.Height(17), s.PaddingX(4), s.Radius(9),
							s.Align(s.Center), s.Justify(s.Center), s.Background(blue)).Children(func() {
							ui.Text(func() string {
								if g := a.git.Get(); g != nil {
									return fmt.Sprint(len(g.Changes))
								}
								return ""
							}).Style(s.TextColor(s.Palette.AccentText), s.FontSize(10), s.FontWeight(s.Semibold))
						})
					})
				}
			})
		}
	})
}

func (a *app) editors() {
	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.MinWidth(0), s.Background(canvas)).Children(func() {
		ui.Show(func() bool { return len(a.tabs.Get()) > 0 }, func() {
			a.tabbar()
			ui.DynamicOn(a.current, func(d *document) {
				if d == nil {
					return
				}
				if d.diff != nil {
					a.diffPage(d)
					return
				}
				ui.Row().Style(fixedRow, s.Height(28), s.Padding(0, 12), s.Gap(6)).Children(func() {
					p := a.relative(d.path)
					if dir := filepath.Dir(p); dir != "." {
						ui.Text(strings.ReplaceAll(filepath.ToSlash(dir), "/", "  ›  ")).Style(single, small)
						icon(rightIcon, 12).Style(s.TextColor(muted))
					}
					fileMark(d.path)
					ui.Text(filepath.Base(p)).Style(single, s.FontSize(12))
				})
				editor.View(d.edit).Style(fill).Ref(&a.editor).Focus()
			})
		}, a.welcome)
	})
}

func (a *app) relative(path string) string {
	if p, err := filepath.Rel(a.root.Peek(), path); err == nil && filepath.IsLocal(p) {
		return p
	}
	return path
}

func (a *app) tabbar() {
	ui.Row().Style(fixedRow, s.Height(36), s.Background(panelBG), s.BorderWidth(0, 0, 1, 0), s.BorderColor(line)).Children(func() {
		tabs := ui.TabsBase(a.index)
		tabs.List.OnChange(a.stopLoad)
		tabs.List.Style(s.Grow(1), s.Width(0), s.NoShrink(false), s.Height(s.Fill), s.Overflow(s.ScrollX), s.Align(s.Stretch)).
			ScrollbarStyle(ui.ScrollbarStyle{TrackWidth: 3, ThumbWidth: 3}).Children(func() {
			ui.For(a.tabs, func(d *document) *document { return d }, func(d *document) {
				tab := tabs.Tab().Label(d.title()).Tooltip(d.path).Style(fixedRow, s.Padding(0, 9, 0, 12), s.Gap(7),
					s.TextColor(muted), s.BorderWidth(0, 1, 0, 0), s.BorderColor(line),
					s.Hover(s.Background(hover)), s.Checked(s.Background(canvas), s.TextColor(bright)))
				ui.Watch(func() bool { return a.current() == d }, func(active, _ bool) {
					if active {
						tab.ScrollIntoView(ui.ScrollIntoViewOptions{NearestContainer: true})
					}
				})
				if d.edit != nil {
					ui.Watch(d.edit.Version, func(_, _ uint64) { d.syncEnding() })
					ui.Watch(d.dirty, func(dirty, _ bool) {
						if dirty {
							d.preview.Set(false)
						}
					})
					tab.OnPointer(func(ev ui.PointerEvent) {
						if ev.Kind == ui.PointerPress && ev.Clicks == 2 {
							d.preview.Set(false)
						}
					})
				}
				tab.Children(func() {
					ui.Box().Style(s.Position(s.Absolute), s.Top(0), s.Left(0), s.Right(0), s.Height(2),
						s.When(func() bool { return a.current() == d }, s.Background(blue)))
					if d.diff != nil {
						icon(diffIcon, 15).Style(s.TextColor(link))
					} else {
						fileMark(d.path)
					}
					ui.Text(d.title()).Style(single, s.MaxWidth(205), s.Italic(d.preview))
					// Delay all selection changes until the unsaved-file alert resolves.
					ui.ButtonBase().TabStop(false).KeepFocus().Label("关闭 "+d.title()).Tooltip("关闭").
						Style(action, s.Width(18), s.Height(18)).OnClick(func() { a.closeTab(d) }).Children(func() {
						ui.Show(d.dirty, func() {
							ui.Box().Label("未保存").Style(s.Width(9), s.Height(9), s.Radius(5), s.Background(ink))
						}, func() { icon(closeIcon, 16) })
					})
				})
			})
		})
		ui.Row().Style(fixedRow, s.PaddingX(8), s.Gap(2)).Children(func() {
			iconButton(searchIcon, "在文件中查找", func() {
				if d := a.current(); d != nil {
					if d.edit != nil {
						d.edit.Run(editor.Find)
					} else {
						d.diff.Run(editor.Find)
					}
				}
			})
			ui.DynamicOn(a.current, func(d *document) {
				if d == nil || d.edit == nil {
					return
				}
				iconButton(wrapIcon, "自动换行", func() {
					d.setWrap(!d.edit.SoftWrap)
				}).Style(s.When(d.wrap, s.Background(chosen), s.TextColor(link)))
				iconButton(saveIcon, "保存", a.saveCurrent).Disabled(func() bool { return d.saving.Get() || !d.dirty() })
			})
		})
	})
}

func (a *app) welcome() {
	ui.Column().Style(fill, s.Justify(s.Center), s.Align(s.Center), s.Gap(18)).Children(func() {
		ui.Row().Style(fixedRow, s.Gap(12)).Children(func() {
			icon(codeIcon, 52).Style(s.TextColor(link))
			ui.Text("MTE").Style(s.FontSize(39), s.FontWeight(s.Semibold), s.TextColor(bright))
		})
		ui.Column().Style(s.Width(285), s.Gap(2)).Children(func() {
			for _, item := range []struct {
				label string
				svg   *ui.SVG
				mods  ui.Modifiers
				key   ui.Key
				fn    func()
			}{
				{"打开文件…", fileIcon, ui.Cmd, ui.KeyO, func() { a.choosePath(false) }},
				{"打开文件夹…", openIcon, ui.Cmd | ui.Shift, ui.KeyO, func() { a.choosePath(true) }},
				{"按文件名查找", filesIcon, ui.Cmd, ui.KeyP, func() { a.find(0) }},
				{"搜索文件内容", searchIcon, ui.Cmd | ui.Shift, ui.KeyF, func() { a.find(1) }},
			} {
				ui.ButtonBase().Label(item.label).Style(action, s.Height(36), s.PaddingX(12), s.Gap(10), s.TextColor(link)).OnClick(item.fn).Children(func() {
					icon(item.svg, 17)
					ui.Text(item.label).Style(s.FontSize(14))
					ui.Box().Style(flex)
					ui.Text(ui.ShortcutText(item.mods, item.key)).Style(s.TextColor(muted), s.FontSize(13))
				})
			}
		})
		ui.Box().Style(s.Height(42))
	})
}

func (a *app) statusbar() {
	ui.Row().Style(fixedRow, s.Height(24), s.PaddingRight(13), s.Gap(14), s.FontSize(12),
		s.BorderWidth(1, 0, 0, 0), s.BorderColor(line)).Children(func() {
		ui.ButtonBase().Style(fixedRow, s.Background(blue), s.TextColor(s.Palette.AccentText), s.Height(s.Fill), s.PaddingX(10), s.Gap(6)).
			Label("显示资源管理器").OnClick(func() { a.showPanel(explorer) }).Children(func() {
			icon(codeIcon, 15)
			ui.Text("MTE").Style(s.FontWeight(s.Semibold))
		})
		ui.Show(func() bool { return a.git.Get() != nil }, func() {
			ui.ButtonBase().Style(action, s.NoShrink(false), s.MinWidth(0), s.Gap(5), s.PaddingX(4), s.Height(s.Fill), s.MaxWidth(175)).
				Label("查看 Git 更改").OnClick(func() { a.showPanel(source) }).Children(func() {
				icon(gitIcon, 14)
				ui.Text(func() string {
					if g := a.git.Get(); g != nil {
						return g.Branch
					}
					return ""
				}).Style(single)
			})
		})
		ui.Text("正在打开…").Hidden(func() bool { return !a.loading.Get() })
		ui.DynamicOn(a.current, func(d *document) {
			if d == nil {
				return
			}
			if d.diff != nil {
				ui.Box().Style(flex)
				icon(lockIcon, 13)
				ui.Text("只读差异")
				return
			}
			st := d.edit
			buf := st.Buffer
			fileSizeView(d)
			ui.Box().Style(flex)
			ui.Text("正在保存…").Hidden(func() bool { return !d.saving.Get() })
			ui.ButtonBase().Style(action, s.Height(s.Fill), s.PaddingX(4)).Tooltip("转到行").OnClick(func() { st.Run(editor.GoToLine) }).Children(func() {
				ui.Text(func() string {
					p := st.CursorPos()
					col := utf8.RuneCountInString(buf.Slice(st.Cursor()-p.Col, st.Cursor()))
					return fmt.Sprintf("行 %d，列 %d", p.Line+1, col+1)
				}).Style(s.NoWrap(true))
			})
			a.statusActions(d)
		})
	})
}
