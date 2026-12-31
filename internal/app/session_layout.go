package app

import (
	"context"
	"slices"

	"github.com/egoist/mygo/ui"

	"mte/internal/textfile"
)

// Capture on the UI thread. Only immutable snapshots cross to the writer,
// one per model no matter how many split views show it.
func (a *app) captureSession(discard bool) *workspaceSession {
	for _, d := range a.tabs.Peek() {
		if d.edit != nil && d.saving.Peek() {
			return nil
		}
	}
	s := &workspaceSession{Version: 1, Root: a.root.Peek()}
	type fileKey struct {
		path     string
		editorID string
	}
	ids := map[fileKey]int{}
	var capture func(*editorLayout) *sessionLayout
	capture = func(l *editorLayout) *sessionLayout {
		g := l.group
		if g == nil {
			left, right := capture(l.first), capture(l.second)
			if left == nil {
				return right
			}
			if right == nil {
				return left
			}
			return &sessionLayout{First: left, Second: right, Percent: l.percent.Peek(), Stacked: l.stacked}
		}
		out := &sessionLayout{Active: a.tabs.active.Peek() == g}
		for i, d := range g.tabs.Peek() {
			if d.panelView != "" {
				if i <= g.index.Peek() {
					out.Index = len(out.Tabs)
				}
				out.Tabs = append(out.Tabs, sessionTab{File: -1, PanelView: string(d.panelView), Pinned: d.isPinned()})
				continue
			}
			// Git diffs, transient binary notices, and management tabs are not persisted as editable files.
			if d.workspaceTrust || d.diff != nil || d.isGitPreview() || d.binaryNotice != nil || d.forcedBinary || discard && d.isUntitled() {
				continue
			}
			key := fileKey{path: d.path}
			if d.edit == nil {
				key.editorID = string(d.peekKind())
			}
			id, ok := ids[key]
			if !ok {
				id = len(s.Files)
				ids[key] = id
				f := sessionFile{Path: d.path, Image: d.image != nil, Untitled: d.isUntitled()}
				if d.edit == nil {
					f.EditorID = string(d.peekKind())
				} else {
					f.Encoding = d.encoding.Peek()
					f.Ending = d.ending.Peek()
					if lang := d.language.Peek(); lang != nil {
						f.Language = lang.Name
					}
					if d.modified() && !discard {
						snap := d.buffer.Snapshot()
						f.pending = &snap
						f.Baseline = d.file.Fingerprint()
					}
				}
				s.Files = append(s.Files, f)
			}
			kind := d.peekKind()
			tab := sessionTab{File: id, EditorID: string(kind), Pinned: d.isPinned(), Preview: d.preview.Peek()}
			if d.edit != nil {
				tab.Rendered = isPreviewEditorKind(kind)
				tab.Selections = d.edit.Selections()
				tab.ScrollX, tab.ScrollY = d.edit.ScrollX(), d.edit.ScrollY()
			}
			if i <= g.index.Peek() {
				out.Index = len(out.Tabs)
			}
			out.Tabs = append(out.Tabs, tab)
		}
		if len(out.Tabs) == 0 {
			return nil
		}
		return out
	}
	s.Layout = capture(a.tabs.layout.Peek())
	for _, w := range a.tabs.aux.Peek() {
		if auxLayout := capture(w.layout.Peek()); auxLayout != nil {
			s.Aux = append(s.Aux, auxLayout)
		}
	}
	return s
}

// Use disk contents for clean files. A draft stays recoverable even when
// its original was deleted or modified while the editor was closed.
func (a *app) loadSessionFiles(s *workspaceSession) ([]*document, int) {
	docs := make([]*document, len(s.Files))
	missing := 0
	for i, f := range s.Files {
		switch {
		case f.EditorID != "":
			if doc, err := a.editorRegistry().loadFile(context.Background(), a, editorID(f.EditorID), fileLoadRequest{path: f.Path}); err == nil && doc != nil {
				docs[i] = doc
			}
		case f.Image:
			if doc, err := a.editorRegistry().loadFile(context.Background(), a, editorImagePreview, fileLoadRequest{path: f.Path}); err == nil && doc != nil {
				docs[i] = doc
			}
		case f.Untitled:
			text := ""
			if f.Draft != nil {
				text = *f.Draft
			}
			docs[i] = a.untitledDocument(f.Path, text, f.Encoding)
		case f.Draft != nil:
			docs[i] = a.textDocument(f.Path, *f.Draft, textfile.FromBackup(f.Path, f.Encoding, f.Baseline))
		default:
			if text, file, err := textfile.OpenAs(f.Path, f.Encoding); err == nil {
				docs[i] = a.textDocument(f.Path, text, file)
			}
		}
		if docs[i] == nil {
			missing++
		}
	}
	return docs, missing
}

func (a *app) restoreTabs(s *workspaceSession, docs []*document) {
	var active *editorGroup
	var build func(*sessionLayout) *editorLayout
	build = func(l *sessionLayout) *editorLayout {
		if l.First != nil {
			left, right := build(l.First), build(l.Second)
			if left == nil {
				return right
			}
			if right == nil {
				return left
			}
			return &editorLayout{first: left, second: right, stacked: l.Stacked, percent: ui.NewSignal(l.Percent)}
		}
		var tabs []*document
		at := 0
		for i, tab := range l.Tabs {
			if tab.PanelView != "" {
				id := workbenchViewID(tab.PanelView)
				if !isValidWorkbenchView(id) {
					continue
				}
				if a.dock != nil {
					next := cloneDockZones(a.dock.zones.Peek())
					if oldZone, _ := a.removeViewFromZones(next, id); oldZone != "" {
						a.dock.zones.Set(next)
						a.reconcileEmptyDock(oldZone, next)
					}
				}
				d := a.newPanelViewDocument(id)
				d.pinned.Set(tab.Pinned)
				if i <= l.Index {
					at = len(tabs)
				}
				tabs = append(tabs, d)
				continue
			}
			if tab.File < 0 || tab.File >= len(docs) {
				continue
			}
			d := docs[tab.File]
			if d == nil {
				continue
			}
			f := s.Files[tab.File]
			if d.preview != nil {
				d = a.copyView(d)
			} else if d.edit != nil {
				a.initTextDocument(d, nil)
				if f.Language != "" {
					lang := a.languageNamed(f.Language)
					if lang != nil {
						d.buffer.SetLanguage(lang)
						d.language.Set(lang)
					}
				}
				d.ending.Set(f.Ending)
				d.diverged = f.Draft != nil
			}
			d.pinned = ui.NewSignal(tab.Pinned)
			d.preview = ui.NewSignal(tab.Preview && !tab.Pinned && f.Draft == nil)
			if d.edit != nil {
				kind := editorID(tab.EditorID)
				if kind == "" {
					if tab.Rendered {
						kind = a.editorRegistry().defaultPreviewKind(d.path)
					} else {
						kind = editorText
					}
				}
				if !a.editorRegistry().isTextBacked(kind, d.path) {
					kind = editorText
				}
				d.setEditorKind(kind)
				d.edit.SetSelections(tab.Selections...)
				d.edit.SetScrollY(tab.ScrollY)
				d.edit.SetScrollX(tab.ScrollX)
			}
			if i <= l.Index {
				at = len(tabs)
			}
			tabs = append(tabs, d)
		}
		if len(tabs) == 0 {
			return nil
		}
		g := newEditorGroup(tabs)
		g.editors = a.editorRegistry()
		g.index.Set(at)
		if l.Active {
			active = g
		}
		return &editorLayout{group: g}
	}
	var root *editorLayout
	if s.Layout != nil {
		root = build(s.Layout)
	}
	mainActive := active
	for _, auxL := range s.Aux {
		auxRoot := build(auxL)
		if auxRoot == nil {
			continue
		}
		if root == nil {
			root = auxRoot
			mainActive = active
			continue
		}
		dest := mainActive
		if dest == nil || !slices.Contains(root.groups(), dest) {
			dest = root.groups()[0]
		}
		for _, g := range auxRoot.groups() {
			for _, d := range g.tabs.Peek() {
				if dest.viewOf(d) != nil {
					continue
				}
				tabs := dest.tabs.Peek()
				at := tabSlot(tabs, d.isPinned(), len(tabs))
				dest.tabs.Set(slices.Insert(slices.Clone(tabs), at, d))
			}
		}
	}
	if root != nil {
		active = mainActive
		if active == nil || !slices.Contains(root.groups(), active) {
			active = root.groups()[0]
		}
		a.tabs.active.Set(active)
		if a.tabs.mainActive != nil {
			a.tabs.mainActive.Set(active)
		}
		a.tabs.layout.Set(root)
	}
}
