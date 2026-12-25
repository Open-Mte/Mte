package app

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"mte/internal/loc"
)

const (
	toastWidth        float32 = 420
	toastRightInset   float32 = 10
	toastBottomOffset float32 = 33 // 25px status bar + 8px gap
)

type toastSecondaryAction struct {
	label string
	run   func()
}

type toastActionSet struct {
	actions []toastSecondaryAction
}

func (a *app) addToastWithActions(c *ui.Context, t ui.Toast, secondary ...toastSecondaryAction) string {
	if len(secondary) > 0 && t.ID != "" {
		if a.toastActions == nil {
			a.toastActions = make(map[string]*toastActionSet)
		}
		entry := &toastActionSet{actions: secondary}
		a.toastActions[t.ID] = entry
		prevClose := t.OnClose
		id := t.ID
		t.OnClose = func() {
			if a.toastActions[id] == entry {
				delete(a.toastActions, id)
			}
			if prevClose != nil {
				prevClose()
			}
		}
	}
	return c.AddToast(t)
}

func (a *app) toastSeverity(kind string) (uiIcon, func() s.Color) {
	switch kind {
	case "error":
		return diagErrorIcon, func() s.Color { return s.Palette.Danger }
	case "warning":
		return diagWarningIcon, func() s.Color { return s.Palette.Warning }
	case "success":
		return toastSuccessIcon, func() s.Color { return s.Palette.Success }
	default:
		return diagInfoIcon, a.themeColor(tpInfo)
	}
}

func (a *app) toastViewport() {
	size := ui.Current().Size()
	ui.ToastViewportBase(func(v ui.Element) {
		v.Style(
			s.Position(s.Absolute),
			s.Right(toastRightInset),
			s.Bottom(toastBottomOffset),
			s.Gap(8),
			s.Align(s.End),
		)
	}, func(t ui.ToastParts) {
		t.Root.KeepFocus().Style(
			s.Dynamic(func() s.Attr {
				w := size.Get().Width
				if w <= 0 {
					return s.Width(toastWidth)
				}
				return s.Width(min(toastWidth, max(0, w-2*toastRightInset)))
			}),
			s.Padding(10, 8, 10, 12),
			s.Gap(8),
			s.Radius(6),
			s.Overflow(s.Clip),
			a.themeStyle(tpToastPanel),
			s.TextColor(ink),
			s.FontSize(13),
		)

		severityIcon, severityColor := a.toastSeverity(t.Type)
		ui.Row().Style(s.Width(s.Fill), s.Align(s.Start), s.Gap(8)).Children(func() {
			icon(severityIcon, 16).Style(s.AlignSelf(s.Start), s.TextColor(severityColor), s.MarginTop(2))
			ui.Column().Style(flex, s.MinWidth(0), s.Gap(3)).Children(func() {
				if t.Title != "" {
					titleStyle := s.Of(s.Width(s.Fill), s.FontSize(13), s.TextColor(ink), s.FixedLineHeight(20))
					if t.Description != "" {
						titleStyle = s.Of(titleStyle, s.FontWeight(s.Medium), a.fg(tpBright))
					}
					ui.Text(t.Title).Style(titleStyle)
				}
				if t.Description != "" {
					ui.Text(t.Description).Style(
						s.Width(s.Fill),
						s.FontSize(12),
						s.TextColor(muted),
						s.FixedLineHeight(17),
					)
				}
			})
			t.CloseButton().Label(loc.Close()).Tooltip(loc.Close()).KeepFocus().
				Style(
					fixedRow, s.Width(20), s.Height(20), s.Justify(s.Center), s.Radius(4),
					s.TextColor(muted),
					s.Hover(s.Background(s.Palette.SurfaceHover), s.TextColor(ink)),
					s.Pressed(s.Background(s.Palette.SurfacePressed)),
				).
				Children(func() {
					icon(closeIcon, 12)
				})
		})

		var extras []toastSecondaryAction
		if entry := a.toastActions[t.ID]; entry != nil {
			extras = entry.actions
		}
		if t.Action != "" || len(extras) > 0 {
			ui.Row().Style(fixedRow, s.Width(s.Fill), s.Justify(s.End), s.Gap(8), s.PaddingRight(2)).Children(func() {
				for _, extra := range extras {
					action := extra
					active := s.Background(s.Palette.SurfaceHover)
					ui.ButtonBase().Label(action.label).KeepFocus().FocusRingColor(blue).FocusRingOffset(1).
						Style(
							fixedRow, s.Height(24), s.Padding(0, 10), s.Radius(4), s.MaxWidth(s.Fill),
							s.Background(s.Palette.Surface), s.TextColor(ink),
							s.BorderWidth(1), s.BorderColor(s.Palette.Border),
							s.FontSize(12), s.FontWeight(s.Medium), s.FixedLineHeight(16),
							s.Hover(active), s.Focused(active),
							s.Pressed(s.Background(s.Palette.SurfacePressed)),
						).
						OnClick(func() {
							t.Dismiss()
							if action.run != nil {
								action.run()
							}
						}).
						Children(func() {
							ui.Text(action.label).Style(single)
						})
				}
				if t.Action != "" {
					active := s.Background(s.Palette.AccentHover)
					t.ActionButton().KeepFocus().FocusRingColor(blue).FocusRingOffset(1).
						Style(
							fixedRow, s.Height(24), s.Padding(0, 10), s.Radius(4), s.MaxWidth(s.Fill),
							s.Background(blue), s.TextColor(s.Palette.AccentText),
							s.FontSize(12), s.FontWeight(s.Medium), s.FixedLineHeight(16),
							s.Hover(active), s.Focused(active),
							s.Pressed(s.Background(s.Palette.AccentPressed)),
						).
						Children(func() {
							ui.Text(t.Action).Style(single)
						})
				}
			})
		}
	})
}
