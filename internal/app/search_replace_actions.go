package app

import (
	"context"
	"strings"

	"github.com/egoist/mygo/ui"

	"mte/internal/loc"
	"mte/internal/workspace"
)

// Only Replace All asks for confirmation. Keep the selection and replacement
// immutable until the user accepts, then revalidate against disk and drafts.
type searchReplacementRequest struct {
	results     *searchResults
	hits        []workspace.ContentMatch
	replacement string
	options     workspace.SearchOptions
}

func (v *searchView) requestReplacement(hits []workspace.ContentMatch) *searchReplacementRequest {
	f := v.controls
	r := v.results.Peek()
	if len(hits) == 0 || !f.replacing.Peek() || f.busy.Peek() || f.confirm.Peek() != nil || r.pending || r.query.paths {
		return nil
	}
	v.rememberSearch()
	opts := r.query.options
	opts.PreserveCase = f.preserveCase.Peek()
	return &searchReplacementRequest{r, hits, f.replace.Peek(), opts}
}

func (v *searchView) askReplaceAll() {
	r := v.results.Peek()
	if !r.truncated && !v.unchanged(r.hits) {
		if req := v.requestReplacement(r.hits); req != nil {
			v.controls.confirm.Set(req)
		}
	}
}

func (v *searchView) replaceMatches(hits []workspace.ContentMatch) {
	if !v.unchanged(hits) {
		if req := v.requestReplacement(hits); req != nil {
			v.applyReplacement(req)
		}
	}
}

func (v *searchView) applyReplacement(req *searchReplacementRequest) {
	f := v.controls
	if f.busy.Peek() || req.results != v.results.Peek() || !f.replacing.Peek() ||
		req.replacement != f.replace.Peek() || req.options.PreserveCase != f.preserveCase.Peek() {
		v.a.notifyWarn("", loc.SearchReplaceStale())
		return
	}
	f.preview.Set(nil)
	f.busy.Set(true)
	v.a.replaceSearchMatches(v.root, req.results.query.text, req.replacement, req.options, req.hits, func(err error) {
		f.busy.Set(false)
		if err != nil {
			v.a.notifyError("", loc.SearchReplaceFailed(err.Error()), "")
		}
		v.a.refresh.Update(func(n int) int { return n + 1 })
	})
}

func (v *searchView) replaceAllDialog() {
	f := v.controls
	confirmDialog(f.confirm, func(req *searchReplacementRequest) confirmation {
		ctx, cancel := context.WithCancel(context.Background())
		ui.OnCleanup(cancel)
		message := ui.NewSignal(loc.SearchPreviewLoading())
		ready := ui.NewSignal(false)
		current := func() bool {
			return v.results.Get() == req.results && f.replacing.Get() &&
				f.replace.Get() == req.replacement && f.preserveCase.Get() == req.options.PreserveCase
		}
		ui.Current().Post(func() {
			v.a.inspectSearchReplacements(ctx, v.root, req.results.query.text, req.replacement, req.options, req.hits, func(counts map[string]int, err error) {
				if err != nil {
					message.Set(loc.SearchReplaceFailed(err.Error()))
					return
				}
				files, hits := 0, 0
				for _, n := range counts {
					if n > 0 {
						files++
						hits += n
					}
				}
				if hits == 0 {
					message.Set(loc.SearchPreviewNoChanges())
					return
				}
				if req.replacement == "" {
					message.Set(loc.SearchConfirmDelete(files, hits))
				} else {
					value := req.replacement
					if lines := strings.SplitN(value, "\n", 11); len(lines) > 10 {
						value = strings.Join(lines[:10], "\n") + "\n..."
					}
					message.Set(loc.SearchConfirmWith(files, hits, value))
				}
				ready.Set(true)
			})
		})
		return confirmation{
			action: loc.CmdReplace(),
			body: func() confirmBody {
				if !current() {
					return confirmBody{message: loc.SearchReplaceStale(), warning: true}
				}
				return confirmBody{message: message.Get()}
			},
			disabled: func() bool { return !ready.Get() || !current() },
			accept:   func() { v.applyReplacement(req) },
		}
	})
}
