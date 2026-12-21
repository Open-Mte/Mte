package app

import (
	"log"
	"math"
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
	// Keep replacement text and path filters in memory only.
	fields [searchFieldCount][]string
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

// Use an immutable list while browsing. A delayed load of the workspace's
// older terms cannot change which entry Down returns to.
type searchCursor struct {
	values []string
	index  int
}

func (c *searchCursor) active(value string) bool {
	return len(c.values) > 0 && c.values[c.index] == value
}

func (v *searchView) rememberSearch() {
	h := &v.controls.history
	r := v.results.Peek()
	if h.root == "" || h.root != v.root || !r.complete || r.query.paths {
		return
	}
	for which := replaceInput; which < searchFieldCount; which++ {
		if which == replaceInput && !v.controls.replacing.Peek() {
			continue
		}
		value := v.value(which).Peek()
		if value != "" && !v.cursors[which].active(value) {
			h.fields[which] = recentSearches(append([]string{value}, h.fields[which]...))
		}
	}
	if v.cursors[queryInput].active(r.query.text) || h.last == r.query.text {
		return
	}
	h.last = r.query.text
	terms := recentSearches(append([]string{h.last}, h.terms...))
	if !slices.Equal(terms, h.terms) {
		h.terms = terms
		h.sync(v.a.prefs.store, true)
	}
}

func (v *searchView) recallSearch(which searchInput, step int) {
	h := &v.controls.history
	cursor := &v.cursors[which]
	value := v.value(which)
	if !cursor.active(value.Peek()) {
		if step < 0 {
			return
		}
		terms := h.fields[which]
		if which == queryInput {
			terms = h.terms
		}
		draft := value.Peek()
		if len(terms) > 0 && terms[0] == draft {
			terms = terms[1:]
		}
		if len(terms) == 0 {
			return
		}
		*cursor = searchCursor{values: append([]string{draft}, terms...)}
	}
	cursor.index = min(len(cursor.values)-1, max(0, cursor.index+step))
	value.Set(cursor.values[cursor.index])
	v.inputs[which].SetTextSelection(0, math.MaxInt)
	if cursor.index == 0 {
		*cursor = searchCursor{}
	}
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
			h.fields = [searchFieldCount][]string{}
			v.cursors = [searchFieldCount]searchCursor{}
			h.sync(v.a.prefs.store, false)
		}
	})
	ui.Show(enabled, func() {
		c := ui.Current()
		// Searching is deliberately faster than saving history. Don't
		// record each prefix while the user is still typing a term.
		for which := range v.cursors {
			ui.Watch(v.value(searchInput(which)).Get, func(value, _ string) {
				if cursor := &v.cursors[which]; !cursor.active(value) {
					*cursor = searchCursor{}
				}
			})
		}
		type inputs struct {
			results *searchResults
			replace string
		}
		ui.Watch(func() inputs { return inputs{v.results.Get(), v.controls.replace.Get()} }, func(next, _ inputs) {
			r := next.results
			if r.query.text == "" {
				h.last = ""
			} else if r.complete {
				ui.OnCleanup(c.After(600*time.Millisecond, v.rememberSearch))
			}
		})
		ui.ButtonBase().Style(action, searchToolStyle).Label(loc.SearchHistory()).Tooltip(loc.SearchHistory()).Menu(func(m *ui.Menu) {
			v.a.stylePopupMenu(m)
			v.rememberSearch()
			if len(h.terms) == 0 {
				m.Item(loc.SearchHistoryEmpty()).Disabled(true)
				return
			}
			for _, query := range h.terms {
				m.Item(query).OnClick(func() {
					v.cursors = [searchFieldCount]searchCursor{}
					v.a.query.Set(query)
					v.a.focusSearch()
				})
			}
			m.Separator()
			m.Item(loc.SearchHistoryClear()).OnClick(func() {
				h.terms = nil
				h.fields = [searchFieldCount][]string{}
				v.cursors = [searchFieldCount]searchCursor{}
				h.sync(v.a.prefs.store, true)
			})
		}).Children(func() { icon(searchHistoryIcon, 16) })
	})
}
