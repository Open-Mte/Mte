package app

import (
	"strconv"
	"time"

	"github.com/egoist/mygo/ui"
)

func (a *app) toggleAutoSave() {
	scope := userScope
	if a.root.Peek() != "" && a.prefs.layers[workspaceScope].Peek()[autoSave] != "" {
		scope = workspaceScope
	}
	value := "off"
	if a.pref(autoSave) == "off" {
		value = "afterDelay"
	}
	a.changePreference(scope, autoSave, value)
}

// The open document list is deduplicated by buffer, including hidden tabs
// and the same file displayed in several editor groups.
func (a *app) watchDiskAndAutoSave() {
	c := ui.Current()
	a.disk.files = make(map[*textModel]*watchedFile)
	a.diskConflictDialog()
	ui.For(a.tabs.Get, func(d *document) *document { return d }, func(d *document) {
		if d.edit == nil || d.file == nil || d.isUntitled() {
			return
		}
		w := &watchedFile{doc: d}
		a.disk.files[d.textModel] = w
		ui.OnCleanup(func() {
			if a.disk.files[d.textModel] == w {
				delete(a.disk.files, d.textModel)
				a.dismissNotification(diskToastID(d))
			}
		})
		a.watchDelayedSave(d)
	})
	a.watchOpenFiles()

	// Changing tabs can unmount a previous editor before its focus
	// watcher fires. The active document also covers those transitions.
	ui.Watch(a.current, func(_, prev *document) {
		if prev != nil && a.pref(autoSave) == "onFocusChange" {
			a.tryAutoSave(prev)
		}
	})
	ui.Watch(c.WindowActive().Get, func(active, wasActive bool) {
		if !active && wasActive {
			switch a.pref(autoSave) {
			case "onWindowChange":
				for _, d := range a.tabs.Peek() {
					a.tryAutoSave(d)
				}
			case "onFocusChange":
				a.tryAutoSave(a.current())
			}
		}
	})
}

func (a *app) watchEditorBlur(view ui.Element, d *document) {
	ui.Watch(view.FocusWithin, func(focused, wasFocused bool) {
		if wasFocused && !focused && a.pref(autoSave) == "onFocusChange" {
			a.tryAutoSave(d)
		}
	})
}

func (a *app) watchDelayedSave(d *document) {
	type pending struct {
		rev   fileRevision
		delay string
	}
	c := ui.Current()
	ui.Watch(func() pending {
		a.root.Get() // A workspace switch replaces the settings layer.
		if a.prefs.get(autoSave, workspaceScope) != "afterDelay" || !d.dirty() {
			return pending{}
		}
		return pending{revision(d), a.prefs.get(autoSaveDelay, workspaceScope)}
	}, func(req, _ pending) {
		if req.delay == "" {
			return
		}
		ms, _ := strconv.Atoi(req.delay)
		var cancel func()
		var attempt func()
		attempt = func() {
			if d.saving.Peek() || composingText(a.tabs.viewsOf(d)) {
				cancel = c.After(200*time.Millisecond, attempt)
				return
			}
			if req.rev == revision(d) {
				a.tryAutoSave(d)
			}
		}
		cancel = c.After(time.Duration(ms)*time.Millisecond, attempt)
		ui.OnCleanup(func() { cancel() })
	})
}

func (a *app) tryAutoSave(d *document) {
	if d == nil || d.edit == nil || d.edit.ReadOnly || d.isUntitled() ||
		d.saving.Peek() || !d.modified() || a.confirm.Peek() || a.files.confirm.Peek() ||
		pathInside(d.path, a.files.moving) || a.disk.dialogOpen() || a.sessionBusy() {
		return
	}
	w := a.disk.files[d.textModel]
	if w == nil || w.blocked || w.doc.path != d.path {
		return
	}
	if views := a.tabs.viewsOf(d); len(views) > 0 && !composingText(views) {
		a.save(views[0], nil)
	}
}
