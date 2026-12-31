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
	click(t, tt, "设置")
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
	tt.Type("**/.DS_Store")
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
	click(t, tt, "移除模式 **/.DS_Store")
	if tt.HasExactText("**/.DS_Store") {
		t.Fatal(tt.Texts())
	}
	a.prefs.wait()
	got, err := store.Load("")
	if err != nil {
		t.Fatal(err)
	}
	rules, err := settings.ParseExclusions(got[filesExclude])
	if err != nil || !maps.Equal(rules, map[string]bool{"**/tmp": true, "**/.DS_Store": false}) {
		t.Fatal(got, err)
	}
	p := newPreferences(store, root, languages.Default(), nil)
	if !p.exclusions.Peek().Hidden("dir/tmp", true) || p.searchExclusions.Peek().Hidden("dir/.DS_Store", false) {
		t.Fatal("restart lost exclusions")
	}
	click(t, tt, "重置忽略目录")
	if !tt.HasExactText("**/.DS_Store") || tt.HasExactText("**/tmp") {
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
	click(t, tt, "Settings")
	click(t, tt, "Workspace")
	click(t, tt, "Files")
	click(t, tt, "Explorer")
	click(t, tt, "Remove Pattern **/tmp")
	click(t, tt, "Add Pattern")
	tt.Type("!.svn/keep")
	tt.Key(0, ui.KeyEnter)
	a.prefs.wait()
	p := newPreferences(store, root, languages.Default(), nil)
	for _, rules := range []*preferenceState{a.prefs, p} {
		x := rules.exclusions.Peek()
		if x.Hidden("tmp", true) || !x.Hidden("log", true) || x.Hidden(".svn/keep/a.txt", false) || !x.Hidden(".svn/other", true) {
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
	if !a.prefs.exclusions.Peek().Hidden("tmp", true) || !a.prefs.searchExclusions.Peek().Hidden(".svn/keep/a.txt", false) {
		t.Fatal("workspace rules leaked")
	}
	tt.DropFiles(ui.Point{X: 500, Y: 300}, root)
	click(t, tt, "Manage")
	click(t, tt, "Settings")
	click(t, tt, "Workspace")
	click(t, tt, "Files")
	click(t, tt, "Explorer")
	click(t, tt, "Reset Exclude Files and Folders")
	if !tt.HasExactText("**/tmp") || tt.HasExactText("!.svn/keep") {
		t.Fatal(tt.Texts())
	}
}

func TestSearchSettingsPanel(t *testing.T) {
	root := t.TempDir()
	store := settings.Store{Dir: t.TempDir()}
	a, tt, _ := preferenceApp(t, root, store)
	tt.Resize(1050, 960)
	click(t, tt, "管理")
	click(t, tt, "设置")
	click(t, tt, "最大化设置")
	click(t, tt, "功能")
	click(t, tt, "搜索")

	// search.exclude owns **/node_modules and other built-in search defaults
	// (aligned with VS Code: node_modules stays visible in Explorer).
	for _, pattern := range []string{"**/node_modules", "**/bower_components", "**/vendor/", "**/.mygo/"} {
		if !tt.HasExactText(pattern) {
			t.Fatalf("missing default search exclusion %q: %v", pattern, tt.Texts())
		}
	}
	if a.prefs.exclusions.Peek().Hidden("node_modules", true) || !a.prefs.searchExclusions.Peek().Hidden("node_modules/pkg/index.js", false) {
		t.Fatal("node_modules should be visible in Explorer and excluded in Search by default")
	}

	// Adding a pattern to search.exclude hides it from search without hiding it from Explorer.
	click(t, tt, "添加模式")
	tt.Type("**/*.min.js")
	tt.Key(0, ui.KeyEnter)
	if !tt.HasExactText("**/*.min.js") {
		t.Fatal(tt.Texts())
	}
	click(t, tt, "移除模式 **/vendor/")
	if tt.HasExactText("**/vendor/") {
		t.Fatal(tt.Texts())
	}
	if !a.prefs.searchExclusions.Peek().Hidden("assets/app.min.js", false) ||
		a.prefs.exclusions.Peek().Hidden("assets/app.min.js", false) ||
		a.prefs.searchExclusions.Peek().Hidden("vendor/lib.go", false) {
		t.Fatal("search.exclude did not update searchExclusions independently from Explorer exclusions")
	}

	// Toggle search.useIgnoreFiles, search.useGlobalIgnoreFiles, search.smartCase and adjust search.maxResults.
	click(t, tt, "搜索设置")
	tt.Type("search.useIgnoreFiles")
	tt.Frame()
	if box, ok := tt.AccessByRole(ui.RoleCheckBox, "使用忽略文件"); !ok {
		t.Fatalf("missing search.useIgnoreFiles checkbox: %v", tt.Texts())
	} else {
		tt.ClickAt(box.Bounds.Center())
	}
	if a.pref(searchUseIgnoreFiles) != "false" {
		t.Fatalf("expected search.useIgnoreFiles=false, got %q", a.pref(searchUseIgnoreFiles))
	}
	click(t, tt, "清空搜索")
	tt.Type("search.useGlobalIgnoreFiles")
	tt.Frame()
	if box, ok := tt.AccessByRole(ui.RoleCheckBox, "使用全局忽略文件"); !ok {
		t.Fatalf("missing search.useGlobalIgnoreFiles checkbox: %v", tt.Texts())
	} else {
		tt.ClickAt(box.Bounds.Center())
	}
	if a.pref(searchUseGlobalIgnoreFiles) != "false" {
		t.Fatalf("expected search.useGlobalIgnoreFiles=false, got %q", a.pref(searchUseGlobalIgnoreFiles))
	}
	click(t, tt, "清空搜索")
	tt.Type("search.smartCase")
	tt.Frame()
	if box, ok := tt.AccessByRole(ui.RoleCheckBox, "智能大小写"); !ok {
		t.Fatalf("missing search.smartCase checkbox: %v", tt.Texts())
	} else {
		tt.ClickAt(box.Bounds.Center())
	}
	if a.pref(searchSmartCase) != "true" {
		t.Fatalf("expected search.smartCase=true, got %q", a.pref(searchSmartCase))
	}
	click(t, tt, "清空搜索")
	tt.Type("search.maxResults")
	tt.Frame()
	field, ok := tt.AccessByRole(ui.RoleTextField, "最大结果数")
	if !ok {
		t.Fatalf("missing search.maxResults input: %v", tt.Texts())
	}
	tt.ClickAt(field.Bounds.Center())
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("500")
	tt.Frame()
	if a.pref(searchMaxResults) != "500" {
		t.Fatalf("expected search.maxResults=500, got %q", a.pref(searchMaxResults))
	}

	a.prefs.wait()
	got, err := store.Load("")
	if err != nil {
		t.Fatal(err)
	}
	rules, err := settings.ParseExclusions(got[searchExclude])
	if err != nil || !maps.Equal(rules, map[string]bool{"**/*.min.js": true, "**/vendor/": false}) {
		t.Fatalf("persisted search.exclude mismatch: %#v %v", got, err)
	}
	if got[searchUseIgnoreFiles] != "false" || got[searchUseGlobalIgnoreFiles] != "false" || got[searchSmartCase] != "true" || got[searchMaxResults] != "500" {
		t.Fatalf("persisted search settings mismatch: %#v", got)
	}
	if len(tt.Untracked()) != 0 || len(tt.StaticEffects()) != 0 {
		t.Fatal(tt.Untracked(), tt.StaticEffects())
	}
}
