package app

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo"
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
	click(t, tt, loc.SettingsApplication())
	click(t, tt, loc.SettingsApplicationUpdate())
	if !tt.HasExactText(loc.UpdateAutoCheck()) || !tt.HasExactText(loc.UpdateAutoDownload()) {
		t.Fatalf("update settings missing from Application > Update settings: %v", tt.Texts())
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
		bootPrefs := newPreferences(store, "", langs, nil)
		th.mgr.applyBootUpdaterPreferences(bootPrefs, func() bool { return autoCheck }, func() bool { return autoDownload })

		if !slices.Equal(checkSet, []bool{false}) || !slices.Equal(downloadSet, []bool{true}) {
			t.Fatalf("boot sync mismatch: check=%v download=%v", checkSet, downloadSet)
		}
	})

	t.Run("boot pulls existing updater state when settings unset", func(t *testing.T) {
		store := settings.Store{Dir: t.TempDir()}
		th := newTestWindowHarness(t, store, "darwin")
		langs, _ := languages.New(store.Dir)
		bootPrefs := newPreferences(store, "", langs, nil)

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

type fakeUpdateHost struct {
	mu       sync.Mutex
	open     bool
	focused  bool
	view     updateViewState
	progress updateProgress
	theme    mygo.ThemeSource
	title    string
	events   chan updateViewState
}

func newFakeUpdateHost() *fakeUpdateHost {
	return &fakeUpdateHost{events: make(chan updateViewState, 32)}
}

func (h *fakeUpdateHost) show(view updateViewState, prog updateProgress, focus bool) {
	h.mu.Lock()
	h.open = true
	h.focused = focus
	h.view = view
	h.progress = prog
	h.mu.Unlock()
	select {
	case h.events <- view:
	default:
	}
}

func (h *fakeUpdateHost) update(view updateViewState) {
	h.mu.Lock()
	h.view = view
	h.mu.Unlock()
	select {
	case h.events <- view:
	default:
	}
}

func (h *fakeUpdateHost) setProgress(prog updateProgress) {
	h.mu.Lock()
	h.progress = prog
	h.mu.Unlock()
}

func (h *fakeUpdateHost) setTheme(mode mygo.ThemeSource) {
	h.mu.Lock()
	h.theme = mode
	h.mu.Unlock()
}

func (h *fakeUpdateHost) setTitle(title string) {
	h.mu.Lock()
	h.title = title
	h.mu.Unlock()
}

func (h *fakeUpdateHost) close() {
	h.mu.Lock()
	h.open = false
	h.mu.Unlock()
}

func (h *fakeUpdateHost) waitPhase(t *testing.T, want updatePhase) updateViewState {
	t.Helper()
	deadline := time.After(3 * time.Second)
	for {
		h.mu.Lock()
		cur := h.view
		h.mu.Unlock()
		if cur.phase == want {
			return cur
		}
		select {
		case v := <-h.events:
			if v.phase == want {
				return v
			}
		case <-deadline:
			h.mu.Lock()
			got := h.view
			h.mu.Unlock()
			t.Fatalf("timed out waiting for phase %v, last=%+v", want, got)
		}
	}
}

func TestUpdateServiceCheckInstallAndSkip(t *testing.T) {
	t.Run("unavailable when disabled", func(t *testing.T) {
		host := newFakeUpdateHost()
		svc := newUpdateService(updateBackend{
			enabled:    func() bool { return false },
			appVersion: func() string { return "0.1.1" },
			stateDir:   func() (string, error) { return t.TempDir(), nil },
		}, host)
		defer svc.shutdown()

		svc.CheckForUpdates()
		v := host.waitPhase(t, updatePhaseUnavailable)
		if v.current != "0.1.1" || svc.AvailableVersion() != "" {
			t.Fatalf("unexpected unavailable view: %+v available=%q", v, svc.AvailableVersion())
		}
	})

	t.Run("up to date", func(t *testing.T) {
		dir := t.TempDir()
		host := newFakeUpdateHost()
		svc := newUpdateService(updateBackend{
			enabled:    func() bool { return true },
			appVersion: func() string { return "0.1.1" },
			stateDir:   func() (string, error) { return dir, nil },
			check:      func(context.Context) (*updateRelease, error) { return nil, nil },
		}, host)
		defer svc.shutdown()

		svc.CheckForUpdates()
		host.waitPhase(t, updatePhaseUpToDate)
		if _, err := os.Stat(filepath.Join(dir, updaterStateFile)); err != nil {
			t.Fatalf("expected updater.json to be written: %v", err)
		}
	})

	t.Run("available -> install error -> retry -> ready -> relaunch", func(t *testing.T) {
		dir := t.TempDir()
		host := newFakeUpdateHost()
		var attempts int
		var relaunched int
		var mu sync.Mutex

		rel := &updateRelease{
			version: "0.2.0",
			notes:   "### New\n- Faster startup",
			install: func(ctx context.Context, progress func(downloaded, total int64)) error {
				mu.Lock()
				attempts++
				try := attempts
				mu.Unlock()
				progress(512*1024, 1024*1024)
				if try == 1 {
					return errors.New("network reset")
				}
				progress(1024*1024, 1024*1024)
				return nil
			},
		}
		svc := newUpdateService(updateBackend{
			enabled:    func() bool { return true },
			appVersion: func() string { return "0.1.1" },
			stateDir:   func() (string, error) { return dir, nil },
			check:      func(context.Context) (*updateRelease, error) { return rel, nil },
			relaunch:   func() { relaunched++ },
		}, host)
		defer svc.shutdown()

		svc.CheckForUpdates()
		avail := host.waitPhase(t, updatePhaseAvailable)
		if avail.version != "0.2.0" || svc.AvailableVersion() != "0.2.0" {
			t.Fatalf("unexpected available state: %+v available=%q", avail, svc.AvailableVersion())
		}

		svc.InstallPending()
		errView := host.waitPhase(t, updatePhaseError)
		if errView.errKind != updateErrInstall || errView.errDetail != "network reset" {
			t.Fatalf("unexpected install error view: %+v", errView)
		}

		svc.Retry()
		ready := host.waitPhase(t, updatePhaseReady)
		if ready.version != "0.2.0" {
			t.Fatalf("unexpected ready view: %+v", ready)
		}

		svc.Relaunch()
		if relaunched != 1 {
			t.Fatalf("relaunch count = %d, want 1", relaunched)
		}
	})

	t.Run("skip hides background check but manual check still offers", func(t *testing.T) {
		dir := t.TempDir()
		host := newFakeUpdateHost()
		rel := &updateRelease{version: "0.2.0", notes: "notes"}
		svc := newUpdateService(updateBackend{
			enabled:    func() bool { return true },
			appVersion: func() string { return "0.1.1" },
			stateDir:   func() (string, error) { return dir, nil },
			check:      func(context.Context) (*updateRelease, error) { return rel, nil },
		}, host)
		defer svc.shutdown()

		svc.CheckForUpdates()
		host.waitPhase(t, updatePhaseAvailable)
		svc.SkipPending()
		if svc.AvailableVersion() != "" {
			t.Fatalf("expected available version cleared after skip, got %q", svc.AvailableVersion())
		}

		// Background check respects skipped version and does not open window.
		svc.beginCheck(false)
		host.mu.Lock()
		openAfterBg := host.open
		host.mu.Unlock()
		if openAfterBg || svc.AvailableVersion() != "" {
			t.Fatalf("background check ignored skipped version: open=%v available=%q", openAfterBg, svc.AvailableVersion())
		}

		// Manual check still presents the skipped version.
		svc.CheckForUpdates()
		v := host.waitPhase(t, updatePhaseAvailable)
		if v.version != "0.2.0" {
			t.Fatalf("manual check did not offer skipped version: %+v", v)
		}
	})

	t.Run("background auto-download installs silently and manual check offers relaunch", func(t *testing.T) {
		dir := t.TempDir()
		host := newFakeUpdateHost()
		installed := false
		rel := &updateRelease{
			version: "0.3.0",
			install: func(ctx context.Context, progress func(downloaded, total int64)) error {
				progress(100, 100)
				installed = true
				return nil
			},
		}
		svc := newUpdateService(updateBackend{
			enabled:    func() bool { return true },
			appVersion: func() string { return "0.1.1" },
			stateDir:   func() (string, error) { return dir, nil },
			check:      func(context.Context) (*updateRelease, error) { return rel, nil },
		}, host)
		defer svc.shutdown()

		svc.SetAutomaticDownloads(true)
		svc.beginCheck(false)
		if !installed {
			t.Fatal("expected background auto-download to install release")
		}
		host.mu.Lock()
		openAfterSilent := host.open
		host.mu.Unlock()
		if openAfterSilent {
			t.Fatal("silent auto-download should not pop open the dialog")
		}
		if svc.AvailableVersion() != "0.3.0" {
			t.Fatalf("expected available badge version 0.3.0 after silent install, got %q", svc.AvailableVersion())
		}

		svc.CheckForUpdates()
		ready := host.waitPhase(t, updatePhaseReady)
		if ready.version != "0.3.0" {
			t.Fatalf("manual check after silent install did not show ready view: %+v", ready)
		}
	})

	t.Run("dismiss cancels in-flight download", func(t *testing.T) {
		host := newFakeUpdateHost()
		started := make(chan struct{})
		canceled := make(chan struct{})
		rel := &updateRelease{
			version: "0.4.0",
			install: func(ctx context.Context, _ func(int64, int64)) error {
				close(started)
				<-ctx.Done()
				close(canceled)
				return ctx.Err()
			},
		}
		svc := newUpdateService(updateBackend{
			enabled:    func() bool { return true },
			appVersion: func() string { return "0.1.1" },
			stateDir:   func() (string, error) { return t.TempDir(), nil },
			check:      func(context.Context) (*updateRelease, error) { return rel, nil },
		}, host)
		defer svc.shutdown()

		svc.CheckForUpdates()
		host.waitPhase(t, updatePhaseAvailable)
		svc.InstallPending()
		<-started
		svc.Dismiss()

		select {
		case <-canceled:
		case <-time.After(2 * time.Second):
			t.Fatal("dismiss did not cancel in-flight download")
		}
	})
}

func TestUpdateDialogViewStatesAndInteractions(t *testing.T) {
	var installs, skips, dismisses, retries, relaunches int
	var autoValues []bool

	model := &updateDialogModel{
		view: ui.NewSignal(updateViewState{
			phase:   updatePhaseChecking,
			current: "0.1.1",
		}),
		progress: ui.NewSignal(updateProgress{}),
		theme:    ui.NewSignal(mygo.ThemeLight),
		actions: updateDialogActions{
			install:         func() { installs++ },
			skip:            func() { skips++ },
			dismiss:         func() { dismisses++ },
			retry:           func() { retries++ },
			relaunch:        func() { relaunches++ },
			setAutoDownload: func(on bool) { autoValues = append(autoValues, on) },
		},
	}

	tt := ui.NewTester(func() { updateDialogView(model) }, 560, 480)
	if !tt.HasExactText(loc.UpdateCheckingTitle()) || !tt.HasExactText(loc.Cancel()) {
		t.Fatalf("checking view texts = %v", tt.Texts())
	}

	// Switch to available view with Markdown release notes.
	model.view.Set(updateViewState{
		phase:        updatePhaseAvailable,
		current:      "0.1.1",
		version:      "0.2.0",
		notes:        "### Added\n- Custom native updater window",
		autoDownload: false,
	})
	tt.Frame()
	if !tt.HasExactText(loc.UpdateAvailableTitle()) ||
		!tt.HasExactText(loc.UpdateInstall()) ||
		!tt.HasExactText(loc.UpdateSkipVersion()) {
		t.Fatalf("available view missing expected elements: %v", tt.Texts())
	}
	if tt.HasExactText(loc.UpdateReleaseNotes()) ||
		tt.HasExactText(loc.UpdateRemindLater()) ||
		tt.HasExactText(loc.UpdateAvailableDetail("v0.2.0", "v0.1.1")) {
		t.Fatalf("available view still rendered removed copy/button: %v", tt.Texts())
	}

	tt.Key(0, ui.KeyEnter)
	if installs != 1 {
		t.Fatalf("Enter in available phase did not trigger install: %d", installs)
	}
	click(t, tt, loc.UpdateAutoDownload())
	if !slices.Equal(autoValues, []bool{true}) {
		t.Fatalf("auto-download checkbox calls = %v, want [true]", autoValues)
	}
	click(t, tt, loc.UpdateSkipVersion())
	if skips != 1 {
		t.Fatalf("skip count = %d, want 1", skips)
	}
	tt.Key(0, ui.KeyEscape)
	if dismisses != 1 {
		t.Fatalf("Escape in available phase did not dismiss: %d", dismisses)
	}

	// Downloading view updates progress bar and text without rebuilding content.
	model.view.Set(updateViewState{
		phase:   updatePhaseDownloading,
		current: "0.1.1",
		version: "0.2.0",
	})
	model.progress.Set(updateProgress{downloaded: 5 * 1024 * 1024, total: 10 * 1024 * 1024})
	tt.Frame()
	wantProgress := formatDownloadProgress(5*1024*1024, 10*1024*1024)
	if !tt.HasExactText(loc.UpdateDownloadingTitle()) || !tt.HasExactText(wantProgress) {
		t.Fatalf("downloading view missing progress %q: %v", wantProgress, tt.Texts())
	}

	// Ready view triggers relaunch on button click and Enter.
	model.view.Set(updateViewState{
		phase:   updatePhaseReady,
		current: "0.1.1",
		version: "0.2.0",
	})
	tt.Frame()
	click(t, tt, loc.UpdateRelaunchNow())
	if relaunches != 1 {
		t.Fatalf("relaunch count = %d, want 1", relaunches)
	}

	// Error view shows error detail and retries.
	model.view.Set(updateViewState{
		phase:     updatePhaseError,
		current:   "0.1.1",
		errKind:   updateErrCheck,
		errDetail: "dial tcp timeout",
	})
	tt.Frame()
	if !tt.HasExactText(loc.UpdateCheckFailedTitle()) || !tt.HasExactText("dial tcp timeout") {
		t.Fatalf("error view texts = %v", tt.Texts())
	}
	click(t, tt, loc.UpdateRetry())
	if retries != 1 {
		t.Fatalf("retry count = %d, want 1", retries)
	}

	// Up-to-date and unavailable views render OK button.
	model.view.Set(updateViewState{phase: updatePhaseUpToDate, current: "0.1.1"})
	tt.Frame()
	if !tt.HasExactText(loc.UpdateUpToDateTitle()) || !tt.HasExactText(loc.UpdateOK()) {
		t.Fatalf("up-to-date view texts = %v", tt.Texts())
	}
	model.view.Set(updateViewState{phase: updatePhaseUnavailable, current: "0.1.1"})
	tt.Frame()
	if !tt.HasExactText(loc.UpdateUnavailableTitle()) || !tt.HasExactText(loc.UpdateOK()) {
		t.Fatalf("unavailable view texts = %v", tt.Texts())
	}

	if len(tt.Untracked()) != 0 || len(tt.StaticEffects()) != 0 {
		t.Fatalf("untracked=%v staticEffects=%v", tt.Untracked(), tt.StaticEffects())
	}
}

func TestUpdateDialogHelpers(t *testing.T) {
	if got := formatByteSize(512); got != "512 B" {
		t.Fatalf("formatByteSize(512) = %q", got)
	}
	if got := formatByteSize(2048); got != "2 KB" {
		t.Fatalf("formatByteSize(2048) = %q", got)
	}
	if got := formatByteSize(3*1024*1024 + 512*1024); got != "3.5 MB" {
		t.Fatalf("formatByteSize(3.5MB) = %q", got)
	}
	if !isExternalUpdateLink("https://github.com/Open-Mte/Mte/releases") ||
		isExternalUpdateLink("file:///etc/passwd") ||
		isExternalUpdateLink("javascript:alert(1)") {
		t.Fatal("unexpected isExternalUpdateLink classification")
	}
}

func TestUpdateDialogCompactLayoutAlignment(t *testing.T) {
	var fitted int
	v := updateViewState{phase: updatePhaseUpToDate, current: "0.1.1"}
	w, h := updateWindowSize(v)
	model := &updateDialogModel{
		view:     ui.NewSignal(v),
		progress: ui.NewSignal(updateProgress{}),
		theme:    ui.NewSignal(mygo.ThemeDark),
		fit:      func(height int) { fitted = height },
	}
	tt := ui.NewTester(func() { updateDialogView(model) }, float32(w), float32(h))
	tt.Frame()

	btn, ok := tt.AccessByRole(ui.RoleButton, loc.UpdateOK())
	if !ok {
		t.Fatalf("missing OK button: %v", tt.Texts())
	}
	if !dialogNear(btn.Bounds.H, updateBtnHeight) {
		t.Fatalf("OK button height = %.1f, want %d", btn.Bounds.H, updateBtnHeight)
	}
	if !dialogNear(float32(w)-(btn.Bounds.X+btn.Bounds.W), updatePadSide) {
		t.Fatalf("OK button right inset = %.1f, want %d", float32(w)-(btn.Bounds.X+btn.Bounds.W), updatePadSide)
	}
	if !dialogNear(float32(h)-(btn.Bounds.Y+btn.Bounds.H), updatePadBottom) {
		t.Fatalf("OK button bottom inset = %.1f, want %d", float32(h)-(btn.Bounds.Y+btn.Bounds.H), updatePadBottom)
	}
	if fitted <= 0 || fitted > 140 {
		t.Fatalf("unexpected fitted compact height = %d (window h=%d)", fitted, h)
	}
	if len(tt.Untracked()) != 0 || len(tt.StaticEffects()) != 0 {
		t.Fatalf("untracked=%v staticEffects=%v", tt.Untracked(), tt.StaticEffects())
	}
}

func TestUpdateDialogAvailableNotesLayout(t *testing.T) {
	v := updateViewState{
		phase:   updatePhaseAvailable,
		current: "0.1.1",
		version: "0.1.2",
		notes: "### 新增\n" +
			"- 接入应用内自动更新入口、版本徽标、更新说明和原生更新弹窗。\n" +
			"- 重构设置页面为二级目录树，支持标题吸顶与偏好双向同步。\n" +
			"- 支持工作台视图拖拽停靠、辅助侧边栏及水平或垂直布局切换。\n" +
			"- 集成终端支持运行一次性命令、查看退出码及选择 Shell 配置。\n" +
			"- 支持多语言 LSP 自动加载、TypeScript/Vue 桥接、悬停、内联 Peek 和工作区编辑。\n" +
			"- 增强多仓库识别、远端同步和提交拆分，并支持预览差异或历史中的图片等非文本文件。\n\n" +
			"### 变更\n" +
			"- 优化设置页面结构、Git 差异定位和源代码管理面板。",
	}
	w, h := updateWindowSize(v)
	model := &updateDialogModel{
		view:     ui.NewSignal(v),
		progress: ui.NewSignal(updateProgress{}),
		theme:    ui.NewSignal(mygo.ThemeDark),
	}
	tt := ui.NewTester(func() { updateDialogView(model) }, float32(w), float32(h))
	tt.Frame()

	if !tt.HasExactText("v0.1.1") || !tt.HasExactText("v0.1.2") {
		t.Fatalf("missing version badge texts: %v", tt.Texts())
	}
	if tt.HasExactText(loc.UpdateReleaseNotes()) ||
		tt.HasExactText(loc.UpdateRemindLater()) ||
		tt.HasExactText(loc.UpdateAvailableDetail("v0.1.2", "v0.1.1")) {
		t.Fatalf("available view should not render removed copy/button: %v", tt.Texts())
	}

	scroll, ok := tt.AccessByRole(ui.RoleScroll, "")
	if !ok {
		t.Fatalf("missing release notes scroll view: %v", tt.Texts())
	}
	wantScrollW := float32(w - 2*updatePadSide)
	if !dialogNear(scroll.Bounds.X, updatePadSide) || !dialogNear(scroll.Bounds.W, wantScrollW) {
		t.Fatalf("scroll bounds = %+v, want x=%d w=%.0f", scroll.Bounds, updatePadSide, wantScrollW)
	}

	chk, ok := tt.AccessByRole(ui.RoleCheckBox, loc.UpdateAutoDownload())
	if !ok {
		t.Fatalf("missing auto-download checkbox: %v", tt.Texts())
	}
	skipBtn, ok := tt.AccessByRole(ui.RoleButton, loc.UpdateSkipVersion())
	if !ok {
		t.Fatalf("missing skip button: %v", tt.Texts())
	}
	installBtn, ok := tt.AccessByRole(ui.RoleButton, loc.UpdateInstall())
	if !ok {
		t.Fatalf("missing install button: %v", tt.Texts())
	}
	if !dialogNear(chk.Bounds.X, updatePadSide) {
		t.Fatalf("checkbox x = %.1f, want %d", chk.Bounds.X, updatePadSide)
	}
	if chk.Bounds.Y < scroll.Bounds.Y+scroll.Bounds.H {
		t.Fatalf("checkbox overlaps scroll view: scroll=%+v checkbox=%+v", scroll.Bounds, chk.Bounds)
	}
	// Checkbox sits on the left of the footer, vertically centered with the right-aligned action buttons.
	chkCenterY := chk.Bounds.Y + chk.Bounds.H/2
	installCenterY := installBtn.Bounds.Y + installBtn.Bounds.H/2
	if !dialogNear(chkCenterY, installCenterY) {
		t.Fatalf("checkbox centerY = %.1f, want %.1f (aligned with footer buttons)", chkCenterY, installCenterY)
	}
	if skipBtn.Bounds.X <= chk.Bounds.X+chk.Bounds.W || !dialogNear(installBtn.Bounds.X-(skipBtn.Bounds.X+skipBtn.Bounds.W), 8) {
		t.Fatalf("skip button not placed directly left of install button: chk=%+v skip=%+v install=%+v", chk.Bounds, skipBtn.Bounds, installBtn.Bounds)
	}
	if !dialogNear(installBtn.Bounds.H, updateBtnHeight) {
		t.Fatalf("install button height = %.1f, want %d", installBtn.Bounds.H, updateBtnHeight)
	}
	if !dialogNear(float32(w)-(installBtn.Bounds.X+installBtn.Bounds.W), updatePadSide) {
		t.Fatalf("install button right inset = %.1f, want %d", float32(w)-(installBtn.Bounds.X+installBtn.Bounds.W), updatePadSide)
	}
	if !dialogNear(float32(h)-(installBtn.Bounds.Y+installBtn.Bounds.H), updatePadBottom) {
		t.Fatalf("install button bottom inset = %.1f, want %d", float32(h)-(installBtn.Bounds.Y+installBtn.Bounds.H), updatePadBottom)
	}

	if len(tt.Untracked()) != 0 || len(tt.StaticEffects()) != 0 {
		t.Fatalf("untracked=%v staticEffects=%v", tt.Untracked(), tt.StaticEffects())
	}
}

func TestUpdateDialogAutoDownloadPreservesScrollPosition(t *testing.T) {
	v := updateViewState{
		phase:   updatePhaseAvailable,
		current: "0.1.1",
		version: "0.1.2",
		notes: "### Added\n" +
			"- Release note line 01\n- Release note line 02\n- Release note line 03\n- Release note line 04\n" +
			"- Release note line 05\n- Release note line 06\n- Release note line 07\n- Release note line 08\n" +
			"- Release note line 09\n- Release note line 10\n- Release note line 11\n- Release note line 12\n" +
			"- Release note line 13\n- Release note line 14\n- Release note line 15\n- Release note line 16\n" +
			"- Release note line 17\n- Release note line 18\n- Release note line 19\n- Release note line 20\n",
	}
	w, h := updateWindowSize(v)
	var calls []bool
	var model *updateDialogModel
	model = &updateDialogModel{
		view:     ui.NewSignal(v),
		progress: ui.NewSignal(updateProgress{}),
		theme:    ui.NewSignal(mygo.ThemeDark),
		actions: updateDialogActions{
			setAutoDownload: func(on bool) {
				calls = append(calls, on)
				// Mirror updateService.SetAutomaticDownloads pushing updated view back.
				next := model.view.Peek()
				next.autoDownload = on
				model.view.Set(next)
			},
		},
	}
	tt := ui.NewTester(func() { updateDialogView(model) }, float32(w), float32(h))
	tt.Frame()

	scroll, ok := tt.AccessByRole(ui.RoleScroll, "")
	if !ok {
		t.Fatalf("missing release notes scroll view")
	}
	lineBefore, ok := tt.Find("Release note line 01")
	if !ok {
		t.Fatalf("missing first release note line: %v", tt.Texts())
	}

	// Scroll down inside the release notes box.
	mid := ui.Point{X: scroll.Bounds.X + scroll.Bounds.W/2, Y: scroll.Bounds.Y + scroll.Bounds.H/2}
	tt.Scroll(mid, 0, 120)
	lineScrolled, ok := tt.Find("Release note line 01")
	if !ok {
		t.Fatalf("missing first release note line after scroll")
	}
	if lineScrolled.Y >= lineBefore.Y-20 {
		t.Fatalf("scroll did not move release notes: before=%+v after=%+v", lineBefore, lineScrolled)
	}

	// Toggle auto-download via checkbox; scroll position must stay intact.
	click(t, tt, loc.UpdateAutoDownload())
	if !slices.Equal(calls, []bool{true}) {
		t.Fatalf("setAutoDownload calls = %v, want [true]", calls)
	}
	lineAfterClick, ok := tt.Find("Release note line 01")
	if !ok {
		t.Fatalf("missing first release note line after checkbox click")
	}
	if !dialogNear(lineAfterClick.Y, lineScrolled.Y) {
		t.Fatalf("checkbox toggle reset scroll position: scrolledY=%.1f afterClickY=%.1f", lineScrolled.Y, lineAfterClick.Y)
	}

	// External preference sync (e.g. from Settings view) updates checkbox without rebuilding or looping.
	ext := model.view.Peek()
	ext.autoDownload = false
	model.view.Set(ext)
	tt.Frame()
	if !slices.Equal(calls, []bool{true}) {
		t.Fatalf("external sync looped back to setAutoDownload: %v", calls)
	}
	lineAfterExt, ok := tt.Find("Release note line 01")
	if !ok {
		t.Fatalf("missing first release note line after external sync")
	}
	if !dialogNear(lineAfterExt.Y, lineScrolled.Y) {
		t.Fatalf("external sync reset scroll position: scrolledY=%.1f afterExtY=%.1f", lineScrolled.Y, lineAfterExt.Y)
	}

	// Clicking checkbox again toggles back to true.
	click(t, tt, loc.UpdateAutoDownload())
	if !slices.Equal(calls, []bool{true, true}) {
		t.Fatalf("second checkbox click calls = %v, want [true true]", calls)
	}

	if len(tt.Untracked()) != 0 || len(tt.StaticEffects()) != 0 {
		t.Fatalf("untracked=%v staticEffects=%v", tt.Untracked(), tt.StaticEffects())
	}
}

func TestUpdateWindowLoadEmbeddedIcon(t *testing.T) {
	win := newNativeUpdateWindow(nil)
	bmp := win.loadIcon()
	if bmp == nil {
		t.Fatal("expected embedded update dialog icon to decode")
	}
	if got := win.loadIcon(); got != bmp {
		t.Fatal("expected embedded update dialog icon to be cached")
	}
}
