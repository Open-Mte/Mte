package main

import (
	"path/filepath"
	"testing"

	"mte/internal/settings"
)

func TestOpenFileAtCharacterColumn(t *testing.T) {
	root := t.TempDir()
	write(t, root, "gbk.txt", "first\r\n\xd6\xd0\xce\xc4text")
	path := filepath.Join(root, "gbk.txt")
	a, tt, c := preferenceApp(t, root, settings.Store{})
	c.Post(func() { a.openFileAt(path, 2, 3) })
	until(t, tt, func() bool { return a.picker.Peek() != nil })
	click(t, tt, "GBK")
	until(t, tt, func() bool { return a.current() != nil })
	d := a.current()
	if pos := d.edit.CursorPos(); pos.Line != 1 || pos.Col != len("中文") {
		t.Fatalf("decoded position = %v", pos)
	}

	tt.Type("🌱")
	c.Post(func() { a.openFile(path, 2, len("中文")+1) })
	tt.Frame()
	if !tt.HasExactText("行 2，列 3") {
		t.Fatal("search no longer uses byte columns")
	}
	c.Post(func() { a.openFileAt(path, 2, 4) })
	tt.Frame()
	if len(a.tabs.Peek()) != 1 || a.current() != d || !d.modified() || d.edit.CursorPos().Col != len("中文🌱") {
		t.Fatal("quick open did not use the current, modified buffer")
	}
}
