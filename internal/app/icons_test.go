package app

import (
	"io/fs"
	"strings"
	"testing"
)

func TestEmbeddedUIIconsValidAndCached(t *testing.T) {
	entries, err := fs.ReadDir(uiIconsFS, "assets/icons")
	if err != nil {
		t.Fatalf("read embedded icons dir: %v", err)
	}
	if len(entries) == 0 {
		t.Fatal("expected embedded SVG icons")
	}
	for _, entry := range entries {
		name := entry.Name()
		if entry.IsDir() || !strings.HasSuffix(name, ".svg") {
			t.Fatalf("unexpected entry in assets/icons: %s", name)
		}
		id := uiIcon(strings.TrimSuffix(name, ".svg"))
		first := id.svg()
		if first == nil {
			t.Fatalf("icon %q parsed to nil", id)
		}
		if second := id.svg(); second != first {
			t.Fatalf("icon %q was not cached", id)
		}
	}
}
