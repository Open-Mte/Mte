package app

import (
	"maps"
	"testing"

	"github.com/egoist/mygo/ui"

	"mte/internal/languages"
	"mte/internal/settings"
)

func TestExcludeSettingsList(t *testing.T) {
	root := t.TempDir()
	store := settings.Store{Dir: t.TempDir()}
	a, tt, _ := preferenceApp(t, root, store)
	click(t, tt, "管理")
	click(t, tt, "应用设置")
	tt.Type("files.exclude")
	for _, pattern := range defaultFileExclusions {
		if !tt.HasExactText(pattern) {
			t.Fatal(pattern, tt.Texts())
		}
	}
	click(t, tt, "添加模式")
	if !tt.Focused("忽略模式") {
		t.Fatal(tt.Texts())
	}
	tt.Type("[")
	tt.Key(0, ui.KeyEnter)
	if !tt.HasExactText("请输入有效的 glob 模式。") {
		t.Fatal(tt.Texts())
	}
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("**/node_modules")
	tt.Key(0, ui.KeyEnter)
	if !tt.HasExactText("此模式已存在。") {
		t.Fatal(tt.Texts())
	}
	tt.Key(0, ui.KeyEscape)
	if !a.prefs.open.Peek() || tt.HasExactText("忽略模式") {
		t.Fatal("escape should cancel only the input", tt.Texts())
	}

	click(t, tt, "添加模式")
	tt.Type("**/cache")
	tt.Key(0, ui.KeyEnter)
	if !tt.HasExactText("**/cache") {
		t.Fatal(tt.Texts())
	}
	click(t, tt, "编辑模式 **/cache")
	tt.Type("**/tmp")
	click(t, tt, "确定")
	if tt.HasExactText("**/cache") || !tt.HasExactText("**/tmp") {
		t.Fatal(tt.Texts())
	}
	click(t, tt, "移除模式 **/node_modules")
	if tt.HasExactText("**/node_modules") {
		t.Fatal(tt.Texts())
	}
	a.prefs.wait()
	got, err := store.Load("")
	if err != nil {
		t.Fatal(err)
	}
	rules, err := settings.ParseExclusions(got[filesExclude])
	if err != nil || !maps.Equal(rules, map[string]bool{"**/tmp": true, "**/node_modules": false}) {
		t.Fatal(got, err)
	}
	p := newPreferences(store, root, languages.Default(), nil)
	if !p.exclusions.Peek().Hidden("dir/tmp", true) || p.searchExclusions.Peek().Hidden("node_modules/lib.js", false) {
		t.Fatal("restart lost exclusions")
	}
	click(t, tt, "重置忽略目录")
	if !tt.HasExactText("**/node_modules") || tt.HasExactText("**/tmp") {
		t.Fatal(tt.Texts())
	}
	a.prefs.wait()
	reloaded, err := store.Load("")
	if err != nil || reloaded[filesExclude] != "" {
		t.Fatal(reloaded, err)
	}
	if len(tt.Untracked()) != 0 || len(tt.StaticEffects()) != 0 {
		t.Fatal(tt.Untracked(), tt.StaticEffects())
	}
}

func TestExcludeWorkspaceOverrides(t *testing.T) {
	root, other := t.TempDir(), t.TempDir()
	store := settings.Store{Dir: t.TempDir()}
	if err := store.Save("", settings.Values{filesExclude: `{"**/tmp":true,"**/log":true}`}); err != nil {
		t.Fatal(err)
	}
	a, tt, _ := preferenceApp(t, root, store)
	tt.SetLocale("en")
	defer tt.SetLocale("")
	click(t, tt, "Manage")
	click(t, tt, "Application Settings")
	click(t, tt, "Workspace")
	click(t, tt, "Files")
	click(t, tt, "Explorer")
	click(t, tt, "Remove Pattern **/tmp")
	click(t, tt, "Add Pattern")
	tt.Type("!node_modules/@types")
	tt.Key(0, ui.KeyEnter)
	a.prefs.wait()
	p := newPreferences(store, root, languages.Default(), nil)
	for _, rules := range []*preferenceState{a.prefs, p} {
		x := rules.exclusions.Peek()
		if x.Hidden("tmp", true) || !x.Hidden("log", true) || x.Hidden("node_modules/@types/index.ts", false) || !x.Hidden("node_modules/other", true) {
			t.Fatal("wrong effective exclusions")
		}
	}
	click(t, tt, "User")
	click(t, tt, "Add Pattern")
	tt.Type("**/reports")
	tt.Key(0, ui.KeyEnter)
	if !a.prefs.exclusions.Peek().Hidden("reports", true) || a.prefs.exclusions.Peek().Hidden("tmp", true) {
		t.Fatal("workspace mask blocked unrelated user rule")
	}
	click(t, tt, "Close Settings")
	tt.DropFiles(ui.Point{X: 500, Y: 300}, other)
	if !a.prefs.exclusions.Peek().Hidden("tmp", true) || !a.prefs.searchExclusions.Peek().Hidden("node_modules/@types/index.ts", false) {
		t.Fatal("workspace rules leaked")
	}
	tt.DropFiles(ui.Point{X: 500, Y: 300}, root)
	click(t, tt, "Manage")
	click(t, tt, "Application Settings")
	click(t, tt, "Workspace")
	click(t, tt, "Files")
	click(t, tt, "Explorer")
	click(t, tt, "Reset Exclude Files and Folders")
	if !tt.HasExactText("**/tmp") || tt.HasExactText("!node_modules/@types") {
		t.Fatal(tt.Texts())
	}
}
