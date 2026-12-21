package app

import (
	"context"
	"slices"
	"sort"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"

	"mte/internal/symbols"
)

// Only visible breadcrumbs and an expanded outline request automatic scans.
// Split views of one buffer share the extraction, not their current symbol.
type outlineSource struct {
	data      *ui.Signal[*fileOutline]
	readers   int
	request   outlineRequest
	published outlineRequest
	cancel    func()
}

type outlineRequest struct {
	version uint64
	lang    *editor.Language
}

type fileOutline struct {
	rows     []symbols.Symbol
	parent   map[symbols.Symbol]symbols.Symbol
	tooLarge bool
}

const (
	outlineMaxBytes = 1 << 20
	outlineMaxLines = 20000
	outlineMaxRows  = 5000
)

func (d *document) observeOutline() *ui.Signal[*fileOutline] {
	src := &d.outline
	if src.data == nil {
		src.data = ui.NewSignal[*fileOutline](nil)
	}
	src.readers++
	ui.OnCleanup(func() {
		src.readers--
		if src.readers == 0 {
			src.cancel()
			*src = outlineSource{}
		}
	})

	c := ui.Current()
	ui.Watch(func() outlineRequest {
		return outlineRequest{d.contentVersion(), d.language.Get()}
	}, func(next, _ outlineRequest) {
		if src.cancel != nil {
			if next == src.request {
				return
			}
			src.cancel()
		}
		// Keep the tree and breadcrumb stable while typing. Navigation
		// checks the published revision separately from the pending one.
		if next.lang != src.request.lang {
			src.data.Set(nil)
		}
		src.request = next
		src.cancel = func() {}
		if next.lang == nil {
			src.data.Set(&fileOutline{})
			return
		}
		snap := d.buffer.Snapshot()
		if snap.Len() > outlineMaxBytes || snap.LineCount() > outlineMaxLines {
			src.data.Set(&fileOutline{tooLarge: true})
			return
		}
		ctx, cancel := context.WithCancel(context.Background())
		stop := c.After(150*time.Millisecond, func() {
			go func() {
				index := scanOutline(ctx, next.lang, snap)
				c.Post(func() {
					if ctx.Err() != nil {
						return
					}
					src.published = next
					if old := src.data.Peek(); old != nil && old.tooLarge == index.tooLarge && slices.Equal(old.rows, index.rows) {
						return // Preserve collapsed nodes on body-only edits.
					}
					src.data.Set(index)
				})
			}()
		})
		src.cancel = func() { stop(); cancel() }
	})
	return src.data
}

func scanOutline(ctx context.Context, lang *editor.Language, snap editor.Snapshot) *fileOutline {
	index := &fileOutline{rows: symbols.Scan(ctx, lang, snap)}
	if len(index.rows) > outlineMaxRows {
		return &fileOutline{tooLarge: true}
	}
	// Prefer the nearest earlier declaration of a named container. A method
	// whose receiver is declared in another file remains a root in this file.
	index.parent = make(map[symbols.Symbol]symbols.Symbol)
	owners := make(map[string]symbols.Symbol)
	for _, row := range index.rows {
		if owner, ok := owners[row.Container]; ok {
			index.parent[row] = owner
		}
		switch row.Kind {
		case "field", "heading":
		case "variable", "constant", "property":
			if prev, ok := owners[row.Name]; !ok || prev.Kind == "variable" || prev.Kind == "constant" || prev.Kind == "property" {
				owners[row.Name] = row
			}
		default:
			owners[row.Name] = row
		}
	}
	return index
}

// The extractor supplies declaration starts, not scope ends. Follow the
// preceding declaration, including the first name on the caret's own line.
func (o *fileOutline) at(pos editor.Pos) symbols.Symbol {
	if o == nil {
		return symbols.Symbol{}
	}
	i := sort.Search(len(o.rows), func(i int) bool {
		row := o.rows[i]
		return row.Line > pos.Line || row.Line == pos.Line && row.Column > pos.Col
	})
	if i < len(o.rows) && o.rows[i].Line == pos.Line && (i == 0 || o.rows[i-1].Line < pos.Line) {
		return o.rows[i]
	}
	if i == 0 {
		return symbols.Symbol{}
	}
	return o.rows[i-1]
}

func (a *app) jumpToSymbol(d *document, sym symbols.Symbol) {
	a.revealSymbol(d, sym, true)
}

func (a *app) revealSymbol(d *document, sym symbols.Symbol, focus bool) {
	if sym.Name == "" || a.current() != d || d.showingPreview() || d.outline.data == nil ||
		d.outline.published != (outlineRequest{d.buffer.Version(), d.language.Peek()}) {
		return
	}
	if index := d.outline.data.Peek(); index == nil || !slices.Contains(index.rows, sym) {
		return
	}
	a.stopLoad()
	g := a.tabs.active.Peek()
	if focus {
		a.activate(g, g.index.Peek(), sym.Line+1, sym.Column+1)
		return
	}
	a.dismissComparison()
	a.selectGroup(g)
	if d.edit != nil {
		d.edit.GoTo(editor.Pos{Line: sym.Line, Col: sym.Column})
		a.nav.record(locationOf(g, d), true)
	}
}
