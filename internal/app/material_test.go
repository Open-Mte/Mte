package app

import (
	"bytes"
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestMaterialFileIcons(t *testing.T) {
	theme := material()
	for name, want := range map[string]string{
		".DS_Store": "file", ".env": "tune", ".env.example": "tune", ".gitignore": "git", ".npmrc": "npm",
		"AGENTS.md": "agent", "docs/ARCHITECTURE.md": "architecture", "README.md": "readme", "notes.md": "markdown",
		"bootstrap.bat": "console", "bootstrap.sh": "console", "ecosystem.config.cjs": "pm2-ecosystem",
		"package-lock.json": "nodejs", "package.json": "nodejs", "tsconfig.json": "tsconfig", "tsconfig.check.json": "json",
		"types.d.ts": "typescript-def", "src/file.test.ts": "test-ts", "src/INDEX.TS": "typescript",
		"src/main.go": "go", "go.mod": "go-mod", "a/.config/stylelintrc.json": "stylelint",
		"unknown.no-such-extension": "file",
	} {
		if got := theme.fileID(name); got != want {
			t.Errorf("%s: got %s, want %s", name, got, want)
		}
	}
}

func TestMaterialFolderIcons(t *testing.T) {
	theme := material()
	for name, want := range map[string]string{
		"generated": "folder-generator", "deploy": "folder", "dist": "folder-dist", "node_modules": "folder-node",
		"scripts": "folder-scripts", "src": "folder-src", "templates": "folder-template", "tests": "folder-test",
		"repo/.github/workflows": "folder-gh-workflows",
	} {
		if got := theme.folderID(name, false); got != want {
			t.Errorf("%s: got %s, want %s", name, got, want)
		}
		if got := theme.folderID(name, true); got != want+"-open" {
			t.Errorf("expanded %s: got %s, want %s-open", name, got, want)
		}
	}
}

func TestMaterialAssets(t *testing.T) {
	theme := material()
	for id := range theme.IconDefinitions {
		svg := theme.image(id)
		if w, h := svg.Size(); w <= 0 || h <= 0 {
			t.Errorf("empty icon: %s", id)
		}
		if svg != theme.image(id) {
			t.Errorf("uncached icon: %s", id)
		}
	}
	if len(theme.cache) > maxMaterialSVGCache {
		t.Fatalf("material svg cache grew to %d, want <= %d", len(theme.cache), maxMaterialSVGCache)
	}
}

func TestMaterialIconsFollowAppearance(t *testing.T) {
	theme := material()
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
					ui.Image(theme.image(id)).Style(markSize)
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
