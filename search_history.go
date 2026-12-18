package main

import (
	"log"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"mte/internal/loc"
	"mte/internal/settings"
)

const searchHistoryLimit = 20

type searchHistory struct {
	root    string
	last    string
	terms   []string
	pending chan struct{}
}

func (h *searchHistory) wait() {
	if h.pending != nil {
		<-h.pending
	}
}

func recentSearches(queries []string) []string {
	terms := make([]string, 0, searchHistoryLimit)
	for _, q := range queries {
		// The settings store caps JSON at 64 KiB, including escaped text.
		if len(q) > 512 || strings.TrimSpace(q) == "" || strings.ContainsAny(q, "\x00\r\n") || slices.Contains(terms, q) {
			continue
		}
		terms = append(terms, q)
		if len(terms) == searchHistoryLimit {
			break
		}
	}
	return terms
}

// Serialize loads and updates, including a workspace switch with a write
// still pending. A search completed during initial load keeps older terms.
func (h *searchHistory) sync(store settings.Store, save bool) {
	if store.Dir == "" || h.root == "" {
		return
	}
	c, root, terms := ui.Current(), h.root, h.terms
	prev, done := h.pending, make(chan struct{})
	h.pending = done
	go func() {
		defer close(done)
		if prev != nil {
			<-prev
		}
		if !save || len(terms) > 0 {
			older, err := store.LoadSearchHistory(root)
			if err != nil {
				log.Printf("读取搜索历史失败：%v", err)
				return
			}
			terms = recentSearches(slices.Concat(terms, older))
			c.Post(func() {
				if h.pending == done && h.root == root {
					h.terms = terms
				}
			})
		}
		if save {
			if err := store.SaveSearchHistory(root, terms); err != nil {
				log.Printf("保存搜索历史失败：%v", err)
			}
		}
	}()
}

func (v *searchView) rememberSearch() {
	h := &v.controls.history
	r := v.results.Peek()
	if h.root == "" || h.root != v.root || v.historyIndex >= 0 || !r.complete || h.last == r.query.text {
		return
	}
	h.last = r.query.text
	terms := recentSearches(append([]string{h.last}, h.terms...))
	if !slices.Equal(terms, h.terms) {
		h.terms = terms
		h.sync(v.a.prefs.store, true)
	}
}

func (v *searchView) recallSearch(step int) {
	terms := v.controls.history.terms
	if len(terms) == 0 {
		return
	}
	if v.historyIndex < 0 {
		if step < 0 {
			return
		}
		v.historyDraft = v.a.query.Peek()
		if v.historyDraft == terms[0] {
			v.historyIndex = 0
		}
	}
	v.historyIndex = min(len(terms)-1, max(-1, v.historyIndex+step))
	query := v.historyDraft
	if v.historyIndex >= 0 {
		query = terms[v.historyIndex]
	}
	v.a.query.Set(query)
	v.a.focusSearch()
}

var searchHistoryIcon = glyph(`<path d="M3 12a9 9 0 1 1 3 6.7M3 5v7h7m2-5v5l4 2"/>`)

func (v *searchView) historyButton() {
	h := &v.controls.history
	enabled := func() bool { return v.a.prefs.get(searchHistoryEnabled, workspaceScope) == "true" }
	ui.Watch(enabled, func(on, _ bool) {
		root := v.root
		if !on {
			root = ""
		}
		if h.root != root {
			h.root, h.last, h.terms = root, "", nil
			v.historyIndex = -1
			h.sync(v.a.prefs.store, false)
		}
	})
	ui.Show(enabled, func() {
		c := ui.Current()
		// Searching is deliberately faster than saving history. Don't
		// record each prefix while the user is still typing a term.
		ui.Watch(v.results.Get, func(r, _ *searchResults) {
			if i := v.historyIndex; i >= 0 && (i >= len(h.terms) || h.terms[i] != r.query.text) {
				v.historyIndex = -1
			}
			if r.query.text == "" {
				h.last = ""
			} else if r.complete {
				ui.OnCleanup(c.After(600*time.Millisecond, v.rememberSearch))
			}
		})
		ui.ButtonBase().Style(action, searchToolStyle).Label(loc.SearchHistory()).Tooltip(loc.SearchHistory()).Menu(func(m *ui.Menu) {
			v.rememberSearch()
			if len(h.terms) == 0 {
				m.Item(loc.SearchHistoryEmpty()).Disabled(true)
				return
			}
			for _, query := range h.terms {
				m.Item(query).OnClick(func() {
					v.historyIndex = -1
					v.a.query.Set(query)
					v.a.focusSearch()
				})
			}
			m.Separator()
			m.Item(loc.SearchHistoryClear()).OnClick(func() {
				h.terms = nil
				v.historyIndex = -1
				h.sync(v.a.prefs.store, true)
			})
		}).Children(func() { icon(searchHistoryIcon, 16) })
	})
}
