package app

import (
	"context"
	"errors"
	"path/filepath"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"

	"mte/internal/gitview"
	"mte/internal/loc"
	"mte/internal/pathutil"
	"mte/internal/textfile"
)

// Revert Selected Ranges is an editor edit, not git restore. A read-only
// comparison opens its working file, with the same undo and save semantics.
func (a *app) revertLines(source *document, before, after string, hunks []editor.DiffHunk) {
	if len(hunks) == 0 {
		ui.Current().Toast(loc.GitNoLineChange())
		return
	}
	if a.current() != source || a.loading.Peek() || a.files.busy || a.scm.running.Peek() != "" {
		return
	}
	root, workspace, path := a.gitRoot(), a.root.Peek(), source.path
	name := filepath.ToSlash(a.gitRelative(path))
	if !filepath.IsLocal(name) || source.diff != nil && (source.change.Staged || source.change.Status != "M") {
		return
	}
	find := func() *document {
		for _, d := range a.tabs.Peek() {
			if d.diff == nil && pathutil.Same(path, d.path) {
				return d
			}
		}
		return nil
	}
	live := find()
	if live != nil && (live.edit == nil || live.saving.Peek() || live.edit.ReadOnly || source.diff != nil && live.modified()) {
		ui.Current().Toast(loc.GitSaveFirst(live.title()))
		return
	}
	var prev fileRevision
	if live != nil {
		prev = revision(live)
	}
	fromDiff := source.diff != nil
	var edits []editor.Edit
	a.load(func(ctx context.Context) (*document, error) {
		ctx = a.gitContext(ctx)
		if root != workspace {
			ctx = gitview.AtRoot(ctx)
		}
		if err := checkGitTarget(ctx, workspace, root); err != nil {
			return nil, err
		}
		text, file, err := readGitDocument(root, path, "")
		if err != nil {
			return nil, err
		}
		if file.Encoding() != textfile.UTF8 && file.Encoding() != textfile.UTF8BOM {
			return nil, errors.New(loc.GitBinaryDiff())
		}
		edits, err = gitview.RevertEdits(before, after, hunks)
		if err != nil {
			return nil, err
		}
		if fromDiff {
			raw := text
			if file.HasBOM() {
				raw = "\uFEFF" + raw
			}
			if raw != after {
				return nil, errors.New(loc.GitFileStatusChanged())
			}
		}
		current, err := gitview.IndexText(ctx, root, name)
		if err != nil {
			return nil, err
		}
		if current != before {
			return nil, errors.New(loc.GitIndexChanged())
		}
		return a.textDocument(path, text, file), nil
	}, func(doc *document, err error) {
		if a.current() != source || a.gitRoot() != root || a.root.Peek() != workspace || a.files.busy || a.scm.running.Peek() != "" || !a.canRunMenu(false) {
			return
		}
		if err != nil {
			ui.Current().Toast(err.Error())
			return
		}
		if live != find() || live != nil && (prev != revision(live) || live.saving.Peek() || live.edit.ReadOnly ||
			live.encoding.Peek() != doc.file.Encoding() || !live.file.SameContent(doc.file) || composingText(a.tabs.viewsOf(live))) {
			ui.Current().Toast(loc.GitFileStatusChanged())
			return
		}
		line := hunks[0].NewStart
		if live == nil {
			a.initTextDocument(doc, nil)
			a.addTab(doc, line+1, 1, false, nil)
		} else {
			if source.diff != nil {
				a.openFile(path, line+1, 1)
			}
			doc = a.current()
			if doc == nil || doc.textModel != live.textModel {
				return
			}
		}
		doc.buffer.Edit(edits...)
		doc.refreshBuffer()
		doc.edit.GoTo(editor.Pos{Line: min(line, doc.buffer.LineCount()-1)})
	})
}
