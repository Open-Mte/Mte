package app

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"

	"mte/internal/settings"
)

func TestSettingsDialog(t *testing.T) {
	root := t.TempDir()
	store := settings.Store{Dir: t.TempDir()}
	write(t, root, "sample.go", "package main\n")
	a, tt, _ := preferenceApp(t, root, store)
	d := openPreferenceFile(t, a, tt, "sample.go")
	click(t, tt, "管理")
	click(t, tt, "设置")
	if !a.prefs.open.Peek() || !tt.Focused("搜索设置") {
		t.Fatal("settings did not take focus")
	}
	tt.Type("word wrap")
	if !tt.HasExactText("自动换行") || tt.HasExactText("字体大小") || tt.HasExactText("Word Wrap") {
		t.Fatal(tt.Texts())
	}
	click(t, tt, "自动换行")
	if !d.edit.SoftWrap || a.pref(wordWrap) != "true" {
		t.Fatal("checkbox not applied", tt.Texts())
	}
	click(t, tt, "工作区")
	click(t, tt, "自动换行")
	if d.edit.SoftWrap || a.pref(wordWrap) != "false" {
		t.Fatal("workspace setting not applied")
	}
	click(t, tt, "重置自动换行")
	if !d.edit.SoftWrap || a.pref(wordWrap) != "true" {
		t.Fatal("reset failed")
	}
	click(t, tt, "清空搜索")
	click(t, tt, "搜索设置")
	tt.Type("editor.tabSize")
	click(t, tt, "制表符宽度")
	tt.Key(0, ui.KeyEscape)
	if !a.prefs.open.Peek() || tt.HasExactText("6") {
		t.Fatal("escape should dismiss only the dropdown")
	}
	click(t, tt, "制表符宽度")
	click(t, tt, "6")
	if d.edit.TabSize != 6 || d.modified() {
		t.Fatalf("tab size %d modified %v", d.edit.TabSize, d.modified())
	}
	click(t, tt, "仅显示已修改的设置")
	click(t, tt, "清空搜索")
	if !tt.HasExactText("制表符宽度") || tt.HasExactText("字体大小") {
		t.Fatal(tt.Texts())
	}
	click(t, tt, "关闭设置")
	until(t, tt, func() bool { return a.prefs.saveNote.Peek() == "已自动保存" })
	tt.Key(ui.Cmd, ui.KeyComma)
	if !a.prefs.open.Peek() {
		t.Fatal("settings shortcut")
	}
	tt.Resize(740, 430)
	click(t, tt, "文件")
	click(t, tt, "最大化设置")
	click(t, tt, "还原设置")
	if err := tt.Hover("关闭设置"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(time.Second)
	tt.Key(0, ui.KeyEscape)
	if a.prefs.open.Peek() {
		t.Fatal("settings not dismissed")
	}
	restarted := newConfiguredApp(root, store)
	if restarted.pref(tabSize) != "6" || restarted.pref(wordWrap) != "true" {
		t.Fatal("settings did not survive restart")
	}
	if issues := tt.Untracked(); len(issues) > 0 {
		t.Fatal(issues)
	}
	if issues := tt.StaticEffects(); len(issues) > 0 {
		t.Fatal(issues)
	}
}

func TestSettingsTwoLevelNavigation(t *testing.T) {
	// Every preference must map to a valid second-level subcategory.
	for _, def := range preferences {
		parent, child := findSettingSection(def.section)
		if parent == nil || child == nil {
			t.Fatalf("preference %q has invalid section %q", def.key, def.section)
		}
	}

	root := t.TempDir()
	store := settings.Store{Dir: t.TempDir()}
	_, tt, _ := preferenceApp(t, root, store)
	click(t, tt, "管理")
	click(t, tt, "设置")

	// Starts collapsed at top level on Common Settings.
	if !tt.HasExactText("常用设置") || !tt.HasExactText("文本编辑器") || !tt.HasExactText("功能") || !tt.HasExactText("应用程序") {
		t.Fatalf("top-level sections missing: %q", tt.Texts())
	}
	if tt.HasExactText("代码缩略图") || tt.HasExactText("合并冲突") {
		t.Fatalf("subcategories should start collapsed: %q", tt.Texts())
	}

	// Expanding via chevron reveals subcategories without leaving Common Settings.
	click(t, tt, "展开 功能")
	if !tt.HasExactText("Git") || !tt.HasExactText("合并冲突") || !tt.HasExactText("语言服务") || !tt.HasExactText("界面语言") {
		t.Fatalf("expanding chevron should keep Common Settings visible: %q", tt.Texts())
	}
	click(t, tt, "折叠 功能")
	if tt.HasExactText("合并冲突") || tt.HasExactText("语言服务") {
		t.Fatalf("collapsing chevron did not hide subcategories: %q", tt.Texts())
	}

	// Selecting a parent expands its subcategories and shows all child groups.
	click(t, tt, "功能")
	if !tt.HasExactText("Git") || !tt.HasExactText("合并冲突") || !tt.HasExactText("语言服务") || !tt.HasExactText("搜索历史") || !tt.HasExactText("默认终端配置文件") {
		t.Fatalf("selecting parent did not expand and show subcategories: %q", tt.Texts())
	}

	// Selecting a subcategory narrows the right pane to that subcategory.
	click(t, tt, "Git")
	if !tt.HasExactText("Git 自动提取") || tt.HasExactText("搜索历史") || tt.HasExactText("默认终端配置文件") {
		t.Fatalf("selecting Git subcategory did not filter settings: %q", tt.Texts())
	}

	// Searching by subcategory name matches in both Chinese and English with breadcrumbs.
	click(t, tt, "搜索设置")
	tt.Type("minimap")
	if !tt.HasExactText("显示代码缩略图") || !tt.HasExactText("文本编辑器 › 代码缩略图:") {
		t.Fatalf("subcategory search failed: %q", tt.Texts())
	}
	click(t, tt, "清空搜索")
	click(t, tt, "搜索设置")
	tt.Type("lsp.enabled")
	if !tt.HasExactText("启用语言服务器 (LSP)") || !tt.HasExactText("功能 › 语言服务:") {
		t.Fatalf("language server breadcrumb failed: %q", tt.Texts())
	}
	click(t, tt, "清空搜索")

	// User-only categories hide in workspace scope and fall back cleanly to Common Settings.
	click(t, tt, "应用程序")
	click(t, tt, "更新")
	if !tt.HasExactText("自动检查更新") {
		t.Fatalf("update settings missing: %q", tt.Texts())
	}
	click(t, tt, "工作区")
	if tt.HasExactText("应用程序") || tt.HasExactText("自动检查更新") || !tt.HasExactText("字体大小") {
		t.Fatalf("workspace scope did not hide user-only category or fall back: %q", tt.Texts())
	}

	if issues := tt.Untracked(); len(issues) > 0 {
		t.Fatal(issues)
	}
	if issues := tt.StaticEffects(); len(issues) > 0 {
		t.Fatal(issues)
	}
}

func TestSettingsStickyHeaders(t *testing.T) {
	root := t.TempDir()
	store := settings.Store{Dir: t.TempDir()}
	_, tt, _ := preferenceApp(t, root, store)
	click(t, tt, "管理")
	click(t, tt, "设置")

	// Leaf section (Common Settings) keeps its heading pinned at the top while scrolling.
	commonBefore, ok := tt.AccessByRole(ui.RoleHeading, "常用设置")
	if !ok {
		t.Fatal("common settings heading missing")
	}
	tt.Scroll(ui.Point{X: 600, Y: 360}, 0, 240)
	commonAfter, ok := tt.AccessByRole(ui.RoleHeading, "常用设置")
	if !ok || commonAfter.Bounds.Y != commonBefore.Bounds.Y {
		t.Fatalf("common heading did not stick: before=%v after=%v", commonBefore.Bounds, commonAfter.Bounds)
	}

	// Parent section (Text Editor) keeps H1 pinned at top and pins each subcategory H2 beneath it.
	click(t, tt, "文本编辑器")
	h1Before, ok := tt.AccessByRole(ui.RoleHeading, "文本编辑器")
	if !ok {
		t.Fatal("editor H1 heading missing")
	}
	sub1Before, ok := tt.AccessByRole(ui.RoleHeading, "显示与排版")
	if !ok {
		t.Fatal("first subcategory heading missing")
	}
	sub2Before, ok := tt.AccessByRole(ui.RoleHeading, "缩进与格式")
	if !ok {
		t.Fatal("second subcategory heading missing")
	}
	if sub2Before.Bounds.Y <= sub1Before.Bounds.Y {
		t.Fatalf("expected second subcategory below first: %v vs %v", sub2Before.Bounds, sub1Before.Bounds)
	}

	// Scroll down into the second subcategory: H1 stays pinned, and H2 snaps into the exact slot of sub1.
	tt.Scroll(ui.Point{X: 600, Y: 360}, 0, 480)
	h1After, ok := tt.AccessByRole(ui.RoleHeading, "文本编辑器")
	if !ok || h1After.Bounds.Y != h1Before.Bounds.Y {
		t.Fatalf("parent H1 heading did not stick: before=%v after=%v", h1Before.Bounds, h1After.Bounds)
	}
	sub2After, ok := tt.AccessByRole(ui.RoleHeading, "缩进与格式")
	if !ok || sub2After.Bounds.Y != sub1Before.Bounds.Y {
		t.Fatalf("second subcategory heading did not stick below H1: got Y=%v want Y=%v", sub2After.Bounds.Y, sub1Before.Bounds.Y)
	}

	if issues := tt.Untracked(); len(issues) > 0 {
		t.Fatal(issues)
	}
	if issues := tt.StaticEffects(); len(issues) > 0 {
		t.Fatal(issues)
	}
}

func TestOpenSettingsJSONAndLiveReload(t *testing.T) {
	root := t.TempDir()
	store := settings.Store{Dir: t.TempDir()}
	write(t, root, "sample.go", "package main\n")
	a, tt, _ := preferenceApp(t, root, store)
	sample := openPreferenceFile(t, a, tt, "sample.go")

	// Open Settings in User scope and click the Open Settings (JSON) button.
	tt.Key(ui.Cmd, ui.KeyComma)
	if !a.prefs.open.Peek() {
		t.Fatal("settings dialog did not open")
	}
	if tt.HasExactText("已自动保存") {
		t.Fatal("settings header should not display redundant auto-saved text")
	}
	click(t, tt, "打开设置 (JSON)")
	until(t, tt, func() bool {
		return !a.prefs.open.Peek() && a.current() != nil && a.current().path == store.Path("")
	})
	userDoc := a.current()
	if userDoc.edit == nil {
		t.Fatal("user settings.json did not open in text editor")
	}

	// Edit fontSize in user settings.json and save: live reload applies immediately.
	userDoc.buffer.Edit(editor.Edit{End: userDoc.buffer.Len(), Text: "{\"editor.fontSize\": \"18\"}\n"})
	tt.Frame()
	tt.Key(ui.Cmd, ui.KeyS)
	until(t, tt, func() bool { return !userDoc.modified() && a.pref(fontSize) == "18" })
	if sample.edit.Font.Size != 18 {
		t.Fatalf("expected live font size 18 on open editor, got %v", sample.edit.Font.Size)
	}

	// Saving invalid JSON shows error toast and preserves existing active setting.
	userDoc.buffer.Edit(editor.Edit{End: userDoc.buffer.Len(), Text: "{invalid"})
	tt.Frame()
	tt.Key(ui.Cmd, ui.KeyS)
	until(t, tt, func() bool { return !userDoc.modified() })
	if a.pref(fontSize) != "18" {
		t.Fatalf("invalid JSON should keep prior fontSize 18, got %q", a.pref(fontSize))
	}

	// Switch Settings to Workspace scope and click Open Settings (JSON) to open workspace config.
	tt.Key(ui.Cmd, ui.KeyComma)
	click(t, tt, "工作区")
	click(t, tt, "打开设置 (JSON)")
	until(t, tt, func() bool {
		return !a.prefs.open.Peek() && a.current() != nil && a.current().path == store.Path(root)
	})
	wsDoc := a.current()
	wsDoc.buffer.Edit(editor.Edit{End: wsDoc.buffer.Len(), Text: "{\"editor.tabSize\": \"6\"}\n"})
	tt.Frame()
	tt.Key(ui.Cmd, ui.KeyS)
	until(t, tt, func() bool { return !wsDoc.modified() && a.pref(tabSize) == "6" })
	if sample.edit.TabSize != 6 {
		t.Fatalf("expected workspace tabSize 6 applied live, got %d", sample.edit.TabSize)
	}

	if issues := tt.Untracked(); len(issues) > 0 {
		t.Fatal(issues)
	}
	if issues := tt.StaticEffects(); len(issues) > 0 {
		t.Fatal(issues)
	}
}
