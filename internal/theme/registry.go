package theme

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui/editor"
)

const maxThemeFileBytes = 256 << 10 // 256 KiB

// Registry holds MTE's built-in themes (loaded lazily on demand) and any user
// themes loaded from <configDir>/themes/*.json.
type Registry struct {
	order   []string
	metas   map[string]Meta
	files   map[string]File
	builtin map[string]bool
}

// New constructs a Registry with built-in light and dark themes plus any
// valid theme JSON files found in <configDir>/themes/*.json.
func New(configDir string) (*Registry, []error) {
	reg := &Registry{
		order:   make([]string, 0, len(builtinMetas)),
		metas:   make(map[string]Meta, len(builtinMetas)),
		files:   make(map[string]File),
		builtin: make(map[string]bool, len(builtinMetas)),
	}
	for _, m := range builtinMetas {
		reg.order = append(reg.order, m.ID)
		reg.metas[m.ID] = m
		reg.builtin[m.ID] = true
	}
	if strings.TrimSpace(configDir) == "" {
		return reg, nil
	}
	subDir := filepath.Join(configDir, "themes")
	entries, err := os.ReadDir(subDir)
	if err != nil {
		if os.IsNotExist(err) {
			return reg, nil
		}
		return reg, []error{fmt.Errorf("themes: %w", err)}
	}
	var paths []string
	for _, e := range entries {
		if e.IsDir() || !strings.EqualFold(filepath.Ext(e.Name()), ".json") {
			continue
		}
		paths = append(paths, filepath.Join(subDir, e.Name()))
	}
	slices.Sort(paths)
	var errs []error
	for _, p := range paths {
		f, err := readThemeFile(p)
		if err != nil {
			errs = append(errs, err)
			continue
		}
		reg.Register(f)
	}
	return reg, errs
}

func readThemeFile(path string) (File, error) {
	file, err := os.Open(path)
	if err != nil {
		return File{}, fmt.Errorf("%s: %w", filepath.Base(path), err)
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, maxThemeFileBytes+1))
	if err != nil {
		return File{}, fmt.Errorf("%s: %w", filepath.Base(path), err)
	}
	if len(data) > maxThemeFileBytes {
		return File{}, fmt.Errorf("%s: exceeds %d byte limit", filepath.Base(path), maxThemeFileBytes)
	}
	f, err := ParseFile(data)
	if err != nil {
		return File{}, fmt.Errorf("%s: %w", filepath.Base(path), err)
	}
	stem := strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))
	if strings.TrimSpace(f.ID) == "" {
		f.ID = stem
	}
	if strings.TrimSpace(f.Name) == "" {
		f.Name = f.ID
	}
	if f.Type == "" {
		f.Type = TypeDark
	}
	return f, nil
}

// Register adds or overrides a theme in the registry.
func (r *Registry) Register(f File) {
	if strings.TrimSpace(f.ID) == "" {
		return
	}
	if strings.TrimSpace(f.Name) == "" {
		f.Name = f.ID
	}
	if f.Type == "" {
		f.Type = TypeDark
	}
	if _, exists := r.metas[f.ID]; !exists {
		r.order = append(r.order, f.ID)
	}
	r.metas[f.ID] = Meta{
		ID:      f.ID,
		Name:    f.Name,
		Type:    f.Type,
		IsDark:  IsDarkType(f.Type),
		Builtin: r.builtin[f.ID],
	}
	r.files[f.ID] = f
}

// All returns metadata for every registered theme in deterministic order.
func (r *Registry) All() []Meta {
	if r == nil {
		return nil
	}
	out := make([]Meta, 0, len(r.order))
	for _, id := range r.order {
		out = append(out, r.metas[id])
	}
	return out
}

// Custom returns metadata for user-defined (non-builtin) themes.
func (r *Registry) Custom() []Meta {
	if r == nil {
		return nil
	}
	var out []Meta
	for _, id := range r.order {
		if r.builtin[id] {
			continue
		}
		m := r.metas[id]
		m.Builtin = false
		out = append(out, m)
	}
	return out
}

func (r *Registry) fileForID(id string) *File {
	if f, ok := r.files[id]; ok {
		return &f
	}
	if r.builtin[id] {
		if f, ok := loadBuiltin(id); ok {
			return &f
		}
	}
	return nil
}

// Lookup finds a theme by ID (exact or case-insensitive) or Name (case-insensitive).
func (r *Registry) Lookup(idOrName string) *File {
	if r == nil {
		return nil
	}
	q := strings.TrimSpace(idOrName)
	if q == "" {
		return nil
	}
	if f := r.fileForID(q); f != nil {
		return f
	}
	// Accept legacy and VS Code include aliases for built-ins.
	norm := strings.ToLower(q)
	norm = strings.TrimPrefix(norm, "./")
	norm = strings.TrimSuffix(norm, ".json")
	norm = strings.ReplaceAll(norm, "_", "-")
	switch norm {
	case "mte-light", "light-modern", "light-plus", "light-vs":
		if f := r.fileForID(BuiltinLightID); f != nil {
			return f
		}
	case "mte-dark", "dark-modern", "dark-plus", "dark-vs":
		if f := r.fileForID(BuiltinDarkID); f != nil {
			return f
		}
	}
	for _, id := range r.order {
		m := r.metas[id]
		if strings.EqualFold(m.ID, q) || strings.EqualFold(m.ID, norm) || strings.EqualFold(m.Name, q) {
			return r.fileForID(id)
		}
	}
	return nil
}

// Resolve resolves theme idOrName, walking its extends chain, applying color and
// token customizations, and deriving all missing colors. Falls back to built-in
// dark or light if idOrName is not found.
func (r *Registry) Resolve(idOrName string, colorCustom ColorCustomizations, tokenCustom TokenColorCustomizations) *Resolved {
	if r == nil {
		r, _ = New("")
	}
	target := r.Lookup(idOrName)
	if target == nil {
		target = r.Lookup(BuiltinDarkID)
	}

	// Build extends chain from root ancestor -> target, guarding against cycles.
	chain := r.resolveChain(*target)
	typ := target.Type
	if typ == "" {
		for i := len(chain) - 1; i >= 0; i-- {
			if chain[i].Type != "" {
				typ = chain[i].Type
				break
			}
		}
	}
	if typ == "" {
		typ = TypeDark
	}
	dark := IsDarkType(typ)

	// Only pre-seed syntax tokens from the default built-in theme when the
	// theme chain does not supply its own TextMate tokenColors rules (e.g. a
	// minimal custom theme that only overrides colors or a few token slots).
	// Full TextMate themes (Monokai, Abyss, Solarized, etc.) intentionally leave
	// some scopes uncolored so they inherit editor.foreground instead of Dark+.
	var baseEditor editor.Theme
	hasTextMateRules := false
	for _, f := range chain {
		if len(f.TokenColors.Rules) > 0 {
			hasTextMateRules = true
			break
		}
	}
	if !hasTextMateRules {
		baseID := BuiltinLightID
		if dark {
			baseID = BuiltinDarkID
		}
		if baseTheme := r.Lookup(baseID); baseTheme != nil {
			baseBest := make([]int, len(baseEditor.Tokens))
			for _, bf := range r.resolveChain(*baseTheme) {
				applyTokenColorsScored(baseEditor.Tokens[:], bf.TokenColors, baseBest)
				applySemanticTokenColors(baseEditor.Tokens[:], bf.SemanticTokenColors)
			}
		}
	}

	mergedColors := make(map[string]s.Color)
	semHighlight := true
	chainBest := make([]int, len(baseEditor.Tokens))
	for _, f := range chain {
		if f.SemanticHighlighting != nil {
			semHighlight = *f.SemanticHighlighting
		}
		for k, hex := range f.Colors {
			if c, err := ParseColor(hex); err == nil && c.IsSet() {
				mergedColors[k] = c
			}
		}
		applyTokenColorsScored(baseEditor.Tokens[:], f.TokenColors, chainBest)
		if semHighlight {
			applySemanticTokenColors(baseEditor.Tokens[:], f.SemanticTokenColors)
		}
	}
	// In TextMate, keyword.operator inherits keyword when no explicit operator
	// rule is defined (e.g. Monokai #F92672, Abyss #225588).
	if hasTextMateRules && !baseEditor.Tokens[editor.TokenOperator].Color.IsSet() && baseEditor.Tokens[editor.TokenKeyword].Color.IsSet() {
		baseEditor.Tokens[editor.TokenOperator].Color = baseEditor.Tokens[editor.TokenKeyword].Color
	}

	// Apply settings.json overrides (global + "[Theme Name]" / "[id]").
	for k, hex := range colorCustom.MergeFor(target.ID, target.Name) {
		if c, err := ParseColor(hex); err == nil && c.IsSet() {
			mergedColors[k] = c
		}
	}
	tokOverrides := tokenCustom.MergeFor(target.ID, target.Name)
	if len(tokOverrides.Rules) > 0 || len(tokOverrides.Map) > 0 {
		applyTokenColors(baseEditor.Tokens[:], TokenColorsField{
			Map:   tokOverrides.Map,
			Rules: tokOverrides.Rules,
		})
	}

	return resolveFromMerged(target.ID, target.Name, typ, semHighlight, mergedColors, baseEditor.Tokens[:])
}

func (r *Registry) resolveChain(leaf File) []File {
	var rev []File
	seen := map[string]bool{}
	cur := leaf
	for {
		key := strings.ToLower(cur.ID)
		if key != "" && seen[key] {
			break
		}
		if key != "" {
			seen[key] = true
		}
		rev = append(rev, cur)
		parentRef := strings.TrimSpace(cur.Extends)
		if parentRef == "" {
			parentRef = strings.TrimSpace(cur.Include)
		}
		if parentRef == "" {
			break
		}
		parent := r.Lookup(parentRef)
		if parent == nil {
			break
		}
		cur = *parent
	}
	slices.Reverse(rev)
	return rev
}
