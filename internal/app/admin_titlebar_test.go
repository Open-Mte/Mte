package app

import (
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestTitlebarCommandPlaceholderAdminIndicator(t *testing.T) {
	root := t.TempDir()
	base := filepath.Base(root)

	cases := []struct {
		name    string
		root    string
		isAdmin bool
		locale  string
		want    string
	}{
		{name: "normal_empty_zh", root: "", isAdmin: false, locale: "zh-Hans", want: "MTE"},
		{name: "normal_workspace_zh", root: root, isAdmin: false, locale: "zh-Hans", want: base + "  —  MTE"},
		{name: "admin_empty_zh", root: "", isAdmin: true, locale: "zh-Hans", want: "MTE[管理员]"},
		{name: "admin_workspace_zh", root: root, isAdmin: true, locale: "zh-Hans", want: base + "  —  MTE[管理员]"},
		{name: "admin_empty_en", root: "", isAdmin: true, locale: "en", want: "MTE [Administrator]"},
		{name: "admin_workspace_en", root: root, isAdmin: true, locale: "en", want: base + "  —  MTE [Administrator]"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			a := newApp(tc.root)
			a.isAdmin = tc.isAdmin
			tt := ui.NewTester(a.view, 1180, 760)
			tt.SetLocale(tc.locale)
			t.Cleanup(func() {
				tt.SetLocale("")
				if u := tt.Untracked(); len(u) > 0 {
					t.Errorf("untracked reads: %v", u)
				}
				if u := tt.StaticEffects(); len(u) > 0 {
					t.Errorf("static effects: %v", u)
				}
				tt.Close()
			})
			if !tt.HasExactText(tc.want) {
				t.Fatalf("titlebar placeholder missing %q; texts=%q", tc.want, tt.Texts())
			}
		})
	}
}

// The system window title (taskbar, Alt+Tab) carries the same admin
// brand as the titlebar, for both the main and auxiliary windows.
func TestSystemWindowTitleAdminIndicator(t *testing.T) {
	root := t.TempDir()
	base := filepath.Base(root)
	a := newApp(root)
	a.isAdmin = true
	brand := a.titlebarBrand()
	if brand == "MTE" {
		t.Fatalf("admin brand not applied: %q", brand)
	}
	if title := windowTitle(root, brand); title != base+" — "+brand {
		t.Fatalf("main window title = %q, want workspace with admin brand", title)
	}
	if title := windowTitle("", brand); title != brand {
		t.Fatalf("empty workspace title = %q, want %q", title, brand)
	}
	if title := auxWindowTitle(root, nil, brand); title != base+" — "+brand {
		t.Fatalf("aux window title = %q, want workspace with admin brand", title)
	}
	// syncTitle feeds the system title from the same brand.
	m := new(windowManager)
	var got string
	m.updateTitle = func(_ *app, s string) { got = s }
	m.syncTitle(a)
	if got != base+" — "+brand {
		t.Fatalf("syncTitle set %q, want workspace with admin brand", got)
	}
	// syncTitles refreshes every open window's system title (e.g. on locale changes).
	m.windows = []*app{a}
	got = ""
	m.syncTitles()
	if got != base+" — "+brand {
		t.Fatalf("syncTitles set %q, want workspace with admin brand", got)
	}
}

func TestAuxWindowTitlebarCommandPlaceholderAdminIndicator(t *testing.T) {
	root := t.TempDir()
	write(t, root, "main.go", "package main\n")
	base := filepath.Base(root)

	t.Run("with_workspace", func(t *testing.T) {
		a := newApp(root)
		a.isAdmin = true
		h := attachAuxHarness(t, a)
		tt := ui.NewTester(a.view, 1180, 760)
		tt.SetLocale("zh-Hans")
		t.Cleanup(func() {
			tt.SetLocale("")
			tt.Close()
		})
		doc := openPreferenceFile(t, a, tt, "main.go")

		w := a.moveTabToNewWindow(doc)
		if w == nil {
			t.Fatal("expected auxiliary window")
		}
		auxTT := h.testers[w]
		auxTT.SetLocale("zh-Hans")
		auxTT.Frame()
		want := base + "  —  MTE[管理员]"
		if !auxTT.HasExactText(want) {
			t.Fatalf("aux window titlebar placeholder missing %q; texts=%q", want, auxTT.Texts())
		}
		if u := auxTT.Untracked(); len(u) > 0 {
			t.Errorf("aux untracked reads: %v", u)
		}
		if u := auxTT.StaticEffects(); len(u) > 0 {
			t.Errorf("aux static effects: %v", u)
		}
	})

	t.Run("without_workspace", func(t *testing.T) {
		a := newApp("")
		a.isAdmin = true
		h := attachAuxHarness(t, a)
		tt := ui.NewTester(a.view, 1180, 760)
		tt.SetLocale("zh-Hans")
		t.Cleanup(func() {
			tt.SetLocale("")
			tt.Close()
		})
		tt.Key(ui.Cmd, ui.KeyN)
		until(t, tt, func() bool { return a.current() != nil })
		doc := a.current()
		docTitle := doc.title()

		w := a.moveTabToNewWindow(doc)
		if w == nil {
			t.Fatal("expected auxiliary window")
		}
		auxTT := h.testers[w]
		auxTT.SetLocale("zh-Hans")
		auxTT.Frame()
		want := docTitle + "  —  MTE[管理员]"
		if !auxTT.HasExactText(want) {
			t.Fatalf("aux window titlebar placeholder missing %q; texts=%q", want, auxTT.Texts())
		}
		if u := auxTT.Untracked(); len(u) > 0 {
			t.Errorf("aux untracked reads: %v", u)
		}
		if u := auxTT.StaticEffects(); len(u) > 0 {
			t.Errorf("aux static effects: %v", u)
		}
	})
}
