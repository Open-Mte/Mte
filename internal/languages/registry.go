// Package languages provides a layered language catalog and syntax highlighter
// registry for MTE.
//
// Resolution strictly follows this priority order (highest to lowest):
//
//	User custom overrides > MTE explicit overrides/extensions > limn > MyGo built-ins
package languages

import (
	"cmp"
	"errors"
	"fmt"
	"path"
	"slices"
	"strings"
	"sync"

	"ekesti.dev/limn"
	limnlang "ekesti.dev/limn/lang"
	"github.com/egoist/mygo/ui/editor"
)

// Source identifies which tier supplied a registered language.
type Source int

const (
	SourceMyGo Source = iota
	SourceLimn
	SourceMTE
	SourceUser
)

func (s Source) String() string {
	switch s {
	case SourceUser:
		return "user"
	case SourceMTE:
		return "mte"
	case SourceLimn:
		return "limn"
	default:
		return "mygo"
	}
}

type entry struct {
	lang          *editor.Language
	source        Source
	aliases       []string
	prefixes      []string
	lineTokenizer editor.Tokenizer
}

// Registry resolves filenames, shebangs and language names across all four tiers.
type Registry struct {
	limnReg  *limn.Registry
	layers   [4][]*entry // indexed by Source; lookup checks User -> MTE -> Limn -> MyGo
	all      []*editor.Language
	byPtr    map[*editor.Language]*entry
	loadErrs []error
}

var (
	defaultOnce sync.Once
	defaultReg  *Registry

	sharedLimnOnce sync.Once
	sharedLimnReg  *limn.Registry
)

func sharedLimn() *limn.Registry {
	sharedLimnOnce.Do(func() {
		sharedLimnReg = limnlang.All()
	})
	return sharedLimnReg
}

// Default returns the shared registry containing MTE overrides, limn
// languages, and MyGo built-ins (without reading any user config directory).
func Default() *Registry {
	defaultOnce.Do(func() {
		defaultReg, _ = New("")
	})
	return defaultReg
}

// New constructs a Registry, optionally loading Tier-1 user overrides from
// configDir (languages.json and languages/*.json). Any non-fatal user config
// errors are returned alongside the usable registry.
func New(configDir string) (*Registry, []error) {
	limnReg := sharedLimn()
	r := &Registry{
		limnReg: limnReg,
		byPtr:   make(map[*editor.Language]*entry),
	}

	// Tier 4: MyGo built-ins.
	mygoByName := make(map[string]*editor.Language)
	for _, l := range editor.Languages() {
		mygoByName[l.Name] = l
		r.addEntry(&entry{
			lang:          l,
			source:        SourceMyGo,
			lineTokenizer: l.Tokenizer,
		})
	}

	// Tier 3: limn built-in grammars (bytecode VM compiled lazily per grammar).
	for _, name := range limnReg.Names() {
		if name == "plain" {
			continue
		}
		g := limnReg.Lookup(name)
		if g == nil {
			continue
		}
		canonical := limnDisplayName(name)
		var base *editor.Language
		if mapped, ok := limnToMyGoName[name]; ok {
			canonical = mapped
			base = mygoByName[mapped]
		}
		r.addEntry(buildLimnEntry(limnReg, g, canonical, base))
	}

	// Tier 2: MTE explicit overrides and extensions.
	for _, spec := range mteOverrideSpecs() {
		e, err := buildMTEEntry(spec, limnReg, mygoByName)
		if err != nil {
			r.loadErrs = append(r.loadErrs, err)
			continue
		}
		r.addEntry(e)
	}

	// Tier 1: Optional user custom configuration overrides.
	userCfgs, userErrs := loadUserConfigs(configDir)
	r.loadErrs = append(r.loadErrs, userErrs...)
	for _, cfg := range userCfgs {
		if cfg.Disabled {
			continue
		}
		e, err := r.buildUserEntry(cfg, limnReg, mygoByName)
		if err != nil {
			r.loadErrs = append(r.loadErrs, err)
			continue
		}
		r.addEntry(e)
	}

	r.buildAll()
	return r, slices.Clone(r.loadErrs)
}

func (r *Registry) addEntry(e *entry) {
	if e == nil || e.lang == nil || e.lang.Name == "" {
		return
	}
	r.layers[e.source] = append(r.layers[e.source], e)
	r.byPtr[e.lang] = e
}

func (r *Registry) buildAll() {
	seen := make(map[string]bool)
	var out []*editor.Language
	for src := SourceUser; src >= SourceMyGo; src-- {
		for _, e := range r.layers[src] {
			key := strings.ToLower(e.lang.Name)
			if seen[key] {
				continue
			}
			seen[key] = true
			out = append(out, e.lang)
		}
	}
	slices.SortFunc(out, func(a, b *editor.Language) int {
		return cmp.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name))
	})
	r.all = out
}

// Errors returns non-fatal user configuration errors encountered when building r.
func (r *Registry) Errors() []error {
	if r == nil {
		return nil
	}
	return slices.Clone(r.loadErrs)
}

// All returns the sorted list of all deduplicated languages in r.
func (r *Registry) All() []*editor.Language {
	if r == nil {
		return Default().All()
	}
	return r.all
}

// SourceOf reports which priority tier provided lang.
func (r *Registry) SourceOf(lang *editor.Language) Source {
	if r == nil {
		return Default().SourceOf(lang)
	}
	if e, ok := r.byPtr[lang]; ok {
		return e.source
	}
	return SourceMyGo
}

// LineTokenizer returns a line-by-line editor.Tokenizer suitable for lexical
// scanning (such as symbol masking). For limn languages whose Tokenizer is an
// editor.HighlighterFunc, it returns the paired fallback line tokenizer.
func (r *Registry) LineTokenizer(lang *editor.Language) editor.Tokenizer {
	if lang == nil {
		return nil
	}
	if r == nil {
		r = Default()
	}
	if e, ok := r.byPtr[lang]; ok && e.lineTokenizer != nil {
		return e.lineTokenizer
	}
	if _, isHL := lang.Tokenizer.(editor.HighlighterFunc); !isHL && lang.Tokenizer != nil {
		return lang.Tokenizer
	}
	if fallback := editor.LanguageNamed(lang.Name); fallback != nil {
		return fallback.Tokenizer
	}
	return nil
}

// For returns the highest-priority language matching filename, or nil.
func (r *Registry) For(filename string) *editor.Language {
	if r == nil {
		return Default().For(filename)
	}
	base := path.Base(strings.ReplaceAll(filename, "\\", "/"))
	if base == "" || base == "." || base == "/" {
		return nil
	}
	ext := strings.ToLower(path.Ext(base))

	// First pass: exact filenames and filename prefixes in strict tier order.
	for src := SourceUser; src >= SourceMyGo; src-- {
		for _, e := range r.layers[src] {
			if matchFilename(e, base) {
				return e.lang
			}
		}
	}

	// Second pass: compound multi-dot extensions (e.g. .blade.php, .component.html)
	// in strict tier order before falling back to single-dot extensions.
	lowerBase := strings.ToLower(base)
	for src := SourceUser; src >= SourceMyGo; src-- {
		for _, e := range r.layers[src] {
			if matchCompoundExt(e.lang.Extensions, lowerBase) {
				return e.lang
			}
		}
	}

	// Third pass: file extension in strict tier order.
	if ext != "" {
		for src := SourceUser; src >= SourceMyGo; src-- {
			for _, e := range r.layers[src] {
				if slices.Contains(e.lang.Extensions, ext) {
					// Preserve MyGo's multi-extension template host highlighting
					// (e.g. compose.yaml.j2, notice.text.erb) when matched at MyGo tier.
					if src == SourceMyGo {
						if tmpl := editor.LanguageFor(base); tmpl != nil {
							return tmpl
						}
					}
					return e.lang
				}
			}
		}
	}
	return nil
}

// ForText returns the highest-priority language matching filename, else the
// shebang interpreter on the first line of text.
func (r *Registry) ForText(filename, text string) *editor.Language {
	if r == nil {
		return Default().ForText(filename, text)
	}
	if l := r.For(filename); l != nil {
		return l
	}
	interp := shebangInterpreter(text)
	if interp == "" {
		return nil
	}
	for src := SourceUser; src >= SourceMyGo; src-- {
		for _, e := range r.layers[src] {
			if slices.Contains(e.lang.Interpreters, interp) {
				return e.lang
			}
		}
	}
	return nil
}

// Named returns the highest-priority language matching name, alias, or
// dotless extension (case-insensitive).
func (r *Registry) Named(name string) *editor.Language {
	if r == nil {
		return Default().Named(name)
	}
	key := strings.ToLower(strings.TrimSpace(name))
	if key == "" {
		return nil
	}
	// Resolve exact name / alias / extension across tiers in strict priority order.
	if lang := r.lookupName(key); lang != nil {
		return lang
	}
	// Support MyGo's common aliases (e.g., "golang", "ts", "js", "postgres", "rs")
	// while still returning the highest-priority tier for that canonical language.
	if mygoLang := editor.LanguageNamed(key); mygoLang != nil {
		if lang := r.lookupName(strings.ToLower(mygoLang.Name)); lang != nil {
			return lang
		}
		return mygoLang
	}
	// Support limn aliases (e.g., "c++", "csharp", "shell", "latex", "verilog").
	if r.limnReg != nil {
		if g := r.limnReg.Lookup(key); g != nil && g.Name() != "plain" {
			if mapped, ok := limnToMyGoName[g.Name()]; ok {
				if lang := r.lookupName(strings.ToLower(mapped)); lang != nil {
					return lang
				}
			}
			if lang := r.lookupName(strings.ToLower(g.Name())); lang != nil {
				return lang
			}
			if lang := r.lookupName(strings.ToLower(limnDisplayName(g.Name()))); lang != nil {
				return lang
			}
		}
	}
	return nil
}

func (r *Registry) lookupName(key string) *editor.Language {
	for src := SourceUser; src >= SourceMyGo; src-- {
		for _, e := range r.layers[src] {
			if strings.ToLower(e.lang.Name) == key {
				return e.lang
			}
		}
	}
	for src := SourceUser; src >= SourceMyGo; src-- {
		for _, e := range r.layers[src] {
			for _, a := range e.aliases {
				if strings.ToLower(a) == key {
					return e.lang
				}
			}
		}
	}
	dotExt := "." + strings.TrimPrefix(key, ".")
	for src := SourceUser; src >= SourceMyGo; src-- {
		for _, e := range r.layers[src] {
			if slices.Contains(e.lang.Extensions, dotExt) {
				return e.lang
			}
		}
	}
	return nil
}

func matchCompoundExt(exts []string, lowerBase string) bool {
	for _, ext := range exts {
		if strings.Count(ext, ".") >= 2 && len(lowerBase) > len(ext) && strings.HasSuffix(lowerBase, ext) {
			return true
		}
	}
	return false
}

func matchFilename(e *entry, base string) bool {
	if slices.Contains(e.lang.Filenames, base) {
		return true
	}
	for _, p := range e.prefixes {
		if strings.HasPrefix(base, p) {
			return true
		}
	}
	return false
}

func buildLimnEntry(limnReg *limn.Registry, g *limn.Grammar, canonical string, base *editor.Language) *entry {
	lang := &editor.Language{
		Name:      canonical,
		Brackets:  stdBrackets,
		AutoClose: stdAutoClose(`"`, `'`),
	}
	var fallback editor.Tokenizer
	if base != nil {
		copied := *base
		copied.Name = canonical
		copied.Extensions = filterShadowedMyGoExts(g.Name(), base.Extensions)
		copied.Filenames = filterShadowedMyGoFiles(g.Name(), base.Filenames)
		copied.Interpreters = slices.Clone(base.Interpreters)
		lang = &copied
		fallback = base.Tokenizer
	}

	if meta, ok := limnCatalog[g.Name()]; ok {
		for _, ext := range normalizeExtensions(meta.Extensions) {
			if !slices.Contains(lang.Extensions, ext) {
				lang.Extensions = append(lang.Extensions, ext)
			}
		}
		for _, fn := range meta.Filenames {
			if fn != "" && !slices.Contains(lang.Filenames, fn) {
				lang.Filenames = append(lang.Filenames, fn)
			}
		}
		for _, interp := range normalizeLower(meta.Interpreters) {
			if !slices.Contains(lang.Interpreters, interp) {
				lang.Interpreters = append(lang.Interpreters, interp)
			}
		}
		if lang.LineComment == "" && meta.LineComment != "" {
			lang.LineComment = meta.LineComment
		}
		if lang.BlockComment == ([2]string{}) && meta.BlockComment != ([2]string{}) {
			lang.BlockComment = meta.BlockComment
		}
	}

	lang.Tokenizer = newLimnTokenizer(limnReg, g)

	aliases := make([]string, 0, 1+len(g.Aliases()))
	aliases = append(aliases, g.Name())
	for _, a := range g.Aliases() {
		if a != "" && !slices.Contains(aliases, a) {
			aliases = append(aliases, a)
		}
	}
	return &entry{
		lang:          lang,
		source:        SourceLimn,
		aliases:       aliases,
		lineTokenizer: fallback,
	}
}

func buildMTEEntry(
	spec mteOverrideSpec,
	limnReg *limn.Registry,
	mygoByName map[string]*editor.Language,
) (*entry, error) {
	lang := &editor.Language{
		Name:           spec.Name,
		Extensions:     normalizeExtensions(spec.Extensions),
		Filenames:      slices.Clone(spec.Filenames),
		Interpreters:   normalizeLower(spec.Interpreters),
		LineComment:    spec.LineComment,
		BlockComment:   spec.BlockComment,
		Brackets:       slices.Clone(spec.Brackets),
		AutoClose:      slices.Clone(spec.AutoClose),
		IncreaseIndent: spec.IncreaseIndent,
		DecreaseIndent: spec.DecreaseIndent,
		IndentScopes:   spec.IndentScopes,
		WordChars:      spec.WordChars,
		TabSize:        spec.TabSize,
		HardTabs:       spec.HardTabs,
	}

	var fallback editor.Tokenizer
	if spec.FallbackMyGo != "" {
		if base := mygoByName[spec.FallbackMyGo]; base != nil {
			fallback = base.Tokenizer
			if lang.IncreaseIndent == nil {
				lang.IncreaseIndent = base.IncreaseIndent
			}
			if lang.DecreaseIndent == nil {
				lang.DecreaseIndent = base.DecreaseIndent
			}
			if lang.Imports == nil {
				lang.Imports = base.Imports
			}
		}
	}

	var lineTok editor.Tokenizer
	switch {
	case spec.Limn != "":
		g := limnReg.Lookup(spec.Limn)
		if g == nil || g.Name() == "plain" {
			if fallback != nil {
				lang.Tokenizer = fallback
				lineTok = fallback
			} else {
				return nil, fmt.Errorf("mte override %q: limn grammar %q unavailable", spec.Name, spec.Limn)
			}
		} else {
			lang.Tokenizer = newLimnTokenizer(limnReg, g)
			lineTok = fallback
		}
	case spec.Rules != nil:
		tok, err := editor.NewLexer(*spec.Rules)
		if err != nil {
			return nil, fmt.Errorf("mte override %q: %w", spec.Name, err)
		}
		lang.Tokenizer = tok
		lineTok = tok
	default:
		lang.Tokenizer = fallback
		lineTok = fallback
	}

	return &entry{
		lang:          lang,
		source:        SourceMTE,
		aliases:       slices.Clone(spec.Aliases),
		prefixes:      slices.Clone(spec.Prefixes),
		lineTokenizer: lineTok,
	}, nil
}

func (r *Registry) buildUserEntry(
	cfg UserLanguageConfig,
	limnReg *limn.Registry,
	mygoByName map[string]*editor.Language,
) (*entry, error) {
	name := strings.TrimSpace(cfg.Name)
	if name == "" {
		return nil, errors.New("user language config missing name")
	}

	var baseEntry *entry
	if target := strings.TrimSpace(cfg.Extends); target != "" {
		if baseLang := r.Named(target); baseLang != nil {
			baseEntry = r.byPtr[baseLang]
		} else {
			return nil, fmt.Errorf("user language %q: extends unknown language %q", name, target)
		}
	} else if existing := r.Named(name); existing != nil {
		// Defining a user entry with the same name as a lower-tier language
		// inherits its unspecified fields while overriding what the user set.
		baseEntry = r.byPtr[existing]
	}

	var lang editor.Language
	var lineTok editor.Tokenizer
	var aliases, prefixes []string
	if baseEntry != nil {
		lang = *baseEntry.lang
		lang.Extensions = slices.Clone(baseEntry.lang.Extensions)
		lang.Filenames = slices.Clone(baseEntry.lang.Filenames)
		lang.Interpreters = slices.Clone(baseEntry.lang.Interpreters)
		lang.Brackets = slices.Clone(baseEntry.lang.Brackets)
		lang.AutoClose = slices.Clone(baseEntry.lang.AutoClose)
		lineTok = baseEntry.lineTokenizer
		aliases = slices.Clone(baseEntry.aliases)
		prefixes = slices.Clone(baseEntry.prefixes)
	}
	lang.Name = name

	if len(cfg.Aliases) > 0 {
		aliases = slices.Clone(cfg.Aliases)
	}
	if len(cfg.Extensions) > 0 {
		lang.Extensions = normalizeExtensions(cfg.Extensions)
	}
	if len(cfg.Filenames) > 0 {
		lang.Filenames = slices.Clone(cfg.Filenames)
	}
	if len(cfg.Prefixes) > 0 {
		prefixes = slices.Clone(cfg.Prefixes)
	}
	if len(cfg.Interpreters) > 0 {
		lang.Interpreters = normalizeLower(cfg.Interpreters)
	}
	if cfg.LineComment != "" {
		lang.LineComment = cfg.LineComment
	}
	if len(cfg.BlockComment) == 2 {
		lang.BlockComment = [2]string{cfg.BlockComment[0], cfg.BlockComment[1]}
	} else if len(cfg.BlockComment) != 0 {
		return nil, fmt.Errorf("user language %q: blockComment must have 2 elements", name)
	}
	if len(cfg.Brackets) > 0 {
		bp, err := compileUserBrackets(cfg.Brackets)
		if err != nil {
			return nil, fmt.Errorf("user language %q: %w", name, err)
		}
		lang.Brackets = bp
	}
	if len(cfg.AutoClose) > 0 {
		ac, err := compileUserBrackets(cfg.AutoClose)
		if err != nil {
			return nil, fmt.Errorf("user language %q: %w", name, err)
		}
		lang.AutoClose = ac
	}
	if cfg.IncreaseIndent != "" {
		re, err := compileOptionalRegexp(cfg.IncreaseIndent)
		if err != nil {
			return nil, fmt.Errorf("user language %q increaseIndent: %w", name, err)
		}
		lang.IncreaseIndent = re
	}
	if cfg.DecreaseIndent != "" {
		re, err := compileOptionalRegexp(cfg.DecreaseIndent)
		if err != nil {
			return nil, fmt.Errorf("user language %q decreaseIndent: %w", name, err)
		}
		lang.DecreaseIndent = re
	}
	if cfg.IndentScopes != nil {
		lang.IndentScopes = *cfg.IndentScopes
	}
	if cfg.WordChars != "" {
		lang.WordChars = cfg.WordChars
	}
	if cfg.TabSize > 0 {
		lang.TabSize = cfg.TabSize
	}
	if cfg.HardTabs != nil {
		lang.HardTabs = *cfg.HardTabs
	}

	switch {
	case cfg.Rules != nil:
		tok, err := compileUserLexerRules(cfg.Rules)
		if err != nil {
			return nil, fmt.Errorf("user language %q rules: %w", name, err)
		}
		lang.Tokenizer = tok
		lineTok = tok
	case strings.TrimSpace(cfg.Limn) != "":
		g := limnReg.Lookup(strings.ToLower(strings.TrimSpace(cfg.Limn)))
		if g == nil || g.Name() == "plain" {
			return nil, fmt.Errorf("user language %q: unknown limn grammar %q", name, cfg.Limn)
		}
		fallback := lineTok
		if fallback == nil {
			if mygoLang := mygoByName[name]; mygoLang != nil {
				fallback = mygoLang.Tokenizer
			}
		}
		lang.Tokenizer = newLimnTokenizer(limnReg, g)
		lineTok = fallback
	}

	return &entry{
		lang:          &lang,
		source:        SourceUser,
		aliases:       aliases,
		prefixes:      prefixes,
		lineTokenizer: lineTok,
	}, nil
}

func normalizeExtensions(exts []string) []string {
	out := make([]string, 0, len(exts))
	for _, e := range exts {
		e = strings.ToLower(strings.TrimSpace(e))
		if e == "" {
			continue
		}
		if !strings.HasPrefix(e, ".") {
			e = "." + e
		}
		if !slices.Contains(out, e) {
			out = append(out, e)
		}
	}
	return out
}

func normalizeLower(items []string) []string {
	out := make([]string, 0, len(items))
	for _, s := range items {
		s = strings.ToLower(strings.TrimSpace(s))
		if s != "" && !slices.Contains(out, s) {
			out = append(out, s)
		}
	}
	return out
}

func shebangInterpreter(text string) string {
	line, ok := strings.CutPrefix(text, "#!")
	if !ok {
		return ""
	}
	if i := strings.IndexByte(line, '\n'); i >= 0 {
		line = line[:i]
	}
	fields := strings.Fields(line)
	if len(fields) == 0 {
		return ""
	}
	name := path.Base(fields[0])
	if name == "env" {
		name = ""
		for _, f := range fields[1:] {
			if !strings.HasPrefix(f, "-") && !strings.Contains(f, "=") {
				name = path.Base(f)
				break
			}
		}
	}
	return strings.ToLower(strings.TrimRight(name, "0123456789."))
}
