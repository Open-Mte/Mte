package main

import (
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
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
