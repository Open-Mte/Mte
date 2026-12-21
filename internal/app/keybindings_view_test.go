package app

import (
	"slices"
	"testing"

	"github.com/egoist/mygo/ui"

	"mte/internal/loc"
)

func TestKeybindingSearch(t *testing.T) {
	chord := hotkey{ui.KeyShortcut{Mods: ui.Super, Key: ui.KeyK}, ui.KeyShortcut{Mods: ui.Super, Key: ui.KeyS}}
	rows := []keyRow{
		{id: "settings", title: "快捷键设置", aliases: "keyboard shortcuts", binding: chord},
		{id: "other", title: "其他", modified: true, binding: keyOf(ui.Super, ui.KeyK)},
	}
	for _, tc := range []struct {
		query string
		want  []keyRow
	}{
		{"快捷键", rows[:1]}, {"key short", rows[:1]}, {"@command:settings", rows[:1]},
		{"cmd+k", rows}, {`"cmd+k"`, rows[1:]}, {`"cmd+k cmd+s"`, rows[:1]},
		{"@source:user", rows[1:]}, {"@source:default", rows[:1]},
	} {
		if got := filterKeybindings(rows, tc.query, false); !slices.Equal(got, tc.want) {
			t.Errorf("query %q matched %v, want %v", tc.query, got, tc.want)
		}
	}
}

func TestKeybindingPanelEdit(t *testing.T) {
	a, tt, d := openStatusFile(t, "draft.txt", "work in progress")
	tt.Type("!")
	a.openKeybindings()
	tt.Frame()
	if !tt.Focused(loc.KeySearchPlaceholder()) || !tt.HasExactText(loc.KeySource()) || !tt.HasExactText(loc.KeyWhen()) {
		t.Fatal(tt.Texts())
	}
	tt.Type("@command:editor.toggleSoftWrap")
	tt.Key(0, ui.KeyEnter)
	if !a.keys.recording.Peek() || !tt.HasExactText(loc.KeyPrompt()) {
		t.Fatal("Enter did not start recording", tt.Texts())
	}
	tt.Key(ui.Cmd, ui.KeyS)
	tt.Key(0, ui.KeyEnter)
	if !a.keys.recording.Peek() || !tt.HasExactText(loc.KeyConflict(loc.Save())) || !d.modified() {
		t.Fatal("a conflicting key should neither be assigned nor run", tt.Texts())
	}
	tt.Key(0, ui.KeyEscape)
	if a.keys.recording.Peek() || !a.keys.open.Peek() {
		t.Fatal("Escape closed more than the recorder")
	}
	pos, ok := tt.Find(loc.WordWrap())
	if !ok {
		t.Fatal(tt.Texts())
	}
	tt.ClickAt(pos.Center())
	tt.ClickCount(pos.Center(), 2)
	if !a.keys.recording.Peek() || !tt.HasExactText(loc.KeyPrompt()) {
		t.Fatalf("double click did not start recording at %v: %q", pos, tt.Texts())
	}
	tt.Key(ui.Cmd, ui.KeyK)
	if tt.HasExactText(loc.KeyWaiting()) {
		t.Fatal("first press ignored", tt.Texts())
	}
	tt.Key(ui.Cmd, ui.KeyF9)
	tt.Key(0, ui.KeyEnter)
	want := hotkey{ui.KeyShortcut{Mods: ui.Cmd, Key: ui.KeyK}, ui.KeyShortcut{Mods: ui.Cmd, Key: ui.KeyF9}}
	if a.keys.recording.Peek() || !slices.Equal(a.keys.peek("editor.toggleSoftWrap"), []hotkey{want}) || !tt.HasExactText(loc.User()) {
		t.Fatal("double click did not set a new chord", tt.Texts())
	}
	click(t, tt, loc.ClearSearch())
	click(t, tt, loc.KeyModified())
	if !tt.HasExactText(loc.WordWrap()) || tt.HasExactText(loc.KeyDefault()) {
		t.Fatal("modified filter", tt.Texts())
	}
	click(t, tt, loc.KeyReset())
	if !tt.HasExactText(loc.KeyEmpty()) || !slices.Equal(a.keys.peek("editor.toggleSoftWrap"), a.keys.defaults["editor.toggleSoftWrap"]) {
		t.Fatal("reset did not restore defaults", tt.Texts())
	}
	click(t, tt, loc.KeyClose())
	if a.keys.open.Peek() || !d.edit.Focused() || !d.modified() {
		t.Fatal("closing keyboard shortcuts lost editor state")
	}
}

func TestKeybindingPanelRecordSearchAndMenu(t *testing.T) {
	a, tt := testApp(t, t.TempDir())
	tt.Resize(740, 430)
	a.openKeybindings()
	tt.Frame()
	click(t, tt, loc.KeyRecord())
	tt.Key(ui.Cmd, ui.KeyF)
	if !a.keys.recording.Peek() || !tt.HasExactText(loc.CmdFind()) || tt.HasExactText(loc.WordWrap()) {
		t.Fatal("recorded search should match Find", tt.Texts())
	}
	tt.Key(0, ui.KeyEscape)
	if !a.keys.open.Peek() || a.keys.recording.Peek() {
		t.Fatal("Escape should leave recording mode")
	}
	click(t, tt, loc.ClearSearch())
	tt.Type("@command:editor.toggleSoftWrap")
	menu := func(label string) {
		t.Helper()
		if err := tt.RightClick(loc.WordWrap()); err != nil {
			t.Fatal(err, tt.Texts())
		}
		if err := tryChooseMenuItem(tt, label); err != nil {
			t.Fatal(err, openMenuLabels(tt))
		}
	}
	menu(loc.KeyRemove())
	if len(a.keys.peek("editor.toggleSoftWrap")) != 0 || !tt.HasExactText(loc.KeyReset()) {
		t.Fatal("removal should leave the command available", tt.Texts())
	}
	click(t, tt, loc.KeyEdit())
	tt.Key(ui.Cmd, ui.KeyF9)
	tt.Key(0, ui.KeyEnter)
	menu(loc.KeyAdd())
	tt.Key(ui.Cmd, ui.KeyF10)
	tt.Key(0, ui.KeyEnter)
	if !slices.Equal(a.keys.peek("editor.toggleSoftWrap"), []hotkey{keyOf(ui.Cmd, ui.KeyF9), keyOf(ui.Cmd, ui.KeyF10)}) {
		t.Fatal("a second binding should preserve the first", tt.Texts())
	}
	menu(loc.KeySame())
	if !tt.HasExactText(ui.ShortcutText(ui.Cmd, ui.KeyF9)) || tt.HasExactText(ui.ShortcutText(ui.Cmd, ui.KeyF10)) {
		t.Fatal("expected only the chosen binding", tt.Texts())
	}
	tt.Key(0, ui.KeyEscape)
	if a.keys.open.Peek() || a.keys.recording.Peek() {
		t.Fatal("closing should release key handling")
	}
}

func TestKeybindingPanelKeyboardAndConflicts(t *testing.T) {
	a, tt := testApp(t, t.TempDir())
	tt.Key(ui.Cmd, ui.KeyK)
	tt.Key(ui.Cmd, ui.KeyS)
	tt.Type("@command:workbench.save")
	tt.Key(0, ui.KeyDown)
	tt.Key(0, ui.KeyEnter)
	tt.Key(0, ui.KeyS)
	tt.Key(0, ui.KeyEnter)
	if !tt.HasExactText(loc.KeyInvalid()) || !a.keys.recording.Peek() {
		t.Fatal("single-letter workbench shortcuts must not take typed text", tt.Texts())
	}
	tt.Key(ui.Cmd, ui.KeyP)
	click(t, tt, loc.KeyConflict(loc.QuickFiles()))
	if a.keys.recording.Peek() || !tt.HasExactText(loc.QuickFiles()) || !tt.Focused(loc.KeySearchPlaceholder()) {
		t.Fatal("clicking a conflict should reveal its binding", tt.Texts())
	}
	tt.Key(0, ui.KeyDown)
	tt.Key(0, ui.KeyDelete)
	if len(a.keys.peek("workbench.quickOpen")) != 0 || !tt.HasExactText(loc.KeyEmpty()) {
		t.Fatal("Delete did not remove the selected binding", tt.Texts())
	}
}
