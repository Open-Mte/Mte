package app

import (
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"

	"mte/internal/loc"
	"mte/internal/textfile"
)

type diskConflict struct {
	check fileCheck
	local fileRevision
	disk  *textfile.File
	diff  *editor.DiffState
}

// Keep a conflict non-modal until the user chooses Compare. A rejected
// save never runs an action that would have closed the editor.
func (a *app) saveConflict(d *document) {
	a.notifyDiskConflict(d, true)
}

func (a *app) notifyDiskConflict(d *document, failed bool) {
	if w := a.disk.files[d.textModel]; w != nil {
		w.blocked = true
	}
	title := loc.DiskChange(d.title())
	if failed {
		title = loc.FilesSaveFailed(d.title())
	}
	a.notify(notificationRequest{
		ID:          diskToastID(d),
		Severity:    notificationError,
		Title:       title,
		Description: loc.DiskConflict(),
		Timeout:     15 * time.Second,
		Actions: []notificationAction{{
			Label:   loc.DiskCompare(),
			Primary: true,
			Run:     func() { a.compareDisk(d) },
		}},
	})
}

func (a *app) compareDisk(d *document) {
	w := a.disk.files[d.textModel]
	if w == nil || !w.canRead(a) || !a.canRunMenu(false) {
		return
	}
	c := ui.Current()
	check := w.check(a)
	go func() {
		text, disk, err := check.read()
		c.Post(func() {
			if !check.current(a) || !a.canRunMenu(false) {
				return
			}
			if err != nil {
				a.diskError(w.doc, err)
				return
			}
			d := w.doc
			old := editor.NewBuffer(text)
			old.SetLanguage(d.language.Peek())
			diff := a.newDiff(old, d.buffer, editor.DiffSplit)
			diff.Bindings = a.keys.editorKeys.diff
			a.disk.conflict.Set(&diskConflict{check, revision(d), disk, diff})
		})
	}()
}

func (a *app) resolveDiskConflict(review *diskConflict, overwrite bool) {
	if review != a.disk.conflict.Peek() {
		return
	}
	a.disk.conflict.Set(nil)
	c := ui.Current()
	check := review.check
	d := check.watched.doc
	if !check.current(a) || revision(d) != review.local {
		a.notifyWarn("", loc.DiskStale())
		return
	}
	if overwrite {
		// Keep the ordinary checksum guard: the user only approved
		// overwriting the exact disk revision shown on the left.
		d.file = review.disk
		a.save(d, func() { check.watched.blocked = false })
		return
	}
	// Do not discard unsaved edits if either side has changed since
	// the comparison, even while reading the file again.
	go func() {
		text, disk, err := check.read()
		c.Post(func() {
			if !check.current(a) || revision(d) != review.local {
				a.notifyWarn("", loc.DiskStale())
				return
			}
			if err != nil {
				a.diskError(d, err)
				return
			}
			if !review.disk.SameContent(disk) {
				a.notifyDiskConflict(d, false)
				return
			}
			a.reloadText(d, text, disk)
		})
	}()
}

func diskVersionLabel(name string, encoding textfile.Encoding, buffer *editor.Buffer) string {
	ending := loc.StatusMixed()
	if !buffer.MixedLineEndings() {
		for _, e := range endings {
			if e.bytes == buffer.LineEnding() {
				ending = e.label
			}
		}
	}
	return name + " · " + string(encoding) + " · " + ending
}

func (a *app) diskConflictDialog() {
	a.disk.conflict = ui.NewSignal[*diskConflict](nil)
	size := ui.Current().Size()
	ui.DynamicOn(a.disk.conflict.Get, func(review *diskConflict) {
		if review == nil {
			return
		}
		d := review.check.watched.doc
		title := loc.DiskChange(d.title())
		open := ui.NewSignal(true)
		closePanel := func() { open.Set(false) }
		ui.Watch(open.Get, func(on, _ bool) {
			if !on && a.disk.conflict.Peek() == review {
				a.disk.conflict.Set(nil)
			}
		})
		ui.DialogBase(open, func(back, panel ui.Element) {
			back.Style(s.Background(s.RGBA(0, 0, 0, .48)))
			panel.Label(title).OnShortcut(0, ui.KeyEscape, closePanel).Style(s.Dynamic(func() s.Attr {
				v := size.Get()
				return s.Of(s.Width(v.Width-36), s.Height(v.Height-72), s.Y(14))
			}), s.BorderWidth(1), s.BorderColor(pickBorder), s.Radius(8), s.Overflow(s.Clip),
				s.Background(canvas), s.TextColor(ink), s.FontSize(13))
			ui.Row().Style(fixedRow, s.Height(36), s.PaddingX(12), s.Gap(8), settingsRule, a.bg(tpPanelBG)).Children(func() {
				icon(diffIcon, 16).Style(a.fg(tpLink))
				ui.Text(title).Style(single, flex, s.FontWeight(s.Semibold)).Tooltip(d.path)
				iconButton(closeIcon, loc.Close(), closePanel)
			})
			ui.Row().Style(fixedRow, s.Height(32), settingsRule).Children(func() {
				ui.Text(diskVersionLabel(loc.DiskVersion(), review.disk.Encoding(), review.diff.Old)).Style(single, small, s.PaddingX(12), s.Width(s.Percent(50)))
				ui.Text(diskVersionLabel(loc.DiskLocal(), d.encoding.Peek(), d.buffer)).Style(single, small, s.PaddingX(12), flex)
			})
			editor.DiffView(review.diff).Style(fill, s.Height(0))
			ui.Row().Style(fixedRow, s.Height(48), s.PaddingX(12), s.Gap(8), s.Justify(s.End), a.bg(tpPanelBG), s.BorderWidth(1, 0, 0, 0), s.BorderColor(pickBorder)).Children(func() {
				ui.Button(loc.DiskUseVersion()).OnClick(func() { a.resolveDiskConflict(review, false) })
				ui.Button(loc.DiskOverwrite()).OnClick(func() { a.resolveDiskConflict(review, true) })
				ui.Button(loc.Cancel()).OnClick(closePanel).Focus()
			})
		})
	})
}
