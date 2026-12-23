package app

import (
	"context"
	"errors"
	"maps"
	"strconv"
	"time"

	"github.com/egoist/mygo/ui"

	"mte/internal/loc"
	"mte/internal/workspace"
)

const resultLimit = 300

type searchQuery struct {
	text    string
	paths   bool
	quick   bool
	options workspace.SearchOptions
}

type searchRequest struct {
	searchQuery
	refresh  int
	versions map[*document]uint64
}

type searchBatch struct {
	hits               []workspace.ContentMatch
	message            string
	pending, truncated bool
	complete           bool
	cancel             context.CancelFunc // Only available while the search is pending.
}

func (q searchQuery) find(ctx context.Context, root string, buffers map[string]func() string) ([]workspace.ContentMatch, bool, error) {
	if q.paths {
		return workspace.SearchPathsFiltered(ctx, root, q.text, resultLimit, q.options.Exclusions)
	}
	if q.quick {
		return workspace.SearchContentFiltered(ctx, root, q.text, resultLimit, buffers, q.options.Exclusions)
	}
	return workspace.SearchWithOptions(ctx, root, q.text, q.options, resultLimit, buffers)
}

// The sidebar and Quick Open share debounce, cancellation and live buffers.
// Each view owns its query and results, so switching modes cannot overwrite
// a search in the sidebar or apply a result from a disposed picker.
func watchSearch(a *app, root string, query func() searchQuery, show func(searchBatch)) {
	c := ui.Current()
	ui.WatchFunc(func() searchRequest {
		q := searchRequest{searchQuery: query(), refresh: a.refresh.Get()}
		q.options.Exclusions = a.prefs.searchExclusions.Get()
		if !q.paths && q.text != "" {
			q.versions = make(map[*document]uint64)
			for _, d := range a.tabs.Get() {
				if d.edit == nil || d.isUntitled() {
					continue
				}
				rel := a.relative(d.path)
				if q.options.Folder != "" && !pathInside(rel, q.options.Folder) {
					continue
				}
				if !q.options.Exclusions.Hidden(rel, false) && (d.dirty() || q.options.OpenFilesOnly) {
					q.versions[d] = d.edit.Buffer.Version()
				}
			}
		}
		return q
	}, func(q, _ searchRequest) {
		if root == "" {
			show(searchBatch{message: loc.QuickNoFolder()})
			return
		}
		if !q.paths && q.text == "" {
			show(searchBatch{message: loc.QuickEnterText()})
			return
		}
		ctx, cancel := context.WithCancel(context.Background())
		show(searchBatch{message: loc.QuickSearching(), pending: true, cancel: cancel})
		stop := c.After(120*time.Millisecond, func() {
			if ctx.Err() != nil {
				return
			}
			// Only immutable snapshots cross the UI thread boundary.
			buffers := make(map[string]func() string, len(q.versions))
			for d := range q.versions {
				snap := d.edit.Buffer.Snapshot()
				if snap.Len() > workspace.MaxSearchBytes {
					// Skip both snap.String() allocation and stale disk fallback.
					buffers[a.relative(d.path)] = func() string { return "" }
					continue
				}
				buffers[a.relative(d.path)] = snap.String
			}
			go func() {
				rows, more, err := q.find(ctx, root, buffers)
				c.Post(func() {
					if ctx.Err() != nil {
						return
					}
					if err != nil {
						message := err.Error()
						switch {
						case errors.Is(err, workspace.ErrSearchPattern):
							message = loc.SearchBadRegex()
						case errors.Is(err, workspace.ErrSearchGlob):
							message = loc.SearchBadGlob()
						}
						show(searchBatch{message: message})
						return
					}
					batch := searchBatch{hits: rows, truncated: more, complete: true}
					if q.quick || q.paths {
						batch.message = loc.QuickResultCount(len(rows))
						if more {
							batch.message = loc.QuickLimitedResults(strconv.Itoa(resultLimit))
						}
					} else if len(rows) == 0 {
						batch.message = loc.SearchNoHits()
					}
					show(batch)
				})
			}()
		})
		ui.OnCleanup(func() { stop(); cancel() })
	}, func(x, y searchRequest) bool {
		return x.searchQuery == y.searchQuery && x.refresh == y.refresh && maps.Equal(x.versions, y.versions)
	})
}
