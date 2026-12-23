package app

import (
	"bytes"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/egoist/mygo/ui"

	"mte/internal/loc"
	"mte/internal/settings"
)

func TestExplorerMarkdownPreview(t *testing.T) {
	root := t.TempDir()
	write(t, root, "guide.MD", "# 项目指南\n\n这是**正文**。\n\n- 第一项\n- 第二项\n")
	write(t, root, "notes.md/file.txt", "text")
	write(t, root, "other.txt", "other")
	a, tt := testApp(t, root)
	until(t, tt, func() bool { return tt.HasExactText("guide.MD") })
	for _, name := range []string{"notes.md", "other.txt"} {
		if slices.Contains(explorerMenu(t, tt, name), "预览") {
			t.Fatal("preview offered for", name)
		}
		closeOpenMenu(tt)
	}
	menu := explorerMenu(t, tt, "guide.MD")
	if len(menu) < 2 || menu[0] != loc.FilesPreview() || menu[1] != loc.FilesOpenToSide() || a.current() != nil || a.loading.Peek() {
		t.Fatalf("expected preview above open to side without opening the file: %q", menu)
	}
	chooseExplorerItem(t, tt, "预览")
	until(t, tt, func() bool { return tt.HasExactText("Markdown 预览") })
	d := a.current()
	if !tt.HasExactText("项目指南") || !tt.HasText("这是正文。") || a.activeEditor().Valid() || tt.HasExactText("自动换行") {
		t.Fatalf("not showing rendered Markdown: %q", tt.Texts())
	}
	tt.Resize(1600, 720)
	heading, ok := tt.AccessByRole(ui.RoleHeading, "项目指南")
	if !ok || heading.Bounds.W <= 900 {
		t.Fatalf("markdown preview should fill wide panes without a 900px cap, got heading bounds %+v", heading.Bounds)
	}
	click(t, tt, "编辑源码")
	if !d.edit.Focused() || !a.activeEditor().Valid() {
		t.Fatal("source editor should have focus")
	}
	tt.Type("## 未保存内容\n\n")
	before, pos := d.edit.Buffer.String(), d.edit.Cursor()
	explorerMenu(t, tt, "guide.MD")
	chooseExplorerItem(t, tt, "预览")
	if a.current() != d || len(a.tabs.Peek()) != 1 || !tt.HasExactText("未保存内容") || !d.modified() {
		t.Fatalf("did not preview the existing buffer: %q", tt.Texts())
	}
	tt.Type("ignored")
	tt.Key(ui.Cmd, ui.KeyW)
	click(t, tt, "取消")
	click(t, tt, "编辑源码")
	if d.edit.Buffer.String() != before || d.edit.Cursor() != pos {
		t.Fatal("switching modes changed the contents or cursor")
	}
	tt.Key(ui.Cmd, ui.KeyZ)
	if d.modified() {
		t.Fatal("switching modes lost the undo history")
	}
	click(t, tt, "预览")
	click(t, tt, "other.txt")
	until(t, tt, func() bool { return a.current() != d })
	click(t, tt, "guide.MD")
	if a.current() != d || !d.edit.Focused() || d.showingPreview() {
		t.Fatal("normal open should return to the source editor")
	}
}

func previewPNG(t *testing.T, width, height int) string {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, width, height))
	draw.Draw(img, img.Bounds(), image.NewUniform(color.RGBA{R: 255, A: 255}), image.Point{}, draw.Src)
	var data bytes.Buffer
	if err := png.Encode(&data, img); err != nil {
		t.Fatal(err)
	}
	return data.String()
}

func TestImagePreviewTab(t *testing.T) {
	root := t.TempDir()
	data := previewPNG(t, 800, 400)
	write(t, root, "picture.PNG", data)
	write(t, root, "broken.jpg", "not an image")
	write(t, root, "other.txt", "other")
	a, tt := testApp(t, root)
	d := openPreferenceFile(t, a, tt, "picture.PNG")
	if d.edit != nil || d.canSave() || !d.preview.Peek() || !tt.HasExactText("800 × 400 px") ||
		!tt.HasExactText("图片预览") || tt.HasExactText("自动换行") || tt.HasExactText(loc.FindInFile()) {
		t.Fatalf("unexpected image tab: %q", tt.Texts())
	}
	for _, width := range []float32{1050, 740} {
		tt.Resize(width, 540)
		pic, ok := tt.AccessByRole(ui.RoleImage, "picture.PNG")
		if !ok || pic.Offscreen || pic.Bounds.W < 300 || pic.Bounds.H < 240 {
			t.Fatalf("missing image at width %v: %v", width, pic.Bounds)
		}
		center := pic.Bounds.Center()
		frame := tt.Image()
		if pixel := frame.RGBAAt(int(center.X), int(center.Y)); pixel.R < 250 || pixel.G > 10 || pixel.B > 10 {
			t.Fatalf("expected the picture centered in the preview, got %v", pixel)
		}
	}
	tt.Key(ui.Cmd, ui.KeyS)
	checkBytes(t, d, data)
	tt.Key(ui.Cmd, ui.KeyP)
	tt.Type("@")
	if !tt.HasText(loc.QuickSymbolNoFile()) {
		t.Fatal("image has no symbol buffer")
	}
	tt.Key(0, ui.KeyEscape)
	click(t, tt, "broken.jpg")
	until(t, tt, func() bool { return tt.HasText(loc.FilesInvalidImage()) })
	if a.current() != d {
		t.Fatal("a failed load replaced the current tab")
	}
	explorerMenu(t, tt, "picture.PNG")
	chooseExplorerItem(t, tt, "重命名…")
	tt.Type("moved")
	tt.Key(0, ui.KeyEnter)
	until(t, tt, func() bool { return a.current().title() == "moved.PNG" })
	if a.current().image != d.image {
		t.Fatal("rename discarded the image")
	}
	openPreferenceFile(t, a, tt, "other.txt")
	if len(a.tabs.Peek()) != 1 {
		t.Fatal("a temporary image tab was not reused")
	}
}

func TestSVGPreviewAndMarkdownImages(t *testing.T) {
	root := t.TempDir()
	const svg = `<svg width="100" height="50"><rect width="100" height="50" fill="blue"/></svg>`
	write(t, root, "my icon.svg", svg)
	write(t, root, "docs/guide.md", "<h1>测试文档</h1>\n\n![示例](../my%20icon.svg)")
	a, tt := testApp(t, root)
	d := openPreferenceFile(t, a, tt, "my icon.svg")
	until(t, tt, func() bool { _, ok := tt.AccessByRole(ui.RoleImage, d.title()); return ok })
	click(t, tt, "编辑源码")
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("<svg>")
	click(t, tt, "预览")
	until(t, tt, func() bool { return tt.HasText(loc.FilesInvalidImage()) })
	click(t, tt, "编辑源码")
	tt.Key(ui.Cmd, ui.KeyZ)
	if d.edit.Buffer.String() != svg {
		t.Fatal("lost SVG source")
	}
	click(t, tt, "docs")
	until(t, tt, func() bool { return tt.HasExactText("guide.md") })
	explorerMenu(t, tt, "guide.md")
	chooseExplorerItem(t, tt, "预览")
	until(t, tt, func() bool { _, ok := tt.AccessByRole(ui.RoleImage, "示例"); return ok })
	if !tt.HasExactText("测试文档") {
		t.Fatalf("unrendered HTML heading: %q", tt.Texts())
	}

	load := markdownImages(t.Context(), root, filepath.Join(root, "docs"))
	first, err := load("../my%20icon.svg")
	if err != nil {
		t.Fatal(err)
	}
	if again, err := load("../my%20icon.svg#mark"); err != nil || first != again {
		t.Fatal("repeated image reference was not reused")
	}
	outside := filepath.Join(t.TempDir(), "other.svg")
	write(t, filepath.Dir(outside), filepath.Base(outside), svg)
	if err := os.Symlink(filepath.Dir(outside), filepath.Join(root, "docs", "link")); err == nil {
		if src, err := load("link/other.svg"); src != nil || err == nil {
			t.Fatal("loaded an image through a symlink")
		}
	}
	for _, target := range []string{outside, "file://" + outside, "../../other.svg", "ftp://example.org/pic.png", "javascript:alert(1)"} {
		if src, err := load(target); src != nil || err == nil {
			t.Fatal("unexpected image load", target)
		}
	}
}

func TestPreviewRefreshAfterCheckout(t *testing.T) {
	root := t.TempDir()
	write(t, root, "picture.png", previewPNG(t, 20, 10))
	write(t, root, "guide.md", "# 原标题")
	a, tt, c := preferenceApp(t, root, settings.Store{})
	openPreferenceFile(t, a, tt, "picture.png")
	explorerMenu(t, tt, "guide.md")
	chooseExplorerItem(t, tt, "预览")
	until(t, tt, func() bool { return tt.HasExactText("原标题") })
	refresh := func() {
		done := false
		c.Post(func() { a.refreshGitDocuments(root, func() { done = true }) })
		until(t, tt, func() bool { return done })
	}
	write(t, root, "guide.md", "# 新标题")
	write(t, root, "picture.png", previewPNG(t, 10, 20))
	refresh()
	if !tt.HasExactText("新标题") || a.tabs.Peek()[0].image.width != 10 {
		t.Fatalf("stale preview after checkout: %q", tt.Texts())
	}
	if err := os.Remove(filepath.Join(root, "picture.png")); err != nil {
		t.Fatal(err)
	}
	refresh()
	if len(a.tabs.Peek()) != 1 || !tt.HasExactText("新标题") {
		t.Fatal("removed image tab was not closed")
	}
}
