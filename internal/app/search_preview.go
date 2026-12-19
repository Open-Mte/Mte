package app

import (
	"context"
	"fmt"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"

	"mte/internal/loc"
	"mte/internal/workspace"
)

type replacementPreview struct {
	results              *searchResults
	message, replacement string
	options              workspace.SearchOptions
	hits                 []workspace.ContentMatch
	files                []string
	current              *ui.Signal[int]
	diff                 *ui.Signal[*editor.DiffState]
	failure              *ui.Signal[string]
}

func (v *searchView) askReplace(hits []workspace.ContentMatch) {
	if len(hits) == 0 || v.controls.busy.Peek() || v.controls.preview.Peek() != nil {
		return
	}
	v.rememberSearch()
	p := &replacementPreview{
		results: v.results.Peek(), replacement: v.controls.replace.Peek(), hits: hits,
		current: ui.NewSignal(0), diff: ui.NewSignal[*editor.DiffState](nil), failure: ui.NewSignal(""),
	}
	for i, h := range hits {
		if i == 0 || hits[i-1].Path != h.Path {
			p.files = append(p.files, h.Path)
		}
	}
	p.options = p.results.query.options
	p.options.PreserveCase = v.controls.preserveCase.Peek()
	p.message = loc.SearchConfirmText(len(p.files), len(hits))
	if p.replacement == "" {
		p.message = loc.SearchConfirmDelete(len(p.files), len(hits))
	}
	v.controls.preview.Set(p)
}

func (v *searchView) confirmReplace(p *replacementPreview) {
	if v.controls.preview.Peek() != p {
		return
	}
	v.controls.preview.Set(nil)
	if v.results.Peek() != p.results || v.controls.busy.Peek() {
		ui.Current().Toast(loc.SearchReplaceStale())
		return
	}
	v.controls.busy.Set(true)
	v.a.replaceSearchMatches(v.root, p.results.query.text, p.replacement, p.options, p.hits, func(err error) {
		v.controls.busy.Set(false)
		if err != nil {
			ui.Current().Toast(loc.SearchReplaceFailed(err.Error()))
		}
		v.a.refresh.Update(func(n int) int { return n + 1 })
	})
}

// Only the visible file gets two comparison buffers, even for Replace All.
func (v *searchView) watchPreview(p *replacementPreview) {
	ui.Watch(p.current.Get, func(i, _ int) {
		ctx, cancel := context.WithCancel(context.Background())
		ui.OnCleanup(cancel)
		p.diff.Set(nil)
		p.failure.Set("")
		var hits []workspace.ContentMatch
		for _, hit := range p.hits {
			if hit.Path == p.files[i] {
				hits = append(hits, hit)
			}
		}
		v.a.planSearchReplacements(ctx, v.root, p.results.query.text, p.replacement, p.options, hits, previewReplacements, func(targets []*searchReplacement, err error) {
			if err != nil {
				p.failure.Set(err.Error())
				return
			}
			diff := targets[0].diff
			if diff == nil {
				diff = &editor.DiffState{}
			}
			diff.Bindings = v.a.keys.editorKeys.diff
			p.diff.Set(diff)
		})
	})
}

func (v *searchView) replacementDialog() {
	size, preview := ui.Current().Size(), v.controls.preview
	ui.OnCleanup(func() { preview.Set(nil) })
	ui.DialogFor(preview, func(p *replacementPreview, panel ui.Element) {
		closePanel := func() { preview.Set(nil) }
		v.watchPreview(p)
		failure := func() string {
			if v.results.Get() != p.results {
				return loc.SearchReplaceStale()
			}
			return p.failure.Get()
		}
		panel.Label(loc.SearchPreview()).OnShortcut(0, ui.KeyEscape, closePanel).Style(s.Dynamic(func() s.Attr {
			v := size.Get()
			return s.Of(s.Width(v.Width-36), s.MaxWidth(1180), s.Height(v.Height-72), s.MaxHeight(800), s.Y(14))
		}), s.Padding(0), s.Gap(0), s.Radius(8), s.Overflow(s.Clip), s.Background(canvas), s.TextColor(ink), s.FontSize(13))
		layout := ui.NewSignal(int(editor.DiffSplit))
		ui.Row().Style(fixedRow, s.Height(40), s.PaddingX(12), s.Gap(8), settingsRule, s.Background(panelBG)).Children(func() {
			icon(diffIcon, 16).Style(s.TextColor(link))
			ui.Text(loc.SearchPreview()).Style(s.FontWeight(s.Semibold), flex)
			ui.Segmented(layout, loc.GitSplit(), loc.GitInline()).Label(loc.GitDiffLayout())
			iconButton(closeIcon, loc.Close(), closePanel)
		})
		p.fileChooser()
		ui.DynamicOn(failure, func(err string) {
			if err != "" {
				ui.Text(err).Role(ui.RoleStatus).Style(fill, s.Padding(16), s.TextColor(red))
				return
			}
			ui.DynamicOn(p.diff.Get, func(diff *editor.DiffState) {
				switch {
				case diff == nil:
					ui.Text(loc.SearchPreviewLoading()).Role(ui.RoleStatus).Style(fill, s.Padding(16))
				case diff.Old == nil:
					ui.Text(loc.SearchPreviewUnchanged()).Role(ui.RoleStatus).Style(fill, s.Padding(16))
				default:
					ui.DynamicOn(layout.Get, func(mode int) {
						diff.Layout = editor.DiffLayout(mode)
						editor.DiffView(diff).Style(fill, s.Height(0))
					})
				}
			})
		})
		ui.Row().Style(fixedRow, s.MinHeight(52), s.Padding(8, 12), s.Gap(8), s.Background(panelBG),
			s.BorderWidth(1, 0, 0, 0), s.BorderColor(pickBorder)).Children(func() {
			ui.Text(p.message).Style(small, flex)
			ui.Button(loc.Cancel()).OnClick(closePanel).Focus()
			ui.PrimaryButton(loc.CmdReplace()).Disabled(func() bool { return failure() != "" || v.controls.busy.Get() }).
				OnClick(func() { v.confirmReplace(p) })
		})
	})
}

func (p *replacementPreview) fileChooser() {
	name := func() string { return p.files[p.current.Get()] }
	ui.Row().Style(fixedRow, s.Height(32), s.PaddingX(12), s.Gap(5), settingsRule).Children(func() {
		if len(p.files) == 1 {
			ui.Text(name).Style(single, flex).Tooltip(name)
			return
		}
		ui.ButtonBase().Style(fixedRow, flex, s.Width(0), s.Justify(s.Start), s.Gap(4), settingsHover).
			Label(loc.SearchPreviewFiles()).Tooltip(name).Menu(func(m *ui.Menu) {
			for i, path := range p.files {
				m.Item(path).Checked(p.current.Peek() == i).OnClick(func() { p.current.Set(i) })
			}
		}).Children(func() {
			ui.Text(name).Style(single)
			icon(downIcon, 14)
		})
		ui.Text(func() string { return fmt.Sprintf("%d / %d", p.current.Get()+1, len(p.files)) }).Style(small)
		iconButton(rightIcon, loc.SearchPreviewPrevious(), func() { p.current.Set(p.current.Peek() - 1) }).
			Style(s.Rotate(180)).Disabled(func() bool { return p.current.Get() == 0 })
		iconButton(rightIcon, loc.SearchPreviewNext(), func() { p.current.Set(p.current.Peek() + 1) }).
			Disabled(func() bool { return p.current.Get() == len(p.files)-1 })
	})
}
