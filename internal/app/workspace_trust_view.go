package app

import (
	"errors"
	"strings"
	"unicode/utf8"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"mte/internal/loc"
	"mte/internal/pathutil"
	"mte/internal/settings"
)

var (
	trustRowTool = s.Of(
		s.Width(24), s.Height(24),
		s.Opacity(0),
		s.GroupHover(s.Opacity(1)),
		s.GroupFocusWithin(s.Opacity(1)),
	)
	trustHostColWidth = s.Of(s.Width(96), s.NoShrink(true))
)

type workspaceTrustViewState struct {
	revision int
	enabled  bool
	root     string
}

func (a *app) workspaceTrustPage(_ *editorGroup, d *document) {
	if a.trust == nil {
		return
	}
	c := ui.Current()
	editing := ui.NewSignal("")

	state := func() workspaceTrustViewState {
		return workspaceTrustViewState{
			revision: a.trust.revision.Get(),
			enabled:  a.workspaceTrustEnabledReactive(),
			root:     a.root.Get(),
		}
	}

	ui.Column().Label(loc.WorkspaceTrustTabTitle()).
		Style(fill, s.Height(0), s.Overflow(s.Scroll), s.Background(canvas), s.TextColor(ink), s.FontSize(13)).
		Children(func() {
			// Upper section: centered hero + two comparison cards
			ui.Column().Style(s.Width(s.Fill), s.NoShrink(true), s.Align(s.Center), s.Padding(24, 32, 24, 32)).Children(func() {
				ui.Column().Style(s.Width(s.Fill), s.MaxWidth(860), s.NoShrink(true), s.Gap(20)).Children(func() {
					ui.DynamicOn(state, func(st workspaceTrustViewState) {
						policy := a.trust.policySnapshot()
						match := policy.Match(st.root)
						a.workspaceTrustHero(st, match)
						a.workspaceTrustCards(st, match)
					})
				})
			})

			// Full-width horizontal divider
			ui.Box().Style(s.Width(s.Fill), s.Height(1), s.NoShrink(true), a.bg(tpLine))

			// Lower section: full-width trusted folders & workspaces list
			ui.Column().Style(s.Width(s.Fill), s.NoShrink(true), s.Padding(24, 32, 40, 32), s.Gap(24)).Children(func() {
				ui.DynamicOn(func() struct {
					view    workspaceTrustViewState
					editing string
				} {
					return struct {
						view    workspaceTrustViewState
						editing string
					}{
						view:    state(),
						editing: editing.Get(),
					}
				}, func(cur struct {
					view    workspaceTrustViewState
					editing string
				}) {
					policy := a.trust.policySnapshot()
					match := policy.Match(cur.view.root)
					a.workspaceTrustFolderList(c, d, cur.view, cur.editing, editing, policy, match)
					if len(policy.Untrusted) > 0 {
						a.workspaceTrustRestrictedList(policy, match)
					}
				})
			})
		})
}

func (a *app) workspaceTrustHero(st workspaceTrustViewState, match settings.WorkspaceTrustMatch) {
	hasRoot := st.root != ""
	title, subtitle := loc.WorkspaceTrustHeaderNoFolder(), loc.WorkspaceTrustHeaderNoFolderSubtitle()
	iconColor := func() s.Color { return a.theme.sig.Get().link }
	switch {
	case !st.enabled:
		title = loc.WorkspaceTrustHeaderDisabled()
		subtitle = loc.WorkspaceTrustHeaderDisabledSubtitle()
		iconColor = func() s.Color { return a.theme.sig.Get().disabled }
	case hasRoot && match.Trusted:
		title = loc.WorkspaceTrustHeaderTrusted()
		subtitle = loc.WorkspaceTrustHeaderTrustedSubtitle()
		iconColor = func() s.Color { return a.theme.sig.Get().link }
	case hasRoot && !match.Trusted:
		title = loc.WorkspaceTrustHeaderRestricted()
		subtitle = loc.WorkspaceTrustHeaderRestrictedSubtitle()
		iconColor = func() s.Color { return a.theme.sig.Get().amber }
	}

	ui.Column().Style(s.Width(s.Fill), s.NoShrink(true), s.Align(s.Center), s.Gap(6)).Children(func() {
		ui.Row().Style(fixedRow, s.Gap(8), s.Justify(s.Center)).Children(func() {
			icon(shieldIcon, 24).Style(s.TextColor(iconColor))
			ui.Text(title).Style(s.FontSize(22), s.FontWeight(s.Semibold), a.fg(tpBright))
		})
		ui.Text(subtitle).Style(s.FontSize(13), s.TextColor(muted), s.TextAlign(s.Center))
		ui.ButtonBase().Label(loc.WorkspaceTrustConfigureSettings()).
			Style(fixedRow, s.Padding(2, 6, 2, 6), s.Radius(4), a.fg(tpLink), s.FontSize(12),
				s.Hover(s.Background(s.Palette.SurfaceHover))).
			OnClick(func() { a.openSettingsAt(workspaceTrustEnabled) }).
			Children(func() {
				ui.Text(loc.WorkspaceTrustConfigureSettings())
			})
	})
}

func (a *app) workspaceTrustCards(st workspaceTrustViewState, match settings.WorkspaceTrustMatch) {
	hasRoot := st.root != ""
	trustedActive := hasRoot && st.enabled && match.Trusted
	restrictedActive := hasRoot && st.enabled && !match.Trusted

	trustedDesc := loc.WorkspaceTrustCardTrustedDescGeneral()
	restrictedDesc := loc.WorkspaceTrustCardRestrictedDescGeneral()
	if hasRoot {
		trustedDesc = loc.WorkspaceTrustCardTrustedDesc()
		restrictedDesc = loc.WorkspaceTrustCardRestrictedDesc()
	}

	trustedFeatures := []string{
		loc.WorkspaceTrustFeatureLspAllowed(),
		loc.WorkspaceTrustFeatureFormatterAllowed(),
		loc.WorkspaceTrustFeatureGitAllowed(),
		loc.WorkspaceTrustFeatureMarkdownAllowed(),
	}
	restrictedFeatures := []string{
		loc.WorkspaceTrustFeatureLspBlocked(),
		loc.WorkspaceTrustFeatureFormatterBlocked(),
		loc.WorkspaceTrustFeatureGitBlocked(),
		loc.WorkspaceTrustFeatureMarkdownBlocked(),
	}

	ui.Row().Style(s.Width(s.Fill), s.NoShrink(true), s.Gap(24), s.Align(s.Stretch)).Children(func() {
		// Left card: Trusted Folder
		leftCardStyle := s.Of(flex, s.Padding(20, 24, 20, 24), s.Gap(10), s.Radius(6), s.BorderWidth(1), s.BorderColor(s.Transparent))
		if trustedActive {
			leftCardStyle = s.Of(flex, s.Padding(20, 24, 20, 24), s.Gap(10), s.Radius(6), a.bg(tpPanelBG), s.BorderWidth(1), s.BorderColor(blue))
		}
		ui.Column().Style(leftCardStyle).Children(func() {
			ui.Text(loc.WorkspaceTrustCardTrustedTitle()).Style(s.Width(s.Fill), s.TextAlign(s.Center), s.FontSize(15), s.FontWeight(s.Semibold), a.fg(tpBright))
			ui.Text(trustedDesc).Style(s.Width(s.Fill), s.TextAlign(s.Center), s.FontSize(12), s.TextColor(muted))
			ui.Column().Style(s.Width(s.Fill), s.Gap(8), s.PaddingTop(4)).Children(func() {
				for _, item := range trustedFeatures {
					ui.Row().Style(s.Width(s.Fill), s.Align(s.Start), s.Gap(8)).Children(func() {
						icon(confirmCheckIcon, 15).Style(s.NoShrink(true), s.MarginTop(2), s.TextColor(green))
						ui.Text(item).Style(flex, s.FontSize(13), s.TextColor(ink))
					})
				}
			})
			ui.Box().Style(flex)
			if hasRoot && st.enabled && !match.Trusted {
				ui.Column().Style(s.Width(s.Fill), s.Align(s.Center), s.PaddingTop(10)).Children(func() {
					ui.PrimaryButton(loc.WorkspaceTrustButtonTrust()).
						Style(s.Height(28), s.PaddingX(18), s.Radius(4)).
						OnClick(func() { a.trustWorkspace(st.root) })
				})
			}
		})

		// Right card: Restricted Mode
		rightCardStyle := s.Of(flex, s.Padding(20, 24, 20, 24), s.Gap(10), s.Radius(6), s.BorderWidth(1), s.BorderColor(s.Transparent))
		if restrictedActive {
			rightCardStyle = s.Of(flex, s.Padding(20, 24, 20, 24), s.Gap(10), s.Radius(6), a.bg(tpPanelBG), s.BorderWidth(1), s.BorderColor(func() s.Color { return a.theme.sig.Get().amber }))
		}
		ui.Column().Style(rightCardStyle).Children(func() {
			ui.Text(loc.WorkspaceTrustCardRestrictedTitle()).Style(s.Width(s.Fill), s.TextAlign(s.Center), s.FontSize(15), s.FontWeight(s.Semibold), a.fg(tpBright))
			ui.Text(restrictedDesc).Style(s.Width(s.Fill), s.TextAlign(s.Center), s.FontSize(12), s.TextColor(muted))
			ui.Column().Style(s.Width(s.Fill), s.Gap(8), s.PaddingTop(4)).Children(func() {
				for _, item := range restrictedFeatures {
					ui.Row().Style(s.Width(s.Fill), s.Align(s.Start), s.Gap(8)).Children(func() {
						icon(confirmCloseIcon, 15).Style(s.NoShrink(true), s.MarginTop(2), s.TextColor(red))
						ui.Text(item).Style(flex, s.FontSize(13), s.TextColor(ink))
					})
				}
			})
			ui.Box().Style(flex)
			if hasRoot && st.enabled {
				ui.Column().Style(s.Width(s.Fill), s.Align(s.Center), s.PaddingTop(10), s.Gap(6)).Children(func() {
					if match.Trusted {
						if match.Inherited {
							ui.Text(loc.WorkspaceTrustInheritedHint()).Style(s.FontSize(12), s.TextColor(muted), s.TextAlign(s.Center))
						}
						ui.PrimaryButton(loc.WorkspaceTrustButtonDontTrust()).
							Style(s.Height(28), s.PaddingX(18), s.Radius(4)).
							OnClick(func() { a.untrustWorkspace(st.root) })
					} else if match.RestrictedBy != "" {
						ui.Text(loc.WorkspaceTrustRestrictedByHint()).Style(s.FontSize(12), s.TextColor(muted), s.TextAlign(s.Center))
					}
				})
			}
		})
	})
}

func (a *app) workspaceTrustFolderList(
	c *ui.Context,
	d *document,
	st workspaceTrustViewState,
	editingEntry string,
	editing *ui.Signal[string],
	policy settings.WorkspaceTrustPolicy,
	match settings.WorkspaceTrustMatch,
) {
	cancelEdit := func() { editing.Set("") }

	ui.Column().Style(s.Width(s.Fill), s.NoShrink(true), s.Gap(4)).Children(func() {
		ui.Text(loc.WorkspaceTrustSectionTitle()).Style(s.FontSize(14), s.FontWeight(s.Semibold), a.fg(tpBright))
		ui.Text(loc.WorkspaceTrustSectionDesc()).Style(s.FontSize(12), s.TextColor(muted), s.PaddingBottom(10))

		// Flat full-width table matching VS Code Workspace Trust layout
		ui.Column().Style(s.Width(s.Fill), s.NoShrink(true)).Children(func() {
			// Header row
			ui.Row().Style(fixedRow, s.Width(s.Fill), s.Height(28), s.PaddingX(10), s.Gap(12)).Children(func() {
				ui.Text(loc.WorkspaceTrustColHost()).Style(trustHostColWidth, s.FontSize(12), s.FontWeight(s.Semibold), a.fg(tpBright))
				ui.Text(loc.WorkspaceTrustColPath()).Style(flex, s.FontSize(12), s.FontWeight(s.Semibold), a.fg(tpBright))
				ui.Box().Style(s.Width(80), s.NoShrink(true))
			})

			if len(policy.Trusted) == 0 {
				ui.Row().Style(fixedRow, s.Width(s.Fill), s.Padding(12, 10, 12, 10)).Children(func() {
					ui.Text(loc.WorkspaceTrustEmpty()).Style(s.FontSize(13), s.TextColor(muted))
				})
			}

			for idx, rawEntry := range policy.Trusted {
				entry := rawEntry
				isEditing := editingEntry != "" && pathutil.Same(editingEntry, entry)
				matched := st.root != "" && st.enabled && match.Trusted && match.Entry != "" && pathutil.Same(match.Entry, entry)
				rowBG := s.Attr{}
				if idx%2 == 1 {
					rowBG = s.Background(s.LightDark(s.RGBA(0, 0, 0, 0.03), s.RGBA(255, 255, 255, 0.03)))
				}

				row := ui.Row().Group().Style(fixedRow, s.Width(s.Fill), s.Height(28), s.PaddingX(10), s.Gap(12),
					rowBG, a.themeStyle(tpHoverFocusBG))
				if !isEditing {
					row.OnPointer(func(ev ui.PointerEvent) {
						if ev.Kind == ui.PointerPress && ev.Button == 0 && ev.Clicks == 2 {
							editing.Set(entry)
						}
					})
				}
				row.Children(func() {
					hostStyle := s.Of(trustHostColWidth, s.FontSize(13), s.TextColor(ink))
					pathStyle := s.Of(single, flex, s.FontSize(13), s.TextColor(ink))
					if matched {
						hostStyle = s.Of(trustHostColWidth, s.FontSize(13), s.FontWeight(s.Semibold), s.Italic(true), a.fg(tpBright))
						pathStyle = s.Of(single, flex, s.FontSize(13), s.FontWeight(s.Semibold), s.Italic(true), a.fg(tpBright))
					}

					ui.Text(loc.WorkspaceTrustHostLocal()).Style(hostStyle)
					if isEditing {
						a.workspaceTrustInlinePathInput(c, entry, cancelEdit, func(next string) error {
							_, _, err := a.updateTrustedFolder(entry, next)
							return err
						})
					} else {
						ui.Text(entry).Style(pathStyle).Tooltip(entry)
					}

					ui.Row().Style(fixedRow, s.Width(80), s.Justify(s.End), s.Gap(4)).Children(func() {
						iconButton(openIcon, loc.WorkspaceTrustBrowseAction()+": "+entry, func() {
							editing.Set("")
							a.pickTrustFolder(c, d, loc.WorkspaceTrustUpdateFolderTitle(), entry, func(picked string) {
								if _, _, err := a.updateTrustedFolder(entry, picked); err != nil {
									a.toastTrustError(c, err)
								}
							})
						}).KeepFocus().Tooltip(loc.WorkspaceTrustBrowseAction()).Style(trustRowTool)

						iconButton(exclusionEditIcon, loc.WorkspaceTrustEditAction()+": "+entry, func() {
							editing.Set(entry)
						}).KeepFocus().Tooltip(loc.WorkspaceTrustEditAction()).Style(trustRowTool)

						iconButton(closeIcon, loc.WorkspaceTrustDeleteAction()+": "+entry, func() {
							editing.Set("")
							a.removeTrustedFolder(entry)
						}).KeepFocus().Tooltip(loc.WorkspaceTrustDeleteAction()).Style(trustRowTool)
					})
				})
			}
		})

		// Single "Add Folder" button below the table
		ui.Row().Style(fixedRow, s.PaddingTop(12)).Children(func() {
			ui.PrimaryButton(loc.WorkspaceTrustAddFolder()).
				Style(s.Height(28), s.PaddingX(14), s.Radius(4)).
				OnClick(func() {
					a.pickTrustFolder(c, d, loc.WorkspaceTrustChooseFolderTitle(), st.root, func(picked string) {
						if _, err := a.addTrustedFolder(picked); err != nil {
							a.toastTrustError(c, err)
						}
					})
				})
		})
	})
}

func (a *app) workspaceTrustInlinePathInput(
	c *ui.Context,
	previous string,
	cancel func(),
	commit func(string) error,
) {
	text := ui.NewSignal(previous)
	problem := ui.NewSignal("")
	finished := false
	var in *ui.TextInputElement

	finish := func(fromBlur bool) {
		if finished {
			return
		}
		next := strings.TrimSpace(text.Peek())
		if next == "" {
			if fromBlur {
				finished = true
				a.toastTrustError(c, settings.ErrInvalidTrustPath)
				cancel()
				return
			}
			problem.Set(loc.WorkspaceTrustErrorInvalidPath())
			if in != nil {
				in.Focus()
			}
			return
		}
		if err := commit(next); err != nil {
			if fromBlur {
				finished = true
				a.toastTrustError(c, err)
				cancel()
				return
			}
			problem.Set(workspaceTrustErrorMessage(err))
			if in != nil {
				in.Focus()
			}
			return
		}
		finished = true
		cancel()
	}

	invalid := func() bool { return problem.Get() != "" }
	in = ui.TextInputBase(text).
		Placeholder(loc.WorkspaceTrustPathPlaceholder()).
		OnSubmit(func() { finish(false) }).
		OnChange(func() { problem.Set("") })
	in.Label(loc.WorkspaceTrustPathInputLabel()).
		Error(problem).
		FocusRing(false).
		Style(a.themeStyle(tpPickInput), flex, s.Width(0), s.Height(24), s.Radius(2), s.FontSize(13),
			s.When(invalid, s.BorderColor(red)))
	in.OnShortcut(0, ui.KeyEscape, func() {
		finished = true
		cancel()
	})
	onBlurOutsideMenu(in, func() {
		finish(true)
	})
	if previous != "" {
		in.SetTextSelection(0, utf8.RuneCountInString(previous))
	}
	in.Focus()
	in.ScrollIntoView(ui.ScrollIntoViewOptions{NearestContainer: true})

	ui.Show(invalid, func() {
		ui.AttachTo(in.Element, ui.Placement{MatchWidth: true}, func(panel ui.Element) {
			panel.Style(a.bg(tpErrorBG), s.BorderWidth(1), s.BorderColor(red), s.Padding(4, 6))
			ui.Text(problem).Role(ui.RoleAlert).Style(s.FontSize(12), a.fg(tpBright))
		})
	})
}

func (a *app) workspaceTrustRestrictedList(policy settings.WorkspaceTrustPolicy, match settings.WorkspaceTrustMatch) {
	ui.Column().Style(s.Width(s.Fill), s.NoShrink(true), s.Gap(4)).Children(func() {
		ui.Text(loc.WorkspaceTrustRestrictedSectionTitle()).Style(s.FontSize(14), s.FontWeight(s.Semibold), a.fg(tpBright))
		ui.Text(loc.WorkspaceTrustRestrictedSectionDesc()).Style(s.FontSize(12), s.TextColor(muted), s.PaddingBottom(10))

		ui.Column().Style(s.Width(s.Fill), s.NoShrink(true)).Children(func() {
			ui.Row().Style(fixedRow, s.Width(s.Fill), s.Height(28), s.PaddingX(10), s.Gap(12)).Children(func() {
				ui.Text(loc.WorkspaceTrustColHost()).Style(trustHostColWidth, s.FontSize(12), s.FontWeight(s.Semibold), a.fg(tpBright))
				ui.Text(loc.WorkspaceTrustColPath()).Style(flex, s.FontSize(12), s.FontWeight(s.Semibold), a.fg(tpBright))
				ui.Box().Style(s.Width(80), s.NoShrink(true))
			})

			for idx, rawEntry := range policy.Untrusted {
				entry := rawEntry
				matched := match.RestrictedBy != "" && pathutil.Same(match.RestrictedBy, entry)
				rowBG := s.Attr{}
				if idx%2 == 1 {
					rowBG = s.Background(s.LightDark(s.RGBA(0, 0, 0, 0.03), s.RGBA(255, 255, 255, 0.03)))
				}
				ui.Row().Group().Style(fixedRow, s.Width(s.Fill), s.Height(28), s.PaddingX(10), s.Gap(12),
					rowBG, a.themeStyle(tpHoverFocusBG)).Children(func() {
					hostStyle := s.Of(trustHostColWidth, s.FontSize(13), s.TextColor(ink))
					pathStyle := s.Of(single, flex, s.FontSize(13), s.TextColor(ink))
					if matched {
						hostStyle = s.Of(trustHostColWidth, s.FontSize(13), s.FontWeight(s.Semibold), s.Italic(true), a.fg(tpAmber))
						pathStyle = s.Of(single, flex, s.FontSize(13), s.FontWeight(s.Semibold), s.Italic(true), a.fg(tpAmber))
					}
					ui.Text(loc.WorkspaceTrustHostLocal()).Style(hostStyle)
					ui.Text(entry).Style(pathStyle).Tooltip(entry)
					ui.Row().Style(fixedRow, s.Width(80), s.Justify(s.End), s.Gap(4)).Children(func() {
						iconButton(closeIcon, loc.WorkspaceTrustRemoveRestriction()+": "+entry, func() {
							a.removeUntrustedFolder(entry)
						}).Tooltip(loc.WorkspaceTrustRemoveRestriction()).Style(trustRowTool)
					})
				})
			}
		})
	})
}

func workspaceTrustErrorMessage(err error) string {
	switch {
	case errors.Is(err, settings.ErrDuplicateTrustPath):
		return loc.WorkspaceTrustErrorDuplicatePath()
	default:
		return loc.WorkspaceTrustErrorInvalidPath()
	}
}

func (a *app) toastTrustError(c *ui.Context, err error) {
	if c == nil || err == nil {
		return
	}
	c.AddToast(ui.Toast{
		Title: workspaceTrustErrorMessage(err),
		Type:  "warning",
	})
}
