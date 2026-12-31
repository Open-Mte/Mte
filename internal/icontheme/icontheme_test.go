package icontheme

import (
	"archive/zip"
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

const sampleSVG = `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 16 16"><rect width="16" height="16" fill="#4f6ef7"/></svg>`

func makeZipBytes(t *testing.T, files map[string]string) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for name, body := range files {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatalf("create zip entry %s: %v", name, err)
		}
		if _, err := w.Write([]byte(body)); err != nil {
			t.Fatalf("write zip entry %s: %v", name, err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatalf("close zip: %v", err)
	}
	return buf.Bytes()
}

func TestRegistryBuiltinsAndStandaloneTheme(t *testing.T) {
	matZip := makeZipBytes(t, map[string]string{
		"dist/material-icons.json": `{
			"iconDefinitions": {
				"file": {"iconPath": "./../icons/file.svg"},
				"go": {"iconPath": "./../icons/go.svg"},
				"toml": {"iconPath": "./../icons/toml.svg"},
				"toml_light": {"iconPath": "./../icons/toml_light.svg"},
				"folder": {"iconPath": "./../icons/folder.svg"},
				"folder-open": {"iconPath": "./../icons/folder-open.svg"}
			},
			"file": "file",
			"folder": "folder",
			"folderExpanded": "folder-open",
			"fileExtensions": {"go": "go", "toml": "toml"}
		}`,
		"icons/file.svg":        sampleSVG,
		"icons/go.svg":          sampleSVG,
		"icons/toml.svg":        sampleSVG,
		"icons/toml_light.svg":  sampleSVG,
		"icons/folder.svg":      sampleSVG,
		"icons/folder-open.svg": sampleSVG,
	})

	reg, errs := New("", matZip)
	if len(errs) != 0 {
		t.Fatalf("unexpected errs: %v", errs)
	}
	all := reg.All()
	if len(all) != 3 {
		t.Fatalf("got %d built-in themes, want 3: %+v", len(all), all)
	}
	if all[0].ID != BuiltinMaterialID || all[1].ID != BuiltinMinimalID || all[2].ID != BuiltinNoneID {
		t.Fatalf("unexpected built-in order: %+v", all)
	}

	th, meta, err := reg.Load(BuiltinMaterialID)
	if err != nil || th == nil || meta.Kind != KindTheme {
		t.Fatalf("Load(material): th=%v meta=%+v err=%v", th, meta, err)
	}
	if got := th.FileIconID("app.toml", "", AppearanceDark); got != "toml" {
		t.Fatalf("dark toml: got %q, want toml", got)
	}
	if got := th.FileIconID("app.toml", "", AppearanceLight); got != "toml_light" {
		t.Fatalf("light toml: got %q, want toml_light", got)
	}
	if data, asset, err := th.ReadIcon("go"); err != nil || asset != "icons/go.svg" || len(data) == 0 {
		t.Fatalf("ReadIcon(go): asset=%q len=%d err=%v", asset, len(data), err)
	}

	if th, meta, err := reg.Load(BuiltinMinimalID); err != nil || th != nil || meta.Kind != KindMinimal {
		t.Fatalf("Load(minimal): th=%v meta=%+v err=%v", th, meta, err)
	}
	if th, meta, err := reg.Load(BuiltinNoneID); err != nil || th != nil || meta.Kind != KindNone {
		t.Fatalf("Load(none): th=%v meta=%+v err=%v", th, meta, err)
	}
}

func TestRegistryLoadsVSIXAndUnpackedExtension(t *testing.T) {
	cfgDir := t.TempDir()
	themesDir := filepath.Join(cfgDir, DirName)
	if err := os.MkdirAll(themesDir, 0o755); err != nil {
		t.Fatal(err)
	}

	// 1. VS Code .vsix archive with package.nls.json, light/HC overrides,
	//    languageIds, rootFolder, and hidesExplorerArrows.
	vsix := makeZipBytes(t, map[string]string{
		"extension/package.json": `{
			"name": "catppuccin-icons",
			"contributes": {
				"iconThemes": [
					{"id": "catppuccin-mocha", "label": "%theme.mocha%", "path": "./themes/mocha.json"}
				]
			}
		}`,
		"extension/package.nls.json": `{"theme.mocha": "Catppuccin Mocha"}`,
		"extension/themes/mocha.json": `{
			// JSONC comment allowed
			"hidesExplorerArrows": true,
			"iconDefinitions": {
				"_file": {"iconPath": "../icons/file.svg"},
				"_file_light": {"iconPath": "../icons/file-light.svg"},
				"_go": {"iconPath": "../icons/go.svg"},
				"_go_hc": {"iconPath": "../icons/go-hc.svg"},
				"_md": {"iconPath": "../icons/md.svg"},
				"_folder": {"iconPath": "../icons/folder.svg"},
				"_folder_open": {"iconPath": "../icons/folder-open.svg"},
				"_root": {"iconPath": "../icons/root.svg"},
				"_root_open": {"iconPath": "../icons/root-open.svg"},
				"_escape": {"iconPath": "../../../../etc/passwd"}
			},
			"file": "_file",
			"folder": "_folder",
			"folderExpanded": "_folder_open",
			"rootFolder": "_root",
			"rootFolderExpanded": "_root_open",
			"fileExtensions": {"go": "_go",},
			"languageIds": {"markdown": "_md"},
			"light": {
				"file": "_file_light"
			},
			"highContrast": {
				"fileExtensions": {"go": "_go_hc"}
			}
		}`,
		"extension/icons/file.svg":        sampleSVG,
		"extension/icons/file-light.svg":  sampleSVG,
		"extension/icons/go.svg":          sampleSVG,
		"extension/icons/go-hc.svg":       sampleSVG,
		"extension/icons/md.svg":          sampleSVG,
		"extension/icons/folder.svg":      sampleSVG,
		"extension/icons/folder-open.svg": sampleSVG,
		"extension/icons/root.svg":        sampleSVG,
		"extension/icons/root-open.svg":   sampleSVG,
	})
	if err := os.WriteFile(filepath.Join(themesDir, "catppuccin.vsix"), vsix, 0o644); err != nil {
		t.Fatal(err)
	}

	// 2. Unpacked extension directory.
	unpackedDir := filepath.Join(themesDir, "my-icons")
	if err := os.MkdirAll(filepath.Join(unpackedDir, "svg"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(unpackedDir, "package.json"), []byte(`{
		"contributes": {
			"iconThemes": [{"id": "my-custom-icons", "label": "My Custom Icons", "path": "./icons.json"}]
		}
	}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(unpackedDir, "icons.json"), []byte(`{
		"iconDefinitions": {
			"f": {"iconPath": "./svg/f.svg"},
			"ts": {"iconPath": "./svg/ts.svg"}
		},
		"file": "f",
		"fileExtensions": {"test.ts": "ts"}
	}`), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"f.svg", "ts.svg"} {
		if err := os.WriteFile(filepath.Join(unpackedDir, "svg", name), []byte(sampleSVG), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	// 3. Font-only theme (like Seti) should be rejected cleanly without breaking registry.
	fontOnly := makeZipBytes(t, map[string]string{
		"extension/package.json": `{
			"contributes": {
				"iconThemes": [{"id": "seti-font", "label": "Seti", "path": "./seti.json"}]
			}
		}`,
		"extension/seti.json": `{
			"fonts": [{"id": "seti", "src": [{"path": "./seti.woff"}]}],
			"iconDefinitions": {"_default": {"fontCharacter": "\\E023"}},
			"file": "_default"
		}`,
	})
	if err := os.WriteFile(filepath.Join(themesDir, "seti.vsix"), fontOnly, 0o644); err != nil {
		t.Fatal(err)
	}

	reg, errs := New(cfgDir, nil)
	if len(errs) != 1 || !errors.Is(errs[0], ErrFontOnlyTheme) {
		t.Fatalf("expected 1 font-only error, got %v", errs)
	}
	customs := reg.Custom()
	if len(customs) != 2 {
		t.Fatalf("expected 2 custom themes, got %+v", customs)
	}

	// Lookup by label works too.
	meta, ok := reg.Lookup("Catppuccin Mocha")
	if !ok || meta.ID != "catppuccin-mocha" {
		t.Fatalf("Lookup by label failed: meta=%+v ok=%v", meta, ok)
	}

	th, _, err := reg.Load("catppuccin-mocha")
	if err != nil || th == nil {
		t.Fatalf("Load(catppuccin-mocha): err=%v", err)
	}
	if !th.HidesExplorerArrows() {
		t.Fatal("expected hidesExplorerArrows=true")
	}
	// Path traversal entry must be dropped.
	if _, ok := th.IconPath("_escape"); ok {
		t.Fatal("expected path traversal icon to be rejected")
	}
	// Appearance overrides.
	if got := th.FileIconID("README", "", AppearanceDark); got != "_file" {
		t.Fatalf("dark default file: got %q", got)
	}
	if got := th.FileIconID("README", "", AppearanceLight); got != "_file_light" {
		t.Fatalf("light default file: got %q", got)
	}
	if got := th.FileIconID("main.go", "", AppearanceHighContrast); got != "_go_hc" {
		t.Fatalf("hc go file: got %q", got)
	}
	// Language ID fallback.
	if got := th.FileIconID("NOTES", "markdown", AppearanceDark); got != "_md" {
		t.Fatalf("languageIds fallback: got %q", got)
	}
	// Root folder rules.
	if got := th.FolderIconID("workspace", false, true, AppearanceDark); got != "_root" {
		t.Fatalf("root folder: got %q", got)
	}
	if got := th.FolderIconID("workspace", true, true, AppearanceDark); got != "_root_open" {
		t.Fatalf("root folder open: got %q", got)
	}
	if data, asset, err := th.ReadIcon("_go"); err != nil || asset != "extension/icons/go.svg" || len(data) == 0 {
		t.Fatalf("ReadIcon(_go): asset=%q len=%d err=%v", asset, len(data), err)
	}

	// Verify unpacked extension loads and matches compound extensions.
	unpacked, _, err := reg.Load("my-custom-icons")
	if err != nil || unpacked == nil {
		t.Fatalf("Load(my-custom-icons): err=%v", err)
	}
	if got := unpacked.FileIconID("src/app.test.ts", "", AppearanceDark); got != "ts" {
		t.Fatalf("compound extension: got %q, want ts", got)
	}
	if data, asset, err := unpacked.ReadIcon("ts"); err != nil || asset != "svg/ts.svg" || len(data) == 0 {
		t.Fatalf("ReadIcon(ts): asset=%q len=%d err=%v", asset, len(data), err)
	}
}
