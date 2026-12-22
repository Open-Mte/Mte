package app

import (
	"slices"
	"testing"

	"github.com/egoist/mygo/ui"

	"mte/internal/languages"
	"mte/internal/loc"
	"mte/internal/settings"
)

func TestFormatUpdateVersion(t *testing.T) {
	for _, tc := range []struct {
		in, want string
	}{
		{"", ""},
		{"   ", ""},
		{"0.2.0", "v0.2.0"},
		{"v0.2.0", "v0.2.0"},
		{"V0.2.0", "V0.2.0"},
		{" 0.3.1 ", "v0.3.1"},
	} {
		if got := formatUpdateVersion(tc.in); got != tc.want {
			t.Errorf("formatUpdateVersion(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestManageMenuCheckForUpdates(t *testing.T) {
	a, tt := testApp(t, "")
	checks := 0
	a.checkUpdates = func() { checks++ }

	click(t, tt, loc.Manage())
	if !tt.HasExactText(loc.CheckForUpdates()) {
		t.Fatalf("Manage menu is missing %q: %v", loc.CheckForUpdates(), tt.Texts())
	}
	click(t, tt, loc.CheckForUpdates())
	if checks != 1 {
		t.Fatalf("checkForUpdates calls = %d, want 1", checks)
	}

	tt.Key(ui.Cmd|ui.Shift, ui.KeyP)
	tt.Type("check for updates")
	tt.Key(0, ui.KeyEnter)
	until(t, tt, func() bool { return checks == 2 })

	if len(tt.Untracked()) != 0 || len(tt.StaticEffects()) != 0 {
		t.Fatalf("untracked=%v staticEffects=%v", tt.Untracked(), tt.StaticEffects())
	}
}

func TestUpdateAvailableBadgeAndMultiWindowSync(t *testing.T) {
	store := settings.Store{Dir: t.TempDir()}
	th := newTestWindowHarness(t, store, "darwin")
	checks := 0
	th.mgr.checkUpdates = func() { checks++ }

	w1 := th.mgr.open(t.TempDir(), nil, false)
	tt1 := th.testers[w1]
	if tt1.HasExactText("1") {
		t.Fatalf("unexpected update badge before an update is available: %v", tt1.Texts())
	}

	th.mgr.setAvailableUpdate("0.2.0")
	if !tt1.HasExactText("1") {
		t.Fatalf("expected update badge on Manage button: %v", tt1.Texts())
	}

	click(t, tt1, loc.Manage())
	if !tt1.HasExactText(loc.CheckForUpdates()) || !tt1.HasExactText("v0.2.0") {
		t.Fatalf("Manage menu missing update version hint: %v", tt1.Texts())
	}
	click(t, tt1, loc.CheckForUpdates())
	if checks != 1 {
		t.Fatalf("manager checkUpdates calls = %d, want 1", checks)
	}

	w2 := th.mgr.open(t.TempDir(), nil, false)
	tt2 := th.testers[w2]
	if !tt2.HasExactText("1") {
		t.Fatalf("new window did not inherit available update badge: %v", tt2.Texts())
	}

	th.mgr.setAvailableUpdate("")
	if tt1.HasExactText("1") || tt2.HasExactText("1") {
		t.Fatalf("update badge was not cleared: w1=%v w2=%v", tt1.Texts(), tt2.Texts())
	}

	for name, tt := range map[string]*ui.Tester{"w1": tt1, "w2": tt2} {
		if len(tt.Untracked()) != 0 || len(tt.StaticEffects()) != 0 {
			t.Fatalf("%s untracked=%v staticEffects=%v", name, tt.Untracked(), tt.StaticEffects())
		}
	}
}

func TestUpdatePreferencesInSettingsView(t *testing.T) {
	store := settings.Store{Dir: t.TempDir()}
	root := t.TempDir()
	// Workspace overrides must not affect user-only update preferences.
	if err := store.Save(root, settings.Values{
		updateAutoCheck:    "false",
		updateAutoDownload: "true",
	}); err != nil {
		t.Fatal(err)
	}

	a, tt, _ := preferenceApp(t, root, store)
	var checkCalls, downloadCalls []bool
	a.setAutoCheck = func(on bool) { checkCalls = append(checkCalls, on) }
	a.setAutoDownload = func(on bool) { downloadCalls = append(downloadCalls, on) }

	if a.pref(updateAutoCheck) != "true" || a.pref(updateAutoDownload) != "false" {
		t.Fatalf("workspace overrode update preferences: check=%q download=%q", a.pref(updateAutoCheck), a.pref(updateAutoDownload))
	}

	click(t, tt, loc.Manage())
	click(t, tt, loc.AppSettings())
	click(t, tt, loc.Workbench())
	if !tt.HasExactText(loc.UpdateAutoCheck()) || !tt.HasExactText(loc.UpdateAutoDownload()) {
		t.Fatalf("update settings missing from Workbench settings: %v", tt.Texts())
	}

	click(t, tt, loc.SearchSettings())
	tt.Type("update")
	click(t, tt, loc.UpdateAutoDownload())
	click(t, tt, loc.UpdateAutoCheck())
	a.prefs.wait()
	if !slices.Equal(downloadCalls, []bool{true}) || !slices.Equal(checkCalls, []bool{false}) {
		t.Fatalf("updater hooks mismatch: check=%v download=%v", checkCalls, downloadCalls)
	}
	reloaded := newConfiguredApp(root, store)
	if reloaded.pref(updateAutoCheck) != "false" || reloaded.pref(updateAutoDownload) != "true" {
		t.Fatalf("saved update settings did not persist: check=%q download=%q", reloaded.pref(updateAutoCheck), reloaded.pref(updateAutoDownload))
	}

	click(t, tt, loc.ResetNamed(loc.UpdateAutoDownload()))
	a.prefs.wait()
	if !slices.Equal(downloadCalls, []bool{true, false}) {
		t.Fatalf("resetting auto-download did not notify updater: %v", downloadCalls)
	}

	click(t, tt, loc.Workspace())
	if tt.HasExactText(loc.UpdateAutoCheck()) || tt.HasExactText(loc.UpdateAutoDownload()) {
		t.Fatalf("workspace settings exposed user-only update preferences: %v", tt.Texts())
	}

	if len(tt.Untracked()) != 0 || len(tt.StaticEffects()) != 0 {
		t.Fatalf("untracked=%v staticEffects=%v", tt.Untracked(), tt.StaticEffects())
	}
}

func TestUpdatePreferencesBidirectionalSync(t *testing.T) {
	t.Run("boot pushes user settings to updater", func(t *testing.T) {
		store := settings.Store{Dir: t.TempDir()}
		if err := store.Save("", settings.Values{
			updateAutoCheck:    "false",
			updateAutoDownload: "true",
		}); err != nil {
			t.Fatal(err)
		}
		th := newTestWindowHarness(t, store, "darwin")
		autoCheck, autoDownload := true, false
		var checkSet, downloadSet []bool
		th.mgr.setAutoCheck = func(on bool) { autoCheck = on; checkSet = append(checkSet, on) }
		th.mgr.setAutoDownload = func(on bool) { autoDownload = on; downloadSet = append(downloadSet, on) }

		langs, _ := languages.New(store.Dir)
		bootPrefs := newPreferences(store, "", langs)
		th.mgr.applyBootUpdaterPreferences(bootPrefs, func() bool { return autoCheck }, func() bool { return autoDownload })

		if !slices.Equal(checkSet, []bool{false}) || !slices.Equal(downloadSet, []bool{true}) {
			t.Fatalf("boot sync mismatch: check=%v download=%v", checkSet, downloadSet)
		}
	})

	t.Run("boot pulls existing updater state when settings unset", func(t *testing.T) {
		store := settings.Store{Dir: t.TempDir()}
		th := newTestWindowHarness(t, store, "darwin")
		langs, _ := languages.New(store.Dir)
		bootPrefs := newPreferences(store, "", langs)

		th.mgr.applyBootUpdaterPreferences(bootPrefs, func() bool { return true }, func() bool { return true })
		w := th.mgr.open(t.TempDir(), nil, false)
		if got := w.pref(updateAutoDownload); got != "true" {
			t.Fatalf("window did not inherit updater automaticDownloads=true, got %q", got)
		}
	})

	t.Run("updater change syncs to all windows without loop", func(t *testing.T) {
		store := settings.Store{Dir: t.TempDir()}
		th := newTestWindowHarness(t, store, "darwin")
		var checkSet, downloadSet []bool
		th.mgr.setAutoCheck = func(on bool) { checkSet = append(checkSet, on) }
		th.mgr.setAutoDownload = func(on bool) { downloadSet = append(downloadSet, on) }

		w1 := th.mgr.open(t.TempDir(), nil, false)
		w2 := th.mgr.open(t.TempDir(), nil, false)

		th.mgr.syncUpdaterPreferences(false, true)
		th.mgr.waitConfig()

		if w1.pref(updateAutoCheck) != "false" || w2.pref(updateAutoCheck) != "false" ||
			w1.pref(updateAutoDownload) != "true" || w2.pref(updateAutoDownload) != "true" {
			t.Fatalf("windows out of sync: w1=(%q,%q) w2=(%q,%q)",
				w1.pref(updateAutoCheck), w1.pref(updateAutoDownload),
				w2.pref(updateAutoCheck), w2.pref(updateAutoDownload))
		}
		if len(checkSet) != 0 || len(downloadSet) != 0 {
			t.Fatalf("updater sync looped back to updater setters: check=%v download=%v", checkSet, downloadSet)
		}
		saved, err := store.Load("")
		if err != nil {
			t.Fatal(err)
		}
		if saved[updateAutoCheck] != "false" || saved[updateAutoDownload] != "true" {
			t.Fatalf("settings.json not updated: %#v", saved)
		}

		// Resetting back to defaults cleans overrides from settings.json.
		th.mgr.syncUpdaterPreferences(true, false)
		th.mgr.waitConfig()
		saved, err = store.Load("")
		if err != nil {
			t.Fatal(err)
		}
		if _, ok := saved[updateAutoCheck]; ok {
			t.Fatalf("expected default updateAutoCheck to be removed from settings.json: %#v", saved)
		}
		if _, ok := saved[updateAutoDownload]; ok {
			t.Fatalf("expected default updateAutoDownload to be removed from settings.json: %#v", saved)
		}
	})
}
