package app

import (
	"log"
	"os"
	"slices"

	"github.com/egoist/mygo"

	"mte/internal/settings"
)

type recentDocuments interface {
	RecentDocuments() []string
	AddRecentDocument(string) error
	ClearRecentDocuments() error
}

type dockHistory struct {
	docs     recentDocuments
	post     func(func())
	pending  bool
	revision int
}

// MyGo keeps ten items. Opening a document just promotes it, but startup,
// renames and deletions can require rebuilding the native list.
func (d *dockHistory) sync(recent []settings.RecentPath, opened bool) {
	d.revision++
	if len(recent) == 0 {
		d.pending = false
		d.clear()
		return
	}
	if opened && !d.pending {
		d.add(recent[0].Path)
		return
	}
	// Checking old paths may touch disconnected volumes. Never let a late
	// result restore entries the user has cleared or replaced meanwhile.
	d.pending = true
	revision := d.revision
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
		// RecentDocuments omits missing files, so comparing against it after
		// a deletion could leave the old path registered with the system.
		unchanged := revision == 1 && slices.Equal(paths, d.docs.RecentDocuments())
		d.post(func() {
			if revision != d.revision {
				return
			}
			d.pending = false
			if unchanged {
				return
			}
			d.clear()
			for _, path := range slices.Backward(paths) {
				d.add(path)
			}
		})
	}()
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
