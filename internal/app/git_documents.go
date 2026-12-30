package app

import (
	"errors"
	"os"
	"path/filepath"
	"slices"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"

	"mte/internal/loc"
	"mte/internal/textfile"
	"mte/internal/workspace"
)

// A checkout or pull can change files that were absent from Git's change list.
// Recheck every saved tab in the selected worktree, including inactive ones.
func (a *app) refreshGitDocuments(root string, done func()) {
	if a.mdImages != nil {
		a.mdImages.clearLocal()
	}
	type request struct {
		doc       *document
		before    fileRevision
		preferred textfile.Encoding
		base      [32]byte
	}
	var pending []request
	for _, d := range a.tabs.Peek() {
		if !pathInside(d.path, root) {
			continue
		}
		if d.image != nil {
			if d.isGitPreview() {
				continue
			}
			pending = append(pending, request{doc: d})
			continue
		}
		if d.edit == nil || d.forcedBinary || d.saving.Peek() || d.modified() {
			continue
		}
		enc := d.encoding.Peek()
		if d.file.HasBOM() {
			enc = "" // Detect a changed or removed BOM on disk.
		}
		pending = append(pending, request{d, revision(d), enc, d.file.Fingerprint()})
	}
	if len(pending) == 0 || a.gitRoot() != root {
		done()
		return
	}
	c := ui.Current()
	go func() {
		for _, r := range pending {
			d := r.doc
			var text string
			var file *textfile.File
			var img *imagePreview
			var unchanged bool
			var err error
			if d.image != nil {
				img, err = readWorkspaceImage(root, d.path)
			} else if sameGitDigest(root, d.path, r.base) {
				unchanged = true
			} else {
				text, file, err = readGitDocument(root, d.path, r.preferred)
			}
			c.Post(func() {
				if a.gitRoot() != root {
					return
				}
				g, i := a.tabs.locate(d)
				views := []*document{d}
				if d.edit != nil {
					views = a.tabs.viewsOf(d)
					if len(views) == 0 || views[0].path != d.path || d.saving.Peek() || d.modified() ||
						composingText(views) || revision(d) != r.before {
						return
					}
				} else if g == nil {
					return
				}
				switch {
				case unchanged:
				case errors.Is(err, os.ErrNotExist):
					for _, view := range views {
						a.closeTab(view)
					}
				case err != nil:
					a.notifyError("Git", loc.GitRefreshFileFailed(d.title(), err.Error()), "")
				case img != nil:
					updated := *d
					updated.image = img
					tabs := slices.Clone(g.tabs.Peek())
					tabs[i] = &updated
					g.tabs.Set(tabs)
				case !d.file.SameContent(file):
					reloadFromDisk(views, text, file)
				}
			})
		}
		c.Post(done)
	}()
}

func sameGitDigest(root, path string, want [32]byte) bool {
	rel, err := filepath.Rel(root, path)
	if err != nil || workspace.CheckEntry(root, workspace.Entry{Path: rel}) != nil {
		return false
	}
	return textfile.SameDigest(path, want)
}

func readGitDocument(root, path string, preferred textfile.Encoding) (string, *textfile.File, error) {
	// A branch switch may have replaced a parent with a symlink.
	rel, err := filepath.Rel(root, path)
	if err != nil {
		return "", nil, err
	}
	if err := workspace.CheckEntry(root, workspace.Entry{Path: rel}); err != nil {
		return "", nil, err
	}
	return textfile.OpenPreferred(path, "", preferred)
}

func reloadFromDisk(views []*document, text string, file *textfile.File) {
	d := views[0]
	// Reset preserves selections and scrolling on unchanged lines.
	// The new File also carries the checksum for the next save.
	d.file = file
	d.encoding.Set(file.Encoding())
	d.edit.Buffer.Reset(text)
	if d.edit.Buffer.LineCount() > 1 {
		d.ending.Set("")
	}
	for _, view := range views {
		if view.edit.Indent == editor.IndentDetect {
			view.indent.Set(fileIndent(view.buffer))
		}
		view.refreshBuffer()
	}
}
