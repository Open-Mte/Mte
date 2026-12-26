package theme

import (
	"os"
	"path/filepath"
	"testing"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui/editor"
)

func TestParseColor(t *testing.T) {
	tests := []struct {
		in   string
		want s.Color
		ok   bool
	}{
		{"#fff", s.RGB(0xff, 0xff, 0xff), true},
		{"#1234", rgbaBytes(0x11, 0x22, 0x33, 0x44), true},
		{"#1f1f1f", s.RGB(0x1f, 0x1f, 0x1f), true},
		{"#0078D480", rgbaBytes(0x00, 0x78, 0xd4, 0x80), true},
		{"", s.Color{}, true},
		{"red", s.Color{}, false},
		{"#12345", s.Color{}, false},
		{"#zzzzzz", s.Color{}, false},
	}
	for _, tc := range tests {
		got, err := ParseColor(tc.in)
		if tc.ok && err != nil {
			t.Fatalf("ParseColor(%q) unexpected error: %v", tc.in, err)
		}
		if !tc.ok && err == nil {
			t.Fatalf("ParseColor(%q) expected error, got %v", tc.in, got)
		}
		if tc.ok && got != tc.want {
			t.Fatalf("ParseColor(%q) = %v, want %v", tc.in, got, tc.want)
		}
	}
}

func TestParseJSONCAndBothTokenColorForms(t *testing.T) {
	// 1. MTE concise object tokenColors with JSONC comments and trailing commas.
	mteJSON := `{
		// comment with "quotes"
		"name": "Soft Dark",
		"type": "dark",
		"semanticHighlighting": false,
		"colors": {
			"editor.background": "#1a1b26", /* block comment */
			"button.background": "#7aa2f7",
		},
		"tokenColors": {
			"keyword": "#bb9af7",
			"comment": { "foreground": "#565f89", "fontStyle": "italic" },
		},
	}`
	f, err := ParseFile([]byte(mteJSON))
	if err != nil {
		t.Fatalf("ParseFile(MTE): %v", err)
	}
	if f.Name != "Soft Dark" || f.Type != TypeDark {
		t.Fatalf("unexpected metadata: %+v", f)
	}
	if f.SemanticHighlighting == nil || *f.SemanticHighlighting {
		t.Fatalf("expected semanticHighlighting=false, got %v", f.SemanticHighlighting)
	}
	if len(f.TokenColors.Map) != 2 {
		t.Fatalf("expected 2 token map entries, got %d", len(f.TokenColors.Map))
	}

	// 2. VS Code standard array tokenColors + semanticTokenColors.
	vscJSON := `{
		"name": "VS Code Style",
		"type": "dark",
		"semanticHighlighting": true,
		"colors": {
			"editor.background": "#282c34",
			"editor.foreground": "#abb2bf"
		},
		"tokenColors": [
			{
				"scope": "comment, punctuation.definition.comment",
				"settings": { "foreground": "#5c6370", "fontStyle": "italic" }
			},
			{
				"scope": ["keyword.control", "storage.type"],
				"settings": { "foreground": "#c678dd" }
			},
			{
				"scope": ["entity.name.function", "support.function"],
				"settings": { "foreground": "#61afef" }
			},
			{
				"scope": "string",
				"settings": { "foreground": "#98c379" }
			}
		],
		"semanticTokenColors": {
			"type": "#e5c07b"
		}
	}`
	reg, _ := New("")
	vscFile, err := ParseFile([]byte(vscJSON))
	if err != nil {
		t.Fatalf("ParseFile(VSCode): %v", err)
	}
	vscFile.ID = "vsc-style"
	reg.Register(vscFile)

	res := reg.Resolve("vsc-style", ColorCustomizations{}, TokenColorCustomizations{})
	ed := res.EditorTheme()
	if ed.Background != mustHex("#282c34") {
		t.Fatalf("editor bg = %v, want #282c34", ed.Background)
	}
	if ed.Tokens[editor.TokenComment].Color != mustHex("#5c6370") || !ed.Tokens[editor.TokenComment].Italic {
		t.Fatalf("comment token = %+v", ed.Tokens[editor.TokenComment])
	}
	if ed.Tokens[editor.TokenKeyword].Color != mustHex("#c678dd") {
		t.Fatalf("keyword token = %+v", ed.Tokens[editor.TokenKeyword])
	}
	if ed.Tokens[editor.TokenFunction].Color != mustHex("#61afef") {
		t.Fatalf("function token = %+v", ed.Tokens[editor.TokenFunction])
	}
	if ed.Tokens[editor.TokenString].Color != mustHex("#98c379") {
		t.Fatalf("string token = %+v", ed.Tokens[editor.TokenString])
	}
	if ed.Tokens[editor.TokenType].Color != mustHex("#e5c07b") {
		t.Fatalf("semantic type token = %+v", ed.Tokens[editor.TokenType])
	}
	// Panel background should derive from editor.background (#282c34), not hardcode #181818.
	if res.PanelBG == mustHex("#181818") || res.PanelBG == mustHex("#282c34") {
		t.Fatalf("expected derived panel bg distinct from default #181818 and editor bg, got %v", res.PanelBG)
	}
}

func TestExtendsAndCycleProtection(t *testing.T) {
	reg, _ := New("")
	reg.Register(File{
		ID:      "child",
		Name:    "Child Theme",
		Type:    TypeDark,
		Extends: "dark",
		Colors: map[string]string{
			"editor.background": "#101018",
		},
		TokenColors: TokenColorsField{
			Map: map[string]TokenStyleSpec{
				"keyword": {Foreground: "#ff00ff"},
			},
		},
	})
	res := reg.Resolve("child", ColorCustomizations{}, TokenColorCustomizations{})
	if res.Background != mustHex("#101018") {
		t.Fatalf("child bg = %v", res.Background)
	}
	// Inherited from built-in dark
	if res.PanelBG != mustHex("#181818") {
		t.Fatalf("inherited panel bg = %v, want #181818", res.PanelBG)
	}
	if res.EditorTheme().Tokens[editor.TokenKeyword].Color != mustHex("#ff00ff") {
		t.Fatalf("overridden keyword = %+v", res.EditorTheme().Tokens[editor.TokenKeyword])
	}
	if res.EditorTheme().Tokens[editor.TokenString].Color != mustHex("#ce9178") {
		t.Fatalf("inherited string = %+v", res.EditorTheme().Tokens[editor.TokenString])
	}

	// Cycle protection must terminate cleanly.
	reg.Register(File{ID: "cyc-a", Name: "A", Type: TypeDark, Extends: "cyc-b"})
	reg.Register(File{ID: "cyc-b", Name: "B", Type: TypeDark, Extends: "cyc-a"})
	_ = reg.Resolve("cyc-a", ColorCustomizations{}, TokenColorCustomizations{})
}

func TestCustomizationsGlobalAndScoped(t *testing.T) {
	cc, err := ParseColorCustomizations(`{
		"statusBar.background": "#112233",
		"[Dark Modern]": {
			"editor.background": "#121212"
		},
		"[Light Modern]": {
			"editor.background": "#fafafa"
		}
	}`)
	if err != nil {
		t.Fatalf("ParseColorCustomizations: %v", err)
	}
	tc, err := ParseTokenColorCustomizations(`{
		"comments": { "foreground": "#778899", "fontStyle": "italic" },
		"[dark]": {
			"keyword": "#ff5555"
		}
	}`)
	if err != nil {
		t.Fatalf("ParseTokenColorCustomizations: %v", err)
	}

	reg, _ := New("")
	darkRes := reg.Resolve("dark", cc, tc)
	if darkRes.StatusBarBG != mustHex("#112233") {
		t.Fatalf("global statusBar override failed: %v", darkRes.StatusBarBG)
	}
	if darkRes.Background != mustHex("#121212") {
		t.Fatalf("scoped dark bg override failed: %v", darkRes.Background)
	}
	if darkRes.EditorTheme().Tokens[editor.TokenComment].Color != mustHex("#778899") || !darkRes.EditorTheme().Tokens[editor.TokenComment].Italic {
		t.Fatalf("global comment override failed: %+v", darkRes.EditorTheme().Tokens[editor.TokenComment])
	}
	if darkRes.EditorTheme().Tokens[editor.TokenKeyword].Color != mustHex("#ff5555") {
		t.Fatalf("scoped dark keyword override failed: %+v", darkRes.EditorTheme().Tokens[editor.TokenKeyword])
	}

	lightRes := reg.Resolve("light", cc, tc)
	if lightRes.Background != mustHex("#fafafa") {
		t.Fatalf("scoped light bg override failed: %v", lightRes.Background)
	}
	if lightRes.EditorTheme().Tokens[editor.TokenKeyword].Color != mustHex("#0000ff") {
		t.Fatalf("light keyword should not get dark scoped override: %+v", lightRes.EditorTheme().Tokens[editor.TokenKeyword])
	}
}

func TestLoadUserThemesFromDir(t *testing.T) {
	dir := t.TempDir()
	themesDir := filepath.Join(dir, "themes")
	if err := os.MkdirAll(themesDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(themesDir, "tokyo-night.json"), []byte(`{
		"name": "Tokyo Night",
		"type": "dark",
		"colors": { "editor.background": "#1a1b26" },
		"tokenColors": { "keyword": "#bb9af7" }
	}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(themesDir, "broken.json"), []byte(`{invalid`), 0o644); err != nil {
		t.Fatal(err)
	}

	reg, errs := New(dir)
	if len(errs) != 1 {
		t.Fatalf("expected 1 load error for broken.json, got %v", errs)
	}
	if got := reg.Custom(); len(got) != 1 || got[0].ID != "tokyo-night" || got[0].Name != "Tokyo Night" {
		t.Fatalf("unexpected custom themes: %+v", got)
	}
	res := reg.Resolve("Tokyo Night", ColorCustomizations{}, TokenColorCustomizations{})
	if res.Background != mustHex("#1a1b26") || res.EditorTheme().Tokens[editor.TokenKeyword].Color != mustHex("#bb9af7") {
		t.Fatalf("resolved custom theme mismatch: bg=%v kw=%+v", res.Background, res.EditorTheme().Tokens[editor.TokenKeyword])
	}
}

func TestVSCodeHoverDerivation(t *testing.T) {
	reg, _ := New("")

	// Built-in Dark: settings.rowHoverBackground = transparent(list.hoverBackground, 0.3),
	// which composites clearly darker than input.background (#303031) over editor.background (#1f1f1f).
	dark := reg.Resolve("dark", ColorCustomizations{}, TokenColorCustomizations{})
	if want := dark.Hover.Alpha(0.3); dark.RowHover != want {
		t.Fatalf("dark RowHover = %v, want %v", dark.RowHover, want)
	}
	paintedRow := dark.RowHover.Over(dark.Background)
	if paintedRow.R >= dark.Surface.R || paintedRow.G >= dark.Surface.G || paintedRow.B >= dark.Surface.B {
		t.Fatalf("dark painted RowHover (%v) must be darker than input Surface (%v)", paintedRow, dark.Surface)
	}
	// SurfaceHover via HSL lighten(0.20) on #303031 stays close to #3a3a3c (not washed out).
	if dark.SurfaceHover.R < 55 || dark.SurfaceHover.R > 60 {
		t.Fatalf("dark SurfaceHover = %v, want ~#3a3a3c", dark.SurfaceHover)
	}
	// Built-in Light: SurfaceHover on #ffffff stays #ededed.
	light := reg.Resolve("light", ColorCustomizations{}, TokenColorCustomizations{})
	if light.SurfaceHover != mustHex("#ededed") {
		t.Fatalf("light SurfaceHover = %v, want #ededed", light.SurfaceHover)
	}
	// Explicit settings.rowHoverBackground override takes precedence.
	cc, err := ParseColorCustomizations(`{"settings.rowHoverBackground":"#252627"}`)
	if err != nil {
		t.Fatal(err)
	}
	custom := reg.Resolve("dark", cc, TokenColorCustomizations{})
	if custom.RowHover != mustHex("#252627") {
		t.Fatalf("explicit settings.rowHoverBackground = %v, want #252627", custom.RowHover)
	}
}

func TestAllEmbeddedVSCodeBuiltins(t *testing.T) {
	reg, errs := New("")
	if len(errs) > 0 {
		t.Fatalf("unexpected builtin load errors: %v", errs)
	}
	all := reg.All()
	if len(all) != 15 {
		t.Fatalf("expected 15 built-in VS Code themes, got %d", len(all))
	}
	for _, meta := range all {
		if !meta.Builtin {
			t.Fatalf("theme %q should be marked builtin", meta.ID)
		}
		res := reg.Resolve(meta.ID, ColorCustomizations{}, TokenColorCustomizations{})
		if res.IsDark != meta.IsDark {
			t.Fatalf("theme %q IsDark = %v, want %v", meta.ID, res.IsDark, meta.IsDark)
		}
		ed := res.EditorTheme()
		if !ed.Background.IsSet() || !ed.Text.IsSet() {
			t.Fatalf("theme %q missing editor background/text: bg=%v fg=%v", meta.ID, ed.Background, ed.Text)
		}
		if !ed.Tokens[editor.TokenKeyword].Color.IsSet() || !ed.Tokens[editor.TokenString].Color.IsSet() || !ed.Tokens[editor.TokenComment].Color.IsSet() {
			t.Fatalf("theme %q missing core syntax tokens: kw=%v str=%v cmt=%v",
				meta.ID, ed.Tokens[editor.TokenKeyword].Color, ed.Tokens[editor.TokenString].Color, ed.Tokens[editor.TokenComment].Color)
		}
	}
	// Verify alias lookup for VS Code include references and legacy names.
	for _, alias := range []string{"dark-modern", "mte-dark", "Dark Modern", "./dark_plus.json", "./light_plus.json"} {
		if reg.Lookup(alias) == nil {
			t.Fatalf("expected Lookup(%q) to resolve", alias)
		}
	}
	// Verify Quiet Light chrome details match VS Code: white text on #705697 status bar,
	// #EDEDF5 activity bar with #705697 icons, and #d3dbcd inactive selection.
	ql := reg.Resolve("quiet-light", ColorCustomizations{}, TokenColorCustomizations{})
	if ql.StatusBarBG != mustHex("#705697") || ql.StatusBarFG != mustHex("#ffffff") {
		t.Fatalf("quiet-light status bar = bg:%v fg:%v, want #705697 / #ffffff", ql.StatusBarBG, ql.StatusBarFG)
	}
	if ql.ActivityBarBG != mustHex("#ededf5") || ql.ActivityBarFG != mustHex("#705697") {
		t.Fatalf("quiet-light activity bar = bg:%v fg:%v, want #ededf5 / #705697", ql.ActivityBarBG, ql.ActivityBarFG)
	}
	if ql.ListInactiveSelection != mustHex("#d3dbcd") {
		t.Fatalf("quiet-light ListInactiveSelection = %v, want #d3dbcd", ql.ListInactiveSelection)
	}
	if ql.CommandCenterBG != s.RGBA(0, 0, 0, 0.05) {
		t.Fatalf("quiet-light CommandCenterBG = %v, want rgba(0,0,0,0.05)", ql.CommandCenterBG)
	}
	// Verify Abyss keeps workbench UI foreground neutral (#cccccc, not editor #6688cc)
	// and does not leak Dark Modern's #9cdcfe into variables.
	abyss := reg.Resolve("abyss", ColorCustomizations{}, TokenColorCustomizations{})
	if abyss.Foreground != mustHex("#cccccc") || abyss.EditorFG != mustHex("#6688cc") {
		t.Fatalf("abyss fg=%v editorFG=%v, want #cccccc / #6688cc", abyss.Foreground, abyss.EditorFG)
	}
	if abyss.EditorTheme().Tokens[editor.TokenVariable].Color == mustHex("#9cdcfe") {
		t.Fatal("abyss leaked Dark Modern variable color #9cdcfe")
	}
	if abyss.EditorTheme().Tokens[editor.TokenType].Color != mustHex("#9966b8") {
		t.Fatalf("abyss type color = %v, want #9966b8", abyss.EditorTheme().Tokens[editor.TokenType].Color)
	}
	if abyss.EditorTheme().Tokens[editor.TokenOperator].Color != mustHex("#225588") {
		t.Fatalf("abyss operator color = %v, want #225588", abyss.EditorTheme().Tokens[editor.TokenOperator].Color)
	}
	if abyss.UITheme().Selection != mustHex("#08286b") || abyss.EditorTheme().Selection != mustHex("#770811") {
		t.Fatalf("abyss UI selection=%v editor selection=%v, want #08286b / #770811", abyss.UITheme().Selection, abyss.EditorTheme().Selection)
	}
	if abyss.InputBorder != mustHex("#2b2b4a") {
		t.Fatalf("abyss InputBorder = %v, want #2b2b4a", abyss.InputBorder)
	}
	if abyss.SettingsModifiedIndicator != mustHex("#0c7d9d") {
		t.Fatalf("abyss SettingsModifiedIndicator = %v, want #0c7d9d", abyss.SettingsModifiedIndicator)
	}
	darkMod := reg.Resolve("dark", ColorCustomizations{}, TokenColorCustomizations{})
	if darkMod.SettingsModifiedIndicator != mustHex("#bb800966") {
		t.Fatalf("dark SettingsModifiedIndicator = %v, want #bb800966", darkMod.SettingsModifiedIndicator)
	}
	if darkMod.WarningAmber != mustHex("#e2c08d") || darkMod.Success != mustHex("#73c991") {
		t.Fatalf("darkMod git decoration colors = mod:%v add:%v, want #e2c08d / #73c991", darkMod.WarningAmber, darkMod.Success)
	}
	// Verify High Contrast Color Registry defaults.
	hcBlack := reg.Resolve("hc-black", ColorCustomizations{}, TokenColorCustomizations{})
	if hcBlack.Background != mustHex("#000000") || hcBlack.Foreground != mustHex("#ffffff") ||
		hcBlack.Border != mustHex("#6fc3df") || hcBlack.Focus != mustHex("#f38518") ||
		hcBlack.SettingsModifiedIndicator != mustHex("#00497a") {
		t.Fatalf("hc-black defaults mismatch: bg=%v fg=%v border=%v focus=%v mod=%v",
			hcBlack.Background, hcBlack.Foreground, hcBlack.Border, hcBlack.Focus, hcBlack.SettingsModifiedIndicator)
	}
	hcLight := reg.Resolve("hc-light", ColorCustomizations{}, TokenColorCustomizations{})
	if hcLight.Background != mustHex("#ffffff") || hcLight.Foreground != mustHex("#292929") ||
		hcLight.Border != mustHex("#0f4a85") || hcLight.Focus != mustHex("#006bbd") ||
		hcLight.SettingsModifiedIndicator != mustHex("#66afe0") {
		t.Fatalf("hc-light defaults mismatch: bg=%v fg=%v border=%v focus=%v mod=%v",
			hcLight.Background, hcLight.Foreground, hcLight.Border, hcLight.Focus, hcLight.SettingsModifiedIndicator)
	}
	// Verify Monokai activity badge defaults to VS Code #007acc and operators inherit keyword #f92672.
	monokai := reg.Resolve("monokai", ColorCustomizations{}, TokenColorCustomizations{})
	if monokai.ActivityBarBadgeBG != mustHex("#007acc") {
		t.Fatalf("monokai ActivityBarBadgeBG = %v, want #007acc", monokai.ActivityBarBadgeBG)
	}
	if monokai.EditorTheme().Tokens[editor.TokenType].Color != mustHex("#66d9ef") {
		t.Fatalf("monokai type color = %v, want #66d9ef", monokai.EditorTheme().Tokens[editor.TokenType].Color)
	}
	if monokai.EditorTheme().Tokens[editor.TokenOperator].Color != mustHex("#f92672") {
		t.Fatalf("monokai operator color = %v, want #f92672", monokai.EditorTheme().Tokens[editor.TokenOperator].Color)
	}
	if monokai.WarningAmber != mustHex("#e2c08d") {
		t.Fatalf("monokai git modified color = %v, want #e2c08d", monokai.WarningAmber)
	}
	// Verify input.placeholderForeground resolution and VS Code default fallback.
	lightMod := reg.Resolve("light", ColorCustomizations{}, TokenColorCustomizations{})
	if lightMod.InputPlaceholder != mustHex("#767676") {
		t.Fatalf("light InputPlaceholder = %v, want #767676", lightMod.InputPlaceholder)
	}
	if darkMod.InputPlaceholder != mustHex("#989898") {
		t.Fatalf("dark InputPlaceholder = %v, want #989898", darkMod.InputPlaceholder)
	}
	if want := ql.Foreground.Alpha(0.50); ql.InputPlaceholder != want {
		t.Fatalf("quiet-light InputPlaceholder = %v, want %v", ql.InputPlaceholder, want)
	}
	if want := hcBlack.Foreground.Alpha(0.70); hcBlack.InputPlaceholder != want {
		t.Fatalf("hc-black InputPlaceholder = %v, want %v", hcBlack.InputPlaceholder, want)
	}
}

func TestBuiltinThemesLazyLoadingAndParity(t *testing.T) {
	builtinCacheMu.Lock()
	clear(builtinCache)
	builtinCacheMu.Unlock()

	reg, errs := New("")
	if len(errs) != 0 {
		t.Fatalf("New(\"\") errors: %v", errs)
	}
	if len(reg.All()) != len(builtinMetas) {
		t.Fatalf("All() len = %d, want %d", len(reg.All()), len(builtinMetas))
	}
	builtinCacheMu.RLock()
	cachedAfterNew := len(builtinCache)
	builtinCacheMu.RUnlock()
	if cachedAfterNew != 0 {
		t.Fatalf("New + All eagerly decoded %d built-in themes", cachedAfterNew)
	}

	_ = reg.Resolve(BuiltinDarkID, ColorCustomizations{}, TokenColorCustomizations{})
	builtinCacheMu.RLock()
	cachedAfterDark := len(builtinCache)
	_, hasDark := builtinCache[BuiltinDarkID]
	builtinCacheMu.RUnlock()
	if cachedAfterDark != 1 || !hasDark {
		t.Fatalf("Resolve(dark) cached %d themes (hasDark=%v), want only dark", cachedAfterDark, hasDark)
	}

	all := Builtins()
	if len(all) != len(builtinMetas) {
		t.Fatalf("Builtins() len = %d, want %d", len(all), len(builtinMetas))
	}
	for i, f := range all {
		m := builtinMetas[i]
		if f.ID != m.ID || f.Name != m.Name || f.Type != m.Type || IsDarkType(f.Type) != m.IsDark {
			t.Fatalf("builtinMetas[%d] = %+v, builtins.json.gz = (%q, %q, %q)", i, m, f.ID, f.Name, f.Type)
		}
	}
}
