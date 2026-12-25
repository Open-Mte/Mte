package app

import (
	"runtime"
	"strings"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/i18n"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"mte/internal/loc"
)

type confirmBody struct {
	message, detail string
	warning         bool
	dontAsk         *ui.Signal[bool]
}

type confirmation struct {
	body        func() confirmBody
	action      string
	accept      func()
	cancel      func() // Optional callback when dismissed via Cancel, Escape, or Close.
	disabled    func() bool
	discard     func() // Optional third action for unsaved documents.
	footerCheck *ui.Signal[bool]
	footerLabel string
}

// Keep the request as the single source of truth, whether it's a flag or a
// particular Git, replacement or history request. A stale click must never
// dismiss or approve a newer request.
func confirmDialog[T comparable](request *ui.Signal[T], build func(T) confirmation) {
	var zero T
	ui.DynamicOn(request.Get, func(value T) {
		if value == zero {
			return
		}
		finish := func(run func()) {
			if request.Peek() != value {
				return
			}
			request.Set(zero)
			if run != nil {
				run()
			}
		}
		// Ignore backdrop presses. Escape and the close button both cancel.
		visible := ui.NewSignal(true)
		ui.Watch(visible.Get, func(on, _ bool) {
			if !on && request.Peek() == value {
				visible.Set(true)
			}
		})
		ui.DialogBase(visible, func(back, panel ui.Element) {
			prompt := build(value)
			back.Style(s.Background(s.RGBA(0, 0, 0, .50)))
			prompt.render(panel, finish)
		})
	})
}

func (q confirmation) render(panel ui.Element, finish func(func())) {
	size := ui.Current().Size()
	cancel := func() { finish(q.cancel) }
	body := ui.NewMemo(q.body)
	panel.Role(ui.RoleAlertDialog).
		Label(func() string { return body.Get().message }).
		Description(func() string { return body.Get().detail }).
		OverlayShortcut(0, ui.KeyEscape, cancel).
		Style(s.Dynamic(func() s.Attr {
			window := size.Get()
			// VS Code's horizontal dialog has 480px of content, plus padding and border.
			return s.Of(s.Width(min(498, window.Width*.9)), s.MinHeight(min(93, window.Height*.9)), s.MaxHeight(window.Height*.9))
		}), s.Padding(8), s.Radius(12), s.Background(s.Palette.Inverse),
			s.BorderWidth(1), s.BorderColor(s.Palette.Border), s.TextColor(ink), s.FontSize(13),
			s.Shadow(s.BoxShadow{Blur: 20, Color: s.RGBA(0, 0, 0, .15)},
				s.BoxShadow{Blur: 8, Color: s.RGBA(0, 0, 0, .28)}))

	// Core Text scales fallback glyphs. Pick the Chinese face directly
	// so each full-width character occupies one em in the button row.
	if lang := i18n.Locale(); runtime.GOOS == "darwin" && (lang == "" || strings.HasPrefix(lang, "zh")) {
		panel.Style(s.Font("PingFang SC"))
	}

	ui.Row().Style(s.NoShrink(true), s.Height(24), s.Align(s.Start), s.Justify(s.End)).Children(func() {
		iconButton(confirmCloseIcon, loc.CloseDialog(), cancel).Style(s.Width(22), s.Height(22)).TabStop(false)
	})
	var checkbox ui.Element
	ui.Row().Style(fill, s.Padding(0, 8, 0, 12), s.Align(s.Start), s.Gap(12)).Children(func() {
		ui.DynamicOn(body.Get, func(text confirmBody) {
			if text.warning {
				icon(confirmWarningIcon, 24).Style(s.AlignSelf(s.Start), s.TextColor(s.Palette.Warning))
			} else {
				icon(confirmInfoIcon, 24).Style(s.AlignSelf(s.Start), s.TextColor(defaultPaletteFor(mygo.ThemeSystem).info))
			}
			ui.Column().Selectable().Style(s.MinWidth(0), s.MinHeight(0), s.AlignSelf(s.Stretch), s.Overflow(s.Scroll)).Children(func() {
				// A standalone question uses the detail style, without a separate heading.
				line := s.Of(s.Width(s.Fill), s.NoShrink(true), s.FixedLineHeight(20))
				if text.detail == "" {
					ui.Text(text.message).Role(ui.RoleStatus).Style(line, s.MinHeight(24))
				} else {
					// 22px is the minimum for the whole title. Wrapped lines
					// inherit the workbench line height (13px × 1.4).
					ui.Box().Style(s.Width(s.Fill), s.NoShrink(true), s.MinHeight(22), s.Justify(s.Center), s.MarginBottom(4)).Children(func() {
						ui.Text(text.message).Style(s.Width(s.Fill), s.FontSize(14), s.FontWeight(s.Semibold), s.FixedLineHeight(18.2))
					})
					ui.Text(text.detail).Style(line)
				}
				if text.dontAsk != nil {
					checkbox = confirmCheckbox(text.dontAsk)
				}
			})
		})
	})
	footerPadding := s.Padding(24, 4, 4, 67+4)
	if q.footerCheck != nil {
		footerPadding = s.Padding(24, 4, 4, 12)
	}
	// Keep the button bar on one line with the 67px leading inset and
	// 4px button margins used by the horizontal workbench dialog.
	ui.Row().Style(fixedRow, s.Justify(s.End), footerPadding, s.Gap(8)).Children(func() {
		if q.footerCheck != nil {
			label := q.footerLabel
			if label == "" {
				label = loc.DoNotRemindAgain()
			}
			checkbox = confirmFooterCheckbox(q.footerCheck, label)
			ui.Spacer()
		}
		q.buttons(panel, &checkbox, finish)
	})
}

func confirmFooterCheckbox(checked *ui.Signal[bool], label string) ui.Element {
	box := ui.CheckboxBase(checked).Label(label).FocusRing(false).
		Style(s.NoShrink(true), s.Align(s.Center), s.Gap(8))
	box.Children(func() {
		ui.Box().Style(
			s.Width(16), s.Height(16), s.Radius(4), s.Align(s.Center), s.Justify(s.Center),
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
	return box
}

func confirmCheckbox(checked *ui.Signal[bool]) ui.Element {
	label := loc.DoNotAskAgain()
	box := ui.CheckboxBase(checked).Label(label).FocusRing(false).
		Style(s.AlignSelf(s.Start), s.Align(s.Start), s.MarginTop(15), s.Gap(9))
	box.Children(func() {
		ui.Box().Style(s.Width(18), s.Height(18), s.Radius(3), s.Align(s.Center), s.Justify(s.Center),
			s.BorderWidth(1), s.BorderColor(func() s.Color {
				if box.Focused() {
					return blue
				}
				return s.Palette.Border
			}),
			s.Background(s.Palette.Surface)).Children(func() {
			ui.Show(checked.Get, func() { icon(confirmCheckIcon, 16) })
		})
		ui.Text(label).Style(single, s.FixedLineHeight(18.2))
	})
	return box
}

func (q confirmation) buttons(panel ui.Element, checkbox *ui.Element, finish func(func())) {
	type choice struct {
		label   string
		run     func()
		primary bool
	}
	accept := choice{q.action, q.accept, true}
	cancel := choice{label: loc.Cancel(), run: q.cancel}
	choices := []choice{accept}
	if q.discard != nil {
		choices = append(choices, choice{label: loc.FilesDontSave(), run: q.discard})
	}
	if runtime.GOOS == "windows" {
		choices = append(choices, cancel)
	} else {
		choices = append(choices[1:], cancel, accept)
	}

	visible := ui.FocusOptions{FocusVisible: true}
	buttons := make([]ui.Element, len(choices))
	for i, action := range choices {
		button := ui.ButtonBase().FocusRingColor(blue).FocusRingOffset(1).
			Style(s.Height(26), s.NoShrink(false), s.MinWidth(0), s.MaxWidth(s.Fill), s.Padding(0, 8), s.Radius(4), s.FontSize(12), s.FixedLineHeight(16),
				s.BorderWidth(1), s.BorderColor(s.Palette.Border), s.Disabled(s.Opacity(.5)))
		if action.primary {
			active := s.Background(s.Palette.AccentHover)
			button.Style(s.Background(blue), s.TextColor(s.Palette.AccentText), s.Hover(active), s.Focused(active))
			if q.disabled != nil {
				button.Disabled(q.disabled)
			}
		} else {
			active := s.Background(s.Palette.SurfaceHover)
			button.Style(s.Background(s.Palette.Surface), s.TextColor(ink),
				s.BorderColor(s.Palette.Border), s.Hover(active), s.Focused(active))
		}
		button.Children(func() { ui.Text(action.label).Style(single) })
		buttons[i] = button
		button.OnClick(func() {
			if !action.primary || q.disabled == nil || !q.disabled() {
				finish(action.run)
			}
		})
		// The first logical action keeps initial focus after platform ordering.
		if !action.primary {
			continue
		}
		if q.disabled == nil {
			button.Focus(visible)
		} else {
			// An asynchronous preflight starts with no default action. After it
			// finishes, respect focus the user has already moved to Cancel.
			panel.TabStop(false).FocusRing(false).Focus()
			ui.Watch(q.disabled, func(off, _ bool) {
				if !off && panel.Focused() {
					button.Focus(visible)
				}
			})
		}
	}

	// Follow visual order, including the optional checkbox, as Tab does.
	step := func(delta int) {
		var stops []ui.Element
		if checkbox.Valid() {
			stops = append(stops, *checkbox)
		}
		for i, b := range buttons {
			if !choices[i].primary || q.disabled == nil || !q.disabled() {
				stops = append(stops, b)
			}
		}
		for i, b := range stops {
			if b.Focused() {
				stops[(i+delta+len(stops))%len(stops)].Focus(visible)
				return
			}
		}
		if delta > 0 {
			stops[0].Focus(visible)
		} else {
			stops[len(stops)-1].Focus(visible)
		}
	}
	panel.OnShortcut(0, ui.KeyLeft, func() { step(-1) }).
		OnShortcut(0, ui.KeyRight, func() { step(1) })
}
