package app

import (
	"errors"
	"os"
	"path/filepath"
	"time"

	"github.com/egoist/mygo/ui"

	"mte/internal/loc"
	"mte/internal/textfile"
	"mte/internal/workspace"
)

type diskMonitor struct {
	files    map[*textModel]*watchedFile
	conflict *ui.Signal[*diskConflict]
	poke     func()
}

func (m *diskMonitor) checkNow() {
	if m.poke != nil {
		m.poke()
	}
}

type watchedFile struct {
	doc     *document
	stamp   os.FileInfo
	blocked bool
	orphan  bool
}

func (m *diskMonitor) dialogOpen() bool { return m.conflict != nil && m.conflict.Peek() != nil }

// Stat only open files, not their whole directories. A single background
// worker bounds concurrency even after a large workspace replacement.
// Recheck contents when returning to the window, including changes that
// preserved both size and mtime. Saving always verifies the checksum too.
func (a *app) watchOpenFiles() {
	c := ui.Current()
	ui.Watch(func() bool {
		return c.WindowActive().Get() && len(a.tabs.Get()) > 0
	}, func(enabled, _ bool) {
		if !enabled {
			return
		}
		stopped := false
		running := false
		again := false
		var cancel func()
		var poll func(bool)
		poll = func(force bool) {
			if running {
				again = true
				return
			}
			var batch []fileCheck
			for _, w := range a.disk.files {
				if w.canRead(a) {
					batch = append(batch, w.check(a))
				}
			}
			reschedule := func() {
				running = false
				if stopped {
					return
				}
				if again {
					again = false
					poll(false)
					return
				}
				cancel = c.After(1500*time.Millisecond, func() { poll(false) })
			}
			if len(batch) == 0 {
				reschedule()
				return
			}
			running = true
			go func() {
				for _, check := range batch {
					info, err := os.Lstat(check.path)
					if sameStamp(info, check.stamp) && (!force || info.Size() > largeFileOptimizeBytes) {
						continue
					}
					var text string
					var disk *textfile.File
					var unchanged bool
					if err == nil {
						if check.sameDigest() {
							unchanged = true
						} else {
							text, disk, err = check.read()
						}
					}
					c.Post(func() {
						if stopped || !check.current(a) {
							return
						}
						w := check.watched
						w.stamp = info
						d := w.doc
						switch {
						case err != nil:
							if !w.blocked {
								a.diskError(d, err)
							}
							w.blocked = true
						case unchanged || d.file.SameContent(disk):
							if w.orphan {
								d.diverged = false
								d.version.Notify()
							}
							w.blocked, w.orphan = false, false
							a.dismissNotification(diskToastID(d))
						case d.modified():
							if !w.blocked {
								a.notifyDiskConflict(d, false)
							}
							w.blocked = true
						default:
							a.reloadText(d, text, disk)
						}
					})
				}
				c.Post(reschedule)
			}()
		}
		a.disk.poke = func() {
			if stopped {
				return
			}
			if running {
				again = true
				return
			}
			if cancel != nil {
				cancel()
				cancel = nil
			}
			poll(false)
		}
		ui.OnCleanup(func() {
			stopped = true
			a.disk.poke = nil
			if cancel != nil {
				cancel()
			}
		})
		poll(true)
	})
}

func sameStamp(a, b os.FileInfo) bool {
	return a != nil && b != nil && os.SameFile(a, b) && a.Size() == b.Size() && a.ModTime().Equal(b.ModTime())
}

// No mutable editor or File fields are read by the disk worker. In
// particular a save may have changed the baseline while the read ran.
type fileCheck struct {
	watched    *watchedFile
	path, root string
	stamp      os.FileInfo
	encoding   textfile.Encoding
	base       [32]byte
}

func (w *watchedFile) check(a *app) fileCheck {
	d := w.doc
	return fileCheck{w, d.path, a.root.Peek(), w.stamp, d.encoding.Peek(), d.file.Fingerprint()}
}

func (w *watchedFile) canRead(a *app) bool {
	d := w.doc
	return a.disk.files[d.textModel] == w && !d.forcedBinary && !d.saving.Peek() &&
		!pathInside(d.path, a.files.moving) && !a.disk.dialogOpen()
}

func (f fileCheck) current(a *app) bool {
	d := f.watched.doc
	return f.watched.canRead(a) && f.path == d.path && f.encoding == d.encoding.Peek() &&
		f.base == d.file.Fingerprint() && !composingText(a.tabs.viewsOf(d))
}

func (f fileCheck) sameDigest() bool {
	if pathInside(f.path, f.root) {
		rel, err := filepath.Rel(f.root, f.path)
		if err != nil || workspace.CheckEntry(f.root, workspace.Entry{Path: rel}) != nil {
			return false
		}
	}
	return textfile.SameDigest(f.path, f.base)
}

func (f fileCheck) read() (string, *textfile.File, error) {
	// Keep explicitly chosen legacy encodings, but detect UTF byte-order
	// marks again when another application has replaced the file.
	preferred := f.encoding
	if preferred == textfile.UTF8BOM || preferred == textfile.UTF16BE || preferred == textfile.UTF16LE {
		preferred = ""
	}
	if pathInside(f.path, f.root) {
		return readGitDocument(f.root, f.path, preferred)
	}
	return textfile.OpenPreferred(f.path, "", preferred)
}

func (a *app) reloadText(d *document, text string, disk *textfile.File) {
	w := a.disk.files[d.textModel]
	w.blocked, w.orphan = false, false
	d.diverged = false
	reloadFromDisk(a.tabs.viewsOf(d), text, disk)
	a.dismissNotification(diskToastID(d))
	a.reloadContents()
}

func diskToastID(d *document) string { return "disk:" + d.path }

func (a *app) diskError(d *document, err error) {
	title, message := loc.DiskChange(d.title()), err.Error()
	if errors.Is(err, os.ErrNotExist) {
		message = loc.DiskMissing()
		if !d.modified() {
			// A deleted clean document may now be the only copy.
			a.disk.files[d.textModel].orphan = true
			d.diverged = true
			d.version.Notify()
		}
	}
	a.notify(notificationRequest{
		ID:          diskToastID(d),
		Severity:    notificationError,
		Title:       title,
		Description: message,
		Timeout:     12 * time.Second,
		Actions: []notificationAction{{
			Label:   loc.DiskSaveCopy(),
			Primary: true,
			Run: func() {
				if w := a.disk.files[d.textModel]; w != nil && w.canRead(a) && a.canRunMenu(false) {
					a.saveAs(w.doc, w.doc.encoding.Peek(), nil)
				}
			},
		}},
	})
}
