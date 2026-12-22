package app

import (
	"path/filepath"
	"strconv"
	"strings"

	"github.com/egoist/mygo/i18n"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"mte/internal/loc"
)

var (
	settingsIcon        = glyph(`<path d="M2 6h11m5 0h4M2 17h4m5 0h11"/><circle cx="15.5" cy="6" r="2.5"/><circle cx="8.5" cy="17" r="2.5"/>`)
	expandIcon          = glyph(`<path d="M9 3H3v6m12-6h6v6M3 15v6h6m12-6v6h-6"/>`)
	shrinkIcon          = glyph(`<path d="M3 9h6V3m6 0v6h6M3 15h6v6m6 0v-6h6"/>`)
	filterIcon          = glyph(`<path d="M3 4h18v2l-7 8v6l-4 1v-7L3 6z"/>`)
	settingsHover       = s.Hover(s.Background(s.Palette.SurfaceHover))
	settingsRule        = s.Of(s.BorderWidth(0, 0, 1, 0), s.BorderColor(pickBorder))
	settingsDescription = themed("#555555", "#bfbfbf")
	settingsRowHover    = s.Hover(s.Background(themed("#f7f7f7", "#282828")))
	settingsChanged     = themed("#e3b780", "#cca700")
)

// MyGo may rebuild the view on a locale change. Keep the open dialog's
// search, selection and size until the next time the user opens it.
type settingsDialog struct {
	large, modified *ui.Signal[bool]
	scope, group    *ui.Signal[int]
	query           *ui.Signal[string]
}

func (a *app) openSettings() { a.openSettingsAt("") }

func (a *app) openSettingsAt(key string) {
	if a.confirm.Peek() || a.picker.Peek() != nil {
		return
	}
	a.prefs.dialog = settingsDialog{
		large: ui.NewSignal(false), modified: ui.NewSignal(false),
		scope: ui.NewSignal(userScope), group: ui.NewSignal(commonSettings),
		query: ui.NewSignal(key),
	}
	a.prefs.open.Set(true)
}

func settingsTool(svg *ui.SVG, name string, fn func()) ui.Element {
	return ui.ButtonBase().Style(fixedRow, s.Width(26), s.Height(26), s.Radius(4), s.Justify(s.Center), settingsHover).
		Label(name).Tooltip(name).OnClick(fn).Children(func() { icon(svg, 16) })
}

func (a *app) settingsView() {
	state := a.prefs
	size := ui.Current().Size()
	bar := ui.Current().TitleBar()
	ui.DialogBase(state.open, func(back, panel ui.Element) {
		d := state.dialog
		large, scope, query, group, modified := d.large, d.scope, d.query, d.group, d.modified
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
			ui.Row().Style(fixedRow, s.Height(34), s.PaddingX(10), s.Gap(5), settingsRule, s.Background(panelBG)).Children(func() {
				icon(settingsIcon, 14)
				ui.Text(loc.Settings()).Style(s.FontWeight(s.Semibold), s.TextColor(pickStrong))
				ui.Box().Style(flex)
				ui.Text(state.saveNote).Style(s.FontSize(12), s.TextColor(pickMuted), s.PaddingRight(8))
				ui.DynamicOn(large.Get, func(full bool) {
					svg, title := expandIcon, loc.MaximizeSettings()
					if full {
						svg, title = shrinkIcon, loc.RestoreSettings()
					}
					settingsTool(svg, title, func() { large.Set(!full) })
				})
				settingsTool(closeIcon, loc.CloseSettings(), func() { state.open.Set(false) })
			})
			ui.Column().Style(fill, s.Padding(14, 24, 0, 24)).Children(func() {
				ui.Row().Style(fixedRow, s.Height(30), s.PaddingX(4), s.Gap(2), s.Background(s.Palette.Surface),
					s.BorderWidth(1), s.BorderColor(s.Palette.Border), s.Radius(3), s.FocusWithin(s.BorderColor(s.Palette.Focus))).Children(func() {
					icon(searchIcon, 15).Style(s.TextColor(muted), s.MarginX(4))
					in := ui.TextInputBase(query).Placeholder(loc.SearchSettings())
					in.Label(loc.SearchSettings()).Style(flex, s.Height(s.Fill), s.FontSize(13), s.PlaceholderColor(pickMuted)).FocusRing(false).Focus()
					settingsTool(closeIcon, loc.ClearSearch(), func() { query.Set(""); in.Focus() }).Hidden(func() bool { return query.Get() == "" })
					settingsTool(filterIcon, loc.ShowModifiedSettings(), func() { modified.Set(!modified.Peek()) }).
						Checked(modified).Style(s.Checked(s.Background(chosen), s.TextColor(link)))
				})
				ui.Row().Style(fixedRow, s.Height(43), s.Gap(3), settingsRule, s.Align(s.End)).Children(func() {
					for i, label := range []string{loc.User(), loc.Workspace()} {
						btn := ui.ButtonBase().Label(label).Checked(func() bool { return scope.Get() == i }).
							Style(fixedRow, s.Height(32), s.PaddingX(9), s.BorderWidth(0, 0, 1, 0), s.BorderColor(s.Transparent),
								s.Checked(s.BorderColor(pickStrong), s.TextColor(pickStrong)), settingsHover).
							OnClick(func() { scope.Set(i) })
						if i == workspaceScope {
							btn.Disabled(func() bool { return a.root.Get() == "" })
						}
						btn.Children(func() { ui.Text(label) })
					}
					ui.Box().Style(flex)
					ui.Text(func() string {
						if scope.Get() == workspaceScope {
							return loc.WorkspaceScope(filepath.Base(a.root.Get()))
						}
						return loc.UserScope()
					}).Style(single, s.TextColor(pickMuted), s.FontSize(12), s.PaddingBottom(9))
				})
				ui.Row().Style(fill, s.Align(s.Stretch), s.PaddingTop(14)).Children(func() {
					ui.Column().Style(s.Width(172), s.NoShrink(true), s.BorderWidth(0, 1, 0, 0), s.BorderColor(pickBorder)).Children(func() {
						for id, name := range settingGroups {
							ui.ButtonBase().Label(name()).Checked(func() bool { return group.Get() == id && query.Get() == "" && !modified.Get() }).
								Style(fixedRow, s.Justify(s.Start), s.PaddingX(11), s.Height(25), s.BorderWidth(1), s.BorderColor(s.Transparent),
									settingsHover, s.Checked(s.TextColor(pickStrong), s.FontWeight(s.Semibold), s.BorderColor(s.Palette.Focus))).
								OnClick(func() { group.Set(id); query.Set(""); modified.Set(false) }).
								Children(func() { ui.Text(name()) })
						}
					})
					ui.DynamicOn(scope.Get, func(layer int) {
						if err := state.loadErr[layer]; err != nil {
							ui.Text(loc.SettingsReadFailure(err.Error())).Style(flex, s.Padding(20), s.TextColor(red))
							return
						}
						a.preferenceList(layer, group, query, modified)
					})
				})
			})
		})
	})
}

func (a *app) preferenceList(scope int, group *ui.Signal[int], query *ui.Signal[string], modified *ui.Signal[bool]) {
	layer := a.prefs.layers[scope]
	scroll := ui.ScrollView().Style(flex, s.Padding(4, 14, 18, 25))
	scroll.Children(func() {
		ui.Text(func() string {
			if query.Get() != "" {
				return loc.SearchResults()
			}
			if modified.Get() {
				return loc.ModifiedSettings()
			}
			return settingGroups[group.Get()]()
		}).Style(s.Padding(0, 12, 12, 12), s.FontSize(24), s.FontWeight(s.Semibold), s.TextColor(pickStrong))
		var matches []*ui.Memo[bool]
		for _, def := range preferences {
			if scope == workspaceScope && isUserOnlyPreference(def.key) {
				continue
			}
			terms := []string{def.key, settingGroups[def.category](), def.name(loc.In("zh-Hans")), def.name(loc.In("en")), def.description()}
			switch def.key {
			case displayLanguage:
				terms = append(terms, "简体中文 English locale")
			case filesExclude:
				terms = append(terms, "忽略目录 排除 文件 文件夹 ignore glob")
			case gitIntegratedAskPass:
				terms = append(terms, "git askpass ssh 凭据 密钥 密码 认证")
			case gitAutofetch, gitAutofetchPeriod, gitAutorefresh:
				terms = append(terms, "git autofetch autorefresh fetch period sync 自动提取 自动刷新 同步 远端 远程 间隔")
			case gitBlameEnabled:
				terms = append(terms, "git blame 追溯 提交 作者 行内 inline")
			case lspEnabled, lspServers, lspHoverEnabled, formatOnSave:
				terms = append(terms, "lsp language server 语言服务器 补全 诊断 悬停 hover 格式化 format")
			case terminalDefaultProfile:
				terms = append(terms, "terminal shell profile bash zsh fish powershell cmd 终端 配置文件 默认")
			case updateAutoCheck, updateAutoDownload:
				terms = append(terms, "update auto check download install 更新 自动检查 自动下载 自动安装 升级")
			}
			text := strings.ToLower(strings.Join(terms, " "))
			show := ui.NewMemo(func() bool {
				q := strings.ToLower(strings.TrimSpace(query.Get()))
				if modified.Get() && layer.Get()[def.key] == "" {
					return false
				}
				if q != "" {
					for _, term := range strings.Fields(q) {
						if !strings.Contains(text, term) {
							return false
						}
					}
					return true
				}
				if modified.Get() {
					return true
				}
				if group.Get() == commonSettings {
					switch def.key {
					case lineNumbers, minimapEnabled, minimapSide, sidebarVisible, previewMode, filesExclude, autoSaveDelay,
						wordSuggestions, keywordSuggestions, snippetSuggestions, snippetTemplates, sameNameEnabled,
						lspEnabled, lspServers, lspHoverEnabled, formatOnSave,
						breadcrumbsEnabled, outlineEnabled, outlineFollowCursor, outlineFilterOnType, outlineSortOrder, terminalLinksEnabled, terminalDefaultProfile,
						gitLineMarkers, gitBlameEnabled, mergeActions, mergeByDefault, gitIntegratedAskPass, gitAutofetch, gitAutofetchPeriod, gitAutorefresh, localHistoryEnabled, searchHistoryEnabled,
						updateAutoCheck, updateAutoDownload,
						localHistorySize, localHistoryCount, localHistoryWindow, localHistoryExclude:
						return false
					}
					return true
				}
				return group.Get() == def.category
			})
			matches = append(matches, show)
			ui.Show(show, func() { a.preferenceRow(scope, def) })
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
	type filter struct {
		query    string
		group    int
		modified bool
	}
	ui.Watch(func() filter { return filter{query.Get(), group.Get(), modified.Get()} }, func(_, _ filter) { scroll.ScrollTo(0, 0) })
}

func (a *app) preferenceRow(scope int, def preference) {
	p := a.prefs
	name := def.name(loc.In(i18n.Locale()))
	override := func() bool { return p.layers[scope].Get()[def.key] != "" }
	ui.Column().Style(s.NoShrink(true), s.Padding(11, 12, 17, 10), s.Gap(6), s.BorderWidth(0, 0, 0, 2), s.BorderColor(s.Transparent),
		s.When(override, s.BorderColor(settingsChanged)), settingsRowHover).Children(func() {
		ui.Row().Style(fixedRow, s.Height(22), s.Gap(9)).Children(func() {
			ui.Text(name).Style(s.FontWeight(s.Semibold), s.TextColor(pickStrong)).Tooltip(def.key)
			ui.Box().Style(flex)
			if scope == userScope && !isUserOnlyPreference(def.key) {
				note := loc.WorkspaceOverride()
				if def.key == filesExclude || def.key == localHistoryExclude || def.key == lspServers {
					note = loc.ExcludeWorkspaceOverrides()
				}
				ui.Text(note).Style(single, s.FontSize(11), s.TextColor(pickMuted)).Hidden(func() bool { return p.layers[workspaceScope].Get()[def.key] == "" })
			}
			ui.Show(override, func() {
				ui.ButtonBase().Label(loc.ResetNamed(name)).Style(s.Padding(3, 6), s.TextColor(link), s.Radius(3), settingsHover).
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
		// A change or reset remounts only the affected control.
		ui.DynamicOn(func() string { return p.layers[scope].Get()[def.key] }, func(_ string) {
			if def.key == snippetTemplates {
				ui.Text(def.description()).Style(s.LineHeight(1.45), s.TextColor(settingsDescription))
				a.snippetEditor(scope)
				return
			}
			if def.key == filesExclude || def.key == localHistoryExclude {
				ui.Text(def.description()).Style(s.LineHeight(1.45), s.TextColor(settingsDescription))
				a.exclusionEditor(scope, def.key)
				return
			}
			if def.key == lspServers {
				ui.Text(def.description()).Style(s.LineHeight(1.45), s.TextColor(settingsDescription))
				a.lspServersEditor(scope)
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
					if def.key == autoSaveDelay {
						return option + " ms"
					}
					if def.key == terminalDefaultProfile && option != "auto" {
						return terminalProfileDisplayName(option)
					}
					return preferenceName(option)
				}
				options := def.options
				if def.key == defaultLanguage {
					options = languageOptions(a.registry())
				} else if def.key == terminalDefaultProfile {
					options = a.terminalProfileOptions()
				}
				ui.SelectNamed(selected, options, label).Label(name).Style(s.Width(292), s.MaxWidth(s.Fill),
					s.Height(27), s.Radius(3), s.Background(s.Palette.Surface), s.BorderWidth(1), s.BorderColor(s.Palette.Border)).
					OnChange(func() { a.changePreference(scope, def.key, selected.Peek()) })
			}
		})
	})
}
