package app

import (
	_ "embed"
	"log"
	"os"
	"path/filepath"
	"strings"
	"sync"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"mte/internal/icontheme"
	"mte/internal/loc"
	"mte/internal/theme"
)

// Material Icon Theme (MIT), https://github.com/material-extensions/vscode-material-icon-theme
// From the extension directory: zip -X -9 theme.zip dist/material-icons.json icons/*.svg LICENSE.txt
//
//go:embed assets/material-icon-theme-5.41.0.zip
var materialArchive []byte

const maxMaterialSVGCache = 128

const openIconThemesFolderAction = "__mte_open_icon_themes_folder__"

var markSize = s.Of(s.Width(16), s.Height(16), s.NoShrink(true))

type resolvedIconTheme struct {
	meta  icontheme.Meta
	theme *icontheme.Theme
}

type cachedIconEntry struct {
	src ui.ImageSource
}

type iconImageCache struct {
	items map[string]cachedIconEntry
	order []string
}

func (c *iconImageCache) get(id string) (ui.ImageSource, bool) {
	e, ok := c.items[id]
	if !ok {
		return nil, false
	}
	c.touch(id)
	return e.src, true
}

func (c *iconImageCache) put(id string, src ui.ImageSource) {
	if c.items == nil {
		c.items = make(map[string]cachedIconEntry)
	}
	if _, exists := c.items[id]; exists {
		c.items[id] = cachedIconEntry{src: src}
		c.touch(id)
		return
	}
	if len(c.items) >= maxMaterialSVGCache && len(c.order) > 0 {
		evict := c.order[0]
		copy(c.order, c.order[1:])
		c.order = c.order[:len(c.order)-1]
		delete(c.items, evict)
	}
	c.items[id] = cachedIconEntry{src: src}
	c.order = append(c.order, id)
}

func (c *iconImageCache) touch(id string) {
	n := len(c.order)
	if n > 0 && c.order[n-1] == id {
		return
	}
	for i := n - 2; i >= 0; i-- {
		if c.order[i] == id {
			copy(c.order[i:], c.order[i+1:])
			c.order[n-1] = id
			return
		}
	}
}

type iconThemeState struct {
	regMu sync.RWMutex
	reg   *icontheme.Registry

	active *ui.Signal[*resolvedIconTheme]
	kind   *ui.Memo[icontheme.Kind]

	cacheMu sync.Mutex
	caches  map[string]*iconImageCache
}

func newIconThemeState(reg *icontheme.Registry, prefID string) *iconThemeState {
	if reg == nil {
		reg, _ = icontheme.New("", materialArchive)
	}
	res := resolveIconThemeSelection(reg, prefID)
	active := ui.NewSignal(res)
	st := &iconThemeState{
		reg:    reg,
		active: active,
		caches: make(map[string]*iconImageCache),
	}
	st.kind = ui.NewMemo(func() icontheme.Kind {
		if cur := st.active.Get(); cur != nil {
			return cur.meta.Kind
		}
		return icontheme.KindNone
	})
	return st
}

func resolveIconThemeSelection(reg *icontheme.Registry, prefID string) *resolvedIconTheme {
	if strings.TrimSpace(prefID) == "" {
		prefID = icontheme.DefaultID
	}
	th, meta, err := reg.Load(prefID)
	if err != nil {
		log.Printf("icon theme %q: %v", prefID, err)
	}
	return &resolvedIconTheme{meta: meta, theme: th}
}

func (st *iconThemeState) registry() *icontheme.Registry {
	if st == nil {
		return nil
	}
	st.regMu.RLock()
	reg := st.reg
	st.regMu.RUnlock()
	return reg
}

func (st *iconThemeState) setRegistry(reg *icontheme.Registry) {
	if st == nil || reg == nil {
		return
	}
	st.regMu.Lock()
	st.reg = reg
	st.regMu.Unlock()
	st.cacheMu.Lock()
	for id := range st.caches {
		if id != icontheme.BuiltinMaterialID {
			delete(st.caches, id)
		}
	}
	st.cacheMu.Unlock()
}

func (st *iconThemeState) apply(prefID string) {
	if st == nil {
		return
	}
	st.active.Set(resolveIconThemeSelection(st.registry(), prefID))
}

func (st *iconThemeState) prewarm() {
	if st == nil {
		return
	}
	cur := st.active.Peek()
	if cur != nil && cur.theme != nil {
		return
	}
	if reg := st.registry(); reg != nil {
		_, _, _ = reg.Load(icontheme.DefaultID)
	}
}

func (st *iconThemeState) image(th *icontheme.Theme, id string) ui.ImageSource {
	if st == nil || th == nil || id == "" {
		return nil
	}
	themeID := th.Meta().ID
	st.cacheMu.Lock()
	cache := st.caches[themeID]
	if cache != nil {
		if src, ok := cache.get(id); ok {
			st.cacheMu.Unlock()
			return src
		}
	}
	st.cacheMu.Unlock()

	data, assetPath, err := th.ReadIcon(id)
	var src ui.ImageSource
	if err == nil {
		src = decodeIconAsset(data, assetPath)
	}

	st.cacheMu.Lock()
	cache = st.caches[themeID]
	if cache == nil {
		cache = &iconImageCache{}
		st.caches[themeID] = cache
	}
	if existing, ok := cache.get(id); ok {
		st.cacheMu.Unlock()
		return existing
	}
	cache.put(id, src)
	st.cacheMu.Unlock()
	return src
}

func decodeIconAsset(data []byte, assetPath string) ui.ImageSource {
	if len(data) == 0 {
		return nil
	}
	if strings.EqualFold(filepath.Ext(assetPath), ".svg") {
		svg, err := ui.ParseSVG(data)
		if err != nil {
			return nil
		}
		if w, h := svg.Size(); w <= 0 || h <= 0 {
			return nil
		}
		return svg
	}
	src, err := ui.DecodeImage(data)
	if err != nil {
		return nil
	}
	return src
}

var fallbackIconThemeState = sync.OnceValue(func() *iconThemeState {
	reg, _ := icontheme.New("", materialArchive)
	return newIconThemeState(reg, icontheme.DefaultID)
})

func (a *app) activeIconThemeState() *iconThemeState {
	if a != nil && a.iconTheme != nil {
		return a.iconTheme
	}
	return fallbackIconThemeState()
}

func (a *app) iconAppearance(c *ui.Context) icontheme.Appearance {
	dark := false
	if c != nil {
		dark = c.Theme().Dark
	}
	if a != nil && a.theme != nil && a.theme.sig != nil {
		if pal := a.theme.sig.Get(); pal != nil {
			if dark && pal.dark != nil && pal.dark.Type == theme.TypeHCDark {
				return icontheme.AppearanceHighContrast
			}
			if !dark && pal.light != nil && pal.light.Type == theme.TypeHCLight {
				return icontheme.AppearanceHighContrast
			}
		}
	}
	if dark {
		return icontheme.AppearanceDark
	}
	return icontheme.AppearanceLight
}

func (a *app) iconLanguageID(filename string) string {
	if a == nil || a.langs == nil || filename == "" {
		return ""
	}
	if lang := a.langs.For(filename); lang != nil && lang.Name != "" {
		return strings.ToLower(lang.Name)
	}
	return ""
}

func (a *app) fileMark(filename string) {
	a.renderFileIcon(func() string { return filename })
}

func (a *app) renderFileIcon(pathFn func() string) {
	st := a.activeIconThemeState()
	ui.DynamicOn(st.kind.Get, func(kind icontheme.Kind) {
		switch kind {
		case icontheme.KindNone:
			return
		case icontheme.KindMinimal:
			ui.Icon(fileIcon.svg()).Style(markSize)
		default:
			c := ui.Current()
			ui.Image(func() ui.ImageSource {
				p := pathFn()
				if p == "" {
					return nil
				}
				res := st.active.Get()
				if res == nil || res.theme == nil {
					return nil
				}
				id := res.theme.FileIconID(p, a.iconLanguageID(p), a.iconAppearance(c))
				return st.image(res.theme, id)
			}).Style(markSize)
		}
	})
}

func (a *app) folderMark(filename string, expanded func() bool) {
	a.renderFolderIcon(filename, expanded, false)
}

func (a *app) renderFolderIcon(filename string, expanded func() bool, root bool) {
	st := a.activeIconThemeState()
	ui.DynamicOn(st.kind.Get, func(kind icontheme.Kind) {
		switch kind {
		case icontheme.KindNone:
			return
		case icontheme.KindMinimal:
			ui.Icon(func() *ui.SVG {
				if expanded != nil && expanded() {
					return openIcon.svg()
				}
				return folderIcon.svg()
			}).Style(markSize)
		default:
			c := ui.Current()
			ui.Image(func() ui.ImageSource {
				res := st.active.Get()
				if res == nil || res.theme == nil {
					return nil
				}
				open := expanded != nil && expanded()
				id := res.theme.FolderIconID(filename, open, root, a.iconAppearance(c))
				return st.image(res.theme, id)
			}).Style(markSize)
		}
	})
}

// Package-level helpers preserved for standalone tests using the default built-in theme.
func fileMark(filename string) {
	var a *app
	a.fileMark(filename)
}

func folderMark(filename string, expanded func() bool) {
	var a *app
	a.folderMark(filename, expanded)
}

func (a *app) reloadIconThemes() {
	if a == nil || a.iconTheme == nil {
		return
	}
	dir := ""
	if a.history != nil {
		dir = a.history.store.Dir
	}
	reg, errs := icontheme.New(dir, materialArchive)
	for _, err := range errs {
		log.Printf("icon theme load: %v", err)
		if a.output != nil {
			a.output.log(outputChannelApp, outputLevelWarning, "icon theme load: "+err.Error())
		}
	}
	a.iconTheme.setRegistry(reg)
	if a.prefs != nil {
		a.prefs.iconThemes = reg
	}
}

func (a *app) applyIconTheme() {
	if a == nil || a.iconTheme == nil {
		return
	}
	a.iconTheme.apply(a.pref(iconTheme))
}

func (a *app) previewIconTheme(id string) {
	if a == nil || a.iconTheme == nil {
		return
	}
	if id == openIconThemesFolderAction {
		a.applyIconTheme()
		return
	}
	a.iconTheme.apply(id)
}

func iconThemeOptions(reg *icontheme.Registry) []string {
	if reg == nil {
		return []string{icontheme.BuiltinMaterialID, icontheme.BuiltinMinimalID, icontheme.BuiltinNoneID}
	}
	all := reg.All()
	out := make([]string, 0, len(all))
	for _, m := range all {
		out = append(out, m.ID)
	}
	return out
}

func iconThemeDisplayName(reg *icontheme.Registry, id string) string {
	switch id {
	case icontheme.BuiltinMaterialID:
		return "Material Icon Theme"
	case icontheme.BuiltinMinimalID:
		return loc.IconThemeMinimal()
	case icontheme.BuiltinNoneID:
		return loc.IconThemeNone()
	}
	if reg != nil {
		if m, ok := reg.Lookup(id); ok && m.Label != "" {
			return m.Label
		}
	}
	return id
}

func (a *app) openIconThemesFolder() {
	if a == nil || a.iconTheme == nil {
		return
	}
	reg := a.iconTheme.registry()
	if reg == nil {
		return
	}
	dir := reg.Dir()
	if dir == "" {
		return
	}
	_ = os.MkdirAll(dir, 0o755)
	a.files.reveal(dir)
}

func (a *app) openIconThemePicker() {
	a.reloadIconThemes()
	var reg *icontheme.Registry
	if a.iconTheme != nil {
		reg = a.iconTheme.registry()
	}
	current := a.pref(iconTheme)
	if current == "" {
		current = icontheme.DefaultID
	}
	if reg != nil {
		if m, ok := reg.Lookup(current); ok {
			current = m.ID
		}
	}

	hintFor := func(id string) string {
		if id == current {
			return loc.ThemeCurrent()
		}
		return ""
	}

	var items []pickItem
	if reg != nil {
		var builtins, customs []icontheme.Meta
		for _, m := range reg.All() {
			if m.Builtin {
				builtins = append(builtins, m)
			} else {
				customs = append(customs, m)
			}
		}
		for _, m := range builtins {
			title := iconThemeDisplayName(reg, m.ID)
			detail := ""
			kw := m.ID + " " + m.Label
			switch m.ID {
			case icontheme.BuiltinMaterialID:
				detail = loc.IconThemeDefault()
				kw += " material default 默认"
			case icontheme.BuiltinMinimalID:
				detail = "Codicons"
				kw += " minimal codicons 极简"
			case icontheme.BuiltinNoneID:
				detail = loc.IconThemeNoneDetail()
				kw += " none off hide 无 隐藏"
			}
			items = append(items, pickItem{
				ID:       m.ID,
				Title:    title,
				Detail:   detail,
				Keywords: kw,
				Group:    loc.IconThemeGroupBuiltin(),
				Hint:     hintFor(m.ID),
			})
		}
		for _, m := range customs {
			detail := ""
			if m.SourcePath != "" {
				detail = filepath.Base(m.SourcePath)
			}
			items = append(items, pickItem{
				ID:       m.ID,
				Title:    m.Label,
				Detail:   detail,
				Keywords: m.ID + " " + m.Label + " custom 自定义",
				Group:    loc.IconThemeGroupCustom(),
				Hint:     hintFor(m.ID),
			})
		}
		if reg.Dir() != "" {
			items = append(items, pickItem{
				ID:       openIconThemesFolderAction,
				Title:    loc.IconThemeOpenFolder(),
				Detail:   loc.IconThemeOpenFolderDetail(),
				Keywords: "open folder directory vsix custom icon themes 打开 文件夹 目录 自定义",
				Icon:     openIcon,
				Group:    loc.IconThemeGroupCustom(),
			})
		}
	}

	a.showPicker(&statusPicker{
		title:     loc.IconThemePickerTitle(),
		items:     items,
		initial:   current,
		onPreview: a.previewIconTheme,
		onCancel:  a.applyIconTheme,
		choose: func(id string) {
			if id == openIconThemesFolderAction {
				a.applyIconTheme()
				a.openIconThemesFolder()
				return
			}
			scope := userScope
			if a.prefs != nil && a.prefs.layers[workspaceScope] != nil {
				if _, ok := a.prefs.layers[workspaceScope].Peek()[iconTheme]; ok {
					scope = workspaceScope
				}
			}
			a.changePreference(scope, iconTheme, id)
			a.applyIconTheme()
		},
	})
}
