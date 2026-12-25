package app

import (
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/i18n"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"

	"mte/internal/loc"
)

type updateDialogActions struct {
	install         func()
	skip            func()
	dismiss         func()
	retry           func()
	relaunch        func()
	setAutoDownload func(bool)
}

type updateDialogModel struct {
	view     *ui.Signal[updateViewState]
	progress *ui.Signal[updateProgress]
	theme    *ui.Signal[mygo.ThemeSource]
	icon     *ui.Bitmap
	actions  updateDialogActions
	fit      func(height int)
}

type nativeUpdateWindow struct {
	svc *updateService

	mu      sync.Mutex
	win     *mygo.Window
	model   *updateDialogModel
	lastW   int
	lastH   int
	icon    *ui.Bitmap
	iconHit bool
}

func newNativeUpdateWindow(svc *updateService) *nativeUpdateWindow {
	return &nativeUpdateWindow{svc: svc}
}

func (w *nativeUpdateWindow) loadIcon() *ui.Bitmap {
	w.mu.Lock()
	if w.iconHit {
		icon := w.icon
		w.mu.Unlock()
		return icon
	}
	w.mu.Unlock()

	var bmp *ui.Bitmap
	if w.svc != nil && w.svc.backend.resourcesDir != nil {
		if dir, err := w.svc.backend.resourcesDir(); err == nil && dir != "" {
			if data, err := os.ReadFile(filepath.Join(dir, "icon.png")); err == nil {
				bmp, _ = ui.DecodeBitmap(data)
			}
		}
	}

	w.mu.Lock()
	w.icon = bmp
	w.iconHit = true
	w.mu.Unlock()
	return bmp
}

const (
	updatePadTop    = 18
	updatePadSide   = 20
	updatePadBottom = 16
	updateIconSize  = 40
	updateIconRad   = 9
	updateFootGap   = 14
	updateBtnHeight = 28
)

func updateWindowSize(v updateViewState) (width, height int) {
	switch v.phase {
	case updatePhaseAvailable:
		if strings.TrimSpace(v.notes) != "" {
			return 550, 456
		}
		return 520, 126
	case updatePhaseError:
		if strings.TrimSpace(v.errDetail) != "" {
			return 480, 232
		}
		return 420, 130
	case updatePhaseDownloading:
		return 430, 154
	case updatePhaseChecking, updatePhaseInstalling:
		return 430, 142
	case updatePhaseUnavailable:
		return 440, 148
	case updatePhaseReady:
		return 440, 136
	default:
		return 420, 130
	}
}

func (w *nativeUpdateWindow) show(view updateViewState, prog updateProgress, focus bool) {
	icon := w.loadIcon()
	themeMode := w.svc.themeSource()

	w.mu.Lock()
	win := w.win
	model := w.model
	if win != nil && !win.IsDestroyed() && model != nil {
		width, height := updateWindowSize(view)
		resize := width != w.lastW || height != w.lastH
		if resize {
			w.lastW, w.lastH = width, height
		}
		w.mu.Unlock()

		win.Update(func() {
			model.view.Set(view)
			model.progress.Set(prog)
			model.theme.Set(themeMode)
		})
		if resize {
			win.SetContentSize(width, height)
		}
		win.Restore()
		if focus {
			win.Show()
			win.Focus()
		} else {
			win.ShowInactive()
		}
		return
	}

	model = &updateDialogModel{
		view:     ui.NewSignal(view),
		progress: ui.NewSignal(prog),
		theme:    ui.NewSignal(themeMode),
		icon:     icon,
		actions: updateDialogActions{
			install:         w.svc.InstallPending,
			skip:            w.svc.SkipPending,
			dismiss:         w.svc.Dismiss,
			retry:           w.svc.Retry,
			relaunch:        w.svc.Relaunch,
			setAutoDownload: w.svc.SetAutomaticDownloads,
		},
		fit: func(h int) { go w.fitHeight(h) },
	}
	width, height := updateWindowSize(view)
	w.lastW, w.lastH = width, height
	w.model = model
	w.mu.Unlock()

	win = mygo.NewWindow(mygo.WindowOptions{
		Title:             loc.UpdateDialogTitle(),
		Width:             width,
		Height:            height,
		MinWidth:          400,
		MinHeight:         110,
		UseContentSize:    true,
		Hidden:            true,
		DisableResize:     true,
		DisableMaximize:   true,
		DisableFullScreen: true,
		CornerRadius:      10,
		BackgroundColor:   "light-dark(#f8f8f8, #181818)",
		Content:           ui.View(func() { updateDialogView(model) }),
	})
	win.SetMenu(mygo.NewMenu(nil))
	win.SetWindowButtonsTheme(themeMode)
	win.OnClosed(func() {
		w.mu.Lock()
		if w.win == win {
			w.win = nil
			w.model = nil
			w.lastW, w.lastH = 0, 0
		}
		w.mu.Unlock()
		w.svc.onWindowClosed()
	})

	w.mu.Lock()
	w.win = win
	w.mu.Unlock()

	win.Center()
	if focus {
		win.Show()
		win.Focus()
	} else {
		win.ShowInactive()
	}
}

func (w *nativeUpdateWindow) update(view updateViewState) {
	w.mu.Lock()
	win := w.win
	model := w.model
	if win == nil || win.IsDestroyed() || model == nil {
		w.mu.Unlock()
		return
	}
	width, height := updateWindowSize(view)
	resize := width != w.lastW || height != w.lastH
	if resize {
		w.lastW, w.lastH = width, height
	}
	w.mu.Unlock()

	win.Update(func() {
		model.view.Set(view)
	})
	if resize {
		win.SetContentSize(width, height)
		win.Center()
	}
}

func (w *nativeUpdateWindow) setProgress(prog updateProgress) {
	w.mu.Lock()
	win := w.win
	model := w.model
	w.mu.Unlock()
	if win == nil || win.IsDestroyed() || model == nil {
		return
	}
	win.Update(func() {
		model.progress.Set(prog)
	})
}

func (w *nativeUpdateWindow) setTheme(mode mygo.ThemeSource) {
	w.mu.Lock()
	win := w.win
	model := w.model
	w.mu.Unlock()
	if win == nil || win.IsDestroyed() || model == nil {
		return
	}
	win.SetWindowButtonsTheme(mode)
	win.Update(func() {
		model.theme.Set(mode)
	})
}

func (w *nativeUpdateWindow) setTitle(title string) {
	w.mu.Lock()
	win := w.win
	w.mu.Unlock()
	if win != nil && !win.IsDestroyed() {
		win.SetTitle(title)
	}
}

func (w *nativeUpdateWindow) fitHeight(height int) {
	height = min(max(height, 110), 480)
	w.mu.Lock()
	win := w.win
	width := w.lastW
	if win == nil || win.IsDestroyed() || width <= 0 || absInt(height-w.lastH) <= 2 {
		w.mu.Unlock()
		return
	}
	w.lastH = height
	w.mu.Unlock()
	win.SetContentSize(width, height)
}

func absInt(v int) int {
	if v < 0 {
		return -v
	}
	return v
}

func (w *nativeUpdateWindow) close() {
	w.mu.Lock()
	win := w.win
	w.win = nil
	w.model = nil
	w.lastW, w.lastH = 0, 0
	w.mu.Unlock()
	if win != nil && !win.IsDestroyed() {
		win.Close()
	}
}

func updateDialogView(m *updateDialogModel) {
	c := ui.Current()
	ui.Effect(func() {
		applyContextTheme(c, m.theme.Get())
	})

	ui.Shortcut(0, ui.KeyEscape, func() {
		v := m.view.Peek()
		if v.phase == updatePhaseInstalling {
			return
		}
		if m.actions.dismiss != nil {
			m.actions.dismiss()
		}
	})
	ui.Shortcut(0, ui.KeyEnter, func() {
		v := m.view.Peek()
		switch v.phase {
		case updatePhaseAvailable:
			if m.actions.install != nil {
				m.actions.install()
			}
		case updatePhaseReady:
			if m.actions.relaunch != nil {
				m.actions.relaunch()
			}
		case updatePhaseError:
			if m.actions.retry != nil {
				m.actions.retry()
			}
		case updatePhaseUpToDate, updatePhaseUnavailable:
			if m.actions.dismiss != nil {
				m.actions.dismiss()
			}
		}
	})

	root := ui.Column().Style(
		s.Width(s.Fill), s.Height(s.Fill),
		s.Padding(updatePadTop, updatePadSide, updatePadBottom, updatePadSide),
		s.Gap(updateFootGap),
		s.Background(s.Palette.Inverse), s.TextColor(ink), s.FontSize(13),
	)
	if lang := i18n.Locale(); runtime.GOOS == "darwin" && (lang == "" || strings.HasPrefix(lang, "zh")) {
		root.Style(s.Font("PingFang SC"))
	}

	layoutView := ui.NewMemo(func() updateViewState {
		v := m.view.Get()
		v.autoDownload = false
		return v
	})
	syncedAuto := m.view.Peek().autoDownload
	autoDownload := ui.NewSignal(syncedAuto)
	ui.Watch(func() bool { return m.view.Get().autoDownload }, func(on, prev bool) {
		if on != prev {
			syncedAuto = on
			if autoDownload.Peek() != on {
				autoDownload.Set(on)
			}
		}
	})
	ui.Watch(autoDownload.Get, func(on, prev bool) {
		if on != prev {
			if on == syncedAuto {
				return
			}
			syncedAuto = on
			if m.actions.setAutoDownload != nil {
				m.actions.setAutoDownload(on)
			}
		}
	})

	var bodyEl, footerEl ui.Element
	var lastFitted int
	root.Children(func() {
		ui.DynamicOn(layoutView.Get, func(v updateViewState) {
			lastFitted = 0
			updateDialogContent(c, m, v, autoDownload, &bodyEl, &footerEl)
		})
	})
	root.Draw(func(*ui.Painter, ui.Rect) {
		if m.fit == nil || !bodyEl.Valid() || !footerEl.Valid() {
			return
		}
		v := m.view.Peek()
		hasScrollArea := (v.phase == updatePhaseAvailable && strings.TrimSpace(v.notes) != "") ||
			(v.phase == updatePhaseError && strings.TrimSpace(v.errDetail) != "")
		if hasScrollArea {
			return
		}
		contentH := max(bodyEl.Bounds().H, float32(updateIconSize))
		want := int(contentH + footerEl.Bounds().H + updatePadTop + updateFootGap + updatePadBottom + 0.999)
		if want != lastFitted && want > 0 {
			lastFitted = want
			m.fit(want)
		}
	})
}

func updateDialogContent(c *ui.Context, m *updateDialogModel, v updateViewState, autoDownload *ui.Signal[bool], bodyRef, footerRef *ui.Element) {
	hasNotes := v.phase == updatePhaseAvailable && strings.TrimSpace(v.notes) != ""
	hasErrDetail := v.phase == updatePhaseError && strings.TrimSpace(v.errDetail) != ""
	expanded := hasNotes || hasErrDetail
	title, subtitle := updateDialogCopy(v)

	if expanded {
		ui.Row().Ref(bodyRef).Style(s.Width(s.Fill), s.NoShrink(true), s.Gap(12), s.Align(s.Center)).Children(func() {
			updateDialogIcon(m.icon, s.Center)
			ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(3)).Children(func() {
				ui.Row().Style(s.Width(s.Fill), s.NoShrink(true), s.Align(s.Center), s.Gap(8)).Children(func() {
					ui.Text(title).Style(
						s.Grow(1), s.MinWidth(0),
						s.FontSize(15), s.FontWeight(s.Semibold), s.TextColor(ink), s.FixedLineHeight(21),
					)
					if v.phase == updatePhaseAvailable {
						updateVersionBadge(v.current, v.version)
					}
				})
				if subtitle != "" {
					ui.Text(subtitle).Style(
						s.Width(s.Fill), s.NoShrink(true),
						s.FontSize(12.5), s.TextColor(muted), s.FixedLineHeight(18),
					)
				}
			})
		})

		if hasNotes {
			ui.ScrollView().Style(
				fill,
				s.Background(canvas),
				s.Radius(6),
				s.Padding(12, 16),
			).Children(func() {
				markdown.View(v.notes, &markdown.Options{
					Theme: updateReleaseNotesTheme(),
					OnLink: func(dest string) bool {
						if isExternalUpdateLink(dest) {
							c.OpenURL(dest)
						}
						return true
					},
				}).Style(s.Width(s.Fill))
			})
		} else if hasErrDetail {
			detail := strings.TrimSpace(v.errDetail)
			ui.ScrollView().Style(
				fill,
				s.Background(canvas),
				s.Radius(6),
				s.Padding(10, 12),
			).Children(func() {
				ui.Text(detail).Selectable().Style(
					s.Width(s.Fill), s.FontSize(12), s.TextColor(muted), s.FixedLineHeight(17),
				)
			})
		}

		ui.Row().Ref(footerRef).Style(fixedRow, s.Width(s.Fill), s.Gap(8)).Children(func() {
			updateDialogFooter(v, autoDownload, m.actions)
		})
		return
	}

	rowAlign := s.Start
	if v.phase == updatePhaseAvailable {
		rowAlign = s.Center
	}
	ui.Row().Style(fill, s.Gap(12), s.Align(rowAlign)).Children(func() {
		updateDialogIcon(m.icon, rowAlign)
		ui.Column().Ref(bodyRef).Style(s.Grow(1), s.MinWidth(0), s.Gap(3)).Children(func() {
			ui.Row().Style(s.Width(s.Fill), s.NoShrink(true), s.Align(s.Center), s.Gap(8)).Children(func() {
				ui.Text(title).Style(
					s.Grow(1), s.MinWidth(0),
					s.FontSize(15), s.FontWeight(s.Semibold), s.TextColor(ink), s.FixedLineHeight(21),
				)
				if v.phase == updatePhaseAvailable {
					updateVersionBadge(v.current, v.version)
				}
			})
			if subtitle != "" {
				ui.Text(subtitle).Style(
					s.Width(s.Fill), s.NoShrink(true),
					s.FontSize(12.5), s.TextColor(muted), s.FixedLineHeight(18),
				)
			}

			switch v.phase {
			case updatePhaseChecking:
				ui.Box().Style(s.Width(s.Fill), s.NoShrink(true), s.Padding(6, 0, 0, 0)).Children(func() {
					ui.ProgressBar(-1.0).Label(title).Style(s.Width(s.Fill), s.Height(6), s.Radius(3))
				})

			case updatePhaseDownloading:
				ui.Box().Style(s.Width(s.Fill), s.NoShrink(true), s.Padding(6, 0, 0, 0)).Children(func() {
					ui.ProgressBar(func() float64 {
						p := m.progress.Get()
						if p.total <= 0 {
							return -1
						}
						return float64(p.downloaded) / float64(p.total)
					}).Label(title).Style(s.Width(s.Fill), s.Height(6), s.Radius(3))
				})
				ui.Text(func() string {
					p := m.progress.Get()
					return formatDownloadProgress(p.downloaded, p.total)
				}).Style(s.Width(s.Fill), s.NoShrink(true), s.FontSize(12), s.TextColor(muted), s.FixedLineHeight(17))

			case updatePhaseInstalling:
				ui.Box().Style(s.Width(s.Fill), s.NoShrink(true), s.Padding(6, 0, 0, 0)).Children(func() {
					ui.ProgressBar(-1.0).Label(title).Style(s.Width(s.Fill), s.Height(6), s.Radius(3))
				})
			}
		})
	})

	ui.Row().Ref(footerRef).Style(fixedRow, s.Width(s.Fill), s.Gap(8)).Children(func() {
		updateDialogFooter(v, autoDownload, m.actions)
	})
}

func updateVersionBadge(currentRaw, latestRaw string) {
	current := formatUpdateVersion(currentRaw)
	latest := formatUpdateVersion(latestRaw)
	if latest == "" {
		return
	}
	ui.Row().Style(
		fixedRow, s.Gap(5), s.Padding(2, 8), s.Radius(5),
		s.Background(canvas), s.BorderWidth(1), s.BorderColor(s.Palette.Border),
	).Children(func() {
		if current != "" && current != latest {
			ui.Text(current).Style(single, s.FontSize(11.5), s.TextColor(muted), s.FixedLineHeight(16))
			ui.Text("→").Style(single, s.FontSize(11), s.TextColor(muted), s.FixedLineHeight(16))
		}
		ui.Text(latest).Style(single, s.FontSize(11.5), s.FontWeight(s.Semibold), s.TextColor(blue), s.FixedLineHeight(16))
	})
}

func updateReleaseNotesTheme() *markdown.Theme {
	th := &markdown.Theme{
		FontSize:          12.5,
		LineHeight:        1.55,
		Text:              ink,
		Muted:             muted,
		Link:              blue,
		Strong:            ink,
		StrongWeight:      s.Semibold,
		Code:              ink,
		CodeBackground:    s.Palette.Text.Alpha(0.08),
		CodeSize:          0.9,
		InlineCodePadding: 0.25,
		BlockSpacing:      0.65,
		ItemSpacing:       0.3,
		ListIndent:        1.3,
		Rule:              s.Palette.Border,
		Headings: [6]markdown.HeadingStyle{
			{Size: 1.24, Weight: s.Semibold, Color: ink, Top: 0.85, Bottom: 0.4},
			{Size: 1.12, Weight: s.Semibold, Color: ink, Top: 0.95, Bottom: 0.4},
			{Size: 1.0, Weight: s.Semibold, Color: ink, Top: 0.8, Bottom: 0.35},
			{Size: 0.96, Weight: s.Semibold, Color: ink, Top: 0.65, Bottom: 0.25},
			{Size: 0.92, Weight: s.Semibold, Color: muted, Top: 0.55, Bottom: 0.2},
			{Size: 0.9, Weight: s.Semibold, Color: muted, Top: 0.5, Bottom: 0.2},
		},
	}
	if lang := i18n.Locale(); runtime.GOOS == "darwin" && (lang == "" || strings.HasPrefix(lang, "zh")) {
		th.Font = "PingFang SC"
	}
	return th
}

func updateDialogIcon(bmp *ui.Bitmap, align s.Alignment) {
	if bmp != nil {
		ui.Image(bmp).Style(s.Width(updateIconSize), s.Height(updateIconSize), s.Radius(updateIconRad), s.NoShrink(true), s.AlignSelf(align))
		return
	}
	ui.Box().Style(
		s.Width(updateIconSize), s.Height(updateIconSize), s.Radius(updateIconRad), s.NoShrink(true), s.AlignSelf(align),
		s.Background(blue), s.Align(s.Center), s.Justify(s.Center),
	).Children(func() {
		icon(appIcon, 22).Style(s.TextColor(s.Hex("#ffffff")))
	})
}

func updateAutoDownloadCheckbox(checked *ui.Signal[bool]) {
	label := loc.UpdateAutoDownload()
	box := ui.CheckboxBase(checked).Label(label).FocusRing(false).
		Style(s.NoShrink(true), s.Align(s.Center), s.Gap(8))
	box.Children(func() {
		ui.Box().Style(
			s.Width(15), s.Height(15), s.Radius(4), s.Align(s.Center), s.Justify(s.Center),
			s.BorderWidth(1),
			s.BorderColor(func() s.Color {
				if box.Focused() || checked.Get() {
					return blue
				}
				return s.Palette.Border
			}),
			s.Background(func() s.Color {
				if checked.Get() {
					return blue
				}
				return s.Palette.Surface
			}),
		).Children(func() {
			ui.Show(checked.Get, func() {
				icon(confirmCheckIcon, 12).Style(s.TextColor(s.Palette.AccentText))
			})
		})
		ui.Text(label).Style(single, s.FontSize(12), s.TextColor(muted), s.FixedLineHeight(18))
	})
}

type updateButtonKind int

const (
	updateButtonSecondary updateButtonKind = iota
	updateButtonPrimary
)

func updateDialogFooter(v updateViewState, autoDownload *ui.Signal[bool], actions updateDialogActions) {
	switch v.phase {
	case updatePhaseChecking, updatePhaseDownloading:
		ui.Spacer()
		updateDialogButton(loc.Cancel(), updateButtonSecondary, false, actions.dismiss)

	case updatePhaseInstalling:
		ui.Spacer()
		updateDialogButton(loc.Cancel(), updateButtonSecondary, true, nil)

	case updatePhaseUpToDate, updatePhaseUnavailable:
		ui.Spacer()
		updateDialogButton(loc.UpdateOK(), updateButtonPrimary, false, actions.dismiss)

	case updatePhaseAvailable:
		updateAutoDownloadCheckbox(autoDownload)
		ui.Spacer()
		updateDialogButton(loc.UpdateSkipVersion(), updateButtonSecondary, false, actions.skip)
		updateDialogButton(loc.UpdateInstall(), updateButtonPrimary, false, actions.install)

	case updatePhaseReady:
		ui.Spacer()
		updateDialogButton(loc.UpdateRelaunchLater(), updateButtonSecondary, false, actions.dismiss)
		updateDialogButton(loc.UpdateRelaunchNow(), updateButtonPrimary, false, actions.relaunch)

	case updatePhaseError:
		ui.Spacer()
		updateDialogButton(loc.Close(), updateButtonSecondary, false, actions.dismiss)
		updateDialogButton(loc.UpdateRetry(), updateButtonPrimary, false, actions.retry)
	}
}

func updateDialogButton(label string, kind updateButtonKind, disabled bool, onClick func()) ui.Element {
	btn := ui.ButtonBase().Label(label).FocusRingColor(blue).FocusRingOffset(1).
		Style(
			s.Height(updateBtnHeight), s.NoShrink(true), s.MinWidth(64), s.Padding(0, 14), s.Radius(5),
			s.FontSize(12.5), s.FontWeight(s.Medium), s.FixedLineHeight(16),
			s.Disabled(s.Opacity(.5)),
		)
	if kind == updateButtonPrimary {
		active := s.Background(s.Palette.AccentHover)
		btn.Style(
			s.Background(blue), s.TextColor(s.Palette.AccentText),
			s.BorderWidth(0),
			s.Hover(active), s.Focused(active),
			s.Pressed(s.Background(s.Palette.AccentPressed)),
		)
	} else {
		active := s.Background(s.Palette.SurfaceHover)
		btn.Style(
			s.Background(s.Palette.Surface), s.TextColor(ink),
			s.BorderWidth(1), s.BorderColor(s.Palette.Border),
			s.Hover(active), s.Focused(active),
			s.Pressed(s.Background(s.Palette.SurfacePressed)),
		)
	}
	btn.Disabled(disabled).Children(func() {
		ui.Text(label).Style(single)
	})
	if onClick != nil {
		btn.OnClick(onClick)
	}
	if kind == updateButtonPrimary && !disabled {
		btn.Focus(ui.FocusOptions{FocusVisible: false})
	}
	return btn
}

func updateDialogCopy(v updateViewState) (title, subtitle string) {
	current := formatUpdateVersion(v.current)
	latest := formatUpdateVersion(v.version)
	switch v.phase {
	case updatePhaseChecking:
		if current != "" {
			return loc.UpdateCheckingTitle(), loc.UpdateCheckingDetail(current)
		}
		return loc.UpdateCheckingTitle(), ""
	case updatePhaseUpToDate:
		if current != "" {
			return loc.UpdateUpToDateTitle(), loc.UpdateUpToDateDetail(current)
		}
		return loc.UpdateUpToDateTitle(), ""
	case updatePhaseUnavailable:
		return loc.UpdateUnavailableTitle(), loc.UpdateUnavailableDetail()
	case updatePhaseAvailable:
		return loc.UpdateAvailableTitle(), ""
	case updatePhaseDownloading:
		return loc.UpdateDownloadingTitle(), loc.UpdateDownloadingDetail(latest)
	case updatePhaseInstalling:
		return loc.UpdateInstallingTitle(), loc.UpdateInstallingDetail(latest)
	case updatePhaseReady:
		return loc.UpdateReadyTitle(), loc.UpdateReadyDetail(latest)
	case updatePhaseError:
		if v.errKind == updateErrInstall {
			return loc.UpdateInstallFailedTitle(), ""
		}
		return loc.UpdateCheckFailedTitle(), ""
	default:
		return loc.UpdateDialogTitle(), ""
	}
}

func formatDownloadProgress(downloaded, total int64) string {
	if total <= 0 {
		if downloaded <= 0 {
			return ""
		}
		return formatByteSize(downloaded)
	}
	clamped := min(max(downloaded, 0), total)
	percent := int(clamped * 100 / total)
	return loc.UpdateDownloadingProgress(formatByteSize(clamped), formatByteSize(total), strconv.Itoa(percent))
}

func formatByteSize(n int64) string {
	if n < 0 {
		n = 0
	}
	const (
		kb = 1024
		mb = 1024 * kb
		gb = 1024 * mb
	)
	switch {
	case n >= gb:
		return fmt.Sprintf("%.2f GB", float64(n)/float64(gb))
	case n >= mb:
		return fmt.Sprintf("%.1f MB", float64(n)/float64(mb))
	case n >= kb:
		return fmt.Sprintf("%.0f KB", float64(n)/float64(kb))
	default:
		return fmt.Sprintf("%d B", n)
	}
}

func isExternalUpdateLink(dest string) bool {
	u, err := url.Parse(strings.TrimSpace(dest))
	if err != nil {
		return false
	}
	scheme := strings.ToLower(u.Scheme)
	return (scheme == "http" || scheme == "https") && u.Host != ""
}
