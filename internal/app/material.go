package app

import (
	"archive/zip"
	_ "embed"
	"encoding/json"
	"io/fs"
	"path"
	"path/filepath"
	"strings"
	"sync"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// Material Icon Theme (MIT), https://github.com/material-extensions/vscode-material-icon-theme
// From the extension directory: zip -X -9 theme.zip dist/material-icons.json icons/*.svg LICENSE.txt
//
//go:embed assets/material-icon-theme-5.41.0.zip
var materialArchive string

const maxMaterialSVGCache = 128

type iconTheme struct {
	IconDefinitions                  map[string]struct{ IconPath string }
	FileNames, FileExtensions        map[string]string
	FolderNames, FolderNamesExpanded map[string]string
	File, Folder, FolderExpanded     string

	archive    *zip.Reader
	cache      map[string]*ui.SVG
	cacheOrder []string
}

var material = sync.OnceValue(func() *iconTheme {
	z, err := zip.NewReader(strings.NewReader(materialArchive), int64(len(materialArchive)))
	if err != nil {
		panic(err)
	}
	data, err := fs.ReadFile(z, "dist/material-icons.json")
	if err != nil {
		panic(err)
	}
	t := &iconTheme{archive: z, cache: make(map[string]*ui.SVG)}
	if err := json.Unmarshal(data, t); err != nil {
		panic(err)
	}
	for _, rules := range []map[string]string{t.FileNames, t.FileExtensions, t.FolderNames, t.FolderNamesExpanded} {
		for key, id := range rules {
			if lower := strings.ToLower(key); lower != key {
				rules[lower] = id
				delete(rules, key)
			}
		}
	}
	return t
})

// A parent-specific rule such as .github/workflows takes precedence.
func namedIcon(rules map[string]string, filename, base string) string {
	parent := strings.ToLower(filepath.Base(filepath.Dir(filename)))
	if id := rules[parent+"/"+base]; id != "" {
		return id
	}
	return rules[base]
}

func (t *iconTheme) fileID(filename string) string {
	base := strings.ToLower(filepath.Base(filename))
	if id := namedIcon(t.FileNames, filename, base); id != "" {
		return id
	}
	// Prefer compound extensions such as test.ts and d.ts over ts.
	for suffix := base; ; {
		_, rest, ok := strings.Cut(suffix, ".")
		if !ok {
			return t.File
		}
		if id := t.FileExtensions[rest]; id != "" {
			return id
		}
		suffix = rest
	}
}

func (t *iconTheme) folderID(filename string, expanded bool) string {
	rules, fallback := t.FolderNames, t.Folder
	if expanded {
		rules, fallback = t.FolderNamesExpanded, t.FolderExpanded
	}
	if id := namedIcon(rules, filename, strings.ToLower(filepath.Base(filename))); id != "" {
		return id
	}
	return fallback
}

// Only the MyGo UI thread accesses the cache. Decode each visible icon once,
// bounding the resident SVG cache so browsing large repositories does not keep
// hundreds of parsed icons in memory indefinitely.
func (t *iconTheme) image(id string) *ui.SVG {
	if svg := t.cache[id]; svg != nil {
		t.touchCache(id)
		return svg
	}
	name := path.Base(t.IconDefinitions[id].IconPath)
	data, err := fs.ReadFile(t.archive, "icons/"+name)
	if err != nil {
		panic(err)
	}
	svg := ui.MustParseSVG(data)
	if len(t.cache) >= maxMaterialSVGCache && len(t.cacheOrder) > 0 {
		evict := t.cacheOrder[0]
		copy(t.cacheOrder, t.cacheOrder[1:])
		t.cacheOrder = t.cacheOrder[:len(t.cacheOrder)-1]
		delete(t.cache, evict)
	}
	t.cache[id] = svg
	t.cacheOrder = append(t.cacheOrder, id)
	return svg
}

func (t *iconTheme) touchCache(id string) {
	n := len(t.cacheOrder)
	if n > 0 && t.cacheOrder[n-1] == id {
		return
	}
	for i := n - 2; i >= 0; i-- {
		if t.cacheOrder[i] == id {
			copy(t.cacheOrder[i:], t.cacheOrder[i+1:])
			t.cacheOrder[n-1] = id
			return
		}
	}
}

var markSize = s.Of(s.Width(16), s.Height(16), s.NoShrink(true))

// The bundled theme supplies separate *_light SVGs for some icons.
// Leave the rest on the same cached image in both appearances.
func (t *iconTheme) lightID(id string) string {
	if light := id + "_light"; t.IconDefinitions[light].IconPath != "" {
		return light
	}
	return id
}

func fileMark(filename string) {
	t := material()
	id := t.fileID(filename)
	light := t.lightID(id)
	if light == id {
		ui.Image(t.image(id)).Style(markSize)
		return
	}
	c := ui.Current()
	ui.Image(func() ui.ImageSource {
		if c.Theme().Dark {
			return t.image(id)
		}
		return t.image(light)
	}).Style(markSize)
}

func folderMark(filename string, expanded func() bool) {
	t := material()
	c := ui.Current()
	ui.Image(func() ui.ImageSource {
		id := t.folderID(filename, expanded())
		if !c.Theme().Dark {
			id = t.lightID(id)
		}
		return t.image(id)
	}).Style(markSize)
}
