package theme

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
)

const (
	TypeDark    = "dark"
	TypeLight   = "light"
	TypeHCDark  = "hcDark"
	TypeHCLight = "hcLight"
)

// IsDarkType reports whether a VS Code / MTE theme type represents dark polarity.
func IsDarkType(t string) bool {
	switch strings.ToLower(strings.TrimSpace(t)) {
	case "light", "vs", "hclight", "hc-light":
		return false
	default:
		return true
	}
}

// NormalizeType normalizes a theme type string, returning ("", false) if invalid.
func NormalizeType(t string) (string, bool) {
	switch strings.ToLower(strings.TrimSpace(t)) {
	case "", "dark", "vs-dark":
		return TypeDark, true
	case "light", "vs":
		return TypeLight, true
	case "hcdark", "hc-dark", "hc-black", "hc":
		return TypeHCDark, true
	case "hclight", "hc-light":
		return TypeHCLight, true
	default:
		return "", false
	}
}

// File is the MTE standard theme JSON representation, aligned with VS Code's
// top-level schema while also accepting MTE's concise object form for tokenColors.
type File struct {
	ID                   string                    `json:"id,omitempty"`
	Name                 string                    `json:"name"`
	Type                 string                    `json:"type"`
	SemanticHighlighting *bool                     `json:"semanticHighlighting,omitempty"`
	Extends              string                    `json:"extends,omitempty"`
	Include              string                    `json:"include,omitempty"`
	Colors               map[string]string         `json:"colors,omitempty"`
	TokenColors          TokenColorsField          `json:"tokenColors,omitempty"`
	SemanticTokenColors  map[string]TokenStyleSpec `json:"semanticTokenColors,omitempty"`
}

// Meta summarizes a registered theme for menus, pickers, and settings.
type Meta struct {
	ID      string
	Name    string
	Type    string
	IsDark  bool
	Builtin bool
}

// TokenStyleSpec describes the color and text decoration for a syntax token.
// In JSON it accepts either a color string ("#569cd6") or an object
// ({"foreground": "#569cd6", "fontStyle": "bold italic"}).
type TokenStyleSpec struct {
	Foreground    string `json:"foreground,omitempty"`
	Color         string `json:"color,omitempty"` // alias for foreground
	FontStyle     *string `json:"fontStyle,omitempty"`
	Bold          *bool  `json:"bold,omitempty"`
	Italic        *bool  `json:"italic,omitempty"`
	Underline     *bool  `json:"underline,omitempty"`
	Strikethrough *bool  `json:"strikethrough,omitempty"`
}

func (ts *TokenStyleSpec) colorHex() string {
	if s := strings.TrimSpace(ts.Foreground); s != "" {
		return s
	}
	return strings.TrimSpace(ts.Color)
}

func (ts *TokenStyleSpec) UnmarshalJSON(data []byte) error {
	trimmed := bytes.TrimSpace(data)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		*ts = TokenStyleSpec{}
		return nil
	}
	if trimmed[0] == '"' {
		var hex string
		if err := json.Unmarshal(trimmed, &hex); err != nil {
			return err
		}
		*ts = TokenStyleSpec{Foreground: hex}
		return nil
	}
	type alias TokenStyleSpec
	var raw alias
	if err := json.Unmarshal(trimmed, &raw); err != nil {
		return err
	}
	*ts = TokenStyleSpec(raw)
	return nil
}

// ScopeList unmarshals a VS Code TextMate scope field, which may be a
// comma-separated string or an array of strings.
type ScopeList []string

func (sl *ScopeList) UnmarshalJSON(data []byte) error {
	trimmed := bytes.TrimSpace(data)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		*sl = nil
		return nil
	}
	if trimmed[0] == '"' {
		var single string
		if err := json.Unmarshal(trimmed, &single); err != nil {
			return err
		}
		var out []string
		for _, part := range strings.Split(single, ",") {
			if p := strings.TrimSpace(part); p != "" {
				out = append(out, p)
			}
		}
		*sl = out
		return nil
	}
	var list []string
	if err := json.Unmarshal(trimmed, &list); err != nil {
		return err
	}
	out := make([]string, 0, len(list))
	for _, entry := range list {
		for _, part := range strings.Split(entry, ",") {
			if p := strings.TrimSpace(part); p != "" {
				out = append(out, p)
			}
		}
	}
	*sl = out
	return nil
}

// TokenColorRule is a VS Code TextMate tokenColors rule entry.
type TokenColorRule struct {
	Name     string         `json:"name,omitempty"`
	Scope    ScopeList      `json:"scope,omitempty"`
	Settings TokenStyleSpec `json:"settings,omitempty"`
}

// TokenColorsField accepts either MTE's concise object map (tokenKind -> style)
// or VS Code's standard array of TextMate rules.
type TokenColorsField struct {
	Map   map[string]TokenStyleSpec
	Rules []TokenColorRule
}

func (tc *TokenColorsField) UnmarshalJSON(data []byte) error {
	trimmed := bytes.TrimSpace(data)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		*tc = TokenColorsField{}
		return nil
	}
	switch trimmed[0] {
	case '{':
		var m map[string]TokenStyleSpec
		if err := json.Unmarshal(trimmed, &m); err != nil {
			return err
		}
		*tc = TokenColorsField{Map: m}
		return nil
	case '[':
		var rules []TokenColorRule
		if err := json.Unmarshal(trimmed, &rules); err != nil {
			return err
		}
		*tc = TokenColorsField{Rules: rules}
		return nil
	default:
		return errors.New("tokenColors must be an object or array")
	}
}

// ParseFile parses a theme JSON/JSONC document and validates its basic fields.
func ParseFile(data []byte) (File, error) {
	clean := stripJSONC(data)
	if len(bytes.TrimSpace(clean)) == 0 {
		return File{}, errors.New("empty theme file")
	}
	var f File
	if err := json.Unmarshal(clean, &f); err != nil {
		return File{}, err
	}
	if f.Type != "" {
		norm, ok := NormalizeType(f.Type)
		if !ok {
			return File{}, fmt.Errorf("unknown theme type %q", f.Type)
		}
		f.Type = norm
	}
	return f, nil
}

// ColorCustomizations represents VS Code-style workbench.colorCustomizations,
// with global keys and optional "[Theme Name]" scoped blocks.
type ColorCustomizations struct {
	Global map[string]string
	Scoped map[string]map[string]string
}

// ParseColorCustomizations parses a JSON object containing global color overrides
// and optional "[Theme]" scoped override objects.
func ParseColorCustomizations(raw string) (ColorCustomizations, error) {
	if strings.TrimSpace(raw) == "" {
		return ColorCustomizations{}, nil
	}
	var top map[string]json.RawMessage
	if err := json.Unmarshal(stripJSONC([]byte(raw)), &top); err != nil || top == nil {
		return ColorCustomizations{}, errors.New("colorCustomizations must be a JSON object")
	}
	out := ColorCustomizations{}
	for k, v := range top {
		if scopeName, ok := parseThemeScopeKey(k); ok {
			var sub map[string]string
			if err := json.Unmarshal(v, &sub); err != nil || sub == nil {
				return ColorCustomizations{}, fmt.Errorf("colorCustomizations[%q] must be a string map", k)
			}
			for ck, cv := range sub {
				if strings.TrimSpace(cv) != "" {
					if _, err := ParseColor(cv); err != nil {
						return ColorCustomizations{}, fmt.Errorf("colorCustomizations[%q][%q]: %w", k, ck, err)
					}
				}
			}
			if out.Scoped == nil {
				out.Scoped = make(map[string]map[string]string)
			}
			out.Scoped[scopeName] = sub
			continue
		}
		var cv string
		if err := json.Unmarshal(v, &cv); err != nil {
			return ColorCustomizations{}, fmt.Errorf("colorCustomizations[%q] must be a color string", k)
		}
		if strings.TrimSpace(cv) != "" {
			if _, err := ParseColor(cv); err != nil {
				return ColorCustomizations{}, fmt.Errorf("colorCustomizations[%q]: %w", k, err)
			}
		}
		if out.Global == nil {
			out.Global = make(map[string]string)
		}
		out.Global[k] = cv
	}
	return out, nil
}

// MergeFor returns the effective color overrides for a theme with id and name.
func (c ColorCustomizations) MergeFor(id, name string) map[string]string {
	if len(c.Global) == 0 && len(c.Scoped) == 0 {
		return nil
	}
	out := make(map[string]string, len(c.Global))
	for k, v := range c.Global {
		if strings.TrimSpace(v) != "" {
			out[k] = v
		}
	}
	for scope, sub := range c.Scoped {
		if matchesThemeScope(scope, id, name) {
			for k, v := range sub {
				if strings.TrimSpace(v) != "" {
					out[k] = v
				}
			}
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

// TokenCustomizationSet holds token color overrides from editor.tokenColorCustomizations.
type TokenCustomizationSet struct {
	Map   map[string]TokenStyleSpec
	Rules []TokenColorRule
}

// TokenColorCustomizations represents editor.tokenColorCustomizations, supporting
// MTE's 25 token keys, VS Code's shorthand keys (comments/strings/keywords/...),
// textMateRules arrays, and "[Theme]" scoped overrides.
type TokenColorCustomizations struct {
	Global TokenCustomizationSet
	Scoped map[string]TokenCustomizationSet
}

// ParseTokenColorCustomizations parses a JSON object for editor.tokenColorCustomizations.
func ParseTokenColorCustomizations(raw string) (TokenColorCustomizations, error) {
	if strings.TrimSpace(raw) == "" {
		return TokenColorCustomizations{}, nil
	}
	var top map[string]json.RawMessage
	if err := json.Unmarshal(stripJSONC([]byte(raw)), &top); err != nil || top == nil {
		return TokenColorCustomizations{}, errors.New("tokenColorCustomizations must be a JSON object")
	}
	var out TokenColorCustomizations
	for k, v := range top {
		if scopeName, ok := parseThemeScopeKey(k); ok {
			var sub map[string]json.RawMessage
			if err := json.Unmarshal(v, &sub); err != nil || sub == nil {
				return TokenColorCustomizations{}, fmt.Errorf("tokenColorCustomizations[%q] must be an object", k)
			}
			set, err := parseTokenCustomizationMap(sub)
			if err != nil {
				return TokenColorCustomizations{}, fmt.Errorf("tokenColorCustomizations[%q]: %w", k, err)
			}
			if out.Scoped == nil {
				out.Scoped = make(map[string]TokenCustomizationSet)
			}
			out.Scoped[scopeName] = set
			continue
		}
		if err := applyTokenCustomizationEntry(&out.Global, k, v); err != nil {
			return TokenColorCustomizations{}, fmt.Errorf("tokenColorCustomizations[%q]: %w", k, err)
		}
	}
	return out, nil
}

func parseTokenCustomizationMap(m map[string]json.RawMessage) (TokenCustomizationSet, error) {
	var set TokenCustomizationSet
	for k, v := range m {
		if err := applyTokenCustomizationEntry(&set, k, v); err != nil {
			return TokenCustomizationSet{}, fmt.Errorf("%q: %w", k, err)
		}
	}
	return set, nil
}

func applyTokenCustomizationEntry(dst *TokenCustomizationSet, key string, val json.RawMessage) error {
	if key == "textMateRules" {
		var rules []TokenColorRule
		if err := json.Unmarshal(val, &rules); err != nil {
			return err
		}
		dst.Rules = append(dst.Rules, rules...)
		return nil
	}
	var spec TokenStyleSpec
	if err := json.Unmarshal(val, &spec); err != nil {
		return err
	}
	if hex := spec.colorHex(); hex != "" {
		if _, err := ParseColor(hex); err != nil {
			return err
		}
	}
	if dst.Map == nil {
		dst.Map = make(map[string]TokenStyleSpec)
	}
	dst.Map[key] = spec
	return nil
}

// MergeFor returns effective token overrides for a theme with id and name.
func (c TokenColorCustomizations) MergeFor(id, name string) TokenCustomizationSet {
	var out TokenCustomizationSet
	mergeSet := func(src TokenCustomizationSet) {
		if len(src.Rules) > 0 {
			out.Rules = append(out.Rules, src.Rules...)
		}
		if len(src.Map) > 0 {
			if out.Map == nil {
				out.Map = make(map[string]TokenStyleSpec, len(src.Map))
			}
			for k, v := range src.Map {
				out.Map[k] = v
			}
		}
	}
	mergeSet(c.Global)
	for scope, sub := range c.Scoped {
		if matchesThemeScope(scope, id, name) {
			mergeSet(sub)
		}
	}
	return out
}

func parseThemeScopeKey(k string) (string, bool) {
	if len(k) >= 3 && k[0] == '[' && k[len(k)-1] == ']' {
		inner := strings.TrimSpace(k[1 : len(k)-1])
		return inner, inner != ""
	}
	return "", false
}

func matchesThemeScope(scope, id, name string) bool {
	if scope == "*" {
		return true
	}
	if id != "" && strings.EqualFold(scope, id) {
		return true
	}
	if name != "" && strings.EqualFold(scope, name) {
		return true
	}
	return false
}
