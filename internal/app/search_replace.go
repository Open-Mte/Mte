package app

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"

	"mte/internal/loc"
	"mte/internal/pathutil"
	"mte/internal/textfile"
	"mte/internal/workspace"
)

var errSearchStale = loc.Error(loc.SearchReplaceStale)

type searchReplacementMode uint8

const (
	inspectReplacements searchReplacementMode = iota
	previewReplacements
	applyReplacements
)

type searchReplacement struct {
	name string
	hits map[workspace.ContentMatch]bool

	// The worker uses only immutable copies of live editor state.
	live     *document
	before   fileRevision
	snapshot editor.Snapshot
	encoding textfile.Encoding

	disk   *textfile.File
	opened *document
	edits  []editor.Edit
	diff   *editor.DiffState
}

// Validate the entire selection before changing any buffer. A closed file is
// opened as an unsaved editor tab, with the normal save and undo semantics.
func (a *app) replaceSearchMatches(root, query, replacement string, opts workspace.SearchOptions, hits []workspace.ContentMatch, done func(error)) {
	a.planSearchReplacements(context.Background(), root, query, replacement, opts, hits, applyReplacements, func(targets []*searchReplacement, err error) {
		if err == nil {
			a.applySearchReplacements(targets)
		}
		done(err)
	})
}

// Count changed occurrences, including a zero for files with only no-op matches.
// Keep the expensive diff and editor construction for the selected file and
// confirmation respectively.
func (a *app) inspectSearchReplacements(ctx context.Context, root, query, replacement string, opts workspace.SearchOptions, hits []workspace.ContentMatch, done func(map[string]int, error)) {
	a.planSearchReplacements(ctx, root, query, replacement, opts, hits, inspectReplacements, func(targets []*searchReplacement, err error) {
		if err != nil {
			done(nil, err)
			return
		}
		counts := make(map[string]int, len(targets))
		for _, p := range targets {
			counts[p.name] = len(p.edits)
		}
		done(counts, nil)
	})
}

// Counts, preview and confirmation validate the same fingerprints, snapshots
// and expanded edits. Re-plan on confirmation to catch changes while viewing.
func (a *app) planSearchReplacements(ctx context.Context, root, query, replacement string, opts workspace.SearchOptions, hits []workspace.ContentMatch, mode searchReplacementMode, done func([]*searchReplacement, error)) {
	if ctx.Err() != nil {
		return
	}
	if root == "" || query == "" || len(hits) == 0 || len(hits) > resultLimit {
		done(nil, errSearchStale)
		return
	}
	var targets []*searchReplacement
	byPath := make(map[string]*searchReplacement)
	for _, hit := range hits {
		p := byPath[hit.Path]
		if p == nil {
			p = &searchReplacement{name: hit.Path, hits: make(map[workspace.ContentMatch]bool)}
			byPath[hit.Path] = p
			targets = append(targets, p)
		}
		hit.Path = ""
		p.hits[hit] = true
	}
	tabs, refresh := a.tabs.Peek(), a.refresh.Peek()
	layer := a.prefs.layers[workspaceScope]
	for _, d := range tabs {
		if d.edit == nil || d.isUntitled() {
			continue
		}
		if p := byPath[a.relative(d.path)]; p != nil {
			p.live, p.before = d, revision(d)
			p.snapshot, p.encoding = d.edit.Buffer.Snapshot(), d.encoding.Peek()
		}
	}
	// Run this check on the UI thread both before and after the worker.
	check := func() error {
		if a.files.busy || a.loading.Peek() {
			return errors.New(loc.FileBusy())
		}
		if a.root.Peek() != root || layer != a.prefs.layers[workspaceScope] || refresh != a.refresh.Peek() ||
			!slices.Equal(tabs, a.tabs.Peek()) || a.confirm.Peek() || a.files.confirm.Peek() {
			return errSearchStale
		}
		for _, p := range targets {
			d := p.live
			if d == nil {
				if opts.OpenFilesOnly {
					return errSearchStale
				}
				continue
			}
			if d.saving.Peek() {
				return errors.New(loc.SavingBusy())
			}
			if d.edit.ReadOnly {
				return errors.New(loc.FilesReadOnly())
			}
			if composingText(a.tabs.viewsOf(d)) || p.before != revision(d) || d.encoding.Peek() != p.encoding {
				return errSearchStale
			}
			if p.disk != nil && !d.file.SameContent(p.disk) {
				return textfile.ErrChanged
			}
		}
		return nil
	}
	if err := check(); err != nil {
		done(nil, err)
		return
	}
	c, preferred := ui.Current(), a.preferredEncoding()
	go func() {
		// Bound the input and expanded text retained across a batch, even
		// when each of the 300 matches is in a different large file.
		budget := 64 << 20
		var err error
		for _, p := range targets {
			if ctx.Err() != nil {
				return
			}
			if err = a.prepareSearchReplacement(ctx, root, query, replacement, opts, preferred, p, &budget, mode); err != nil {
				err = fmt.Errorf("%s · %w", p.name, err)
				break
			}
			if mode == inspectReplacements {
				// Only the count is needed after inspecting each file.
				clear(p.edits)
			}
		}
		c.Post(func() {
			if ctx.Err() != nil {
				return
			}
			if err == nil {
				err = check()
			}
			done(targets, err)
		})
	}()
}

func (a *app) prepareSearchReplacement(ctx context.Context, root, query, replacement string, opts workspace.SearchOptions, preferred textfile.Encoding, p *searchReplacement, budget *int, mode searchReplacementMode) error {
	if err := workspace.CheckEntry(root, workspace.Entry{Path: p.name}); err != nil {
		return err
	}
	path := filepath.Join(root, p.name)
	if pathutil.Spelling(path) != path {
		return errSearchStale
	}
	info, err := os.Lstat(path)
	if err != nil {
		return err
	}
	if info.Mode().Perm()&0222 == 0 {
		return errors.New(loc.FilesReadOnly())
	}
	original, f, err := textfile.OpenPreferred(path, p.encoding, preferred)
	if err != nil {
		return err
	}
	p.disk = f
	if p.live != nil {
		if p.snapshot.Len() > *budget {
			return errors.New(loc.SearchReplaceTooLarge())
		}
		// Preserve the snapshot's individual line endings in the trial
		// edit used to check the final encoded size and representability.
		var raw strings.Builder
		raw.Grow(p.snapshot.Len())
		if _, err := p.snapshot.WriteTo(&raw); err != nil {
			return err
		}
		original = raw.String()
	}
	*budget -= len(original)
	if *budget < 0 {
		return errors.New(loc.SearchReplaceTooLarge())
	}
	trial := editor.NewBuffer(original)
	text := trial.String()
	edits, _, err := workspace.ReplacementEdits(ctx, text, query, replacement, opts, resultLimit)
	if errors.Is(err, workspace.ErrReplacementTooLarge) {
		return errors.New(loc.SearchReplaceTooLarge())
	}
	if err != nil {
		return err
	}
	for _, e := range edits {
		// The hit includes the snapshot fingerprint, line, byte column,
		// length and preview. Apply only the selected occurrences.
		if !p.hits[e.Match] {
			continue
		}
		delete(p.hits, e.Match)
		if text[e.Start:e.End] == e.Text {
			continue
		}
		*budget -= len(e.Text)
		if *budget < 0 {
			return errors.New(loc.SearchReplaceTooLarge())
		}
		p.edits = append(p.edits, editor.Edit{Start: e.Start, End: e.End, Text: e.Text})
	}
	if len(p.hits) > 0 {
		return errSearchStale
	}
	if len(p.edits) == 0 {
		return nil
	}
	trial.Edit(p.edits...)
	// Adjacent capture expansions can cancel each other out.
	if !trial.Modified() {
		p.edits = nil
		return nil
	}
	if p.before.ending != "" {
		trial.SetLineEnding(p.before.ending)
	}
	if _, err := textfile.EncodedSize(trial, f.Encoding()); err != nil {
		return err
	}
	if mode == previewReplacements {
		before := editor.NewBuffer(original)
		language := editor.LanguageForText(path, text)
		before.SetLanguage(language)
		trial.SetLanguage(language)
		p.diff = a.newDiff(before, trial, editor.DiffSplit)
	} else if mode == applyReplacements && p.live == nil {
		p.opened = a.textDocument(path, original, f)
	}
	return nil
}

func (a *app) applySearchReplacements(targets []*searchReplacement) {
	var opened []*document
	for _, p := range targets {
		if len(p.edits) == 0 {
			continue
		}
		d := p.live
		if d == nil {
			d = p.opened
			a.initTextDocument(d, nil)
			d.preview = ui.NewSignal(false)
			opened = append(opened, d)
		} else {
			d.preview.Set(false)
		}
		d.edit.Buffer.Edit(p.edits...)
		d.refreshBuffer()
	}
	if len(opened) > 0 {
		g := a.tabs.active.Peek()
		tabs := g.tabs.Peek()
		g.tabs.Set(slices.Concat(tabs, opened))
		a.activate(g, len(tabs), 0, 0)
	}
}
