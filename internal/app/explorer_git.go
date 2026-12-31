package app

import (
	"cmp"
	"context"
	"maps"
	"path/filepath"
	"slices"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"mte/internal/gitview"
	"mte/internal/loc"
	"mte/internal/pathutil"
	"mte/internal/workspace"
)

type gitMark struct {
	badge    string
	color    func(*themePalette) s.Color
	priority int // A folder uses the highest priority among its descendants.
	title    func() string
}

// Git reports '?' for untracked files and 'U' for unmerged files.
// Keep those distinct when using VS Code's U badge for untracked files.
var explorerMarks = map[string]*gitMark{
	"?": {"U", tpGreen, 1, loc.GitMarkUntracked},
	"A": {"A", tpGreen, 2, loc.GitMarkAdded},
	"C": {"C", tpLink, 3, loc.GitMarkCopied},
	"R": {"R", tpLink, 4, loc.GitMarkRenamed},
	"T": {"T", tpAmber, 5, loc.GitMarkTypeChanged},
	"M": {"M", tpAmber, 6, loc.GitMarkModified},
	"D": {"D", tpRed, 7, loc.GitMarkDeleted},
	"U": {"!", tpRed, 8, loc.GitMarkConflict},
}

type explorerGitStatus struct {
	staged, work *gitMark
	ignored      bool
}

// The file tree can span several checkouts independently of Source Control's
// selection. Only ask Git about newly listed directories between refreshes.
func explorerIgnored(ctx context.Context, root string, files, checked map[string][]workspace.Entry, matches map[string]bool) map[string]bool {
	var paths []string
	for dir, entries := range files {
		if _, ok := checked[dir]; ok {
			continue
		}
		for _, e := range entries {
			paths = append(paths, e.Path)
		}
	}
	// Ignore decorations are optional, including when Git is unavailable.
	next, _ := gitview.IgnoredPaths(ctx, root, paths)
	if checked == nil || len(matches) == 0 {
		return next
	}
	if len(next) == 0 {
		return matches
	}
	maps.Copy(next, matches)
	return next
}

// Show one badge even for a partially staged file. The tooltip retains both.
func (g explorerGitStatus) primary() *gitMark { return cmp.Or(g.work, g.staged) }

func (a *app) tabGitMark(d *document) *gitMark {
	if d == nil || d.panelView != "" || d.workspaceTrust || d.diff != nil || d.isGitPreview() || d.isUntitled() || d.path == "" {
		return nil
	}
	status := a.git.Get()
	root := a.activeGitRoot()
	if status == nil || root == "" || len(status.Changes) == 0 {
		return nil
	}
	rel, err := filepath.Rel(root, d.path)
	if err != nil || !filepath.IsLocal(rel) {
		return nil
	}
	rel = filepath.ToSlash(rel)
	folded := pathutil.Fold(rel)
	var g explorerGitStatus
	for _, ch := range status.Changes {
		if ch.Path == rel || (pathutil.Fold(ch.Path) == folded && pathutil.Same(filepath.Join(root, ch.Path), d.path)) {
			if mark := explorerMarks[ch.Status]; mark != nil {
				if ch.Staged {
					g.staged = mark
				} else {
					g.work = mark
				}
			}
		}
	}
	return g.primary()
}

func (g explorerGitStatus) tooltip(e workspace.Entry) string {
	if e.Dir && g.work != nil {
		return e.Path + "\n" + loc.GitFolderChanged()
	}
	tip := e.Path
	if g.staged != nil {
		tip += "\n" + loc.GitStagedChanges() + " · " + g.staged.title()
	}
	if g.work != nil {
		tip += "\n" + loc.GitWorkspaceChanges() + " · " + g.work.title()
	}
	return tip
}

// Index a snapshot once, including directories the user has never expanded.
// Using the entry type as well as the path handles a file replaced by a folder.
func explorerGitIndex(root, repo string, status *gitview.Status, exclusions *workspace.Exclusions) map[workspace.Entry]explorerGitStatus {
	if status == nil || len(status.Changes) == 0 {
		return nil
	}
	// Source Control can select a nested repository or a linked checkout
	// outside the workspace. Only paths inside this tree have decorations.
	prefix, err := filepath.Rel(root, cmp.Or(repo, root))
	if err != nil || !filepath.IsLocal(prefix) {
		return nil
	}
	marks := make(map[workspace.Entry]explorerGitStatus, len(status.Changes))
	add := func(name string, mark *gitMark, staged, parentsOnly bool) {
		path := filepath.Join(prefix, filepath.FromSlash(name))
		if exclusions.Hidden(path, false) {
			return
		}
		if !parentsOnly {
			key := workspace.Entry{Path: path}
			file := marks[key]
			if staged {
				file.staged = mark
			} else {
				file.work = mark
			}
			marks[key] = file
		}
		for dir := filepath.Dir(path); dir != "."; dir = filepath.Dir(dir) {
			key := workspace.Entry{Path: dir, Dir: true}
			if prev := marks[key].work; prev != nil && prev.priority >= mark.priority {
				break
			}
			marks[key] = explorerGitStatus{work: mark}
		}
	}
	for _, ch := range status.Changes {
		mark := explorerMarks[ch.Status]
		if mark == nil {
			continue
		}
		add(ch.Path, mark, ch.Staged, false)
		if ch.Status == "R" && ch.OldPath != "" {
			add(ch.OldPath, mark, ch.Staged, true)
		}
	}
	return marks
}

func (t *treeActions) gitName(e workspace.Entry, row ui.TreeRow, status func() explorerGitStatus) {
	ui.DynamicOn(status, func(g explorerGitStatus) {
		cut := func() bool {
			clip := t.app.files.clip.Get()
			if !clip.cut {
				return false
			}
			return slices.ContainsFunc(clip.entries, func(item workspace.Entry) bool {
				return pathInside(e.Path, item.Path)
			})
		}
		name := ui.Text(filepath.Base(e.Path)).Style(single, flex, s.FontSize(13), s.When(cut, s.Opacity(0.5)))
		active := func() bool { return row.Selected() && t.tree.FocusWithin() }
		mark := g.primary()
		if mark == nil {
			if g.ignored {
				name.Style(t.app.fg(tpDisabled), s.When(active, s.TextColor(s.Palette.AccentText)))
			}
			return
		}
		text := s.Of(t.app.fg(mark.color), s.When(active, s.TextColor(s.Palette.AccentText)))
		name.Style(text)
		if e.Dir {
			ui.Box().Label("Git · "+mark.badge).Style(s.Width(7), s.Height(7), s.NoShrink(true), s.Radius(4), s.MarginRight(5),
				t.app.bg(mark.color), s.Opacity(0.5), s.When(active, s.Background(s.Palette.AccentText), s.Opacity(0.85)))
		} else {
			ui.Text(mark.badge).Style(text, s.Width(17), s.NoShrink(true), s.TextAlign(s.Center), s.FontSize(12), s.FontWeight(s.Semibold))
		}
	})
}
