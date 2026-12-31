package app

import (
	"archive/zip"
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"

	"mte/internal/icontheme"
	"mte/internal/settings"
)

func bundledMaterialTheme(t *testing.T) (*icontheme.Theme, *iconThemeState) {
	t.Helper()
	st := fallbackIconThemeState()
	res := st.active.Peek()
	if res == nil || res.theme == nil {
		t.Fatal("expected bundled material icon theme")
	}
	return res.theme, st
}

func TestMaterialFileIcons(t *testing.T) {
	th, _ := bundledMaterialTheme(t)
	for name, want := range map[string]string{
		".DS_Store": "file", ".env": "tune", ".env.example": "tune", ".gitignore": "git", ".npmrc": "npm",
		"AGENTS.md": "agent", "docs/ARCHITECTURE.md": "architecture", "README.md": "readme", "notes.md": "markdown",
		"bootstrap.bat": "console", "bootstrap.sh": "console", "ecosystem.config.cjs": "pm2-ecosystem",
		"package-lock.json": "nodejs", "package.json": "nodejs", "tsconfig.json": "tsconfig", "tsconfig.check.json": "json",
		"types.d.ts": "typescript-def", "src/file.test.ts": "test-ts", "src/INDEX.TS": "typescript",
		"src/main.go": "go", "go.mod": "go-mod", "a/.config/stylelintrc.json": "stylelint",
		"unknown.no-such-extension": "file",
	} {
		if got := th.FileIconID(name, "", icontheme.AppearanceDark); got != want {
			t.Errorf("%s: got %s, want %s", name, got, want)
		}
	}
}

func TestMaterialFolderIcons(t *testing.T) {
	th, _ := bundledMaterialTheme(t)
	for name, want := range map[string]string{
		"generated": "folder-generator", "deploy": "folder", "dist": "folder-dist", "node_modules": "folder-node",
		"scripts": "folder-scripts", "src": "folder-src", "templates": "folder-template", "tests": "folder-test",
		"repo/.github/workflows": "folder-gh-workflows",
	} {
		if got := th.FolderIconID(name, false, false, icontheme.AppearanceDark); got != want {
			t.Errorf("%s: got %s, want %s", name, got, want)
		}
		if got := th.FolderIconID(name, true, false, icontheme.AppearanceDark); got != want+"-open" {
			t.Errorf("expanded %s: got %s, want %s-open", name, got, want+"-open")
		}
	}
}

func TestMaterialAssets(t *testing.T) {
	reg, errs := icontheme.New("", materialArchive)
	if len(errs) != 0 {
		t.Fatalf("unexpected errs: %v", errs)
	}
	st := newIconThemeState(reg, icontheme.BuiltinMaterialID)
	th := st.active.Peek().theme
	for _, id := range th.IconIDs() {
		src := st.image(th, id)
		svg, ok := src.(*ui.SVG)
		if !ok || svg == nil {
			t.Fatalf("icon %s decoded to %T, want *ui.SVG", id, src)
		}
		if w, h := svg.Size(); w <= 0 || h <= 0 {
			t.Errorf("empty icon: %s", id)
		}
		if st.image(th, id) != src {
			t.Errorf("uncached icon: %s", id)
		}
	}
	st.cacheMu.Lock()
	cacheLen := len(st.caches[icontheme.BuiltinMaterialID].items)
	st.cacheMu.Unlock()
	if cacheLen > maxMaterialSVGCache {
		t.Fatalf("material svg cache grew to %d, want <= %d", cacheLen, maxMaterialSVGCache)
	}
}

func TestMaterialIconsFollowAppearance(t *testing.T) {
	th, st := bundledMaterialTheme(t)
	expanded := ui.NewSignal(false)
	tt := ui.NewTester(func() {
		ui.Row().Children(func() {
			fileMark("app.toml")
			folderMark(".idea", expanded.Get)
			fileMark("main.go")
		})
	}, 48, 16)
	defer tt.Close()
	check := func(dark, open bool, file, folder string) {
		t.Helper()
		expanded.Set(open)
		tt.SetDark(dark)
		// Compare the mounted icons with the expected SVGs on the same background.
		want := ui.NewTester(func() {
			ui.Row().Children(func() {
				for _, id := range []string{file, folder, "go"} {
					iconID := id
					ui.Image(func() ui.ImageSource { return st.image(th, iconID) }).Style(markSize)
				}
			})
		}, 48, 16)
		defer want.Close()
		want.SetDark(dark)
		if !bytes.Equal(tt.Image().Pix, want.Image().Pix) {
			t.Fatalf("expected %s, %s and go (dark %v, open %v)", file, folder, dark, open)
		}
	}
	check(false, false, "toml_light", "folder-intellij_light")
	check(true, false, "toml", "folder-intellij")
	check(true, true, "toml", "folder-intellij-open")
	check(false, true, "toml_light", "folder-intellij-open_light")
}

func writeTestVSIX(t *testing.T, dest string, files map[string]string) {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for name, body := range files {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatalf("create %s: %v", name, err)
		}
		if _, err := w.Write([]byte(body)); err != nil {
			t.Fatalf("write %s: %v", name, err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatalf("close zip: %v", err)
	}
	if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
		t.Fatalf("mkdir %s: %v", dest, err)
	}
	if err := os.WriteFile(dest, buf.Bytes(), 0o644); err != nil {
		t.Fatalf("write %s: %v", dest, err)
	}
}

func TestFileIconThemeSwitchMinimalNoneAndCustomVSIX(t *testing.T) {
	cfgDir := t.TempDir()
	redSVG := `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 16 16"><rect width="16" height="16" fill="#ff2244"/></svg>`
	greenSVG := `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 16 16"><rect width="16" height="16" fill="#22cc66"/></svg>`
	writeTestVSIX(t, filepath.Join(cfgDir, icontheme.DirName, "acme-icons.vsix"), map[string]string{
		"extension/package.json": `{
			"contributes": {
				"iconThemes": [{"id": "acme-icons", "label": "Acme Icons", "path": "./theme.json"}]
			}
		}`,
		"extension/theme.json": `{
			"iconDefinitions": {
				"f": {"iconPath": "./icons/file.svg"},
				"d": {"iconPath": "./icons/folder.svg"}
			},
			"file": "f",
			"folder": "d",
			"folderExpanded": "d"
		}`,
		"extension/icons/file.svg":   redSVG,
		"extension/icons/folder.svg": greenSVG,
	})

	a := newConfiguredApp(t.TempDir(), settings.Store{Dir: cfgDir})
	expanded := ui.NewSignal(false)
	var c *ui.Context
	tt := ui.NewTester(func() {
		c = ui.Current()
		ui.Row().Children(func() {
			a.fileMark("main.go")
			a.folderMark("src", expanded.Get)
		})
	}, 40, 20)
	defer tt.Close()
	setTheme := func(id string) {
		c.Post(func() { a.changePreference(userScope, iconTheme, id) })
		tt.Advance(0)
	}

	// 1. Default Material Icon Theme renders icons.
	materialPix := append([]byte(nil), tt.Image().Pix...)

	// 2. Switch to Minimal (Codicons).
	setTheme(icontheme.BuiltinMinimalID)
	minimalPix := append([]byte(nil), tt.Image().Pix...)
	if bytes.Equal(materialPix, minimalPix) {
		t.Fatal("expected minimal icon theme to render differently from material")
	}

	// 3. Switch to None (hides icons completely).
	setTheme(icontheme.BuiltinNoneID)
	nonePix := append([]byte(nil), tt.Image().Pix...)
	empty := ui.NewTester(func() { ui.Row() }, 40, 20)
	defer empty.Close()
	if !bytes.Equal(nonePix, empty.Image().Pix) {
		t.Fatal("expected none icon theme to hide file and folder icons")
	}

	// 4. Switch to custom VS Code .vsix icon theme.
	setTheme("acme-icons")
	customPix := append([]byte(nil), tt.Image().Pix...)
	if bytes.Equal(customPix, nonePix) || bytes.Equal(customPix, materialPix) {
		t.Fatal("expected custom .vsix icon theme to render its own icons")
	}

	// Verify preference persisted on disk.
	a.prefs.wait()
	reloaded := newConfiguredApp(t.TempDir(), settings.Store{Dir: cfgDir})
	if got := reloaded.pref(iconTheme); got != "acme-icons" {
		t.Fatalf("persisted workbench.iconTheme = %q, want acme-icons", got)
	}

	if u := tt.Untracked(); len(u) > 0 {
		t.Fatalf("unexpected untracked signal reads: %v", u)
	}
	if se := tt.StaticEffects(); len(se) > 0 {
		t.Fatalf("unexpected static effects: %v", se)
	}
}

func TestIconThemePickerPreviewCancelAndChoose(t *testing.T) {
	cfgDir := t.TempDir()
	writeTestVSIX(t, filepath.Join(cfgDir, icontheme.DirName, "demo.vsix"), map[string]string{
		"extension/package.json": `{
			"contributes": {
				"iconThemes": [{"id": "demo-icons", "label": "Demo Icons", "path": "./icons.json"}]
			}
		}`,
		"extension/icons.json": `{
			"iconDefinitions": {"f": {"iconPath": "./f.svg"}},
			"file": "f"
		}`,
		"extension/f.svg": `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 16 16"><circle cx="8" cy="8" r="6" fill="#00aaee"/></svg>`,
	})

	a := newConfiguredApp(t.TempDir(), settings.Store{Dir: cfgDir})
	var c *ui.Context
	tt := ui.NewTester(func() {
		c = ui.Current()
		ui.Row().Children(func() { a.fileMark("main.go") })
	}, 40, 20)
	defer tt.Close()

	a.openIconThemePicker()
	p := a.picker.Peek()
	if p == nil {
		t.Fatal("expected icon theme picker to open")
	}

	ids := make(map[string]bool)
	for _, it := range p.items {
		ids[it.ID] = true
	}
	for _, want := range []string{icontheme.BuiltinMaterialID, icontheme.BuiltinMinimalID, icontheme.BuiltinNoneID, "demo-icons", openIconThemesFolderAction} {
		if !ids[want] {
			t.Errorf("picker missing item %q", want)
		}
	}

	// Preview switches active theme without persisting preference, cancel restores it.
	c.Post(func() { p.onPreview("demo-icons") })
	tt.Advance(0)
	if got := a.iconTheme.active.Peek().meta.ID; got != "demo-icons" {
		t.Fatalf("preview active theme: got %q, want demo-icons", got)
	}
	if got := a.pref(iconTheme); got != icontheme.DefaultID {
		t.Fatalf("preview should not persist pref: got %q", got)
	}
	c.Post(func() { p.onCancel() })
	tt.Advance(0)
	if got := a.iconTheme.active.Peek().meta.ID; got != icontheme.DefaultID {
		t.Fatalf("cancel should restore default theme: got %q", got)
	}

	// Choose persists preference and activates custom theme.
	c.Post(func() { p.choose("demo-icons") })
	tt.Advance(0)
	a.prefs.wait()
	if got := a.pref(iconTheme); got != "demo-icons" {
		t.Fatalf("choose pref: got %q, want demo-icons", got)
	}
	if got := a.iconTheme.active.Peek().meta.ID; got != "demo-icons" {
		t.Fatalf("choose active: got %q, want demo-icons", got)
	}
}

func TestTitlebarOpenActionsRemoved(t *testing.T) {
	_, tt := testApp(t, t.TempDir())
	if tt.HasExactText("打开文件") || tt.HasExactText("打开文件夹") {
		t.Fatal("duplicate open actions in title bar")
	}
	for _, label := range []string{"快速打开", "选择工作区", "打开文件…", "打开文件夹…"} {
		if !tt.HasExactText(label) {
			t.Errorf("missing action: %s", label)
		}
	}
}
