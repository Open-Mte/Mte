package app

import (
	"context"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"
	"github.com/egoist/mygo/ui/richtext"

	"mte/internal/loc"
)

var previewIcon = glyph(`<path d="M2 12s3.5-7 10-7 10 7 10 7-3.5 7-10 7S2 12 2 12z"/><circle cx="12" cy="12" r="3"/>`)

func isMarkdown(path string) bool {
	ext := filepath.Ext(path)
	return strings.EqualFold(ext, ".md") || strings.EqualFold(ext, ".markdown")
}

func (d *document) showingPreview() bool {
	return d.image != nil || d.rendered != nil && d.rendered.Get()
}

// Switch the page and its controls together without replacing the tab or
// losing the source editor's undo history, cursor and scroll position.
type documentView struct {
	doc      *document
	rendered bool
	merge    *mergeEditor
}

func (a *app) currentView() documentView {
	return a.tabs.active.Get().currentView()
}

func (g *editorGroup) currentView() documentView {
	d := g.current()
	v := documentView{doc: d, rendered: d != nil && d.showingPreview()}
	if !v.rendered && d != nil && d.merge != nil {
		v.merge = d.merge.Get()
	}
	return v
}

func (a *app) previewPage(d *document) {
	if d.image != nil || isSVG(d.path) {
		ui.Column().Style(fill, s.Height(0), s.Padding(24), s.Justify(s.Center), s.Align(s.Center)).Children(func() {
			if d.image != nil {
				ui.Image(func() ui.ImageSource { return d.image.src }).Fit(ui.ScaleDown).
					Label(d.title()).Style(s.Width(s.Fill), s.Height(s.Fill))
				return
			}
			// Parse the current SVG, including unsaved changes, off the UI thread.
			svg := ui.NewAsync(d.contentVersion, func(_ context.Context, _ uint64) (ui.ImageSource, error) {
				img, err := decodeImagePreview(d.path, []byte(d.edit.Buffer.String()))
				if err != nil {
					return nil, err
				}
				return img.src, nil
			})
			ui.Errored(func(err error, _ func()) { hint(err.Error()) }, func() {
				ui.Image(svg).Fit(ui.Contain).Label(d.title()).Style(s.Width(s.Fill), s.Height(s.Fill))
			})
		})
		return
	}

	theme := &markdown.Theme{FontSize: 15, Link: link, Strong: bright}
	ctx, cancel := context.WithCancel(context.Background())
	ui.OnCleanup(cancel)
	images := markdownImages(ctx, a.root.Peek(), filepath.Dir(d.path))
	opts := &markdown.Options{Theme: theme, LoadImage: images}
	// README headers often use HTML for a title or a sized logo. Convert
	// these blocks to native content without running HTML or scripts.
	inner := &markdown.Options{Theme: theme, LoadImage: images, ShareSelection: true}
	opts.HTML = func(fragment string) {
		text := richtext.ParseHTML(fragment)
		if text.Len() == 0 {
			return
		}
		block := markdown.View(text.Markdown(), inner)
		if text.ParagraphStyleAt(0).Align == richtext.AlignCenter {
			block.Style(s.AlignSelf(s.Center), s.TextAlign(s.Center))
		}
		if img := text.AttributesAt(0).Attachment; text.Len() == 1 && img != nil && img.Width > 0 {
			block.Style(s.Width(img.Width), s.MaxWidth(s.Percent(100)))
		}
	}
	ui.Column().Label(loc.FilesMarkdownPreview()).Style(fill, s.Height(0), s.Overflow(s.Scroll), s.Align(s.Center)).Children(func() {
		markdown.View(func() string {
			d.contentVersion()
			return d.edit.Buffer.String()
		}, opts).Style(s.Width(s.Fill), s.MaxWidth(900), s.NoShrink(true), s.Padding(18, 28, 40, 28))
	})
}

// A document can reference sibling assets, but never fetches remote content
// or follows a link outside the workspace. Standalone files use their folder.
func markdownImages(ctx context.Context, root, dir string) func(string) (ui.ImageSource, error) {
	if rel, err := filepath.Rel(root, dir); err != nil || !filepath.IsLocal(rel) {
		root = dir
	}
	// MyGo requests images concurrently by URL. Decode each local file
	// only once even when several URLs use different queries or fragments.
	var mu sync.Mutex
	loaded := make(map[string]ui.ImageSource)
	return func(dest string) (ui.ImageSource, error) {
		u, err := url.Parse(dest)
		if err != nil || u.Scheme != "" || u.Host != "" || filepath.IsAbs(u.Path) || !isImagePath(u.Path) {
			return nil, os.ErrNotExist
		}
		path := filepath.Join(dir, filepath.FromSlash(u.Path))
		mu.Lock()
		defer mu.Unlock()
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if src := loaded[path]; src != nil {
			return src, nil
		}
		img, err := readWorkspaceImage(root, path)
		if err != nil {
			return nil, err
		}
		loaded[path] = img.src
		return img.src, nil
	}
}
