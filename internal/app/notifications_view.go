package app

import (
	"strconv"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"mte/internal/loc"
)

const (
	toastWidth                float32 = 420
	notificationCenterWidth   float32 = 450
	toastRightInset           float32 = 10
	toastBottomOffset         float32 = 33 // 25px status bar + 8px gap
	notificationCenterMaxList float32 = 420
)

func (a *app) notificationSeverityVisual(sev notificationSeverity) (uiIcon, func() s.Color) {
	switch sev {
	case notificationError:
		return diagErrorIcon, a.themeColor(tpNotificationErrorFG)
	case notificationWarning:
		return diagWarningIcon, a.themeColor(tpNotificationWarningFG)
	case notificationSuccess:
		return toastSuccessIcon, func() s.Color { return s.Palette.Success }
	default:
		return diagInfoIcon, a.themeColor(tpNotificationInfoFG)
	}
}

func (a *app) statusNotifications() {
	a.statusNotificationsFor(nil)
}

func (a *app) statusNotificationsFor(host *auxWindow) {
	svc := a.ensureNotifications()
	tooltip := func() string {
		dnd := svc.doNotDisturb.Get()
		unread := svc.unreadCount.Get()
		total := len(svc.items.Get())
		switch {
		case dnd && unread > 0:
			return loc.NotificationsDoNotDisturbUnread(strconv.Itoa(unread))
		case dnd:
			return loc.NotificationsDoNotDisturb()
		case unread > 0:
			return loc.NotificationsUnread(strconv.Itoa(unread))
		case total > 0:
			return loc.NotificationsCount(strconv.Itoa(total))
		default:
			return loc.NotificationsNone()
		}
	}
	bell := ui.ButtonBase().Style(a.themeStyle(tpStatusAction), s.Padding(0, 6, 1, 6)).
		Label(loc.Notifications()).Tooltip(tooltip).KeepFocus().
		OnClick(func() { svc.toggleCenter(host) }).
		Children(func() {
			ui.Icon(func() *ui.SVG {
				dnd := svc.doNotDisturb.Get()
				unread := svc.unreadCount.Get() > 0
				switch {
				case dnd && unread:
					return bellSlashDotIcon.svg()
				case dnd:
					return bellSlashIcon.svg()
				case unread:
					return bellDotIcon.svg()
				default:
					return bellIcon.svg()
				}
			}).Style(s.Width(14), s.Height(14), s.NoShrink(true))
		})
	a.notificationCenterPopover(bell, host)
}

func (a *app) notificationCenterPopover(anchor ui.Element, host *auxWindow) {
	svc := a.ensureNotifications()
	size := ui.Current().Size()
	wantOpen := func() bool {
		return svc.centerOpen.Get() && svc.centerHost.Get() == host
	}
	open := ui.NewSignal(svc.centerOpen.Peek() && svc.centerHost.Peek() == host)
	ui.Watch(wantOpen, func(on, _ bool) {
		if open.Peek() != on {
			open.Set(on)
		}
	})
	ui.Watch(open.Get, func(on, was bool) {
		if !on && was && svc.centerOpen.Peek() && svc.centerHost.Peek() == host {
			svc.closeCenter()
		}
	})

	ui.PopoverBase(anchor, open, func(panel ui.Element) {
		panel.Label(loc.Notifications()).KeepFocus().Style(
			s.Dynamic(func() s.Attr {
				w := size.Get().Width
				if w <= 0 {
					return s.Width(notificationCenterWidth)
				}
				return s.Width(min(notificationCenterWidth, max(0, w-2*toastRightInset)))
			}),
			s.Radius(6),
			s.Overflow(s.Clip),
			a.themeStyle(tpToastPanel),
			s.FontSize(13),
		).OnKey(func(k ui.KeyEvent) bool {
			if k.Mods != 0 {
				return false
			}
			switch k.Key {
			case ui.KeyDown:
				svc.selectRelative(1)
				return true
			case ui.KeyUp:
				svc.selectRelative(-1)
				return true
			case ui.KeyEnter, ui.KeySpace:
				svc.toggleSelectedExpanded()
				return true
			case ui.KeyDelete, ui.KeyBackspace:
				svc.dismissSelected()
				return true
			}
			return false
		})

		a.notificationCenterHeader(svc)

		ui.Show(func() bool { return len(svc.items.Get()) > 0 }, func() {
			ui.Column().Style(
				s.Width(s.Fill),
				s.Dynamic(func() s.Attr {
					h := size.Get().Height
					maxH := notificationCenterMaxList
					if h > 0 {
						maxH = min(notificationCenterMaxList, max(120, h-110))
					}
					return s.MaxHeight(maxH)
				}),
				s.Overflow(s.Scroll),
			).Children(func() {
				ui.For(svc.items, func(it *notificationItem) string { return it.id }, func(it *notificationItem) {
					a.notificationRowView(it, false)
				})
			})
		})
	}, ui.Placement{Side: ui.SideTop, Align: s.End, Offset: 8})
}

func (a *app) notificationCenterHeader(svc *notificationService) {
	headerBtn := s.Of(
		fixedRow, s.Width(22), s.Height(22), s.Justify(s.Center), s.Radius(4),
		s.TextColor(muted),
		a.themeStyle(tpToolbarHover),
		a.themeStyle(tpHoverBright),
		s.Disabled(s.Opacity(0.38)),
	)
	ui.Row().Style(
		fixedRow, s.Width(s.Fill), s.Height(35), s.Padding(0, 10, 0, 14), s.Gap(4),
		a.bg(tpNotificationHeaderBG), a.fg(tpNotificationHeaderFG),
		a.border(tpNotificationDivider),
		s.When(func() bool { return len(svc.items.Get()) > 0 }, s.BorderWidth(0, 0, 1, 0)),
	).Children(func() {
		ui.Text(func() string {
			if len(svc.items.Get()) == 0 {
				return loc.NotificationsEmpty()
			}
			return loc.Notifications()
		}).Style(single, s.FontSize(12), a.fg(tpNotificationHeaderFG))

		ui.Show(svc.doNotDisturb.Get, func() {
			ui.Text("· "+loc.NotificationsDoNotDisturbBadge()).Style(single, s.FontSize(11), s.TextColor(muted))
		})

		ui.Box().Style(flex)

		ui.ButtonBase().Label(loc.NotificationsClearAll()).Tooltip(loc.NotificationsClearAll()).KeepFocus().
			Disabled(func() bool { return len(svc.items.Get()) == 0 }).
			Style(headerBtn).
			OnClick(svc.clearAll).
			Children(func() {
				icon(clearResultsIcon, 15)
			})

		ui.ButtonBase().
			Label(loc.NotificationsToggleDoNotDisturb()).
			Tooltip(func() string {
				if svc.doNotDisturb.Get() {
					return loc.NotificationsDisableDoNotDisturb()
				}
				return loc.NotificationsEnableDoNotDisturb()
			}).
			KeepFocus().
			Style(headerBtn, a.whenTheme(svc.doNotDisturb.Get, tpTitleMenuOpen)).
			OnClick(svc.toggleDoNotDisturb).
			Children(func() {
				icon(bellSlashIcon, 15)
			})

		ui.ButtonBase().Label(loc.NotificationsHide()).Tooltip(loc.NotificationsHide()).KeepFocus().
			Style(headerBtn).
			OnClick(svc.closeCenter).
			Children(func() {
				icon(downIcon, 15)
			})
	})
}

func (a *app) notificationsToastsOverlay() {
	a.notificationsToastsOverlayFor(nil)
}

func (a *app) notificationsToastsOverlayFor(host *auxWindow) {
	svc := a.ensureNotifications()
	size := ui.Current().Size()
	ui.Show(func() bool {
		return !svc.centerOpen.Get() && len(svc.toasts.Get()) > 0 && svc.toastHost.Get() == host
	}, func() {
		ui.Overlay(func() {
			ui.Column().Style(
				s.Position(s.Absolute),
				s.Right(toastRightInset),
				s.Bottom(toastBottomOffset),
				s.Gap(8),
				s.Align(s.End),
			).OnHover(svc.setToastHover).Children(func() {
				ui.For(svc.toasts, func(it *notificationItem) string { return it.id }, func(it *notificationItem) {
					a.notificationToastCard(it, size)
				})
			})
		})
	})
}

func (a *app) notificationToastCard(it *notificationItem, size ui.Reader[ui.Size]) {
	svc := a.ensureNotifications()
	ui.Column().Role(ui.RoleStatus).Label(it.title).KeepFocus().Style(
		s.Dynamic(func() s.Attr {
			w := size.Get().Width
			if w <= 0 {
				return s.Width(toastWidth)
			}
			return s.Width(min(toastWidth, max(0, w-2*toastRightInset)))
		}),
		s.Radius(6),
		s.Overflow(s.Clip),
		a.themeStyle(tpToastPanel),
		s.FontSize(13),
	).OnKey(func(k ui.KeyEvent) bool {
		if k.Key == ui.KeyEscape && k.Mods == 0 {
			svc.dismiss(it.id)
			return true
		}
		return false
	}).Children(func() {
		a.notificationRowView(it, true)
	})
}

func (a *app) notificationRowView(it *notificationItem, isToast bool) {
	svc := a.ensureNotifications()
	sevIcon, sevColor := a.notificationSeverityVisual(it.severity)

	rowStyle := s.Of(s.Width(s.Fill), s.Padding(12, 12, 12, 14), s.Gap(10))
	if !isToast {
		rowStyle = s.Of(
			rowStyle,
			a.themeStyle(tpHoverBG),
			s.Dynamic(func() s.Attr {
				items := svc.items.Get()
				n := len(items)
				isFirst := n > 0 && items[0].id == it.id
				isLast := n > 0 && items[n-1].id == it.id
				selected := svc.selectedID.Get() == it.id
				p := a.currentPalette()
				var attrs []s.Attr
				if isLast {
					attrs = append(attrs, s.Radius(0, 0, 5, 5))
				}
				if selected {
					attrs = append(attrs,
						s.BorderWidth(1),
						s.BorderColor(s.Palette.Focus),
						s.Padding(11, 11, 11, 13),
					)
				} else if !isFirst {
					attrs = append(attrs,
						s.BorderWidth(1, 0, 0, 0),
						s.BorderColor(p.notificationDivider),
						s.Padding(11, 12, 12, 14),
					)
				}
				return s.Of(attrs...)
			}),
		)
	}

	row := ui.Column().Style(rowStyle).ContextMenu(func(m *ui.Menu) {
		a.stylePopupMenu(m)
		m.Item(loc.NotificationsCopyText()).OnClick(func() {
			ui.Current().WriteClipboard(it.copyText())
		})
		if it.source != "" {
			src := it.source
			if svc.isSourceSilenced(src) {
				m.Item(loc.NotificationsUnsilenceSource(src)).OnClick(func() {
					svc.toggleSourceSilenced(src)
				})
			} else {
				m.Item(loc.NotificationsSilenceSource(src)).OnClick(func() {
					svc.toggleSourceSilenced(src)
				})
			}
		}
		m.Separator()
		m.Item(loc.Close()).OnClick(func() { svc.dismiss(it.id) })
	})
	if !isToast {
		row.OnPointer(func(ev ui.PointerEvent) {
			if ev.Kind == ui.PointerPress && ev.Button == 0 {
				svc.selectedID.Set(it.id)
			}
		})
	}

	itemIconBtn := s.Of(
		fixedRow, s.Width(22), s.Height(22), s.Justify(s.Center), s.Radius(4),
		s.TextColor(muted),
		s.Hover(s.Background(s.Palette.SurfaceHover), s.TextColor(ink)),
		s.Pressed(s.Background(s.Palette.SurfacePressed)),
	)

	row.Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Align(s.Start), s.Gap(10)).Children(func() {
			icon(sevIcon, 17).Style(s.AlignSelf(s.Start), s.TextColor(sevColor), s.MarginTop(2))

			ui.Column().Style(flex, s.MinWidth(0), s.Gap(4)).Children(func() {
				toggleable := it.canToggleExpand()
				ui.Show(func() bool { return !toggleable || it.expanded.Get() }, func() {
					titleStyle := s.Of(s.Width(s.Fill), s.FontSize(13), a.fg(tpNotificationFG), s.FixedLineHeight(20))
					if it.description != "" {
						titleStyle = s.Of(titleStyle, s.FontWeight(s.Medium), a.fg(tpBright))
					}
					ui.Text(it.title).Style(titleStyle)
					if it.description != "" {
						ui.Text(it.description).Style(
							s.Width(s.Fill),
							s.FontSize(12),
							s.TextColor(muted),
							s.FixedLineHeight(18),
						)
					}
				}, func() {
					ui.Text(it.title).Style(single, s.Width(s.Fill), s.FontSize(13), a.fg(tpNotificationFG), s.FixedLineHeight(20))
				})
			})

			ui.Row().Style(fixedRow, s.AlignSelf(s.Start), s.Gap(4)).Children(func() {
				if it.source != "" {
					gear := ui.ButtonBase().
						Label(loc.NotificationsManage()).
						Tooltip(loc.NotificationsManage()).
						KeepFocus().
						Style(itemIconBtn).
						PopoverMenuButton(func(m *ui.Menu) {
							if it.source != "" {
								src := it.source
								if svc.isSourceSilenced(src) {
									m.Item(loc.NotificationsUnsilenceSource(src)).OnClick(func() {
										svc.toggleSourceSilenced(src)
									})
								} else {
									m.Item(loc.NotificationsSilenceSource(src)).OnClick(func() {
										svc.toggleSourceSilenced(src)
									})
								}
							}
							for _, ma := range it.manageActions {
								act := ma
								m.Item(act.Label).OnClick(func() { svc.runAction(it, act) })
							}
							m.Separator()
							m.Item(loc.NotificationsCopyText()).OnClick(func() {
								ui.Current().WriteClipboard(it.copyText())
							})
						}, ui.PopoverMenuButtonOptions{
							Placement: ui.Placement{Side: ui.SideBottom, Align: s.End, Offset: 2, SwallowOutside: true},
							Panel:     titleMenuPanelStyle,
							Item:      titleMenuItemStyle,
							Separator: titleMenuSepStyle,
						})
					if isToast {
						gear.OnFocus(func(in bool) { svc.setToastFocus(it, in) })
					}
					gear.Children(func() {
						icon(manageIcon, 14)
					})
				}

				if it.canToggleExpand() {
					expBtn := ui.ButtonBase().
						Label(func() string {
							if it.expanded.Get() {
								return loc.NotificationsCollapse()
							}
							return loc.NotificationsExpand()
						}).
						Tooltip(func() string {
							if it.expanded.Get() {
								return loc.NotificationsCollapse()
							}
							return loc.NotificationsExpand()
						}).
						KeepFocus().
						Style(itemIconBtn).
						OnClick(func() { it.expanded.Set(!it.expanded.Peek()) })
					if isToast {
						expBtn.OnFocus(func(in bool) { svc.setToastFocus(it, in) })
					}
					expBtn.Children(func() {
						ui.Icon(func() *ui.SVG {
							if it.expanded.Get() {
								return downIcon.svg()
							}
							return diagUpIcon.svg()
						}).Style(s.Width(14), s.Height(14), s.NoShrink(true))
					})
				}

				closeBtn := ui.ButtonBase().
					Label(loc.Close()).
					Tooltip(loc.Close()).
					KeepFocus().
					Style(itemIconBtn).
					OnClick(func() { svc.dismiss(it.id) })
				if isToast {
					closeBtn.OnFocus(func(in bool) { svc.setToastFocus(it, in) })
				}
				closeBtn.Children(func() {
					icon(closeIcon, 13)
				})
			})
		})

		if it.source != "" || len(it.actions) > 0 {
			ui.Show(it.expanded.Get, func() {
				ui.Row().Style(fixedRow, s.Width(s.Fill), s.Gap(8)).Children(func() {
					if it.source != "" {
						ui.Text(loc.NotificationsSource(it.source)).Style(single, flex, s.FontSize(12), s.TextColor(muted))
					} else {
						ui.Box().Style(flex)
					}
					if len(it.actions) > 0 {
						ui.Row().Style(fixedRow, s.Gap(8)).Children(func() {
							for _, act := range it.actions {
								action := act
								btn := ui.ButtonBase().Label(action.Label).KeepFocus().
									FocusRingColor(blue).FocusRingOffset(1)
								if action.Primary {
									active := s.Background(s.Palette.AccentHover)
									btn.Style(
										fixedRow, s.Height(28), s.Padding(0, 12), s.Radius(4), s.MaxWidth(s.Fill),
										s.Background(blue), s.TextColor(s.Palette.AccentText),
										s.FontSize(12.5), s.FontWeight(s.Medium), s.FixedLineHeight(16),
										s.Hover(active), s.Focused(active),
										s.Pressed(s.Background(s.Palette.AccentPressed)),
									)
								} else {
									btn.Style(
										fixedRow, s.Height(28), s.Padding(0, 12), s.Radius(4), s.MaxWidth(s.Fill),
										a.themeStyle(tpNotifSecondaryBtn),
										s.FontSize(12.5), s.FontWeight(s.Medium), s.FixedLineHeight(16),
									)
								}
								if isToast {
									btn.OnFocus(func(in bool) { svc.setToastFocus(it, in) })
								}
								btn.OnClick(func() { svc.runAction(it, action) }).Children(func() {
									ui.Text(action.Label).Style(single)
								})
							}
						})
					}
				})
			})
		}
	})
}
