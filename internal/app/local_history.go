package app

import (
	"path/filepath"
	"slices"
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

// The active file's command skips the copy of the latest save, while the
// workspace recovery picker must include it for files that no longer exist.
func (a *app) showLocalHistory(d *document) {
	if !a.historyAvailable(d) {
		return
	}
	a.pickHistoryVersions(d.path, d)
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

type historyPreview struct {
	version textfile.Version
	text    string
	buffer  *editor.Buffer
}

// Only the historical side is a snapshot. Keeping the source document
// mounted preserves the active group, shared drafts and undo history.
type historyComparison struct {
	a       *app
	group   *editorGroup
	doc     *document
	entry   textfile.HistoryEntry
	rev     fileRevision
	preview *historyPreview
	diff    *ui.Signal[*editor.DiffState]
	failure *ui.Signal[string]
}

const historyStamp = "2006-01-02 15:04:05.000"

func (a *app) showHistoryVersion(d *document, entry textfile.HistoryEntry, restore bool) {
	if !a.historyAvailable(d) {
		return
	}
	group, i := a.tabs.locate(d)
	if group == nil {
		return
	}
	a.stopLoad()
	if a.current() != d {
		a.activate(group, i, 0, 0)
	}
	a.searchOptions.preview.Set(nil)
	p := &historyComparison{
		a: a, group: group, doc: d, entry: entry, rev: revision(d),
		diff: ui.NewSignal[*editor.DiffState](nil), failure: ui.NewSignal(""),
	}
	a.localHistory.Set(p)
	dir, path, lang, c := a.historyDirectory(), d.path, d.language.Peek(), ui.Current()
	go func() {
		// The list or quick pick may have stayed open across history pruning.
		entries, err := textfile.TimelineHistory(dir, path)
		if err == nil && !slices.Contains(entries, entry) {
			err = loc.Error(loc.LocalHistoryStale)
		}
		var snapshot historyPreview
		if err == nil {
			snapshot.version, snapshot.text, err = entry.Read()
		}
		if err == nil {
			snapshot.buffer = editor.NewBuffer(snapshot.text)
			snapshot.buffer.SetLanguage(lang)
		}
		c.Post(func() {
			if a.localHistory.Peek() != p || a.current() != d {
				return
			}
			if err != nil {
				p.failure.Set(err.Error())
				return
			}
			p.preview = &snapshot
			diff := a.newDiff(snapshot.buffer, d.buffer, editor.DiffSplit)
			p.diff.Set(diff)
			if restore {
				p.requestRestore()
			}
		})
	}()
}

func (p *historyComparison) title() string {
	name := p.doc.title()
	return name + " (" + p.entry.Label() + " • " + p.entry.Time.Format("2006-01-02 15:04:05") + ") ↔ " + name
}

func (p *historyComparison) close() {
	if p.a.localHistory.Peek() == p {
		p.a.localHistory.Set(nil)
		// The source editor can regain focus once its hidden parent has laid out.
		ui.Current().Post(func() {
			if p.a.current() == p.doc && p.a.canRunMenu(false) {
				p.group.focus()
			}
		})
	}
}

func (p *historyComparison) tab(width func() float32) {
	comparisonTab(p.title(), p.doc.path, width, p.close, func() {
		if diff := p.diff.Peek(); diff != nil {
			diff.Focus()
		}
	})
}

func (p *historyComparison) editor() {
	ui.Column().Role(ui.RoleRegion).Label(loc.LocalHistoryTitle(p.doc.title())).
		Style(fill, s.Height(0), s.Background(canvas), s.Overflow(s.Clip)).
		OnShortcut(0, ui.KeyEscape, p.close).Children(func() {
		ui.DynamicOn(p.diff.Get, func(diff *editor.DiffState) {
			if diff == nil {
				ui.Text(func() string {
					if msg := p.failure.Get(); msg != "" {
						return msg
					}
					return loc.FilesLoading()
				}).Role(ui.RoleStatus).Style(fill, s.Padding(16), s.When(func() bool { return p.failure.Get() != "" }, s.TextColor(red)))
				return
			}
			p.a.diffViewer(diff, nil)
		})
	})
}

var historyRestoreIcon = glyph(`<path d="M3 5v6h6M3 11a9 9 0 1 1 2 7M12 7v5l3 2"/>`)

func (p *historyComparison) actions(compact func() bool) {
	p.a.diffActions(p.diff.Get, compact, func() {
		iconButton(historyRestoreIcon, loc.LocalHistoryRestore(), p.requestRestore).
			Disabled(func() bool { return p.blocked() != "" }).
			Tooltip(func() string {
				if msg := p.blocked(); msg != "" {
					return msg
				}
				return loc.LocalHistoryRestore()
			})
	}, func(m *ui.Menu) {
		m.Item(loc.LocalHistoryRestore()).Disabled(p.blocked() != "").OnClick(p.requestRestore)
		m.Separator()
		m.Item(loc.CloseTab()).OnClick(p.close)
	})
}

func (p *historyComparison) blocked() string {
	switch {
	case p.doc.dirty():
		return loc.LocalHistoryDirty()
	case p.a.localHistory.Get() != p || p.a.current() != p.doc || !p.a.canShowLocalHistory(p.doc) || revision(p.doc) != p.rev:
		return loc.LocalHistoryStale()
	case p.diff.Get() == nil:
		if err := p.failure.Get(); err != "" {
			return err
		}
		return loc.FilesLoading()
	}
	return ""
}

func (p *historyComparison) requestRestore() {
	if !p.a.workbenchReady(false) {
		return
	}
	if msg := p.blocked(); msg != "" {
		ui.Current().Toast(msg)
		return
	}
	p.a.historyUI.restore.Set(p)
}

func (p *historyComparison) restore() {
	a, d := p.a, p.doc
	if msg := p.blocked(); msg != "" {
		ui.Current().Toast(msg)
		return
	}
	if !a.historyAvailable(d) {
		return
	}
	if a.files.busy || composingText(a.tabs.viewsOf(d)) {
		ui.Current().Toast(loc.FileBusy())
		return
	}
	p.close()
	a.writeVersion(d, p.preview.version.Encoding(), "", nil, p.preview)
}

func (a *app) localHistoryDialog() {
	a.historyRecoveryDialog()
	ui.Watch(func() bool {
		p := a.localHistory.Get()
		return p != nil && (a.tabs.active.Get() != p.group || a.current() != p.doc)
	}, func(stale, _ bool) {
		if stale {
			a.localHistory.Set(nil)
		}
	})
	ui.Watch(a.localHistory.Get, func(p, _ *historyComparison) {
		if a.historyUI.restore.Peek() != p {
			a.historyUI.restore.Set(nil)
		}
	})
	confirmDialog(a.historyUI.restore, func(p *historyComparison) confirmation {
		return confirmation{
			body: func() confirmBody {
				past, current := p.preview.buffer, p.doc.buffer
				detail := loc.HistoryRestoreVersion(p.entry.Time.Format(historyStamp))
				// A restore can also change the file's encoding and line endings.
				if p.preview.version.Encoding() != p.doc.encoding.Get() || past.LineEnding() != current.LineEnding() ||
					past.MixedLineEndings() || current.MixedLineEndings() {
					detail += "\n" + diskVersionLabel(loc.LocalHistoryPrevious(), p.preview.version.Encoding(), past) +
						"\n" + diskVersionLabel(loc.LocalHistoryCurrent(), p.doc.encoding.Get(), current)
				}
				return confirmBody{message: loc.HistoryConfirmRestore(p.doc.title()), detail: detail, warning: true}
			},
			action: loc.HistoryRestore(), disabled: func() bool { return p.blocked() != "" }, accept: p.restore,
		}
	})
}
