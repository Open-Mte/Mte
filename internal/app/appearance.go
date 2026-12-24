package app

import (
	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
)

// LightDark resolves at paint time, including for views already mounted.
func themed(light, dark string) s.Color {
	return s.LightDark(s.Hex(light), s.Hex(dark))
}

var (
	canvas  = themed("#ffffff", "#1f1f1f")
	panelBG = themed("#f8f8f8", "#181818")
	line    = themed("#e5e5e5", "#2b2b2b")
	hover   = themed("#e8e8e8", "#2a2d2e")
	chosen  = themed("#d6ebff", "#04395e")
	ink     = themed("#3b3b3b", "#cccccc")
	bright  = themed("#1f1f1f", "#f1f1f1")
	muted   = themed("#616161", "#9d9d9d")
	blue    = themed("#005fb8", "#0078d4")
	link    = themed("#005fb8", "#62aeef")
	green           = themed("#14743c", "#89d185")
	red             = themed("#b42318", "#f48771")
	amber           = themed("#855600", "#e2c08d")
	lspInlayColor   = themed("#5c6b7a", "#7f8c98")
	blameInlayColor = themed("#8a8a8a", "#6e6e6e")
	tooltipBG       = themed("#f3f3f3", "#252526")
	tooltipBorder   = themed("#c8c8c8", "#454545")
	tooltipStyle    = s.Of(
		s.Background(tooltipBG),
		s.TextColor(ink),
		s.BorderWidth(1),
		s.BorderColor(tooltipBorder),
		s.Shadow(s.BoxShadow{Y: 2, Blur: 8, Color: themed("#00000024", "#0000005c")}),
	)

	lightUI = workbenchTheme(ui.LightTheme())
	darkUI  = workbenchTheme(ui.DarkTheme())

	flex     = s.Of(s.Grow(1), s.MinHeight(0), s.MinWidth(0))
	fill     = s.Of(flex, s.Width(s.Fill))
	fixedRow = s.Of(s.NoShrink(true), s.Align(s.Center))
	single   = s.Of(s.MinWidth(0), s.SingleLine(true))
	small    = s.Of(s.FontSize(12), s.TextColor(muted))
	action   = s.Of(fixedRow, s.Justify(s.Center), s.Radius(4), s.Hover(s.Background(themed("#e6e6e6", "#37373d")), s.TextColor(bright)), s.Pressed(s.Background(themed("#d9d9d9", "#45454b"))))
	tool     = s.Of(action, s.Width(25), s.Height(25))

	codeFont      = editor.Font{Size: 14}
	codeTheme     = makeCodeTheme()
	codeScrollbar = editor.ScrollbarStyle{TrackWidth: 12, ThumbWidth: 11, Square: true, Flush: true,
		Thumb: s.RGBA(121, 121, 121, 0.4), Hover: s.RGBA(130, 130, 130, 0.65), Active: s.RGBA(150, 150, 150, 0.7)}
)

func workbenchTheme(t *ui.Theme) *ui.Theme {
	t = t.WithAccent(blue)
	t.Background, t.Text, t.TextMuted = t.Resolve(canvas), t.Resolve(ink), t.Resolve(muted)
	t.Surface = t.Resolve(themed("#ffffff", "#303031"))
	t.SurfaceHover = t.Resolve(themed("#ededed", "#3a3a3c"))
	t.SurfacePressed = t.Resolve(themed("#dfdfdf", "#454545"))
	t.Border = t.Resolve(themed("#cecece", "#414141"))
	t.Inverse, t.InverseText = t.Resolve(tooltipBG), t.Resolve(ink)
	t.Selection = t.Resolve(themed("#add6ff", "#264f78"))
	t.Focus = t.Resolve(themed("#005fb8", "#007fd4"))
	t.FontSize, t.Radius, t.FocusRingWidth, t.FocusRingOffset = 13, 4, 1, -1
	return t
}

func applyContextTheme(c *ui.Context, mode mygo.ThemeSource) {
	switch mode {
	case mygo.ThemeLight:
		c.SetTheme(lightUI)
	case mygo.ThemeDark:
		c.SetTheme(darkUI)
	default:
		c.SetThemes(lightUI, darkUI)
	}
	c.SetTooltipStyle(tooltipStyle)
}

func (a *app) applyTheme() {
	mode := mygo.ThemeSource(a.pref(colorTheme))
	// Match the app's native dialogs and frame to the content. The initial
	// source is set before App.Run, before the native window exists.
	if a.manager != nil {
		a.manager.syncTheme(a)
	} else if a.win != nil && mygo.Theme.Source() != mode {
		mygo.Theme.SetSource(mode)
	}
	applyContextTheme(ui.Current(), mode)
}

func makeCodeTheme() *editor.Theme {
	active := themed("#f5f5f5", "#262626")
	t := &editor.Theme{Background: canvas, Text: themed("#000000", "#d4d4d4"), LineNumber: themed("#6e7681", "#858585"),
		ActiveLineNumber: bright, ActiveLine: active, ActiveLineGutter: active,
		Cursor: themed("#000000", "#eeeeee"), IndentGuide: themed("#e0e0e0", "#3b3b3b"), ActiveIndentGuide: themed("#a1a1a1", "#707070")}
	token := func(k editor.TokenKind, light, dark string) { t.Tokens[k].Color = themed(light, dark) }
	token(editor.TokenKeyword, "#0000ff", "#569cd6")
	token(editor.TokenOperator, "#000000", "#d4d4d4")
	token(editor.TokenPunctuation, "#3b3b3b", "#cccccc")
	token(editor.TokenType, "#267f99", "#4ec9b0")
	token(editor.TokenFunction, "#795e26", "#dcdcaa")
	token(editor.TokenVariable, "#001080", "#9cdcfe")
	token(editor.TokenString, "#a31515", "#ce9178")
	token(editor.TokenRegexp, "#811f3f", "#d16969")
	token(editor.TokenComment, "#008000", "#6a9955")
	token(editor.TokenNumber, "#098658", "#b5cea8")
	token(editor.TokenConstant, "#0070c1", "#4fc1ff")
	token(editor.TokenProperty, "#0451a5", "#9cdcfe")
	token(editor.TokenAttribute, "#af0000", "#9cdcfe")
	token(editor.TokenTag, "#800000", "#569cd6")
	token(editor.TokenMeta, "#af00db", "#c586c0")
	token(editor.TokenHeading, "#000080", "#569cd6")
	t.Tokens[editor.TokenEmphasis] = editor.TokenStyle{Color: themed("#000000", "#d4d4d4"), Italic: true}
	t.Tokens[editor.TokenStrong] = editor.TokenStyle{Color: themed("#000080", "#569cd6"), Bold: true}
	token(editor.TokenLink, "#005fb8", "#4daafc")
	token(editor.TokenCode, "#a31515", "#ce9178")
	token(editor.TokenEscape, "#ee0000", "#d7ba7d")
	token(editor.TokenInserted, "#14743c", "#89d185")
	token(editor.TokenDeleted, "#b42318", "#f48771")
	token(editor.TokenInvalid, "#cd3131", "#f44747")
	return t
}

func icon(id uiIcon, size float32) ui.Element {
	return ui.Icon(id.svg()).Style(s.Width(size), s.Height(size), s.NoShrink(true))
}

func iconButton(id uiIcon, label string, click func()) ui.Element {
	return ui.ButtonBase().Label(label).Tooltip(label).Style(tool).KeepFocus().OnClick(click).Children(func() { icon(id, 16) })
}
