package app

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/egoist/mygo/ui/editor"

	"mte/internal/lsp"
	"mte/internal/osutil"
	"mte/internal/pathutil"
	"mte/internal/textfile"
)

type workspaceEditSummary struct {
	FilesChanged int
	EditsApplied int
	SkippedOps   int
}

// applyLSPWorkspaceEdit applies a multi-file LSP WorkspaceEdit across open
// editor buffers (preserving undo history and dirty state) and unopened files
// on disk (preserving original encoding and line endings). Must run on the UI
// thread.
func (a *app) applyLSPWorkspaceEdit(edit lsp.WorkspaceEdit, encoding lsp.PositionEncoding) (workspaceEditSummary, error) {
	fileEdits, skippedOps := lsp.FlattenWorkspaceEdit(edit)
	summary := workspaceEditSummary{SkippedOps: skippedOps}
	if len(fileEdits) == 0 {
		return summary, nil
	}

	// Build a lookup from canonical file path to open document.
	openByPath := make(map[string]*document)
	for _, d := range a.tabs.Peek() {
		if d.diff != nil || d.edit == nil || d.isUntitled() || d.path == "" {
			continue
		}
		key := pathutil.Spelling(d.path)
		if _, exists := openByPath[key]; !exists {
			openByPath[key] = d
		}
	}

	type preparedDiskWrite struct {
		path string
		file *textfile.File
		text string
		n    int
	}
	type preparedOpenEdit struct {
		doc   *document
		edits []lsp.TextEdit
	}

	var openOps []preparedOpenEdit
	var diskOps []preparedDiskWrite

	// Validate every target before mutating any buffer or file on disk so an
	// invalid range fails atomically without half-applied renames.
	for _, fe := range fileEdits {
		path, ok := lsp.URIPath(fe.URI)
		if !ok || path == "" {
			return summary, fmt.Errorf("unsupported URI in workspace edit: %s", fe.URI)
		}
		if d, isOpen := openByPath[pathutil.Spelling(path)]; isOpen {
			if d.edit.ReadOnly {
				return summary, fmt.Errorf("cannot edit read-only document: %s", filepath.Base(path))
			}
			// Dry-run validate on a temporary buffer copy.
			probe := editor.NewBuffer(d.edit.Buffer.String())
			if err := applyLSPTextEdits(probe, fe.Edits, encoding); err != nil {
				return summary, fmt.Errorf("%s: %w", filepath.Base(path), err)
			}
			openOps = append(openOps, preparedOpenEdit{doc: d, edits: fe.Edits})
			continue
		}

		// Unopened file: read, validate and compute updated text in memory.
		text, tf, err := textfile.OpenPreferred(path, "", "")
		if err != nil {
			return summary, fmt.Errorf("%s: %w", filepath.Base(path), err)
		}
		buf := editor.NewBuffer(text)
		if err := applyLSPTextEdits(buf, fe.Edits, encoding); err != nil {
			return summary, fmt.Errorf("%s: %w", filepath.Base(path), err)
		}
		diskOps = append(diskOps, preparedDiskWrite{
			path: path,
			file: tf,
			text: buf.String(),
			n:    len(fe.Edits),
		})
	}

	// Apply open buffer edits first (single undo step per open document).
	for _, op := range openOps {
		if err := applyLSPTextEdits(op.doc.edit.Buffer, op.edits, encoding); err != nil {
			return summary, err
		}
		for _, v := range a.tabs.viewsOf(op.doc) {
			v.refreshBuffer()
		}
		a.lsp.notifyBufferChanged(a, op.doc)
		summary.FilesChanged++
		summary.EditsApplied += len(op.edits)
	}

	// Write unopened files back to disk atomically, preserving encoding & EOL.
	for _, op := range diskOps {
		if err := writeTextFilePreservingMeta(op.path, op.text, op.file); err != nil {
			return summary, fmt.Errorf("%s: %w", filepath.Base(op.path), err)
		}
		summary.FilesChanged++
		summary.EditsApplied += op.n
	}

	return summary, nil
}

func writeTextFilePreservingMeta(path, text string, meta *textfile.File) error {
	if meta != nil {
		if err := meta.Save(strings.NewReader(text)); err == nil {
			return nil
		}
	}
	dir := filepath.Dir(path)
	tmp, err := os.CreateTemp(dir, ".mte-edit-*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName)
	if _, err := tmp.WriteString(text); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return osutil.ReplaceFile(tmpName, path)
}
