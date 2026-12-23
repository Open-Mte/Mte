package app

import (
	"log"
	"maps"
	"slices"
	"time"

	"github.com/egoist/mygo/ui"

	"mte/internal/loc"
	"mte/internal/settings"
)

type workbenchViewID string

const (
	viewExplorer     workbenchViewID = "explorer"
	viewOutline      workbenchViewID = "outline"
	viewFileTimeline workbenchViewID = "fileTimeline"
	viewSearch       workbenchViewID = "search"
	viewGitRepos     workbenchViewID = "gitRepos"
	viewGitChanges   workbenchViewID = "gitChanges"
	viewGitTimeline  workbenchViewID = "gitTimeline"
	viewProblems     workbenchViewID = "problems"
	viewOutput       workbenchViewID = "output"
	viewTerminal     workbenchViewID = "terminal"
)

var allWorkbenchViews = []workbenchViewID{
	viewExplorer,
	viewOutline,
	viewFileTimeline,
	viewSearch,
	viewGitRepos,
	viewGitChanges,
	viewGitTimeline,
	viewProblems,
	viewOutput,
	viewTerminal,
}

type dockZone string

const (
	dockExplorer dockZone = "sidebar.explorer"
	dockSearch   dockZone = "sidebar.search"
	dockSource   dockZone = "sidebar.source"
	dockBottom   dockZone = "bottom"
	dockRight    dockZone = "right"
	dockEditor   dockZone = "editor"
)

var dockContainers = []dockZone{
	dockExplorer,
	dockSearch,
	dockSource,
	dockBottom,
	dockRight,
}

const defaultRightSidebarWidth = 320

func isValidWorkbenchView(id workbenchViewID) bool {
	return slices.Contains(allWorkbenchViews, id)
}

func isSidebarDock(z dockZone) bool {
	return z == dockExplorer || z == dockSearch || z == dockSource
}

func panelDockZone(p panel) dockZone {
	switch p {
	case search:
		return dockSearch
	case source:
		return dockSource
	default:
		return dockExplorer
	}
}

func dockZonePanel(z dockZone) (panel, bool) {
	switch z {
	case dockExplorer:
		return explorer, true
	case dockSearch:
		return search, true
	case dockSource:
		return source, true
	default:
		return explorer, false
	}
}

func defaultDockZone(id workbenchViewID) dockZone {
	switch id {
	case viewExplorer, viewOutline, viewFileTimeline:
		return dockExplorer
	case viewSearch:
		return dockSearch
	case viewGitRepos, viewGitChanges, viewGitTimeline:
		return dockSource
	default:
		return dockBottom
	}
}

type dockLayoutMode string

const (
	dockLayoutTabs  dockLayoutMode = "tabs"
	dockLayoutStack dockLayoutMode = "stack"
)

func defaultDockMode(z dockZone) dockLayoutMode {
	if isSidebarDock(z) {
		return dockLayoutStack
	}
	return dockLayoutTabs
}

func defaultDockModes() map[dockZone]dockLayoutMode {
	out := make(map[dockZone]dockLayoutMode, len(dockContainers))
	for _, z := range dockContainers {
		out[z] = defaultDockMode(z)
	}
	return out
}

func defaultDockZones() map[dockZone][]workbenchViewID {
	return map[dockZone][]workbenchViewID{
		dockExplorer: {viewExplorer, viewOutline, viewFileTimeline},
		dockSearch:   {viewSearch},
		dockSource:   {viewGitRepos, viewGitChanges, viewGitTimeline},
		dockBottom:   {viewProblems, viewOutput, viewTerminal},
		dockRight:    {},
	}
}

func cloneDockZones(src map[dockZone][]workbenchViewID) map[dockZone][]workbenchViewID {
	out := make(map[dockZone][]workbenchViewID, len(dockContainers))
	for _, z := range dockContainers {
		out[z] = slices.Clone(src[z])
	}
	return out
}

func dockZonesEqual(a, b map[dockZone][]workbenchViewID) bool {
	return maps.EqualFunc(a, b, slices.Equal)
}

func bottomTabForView(id workbenchViewID) (bottomPanelTab, bool) {
	switch id {
	case viewProblems:
		return bottomTabProblems, true
	case viewOutput:
		return bottomTabOutput, true
	case viewTerminal:
		return bottomTabTerminal, true
	default:
		return bottomTabTerminal, false
	}
}

func viewForBottomTab(tab bottomPanelTab) workbenchViewID {
	switch tab {
	case bottomTabProblems:
		return viewProblems
	case bottomTabOutput:
		return viewOutput
	default:
		return viewTerminal
	}
}

func dockViewTitle(id workbenchViewID) string {
	switch id {
	case viewExplorer:
		return loc.Explorer()
	case viewOutline:
		return loc.FileOutline()
	case viewFileTimeline:
		return loc.GitTimeline()
	case viewSearch:
		return loc.Search()
	case viewGitRepos:
		return loc.GitRepositories()
	case viewGitChanges:
		return loc.GitChanges()
	case viewGitTimeline:
		return loc.GitCommitHistory()
	case viewProblems:
		return loc.LspProblems()
	case viewOutput:
		return loc.LspOutput()
	case viewTerminal:
		return loc.Terminal()
	default:
		return string(id)
	}
}

func dockViewIcon(id workbenchViewID) *ui.SVG {
	switch id {
	case viewExplorer:
		return filesIcon
	case viewOutline:
		return codeIcon
	case viewFileTimeline:
		return localSaveIcon
	case viewSearch:
		return searchIcon
	case viewGitRepos:
		return repoIcon
	case viewGitChanges:
		return gitIcon
	case viewGitTimeline:
		return headIcon
	case viewProblems:
		return diagWarningIcon
	case viewOutput:
		return outputFilterIcon
	case viewTerminal:
		return terminalIcon
	default:
		return fileIcon
	}
}

func isGitView(id workbenchViewID) bool {
	return id == viewGitRepos || id == viewGitChanges || id == viewGitTimeline
}

type workbenchDock struct {
	zones             *ui.Signal[map[dockZone][]workbenchViewID]
	modes             *ui.Signal[map[dockZone]dockLayoutMode]
	bottomActive      *ui.Signal[workbenchViewID]
	rightActive       *ui.Signal[workbenchViewID]
	sidebarActive     *ui.Signal[map[dockZone]workbenchViewID]
	rightVisible      *ui.Signal[bool]
	rightWidth        *ui.Signal[float32]
	dragging          *ui.Signal[workbenchViewID]
	folded            map[workbenchViewID]*ui.Signal[bool]
	outlineCollapse   *ui.Signal[int]
	fileTimelineLocal *ui.Signal[bool]
	fileTimelineGit   *ui.Signal[bool]
	gitTimeline       *gitTimeline
	workbenchArea     ui.Element
	editorAreaEl      ui.Element
	savePending       chan struct{}
}

func newWorkbenchDock(store settings.Store, timelineFolded *ui.Signal[bool], scm *gitControls) *workbenchDock {
	zones := defaultDockZones()
	modes := defaultDockModes()
	bottomActive := viewTerminal
	rightActive := workbenchViewID("")
	rightVisible := false
	rightWidth := float32(defaultRightSidebarWidth)

	if saved, err := store.LoadWorkbenchLayout(); err == nil && saved != nil && len(saved.Zones) > 0 {
		loaded := make(map[dockZone][]workbenchViewID, len(dockContainers))
		for _, z := range dockContainers {
			loaded[z] = nil
		}
		seen := make(map[workbenchViewID]bool, len(allWorkbenchViews))
		for _, z := range dockContainers {
			for _, raw := range saved.Zones[string(z)] {
				id := workbenchViewID(raw)
				if !isValidWorkbenchView(id) || seen[id] {
					continue
				}
				seen[id] = true
				loaded[z] = append(loaded[z], id)
			}
		}
		for _, id := range allWorkbenchViews {
			if !seen[id] {
				def := defaultDockZone(id)
				loaded[def] = append(loaded[def], id)
			}
		}
		zones = loaded
		for _, z := range dockContainers {
			if m := dockLayoutMode(saved.ZoneModes[string(z)]); m == dockLayoutTabs || m == dockLayoutStack {
				modes[z] = m
			}
		}
		if id := workbenchViewID(saved.BottomActive); slices.Contains(zones[dockBottom], id) {
			bottomActive = id
		} else if len(zones[dockBottom]) > 0 {
			bottomActive = zones[dockBottom][0]
		} else {
			bottomActive = ""
		}
		if id := workbenchViewID(saved.RightActive); slices.Contains(zones[dockRight], id) {
			rightActive = id
		} else if len(zones[dockRight]) > 0 {
			rightActive = zones[dockRight][0]
		}
		if saved.RightWidth >= 180 && saved.RightWidth <= 720 {
			rightWidth = saved.RightWidth
		}
		rightVisible = saved.RightVisible && len(zones[dockRight]) > 0
	}

	sidebarActive := map[dockZone]workbenchViewID{}
	for _, z := range []dockZone{dockExplorer, dockSearch, dockSource} {
		if len(zones[z]) > 0 {
			sidebarActive[z] = zones[z][0]
		}
	}

	folded := map[workbenchViewID]*ui.Signal[bool]{
		viewExplorer:     ui.NewSignal(false),
		viewOutline:      ui.NewSignal(true),
		viewFileTimeline: timelineFolded,
		viewSearch:       ui.NewSignal(false),
		viewGitRepos:     scm.hideRepos,
		viewGitChanges:   scm.hideChanges,
		viewGitTimeline:  scm.hideTimeline,
		viewProblems:     ui.NewSignal(false),
		viewOutput:       ui.NewSignal(false),
		viewTerminal:     ui.NewSignal(false),
	}

	return &workbenchDock{
		zones:             ui.NewSignalFunc(zones, dockZonesEqual),
		modes:             ui.NewSignalFunc(modes, maps.Equal),
		bottomActive:      ui.NewSignal(bottomActive),
		rightActive:       ui.NewSignal(rightActive),
		sidebarActive:     ui.NewSignalFunc(sidebarActive, maps.Equal),
		rightVisible:      ui.NewSignal(rightVisible),
		rightWidth:        ui.NewSignal(rightWidth),
		dragging:          ui.NewSignal(workbenchViewID("")),
		folded:            folded,
		outlineCollapse:   ui.NewSignal(0),
		fileTimelineLocal: ui.NewSignal(true),
		fileTimelineGit:   ui.NewSignal(true),
	}
}

func (d *workbenchDock) modeOf(z dockZone) dockLayoutMode {
	if m, ok := d.modes.Get()[z]; ok {
		return m
	}
	return defaultDockMode(z)
}

func (d *workbenchDock) peekModeOf(z dockZone) dockLayoutMode {
	if m, ok := d.modes.Peek()[z]; ok {
		return m
	}
	return defaultDockMode(z)
}

func (d *workbenchDock) activeIn(z dockZone) workbenchViewID {
	switch z {
	case dockBottom:
		return d.bottomActive.Get()
	case dockRight:
		return d.rightActive.Get()
	default:
		cur := d.sidebarActive.Get()[z]
		views := d.viewsIn(z)
		if slices.Contains(views, cur) {
			return cur
		}
		if len(views) > 0 {
			return views[0]
		}
		return ""
	}
}

func (a *app) setZoneActive(z dockZone, id workbenchViewID) {
	switch z {
	case dockBottom:
		a.syncBottomPanelTab(id)
	case dockRight:
		a.dock.rightActive.Set(id)
	default:
		next := maps.Clone(a.dock.sidebarActive.Peek())
		next[z] = id
		a.dock.sidebarActive.Set(next)
	}
}

func (a *app) setZoneMode(z dockZone, mode dockLayoutMode) {
	if z == dockEditor || (mode != dockLayoutTabs && mode != dockLayoutStack) {
		return
	}
	if a.dock.peekModeOf(z) == mode {
		return
	}
	next := maps.Clone(a.dock.modes.Peek())
	next[z] = mode
	a.dock.modes.Set(next)
	if mode == dockLayoutStack {
		for _, id := range a.dock.peekViewsIn(z) {
			a.dock.foldSignal(id).Set(false)
		}
	}
	a.saveWorkbenchLayout()
}

func (a *app) toggleZoneMode(z dockZone) {
	if a.dock.peekModeOf(z) == dockLayoutTabs {
		a.setZoneMode(z, dockLayoutStack)
	} else {
		a.setZoneMode(z, dockLayoutTabs)
	}
}

func (d *workbenchDock) viewsIn(z dockZone) []workbenchViewID {
	return d.zones.Get()[z]
}

func (d *workbenchDock) peekViewsIn(z dockZone) []workbenchViewID {
	return d.zones.Peek()[z]
}

func (d *workbenchDock) zoneOf(id workbenchViewID) dockZone {
	for _, z := range dockContainers {
		if slices.Contains(d.zones.Get()[z], id) {
			return z
		}
	}
	return dockEditor
}

func (d *workbenchDock) peekZoneOf(id workbenchViewID) dockZone {
	for _, z := range dockContainers {
		if slices.Contains(d.zones.Peek()[z], id) {
			return z
		}
	}
	return dockEditor
}

func (d *workbenchDock) foldSignal(id workbenchViewID) *ui.Signal[bool] {
	if sig, ok := d.folded[id]; ok {
		return sig
	}
	sig := ui.NewSignal(false)
	d.folded[id] = sig
	return sig
}

func (a *app) syncBottomPanelTab(id workbenchViewID) {
	a.dock.bottomActive.Set(id)
	if tab, ok := bottomTabForView(id); ok {
		a.terminals.tab.Set(tab)
	}
}

func (a *app) locateEditorView(id workbenchViewID) (*editorGroup, int, *document) {
	for _, g := range a.tabs.layout.Peek().groups() {
		for i, d := range g.tabs.Peek() {
			if d.panelView == id {
				return g, i, d
			}
		}
	}
	return nil, -1, nil
}

func (a *app) isViewVisible(id workbenchViewID) bool {
	if a.dock == nil {
		return false
	}
	z := a.dock.zoneOf(id)
	switch {
	case z == dockBottom:
		if !a.terminals.visible.Get() {
			return false
		}
		if a.dock.modeOf(dockBottom) == dockLayoutStack {
			return !a.dock.foldSignal(id).Get()
		}
		return a.dock.bottomActive.Get() == id
	case z == dockRight:
		if !a.dock.rightVisible.Get() {
			return false
		}
		if a.dock.modeOf(dockRight) == dockLayoutStack {
			return !a.dock.foldSignal(id).Get()
		}
		return a.dock.rightActive.Get() == id
	case isSidebarDock(z):
		if a.hidden.Get() || panelDockZone(a.panel.Get()) != z {
			return false
		}
		if a.dock.modeOf(z) == dockLayoutTabs {
			return a.dock.activeIn(z) == id
		}
		return true
	case z == dockEditor:
		if a.terminals.maximized.Get() {
			return false
		}
		for _, g := range a.tabs.layout.Get().groups() {
			if cur := g.current(); cur != nil && cur.panelView == id {
				return true
			}
		}
		return false
	default:
		return false
	}
}

func (a *app) hasVisibleGitView() bool {
	if a.dock == nil {
		return a.panel.Peek() == source
	}
	return ui.Untrack(func() bool {
		return a.isViewVisible(viewGitRepos) || a.isViewVisible(viewGitChanges) || a.isViewVisible(viewGitTimeline)
	})
}

func (a *app) newPanelViewDocument(id workbenchViewID) *document {
	return &document{
		path:      "mte-view://" + string(id),
		panelView: id,
		preview:   ui.NewSignal(false),
		pinned:    ui.NewSignal(false),
	}
}

func (a *app) removeViewFromZones(zones map[dockZone][]workbenchViewID, id workbenchViewID) (dockZone, int) {
	for _, z := range dockContainers {
		if idx := slices.Index(zones[z], id); idx >= 0 {
			zones[z] = slices.Delete(zones[z], idx, idx+1)
			return z, idx
		}
	}
	return "", -1
}

func (a *app) reconcileEmptyDock(z dockZone, zones map[dockZone][]workbenchViewID) {
	switch z {
	case dockBottom:
		views := zones[dockBottom]
		if len(views) == 0 {
			a.dock.bottomActive.Set("")
			a.terminals.visible.Set(false)
			a.terminals.maximized.Set(false)
			return
		}
		if !slices.Contains(views, a.dock.bottomActive.Peek()) {
			a.syncBottomPanelTab(views[0])
		}
	case dockRight:
		views := zones[dockRight]
		if len(views) == 0 {
			a.dock.rightActive.Set("")
			a.dock.rightVisible.Set(false)
			return
		}
		if !slices.Contains(views, a.dock.rightActive.Peek()) {
			a.dock.rightActive.Set(views[0])
		}
	}
}

// moveViewToDock moves any workbench view (from sidebar, bottom panel, right
// sidebar, or editor tab) into targetZone at index before (<0 appends).
func (a *app) moveViewToDock(id workbenchViewID, targetZone dockZone, before int) {
	if !isValidWorkbenchView(id) || targetZone == dockEditor {
		return
	}
	// Remove from editor if currently docked as an editor tab.
	if g, idx, _ := a.locateEditorView(id); g != nil {
		g.remove(idx)
		a.tabs.closeEmpty(g)
	}

	next := cloneDockZones(a.dock.zones.Peek())
	oldZone, oldIdx := a.removeViewFromZones(next, id)

	list := next[targetZone]
	if before < 0 || before > len(list) {
		before = len(list)
	} else if oldZone == targetZone && oldIdx >= 0 && oldIdx < before {
		before--
	}
	next[targetZone] = slices.Insert(list, before, id)
	a.dock.zones.Set(next)

	if oldZone != "" && oldZone != targetZone {
		a.reconcileEmptyDock(oldZone, next)
	}

	switch {
	case targetZone == dockBottom:
		a.syncBottomPanelTab(id)
		a.terminals.visible.Set(true)
		a.dock.foldSignal(id).Set(false)
	case targetZone == dockRight:
		a.dock.rightActive.Set(id)
		a.dock.rightVisible.Set(true)
		a.dock.foldSignal(id).Set(false)
	case isSidebarDock(targetZone):
		if p, ok := dockZonePanel(targetZone); ok {
			a.panel.Set(p)
			a.hidden.Set(false)
		}
		a.setZoneActive(targetZone, id)
		a.dock.foldSignal(id).Set(false)
		if id == viewGitRepos {
			a.scm.hideReposSection.Set(false)
		}
	}

	a.onViewShown(id)
	a.saveWorkbenchLayout()
}

// moveViewToEditor docks any workbench view as a tab in an editor group,
// supporting reordering, moving across groups, and 4-edge splitting.
func (a *app) moveViewToEditor(id workbenchViewID, target *editorGroup, side editorDrop, before int) {
	if !isValidWorkbenchView(id) {
		return
	}
	if target == nil {
		target = a.tabs.active.Peek()
	}
	if side == dropNone {
		side = dropCenter
	}

	// Already in an editor group: reuse standard tab transfer (no duplication).
	if _, _, existing := a.locateEditorView(id); existing != nil {
		a.transferTab(existing, target, side, before, false)
		a.onViewShown(id)
		return
	}

	root := a.tabs.layout.Peek()
	if !slices.Contains(root.groups(), target) {
		target = a.tabs.active.Peek()
	}

	// Remove from its previous dock zone.
	next := cloneDockZones(a.dock.zones.Peek())
	oldZone, _ := a.removeViewFromZones(next, id)
	a.dock.zones.Set(next)
	if oldZone != "" {
		a.reconcileEmptyDock(oldZone, next)
	}

	if a.terminals.maximized.Peek() {
		a.terminals.maximized.Set(false)
	}

	// Determine destination editor group and tab index.
	tabs := target.tabs.Peek()
	switch side {
	case dropTab:
		before = min(max(0, before), len(tabs))
	case dropCenter:
		before = len(tabs)
	default:
		if len(tabs) > 0 {
			target = a.addEditorGroup(target, side)
		}
		before = 0
	}

	doc := a.newPanelViewDocument(id)
	destTabs := target.tabs.Peek()
	before = tabSlot(destTabs, false, before)
	target.tabs.Set(slices.Insert(slices.Clone(destTabs), before, doc))
	target.index.Set(before)
	a.tabs.active.Set(target)

	a.onViewShown(id)
	a.saveWorkbenchLayout()
}

// returnEditorView returns a view docked in an editor tab back to its default
// dock zone without forcibly opening a hidden container.
func (a *app) returnEditorView(id workbenchViewID) {
	if !isValidWorkbenchView(id) {
		return
	}
	if a.dock.peekZoneOf(id) != dockEditor {
		return
	}
	home := defaultDockZone(id)
	next := cloneDockZones(a.dock.zones.Peek())
	next[home] = append(next[home], id)
	a.dock.zones.Set(next)
	if home == dockBottom && a.dock.bottomActive.Peek() == "" {
		a.syncBottomPanelTab(id)
	}
	if home == dockRight && a.dock.rightActive.Peek() == "" {
		a.dock.rightActive.Set(id)
	}
	a.saveWorkbenchLayout()
}

func (a *app) returnAllEditorViews() {
	for _, g := range a.tabs.layout.Peek().groups() {
		for _, d := range g.tabs.Peek() {
			if d.panelView != "" {
				a.returnEditorView(d.panelView)
			}
		}
	}
}

func (a *app) resetViewLocation(id workbenchViewID) {
	if !isValidWorkbenchView(id) {
		return
	}
	a.moveViewToDock(id, defaultDockZone(id), -1)
}

func (a *app) resetAllViewLocations() {
	// Close any panel views currently docked in editor groups.
	for _, g := range slices.Clone(a.tabs.layout.Peek().groups()) {
		tabs := g.tabs.Peek()
		for i := len(tabs) - 1; i >= 0; i-- {
			if tabs[i].panelView != "" {
				g.remove(i)
			}
		}
		a.tabs.closeEmpty(g)
	}
	a.dock.zones.Set(defaultDockZones())
	a.dock.modes.Set(defaultDockModes())
	a.syncBottomPanelTab(viewTerminal)
	a.dock.rightActive.Set("")
	a.dock.rightVisible.Set(false)
	a.saveWorkbenchLayout()
}

func (a *app) revealView(id workbenchViewID) {
	if !isValidWorkbenchView(id) {
		return
	}
	z := a.dock.peekZoneOf(id)
	switch {
	case z == dockBottom:
		a.syncBottomPanelTab(id)
		a.dock.foldSignal(id).Set(false)
		a.terminals.visible.Set(true)
	case z == dockRight:
		a.dock.rightActive.Set(id)
		a.dock.foldSignal(id).Set(false)
		a.dock.rightVisible.Set(true)
	case isSidebarDock(z):
		if p, ok := dockZonePanel(z); ok {
			a.panel.Set(p)
			a.hidden.Set(false)
		}
		a.setZoneActive(z, id)
		a.dock.foldSignal(id).Set(false)
		if id == viewGitRepos {
			a.scm.hideReposSection.Set(false)
		}
	case z == dockEditor:
		if g, idx, _ := a.locateEditorView(id); g != nil {
			if a.terminals.maximized.Peek() {
				a.terminals.maximized.Set(false)
			}
			g.index.Set(idx)
			a.tabs.active.Set(g)
		} else {
			a.moveViewToDock(id, defaultDockZone(id), -1)
			return
		}
	}
	a.onViewShown(id)
}

func (a *app) onViewShown(id workbenchViewID) {
	switch id {
	case viewTerminal:
		p := &a.terminals
		if active := p.active.Peek(); active != nil {
			p.focusOnMount = true
			if active.view.Valid() {
				p.focusOnMount = false
				active.view.Focus()
			}
		} else if p.pending == nil {
			a.newTerminal()
		}
	case viewSearch:
		a.focusSearch()
	case viewGitRepos, viewGitChanges, viewGitTimeline:
		if a.root.Peek() != "" && a.git.Peek() == nil {
			a.refreshGit()
		}
	}
}

func (a *app) toggleSecondarySidebar() {
	if a.dock.rightVisible.Peek() {
		a.dock.rightVisible.Set(false)
		a.saveWorkbenchLayout()
		return
	}
	views := a.dock.peekViewsIn(dockRight)
	if len(views) > 0 && !slices.Contains(views, a.dock.rightActive.Peek()) {
		a.dock.rightActive.Set(views[0])
	}
	a.dock.rightVisible.Set(true)
	a.saveWorkbenchLayout()
}

func (a *app) saveWorkbenchLayout() {
	if a.history == nil || a.history.store.Dir == "" || a.dock == nil {
		return
	}
	raw := a.dock.zones.Peek()
	zones := make(map[string][]string, len(dockContainers))
	for _, z := range dockContainers {
		list := make([]string, len(raw[z]))
		for i, id := range raw[z] {
			list[i] = string(id)
		}
		zones[string(z)] = list
	}
	rawModes := a.dock.modes.Peek()
	zoneModes := make(map[string]string, len(dockContainers))
	for _, z := range dockContainers {
		if m, ok := rawModes[z]; ok {
			zoneModes[string(z)] = string(m)
		}
	}
	layout := settings.WorkbenchLayout{
		Version:      1,
		Zones:        zones,
		ZoneModes:    zoneModes,
		BottomActive: string(a.dock.bottomActive.Peek()),
		RightActive:  string(a.dock.rightActive.Peek()),
		RightVisible: a.dock.rightVisible.Peek(),
		RightWidth:   a.dock.rightWidth.Peek(),
	}
	store := a.history.store
	prev, done := a.dock.savePending, make(chan struct{})
	a.dock.savePending = done
	go func() {
		if prev != nil {
			<-prev
		}
		if err := store.SaveWorkbenchLayout(layout); err != nil {
			log.Printf("save workbench layout: %v", err)
		}
		close(done)
	}()
}

func (a *app) watchDockPersistence() {
	if a.history == nil || a.history.store.Dir == "" || a.dock == nil {
		return
	}
	c := ui.Current()
	ui.Watch(a.dock.rightWidth.Get, func(_, _ float32) {
		cancel := c.After(400*time.Millisecond, a.saveWorkbenchLayout)
		ui.OnCleanup(cancel)
	})
}

// outerDockEdgeAt detects drags to the outer edge of collapsed dock containers
// (Right Secondary Sidebar, Left Primary Sidebar, Bottom Panel) even on a
// single-frame drag gesture before edge overlay strips finish laying out.
func (a *app) outerDockEdgeAt(at ui.Point) (dockZone, ui.Rect) {
	const edge = float32(28)
	if wb := a.dock.workbenchArea; wb.Valid() {
		r := wb.Bounds()
		if !a.dock.rightVisible.Peek() && at.X >= r.X+r.W-edge && at.X <= r.X+r.W && at.Y >= r.Y && at.Y <= r.Y+r.H {
			w := min(float32(200), r.W/3)
			return dockRight, ui.Rect{X: r.X + r.W - w, Y: r.Y, W: w, H: r.H}
		}
		if a.hidden.Peek() && at.X >= r.X && at.X <= r.X+edge && at.Y >= r.Y && at.Y <= r.Y+r.H {
			w := min(float32(200), r.W/3)
			return panelDockZone(a.panel.Peek()), ui.Rect{X: r.X, Y: r.Y, W: w, H: r.H}
		}
	}
	if ea := a.dock.editorAreaEl; ea.Valid() {
		r := ea.Bounds()
		if !a.terminals.visible.Peek() && at.Y >= r.Y+r.H-edge && at.Y <= r.Y+r.H && at.X >= r.X && at.X <= r.X+r.W {
			h := min(float32(160), r.H/3)
			return dockBottom, ui.Rect{X: r.X, Y: r.Y + r.H - h, W: r.W, H: h}
		}
	}
	return "", ui.Rect{}
}

// attachViewDrag enables dragging a view header or tab to any container.
func (a *app) attachViewDrag(el ui.Element, id workbenchViewID) ui.Element {
	return el.Drag(id).OnDragging(func(active bool) {
		if active {
			a.dock.dragging.Set(id)
		} else if a.dock.dragging.Peek() == id {
			a.dock.dragging.Set("")
		}
	}).OnDragMissed(func(_ ui.Point) {
		if a.dock.dragging.Peek() == id {
			a.dock.dragging.Set("")
		}
	})
}

// viewMoveMenu appends "Move View to..." and "Reset View Location" entries to a context menu.
func (a *app) viewMoveMenu(m *ui.Menu, id workbenchViewID) {
	z := a.dock.peekZoneOf(id)
	m.Submenu(loc.MoveViewTo(), func(sub *ui.Menu) {
		a.stylePopupMenu(sub)
		if !isSidebarDock(z) {
			sub.Item(loc.MoveToPrimarySidebar()).OnClick(func() {
				a.moveViewToDock(id, panelDockZone(a.panel.Peek()), -1)
			})
		}
		if z != dockRight {
			sub.Item(loc.MoveToSecondarySidebar()).OnClick(func() {
				a.moveViewToDock(id, dockRight, -1)
			})
		}
		if z != dockBottom {
			sub.Item(loc.MoveToBottomPanel()).OnClick(func() {
				a.moveViewToDock(id, dockBottom, -1)
			})
		}
		if z != dockEditor {
			sub.Item(loc.MoveToEditorArea()).OnClick(func() {
				a.moveViewToEditor(id, a.tabs.active.Peek(), dropCenter, -1)
			})
		}
	})
	if z != dockEditor {
		m.Separator()
		if a.dock.peekModeOf(z) == dockLayoutTabs {
			m.Item(loc.DockSwitchToStack()).OnClick(func() { a.setZoneMode(z, dockLayoutStack) })
		} else {
			m.Item(loc.DockSwitchToTabs()).OnClick(func() { a.setZoneMode(z, dockLayoutTabs) })
		}
	}
	if z != defaultDockZone(id) {
		m.Item(loc.ResetViewLocation()).OnClick(func() { a.resetViewLocation(id) })
	}
}
