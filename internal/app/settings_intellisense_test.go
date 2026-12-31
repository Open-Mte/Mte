package app

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"

	"mte/internal/loc"
	"mte/internal/settings"
)

func TestSettingsJSONCompletionHoverAndDiagnostics(t *testing.T) {
	root := t.TempDir()
	store := settings.Store{Dir: t.TempDir()}
	a, tt, c := preferenceApp(t, root, store)

	// Open user settings.json via the settings modal button.
	tt.Key(ui.Cmd, ui.KeyComma)
	click(t, tt, loc.OpenSettingsJSON())
	until(t, tt, func() bool {
		return !a.prefs.open.Peek() && a.current() != nil && a.current().path == store.Path("")
	})
	userDoc := a.current()

	// 1. Key completion inside quotes offers known keys and skips already-used keys.
	sample := "{\n  \"editor.fontSize\": 16,\n  \"editor.w\"\n}\n"
	c.Post(func() {
		userDoc.buffer.Edit(editor.Edit{End: userDoc.buffer.Len(), Text: sample})
	})
	tt.Frame()
	caretKey := strings.Index(sample, `"editor.w"`) + len(`"editor.w`)
	at, items, ok := a.settingsCompletions(userDoc, editor.CompletionRequest{Offset: caretKey, Explicit: true})
	if !ok || at != strings.Index(sample, `"editor.w"`)+1 {
		t.Fatalf("unexpected key completion context: ok=%v at=%d", ok, at)
	}
	var labels []string
	for _, it := range items {
		labels = append(labels, it.Label)
	}
	if !slices.Contains(labels, wordWrap) {
		t.Fatalf("expected %q in key completions, got %q", wordWrap, labels)
	}
	if slices.Contains(labels, fontSize) {
		t.Fatalf("already-present key %q should be skipped in completions: %q", fontSize, labels)
	}
	// Rendered settings completion popup must omit the leading kind glyph ("·")
	// and scroll the selected row into view when navigating past the visible 9 rows.
	emptyKeys := "{\n  \"\"\n}\n"
	c.Post(func() {
		userDoc.buffer.Edit(editor.Edit{End: userDoc.buffer.Len(), Text: emptyKeys})
		off := strings.Index(emptyKeys, `""`) + 1
		userDoc.edit.Select(off, off)
	})
	tt.Frame()
	tt.Key(ui.Ctrl, ui.KeySpace)
	tt.Frame()
	if tt.HasExactText("·") {
		t.Fatalf("settings completion menu should not render leading kind dot: %q", tt.Texts())
	}
	item0Before, ok0 := tt.AccessByRole(ui.RoleListItem, "workbench.displayLanguage")
	if !ok0 {
		t.Fatalf("missing first completion item: %q", tt.Texts())
	}
	// Move down to snippetSuggestions (past the initial ~9 visible rows) and ensure the scroll container moved
	// so the selected item ("editor.suggest.showSnippets") is scrolled into view.
	targetIdx := slices.IndexFunc(preferences, func(p preference) bool { return p.key == snippetSuggestions })
	if targetIdx <= 9 {
		t.Fatalf("expected %q past initial visible rows, got index %d", snippetSuggestions, targetIdx)
	}
	for range targetIdx {
		tt.Key(0, ui.KeyDown)
	}
	tt.Frame()
	item0After, _ := tt.AccessByRole(ui.RoleListItem, "workbench.displayLanguage")
	itemTarget, okTarget := tt.AccessByRole(ui.RoleListItem, snippetSuggestions)
	if !okTarget || itemTarget.Offscreen || item0After.Bounds.Y >= item0Before.Bounds.Y {
		t.Fatalf("completion list did not scroll selected item into view: item0 before=%+v after=%+v target=%+v",
			item0Before.Bounds, item0After.Bounds, itemTarget)
	}

	// 2. Value completion offers allowed enum values for lineNumbers.
	valDoc := "{\n  \"editor.lineNumbers\": \"\"\n}\n"
	c.Post(func() {
		userDoc.buffer.Edit(editor.Edit{End: userDoc.buffer.Len(), Text: valDoc})
	})
	tt.Frame()
	caretVal := strings.Index(valDoc, `""`) + 1
	_, valItems, ok := a.settingsCompletions(userDoc, editor.CompletionRequest{Offset: caretVal, Explicit: true})
	if !ok {
		t.Fatal("expected value completion context")
	}
	labels = nil
	for _, it := range valItems {
		labels = append(labels, it.Label)
	}
	for _, want := range []string{"on", "relative", "off"} {
		if !slices.Contains(labels, want) {
			t.Fatalf("missing %q in lineNumbers value completions: %q", want, labels)
		}
	}

	// 3. Hover over a setting key displays its title, description, and default value.
	keyOff := strings.Index(valDoc, "editor.lineNumbers") + 2
	c.Post(func() {
		userDoc.edit.OnHover(editor.HoverRequest{Offset: keyOff, Version: userDoc.buffer.Version()})
	})
	tt.Frame()
	if !tt.HasText("editor.lineNumbers") || !tt.HasText(loc.LineNumbersDescription()) {
		t.Fatalf("settings hover card missing docs: %q", tt.Texts())
	}

	// 4. Diagnostics flag trailing commas, unknown keys, and invalid values.
	badDoc := "{\n  \"editor.lineNumbers\": \"bogus\",\n  \"unknown.key\": \"x\",\n}\n"
	c.Post(func() {
		userDoc.buffer.Edit(editor.Edit{End: userDoc.buffer.Len(), Text: badDoc})
	})
	tt.Frame()
	tt.Advance(settingsDiagDebounce + 50*time.Millisecond)
	tt.Frame()
	diags := userDoc.edit.Diagnostics()
	var hasTrailing, hasUnknown, hasInvalidVal bool
	for _, dg := range diags {
		if dg.Message == loc.SettingsTrailingComma() && dg.Severity == editor.SeverityError {
			hasTrailing = true
		}
		if dg.Message == loc.SettingsUnknownKey("unknown.key") {
			hasUnknown = true
		}
		if strings.Contains(dg.Message, "relative") {
			hasInvalidVal = true
		}
	}
	if !hasTrailing || !hasUnknown || !hasInvalidVal {
		t.Fatalf("missing expected diagnostics (trailing=%v unknown=%v invalidVal=%v): %+v",
			hasTrailing, hasUnknown, hasInvalidVal, diags)
	}

	// 5. Native JSON bool/int literals save and hot-reload cleanly.
	goodDoc := "{\n  \"editor.fontSize\": 20,\n  \"editor.wordWrap\": true\n}\n"
	c.Post(func() {
		userDoc.buffer.Edit(editor.Edit{End: userDoc.buffer.Len(), Text: goodDoc})
	})
	tt.Frame()
	tt.Advance(settingsDiagDebounce + 50*time.Millisecond)
	tt.Frame()
	if len(userDoc.edit.Diagnostics()) != 0 {
		t.Fatalf("valid native JSON literals produced unexpected diagnostics: %+v", userDoc.edit.Diagnostics())
	}
	tt.Key(ui.Cmd, ui.KeyS)
	until(t, tt, func() bool { return !userDoc.modified() && a.pref(fontSize) == "20" && a.pref(wordWrap) == "true" })

	// 6. Workspace .mte/settings.json filters out user-only keys in completion and warns if written.
	tt.Key(ui.Cmd, ui.KeyComma)
	click(t, tt, "工作区")
	click(t, tt, loc.OpenSettingsJSON())
	until(t, tt, func() bool {
		return !a.prefs.open.Peek() && a.current() != nil && a.current().path == store.Path(root)
	})
	wsDoc := a.current()
	wsText := "{\n  \"workbench.displayLanguage\": \"en\",\n  \"\"\n}\n"
	c.Post(func() {
		wsDoc.buffer.Edit(editor.Edit{End: wsDoc.buffer.Len(), Text: wsText})
	})
	tt.Frame()
	wsCaret := strings.Index(wsText, `""`) + 1
	_, wsItems, ok := a.settingsCompletions(wsDoc, editor.CompletionRequest{Offset: wsCaret, Explicit: true})
	if !ok {
		t.Fatal("expected workspace key completion")
	}
	for _, it := range wsItems {
		if it.Label == displayLanguage {
			t.Fatalf("user-only key %q should not be suggested in workspace settings.json", displayLanguage)
		}
	}
	wsDiags := a.validateSettingsJSON("{\n  \"workbench.displayLanguage\": \"en\"\n}\n", workspaceScope)
	foundUserOnly := false
	for _, dg := range wsDiags {
		if dg.Message == loc.SettingsUserOnlyNotice() {
			foundUserOnly = true
		}
	}
	if !foundUserOnly {
		t.Fatalf("expected user-only warning in workspace settings.json, got %+v", wsDiags)
	}

	if issues := tt.Untracked(); len(issues) > 0 {
		t.Fatal(issues)
	}
	if issues := tt.StaticEffects(); len(issues) > 0 {
		t.Fatal(issues)
	}
}
