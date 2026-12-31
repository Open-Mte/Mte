package app

import (
	"path/filepath"
	"slices"
	"strings"

	"github.com/egoist/mygo/ui"

	"mte/internal/loc"
	"mte/internal/pathutil"
)

func (a *app) canReopenEditorWith(d *document) bool {
	if d == nil || d.path == "" || d.panelView != "" || d.workspaceTrust || d.diff != nil || d.isGitPreview() {
		return false
	}
	return !d.isUntitled()
}

// openBinaryNoticeAnyway handles the "Open Anyway" button on binaryNoticePane,
// matching VS Code by presenting the editor selector where choosing Text Editor
// forces a read-only lossy open.
func (a *app) openBinaryNoticeAnyway(d *document) {
	if d == nil || d.path == "" {
		return
	}
	a.pickEditorForFile(d.path, d, true)
}

func (a *app) pickEditorForPath(path string) {
	if path == "" {
		return
	}
	a.pickEditorForFile(filepath.Clean(path), nil, false)
}

func (a *app) pickEditorForTab(d *document) {
	if !a.canReopenEditorWith(d) {
		return
	}
	a.pickEditorForFile(d.path, d, d.peekKind() == editorBinaryNotice)
}

func (a *app) pickEditorForFile(path string, target *document, forceTextOnSelect bool) {
	reg := a.editorRegistry()
	assoc := a.effectiveEditorAssociations()
	defID := reg.resolve(path, assoc)
	available := reg.availableFor(path, assoc)
	pattern := defaultAssociationPattern(path)

	var activeID editorID
	if target != nil {
		if k := target.peekKind(); k != editorBinaryNotice {
			activeID = k
		}
	}

	items := make([]pickItem, 0, len(available)+1)
	for _, spec := range available {
		var badges []string
		if spec.ID == defID {
			badges = append(badges, loc.EditorBadgeDefault())
		}
		if activeID != "" && spec.ID == activeID {
			badges = append(badges, loc.EditorBadgeActive())
		}
		subtitle := ""
		if spec.Detail != nil {
			subtitle = spec.Detail()
		}
		items = append(items, pickItem{
			ID:       "editor:" + string(spec.ID),
			Title:    spec.Label(),
			Detail:   strings.Join(badges, " · "),
			Subtitle: subtitle,
			Keywords: string(spec.ID),
		})
	}
	items = append(items, pickItem{
		ID:       "configure-default",
		Title:    loc.EditorConfigureDefaultFor(pattern),
		Group:    " ",
		Keywords: "default associate " + pattern,
	})

	a.pick(loc.EditorSelectFor(filepath.Base(path)), items, func(chosen string) {
		if chosen == "configure-default" {
			a.pickDefaultEditorForPattern(pattern, path, target, forceTextOnSelect)
			return
		}
		if !strings.HasPrefix(chosen, "editor:") {
			return
		}
		id := editorID(strings.TrimPrefix(chosen, "editor:"))
		force := forceTextOnSelect && id == editorText
		if target != nil {
			a.reopenTabWithEditor(target, id, force)
		} else {
			a.showFile(path, fileOpen{editorID: id, forceText: force})
		}
	})
}

func (a *app) pickDefaultEditorForPattern(pattern, path string, target *document, forceTextOnSelect bool) {
	reg := a.editorRegistry()
	assoc := a.effectiveEditorAssociations()
	defID := reg.resolve(path, assoc)
	available := reg.availableFor(path, assoc)
	_, hasCustom := assoc[pattern]

	items := make([]pickItem, 0, len(available)+1)
	for _, spec := range available {
		badge := ""
		if spec.ID == defID {
			badge = loc.EditorBadgeDefault()
		}
		subtitle := ""
		if spec.Detail != nil {
			subtitle = spec.Detail()
		}
		items = append(items, pickItem{
			ID:       "editor:" + string(spec.ID),
			Title:    spec.Label(),
			Detail:   badge,
			Subtitle: subtitle,
			Keywords: string(spec.ID),
		})
	}
	if hasCustom {
		items = append(items, pickItem{
			ID:       "reset-default",
			Title:    loc.EditorResetDefaultFor(pattern),
			Group:    " ",
			Keywords: "reset default " + pattern,
		})
	}

	a.pick(loc.EditorSelectDefaultFor(pattern), items, func(chosen string) {
		scope := userScope
		if a.root.Peek() != "" {
			if _, wsHas := a.prefs.editorAssociationsLayer(workspaceScope)[pattern]; wsHas {
				scope = workspaceScope
			}
		}
		if chosen == "reset-default" {
			a.setEditorAssociation(scope, "", pattern, "")
			nextID := a.resolveEditorForPath(path)
			if target != nil {
				a.reopenTabWithEditor(target, nextID, false)
			} else if path != "" {
				a.showFile(path, fileOpen{editorID: nextID})
			}
			return
		}
		if !strings.HasPrefix(chosen, "editor:") {
			return
		}
		id := editorID(strings.TrimPrefix(chosen, "editor:"))
		a.setEditorAssociation(scope, "", pattern, id)
		force := forceTextOnSelect && id == editorText
		if target != nil {
			a.reopenTabWithEditor(target, id, force)
		} else if path != "" {
			a.showFile(path, fileOpen{editorID: id, forceText: force})
		}
	})
}

// reopenTabWithEditor switches an existing tab to targetID in place.
// Switching between text-backed editors preserves the shared text buffer,
// unsaved edits, cursor, and undo history.
func (a *app) reopenTabWithEditor(d *document, targetID editorID, forceText bool) {
	if d == nil || targetID == "" {
		return
	}
	g, idx := a.tabs.locate(d)
	if g == nil {
		return
	}
	curKind := d.peekKind()
	if curKind == targetID && !(forceText && curKind == editorBinaryNotice) {
		a.activate(g, idx, 0, 0)
		g.focus()
		return
	}
	reg := a.editorRegistry()
	if d.edit != nil && !d.forcedBinary && reg.isTextBacked(targetID, d.path) {
		if d.merge != nil && d.merge.Peek() != nil {
			d.merge.Set(nil)
		}
		d.setEditorKind(targetID)
		a.activate(g, idx, 0, 0)
		g.focus()
		return
	}

	// Switching away from a text editor to a non-text editor (or reloading a
	// forced/binary view) replaces the tab; guard unsaved changes if this is the
	// last view of that buffer.
	proceed := func() {
		// If another tab already holds a live textModel for this file and the
		// target is text-backed, share that buffer without reloading from disk.
		if !forceText && reg.isTextBacked(targetID, d.path) {
			for other := range a.tabs.views {
				if other != d && other.edit != nil && !other.forcedBinary && other.diff == nil && !other.isGitPreview() && pathutil.Same(other.path, d.path) {
					next := a.copyView(other)
					next.setEditorKind(targetID)
					next.preview = ui.NewSignal(d.preview != nil && d.preview.Peek())
					next.pinned = ui.NewSignal(d.isPinned())
					tabs := slices.Clone(g.tabs.Peek())
					if at := slices.Index(tabs, d); at >= 0 {
						d.releaseResources()
						tabs[at] = next
						g.tabs.Set(tabs)
						a.activate(g, at, 0, 0)
						g.focus()
						return
					}
				}
			}
		}
		a.readDocument(d.path, fileOpen{editorID: targetID, forceText: forceText}, "", d)
	}
	if d.edit != nil && d.modified() && len(a.tabs.viewsOf(d)) == 1 {
		a.guard(d, proceed)
		return
	}
	proceed()
}
