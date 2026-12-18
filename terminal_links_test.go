package main

import (
	"net/url"
	"path/filepath"
	"runtime"
	"testing"

	"mte/internal/settings"
)

func TestTerminalFileLink(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "src")
	path := filepath.Join(dir, "my 文件.go")
	u := url.URL{Scheme: "file", Path: filepath.ToSlash(path)}
	if runtime.GOOS == "windows" {
		u.Path = "/" + u.Path // file:///D:/...
	}
	t.Setenv("HOME", root)
	t.Setenv("USERPROFILE", root)
	for _, tc := range []struct {
		dir, link, path string
		line, col       int
	}{
		{dir, "main.go:42:7", filepath.Join(dir, "main.go"), 42, 7},
		{dir, "./my 文件.go:2", path, 2, 0},
		{dir, "../README.md", filepath.Join(root, "README.md"), 0, 0},
		{dir, path + ":1:2", path, 1, 2},
		{dir, "~/src/my 文件.go", path, 0, 0},
		{"", "src/my 文件.go", path, 0, 0},
		{dir, u.String() + ":9:4", path, 9, 4},
		{dir, "file://remote/other.txt", "", 0, 0},
		{dir, "https://example.org/x.go:42", "", 0, 0},
		{dir, "mailto:user@example.org", "", 0, 0},
		{dir, "", "", 0, 0},
	} {
		got, line, col := terminalFileLink(tc.dir, tc.link)
		if got != tc.path || line != tc.line || col != tc.col {
			t.Errorf("%q = %q:%d:%d, want %q:%d:%d", tc.link, got, line, col, tc.path, tc.line, tc.col)
		}
	}
}

func TestTerminalLinkUsesLiveBuffer(t *testing.T) {
	root := t.TempDir()
	write(t, root, "note.txt", "begin")
	a, tt, c := preferenceApp(t, root, settings.Store{})
	d := openPreferenceFile(t, a, tt, "note.txt")
	tt.Type("first\n中文🌱\n")
	dir := filepath.Join(root, "nested")
	c.Post(func() {
		a.changePreference(workspaceScope, terminalLinksEnabled, "false")
		if a.openTerminalLink(dir, "../note.txt:2:3") {
			t.Error("disabled link still opened")
		}
		a.changePreference(workspaceScope, terminalLinksEnabled, "")
		if !a.openTerminalLink(dir, "../note.txt:2:3") {
			t.Error("enabled link was ignored")
		}
	})
	tt.Frame()
	if pos := d.edit.CursorPos(); pos.Line != 1 || pos.Col != len("中文") ||
		a.current() != d || len(a.tabs.Peek()) != 1 || !d.modified() {
		t.Fatalf("target in modified file = %v, text = %q", pos, d.edit.Buffer.String())
	}
}
