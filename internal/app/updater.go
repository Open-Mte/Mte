package app

import (
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo"

	"mte/internal/osutil"
	"mte/internal/settings"
)

const (
	updaterStateFile      = "updater.json"
	defaultUpdateInterval = 24 * time.Hour
	updateFirstCheckWait  = 10 * time.Second
	updateProgressMinStep = 64 * 1024
	updateProgressMinGap  = 50 * time.Millisecond
)

type updatePhase int

const (
	updatePhaseIdle updatePhase = iota
	updatePhaseChecking
	updatePhaseUpToDate
	updatePhaseUnavailable
	updatePhaseAvailable
	updatePhaseDownloading
	updatePhaseInstalling
	updatePhaseReady
	updatePhaseError
)

type updateErrKind int

const (
	updateErrNone updateErrKind = iota
	updateErrCheck
	updateErrInstall
)

type updateViewState struct {
	phase        updatePhase
	current      string
	version      string
	notes        string
	autoDownload bool
	errKind      updateErrKind
	errDetail    string
}

type updateProgress struct {
	downloaded int64
	total      int64
}

type updateRelease struct {
	version string
	notes   string
	install func(ctx context.Context, progress func(downloaded, total int64)) error
}

type updatePersistedState struct {
	AutomaticChecks    *bool     `json:"automaticChecks,omitempty"`
	AutomaticDownloads bool      `json:"automaticDownloads,omitempty"`
	SkippedVersion     string    `json:"skippedVersion,omitempty"`
	LastCheck          time.Time `json:"lastCheck,omitempty"`
}

func (s updatePersistedState) same(o updatePersistedState) bool {
	if (s.AutomaticChecks == nil) != (o.AutomaticChecks == nil) ||
		s.AutomaticChecks != nil && *s.AutomaticChecks != *o.AutomaticChecks {
		return false
	}
	return s.AutomaticDownloads == o.AutomaticDownloads &&
		s.SkippedVersion == o.SkippedVersion &&
		s.LastCheck.Equal(o.LastCheck)
}

type updateBackend struct {
	enabled      func() bool
	check        func(ctx context.Context) (*updateRelease, error)
	relaunch     func()
	appVersion   func() string
	stateDir     func() (string, error)
	resourcesDir func() (string, error)
	now          func() time.Time
	afterFunc    func(time.Duration, func()) *time.Timer
	runOnMain    func(func())
	onPowerWake  func(func()) func()
	interval     time.Duration
	firstWait    time.Duration
}

func defaultUpdateBackend() updateBackend {
	return updateBackend{
		enabled: mygo.Updater.Enabled,
		check: func(ctx context.Context) (*updateRelease, error) {
			up, err := mygo.Updater.Check(ctx)
			if err != nil || up == nil {
				return nil, err
			}
			return &updateRelease{
				version: up.Version,
				notes:   up.Notes,
				install: up.Install,
			}, nil
		},
		relaunch:     func() { mygo.App.Relaunch() },
		appVersion:   mygo.App.Version,
		stateDir:     func() (string, error) { return mygo.App.Path(mygo.PathUserData) },
		resourcesDir: func() (string, error) { return mygo.App.Path(mygo.PathResources) },
		now:          time.Now,
		afterFunc:    time.AfterFunc,
		runOnMain:    mygo.RunOnMain,
		onPowerWake:  mygo.Power.OnResume,
		interval:     defaultUpdateInterval,
		firstWait:    updateFirstCheckWait,
	}
}

type updateWindowHost interface {
	show(view updateViewState, prog updateProgress, focus bool)
	update(view updateViewState)
	setProgress(prog updateProgress)
	setTheme(mode mygo.ThemeSource)
	setTitle(title string)
	close()
}

type updateService struct {
	backend updateBackend
	host    updateWindowHost

	loadOnce sync.Once
	mu       sync.Mutex
	file     string
	state    updatePersistedState

	running       bool
	stopped       bool
	timer         *time.Timer
	offPowerWake  func()
	failed        time.Time
	installFailed time.Time
	launchChecked bool

	opID       uint64
	cancelOp   context.CancelFunc
	opSilent   bool
	windowOpen bool

	view      updateViewState
	progress  updateProgress
	pending   *updateRelease
	installed *updateRelease
	available string
	themeMode mygo.ThemeSource
	changes   []*func()
}

func newUpdateService(backend updateBackend, host updateWindowHost) *updateService {
	if backend.now == nil {
		backend.now = time.Now
	}
	if backend.afterFunc == nil {
		backend.afterFunc = time.AfterFunc
	}
	if backend.interval <= 0 {
		backend.interval = defaultUpdateInterval
	}
	if backend.firstWait <= 0 {
		backend.firstWait = updateFirstCheckWait
	}
	if backend.appVersion == nil {
		backend.appVersion = func() string { return "" }
	}
	if backend.enabled == nil {
		backend.enabled = func() bool { return false }
	}
	s := &updateService{
		backend:   backend,
		themeMode: mygo.ThemeSystem,
	}
	if host != nil {
		s.host = host
	} else {
		s.host = newNativeUpdateWindow(s)
	}
	return s
}

func (u *updateService) start() {
	if !u.backend.enabled() {
		return
	}
	u.load()
	u.mu.Lock()
	if u.stopped || u.running {
		u.mu.Unlock()
		return
	}
	u.running = true
	u.mu.Unlock()
	if u.backend.onPowerWake != nil {
		off := u.backend.onPowerWake(func() { go u.schedule() })
		u.mu.Lock()
		if u.stopped {
			u.mu.Unlock()
			if off != nil {
				off()
			}
			return
		}
		u.offPowerWake = off
		u.mu.Unlock()
	}
	u.schedule()
}

func (u *updateService) shutdown() {
	u.mu.Lock()
	u.stopped = true
	u.running = false
	if u.timer != nil {
		u.timer.Stop()
		u.timer = nil
	}
	offPower := u.offPowerWake
	u.offPowerWake = nil
	cancel := u.cancelOp
	u.cancelOp = nil
	u.opID++
	u.windowOpen = false
	host := u.host
	u.mu.Unlock()
	if offPower != nil {
		offPower()
	}
	if cancel != nil {
		cancel()
	}
	if host != nil {
		host.close()
	}
}

func (u *updateService) closeWindow() {
	u.mu.Lock()
	host := u.host
	u.mu.Unlock()
	if host != nil {
		host.close()
	}
}

func (u *updateService) syncTheme(mode mygo.ThemeSource) {
	u.mu.Lock()
	u.themeMode = mode
	host := u.host
	u.mu.Unlock()
	if host != nil {
		host.setTheme(mode)
	}
}

func (u *updateService) syncTitle(title string) {
	u.mu.Lock()
	host := u.host
	u.mu.Unlock()
	if host != nil {
		host.setTitle(title)
	}
}

func (u *updateService) themeSource() mygo.ThemeSource {
	u.mu.Lock()
	defer u.mu.Unlock()
	return u.themeMode
}

func (u *updateService) load() {
	u.loadOnce.Do(func() {
		if u.backend.stateDir == nil {
			return
		}
		dir, err := u.backend.stateDir()
		if err != nil || dir == "" {
			return
		}
		u.mu.Lock()
		defer u.mu.Unlock()
		file := filepath.Join(dir, updaterStateFile)
		data, err := os.ReadFile(file)
		switch {
		case err == nil:
			_ = json.Unmarshal(data, &u.state)
		case !errors.Is(err, fs.ErrNotExist):
			return
		}
		u.file = file
	})
}

func (u *updateService) saveLocked() {
	if u.file == "" {
		return
	}
	data, err := json.Marshal(u.state)
	if err != nil {
		return
	}
	if err := os.MkdirAll(filepath.Dir(u.file), 0o755); err != nil {
		return
	}
	tmp := u.file + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err == nil {
		_ = osutil.ReplaceFile(tmp, u.file)
	}
}

func (u *updateService) updateState(fn func(*updatePersistedState)) {
	u.load()
	u.mu.Lock()
	before := u.state
	beforeAvailable := u.available
	fn(&u.state)
	u.saveLocked()
	var listeners []*func()
	if !u.state.same(before) || u.available != beforeAvailable {
		listeners = slices.Clone(u.changes)
	}
	u.mu.Unlock()
	u.notify(listeners)
}

func (u *updateService) notify(listeners []*func()) {
	if len(listeners) == 0 {
		return
	}
	run := func() {
		for _, fn := range listeners {
			(*fn)()
		}
	}
	if u.backend.runOnMain != nil {
		go u.backend.runOnMain(run)
		return
	}
	run()
}

func (u *updateService) onChange(fn func()) func() {
	p := &fn
	u.mu.Lock()
	u.changes = append(u.changes, p)
	u.mu.Unlock()
	return func() {
		u.mu.Lock()
		defer u.mu.Unlock()
		u.changes = slices.DeleteFunc(u.changes, func(q *func()) bool { return q == p })
	}
}

func (u *updateService) automaticChecksLocked() bool {
	if u.state.AutomaticChecks != nil {
		return *u.state.AutomaticChecks
	}
	return true
}

func (u *updateService) AutomaticChecks() bool {
	u.load()
	u.mu.Lock()
	defer u.mu.Unlock()
	return u.automaticChecksLocked()
}

func (u *updateService) SetAutomaticChecks(on bool) {
	u.updateState(func(st *updatePersistedState) {
		v := on
		st.AutomaticChecks = &v
	})
	u.schedule()
}

func (u *updateService) AutomaticDownloads() bool {
	u.load()
	u.mu.Lock()
	defer u.mu.Unlock()
	return u.state.AutomaticDownloads
}

func (u *updateService) SetAutomaticDownloads(on bool) {
	reschedule := false
	var (
		pushView bool
		view     updateViewState
		host     updateWindowHost
	)
	u.updateState(func(st *updatePersistedState) {
		st.AutomaticDownloads = on
		if !on && !u.installFailed.IsZero() {
			u.installFailed = time.Time{}
			reschedule = true
		}
		if u.view.autoDownload != on {
			u.view.autoDownload = on
			if u.windowOpen && u.view.phase == updatePhaseAvailable {
				pushView = true
				view = u.view
				host = u.host
			}
		}
	})
	if pushView && host != nil {
		host.update(view)
	}
	if reschedule {
		u.schedule()
	}
}

func (u *updateService) AvailableVersion() string {
	u.mu.Lock()
	defer u.mu.Unlock()
	return u.available
}

func (u *updateService) schedule() {
	u.mu.Lock()
	defer u.mu.Unlock()
	if u.timer != nil {
		u.timer.Stop()
		u.timer = nil
	}
	if u.stopped || !u.running || u.installed != nil || u.cancelOp != nil || u.windowOpen || !u.automaticChecksLocked() {
		return
	}
	wait := u.backend.firstWait
	if u.launchChecked {
		now := u.backend.now()
		installFailed := u.installFailed
		if !u.state.AutomaticDownloads {
			installFailed = time.Time{}
		}
		due := nextUpdateCheck(u.state.LastCheck, u.failed, installFailed, u.backend.interval, now)
		wait = max(due.Sub(now), u.backend.firstWait)
	}
	u.timer = u.backend.afterFunc(wait, func() { u.beginCheck(false) })
}

func nextUpdateCheck(last, failed, installFailed time.Time, interval time.Duration, now time.Time) time.Time {
	if last.After(now) {
		last = now
	}
	backoff := min(interval, time.Hour)
	due := last.Add(interval)
	if !installFailed.IsZero() {
		if installFailed.After(now) {
			installFailed = now
		}
		if retry := installFailed.Add(backoff); retry.Before(due) {
			due = retry
		}
	}
	if !failed.IsZero() {
		if failed.After(now) {
			failed = now
		}
		if retry := failed.Add(backoff); retry.After(due) {
			due = retry
		}
	}
	return due
}

func (u *updateService) CheckForUpdates() {
	go u.beginCheck(true)
}

func (u *updateService) beginCheck(user bool) {
	u.load()
	current := u.backend.appVersion()

	if !u.backend.enabled() {
		if !user {
			return
		}
		u.updateState(func(*updatePersistedState) { u.available = "" })
		u.mu.Lock()
		if u.stopped {
			u.mu.Unlock()
			return
		}
		u.view = updateViewState{
			phase:        updatePhaseUnavailable,
			current:      current,
			autoDownload: u.state.AutomaticDownloads,
		}
		u.windowOpen = true
		view, prog, host := u.view, updateProgress{}, u.host
		u.mu.Unlock()
		if host != nil {
			host.show(view, prog, true)
		}
		return
	}

	u.mu.Lock()
	if u.stopped {
		u.mu.Unlock()
		return
	}
	if u.installed != nil {
		if !user {
			u.mu.Unlock()
			return
		}
		u.view = updateViewState{
			phase:        updatePhaseReady,
			current:      current,
			version:      u.installed.version,
			notes:        u.installed.notes,
			autoDownload: u.state.AutomaticDownloads,
		}
		u.windowOpen = true
		view, prog, host := u.view, u.progress, u.host
		u.mu.Unlock()
		if host != nil {
			host.show(view, prog, true)
		}
		return
	}
	// If a check or install is already running, promote the dialog on manual action.
	if u.cancelOp != nil {
		if !user {
			u.mu.Unlock()
			return
		}
		u.opSilent = false
		u.windowOpen = true
		view, prog, host := u.view, u.progress, u.host
		u.mu.Unlock()
		if host != nil {
			host.show(view, prog, true)
		}
		return
	}
	if !user && u.windowOpen {
		u.mu.Unlock()
		return
	}

	if u.timer != nil {
		u.timer.Stop()
		u.timer = nil
	}
	u.launchChecked = true
	ctx, cancel := context.WithCancel(context.Background())
	u.opID++
	opID := u.opID
	u.cancelOp = cancel
	u.opSilent = !user
	u.progress = updateProgress{}
	u.view = updateViewState{
		phase:        updatePhaseChecking,
		current:      current,
		autoDownload: u.state.AutomaticDownloads,
	}
	if user {
		u.windowOpen = true
	}
	view, prog, host := u.view, u.progress, u.host
	u.mu.Unlock()

	if user && host != nil {
		host.show(view, prog, true)
	}

	rel, err := u.backend.check(ctx)

	u.mu.Lock()
	if u.stopped || u.opID != opID || ctx.Err() != nil {
		if u.opID == opID {
			u.cancelOp = nil
		}
		u.mu.Unlock()
		cancel()
		u.schedule()
		return
	}
	u.cancelOp = nil
	silent := u.opSilent
	u.mu.Unlock()
	cancel()

	version := ""
	if err == nil && rel != nil {
		version = rel.version
	}
	u.recordCheck(err, version, !silent)

	switch {
	case err != nil:
		if silent {
			u.schedule()
			return
		}
		u.mu.Lock()
		u.view = updateViewState{
			phase:        updatePhaseError,
			current:      current,
			autoDownload: u.state.AutomaticDownloads,
			errKind:      updateErrCheck,
			errDetail:    err.Error(),
		}
		view, host := u.view, u.host
		u.mu.Unlock()
		if host != nil {
			host.update(view)
		}
		return

	case rel == nil:
		if silent {
			u.schedule()
			return
		}
		u.mu.Lock()
		u.pending = nil
		u.view = updateViewState{
			phase:        updatePhaseUpToDate,
			current:      current,
			autoDownload: u.state.AutomaticDownloads,
		}
		view, host := u.view, u.host
		u.mu.Unlock()
		if host != nil {
			host.update(view)
		}
		return
	}

	u.mu.Lock()
	skipped := u.state.SkippedVersion == rel.version
	autoDownload := u.state.AutomaticDownloads
	u.pending = rel
	u.mu.Unlock()

	if silent {
		if skipped {
			u.schedule()
			return
		}
		if autoDownload {
			u.startInstall(rel, true)
			return
		}
	}

	u.mu.Lock()
	if u.stopped {
		u.mu.Unlock()
		return
	}
	u.view = updateViewState{
		phase:        updatePhaseAvailable,
		current:      current,
		version:      rel.version,
		notes:        rel.notes,
		autoDownload: autoDownload,
	}
	u.windowOpen = true
	view, prog, host = u.view, updateProgress{}, u.host
	u.mu.Unlock()
	if host != nil {
		host.show(view, prog, !silent)
	}
}

func (u *updateService) recordCheck(err error, version string, user bool) {
	if err != nil {
		u.mu.Lock()
		u.failed = u.backend.now()
		u.mu.Unlock()
		u.updateState(func(*updatePersistedState) { u.available = "" })
		return
	}
	now := u.backend.now()
	u.mu.Lock()
	u.failed = time.Time{}
	u.installFailed = time.Time{}
	u.mu.Unlock()
	u.updateState(func(st *updatePersistedState) {
		st.LastCheck = now
		u.available = version
		if !user && st.SkippedVersion == version {
			u.available = ""
		}
	})
}

func (u *updateService) InstallPending() {
	u.mu.Lock()
	rel := u.pending
	if rel == nil || u.cancelOp != nil || u.stopped {
		u.mu.Unlock()
		return
	}
	u.mu.Unlock()
	go u.startInstall(rel, false)
}

func (u *updateService) startInstall(rel *updateRelease, silent bool) {
	current := u.backend.appVersion()

	u.mu.Lock()
	if u.stopped || u.cancelOp != nil || rel == nil {
		u.mu.Unlock()
		return
	}
	if u.timer != nil {
		u.timer.Stop()
		u.timer = nil
	}
	ctx, cancel := context.WithCancel(context.Background())
	u.opID++
	opID := u.opID
	u.cancelOp = cancel
	u.opSilent = silent
	u.progress = updateProgress{}
	u.view = updateViewState{
		phase:        updatePhaseDownloading,
		current:      current,
		version:      rel.version,
		notes:        rel.notes,
		autoDownload: u.state.AutomaticDownloads,
	}
	if !silent {
		u.windowOpen = true
	}
	show := u.windowOpen
	view, prog, host := u.view, u.progress, u.host
	u.mu.Unlock()

	if show && host != nil {
		host.update(view)
		host.setProgress(prog)
	}

	var (
		progMu       sync.Mutex
		lastEmitTime time.Time
		lastEmitSize int64
		switchedInst bool
	)
	err := rel.install(ctx, func(downloaded, total int64) {
		u.mu.Lock()
		stale := u.stopped || u.opID != opID || ctx.Err() != nil
		open := u.windowOpen
		host := u.host
		u.mu.Unlock()
		if stale {
			return
		}

		progMu.Lock()
		if total > 0 && downloaded >= total {
			first := !switchedInst
			switchedInst = true
			progMu.Unlock()
			if first {
				u.mu.Lock()
				if u.opID == opID && !u.stopped {
					u.progress = updateProgress{downloaded: total, total: total}
					u.view.phase = updatePhaseInstalling
					view = u.view
					open = u.windowOpen
					host = u.host
				} else {
					open = false
				}
				u.mu.Unlock()
				if open && host != nil {
					host.setProgress(updateProgress{downloaded: total, total: total})
					host.update(view)
				}
			}
			return
		}
		now := u.backend.now()
		emit := lastEmitTime.IsZero() ||
			downloaded-lastEmitSize >= updateProgressMinStep ||
			now.Sub(lastEmitTime) >= updateProgressMinGap
		if emit {
			lastEmitTime = now
			lastEmitSize = downloaded
		}
		progMu.Unlock()

		u.mu.Lock()
		if u.opID == opID && !u.stopped {
			u.progress = updateProgress{downloaded: downloaded, total: total}
		} else {
			emit = false
		}
		u.mu.Unlock()
		if emit && open && host != nil {
			host.setProgress(updateProgress{downloaded: downloaded, total: total})
		}
	})

	u.mu.Lock()
	if u.stopped || u.opID != opID || ctx.Err() != nil {
		if u.opID == opID {
			u.cancelOp = nil
		}
		u.mu.Unlock()
		cancel()
		u.schedule()
		return
	}
	u.cancelOp = nil
	showErr := !u.opSilent || u.windowOpen
	u.mu.Unlock()
	cancel()

	if err != nil {
		u.mu.Lock()
		u.installFailed = u.backend.now()
		if showErr {
			u.view = updateViewState{
				phase:        updatePhaseError,
				current:      current,
				version:      rel.version,
				notes:        rel.notes,
				autoDownload: u.state.AutomaticDownloads,
				errKind:      updateErrInstall,
				errDetail:    err.Error(),
			}
			u.windowOpen = true
		}
		view, prog, host := u.view, updateProgress{}, u.host
		u.mu.Unlock()
		if showErr && host != nil {
			host.show(view, prog, true)
		} else {
			u.schedule()
		}
		return
	}

	u.mu.Lock()
	u.installed = rel
	u.pending = rel
	u.installFailed = time.Time{}
	u.view = updateViewState{
		phase:        updatePhaseReady,
		current:      current,
		version:      rel.version,
		notes:        rel.notes,
		autoDownload: u.state.AutomaticDownloads,
	}
	showReady := !u.opSilent || u.windowOpen
	if showReady {
		u.windowOpen = true
	}
	view, prog, host = u.view, updateProgress{}, u.host
	u.mu.Unlock()

	u.updateState(func(*updatePersistedState) {
		u.available = rel.version
	})

	if showReady && host != nil {
		host.show(view, prog, !silent)
	}
}

func (u *updateService) SkipPending() {
	u.mu.Lock()
	rel := u.pending
	u.pending = nil
	u.windowOpen = false
	u.view.phase = updatePhaseIdle
	host := u.host
	u.mu.Unlock()

	if rel != nil {
		u.updateState(func(st *updatePersistedState) {
			st.SkippedVersion = rel.version
			u.available = ""
		})
	}
	if host != nil {
		host.close()
	}
	u.schedule()
}

func (u *updateService) Dismiss() {
	u.mu.Lock()
	var cancel context.CancelFunc
	if u.cancelOp != nil && u.view.phase != updatePhaseInstalling {
		cancel = u.cancelOp
		u.cancelOp = nil
		u.opID++
	}
	u.windowOpen = false
	if u.view.phase != updatePhaseInstalling {
		u.view.phase = updatePhaseIdle
	}
	host := u.host
	u.mu.Unlock()

	if cancel != nil {
		cancel()
	}
	if host != nil {
		host.close()
	}
	u.schedule()
}

func (u *updateService) onWindowClosed() {
	u.mu.Lock()
	var cancel context.CancelFunc
	if u.cancelOp != nil && u.view.phase != updatePhaseInstalling {
		cancel = u.cancelOp
		u.cancelOp = nil
		u.opID++
	}
	u.windowOpen = false
	if u.view.phase != updatePhaseInstalling {
		u.view.phase = updatePhaseIdle
	}
	u.mu.Unlock()

	if cancel != nil {
		cancel()
	}
	u.schedule()
}

func (u *updateService) Retry() {
	u.mu.Lock()
	kind := u.view.errKind
	rel := u.pending
	u.mu.Unlock()
	if kind == updateErrInstall && rel != nil {
		u.InstallPending()
		return
	}
	u.CheckForUpdates()
}

func (u *updateService) Relaunch() {
	if u.backend.relaunch != nil {
		u.backend.relaunch()
	}
}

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
	svc := newUpdateService(defaultUpdateBackend(), nil)
	if bootPrefs != nil && bootPrefs.loadErr[userScope] == nil {
		svc.syncTheme(themeSourceFor(bootPrefs.themes, bootPrefs.value(colorTheme, userScope)))
	}
	m.updater = svc
	m.checkUpdates = svc.CheckForUpdates
	m.setAutoCheck = svc.SetAutomaticChecks
	m.setAutoDownload = svc.SetAutomaticDownloads
	m.applyBootUpdaterPreferences(bootPrefs, svc.AutomaticChecks, svc.AutomaticDownloads)
	svc.onChange(func() {
		m.setAvailableUpdate(svc.AvailableVersion())
		m.syncUpdaterPreferences(svc.AutomaticChecks(), svc.AutomaticDownloads())
	})
	mygo.App.WhenReady(func() {
		go svc.start()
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
	}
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
