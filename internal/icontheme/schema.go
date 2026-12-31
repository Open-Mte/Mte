package icontheme

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
)

const (
	// BuiltinMaterialID is the default bundled Material Icon Theme ID.
	BuiltinMaterialID = "material-icon-theme"
	// BuiltinMinimalID uses monochrome Codicons for files and folders.
	BuiltinMinimalID = "minimal"
	// BuiltinNoneID hides file and folder icons (matching VS Code's "None").
	BuiltinNoneID = "none"

	// DefaultID is the default workbench.iconTheme value.
	DefaultID = BuiltinMaterialID

	// DirName is the subdirectory under MTE's config directory where users can
	// drop VS Code icon theme extensions (.vsix, .zip, or unpacked folders).
	DirName = "icon-themes"
)

// Kind identifies how a file icon theme renders icons.
type Kind int

const (
	KindTheme Kind = iota
	KindMinimal
	KindNone
)

// Appearance selects which icon variant to resolve for a file or folder.
type Appearance int

const (
	AppearanceDark Appearance = iota
	AppearanceLight
	AppearanceHighContrast
)

// Meta describes a registered file icon theme without requiring its assets to
// be decoded eagerly.
type Meta struct {
	ID         string
	Label      string
	Kind       Kind
	Builtin    bool
	SourcePath string
}

// Definition is a single entry in VS Code's iconDefinitions map.
// Font-only definitions (fontCharacter without iconPath) are not supported.
type Definition struct {
	IconPath      string `json:"iconPath"`
	FontCharacter string `json:"fontCharacter"`
}

// AssociationSet holds VS Code File Icon Theme matching rules.
type AssociationSet struct {
	File                    string            `json:"file"`
	Folder                  string            `json:"folder"`
	FolderExpanded          string            `json:"folderExpanded"`
	RootFolder              string            `json:"rootFolder"`
	RootFolderExpanded      string            `json:"rootFolderExpanded"`
	FileExtensions          map[string]string `json:"fileExtensions"`
	FileNames               map[string]string `json:"fileNames"`
	FolderNames             map[string]string `json:"folderNames"`
	FolderNamesExpanded     map[string]string `json:"folderNamesExpanded"`
	RootFolderNames         map[string]string `json:"rootFolderNames"`
	RootFolderNamesExpanded map[string]string `json:"rootFolderNamesExpanded"`
	LanguageIDs             map[string]string `json:"languageIds"`
}

// ThemeFile is the parsed representation of a VS Code File Icon Theme JSON.
type ThemeFile struct {
	IconDefinitions map[string]Definition `json:"iconDefinitions"`
	AssociationSet
	Light               *AssociationSet `json:"light"`
	HighContrast        *AssociationSet `json:"highContrast"`
	HidesExplorerArrows bool            `json:"hidesExplorerArrows"`
}

// ErrFontOnlyTheme is returned when a VS Code icon theme relies exclusively on
// icon fonts (fontCharacter) and provides no SVG/image iconPath entries.
var ErrFontOnlyTheme = errors.New("font-only icon themes are not supported")

// ParseFile decodes a VS Code File Icon Theme JSON/JSONC document and
// normalizes its association maps for case-insensitive lookup.
func ParseFile(data []byte) (ThemeFile, error) {
	var f ThemeFile
	if err := json.Unmarshal(stripJSONC(data), &f); err != nil {
		return ThemeFile{}, fmt.Errorf("parse icon theme json: %w", err)
	}
	if len(f.IconDefinitions) == 0 {
		return ThemeFile{}, errors.New("missing iconDefinitions")
	}
	hasPath := false
	hasFont := false
	for _, def := range f.IconDefinitions {
		if strings.TrimSpace(def.IconPath) != "" {
			hasPath = true
		} else if strings.TrimSpace(def.FontCharacter) != "" {
			hasFont = true
		}
	}
	if !hasPath {
		if hasFont {
			return ThemeFile{}, ErrFontOnlyTheme
		}
		return ThemeFile{}, errors.New("iconDefinitions contains no iconPath entries")
	}
	f.AssociationSet.normalize()
	if f.Light != nil {
		f.Light.normalize()
	}
	if f.HighContrast != nil {
		f.HighContrast.normalize()
	}
	return f, nil
}

func (a *AssociationSet) normalize() {
	a.FileExtensions = lowerKeys(a.FileExtensions)
	a.FileNames = lowerKeys(a.FileNames)
	a.FolderNames = lowerKeys(a.FolderNames)
	a.FolderNamesExpanded = lowerKeys(a.FolderNamesExpanded)
	a.RootFolderNames = lowerKeys(a.RootFolderNames)
	a.RootFolderNamesExpanded = lowerKeys(a.RootFolderNamesExpanded)
	a.LanguageIDs = lowerKeys(a.LanguageIDs)
}

func lowerKeys(m map[string]string) map[string]string {
	if len(m) == 0 {
		return nil
	}
	out := make(map[string]string, len(m))
	for k, v := range m {
		out[strings.ToLower(strings.TrimSpace(k))] = v
	}
	return out
}

func mergeAssociationSet(base, over AssociationSet) AssociationSet {
	out := AssociationSet{
		File:                    firstNonEmpty(over.File, base.File),
		Folder:                  firstNonEmpty(over.Folder, base.Folder),
		FolderExpanded:          firstNonEmpty(over.FolderExpanded, base.FolderExpanded),
		RootFolder:              firstNonEmpty(over.RootFolder, base.RootFolder),
		RootFolderExpanded:      firstNonEmpty(over.RootFolderExpanded, base.RootFolderExpanded),
		FileExtensions:          mergeStringMap(base.FileExtensions, over.FileExtensions),
		FileNames:               mergeStringMap(base.FileNames, over.FileNames),
		FolderNames:             mergeStringMap(base.FolderNames, over.FolderNames),
		FolderNamesExpanded:     mergeStringMap(base.FolderNamesExpanded, over.FolderNamesExpanded),
		RootFolderNames:         mergeStringMap(base.RootFolderNames, over.RootFolderNames),
		RootFolderNamesExpanded: mergeStringMap(base.RootFolderNamesExpanded, over.RootFolderNamesExpanded),
		LanguageIDs:             mergeStringMap(base.LanguageIDs, over.LanguageIDs),
	}
	return out
}

func firstNonEmpty(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

func mergeStringMap(base, over map[string]string) map[string]string {
	if len(base) == 0 && len(over) == 0 {
		return nil
	}
	out := make(map[string]string, len(base)+len(over))
	for k, v := range base {
		out[k] = v
	}
	for k, v := range over {
		out[k] = v
	}
	return out
}
