package app

import (
	"cmp"
	"maps"
	"path/filepath"
	"slices"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"mte/internal/gitview"
	"mte/internal/loc"
)

func (a *app) hasMultipleRepositories() bool {
	return len(a.scm.repos.Get()) > 1
}

func (a *app) hasRepositorySection() bool {
	return !a.scm.hideReposSection.Get() && (len(a.scm.repos.Get()) > 0 || a.git.Get() != nil)
}

func (a *app) scmViewsMenu(m *ui.Menu) {
	a.stylePopupMenu(m)
	m.Item(loc.GitRepositories()).Checked(!a.scm.hideReposSection.Peek()).OnClick(func() {
		a.scm.hideReposSection.Set(!a.scm.hideReposSection.Peek())
	})
	m.Item(loc.GitChanges()).Checked(!a.scm.hideChanges.Peek()).OnClick(func() {
		a.scm.hideChanges.Set(!a.scm.hideChanges.Peek())
	})
	m.Item(loc.GitTimeline()).Checked(!a.scm.hideTimeline.Peek()).OnClick(func() {
		a.scm.hideTimeline.Set(!a.scm.hideTimeline.Peek())
	})
}

func (a *app) repositoriesMoreMenu(m *ui.Menu) {
	a.stylePopupMenu(m)
	order := a.scm.repoSort.Peek()
	m.Item(loc.GitSortByDiscoveryTime()).Checked(order == repoSortDiscovery).OnClick(func() {
		a.scm.repoSort.Set(repoSortDiscovery)
	})
	m.Item(loc.GitSortByPath()).Checked(order == repoSortPath).OnClick(func() {
		a.scm.repoSort.Set(repoSortPath)
	})
	m.Item(loc.GitSortByName()).Checked(order == repoSortName).OnClick(func() {
		a.scm.repoSort.Set(repoSortName)
	})
}

func compareRepositories(a, b gitview.Repository, order repoSort) int {
	switch order {
	case repoSortName:
		if d := strings.Compare(strings.ToLower(filepath.Base(a.Path)), strings.ToLower(filepath.Base(b.Path))); d != 0 {
			return d
		}
		return strings.Compare(a.Path, b.Path)
	case repoSortPath:
		if d := strings.Compare(strings.ToLower(a.Path), strings.ToLower(b.Path)); d != 0 {
			return d
		}
		return strings.Compare(a.Path, b.Path)
	default:
		return 0
	}
}

func (a *app) repositorySection() {
	a.repositorySectionIn(nil)
}

func (a *app) repositorySectionIn(els map[workbenchViewID]ui.Element) {
	ui.Show(a.hasRepositorySection, func() {
		fold := a.scm.hideRepos
		hdr := ui.Row().Style(fixedRow, s.Height(26), s.PaddingRight(8), s.Gap(1), a.themeStyle(tpHoverBG)).
			ContextMenu(func(m *ui.Menu) {
				a.stylePopupMenu(m)
				a.viewMoveMenu(m, viewGitRepos)
			})
		a.attachViewDrag(hdr, viewGitRepos)
		if els != nil {
			els[viewGitRepos] = hdr
			ui.OnCleanup(func() { delete(els, viewGitRepos) })
		}
		hdr.Children(func() {
			a.draggableGitSectionTitle(fold, viewGitRepos, loc.GitRepositories(), loc.GitRepositories)
			ui.ButtonBase().Label(loc.GitMoreRepositoriesActions()).Tooltip(loc.GitMore()).
				Style(tool, s.Width(23), s.Height(23)).Menu(a.repositoriesMoreMenu).
				Children(func() { icon(moreGitIcon, 15) })
		})
		a.repositoryTreeIn(true).Hidden(fold)
	})
}

func (a *app) repositoryTree() ui.Element {
	return a.repositoryTreeIn(true)
}

func (a *app) repositoryTreeIn(capped bool) ui.Element {
	size := ui.Current().Size()
	workspace := a.root.Peek()
	displayed := ui.NewMemoFunc(func() []gitview.Repository {
		if repos := a.scm.repos.Get(); len(repos) > 0 {
			return repos
		}
		if g := a.git.Get(); g != nil {
			return []gitview.Repository{{
				Path:     a.activeGitRoot(),
				Branch:   g.Branch,
				Tag:      g.Tag,
				Hash:     g.Hash,
				Detached: g.Detached,
			}}
		}
		return nil
	}, slices.Equal)
	byPath := ui.NewMemoFunc(func() map[string]gitview.Repository {
		repos := displayed.Get()
		out := make(map[string]gitview.Repository, len(repos))
		for _, repo := range repos {
			out[repo.Path] = repo
		}
		return out
	}, maps.Equal)
	groups := ui.NewMemoFunc(func() map[string][]string {
		order := a.scm.repoSort.Get()
		children := make(map[string][]gitview.Repository)
		for _, repo := range displayed.Get() {
			children[repo.Parent] = append(children[repo.Parent], repo)
		}
		out := make(map[string][]string, len(children))
		for parent, list := range children {
			if order != repoSortDiscovery {
				slices.SortStableFunc(list, func(x, y gitview.Repository) int {
					return compareRepositories(x, y, order)
				})
			}
			paths := make([]string, len(list))
			for i, repo := range list {
				paths[i] = repo.Path
			}
			out[parent] = paths
		}
		return out
	}, func(a, b map[string][]string) bool {
		return maps.EqualFunc(a, b, slices.Equal)
	})
	expanded := ui.NewSet[string]()
	ui.WatchFunc(groups.Get, func(next, old map[string][]string) {
		for dir := range next {
			if dir != "" && old[dir] == nil {
				expanded.Add(dir)
			}
		}
	}, nil)
	// A keyboard cursor or a menu press does not change the active index.
	cursor := ui.NewSignal(a.gitRoot())
	ui.Watch(a.scm.repo.Get, func(dir, _ string) { cursor.Set(cmp.Or(dir, workspace)) })
	children := func(path string) []string { return groups.Get()[path] }
	roots := func() []string { return groups.Get()[""] }
	tree := ui.Tree(roots, func(path string) string { return path }, children,
		func(path string, row ui.TreeRow) {
			a.repositoryRow(path, byPath, row, workspace)
		}).Expanded(expanded).Select(cursor).RowHeight(24).Indent(12).
		RowStyle(s.Of(s.Padding(0, 8, 0, 6), s.Gap(4), s.Radius(0))).
		Label(loc.GitSelectRepository())
	tree.SelectionColor(s.Transparent).SelectionTextColor(ink)
	tree.OnShortcut(0, ui.KeyEnter, func() { a.selectRepositoryInteractive(cursor.Peek()) })
	visible := ui.NewMemoFunc(func() []string {
		var paths []string
		var visit func([]string)
		visit = func(items []string) {
			for _, p := range items {
				paths = append(paths, p)
				if expanded.Has(p) {
					visit(children(p))
				}
			}
		}
		visit(roots())
		return paths
	}, slices.Equal)
	// Leave room for changes and history and reveal the active checkout
	// again if the window shrinks or a parent is expanded.
	height := ui.NewMemo(func() float32 {
		maxRows := max(1, min(7, int(size.Get().Height-368)/24))
		return float32(min(len(visible.Get()), maxRows) * 24)
	})
	if capped {
		tree.Style(s.Width(s.Fill), s.Padding(0), s.NoShrink(true), s.Height(height))
	} else {
		tree.Style(fill, s.Padding(0))
	}
	ui.Watch(func() [2]int {
		return [2]int{slices.Index(visible.Get(), cmp.Or(a.scm.repo.Get(), workspace)), int(height.Get())}
	}, func(position, _ [2]int) {
		if position[0] >= 0 {
			tree.ScrollTo(position[0], 0)
		}
	})
	return tree.Element
}

func repositoryRowVisual(repo gitview.Repository, workspace string) (mark uiIcon, kind string) {
	mark, kind = repoIcon, loc.GitRepository()
	switch {
	case repo.Worktree:
		mark, kind = worktreeIcon, loc.GitLinkedWorktree()
	case repo.Submodule:
		mark, kind = subRepoIcon, loc.GitSubmodule()
	case repo.Parent != "" && pathInside(repo.Path, workspace):
		mark, kind = subRepoIcon, loc.GitNestedRepository()
	}
	return mark, kind
}

func (a *app) repositoryRow(repoPath string, byPath *ui.Memo[map[string]gitview.Repository], row ui.TreeRow, workspace string) {
	repoMeta := ui.NewMemo(func() gitview.Repository {
		if r, ok := byPath.Get()[repoPath]; ok {
			return r
		}
		return gitview.Repository{Path: repoPath}
	})
	active := func() bool { return cmp.Or(a.scm.repo.Get(), workspace) == repoPath }
	selectRepo := func() { a.selectRepositoryInteractive(repoPath) }
	name := filepath.Base(repoPath)
	dirty := func() bool {
		if !active() {
			return false
		}
		g := a.git.Get()
		return g != nil && len(g.Changes) > 0
	}
	refName := func() string {
		if active() {
			if g := a.git.Get(); g != nil {
				return branchLabel(g)
			}
		}
		repo := repoMeta.Get()
		if repo.Detached {
			return cmp.Or(repo.Tag, shortCommitHash(repo.Hash), loc.GitDetached())
		}
		return repo.Branch
	}
	refIcon := func() uiIcon {
		if active() {
			if g := a.git.Get(); g != nil {
				if g.Detached && g.Tag != "" {
					return repoTagIcon
				}
				return gitIcon
			}
		}
		repo := repoMeta.Get()
		if repo.Detached && repo.Tag != "" {
			return repoTagIcon
		}
		return gitIcon
	}
	refDisplay := func() string {
		label := refName()
		if active() {
			return label + gitDirtySuffix(a.git.Get())
		}
		return label
	}
	tip := func() string {
		_, kind := repositoryRowVisual(repoMeta.Get(), workspace)
		return kind + " · " + refName() + "\n" + repoPath
	}
	menu := func(m *ui.Menu) {
		var status *gitview.Status
		if repoPath == a.gitRoot() {
			status = a.git.Peek()
		}
		a.gitMenuFor(m, repoPath, status)
		m.Separator()
		if repoPath != a.gitRoot() {
			m.Item(loc.GitSelectRepository()).OnClick(selectRepo)
		}
		m.Item(loc.CopyPath()).OnClick(func() { ui.Current().WriteClipboard(repoPath) })
	}
	row.Element().Style(a.treeRowStyle(row.Selected)).Tooltip(tip).OnClick(selectRepo).ContextMenu(menu)
	ui.Icon(func() *ui.SVG {
		mark, _ := repositoryRowVisual(repoMeta.Get(), workspace)
		return mark.svg()
	}).Style(s.Width(15), s.Height(15), s.NoShrink(true))
	ui.Text(name).Style(single, flex, s.FontSize(13))
	ui.Row().Style(fixedRow, s.Gap(2)).Children(func() {
		ui.ButtonBase().Label(func() string {
			if active() {
				return loc.GitSwitchBranch()
			}
			return loc.GitSelectRepository()
		}).Tooltip(refName).Style(action, s.Gap(3), s.PaddingX(3), s.Height(22), s.TextColor(muted)).OnClick(func() {
			if a.gitRoot() == repoPath && a.git.Peek() != nil {
				a.chooseBranch()
			} else {
				selectRepo()
			}
		}).Children(func() {
			ui.Icon(func() *ui.SVG {
				id := refIcon()
				if dirty() && id == gitIcon {
					id = gitDirtyIcon
				}
				return id.svg()
			}).Style(s.Width(14), s.Height(14), s.NoShrink(true))
			ui.Text(refDisplay).Style(single, s.FontSize(12), s.MaxWidth(func() float32 { return min(200, max(64, a.width.Get()-220)) }))
		})
		spinning := func() bool { return a.scm.busyFor(repoPath, a.activeGitRoot()) }
		repoStatus := func() *gitview.Status {
			if active() {
				if g := a.git.Get(); g != nil {
					return g
				}
			}
			if info, ok := a.scm.repoRemotes.Get()[repoPath]; ok {
				return &gitview.Status{
					Upstream: info.upstream,
					Ahead:    info.ahead,
					Behind:   info.behind,
					Detached: info.detached,
					Unborn:   info.unborn,
				}
			}
			return nil
		}
		ui.Show(func() bool {
			g := repoStatus()
			return g != nil && g.Upstream == "" && !g.Detached && !g.Unborn
		}, func() {
			ui.ButtonBase().Label(func() string {
				if active() {
					return loc.GitPublishBranch()
				}
				return loc.GitPublishBranch() + " · " + name
			}).Tooltip(loc.GitPublishBranch()).
				Style(tool, s.Width(22), s.Height(22)).OnClick(func() {
				if a.scm.running.Peek() != "" {
					return
				}
				var cached *gitview.Status
				if a.gitRoot() == repoPath {
					cached = a.git.Peek()
				}
				a.publishGitAt(repoPath, cached)
			}).Children(func() { icon(publishIcon, 15) })
		})
		ui.Show(func() bool {
			g := repoStatus()
			return g != nil && g.Upstream != ""
		}, func() {
			a.gitSyncButton(180, repoStatus, spinning, func() {
				if a.gitRoot() == repoPath {
					a.syncGit()
				} else {
					a.syncGitAt(repoPath, nil)
				}
			}).Style(s.MinWidth(22), s.Height(22), s.PaddingX(2), s.Gap(3))
		}, func() {
			ui.ButtonBase().Label(func() string {
				if active() {
					return loc.GitRefreshRepository()
				}
				return loc.GitRefreshRepository() + " · " + name
			}).Tooltip(loc.GitRefreshRepository()).
				Style(tool, s.Width(22), s.Height(22)).OnClick(func() {
				if a.scm.running.Peek() != "" {
					return
				}
				if a.gitRoot() == repoPath {
					a.refreshGitInteractive()
				} else {
					selectRepo()
					a.scm.rescan()
				}
			}).Children(func() { spinningIcon(syncGitIcon, 15, spinning, ink) })
		})
		ui.ButtonBase().Label(func() string {
			if active() {
				return loc.GitMoreActions()
			}
			return loc.GitMoreActions() + " · " + name
		}).Tooltip(loc.GitMore()).Style(tool, s.Width(23), s.Height(22)).Menu(menu).
			Children(func() { icon(moreGitIcon, 15) })
	})
}
