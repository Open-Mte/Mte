package app

import (
	"log"
	"maps"
	"sync"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/plugins/terminal"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"

	"mte/internal/loc"
	"mte/internal/settings"
	"mte/internal/theme"
)

// Palette-backed semantic colors resolve automatically against the window's
// active *ui.Theme at paint time with zero reactive bindings.
var (
	canvas    = s.Palette.Background
	ink       = s.Palette.Text
	muted     = s.Palette.TextMuted
	blue      = s.Palette.Accent
	green     = s.Palette.Success
	red       = s.Palette.Danger
	tooltipBG = s.Palette.Inverse

	flex     = s.Of(s.Grow(1), s.MinHeight(0), s.MinWidth(0))
	fill     = s.Of(flex, s.Width(s.Fill))
	fixedRow = s.Of(s.NoShrink(true), s.Align(s.Center))
	single   = s.Of(s.MinWidth(0), s.SingleLine(true))
	small    = s.Of(s.FontSize(12), s.TextColor(muted))
	action   = s.Of(fixedRow, s.Justify(s.Center), s.Radius(4),
		s.Hover(s.Background(s.Palette.SurfaceHover), s.TextColor(ink)),
		s.Pressed(s.Background(s.Palette.SurfacePressed)))
	tool = s.Of(action, s.Width(25), s.Height(25))

	codeFont = editor.Font{Size: 14}
)

type themedTerminal interface {
	setTheme(light, dark *terminal.Theme)
}

// themePalette holds the resolved light/dark theme pair, derived MyGo themes,
// paired colors, and pre-built reusable style bundles for an app window.
type themePalette struct {
	mode                 mygo.ThemeSource
	light, dark          *theme.Resolved
	lightUI, darkUI      *ui.Theme
	codeTheme            *editor.Theme
	codeScrollbar        editor.ScrollbarStyle
	termLight, termDark  *terminal.Theme
	semanticHighlighting bool

	// Paired colors (resolve via s.LightDark when mode==ThemeSystem, concrete otherwise).
	panelBG                 s.Color
	activityBarBG           s.Color
	activityBarFG           s.Color
	activityBarInactiveFG   s.Color
	activityBarActiveBorder s.Color
	activityBadgeBG         s.Color
	activityBadgeFG         s.Color
	titleBarBG               s.Color
	titleBarFG               s.Color
	commandCenterBG          s.Color
	commandCenterHoverBG     s.Color
	commandCenterFG          s.Color
	commandCenterBorder      s.Color
	commandCenterHoverBorder s.Color
	statusBarBG              s.Color
	statusBarFG             s.Color
	statusBarHover          s.Color
	tabBarBG                s.Color
	tabActiveBG             s.Color
	tabActiveFG             s.Color
	tabInactiveBG           s.Color
	tabInactiveFG           s.Color
	tabHoverBG              s.Color
	line                  s.Color
	borderStrong          s.Color
	hover                 s.Color
	actionHover               s.Color
	actionPressed             s.Color
	rowHover                  s.Color
	settingsModifiedIndicator s.Color
	chosen                s.Color
	listSelectionFG       s.Color
	listInactiveSelection s.Color
	bright                s.Color
	disabled              s.Color
	link                  s.Color
	warning               s.Color
	amber                 s.Color
	info                  s.Color
	purple                s.Color
	errorBG               s.Color

	elevatedBG            s.Color
	elevatedBorder        s.Color
	notificationBG        s.Color
	notificationFG        s.Color
	notificationBorder    s.Color
	notificationHeaderBG  s.Color
	notificationHeaderFG  s.Color
	notificationDivider   s.Color
	notificationErrorFG   s.Color
	notificationWarningFG s.Color
	notificationInfoFG    s.Color
	hoverCardBG           s.Color
	hoverCardFooter      s.Color
	hoverCardDivider     s.Color
	tooltipBG            s.Color
	tooltipBorder        s.Color
	inputBG              s.Color
	inputBorder          s.Color
	inputBorderHover     s.Color
	inputPlaceholder     s.Color
	secondaryButtonBG    s.Color
	secondaryButtonHover s.Color

	badgeBG            s.Color
	badgeFG            s.Color
	matchBG            s.Color
	matchFG            s.Color
	searchMatchBG      s.Color
	searchMatchOtherBG s.Color
	searchRemovedBG    s.Color
	searchRemovedFG s.Color
	searchAddedBG   s.Color
	searchAddedFG   s.Color
	codeInlineBG    s.Color
	shadow          s.Color

	lspInlay            s.Color
	blameInlay          s.Color
	lspHighlightReadBG  s.Color
	lspHighlightWriteBG s.Color
	lspPeekHeaderBG     s.Color
	lspPeekLineBG       s.Color
	lspPeekMatchBG      s.Color

	mergeCurrentBG  s.Color
	mergeIncomingBG s.Color
	mergeBaseBG     s.Color
	gitGraph        [6]s.Color

	// Pre-built reusable style bundles (interned once by MyGo).
	tooltipStyle     s.Attr
	pickRow          s.Attr
	crumbStyle       s.Attr
	crumbPanel       s.Attr
	settingsRowHover  s.Attr
	settingsModified  s.Attr
	settingsTOCActive s.Attr
	textHitStyle     s.Attr
	resultRemoved    s.Attr
	resultAdded      s.Attr
	toastPanel        s.Attr
	notifSecondaryBtn s.Attr
	hoverBG           s.Attr
	hoverFocusBG     s.Attr
	toolbarHover     s.Attr
	hoverBright      s.Attr
	searchBtnStyle   s.Attr
	tabBaseStyle     s.Attr
	tabActiveStyle   s.Attr
	titleMenuOpen    s.Attr
	inputStyle       s.Attr
	placeholderStyle s.Attr
	pickInputStyle   s.Attr
	dockHeaderHover  s.Attr
	fgBright         s.Attr
	fgDisabled       s.Attr
	bgChosen         s.Attr
	bgMatch          s.Attr
	chosenBright     s.Attr
	chosenLink       s.Attr
	selectedTermRow  s.Attr
	activityItem     s.Attr
	activityActive   s.Attr
	statusAction     s.Attr
	listActiveSel    s.Attr
	listActiveFocus  s.Attr
	listInactiveSel  s.Attr
}

func pairColor(l, d s.Color) s.Color {
	if !l.IsSet() && !d.IsSet() {
		return s.Color{}
	}
	if l == d {
		return l
	}
	return s.LightDark(l, d)
}

func buildThemePalette(mode mygo.ThemeSource, light, dark *theme.Resolved) *themePalette {
	lightMatch := light.EditorTheme().Match
	if !lightMatch.IsSet() {
		lightMatch = s.RGBA(255, 200, 0, 0.30)
	}
	darkMatch := dark.EditorTheme().Match
	if !darkMatch.IsSet() {
		darkMatch = s.RGBA(255, 210, 60, 0.22)
	}
	lightCurrent := light.EditorTheme().CurrentMatch
	if !lightCurrent.IsSet() {
		lightCurrent = s.RGBA(255, 140, 0, 0.45)
	}
	darkCurrent := dark.EditorTheme().CurrentMatch
	if !darkCurrent.IsSet() {
		darkCurrent = s.RGBA(255, 160, 40, 0.50)
	}
	p := &themePalette{
		mode:                 mode,
		light:                light,
		dark:                 dark,
		lightUI:              light.UITheme(),
		darkUI:               dark.UITheme(),
		codeTheme:            theme.PairEditorTheme(light, dark),
		termLight:            light.TerminalTheme(),
		termDark:             dark.TerminalTheme(),
		semanticHighlighting: light.SemanticHighlighting && dark.SemanticHighlighting,

		panelBG:                 pairColor(light.PanelBG, dark.PanelBG),
		activityBarBG:           pairColor(light.ActivityBarBG, dark.ActivityBarBG),
		activityBarFG:           pairColor(light.ActivityBarFG, dark.ActivityBarFG),
		activityBarInactiveFG:   pairColor(light.ActivityBarInactiveFG, dark.ActivityBarInactiveFG),
		activityBarActiveBorder: pairColor(light.ActivityBarActiveBorder, dark.ActivityBarActiveBorder),
		activityBadgeBG:         pairColor(light.ActivityBarBadgeBG, dark.ActivityBarBadgeBG),
		activityBadgeFG:         pairColor(light.ActivityBarBadgeFG, dark.ActivityBarBadgeFG),
		titleBarBG:               pairColor(light.TitleBarBG, dark.TitleBarBG),
		titleBarFG:               pairColor(light.TitleBarFG, dark.TitleBarFG),
		commandCenterBG:          pairColor(light.CommandCenterBG, dark.CommandCenterBG),
		commandCenterHoverBG:     pairColor(light.CommandCenterHoverBG, dark.CommandCenterHoverBG),
		commandCenterFG:          pairColor(light.CommandCenterFG, dark.CommandCenterFG),
		commandCenterBorder:      pairColor(light.CommandCenterBorder, dark.CommandCenterBorder),
		commandCenterHoverBorder: pairColor(light.CommandCenterHoverBorder, dark.CommandCenterHoverBorder),
		statusBarBG:              pairColor(light.StatusBarBG, dark.StatusBarBG),
		statusBarFG:             pairColor(light.StatusBarFG, dark.StatusBarFG),
		statusBarHover:          pairColor(light.StatusBarHover, dark.StatusBarHover),
		tabBarBG:                pairColor(light.TabBarBG, dark.TabBarBG),
		tabActiveBG:             pairColor(light.TabActiveBG, dark.TabActiveBG),
		tabActiveFG:             pairColor(light.TabActiveFG, dark.TabActiveFG),
		tabInactiveBG:           pairColor(light.TabInactiveBG, dark.TabInactiveBG),
		tabInactiveFG:           pairColor(light.TabInactiveFG, dark.TabInactiveFG),
		tabHoverBG:              pairColor(light.TabHoverBG, dark.TabHoverBG),
		line:                  pairColor(light.Border, dark.Border),
		borderStrong:          pairColor(light.BorderStrong, dark.BorderStrong),
		hover:                 pairColor(light.Hover, dark.Hover),
		actionHover:               pairColor(light.ActionHover, dark.ActionHover),
		actionPressed:             pairColor(light.ActionPressed, dark.ActionPressed),
		rowHover:                  pairColor(light.RowHover, dark.RowHover),
		settingsModifiedIndicator: pairColor(light.SettingsModifiedIndicator, dark.SettingsModifiedIndicator),
		chosen:                pairColor(light.ListSelection, dark.ListSelection),
		listSelectionFG:       pairColor(light.ListSelectionFG, dark.ListSelectionFG),
		listInactiveSelection: pairColor(light.ListInactiveSelection, dark.ListInactiveSelection),
		bright:                pairColor(light.ForegroundBright, dark.ForegroundBright),
		disabled:              pairColor(light.ForegroundDisabled, dark.ForegroundDisabled),
		link:                  pairColor(light.Link, dark.Link),
		warning:               pairColor(light.Warning, dark.Warning),
		amber:                 pairColor(light.WarningAmber, dark.WarningAmber),
		info:                  pairColor(light.Info, dark.Info),
		purple:                pairColor(light.Purple, dark.Purple),
		errorBG:               pairColor(light.ErrorBG, dark.ErrorBG),

		elevatedBG:            pairColor(light.ElevatedBG, dark.ElevatedBG),
		elevatedBorder:        pairColor(light.ElevatedBorder, dark.ElevatedBorder),
		notificationBG:        pairColor(light.NotificationBG, dark.NotificationBG),
		notificationFG:        pairColor(light.NotificationFG, dark.NotificationFG),
		notificationBorder:    pairColor(light.NotificationBorder, dark.NotificationBorder),
		notificationHeaderBG:  pairColor(light.NotificationHeaderBG, dark.NotificationHeaderBG),
		notificationHeaderFG:  pairColor(light.NotificationHeaderFG, dark.NotificationHeaderFG),
		notificationDivider:   pairColor(light.NotificationDivider, dark.NotificationDivider),
		notificationErrorFG:   pairColor(light.NotificationErrorFG, dark.NotificationErrorFG),
		notificationWarningFG: pairColor(light.NotificationWarningFG, dark.NotificationWarningFG),
		notificationInfoFG:    pairColor(light.NotificationInfoFG, dark.NotificationInfoFG),
		hoverCardBG:           pairColor(light.HoverCardBG, dark.HoverCardBG),
		hoverCardFooter:      pairColor(light.HoverCardFooter, dark.HoverCardFooter),
		hoverCardDivider:     pairColor(light.HoverCardDivider, dark.HoverCardDivider),
		tooltipBG:            pairColor(light.TooltipBG, dark.TooltipBG),
		tooltipBorder:        pairColor(light.TooltipBorder, dark.TooltipBorder),
		inputBG:              pairColor(light.InputBG, dark.InputBG),
		inputBorder:          pairColor(light.InputBorder, dark.InputBorder),
		inputBorderHover:     pairColor(light.InputBorderHover, dark.InputBorderHover),
		inputPlaceholder:     pairColor(light.InputPlaceholder, dark.InputPlaceholder),
		secondaryButtonBG:    pairColor(light.SecondaryButtonBG, dark.SecondaryButtonBG),
		secondaryButtonHover: pairColor(light.SecondaryButtonHover, dark.SecondaryButtonHover),

		badgeBG:            pairColor(light.BadgeBG, dark.BadgeBG),
		badgeFG:            pairColor(light.BadgeFG, dark.BadgeFG),
		matchBG:            pairColor(light.MatchBG, dark.MatchBG),
		matchFG:            pairColor(light.MatchFG, dark.MatchFG),
		searchMatchBG:      pairColor(lightCurrent, darkCurrent),
		searchMatchOtherBG: pairColor(lightMatch, darkMatch),
		searchRemovedBG:    pairColor(light.SearchRemovedBG, dark.SearchRemovedBG),
		searchRemovedFG: pairColor(light.SearchRemovedFG, dark.SearchRemovedFG),
		searchAddedBG:   pairColor(light.SearchAddedBG, dark.SearchAddedBG),
		searchAddedFG:   pairColor(light.SearchAddedFG, dark.SearchAddedFG),
		codeInlineBG:    pairColor(light.CodeInlineBG, dark.CodeInlineBG),
		shadow:          pairColor(light.Shadow, dark.Shadow),

		lspInlay:            pairColor(light.LSPInlay, dark.LSPInlay),
		blameInlay:          pairColor(light.GitBlame, dark.GitBlame),
		lspHighlightReadBG:  pairColor(light.LSPHighlightReadBG, dark.LSPHighlightReadBG),
		lspHighlightWriteBG: pairColor(light.LSPHighlightWriteBG, dark.LSPHighlightWriteBG),
		lspPeekHeaderBG:     pairColor(light.LSPPeekHeaderBG, dark.LSPPeekHeaderBG),
		lspPeekLineBG:       pairColor(light.LSPPeekLineBG, dark.LSPPeekLineBG),
		lspPeekMatchBG:      pairColor(light.LSPPeekMatchBG, dark.LSPPeekMatchBG),

		mergeCurrentBG:  pairColor(light.MergeCurrentBG, dark.MergeCurrentBG),
		mergeIncomingBG: pairColor(light.MergeIncomingBG, dark.MergeIncomingBG),
		mergeBaseBG:     pairColor(light.MergeBaseBG, dark.MergeBaseBG),
	}
	for i := range p.gitGraph {
		p.gitGraph[i] = pairColor(light.GitGraph[i], dark.GitGraph[i])
	}
	p.codeScrollbar = editor.ScrollbarStyle{
		TrackWidth: 12,
		ThumbWidth: 11,
		Square:     true,
		Flush:      true,
		Thumb:      pairColor(light.ScrollbarThumb, dark.ScrollbarThumb),
		Hover:      pairColor(light.ScrollbarHover, dark.ScrollbarHover),
		Active:     pairColor(light.ScrollbarActive, dark.ScrollbarActive),
	}
	p.tooltipStyle = s.Of(
		s.Background(p.tooltipBG),
		s.TextColor(ink),
		s.BorderWidth(1),
		s.BorderColor(p.tooltipBorder),
		s.Shadow(s.BoxShadow{Y: 2, Blur: 8, Color: p.shadow}),
	)
	p.pickRow = s.Of(
		s.Direction(s.Horizontal), s.Align(s.Center), s.PaddingX(10), s.Gap(6),
		s.Radius(0), s.TextColor(ink), s.Hover(s.Background(p.hover)),
	)
	p.crumbStyle = s.Of(
		fixedRow, s.Justify(s.Center), s.Height(22), s.MaxWidth(185), s.Gap(4), s.PaddingX(3),
		s.FontSize(12), s.TextColor(muted), s.Hover(s.TextColor(p.bright)),
	)
	p.crumbPanel = s.Of(
		s.Width(300), s.Padding(0), s.Gap(0), s.Radius(6), s.Overflow(s.Clip),
		s.Background(p.elevatedBG), s.BorderColor(p.borderStrong),
	)
	p.settingsRowHover = s.Hover(s.Background(p.rowHover))
	p.settingsModified = s.BorderColor(p.settingsModifiedIndicator)
	p.settingsTOCActive = s.Of(s.Background(p.listInactiveSelection), s.BorderColor(s.Palette.Focus), s.TextColor(p.listSelectionFG), s.FontWeight(s.Semibold), s.Hover())
	p.textHitStyle = s.Of(s.Background(p.matchBG), s.TextColor(p.matchFG), s.Radius(2), s.FontWeight(s.Semibold))
	p.resultRemoved = s.Of(s.Background(p.searchRemovedBG), s.TextColor(p.searchRemovedFG), s.Radius(2), s.Strikethrough(true))
	p.resultAdded = s.Of(s.Background(p.searchAddedBG), s.TextColor(p.searchAddedFG), s.Radius(2), s.MarginLeft(resultChangeGap))
	p.toastPanel = s.Of(
		s.Background(p.notificationBG), s.TextColor(p.notificationFG),
		s.BorderWidth(1), s.BorderColor(p.notificationBorder),
		s.Shadow(
			s.BoxShadow{Y: 4, Blur: 16, Color: p.shadow},
			s.BoxShadow{Y: 1, Blur: 4, Color: s.RGBA(0, 0, 0, 0.12)},
		),
	)
	p.notifSecondaryBtn = s.Of(
		s.Background(p.secondaryButtonBG), s.TextColor(ink),
		s.BorderWidth(1), s.BorderColor(s.Palette.Border),
		s.Hover(s.Background(p.secondaryButtonHover)),
		s.Focused(s.Background(p.secondaryButtonHover)),
		s.Pressed(s.Background(s.Palette.SurfacePressed)),
	)
	p.hoverBG = s.Hover(s.Background(p.hover))
	p.hoverFocusBG = s.Of(s.Hover(s.Background(p.hover)), s.FocusWithin(s.Background(p.hover)))
	p.toolbarHover = s.Of(s.Hover(s.Background(p.actionHover)), s.Pressed(s.Background(p.actionPressed)))
	p.hoverBright = s.Hover(s.TextColor(p.bright))
	p.searchBtnStyle = s.Of(
		s.Background(p.commandCenterBG), s.TextColor(p.commandCenterFG),
		s.BorderWidth(1), s.BorderColor(p.commandCenterBorder),
		s.Hover(s.Background(p.commandCenterHoverBG), s.BorderColor(p.commandCenterHoverBorder), s.TextColor(p.commandCenterFG)),
		s.Pressed(s.Background(p.commandCenterHoverBG), s.BorderColor(p.commandCenterHoverBorder), s.TextColor(p.commandCenterFG)),
	)
	p.tabBaseStyle = s.Of(
		s.TextColor(p.tabInactiveFG), s.BorderWidth(0, 1, 0, 0), s.BorderColor(p.line),
		s.Hover(s.Background(p.tabHoverBG)),
	)
	p.tabActiveStyle = s.Of(s.Background(p.tabActiveBG), s.TextColor(p.tabActiveFG), s.Hover())
	p.titleMenuOpen = s.Of(s.Background(p.actionHover), s.TextColor(p.bright))
	p.inputStyle = s.Of(
		s.Background(p.inputBG), s.BorderWidth(1), s.BorderColor(p.inputBorder),
		s.Hover(s.BorderColor(p.inputBorderHover)),
	)
	p.placeholderStyle = s.PlaceholderColor(p.inputPlaceholder)
	p.pickInputStyle = s.Of(pickInput, p.placeholderStyle)
	p.dockHeaderHover = s.Of(s.BorderWidth(1, 0, 0, 0), s.BorderColor(p.line), s.Hover(s.Background(p.hover)))
	p.fgBright = s.TextColor(p.bright)
	p.fgDisabled = s.TextColor(p.disabled)
	p.bgChosen = s.Background(p.chosen)
	p.bgMatch = s.Background(p.matchBG)
	p.chosenBright = s.Of(s.Background(p.chosen), s.TextColor(p.bright))
	p.chosenLink = s.Of(s.Background(p.chosen), s.TextColor(p.link))
	p.selectedTermRow = s.Of(s.BorderColor(blue), s.Background(p.chosen), s.TextColor(p.bright))
	p.activityItem = s.Of(s.TextColor(p.activityBarInactiveFG), s.Hover(s.TextColor(p.activityBarFG)))
	p.activityActive = s.Of(s.BorderColor(p.activityBarActiveBorder), s.TextColor(p.activityBarFG))
	p.statusAction = s.Of(
		fixedRow, s.Justify(s.Center), s.Height(s.Fill), s.Padding(0, 7, 1, 7), s.Gap(5), s.Radius(0),
		s.TextColor(p.statusBarFG),
		s.Hover(s.Background(p.statusBarHover), s.TextColor(p.statusBarFG)),
		s.Pressed(s.Background(p.statusBarHover), s.TextColor(p.statusBarFG)),
	)
	p.listActiveSel = s.Of(s.Background(p.chosen), s.TextColor(p.listSelectionFG), s.Hover())
	p.listActiveFocus = s.Of(s.Background(p.chosen), s.TextColor(p.listSelectionFG), s.BorderColor(s.Palette.Focus), s.Hover())
	p.listInactiveSel = s.Of(s.Background(p.listInactiveSelection), s.TextColor(ink), s.Hover())
	return p
}

// themeState owns an app window's theme registry and reactive resolved palette.
type themeState struct {
	reg *theme.Registry
	sig *ui.Signal[*themePalette]
}

func newThemeState(reg *theme.Registry, selected string, colorCustom theme.ColorCustomizations, tokenCustom theme.TokenColorCustomizations) *themeState {
	if reg == nil {
		reg, _ = theme.New("")
	}
	p := resolveThemePalette(reg, selected, colorCustom, tokenCustom)
	return &themeState{
		reg: reg,
		sig: ui.NewSignal(p),
	}
}

func resolveThemePalette(reg *theme.Registry, selected string, colorCustom theme.ColorCustomizations, tokenCustom theme.TokenColorCustomizations) *themePalette {
	if reg == nil {
		reg, _ = theme.New("")
	}
	switch selected {
	case "", string(mygo.ThemeSystem):
		l := reg.Resolve(theme.BuiltinLightID, colorCustom, tokenCustom)
		d := reg.Resolve(theme.BuiltinDarkID, colorCustom, tokenCustom)
		return buildThemePalette(mygo.ThemeSystem, l, d)
	case string(mygo.ThemeLight):
		l := reg.Resolve(theme.BuiltinLightID, colorCustom, tokenCustom)
		return buildThemePalette(mygo.ThemeLight, l, l)
	case string(mygo.ThemeDark):
		d := reg.Resolve(theme.BuiltinDarkID, colorCustom, tokenCustom)
		return buildThemePalette(mygo.ThemeDark, d, d)
	default:
		if reg.Lookup(selected) == nil {
			l := reg.Resolve(theme.BuiltinLightID, colorCustom, tokenCustom)
			d := reg.Resolve(theme.BuiltinDarkID, colorCustom, tokenCustom)
			return buildThemePalette(mygo.ThemeSystem, l, d)
		}
		r := reg.Resolve(selected, colorCustom, tokenCustom)
		mode := mygo.ThemeLight
		if r.IsDark {
			mode = mygo.ThemeDark
		}
		return buildThemePalette(mode, r, r)
	}
}

func themeSourceFor(reg *theme.Registry, selected string) mygo.ThemeSource {
	switch selected {
	case "", string(mygo.ThemeSystem):
		return mygo.ThemeSystem
	case string(mygo.ThemeLight):
		return mygo.ThemeLight
	case string(mygo.ThemeDark):
		return mygo.ThemeDark
	default:
		if reg != nil {
			if f := reg.Lookup(selected); f != nil {
				if theme.IsDarkType(f.Type) {
					return mygo.ThemeDark
				}
				return mygo.ThemeLight
			}
		}
		return mygo.ThemeSystem
	}
}

var (
	defaultThemeOnce sync.Once
	defaultPalettes  map[mygo.ThemeSource]*themePalette
)

func defaultPaletteFor(mode mygo.ThemeSource) *themePalette {
	defaultThemeOnce.Do(func() {
		reg, _ := theme.New("")
		defaultPalettes = map[mygo.ThemeSource]*themePalette{
			mygo.ThemeSystem: resolveThemePalette(reg, string(mygo.ThemeSystem), theme.ColorCustomizations{}, theme.TokenColorCustomizations{}),
			mygo.ThemeLight:  resolveThemePalette(reg, string(mygo.ThemeLight), theme.ColorCustomizations{}, theme.TokenColorCustomizations{}),
			mygo.ThemeDark:   resolveThemePalette(reg, string(mygo.ThemeDark), theme.ColorCustomizations{}, theme.TokenColorCustomizations{}),
		}
	})
	if p, ok := defaultPalettes[mode]; ok {
		return p
	}
	return defaultPalettes[mygo.ThemeSystem]
}

func applyPaletteToContext(c *ui.Context, p *themePalette) {
	if c == nil || p == nil {
		return
	}
	switch p.mode {
	case mygo.ThemeLight:
		c.SetTheme(p.lightUI)
	case mygo.ThemeDark:
		c.SetTheme(p.darkUI)
	default:
		c.SetThemes(p.lightUI, p.darkUI)
	}
	c.SetTooltipStyle(p.tooltipStyle)
}

func applyContextTheme(c *ui.Context, mode mygo.ThemeSource) {
	applyPaletteToContext(c, defaultPaletteFor(mode))
}

func (a *app) palette() *themePalette {
	if a != nil && a.theme != nil {
		return a.theme.sig.Peek()
	}
	return defaultPaletteFor(mygo.ThemeSystem)
}

func (a *app) currentPalette() *themePalette {
	if a != nil && a.theme != nil {
		return a.theme.sig.Get()
	}
	return defaultPaletteFor(mygo.ThemeSystem)
}

func (a *app) themeColor(fn func(*themePalette) s.Color) func() s.Color {
	return func() s.Color {
		if a == nil || a.theme == nil {
			return fn(defaultPaletteFor(mygo.ThemeSystem))
		}
		return fn(a.theme.sig.Get())
	}
}

func (a *app) themeStyle(fn func(*themePalette) s.Attr) s.Attr {
	return s.Dynamic(func() s.Attr {
		if a == nil || a.theme == nil {
			return fn(defaultPaletteFor(mygo.ThemeSystem))
		}
		return fn(a.theme.sig.Get())
	})
}

func (a *app) whenTheme(cond func() bool, fn func(*themePalette) s.Attr) s.Attr {
	return s.Dynamic(func() s.Attr {
		if !cond() {
			return s.Attr{}
		}
		if a == nil || a.theme == nil {
			return fn(defaultPaletteFor(mygo.ThemeSystem))
		}
		return fn(a.theme.sig.Get())
	})
}

func (a *app) bg(fn func(*themePalette) s.Color) s.Attr     { return s.Background(a.themeColor(fn)) }
func (a *app) fg(fn func(*themePalette) s.Color) s.Attr     { return s.TextColor(a.themeColor(fn)) }
func (a *app) border(fn func(*themePalette) s.Color) s.Attr { return s.BorderColor(a.themeColor(fn)) }

func (a *app) listRowStyle(selected func() bool) s.Attr {
	return s.Dynamic(func() s.Attr {
		p := a.currentPalette()
		if selected() {
			return p.listActiveSel
		}
		return p.hoverBG
	})
}

func (a *app) listFocusRowStyle(selected func() bool) s.Attr {
	return s.Dynamic(func() s.Attr {
		p := a.currentPalette()
		if selected() {
			return p.listActiveFocus
		}
		return p.hoverBG
	})
}

func (a *app) treeRowStyle(selected func() bool) s.Attr {
	return s.Dynamic(func() s.Attr {
		p := a.currentPalette()
		if selected() {
			return p.listInactiveSel
		}
		return p.hoverBG
	})
}

func tpPanelBG(p *themePalette) s.Color          { return p.panelBG }
func tpActivityBarBG(p *themePalette) s.Color    { return p.activityBarBG }
func tpActivityBadgeBG(p *themePalette) s.Color  { return p.activityBadgeBG }
func tpActivityBadgeFG(p *themePalette) s.Color  { return p.activityBadgeFG }
func tpTitleBarBG(p *themePalette) s.Color       { return p.titleBarBG }
func tpTitleBarFG(p *themePalette) s.Color       { return p.titleBarFG }
func tpStatusBarBG(p *themePalette) s.Color      { return p.statusBarBG }
func tpStatusBarFG(p *themePalette) s.Color      { return p.statusBarFG }
func tpTabBarBG(p *themePalette) s.Color         { return p.tabBarBG }
func tpTabInactiveBG(p *themePalette) s.Color    { return p.tabInactiveBG }
func tpLine(p *themePalette) s.Color             { return p.line }
func tpHover(p *themePalette) s.Color            { return p.hover }
func tpBright(p *themePalette) s.Color           { return p.bright }
func tpDisabled(p *themePalette) s.Color         { return p.disabled }
func tpLink(p *themePalette) s.Color             { return p.link }
func tpAmber(p *themePalette) s.Color            { return p.amber }
func tpInfo(p *themePalette) s.Color             { return p.info }
func tpPurple(p *themePalette) s.Color           { return p.purple }
func tpErrorBG(p *themePalette) s.Color          { return p.errorBG }
func tpElevatedBG(p *themePalette) s.Color            { return p.elevatedBG }
func tpElevatedBorder(p *themePalette) s.Color        { return p.elevatedBorder }
func tpNotificationBG(p *themePalette) s.Color        { return p.notificationBG }
func tpNotificationFG(p *themePalette) s.Color        { return p.notificationFG }
func tpNotificationBorder(p *themePalette) s.Color    { return p.notificationBorder }
func tpNotificationHeaderBG(p *themePalette) s.Color  { return p.notificationHeaderBG }
func tpNotificationHeaderFG(p *themePalette) s.Color  { return p.notificationHeaderFG }
func tpNotificationDivider(p *themePalette) s.Color   { return p.notificationDivider }
func tpNotificationErrorFG(p *themePalette) s.Color   { return p.notificationErrorFG }
func tpNotificationWarningFG(p *themePalette) s.Color { return p.notificationWarningFG }
func tpNotificationInfoFG(p *themePalette) s.Color    { return p.notificationInfoFG }
func tpSecondaryButtonBG(p *themePalette) s.Color     { return p.secondaryButtonBG }
func tpSecondaryButtonHover(p *themePalette) s.Color  { return p.secondaryButtonHover }
func tpHoverCardBG(p *themePalette) s.Color      { return p.hoverCardBG }
func tpHoverCardFooter(p *themePalette) s.Color  { return p.hoverCardFooter }
func tpHoverCardDivider(p *themePalette) s.Color { return p.hoverCardDivider }
func tpBadgeBG(p *themePalette) s.Color          { return p.badgeBG }
func tpBadgeFG(p *themePalette) s.Color          { return p.badgeFG }
func tpLSPPeekHeaderBG(p *themePalette) s.Color  { return p.lspPeekHeaderBG }
func tpInputPlaceholder(p *themePalette) s.Color { return p.inputPlaceholder }

func tpHoverBG(p *themePalette) s.Attr          { return p.hoverBG }
func tpHoverFocusBG(p *themePalette) s.Attr     { return p.hoverFocusBG }
func tpToolbarHover(p *themePalette) s.Attr     { return p.toolbarHover }
func tpHoverBright(p *themePalette) s.Attr      { return p.hoverBright }
func tpSearchBtn(p *themePalette) s.Attr        { return p.searchBtnStyle }
func tpTabBase(p *themePalette) s.Attr          { return p.tabBaseStyle }
func tpTabActive(p *themePalette) s.Attr        { return p.tabActiveStyle }
func tpCrumbStyle(p *themePalette) s.Attr       { return p.crumbStyle }
func tpCrumbPanel(p *themePalette) s.Attr       { return p.crumbPanel }
func tpPickRow(p *themePalette) s.Attr          { return p.pickRow }
func tpSettingsRowHover(p *themePalette) s.Attr  { return p.settingsRowHover }
func tpSettingsModified(p *themePalette) s.Attr  { return p.settingsModified }
func tpSettingsTOCActive(p *themePalette) s.Attr { return p.settingsTOCActive }
func tpToastPanel(p *themePalette) s.Attr        { return p.toastPanel }
func tpNotifSecondaryBtn(p *themePalette) s.Attr { return p.notifSecondaryBtn }
func tpTitleMenuOpen(p *themePalette) s.Attr    { return p.titleMenuOpen }
func tpInputStyle(p *themePalette) s.Attr       { return p.inputStyle }
func tpPlaceholder(p *themePalette) s.Attr      { return p.placeholderStyle }
func tpPickInput(p *themePalette) s.Attr        { return p.pickInputStyle }
func tpDockHeaderHover(p *themePalette) s.Attr  { return p.dockHeaderHover }
func tpFGBright(p *themePalette) s.Attr         { return p.fgBright }
func tpFGDisabled(p *themePalette) s.Attr       { return p.fgDisabled }
func tpBGChosen(p *themePalette) s.Attr         { return p.bgChosen }
func tpBGMatch(p *themePalette) s.Attr          { return p.bgMatch }
func tpChosenBright(p *themePalette) s.Attr     { return p.chosenBright }
func tpChosenLink(p *themePalette) s.Attr       { return p.chosenLink }
func tpSelectedTermRow(p *themePalette) s.Attr  { return p.selectedTermRow }
func tpActivityItem(p *themePalette) s.Attr     { return p.activityItem }
func tpActivityActive(p *themePalette) s.Attr   { return p.activityActive }
func tpStatusAction(p *themePalette) s.Attr     { return p.statusAction }
func tpListActiveSel(p *themePalette) s.Attr    { return p.listActiveSel }

func (a *app) codeTheme() *editor.Theme {
	return a.palette().codeTheme
}

func (a *app) codeScrollbar() editor.ScrollbarStyle {
	return a.palette().codeScrollbar
}

func (a *app) themeSource() mygo.ThemeSource {
	return a.palette().mode
}

func mergeColorCustomizations(layers [2]string) theme.ColorCustomizations {
	var out theme.ColorCustomizations
	for _, raw := range layers {
		if raw == "" {
			continue
		}
		cc, err := theme.ParseColorCustomizations(raw)
		if err != nil {
			log.Printf("colorCustomizations: %v", err)
			continue
		}
		if len(cc.Global) > 0 {
			if out.Global == nil {
				out.Global = make(map[string]string, len(cc.Global))
			}
			maps.Copy(out.Global, cc.Global)
		}
		if len(cc.Scoped) > 0 {
			if out.Scoped == nil {
				out.Scoped = make(map[string]map[string]string, len(cc.Scoped))
			}
			for scope, m := range cc.Scoped {
				if out.Scoped[scope] == nil {
					out.Scoped[scope] = make(map[string]string, len(m))
				}
				maps.Copy(out.Scoped[scope], m)
			}
		}
	}
	return out
}

func mergeTokenCustomizations(layers [2]string) theme.TokenColorCustomizations {
	var out theme.TokenColorCustomizations
	mergeSet := func(dst *theme.TokenCustomizationSet, src theme.TokenCustomizationSet) {
		if len(src.Rules) > 0 {
			dst.Rules = append(dst.Rules, src.Rules...)
		}
		if len(src.Map) > 0 {
			if dst.Map == nil {
				dst.Map = make(map[string]theme.TokenStyleSpec, len(src.Map))
			}
			maps.Copy(dst.Map, src.Map)
		}
	}
	for _, raw := range layers {
		if raw == "" {
			continue
		}
		tc, err := theme.ParseTokenColorCustomizations(raw)
		if err != nil {
			log.Printf("tokenColorCustomizations: %v", err)
			continue
		}
		mergeSet(&out.Global, tc.Global)
		if len(tc.Scoped) > 0 {
			if out.Scoped == nil {
				out.Scoped = make(map[string]theme.TokenCustomizationSet, len(tc.Scoped))
			}
			for scope, set := range tc.Scoped {
				cur := out.Scoped[scope]
				mergeSet(&cur, set)
				out.Scoped[scope] = cur
			}
		}
	}
	return out
}

func (a *app) effectiveThemeCustomizations() (theme.ColorCustomizations, theme.TokenColorCustomizations) {
	if a == nil || a.prefs == nil {
		return theme.ColorCustomizations{}, theme.TokenColorCustomizations{}
	}
	var colorLayers, tokenLayers [2]string
	for i := userScope; i <= workspaceScope; i++ {
		if a.prefs.layers[i] == nil {
			continue
		}
		vals := a.prefs.layers[i].Peek()
		colorLayers[i] = vals[settings.ColorCustomizations]
		tokenLayers[i] = vals[settings.TokenColorCustomizations]
	}
	return mergeColorCustomizations(colorLayers), mergeTokenCustomizations(tokenLayers)
}

func (a *app) resolveCurrentTheme() *themePalette {
	cc, tc := a.effectiveThemeCustomizations()
	var reg *theme.Registry
	if a.theme != nil {
		reg = a.theme.reg
	}
	return resolveThemePalette(reg, a.pref(colorTheme), cc, tc)
}

func (a *app) applyTheme() {
	a.applyResolvedTheme(a.resolveCurrentTheme())
}

func (a *app) previewTheme(selected string) {
	if a == nil {
		return
	}
	cc, tc := a.effectiveThemeCustomizations()
	var reg *theme.Registry
	if a.theme != nil {
		reg = a.theme.reg
	}
	a.applyResolvedTheme(resolveThemePalette(reg, selected, cc, tc))
}

func (a *app) applyResolvedTheme(next *themePalette) {
	if next == nil {
		return
	}
	if a.theme != nil {
		a.theme.sig.Set(next)
	}
	// Match the app's native dialogs and frame to the content. The initial
	// source is set before App.Run, before the native window exists.
	if a.manager != nil {
		a.manager.syncTheme(a)
	} else if a.win != nil {
		if mygo.Theme.Source() != next.mode {
			mygo.Theme.SetSource(next.mode)
		}
		a.syncAuxThemes(next.mode)
	}
	applyPaletteToContext(ui.Current(), next)
	a.refreshThemedViews(next)
}

func (a *app) refreshThemedViews(p *themePalette) {
	if a == nil || p == nil {
		return
	}
	for d := range a.tabs.views {
		if d.edit != nil {
			d.edit.Theme = p.codeTheme
			d.edit.Scrollbar = p.codeScrollbar
			if !p.semanticHighlighting && len(d.edit.SemanticTokens) > 0 {
				d.edit.SemanticTokens = nil
			}
			if len(d.blameInlays) > 0 {
				for i := range d.blameInlays {
					d.blameInlays[i].Color = p.blameInlay
				}
				d.syncEditorInlays()
			}
			if len(d.lspInlays) > 0 {
				for i := range d.lspInlays {
					d.lspInlays[i].Color = p.lspInlay
				}
				d.syncEditorInlays()
			}
			d.edit.Refresh()
			if p.semanticHighlighting && a.lsp != nil && a.currentViewOf(d) != nil {
				a.requestLSPSemanticTokens(d)
			}
			if len(d.lspHighlights) > 0 && a.lsp != nil && a.currentViewOf(d) != nil {
				a.requestLSPDocumentHighlights(d)
			}
		}
		if d.gitEdit != nil {
			if d.gitEdit.conflicts != nil {
				if scan := d.gitEdit.conflicts.Peek(); scan != nil {
					d.gitEdit.decorateConflicts(scan)
				}
			}
			if d.gitEdit.preview != nil {
				if gp := d.gitEdit.preview.Peek(); gp != nil && gp.diff != nil {
					gp.diff.Theme = p.codeTheme
					gp.diff.Refresh()
				}
			}
		}
		if d.diff != nil {
			d.diff.Theme = p.codeTheme
			d.diff.Refresh()
		}
		if d.lspPeek != nil && d.lspPeek.preview != nil {
			st := d.lspPeek.preview
			st.Theme = p.codeTheme
			st.Scrollbar = p.codeScrollbar
			for i := range st.LineBackgrounds {
				st.LineBackgrounds[i].Color = p.lspPeekLineBG
			}
			for i := range st.TextBackgrounds {
				st.TextBackgrounds[i].Color = p.lspPeekMatchBG
			}
			st.Refresh()
		}
		if d.merge != nil {
			if m := d.merge.Peek(); m != nil {
				recolor := func(st *editor.State, bg s.Color) {
					if st == nil {
						return
					}
					st.Theme = p.codeTheme
					st.Scrollbar = p.codeScrollbar
					for i := range st.LineBackgrounds {
						st.LineBackgrounds[i].Color = bg
					}
					st.Refresh()
				}
				recolor(m.incoming, p.mergeIncomingBG)
				recolor(m.current, p.mergeCurrentBG)
				recolor(m.base, p.hover)
			}
		}
	}
	if a.searchOptions.preview != nil {
		if sp := a.searchOptions.preview.Peek(); sp != nil && sp.diff != nil {
			if diff := sp.diff.Peek(); diff != nil {
				diff.Theme = p.codeTheme
				diff.Refresh()
			}
		}
	}
	if a.disk.conflict != nil {
		if dc := a.disk.conflict.Peek(); dc != nil && dc.diff != nil {
			dc.diff.Theme = p.codeTheme
			dc.diff.Refresh()
		}
	}
	if a.localHistory != nil {
		if hc := a.localHistory.Peek(); hc != nil && hc.diff != nil {
			if diff := hc.diff.Peek(); diff != nil {
				diff.Theme = p.codeTheme
				diff.Refresh()
			}
		}
	}
	if a.terminals.groups != nil {
		for _, g := range a.terminals.groups.Peek() {
			for _, pane := range g.panes {
				if tt, ok := pane.terminalSession.(themedTerminal); ok {
					tt.setTheme(p.termLight, p.termDark)
				}
			}
		}
	}
}

func themeOptions(reg *theme.Registry) []string {
	out := []string{"light", "dark", "system"}
	if reg == nil {
		return out
	}
	// Surface user-installed custom themes right below the 3 primary choices.
	for _, meta := range reg.Custom() {
		out = append(out, meta.ID)
	}
	for _, meta := range reg.All() {
		if !meta.Builtin || meta.ID == "light" || meta.ID == "dark" {
			continue
		}
		out = append(out, meta.ID)
	}
	return out
}

func (a *app) openThemePicker() {
	var reg *theme.Registry
	if a.theme != nil {
		reg = a.theme.reg
	}
	current := a.pref(colorTheme)
	if current == "" {
		current = "system"
	}
	if current != "system" && reg != nil {
		if f := reg.Lookup(current); f != nil {
			current = f.ID
		}
	}

	var items []pickItem
	hintFor := func(id string) string {
		if id == current {
			return loc.ThemeCurrent()
		}
		return ""
	}
	items = append(items, pickItem{
		ID:       "system",
		Title:    loc.FollowSystem(),
		Detail:   "System",
		Keywords: "system auto follow 跟随系统 自动",
		Group:    loc.FollowSystem(),
		Hint:     hintFor("system"),
	})

	if reg != nil {
		var lights, darks, hcs, customs []theme.Meta
		for _, m := range reg.All() {
			if !m.Builtin {
				customs = append(customs, m)
				continue
			}
			switch m.Type {
			case theme.TypeLight:
				lights = append(lights, m)
			case theme.TypeHCLight, theme.TypeHCDark:
				hcs = append(hcs, m)
			default:
				darks = append(darks, m)
			}
		}
		addGroup := func(list []theme.Meta, group string) {
			for _, m := range list {
				detail := ""
				kw := m.ID + " " + m.Type
				switch m.ID {
				case theme.BuiltinLightID:
					detail = loc.ThemeDefaultLight()
					kw += " light 浅色 默认"
				case theme.BuiltinDarkID:
					detail = loc.ThemeDefaultDark()
					kw += " dark 深色 默认"
				}
				items = append(items, pickItem{
					ID:       m.ID,
					Title:    m.Name,
					Detail:   detail,
					Keywords: kw,
					Group:    group,
					Hint:     hintFor(m.ID),
				})
			}
		}
		addGroup(lights, loc.ThemeGroupLight())
		addGroup(darks, loc.ThemeGroupDark())
		addGroup(hcs, loc.ThemeGroupHighContrast())
		addGroup(customs, loc.ThemeGroupCustom())
	}

	a.showPicker(&statusPicker{
		title:     loc.ThemePickerTitle(),
		items:     items,
		initial:   current,
		onPreview: a.previewTheme,
		onCancel:  a.applyTheme,
		choose: func(id string) {
			scope := userScope
			if a.prefs != nil && a.prefs.layers[workspaceScope] != nil {
				if _, ok := a.prefs.layers[workspaceScope].Peek()[colorTheme]; ok {
					scope = workspaceScope
				}
			}
			a.changePreference(scope, colorTheme, id)
			a.applyTheme()
		},
	})
}

func icon(id uiIcon, size float32) ui.Element {
	return ui.Icon(id.svg()).Style(s.Width(size), s.Height(size), s.NoShrink(true))
}

func iconButton(id uiIcon, label string, click func()) ui.Element {
	return ui.ButtonBase().Label(label).Tooltip(label).Style(tool).KeepFocus().OnClick(click).Children(func() { icon(id, 16) })
}
