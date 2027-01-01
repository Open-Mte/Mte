package app

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"mte/internal/loc"
	"mte/internal/pathutil"
	"mte/internal/settings"
)

func (a *app) view() {
	c := ui.Current()
	if a.usesPopoverMenus() {
		c.SetMenuPresentation(ui.PopoverMenus)
	} else {
		c.SetMenuPresentation(ui.SystemMenus)
	}
	a.output.bind(c)
	a.lsp.bind(c)
	a.formatter.bind(c)
	a.ensureNotifications().bind(c)
	language := c.Locale()
	a.applyTheme()
	a.watchNavigation()
	a.shortcuts()
	ui.Watch(a.root.Get, func(root, _ string) {
		if a.manager != nil {
			a.manager.syncTitle(a)
		}
		if !pathutil.Same(root, a.history.lastDir) {
			a.history.remember(root, true)
		}
		a.readGit()
	})
	ui.Watch(func() string {
		var b strings.Builder
		b.WriteString(a.root.Get())
		for _, g := range a.tabs.allGroups() {
			for _, d := range g.tabs.Get() {
				if d.diff != nil || d.edit == nil || d.forcedBinary || d.isUntitled() {
					continue
				}
				b.WriteByte('\n')
				b.WriteString(d.path)
				b.WriteByte('|')
				if lang := d.language.Get(); lang != nil {
					b.WriteString(lang.Name)
				}
			}
		}
		return b.String()
	}, func(_, _ string) {
		a.lsp.reconcile(a)
	})
	ui.Watch(c.WindowActive().Get, func(active, wasActive bool) {
		if !active && a.dock != nil && a.dock.dragging.Peek() != "" {
			a.dock.dragging.Set("")
		}
		if active && !wasActive && a.pref(gitAutorefresh) == "true" && (a.git.Peek() != nil || a.hasVisibleGitView()) && !a.scm.dialogOpen() {
			a.refreshGit()
		}
	})
	ui.OnCleanup(func() {
		// Rebuilding the view in another language keeps the same window
		// and its in-flight document loads and Git operations.
		if c.Locale() != language {
			return
		}
		a.releaseAllTabResources()
		a.terminals.closeAll()
		a.lsp.reset(nil)
		a.lsp.bind(nil)
		a.formatter.reset()
		a.formatter.bind(nil)
		a.output.bind(nil)
		a.notifications.dispose()
		a.notifications.waitSave()
		a.trust.wait()
		a.lsp.waitPolicy()
		a.formatter.wait()
		a.dock.waitSave()
		a.history.wait()
		if a.cancelLoad != nil {
			a.cancelLoad()
		}
		if a.cancelGit != nil {
			a.cancelGit()
		}
	})
	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), a.bg(tpPanelBG), s.TextColor(ink)).OnFileDrop(func(files []string) {
		if len(files) > 0 {
			a.openPath(files[0])
		}
	}).Children(func() {
		a.titlebar()
		ui.Row().Style(fill, s.Align(s.Stretch)).Children(func() {
			a.activityBar()
			wb := ui.Box().Style(flex, s.Height(s.Fill))
			a.dock.workbenchArea = wb
			wb.Children(func() {
				ui.Split(a.dock.rightWidth, func() {
					ui.Split(a.width, a.sidebar, a.editorArea).Collapsed(a.hidden).Reset(252).
						Limits(ui.SplitLimits{FirstMin: 190, FirstMax: 520, SecondMin: 360}).Gap(1).
						Style(fill, s.Height(s.Fill), a.bg(tpLine))
				}, a.secondarySidebar).Second().Collapsed(func() bool { return !a.dock.rightVisible.Get() }).
					Reset(defaultRightSidebarWidth).
					Limits(ui.SplitLimits{FirstMin: 360, SecondMin: 200, SecondMax: 640}).Gap(1).
					Style(fill, s.Height(s.Fill), a.bg(tpLine))
				a.workbenchEdgeDropZones()
			})
		})
		a.statusbar()
	})
	a.pickerView()
	a.profileDialogs()
	a.renameDialogView()
	a.quickOpenView()
	a.settingsView()
	a.keybindingsView()
	a.confirmation()
	a.workspaceTrustDialog()
	a.formatApprovalDialog()
	a.gitDialogs()
	a.localHistoryDialog()
	a.notificationsToastsOverlay()
	a.watchDiskAndAutoSave()
	a.watchWorkspace()
	a.watchRepositories()
	a.watchGitAutofetch()
	a.watchStatusGit()
	a.sessionView()
	a.watchDockPersistence()
}

func (a *app) titlebarBrand() string {
	if a.isAdmin {
		return loc.TitlebarAdminBrand()
	}
	return "MTE"
}

func (a *app) titlebar() {
	bar := ui.Current().TitleBar()
	showMenu := a.showsTitlebarMenu()
	row := ui.Row().DragWindow().Style(fixedRow, s.Width(s.Fill), a.bg(tpTitleBarBG), a.fg(tpTitleBarFG), s.BorderWidth(0, 0, 1, 0), a.border(tpLine),
		s.Dynamic(func() s.Attr {
			b := bar.Get()
			return s.Of(s.Height(max(38, b.Height)), s.Padding(0, b.Right+10, 0, b.Left+10))
		}))
	size := row.Size()
	menuCount := 0
	if showMenu {
		menuCount = len(a.titleMenus())
	}
	layout := ui.NewMemo(func() titlebarSpec {
		w := size.Get().Width
		avail := float32(0)
		if w > 0 {
			b := bar.Get()
			avail = max(0, w-b.Left-b.Right-20)
		}
		return computeTitlebarLayout(avail, showMenu, menuCount)
	})
	var visibleMenus *ui.Memo[int]
	if showMenu {
		visibleMenus = ui.NewMemo(func() int { return layout.Get().visibleMenus })
	}
	collapseLayout := ui.NewMemo(func() bool { return layout.Get().collapseLayout })
	row.Children(func() {
		leftStyle := s.Of(flex, s.Width(0), s.Align(s.Center), s.Gap(2), s.PaddingRight(8))
		rightStyle := s.Of(flex, s.Width(0), s.Align(s.Center), s.Justify(s.End), s.Gap(2), s.PaddingLeft(8))
		searchStyle := s.Dynamic(func() s.Attr { return s.Width(s.Length(layout.Get().searchWidth)) })
		if showMenu {
			leftStyle = s.Of(s.Grow(1), s.NoShrink(true), s.Align(s.Center), s.Gap(2), s.PaddingRight(8))
			rightStyle = s.Of(s.Grow(1), s.NoShrink(true), s.Align(s.Center), s.Justify(s.End), s.Gap(2), s.PaddingLeft(8))
		}
		ui.Row().Style(leftStyle).Children(func() {
			if showMenu {
				a.titleBrandIcon()
				a.titleMenuBar(visibleMenus)
				ui.Box().Style(flex, s.MinWidth(8))
			} else {
				ui.Box().Style(flex)
			}
			a.navigationButtons()
		})
		ui.ButtonBase().Style(fixedRow, s.Justify(s.Center), searchStyle, s.Height(25), s.Gap(7), s.Radius(6), a.themeStyle(tpSearchBtn)).
			Label(loc.QuickOpen()).Tooltip(a.keys.hint(loc.FindByName(), "workbench.quickOpen")).KeepFocus().OnClick(a.quickOpen).Children(func() {
			icon(searchIcon, 14).Style(s.Opacity(0.75))
			ui.Text(func() string {
				brand := a.titlebarBrand()
				if root := a.root.Get(); root != "" {
					return filepath.Base(root) + "  —  " + brand
				}
				return brand
			}).Style(single, s.FontSize(12))
		})
		ui.Row().Style(rightStyle).Children(func() {
			a.layoutButtons(collapseLayout)
		})
	})
}

func (a *app) layoutButtons(collapsed *ui.Memo[bool]) {
	layoutOpen := ui.NewSignal(false)
	ui.Watch(collapsed.Get, func(isCollapsed, _ bool) {
		if !isCollapsed && layoutOpen.Peek() {
			layoutOpen.Set(false)
		}
	})
	toggle := func(label, keyID string, on func() bool, onIcon, offIcon uiIcon, run func(), dropZone func() dockZone) {
		btn := ui.ButtonBase().Style(tool).KeepFocus().Label(label).Tooltip(a.keys.hint(label, keyID)).
			Hidden(collapsed.Get).
			OnClick(run).Children(func() {
			ui.Icon(func() *ui.SVG {
				if on() {
					return onIcon.svg()
				}
				return offIcon.svg()
			}).Style(s.Width(16), s.Height(16), s.NoShrink(true))
		})
		if dropZone != nil {
			a.layoutButtonDropTarget(btn, dropZone)
		}
	}
	toggle(loc.ToggleSidebar(), "workbench.sidebar", func() bool { return !a.hidden.Get() },
		layoutSidebarOnIcon, layoutSidebarOffIcon, a.toggleSidebar, func() dockZone { return panelDockZone(a.panel.Peek()) })
	toggle(loc.ToggleTerminal(), "workbench.terminal", a.terminals.visible.Get,
		layoutPanelOnIcon, layoutPanelOffIcon, a.toggleTerminalPanel, func() dockZone { return dockBottom })
	toggle(loc.ToggleSecondarySidebar(), "workbench.secondarySidebar", a.dock.rightVisible.Get,
		layoutRightOnIcon, layoutRightOffIcon, a.toggleSecondarySidebar, func() dockZone { return dockRight })

	ui.ButtonBase().Label(loc.LayoutControls()).Tooltip(loc.LayoutControls()).KeepFocus().
		Hidden(func() bool { return !collapsed.Get() }).
		Style(tool, s.TextColor(ink), a.whenTheme(layoutOpen.Get, tpTitleMenuOpen)).
		PopoverMenuButton(func(m *ui.Menu) {
			addItem := func(label, keyID string, checked bool, run func()) {
				it := m.Item(label).Checked(checked)
				if hint := a.keys.text(keyID); hint != "" {
					it.Trailing(hint)
				}
				it.OnClick(run)
			}
			addItem(loc.ToggleSidebar(), "workbench.sidebar", !a.hidden.Get(), a.toggleSidebar)
			addItem(loc.ToggleTerminal(), "workbench.terminal", a.terminals.visible.Get(), a.toggleTerminalPanel)
			addItem(loc.ToggleSecondarySidebar(), "workbench.secondarySidebar", a.dock.rightVisible.Get(), a.toggleSecondarySidebar)
			m.Separator()
			m.Item(loc.ResetViewLocations()).OnClick(a.resetAllViewLocations)
		}, ui.PopoverMenuButtonOptions{
			Placement: ui.Placement{Side: ui.SideBottom, Align: s.End, Offset: 2, SwallowOutside: true},
			Open:      layoutOpen,
			Panel:     titleMenuPanelStyle,
			Item:      titleMenuItemStyle,
			Separator: titleMenuSepStyle,
		}).Children(func() {
		icon(layoutCustomizeIcon, 16)
	})
}

const activityBarWidth = 48

func (a *app) activityBar() {
	tipRight := ui.Placement{Side: ui.SideRight, Align: s.Center, Offset: 6}
	ui.Column().Style(s.Width(activityBarWidth), s.NoShrink(true), a.bg(tpActivityBarBG), s.BorderWidth(0, 1, 0, 0), a.border(tpLine)).Children(func() {
		for _, it := range []struct {
			p     panel
			label string
			svg   uiIcon
			id    string
		}{
			{explorer, loc.Explorer(), filesIcon, "workbench.explorer"}, {search, loc.Search(), searchActivityIcon, "workbench.find"}, {source, loc.SourceControl(), sourceControlIcon, "workbench.git"},
		} {
			on := func() bool { return !a.hidden.Get() && a.panel.Get() == it.p }
			btn := ui.ButtonBase().Label(it.label).Tooltip(a.keys.hint(it.label, it.id)).TooltipPlacement(tipRight).
				Style(fixedRow, s.Width(s.Fill), s.Height(48), s.Justify(s.Center),
					s.BorderWidth(0, 0, 0, 2), s.BorderColor(s.Transparent), s.PaddingRight(2), a.themeStyle(tpActivityItem),
					a.whenTheme(on, tpActivityActive)).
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
					ui.Show(func() bool {
						if a.scm.animating() {
							return true
						}
						g := a.git.Get()
						return g != nil && len(g.Changes) > 0
					}, func() {
						ui.Box().Style(s.Position(s.Absolute), s.Bottom(3), s.Right(3), s.MinWidth(17), s.Height(17), s.PaddingX(4), s.Radius(9),
							s.Align(s.Center), s.Justify(s.Center), a.bg(tpActivityBadgeBG), a.fg(tpActivityBadgeFG)).Children(func() {
							ui.Show(a.scm.animating, func() {
								spinningIconFn(syncGitIcon, 11, func() bool { return true }, func() s.Color { return a.palette().activityBadgeFG })
							}, func() {
								ui.Text(func() string {
									if g := a.git.Get(); g != nil {
										return fmt.Sprint(len(g.Changes))
									}
									return ""
								}).Style(a.fg(tpActivityBadgeFG), s.FontSize(10), s.FontWeight(s.Semibold))
							})
						})
					})
				}
			})
			a.activityBarDropTarget(btn, panelDockZone(it.p))
		}
		ui.Box().Style(flex)
		ui.ButtonBase().Label(loc.Manage()).Tooltip(func() string {
			if ver := formatUpdateVersion(a.updateAvailable.Get()); ver != "" {
				return loc.UpdateAvailable(ver)
			}
			if a.activeProfileID() != settings.DefaultProfileID {
				return loc.ProfileManageTooltip(a.activeProfileName())
			}
			return loc.Manage()
		}).TooltipPlacement(tipRight).KeepFocus().
			Style(fixedRow, s.Width(s.Fill), s.Height(48), s.Justify(s.Center), a.themeStyle(tpActivityItem)).
			PopoverMenuButton(func(m *ui.Menu) {
				m.Item(loc.CommandPalette()).Trailing(a.keys.text("workbench.commands")).OnClick(a.showCommands)
				m.Separator()
				if a.baseStore().Dir != "" {
					m.Submenu(loc.Profiles(), a.buildProfilesMenu)
				}
				m.Item(loc.AppSettings()).Trailing(a.keys.text("workbench.settings")).OnClick(a.openSettings)
				if a.baseStore().Dir != "" {
					m.Item(loc.OpenAppDataDir()).OnClick(a.openAppDataDir)
				}
				m.Item(loc.KeyboardShortcuts()).Trailing(a.keys.text("workbench.keys")).OnClick(a.openKeybindings)
				m.Item(loc.Snippets()).OnClick(a.configureSnippets)
				m.Submenu(loc.Themes(), func(sub *ui.Menu) {
					sub.Item(loc.ColorTheme()).OnClick(a.openThemePicker)
					sub.Item(loc.FileIconTheme()).OnClick(a.openIconThemePicker)
				})
				if a.trust != nil {
					m.Item(loc.WorkspaceTrustManage()).OnClick(a.openWorkspaceTrust)
				}
				m.Separator()
				check := m.Item(loc.CheckForUpdates()).OnClick(a.checkForUpdates)
				if ver := formatUpdateVersion(a.updateAvailable.Get()); ver != "" {
					check.Trailing(ver)
				}
			}, ui.PopoverMenuButtonOptions{
				Placement: ui.Placement{Side: ui.SideRight, Align: s.End},
				// MyGo menu panels/rows carry themedRadius (shifted by Theme.Radius-6 = -2),
				// so 8 and 5 resolve to the command palette's 6 and 3 DIP radii.
				Panel: s.Of(s.MinWidth(236), s.Padding(4), s.Radius(8),
					s.Shadow(manageMenuShadow(a.platform()))),
				Item:      s.Of(s.Height(28), s.Radius(5), s.FontSize(13)),
				Separator: popupMenuSepStyle,
			}).Children(func() {
			icon(manageIcon, 24)
			ui.Show(func() bool { return a.updateAvailable.Get() != "" || a.profileBadgeText() != "" }, func() {
				ui.Box().Style(s.Position(s.Absolute), s.Bottom(3), s.Right(3), s.MinWidth(17), s.Height(17), s.PaddingX(4), s.Radius(9),
					s.Align(s.Center), s.Justify(s.Center), a.bg(tpActivityBadgeBG)).Children(func() {
					ui.Text(func() string {
						if a.updateAvailable.Get() != "" {
							return "1"
						}
						return a.profileBadgeText()
					}).Style(a.fg(tpActivityBadgeFG), s.FontSize(10), s.FontWeight(s.Semibold))
				})
			})
		})
	})
}

func (a *app) editors() {
	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.MinWidth(0), s.Background(canvas)).Children(func() {
		ui.Show(func() bool { return a.tabs.hasMainTabs() || a.searchOptions.preview.Get() != nil }, func() {
			ui.DynamicOn(a.tabs.layout.Get, a.editorLayout)
		}, a.welcome)
	})
}

func (a *app) editorLayout(l *editorLayout) {
	if l.group != nil {
		a.editorPane(l.group)
		return
	}
	split, minimum := ui.SplitPercent, float32(190)
	if l.stacked {
		split, minimum = ui.SplitVerticalPercent, 120
	}
	first, second := l.first.shares(l.stacked), l.second.shares(l.stacked)
	split(l.percent, func() { a.editorLayout(l.first) }, func() { a.editorLayout(l.second) }).
		Reset(l.balanced()).Gap(1).LimitsFunc(func(room float32) ui.SplitLimits {
		// A narrower window still leaves each group a share of the space.
		size := min(minimum, (room-1)/(first+second))
		return ui.SplitLimits{FirstMin: size * first, SecondMin: size * second}
	}).Style(s.Width(s.Fill), s.Height(s.Fill), a.bg(tpLine))
}

func (a *app) editorPane(g *editorGroup) {
	pane := ui.Column().Style(fill, s.Height(s.Fill), s.Background(canvas), s.Overflow(s.Clip))
	ui.Watch(pane.FocusWithin, func(focused, _ bool) {
		if focused {
			a.selectGroup(g)
			a.scm.statusFollowSCM.Set(false)
		}
	})
	pane.Children(func() {
		ui.Show(func() bool { return !a.isCompactGroup(g) }, func() {
			a.tabbar(g)
		})
		// Keep the source mounted to preserve unsaved edits, scroll and selection.
		preview := func() comparisonEditor { return a.previewFor(g) }
		ui.DynamicOn(preview, func(p comparisonEditor) {
			if p != nil {
				p.editor()
			}
		})
		body := ui.Column().TabStop(false).Hidden(func() bool { return preview() != nil }).Style(fill, s.Height(0), s.Overflow(s.Clip)).
			OnPressInside(func() {
				a.selectGroup(g)
				a.scm.statusFollowSCM.Set(false)
			})
		g.body = body
		a.editorDropTarget(body, g)
		body.Children(func() {
			ui.DynamicOn(g.currentView, func(view documentView) {
				d := view.doc
				if d == nil {
					return
				}
				a.editorRegistry().paneFor(view.kind).Mount(a, g, d)
			})
		})
	})
}

func (a *app) relative(path string) string {
	if p, err := filepath.Rel(a.root.Peek(), path); err == nil && filepath.IsLocal(p) {
		return p
	}
	return path
}

func (a *app) tabbar(g *editorGroup) {
	bar := ui.Row().Style(fixedRow, s.Height(36), a.bg(tpTabBarBG))
	size := bar.Size()
	narrower := func(limit float32) bool {
		w := size.Get().Width
		return w > 0 && w < limit
	}
	compact := func() bool { return narrower(242) }
	bar.Children(func() {
		preview := func() comparisonEditor { return a.previewFor(g) }
		showingPreview := func() bool { return preview() != nil }
		tabs := ui.TabsBase(g.index)
		available := tabs.List.Size()
		tabWidth := func() float32 {
			if w := available.Get().Width; w > 0 {
				return max(86, w)
			}
			return 280
		}
		elements := make(map[*document]ui.Element)
		a.tabDropTarget(tabs.List, g, elements)
		tabs.List.OnChange(func() {
			a.dismissComparison()
			a.stopLoad()
			a.selectGroup(g)
		})
		tabs.List.Style(s.Grow(1), s.Width(0), s.NoShrink(false), s.Height(s.Fill), s.Overflow(s.ScrollX), s.Align(s.Stretch)).
			ScrollbarStyle(ui.ScrollbarStyle{TrackWidth: 3, ThumbWidth: 3}).
			OnPointer(func(ev ui.PointerEvent) {
				if ev.Kind == ui.PointerPress && ev.Button == 0 {
					a.selectGroup(g)
					if ev.Clicks == 2 {
						a.dismissComparison()
						a.newUntitled()
					}
				}
			}).Children(func() {
			ui.For(g.tabs, func(d *document) *document { return d }, func(d *document) {
				if d.pinned == nil {
					d.pinned = ui.NewSignal(false)
				}
				activeTab := func() bool { return g.current() == d && !showingPreview() }
				tab := tabs.Tab().Group().KeepFocus().Label(d.title()).Tooltip(d.tabDescription).ContextMenu(a.tabMenu(d)).Style(fixedRow, s.Padding(0, 9, 0, 12), s.Gap(7),
					s.MaxWidth(tabWidth), s.When(compact, s.PaddingX(5), s.Gap(4)),
					a.themeStyle(tpTabBase),
					a.whenTheme(activeTab, tpTabActive))
				if d.panelView != "" {
					a.attachViewDrag(tab, d.panelView)
				} else {
					a.attachTabDrag(tab, d)
				}
				elements[d] = tab
				ui.OnCleanup(func() { delete(elements, d) })
				ui.Watch(func() bool { return g.current() == d }, func(active, _ bool) {
					if active {
						tab.ScrollIntoView(ui.ScrollIntoViewOptions{NearestContainer: true})
					}
				})
				if d.edit != nil {
					ui.Watch(d.contentVersion, func(v, _ uint64) {
						d.version.Set(v)
						d.syncEnding()
					})
					ui.Watch(d.dirty, func(dirty, _ bool) {
						if dirty {
							d.preview.Set(false)
						}
					})
				}
				tab.OnPointer(func(ev ui.PointerEvent) {
					if ev.Kind == ui.PointerRelease && ev.Button == 2 && !d.isPinned() && tab.Bounds().Contains(ev.Window) {
						a.closeTab(d)
						return
					}
					if ev.Kind == ui.PointerPress && ev.Button == 0 && ev.Clicks == 2 && d.diff == nil {
						d.preview.Set(false)
					}
					// A click on the visible tab of another group does not
					// change its index. A drag sends PointerCancel instead.
					if ev.Kind == ui.PointerRelease && ev.Button == 0 && tab.Bounds().Contains(ev.Window) && g.current() == d {
						a.dismissComparison()
						a.selectGroup(g)
						g.focus()
					}
				})
				tab.Children(func() {
					ui.Box().Style(s.Position(s.Absolute), s.Top(0), s.Left(0), s.Right(0), s.Height(1),
						s.When(func() bool { return a.current() == d && !showingPreview() }, s.Background(blue)))
					ui.Box().Style(s.Position(s.Absolute), s.Bottom(0), s.Left(0), s.Right(0), s.Height(1),
						a.bg(tpLine), s.When(activeTab, s.Background(s.Transparent)))
					if d.panelView != "" {
						icon(dockViewIcon(d.panelView), 15).Style(s.TextColor(muted))
					} else if d.workspaceTrust {
						icon(shieldIcon, 15).Style(s.TextColor(muted))
					} else if d.diff != nil || d.multiDiff != nil {
						icon(diffIcon, 15).Style(a.fg(tpLink))
					} else {
						a.fileMark(d.path)
					}
					mark := ui.NewMemo(func() *gitMark { return a.tabGitMark(d) })
					titleColor := s.Dynamic(func() s.Attr {
						if m := mark.Get(); m != nil {
							return s.TextColor(m.color(a.currentPalette()))
						}
						return s.Attr{}
					})
					ui.Text(d.title()).Style(single, s.MaxWidth(205), s.Italic(d.preview), titleColor)
					ui.Show(func() bool { return mark.Get() != nil && !compact() }, func() {
						ui.Text(func() string {
							if m := mark.Get(); m != nil {
								return m.badge
							}
							return ""
						}).Style(single, s.NoShrink(true), s.FontSize(11), s.FontWeight(s.Semibold), titleColor)
					})
					a.tabAction(d, activeTab)
				})
			})
			ui.DynamicOn(preview, func(p comparisonEditor) {
				if p != nil {
					p.tab(tabWidth)
				}
			})
			ui.Box().Style(flex, s.Height(s.Fill), s.BorderWidth(0, 0, 1, 0), a.border(tpLine))
		})
		ui.DynamicOn(preview, func(p comparisonEditor) {
			if p != nil {
				ui.Row().Style(fixedRow, s.Height(s.Fill), s.PaddingX(8), s.Gap(2)).Children(func() {
					ui.Box().Style(s.Position(s.Absolute), s.Bottom(0), s.Left(0), s.Right(0), s.Height(1), a.bg(tpLine))
					p.actions(func() bool { return narrower(374) })
				})
			}
		})
		ui.Row().Hidden(showingPreview).Style(fixedRow, s.Height(s.Fill), s.PaddingX(8), s.Gap(2), s.When(compact, s.PaddingX(3))).OnPressInside(func() {
			if a.tabs.active.Peek() != g {
				a.selectGroup(g)
				g.focus()
			}
		}).Children(func() {
			ui.Box().Style(s.Position(s.Absolute), s.Bottom(0), s.Left(0), s.Right(0), s.Height(1), a.bg(tpLine))
			ui.DynamicOn(g.currentView, func(view documentView) {
				d := view.doc
				if d == nil {
					return
				}
				a.editorRegistry().paneFor(view.kind).RenderActions(a, g, d, narrower)
			})
			ui.Show(func() bool {
				d := g.current()
				return d == nil || a.editorRegistry().paneFor(d.kind()).AllowSplit(d)
			}, func() { a.splitEditorButton(g) })
		})
	})
}

func (a *app) splitEditorButton(g *editorGroup) {
	c := ui.Current()
	down := func() bool { return c.Modifiers()&ui.Alt != 0 }
	label := func() string {
		if down() {
			return loc.SplitEditorDown()
		}
		return loc.SplitEditorRight()
	}
	ui.ButtonBase().Style(tool).KeepFocus().Label(label).Tooltip(func() string {
		id := "workbench.splitRight"
		if down() {
			id = "workbench.splitDown"
		}
		return a.keys.hint(label(), id)()
	}).OnClick(func() { a.splitEditor(g) }).Children(func() {
		ui.Icon(func() *ui.SVG {
			if down() {
				return splitDownIcon.svg()
			}
			return splitRightIcon.svg()
		}).Style(s.Width(16), s.Height(16), s.NoShrink(true))
	})
}

func (a *app) welcome() {
	page := ui.Column().Style(fill, s.Justify(s.Center), s.Align(s.Center), s.PaddingX(16))
	a.welcomeDropTarget(page)
	size := page.Size()
	compact := func() bool {
		w := size.Get().Width
		return w > 0 && w < 570
	}
	page.Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.MaxWidth(760), s.Height(316), s.Justify(s.Center), s.Align(s.Start),
			s.Gap(72), s.When(func() bool {
				w := size.Get().Width
				return w > 0 && w < 700
			}, s.Gap(20))).Children(func() {
			a.welcomeActions(compact)
			a.recentPaths()
		})
	})
}

func (a *app) welcomeActions(compact func() bool) {
	ui.Column().Style(s.Width(285), s.When(compact, s.Width(155)), s.NoShrink(true), s.Align(s.Center), s.Gap(18)).Children(func() {
		ui.Row().Style(fixedRow, s.Gap(12)).Children(func() {
			icon(codeIcon, 52).Style(a.fg(tpLink))
			ui.Text("MTE").Style(s.FontSize(39), s.FontWeight(s.Semibold), a.fg(tpBright))
		})
		ui.Column().Style(s.Width(s.Fill), s.Gap(2)).Children(func() {
			for _, item := range []struct {
				label string
				svg   uiIcon
				id    string
				fn    func()
			}{
				{loc.NewUntitled(), newFileIcon, "workbench.newUntitled", a.newUntitled},
				{loc.OpenFileMenu(), fileIcon, "workbench.openFile", func() { a.choosePath(false) }},
				{loc.OpenFolderMenu(), openIcon, "workbench.openFolder", func() { a.choosePath(true) }},
				{loc.FindByName(), filesIcon, "workbench.quickOpen", a.quickOpen},
				{loc.FindInFiles(), searchIcon, "workbench.find", func() { a.find(1) }},
			} {
				ui.ButtonBase().Label(item.label).Style(action, s.Height(36), s.PaddingX(12), s.Gap(10), a.fg(tpLink)).OnClick(item.fn).Children(func() {
					icon(item.svg, 17)
					ui.Text(item.label).Style(s.FontSize(14))
					ui.Box().Style(flex)
					ui.Text(func() string { return a.keys.text(item.id) }).Style(s.TextColor(muted), s.FontSize(13)).Hidden(compact)
				})
			}
		})
	})
}

func (a *app) recentPaths() {
	ui.Column().Style(flex, s.Width(0), s.Height(s.Fill), s.Gap(8)).Children(func() {
		ui.Row().Style(fixedRow, s.Height(52), s.PaddingLeft(10)).Children(func() {
			ui.Text(loc.QuickRecent()).Style(s.FontSize(19), s.FontWeight(s.Semibold), a.fg(tpBright))
		})
		ui.Show(func() bool { return len(a.history.recent.Get()) > 0 }, a.recentList, func() {
			ui.Row().Style(fixedRow, s.Height(44), s.PaddingX(10)).Children(func() {
				ui.Text(loc.EmptyHistory()).Style(s.TextColor(muted), s.FontSize(13))
			})
		})
	})
}

func (a *app) recentList() {
	home, _ := os.UserHomeDir()
	ui.Column().Style(s.Width(s.Fill), s.MaxHeight(220), s.Overflow(s.Scroll)).Children(func() {
		ui.For(a.history.recent, func(item settings.RecentPath) string { return item.Path }, func(item settings.RecentPath) {
			path := item.Path
			dir := filepath.Dir(path)
			if pathInside(dir, home) {
				dir = "~" + strings.TrimPrefix(dir, home)
			}
			ui.ButtonBase().Label(loc.ReopenPath(path)).Tooltip(path).OnClick(func() { a.openPath(path) }).
				ContextMenu(func(m *ui.Menu) {
					a.stylePopupMenu(m)
					m.Item(loc.Open()).OnClick(func() { a.openPath(path) })
					if a.manager != nil {
						m.Item(loc.OpenInNewWindow()).OnClick(func() { a.openInNewWindow(path) })
					}
					m.Separator()
					m.Item(loc.RemoveFromRecent()).OnClick(func() { a.removeHistoryEntry(path) })
				}).
				Style(action, s.Height(44), s.PaddingX(10), s.Gap(10), a.fg(tpLink)).Children(func() {
				if item.Dir {
					a.folderMark(path, func() bool { return a.root.Get() == path })
				} else {
					a.fileMark(path)
				}
				ui.Column().Style(flex, s.Width(0), s.Gap(2)).Children(func() {
					ui.Text(filepath.Base(path)).Style(single, s.FontSize(14))
					ui.Text(dir).Style(single, small)
				})
			})
		})
	})
	ui.Row().Style(fixedRow).Children(func() {
		ui.ButtonBase().Label(loc.ClearHistory()).Style(action, s.Height(28), s.PaddingX(10), s.Gap(10), a.fg(tpLink)).
			OnClick(a.clearHistory).Children(func() {
			icon(clearResultsIcon, 16)
			ui.Text(loc.ClearHistory()).Style(single, s.FontSize(13))
		})
	})
}

func (a *app) statusbar() {
	ui.Row().Style(fixedRow, s.Height(25), s.Padding(0, 10, 0, 10), s.Gap(14), s.FontSize(12),
		a.bg(tpStatusBarBG), a.fg(tpStatusBarFG), s.BorderWidth(1, 0, 0, 0), a.border(tpLine)).Children(func() {
		a.statusWorkspaceTrust()
		a.statusGitView()
		a.statusDiagnostics()
		ui.Text(loc.Opening()).Hidden(func() bool { return !a.loading.Get() })
		type statusView struct {
			documentView
			preview bool
		}
		ui.DynamicOn(func() statusView {
			if a.searchOptions.preview.Get() != nil || a.localHistory.Get() != nil {
				return statusView{preview: true}
			}
			return statusView{documentView: a.tabs.mainCurrentView()}
		}, func(view statusView) {
			if view.preview {
				diffEditorPane{}.RenderStatus(a, nil)
				return
			}
			if view.doc == nil || view.kind == editorPanelView {
				ui.Box().Style(flex)
				return
			}
			a.editorRegistry().paneFor(view.kind).RenderStatus(a, view.doc)
		})
		a.statusNotifications()
	})
}
