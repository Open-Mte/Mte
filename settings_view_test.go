package main

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"mte/internal/settings"
)

func TestSettingsDialog(t *testing.T) {
	root := t.TempDir()
	store := settings.Store{Dir: t.TempDir()}
	write(t, root, "sample.go", "package main\n")
	a, tt, _ := preferenceApp(t, root, store)
	d := openPreferenceFile(t, a, tt, "sample.go")
	click(t, tt, "管理")
	click(t, tt, "应用设置")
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
