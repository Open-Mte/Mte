package app

import (
	"path/filepath"
	"slices"
	"strings"
	"weak"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"

	"mte/internal/textfile"
)

// A history entry must not retain a buffer (or a whole detached split).
// Positions use the editor's UTF-8 byte columns, just like search results.
type navLocation struct {
	path     string
	group    weak.Pointer[editorGroup]
	pos      editor.Pos
	kind     editorID
	encoding textfile.Encoding
}

func locationOf(g *editorGroup, d *document) navLocation {
	at := navLocation{path: d.path, group: weak.Make(g), kind: d.kind()}
	if d.edit != nil {
		at.pos = d.edit.CursorPos()
		at.encoding = d.encoding.Get()
	}
	return at
}

type navigationHistory struct {
	root      string
	locations []navLocation
	index     int
	lastEdit  navLocation
	closed    []closedTab
	available *ui.Signal[navActions]
}

type navActions struct{ back, forward, lastEdit, reopen bool }

func (n *navigationHistory) update() {
	if n.available != nil {
		n.available.Set(navActions{
			back: n.index > 0, forward: n.index+1 < len(n.locations),
			lastEdit: n.lastEdit.path != "", reopen: len(n.closed) > 0,
		})
	}
}

func (n *navigationHistory) actions() navActions {
	if n.available == nil {
		return navActions{}
	}
	return n.available.Get()
}

func (a *app) canGoBack() bool       { return a.nav.actions().back }
func (a *app) canGoForward() bool    { return a.nav.actions().forward }
func (a *app) canGoLastEdit() bool   { return a.nav.actions().lastEdit }
func (a *app) canReopenClosed() bool { return a.nav.actions().reopen }

func (a *app) watchNavigation() {
	n := &a.nav
	if n.available == nil {
		n.available = ui.NewSignal(navActions{})
	}
	type current struct {
		root     string
		doc      *document
		location navLocation
		version  uint64
		preview  bool
	}
	ui.Watch(func() current {
		d := a.current()
		now := current{root: a.root.Get(), doc: d, preview: a.quick.jump.Get() != nil}
		if d == nil || d.diff != nil || d.isGitPreview() || d.panelView != "" || d.workspaceTrust {
			return now
		}
		now.location = locationOf(a.tabs.active.Get(), d)
		if d.edit != nil {
			now.version = d.contentVersion()
			now.preview = now.preview || d.edit.Composing()
		}
		return now
	}, func(now, prev current) {
		if n.root != now.root {
			*n = navigationHistory{root: now.root, available: n.available}
			n.update()
		}
		// Previewing several symbols and cancelling must leave no trace.
		if now.preview {
			return
		}
		if now.location.path == "" {
			n.index = len(n.locations)
			n.update()
			return
		}
		d := now.doc
		edited := prev.doc == d && now.version != prev.version && d.edit != nil &&
			(d.modified() || d.edit.Buffer.CanRedo())
		if edited {
			n.lastEdit = now.location
		}
		n.record(now.location, prev.preview && !edited)
	})
}

// Coalesce typing and nearby caret moves. Explicit search, symbol and
// go-to-line jumps still create a stop even one column away.
func (n *navigationHistory) record(at navLocation, explicit bool) {
	defer n.update()
	// Leaving the welcome page by reopening the last editor should not
	// add an identical stop for Back.
	if n.index == len(n.locations) && n.index > 0 && n.locations[n.index-1] == at {
		n.index--
		return
	}
	if n.index < len(n.locations) {
		prev := n.locations[n.index]
		same := prev.path == at.path && prev.group == at.group && prev.kind == at.kind
		delta := at.pos.Line - prev.pos.Line
		if same && (prev.pos == at.pos || !explicit && delta > -10 && delta < 10) {
			n.locations[n.index] = at
			return
		}
		n.locations = n.locations[:n.index+1]
	}
	const limit = 100
	if len(n.locations) == limit {
		n.locations = slices.Delete(n.locations, 0, 1)
	}
	n.index = len(n.locations)
	n.locations = append(n.locations, at)
}

func (a *app) goBack()    { a.goHistory(-1) }
func (a *app) goForward() { a.goHistory(1) }

func (a *app) goHistory(delta int) {
	n := &a.nav
	i := n.index + delta
	if i < 0 || i >= len(n.locations) {
		return
	}
	at := n.locations[i]
	a.visitLocation(at, nil, func(d *document) {
		if d == nil {
			a.relocateNavigation(at.path, "")
			return
		}
		// Only advance after the asynchronous open actually succeeded.
		if i < len(n.locations) && n.locations[i] == at {
			n.index = i
			n.locations[i] = locationOf(a.tabs.active.Peek(), d)
			n.update()
		}
	})
}

func (a *app) goLastEdit() {
	if at := a.nav.lastEdit; at.path != "" {
		a.visitLocation(at, nil, func(d *document) {
			if d != nil {
				a.nav.record(locationOf(a.tabs.active.Peek(), d), true)
			}
		})
	}
}

// Prefer the original pane. Reopening a closed split view can share an
// existing buffer while restoring the closed view's own cursor and scroll.
func (a *app) visitLocation(at navLocation, closed *closedTab, done func(*document)) {
	a.stopLoad()
	g := at.group.Value()
	if g == nil || !a.tabs.containsGroup(g) {
		g = a.tabs.active.Peek()
	}
	visit := func(d *document) {
		if d == nil {
			done(nil)
			return
		}
		if !a.tabs.containsGroup(g) {
			g = a.tabs.active.Peek()
		}
		i := slices.Index(g.tabs.Peek(), d)
		if i < 0 {
			tabs := slices.Clone(g.tabs.Peek())
			d.preview = ui.NewSignal(false)
			d.pinned = ui.NewSignal(closed != nil && closed.pinned)
			i = len(tabs)
			if closed != nil {
				i = tabSlot(tabs, d.isPinned(), closed.index)
			}
			g.tabs.Set(slices.Insert(tabs, i, d))
		}
		if d.edit != nil {
			if at.kind != "" && a.editorRegistry().isTextBacked(at.kind, d.path) {
				d.setEditorKind(at.kind)
			} else {
				d.setEditorKind(editorText)
			}
			if closed == nil {
				d.edit.GoTo(at.pos)
			} else {
				d.edit.Select(d.buffer.Offset(closed.anchor), d.buffer.Offset(at.pos))
				d.edit.SetScrollX(closed.x)
				d.edit.SetScrollY(closed.y)
			}
		}
		a.activate(g, i, 0, 0)
		done(d)
	}
	for d := range a.tabs.views {
		if d.diff != nil || d.isGitPreview() || d.panelView != "" || d.workspaceTrust || d.path != at.path {
			continue
		}
		compatible := d.peekKind() == at.kind ||
			(d.edit != nil && !d.forcedBinary && (at.kind == "" || a.editorRegistry().isTextBacked(at.kind, d.path)))
		if !compatible {
			continue
		}
		if local := g.viewOf(d); local != nil {
			visit(local)
		} else if closed != nil {
			visit(a.copyView(d))
		} else {
			g, _ = a.tabs.locate(d)
			visit(d)
		}
		return
	}
	if !filepath.IsAbs(at.path) {
		done(nil)
		return
	}
	openID := at.kind
	if openID == editorBinaryNotice || openID == editorMerge {
		openID = editorText
	}
	a.readDocument(at.path, fileOpen{editorID: openID, loaded: visit}, at.encoding, nil)
}

func (a *app) relocateNavigation(from, to string) {
	n := &a.nav
	relocate := func(at *navLocation) bool {
		if !pathInside(at.path, from) {
			return false
		}
		if to == "" {
			return true
		}
		at.path = to + strings.TrimPrefix(at.path, from)
		return false
	}
	if relocate(&n.lastEdit) {
		n.lastEdit = navLocation{}
	}
	for i := len(n.locations) - 1; i >= 0; i-- {
		if relocate(&n.locations[i]) {
			n.locations = slices.Delete(n.locations, i, i+1)
			if i < n.index {
				n.index--
			}
		}
	}
	n.closed = slices.DeleteFunc(n.closed, func(t closedTab) bool { return to == "" && pathInside(t.path, from) })
	for i := range n.closed {
		relocate(&n.closed[i].navLocation)
	}
	n.update()
}
