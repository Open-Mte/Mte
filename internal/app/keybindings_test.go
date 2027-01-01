package app

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"mte/internal/loc"
	"mte/internal/settings"
)

func TestManageKeybindings(t *testing.T) {
	a, tt := testApp(t, "")
	button, ok := tt.AccessByRole(ui.RoleMenuButton, loc.Manage())
	if !ok || button.Bounds.Center().X >= activityBarWidth || button.Bounds.Y < 600 {
		t.Fatalf("expected Manage at the foot of the activity bar: %+v", button)
	}
	if _, ok := tt.AccessByRole(ui.RoleButton, loc.Settings()); ok {
		t.Fatal("obsolete title bar settings button")
	}
	click(t, tt, loc.Manage())
	if !tt.HasExactText(loc.AppSettings()) || !tt.HasExactText(a.keys.text("workbench.keys")) {
		t.Fatal("management menu is missing application settings or the shortcut hint", tt.Texts())
	}
	if tt.HasExactText(loc.OpenAppDataDir()) {
		t.Fatal("management menu should hide Open App Data Directory without a backing store", tt.Texts())
	}
	click(t, tt, loc.KeyboardShortcuts())
	if !tt.Focused(loc.KeySearchPlaceholder()) {
		t.Fatal("menu did not open the keybindings editor", tt.Texts())
	}
	tt.Key(0, ui.KeyEscape)
	tt.Key(ui.Cmd, ui.KeyK)
	tt.Key(ui.Cmd, ui.KeyS)
	if !tt.Focused(loc.KeySearchPlaceholder()) {
		t.Fatal("welcome page missed the chord")
	}
	tt.Key(0, ui.KeyEscape)
	tt.Key(ui.Cmd|ui.Shift, ui.KeyP)
	tt.Type("keyboard shortcuts")
	tt.Key(0, ui.KeyEnter)
	until(t, tt, func() bool { return tt.Focused(loc.KeySearchPlaceholder()) })
}

func TestManageOpenAppDataDir(t *testing.T) {
	dataDir := filepath.Join(t.TempDir(), "app-data")
	store := settings.Store{Dir: dataDir}
	a, tt, _ := preferenceApp(t, "", store)
	var opened string
	a.files.openPath = func(path string) error {
		opened = path
		return nil
	}

	click(t, tt, loc.Manage())
	if !tt.HasExactText(loc.OpenAppDataDir()) {
		t.Fatalf("management menu missing %q: %q", loc.OpenAppDataDir(), tt.Texts())
	}
	click(t, tt, loc.OpenAppDataDir())
	if opened != dataDir {
		t.Fatalf("openPath called with %q, want %q", opened, dataDir)
	}
	info, err := os.Stat(dataDir)
	if err != nil || !info.IsDir() {
		t.Fatalf("expected app data directory %q to be created, err=%v", dataDir, err)
	}
}

func TestWorkbenchShortcutEditAndRestart(t *testing.T) {
	root := t.TempDir()
	store := settings.Store{Dir: t.TempDir()}
	write(t, root, "test.txt", "original")
	a, tt, _ := preferenceApp(t, root, store)
	doc := openPreferenceFile(t, a, tt, "test.txt")
	tt.Type("draft ")
	tt.Key(ui.Cmd, ui.KeyK)
	if a.menuAccelerator("workbench.save", false) != "" {
		t.Fatal("save accelerator still intercepts the chord")
	}
	tt.Key(ui.Cmd, ui.KeyS)
	if !tt.Focused(loc.KeySearchPlaceholder()) || !doc.modified() || doc.saving.Peek() {
		t.Fatal("opening keyboard shortcuts saved the document")
	}
	tt.Type("@command:workbench.save")
	tt.Key(0, ui.KeyEnter)
	tt.Key(ui.Cmd, ui.KeyF6)
	tt.Key(0, ui.KeyEnter)
	tt.Key(0, ui.KeyEscape)
	if !doc.edit.Focused() || a.menuAccelerator("workbench.save", false) != "CmdOrCtrl+F6" {
		t.Fatal("changed shortcut not active", tt.Texts())
	}
	tt.Key(ui.Cmd, ui.KeyS)
	if !doc.modified() || doc.saving.Peek() {
		t.Fatal("old shortcut still saved")
	}
	tt.Key(ui.Cmd, ui.KeyF6)
	until(t, tt, func() bool { return !doc.modified() && !doc.saving.Peek() })
	checkBytes(t, doc, "draft original")
	a.prefs.wait()
	reopened, view, c := preferenceApp(t, root, store)
	d := openPreferenceFile(t, reopened, view, "test.txt")
	view.Type("more ")
	view.Key(ui.Cmd, ui.KeyF6)
	until(t, view, func() bool { return !d.modified() && !d.saving.Peek() })
	checkBytes(t, d, "more draft original")
	view.Key(ui.Cmd, ui.KeyK)
	view.Advance(4 * time.Second)
	view.Key(ui.Cmd, ui.KeyS)
	if reopened.keys.open.Peek() {
		t.Fatal("expired chord opened shortcut settings")
	}
	c.Post(func() {
		if err := reopened.resetKey(keyRow{id: "workbench.save"}); err != nil {
			t.Error(err)
		}
		if err := reopened.changeKey(keyRow{id: "workbench.sidebar"}, hotkey{}); err != nil {
			t.Error(err)
		}
	})
	view.Frame()
	reopened.prefs.wait()
	m := newKeymap(store)
	if m.loadErr != nil || !slices.Equal(m.peek("workbench.save"), []hotkey{keyOf(ui.Cmd, ui.KeyS)}) || len(m.peek("workbench.sidebar")) != 0 {
		t.Fatal("reset or explicit removal lost after restart", m.loadErr)
	}
}

func TestShortcutCatalogRoundTrip(t *testing.T) {
	a := newApp("")
	for _, row := range a.keyRows() {
		if row.binding.first.IsZero() {
			continue
		}
		acc := row.binding.accelerator()
		if got, ok := parseHotkey(acc); !ok || got != row.binding || row.binding.String() == "" {
			t.Errorf("failed to round trip %s %q: %v", row.id, acc, got)
		}
	}
	for _, pair := range [][2]string{{"find.matchCase", "editor.find"}, {"editor.find", "find.matchCase"}, {"workbench.save", "editor.undo"}} {
		if !sameKeyScope(pair[0], pair[1]) {
			t.Error("missed overlapping commands", pair)
		}
	}
	if err := a.changeKey(keyRow{id: "workbench.save"}, keyOf(0, ui.KeyX)); err == nil {
		t.Fatal("a normal letter should still type")
	}
	if err := a.changeKey(keyRow{id: "workbench.save"}, keyOf(ui.Cmd, ui.KeyK)); err == nil {
		t.Fatal("a single key cannot shadow the prefix of other commands")
	}
}

func TestInvalidKeybindingsFile(t *testing.T) {
	store := settings.Store{Dir: t.TempDir()}
	path := filepath.Join(store.Dir, "keybindings.json")
	const text = `{"workbench.save":["bad shortcut"]}`
	if err := os.WriteFile(path, []byte(text), 0600); err != nil {
		t.Fatal(err)
	}
	a := newConfiguredApp("", store)
	if a.keys.text("workbench.save") != ui.ShortcutText(ui.Cmd, ui.KeyS) || a.keys.loadErr == nil {
		t.Fatal("bad settings should fall back to defaults with a warning")
	}
	if err := a.changeKey(keyRow{id: "workbench.save"}, hotkey{}); err == nil {
		t.Fatal("invalid configuration should be preserved")
	}
	if data, err := os.ReadFile(path); err != nil || string(data) != text {
		t.Fatal(err, string(data))
	}
}

func TestNativeMenuShortcutsWhileRecording(t *testing.T) {
	a := newApp("")
	a.keys.recording.Set(true)
	for _, parent := range a.menu("darwin").Items() {
		for _, item := range parent.Submenu {
			if item.Accelerator != "" {
				t.Errorf("menu can intercept %q during recording", item.Label)
			}
		}
	}
	a.keys.recording.Set(false)
	if err := a.changeKey(keyRow{id: "editor.copy"}, keyOf(ui.Cmd, ui.KeyF6)); err != nil {
		t.Fatal(err)
	}
	for _, parent := range a.menu("darwin").Items() {
		for _, item := range parent.Submenu {
			if item.Role == mygo.RoleCopy && item.Accelerator != "" {
				t.Fatal("old Copy accelerator remained enabled")
			}
			if item.Role == mygo.RoleCut && item.Accelerator == "" {
				t.Fatal("unrelated edit action lost its accelerator")
			}
		}
	}
}

func TestCustomChordsInQuickOpenAndTerminal(t *testing.T) {
	a, tt, _ := openStatusFile(t, "file.txt", "one\ntwo")
	chord := keyOf(ui.Cmd, ui.KeyK)
	chord.second = ui.KeyShortcut{Key: ui.KeyF7}
	if err := a.changeKey(keyRow{id: "editor.goToLine"}, chord); err != nil {
		t.Fatal(err)
	}
	tt.Key(ui.Cmd, ui.KeyP)
	tt.Key(ui.Cmd, ui.KeyK)
	tt.Key(0, ui.KeyF7)
	if !tt.Focused(loc.QuickJump()) {
		t.Fatal("custom chord missed Quick Open", tt.Texts())
	}
	tt.Key(0, ui.KeyEscape)
	sessions := fakeTerminals(a)
	if err := a.changeKey(keyRow{id: "terminal.find"}, chord); err != nil {
		t.Fatal(err)
	}
	tt.Key(ui.Ctrl, ui.KeyBackquote)
	until(t, tt, func() bool { return a.terminalFocused() })
	tt.Key(terminalFindMods(), ui.KeyF)
	if (*sessions)[0].found != 0 {
		t.Fatal("terminal still handled old Find")
	}
	tt.Key(ui.Cmd, ui.KeyK)
	tt.Key(0, ui.KeyF7)
	if (*sessions)[0].found != 1 {
		t.Fatal("terminal did not handle custom Find")
	}
}
