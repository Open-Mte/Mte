package icontheme

import (
	"fmt"
	"io"
	"io/fs"
	"path"
	"path/filepath"
	"strings"
)

const maxIconAssetBytes = 2 << 20 // 2 MiB safety cap per icon file

// Theme is a loaded VS Code File Icon Theme backed by an fs.FS (an embedded
// zip, external .vsix/.zip archive, or unpacked folder on disk).
type Theme struct {
	meta                Meta
	fsys                fs.FS
	iconPaths           map[string]string // definition ID -> cleaned fs.FS path
	dark                AssociationSet
	light               AssociationSet
	highContrast        AssociationSet
	hasLightOverride    bool
	hidesExplorerArrows bool
}

// NewTheme constructs a Theme from a parsed ThemeFile, the fs.FS containing its
// assets, and the fs-relative directory where the theme JSON resides.
func NewTheme(meta Meta, file ThemeFile, fsys fs.FS, jsonDir string) (*Theme, error) {
	if fsys == nil {
		return nil, fmt.Errorf("icon theme %q: nil filesystem", meta.ID)
	}
	iconPaths := make(map[string]string, len(file.IconDefinitions))
	for id, def := range file.IconDefinitions {
		rel, ok := resolveAssetPath(jsonDir, def.IconPath)
		if !ok {
			continue
		}
		iconPaths[id] = rel
	}
	if len(iconPaths) == 0 {
		return nil, fmt.Errorf("icon theme %q: no usable iconPath entries", meta.ID)
	}
	t := &Theme{
		meta:                meta,
		fsys:                fsys,
		iconPaths:           iconPaths,
		dark:                file.AssociationSet,
		light:               file.AssociationSet,
		highContrast:        file.AssociationSet,
		hidesExplorerArrows: file.HidesExplorerArrows,
	}
	if file.Light != nil {
		t.light = mergeAssociationSet(file.AssociationSet, *file.Light)
		t.hasLightOverride = true
	}
	if file.HighContrast != nil {
		t.highContrast = mergeAssociationSet(file.AssociationSet, *file.HighContrast)
	}
	return t, nil
}

// Meta returns the theme metadata.
func (t *Theme) Meta() Meta {
	if t == nil {
		return Meta{}
	}
	return t.meta
}

// HidesExplorerArrows reports whether the theme requests hiding tree arrows.
func (t *Theme) HidesExplorerArrows() bool {
	return t != nil && t.hidesExplorerArrows
}

// IconIDs returns all definition IDs that have a valid iconPath.
func (t *Theme) IconIDs() []string {
	if t == nil {
		return nil
	}
	out := make([]string, 0, len(t.iconPaths))
	for id := range t.iconPaths {
		out = append(out, id)
	}
	return out
}

// IconPath returns the cleaned fs-relative path for a definition ID.
func (t *Theme) IconPath(id string) (string, bool) {
	if t == nil || id == "" {
		return "", false
	}
	p, ok := t.iconPaths[id]
	return p, ok
}

// FileIconID resolves the definition ID for a file path and optional language
// ID under the given appearance.
func (t *Theme) FileIconID(filename, languageID string, app Appearance) string {
	if t == nil {
		return ""
	}
	set := t.rulesFor(app)
	id := t.matchFile(set, filename, languageID)
	if app == AppearanceLight && id != "" {
		// Preserve Material Icon Theme's *_light convention when the theme did
		// not already map to a distinct light definition via its light block.
		darkID := t.matchFile(t.dark, filename, languageID)
		if id == darkID {
			if lightID := id + "_light"; t.hasIcon(lightID) {
				return lightID
			}
		}
	}
	return id
}

// FolderIconID resolves the definition ID for a folder path.
func (t *Theme) FolderIconID(filename string, expanded, root bool, app Appearance) string {
	if t == nil {
		return ""
	}
	set := t.rulesFor(app)
	id := t.matchFolder(set, filename, expanded, root)
	if app == AppearanceLight && id != "" {
		darkID := t.matchFolder(t.dark, filename, expanded, root)
		if id == darkID {
			if lightID := id + "_light"; t.hasIcon(lightID) {
				return lightID
			}
		}
	}
	return id
}

// ReadIcon reads the raw SVG or raster bytes for a resolved definition ID.
func (t *Theme) ReadIcon(id string) ([]byte, string, error) {
	if t == nil || id == "" {
		return nil, "", fs.ErrNotExist
	}
	assetPath, ok := t.iconPaths[id]
	if !ok {
		return nil, "", fmt.Errorf("icon theme %q: unknown icon %q", t.meta.ID, id)
	}
	f, err := t.fsys.Open(assetPath)
	if err != nil {
		return nil, assetPath, err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, maxIconAssetBytes+1))
	if err != nil {
		return nil, assetPath, err
	}
	if len(data) > maxIconAssetBytes {
		return nil, assetPath, fmt.Errorf("icon %q exceeds %d byte limit", assetPath, maxIconAssetBytes)
	}
	return data, assetPath, nil
}

func (t *Theme) rulesFor(app Appearance) AssociationSet {
	switch app {
	case AppearanceLight:
		return t.light
	case AppearanceHighContrast:
		return t.highContrast
	default:
		return t.dark
	}
}

func (t *Theme) hasIcon(id string) bool {
	if id == "" {
		return false
	}
	_, ok := t.iconPaths[id]
	return ok
}

func (t *Theme) matchFile(set AssociationSet, filename, languageID string) string {
	base := strings.ToLower(pathBase(filename))
	if id := namedRule(set.FileNames, filename, base); t.hasIcon(id) {
		return id
	}
	// Prefer compound extensions such as test.ts and d.ts over ts.
	for suffix := base; ; {
		_, rest, ok := strings.Cut(suffix, ".")
		if !ok {
			break
		}
		if id := set.FileExtensions[rest]; t.hasIcon(id) {
			return id
		}
		suffix = rest
	}
	if lang := strings.ToLower(strings.TrimSpace(languageID)); lang != "" {
		if id := set.LanguageIDs[lang]; t.hasIcon(id) {
			return id
		}
	}
	if t.hasIcon(set.File) {
		return set.File
	}
	return ""
}

func (t *Theme) matchFolder(set AssociationSet, filename string, expanded, root bool) string {
	base := strings.ToLower(pathBase(filename))
	if root {
		if expanded {
			if id := namedRule(set.RootFolderNamesExpanded, filename, base); t.hasIcon(id) {
				return id
			}
			if t.hasIcon(set.RootFolderExpanded) {
				return set.RootFolderExpanded
			}
		}
		if id := namedRule(set.RootFolderNames, filename, base); t.hasIcon(id) {
			return id
		}
		if t.hasIcon(set.RootFolder) {
			return set.RootFolder
		}
	}
	if expanded {
		if id := namedRule(set.FolderNamesExpanded, filename, base); t.hasIcon(id) {
			return id
		}
		if t.hasIcon(set.FolderExpanded) {
			return set.FolderExpanded
		}
	}
	if id := namedRule(set.FolderNames, filename, base); t.hasIcon(id) {
		return id
	}
	if t.hasIcon(set.Folder) {
		return set.Folder
	}
	return ""
}

// namedRule checks parent-qualified rules (e.g. ".github/workflows") before the
// bare basename.
func namedRule(rules map[string]string, filename, base string) string {
	if len(rules) == 0 || base == "" {
		return ""
	}
	dir := pathDir(filename)
	if dir != "" && dir != "." && dir != "/" {
		parent := strings.ToLower(pathBase(dir))
		if parent != "" && parent != "." && parent != "/" {
			if id := rules[parent+"/"+base]; id != "" {
				return id
			}
		}
	}
	return rules[base]
}

// pathBase / pathDir handle both slash and backslash paths portably across OSes.
func pathBase(p string) string {
	norm := strings.ReplaceAll(p, "\\", "/")
	return path.Base(norm)
}

func pathDir(p string) string {
	norm := strings.ReplaceAll(p, "\\", "/")
	return path.Dir(norm)
}

// resolveAssetPath resolves an iconPath relative to the theme JSON's directory
// inside its fs.FS and rejects any path escaping the theme root.
func resolveAssetPath(jsonDir, raw string) (string, bool) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", false
	}
	norm := strings.ReplaceAll(raw, "\\", "/")
	// Reject absolute paths and Windows drive-prefixed paths.
	if strings.HasPrefix(norm, "/") || (len(norm) >= 2 && norm[1] == ':') {
		return "", false
	}
	joined := norm
	if jsonDir != "" && jsonDir != "." {
		joined = jsonDir + "/" + norm
	}
	cleaned := path.Clean(joined)
	if cleaned == "." || cleaned == "" || cleaned == ".." || strings.HasPrefix(cleaned, "../") || strings.HasPrefix(cleaned, "/") {
		return "", false
	}
	if !fs.ValidPath(cleaned) {
		return "", false
	}
	return cleaned, true
}

// normalizeLocalPath cleans a relative manifest path inside an extension dir/zip.
func normalizeLocalPath(baseDir, raw string) (string, bool) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", false
	}
	norm := strings.ReplaceAll(raw, "\\", "/")
	if strings.HasPrefix(norm, "/") {
		norm = strings.TrimPrefix(norm, "/")
	}
	if len(norm) >= 2 && norm[1] == ':' {
		return "", false
	}
	joined := norm
	if baseDir != "" && baseDir != "." {
		joined = baseDir + "/" + norm
	}
	cleaned := path.Clean(joined)
	if cleaned == "." || cleaned == "" || cleaned == ".." || strings.HasPrefix(cleaned, "../") || !fs.ValidPath(cleaned) {
		return "", false
	}
	return cleaned, true
}

// Ensure filepath stays imported for OS path helpers if needed by package.
var _ = filepath.Clean
