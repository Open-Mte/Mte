package app

import (
	"image"
	"image/color"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"mte/internal/loc"
	"mte/internal/settings"
	"mte/internal/workspace"
)

func TestQuickOpenSwitchModes(t *testing.T) {
	root := t.TempDir()
	write(t, root, "notes.txt", "title\n正文内容")
	write(t, root, "pkg/service.go", "package service")
	a, tt := testApp(t, root)
	tt.SetLocale("zh-Hans")
	d := openPreferenceFile(t, a, tt, "notes.txt")
	tt.Type("draft ")
	checkFiles := func() {
		t.Helper()
		if !tt.Focused("搜索文件名或路径") || tt.TextInputState().Text != "" || a.panel.Peek() != explorer {
			t.Fatalf("expected empty file picker without changing sidebar: %q", tt.Texts())
		}
	}

	click(t, tt, "快速打开")
	checkFiles()
	tt.Type(":")
	tt.Advance(150 * time.Millisecond)
	if !tt.Focused("转到行或列") || tt.TextInputState().Text != ":" || !tt.HasExactText("键入要转到的行号(从 1 到 2)。") {
		t.Fatalf("colon did not switch to line navigation: %q", tt.Texts())
	}
	tt.Key(0, ui.KeyBackspace)
	checkFiles()
	tt.Type(":2:3")
	tt.Key(0, ui.KeyEnter)
	if a.current() != d || !tt.HasExactText("行 2，列 3") {
		t.Fatalf("file picker failed to jump within the current buffer: %q", tt.Texts())
	}

	click(t, tt, "行 2，列 3")
	tt.Key(0, ui.KeyBackspace)
	checkFiles()
	tt.Type("service")
	until(t, tt, func() bool { return tt.HasText("1 条结果") && tt.HasExactText("service.go") })
	tt.Key(0, ui.KeyEnter)
	until(t, tt, func() bool { return a.current() != nil && a.current().title() == "service.go" })
	if len(a.tabs.Peek()) != 2 || !d.modified() || d.edit.Buffer.String() != "draft title\n正文内容" {
		t.Fatal("opening the result discarded the unsaved buffer")
	}

	tt.Key(ui.Cmd, ui.KeyP)
	checkFiles()
	tt.Key(0, ui.KeyEscape)
	if tt.Focused("搜索文件名或路径") || a.current() == nil || a.current().title() != "service.go" {
		t.Fatal("cancelling quick open changed the active tab")
	}
}

func TestQuickOpenFilePositionAndActions(t *testing.T) {
	root := t.TempDir()
	write(t, root, "src/handler.go", "package demo\n中文字符\n")
	write(t, root, "tests/handler.go", "package test\n")
	a, tt := testApp(t, root)
	tt.Key(ui.Cmd, ui.KeyP)
	tt.Type(":")
	if !tt.HasText("请先打开文件") {
		t.Fatal(tt.Texts())
	}
	tt.Key(0, ui.KeyBackspace)
	click(t, tt, "转到文件")
	if tt.HasExactText("转到文件") || !tt.Focused("搜索文件名或路径") {
		t.Fatal(tt.Texts())
	}
	publish := holdQuickIndex(t, a, tt)
	tt.Type("src/handler.go:2:3")
	// Enter before the worker returns must open only the latest search.
	tt.Key(0, ui.KeyEnter)
	publish()
	until(t, tt, func() bool { return tt.HasExactText("行 2，列 3") })
	if a.relative(a.current().path) != filepath.Join("src", "handler.go") {
		t.Fatal(a.current().path)
	}
	tt.Key(ui.Cmd, ui.KeyP)
	if !tt.HasExactText("最近打开") {
		t.Fatal(tt.Texts())
	}
	click(t, tt, "转到行或列")
	tt.Type("1")
	if tt.TextInputState().Text != ":1" {
		t.Fatal(tt.TextInputState().Text)
	}
	tt.Key(0, ui.KeyEnter)
	if !tt.HasExactText("行 1，列 1") {
		t.Fatal(tt.Texts())
	}
	tt.Key(ui.Cmd, ui.KeyP)
	tt.Type("handler")
	until(t, tt, func() bool { return tt.HasExactText("2 条结果") })
	tt.Key(0, ui.KeyDown)
	tt.Key(0, ui.KeyEnter)
	until(t, tt, func() bool { return a.relative(a.current().path) == filepath.Join("tests", "handler.go") })
}

// Hold back the snapshot until the test publishes it. A warm search can
// finish in the input frame, so timing the worker cannot force a pending Enter.
func holdQuickIndex(t *testing.T, a *app, tt *ui.Tester) func() {
	t.Helper()
	until(t, tt, func() bool { return a.quick.cancelIndex == nil && a.quick.index.Peek().files != nil })
	ready := a.quick.index.Peek()
	a.quick.index.Set(quickIndexResult{})
	return func() { a.quick.index.Set(ready) }
}

func TestQuickOpenCancelPending(t *testing.T) {
	root := t.TempDir()
	write(t, root, "other.txt", "other")
	write(t, root, "current.txt", "line one\nline two")
	a, tt := testApp(t, root)
	d := openPreferenceFile(t, a, tt, "current.txt")
	tt.Key(ui.Cmd, ui.KeyP)
	publish := holdQuickIndex(t, a, tt)
	tt.Type("other")
	tt.Key(0, ui.KeyEnter)
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type(":2")
	publish()
	tt.Key(0, ui.KeyEnter)
	if a.current() != d || !tt.HasExactText("行 2，列 1") || a.loading.Peek() {
		t.Fatal("a cancelled file search interrupted the jump", tt.Texts())
	}
}

func TestQuickOpenWarmTypingAndRefresh(t *testing.T) {
	root := t.TempDir()
	write(t, root, "pkg/green.txt", "")
	write(t, root, "pkg/go.txt", "")
	a, tt := testApp(t, root)
	// QuickIndex must stay lazy until Quick Open is opened for the first time.
	if a.quick.index.Peek().files != nil || a.quick.cancelIndex != nil {
		t.Fatal("QuickIndex scanned eagerly before Quick Open was opened")
	}
	tt.Key(ui.Cmd, ui.KeyP)
	until(t, tt, func() bool { return a.quick.index.Peek().files != nil && a.quick.cancelIndex == nil })
	snapshot := a.quick.index.Peek()
	// Each edit must produce the right result in the input frame without
	// advancing the timer or waiting for a new directory walk.
	for _, step := range []struct{ text, hint string }{
		{"g", "2 条结果"}, {"o", "1 条结果"}, {"z", "没有匹配的文件"},
	} {
		tt.Type(step.text)
		if !tt.HasExactText(step.hint) || tt.HasExactText("正在搜索…") ||
			a.quick.index.Peek() != snapshot || a.quick.cancelIndex != nil {
			t.Fatalf("after %q: %q", step.text, tt.Texts())
		}
	}
	tt.Key(0, ui.KeyBackspace)
	if !tt.HasExactText("go.txt") || tt.HasExactText("green.txt") {
		t.Fatal(tt.Texts())
	}
	tt.Key(0, ui.KeyEscape)
	write(t, root, "pkg/go-new.txt", "")
	tt.Key(ui.Cmd, ui.KeyP)
	tt.Type("go")
	until(t, tt, func() bool { return tt.HasExactText("go-new.txt") && tt.HasExactText("2 条结果") })
	tt.Key(0, ui.KeyEscape)

	next := t.TempDir()
	write(t, next, "src/go-next.txt", "")
	tt.DropFiles(ui.Point{X: 500, Y: 300}, next)
	tt.Key(ui.Cmd, ui.KeyP)
	tt.Type("go")
	until(t, tt, func() bool { return tt.HasExactText("go-next.txt") && tt.HasExactText("1 条结果") })
	if tt.HasExactText("go-new.txt") {
		t.Fatal("stale results after switching workspaces", tt.Texts())
	}
}

func TestQuickOpenSelectionOnIndexUpdate(t *testing.T) {
	for _, tc := range []struct {
		navigate bool
		want     string
	}{{false, "go"}, {true, "go-b.txt"}} {
		t.Run(tc.want, func(t *testing.T) {
			root := t.TempDir()
			write(t, root, "pkg/go-a.txt", "")
			write(t, root, "pkg/go-b.txt", "")
			a, tt := testApp(t, root)
			tt.Key(ui.Cmd, ui.KeyP)
			tt.Type("go")
			until(t, tt, func() bool { return a.quick.cancelIndex == nil && tt.HasExactText("2 条结果") })
			if tc.navigate {
				tt.Key(0, ui.KeyDown)
			}
			// An external change adds a better result after the cached hits.
			write(t, root, "pkg/go", "")
			fresh, err := workspace.NewQuickIndex(t.Context(), root)
			if err != nil {
				t.Fatal(err)
			}
			a.quick.index.Set(quickIndexResult{files: fresh})
			until(t, tt, func() bool { return tt.HasExactText("3 条结果") })
			tt.Key(0, ui.KeyEnter)
			until(t, tt, func() bool { return a.current() != nil })
			if got := a.current().title(); got != tc.want {
				t.Fatalf("opened %q, want %q", got, tc.want)
			}
		})
	}
}

func TestQuickPickEmptyStateHighlight(t *testing.T) {
	root := t.TempDir()
	write(t, root, "main.go", "package main\n")
	store := settings.Store{Dir: t.TempDir()}
	if err := store.Save("", settings.Values{colorTheme: "quiet-light"}); err != nil {
		t.Fatal(err)
	}
	_, tt, _ := preferenceApp(t, root, store)

	wantSel := color.RGBA{R: 0xc4, G: 0xd9, B: 0xb1, A: 0xff}
	checkEmptyRow := func(label string) {
		t.Helper()
		r, ok := tt.Find(label)
		if !ok || r.W <= 0 || r.H <= 0 {
			t.Fatalf("missing empty state %q: %v (%q)", label, r, tt.Texts())
		}
		img := tt.Image()
		// Sample a background pixel to the right of the text inside the highlighted row.
		x := int(r.X + r.W + 40)
		y := int(r.Y + r.H/2)
		if got := img.RGBAAt(x, y); got != wantSel {
			t.Fatalf("empty state %q bg at (%d,%d) = #%02x%02x%02x, want #%02x%02x%02x",
				label, x, y, got.R, got.G, got.B, wantSel.R, wantSel.G, wantSel.B)
		}
	}

	// Quick Open file empty state and top-anchored position over the title bar.
	tt.Key(ui.Cmd, ui.KeyP)
	if panel, ok := tt.Find("快速打开文件"); !ok || panel.Y != pickPanelTop {
		t.Fatalf("quick open panel rect = %v (found=%v), want Y=%v", panel, ok, pickPanelTop)
	}
	tt.Type("11")
	until(t, tt, func() bool { return tt.HasExactText("没有匹配的文件") })
	checkEmptyRow("没有匹配的文件")

	// Command Palette empty state
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type(">不存在的命令")
	until(t, tt, func() bool { return tt.HasExactText("没有匹配的命令") })
	checkEmptyRow("没有匹配的命令")
	tt.Key(0, ui.KeyEscape)

	// Status picker empty state (Theme Picker)
	click(t, tt, "管理")
	chooseMenuItem(t, tt, "主题", "颜色主题")
	tt.Type("zzzzzz")
	until(t, tt, func() bool { return tt.HasExactText("没有匹配的选项") })
	checkEmptyRow("没有匹配的选项")
	tt.Key(0, ui.KeyEscape)

	if u := tt.Untracked(); len(u) > 0 {
		t.Fatal(u)
	}
	if u := tt.StaticEffects(); len(u) > 0 {
		t.Fatal(u)
	}
}

func TestQuickPickPlaceholderColor(t *testing.T) {
	root := t.TempDir()
	write(t, root, "main.go", "package main\n")
	store := settings.Store{Dir: t.TempDir()}
	if err := store.Save("", settings.Values{colorTheme: "light"}); err != nil {
		t.Fatal(err)
	}
	_, tt, _ := preferenceApp(t, root, store)

	// Open Quick Open with empty query so the placeholder renders on white input bg.
	tt.Key(ui.Cmd, ui.KeyP)
	r, ok := tt.Find("搜索文件名或路径")
	if !ok || r.W < 40 || r.H < 10 {
		t.Fatalf("missing quick open input: %v (found=%v)", r, ok)
	}
	img := tt.Image()
	// Scan inside the input (excluding border and leading caret) for the darkest
	// placeholder glyph pixel. With input.placeholderForeground (#767676), glyphs
	// must stay around #767676 and never drop to foreground ink (#3b3b3b).
	minGray := 255
	foundGlyph := false
	for y := int(r.Y) + 4; y < int(r.Y+r.H)-4; y++ {
		for x := int(r.X) + 16; x < int(r.X)+180; x++ {
			c := img.RGBAAt(x, y)
			if c.R == 255 && c.G == 255 && c.B == 255 {
				continue
			}
			// Ignore non-neutral pixels if any.
			if absInt(int(c.R)-int(c.G)) > 8 || absInt(int(c.G)-int(c.B)) > 8 {
				continue
			}
			foundGlyph = true
			if int(c.R) < minGray {
				minGray = int(c.R)
			}
		}
	}
	if !foundGlyph {
		t.Fatal("expected rendered placeholder glyphs inside quick open input")
	}
	if minGray < 0x6a || minGray > 0x90 {
		t.Fatalf("placeholder darkest channel = 0x%02x, want near #767676 (not foreground #3b3b3b)", minGray)
	}
	if u := tt.Untracked(); len(u) > 0 {
		t.Fatal(u)
	}
	if u := tt.StaticEffects(); len(u) > 0 {
		t.Fatal(u)
	}
}

func TestManageMenuShadowPlatform(t *testing.T) {
	heavy := manageMenuShadow("darwin")
	if heavy.Y != 6 || heavy.Blur != 26 {
		t.Fatalf("darwin manage menu shadow = %+v, want Y=6 Blur=26", heavy)
	}
	heavy = manageMenuShadow("windows")
	if heavy.Y != 6 || heavy.Blur != 26 {
		t.Fatalf("windows manage menu shadow = %+v, want Y=6 Blur=26", heavy)
	}
	compact := manageMenuShadow("linux")
	if compact.Y != 0 || compact.Blur != 8 {
		t.Fatalf("linux manage menu shadow = %+v, want Y=0 Blur=8", compact)
	}
}

func TestManageMenuMatchesQuickPickRadiusAndShadow(t *testing.T) {
	root := t.TempDir()
	store := settings.Store{Dir: t.TempDir()}
	if err := store.Save("", settings.Values{colorTheme: "light"}); err != nil {
		t.Fatal(err)
	}
	_, tt, _ := preferenceApp(t, root, store)
	baseImg := tt.Image()

	// Measure Command Palette corner curve and shadow drop below bottom edge.
	tt.Key(ui.Cmd, ui.KeyP)
	pickRect, ok := tt.Find(loc.QuickOpenFile())
	if !ok {
		t.Fatalf("missing quick open panel: %v", tt.Texts())
	}
	pickImg := tt.Image()
	tt.Key(0, ui.KeyEscape)

	// Open Manage menu and find its RoleMenu panel bounds.
	click(t, tt, loc.Manage())
	var menuRect ui.Rect
	for _, n := range tt.AccessAll() {
		if n.Role == ui.RoleMenu {
			menuRect = n.Bounds
		}
	}
	if menuRect.W <= 0 || menuRect.H <= 0 {
		t.Fatalf("missing open Manage menu panel: %v", tt.Texts())
	}
	menuImg := tt.Image()

	// Compare top-left corner interior offset along the inner top edge (y+1):
	// with radius 6 DIP (accounting for MyGo's themedRadius offset), the first
	// interior pixel at y+1 starts at the same x offset as the command palette.
	cornerInteriorOffset := func(img *image.RGBA, r ui.Rect) int {
		interior := img.RGBAAt(int(r.X+r.W/2), int(r.Y+1))
		for dx := 0; dx < 12; dx++ {
			if img.RGBAAt(int(r.X)+dx, int(r.Y)+1) == interior {
				return dx
			}
		}
		return -1
	}
	pickCorner := cornerInteriorOffset(pickImg, pickRect)
	menuCorner := cornerInteriorOffset(menuImg, menuRect)
	if pickCorner < 4 || menuCorner != pickCorner {
		t.Fatalf("top-left corner interior offset: manage menu=%d, quick pick=%d", menuCorner, pickCorner)
	}

	// Compare shadow darkening right below each panel's bottom edge.
	shadowDrop := func(before, after *image.RGBA, r ui.Rect, dy int) int {
		x, y := int(r.X+r.W/2), int(r.Y+r.H)+dy
		b, a := before.RGBAAt(x, y), after.RGBAAt(x, y)
		return int(b.R) - int(a.R)
	}
	pickDrop := shadowDrop(baseImg, pickImg, pickRect, 4)
	menuDrop := shadowDrop(baseImg, menuImg, menuRect, 4)
	if absInt(menuDrop-pickDrop) > 4 {
		t.Fatalf("shadow drop 4px below panel: manage menu=%d, quick pick=%d", menuDrop, pickDrop)
	}

	if u := tt.Untracked(); len(u) > 0 {
		t.Fatal(u)
	}
	if u := tt.StaticEffects(); len(u) > 0 {
		t.Fatal(u)
	}
}
