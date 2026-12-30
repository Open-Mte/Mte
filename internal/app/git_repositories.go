package app

import (
	"cmp"
	"context"
	"maps"
	"os"
	"path/filepath"
	"slices"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"mte/internal/gitview"
	"mte/internal/loc"
	"mte/internal/pathutil"
)

type repoSort int

const (
	repoSortDiscovery repoSort = iota
	repoSortPath
	repoSortName
)

type repoRemoteInfo struct {
	upstream         string
	ahead, behind    int
	detached, unborn bool
}

type repositoryControls struct {
	repo             *ui.Signal[string]
	repos            *ui.Signal[[]gitview.Repository]
	repoRemotes      *ui.Signal[map[string]repoRemoteInfo]
	statusRepo       *ui.Signal[string]
	statusGit        *ui.Signal[*gitview.Status]
	statusFollowSCM  *ui.Signal[bool]
	scanning         *ui.Signal[bool]
	hideRepos        *ui.Signal[bool]
	hideReposSection *ui.Signal[bool]
	repoSort         *ui.Signal[repoSort]
	scan             *ui.Signal[int]
	drafts           map[string]string
}

func newRepositoryControls() repositoryControls {
	return repositoryControls{
		repo: ui.NewSignal(""), repos: ui.NewSignalFunc([]gitview.Repository(nil), slices.Equal),
		repoRemotes: ui.NewSignalFunc(map[string]repoRemoteInfo(nil), maps.Equal),
		statusRepo:  ui.NewSignal(""), statusGit: ui.NewSignal[*gitview.Status](nil),
		statusFollowSCM: ui.NewSignal(false),
		scanning:        ui.NewSignal(false),
		hideRepos:       ui.NewSignal(false), hideReposSection: ui.NewSignal(false), repoSort: ui.NewSignal(repoSortDiscovery), scan: ui.NewSignal(0), drafts: make(map[string]string),
	}
}

func (s *repositoryControls) resetRepositories() {
	s.repo.Set("")
	s.repos.Set(nil)
	s.repoRemotes.Set(nil)
	s.statusRepo.Set("")
	s.statusGit.Set(nil)
	s.statusFollowSCM.Set(false)
	s.scanning.Set(false)
	s.hideRepos.Set(false)
	s.hideReposSection.Set(false)
	clear(s.drafts)
}

// Repository selection is independent of the explorer, editor and workspace settings.
func (a *app) gitRoot() string { return cmp.Or(a.scm.repo.Peek(), a.root.Peek()) }

func (a *app) activeGitRoot() string { return cmp.Or(a.scm.repo.Get(), a.root.Get()) }

func (a *app) gitRelative(path string) string {
	if rel, err := filepath.Rel(a.gitRoot(), path); err == nil && filepath.IsLocal(rel) {
		return rel
	}
	return path
}

func (s *repositoryControls) rescan() { s.scan.Update(func(n int) int { return n + 1 }) }

func (a *app) refreshGit() {
	a.scm.rescan()
	a.readGit()
}

func (a *app) refreshGitInteractive() {
	a.scm.refreshing.Set(true)
	a.refreshGit()
}

// Scan repositories at the workbench level so multi-repo workspaces discover
// nested checkouts, populate status bar / activity bar badges, and run autofetch
// immediately without requiring the user to open Source Control first.
func (a *app) watchRepositories() {
	c := ui.Current()
	scanning := a.scm.scanning
	type scanKey struct {
		root string
		scan int
	}
	ui.Watch(func() scanKey {
		return scanKey{root: a.root.Get(), scan: a.scm.scan.Get()}
	}, func(k, _ scanKey) {
		if k.root == "" {
			scanning.Set(false)
			return
		}
		ctx, cancel := context.WithCancel(context.Background())
		ctx = a.gitContext(ctx)
		ui.OnCleanup(cancel)
		scanning.Set(true)
		go func() {
			repos, err := gitview.Discover(ctx, k.root)
			c.Post(func() {
				if ctx.Err() != nil || a.root.Peek() != k.root {
					return
				}
				scanning.Set(false)
				if err != nil {
					if a.git.Peek() != nil {
						a.notifyError("Git", loc.GitReadStatusFailed(err.Error()), "")
					}
					return
				}
				a.scm.repos.Set(repos)
				if status := a.git.Peek(); status != nil {
					a.updateRepositoryRef(*status)
				}
			})
		}()
	})
	// If the previous checkout vanished, wait for any active Git operation
	// or confirmation to finish before switching the pane to a different one.
	ui.Watch(func() string {
		root := a.root.Get()
		if root == "" || scanning.Get() || a.scm.busy() || a.scm.creating.Get() || a.scm.question.Get() != nil || a.scm.askpass.Get() != nil || a.confirm.Get() || a.picker.Get() != nil {
			return ""
		}
		current, repos := cmp.Or(a.scm.repo.Get(), root), a.scm.repos.Get()
		if slices.ContainsFunc(repos, func(r gitview.Repository) bool { return r.Path == current }) {
			return ""
		}
		if len(repos) > 0 {
			return repos[0].Path
		}
		return root
	}, func(target, _ string) {
		if target != "" {
			a.selectRepository(target)
		}
	})
	// Watch worktree registries and linked worktree .git files so adding,
	// removing or pruning a worktree updates the repository list automatically.
	watchers := make(map[string]context.CancelFunc)
	ui.OnCleanup(func() {
		if a.scm.cancelRead != nil {
			a.scm.cancelRead()
			a.scm.cancelRead = nil
		}
		a.scm.readGen++
		for path, stop := range watchers {
			stop()
			delete(watchers, path)
		}
	})
	ui.WatchFunc(func() []string {
		if a.root.Get() == "" {
			return nil
		}
		return repositoryWatchTargets(a.scm.repos.Get())
	}, func(targets, _ []string) {
		root := a.root.Peek()
		keep := make(map[string]bool, len(targets))
		for _, target := range targets {
			keep[target] = true
		}
		for path, stop := range watchers {
			if !keep[path] {
				stop()
				delete(watchers, path)
			}
		}
		opts := mygo.FileWatchOptions{
			Debounce: workspaceWatchDebounce,
			MaxDelay: workspaceWatchMaxDelay,
		}
		for _, target := range targets {
			if _, ok := watchers[target]; ok {
				continue
			}
			ctx, cancel := context.WithCancel(context.Background())
			watchers[target] = cancel
			go func(path string) {
				trigger := func() {
					c.Post(func() {
						if ctx.Err() == nil && a.root.Peek() == root {
							a.scm.rescan()
						}
					})
				}
				w, err := mygo.WatchFiles(ctx, path, opts)
				if err != nil {
					if ctx.Err() == nil && os.IsNotExist(err) {
						trigger()
					}
					return
				}
				defer w.Close()
				for {
					events, err := w.Next(ctx)
					if err != nil {
						if ctx.Err() == nil {
							trigger()
						}
						return
					}
					if len(events) > 0 {
						trigger()
					}
				}
			}(target)
		}
	}, slices.Equal)
}

func repositoryWatchTargets(repos []gitview.Repository) []string {
	var targets []string
	seen := make(map[string]bool)
	add := func(path string) {
		if path != "" && !seen[path] {
			seen[path] = true
			targets = append(targets, path)
		}
	}
	for _, r := range repos {
		worktrees := filepath.Join(r.Path, ".git", "worktrees")
		if info, err := os.Stat(worktrees); err == nil && info.IsDir() {
			add(worktrees)
		}
		if r.Worktree {
			gitFile := filepath.Join(r.Path, ".git")
			if _, err := os.Lstat(gitFile); err == nil {
				add(gitFile)
			}
		}
	}
	slices.Sort(targets)
	return targets
}

func (a *app) staleRepositories() bool {
	workspace := a.root.Peek()
	for _, r := range a.scm.repos.Peek() {
		if r.Path == workspace {
			if !gitview.MaybeRepository(r.Path) {
				return true
			}
			continue
		}
		if _, err := os.Lstat(filepath.Join(r.Path, ".git")); err != nil {
			return true
		}
	}
	return false
}

func (a *app) selectRepositoryInteractive(root string) {
	a.scm.statusFollowSCM.Set(true)
	a.selectRepository(root)
}

func (a *app) selectRepository(root string) {
	prev := a.gitRoot()
	if root == prev || a.scm.running.Peek() != "" || a.scm.dialogOpen() || a.confirm.Peek() || a.picker.Peek() != nil {
		return
	}
	if root != a.root.Peek() && !slices.ContainsFunc(a.scm.repos.Peek(), func(r gitview.Repository) bool { return r.Path == root }) {
		return
	}
	// A live diff's stage and discard actions belong to its original index.
	// Text tabs and immutable historical comparisons remain open.
	for _, d := range a.tabs.Peek() {
		if (d.diff != nil || d.isGitPreview()) && d.commit == nil {
			a.closeTab(d)
		}
	}
	a.scm.drafts[prev] = a.scm.draft.Peek()
	a.scm.draft.Set(a.scm.drafts[root])
	a.gitHint = slices.ContainsFunc(a.scm.repos.Peek(), func(r gitview.Repository) bool { return r.Path == root })
	a.scm.repo.Set(root)
	a.git.Set(nil)
	a.readGit()
}

func (a *app) hasRepositoryTarget(root string) bool {
	if root == "" {
		return false
	}
	if root == a.gitRoot() || (a.scm.statusRepo.Peek() != "" && pathutil.Same(root, a.scm.statusRepo.Peek())) {
		return true
	}
	return slices.ContainsFunc(a.scm.repos.Peek(), func(r gitview.Repository) bool { return r.Path == root })
}

func (a *app) updateRepositoryRef(status gitview.Status) {
	a.updateRepositoryRefFor(a.gitRoot(), status)
}

func (a *app) updateRepositoryRefFor(root string, status gitview.Status) {
	info := repoRemoteInfo{
		upstream: status.Upstream,
		ahead:    status.Ahead,
		behind:   status.Behind,
		detached: status.Detached,
		unborn:   status.Unborn,
	}
	if prev := a.scm.repoRemotes.Peek(); prev[root] != info {
		next := maps.Clone(prev)
		if next == nil {
			next = make(map[string]repoRemoteInfo)
		}
		next[root] = info
		a.scm.repoRemotes.Set(next)
	}
	repos := a.scm.repos.Peek()
	for i, r := range repos {
		if r.Path != root {
			continue
		}
		r.Branch, r.Detached = status.Branch, status.Detached
		r.Tag = status.Tag
		if status.Detached {
			r.Hash = status.Hash
		}
		if r != repos[i] {
			next := slices.Clone(repos)
			next[i] = r
			a.scm.repos.Set(next)
		}
		return
	}
}
