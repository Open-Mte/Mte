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
	t.Selection = t.Resolve(themed("#add6ff", "#264f78"))
	t.Focus = t.Resolve(themed("#005fb8", "#007fd4"))
	t.FontSize, t.Radius, t.FocusRingWidth, t.FocusRingOffset = 13, 4, 1, -1
	return t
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
	c := ui.Current()
	switch mode {
	case mygo.ThemeLight:
		c.SetTheme(lightUI)
	case mygo.ThemeDark:
		c.SetTheme(darkUI)
	default:
		c.SetThemes(lightUI, darkUI)
	}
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

// Small vector glyphs are parsed once and rendered by MyGo at the window scale.
func glyph(paths string) *ui.SVG {
	return ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.65" stroke-linecap="round" stroke-linejoin="round">` + paths + `</svg>`))
}

var (
	appIcon     = glyph(`<path fill="currentColor" stroke="none" d="M1 8Q1 7.3 1.6 6.9L5.2 4.3Q6.1 3.6 7 4.6L12 10.7L17 4.6Q17.9 3.6 18.8 4.3L22.4 6.9Q23 7.3 23 8V19Q23 20 22 20H19.5Q18.5 20 18.5 19V12.2L13 18.1Q12 19.1 11 18.1L5.5 12.2V19Q5.5 20 4.5 20H2Q1 20 1 19Z"/>`)
	filesIcon   = glyph(`<path d="M14 3H4v14h3m2-10h7l4 4v10H9z M16 7v5h4"/>`)
	searchIcon  = glyph(`<circle cx="10" cy="10" r="7"/><path d="M15 15l6 6"/>`)
	gitIcon     = glyph(`<circle cx="6" cy="5" r="2.5"/><circle cx="18" cy="7" r="2.5"/><circle cx="6" cy="19" r="2.5"/><path d="M6 8v8m12-6c0 6-10 2-12 6"/>`)
	openIcon    = glyph(`<path d="M2 19V5h7l2 2h9v3M2 19l4-8h17l-4 8z"/>`)
	fileIcon    = glyph(`<path d="M5 2h9l5 5v15H5zM14 2v6h5M8 12h8m-8 4h6"/>`)
	codeIcon    = glyph(`<path d="M7 6l-6 6 6 6m10-12 6 6-6 6M14 3l-4 18"/>`)
	rightIcon   = glyph(`<path d="M9 5l7 7-7 7"/>`)
	downIcon    = glyph(`<path d="M5 9l7 7 7-7"/>`)
	closeIcon   = glyph(`<path d="M6 6l12 12M18 6L6 18"/>`)
	refreshIcon = glyph(`<path d="M21 4v6h-6M20 10a8.5 8.5 0 1 0 0 5"/>`)
	layoutSidebarOffIcon = glyph(`<rect x="2.5" y="4" width="19" height="16" rx="2"/><path d="M9.5 4v16"/>`)
	layoutSidebarOnIcon  = glyph(`<rect x="2.5" y="4" width="19" height="16" rx="2"/><path fill="currentColor" stroke="none" d="M4.5 4h5v16h-5a2 2 0 0 1-2-2V6a2 2 0 0 1 2-2Z"/>`)
	layoutPanelOffIcon   = glyph(`<rect x="2.5" y="4" width="19" height="16" rx="2"/><path d="M2.5 14h19"/>`)
	layoutPanelOnIcon    = glyph(`<rect x="2.5" y="4" width="19" height="16" rx="2"/><path fill="currentColor" stroke="none" d="M2.5 14h19v4a2 2 0 0 1-2 2h-15a2 2 0 0 1-2-2Z"/>`)
	layoutRightOffIcon   = glyph(`<rect x="2.5" y="4" width="19" height="16" rx="2"/><path d="M14.5 4v16"/>`)
	layoutRightOnIcon    = glyph(`<rect x="2.5" y="4" width="19" height="16" rx="2"/><path fill="currentColor" stroke="none" d="M14.5 4h5a2 2 0 0 1 2 2v12a2 2 0 0 1-2 2h-5V4Z"/>`)
	dockTabsIcon         = glyph(`<rect x="3" y="4" width="18" height="16" rx="2"/><path d="M3 9h18M9 4v5M15 4v5"/>`)
	dockStackIcon        = glyph(`<rect x="3" y="4" width="18" height="16" rx="2"/><path d="M3 9.5h18M3 14.5h18"/>`)
	diffIcon    = glyph(`<rect x="3" y="3" width="18" height="18" rx="2"/><path d="M7 9h4M9 7v4m4 5h4"/>`)
	lockIcon    = glyph(`<rect x="5" y="10" width="14" height="11" rx="2"/><path d="M8 10V7a4 4 0 0 1 8 0v3m-4 5v2"/>`)

	splitRightIcon = glyph(`<rect x="2.25" y="2.25" width="19.5" height="19.5" rx="1.5"/><path d="M12 2.25v19.5"/>`)
	splitDownIcon  = glyph(`<rect x="2.25" y="2.25" width="19.5" height="19.5" rx="1.5"/><path d="M2.25 12h19.5"/>`)
)

func icon(svg *ui.SVG, size float32) ui.Element {
	return ui.Icon(svg).Style(s.Width(size), s.Height(size), s.NoShrink(true))
}

func iconButton(svg *ui.SVG, label string, click func()) ui.Element {
	return ui.ButtonBase().Label(label).Tooltip(label).Style(tool).KeepFocus().OnClick(click).Children(func() { icon(svg, 16) })
}
