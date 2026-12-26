package app

import (
	"slices"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/transfer"
	"github.com/egoist/mygo/ui"
)

type editorDrop int

const (
	dropNone editorDrop = iota
	dropCenter
	dropLeft
	dropRight
	dropTop
	dropBottom
	dropTab
)

// As in VS Code's editorDropTarget, only the outer tenth can split.
// On the top and bottom edges the outer thirds still split horizontally.
func editorDropAt(r ui.Rect, at ui.Point, docs []*document, d *document, copying bool) editorDrop {
	if !r.Contains(at) || !copying && len(docs) == 1 && docs[0] == d {
		return dropNone
	}
	x, y := at.X-r.X, at.Y-r.Y
	switch {
	case x > r.W/10 && x < r.W*9/10 && y > r.H/10 && y < r.H*9/10:
		if slices.Contains(docs, d) {
			return dropNone
		}
		return dropCenter
	case x < r.W/3:
		return dropLeft
	case x > r.W*2/3:
		return dropRight
	case y < r.H/2:
		return dropTop
	default:
		return dropBottom
	}
}

type tabDrag struct {
	doc     *document
	at      ui.Point
	copying bool
}

// MyGo checks the operation even when the pointer stays still and only
// Option (macOS) or Ctrl changes, and once more just before the drop.
// Within a tab strip the original tab is always reordered.
func trackTabDrag(el ui.Element, strip *editorGroup) *tabDrag {
	drag := &tabDrag{}
	el.OnDropOperation(func(d *document, offer transfer.Offer) transfer.Operation {
		copying := offer.Suggested == transfer.Copy && (strip == nil || !slices.Contains(strip.tabs.Peek(), d))
		if drag.copying != copying {
			drag.copying = copying
			el.Repaint()
		}
		if copying {
			return transfer.Copy
		}
		return transfer.Move
	})
	el.OnDragMove(func(d *document, at ui.Point) {
		drag.doc, drag.at = d, at
		el.Repaint()
	})
	el.OnDragOver(func(_ *document, over bool) {
		if !over {
			// Hover ends before OnDrop. Keep the operation for that call.
			drag.doc = nil
			el.Repaint()
		}
	})
	return drag
}

func (drag *tabDrag) markCopy(p *ui.Painter, at ui.Point) {
	if drag.copying {
		p.Fill(ui.Rect{X: at.X - 8, Y: at.Y - 8, W: 16, H: 16}, blue, 8)
		p.Line(at.X-4, at.Y, at.X+4, at.Y, 2, s.Palette.AccentText)
		p.Line(at.X, at.Y-4, at.X, at.Y+4, 2, s.Palette.AccentText)
	}
}

func (side editorDrop) preview(r ui.Rect) ui.Rect {
	switch side {
	case dropLeft, dropRight:
		r.W /= 2
		if side == dropRight {
			r.X += r.W
		}
	case dropTop, dropBottom:
		r.H /= 2
		if side == dropBottom {
			r.Y += r.H
		}
	}
	return r
}

type viewDragState struct {
	view workbenchViewID
	at   ui.Point
}

func trackViewDrag(el ui.Element) *viewDragState {
	drag := &viewDragState{}
	el.OnDropOperation(func(_ workbenchViewID, _ transfer.Offer) transfer.Operation {
		return transfer.Move
	})
	el.OnDragMove(func(id workbenchViewID, at ui.Point) {
		drag.view, drag.at = id, at
		el.Repaint()
	})
	el.OnDragOver(func(_ workbenchViewID, over bool) {
		if !over {
			drag.view = ""
			el.Repaint()
		}
	})
	return drag
}

func viewEditorDropAt(r ui.Rect, at ui.Point, docs []*document, id workbenchViewID) editorDrop {
	if !r.Contains(at) {
		return dropNone
	}
	var existing *document
	for _, d := range docs {
		if d.panelView == id {
			existing = d
			break
		}
	}
	if existing != nil && len(docs) == 1 {
		return dropNone
	}
	x, y := at.X-r.X, at.Y-r.Y
	switch {
	case x > r.W/10 && x < r.W*9/10 && y > r.H/10 && y < r.H*9/10:
		if existing != nil {
			return dropNone
		}
		return dropCenter
	case x < r.W/3:
		return dropLeft
	case x > r.W*2/3:
		return dropRight
	case y < r.H/2:
		return dropTop
	default:
		return dropBottom
	}
}

func (a *app) editorDropTarget(body ui.Element, g *editorGroup) {
	drag := trackTabDrag(body, nil)
	vdrag := trackViewDrag(body)
	hit := func(d *document, at ui.Point) editorDrop {
		return editorDropAt(body.Bounds(), at, g.tabs.Peek(), d, drag.copying)
	}
	hitView := func(id workbenchViewID, at ui.Point) editorDrop {
		return viewEditorDropAt(body.Bounds(), at, g.tabs.Peek(), id)
	}
	body.DrawOver(func(p *ui.Painter, r ui.Rect) {
		if drag.doc != nil {
			if side := hit(drag.doc, drag.at); side != dropNone {
				area := side.preview(r)
				p.Fill(area, blue.Alpha(0.2), 0)
				drag.markCopy(p, area.Center())
			}
			return
		}
		if vdrag.view != "" {
			if zone, area := a.outerDockEdgeAt(vdrag.at); zone != "" {
				p.Fill(area, blue.Alpha(0.22), 0)
				return
			}
			if side := hitView(vdrag.view, vdrag.at); side != dropNone {
				area := side.preview(r)
				p.Fill(area, blue.Alpha(0.2), 0)
			}
		}
	})
	body.OnDrop(func(d *document, at ui.Point) {
		if side := hit(d, at); side != dropNone {
			a.transferTab(d, g, side, -1, drag.copying)
		}
	})
	body.OnDrop(func(id workbenchViewID, at ui.Point) {
		if zone, _ := a.outerDockEdgeAt(at); zone != "" {
			a.moveViewToDock(id, zone, -1)
			return
		}
		if side := hitView(id, at); side != dropNone {
			a.moveViewToEditor(id, g, side, -1)
		}
	})
}

func (a *app) welcomeDropTarget(page ui.Element) {
	vdrag := trackViewDrag(page)
	page.DrawOver(func(p *ui.Painter, r ui.Rect) {
		if vdrag.view != "" {
			if zone, area := a.outerDockEdgeAt(vdrag.at); zone != "" {
				p.Fill(area, blue.Alpha(0.22), 0)
				return
			}
			p.Fill(r, blue.Alpha(0.16), 0)
		}
	})
	page.OnDrop(func(id workbenchViewID, at ui.Point) {
		if zone, _ := a.outerDockEdgeAt(at); zone != "" {
			a.moveViewToDock(id, zone, -1)
			return
		}
		a.moveViewToEditor(id, a.tabs.active.Peek(), dropCenter, -1)
	})
}

// Return the insertion slot before removing the source tab, and the line
// marking it. Both slots adjacent to the source leave it where it is.
func tabDropAt(x float32, docs []*document, tabs map[*document]ui.Element, d *document) (int, float32) {
	before := len(docs)
	var lineX float32
	for i, doc := range docs {
		r := tabs[doc].Bounds()
		if x < r.Center().X {
			before, lineX = i, r.X
			break
		}
		lineX = r.X + r.W
	}
	if d != nil && (before > 0 && docs[before-1] == d || before < len(docs) && docs[before] == d) {
		return -1, 0
	}
	return before, lineX
}

func (a *app) tabDropTarget(list ui.Element, g *editorGroup, tabs map[*document]ui.Element) {
	drag := trackTabDrag(list, g)
	vdrag := trackViewDrag(list)
	viewDoc := func(docs []*document, id workbenchViewID) *document {
		for _, d := range docs {
			if d.panelView == id {
				return d
			}
		}
		return nil
	}
	list.DrawOver(func(p *ui.Painter, r ui.Rect) {
		if drag.doc != nil {
			// An overflowing tab strip can scroll under a stationary pointer.
			if before, edge := tabDropAt(drag.at.X, g.tabs.Peek(), tabs, drag.doc); before >= 0 {
				left := max(r.X, min(r.X+r.W-2, edge-1))
				p.Fill(ui.Rect{X: left, Y: r.Y + 3, W: 2, H: r.H - 6}, a.palette().link, 1)
				drag.markCopy(p, ui.Point{X: max(r.X+8, min(r.X+r.W-8, edge)), Y: r.Y + 10})
			}
			return
		}
		if vdrag.view != "" {
			docs := g.tabs.Peek()
			if before, edge := tabDropAt(vdrag.at.X, docs, tabs, viewDoc(docs, vdrag.view)); before >= 0 {
				left := max(r.X, min(r.X+r.W-2, edge-1))
				p.Fill(ui.Rect{X: left, Y: r.Y + 3, W: 2, H: r.H - 6}, a.palette().link, 1)
			}
		}
	})
	list.OnDrop(func(d *document, at ui.Point) {
		if before, _ := tabDropAt(at.X, g.tabs.Peek(), tabs, d); before >= 0 {
			a.transferTab(d, g, dropTab, before, drag.copying)
		}
	})
	list.OnDrop(func(id workbenchViewID, at ui.Point) {
		docs := g.tabs.Peek()
		if before, _ := tabDropAt(at.X, docs, tabs, viewDoc(docs, id)); before >= 0 {
			a.moveViewToEditor(id, g, dropTab, before)
		}
	})
}
