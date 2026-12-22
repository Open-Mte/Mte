package app

import (
	"cmp"
	"path/filepath"
	"slices"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"mte/internal/gitview"
	"mte/internal/loc"
)

var (
	worktreeIcon = glyph(`<path d="M3 3h7v6H3zM14 15h7v6h-7zM6 9v7a2 2 0 0 0 2 2h6M14 5h4v6"/>`)
	subRepoIcon  = glyph(`<path d="M3 4h18v5H3zM5 9v11h14V9M10 13h4"/>`)
	repoTagIcon  = glyph(`<path d="M3 13 13 3h8v8L11 21z"/><circle cx="17" cy="7" r="1"/>`)
)

func (a *app) hasRepositoryTree() bool {
	repos := a.scm.repos.Get()
	return len(repos) > 1 || len(repos) == 1 && (repos[0].Path != a.root.Get() || repos[0].Worktree)
}

func (a *app) repositorySection() {
	ui.Show(a.hasRepositoryTree, func() {
		fold := a.scm.hideRepos
		ui.Row().Style(fixedRow, s.Height(27), s.BorderWidth(1, 0, 0, 0), s.BorderColor(line), s.Hover(s.Background(hover))).Children(func() {
			gitSectionTitle(fold, loc.GitRepositories(), loc.GitRepositories)
		})
		a.repositoryTree().Hidden(fold)
	})
}

func (a *app) repositoryTree() ui.Element {
	size := ui.Current().Size()
	workspace := a.root.Peek()
	groups := ui.NewMemoFunc(func() map[string][]gitview.Repository {
		children := make(map[string][]gitview.Repository)
		for _, repo := range a.scm.repos.Get() {
			children[repo.Parent] = append(children[repo.Parent], repo)
		}
		return children
	}, nil)
	expanded := ui.NewSet[string]()
	ui.WatchFunc(groups.Get, func(next, old map[string][]gitview.Repository) {
		for dir := range next {
			if dir != "" && old[dir] == nil {
				expanded.Add(dir)
			}
		}
	}, nil)
	// A keyboard cursor or a menu press does not change the active index.
	cursor := ui.NewSignal(a.gitRoot())
	ui.Watch(a.scm.repo.Get, func(dir, _ string) { cursor.Set(cmp.Or(dir, workspace)) })
	children := func(repo gitview.Repository) []gitview.Repository { return groups.Get()[repo.Path] }
	roots := func() []gitview.Repository { return groups.Get()[""] }
	tree := ui.Tree(roots, func(repo gitview.Repository) string { return repo.Path }, children,
		func(repo gitview.Repository, row ui.TreeRow) {
			a.repositoryRow(repo, row, workspace)
		}).Expanded(expanded).Select(cursor).RowHeight(26).Indent(12).Label(loc.GitSelectRepository())
	tree.SelectionColor(themed("#e4e8f2", "#37373d")).SelectionTextColor(ink).
		RowStyle(s.Of(s.Padding(0, 8, 0, 6), s.Gap(4), s.Radius(0), s.Hover(s.Background(hover))))
	tree.OnShortcut(0, ui.KeyEnter, func() { a.selectRepository(cursor.Peek()) })
	tree.Disabled(a.scm.busy)
	visible := ui.NewMemoFunc(func() []string {
		var paths []string
		var visit func([]gitview.Repository)
		visit = func(items []gitview.Repository) {
			for _, r := range items {
				paths = append(paths, r.Path)
				if expanded.Has(r.Path) {
					visit(children(r))
				}
			}
		}
		visit(roots())
		return paths
	}, slices.Equal)
	// Leave room for changes and history and reveal the active checkout
	// again if the window shrinks or a parent is expanded.
	height := ui.NewMemo(func() float32 {
		maxRows := max(2, min(7, int(size.Get().Height-368)/26))
		return float32(min(len(visible.Get()), maxRows) * 26)
	})
	tree.Style(s.Width(s.Fill), s.Padding(0), s.NoShrink(true), s.Height(height))
	ui.Watch(func() [2]int {
		return [2]int{slices.Index(visible.Get(), cmp.Or(a.scm.repo.Get(), workspace)), int(height.Get())}
	}, func(position, _ [2]int) {
		if position[0] >= 0 {
			tree.ScrollTo(position[0], 0)
		}
	})
	return tree.Element
}

func (a *app) repositoryRow(repo gitview.Repository, row ui.TreeRow, workspace string) {
	active := func() bool { return cmp.Or(a.scm.repo.Get(), workspace) == repo.Path }
	selectRepo := func() { a.selectRepository(repo.Path) }
	name := filepath.Base(repo.Path)
	mark, kind := repoIcon, loc.GitRepository()
	switch {
	case repo.Worktree:
		mark, kind = worktreeIcon, loc.GitLinkedWorktree()
	case repo.Submodule:
		mark, kind = subRepoIcon, loc.GitSubmodule()
	case repo.Parent != "" && pathInside(repo.Path, workspace):
		mark, kind = subRepoIcon, loc.GitNestedRepository()
	}
	ref, refIcon := repo.Branch, gitIcon
	if repo.Detached {
		ref = cmp.Or(repo.Tag, shortCommitHash(repo.Hash), loc.GitDetached())
		if repo.Tag != "" {
			refIcon = repoTagIcon
		}
	}
	tip := kind + " · " + ref + "\n" + repo.Path
	menu := func(m *ui.Menu) {
		var status *gitview.Status
		if repo.Path == a.gitRoot() {
			status = a.git.Peek()
		}
		a.gitMenuFor(m, repo.Path, status)
		m.Separator()
		if repo.Path != a.gitRoot() {
			m.Item(loc.GitSelectRepository()).OnClick(selectRepo)
		}
		m.Item(loc.CopyPath()).OnClick(func() { ui.Current().WriteClipboard(repo.Path) })
	}
	row.Element().Style(s.When(row.Selected, s.Hover())).Tooltip(tip).OnClick(selectRepo).ContextMenu(menu)
	ui.Box().Style(s.Width(16), s.Height(17), s.NoShrink(true)).Children(func() {
		icon(mark, 16)
		ui.Show(active, func() {
			ui.Box().Style(s.Position(s.Absolute), s.Bottom(0), s.Right(-1), s.Radius(5), s.Background(ink), s.TextColor(panelBG)).Children(func() {
				icon(commitIcon, 10)
			})
		})
	})
	ui.Text(name).Style(single, flex, s.FontSize(13))
	ui.Row().Style(fixedRow, s.Gap(2)).Children(func() {
		ui.ButtonBase().Label(func() string {
			if active() {
				return loc.GitSwitchBranch()
			}
			return loc.GitSelectRepository()
		}).Tooltip(ref).Style(action, s.Gap(3), s.PaddingX(2), s.Height(22)).OnClick(func() {
			if a.gitRoot() == repo.Path && a.git.Peek() != nil {
				a.chooseBranch()
			} else {
				selectRepo()
			}
		}).Children(func() {
			icon(refIcon, 14)
			ui.Text(ref).Style(single, s.FontSize(12), s.MaxWidth(func() float32 { return min(200, max(64, a.width.Get()-220)) }))
		})
		ui.Show(func() bool {
			if !active() {
				return false
			}
			g := a.git.Get()
			return g != nil && g.Upstream != ""
		}, func() {
			a.gitSyncButton(345, a.git.Get).Style(s.MinWidth(20), s.Height(22), s.PaddingX(2), s.Gap(3))
		}, func() {
			ui.ButtonBase().Label(func() string {
				if active() {
					return loc.GitRefreshRepository()
				}
				return loc.GitRefreshRepository() + " · " + name
			}).Tooltip(loc.GitRefreshRepository()).Disabled(a.scm.busy).
				Style(tool, s.Width(20), s.Height(22)).OnClick(func() {
				if a.gitRoot() == repo.Path {
					a.refreshGit()
				} else {
					selectRepo()
					a.scm.rescan()
				}
			}).Children(func() { icon(syncGitIcon, 15) })
		})
		ui.ButtonBase().Label(func() string {
			if active() {
				return loc.GitMoreActions()
			}
			return loc.GitMoreActions() + " · " + name
		}).Tooltip(loc.GitMore()).Style(tool, s.Width(20), s.Height(22)).Menu(menu).
			Children(func() { icon(moreGitIcon, 15) })
	})
}
