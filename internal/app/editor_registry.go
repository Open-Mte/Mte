package app

import (
	"context"
	"maps"
	"path/filepath"
	"slices"
	"strings"

	"github.com/egoist/mygo/ui"

	"mte/internal/loc"
	"mte/internal/settings"
	"mte/internal/textfile"
)

type editorID string

const (
	// File editors registered in the Open With / Editor Associations registry.
	editorText            editorID = "default"
	editorCSV             editorID = "mte.csvEditor"
	editorMarkdownPreview editorID = "mte.markdownPreview"
	editorImagePreview    editorID = "mte.imagePreview"
	editorVideoPreview    editorID = "mte.videoPreview"
	editorAudioPreview    editorID = "mte.audioPreview"

	// Built-in fallback view shown when a binary file is opened in the text editor.
	editorBinaryNotice editorID = "mte.binaryNotice"

	// Dedicated built-in editor panes (not listed in single-file Open With).
	editorDiff           editorID = "mte.diff"
	editorMerge          editorID = "mte.merge"
	editorPanelView      editorID = "mte.panelView"
	editorWorkspaceTrust editorID = "mte.workspaceTrust"
)

type editorPriority int

const (
	editorPriorityDefault  editorPriority = iota // Matched files open here by default (e.g., images).
	editorPriorityOption                         // Offered in Open With without replacing default text editor.
	editorPriorityFallback                       // Always available fallback (text editor).
)

// fileLoadRequest carries parameters passed to a registered file editor's Load callback.
type fileLoadRequest struct {
	path      string
	encoding  textfile.Encoding
	preferred textfile.Encoding
	forceText bool
}

// fileEditorSpec describes a single-file editor registered with editorRegistry.
type fileEditorSpec struct {
	ID         editorID
	Label      func() string
	Detail     func() string
	Priority   editorPriority
	Matches    func(path string) bool
	CanOpen    func(path string) bool // Defaults to Matches when nil.
	TextBacked func(path string) bool
	// Load reads path into a document ready for the editor container.
	// When nil, the default text loader (loadTextDocument) is used.
	Load func(ctx context.Context, a *app, req fileLoadRequest) (*document, error)
	// ShouldFallback reports whether an opened text-backed document should
	// fall back to editorText on initial open (e.g. oversized Markdown preview).
	ShouldFallback func(doc *document) bool
}

// isPreviewEditorKind reports whether id is a non-source preview/notice pane
// (any pane other than the text editor, diff, merge, or docked panel views).
func isPreviewEditorKind(id editorID) bool {
	return id != "" && id != editorText && id != editorDiff && id != editorMerge && id != editorPanelView && id != editorWorkspaceTrust
}

func (s fileEditorSpec) supportsPath(path string) bool {
	if s.CanOpen != nil {
		return s.CanOpen(path)
	}
	return s.Matches == nil || s.Matches(path)
}

func (s fileEditorSpec) isTextBacked(path string) bool {
	return s.TextBacked != nil && s.TextBacked(path)
}

// editorRegistry manages both Layer 1 (editorPane host views) and Layer 2
// (registered single-file editors for Open With and editorAssociations).
type editorRegistry struct {
	panes map[editorID]editorPane
	files []fileEditorSpec
}

func newEditorRegistry() *editorRegistry {
	r := &editorRegistry{
		panes: make(map[editorID]editorPane),
	}
	// Layer 1: register all built-in editor host panes.
	r.registerPane(textEditorPane{})
	r.registerPane(csvEditorPane{})
	r.registerPane(markdownPreviewPane{})
	r.registerPane(imagePreviewPane{})
	r.registerPane(videoPreviewPane{})
	r.registerPane(audioPreviewPane{})
	r.registerPane(binaryNoticePane{})
	r.registerPane(diffEditorPane{})
	r.registerPane(mergeEditorPane{})
	r.registerPane(panelViewPane{})
	r.registerPane(workspaceTrustPane{})

	// Layer 2: register single-file editors.
	r.registerFileEditor(fileEditorSpec{
		ID:         editorText,
		Label:      loc.EditorTextName,
		Detail:     loc.EditorBuiltin,
		Priority:   editorPriorityFallback,
		Matches:    func(string) bool { return true },
		CanOpen:    func(string) bool { return true },
		TextBacked: func(string) bool { return true },
	})
	r.registerFileEditor(fileEditorSpec{
		ID:         editorCSV,
		Label:      loc.EditorCSVName,
		Detail:     loc.EditorBuiltin,
		Priority:   editorPriorityDefault,
		Matches:    isCSVPath,
		CanOpen:    func(string) bool { return true },
		TextBacked: func(string) bool { return true },
		ShouldFallback: func(doc *document) bool {
			return doc != nil && doc.buffer != nil && doc.buffer.Len() > maxCSVEditorBytes
		},
	})
	r.registerFileEditor(fileEditorSpec{
		ID:         editorMarkdownPreview,
		Label:      loc.EditorMarkdownPreviewName,
		Detail:     loc.EditorBuiltin,
		Priority:   editorPriorityOption,
		Matches:    isMarkdown,
		CanOpen:    func(string) bool { return true },
		TextBacked: func(string) bool { return true },
		ShouldFallback: func(doc *document) bool {
			return doc != nil && doc.buffer != nil && doc.buffer.Len() > maxMarkdownPreviewBytes
		},
	})
	r.registerFileEditor(fileEditorSpec{
		ID:         editorImagePreview,
		Label:      loc.EditorImagePreviewName,
		Detail:     loc.EditorBuiltin,
		Priority:   editorPriorityDefault,
		Matches:    isImagePath,
		CanOpen:    isImagePath,
		TextBacked: isSVG,
		Load: func(ctx context.Context, a *app, req fileLoadRequest) (*document, error) {
			if isSVG(req.path) {
				return loadTextDocument(ctx, a, req)
			}
			img, err := readImage(req.path)
			if err != nil {
				return nil, err
			}
			return &document{
				path:       req.path,
				image:      img,
				custom:     img,
				editorKind: ui.NewSignal(editorImagePreview),
			}, nil
		},
	})
	r.registerFileEditor(fileEditorSpec{
		ID:       editorVideoPreview,
		Label:    loc.EditorVideoPreviewName,
		Detail:   loc.EditorBuiltin,
		Priority: editorPriorityDefault,
		Matches:  isVideoPath,
		CanOpen:  canOpenVideoPath,
		Load:     loadVideoDocument,
	})
	r.registerFileEditor(fileEditorSpec{
		ID:       editorAudioPreview,
		Label:    loc.EditorAudioPreviewName,
		Detail:   loc.EditorBuiltin,
		Priority: editorPriorityDefault,
		Matches:  isAudioPath,
		CanOpen:  isAudioPath,
		Load:     loadAudioDocument,
	})
	return r
}

func (r *editorRegistry) registerPane(p editorPane) {
	if r == nil || p == nil {
		return
	}
	r.panes[p.ID()] = p
}

func (r *editorRegistry) paneFor(id editorID) editorPane {
	if r != nil {
		if p, ok := r.panes[id]; ok {
			return p
		}
		if p, ok := r.panes[editorText]; ok {
			return p
		}
	}
	return textEditorPane{}
}

func (r *editorRegistry) registerFileEditor(spec fileEditorSpec) {
	if r == nil || spec.ID == "" {
		return
	}
	if i := slices.IndexFunc(r.files, func(existing fileEditorSpec) bool { return existing.ID == spec.ID }); i >= 0 {
		r.files[i] = spec
		return
	}
	r.files = append(r.files, spec)
}

func (r *editorRegistry) fileSpec(id editorID) (fileEditorSpec, bool) {
	if r == nil {
		return fileEditorSpec{}, false
	}
	for _, spec := range r.files {
		if spec.ID == id {
			return spec, true
		}
	}
	return fileEditorSpec{}, false
}

func (r *editorRegistry) allFileEditors() []fileEditorSpec {
	if r == nil {
		return nil
	}
	return slices.Clone(r.files)
}

func (r *editorRegistry) labelFor(id editorID) string {
	if spec, ok := r.fileSpec(id); ok && spec.Label != nil {
		return spec.Label()
	}
	return string(id)
}

func (r *editorRegistry) isTextBacked(id editorID, path string) bool {
	spec, ok := r.fileSpec(id)
	return ok && spec.isTextBacked(path)
}

func (r *editorRegistry) matchesPath(id editorID, path string) bool {
	spec, ok := r.fileSpec(id)
	return ok && (spec.Matches == nil || spec.Matches(path))
}

func (r *editorRegistry) loadFile(ctx context.Context, a *app, id editorID, req fileLoadRequest) (*document, error) {
	if spec, ok := r.fileSpec(id); ok && spec.Load != nil {
		doc, err := spec.Load(ctx, a, req)
		if err != nil || doc == nil {
			return doc, err
		}
		if doc.editorKind == nil {
			doc.editorKind = ui.NewSignal(id)
		}
		return doc, nil
	}
	return loadTextDocument(ctx, a, req)
}

func (r *editorRegistry) shouldFallbackToText(id editorID, doc *document) bool {
	spec, ok := r.fileSpec(id)
	return ok && spec.ShouldFallback != nil && spec.ShouldFallback(doc)
}

func (r *editorRegistry) defaultPreviewKind(path string) editorID {
	if id := r.quickPreviewFor(path); id != "" {
		return id
	}
	return editorMarkdownPreview
}

// registerCustomFileEditor injects a custom editor pane and its file-matching
// and loading spec into the editor container without modifying core container code.
func (a *app) registerCustomFileEditor(pane editorPane, spec fileEditorSpec) {
	reg := a.editorRegistry()
	if pane != nil {
		reg.registerPane(pane)
	}
	if spec.ID != "" {
		reg.registerFileEditor(spec)
	}
}

// builtinDefault returns the built-in default editor for path ignoring user associations.
func (r *editorRegistry) builtinDefault(path string) editorID {
	for _, spec := range r.files {
		if spec.Priority == editorPriorityDefault && spec.Matches != nil && spec.Matches(path) {
			return spec.ID
		}
	}
	return editorText
}

// resolve returns the effective default editor for path given editorAssociations.
func (r *editorRegistry) resolve(path string, assoc map[string]string) editorID {
	if matched := editorID(settings.MatchEditorAssociation(path, assoc)); matched != "" {
		if spec, ok := r.fileSpec(matched); ok && spec.supportsPath(path) {
			return spec.ID
		}
	}
	return r.builtinDefault(path)
}

// availableFor returns all registered single-file editors that apply to path,
// ordered with the resolved default first, followed by built-in priority.
func (r *editorRegistry) availableFor(path string, assoc map[string]string) []fileEditorSpec {
	if r == nil {
		return nil
	}
	def := r.resolve(path, assoc)
	var out []fileEditorSpec
	for _, spec := range r.files {
		if (spec.Matches != nil && spec.Matches(path)) || (spec.ID == def && spec.supportsPath(path)) {
			out = append(out, spec)
		}
	}
	slices.SortStableFunc(out, func(x, y fileEditorSpec) int {
		if x.ID == def && y.ID != def {
			return -1
		}
		if y.ID == def && x.ID != def {
			return 1
		}
		if x.Priority != y.Priority {
			return int(x.Priority) - int(y.Priority)
		}
		return 0
	})
	return out
}

// quickPreviewFor returns the text-backed preview editor ID (e.g. Markdown or
// SVG Image Preview) that can toggle inline from the text editor toolbar.
func (r *editorRegistry) quickPreviewFor(path string) editorID {
	if r == nil {
		return ""
	}
	for _, spec := range r.files {
		if spec.ID == editorText {
			continue
		}
		if spec.Matches != nil && spec.Matches(path) && spec.isTextBacked(path) {
			return spec.ID
		}
	}
	return ""
}

// defaultAssociationPattern derives the default glob pattern shown in
// "Configure default editor for '<pattern>'…", matching VS Code conventions.
func defaultAssociationPattern(path string) string {
	base := filepath.Base(path)
	if base == "" || base == "." || base == string(filepath.Separator) {
		return "*"
	}
	ext := filepath.Ext(base)
	if ext != "" && ext != base {
		return "*" + strings.ToLower(ext)
	}
	return base
}

func (a *app) editorRegistry() *editorRegistry {
	if a != nil && a.editorReg != nil {
		return a.editorReg
	}
	return newEditorRegistry()
}

func (p *preferenceState) editorAssociationsLayer(scope int) map[string]string {
	if p == nil || scope < userScope || scope > workspaceScope {
		return map[string]string{}
	}
	if raw := p.layers[scope].Peek()[editorAssociations]; raw != "" {
		if m, err := settings.ParseEditorAssociations(raw); err == nil {
			return m
		}
	}
	return map[string]string{}
}

// editorAssociationsMap returns the merged associations up to scope, removing
// entries explicitly disabled with an empty value in a more specific layer.
func (p *preferenceState) editorAssociationsMap(scope int) map[string]string {
	m := map[string]string{}
	if p == nil {
		return m
	}
	for i := userScope; i <= scope; i++ {
		for k, v := range p.editorAssociationsLayer(i) {
			if v == "" {
				delete(m, k)
			} else {
				m[k] = v
			}
		}
	}
	return m
}

func (a *app) effectiveEditorAssociations() map[string]string {
	if a == nil || a.prefs == nil {
		return nil
	}
	return a.prefs.editorAssociationsMap(workspaceScope)
}

func (a *app) resolveEditorForPath(path string) editorID {
	return a.editorRegistry().resolve(path, a.effectiveEditorAssociations())
}

func (a *app) setEditorAssociation(scope int, previous, pattern string, id editorID) {
	if a == nil || a.prefs == nil {
		return
	}
	pattern = strings.TrimSpace(pattern)
	inherited := a.prefs.editorAssociationsMap(scope - 1)
	layer := maps.Clone(a.prefs.editorAssociationsLayer(scope))
	if previous != "" && previous != pattern {
		if inherited[previous] != "" {
			layer[previous] = ""
		} else {
			delete(layer, previous)
		}
	}
	if pattern != "" {
		val := strings.TrimSpace(string(id))
		if val == "" {
			if inherited[pattern] != "" {
				layer[pattern] = ""
			} else {
				delete(layer, pattern)
			}
		} else if inherited[pattern] == val {
			delete(layer, pattern)
		} else {
			layer[pattern] = val
		}
	}
	a.changePreference(scope, editorAssociations, settings.FormatEditorAssociations(layer))
	if pattern != "" {
		a.applyEditorAssociationToCleanTabs(pattern)
	}
	if previous != "" && previous != pattern {
		a.applyEditorAssociationToCleanTabs(previous)
	}
}

// applyEditorAssociationToCleanTabs updates single-view, unmodified open tabs
// matching pattern so changing or removing a default editor in Settings takes
// visible effect without disturbing unsaved edits or intentional split comparisons.
func (a *app) applyEditorAssociationToCleanTabs(pattern string) {
	if a == nil || pattern == "" {
		return
	}
	check := map[string]string{pattern: "match"}
	var targets []*document
	for d := range a.tabs.views {
		if !a.canReopenEditorWith(d) || d.forcedBinary {
			continue
		}
		if d.edit != nil && (d.modified() || d.saving.Peek()) {
			continue
		}
		if len(a.tabs.viewsOf(d)) > 1 {
			continue
		}
		if settings.MatchEditorAssociation(d.path, check) == "" {
			continue
		}
		targets = append(targets, d)
	}
	reg := a.editorRegistry()
	for _, d := range targets {
		want := a.resolveEditorForPath(d.path)
		if want == "" || d.peekKind() == want {
			continue
		}
		if d.edit != nil && !d.forcedBinary && reg.isTextBacked(want, d.path) && !reg.shouldFallbackToText(want, d) {
			if d.merge != nil && d.merge.Peek() != nil {
				d.merge.Set(nil)
			}
			d.setEditorKind(want)
		}
	}
}
