package app

import (
	"maps"
	"strconv"
	"strings"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/plugins/updater"

	"mte/internal/settings"
)

func formatUpdateVersion(version string) string {
	v := strings.TrimSpace(version)
	if v == "" {
		return ""
	}
	if strings.HasPrefix(v, "v") || strings.HasPrefix(v, "V") {
		return v
	}
	return "v" + v
}

func (m *windowManager) installUpdater(bootPrefs *preferenceState) {
	mygo.Use(updater.Plugin)
	m.checkUpdates = updater.CheckForUpdates
	m.setAutoCheck = updater.SetAutomaticChecks
	m.setAutoDownload = updater.SetAutomaticDownloads
	m.applyBootUpdaterPreferences(bootPrefs, updater.AutomaticChecks, updater.AutomaticDownloads)
	updater.OnChange(func() {
		m.setAvailableUpdate(updater.AvailableVersion())
		m.syncUpdaterPreferences(updater.AutomaticChecks(), updater.AutomaticDownloads())
	})
}

func (m *windowManager) applyBootUpdaterPreferences(bootPrefs *preferenceState, getAutoCheck, getAutoDownload func() bool) {
	if bootPrefs != nil && bootPrefs.loadErr[userScope] == nil {
		user := bootPrefs.layers[userScope].Peek()
		if v, ok := user[updateAutoCheck]; ok && m.setAutoCheck != nil {
			want := v == "true"
			if getAutoCheck == nil || getAutoCheck() != want {
				m.setAutoCheck(want)
			}
		}
		if v, ok := user[updateAutoDownload]; ok && m.setAutoDownload != nil {
			want := v == "true"
			if getAutoDownload == nil || getAutoDownload() != want {
				m.setAutoDownload(want)
			}
		}
	}
	if getAutoCheck != nil && getAutoDownload != nil {
		m.syncUpdaterPreferences(getAutoCheck(), getAutoDownload())
	}
}

func (m *windowManager) syncUpdaterPreferences(autoCheck, autoDownload bool) {
	wantCheck := strconv.FormatBool(autoCheck)
	wantDownload := strconv.FormatBool(autoDownload)
	var base settings.Values
	switch {
	case m.active != nil && m.active.prefs.loadErr[userScope] == nil:
		base = maps.Clone(m.active.prefs.layers[userScope].Peek())
	case len(m.windows) > 0 && m.windows[0].prefs.loadErr[userScope] == nil:
		base = maps.Clone(m.windows[0].prefs.layers[userScope].Peek())
	default:
		if m.store.Dir == "" {
			return
		}
		m.waitConfig()
		loaded, err := m.store.Load("")
		if err != nil {
			return
		}
		base = loaded
	}
	if base == nil {
		base = settings.Values{}
	}
	effective := func(key, initial string) string {
		if v, ok := base[key]; ok {
			return v
		}
		return initial
	}
	changedCheck := effective(updateAutoCheck, "true") != wantCheck
	changedDownload := effective(updateAutoDownload, "false") != wantDownload
	if !changedCheck && !changedDownload {
		return
	}
	if changedCheck {
		if wantCheck == "true" {
			delete(base, updateAutoCheck)
		} else {
			base[updateAutoCheck] = wantCheck
		}
	}
	if changedDownload {
		if wantDownload == "false" {
			delete(base, updateAutoDownload)
		} else {
			base[updateAutoDownload] = wantDownload
		}
	}
	for _, w := range m.windows {
		if w == nil || w.prefs.loadErr[userScope] != nil {
			continue
		}
		target := w
		snapshot := maps.Clone(base)
		m.runOnWindow(target, func() {
			if changedCheck {
				target.applyRemoteUserPreference(updateAutoCheck, snapshot)
			}
			if changedDownload {
				target.applyRemoteUserPreference(updateAutoDownload, snapshot)
			}
		})
	}
	if m.store.Dir != "" {
		snapshot := maps.Clone(base)
		m.enqueueConfigWrite(func() error {
			return m.store.Save("", snapshot)
		}, nil)
	}
}

func (m *windowManager) setAvailableUpdate(version string) {
	m.availableUpdate = strings.TrimSpace(version)
	for _, w := range m.windows {
		if w == nil || w.updateAvailable == nil {
			continue
		}
		v := m.availableUpdate
		m.runOnWindow(w, func() {
			w.updateAvailable.Set(v)
		})
	}
}

func (a *app) checkForUpdates() {
	if a.checkUpdates != nil {
		a.checkUpdates()
		return
	}
	if a.manager != nil && a.manager.checkUpdates != nil {
		a.manager.checkUpdates()
		return
	}
	updater.CheckForUpdates()
}

func (a *app) applyAutoCheckUpdates(on bool) {
	if a.setAutoCheck != nil {
		a.setAutoCheck(on)
		return
	}
	if a.manager != nil && a.manager.setAutoCheck != nil {
		a.manager.setAutoCheck(on)
	}
}

func (a *app) applyAutoDownloadUpdates(on bool) {
	if a.setAutoDownload != nil {
		a.setAutoDownload(on)
		return
	}
	if a.manager != nil && a.manager.setAutoDownload != nil {
		a.manager.setAutoDownload(on)
	}
}
