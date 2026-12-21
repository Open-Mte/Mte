package app

import (
	"math"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"mte/internal/loc"
)

var (
	outputFilterIcon = glyph(`<path d="M3 5h18l-7 8v5l-4 2v-7L3 5z"/>`)
	clearOutputIcon  = glyph(`<path d="M4 6h16M4 12h11M4 18h7m5-4 4 4m0-4-4 4"/>`)
)

func (a *app) outputToolbar() {
	m := a.output
	ui.Row().Style(fixedRow, s.Gap(4)).Children(func() {
		// Filter input matching VS Code's Output filter syntax (text, !exclude).
		ui.Row().Style(fixedRow, s.Height(24), s.Width(196), s.PaddingX(6), s.Gap(4), s.Radius(3),
			s.Background(themed("#ffffff", "#242424")),
			s.BorderWidth(1), s.BorderColor(themed("#cecece", "#3c3c3c")),
			s.FocusWithin(s.BorderColor(blue))).Children(func() {
			ui.TextInputBase(m.filter).
				Placeholder(loc.OutputFilterPlaceholder()).
				Label(loc.OutputFilter()).
				FocusRing(false).
				Style(flex, s.Width(0), s.FontSize(12), s.Padding(0))
			ui.Show(func() bool { return m.filter.Get() != "" }, func() {
				ui.ButtonBase().KeepFocus().Label(loc.OutputClearFilter()).Tooltip(loc.OutputClearFilter()).
					Style(action, s.Width(18), s.Height(18)).
					OnClick(func() { m.filter.Set("") }).
					Children(func() { icon(closeIcon, 11) })
			})
			icon(outputFilterIcon, 13).Style(s.TextColor(muted))
		})

		a.outputChannelPicker()

		locked := m.scrollLocked.Get
		ui.ButtonBase().KeepFocus().Label(loc.OutputLockScroll()).Tooltip(loc.OutputLockScroll()).
			Style(tool, s.When(locked, s.Background(chosen), s.TextColor(bright))).
			OnClick(func() {
				next := !m.scrollLocked.Peek()
				m.scrollLocked.Set(next)
				if !next {
					m.scroll.ScrollTo(0, math.MaxFloat32)
				}
			}).
			Children(func() { icon(lockIcon, 14) })

		iconButton(clearOutputIcon, loc.OutputClear(), func() {
			snap := m.activeChannelSnapshot(m.selected.Peek())
			m.clearChannel(snap.meta.id)
		})

		ui.Show(func() bool {
			m.revision.Get()
			return m.activeChannelSnapshot(m.selected.Get()).meta.kind == outputKindLSP
		}, func() {
			ui.ButtonBase().KeepFocus().Label(loc.LspRestartServer()).Tooltip(loc.LspRestartServer()).
				Style(tool).OnClick(a.restartActiveOutputLSP).
				Children(func() { icon(lspStatusIcon, 14) })
		})
	})
}

func (a *app) outputChannelPicker() {
	m := a.output
	title := func() string {
		m.revision.Get()
		return m.activeChannelSnapshot(m.selected.Get()).meta.name
	}
	ui.ButtonBase().KeepFocus().Label(loc.OutputChannel()).Tooltip(title).
		Style(fixedRow, s.Height(24), s.MinWidth(104), s.MaxWidth(220), s.PaddingX(8), s.Gap(6),
			s.Radius(3), s.Justify(s.Start),
			s.Background(themed("#ffffff", "#242424")),
			s.BorderWidth(1), s.BorderColor(themed("#cecece", "#3c3c3c")),
			s.Hover(s.BorderColor(themed("#a8a8a8", "#555555")))).
		Menu(func(menu *ui.Menu) {
			a.stylePopupMenu(menu)
			channels := m.channelsSnapshot()
			active := m.activeChannelSnapshot(m.selected.Get()).meta.id
			separated := false
			hasGeneral := false
			for _, ch := range channels {
				ch := ch
				if ch.kind == outputKindGeneral {
					hasGeneral = true
				} else if hasGeneral && !separated {
					menu.Separator()
					separated = true
				}
				menu.Item(ch.name).Radio(active == ch.id).OnClick(func() {
					m.selectChannel(ch.id)
				})
			}
		}).
		Children(func() {
			ui.Text(title).Style(single, flex, s.FontSize(12), s.TextColor(ink))
			icon(downIcon, 12).Style(s.TextColor(muted))
		})
}

func (a *app) restartActiveOutputLSP() {
	snap := a.output.activeChannelSnapshot(a.output.selected.Peek())
	if snap.meta.kind == outputKindLSP {
		if a.lsp.restartByKey(a, snap.meta.lspKey, snap.meta.lspName) {
			return
		}
	}
	a.lsp.restartForDocument(a, a.current())
}

// outputPanelView renders the general multi-channel Output tab inside the bottom panel.
func (a *app) outputPanelView() {
	m := a.output
	type outputViewState struct {
		channelName string
		total       int
		entries     []outputEntry
	}
	state := ui.NewMemoFunc(func() outputViewState {
		m.revision.Get()
		snap := m.activeChannelSnapshot(m.selected.Get())
		filtered := filterOutputEntries(snap.entries, m.filter.Get())
		return outputViewState{
			channelName: snap.meta.name,
			total:       len(snap.entries),
			entries:     filtered,
		}
	}, nil)

	ui.Watch(func() [3]uint64 {
		st := state.Get()
		var lastID uint64
		if n := len(st.entries); n > 0 {
			lastID = st.entries[n-1].id
		}
		var locked uint64
		if m.scrollLocked.Get() {
			locked = 1
		}
		return [3]uint64{uint64(len(st.entries)), lastID, locked}
	}, func(now, _ [3]uint64) {
		if now[2] == 0 && now[0] > 0 {
			m.scroll.ScrollTo(0, math.MaxFloat32)
		}
	})

	ui.Column().Style(fill, s.Height(0), s.Background(canvas), s.Overflow(s.Clip)).Children(func() {
		ui.ScrollView().TrackScroll(m.scroll).Style(fill, s.Height(0), s.Padding(8, 12)).Children(func() {
			ui.Show(func() bool { return len(state.Get().entries) == 0 }, func() {
				ui.Text(func() string {
					st := state.Get()
					if st.total == 0 {
						return loc.OutputEmpty(st.channelName)
					}
					return loc.OutputNoMatches()
				}).Style(small)
			}, func() {
				ui.Spans(func() []ui.Span {
					return outputEntrySpans(state.Get().entries)
				}).Selectable().Style(s.Width(s.Fill), s.Font("monospace"), s.FontSize(12), s.LineHeight(1.45), s.TextColor(ink))
			})
		})
	})
}

func outputEntrySpans(entries []outputEntry) []ui.Span {
	if len(entries) == 0 {
		return nil
	}
	spans := make([]ui.Span, 0, len(entries)*3)
	tsStyle := s.TextColor(green)
	infoStyle := s.TextColor(green)
	warnStyle := s.TextColor(amber)
	errStyle := s.TextColor(red)
	msgStyle := s.TextColor(ink)

	for i, entry := range entries {
		lvlStyle := infoStyle
		bodyStyle := msgStyle
		switch entry.level {
		case outputLevelWarning:
			lvlStyle = warnStyle
			bodyStyle = warnStyle
		case outputLevelError:
			lvlStyle = errStyle
			bodyStyle = errStyle
		}
		spans = append(spans,
			ui.Span{Text: entry.at.Format("2006-01-02 15:04:05.000") + " ", Style: tsStyle},
			ui.Span{Text: entry.level.tag() + " ", Style: lvlStyle},
		)
		msg := entry.message
		if i+1 < len(entries) {
			msg += "\n"
		}
		spans = append(spans, ui.Span{Text: msg, Style: bodyStyle})
	}
	return spans
}
