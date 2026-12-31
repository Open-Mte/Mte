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

	"mte/internal/gitview"
	"mte/internal/loc"
	"mte/internal/pathutil"
	"mte/internal/textfile"
)

// Text views share one buffer, undo stack and disk revision. Their editor
// states own the selections, scrolling and find bars independently.
type textModel struct {
	file     *textfile.File
	buffer   *editor.Buffer
	language *ui.Signal[*editor.Language]
	encoding *ui.Signal[textfile.Encoding]
	ending   *ui.Signal[string]
	saving   *ui.Signal[bool]
	version  *ui.Signal[uint64]
	outline  outlineSource
	diverged bool
}

type document struct {
	*textModel
	path     string
	edit       *editor.State
	gitEdit    *gitEditor // Mounted text view only.
	lspPeek     *lspPeek               // Mounted text view inline peek (definitions/references).
	hover       *editorHoverController // Mounted text view hover lifecycle controller.
	hasBlocks        bool
	blameInlays      []editor.Inlay
	lspInlays        []editor.Inlay
	hasInlays        bool
	lspHighlights    []editor.TextBackground
	searchHighlights []editor.TextBackground
	blame            *ui.Signal[*gitBlameData]
	blameOwner *gitBlameOwner
	merge      *ui.Signal[*mergeEditor]
	indent   *ui.Signal[editor.Indentation]
	preview         *ui.Signal[bool]     // Temporary tab, independent of its content.
	pinned          *ui.Signal[bool]     // Each view can be pinned independently.
	editorKind      *ui.Signal[editorID] // Active Layer 1 editor pane ID for this tab.
	rendered        *ui.Signal[bool]     // Kept synced with preview modes for compatibility.
	image           *imagePreview        // Raster images have no text buffer.
	imageZoom       *imagePreviewZoom    // Per-view zoom and scroll state for image preview.
	csv             *csvEditorState      // Per-view virtualized table state for CSV editor.
	video           *videoPreview        // Native video preview player and playback state.
	audio           *audioPreview        // Native audio preview player and playback state.
	custom          any                  // Opaque payload owned by custom non-text editors.
	binaryNotice    *binaryNoticeInfo    // Non-nil when displaying the binary file warning pane.
	forcedBinary    bool                 // True when a binary file was forcibly opened as read-only text.
	change          gitview.Change
	status      *gitview.Status
	commit      *gitview.Commit
	parent      string
	repoRoot    string
	comparePath string
	diff            *editor.DiffState
	revealFirstHunk bool
	panelView       workbenchViewID // Non-empty when hosting a docked workbench view.
	workspaceTrust  bool            // True when hosting the Workspace Trust management tab.
}

func (d *document) isFileCompare() bool { return d.diff != nil && d.comparePath != "" }

func (d *document) isGitPreview() bool {
	return d != nil && d.image != nil && d.diff == nil && (d.commit != nil || d.change.Path != "")
}

func (d *document) kind() editorID {
	if d == nil {
		return ""
	}
	if d.panelView != "" {
		return editorPanelView
	}
	if d.workspaceTrust {
		return editorWorkspaceTrust
	}
	if d.diff != nil {
		return editorDiff
	}
	if d.merge != nil && d.merge.Get() != nil {
		return editorMerge
	}
	if d.editorKind != nil {
		if id := d.editorKind.Get(); id != "" {
			return id
		}
	}
	if d.binaryNotice != nil {
		return editorBinaryNotice
	}
	if d.image != nil {
		return editorImagePreview
	}
	if d.video != nil {
		return editorVideoPreview
	}
	if d.audio != nil {
		return editorAudioPreview
	}
	if d.rendered != nil && d.rendered.Get() {
		if isSVG(d.path) {
			return editorImagePreview
		}
		return editorMarkdownPreview
	}
	return editorText
}

func (d *document) peekKind() editorID {
	return ui.Untrack(d.kind)
}

func (d *document) setEditorKind(id editorID) {
	if d == nil {
		return
	}
	if d.editorKind == nil {
		d.editorKind = ui.NewSignal(id)
	} else {
		d.editorKind.Set(id)
	}
	if d.rendered != nil {
		d.rendered.Set(isPreviewEditorKind(id))
	}
}

func (d *document) releaseResources() {
	if d == nil {
		return
	}
	if d.video != nil {
		d.video.close()
	}
	if d.audio != nil {
		d.audio.close()
	}
}

func (a *app) releaseAllTabResources() {
	if a == nil {
		return
	}
	for d := range a.tabs.views {
		d.releaseResources()
	}
}

func (d *document) syncEditorBlocks() {
	if d == nil || d.edit == nil {
		return
	}
	var blocks []editor.Block
	if g := d.gitEdit; g != nil {
		if len(g.conflictBlocks) > 0 {
			blocks = append(blocks, slices.Clone(g.conflictBlocks)...)
		}
		if p := g.preview.Peek(); p != nil {
			blocks = append(blocks, g.peekBlock(p))
		}
		g.hasBlocks = len(blocks) > 0
	}
	if p := d.lspPeek; p != nil {
		blocks = append(blocks, p.block())
	}
	if len(blocks) == 0 && !d.hasBlocks {
		d.syncEditorInput()
		return
	}
	d.hasBlocks = len(blocks) > 0
	d.edit.SetBlocks(blocks)
	d.syncEditorInput()
	d.edit.Refresh()
}

func (d *document) syncEditorInput() {
	if d == nil || d.edit == nil {
		return
	}
	var gitInput func(editor.InputEvent) bool
	if g := d.gitEdit; g != nil && g.gutterActive {
		gitInput = g.gutterPress
	}
	if d.lspPeek == nil {
		d.edit.OnInput = gitInput
		return
	}
	d.edit.OnInput = func(e editor.InputEvent) bool {
		if e.Kind == editor.InputScroll {
			if p := d.lspPeek; p != nil && p.handleHostScroll(e) {
				return true
			}
		}
		if gitInput != nil {
			return gitInput(e)
		}
		return false
	}
}

func (d *document) setBlameInlays(inlays []editor.Inlay) {
	if d == nil {
		return
	}
	if slices.Equal(d.blameInlays, inlays) {
		return
	}
	d.blameInlays = slices.Clone(inlays)
	d.syncEditorInlays()
}

func (d *document) setLSPInlays(inlays []editor.Inlay) {
	if d == nil {
		return
	}
	if slices.Equal(d.lspInlays, inlays) {
		return
	}
	d.lspInlays = slices.Clone(inlays)
	d.syncEditorInlays()
}

func (d *document) syncEditorInlays() {
	if d == nil || d.edit == nil {
		return
	}
	merged := make([]editor.Inlay, 0, len(d.lspInlays)+len(d.blameInlays))
	merged = append(merged, d.lspInlays...)
	merged = append(merged, d.blameInlays...)
	if len(merged) == 0 && !d.hasInlays {
		return
	}
	d.hasInlays = len(merged) > 0
	d.edit.SetInlays(merged)
	d.edit.Refresh()
}

func (d *document) setLSPHighlights(bgs []editor.TextBackground) {
	if d == nil || d.edit == nil || slices.Equal(d.lspHighlights, bgs) {
		return
	}
	d.lspHighlights = bgs
	d.syncEditorTextBackgrounds()
}

func (d *document) setSearchHighlights(bgs []editor.TextBackground, marks []editor.ScrollMark) {
	if d == nil || d.edit == nil {
		return
	}
	bgChanged := !slices.Equal(d.searchHighlights, bgs)
	marksChanged := !slices.Equal(d.edit.ScrollMarks, marks)
	if !bgChanged && !marksChanged {
		return
	}
	d.searchHighlights = bgs
	d.edit.ScrollMarks = marks
	if bgChanged {
		d.syncEditorTextBackgrounds()
	} else {
		d.edit.Refresh()
	}
}

func (d *document) syncEditorTextBackgrounds() {
	if d == nil || d.edit == nil {
		return
	}
	if len(d.lspHighlights) == 0 && len(d.searchHighlights) == 0 {
		if len(d.edit.TextBackgrounds) == 0 {
			return
		}
		d.edit.TextBackgrounds = nil
		d.edit.Refresh()
		return
	}
	merged := make([]editor.TextBackground, 0, len(d.lspHighlights)+len(d.searchHighlights))
	merged = append(merged, d.lspHighlights...)
	merged = append(merged, d.searchHighlights...)
	if slices.Equal(d.edit.TextBackgrounds, merged) {
		return
	}
	d.edit.TextBackgrounds = merged
	d.edit.Refresh()
}

func (d *document) title() string {
	if d.panelView != "" {
		return dockViewTitle(d.panelView)
	}
	if d.workspaceTrust {
		return loc.WorkspaceTrustTabTitle()
	}
	name := filepath.Base(d.path)
	if d.isFileCompare() {
		return filepath.Base(d.comparePath) + " ↔ " + name
	}
	if d.commit != nil {
		return loc.FilesCommitTab(name, shortCommitHash(d.commit.Hash))
	}
	if d.diff != nil || d.isGitPreview() {
		if d.change.Staged {
			return loc.FilesStagedTab(name)
		}
		return loc.FilesWorkingTreeTab(name)
	}
	return name
}

// State.Version only notifies bindings while its own editor is mounted.
// The shared version also wakes hidden tabs and rendered previews.
func (d *document) contentVersion() uint64 {
	d.version.Get()
	return d.edit.Version()
}

func (d *document) refreshBuffer() {
	d.edit.Refresh()
	d.version.Set(d.edit.Buffer.Version())
}

func (d *document) dirty() bool {
	if d.edit == nil {
		return false
	}
	d.contentVersion()
	d.ending.Get() // A line-ending change does not bump MyGo's text version.
	d.saving.Get() // MarkSaved does not itself change the buffer version.
	return d.modified()
}

// If a save finished after more typing, the buffer's last MarkSaved no
// longer describes the disk, even if the user undoes back to that version.
func (d *document) modified() bool {
	return d.edit != nil && (d.diverged || d.edit.Buffer.Modified())
}

func hasChanges(docs []*document) bool {
	return slices.ContainsFunc(docs, func(d *document) bool {
		return d.edit != nil && (d.saving.Peek() || d.modified())
	})
}

func hasSaving(docs []*document) bool {
	return slices.ContainsFunc(docs, func(d *document) bool {
		return d.edit != nil && d.saving.Peek()
	})
}

func (a *app) stopLoad() {
	if a.cancelLoad != nil {
		a.cancelLoad()
		a.cancelLoad = nil
	}
	a.loading.Set(false)
}

func (a *app) load(build func(context.Context) (*document, error), finish func(*document, error)) {
	a.stopLoad()
	ctx, cancel := context.WithCancel(context.Background())
	a.cancelLoad = cancel
	a.loading.Set(true)
	c := ui.Current()
	go func() {
		doc, err := build(ctx)
		c.Post(func() {
			if ctx.Err() != nil {
				return
			}
			a.stopLoad()
			finish(doc, err)
		})
	}()
}

func (a *app) addTab(doc *document, line, col int, preview bool, replace *document) {
	doc.preview = ui.NewSignal(preview)
	doc.pinned = ui.NewSignal(false)
	g := a.tabs.active.Peek()
	tabs := slices.Clone(g.tabs.Peek())
	// Reuse a slot only after loading succeeded and the old buffer is clean,
	// or when the user explicitly requested reopening this document.
	i := -1
	switch {
	case replace != nil:
		owner, at := a.tabs.locate(replace)
		if owner == nil || at < 0 {
			return
		}
		g = owner
		tabs = slices.Clone(g.tabs.Peek())
		i = at
		// Reopening with another encoding replaces the shared buffer in
		// every group. Leaving one view behind would allow a stale save.
		if replace.edit != nil && doc.edit != nil && replace.textModel != doc.textModel {
			for _, other := range a.tabs.peekAllGroups() {
				if other == g {
					continue
				}
				if old := other.viewOf(replace); old != nil && old.edit != nil {
					next := *doc
					next.preview = old.preview
					next.pinned = old.pinned
					a.restoreTextView(&next, old)
					groupTabs := slices.Clone(other.tabs.Peek())
					groupTabs[slices.Index(groupTabs, old)] = &next
					other.tabs.Set(groupTabs)
				}
			}
		}
	case doc.diff != nil || doc.isGitPreview():
		// History, live changes and file comparisons use separate slots. After
		// a merge there can be several of each kind, so refresh the visible one.
		sameKind := func(d *document) bool {
			if d.diff == nil && !d.isGitPreview() {
				return false
			}
			if doc.isFileCompare() {
				return d.isFileCompare() && (!d.isPinned() || pathutil.Same(d.comparePath, doc.comparePath) && pathutil.Same(d.path, doc.path))
			}
			return !d.isFileCompare() && (d.commit == nil) == (doc.commit == nil) &&
				(!d.isPinned() || d.path == doc.path && d.commit == doc.commit && d.parent == doc.parent)
		}
		if current := g.current(); current != nil && sameKind(current) {
			i = g.index.Peek()
		} else {
			i = slices.IndexFunc(tabs, sameKind)
		}
	case preview:
		i = slices.IndexFunc(tabs, func(d *document) bool {
			return !d.isPinned() && d.preview.Peek() && (d.edit == nil || !d.saving.Peek() && !d.modified())
		})
	}
	if i < 0 {
		i = len(tabs)
		tabs = append(tabs, doc)
	} else {
		if tabs[i].isPinned() {
			doc.pinned.Set(true)
			doc.preview.Set(false)
		}
		if tabs[i] != doc {
			tabs[i].releaseResources()
		}
		tabs[i] = doc
	}
	g.tabs.Set(tabs)
	a.activate(g, i, line, col)
}

func (a *app) activate(g *editorGroup, index, line, col int) {
	a.activateWithFocus(g, index, line, col, true)
}

func (a *app) activateWithFocus(g *editorGroup, index, line, col int, focus bool) {
	a.dismissComparison()
	a.selectGroup(g)
	d := g.tabs.Peek()[index]
	same := g.index.Peek() == index
	g.index.Set(index)
	if d.edit != nil && line > 0 {
		d.edit.GoTo(editor.Pos{Line: line - 1, Col: max(0, col-1)})
		a.nav.record(locationOf(g, d), true)
	}
	if focus {
		if w := a.tabs.windowOf(g); w != nil {
			a.focusAuxWindow(w)
		}
		if same && d.edit != nil {
			switch d.peekKind() {
			case editorText:
				g.editor.Focus()
			case editorCSV:
				g.focus()
			}
		}
	}
}

func (a *app) openFile(path string, line, col int) {
	a.showFile(path, fileOpen{pos: filePosition{line: line, byteColumn: col}})
}

// Search results carry byte columns. Quick Open counts characters, so defer
// conversion until we have the decoded buffer (including any unsaved edits).
type filePosition struct {
	line, byteColumn, characterColumn int // one-based, zero if unspecified
}

func (p filePosition) column(buf *editor.Buffer) int {
	if p.characterColumn == 0 {
		return p.byteColumn
	}
	if p.characterColumn <= 1 || p.line < 1 || p.line > buf.LineCount() {
		return 1
	}
	text := buf.Line(p.line - 1)
	for i := range text {
		if p.characterColumn == 1 {
			return i + 1
		}
		p.characterColumn--
	}
	return len(text) + 1
}

func (a *app) openFileAt(path string, line, column int) {
	a.showFile(path, fileOpen{pos: filePosition{line: line, characterColumn: column}})
}

func (a *app) revealFileAt(path string, line, column int) {
	a.showFile(path, fileOpen{pos: filePosition{line: line, characterColumn: column}, keepFocus: true})
}

type fileOpen struct {
	pos       filePosition
	temporary bool
	render    bool
	editorID  editorID
	forceText bool
	keepFocus bool
	merge     *mergeEditor
	// History may restore the file to a different group or tab position.
	loaded func(*document)
	// onReady fires once the file is activated (existing tab or newly loaded)
	// or with nil if loading failed or was canceled.
	onReady func(*document)
}

func (a *app) resolveOpenTarget(path string, opt fileOpen) editorID {
	if opt.pos.line > 0 || opt.merge != nil {
		return editorText
	}
	if opt.editorID != "" {
		return opt.editorID
	}
	if opt.render {
		return a.editorRegistry().defaultPreviewKind(path)
	}
	return a.resolveEditorForPath(path)
}

func (a *app) showFile(path string, opt fileOpen) {
	a.stopLoad()
	path = filepath.Clean(path)
	targetID := a.resolveOpenTarget(path, opt)
	opt.editorID = targetID
	opt.render = isPreviewEditorKind(targetID)

	// First prefer an already-open tab matching both path and target editor
	// (prioritizing the active group), so split views in different modes stay intact.
	var exact, fallback *document
	activeGroup := a.tabs.active.Peek()
	for d := range a.tabs.views {
		if d.diff != nil || d.isGitPreview() || d.panelView != "" || d.workspaceTrust || !pathutil.Same(d.path, path) {
			continue
		}
		g, _ := a.tabs.locate(d)
		curKind := d.peekKind()
		if curKind == targetID || (curKind == editorBinaryNotice && targetID == editorText && !opt.forceText) {
			if exact == nil || g == activeGroup {
				exact = d
			}
		}
		if fallback == nil || g == activeGroup {
			fallback = d
		}
	}
	if d := exact; d != nil {
		if !opt.temporary {
			d.preview.Set(false)
		}
		col := 0
		if d.edit != nil {
			if opt.merge != nil {
				d.merge.Set(opt.merge)
			}
			col = opt.pos.column(d.edit.Buffer)
		}
		g, i := a.tabs.locate(d)
		a.activateWithFocus(g, i, opt.pos.line, col, !opt.keepFocus)
		if opt.onReady != nil {
			opt.onReady(d)
		}
		return
	}
	if d := fallback; d != nil {
		reg := a.editorRegistry()
		if d.edit != nil && !d.forcedBinary && reg.isTextBacked(targetID, path) {
			if !opt.temporary {
				d.preview.Set(false)
			}
			d.setEditorKind(targetID)
			if opt.merge != nil {
				d.merge.Set(opt.merge)
			}
			col := opt.pos.column(d.edit.Buffer)
			g, i := a.tabs.locate(d)
			a.activateWithFocus(g, i, opt.pos.line, col, !opt.keepFocus)
			if opt.onReady != nil {
				opt.onReady(d)
			}
			return
		}
		// Existing tab uses an incompatible representation (e.g. raster image vs text/binary notice).
		if d.edit != nil && d.modified() && len(a.tabs.viewsOf(d)) == 1 {
			a.guard(d, func() {
				a.readDocument(path, opt, "", d)
			})
			return
		}
		a.readDocument(path, opt, "", d)
		return
	}
	opt.temporary = opt.temporary && a.pref(previewMode) == "true"
	a.readDocument(path, opt, "", nil)
}

func (a *app) openFileToSide(path string) {
	a.openFilesToSide([]string{path})
}

func (a *app) openFilesToSide(paths []string) {
	if len(paths) == 0 {
		return
	}
	root, src := a.root.Peek(), a.tabs.active.Peek()
	var dest *editorGroup
	ensureDest := func() *editorGroup {
		if dest != nil && a.tabs.containsGroup(dest) {
			return dest
		}
		groups := a.tabs.windowGroups(src)
		if i := slices.Index(groups, src); i >= 0 && i+1 < len(groups) {
			dest = groups[i+1]
		} else if src.current() != nil {
			dest = a.addEditorGroup(src, dropRight)
		} else {
			dest = src
		}
		return dest
	}
	var step func(int)
	step = func(i int) {
		if i >= len(paths) || a.root.Peek() != root {
			return
		}
		path := filepath.Clean(paths[i])
		place := func(d *document) {
			if a.root.Peek() != root {
				return
			}
			if d != nil {
				g := ensureDest()
				a.selectGroup(g)
				if existing := g.viewOf(d); existing != nil {
					existing.preview.Set(false)
					a.activate(g, slices.Index(g.tabs.Peek(), existing), 0, 0)
				} else {
					a.addTab(d, 0, 0, false, nil)
				}
			}
			step(i + 1)
		}
		for _, d := range a.tabs.Peek() {
			if d.diff == nil && !d.isGitPreview() && !d.isUntitled() && pathutil.Same(d.path, path) {
				place(a.copyView(d))
				return
			}
		}
		targetID := a.resolveEditorForPath(path)
		a.readDocument(path, fileOpen{editorID: targetID, loaded: place}, "", nil)
	}
	a.stopLoad()
	step(0)
}

func (a *app) openFileCompare(leftPath, rightPath string) {
	a.openFileCompareWith(leftPath, rightPath, nil)
}

func (a *app) openFileCompareWith(leftPath, rightPath string, onReady func(*document)) {
	root := a.root.Peek()
	leftPath = pathutil.Spelling(filepath.Clean(leftPath))
	rightPath = pathutil.Spelling(filepath.Clean(rightPath))
	preferred := a.preferredEncoding()
	openText := func(path string) (string, bool) {
		for _, d := range a.tabs.Peek() {
			if d.diff == nil && d.edit != nil && !d.isUntitled() && pathutil.Same(d.path, path) {
				return d.edit.Buffer.String(), true
			}
		}
		return "", false
	}
	leftCached, hasLeft := openText(leftPath)
	rightCached, hasRight := openText(rightPath)
	a.load(func(ctx context.Context) (*document, error) {
		read := func(path, cached string, ok bool) (string, error) {
			if ok {
				return cached, nil
			}
			text, _, err := textfile.OpenPreferred(path, "", preferred)
			if err != nil {
				return "", fmt.Errorf("%s · %w", loc.FilesCompareFailed(filepath.Base(path)), err)
			}
			return text, nil
		}
		leftText, err := read(leftPath, leftCached, hasLeft)
		if err != nil {
			return nil, err
		}
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		rightText, err := read(rightPath, rightCached, hasRight)
		if err != nil {
			return nil, err
		}
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		before, after := editor.NewBuffer(leftText), editor.NewBuffer(rightText)
		before.SetLanguage(a.languageForText(leftPath, leftText))
		after.SetLanguage(a.languageForText(rightPath, rightText))
		return &document{
			path:        rightPath,
			comparePath: leftPath,
			diff:        a.newDiff(before, after, editor.DiffSplit),
		}, nil
	}, func(loaded *document, err error) {
		if root != a.root.Peek() {
			if onReady != nil {
				onReady(nil)
			}
			return
		}
		if err != nil {
			a.notifyError("", err.Error(), "")
			if onReady != nil {
				onReady(nil)
			}
			return
		}
		a.addTab(loaded, 0, 0, false, nil)
		if onReady != nil {
			onReady(loaded)
		}
	})
}

func (a *app) preferredEncoding() textfile.Encoding {
	preferred := textfile.Encoding(a.pref(fileEncoding))
	if preferred == "auto" {
		return ""
	}
	return preferred
}

const (
	// largeFileOptimizeBytes and largeFileOptimizeLines disable expensive
	// per-line editor features (soft wrap, bracket colorization, minimap)
	// when opening very large files while keeping incremental syntax
	// highlighting active.
	largeFileOptimizeBytes = 16 << 20
	largeFileOptimizeLines = 200_000
)

func isLargeBuffer(buf *editor.Buffer) bool {
	return buf != nil && (buf.Len() > largeFileOptimizeBytes || buf.LineCount() > largeFileOptimizeLines)
}

func (a *app) textDocument(path, text string, f *textfile.File) *document {
	buf := editor.NewBuffer(text)
	buf.SetLanguage(a.languageForText(path, text))
	return &document{path: path, textModel: &textModel{file: f, buffer: buf}, edit: a.textEditor(path, buf)}
}

func (a *app) textEditor(path string, buf *editor.Buffer) *editor.State {
	st := &editor.State{Buffer: buf, Label: filepath.Base(path), Theme: a.codeTheme(), Font: codeFont,
		BracketColors: !isLargeBuffer(buf), GutterDigits: 3, GutterPadding: 10, Indent: editor.IndentDetect,
		KeepScrollbars: true, Scrollbar: a.codeScrollbar(), RenderGoToLine: a.renderGoToLine}
	st.RenderFindBar = editorFind{app: a, state: st, preserveCase: a.editorPreserveCase}.render
	return st
}

func (a *app) initTextDocument(doc, old *document) {
	// Take the current bindings on the UI thread, after the file worker returns.
	doc.edit.Bindings = a.keys.editorKeys.text
	doc.editorKind = ui.NewSignal(editorText)
	doc.rendered = ui.NewSignal(false)
	doc.blame = ui.NewSignal[*gitBlameData](nil)
	doc.merge = ui.NewSignal[*mergeEditor](nil)
	doc.version = ui.NewSignal(doc.buffer.Version())
	doc.saving = ui.NewSignal(false)
	doc.encoding = ui.NewSignal(doc.file.Encoding())
	doc.ending = ui.NewSignal("")
	a.configureDocument(doc, old)
}

// loadTextDocument is the default Loader used by text-backed file editors.
func loadTextDocument(ctx context.Context, a *app, req fileLoadRequest) (*document, error) {
	if req.forceText {
		text, f, err := textfile.OpenForced(req.path, req.encoding)
		if err != nil {
			return nil, err
		}
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		d := a.textDocument(req.path, text, f)
		d.edit.ReadOnly = true
		d.forcedBinary = true
		return d, nil
	}
	text, f, err := textfile.OpenPreferred(req.path, req.encoding, req.preferred)
	if err != nil {
		if errors.Is(err, textfile.ErrBinary) {
			var size int64 = -1
			if info, statErr := os.Lstat(req.path); statErr == nil {
				size = info.Size()
			}
			return &document{
				path:         req.path,
				editorKind:   ui.NewSignal(editorBinaryNotice),
				binaryNotice: &binaryNoticeInfo{size: size, reason: err, encoding: req.encoding},
			}, nil
		}
		return nil, err
	}
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	return a.textDocument(req.path, text, f), nil
}

func (a *app) readDocument(path string, opt fileOpen, enc textfile.Encoding, old *document) {
	if a.files.savingTo != "" && pathutil.Same(path, a.files.savingTo) {
		a.notifyWarn("", loc.SavingBusy())
		if opt.onReady != nil {
			opt.onReady(nil)
		}
		return
	}
	preferred := a.preferredEncoding()
	targetID := opt.editorID
	if targetID == "" {
		targetID = a.resolveOpenTarget(path, opt)
	}
	isEncodingReopen := old != nil && old.edit != nil && enc != ""
	var version uint64
	var ending string
	if isEncodingReopen {
		version, ending = old.edit.Buffer.Version(), old.ending.Peek()
	}
	var gitRoot string
	var maybeGit bool
	if a.git.Peek() == nil && a.gitError.Peek() == nil {
		gitRoot = a.gitRoot()
	}
	var preloaded *bootFilePreload
	if old == nil && enc == "" && !opt.forceText && a.editorRegistry().isTextBacked(targetID, path) && a.manager != nil {
		preloaded = a.manager.takeBootFile(path, preferred)
	}
	a.load(func(ctx context.Context) (*document, error) {
		if gitRoot != "" {
			maybeGit = gitview.MaybeRepository(gitRoot)
		}
		if preloaded != nil {
			<-preloaded.done
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			if preloaded.err != nil {
				return nil, preloaded.err
			}
			preloaded.buffer.SetLanguage(a.languageForText(preloaded.path, preloaded.head))
			preloaded.head = ""
			return &document{
				path:      preloaded.path,
				textModel: &textModel{file: preloaded.file, buffer: preloaded.buffer},
				edit:      a.textEditor(preloaded.path, preloaded.buffer),
			}, nil
		}
		// Use the same spelling as the tree and search index for unsaved
		// buffers, moves and saves, even when opened via a command-line alias.
		path := pathutil.Spelling(path)
		return a.editorRegistry().loadFile(ctx, a, targetID, fileLoadRequest{
			path:      path,
			encoding:  enc,
			preferred: preferred,
			forceText: opt.forceText,
		})
	}, func(doc *document, err error) {
		if enc == "" && errors.Is(err, textfile.ErrEncoding) {
			if opt.onReady != nil {
				opt.onReady(nil)
			}
			a.pickEncoding(loc.FilesChooseEncoding(filepath.Base(path)), "", func(chosen textfile.Encoding) {
				a.readDocument(path, opt, chosen, old)
			})
			return
		}
		if err != nil {
			a.notifyError("", err.Error(), "")
			if opt.loaded != nil {
				opt.loaded(nil)
			}
			if opt.onReady != nil {
				opt.onReady(nil)
			}
			return
		}
		if doc.edit == nil {
			if opt.loaded != nil {
				opt.loaded(doc)
			} else {
				a.addTab(doc, 0, 0, opt.temporary, old)
			}
			if opt.onReady != nil {
				opt.onReady(doc)
			}
			a.reclaimAfterFileLoad(nil, docMemoryBytes(doc))
			return
		}
		if isEncodingReopen {
			if a.current() != old || old.saving.Peek() || old.edit.Buffer.Version() != version || old.ending.Peek() != ending {
				a.notifyInfo("", loc.FilesReopenCanceled())
				if opt.onReady != nil {
					opt.onReady(nil)
				}
				return
			}
			doc.edit.SoftWrap = old.edit.SoftWrap
			doc.edit.Buffer.SetLanguage(old.language.Peek())
			doc.edit.Indent, doc.edit.TabSize = old.edit.Indent, old.edit.TabSize
		}
		if gitRoot != "" && gitRoot == a.gitRoot() && a.git.Peek() == nil && a.gitError.Peek() == nil {
			a.gitHint = maybeGit
		}
		var prevText *document
		if isEncodingReopen {
			prevText = old
		}
		a.initTextDocument(doc, prevText)
		if doc.forcedBinary {
			doc.edit.ReadOnly = true
			targetID = editorText
		} else if a.editorRegistry().shouldFallbackToText(targetID, doc) {
			targetID = editorText
		}
		doc.setEditorKind(targetID)
		doc.merge.Set(opt.merge)
		if opt.loaded != nil {
			opt.loaded(doc)
		} else {
			a.addTab(doc, opt.pos.line, opt.pos.column(doc.edit.Buffer), opt.temporary, old)
		}
		if opt.onReady != nil {
			opt.onReady(doc)
		}
		a.reclaimAfterFileLoad(doc.file, docMemoryBytes(doc))
	})
}

func (d *document) canSave() bool {
	return d.canSaveAs() && (d.isUntitled() || d.preview.Get() || d.dirty())
}

func (a *app) saveCurrent() {
	d := a.current()
	if d == nil || !d.canSave() {
		return
	}
	if !d.isUntitled() && !d.modified() {
		// Saving a clean preview only keeps the tab open.
		d.preview.Set(false)
		return
	}
	if !d.isUntitled() && (a.isFixOnSaveEnabled() || a.isFormatOnSaveEnabled()) {
		a.runSavePipeline(d, func() {
			if a.currentViewOf(d) != nil && d.canSave() {
				a.save(d, nil)
			}
		})
		return
	}
	a.save(d, nil)
}

func (a *app) save(d *document, done func()) {
	a.saveEncoded(d, d.encoding.Peek(), done)
}

func (a *app) saveEncoded(d *document, enc textfile.Encoding, done func()) {
	if !d.canSaveAs() {
		return
	}
	if d.isUntitled() {
		a.saveAs(d, enc, done)
		return
	}
	if pathInside(d.path, a.files.moving) {
		a.notifyWarn("", loc.FilesSaveBusy())
		return
	}
	a.writeDocument(d, enc, "", done)
}

func (a *app) closeCurrent() {
	if d := a.current(); d != nil {
		if !d.isPinned() {
			a.closeTab(d)
		}
	} else {
		a.closeCurrentWindow()
	}
}

func (a *app) closeTab(d *document) {
	a.closeViews([]*document{d})
}

// A nil target protects the whole workspace, including any tabs edited
// while a previously confirmed save was still in progress.
func (a *app) guard(target *document, proceed func()) {
	var targets []*document
	if target != nil {
		targets = []*document{target}
	}
	a.guardMany(targets, proceed)
}

func (a *app) guardMany(targets []*document, proceed func()) {
	if a.confirm.Peek() {
		return
	}
	docs := targets
	if docs == nil {
		docs = a.tabs.Peek()
	}
	var dirty []*document
	for _, d := range docs {
		if d.edit == nil || targets != nil && a.currentViewOf(d) == nil {
			continue
		}
		if d.saving.Peek() {
			a.notifyWarn("", loc.SavingBusy())
			return
		}
		if d.modified() {
			dirty = append(dirty, d)
		}
	}
	if len(dirty) == 0 {
		proceed()
		return
	}
	a.stopLoad()
	a.pending = dirty
	a.pendingGuard = targets
	a.proceed = proceed
	a.setModalHost(a.focusedAux)
	a.confirm.Set(true)
}

func (a *app) confirmation() {
	ui.Watch(a.confirm.Get, func(open, wasOpen bool) {
		if !open {
			a.pending = nil
			a.pendingGuard = nil
			a.proceed = nil
			if wasOpen && a.manager != nil && !a.allowClose {
				a.manager.onQuitCanceled()
			}
		}
	})
	a.confirmationFor(nil)
}

func (a *app) confirmationFor(host *auxWindow) {
	localOpen := ui.NewSignal(false)
	ui.Watch(func() bool {
		return a.confirm.Get() && a.isModalHost(host)
	}, func(on, _ bool) {
		localOpen.Set(on)
	})
	ui.Watch(localOpen.Get, func(on, was bool) {
		if !on && was && a.confirm.Peek() && (a.modalHost == nil || a.modalHost.Peek() == host) {
			a.confirm.Set(false)
		}
	})
	confirmDialog(localOpen, func(bool) confirmation {
		targets, pending, proceed := a.pendingGuard, a.pending, a.proceed
		action := loc.Save()
		if len(pending) > 1 {
			action = loc.SaveAll()
		}
		return confirmation{
			body: func() confirmBody {
				text := confirmBody{detail: loc.FilesUnsavedLoss(), warning: true}
				if len(pending) == 1 {
					text.message = loc.FilesUnsavedOne(pending[0].title())
					return text
				}
				text.message = loc.FilesUnsavedMany(len(pending))
				const limit = 10
				var names []string
				for _, d := range pending[:min(limit, len(pending))] {
					names = append(names, d.title())
				}
				if len(pending) > limit {
					names = append(names, loc.FilesMoreUnsaved(len(pending)-limit))
				}
				text.detail = strings.Join(names, "\n") + "\n\n" + text.detail
				return text
			},
			action: action, discard: proceed,
			accept: func() { a.saveDocuments(pending, func() { a.guardMany(targets, proceed) }) },
		}
	})
}

// Copy the starting position but never the editor's internal UI references
// or callbacks. Each new state watches the same buffer on its own.
func (a *app) copyView(source *document) *document {
	if source == nil {
		return nil
	}
	return a.editorRegistry().paneFor(source.peekKind()).Clone(a, source)
}

func (a *app) restoreTextView(d, source *document) {
	d.blame = ui.NewSignal[*gitBlameData](nil)
	d.blameOwner = nil
	d.merge = ui.NewSignal[*mergeEditor](nil)
	d.edit = a.textEditor(d.path, d.buffer)
	st, prev := d.edit, source.edit
	st.Bindings = a.keys.editorKeys.text
	st.Font, st.LineNumbers, st.SoftWrap = prev.Font, prev.LineNumbers, prev.SoftWrap
	st.Indent, st.TabSize, st.ReadOnly = prev.Indent, prev.TabSize, prev.ReadOnly
	d.indent = ui.NewSignal(source.indent.Peek())
	kind := source.peekKind()
	if kind == editorMerge || kind == "" {
		kind = editorText
	}
	d.editorKind = ui.NewSignal(kind)
	d.rendered = ui.NewSignal(isPreviewEditorKind(kind))
	st.SetSelections(prev.Selections()...)
	st.SetScrollY(prev.ScrollY())
	st.SetScrollX(prev.ScrollX())
}
