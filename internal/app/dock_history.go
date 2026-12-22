package app

import (
	"log"
	"os"
	"slices"
	"time"

	"github.com/egoist/mygo"

	"mte/internal/settings"
)

// macOS NSDocumentController communicates with sharedfilelistd asynchronously
// over XPC; adding entries immediately after clearRecentDocuments can race and
// drop items on cold start.
const dockClearDelay = 250 * time.Millisecond

type recentDocuments interface {
	AddRecentDocument(string) error
	ClearRecentDocuments() error
}

type dockHistory struct {
	docs       recentDocuments
	post       func(func())
	clearDelay time.Duration
	pending    bool
	revision   int
}

// MyGo keeps ten items. Opening a document just promotes it, but startup,
// renames and deletions can require rebuilding the native list.
func (d *dockHistory) sync(recent []settings.RecentPath, opened bool) {
	d.revision++
	revision := d.revision
	if len(recent) == 0 {
		d.clear()
		d.pending = true
		d.afterClear(revision, func() { d.pending = false })
		return
	}
	if opened && !d.pending {
		d.add(recent[0].Path)
		return
	}
	// Checking old paths may touch disconnected volumes. Never let a late
	// result restore entries the user has cleared or replaced meanwhile.
	d.pending = true
	go func() {
		var paths []string
		for _, item := range recent {
			if _, err := os.Stat(item.Path); err == nil {
				paths = append(paths, item.Path)
				if len(paths) == 10 {
					break
				}
			}
		}
		d.post(func() {
			if revision != d.revision {
				return
			}
			d.clear()
			d.afterClear(revision, func() {
				d.pending = false
				for _, path := range slices.Backward(paths) {
					d.add(path)
				}
			})
		})
	}()
}

func (d *dockHistory) afterClear(revision int, fn func()) {
	if d.clearDelay <= 0 {
		fn()
		return
	}
	time.AfterFunc(d.clearDelay, func() {
		d.post(func() {
			if revision == d.revision {
				fn()
			}
		})
	})
}

func (d *dockHistory) add(path string) {
	if err := d.docs.AddRecentDocument(path); err != nil {
		log.Printf("添加 Dock 最近打开记录失败：%v", err)
	}
}

func (d *dockHistory) clear() {
	if err := d.docs.ClearRecentDocuments(); err != nil {
		log.Printf("清除 Dock 最近打开记录失败：%v", err)
	}
}

// Dock selections may arrive before the main window exists at launch.
func (a *app) openFromDock(path string) {
	mygo.App.WhenReady(func() {
		if a.manager != nil {
			a.manager.openExternalPath(path)
			return
		}
		if a.win == nil || a.win.IsDestroyed() {
			return
		}
		a.win.Restore()
		a.win.Show()
		a.win.Update(func() {
			if a.canRunMenu(false) {
				a.openPath(path)
			}
		})
	})
}
