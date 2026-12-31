package app

import (
	"cmp"
	"context"
	"fmt"
	"path/filepath"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"

	"mte/internal/gitview"
	"mte/internal/loc"
	"mte/internal/pathutil"
	"mte/internal/textfile"
)

const (
	multiDiffInitialExpanded = 10
	multiDiffMaxConcurrent   = 4
)

type multiDiffEntryState struct {
	loading bool
	loaded  bool
	errText string
	diff    *editor.DiffState
	image   *imagePreview
}

type multiDiffEntry struct {
	change   gitview.Change
	expanded *ui.Signal[bool]
	state    *ui.Signal[multiDiffEntryState]
	cancel   context.CancelFunc
}

type multiDiffDoc struct {
	id            string
	root          string
	title         string
	tooltip       string
	baseHash      string
	target        *gitview.Commit
	entries       []*multiDiffEntry
	hideUnchanged *ui.Signal[bool]
	scroll        *ui.ScrollState
	sem           chan struct{}
}

func newMultiDiffDoc(root, title, tooltip, baseHash string, target *gitview.Commit, files []gitview.Change) *multiDiffDoc {
	targetHash := ""
	if target != nil {
		targetHash = target.Hash
	}
	entries := make([]*multiDiffEntry, len(files))
	for i, ch := range files {
		expand := len(files) <= multiDiffInitialExpanded || i < multiDiffInitialExpanded
		entries[i] = &multiDiffEntry{
			change:   ch,
			expanded: ui.NewSignal(expand),
			state:    ui.NewSignal(multiDiffEntryState{}),
		}
	}
	var targetCopy *gitview.Commit
	if target != nil {
		c := *target
		targetCopy = &c
	}
	return &multiDiffDoc{
		id:            root + "\x00" + baseHash + "\x00" + targetHash,
		root:          root,
		title:         title,
		tooltip:       tooltip,
		baseHash:      baseHash,
		target:        targetCopy,
		entries:       entries,
		hideUnchanged: ui.NewSignal(true),
		scroll:        ui.NewScrollState(),
		sem:           make(chan struct{}, multiDiffMaxConcurrent),
	}
}

func (md *multiDiffDoc) cancelAll() {
	if md == nil {
		return
	}
	for _, entry := range md.entries {
		if entry.cancel != nil {
			entry.cancel()
			entry.cancel = nil
		}
	}
}

func (md *multiDiffDoc) allCollapsed() bool {
	if md == nil {
		return true
	}
	for _, entry := range md.entries {
		if entry.expanded.Get() {
			return false
		}
	}
	return true
}

func (md *multiDiffDoc) setAllExpanded(on bool) {
	if md == nil {
		return
	}
	for _, entry := range md.entries {
		if entry.expanded.Peek() != on {
			entry.expanded.Set(on)
		}
	}
}

func (md *multiDiffDoc) loadEntry(a *app, c *ui.Context, entry *multiDiffEntry) {
	if md == nil || entry == nil || md.target == nil {
		return
	}
	cur := entry.state.Peek()
	if cur.loaded || cur.loading {
		return
	}
	entry.state.Set(multiDiffEntryState{loading: true})
	root := md.root
	nested := root != a.root.Peek()
	baseHash := md.baseHash
	targetHash := md.target.Hash
	ch := entry.change
	sem := md.sem

	ctx, cancel := context.WithCancel(context.Background())
	entry.cancel = cancel
	ctx = a.gitContext(ctx)
	if nested {
		ctx = gitview.AtRoot(ctx)
	}
	go func() {
		select {
		case sem <- struct{}{}:
			defer func() { <-sem }()
		case <-ctx.Done():
			return
		}
		if isNonTextPreviewable(ch.Path) {
			data, err := gitview.CommitPreviewBytes(ctx, root, targetHash, baseHash, ch)
			if ctx.Err() != nil {
				return
			}
			var img *imagePreview
			var errText string
			if err != nil {
				errText = fmt.Sprintf("%s · %v", loc.GitPreviewFailed(ch.Path), err)
			} else {
				img, err = decodeImagePreview(ch.Path, data)
				if err != nil {
					errText = fmt.Sprintf("%s · %v", loc.GitPreviewFailed(ch.Path), err)
				}
			}
			c.Post(func() {
				if ctx.Err() != nil {
					return
				}
				entry.cancel = nil
				entry.state.Set(multiDiffEntryState{loaded: true, errText: errText, image: img})
			})
			return
		}
		oldText, newText, err := gitview.CompareCommit(ctx, root, targetHash, baseHash, ch)
		if ctx.Err() != nil {
			return
		}
		if err != nil {
			errText := fmt.Sprintf("%s · %v", loc.GitPreviewFailed(ch.Path), err)
			c.Post(func() {
				if ctx.Err() != nil {
					return
				}
				entry.cancel = nil
				entry.state.Set(multiDiffEntryState{loaded: true, errText: errText})
			})
			return
		}
		before, after := editor.NewBuffer(oldText), editor.NewBuffer(newText)
		before.SetLanguage(a.languageForText(cmp.Or(ch.OldPath, ch.Path), oldText))
		after.SetLanguage(a.languageForText(ch.Path, newText))
		c.Post(func() {
			if ctx.Err() != nil {
				return
			}
			entry.cancel = nil
			diff := a.newDiff(before, after, editor.DiffSplit)
			entry.state.Set(multiDiffEntryState{loaded: true, diff: diff})
		})
	}()
}

func (a *app) openMultiDiffTab(md *multiDiffDoc) {
	if md == nil {
		return
	}
	doc := &document{
		repoRoot:  md.root,
		commit:    md.target,
		parent:    md.baseHash,
		multiDiff: md,
	}
	a.addTab(doc, 0, 0, false, nil)
}

func (a *app) newCommitFileDocument(root, fullPath, text string, ch gitview.Change, commit *gitview.Commit) *document {
	doc := a.textDocument(fullPath, text, textfile.FromBackup(fullPath, textfile.UTF8, [32]byte{}))
	doc.repoRoot = root
	doc.change = ch
	doc.commit = commit
	a.initTextDocument(doc, nil)
	doc.edit.ReadOnly = true
	return doc
}

// openMultiDiffFile matches VS Code's multiDiffEditor.goToFile action: open
// the file at the target revision (or base revision for deleted files) as a
// read-only editor tab instead of opening a single-file diff.
func (a *app) openMultiDiffFile(md *multiDiffDoc, entry *multiDiffEntry) {
	if md == nil || entry == nil || md.target == nil {
		return
	}
	ch := entry.change
	relPath := ch.Path
	refHash := md.target.Hash
	refCommit := *md.target
	if ch.Status == "D" {
		relPath = cmp.Or(ch.OldPath, ch.Path)
		refHash = md.baseHash
		refCommit = gitview.Commit{Hash: refHash}
	}
	fullPath := filepath.Join(md.root, filepath.FromSlash(relPath))
	if refHash == "" {
		a.openFile(fullPath, 0, 0)
		return
	}
	if isNonTextPreviewable(relPath) {
		targetCopy := *md.target
		a.loadDiff(&document{repoRoot: md.root, change: ch, commit: &targetCopy, parent: md.baseHash})
		return
	}
	line, col := 0, 0
	st := entry.state.Peek()
	if st.diff != nil {
		buf := st.diff.New
		if ch.Status == "D" {
			buf = st.diff.Old
		}
		if buf != nil && st.diff.Cursor() > 0 {
			pos := buf.Pos(st.diff.Cursor())
			line, col = pos.Line+1, pos.Col+1
		}
	}
	for _, existing := range a.tabs.Peek() {
		if existing.isGitPreview() && existing.edit != nil && existing.commit != nil &&
			existing.commit.Hash == refHash && pathutil.Same(existing.path, fullPath) {
			if g, idx := a.tabs.locate(existing); g != nil && idx >= 0 {
				a.activate(g, idx, line, col)
			}
			return
		}
	}
	if st.loaded && st.diff != nil {
		text := st.diff.New.String()
		if ch.Status == "D" {
			text = st.diff.Old.String()
		}
		doc := a.newCommitFileDocument(md.root, fullPath, text, ch, &refCommit)
		a.addTab(doc, line, col, false, nil)
		return
	}
	root := md.root
	nested := root != a.root.Peek()
	targetHash := md.target.Hash
	baseHash := md.baseHash
	a.load(func(ctx context.Context) (*document, error) {
		ctx = a.gitContext(ctx)
		if nested {
			ctx = gitview.AtRoot(ctx)
		}
		before, after, err := gitview.CompareCommit(ctx, root, targetHash, baseHash, ch)
		if err != nil {
			return nil, err
		}
		text := after
		if ch.Status == "D" {
			text = before
		}
		doc := a.textDocument(fullPath, text, textfile.FromBackup(fullPath, textfile.UTF8, [32]byte{}))
		doc.repoRoot = root
		doc.change = ch
		doc.commit = &refCommit
		return doc, nil
	}, func(doc *document, err error) {
		if root != a.root.Peek() && !nested {
			return
		}
		if err != nil {
			a.notifyError("Git", err.Error(), "")
			return
		}
		a.initTextDocument(doc, nil)
		doc.edit.ReadOnly = true
		a.addTab(doc, 0, 0, false, nil)
	})
}

// --- Multi-File Diff Editor Pane ---

type multiDiffEditorPane struct{}

func (multiDiffEditorPane) ID() editorID { return editorMultiDiff }

func (multiDiffEditorPane) Mount(a *app, g *editorGroup, d *document) {
	a.multiDiffPage(g, d)
}

func (multiDiffEditorPane) RenderActions(a *app, g *editorGroup, d *document, narrow func(float32) bool) {
	a.multiDiffActions(g, d, narrow)
}

func (multiDiffEditorPane) RenderStatus(_ *app, d *document) {
	ui.Box().Style(flex)
	ui.Row().Style(fixedRow, s.Gap(5)).Children(func() {
		icon(lockIcon, 13)
		ui.Text(loc.ReadOnlyDiff())
	})
}

func (multiDiffEditorPane) Focus(g *editorGroup, _ *document) { g.body.Focus() }

func (multiDiffEditorPane) Clone(_ *app, source *document) *document { return source }

func (multiDiffEditorPane) AllowSplit(_ *document) bool { return false }

func (a *app) multiDiffActions(g *editorGroup, d *document, narrower func(float32) bool) {
	md := d.multiDiff
	if md == nil {
		return
	}
	f := &a.diffUI
	compact := func() bool { return narrower(420) }
	toggleSpaces := func() { f.ignoreWhitespace.Set(!f.ignoreWhitespace.Peek()) }
	toggleFold := func() { md.hideUnchanged.Set(!md.hideUnchanged.Peek()) }
	toggleExpandAll := func() {
		md.setAllExpanded(md.allCollapsed())
	}

	ui.ButtonBase().Style(tool).KeepFocus().
		Label(func() string {
			if md.allCollapsed() {
				return loc.GitMultiDiffExpandAll()
			}
			return loc.GitMultiDiffCollapseAll()
		}).
		Tooltip(func() string {
			if md.allCollapsed() {
				return loc.GitMultiDiffExpandAll()
			}
			return loc.GitMultiDiffCollapseAll()
		}).
		OnClick(toggleExpandAll).Children(func() {
		ui.Icon(func() *ui.SVG {
			if md.allCollapsed() {
				return expandResultsIcon.svg()
			}
			return collapseResultsIcon.svg()
		}).Style(s.Width(16), s.Height(16), s.NoShrink(true))
	})
	iconButton(diffSpaceIcon, loc.SearchPreviewSpaces(), toggleSpaces).Checked(f.ignoreWhitespace).Style(s.Checked(s.Background(s.Palette.Selection))).Hidden(compact)
	iconButton(diffFoldIcon, loc.SearchPreviewFold(), toggleFold).Checked(md.hideUnchanged).Style(s.Checked(s.Background(s.Palette.Selection))).Hidden(compact)
	ui.ButtonBase().Style(tool).Label(loc.SearchPreviewMore()).Tooltip(loc.SearchPreviewMore()).Menu(func(m *ui.Menu) {
		a.stylePopupMenu(m)
		m.Submenu(loc.SearchPreviewLayout(), func(sub *ui.Menu) {
			a.stylePopupMenu(sub)
			mode := f.layout.Peek()
			sub.Item(loc.GitInline()).Radio(mode == int(editor.DiffUnified)).OnClick(func() { f.layout.Set(int(editor.DiffUnified)) })
			sub.Item(loc.GitSplit()).Radio(mode == int(editor.DiffSplit)).OnClick(func() { f.layout.Set(int(editor.DiffSplit)) })
			sub.Item(loc.SearchPreviewAuto(loc.GitSplit())).Radio(mode == automaticDiffLayout).OnClick(func() { f.layout.Set(automaticDiffLayout) })
		})
		if compact() {
			m.Item(loc.SearchPreviewSpaces()).Checked(f.ignoreWhitespace.Peek()).OnClick(toggleSpaces)
			m.Item(loc.SearchPreviewFold()).Checked(md.hideUnchanged.Peek()).OnClick(toggleFold)
		}
		m.Separator()
		m.Item(loc.GitMultiDiffExpandAll()).OnClick(func() { md.setAllExpanded(true) })
		m.Item(loc.GitMultiDiffCollapseAll()).OnClick(func() { md.setAllExpanded(false) })
		m.Separator()
		m.Item(loc.CloseTab()).OnClick(func() { a.closeTab(d) })
	}).Children(func() { icon(searchMoreIcon, 16) })
}

type multiDiffDisplay struct {
	layout           editor.DiffLayout
	ignoreWhitespace bool
}

func (a *app) multiDiffPage(_ *editorGroup, d *document) {
	md := d.multiDiff
	if md == nil {
		return
	}
	c := ui.Current()
	f := &a.diffUI
	panel := ui.Column().Style(fill, s.Height(0), s.Overflow(s.Clip), s.Background(canvas))
	size := panel.Size()
	disp := ui.NewMemo(func() multiDiffDisplay {
		mode := f.layout.Get()
		if mode == automaticDiffLayout {
			mode = int(editor.DiffSplit)
			if automaticInline(size.Get().Width) {
				mode = int(editor.DiffUnified)
			}
		}
		return multiDiffDisplay{editor.DiffLayout(mode), f.ignoreWhitespace.Get()}
	})

	// Kick off loading for initially-expanded entries after mount.
	c.Post(func() {
		for _, entry := range md.entries {
			if entry.expanded.Peek() {
				md.loadEntry(a, c, entry)
			}
		}
	})

	panel.Children(func() {
		ui.ScrollView().TrackScroll(md.scroll).Style(fill, s.Height(0)).Children(func() {
			for _, entry := range md.entries {
				a.multiDiffSection(md, entry, c, disp)
			}
		})
	})
}

func (a *app) multiDiffSection(md *multiDiffDoc, entry *multiDiffEntry, c *ui.Context, disp *ui.Memo[multiDiffDisplay]) {
	ch := entry.change
	ui.Watch(entry.expanded.Get, func(open, prev bool) {
		if open && !prev {
			md.loadEntry(a, c, entry)
		}
	})
	badge, badgeColor := changeStatusBadge(ch.Status)
	dir := filepath.Dir(ch.Path)
	if dir == "." {
		dir = ""
	}
	subtitle := dir
	if ch.OldPath != "" {
		subtitle = filepath.FromSlash(ch.OldPath) + " → " + filepath.FromSlash(ch.Path)
	}
	ui.Column().Style(s.Width(s.Fill), s.NoShrink(true), s.Background(canvas)).Children(func() {
		// Collapsible full-width sticky file header row. The outer sticky box
		// carries the opaque panel background so hovering never lets scrolled
		// diff lines bleed through.
		ui.Box().Label(ch.Path).Style(s.Width(s.Fill), s.NoShrink(true), s.Position(s.Sticky), s.Top(0), s.ZIndex(2),
			a.bg(tpPanelBG), s.BorderWidth(0, 0, 1, 0), a.border(tpLine)).Children(func() {
			hdr := ui.Row().Group().Style(fixedRow, s.Width(s.Fill), s.Height(28), s.Padding(0, 10), s.Gap(6),
				s.Cursor(s.CursorPointer), s.Hover(s.Background(s.Palette.SurfaceHover)))
			hdr.OnClick(func() {
				next := !entry.expanded.Peek()
				entry.expanded.Set(next)
			})
			hdr.Children(func() {
				icon(downIcon, 14).Style(s.When(func() bool { return !entry.expanded.Get() }, s.Rotate(-90)))
				a.fileMark(ch.Path)
				ui.Text(filepath.Base(ch.Path)).Style(single, s.FontSize(12.5), s.FontWeight(s.Medium), s.TextColor(ink), s.Strikethrough(ch.Status == "D"))
				if subtitle != "" {
					ui.Text(filepath.FromSlash(subtitle)).Style(single, small, s.FontSize(12))
				}
				ui.Text(badge).Style(s.FontSize(12), s.FontWeight(s.Semibold), a.fg(badgeColor), s.NoShrink(true))
				ui.Box().Style(flex)
				iconButton(fileIcon, loc.OpenFile(), func() {
					a.openMultiDiffFile(md, entry)
				}).Style(s.Width(22), s.Height(22), s.Opacity(0.75), s.Hover(s.Opacity(1)), s.GroupHover(s.Opacity(1)), s.GroupFocusWithin(s.Opacity(1)))
			})
		})

		// Expanded edge-to-edge diff body.
		ui.Show(entry.expanded.Get, func() {
			ui.Column().Style(s.Width(s.Fill), s.BorderWidth(0, 0, 1, 0), a.border(tpLine)).Children(func() {
				ui.DynamicOn(entry.state.Get, func(st multiDiffEntryState) {
					switch {
					case st.loading || !st.loaded:
						ui.Text(loc.GitReadingChanges()).Style(small, s.Padding(10, 14))
					case st.errText != "":
						ui.Text(st.errText).Style(small, s.Padding(10, 14))
					case st.image != nil:
						ui.Row().Style(s.Width(s.Fill), s.Justify(s.Center), s.Padding(12)).Children(func() {
							switch src := st.image.src.(type) {
							case *ui.Bitmap:
								ui.Image(src).Fit(ui.Contain).Style(s.MaxWidth(s.Fill), s.MaxHeight(360))
							case *ui.SVG:
								ui.Image(src).Fit(ui.Contain).Style(s.MaxWidth(s.Fill), s.MaxHeight(360))
							}
						})
					case st.diff != nil:
						diff := st.diff
						diff.Bindings = a.keys.editorKeys.diff
						diff.Wrap = true
						diff.FitContent = true
						diff.NoScrollbars = true
						diff.ScrollPastEnd = false
						diff.ExpandUnchanged = !md.hideUnchanged.Peek()
						ui.Watch(md.hideUnchanged.Get, func(hide, before bool) {
							if hide == before {
								return
							}
							if hide {
								diff.CollapseAll()
							} else {
								diff.ExpandAll()
							}
						})
						ui.DynamicOn(disp.Get, func(d multiDiffDisplay) {
							diff.Layout = d.layout
							diff.IgnoreWhitespace = d.ignoreWhitespace
							editor.DiffView(diff).Style(s.Width(s.Fill))
						})
					}
				})
			})
		})
	})
}
