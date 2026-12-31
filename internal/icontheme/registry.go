package icontheme

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"sync"
)

const (
	maxManifestBytes  = 4 << 20  // 4 MiB for package.json / icon-theme JSON
	maxArchiveBytes   = 64 << 20 // 64 MiB cap for external .vsix / .zip archives
	materialJSONInZip = "dist/material-icons.json"
)

type sourceKind int

const (
	sourceBuiltinZip sourceKind = iota
	sourceExternalDir
	sourceExternalZip
)

type entrySource struct {
	kind        sourceKind
	dirOrFile   string // filesystem path for external dir or archive
	jsonRelPath string // fs.FS-relative path to theme JSON
}

// Registry discovers and lazily loads built-in and user-installed VS Code file
// icon themes from <configDir>/icon-themes/.
type Registry struct {
	configDir   string
	materialZip []byte

	order   []string
	metas   map[string]Meta
	sources map[string]entrySource

	mu     sync.RWMutex
	loaded map[string]*Theme
}

// New constructs a Registry with the three built-in file icon themes
// (Material Icon Theme, Minimal, None) plus any valid VS Code icon theme
// extensions (.vsix, .zip, or unpacked folders) found in <configDir>/icon-themes/.
func New(configDir string, materialZip []byte) (*Registry, []error) {
	reg := &Registry{
		configDir:   strings.TrimSpace(configDir),
		materialZip: materialZip,
		order:       make([]string, 0, 8),
		metas:       make(map[string]Meta, 8),
		sources:     make(map[string]entrySource, 8),
		loaded:      make(map[string]*Theme, 4),
	}

	if len(materialZip) > 0 {
		reg.addBuiltin(Meta{
			ID:      BuiltinMaterialID,
			Label:   "Material Icon Theme",
			Kind:    KindTheme,
			Builtin: true,
		}, entrySource{
			kind:        sourceBuiltinZip,
			jsonRelPath: materialJSONInZip,
		})
	}
	reg.addBuiltin(Meta{
		ID:      BuiltinMinimalID,
		Label:   "Minimal (Codicons)",
		Kind:    KindMinimal,
		Builtin: true,
	}, entrySource{})
	reg.addBuiltin(Meta{
		ID:      BuiltinNoneID,
		Label:   "None",
		Kind:    KindNone,
		Builtin: true,
	}, entrySource{})

	if reg.configDir == "" {
		return reg, nil
	}
	errs := reg.scanDir(filepath.Join(reg.configDir, DirName))
	return reg, errs
}

func (r *Registry) addBuiltin(m Meta, src entrySource) {
	r.order = append(r.order, m.ID)
	r.metas[m.ID] = m
	if m.Kind == KindTheme {
		r.sources[m.ID] = src
	}
}

// Dir returns the user custom icon themes directory (<configDir>/icon-themes),
// or "" if no configDir was configured.
func (r *Registry) Dir() string {
	if r == nil || r.configDir == "" {
		return ""
	}
	return filepath.Join(r.configDir, DirName)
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

// Custom returns metadata for user-installed (non-builtin) icon themes.
func (r *Registry) Custom() []Meta {
	if r == nil {
		return nil
	}
	var out []Meta
	for _, id := range r.order {
		m := r.metas[id]
		if m.Builtin {
			continue
		}
		out = append(out, m)
	}
	return out
}

// Lookup finds a theme by exact ID, case-insensitive ID, or case-insensitive label.
func (r *Registry) Lookup(idOrLabel string) (Meta, bool) {
	if r == nil {
		return Meta{}, false
	}
	key := strings.TrimSpace(idOrLabel)
	if key == "" {
		return Meta{}, false
	}
	if m, ok := r.metas[key]; ok {
		return m, true
	}
	for _, id := range r.order {
		if strings.EqualFold(id, key) {
			return r.metas[id], true
		}
	}
	for _, id := range r.order {
		if m := r.metas[id]; strings.EqualFold(m.Label, key) {
			return m, true
		}
	}
	return Meta{}, false
}

// Load returns the loaded *Theme and its Meta for the given ID or label.
// For KindNone and KindMinimal, the returned *Theme is nil and err is nil.
// If the ID is unknown, Load falls back to DefaultID (or Minimal if materialZip
// is absent) and returns that Meta with a non-nil error.
func (r *Registry) Load(idOrLabel string) (*Theme, Meta, error) {
	if r == nil {
		return nil, Meta{ID: BuiltinMinimalID, Label: "Minimal (Codicons)", Kind: KindMinimal, Builtin: true}, nil
	}
	meta, ok := r.Lookup(idOrLabel)
	if !ok {
		fallback, _ := r.Lookup(DefaultID)
		if fallback.ID == "" {
			fallback, _ = r.Lookup(BuiltinMinimalID)
		}
		t, _, _ := r.loadMeta(fallback)
		return t, fallback, fmt.Errorf("unknown icon theme %q", idOrLabel)
	}
	return r.loadMeta(meta)
}

func (r *Registry) loadMeta(meta Meta) (*Theme, Meta, error) {
	if meta.Kind != KindTheme {
		return nil, meta, nil
	}
	r.mu.RLock()
	cached := r.loaded[meta.ID]
	r.mu.RUnlock()
	if cached != nil {
		return cached, meta, nil
	}

	src, ok := r.sources[meta.ID]
	if !ok {
		return nil, meta, fmt.Errorf("icon theme %q: missing asset source", meta.ID)
	}
	loaded, err := r.openTheme(meta, src)
	if err != nil {
		return nil, meta, err
	}

	r.mu.Lock()
	if existing := r.loaded[meta.ID]; existing != nil {
		r.mu.Unlock()
		return existing, meta, nil
	}
	r.loaded[meta.ID] = loaded
	r.mu.Unlock()
	return loaded, meta, nil
}

func (r *Registry) openTheme(meta Meta, src entrySource) (*Theme, error) {
	var fsys fs.FS
	switch src.kind {
	case sourceBuiltinZip:
		zr, err := zip.NewReader(bytes.NewReader(r.materialZip), int64(len(r.materialZip)))
		if err != nil {
			return nil, fmt.Errorf("icon theme %q: %w", meta.ID, err)
		}
		fsys = zr
	case sourceExternalDir:
		fsys = os.DirFS(src.dirOrFile)
	case sourceExternalZip:
		data, err := readBoundedFile(src.dirOrFile, maxArchiveBytes)
		if err != nil {
			return nil, fmt.Errorf("icon theme %q: %w", meta.ID, err)
		}
		zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
		if err != nil {
			return nil, fmt.Errorf("icon theme %q: %w", meta.ID, err)
		}
		fsys = zr
	default:
		return nil, fmt.Errorf("icon theme %q: unsupported source", meta.ID)
	}

	raw, err := readBoundedFS(fsys, src.jsonRelPath, maxManifestBytes)
	if err != nil {
		return nil, fmt.Errorf("icon theme %q: read %s: %w", meta.ID, src.jsonRelPath, err)
	}
	tf, err := ParseFile(raw)
	if err != nil {
		return nil, fmt.Errorf("icon theme %q: %w", meta.ID, err)
	}
	return NewTheme(meta, tf, fsys, path.Dir(src.jsonRelPath))
}

func (r *Registry) registerCustom(m Meta, src entrySource) {
	m.ID = strings.TrimSpace(m.ID)
	if m.ID == "" {
		return
	}
	// Never let custom files shadow "none" or "minimal".
	if strings.EqualFold(m.ID, BuiltinNoneID) || strings.EqualFold(m.ID, BuiltinMinimalID) {
		return
	}
	if strings.TrimSpace(m.Label) == "" {
		m.Label = m.ID
	}
	m.Kind = KindTheme
	m.Builtin = false
	if _, exists := r.metas[m.ID]; !exists {
		r.order = append(r.order, m.ID)
	}
	r.metas[m.ID] = m
	r.sources[m.ID] = src
}

func (r *Registry) scanDir(dir string) []error {
	entries, err := os.ReadDir(dir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return []error{fmt.Errorf("icon-themes: %w", err)}
	}
	var names []string
	for _, e := range entries {
		name := e.Name()
		if strings.HasPrefix(name, ".") {
			continue
		}
		names = append(names, name)
	}
	slices.Sort(names)

	var errs []error
	for _, name := range names {
		full := filepath.Join(dir, name)
		info, err := os.Stat(full)
		if err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", name, err))
			continue
		}
		if info.IsDir() {
			if err := r.scanExtensionFS(os.DirFS(full), sourceExternalDir, full, name); err != nil {
				errs = append(errs, err)
			}
			continue
		}
		ext := strings.ToLower(filepath.Ext(name))
		if ext == ".vsix" || ext == ".zip" {
			if err := r.scanArchive(full, name); err != nil {
				errs = append(errs, err)
			}
		}
	}
	return errs
}

func (r *Registry) scanArchive(fullPath, displayName string) error {
	zr, err := zip.OpenReader(fullPath)
	if err != nil {
		return fmt.Errorf("%s: %w", displayName, err)
	}
	defer zr.Close()
	return r.scanExtensionFS(&zr.Reader, sourceExternalZip, fullPath, displayName)
}

type extensionPackageJSON struct {
	Name        string `json:"name"`
	DisplayName string `json:"displayName"`
	Contributes struct {
		IconThemes []struct {
			ID    string `json:"id"`
			Label string `json:"label"`
			Path  string `json:"path"`
		} `json:"iconThemes"`
	} `json:"contributes"`
}

func (r *Registry) scanExtensionFS(fsys fs.FS, kind sourceKind, sourcePath, displayName string) error {
	// 1. Standard VS Code extension layout: extension/package.json (in .vsix) or package.json.
	for _, pkgPath := range []string{"extension/package.json", "package.json"} {
		data, err := readBoundedFS(fsys, pkgPath, maxManifestBytes)
		if err != nil {
			continue
		}
		var pkg extensionPackageJSON
		if err := json.Unmarshal(stripJSONC(data), &pkg); err != nil {
			return fmt.Errorf("%s: parse %s: %w", displayName, pkgPath, err)
		}
		if len(pkg.Contributes.IconThemes) == 0 {
			return fmt.Errorf("%s: %s declares no contributes.iconThemes", displayName, pkgPath)
		}
		pkgDir := path.Dir(pkgPath)
		nls := loadPackageNLS(fsys, pkgDir)

		var firstErr error
		registered := 0
		for _, item := range pkg.Contributes.IconThemes {
			jsonRel, ok := normalizeLocalPath(pkgDir, item.Path)
			if !ok {
				if firstErr == nil {
					firstErr = fmt.Errorf("%s: invalid icon theme path %q", displayName, item.Path)
				}
				continue
			}
			raw, err := readBoundedFS(fsys, jsonRel, maxManifestBytes)
			if err != nil {
				if firstErr == nil {
					firstErr = fmt.Errorf("%s: read %s: %w", displayName, jsonRel, err)
				}
				continue
			}
			if _, err := ParseFile(raw); err != nil {
				if firstErr == nil {
					firstErr = fmt.Errorf("%s (%s): %w", displayName, item.ID, err)
				}
				continue
			}
			id := strings.TrimSpace(item.ID)
			if id == "" {
				id = strings.TrimSuffix(path.Base(jsonRel), path.Ext(jsonRel))
			}
			label := resolveNLS(strings.TrimSpace(item.Label), nls)
			if label == "" {
				label = resolveNLS(strings.TrimSpace(pkg.DisplayName), nls)
			}
			if label == "" {
				label = id
			}
			r.registerCustom(Meta{
				ID:         id,
				Label:      label,
				Kind:       KindTheme,
				SourcePath: sourcePath,
			}, entrySource{
				kind:        kind,
				dirOrFile:   sourcePath,
				jsonRelPath: jsonRel,
			})
			registered++
		}
		if registered == 0 && firstErr != nil {
			return firstErr
		}
		return firstErr
	}

	// 2. Fallback: standalone folder or zip containing a VS Code icon theme JSON directly.
	candidates := findStandaloneThemeJSONs(fsys)
	if len(candidates) == 0 {
		return fmt.Errorf("%s: no icon theme JSON found", displayName)
	}
	stem := strings.TrimSuffix(displayName, filepath.Ext(displayName))
	var firstErr error
	registered := 0
	for _, jsonRel := range candidates {
		raw, err := readBoundedFS(fsys, jsonRel, maxManifestBytes)
		if err != nil {
			if firstErr == nil {
				firstErr = fmt.Errorf("%s: %w", displayName, err)
			}
			continue
		}
		if _, err := ParseFile(raw); err != nil {
			if firstErr == nil {
				firstErr = fmt.Errorf("%s (%s): %w", displayName, jsonRel, err)
			}
			continue
		}
		id := stem
		if len(candidates) > 1 {
			id = stem + "-" + strings.TrimSuffix(path.Base(jsonRel), path.Ext(jsonRel))
		}
		r.registerCustom(Meta{
			ID:         id,
			Label:      id,
			Kind:       KindTheme,
			SourcePath: sourcePath,
		}, entrySource{
			kind:        kind,
			dirOrFile:   sourcePath,
			jsonRelPath: jsonRel,
		})
		registered++
	}
	if registered == 0 && firstErr != nil {
		return firstErr
	}
	return nil
}

func findStandaloneThemeJSONs(fsys fs.FS) []string {
	var out []string
	_ = fs.WalkDir(fsys, ".", func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		// Avoid scanning deeply nested node_modules etc.
		if strings.Count(p, "/") > 2 {
			return nil
		}
		base := strings.ToLower(path.Base(p))
		if !strings.HasSuffix(base, ".json") || base == "package.json" || strings.HasPrefix(base, "package.nls") {
			return nil
		}
		out = append(out, p)
		return nil
	})
	slices.Sort(out)
	return out
}

func loadPackageNLS(fsys fs.FS, pkgDir string) map[string]string {
	nlsPath := "package.nls.json"
	if pkgDir != "" && pkgDir != "." {
		nlsPath = pkgDir + "/package.nls.json"
	}
	data, err := readBoundedFS(fsys, nlsPath, maxManifestBytes)
	if err != nil {
		return nil
	}
	var m map[string]string
	if err := json.Unmarshal(stripJSONC(data), &m); err != nil {
		return nil
	}
	return m
}

func resolveNLS(s string, nls map[string]string) string {
	if len(nls) == 0 || len(s) < 3 || !strings.HasPrefix(s, "%") || !strings.HasSuffix(s, "%") {
		return s
	}
	if v, ok := nls[s[1:len(s)-1]]; ok && strings.TrimSpace(v) != "" {
		return v
	}
	return s
}

func readBoundedFS(fsys fs.FS, name string, limit int64) ([]byte, error) {
	f, err := fsys.Open(name)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > limit {
		return nil, fmt.Errorf("%s exceeds %d byte limit", name, limit)
	}
	return data, nil
}

func readBoundedFile(path string, limit int64) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > limit {
		return nil, fmt.Errorf("%s exceeds %d byte limit", filepath.Base(path), limit)
	}
	return data, nil
}
