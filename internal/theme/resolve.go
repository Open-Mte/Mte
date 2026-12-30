package theme

import (
	"github.com/egoist/mygo/plugins/terminal"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
)

// Resolved holds the complete, derived color palette for a single theme.
// Every slot is a concrete (non-LightDark) s.Color ready to paint or combine.
type Resolved struct {
	ID                   string
	Name                 string
	Type                 string
	IsDark               bool
	SemanticHighlighting bool

	rawColors map[string]s.Color

	// Core workbench & surfaces
	Background              s.Color
	PanelBG                 s.Color
	ActivityBarBG           s.Color
	ActivityBarFG           s.Color
	ActivityBarInactiveFG   s.Color
	ActivityBarActiveBorder s.Color
	ActivityBarBadgeBG      s.Color
	ActivityBarBadgeFG      s.Color
	TitleBarBG              s.Color
	TitleBarFG              s.Color
	CommandCenterBG         s.Color
	CommandCenterHoverBG    s.Color
	CommandCenterFG         s.Color
	CommandCenterBorder     s.Color
	CommandCenterHoverBorder s.Color
	StatusBarBG             s.Color
	StatusBarFG             s.Color
	StatusBarHover          s.Color
	TabBarBG                s.Color
	TabActiveBG             s.Color
	TabActiveFG             s.Color
	TabInactiveBG           s.Color
	TabInactiveFG           s.Color
	TabHoverBG              s.Color
	ElevatedBG              s.Color
	ElevatedBorder          s.Color
	NotificationBG          s.Color
	NotificationFG          s.Color
	NotificationBorder      s.Color
	NotificationHeaderBG    s.Color
	NotificationHeaderFG    s.Color
	NotificationDivider     s.Color
	NotificationErrorFG     s.Color
	NotificationWarningFG   s.Color
	NotificationInfoFG      s.Color
	HoverCardBG             s.Color
	HoverCardFooter      s.Color
	HoverCardDivider     s.Color
	TooltipBG            s.Color
	TooltipBorder        s.Color
	Surface              s.Color
	SurfaceHover         s.Color
	SurfacePressed       s.Color
	SecondaryButtonBG    s.Color
	SecondaryButtonHover s.Color
	InputBG              s.Color
	InputBorder          s.Color
	InputBorderHover     s.Color
	InputPlaceholder     s.Color

	// Borders & interactive states
	Border                s.Color
	BorderStrong          s.Color
	Hover                 s.Color
	ActionHover               s.Color
	ActionPressed             s.Color
	RowHover                  s.Color
	SettingsModifiedIndicator s.Color
	Selection             s.Color
	InactiveSelection     s.Color
	UISelection           s.Color
	ListSelection         s.Color
	ListSelectionFG       s.Color
	ListInactiveSelection s.Color
	Focus                 s.Color

	// Text
	Foreground         s.Color
	ForegroundBright   s.Color
	ForegroundMuted    s.Color
	ForegroundDisabled s.Color
	Link               s.Color

	// Accent & status
	Accent           s.Color
	AccentHover      s.Color
	AccentPressed    s.Color
	AccentForeground s.Color
	Info             s.Color
	Success          s.Color
	Warning          s.Color
	WarningAmber     s.Color
	Error            s.Color
	ErrorBG          s.Color
	Purple           s.Color

	// Badges, search, scrollbars, shadows
	BadgeBG         s.Color
	BadgeFG         s.Color
	MatchBG         s.Color
	MatchFG         s.Color
	SearchRemovedBG s.Color
	SearchRemovedFG s.Color
	SearchAddedBG   s.Color
	SearchAddedFG   s.Color
	CodeInlineBG    s.Color
	Shadow          s.Color
	ScrollbarThumb  s.Color
	ScrollbarHover  s.Color
	ScrollbarActive s.Color

	// Editor chrome
	EditorBG          s.Color
	EditorFG          s.Color
	LineNumber        s.Color
	ActiveLineNumber  s.Color
	ActiveLine        s.Color
	Cursor            s.Color
	IndentGuide       s.Color
	ActiveIndentGuide s.Color
	FindMatch         s.Color
	FindMatchOther    s.Color
	Brackets          [4]s.Color
	DiagError         s.Color
	DiagWarning       s.Color
	DiagInfo          s.Color
	DiagHint          s.Color

	// Git / Diff / Merge
	GitAdded        s.Color
	GitModified     s.Color
	GitDeleted      s.Color
	GitIgnored      s.Color
	GitBlame        s.Color
	MergeCurrentBG  s.Color
	MergeIncomingBG s.Color
	MergeBaseBG     s.Color
	GitGraph        [6]s.Color

	// LSP decorations & Peek
	LSPInlay            s.Color
	LSPHighlightReadBG  s.Color
	LSPHighlightWriteBG s.Color
	LSPPeekHeaderBG     s.Color
	LSPPeekLineBG       s.Color
	LSPPeekMatchBG      s.Color

	// Syntax token styles (indexed by editor.TokenKind)
	editorBase editor.Theme

	// Terminal
	TermBG        s.Color
	TermFG        s.Color
	TermCursor    s.Color
	TermSelection s.Color
	TermANSI      [16]s.Color
}

// Color returns an explicitly defined color key from the resolved theme.
func (r *Resolved) Color(key string) (s.Color, bool) {
	c, ok := r.rawColors[key]
	return c, ok
}

// UITheme builds a MyGo *ui.Theme matching this resolved theme.
func (r *Resolved) UITheme() *ui.Theme {
	var t *ui.Theme
	if r.IsDark {
		t = ui.DarkTheme()
	} else {
		t = ui.LightTheme()
	}
	t = t.WithAccent(r.Accent)
	t.Dark = r.IsDark
	t.Background = r.Background
	t.Text = r.Foreground
	t.TextMuted = r.ForegroundMuted
	t.Surface = r.Surface
	t.SurfaceHover = r.SurfaceHover
	t.SurfacePressed = r.SurfacePressed
	t.Border = r.BorderStrong
	t.Accent = r.Accent
	t.AccentHover = r.AccentHover
	t.AccentPressed = r.AccentPressed
	t.AccentText = r.AccentForeground
	t.Danger = r.Error
	t.Warning = r.Warning
	t.Success = r.Success
	t.Inverse = r.TooltipBG
	t.InverseText = r.Foreground
	t.Selection = r.UISelection
	t.Focus = r.Focus
	t.Scrollbar = r.ScrollbarThumb
	t.FontSize, t.Radius, t.FocusRingWidth, t.FocusRingOffset = 13, 4, 1, -1
	return t
}

// EditorTheme returns an *editor.Theme with concrete colors from this theme.
func (r *Resolved) EditorTheme() *editor.Theme {
	cp := r.editorBase
	return &cp
}

// ScrollbarStyle returns the editor scrollbar style for this theme.
func (r *Resolved) ScrollbarStyle() editor.ScrollbarStyle {
	return editor.ScrollbarStyle{
		TrackWidth: 12,
		ThumbWidth: 11,
		Square:     true,
		Flush:      true,
		Thumb:      r.ScrollbarThumb,
		Hover:      r.ScrollbarHover,
		Active:     r.ScrollbarActive,
	}
}

// TerminalTheme returns a *terminal.Theme derived from this theme.
func (r *Resolved) TerminalTheme() *terminal.Theme {
	var t *terminal.Theme
	if r.IsDark {
		t = terminal.DarkTheme()
	} else {
		t = terminal.LightTheme()
	}
	t.Background = r.TermBG
	t.Foreground = r.TermFG
	t.Selection = r.TermSelection
	if r.TermCursor.IsSet() {
		t.Cursor = r.TermCursor
	}
	for i := range r.TermANSI {
		if r.TermANSI[i].IsSet() {
			t.Palette[i] = r.TermANSI[i]
		}
	}
	return t
}

// PairEditorTheme builds a dynamic *editor.Theme whose colors switch between
// light and dark at paint time via s.LightDark. When light == dark (a single
// fixed theme), both sides carry that theme's exact colors.
func PairEditorTheme(light, dark *Resolved) *editor.Theme {
	pair := func(l, d s.Color) s.Color {
		if !l.IsSet() && !d.IsSet() {
			return s.Color{}
		}
		if l == d {
			return l
		}
		return s.LightDark(l, d)
	}
	lt, dt := &light.editorBase, &dark.editorBase
	out := &editor.Theme{
		Background:        pair(lt.Background, dt.Background),
		Text:              pair(lt.Text, dt.Text),
		LineNumber:        pair(lt.LineNumber, dt.LineNumber),
		ActiveLineNumber:  pair(lt.ActiveLineNumber, dt.ActiveLineNumber),
		ActiveLine:        pair(lt.ActiveLine, dt.ActiveLine),
		ActiveLineGutter:  pair(lt.ActiveLineGutter, dt.ActiveLineGutter),
		Selection:         pair(lt.Selection, dt.Selection),
		InactiveSelection: pair(lt.InactiveSelection, dt.InactiveSelection),
		Cursor:            pair(lt.Cursor, dt.Cursor),
		StickyBorder:      pair(lt.StickyBorder, dt.StickyBorder),
		MatchingBracket:   pair(lt.MatchingBracket, dt.MatchingBracket),
		Match:             pair(lt.Match, dt.Match),
		CurrentMatch:      pair(lt.CurrentMatch, dt.CurrentMatch),
		Occurrence:        pair(lt.Occurrence, dt.Occurrence),
		IndentGuide:       pair(lt.IndentGuide, dt.IndentGuide),
		ActiveIndentGuide: pair(lt.ActiveIndentGuide, dt.ActiveIndentGuide),
		WrapGuide:         pair(lt.WrapGuide, dt.WrapGuide),
		Whitespace:        pair(lt.Whitespace, dt.Whitespace),
		Error:             pair(lt.Error, dt.Error),
		Warning:           pair(lt.Warning, dt.Warning),
		Info:              pair(lt.Info, dt.Info),
		Hint:              pair(lt.Hint, dt.Hint),
		Added:             pair(lt.Added, dt.Added),
		Deleted:           pair(lt.Deleted, dt.Deleted),
		Modified:          pair(lt.Modified, dt.Modified),
	}
	for i := range out.Brackets {
		out.Brackets[i] = pair(lt.Brackets[i], dt.Brackets[i])
	}
	for i := range out.Tokens {
		lTok, dTok := lt.Tokens[i], dt.Tokens[i]
		out.Tokens[i] = editor.TokenStyle{
			Color:         pair(lTok.Color, dTok.Color),
			Italic:        lTok.Italic || dTok.Italic,
			Bold:          lTok.Bold || dTok.Bold,
			Underline:     lTok.Underline || dTok.Underline,
			Strikethrough: lTok.Strikethrough || dTok.Strikethrough,
		}
	}
	return out
}

// resolveFromMerged derives a complete *Resolved palette from a merged color map,
// merged token styles, and theme metadata, aligned with VS Code's 4-mode Color
// Registry defaults ({dark, light, hcDark, hcLight}) and derivation rules.
func resolveFromMerged(id, name, typ string, semanticHighlighting bool, raw map[string]s.Color, tokens []editor.TokenStyle) *Resolved {
	dark := IsDarkType(typ)
	isHC := typ == TypeHCDark || typ == TypeHCLight
	r := &Resolved{
		ID:                   id,
		Name:                 name,
		Type:                 typ,
		IsDark:               dark,
		SemanticHighlighting: semanticHighlighting,
		rawColors:            raw,
	}

	pick := func(fallback s.Color, keys ...string) s.Color {
		for _, k := range keys {
			if c, ok := raw[k]; ok && c.IsSet() {
				return c
			}
		}
		return fallback
	}
	hasAny := func(keys ...string) (s.Color, bool) {
		for _, k := range keys {
			if c, ok := raw[k]; ok && c.IsSet() {
				return c, true
			}
		}
		return s.Color{}, false
	}
	// vsc selects a VS Code Color Registry 4-mode default by theme type.
	vsc := func(darkHex, lightHex, hcDarkHex, hcLightHex string) s.Color {
		switch typ {
		case TypeLight:
			return mustHex(lightHex)
		case TypeHCDark:
			return mustHex(hcDarkHex)
		case TypeHCLight:
			return mustHex(hcLightHex)
		default:
			return mustHex(darkHex)
		}
	}

	contrastBorder := pick(s.Color{}, "contrastBorder")
	if !contrastBorder.IsSet() && isHC {
		contrastBorder = vsc("#6fc3df", "#0f4a85", "#6fc3df", "#0f4a85")
	}

	// 1. Root anchors (VS Code colorRegistry.ts)
	r.Background = pick(vsc("#1e1e1e", "#ffffff", "#000000", "#ffffff"), "editor.background")
	r.EditorBG = r.Background
	isStdBG := isHC ||
		(dark && (r.Background == mustHex("#1e1e1e") || r.Background == mustHex("#1f1f1f"))) ||
		(!dark && r.Background == mustHex("#ffffff"))

	tokenTextFG := s.Color{}
	if len(tokens) > int(editor.TokenText) {
		tokenTextFG = tokens[editor.TokenText].Color
	}
	editorFGFallback := vsc("#bbbbbb", "#333333", "#ffffff", "#292929")
	if tokenTextFG.IsSet() {
		editorFGFallback = tokenTextFG
	}
	r.EditorFG = pick(pick(editorFGFallback, "foreground"), "editor.foreground")
	// VS Code keeps workbench "foreground" independent of "editor.foreground"
	// (e.g. Abyss has blue #6688cc editor text while UI text stays #cccccc).
	r.Foreground = pick(vsc("#cccccc", "#616161", "#ffffff", "#292929"), "foreground")
	r.ForegroundBright = pick(shift(r.Foreground, dark, 0.25), "tab.activeForeground", "list.activeSelectionForeground", "editorLineNumber.activeForeground")
	descFallback := r.Foreground.Alpha(0.70)
	if typ == TypeLight {
		descFallback = mustHex("#717171")
	}
	r.ForegroundMuted = pick(descFallback, "descriptionForeground")
	disabledFallback := r.Foreground.Alpha(0.50)
	if isHC {
		disabledFallback = vsc("#a5a5a5", "#7f7f7f", "#a5a5a5", "#7f7f7f")
	}
	r.ForegroundDisabled = pick(disabledFallback, "disabledForeground", "gitDecoration.ignoredResourceForeground")

	// 2. Accent, Focus, Link, Semantic Status
	r.Accent = pick(vsc("#0e639c", "#007acc", "#000000", "#0f4a85"), "button.background", "focusBorder")
	r.Focus = pick(vsc("#007fd4", "#0090f1", "#f38518", "#006bbd"), "focusBorder")
	switch {
	case isHC:
		r.AccentHover = pick(r.Accent, "button.hoverBackground")
		r.AccentPressed = r.Accent
	case dark:
		r.AccentHover = pick(hslLighten(r.Accent, 0.20), "button.hoverBackground")
		r.AccentPressed = hslDarken(r.Accent, 0.15)
	default:
		r.AccentHover = pick(hslDarken(r.Accent, 0.20), "button.hoverBackground")
		r.AccentPressed = hslDarken(r.Accent, 0.25)
	}
	r.AccentForeground = pick(mustHex("#ffffff"), "button.foreground")
	r.Link = pick(vsc("#3794ff", "#006ab1", "#21a6ff", "#0f4a85"), "textLink.foreground")

	r.Info = pick(vsc("#59a4f9", "#0063d3", "#59a4f9", "#0063d3"), "editorInfo.foreground")
	r.Success = pick(vsc("#73c991", "#007100", "#73c991", "#007100"), "gitDecoration.untrackedResourceForeground", "gitDecoration.addedResourceForeground")
	r.Warning = pick(vsc("#cca700", "#bf8803", "#ffd370", "#895503"), "editorWarning.foreground")
	r.WarningAmber = pick(vsc("#e2c08d", "#895503", "#e2c08d", "#895503"), "gitDecoration.modifiedResourceForeground")
	r.Error = pick(vsc("#f14c4c", "#e51400", "#f48771", "#b5200d"), "editorError.foreground", "errorForeground")
	r.NotificationInfoFG = pick(r.Info, "notificationsInfoIcon.foreground")
	r.NotificationWarningFG = pick(r.Warning, "notificationsWarningIcon.foreground")
	r.NotificationErrorFG = pick(r.Error, "notificationsErrorIcon.foreground")
	r.ErrorBG = tint(r.Background, r.Error, 0.18)
	if dark {
		r.Purple = pick(mustHex("#c586c0"), "terminal.ansiMagenta")
	} else {
		r.Purple = pick(mustHex("#7b36a8"), "terminal.ansiMagenta")
	}

	// 3. Container & Panel hierarchy (VS Code theme.ts defaults for standard/HC
	// backgrounds; HSL-harmonized surfaces for minimal tinted custom themes).
	panelFallback := hslDarken(r.Background, 0.03)
	if dark {
		panelFallback = hslDarken(r.Background, 0.22)
	}
	if isStdBG {
		panelFallback = vsc("#252526", "#f3f3f3", "#000000", "#ffffff")
	}
	r.PanelBG = pick(panelFallback, "sideBar.background", "panel.background")

	actBarFallback := r.PanelBG
	if isStdBG {
		actBarFallback = vsc("#333333", "#2c2c2c", "#000000", "#ffffff")
	}
	r.ActivityBarBG = pick(actBarFallback, "activityBar.background")
	actBarFGFallback := vsc("#ffffff", "#ffffff", "#ffffff", "#292929")
	if !isHC && relativeLuminance(r.ActivityBarBG) >= 0.36 {
		actBarFGFallback = r.ForegroundBright
	}
	r.ActivityBarFG = pick(actBarFGFallback, "activityBar.foreground")
	actBarInactiveFallback := r.ActivityBarFG.Alpha(0.40)
	if isHC {
		actBarInactiveFallback = r.ActivityBarFG
	}
	r.ActivityBarInactiveFG = pick(actBarInactiveFallback, "activityBar.inactiveForeground")
	actBarBorderFallback := r.ActivityBarFG
	if isHC && contrastBorder.IsSet() {
		actBarBorderFallback = contrastBorder
	}
	r.ActivityBarActiveBorder = pick(actBarBorderFallback, "activityBar.activeBorder")
	r.ActivityBarBadgeBG = pick(vsc("#007acc", "#007acc", "#000000", "#0f4a85"), "activityBarBadge.background")
	r.ActivityBarBadgeFG = pick(mustHex("#ffffff"), "activityBarBadge.foreground")

	titleBarFallback := r.PanelBG
	if isStdBG {
		titleBarFallback = vsc("#3c3c3c", "#dddddd", "#000000", "#ffffff")
	}
	r.TitleBarBG = pick(titleBarFallback, "titleBar.activeBackground")
	titleBarFGFallback := vsc("#cccccc", "#333333", "#ffffff", "#292929")
	if !isHC && relativeLuminance(r.TitleBarBG) < 0.36 && !dark {
		titleBarFGFallback = contrastText(r.TitleBarBG)
	}
	r.TitleBarFG = pick(titleBarFGFallback, "titleBar.activeForeground")

	// VS Code commandCenter.* Color Registry defaults.
	r.CommandCenterFG = pick(r.TitleBarFG, "commandCenter.foreground")
	titleDark := relativeLuminance(r.TitleBarBG) < 0.36
	var ccBG, ccHoverBG, ccBorder, ccHoverBorder s.Color
	switch {
	case isHC:
		ccBG = s.Transparent
		ccHoverBG = s.RGBA(255, 255, 255, 0.10)
		if !dark {
			ccHoverBG = mustHex("#0f4a85").Alpha(0.10)
		}
		ccBorder = contrastBorder
		ccHoverBorder = r.CommandCenterFG
	case titleDark:
		ccBG = s.RGBA(255, 255, 255, 0.05)
		ccHoverBG = s.RGBA(255, 255, 255, 0.08)
		ccBorder = r.CommandCenterFG.Alpha(0.20)
		ccHoverBorder = r.CommandCenterFG.Alpha(0.30)
	default:
		ccBG = s.RGBA(0, 0, 0, 0.05)
		ccHoverBG = s.RGBA(0, 0, 0, 0.08)
		ccBorder = r.CommandCenterFG.Alpha(0.20)
		ccHoverBorder = r.CommandCenterFG.Alpha(0.30)
	}
	r.CommandCenterBG = pick(ccBG, "commandCenter.background")
	r.CommandCenterHoverBG = pick(ccHoverBG, "commandCenter.activeBackground")
	r.CommandCenterBorder = pick(ccBorder, "commandCenter.border")
	r.CommandCenterHoverBorder = pick(ccHoverBorder, "commandCenter.activeBorder")

	statusBarFallback := r.PanelBG
	if isStdBG {
		statusBarFallback = vsc("#007acc", "#007acc", "#000000", "#ffffff")
	}
	r.StatusBarBG = pick(statusBarFallback, "statusBar.background")
	statusDark := relativeLuminance(r.StatusBarBG) < 0.36
	statusFGFallback := r.Foreground
	if typ == TypeHCLight {
		statusFGFallback = mustHex("#292929")
	} else if statusDark {
		statusFGFallback = mustHex("#ffffff")
	}
	r.StatusBarFG = pick(statusFGFallback, "statusBar.foreground")
	statusHoverFallback := s.RGBA(0, 0, 0, 0.12)
	if statusDark {
		statusHoverFallback = s.RGBA(255, 255, 255, 0.12)
	}
	r.StatusBarHover = pick(statusHoverFallback, "statusBarItem.hoverBackground")

	r.TabActiveBG = pick(r.Background, "tab.activeBackground")
	r.TabActiveFG = pick(vsc("#ffffff", "#333333", "#ffffff", "#292929"), "tab.activeForeground")
	tabInactiveBGFallback := r.PanelBG
	tabBarBGFallback := r.PanelBG
	if isStdBG {
		tabInactiveBGFallback = vsc("#2d2d2d", "#ececec", "#000000", "#ffffff")
		tabBarBGFallback = vsc("#252526", "#f3f3f3", "#000000", "#ffffff")
	}
	r.TabInactiveBG = pick(tabInactiveBGFallback, "tab.inactiveBackground", "editorGroupHeader.tabsBackground")
	r.TabBarBG = pick(tabBarBGFallback, "editorGroupHeader.tabsBackground", "tab.inactiveBackground")
	tabInactiveFGFallback := r.TabActiveFG.Alpha(0.50)
	if typ == TypeLight {
		tabInactiveFGFallback = r.TabActiveFG.Alpha(0.70)
	} else if isHC {
		tabInactiveFGFallback = r.TabActiveFG
	}
	r.TabInactiveFG = pick(tabInactiveFGFallback, "tab.inactiveForeground")

	elevatedFallback := hslDarken(r.Background, 0.03)
	if dark {
		elevatedFallback = hslLighten(r.Background, 0.18)
	}
	if isStdBG {
		elevatedFallback = vsc("#252526", "#f3f3f3", "#0c141f", "#ffffff")
	}
	r.ElevatedBG = pick(elevatedFallback, "editorWidget.background", "quickInput.background", "menu.background", "notifications.background")
	r.NotificationBG = pick(r.ElevatedBG, "notifications.background", "editorWidget.background")
	r.NotificationFG = pick(r.Foreground, "notifications.foreground")
	notifHeaderFallback := r.NotificationBG
	if !isHC {
		if dark {
			notifHeaderFallback = hslLighten(r.NotificationBG, 0.08)
		} else {
			notifHeaderFallback = hslDarken(r.NotificationBG, 0.03)
		}
	}
	r.NotificationHeaderBG = pick(notifHeaderFallback, "notificationCenterHeader.background")
	r.NotificationHeaderFG = pick(r.NotificationFG, "notificationCenterHeader.foreground")
	r.HoverCardBG = pick(r.ElevatedBG, "editorHoverWidget.background")
	hoverFooterFallback := r.HoverCardBG
	if !isHC {
		if dark {
			hoverFooterFallback = hslLighten(r.HoverCardBG, 0.20)
		} else {
			hoverFooterFallback = hslDarken(r.HoverCardBG, 0.05)
		}
	}
	r.HoverCardFooter = pick(hoverFooterFallback, "editorHoverWidget.statusBarBackground")
	r.TooltipBG = pick(r.ElevatedBG, "tooltip.background")

	surfaceFallback := r.Background
	if dark {
		surfaceFallback = hslLighten(r.Background, 0.48)
	}
	if isStdBG {
		surfaceFallback = vsc("#3c3c3c", "#ffffff", "#000000", "#ffffff")
	}
	r.Surface = pick(surfaceFallback, "input.background")
	if dark {
		r.SurfaceHover = hslLighten(r.Surface, 0.20)
		r.SurfacePressed = hslLighten(r.Surface, 0.42)
	} else {
		r.SurfaceHover = hslDarken(r.Surface, 0.07)
		r.SurfacePressed = hslDarken(r.Surface, 0.125)
	}
	r.InputBG = r.Surface
	placeholderFallback := r.Foreground.Alpha(0.50)
	if isHC {
		placeholderFallback = r.Foreground.Alpha(0.70)
	}
	r.InputPlaceholder = pick(placeholderFallback, "input.placeholderForeground")
	r.SecondaryButtonBG = r.Surface
	if c, ok := hasAny("button.secondaryBackground"); ok && c.A > 0 {
		r.SecondaryButtonBG = c
	}
	if dark {
		r.SecondaryButtonHover = pick(hslLighten(r.SecondaryButtonBG, 0.20), "button.secondaryHoverBackground")
	} else {
		r.SecondaryButtonHover = pick(hslDarken(r.SecondaryButtonBG, 0.07), "button.secondaryHoverBackground")
	}

	// 4. Borders & Dividers
	borderFallback := r.Background.Mix(r.Foreground, 0.11)
	if isHC && contrastBorder.IsSet() {
		borderFallback = contrastBorder
	}
	r.Border = pick(borderFallback, "panel.border", "sideBar.border", "editorGroup.border", "sideBarSectionHeader.border", "tab.border", "contrastBorder", "border")
	borderStrongFallback := r.Background.Mix(r.Foreground, 0.22)
	if isHC && contrastBorder.IsSet() {
		borderStrongFallback = contrastBorder
	} else if c, ok := hasAny("panel.border", "sideBar.border", "editorGroup.border"); ok {
		borderStrongFallback = c
	}
	r.BorderStrong = pick(borderStrongFallback, "input.border", "editorWidget.border", "widget.border", "contrastBorder")
	r.ElevatedBorder = pick(r.BorderStrong, "editorWidget.border", "widget.border", "menu.border", "contrastBorder")
	r.NotificationBorder = pick(r.ElevatedBorder, "notificationCenter.border", "notificationToast.border", "notifications.border", "editorWidget.border")
	r.NotificationDivider = pick(r.Border, "notifications.border", "notificationCenter.border")
	r.TooltipBorder = pick(r.ElevatedBorder, "tooltip.border")
	r.HoverCardDivider = r.ElevatedBorder.Mix(r.HoverCardBG, 0.25)
	r.InputBorder = pick(r.BorderStrong, "input.border")
	r.InputBorderHover = r.InputBorder.Mix(r.Foreground, 0.20)

	// 5. Hover & Selection (aligned with VS Code color registries)
	var defaultListHover, defaultToolbarHover, defaultToolbarActive s.Color
	switch typ {
	case TypeHCDark:
		defaultListHover = s.RGBA(255, 255, 255, 0.10)
		defaultToolbarHover = s.RGBA(255, 255, 255, 0.10)
		defaultToolbarActive = s.RGBA(255, 255, 255, 0.18)
	case TypeHCLight:
		defaultListHover = mustHex("#0f4a85").Alpha(0.10)
		defaultToolbarHover = mustHex("#0f4a85").Alpha(0.10)
		defaultToolbarActive = mustHex("#0f4a85").Alpha(0.18)
	case TypeLight:
		if isStdBG {
			defaultListHover = mustHex("#f0f0f0")
		} else {
			defaultListHover = hslDarken(r.Background, 0.09)
		}
		defaultToolbarHover = s.RGBA(184, 184, 184, 0.31)
		defaultToolbarActive = s.RGBA(166, 166, 166, 0.42)
	default:
		if isStdBG {
			defaultListHover = mustHex("#2a2d2e")
		} else {
			defaultListHover = hslLighten(r.Background, 0.40)
		}
		defaultToolbarHover = s.RGBA(90, 93, 94, 0.31)
		defaultToolbarActive = s.RGBA(99, 102, 103, 0.42)
	}
	r.Hover = pick(defaultListHover, "list.hoverBackground")
	r.TabHoverBG = pick(r.Hover, "tab.hoverBackground")
	r.ActionHover = pick(defaultToolbarHover, "toolbar.hoverBackground")
	r.ActionPressed = pick(defaultToolbarActive, "toolbar.activeBackground")
	// VS Code settingsEditorColorRegistry: settings.rowHoverBackground = transparent(list.hoverBackground, 0.3).
	r.RowHover = pick(r.Hover.Alpha(0.3), "settings.rowHoverBackground")
	// VS Code settingsEditorColorRegistry: settings.modifiedItemIndicator defaults.
	r.SettingsModifiedIndicator = pick(vsc("#0c7d9d", "#66afe0", "#00497a", "#66afe0"), "settings.modifiedItemIndicator")

	editorSelFallback := vsc("#264f78", "#add6ff", "#f3f518", "#0f4a85")
	if !isStdBG {
		editorSelFallback = tint(r.Background, r.Accent, 0.32)
	}
	r.Selection = pick(editorSelFallback, "editor.selectionBackground")
	inactiveSelAlpha := float32(0.50)
	if typ == TypeHCDark {
		inactiveSelAlpha = 0.70
	}
	r.InactiveSelection = pick(withAlpha(r.Selection, inactiveSelAlpha), "editor.inactiveSelectionBackground")

	// Keep list & UI widget selection independent of editor.selectionBackground
	// (e.g. Abyss uses crimson #770811 in the editor, but navy #08286b in lists/UI).
	var listSelFallback s.Color
	switch typ {
	case TypeHCDark:
		listSelFallback = s.RGBA(255, 255, 255, 0.15)
	case TypeHCLight:
		listSelFallback = mustHex("#0f4a85").Alpha(0.10)
	case TypeLight:
		if isStdBG {
			listSelFallback = mustHex("#0060c0")
		} else {
			listSelFallback = tint(r.Background, r.Accent, 0.32)
		}
	default:
		if isStdBG {
			listSelFallback = mustHex("#04395e")
		} else {
			listSelFallback = tint(r.Background, r.Accent, 0.32)
		}
	}
	r.ListSelection = pick(listSelFallback, "list.activeSelectionBackground", "quickInputList.focusBackground")
	r.UISelection = pick(r.ListSelection, "selection.background")
	listSelFGFallback := r.ForegroundBright
	if !isHC && r.ListSelection.A == 255 && relativeLuminance(r.ListSelection) < 0.36 {
		listSelFGFallback = mustHex("#ffffff")
	}
	r.ListSelectionFG = pick(listSelFGFallback, "list.activeSelectionForeground")

	var inactiveListSel s.Color
	switch typ {
	case TypeHCDark:
		inactiveListSel = s.RGBA(255, 255, 255, 0.10)
	case TypeHCLight:
		inactiveListSel = mustHex("#0f4a85").Alpha(0.10)
	case TypeLight:
		if isStdBG {
			inactiveListSel = mustHex("#e4e6f1")
		} else {
			inactiveListSel = r.Background.Mix(r.Foreground, 0.12)
		}
	default:
		if isStdBG {
			inactiveListSel = mustHex("#37373d")
		} else {
			inactiveListSel = r.Background.Mix(r.Foreground, 0.12)
		}
	}
	r.ListInactiveSelection = pick(inactiveListSel, "list.inactiveSelectionBackground")

	// 6. Badges, Search, Scrollbar, Shadow (VS Code colorRegistry.ts)
	r.BadgeBG = pick(vsc("#4d4d4d", "#c4c4c4", "#000000", "#0f4a85"), "badge.background")
	r.BadgeFG = pick(vsc("#ffffff", "#333333", "#ffffff", "#ffffff"), "badge.foreground")
	if dark {
		r.MatchBG = pick(mustHex("#73511c"), "editor.findMatchHighlightBackground", "editor.findMatchBackground")
		r.MatchFG = mustHex("#fff4ce")
		r.SearchRemovedBG = tint(r.Background, r.Error, 0.28)
		r.SearchRemovedFG = lighten(r.Error, 0.65)
		r.SearchAddedBG = tint(r.Background, r.Success, 0.24)
		r.SearchAddedFG = lighten(r.Success, 0.65)
	} else {
		r.MatchBG = pick(mustHex("#ffe39b"), "editor.findMatchHighlightBackground", "editor.findMatchBackground")
		r.MatchFG = mustHex("#402e00")
		r.SearchRemovedBG = tint(r.Background, r.Error, 0.18)
		r.SearchRemovedFG = darken(r.Error, 0.40)
		r.SearchAddedBG = tint(r.Background, r.Success, 0.18)
		r.SearchAddedFG = darken(r.Success, 0.35)
	}
	r.CodeInlineBG = r.HoverCardBG.Mix(r.Foreground, 0.08)
	shadowFallback := s.RGBA(0, 0, 0, 0.16)
	if isHC {
		shadowFallback = s.Transparent
	} else if dark {
		shadowFallback = s.RGBA(0, 0, 0, 0.36)
	}
	r.Shadow = pick(shadowFallback, "widget.shadow")

	var thumbFallback, thumbHoverFallback, thumbActiveFallback s.Color
	switch typ {
	case TypeHCDark:
		thumbFallback = contrastBorder.Alpha(0.60)
		thumbHoverFallback = contrastBorder.Alpha(0.80)
		thumbActiveFallback = contrastBorder
	case TypeHCLight:
		thumbFallback = contrastBorder.Alpha(0.40)
		thumbHoverFallback = contrastBorder.Alpha(0.80)
		thumbActiveFallback = contrastBorder
	case TypeLight:
		thumbFallback = s.RGBA(100, 100, 100, 0.40)
		thumbHoverFallback = s.RGBA(100, 100, 100, 0.70)
		thumbActiveFallback = s.RGBA(0, 0, 0, 0.60)
	default:
		thumbFallback = s.RGBA(121, 121, 121, 0.40)
		thumbHoverFallback = s.RGBA(100, 100, 100, 0.70)
		thumbActiveFallback = s.RGBA(191, 191, 191, 0.40)
	}
	r.ScrollbarThumb = pick(thumbFallback, "scrollbarSlider.background")
	r.ScrollbarHover = pick(thumbHoverFallback, "scrollbarSlider.hoverBackground")
	r.ScrollbarActive = pick(thumbActiveFallback, "scrollbarSlider.activeBackground")

	// 7. Editor chrome
	r.LineNumber = pick(vsc("#858585", "#237893", "#ffffff", "#292929"), "editorLineNumber.foreground")
	r.ActiveLineNumber = pick(vsc("#c6c6c6", "#0b216f", "#f38518", "#006bbd"), "editorLineNumber.activeForeground")
	r.ActiveLine = pick(r.EditorBG.Mix(r.EditorFG, 0.045), "editor.lineHighlightBackground")
	r.Cursor = pick(vsc("#aeafad", "#000000", "#ffffff", "#0f4a85"), "editorCursor.foreground")
	r.IndentGuide = pick(r.EditorBG.Mix(r.EditorFG, 0.14), "editorIndentGuide.background1", "editorIndentGuide.background")
	r.ActiveIndentGuide = pick(r.EditorBG.Mix(r.EditorFG, 0.34), "editorIndentGuide.activeBackground1", "editorIndentGuide.activeBackground")
	r.FindMatch = pick(r.MatchBG, "editor.findMatchBackground")
	r.FindMatchOther = pick(r.MatchBG, "editor.findMatchHighlightBackground")
	r.DiagError = r.Error
	r.DiagWarning = r.Warning
	r.DiagInfo = r.Info
	hintFallback := mustHex("#6c6c6c")
	if dark {
		hintFallback = mustHex("#eeeeee").Alpha(0.70)
	}
	r.DiagHint = pick(hintFallback, "editorHint.foreground")

	bracketKeys := [4]string{
		"editorBracketHighlight.foreground1",
		"editorBracketHighlight.foreground2",
		"editorBracketHighlight.foreground3",
		"editorBracketHighlight.foreground4",
	}
	for i, k := range bracketKeys {
		if c, ok := hasAny(k); ok {
			r.Brackets[i] = c
		}
	}

	// 8. Git / Diff / Merge (VS Code git extension package.json defaults)
	r.GitAdded = r.Success
	r.GitModified = r.WarningAmber
	r.GitDeleted = pick(vsc("#c74e39", "#ad0707", "#c74e39", "#ad0707"), "gitDecoration.deletedResourceForeground")
	r.GitIgnored = pick(vsc("#8c8c8c", "#8e8e90", "#a7a8a9", "#8e8e90"), "gitDecoration.ignoredResourceForeground")
	r.LSPInlay = pick(vsc("#969696", "#969696", "#ffffff", "#000000"), "editorInlayHint.foreground")
	r.GitBlame = pick(r.LSPInlay.Mix(r.EditorBG, 0.28), "git.blame.editorDecorationForeground")
	r.MergeCurrentBG = pick(tint(r.EditorBG, r.GitAdded, 0.18), "merge.currentContentBackground")
	r.MergeIncomingBG = pick(tint(r.EditorBG, r.Info, 0.18), "merge.incomingContentBackground")
	r.MergeBaseBG = pick(r.EditorBG.Mix(r.EditorFG, 0.09), "merge.commonContentBackground")

	var defaultGraph [6]s.Color
	if dark {
		defaultGraph = [6]s.Color{
			mustHex("#49a7f6"), mustHex("#f06bad"), mustHex("#ffba42"),
			mustHex("#67ce76"), mustHex("#ba92ff"), mustHex("#49ccd5"),
		}
	} else {
		defaultGraph = [6]s.Color{
			mustHex("#0065cc"), mustHex("#dc207f"), mustHex("#df8800"),
			mustHex("#168448"), mustHex("#8240b4"), mustHex("#00818f"),
		}
	}
	graphKeys := [6]string{
		"scmGraph.foreground1", "scmGraph.foreground2", "scmGraph.foreground3",
		"scmGraph.foreground4", "scmGraph.foreground5", "scmGraph.foreground6",
	}
	for i, k := range graphKeys {
		r.GitGraph[i] = pick(defaultGraph[i], k)
	}

	// 9. LSP decorations & Peek (VS Code colorRegistry.ts)
	r.LSPHighlightReadBG = pick(vsc("#575757b8", "#57575740", "#575757b8", "#57575740"), "editor.wordHighlightBackground")
	r.LSPHighlightWriteBG = pick(vsc("#004972b8", "#0e639c40", "#004972b8", "#0e639c40"), "editor.wordHighlightStrongBackground")
	r.LSPPeekHeaderBG = pick(vsc("#252526", "#f3f3f3", "#000000", "#ffffff"), "peekViewTitle.background")
	r.LSPPeekLineBG = pick(vsc("#001f33", "#f2f8fc", "#000000", "#ffffff"), "peekViewEditor.background")
	r.LSPPeekMatchBG = pick(vsc("#ff8f0099", "#f5d802de", "#ff8f0099", "#f5d802de"), "peekViewEditor.matchHighlightBackground")

	// 10. Terminal
	r.TermBG = pick(r.EditorBG, "terminal.background")
	r.TermFG = pick(vsc("#cccccc", "#333333", "#ffffff", "#292929"), "terminal.foreground")
	r.TermCursor = pick(s.Color{}, "terminalCursor.foreground")
	r.TermSelection = pick(r.Selection, "terminal.selectionBackground")
	ansiKeys := [16]string{
		"terminal.ansiBlack", "terminal.ansiRed", "terminal.ansiGreen", "terminal.ansiYellow",
		"terminal.ansiBlue", "terminal.ansiMagenta", "terminal.ansiCyan", "terminal.ansiWhite",
		"terminal.ansiBrightBlack", "terminal.ansiBrightRed", "terminal.ansiBrightGreen", "terminal.ansiBrightYellow",
		"terminal.ansiBrightBlue", "terminal.ansiBrightMagenta", "terminal.ansiBrightCyan", "terminal.ansiBrightWhite",
	}
	for i, k := range ansiKeys {
		if c, ok := hasAny(k); ok {
			r.TermANSI[i] = c
		}
	}

	// 11. Build editor.Theme
	r.editorBase = editor.Theme{
		Background:        r.EditorBG,
		Text:              r.EditorFG,
		LineNumber:        r.LineNumber,
		ActiveLineNumber:  r.ActiveLineNumber,
		ActiveLine:        r.ActiveLine,
		ActiveLineGutter:  r.ActiveLine,
		Selection:         r.Selection,
		InactiveSelection: r.InactiveSelection,
		Cursor:            r.Cursor,
		StickyBorder:      r.Border,
		IndentGuide:       r.IndentGuide,
		ActiveIndentGuide: r.ActiveIndentGuide,
		Brackets:          r.Brackets,
		Error:             r.DiagError,
		Warning:           r.DiagWarning,
		Info:              r.DiagInfo,
		Hint:              r.DiagHint,
		Added:             r.GitAdded,
		Deleted:           r.GitDeleted,
		Modified:          r.GitModified,
	}
	if _, ok := hasAny("editor.findMatchBackground"); ok {
		r.editorBase.CurrentMatch = r.FindMatch
	}
	if _, ok := hasAny("editor.findMatchHighlightBackground"); ok {
		r.editorBase.Match = r.FindMatchOther
	}
	if c, ok := hasAny("editorBracketMatch.border", "editorBracketMatch.background"); ok {
		r.editorBase.MatchingBracket = c
	}
	if c, ok := hasAny("editor.selectionHighlightBackground"); ok {
		r.editorBase.Occurrence = c
	}
	if c, ok := hasAny("editorRuler.foreground"); ok {
		r.editorBase.WrapGuide = c
	}
	if c, ok := hasAny("editorWhitespace.foreground"); ok {
		r.editorBase.Whitespace = c
	}
	for i := range r.editorBase.Tokens {
		if i < len(tokens) {
			r.editorBase.Tokens[i] = tokens[i]
		}
	}
	if !r.editorBase.Tokens[editor.TokenText].Color.IsSet() {
		r.editorBase.Tokens[editor.TokenText].Color = r.EditorFG
	}
	if !r.editorBase.Tokens[editor.TokenLink].Color.IsSet() {
		r.editorBase.Tokens[editor.TokenLink].Color = r.Link
	}
	return r
}
