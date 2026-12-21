package app

import (
	"cmp"
	"context"
	"path/filepath"
	"slices"

	"github.com/egoist/mygo/ui"

	"mte/internal/gitview"
	"mte/internal/loc"
)

type repositoryControls struct {
	repo      *ui.Signal[string]
	repos     *ui.Signal[[]gitview.Repository]
	hideRepos *ui.Signal[bool]
	scan      *ui.Signal[int]
	drafts    map[string]string
}

func newRepositoryControls() repositoryControls {
	return repositoryControls{
		repo: ui.NewSignal(""), repos: ui.NewSignalFunc([]gitview.Repository(nil), slices.Equal),
		hideRepos: ui.NewSignal(false), scan: ui.NewSignal(0), drafts: make(map[string]string),
	}
}

func (s *repositoryControls) resetRepositories() {
	s.repo.Set("")
	s.repos.Set(nil)
	s.hideRepos.Set(false)
	clear(s.drafts)
}

// Repository selection is independent of the explorer, editor and workspace settings.
func (a *app) gitRoot() string { return cmp.Or(a.scm.repo.Peek(), a.root.Peek()) }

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

// Scan only while Source Control is mounted. Ordinary saves refresh status
// without a workspace walk. Saving .gitignore also refreshes discovery.
func (a *app) watchRepositories() *ui.Signal[bool] {
	root, c := a.root.Peek(), ui.Current()
	scanning := ui.NewSignal(true)
	ui.Watch(a.scm.scan.Get, func(_, _ int) {
		ctx, cancel := context.WithCancel(context.Background())
		ctx = a.gitContext(ctx)
		ui.OnCleanup(cancel)
		scanning.Set(true)
		go func() {
			repos, err := gitview.Discover(ctx, root)
			c.Post(func() {
				if ctx.Err() != nil || a.root.Peek() != root {
					return
				}
				scanning.Set(false)
				if err != nil {
					if a.git.Peek() != nil {
						c.Toast(loc.GitReadStatusFailed(err.Error()))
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
		if scanning.Get() || a.scm.busy() || a.scm.creating.Get() || a.scm.question.Get() != nil || a.scm.askpass.Get() != nil || a.confirm.Get() || a.picker.Get() != nil {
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
	return scanning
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
		if d.diff != nil && d.commit == nil {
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

func (a *app) updateRepositoryRef(status gitview.Status) {
	repos := a.scm.repos.Peek()
	for i, r := range repos {
		if r.Path != a.gitRoot() {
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
