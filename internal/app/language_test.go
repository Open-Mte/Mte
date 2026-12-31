package app

import (
	"testing"

	"github.com/egoist/mygo/ui"

	"mte/internal/settings"
)

func TestDisplayLanguage(t *testing.T) {
	root := t.TempDir()
	store := settings.Store{Dir: t.TempDir()}
	write(t, root, "sample.go", "package main")
	a, tt, _ := preferenceApp(t, root, store)
	// Use the tester's locale so this test never writes macOS app defaults.
	a.setLocale = tt.SetLocale
	defer tt.SetLocale("")
	d := openPreferenceFile(t, a, tt, "sample.go")
	tt.Type("// draft")
	a.scm.draft.Set("work in progress")

	checkDialog := func(file, folder, button string) {
		t.Helper()
		for dir, title := range map[bool]string{false: file, true: folder} {
			opts := a.openDialogOptions(dir)
			if opts.Title != title || opts.ButtonLabel != button || opts.Directory != dir || opts.DefaultPath != a.root.Peek() {
				t.Fatalf("unexpected file dialog options: %+v", opts)
			}
		}
	}
	checkDialog("打开文件", "打开文件夹", "打开")
	click(t, tt, "管理")
	click(t, tt, "设置")
	click(t, tt, "工作台")
	click(t, tt, "界面语言")
	click(t, tt, "English")
	until(t, tt, func() bool { return a.prefs.saveNote.Peek() == "Saved automatically" && tt.HasExactText("Workbench") })
	if !tt.HasExactText("Workbench") || !tt.HasExactText("Enable Preview") || tt.HasExactText("界面语言") {
		t.Fatal(tt.Texts())
	}
	checkDialog("Open File", "Open Folder", "Open")
	menus := a.menu("darwin").Items()
	if menus[1].Label != "File" || menus[1].Submenu[0].Label != "Open File…" || menus[3].Label != "View" {
		t.Fatal("menu did not follow the display language")
	}
	if got := newConfiguredApp(root, store).pref(displayLanguage); got != "en" {
		t.Fatalf("saved language = %q", got)
	}
	click(t, tt, "Workspace")
	if tt.HasExactText("Display Language") {
		t.Fatal("the workspace can override the display language")
	}
	click(t, tt, "Close Settings")
	if a.current() != d || !d.modified() || a.scm.draft.Peek() != "work in progress" || !tt.HasExactText("Explorer") {
		t.Fatal("locale change lost editor or Git state", tt.Texts())
	}
	tt.Key(ui.Cmd|ui.Shift, ui.KeyP)
	if !tt.HasExactText("Open Settings") {
		t.Fatal(tt.Texts())
	}
	tt.Key(0, ui.KeyEscape)
	click(t, tt, "Manage")
	click(t, tt, "Settings")
	tt.Type("display language")
	click(t, tt, "Display Language")
	click(t, tt, "简体中文")
	if a.pref(displayLanguage) != "zh-Hans" || !tt.HasExactText("搜索结果") || tt.HasExactText("字体大小") {
		t.Fatal("language or search not preserved", tt.Texts())
	}
	click(t, tt, "重置界面语言")
	a.prefs.wait()
	if got := newConfiguredApp(root, store).pref(displayLanguage); got != "system" {
		t.Fatalf("reset language = %q", got)
	}
	if len(tt.Untracked()) != 0 || len(tt.StaticEffects()) != 0 {
		t.Fatal(tt.Untracked(), tt.StaticEffects())
	}
}

func TestDisplayLanguageIsUserPreference(t *testing.T) {
	store := settings.Store{Dir: t.TempDir()}
	root := t.TempDir()
	if err := store.Save(root, settings.Values{displayLanguage: "en"}); err != nil {
		t.Fatal(err)
	}
	for value, want := range map[string]string{"invalid": "system", "zh-Hans": "zh-Hans", "en": "en", "system": "system"} {
		if err := store.Save("", settings.Values{displayLanguage: value}); err != nil {
			t.Fatal(err)
		}
		if got := newConfiguredApp(root, store).pref(displayLanguage); got != want {
			t.Fatalf("user language %q resolved to %q, want %q", value, got, want)
		}
	}
}
