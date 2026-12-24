package app

import (
	"context"
	"fmt"
	"path/filepath"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"mte/internal/gitview"
	"mte/internal/loc"
	"mte/internal/pathutil"
)

type statusGitQuery struct {
	workspace string
	docPath   string
	docRepo   string
	scmRoot   string
	scmStatus *gitview.Status
	followSCM bool
	refresh   int
	tree      int
	focused   bool
}

type statusGitSnapshot struct {
	root   string
	status *gitview.Status
}

// Keep the status bar Git indicator aligned with VS Code:
// - Opening/switching/focusing an editor file follows that file's repository.
// - Explicitly selecting a repository in Source Control follows that selection
//   until the user opens or clicks back into an editor file.
// - Never clears the status bar mid-transition so switching repos never flickers.
func (a *app) watchStatusGit() {
	c := ui.Current()
	var lastDocPath, lastDocRepo string
	ui.Watch(func() statusGitQuery {
		var docPath, docRepo string
		if d := a.current(); d != nil {
			docRepo = d.repoRoot
			if !d.isUntitled() {
				docPath = d.path
			}
		}
		var tree int
		var focused bool
		if a.prefs.get(gitAutorefresh, workspaceScope) == "true" {
			tree = a.treeRefresh.Get()
			focused = c.WindowActive().Get()
		}
		return statusGitQuery{
			workspace: a.root.Get(),
			docPath:   docPath,
			docRepo:   docRepo,
			scmRoot:   a.activeGitRoot(),
			scmStatus: a.git.Get(),
			followSCM: a.scm.statusFollowSCM.Get(),
			refresh:   a.refresh.Get(),
			tree:      tree,
			focused:   focused,
		}
	}, func(q, _ statusGitQuery) {
		docChanged := q.docPath != lastDocPath || q.docRepo != lastDocRepo
		lastDocPath, lastDocRepo = q.docPath, q.docRepo
		if docChanged && (q.docPath != "" || q.docRepo != "") && q.followSCM {
			a.scm.statusFollowSCM.Set(false)
			q.followSCM = false
		}
		if q.followSCM || (q.docPath == "" && q.docRepo == "") {
			a.scm.statusRepo.Set("")
			a.scm.statusGit.Set(nil)
			return
		}
		ctx, cancel := context.WithCancel(context.Background())
		ctx = a.gitContext(ctx)
		ui.OnCleanup(cancel)
		repos := a.scm.repos.Peek()
		go func() {
			target := q.docRepo
			if target == "" {
				// Prefer the deepest discovered repository containing the open file.
				for _, r := range repos {
					if pathInside(q.docPath, r.Path) && len(r.Path) > len(target) {
						target = r.Path
					}
				}
			}
			if target == "" {
				if root, _, ok := gitview.BlameTarget(q.docPath); ok {
					target = root
				}
			}
			if target == "" || (q.scmRoot != "" && q.scmStatus != nil && pathutil.Same(target, q.scmRoot)) {
				c.Post(func() {
					if ctx.Err() != nil {
						return
					}
					a.scm.statusRepo.Set("")
					a.scm.statusGit.Set(nil)
				})
				return
			}
			status, err := gitview.Read(gitview.AtRoot(ctx), target)
			c.Post(func() {
				if ctx.Err() != nil || q.workspace != a.root.Peek() || a.scm.statusFollowSCM.Peek() {
					return
				}
				if err != nil {
					a.scm.statusRepo.Set("")
					a.scm.statusGit.Set(nil)
					return
				}
				st := status
				a.scm.statusRepo.Set(target)
				a.scm.statusGit.Set(&st)
				a.updateRepositoryRefFor(target, status)
			})
		}()
	})
}

// statusBarGit returns the repository root and Git status displayed in the
// status bar: Source Control's selection when explicitly chosen, otherwise the
// active editor file's repository (falling back to Source Control).
func (a *app) statusBarGit() (string, *gitview.Status) {
	if !a.scm.statusFollowSCM.Get() {
		if g := a.scm.statusGit.Get(); g != nil {
			return a.scm.statusRepo.Get(), g
		}
	}
	return a.activeGitRoot(), a.git.Get()
}

func (a *app) statusBarGitPeek() (string, *gitview.Status) {
	if !a.scm.statusFollowSCM.Peek() {
		if g := a.scm.statusGit.Peek(); g != nil {
			return a.scm.statusRepo.Peek(), g
		}
	}
	return a.gitRoot(), a.git.Peek()
}

func (a *app) pickStatusRepository(currentRoot string) {
	repos := a.scm.repos.Peek()
	if len(repos) <= 1 {
		if currentRoot != "" {
			a.selectRepositoryInteractive(currentRoot)
		}
		a.showPanel(source)
		return
	}
	items := make([]pickItem, 0, len(repos))
	for _, r := range repos {
		detail := r.Branch
		if r.Detached {
			detail = r.Tag
			if detail == "" {
				detail = shortCommitHash(r.Hash)
			}
		}
		items = append(items, pickItem{
			ID:       r.Path,
			Title:    filepath.Base(r.Path),
			Detail:   detail,
			Icon:     repoIcon,
			Keywords: r.Path,
		})
	}
	a.pick(loc.GitSelectRepository(), items, func(id string) {
		a.selectRepositoryInteractive(id)
		a.showPanel(source)
	})
}

func (a *app) statusGitView() {
	// Retain the last displayed Git status while switching repositories so the
	// status bar updates in place without unmounting or shifting sibling items.
	var last statusGitSnapshot
	var lastWorkspace string
	shown := ui.NewMemo(func() statusGitSnapshot {
		ws := a.root.Get()
		if ws != lastWorkspace {
			lastWorkspace = ws
			last = statusGitSnapshot{}
		}
		root, g := a.statusBarGit()
		if g != nil {
			last = statusGitSnapshot{root: root, status: g}
			return last
		}
		if ws == "" || a.gitError.Get() != nil {
			last = statusGitSnapshot{}
		}
		return last
	})
	ui.Show(func() bool { return shown.Get().status != nil }, func() {
		showRepoName := func() bool {
			if a.hasMultipleRepositories() {
				return true
			}
			cur := shown.Get()
			ws := a.root.Get()
			return cur.status != nil && cur.root != "" && ws != "" && !pathutil.Same(cur.root, ws)
		}
		dirty := func() bool {
			g := shown.Get().status
			return g != nil && len(g.Changes) > 0
		}
		spinning := func() bool {
			cur := shown.Get()
			return a.scm.busyFor(cur.root, a.activeGitRoot())
		}
		ui.Row().Style(fixedRow, s.Height(s.Fill)).Children(func() {
			ui.Show(showRepoName, func() {
				ui.ButtonBase().Style(a.themeStyle(tpStatusAction), s.NoShrink(false), s.MinWidth(0), s.MaxWidth(160)).
					Label(loc.GitSelectRepository()).
					Tooltip(func() string { return shown.Get().root }).
					OnClick(func() {
						cur := shown.Peek()
						a.pickStatusRepository(cur.root)
					}).Children(func() {
					icon(repoIcon, 13)
					ui.Text(func() string {
						if root := shown.Get().root; root != "" {
							return filepath.Base(root)
						}
						return ""
					}).Style(single)
				})
			})
			ui.ButtonBase().Style(a.themeStyle(tpStatusAction), s.NoShrink(false), s.MinWidth(0), s.MaxWidth(200)).
				Label(loc.SwitchGitBranch()).
				Tooltip(loc.SwitchBranch()).
				OnClick(func() {
					if a.scm.running.Peek() != "" {
						return
					}
					cur := shown.Peek()
					if cur.root == "" || cur.status == nil {
						return
					}
					a.chooseBranchAt(cur.root)
				}).Children(func() {
				ui.Show(dirty, func() {
					icon(gitDirtyIcon, 14)
				}, func() {
					icon(gitIcon, 14)
				})
				ui.Text(func() string {
					g := shown.Get().status
					return branchLabel(g) + gitDirtySuffix(g)
				}).Style(single)
			})
			ui.Show(func() bool {
				g := shown.Get().status
				return g != nil && g.Upstream != ""
			}, func() {
				ui.ButtonBase().Style(a.themeStyle(tpStatusAction), s.Padding(0, 6, 1, 6), s.Gap(4)).
					Label(loc.GitSyncChanges()).
					Tooltip(func() string {
						if g := shown.Get().status; g != nil && g.Upstream != "" {
							return loc.GitSyncTooltip(g.Upstream, g.Behind, g.Ahead)
						}
						return loc.GitSyncChanges()
					}).
					OnClick(func() {
						if a.scm.running.Peek() != "" {
							return
						}
						cur := shown.Peek()
						if cur.root == "" || cur.status == nil || cur.status.Upstream == "" {
							return
						}
						a.syncGitAt(cur.root, cur.status)
					}).Children(func() {
					spinningIconFn(syncGitIcon, 13, spinning, func() s.Color { return a.palette().statusBarFG })
					ui.Text(func() string {
						if g := shown.Get().status; g != nil {
							return fmt.Sprintf("%d↓ %d↑", g.Behind, g.Ahead)
						}
						return ""
					}).Style(single).Hidden(func() bool {
						g := shown.Get().status
						return g == nil || g.Ahead+g.Behind == 0
					})
				})
			}, func() {
				ui.Show(func() bool {
					g := shown.Get().status
					return g != nil && !g.Detached && !g.Unborn
				}, func() {
					ui.ButtonBase().Style(a.themeStyle(tpStatusAction), s.Padding(0, 6, 1, 6)).
						Label(loc.GitPublishBranch()).
						Tooltip(loc.GitPublishBranch()).
						OnClick(func() {
							if a.scm.running.Peek() != "" {
								return
							}
							cur := shown.Peek()
							if cur.root == "" || cur.status == nil || cur.status.Upstream != "" || cur.status.Detached || cur.status.Unborn {
								return
							}
							a.publishGitAt(cur.root, cur.status)
						}).Children(func() {
						ui.Show(spinning, func() {
							spinningIconFn(syncGitIcon, 13, func() bool { return true }, func() s.Color { return a.palette().statusBarFG })
						}, func() {
							icon(publishIcon, 13)
						})
					})
				})
			})
		})
	})
}
