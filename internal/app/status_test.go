package app

import (
	"math"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"

	"mte/internal/loc"
)

func TestStatusbarAppIcon(t *testing.T) {
	a, tt := testApp(t, t.TempDir())
	button, ok := tt.Find("显示资源管理器")
	sidebar, visible := tt.Find("工作区目录")
	if !ok || !visible || button.X != 0 || button.X+button.W != sidebar.X {
		t.Fatalf("status button %v does not align with sidebar %v", button, sidebar)
	}
	tt.Key(ui.Cmd, ui.KeyB)
	click(t, tt, "显示资源管理器")
	if a.hidden.Peek() || a.panel.Peek() != explorer {
		t.Fatal("app icon did not reopen the explorer")
	}
}

func TestStatusbar(t *testing.T) {
	root := t.TempDir()
	// 10,220 bytes, with the cursor on line 208 at EOF.
	write(t, root, "config.yaml", "config:\n  enabled: true\n"+strings.Repeat("#"+strings.Repeat("x", 47)+"\n", 204)+"#"+strings.Repeat("y", 198)+"\n")
	write(t, root, "main.go", "\ufeffpackage main\r\n\t中\r\n")
	write(t, root, "mixed.txt", "a\r\nb\nc\r")
	a, tt := testApp(t, root)
	until(t, tt, func() bool { return tt.HasExactText("config.yaml") })
	show := func(name string) {
		t.Helper()
		click(t, tt, name)
		until(t, tt, func() bool { return a.current() != nil && a.current().title() == name && !a.loading.Peek() })
	}
	check := func(labels ...string) {
		t.Helper()
		for _, label := range labels {
			if !tt.HasExactText(label) {
				t.Fatalf("missing %q in %q", label, tt.Texts())
			}
		}
	}
	show("config.yaml")
	a.current().edit.GoTo(editor.Pos{Line: 207})
	tt.Frame()
	check("9.98 KiB", "行 208，列 1", "空格: 2", "UTF-8", "LF", "{}", "YAML")
	tt.Type("hello")
	check("9.99 KiB", "行 208，列 6")
	tt.Key(ui.Cmd, ui.KeyZ)
	check("9.98 KiB")
	show("main.go")
	check("23 B", "行 1，列 1", "制表符: 4", "UTF-8 BOM", "CRLF", "Go")
	tt.Type("中")
	check("26 B", "行 1，列 2")
	show("mixed.txt")
	until(t, tt, func() bool { return tt.HasExactText("7 B") })
	check("混合", "空格: 4", "纯文本")
	tt.Type("中")
	until(t, tt, func() bool { return tt.HasExactText("10 B") })
	tt.Key(ui.Cmd, ui.KeyZ)
	tt.Key(ui.Cmd, ui.KeyW)
	check("26 B", "制表符: 4", "Go")
}

func TestStatusIndentAndSize(t *testing.T) {
	for n, want := range map[int]string{0: "0 B", 1023: "1023 B", 1024: "1.00 KiB", 1 << 20: "1.00 MiB"} {
		if got := formatSize(n); got != want {
			t.Errorf("size %d: %s", n, got)
		}
	}
	for _, tc := range []struct{ name, text, want string }{
		{"a.yaml", "key: 1", "空格: 2"},
		{"a.yaml", "key:\n    child: 1", "空格: 4"},
		{"a.go", "package main", "制表符: 4"},
		{"a.go", "\ttab\n  a\n  b", "制表符: 4"},
		{"a.go", "  a\n    b", "空格: 2"},
		{"a.txt", "a\n   b", "空格: 3"},
	} {
		buf := editor.NewBuffer(tc.text)
		buf.SetLanguage(editor.LanguageFor(tc.name))
		if got := indentLabel(fileIndent(buf)); got != tc.want {
			t.Errorf("%s %q: got %s, want %s", tc.name, tc.text, got, tc.want)
		}
	}
}

func TestStatusbarHoverSquareAndAlignment(t *testing.T) {
	root, _ := gitWorkspace(t)
	a, tt := testApp(t, root)
	tt.SetDark(true)
	until(t, tt, func() bool { return a.git.Peek() != nil && tt.HasExactText("readme.md") })
	click(t, tt, "readme.md")
	until(t, tt, func() bool { return a.current() != nil && tt.HasExactText("行 1，列 1") })

	// Right-side status bar actions should align flush with equal height.
	locRect, ok := tt.Find(loc.GoToLine())
	if !ok {
		t.Fatal("missing cursor location status button")
	}
	indentRect, ok := tt.Find(loc.StatusIndent())
	if !ok {
		t.Fatal("missing indent status button")
	}
	if locRect.H != indentRect.H || locRect.Y != indentRect.Y {
		t.Fatalf("status buttons misaligned: location=%v indent=%v", locRect, indentRect)
	}
	if diff := indentRect.X - (locRect.X + locRect.W); diff < -1 || diff > 1 {
		t.Fatalf("unexpected gap between location (%v) and indent (%v): %.1f", locRect, indentRect, diff)
	}

	// Hovering status bar items should fill square corners (no rounded radius).
	for _, target := range []string{loc.SwitchGitBranch(), loc.GoToLine(), loc.StatusIndent(), loc.StatusEncoding(), loc.StatusEnding(), loc.StatusLanguage()} {
		rect, ok := tt.Find(target)
		if !ok {
			t.Fatalf("missing status button %q", target)
		}
		if err := tt.Hover(target); err != nil {
			t.Fatalf("hover %q: %v", target, err)
		}
		img := tt.Image()
		// Dark hover background is #37373d (55,55,61); panelBG is #181818 (24,24,24).
		left := int(math.Ceil(float64(rect.X)))
		right := int(math.Floor(float64(rect.X+rect.W))) - 1
		top := int(math.Ceil(float64(rect.Y)))
		bottom := int(math.Floor(float64(rect.Y+rect.H))) - 1
		for _, pt := range [][2]int{{left, top}, {right, top}, {left, bottom}, {right, bottom}} {
			c := img.RGBAAt(pt[0], pt[1])
			if c.R < 40 || c.G < 40 || c.B < 45 {
				t.Fatalf("%q corner (%d,%d) in %v looks rounded/unfilled: rgba=%v", target, pt[0], pt[1], rect, c)
			}
		}
	}
}
