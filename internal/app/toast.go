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

var (
	toastBG            = themed("#f8f8f8", "#252526")
	toastBorder        = themed("#dcdcdc", "#3c3c3c")
	toastInfoColor     = themed("#1a85ff", "#3794ff")
	toastWarningColor  = themed("#bf8803", "#cca700")
	toastErrorColor    = themed("#e51400", "#f14c4c")
	toastSuccessColor  = green
	toastActionHover   = themed("#0258a8", "#026ec1")
	toastActionPressed = themed("#004c94", "#005fa3")
	toastShadow        = s.Shadow(
		s.BoxShadow{Y: 4, Blur: 16, Color: themed("#00000024", "#00000066")},
		s.BoxShadow{Y: 1, Blur: 4, Color: themed("#00000014", "#00000040")},
	)
	toastSuccessIcon = glyph(`<circle cx="12" cy="12" r="9"/><path d="m8.5 12.2 2.4 2.4 4.8-5.2"/>`)
)

func toastSeverity(kind string) (*ui.SVG, s.Color) {
	switch kind {
	case "error":
		return diagErrorIcon, toastErrorColor
	case "warning":
		return diagWarningIcon, toastWarningColor
	case "success":
		return toastSuccessIcon, toastSuccessColor
	default:
		return diagInfoIcon, toastInfoColor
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
			s.Background(toastBG),
			s.BorderWidth(1),
			s.BorderColor(toastBorder),
			s.TextColor(ink),
			s.FontSize(13),
			toastShadow,
		)

		severityIcon, severityColor := toastSeverity(t.Type)
		ui.Row().Style(s.Width(s.Fill), s.Align(s.Start), s.Gap(8)).Children(func() {
			icon(severityIcon, 16).Style(s.AlignSelf(s.Start), s.TextColor(severityColor), s.MarginTop(2))
			ui.Column().Style(flex, s.MinWidth(0), s.Gap(3)).Children(func() {
				if t.Title != "" {
					titleStyle := s.Of(s.Width(s.Fill), s.FontSize(13), s.TextColor(ink), s.FixedLineHeight(20))
					if t.Description != "" {
						titleStyle = s.Of(titleStyle, s.FontWeight(s.Medium), s.TextColor(bright))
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
					s.Hover(s.Background(hover), s.TextColor(bright)),
					s.Pressed(s.Background(themed("#d9d9d9", "#45454b"))),
				).
				Children(func() {
					icon(closeIcon, 12)
				})
		})

		if t.Action != "" {
			ui.Row().Style(fixedRow, s.Width(s.Fill), s.Justify(s.End), s.Gap(8), s.PaddingRight(2)).Children(func() {
				active := s.Background(toastActionHover)
				t.ActionButton().KeepFocus().FocusRingColor(blue).FocusRingOffset(1).
					Style(
						fixedRow, s.Height(24), s.Padding(0, 10), s.Radius(4), s.MaxWidth(s.Fill),
						s.Background(blue), s.TextColor(s.Hex("#ffffff")),
						s.FontSize(12), s.FontWeight(s.Medium), s.FixedLineHeight(16),
						s.Hover(active), s.Focused(active),
						s.Pressed(s.Background(toastActionPressed)),
					).
					Children(func() {
						ui.Text(t.Action).Style(single)
					})
			})
		}
	})
}
