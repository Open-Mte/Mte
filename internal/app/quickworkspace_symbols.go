package app

import (
	"context"
	"fmt"
	"maps"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"

	"mte/internal/loc"
	"mte/internal/symbols"
	"mte/internal/workspace"
)

type workspaceSymbolIndex struct {
	rows []*workspace.SymbolMatch
	done bool
	err  error
}

// Publish immutable prefixes so a large workspace is navigable before the
// walk finishes. Exact lookups keep only the matching declarations.
func (a *app) workspaceSymbols(root, exact string) *ui.Signal[*workspaceSymbolIndex] {
	c := ui.Current()
	index := ui.NewSignal[*workspaceSymbolIndex](nil)
	type source struct {
		buf     *editor.Buffer
		lang    *editor.Language
		version uint64
	}
	type scope struct {
		refresh int
		rules   *workspace.Exclusions
		open    map[string]source
	}
	ui.WatchFunc(func() scope {
		next := scope{a.refresh.Get(), a.prefs.searchExclusions.Get(), make(map[string]source)}
		for _, d := range a.tabs.Get() {
			if d.edit == nil || d.isUntitled() {
				continue
			}
			path := a.relative(d.path)
			if !filepath.IsLocal(path) || next.rules.Hidden(path, false) {
				continue
			}
			next.open[path] = source{d.edit.Buffer, d.language.Get(), d.contentVersion()}
		}
		return next
	}, func(next, _ scope) {
		buffers := make(map[string]workspace.SymbolBuffer, len(next.open))
		for path, doc := range next.open {
			buffers[path] = workspace.SymbolBuffer{Snapshot: doc.buf.Snapshot(), Language: doc.lang}
		}
		index.Set(nil)
		ctx, cancel := context.WithCancel(context.Background())
		ui.OnCleanup(cancel)
		scan := func() {
			var all []*workspace.SymbolMatch
			publish := func(done bool, err error) {
				snapshot := &workspaceSymbolIndex{rows: slices.Clip(all), done: done, err: err}
				c.Post(func() {
					if ctx.Err() == nil {
						index.Set(snapshot)
					}
				})
			}
			last, count := time.Now(), 0
			err := workspace.WalkNamedSymbols(ctx, root, next.rules, buffers, exact, func(batch []workspace.SymbolMatch) {
				for i := range batch {
					all = append(all, &batch[i])
				}
				// Space out snapshots as the index grows to bound repeated ranking.
				if len(all) >= count+count/2 && time.Since(last) >= 80*time.Millisecond {
					publish(false, nil)
					last, count = time.Now(), len(all)
				}
			})
			if ctx.Err() == nil {
				publish(true, err)
			}
		}
		if exact == "" {
			go scan()
		} else {
			// Editing a #= query changes the walk, unlike fuzzy filtering.
			ui.OnCleanup(c.After(120*time.Millisecond, func() { go scan() }))
		}
	}, func(a, b scope) bool {
		return a.refresh == b.refresh && a.rules == b.rules && maps.Equal(a.open, b.open)
	})
	return index
}

// Small queries update in the input frame. Dispose larger searches when a
// new query or index supersedes them, including any result already posted.
func (idx *workspaceSymbolIndex) search(term string, show func([]*workspace.SymbolMatch)) {
	symbol := func(hit *workspace.SymbolMatch) symbols.Symbol { return hit.Symbol }
	if term == "" || len(idx.rows) <= 5000 {
		show(filterSymbols(context.Background(), idx.rows, term, symbol))
		return
	}
	c := ui.Current()
	ctx, cancel := context.WithCancel(context.Background())
	ui.OnCleanup(cancel)
	go func() {
		hits := filterSymbols(ctx, idx.rows, term, symbol)
		c.Post(func() {
			if ctx.Err() == nil {
				show(hits)
			}
		})
	}()
}

func (a *app) workspaceSymbolInput(query *ui.Signal[string], input *ui.TextInputElement) {
	root := a.root.Peek()
	if root == "" {
		input.OnSubmit(nil).OnTextKey(nil)
		a.pickEmptyRow(loc.QuickNoFolder)
		return
	}
	c := ui.Current()
	results := ui.NewSignalFunc([]*workspace.SymbolMatch(nil), slices.Equal)
	selected := ui.NewSignal[*workspace.SymbolMatch](nil)
	message := ui.NewSignal(loc.QuickLoadingSymbols())
	var pending, queued, navigated bool
	accept := func(hit *workspace.SymbolMatch) {
		if hit == nil || !a.quick.open.Peek() || a.root.Peek() != root {
			return
		}
		a.quick.open.Set(false)
		a.openFile(filepath.Join(root, hit.Path), hit.Line+1, hit.Column+1)
	}
	key := func(hit *workspace.SymbolMatch) *workspace.SymbolMatch { return hit }
	var list *ui.ListElement[*workspace.SymbolMatch, *workspace.SymbolMatch]
	input.OnSubmit(func() {
		if pending {
			queued = true
			return
		}
		accept(selected.Peek())
	}).OnTextKey(func(k ui.TextKey) bool {
		// A modifier-click can leave the pointer over a result's path
		// tooltip. Escape should cancel the lookup in a single press.
		if k.Key == ui.KeyEscape && k.Mods == 0 && !input.Composing() {
			a.quick.open.Set(false)
			return true
		}
		if !movePick(k, results.Peek(), key, selected, list) {
			return false
		}
		navigated = selected.Peek() != nil
		if navigated {
			queued = false
		}
		return true
	})
	ui.Show(func() bool { return len(results.Get()) == 0 }, func() {
		a.pickEmptyRow(message.Get)
	}, func() {
		ui.Text(message).Role(ui.RoleStatus).Style(single, small, s.Padding(2, 10))
	})
	list = ui.List(results, key, func(hit *workspace.SymbolMatch, row ui.ListRow) {
		item := row.Element().Style(a.listRowStyle(row.Selected)).OnClick(func() { accept(hit) }).Tooltip(hit.Path)
		ui.Effect(func() {
			if row.Selected() {
				input.ActiveDescendant(item)
			}
		})
		detail := s.Of(small, s.When(row.Selected, s.TextColor(pickStrong)))
		mark := symbolMark(hit.Kind)
		ui.Column().Style(flex, s.Gap(2)).Children(func() {
			ui.Row().Style(fixedRow, s.Gap(6)).Children(func() {
				icon(mark.icon, 15).Style(a.fg(mark.color))
				ui.Text(hit.Name).Style(single, s.MaxWidth(s.Percent(52)))
				ui.Text(hit.Container).Style(single, flex, detail)
				ui.Text(mark.label()).Style(detail, s.NoShrink(true))
				ui.Text(loc.Location(strconv.Itoa(hit.Line+1), strconv.Itoa(hit.DisplayColumn))).Style(detail, s.NoShrink(true))
			})
			ui.Row().Style(fixedRow, s.Gap(6)).Children(func() {
				a.fileMark(hit.Path)
				ui.Text(filepath.ToSlash(hit.Path)).Style(single, flex, detail)
			})
		})
	}).Select(selected).KeepFocus().SelectionColor(s.Transparent).SelectionTextColor(ink).
		RowStyle(s.Of(pickRowLayout, s.PaddingRight(17))).RowHeight(43).RowLabel(func(hit *workspace.SymbolMatch) string {
		return fmt.Sprintf("%s %s %s:%d:%d", hit.Name, hit.Container, hit.Path, hit.Line+1, hit.DisplayColumn)
	}).Label(loc.QuickWorkspaceSymbols())
	input.Controls(list.Element)
	ui.OnCleanup(func() { input.ActiveDescendant(ui.Element{}); input.Controls(ui.Element{}) })
	size := c.Size()
	list.ScrollbarStyle(pickScrollbar).Style(s.Width(s.Fill),
		s.When(func() bool { return len(results.Get()) > 0 }, pickListUnderPad),
		s.Height(func() float32 {
			available := size.Get().Height - pickPanelTop - 100
			n := min(8, len(results.Get()), max(0, int(available/43)))
			if n == 0 {
				return 0
			}
			return 43*float32(n) + 6
		}))

	clear := func(label string) {
		results.Set(nil)
		selected.Set(nil)
		input.ActiveDescendant(ui.Element{})
		message.Set(label)
	}
	refresh := func(index *ui.Signal[*workspaceSymbolIndex], term string) {
		pending, queued, navigated = true, false, false
		var localRows []*workspace.SymbolMatch
		var lspRows []*workspace.SymbolMatch
		localDone := false
		lspDone := !a.lsp.hasWorkspaceSymbolServers()
		if !lspDone {
			sessions := a.lsp.snapshotWorkspaceSymbolServers()
			ctx, cancel := context.WithCancel(context.Background())
			ui.OnCleanup(cancel)
			cancelTimer := ui.Current().After(120*time.Millisecond, func() {
				go func() {
					hits := queryLSPWorkspaceSymbols(ctx, sessions, root, term)
					if ctx.Err() != nil {
						return
					}
					a.lsp.post(func() {
						if ctx.Err() != nil {
							return
						}
						lspRows = hits
						lspDone = true
						rows := mergeLSPWorkspaceSymbols(lspRows, localRows)
						allDone := localDone && lspDone
						if len(rows) == 0 {
							pending = !allDone
							if pending {
								clear(loc.QuickLoadingSymbols())
							} else {
								clear(loc.QuickNoSymbols())
								queued = false
							}
							return
						}
						pending = false
						results.Set(rows)
						if allDone {
							message.Set(loc.QuickResultCount(len(rows)))
						} else {
							message.Set(loc.QuickLoadingSymbols())
						}
						if navigated {
							if i := slices.Index(rows, selected.Peek()); i >= 0 {
								list.ScrollTo(i, 0)
								return
							}
						}
						selected.Set(rows[0])
						list.ScrollTo(0, s.Start)
						if queued && allDone {
							accept(rows[0])
						}
					})
				}()
			})
			ui.OnCleanup(cancelTimer)
		}
		ui.Watch(index.Get, func(snapshot, _ *workspaceSymbolIndex) {
			if snapshot == nil {
				pending, navigated = true, false
				clear(loc.QuickLoadingSymbols())
				return
			}
			if snapshot.err != nil {
				pending, queued = false, false
				clear(snapshot.err.Error())
				return
			}
			if pending {
				clear(loc.QuickSearching())
			}
			snapshot.search(term, func(rows []*workspace.SymbolMatch) {
				localRows = rows
				localDone = snapshot.done
				merged := mergeLSPWorkspaceSymbols(lspRows, localRows)
				allDone := localDone && lspDone
				if len(merged) == 0 {
					pending = !allDone
					if pending {
						clear(loc.QuickLoadingSymbols())
					} else {
						clear(loc.QuickNoSymbols())
						queued = false
					}
					return
				}
				pending = false
				results.Set(merged)
				if allDone {
					message.Set(loc.QuickResultCount(len(merged)))
				} else {
					message.Set(loc.QuickLoadingSymbols())
				}
				if navigated {
					if i := slices.Index(merged, selected.Peek()); i >= 0 {
						list.ScrollTo(i, 0)
						return
					}
				}
				selected.Set(merged[0])
				list.ScrollTo(0, s.Start)
				if queued && allDone {
					accept(merged[0])
				}
			})
		})
	}

	// Ordinary # queries share one scan. Entering or editing #= disposes
	// that scan, its retained rows and any pending selection.
	ui.Watch(func() string {
		if term := strings.TrimSpace(strings.TrimPrefix(query.Get(), "#")); strings.HasPrefix(term, "=") {
			return term
		}
		return ""
	}, func(exact, _ string) {
		if exact == "=" {
			pending, queued, navigated = false, false, false
			clear(loc.QuickNoSymbols())
			return
		}
		if exact != "" {
			refresh(a.workspaceSymbols(root, exact[1:]), "")
			return
		}
		index := a.workspaceSymbols(root, "")
		ui.Watch(query.Get, func(text, _ string) {
			refresh(index, strings.TrimSpace(strings.TrimPrefix(text, "#")))
		})
	})
}
