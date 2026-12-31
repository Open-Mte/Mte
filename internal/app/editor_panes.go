package app

import (
	"fmt"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"

	"mte/internal/loc"
	"mte/internal/textfile"
)

// binaryNoticeInfo stores metadata for a file that could not be displayed in
// the text editor because it is binary or uses an unsupported encoding.
type binaryNoticeInfo struct {
	size     int64
	reason   error
	encoding textfile.Encoding
}

// editorPane is the Layer 1 workbench host abstraction implemented by every
// built-in view rendered inside an editorGroup tab.
type editorPane interface {
	ID() editorID
	Mount(a *app, g *editorGroup, d *document)
	RenderActions(a *app, g *editorGroup, d *document, narrow func(float32) bool)
	RenderStatus(a *app, d *document)
	Focus(g *editorGroup, d *document)
	Clone(a *app, d *document) *document
	AllowSplit(d *document) bool
}

// --- Text Editor Pane ---

type textEditorPane struct{}

func (textEditorPane) ID() editorID { return editorText }

func (textEditorPane) Mount(a *app, g *editorGroup, d *document) {
	if d.edit == nil {
		return
	}
	a.breadcrumbs(g, documentView{doc: d, kind: editorText})
	a.bindGitEditor(d)
	a.bindGitBlame(d)
	onLeft := func() bool { return a.prefs.get(minimapSide, workspaceScope) == "left" }
	showMinimap := func() bool {
		return !isLargeBuffer(d.buffer) && a.prefs.get(minimapEnabled, workspaceScope) == "true"
	}
	ui.Row().Style(fill, s.Reverse(onLeft)).Children(func() {
		a.bindEditingAssist(d)
		c := ui.Current()
		hc := d.ensureHoverController()
		ui.OnCleanup(func() { hc.reset() })
		g.editor = editor.View(d.edit).OnKey(a.editorChord).OnPointerMove(func(x, y float32) {
			d.onEditorPointerMove(c, x, y)
		}).Style(flex, s.Height(s.Fill))
		drawDrop := a.bindEditorFileDropPainter(g.editor, g, d)
		drawLinks := a.editorLinkUnderlinesPainter(d)
		g.editor.DrawOver(func(p *ui.Painter, r ui.Rect) {
			if drawLinks != nil {
				drawLinks(p, r)
			}
			if drawDrop != nil {
				drawDrop(p, r)
			}
		})
		a.watchEditorBlur(g.editor, d)
		if a.tabs.active.Peek() == g {
			g.editor.Focus()
		}
		ui.Show(showMinimap, func() {
			editor.Minimap(d.edit).Style(s.Width(86), s.MaxWidth(s.Percent(15)), s.Height(s.Fill))
		})
	})
}

func (textEditorPane) RenderActions(_ *app, _ *editorGroup, _ *document, _ func(float32) bool) {}

func (textEditorPane) RenderStatus(a *app, d *document) {
	if d == nil || d.edit == nil {
		return
	}
	fileSizeView(d)
	ui.Box().Style(flex)
	ui.Text(loc.Saving()).Hidden(func() bool { return !d.saving.Get() })
	if d.forcedBinary {
		ui.Row().Style(fixedRow, s.Gap(5)).Children(func() {
			icon(lockIcon, 13)
			ui.Text(loc.EditorBinaryReadOnly())
		})
		return
	}
	a.statusActions(d)
}

func (textEditorPane) Focus(g *editorGroup, _ *document) { g.editor.Focus() }

func (textEditorPane) Clone(a *app, source *document) *document {
	view := *source
	view.gitEdit = nil
	view.preview = ui.NewSignal(false)
	view.pinned = ui.NewSignal(false)
	a.restoreTextView(&view, source)
	return &view
}

func (textEditorPane) AllowSplit(_ *document) bool { return true }

// --- CSV Table Editor Pane ---

type csvEditorPane struct{}

func (csvEditorPane) ID() editorID { return editorCSV }

func (csvEditorPane) Mount(a *app, g *editorGroup, d *document) {
	if d.edit == nil {
		return
	}
	a.breadcrumbs(g, documentView{doc: d, kind: editorCSV, rendered: true})
	a.csvEditorPage(g, d)
}

func (csvEditorPane) RenderActions(_ *app, _ *editorGroup, _ *document, _ func(float32) bool) {}

func (csvEditorPane) RenderStatus(a *app, d *document) {
	if d == nil || d.edit == nil {
		return
	}
	fileSizeView(d)
	ui.Text(func() string { return a.csvStatusText(d) }).Style(s.NoWrap(true))
	ui.Box().Style(flex)
	ui.Text(loc.Saving()).Hidden(func() bool { return !d.saving.Get() })
	ui.Row().Style(fixedRow, s.Height(s.Fill)).Children(func() {
		button := func(label string, run func()) ui.Element {
			return ui.ButtonBase().Style(a.themeStyle(tpStatusAction)).
				Label(label).Tooltip(label).KeepFocus().OnClick(run)
		}
		button(loc.StatusEncoding(), func() { a.encodingAction(d) }).Disabled(d.saving).Children(func() {
			ui.Text(func() string { return string(d.encoding.Get()) }).Style(s.NoWrap(true))
		})
		button(loc.StatusEnding(), func() { a.pickEnding(d) }).Disabled(d.saving).Children(func() {
			ui.Text(d.endingLabel).Style(s.NoWrap(true))
		})
	})
	ui.Text(loc.EditorCSVName()).Style(s.NoWrap(true))
}

func (csvEditorPane) Focus(g *editorGroup, d *document) {
	if d != nil && d.csv != nil && d.csv.focus() {
		return
	}
	g.body.Focus()
}

func (csvEditorPane) Clone(a *app, source *document) *document {
	view := *source
	view.gitEdit = nil
	view.preview = ui.NewSignal(false)
	view.pinned = ui.NewSignal(false)
	a.restoreTextView(&view, source)
	if source.csv != nil {
		view.csv = source.csv.cloneFor(&view)
	}
	return &view
}

func (csvEditorPane) AllowSplit(_ *document) bool { return true }

// --- Markdown Preview Pane ---

type markdownPreviewPane struct{}

func (markdownPreviewPane) ID() editorID { return editorMarkdownPreview }

func (markdownPreviewPane) Mount(a *app, g *editorGroup, d *document) {
	if d.edit == nil {
		return
	}
	a.breadcrumbs(g, documentView{doc: d, kind: editorMarkdownPreview, rendered: true})
	a.markdownPreviewPage(d)
	if a.tabs.active.Peek() == g {
		g.body.Focus()
	}
}

func (markdownPreviewPane) RenderActions(_ *app, _ *editorGroup, _ *document, _ func(float32) bool) {}

func (markdownPreviewPane) RenderStatus(_ *app, d *document) {
	if d == nil || d.edit == nil {
		return
	}
	fileSizeView(d)
	ui.Box().Style(flex)
	ui.Text(loc.Saving()).Hidden(func() bool { return !d.saving.Get() })
	ui.Row().Style(fixedRow, s.Gap(5)).Children(func() {
		icon(lockIcon, 13)
		ui.Text(loc.FilesMarkdownPreview())
	})
}

func (markdownPreviewPane) Focus(g *editorGroup, _ *document) { g.body.Focus() }

func (markdownPreviewPane) Clone(a *app, source *document) *document {
	view := *source
	view.gitEdit = nil
	view.preview = ui.NewSignal(false)
	view.pinned = ui.NewSignal(false)
	if source.edit != nil {
		a.restoreTextView(&view, source)
	}
	return &view
}

func (markdownPreviewPane) AllowSplit(_ *document) bool { return true }

// --- Image Preview Pane (Raster Images, SVG, and Git Image Preview) ---

type imagePreviewPane struct{}

func (imagePreviewPane) ID() editorID { return editorImagePreview }

func (imagePreviewPane) Mount(a *app, g *editorGroup, d *document) {
	if d.isGitPreview() {
		if d.commit == nil {
			a.watchLiveDiff(d)
		}
		a.imagePreviewPage(d)
		if a.tabs.active.Peek() == g {
			imagePreviewPane{}.Focus(g, d)
		}
		return
	}
	a.breadcrumbs(g, documentView{doc: d, kind: editorImagePreview, rendered: true})
	a.imagePreviewPage(d)
	if a.tabs.active.Peek() == g {
		imagePreviewPane{}.Focus(g, d)
	}
}

func (imagePreviewPane) RenderActions(_ *app, _ *editorGroup, _ *document, _ func(float32) bool) {}

func (imagePreviewPane) RenderStatus(a *app, d *document) {
	if d == nil {
		return
	}
	z := d.ensureImageZoom()
	if d.image != nil {
		ui.Text(formatSize(d.image.size)).Style(s.NoWrap(true))
		ui.Text(fmt.Sprintf("%d × %d px", d.image.width, d.image.height)).Style(s.NoWrap(true))
	} else if d.edit != nil {
		fileSizeView(d)
		ui.Show(func() bool {
			sz := z.svgSize.Get()
			return sz.Width > 0 && sz.Height > 0
		}, func() {
			ui.Text(func() string {
				sz := z.svgSize.Get()
				return fmt.Sprintf("%d × %d px", int(sz.Width+0.5), int(sz.Height+0.5))
			}).Style(s.NoWrap(true))
		})
	}
	ui.Box().Style(flex)
	if d.edit != nil {
		ui.Text(loc.Saving()).Hidden(func() bool { return !d.saving.Get() })
	}
	ui.Row().Style(fixedRow, s.Height(s.Fill)).Children(func() {
		ui.Show(func() bool {
			nat := d.imageNaturalSize()
			return nat.Width > 0 && nat.Height > 0
		}, func() {
			ui.ButtonBase().Style(a.themeStyle(tpStatusAction)).
				Label(loc.ImageZoomSelect()).Tooltip(loc.ImageZoomSelect()).KeepFocus().
				OnClick(func() { a.pickImageZoom(d) }).Children(func() {
				ui.Text(func() string {
					return formatImageZoom(z.effectiveScale(d.imageNaturalSize()))
				}).Style(s.NoWrap(true))
			})
		})
	})
	ui.Row().Style(fixedRow, s.Gap(5)).Children(func() {
		icon(lockIcon, 13)
		ui.Text(loc.FilesImagePreview())
	})
}

func (imagePreviewPane) Focus(g *editorGroup, d *document) {
	if d != nil && d.imageZoom != nil && d.imageZoom.focus() {
		return
	}
	g.body.Focus()
}

func (imagePreviewPane) Clone(a *app, source *document) *document {
	view := *source
	view.gitEdit = nil
	view.preview = ui.NewSignal(false)
	view.pinned = ui.NewSignal(false)
	view.imageZoom = source.imageZoom.clone()
	if source.edit != nil {
		a.restoreTextView(&view, source)
	} else {
		view.editorKind = ui.NewSignal(editorImagePreview)
	}
	return &view
}

func (imagePreviewPane) AllowSplit(_ *document) bool { return true }

// --- Video Preview Pane ---

type videoPreviewPane struct{}

func (videoPreviewPane) ID() editorID { return editorVideoPreview }

func (videoPreviewPane) Mount(a *app, g *editorGroup, d *document) {
	a.breadcrumbs(g, documentView{doc: d, kind: editorVideoPreview, rendered: true})
	a.videoPreviewPage(d)
	if a.tabs.active.Peek() == g {
		videoPreviewPane{}.Focus(g, d)
	}
}

func (videoPreviewPane) RenderActions(_ *app, _ *editorGroup, _ *document, _ func(float32) bool) {}

func (videoPreviewPane) RenderStatus(_ *app, d *document) {
	if d == nil || d.video == nil {
		return
	}
	v := d.video
	if v.size >= 0 {
		ui.Text(formatSize64(v.size)).Style(s.NoWrap(true))
	}
	ui.Show(func() bool {
		p := v.player.Get()
		if p == nil {
			return false
		}
		w, h := p.Size()
		return w > 0 && h > 0
	}, func() {
		ui.Text(func() string {
			p := v.player.Get()
			if p == nil {
				return ""
			}
			w, h := p.Size()
			if w <= 0 || h <= 0 {
				return ""
			}
			return fmt.Sprintf("%d × %d px", w, h)
		}).Style(s.NoWrap(true))
	})
	ui.Show(func() bool {
		p := v.player.Get()
		return p != nil && p.Duration() > 0
	}, func() {
		ui.Text(func() string {
			p := v.player.Get()
			if p == nil {
				return ""
			}
			return formatVideoDuration(p.Duration())
		}).Style(s.NoWrap(true))
	})
	ui.Box().Style(flex)
	ui.Row().Style(fixedRow, s.Gap(5)).Children(func() {
		icon(lockIcon, 13)
		ui.Text(loc.FilesVideoPreview())
	})
}

func (videoPreviewPane) Focus(g *editorGroup, d *document) {
	if d != nil && d.video != nil && d.video.focus() {
		return
	}
	g.body.Focus()
}

func (videoPreviewPane) Clone(_ *app, source *document) *document {
	view := *source
	view.preview = ui.NewSignal(false)
	view.pinned = ui.NewSignal(false)
	view.editorKind = ui.NewSignal(editorVideoPreview)
	if source.video != nil {
		v := newVideoPreview(source.video.path, source.video.size)
		view.video = v
		view.custom = v
	}
	return &view
}

func (videoPreviewPane) AllowSplit(_ *document) bool { return true }

// --- Audio Preview Pane ---

type audioPreviewPane struct{}

func (audioPreviewPane) ID() editorID { return editorAudioPreview }

func (audioPreviewPane) Mount(a *app, g *editorGroup, d *document) {
	a.breadcrumbs(g, documentView{doc: d, kind: editorAudioPreview, rendered: true})
	a.audioPreviewPage(d)
	if a.tabs.active.Peek() == g {
		audioPreviewPane{}.Focus(g, d)
	}
}

func (audioPreviewPane) RenderActions(_ *app, _ *editorGroup, _ *document, _ func(float32) bool) {}

func (audioPreviewPane) RenderStatus(_ *app, d *document) {
	if d == nil || d.audio == nil {
		return
	}
	au := d.audio
	if au.size >= 0 {
		ui.Text(formatSize64(au.size)).Style(s.NoWrap(true))
	}
	ui.Show(func() bool { return au.duration.Get() > 0 }, func() {
		ui.Text(func() string { return formatVideoDuration(au.duration.Get()) }).Style(s.NoWrap(true))
	})
	ui.Box().Style(flex)
	ui.Row().Style(fixedRow, s.Gap(5)).Children(func() {
		icon(lockIcon, 13)
		ui.Text(loc.FilesAudioPreview())
	})
}

func (audioPreviewPane) Focus(g *editorGroup, d *document) {
	if d != nil && d.audio != nil && d.audio.focus() {
		return
	}
	g.body.Focus()
}

func (audioPreviewPane) Clone(_ *app, source *document) *document {
	view := *source
	view.preview = ui.NewSignal(false)
	view.pinned = ui.NewSignal(false)
	view.editorKind = ui.NewSignal(editorAudioPreview)
	if source.audio != nil {
		au := newAudioPreview(source.audio.path, source.audio.size)
		view.audio = au
		view.custom = au
	}
	return &view
}

func (audioPreviewPane) AllowSplit(_ *document) bool { return true }

// --- Binary / Unsupported Encoding Notice Pane ---

type binaryNoticePane struct{}

func (binaryNoticePane) ID() editorID { return editorBinaryNotice }

func (binaryNoticePane) Mount(a *app, g *editorGroup, d *document) {
	a.breadcrumbs(g, documentView{doc: d, kind: editorBinaryNotice, rendered: true})
	ui.Column().Label(loc.EditorBinaryNotice()).Style(fill, s.Height(0), s.Padding(32),
		s.Justify(s.Center), s.Align(s.Center), s.Gap(16)).Children(func() {
		icon(confirmWarningIcon, 44).Style(s.TextColor(func() s.Color { return a.theme.sig.Get().amber }))
		ui.Text(loc.EditorBinaryNotice()).Style(s.FontSize(14), s.LineHeight(1.5), s.TextAlign(s.Center),
			s.MaxWidth(480), s.TextColor(ink))
		ui.PrimaryButton(loc.EditorOpenAnyway()).Style(s.Height(30), s.PaddingX(16), s.Radius(4)).
			OnClick(func() { a.openBinaryNoticeAnyway(d) })
	})
	if a.tabs.active.Peek() == g {
		g.body.Focus()
	}
}

func (binaryNoticePane) RenderActions(_ *app, _ *editorGroup, _ *document, _ func(float32) bool) {}

func (binaryNoticePane) RenderStatus(_ *app, d *document) {
	if d == nil {
		return
	}
	if d.binaryNotice != nil && d.binaryNotice.size >= 0 {
		ui.Text(formatSize(int(d.binaryNotice.size)))
	}
	ui.Box().Style(flex)
	ui.Row().Style(fixedRow, s.Gap(5)).Children(func() {
		icon(lockIcon, 13)
		ui.Text(loc.EditorBinaryReadOnly())
	})
}

func (binaryNoticePane) Focus(g *editorGroup, _ *document) { g.body.Focus() }

func (binaryNoticePane) Clone(_ *app, source *document) *document {
	view := *source
	view.preview = ui.NewSignal(false)
	view.pinned = ui.NewSignal(false)
	view.editorKind = ui.NewSignal(editorBinaryNotice)
	return &view
}

func (binaryNoticePane) AllowSplit(_ *document) bool { return true }

// --- Diff Editor Pane ---

type diffEditorPane struct{}

func (diffEditorPane) ID() editorID { return editorDiff }

func (diffEditorPane) Mount(a *app, _ *editorGroup, d *document) {
	a.diffPage(d)
}

func (diffEditorPane) RenderActions(a *app, g *editorGroup, d *document, narrow func(float32) bool) {
	a.gitDiffActions(g, d, narrow)
}

func (diffEditorPane) RenderStatus(_ *app, _ *document) {
	ui.Box().Style(flex)
	ui.Row().Style(fixedRow, s.Gap(5)).Children(func() {
		icon(lockIcon, 13)
		ui.Text(loc.ReadOnlyDiff())
	})
}

func (diffEditorPane) Focus(_ *editorGroup, d *document) {
	if d.diff != nil {
		d.diff.Focus()
	}
}

func (diffEditorPane) Clone(a *app, source *document) *document {
	view := *source
	view.gitEdit = nil
	view.preview = ui.NewSignal(false)
	view.pinned = ui.NewSignal(false)
	if source.diff != nil {
		old := source.diff
		view.diff = a.newDiff(old.Old, old.New, old.Layout)
		view.diff.SplitPercent = old.SplitPercent
		view.diff.SetScrollY(old.ScrollY())
		view.revealFirstHunk = false
	}
	return &view
}

func (diffEditorPane) AllowSplit(_ *document) bool { return false }

// --- Merge Editor Pane ---

type mergeEditorPane struct{}

func (mergeEditorPane) ID() editorID { return editorMerge }

func (mergeEditorPane) Mount(a *app, g *editorGroup, d *document) {
	if d.merge != nil {
		if m := d.merge.Peek(); m != nil {
			m.mount(a, g, d)
		}
	}
}

func (mergeEditorPane) RenderActions(_ *app, _ *editorGroup, d *document, _ func(float32) bool) {
	iconButton(codeIcon, loc.MergeReturn(), func() { d.merge.Set(nil) })
}

func (mergeEditorPane) RenderStatus(a *app, d *document) {
	textEditorPane{}.RenderStatus(a, d)
}

func (mergeEditorPane) Focus(g *editorGroup, _ *document) { g.editor.Focus() }

func (mergeEditorPane) Clone(a *app, source *document) *document {
	return textEditorPane{}.Clone(a, source)
}

func (mergeEditorPane) AllowSplit(_ *document) bool { return true }

// --- Docked Workbench Panel View Pane ---

type panelViewPane struct{}

func (panelViewPane) ID() editorID { return editorPanelView }

func (panelViewPane) Mount(a *app, g *editorGroup, d *document) {
	a.editorDockedView(d.panelView, g)
}

func (panelViewPane) RenderActions(_ *app, _ *editorGroup, _ *document, _ func(float32) bool) {}

func (panelViewPane) RenderStatus(_ *app, _ *document) {}

func (panelViewPane) Focus(g *editorGroup, _ *document) { g.body.Focus() }

func (panelViewPane) Clone(_ *app, source *document) *document { return source }

func (panelViewPane) AllowSplit(_ *document) bool { return false }

// --- Workspace Trust Management Pane ---

type workspaceTrustPane struct{}

func (workspaceTrustPane) ID() editorID { return editorWorkspaceTrust }

func (workspaceTrustPane) Mount(a *app, g *editorGroup, d *document) {
	a.workspaceTrustPage(g, d)
	if a.tabs.active.Peek() == g {
		g.body.Focus()
	}
}

func (workspaceTrustPane) RenderActions(_ *app, _ *editorGroup, _ *document, _ func(float32) bool) {}

func (workspaceTrustPane) RenderStatus(_ *app, _ *document) {
	ui.Box().Style(flex)
	ui.Row().Style(fixedRow, s.Gap(5)).Children(func() {
		icon(shieldIcon, 13)
		ui.Text(loc.WorkspaceTrustTabTitle()).Style(s.NoWrap(true))
	})
}

func (workspaceTrustPane) Focus(g *editorGroup, _ *document) { g.body.Focus() }

func (workspaceTrustPane) Clone(_ *app, source *document) *document { return source }

func (workspaceTrustPane) AllowSplit(_ *document) bool { return false }
