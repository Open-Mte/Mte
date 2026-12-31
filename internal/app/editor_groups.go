package app

import (
	"slices"

	"github.com/egoist/mygo/ui"

	"mte/internal/pathutil"
)

// Each group holds at most one view of any given file.
type editorGroup struct {
	tabs         *ui.Signal[[]*document]
	index        *ui.Signal[int]
	body, editor ui.Element
	editors      *editorRegistry
}

func newEditorGroup(docs []*document) *editorGroup {
	return &editorGroup{tabs: ui.NewSignalFunc(docs, nil), index: ui.NewSignal(0)}
}

func (g *editorGroup) current() *document {
	tabs, i := g.tabs.Get(), g.index.Get()
	if i < 0 || i >= len(tabs) {
		return nil
	}
	return tabs[i]
}

func (g *editorGroup) focus() {
	d := g.current()
	if d == nil {
		return
	}
	reg := g.editors
	if reg == nil {
		reg = newEditorRegistry()
	}
	reg.paneFor(d.peekKind()).Focus(g, d)
}

func (g *editorGroup) remove(i int) {
	tabs := slices.Delete(slices.Clone(g.tabs.Peek()), i, i+1)
	index := g.index.Peek()
	if i < index {
		index--
	}
	g.tabs.Set(tabs)
	g.index.Set(max(0, min(index, len(tabs)-1)))
}

// Layout changes replace the affected branch. Selecting a tab or resizing
// the divider only updates that group's view or the divider's percentage.
type editorLayout struct {
	group         *editorGroup
	first, second *editorLayout
	stacked       bool
	percent       *ui.Signal[float32]
}

func (l *editorLayout) groups() []*editorGroup {
	if l.group != nil {
		return []*editorGroup{l.group}
	}
	return slices.Concat(l.first.groups(), l.second.groups())
}

// Count adjacent panes along one axis. A perpendicular branch takes one
// share, just like a single editor.
func (l *editorLayout) shares(stacked bool) float32 {
	if l.group != nil || l.stacked != stacked {
		return 1
	}
	return l.first.shares(stacked) + l.second.shares(stacked)
}

func (l *editorLayout) balanced() float32 {
	return 100 * l.first.shares(l.stacked) / l.shares(l.stacked)
}

func (l *editorLayout) replace(g *editorGroup, next *editorLayout) *editorLayout {
	if l.group == g {
		return next
	}
	if l.group != nil {
		return l
	}
	left, right := l.first.replace(g, next), l.second.replace(g, next)
	switch {
	case left == nil:
		return right
	case right == nil:
		return left
	case left == l.first && right == l.second:
		return l
	}
	branch := *l
	branch.first, branch.second = left, right
	// Keep equally sized columns equal until the user moves the divider.
	if l.percent.Peek() == l.balanced() {
		branch.percent = ui.NewSignal(branch.balanced())
	}
	return &branch
}

type editorTabs struct {
	layout     *ui.Signal[*editorLayout]
	active     *ui.Signal[*editorGroup]
	mainActive *ui.Signal[*editorGroup]
	aux        *ui.Signal[[]*auxWindow]
	editors    *editorRegistry
	onAuxEmpty func(*auxWindow)
}

func newEditorTabs() editorTabs {
	g := newEditorGroup(nil)
	return editorTabs{
		layout:     ui.NewSignal(&editorLayout{group: g}),
		active:     ui.NewSignal(g),
		mainActive: ui.NewSignal(g),
		aux:        ui.NewSignalFunc[[]*auxWindow](nil, nil),
	}
}

func newEditorTabsWithRegistry(reg *editorRegistry) editorTabs {
	g := newEditorGroup(nil)
	g.editors = reg
	return editorTabs{
		layout:     ui.NewSignal(&editorLayout{group: g}),
		active:     ui.NewSignal(g),
		mainActive: ui.NewSignal(g),
		aux:        ui.NewSignalFunc[[]*auxWindow](nil, nil),
		editors:    reg,
	}
}

func (t editorTabs) allGroups() []*editorGroup {
	groups := t.layout.Get().groups()
	if t.aux == nil {
		return groups
	}
	aux := t.aux.Get()
	if len(aux) == 0 {
		return groups
	}
	out := slices.Clone(groups)
	for _, w := range aux {
		out = append(out, w.layout.Get().groups()...)
	}
	return out
}

func (t editorTabs) peekAllGroups() []*editorGroup {
	groups := t.layout.Peek().groups()
	if t.aux == nil {
		return groups
	}
	aux := t.aux.Peek()
	if len(aux) == 0 {
		return groups
	}
	out := slices.Clone(groups)
	for _, w := range aux {
		out = append(out, w.layout.Peek().groups()...)
	}
	return out
}

func (t editorTabs) hasMainTabs() bool {
	for _, g := range t.layout.Get().groups() {
		if len(g.tabs.Get()) > 0 {
			return true
		}
	}
	return false
}

func (t editorTabs) windowOf(g *editorGroup) *auxWindow {
	if g == nil || t.aux == nil {
		return nil
	}
	for _, w := range t.aux.Peek() {
		if slices.Contains(w.layout.Peek().groups(), g) {
			return w
		}
	}
	return nil
}

func (t editorTabs) windowGroups(g *editorGroup) []*editorGroup {
	if w := t.windowOf(g); w != nil {
		return w.layout.Peek().groups()
	}
	return t.layout.Peek().groups()
}

func (t editorTabs) layoutSignalFor(g *editorGroup) *ui.Signal[*editorLayout] {
	if w := t.windowOf(g); w != nil {
		return w.layout
	}
	return t.layout
}

func (t editorTabs) containsGroup(g *editorGroup) bool {
	return g != nil && slices.Contains(t.peekAllGroups(), g)
}

func (t editorTabs) mainActiveGroup() *editorGroup {
	groups := t.layout.Peek().groups()
	if t.mainActive != nil {
		if g := t.mainActive.Peek(); g != nil && slices.Contains(groups, g) {
			return g
		}
	}
	if len(groups) > 0 {
		return groups[0]
	}
	return nil
}

func (t editorTabs) mainCurrentView() documentView {
	var g *editorGroup
	if t.mainActive != nil {
		g = t.mainActive.Get()
	}
	if g == nil {
		groups := t.layout.Get().groups()
		if len(groups) > 0 {
			g = groups[0]
		}
	}
	if g == nil {
		return documentView{}
	}
	return g.currentView()
}

// Search, replacement and workspace save guards visit each shared file
// once, even when the first tab showing it is not the active view.
func (t editorTabs) Get() []*document {
	root := t.layout.Get()
	var aux []*auxWindow
	if t.aux != nil {
		aux = t.aux.Get()
	}
	if root.group != nil && len(aux) == 0 {
		return root.group.tabs.Get()
	}
	var docs []*document
	seen := make(map[*textModel]bool)
	for _, g := range t.allGroups() {
		for _, d := range g.tabs.Get() {
			if d.textModel != nil {
				if seen[d.textModel] {
					continue
				}
				seen[d.textModel] = true
			}
			docs = append(docs, d)
		}
	}
	return docs
}

func (t editorTabs) Peek() []*document { return ui.Untrack(t.Get) }

// Replacing the workspace starts a single group.
func (t editorTabs) Set(docs []*document) {
	g := newEditorGroup(docs)
	g.editors = t.editors
	t.active.Set(g)
	if t.mainActive != nil {
		t.mainActive.Set(g)
	}
	t.layout.Set(&editorLayout{group: g})
}

func (t editorTabs) views(yield func(*document) bool) {
	for _, g := range t.peekAllGroups() {
		for _, d := range g.tabs.Peek() {
			if !yield(d) {
				return
			}
		}
	}
}

func (d *document) sameResource(other *document) bool {
	if d == other {
		return true
	}
	if d.panelView != "" && d.panelView == other.panelView {
		return true
	}
	if d.workspaceTrust && other.workspaceTrust {
		return true
	}
	if d.textModel != nil && d.textModel == other.textModel {
		return true
	}
	if d.diff != nil && other.diff != nil && d.diff.New == other.diff.New {
		return true
	}
	return d.edit == nil && other.edit == nil &&
		d.diff == nil && other.diff == nil &&
		d.panelView == "" && other.panelView == "" &&
		!d.workspaceTrust && !other.workspaceTrust &&
		!d.isGitPreview() && !other.isGitPreview() &&
		d.path != "" && pathutil.Same(d.path, other.path) &&
		d.peekKind() == other.peekKind()
}

func (g *editorGroup) viewOf(d *document) *document {
	for _, view := range g.tabs.Peek() {
		if d.sameResource(view) {
			return view
		}
	}
	return nil
}

func (t editorTabs) viewsOf(d *document) []*document {
	var views []*document
	for view := range t.views {
		if d.sameResource(view) {
			views = append(views, view)
		}
	}
	return views
}

func composingText(views []*document) bool {
	return slices.ContainsFunc(views, func(view *document) bool {
		return view.edit != nil && view.edit.Composing()
	})
}

func (t editorTabs) locate(d *document) (*editorGroup, int) {
	for _, g := range t.peekAllGroups() {
		if i := slices.Index(g.tabs.Peek(), d); i >= 0 {
			return g, i
		}
	}
	return nil, -1
}

func (t editorTabs) closeEmpty(g *editorGroup) {
	if len(g.tabs.Peek()) != 0 {
		return
	}
	if w := t.windowOf(g); w != nil {
		root := w.layout.Peek()
		if root.group != nil {
			if t.onAuxEmpty != nil {
				t.onAuxEmpty(w)
			}
			return
		}
		next := root.replace(g, nil)
		groups := next.groups()
		at := slices.Index(root.groups(), g)
		fallback := groups[min(at, len(groups)-1)]
		if w.active.Peek() == g {
			w.active.Set(fallback)
		}
		if t.active.Peek() == g {
			t.active.Set(fallback)
		}
		w.layout.Set(next)
		return
	}
	root := t.layout.Peek()
	if root.group != nil {
		return
	}
	next := root.replace(g, nil)
	groups := next.groups()
	at := slices.Index(root.groups(), g)
	fallback := groups[min(at, len(groups)-1)]
	if t.mainActive != nil && t.mainActive.Peek() == g {
		t.mainActive.Set(fallback)
	}
	if t.active.Peek() == g {
		t.active.Set(fallback)
	}
	t.layout.Set(next)
}

func (a *app) current() *document { return a.tabs.active.Get().current() }

func (a *app) activeEditor() ui.Element { return a.tabs.active.Peek().editor }

func (a *app) selectGroup(g *editorGroup) {
	if w := a.tabs.windowOf(g); w != nil {
		a.focusedAux = w
		if w.active.Peek() != g {
			w.active.Set(g)
		}
	} else {
		a.focusedAux = nil
		if a.tabs.mainActive != nil && a.tabs.mainActive.Peek() != g {
			a.tabs.mainActive.Set(g)
		}
		if a.terminals.maximized.Peek() {
			a.restoreEditorArea(g)
		}
	}
	if a.tabs.active.Peek() != g {
		a.stopLoad()
		a.tabs.active.Set(g)
	}
}

func (a *app) splitEditor(g *editorGroup) {
	side := dropRight
	if ui.Current().Modifiers()&ui.Alt != 0 {
		side = dropBottom
	}
	a.splitEditorTo(g, side)
}

func (a *app) splitEditorTo(g *editorGroup, side editorDrop) {
	if d := g.current(); d != nil {
		a.transferTab(d, g, side, -1, true)
	}
}

func (a *app) transferTab(d *document, target *editorGroup, side editorDrop, before int, duplicate bool) {
	if d.panelView != "" || d.workspaceTrust {
		duplicate = false
	}
	source, from := a.tabs.locate(d)
	if source == nil || side == dropNone || !a.tabs.containsGroup(target) {
		return
	}
	if a.draggedTab == d {
		a.draggedTabHandled = true
	}
	crossWindow := a.tabs.windowOf(source) != a.tabs.windowOf(target)
	switch side {
	case dropTab:
		before = min(max(0, before), len(target.tabs.Peek()))
		if source == target && (before == from || before == from+1) {
			return
		}
	case dropCenter:
		if source == target {
			return
		}
		before = len(target.tabs.Peek())
	default:
		if !duplicate && source == target && len(target.tabs.Peek()) == 1 {
			return
		}
		target, before = a.addEditorGroup(target, side), 0
	}
	a.stopLoad()
	if crossWindow && !duplicate {
		a.closeLSPPeek(d)
	}
	d.preview.Set(false)
	if source != target && !duplicate {
		source.remove(from)
		a.tabs.closeEmpty(source)
	}

	// A drop onto an existing view keeps that pane's own cursor and scroll.
	// Within a single group even a modified drag only reorders the tab.
	tabs := target.tabs.Peek()
	existing := target.viewOf(d)
	visible := existing != nil && target.current() == existing
	if existing != nil {
		existing.preview.Set(false)
		at := slices.Index(tabs, existing)
		if side == dropCenter {
			before = at
		} else if at < before {
			before--
		}
		if before != at {
			tabs = slices.Delete(slices.Clone(tabs), at, at+1)
			before = tabSlot(tabs, existing.isPinned(), before)
			target.tabs.Set(slices.Insert(tabs, before, existing))
		}
	} else {
		if duplicate {
			d = a.copyView(d)
		}
		before = tabSlot(tabs, d.isPinned(), before)
		target.tabs.Set(slices.Insert(slices.Clone(tabs), before, d))
	}
	target.index.Set(before)
	a.selectGroup(target)
	if crossWindow {
		a.focusGroupWindow(target)
	}
	if visible {
		target.focus()
	}
}

func (a *app) addEditorGroup(target *editorGroup, side editorDrop) *editorGroup {
	added := newEditorGroup(nil)
	added.editors = a.editorRegistry()
	split := &editorLayout{
		first: &editorLayout{group: target}, second: &editorLayout{group: added},
		stacked: side == dropTop || side == dropBottom, percent: ui.NewSignal[float32](50),
	}
	if side == dropLeft || side == dropTop {
		split.first, split.second = split.second, split.first
	}
	layoutSig := a.tabs.layoutSignalFor(target)
	layoutSig.Set(layoutSig.Peek().replace(target, split))
	return added
}
