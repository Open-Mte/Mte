package main

import (
	"log"
	"path/filepath"
	"slices"
	"strings"

	"github.com/egoist/mygo/ui"

	"mte/internal/pathutil"
	"mte/internal/settings"
)

const historyLimit = 20

type openHistory struct {
	store   settings.Store
	lastDir string
	recent  *ui.Signal[[]settings.RecentPath]
	pending chan struct{}
	dock    *dockHistory
}

func newHistory(store settings.Store) *openHistory {
	h, err := store.LoadHistory()
	if err != nil {
		log.Printf("读取打开记录失败：%v", err)
	}
	return &openHistory{store: store, lastDir: h.LastDir, recent: ui.NewSignalFunc(uniquePaths(h.Recent), slices.Equal)}
}

func uniquePaths(paths []settings.RecentPath) []settings.RecentPath {
	var recent []settings.RecentPath
	for _, entry := range paths {
		if !filepath.IsAbs(entry.Path) {
			continue
		}
		entry.Path = filepath.Clean(entry.Path)
		if slices.ContainsFunc(recent, func(other settings.RecentPath) bool {
			return pathutil.Same(other.Path, entry.Path)
		}) {
			continue
		}
		recent = append(recent, entry)
		if len(recent) == historyLimit {
			break
		}
	}
	return recent
}

func (h *openHistory) remember(path string, dir bool) {
	if path == "" {
		return
	}
	entry := settings.RecentPath{Path: path, Dir: dir}
	last := h.lastDir
	if dir {
		last = path
	}
	h.update(last, uniquePaths(append([]settings.RecentPath{entry}, h.recent.Peek()...)), true)
}

func (h *openHistory) relocate(from, to string) {
	paths := slices.Clone(h.recent.Peek())
	for i, entry := range paths {
		if pathInside(entry.Path, from) {
			paths[i].Path = ""
			if to != "" {
				paths[i].Path = to + strings.TrimPrefix(entry.Path, from)
			}
		}
	}
	h.update(h.lastDir, uniquePaths(paths), false)
}

func (a *app) clearHistory() {
	a.quick.recent = nil
	a.history.update(a.history.lastDir, nil, false)
}

func (h *openHistory) update(last string, recent []settings.RecentPath, opened bool) {
	if last == h.lastDir && slices.Equal(recent, h.recent.Peek()) {
		return
	}
	h.lastDir = last
	h.recent.Set(recent)
	if h.dock != nil {
		h.dock.sync(recent, opened)
	}
	if h.store.Dir == "" {
		return
	}
	// Each worker owns an immutable snapshot. A slower write must never
	// replace a newer history, even if the app quits immediately.
	prev, done := h.pending, make(chan struct{})
	h.pending = done
	go func() {
		defer close(done)
		if prev != nil {
			<-prev
		}
		if err := h.store.SaveHistory(settings.History{LastDir: last, Recent: recent}); err != nil {
			log.Printf("保存打开记录失败：%v", err)
		}
	}()
}

func (h *openHistory) wait() {
	if h.pending != nil {
		<-h.pending
		h.pending = nil
	}
}
