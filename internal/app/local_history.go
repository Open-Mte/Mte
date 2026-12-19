package app

import (
	"context"
	"path/filepath"
	"strconv"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"

	"mte/internal/loc"
	"mte/internal/textfile"
	"mte/internal/workspace"
)

func (a *app) historyDirectory() string {
	if a.prefs.store.Dir == "" || a.pref(localHistoryEnabled) != "true" {
		return ""
	}
	return filepath.Join(a.prefs.store.Dir, "local-history")
}

func (a *app) captureHistory(path string) *textfile.HistoryCapture {
	if a.historyDirectory() == "" || a.historyExcluded(path) {
		return nil
	}
	maxSize, _ := strconv.Atoi(a.pref(localHistorySize))
	maxEntries, _ := strconv.Atoi(a.pref(localHistoryCount))
	window, _ := strconv.Atoi(a.pref(localHistoryWindow))
	return &textfile.HistoryCapture{MaxSize: maxSize << 10, MaxEntries: maxEntries, MergeWindow: time.Duration(window) * time.Second}
}

func (a *app) historyExcluded(path string) bool {
	patterns := orderedPatterns(a.prefs.patternsFor(workspaceScope, localHistoryExclude))
	rules, err := workspace.CompileExclusions(patterns)
	if err != nil {
		return true
	}
	rel, err := filepath.Rel(a.root.Peek(), path)
	if err != nil || !filepath.IsLocal(rel) {
		rel = filepath.Base(path)
	}
	return rules.Hidden(rel, false)
}

func (a *app) canShowLocalHistory(d *document) bool {
	return d != nil && d.edit != nil && !d.isUntitled() && d.canSaveAs() &&
		a.prefs.store.Dir != "" && a.prefs.get(localHistoryEnabled, workspaceScope) == "true"
}

func (a *app) showLocalHistory(d *document) {
	if !a.historyAvailable(d) {
		return
	}
	if g, i := a.tabs.locate(d); g != nil {
		a.stopLoad()
		a.activate(g, i, 0, 0)
		a.localHistory.Set(d)
	}
}

func (a *app) historyAvailable(d *document) bool {
	if !a.canShowLocalHistory(d) || !a.workbenchReady(false) {
		return false
	}
	history := a.captureHistory(d.path)
	if history == nil {
		ui.Current().Toast(loc.LocalHistoryEmpty())
		return false
	}
	if !d.file.HistoryEligible(history.MaxSize) || d.modified() && d.buffer.Len() > history.MaxSize {
		ui.Current().Toast(loc.LocalHistoryLarge())
		return false
	}
	return true
}

func (a *app) localHistoryDialog() {
	size := ui.Current().Size()
	ui.DynamicOn(a.localHistory.Get, func(d *document) {
		if d == nil {
			return
		}
		open := ui.NewSignal(true)
		closePanel := func() { open.Set(false) }
		ui.Watch(open.Get, func(on, _ bool) {
			if !on && a.localHistory.Peek() == d {
				a.localHistory.Set(nil)
			}
		})
		ui.DialogBase(open, func(back, panel ui.Element) {
			title := loc.LocalHistoryTitle(d.title())
			back.Style(s.Background(s.RGBA(0, 0, 0, .48)))
			panel.Label(title).OnShortcut(0, ui.KeyEscape, closePanel).Style(s.Dynamic(func() s.Attr {
				v := size.Get()
				return s.Of(s.Width(v.Width-36), s.Height(v.Height-72), s.Y(14))
			}), s.BorderWidth(1), s.BorderColor(pickBorder), s.Radius(8), s.Overflow(s.Clip), s.Background(canvas), s.TextColor(ink), s.FontSize(13))
			ui.Row().Style(fixedRow, s.Height(36), s.PaddingX(12), s.Gap(8), settingsRule, s.Background(panelBG)).Children(func() {
				icon(diffIcon, 16).Style(s.TextColor(link))
				ui.Text(title).Style(single, flex, s.FontWeight(s.Semibold)).Tooltip(d.path)
				iconButton(closeIcon, loc.Close(), closePanel)
			})
			a.historyVersions(d)
		})
	})
}

func (a *app) historyVersions(d *document) {
	dir, path := a.historyDirectory(), d.path
	entries := ui.NewAsync[struct{}](nil, func(_ context.Context, _ struct{}) ([]textfile.HistoryEntry, error) {
		return textfile.LocalHistory(dir, path)
	})
	ui.Errored(func(err error, _ func()) { hint(err.Error()) }, func() {
		ui.Loading(func() { hint(loc.FilesLoading()) }, func() {
			ui.DynamicOn(func() int { return len(entries.Get()) }, func(n int) {
				if n == 0 {
					hint(loc.LocalHistoryEmpty())
					return
				}
				selected := ui.NewSignal(entries.Peek()[0])
				const stamp = "2006-01-02 15:04:05.000"
				ui.Row().Style(fill, s.Height(0), s.Align(s.Stretch)).Children(func() {
					list := ui.List(entries, func(v textfile.HistoryEntry) textfile.HistoryEntry { return v }, func(v textfile.HistoryEntry, _ ui.ListRow) {
						ui.Column().Style(flex, s.Gap(3)).Children(func() {
							ui.Text(v.Time.Format(stamp)).Style(single)
							ui.Text(formatSize(v.Size)).Style(small)
						})
					}).Select(selected).SelectionColor(chosen).SelectionTextColor(pickStrong).
						RowHeight(45).RowStyle(pickRow).RowLabel(func(v textfile.HistoryEntry) string { return v.Time.Format(stamp) }).
						Label(loc.LocalHistoryPrevious()).Style(s.Width(196), s.Height(s.Fill), s.Background(panelBG), s.BorderWidth(0, 1, 0, 0), s.BorderColor(line))
					list.AutoFocus()
					ui.Column().Style(flex, s.Width(0), s.Height(s.Fill)).Children(func() {
						ui.DynamicOn(selected.Get, func(entry textfile.HistoryEntry) { a.localHistoryPreview(d, entry) })
					})
				})
			})
		})
	})
}

type historyPreview struct {
	version textfile.Version
	text    string
	buffer  *editor.Buffer
}

func (a *app) localHistoryPreview(d *document, entry textfile.HistoryEntry) {
	lang := d.language.Peek()
	preview := ui.NewAsync[struct{}](nil, func(ctx context.Context, _ struct{}) (*historyPreview, error) {
		version, text, err := entry.Read()
		if err != nil {
			return nil, err
		}
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		buf := editor.NewBuffer(text)
		buf.SetLanguage(lang)
		return &historyPreview{version, text, buf}, nil
	})
	ui.Errored(func(err error, _ func()) { hint(err.Error()) }, func() {
		ui.Loading(func() { hint(loc.FilesLoading()) }, func() {
			ui.DynamicOn(preview.Get, func(p *historyPreview) {
				rev := revision(d)
				diff := a.newDiff(p.buffer, d.buffer, editor.DiffSplit)
				diff.Bindings = a.keys.editorKeys.diff
				ui.Row().Style(fixedRow, s.Height(32), settingsRule).Children(func() {
					ui.Text(diskVersionLabel(loc.LocalHistoryPrevious(), p.version.Encoding(), p.buffer)).Style(single, small, s.PaddingX(12), s.Width(s.Percent(50)))
					ui.Text(diskVersionLabel(loc.LocalHistoryCurrent(), d.encoding.Peek(), d.buffer)).Style(single, small, s.PaddingX(12), flex)
				})
				editor.DiffView(diff).Style(fill, s.Height(0))
				blocked := func() string {
					if d.dirty() {
						return loc.LocalHistoryDirty()
					}
					if a.current() != d || !a.canShowLocalHistory(d) || revision(d) != rev {
						return loc.LocalHistoryStale()
					}
					return ""
				}
				ui.Row().Style(fixedRow, s.Height(48), s.PaddingX(12), s.Gap(8), s.Background(panelBG), s.BorderWidth(1, 0, 0, 0), s.BorderColor(pickBorder)).Children(func() {
					ui.Text(blocked).Style(small, flex)
					ui.Button(loc.Cancel()).OnClick(func() { a.localHistory.Set(nil) })
					ui.Button(loc.LocalHistoryRestore()).Disabled(func() bool { return blocked() != "" }).OnClick(func() {
						if blocked() != "" || a.localHistory.Peek() != d {
							return
						}
						if a.files.busy || composingText(a.tabs.viewsOf(d)) {
							ui.Current().Toast(loc.FileBusy())
							return
						}
						a.localHistory.Set(nil)
						a.writeVersion(d, p.version.Encoding(), "", nil, p)
					})
				})
			})
		})
	})
}
