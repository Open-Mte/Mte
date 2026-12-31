package app

import (
	"strconv"
	"strings"

	"github.com/egoist/mygo/i18n"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"mte/internal/icontheme"
	"mte/internal/loc"
	"mte/internal/theme"
)

var (
	settingsRule         = s.Of(s.BorderWidth(0, 0, 1, 0), s.BorderColor(pickBorder))
	settingsStickyBorder = s.LightDark(s.RGBA(0, 0, 0, 0.08), s.RGBA(0, 0, 0, 0.55))
	settingsStickyShadow = s.BoxShadow{Y: 6, Blur: 6, Spread: -6, Inset: true, Color: s.LightDark(s.RGBA(0, 0, 0, 0.22), s.Hex("#000000"))}
	settingsDescription  = s.Palette.TextMuted
	settingsNavChild     = s.Palette.Text
)

const (
	settingsHeadingHeight    = 40
	settingsSubheadingHeight = 32
)

// MyGo may rebuild the view on a locale change. Keep the open dialog's
// search, selection, expansion state and size until the next time the user opens it.
type settingsDialog struct {
	large, modified *ui.Signal[bool]
	scope           *ui.Signal[int]
	section         *ui.Signal[string]
	expanded        *ui.Set[string]
	query           *ui.Signal[string]
}

func (a *app) openSettings() { a.openSettingsAt("") }

func (a *app) openSettingsAt(key string) {
	if a.confirm.Peek() || a.picker.Peek() != nil {
		return
	}
	if a.focusedAux != nil {
		a.focusMainWindow()
	}
	a.prefs.dialog = settingsDialog{
		large: ui.NewSignal(false), modified: ui.NewSignal(false),
		scope: ui.NewSignal(userScope), section: ui.NewSignal(sectionCommon),
		expanded: ui.NewSet[string](),
		query:    ui.NewSignal(key),
	}
	a.prefs.open.Set(true)
}

func settingsTool(id uiIcon, name string, fn func()) ui.Element {
	return ui.ButtonBase().Style(fixedRow, s.Width(26), s.Height(26), s.Radius(4), s.Justify(s.Center), action).
		Label(name).Tooltip(name).OnClick(fn).Children(func() { icon(id, 16) })
}

func (a *app) settingsView() {
	state := a.prefs
	size := ui.Current().Size()
	bar := ui.Current().TitleBar()
	ui.DialogBase(state.open, func(back, panel ui.Element) {
		d := state.dialog
		large, scope, query, section, expanded, modified := d.large, d.scope, d.query, d.section, d.expanded, d.modified
		back.Style(s.Background(s.RGBA(0, 0, 0, 0.48)))
		// Handle Escape while focus is inside the panel even if a tooltip
		// is showing. An open select owns focus in its own popup layer.
		panel.OnKey(func(k ui.KeyEvent) bool {
			if k.Key != ui.KeyEscape || k.Mods != 0 {
				return false
			}
			state.open.Set(false)
			return true
		})
		panel.Label(loc.Settings()).Style(s.Dynamic(func() s.Attr {
			v := size.Get()
			top := max(bar.Get().Height, 38)
			w, h := min(1152, max(692, v.Width*0.90)), min(v.Height-top*2-8, 786)
			var y float32
			if large.Get() {
				w, h, y = v.Width-12, v.Height-top-12, top/2
			}
			return s.Of(s.Width(w), s.Height(h), s.Y(y))
		}), s.Background(canvas), s.BorderWidth(1), s.BorderColor(pickBorder), s.Radius(9), s.Overflow(s.Clip),
			s.Shadow(s.BoxShadow{Y: 9, Blur: 36, Color: s.RGBA(0, 0, 0, .25)}))
		ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.TextColor(ink), s.FontSize(13)).Children(func() {
			ui.Row().Style(fixedRow, s.Height(34), s.PaddingX(10), s.Gap(5), settingsRule, a.bg(tpTitleBarBG), a.fg(tpTitleBarFG)).Children(func() {
				icon(settingsIcon, 14)
				ui.Text(loc.Settings()).Style(s.FontWeight(s.Semibold), s.TextColor(pickStrong))
				ui.Box().Style(flex)
				settingsTool(openSettingsJSONIcon, loc.OpenSettingsJSON(), func() {
					a.openSettingsJSON(scope.Peek())
				}).Disabled(func() bool {
					return state.store.Dir == "" || (scope.Get() == workspaceScope && a.root.Get() == "")
				})
				ui.DynamicOn(large.Get, func(full bool) {
					svg, title := expandIcon, loc.MaximizeSettings()
					if full {
						svg, title = shrinkIcon, loc.RestoreSettings()
					}
					settingsTool(svg, title, func() { large.Set(!full) })
				})
				settingsTool(closeIcon, loc.CloseSettings(), func() { state.open.Set(false) })
			})
			ui.Column().Style(s.NoShrink(true), s.Width(s.Fill), s.Padding(12, 24, 0, 24), settingsRule).Children(func() {
				ui.Row().Style(fixedRow, s.Height(30), s.PaddingX(4), s.Gap(2), s.Background(s.Palette.Surface),
					s.BorderWidth(1), s.BorderColor(s.Palette.Border), s.Radius(4), s.FocusWithin(s.BorderColor(s.Palette.Focus))).Children(func() {
					icon(searchIcon, 15).Style(s.TextColor(muted), s.MarginX(4))
					in := ui.TextInputBase(query).Placeholder(loc.SearchSettings())
					in.Label(loc.SearchSettings()).Style(flex, s.Height(s.Fill), s.FontSize(13), a.themeStyle(tpPlaceholder)).FocusRing(false).Focus()
					settingsTool(closeIcon, loc.ClearSearch(), func() { query.Set(""); in.Focus() }).Hidden(func() bool { return query.Get() == "" })
					settingsTool(filterIcon, loc.ShowModifiedSettings(), func() { modified.Set(!modified.Peek()) }).
						Checked(modified).Style(a.whenTheme(modified.Get, tpChosenLink))
				})
				ui.Row().Style(fixedRow, s.Height(38), s.Gap(4), s.Align(s.End), s.PaddingTop(6)).Children(func() {
					for i, label := range []string{loc.User(), loc.Workspace()} {
						btn := ui.ButtonBase().Label(label).Checked(func() bool { return scope.Get() == i }).
							Style(fixedRow, s.Height(30), s.PaddingX(10), s.BorderWidth(0, 0, 2, 0), s.BorderColor(s.Transparent),
								s.Checked(s.BorderColor(s.Palette.Focus), s.TextColor(pickStrong), s.FontWeight(s.Semibold)), a.themeStyle(tpHoverBG)).
							OnClick(func() {
								scope.Set(i)
								if !sectionHasPreferences(i, section.Peek()) {
									section.Set(sectionCommon)
								}
							})
						if i == workspaceScope {
							btn.Disabled(func() bool { return a.root.Get() == "" })
						}
						btn.Children(func() { ui.Text(label) })
					}
				})
			})
			ui.Row().Style(fill, s.Align(s.Stretch)).Children(func() {
				a.settingsTOC(scope, section, expanded, query, modified)
				ui.DynamicOn(scope.Get, func(layer int) {
					if err := state.loadErr[layer]; err != nil {
						ui.Text(loc.SettingsReadFailure(err.Error())).Style(flex, s.Padding(20), s.TextColor(red))
						return
					}
					a.preferenceList(layer, section, query, modified)
				})
			})
		})
	})
}

func (a *app) settingsTOC(scope *ui.Signal[int], section *ui.Signal[string], expanded *ui.Set[string], query *ui.Signal[string], modified *ui.Signal[bool]) {
	messages := loc.In(i18n.Locale())
	selectSection := func(id string, expandParent string) {
		section.Set(id)
		query.Set("")
		modified.Set(false)
		if expandParent != "" {
			expanded.Add(expandParent)
		}
	}
	isSelected := func(id string) func() bool {
		return func() bool {
			return section.Get() == id && strings.TrimSpace(query.Get()) == "" && !modified.Get()
		}
	}
	ui.ScrollView().Style(s.Width(208), s.NoShrink(true), s.Height(s.Fill),
		s.BorderWidth(0, 1, 0, 0), s.BorderColor(pickBorder), s.Padding(0, 8, 16, 10)).Children(func() {
		ui.Column().Style(s.Width(s.Fill), s.PaddingTop(10), s.Gap(2)).Children(func() {
			for _, sec := range settingSections {
				sec := sec
				name := sec.name(messages)
				ui.Show(func() bool { return sectionHasPreferences(scope.Get(), sec.id) }, func() {
					active := isSelected(sec.id)
					if len(sec.children) == 0 {
						ui.ButtonBase().Label(name).Checked(active).
							Style(fixedRow, s.Width(s.Fill), s.Justify(s.Start), s.Height(26), s.Padding(0, 8, 0, 24),
								s.Radius(4), s.BorderWidth(1), s.BorderColor(s.Transparent), a.themeStyle(tpHoverBG),
								a.whenTheme(active, tpSettingsTOCActive)).
							OnClick(func() { selectSection(sec.id, "") }).
							Children(func() { ui.Text(name).Style(single, s.FontWeight(s.Medium)) })
						return
					}
					isOpen := func() bool { return expanded.Has(sec.id) }
					ui.Column().Style(s.Width(s.Fill)).Children(func() {
						ui.Row().Style(fixedRow, s.Width(s.Fill), s.Height(26), s.Padding(0, 6, 0, 2),
							s.Position(s.Sticky), s.Top(0), s.ZIndex(2), s.Background(canvas),
							s.Radius(4), s.BorderWidth(1), s.BorderColor(s.Transparent), a.themeStyle(tpHoverBG),
							a.whenTheme(active, tpSettingsTOCActive)).Children(func() {
							ui.DynamicOn(isOpen, func(open bool) {
								svg, label := rightIcon, loc.SettingsExpandGroup(name)
								if open {
									svg, label = downIcon, loc.SettingsCollapseGroup(name)
								}
								ui.ButtonBase().Label(label).Tooltip(label).
									Style(fixedRow, s.Width(20), s.Height(22), s.Justify(s.Center), s.Radius(3), s.TextColor(muted)).
									OnClick(func() { expanded.Toggle(sec.id) }).
									Children(func() { icon(svg, 12) })
							})
							ui.ButtonBase().Label(name).Checked(active).
								Style(fixedRow, flex, s.Height(s.Fill), s.Justify(s.Start), s.PaddingLeft(2)).
								OnClick(func() { selectSection(sec.id, sec.id) }).
								Children(func() {
									ui.Text(name).Style(single, s.FontWeight(s.Medium),
										s.When(active, s.TextColor(pickStrong), s.FontWeight(s.Semibold)))
								})
						})
						ui.Show(isOpen, func() {
							ui.Column().Style(s.Width(s.Fill), s.Gap(1), s.PaddingTop(2), s.PaddingBottom(4)).Children(func() {
								for _, sub := range sec.children {
									sub := sub
									subName := sub.name(messages)
									ui.Show(func() bool { return sectionHasPreferences(scope.Get(), sub.id) }, func() {
										subActive := isSelected(sub.id)
										ui.ButtonBase().Label(subName).Checked(subActive).
											Style(fixedRow, s.Width(s.Fill), s.Justify(s.Start), s.Height(25), s.Padding(0, 8, 0, 34),
												s.Radius(4), s.BorderWidth(1), s.BorderColor(s.Transparent), s.TextColor(settingsNavChild), a.themeStyle(tpHoverBG),
												a.whenTheme(subActive, tpSettingsTOCActive)).
											OnClick(func() { selectSection(sub.id, "") }).
											Children(func() { ui.Text(subName).Style(single) })
									})
								}
							})
						})
					})
				})
			}
		})
	})
}

type settingsViewMode struct {
	search   bool
	modified bool
	section  string
}

func preferenceSearchIndex(def preference) string {
	parent, child := findSettingSection(def.section)
	zh, en := loc.In("zh-Hans"), loc.In("en")
	terms := []string{
		def.key,
		parent.name(zh), parent.name(en),
		def.name(zh), def.name(en),
		def.description(),
	}
	if child != nil {
		terms = append(terms, child.name(zh), child.name(en))
	}
	switch def.key {
	case displayLanguage:
		terms = append(terms, "简体中文 English locale")
	case sidebarVisible:
		terms = append(terms, "window sidebar 窗口 侧边栏")
	case diffHideUnchanged:
		terms = append(terms, "diff editor hide unchanged regions collapse fold git 差异 折叠 未更改 未修改 隐藏")
	case filesExclude:
		terms = append(terms, "忽略目录 排除 文件 文件夹 ignore glob")
	case searchExclude:
		terms = append(terms, "search exclude 忽略目录 排除 搜索 文件 文件夹 ignore glob")
	case searchUseIgnoreFiles:
		terms = append(terms, "search useIgnoreFiles gitignore ignore 忽略文件 自动忽略")
	case searchUseGlobalIgnoreFiles:
		terms = append(terms, "search useGlobalIgnoreFiles gitignore global ignore 全局忽略")
	case searchSmartCase:
		terms = append(terms, "search smartCase case sensitive 智能大小写 区分大小写")
	case searchCollapseResults:
		terms = append(terms, "search collapseResults expand collapse 折叠 展开 结果")
	case searchMaxResults:
		terms = append(terms, "search maxResults limit 最大结果数 上限 限制 数量")
	case editorAssociations:
		terms = append(terms, "open with default editor associations 打开方式 默认编辑器 关联")
	case explorerAutoReveal:
		terms = append(terms, "explorer auto reveal scroll active file follow 资源管理器 自动滚动 自动定位 自动显示 定位 跟随 展开 选中文件")
	case gitIntegratedAskPass:
		terms = append(terms, "git askpass ssh 凭据 密钥 密码 认证")
	case gitAutofetch, gitAutofetchPeriod, gitAutorefresh:
		terms = append(terms, "git autofetch autorefresh fetch period sync 自动提取 自动刷新 同步 远端 远程 间隔")
	case gitBlameEnabled:
		terms = append(terms, "git blame 追溯 提交 作者 行内 inline")
	case scmDefaultViewMode, scmDefaultViewSortKey:
		terms = append(terms, "scm git changes view mode tree list flat sort order 更改 视图 树形 平铺 列表 排序")
	case lspEnabled, lspAutoStart, lspServers, lspHoverEnabled, lspInlayHintsEnabled:
		terms = append(terms, "lsp language server auto start trust inlay hints 语言服务器 自动启动 信任 行内提示 类型提示 补全 诊断 悬停 hover")
	case formatPrefOnSave, formatPrefFixOnSave, formatPrefOnSaveExclude, formatPrefCommands:
		terms = append(terms, "format formatter onSave fixOnSave onSaveExclude commands prettier rustfmt biome gofmt ruff stylua 格式化 保存时格式化 自动修复 排除语言 格式化工具 外部命令")
	case terminalDefaultProfile:
		terms = append(terms, "terminal shell profile bash zsh fish powershell cmd 终端 配置文件 默认")
	case workspaceTrustEnabled:
		terms = append(terms, "security workspace trust restricted mode untrusted safe 安全 工作区信任 受限模式 信任")
	case updateAutoCheck, updateAutoDownload:
		terms = append(terms, "update auto check download install 更新 自动检查 自动下载 自动安装 升级")
	}
	return strings.ToLower(strings.Join(terms, " "))
}

func settingsStickyHeading(title string) {
	ui.Row().Style(
		fixedRow, s.Width(s.Fill), s.Height(settingsHeadingHeight),
		s.Padding(10, 24, 2, 40),
		s.Position(s.Sticky), s.Top(0), s.ZIndex(3), s.Background(canvas),
	).Children(func() {
		ui.Text(title).Role(ui.RoleHeading).Level(1).Style(single, s.FontSize(22), s.FontWeight(s.Semibold), s.TextColor(pickStrong))
	})
}

func settingsStickySubheading(title string) {
	ui.Row().Style(
		fixedRow, s.Width(s.Fill), s.Height(settingsSubheadingHeight),
		s.Padding(2, 24, 6, 40),
		s.Position(s.Sticky), s.Top(settingsHeadingHeight), s.ZIndex(2), s.Background(canvas),
	).Children(func() {
		ui.Text(title).Role(ui.RoleHeading).Level(2).Style(single, s.FontSize(16), s.FontWeight(s.Semibold), s.TextColor(pickStrong))
	})
}

func settingsRowsContainer(fn func()) {
	ui.Column().Style(s.Width(s.Fill), s.Padding(4, 24, 12, 28)).Children(fn)
}

func (a *app) preferenceList(scope int, section *ui.Signal[string], query *ui.Signal[string], modified *ui.Signal[bool]) {
	layer := a.prefs.layers[scope]
	messages := loc.In(i18n.Locale())
	scrollState := ui.NewScrollState()
	mode := ui.NewMemo(func() settingsViewMode {
		if strings.TrimSpace(query.Get()) != "" {
			return settingsViewMode{search: true}
		}
		if modified.Get() {
			return settingsViewMode{modified: true}
		}
		return settingsViewMode{section: section.Get()}
	})
	ui.Box().Style(flex, s.Height(s.Fill), s.Overflow(s.Clip)).Children(func() {
		scroll := ui.ScrollView().TrackScroll(scrollState).Style(s.Width(s.Fill), s.Height(s.Fill), s.Padding(0, 0, 28, 0))
		scroll.Children(func() {
			ui.Column().Style(s.Width(s.Fill)).Children(func() {
				ui.DynamicOn(mode.Get, func(vm settingsViewMode) {
					if vm.search || vm.modified {
						if vm.search {
							settingsStickyHeading(loc.SearchResults())
						} else {
							settingsStickyHeading(loc.ModifiedSettings())
						}
						settingsRowsContainer(func() {
							var matches []*ui.Memo[bool]
							for _, def := range preferences {
								if scope == workspaceScope && isUserOnlyPreference(def.key) {
									continue
								}
								def := def
								text := ""
								if vm.search {
									text = preferenceSearchIndex(def)
								}
								show := ui.NewMemo(func() bool {
									if modified.Get() && layer.Get()[def.key] == "" {
										return false
									}
									if vm.search {
										q := strings.ToLower(strings.TrimSpace(query.Get()))
										for _, term := range strings.Fields(q) {
											if !strings.Contains(text, term) {
												return false
											}
										}
										return true
									}
									return layer.Get()[def.key] != ""
								})
								matches = append(matches, show)
								ui.Show(show, func() { a.preferenceRow(scope, def, true) })
							}
							ui.Show(func() bool {
								for _, show := range matches {
									if show.Get() {
										return false
									}
								}
								return true
							}, func() { ui.Text(loc.NoSettings()).Style(s.Padding(12), s.TextColor(pickMuted)) })
						})
						return
					}

					if vm.section == sectionCommon {
						settingsStickyHeading(loc.CommonSettings())
						settingsRowsContainer(func() {
							for _, def := range sectionPreferences(scope, sectionCommon) {
								a.preferenceRow(scope, def, true)
							}
						})
						return
					}

					parent, child := findSettingSection(vm.section)
					settingsStickyHeading(parent.name(messages))
					if child != nil {
						defs := sectionPreferences(scope, child.id)
						ui.Column().Style(s.Width(s.Fill)).Children(func() {
							settingsStickySubheading(child.name(messages))
							settingsRowsContainer(func() {
								if len(defs) == 0 {
									ui.Text(loc.NoSettings()).Style(s.Padding(12), s.TextColor(pickMuted))
									return
								}
								for _, def := range defs {
									a.preferenceRow(scope, def, false)
								}
							})
						})
						return
					}
					rendered := 0
					for _, sub := range parent.children {
						defs := sectionPreferences(scope, sub.id)
						if len(defs) == 0 {
							continue
						}
						subName := sub.name(messages)
						topPad := float32(0)
						if rendered > 0 {
							topPad = 10
						}
						ui.Column().Style(s.Width(s.Fill), s.PaddingTop(topPad)).Children(func() {
							settingsStickySubheading(subName)
							settingsRowsContainer(func() {
								for _, def := range defs {
									a.preferenceRow(scope, def, false)
								}
							})
						})
						rendered++
					}
					if rendered == 0 {
						settingsRowsContainer(func() {
							ui.Text(loc.NoSettings()).Style(s.Padding(12), s.TextColor(pickMuted))
						})
					}
				})
			})
		})
		stickyShadowTop := func() float32 {
			vm := mode.Get()
			if vm.search || vm.modified || vm.section == sectionCommon {
				return settingsHeadingHeight
			}
			return settingsHeadingHeight + settingsSubheadingHeight
		}
		ui.Show(func() bool { return scrollState.Y() > 1 }, func() {
			ui.Box().PassThrough(true).Style(
				s.Position(s.Absolute), s.Top(stickyShadowTop), s.Left(0), s.Right(0), s.Height(6), s.ZIndex(4),
				s.BorderWidth(1, 0, 0, 0), s.BorderColor(settingsStickyBorder), s.Shadow(settingsStickyShadow),
			)
		})
	})
	type filter struct {
		query    string
		section  string
		modified bool
	}
	ui.Watch(func() filter { return filter{query.Get(), section.Get(), modified.Get()} }, func(_, _ filter) { scrollState.ScrollTo(0, 0) })
}

func (a *app) preferenceRow(scope int, def preference, showBreadcrumb bool) {
	p := a.prefs
	messages := loc.In(i18n.Locale())
	name := def.name(messages)
	override := func() bool { return p.layers[scope].Get()[def.key] != "" }
	ui.Column().Style(s.NoShrink(true), s.Margin(2, 0, 2, 0), s.Padding(10, 12, 12, 10), s.Gap(6),
		s.BorderWidth(0, 0, 0, 2), s.BorderColor(s.Transparent), s.Radius(0, 4, 4, 0),
		a.whenTheme(override, tpSettingsModified), a.themeStyle(tpSettingsRowHover)).Children(func() {
		ui.Row().Style(fixedRow, s.MinHeight(22), s.Gap(6)).Children(func() {
			if showBreadcrumb {
				ui.Text(preferenceBreadcrumb(def, messages)).Style(single, s.FontSize(12), s.TextColor(pickMuted))
			}
			ui.Text(name).Style(s.FontWeight(s.Semibold), s.TextColor(pickStrong)).Tooltip(def.key)
			ui.Box().Style(flex)
			if scope == userScope && !isUserOnlyPreference(def.key) {
				note := loc.WorkspaceOverride()
				if def.key == filesExclude || def.key == searchExclude || def.key == localHistoryExclude || def.key == lspServers || def.key == formatPrefCommands || def.key == formatPrefOnSaveExclude || def.key == editorAssociations {
					note = loc.ExcludeWorkspaceOverrides()
				}
				ui.Text(note).Style(single, s.FontSize(11), s.TextColor(pickMuted)).Hidden(func() bool { return p.layers[workspaceScope].Get()[def.key] == "" })
			}
			ui.Show(override, func() {
				ui.ButtonBase().Label(loc.ResetNamed(name)).Style(s.Padding(3, 6), a.fg(tpLink), s.Radius(3), a.themeStyle(tpToolbarHover)).
					OnClick(func() { a.changePreference(scope, def.key, "") }).Children(func() { ui.Text(loc.Reset()).Style(s.FontSize(12)) })
			})
		})
		// Keep focus while typing multiple digits. External resets update
		// the input without remounting it after every keystroke.
		if lo, hi, ok := historyBounds(def.key); ok {
			ui.Text(def.description()).Style(s.LineHeight(1.45), s.TextColor(settingsDescription))
			current := ui.NewSignal(float64(lo))
			ui.Watch(func() string { return p.get(def.key, scope) }, func(x, _ string) {
				n, _ := strconv.Atoi(x)
				current.Set(float64(n))
			})
			ui.NumberInput(current, float64(lo), float64(hi), 1).Label(name).OnChange(func() {
				a.changePreference(scope, def.key, strconv.Itoa(int(current.Peek())))
			})
			return
		}
		if def.key == lspServers {
			ui.Text(def.description()).Style(s.LineHeight(1.45), s.TextColor(settingsDescription))
			a.lspServersEditor(scope)
			return
		}
		if def.key == formatPrefOnSaveExclude {
			ui.Text(def.description()).Style(s.LineHeight(1.45), s.TextColor(settingsDescription))
			a.formatExcludeEditor(scope)
			return
		}
		if def.key == formatPrefCommands {
			ui.Text(def.description()).Style(s.LineHeight(1.45), s.TextColor(settingsDescription))
			a.formatToolsEditor(scope)
			return
		}
		if def.key == editorAssociations {
			ui.Text(def.description()).Style(s.LineHeight(1.45), s.TextColor(settingsDescription))
			a.editorAssociationsEditor(scope)
			return
		}
		// A change or reset remounts only the affected control.
		ui.DynamicOn(func() string { return p.layers[scope].Get()[def.key] }, func(_ string) {
			if def.key == snippetTemplates {
				ui.Text(def.description()).Style(s.LineHeight(1.45), s.TextColor(settingsDescription))
				a.snippetEditor(scope)
				return
			}
			if def.key == filesExclude || def.key == searchExclude || def.key == localHistoryExclude {
				ui.Text(def.description()).Style(s.LineHeight(1.45), s.TextColor(settingsDescription))
				a.exclusionEditor(scope, def.key)
				return
			}
			value := p.value(def.key, scope)
			if def.options == nil {
				on := ui.NewSignal(value == "true")
				ui.Checkbox(on, def.description()).Label(name).OnChange(func() {
					a.changePreference(scope, def.key, strconv.FormatBool(on.Peek()))
				})
			} else {
				ui.Text(def.description()).Style(s.LineHeight(1.45), s.TextColor(settingsDescription))
				selected := ui.NewSignal(value)
				label := func(option string) string {
					if def.key == autoSave && option == "off" {
						return loc.AutoSaveOff()
					}
					if def.key == searchCollapseResults && option == searchCollapseAuto {
						return loc.SearchCollapseAuto()
					}
					if def.key == gitAutofetch {
						switch option {
						case "true":
							return loc.GitAutofetchCurrent()
						case "all":
							return loc.GitAutofetchAll()
						default:
							return loc.GitAutofetchOff()
						}
					}
					if def.key == scmDefaultViewMode {
						if option == scmViewTree {
							return loc.GitViewModeTree()
						}
						return loc.GitViewModeList()
					}
					if def.key == scmDefaultViewSortKey {
						switch option {
						case scmSortName:
							return loc.GitSortOrderName()
						case scmSortStatus:
							return loc.GitSortOrderStatus()
						default:
							return loc.GitSortOrderPath()
						}
					}
					if def.key == autoSaveDelay {
						return option + " ms"
					}
					if def.key == terminalDefaultProfile && option != "auto" {
						return terminalProfileDisplayName(option)
					}
					if def.key == colorTheme && option != "light" && option != "dark" && option != "system" {
						if a.theme != nil && a.theme.reg != nil {
							if f := a.theme.reg.Lookup(option); f != nil && f.Name != "" {
								return f.Name
							}
						}
						return option
					}
					if def.key == iconTheme {
						var reg *icontheme.Registry
						if a.iconTheme != nil {
							reg = a.iconTheme.registry()
						}
						return iconThemeDisplayName(reg, option)
					}
					return preferenceName(option)
				}
				options := def.options
				if def.key == defaultLanguage {
					options = languageOptions(a.registry())
				} else if def.key == colorTheme {
					var reg *theme.Registry
					if a.theme != nil {
						reg = a.theme.reg
					}
					options = themeOptions(reg)
				} else if def.key == iconTheme {
					var reg *icontheme.Registry
					if a.iconTheme != nil {
						reg = a.iconTheme.registry()
					}
					options = iconThemeOptions(reg)
				} else if def.key == terminalDefaultProfile {
					options = a.terminalProfileOptions()
				}
				ui.SelectNamed(selected, options, label).Label(name).Style(s.Width(292), s.MaxWidth(s.Fill),
					s.Height(28), s.Radius(4), s.Background(s.Palette.Surface), s.BorderWidth(1), s.BorderColor(s.Palette.Border)).
					OnChange(func() { a.changePreference(scope, def.key, selected.Peek()) })
			}
		})
	})
}
