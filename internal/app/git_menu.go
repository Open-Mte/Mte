package app

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"mte/internal/gitview"
	"mte/internal/loc"
	"mte/internal/workspace"
)

type gitPrompt struct {
	title, label, placeholder, initial string
	allowEmpty                         bool
	submit                             func(string)
}

func (a *app) promptGit(p gitPrompt) {
	if !a.scm.dialogOpen() && a.scm.running.Peek() == "" {
		a.scm.prompt.Set(&p)
	}
}

func (a *app) gitPromptDialog() {
	ui.DynamicOn(a.scm.prompt.Get, func(p *gitPrompt) {
		if p == nil {
			return
		}
		open := ui.NewSignal(true)
		quickPickPanel(open, p.title, func() {
			ui.Box().Style(s.Width(s.Fill), s.Padding(6)).Children(func() {
				value := ui.NewSignal(p.initial)
				ui.TextInputBase(value).Placeholder(p.placeholder).OnSubmit(func() {
					text := strings.TrimSpace(value.Peek())
					if text == "" && !p.allowEmpty {
						return
					}
					open.Set(false)
					if a.scm.prompt.Peek() == p {
						a.scm.prompt.Set(nil)
					}
					p.submit(text)
				}).Label(p.label).Style(a.themeStyle(tpPickInput)).FocusRing(false).Focus()
			})
		})
		ui.Watch(open.Get, func(shown, _ bool) {
			if !shown && a.scm.prompt.Peek() == p {
				a.scm.prompt.Set(nil)
			}
		})
	})
}

func (a *app) commitSplitMenu(m *ui.Menu) {
	a.stylePopupMenu(m)
	root, g := a.gitRoot(), a.git.Peek()
	if root == "" {
		return
	}
	busy := a.scm.running.Peek() != ""
	action := func(run func()) func() { return a.targetGitAction(root, run) }
	hasUpstream := g == nil || g.Upstream != ""
	canPush := g == nil || g.Upstream != "" || (!g.Detached && !g.Unborn)

	m.Item(loc.GitCommit()).Disabled(busy).OnClick(action(func() { a.commitMenuAt(root, false, false) }))
	m.Item(loc.GitCommitAndPush()).Disabled(busy || !canPush).OnClick(action(func() {
		a.commitMenuWithAfterAt(root, false, false, func() { a.pushGitAt(root, nil) })
	}))
	m.Item(loc.GitCommitAndSync()).Disabled(busy || !hasUpstream).OnClick(action(func() {
		a.commitMenuWithAfterAt(root, false, false, func() { a.syncGitAt(root, nil) })
	}))
	m.Separator()
	m.Item(loc.GitCommitAll()).Disabled(busy).OnClick(action(func() { a.commitMenuAt(root, true, false) }))
	m.Item(loc.GitCommitStaged()).Disabled(busy).OnClick(action(func() { a.commitMenuAt(root, false, true) }))
	m.Separator()
	m.Item(loc.GitCommitAmend()).Disabled(busy).OnClick(action(func() { a.commitAmendAt(root) }))
	m.Item(loc.GitUndoLastCommit()).Disabled(busy).OnClick(action(func() { a.undoLastCommitAt(root) }))
}

func (a *app) changesMoreMenu(m *ui.Menu) {
	a.stylePopupMenu(m)
	m.Submenu(loc.GitViewAndSort(), func(sub *ui.Menu) {
		a.stylePopupMenu(sub)
		tree := a.scm.treeView.Peek()
		sub.Item(loc.GitViewAsTree()).Checked(tree).OnClick(func() { a.setChangesTreeView(true) })
		sub.Item(loc.GitViewAsList()).Checked(!tree).OnClick(func() { a.setChangesTreeView(false) })
		sub.Separator()
		order := a.scm.changeSort.Peek()
		sub.Item(loc.GitSortByName()).Checked(order == changeSortName).OnClick(func() { a.setChangesSort(changeSortName) })
		sub.Item(loc.GitSortByPath()).Checked(order == changeSortPath).OnClick(func() { a.setChangesSort(changeSortPath) })
		sub.Item(loc.GitSortByStatus()).Checked(order == changeSortStatus).OnClick(func() { a.setChangesSort(changeSortStatus) })
	})
	m.Separator()
	a.gitMenuFor(m, a.gitRoot(), a.git.Peek())
}

func (a *app) gitMenuFor(m *ui.Menu, root string, g *gitview.Status) {
	a.stylePopupMenu(m)
	if root == "" {
		return
	}
	busy := a.scm.running.Peek() != ""
	action := func(run func()) func() { return a.targetGitAction(root, run) }
	hasUpstream := g == nil || g.Upstream != ""
	canPublish := g == nil || (g.Upstream == "" && !g.Detached && !g.Unborn)
	rebasing := g != nil && g.Rebasing

	m.Item(loc.GitPull()).Disabled(busy || !hasUpstream).OnClick(action(func() { a.pullGitAt(root, g) }))
	m.Item(loc.GitPush()).Disabled(busy || (g != nil && g.Upstream == "" && (g.Detached || g.Unborn))).OnClick(action(func() { a.pushGitAt(root, g) }))
	m.Item(loc.GitClone()).Disabled(busy).OnClick(a.cloneRepository)
	m.Item(loc.GitCheckoutTo()).Disabled(busy).OnClick(action(func() { a.chooseBranchAt(root) }))
	m.Item(loc.GitFetch()).Disabled(busy).OnClick(action(func() { a.fetchGitAt(root) }))

	m.Separator()

	m.Submenu(loc.GitCommit(), func(sub *ui.Menu) {
		a.stylePopupMenu(sub)
		sub.Item(loc.GitCommit()).Disabled(busy).OnClick(action(func() { a.commitMenuAt(root, false, false) }))
		sub.Item(loc.GitCommitStaged()).Disabled(busy).OnClick(action(func() { a.commitMenuAt(root, false, true) }))
		sub.Item(loc.GitCommitAll()).Disabled(busy).OnClick(action(func() { a.commitMenuAt(root, true, false) }))
		sub.Item(loc.GitUndoLastCommit()).Disabled(busy).OnClick(action(func() { a.undoLastCommitAt(root) }))
		sub.Item(loc.GitAbortRebase()).Disabled(busy || !rebasing).OnClick(action(func() { a.abortRebaseAt(root) }))
		sub.Separator()
		sub.Item(loc.GitCommitAmend()).Disabled(busy).OnClick(action(func() { a.commitAmendAt(root) }))
		sub.Item(loc.GitCommitAmendStaged()).Disabled(busy).OnClick(action(func() { a.commitAmendModeAt(root, false, true) }))
		sub.Item(loc.GitCommitAmendAll()).Disabled(busy).OnClick(action(func() { a.commitAmendModeAt(root, true, false) }))
		sub.Separator()
		sub.Item(loc.GitCommitSignedOff()).Disabled(busy).OnClick(action(func() { a.commitMenuOptionsAt(root, false, false, true, nil) }))
		sub.Item(loc.GitCommitStagedSignedOff()).Disabled(busy).OnClick(action(func() { a.commitMenuOptionsAt(root, false, true, true, nil) }))
		sub.Item(loc.GitCommitAllSignedOff()).Disabled(busy).OnClick(action(func() { a.commitMenuOptionsAt(root, true, false, true, nil) }))
	})

	m.Submenu(loc.GitChanges(), func(sub *ui.Menu) {
		a.stylePopupMenu(sub)
		if g != nil {
			groups := groupChanges(g)
			staged, work := groups[indexChanges], groups[workChanges]
			sub.Item(loc.GitStageAll()).Disabled(busy || len(work) == 0).OnClick(action(func() { a.stageAt(root, work) }))
			sub.Item(loc.GitUnstageAll()).Disabled(busy || len(staged) == 0).OnClick(action(func() { a.unstageAt(root, staged) }))
			sub.Separator()
			sub.Item(loc.GitDiscardAllMenu()).Danger().Disabled(busy || len(work) == 0).OnClick(action(func() { a.discardAt(root, work) }))
		} else {
			sub.Item(loc.GitStageAll()).Disabled(busy).OnClick(action(func() { a.stageAllAt(root) }))
			sub.Item(loc.GitUnstageAll()).Disabled(busy).OnClick(action(func() { a.unstageAllAt(root) }))
			sub.Separator()
			sub.Item(loc.GitDiscardAllMenu()).Danger().Disabled(busy).OnClick(action(func() { a.discardAllAt(root) }))
		}
	})

	m.Submenu(loc.GitSubmenuPullPush(), func(sub *ui.Menu) {
		a.stylePopupMenu(sub)
		sub.Item(loc.GitSyncMenu()).Disabled(busy || !hasUpstream).OnClick(action(func() { a.syncGitAt(root, g) }))
		sub.Separator()
		sub.Item(loc.GitPull()).Disabled(busy || !hasUpstream).OnClick(action(func() { a.pullGitAt(root, g) }))
		sub.Item(loc.GitPullRebase()).Disabled(busy || !hasUpstream).OnClick(action(func() { a.pullRebaseAt(root, g) }))
		sub.Item(loc.GitPullFrom()).Disabled(busy || (g != nil && (g.Detached || g.Subfolder))).OnClick(action(func() { a.pullFromAt(root, g) }))
		sub.Separator()
		sub.Item(loc.GitPushMenu()).Disabled(busy || (g != nil && g.Upstream == "" && (g.Detached || g.Unborn))).OnClick(action(func() { a.pushGitAt(root, g) }))
		sub.Item(loc.GitPushTo()).Disabled(busy || (g != nil && (g.Detached || g.Unborn))).OnClick(action(func() { a.pushToAt(root, g) }))
		sub.Separator()
		sub.Item(loc.GitFetch()).Disabled(busy).OnClick(action(func() { a.fetchGitAt(root) }))
		sub.Item(loc.GitFetchPrune()).Disabled(busy).OnClick(action(func() { a.fetchPruneAt(root) }))
		sub.Item(loc.GitFetchAll()).Disabled(busy).OnClick(action(func() { a.fetchAllAt(root) }))
	})

	m.Submenu(loc.GitSubmenuBranch(), func(sub *ui.Menu) {
		a.stylePopupMenu(sub)
		sub.Item(loc.GitMergeBranch()).Disabled(busy).OnClick(action(func() { a.pickBranchActionAt(root, loc.GitMergeBranchTitle(), loc.GitMergeBranch(), true, gitview.MergeBranch) }))
		sub.Item(loc.GitRebaseBranch()).Disabled(busy).OnClick(action(func() { a.pickBranchActionAt(root, loc.GitRebaseBranchTitle(), loc.GitRebaseBranch(), true, gitview.RebaseBranch) }))
		sub.Separator()
		sub.Item(loc.GitCreateMenu()).Disabled(busy).OnClick(action(func() { a.promptCreateBranchAt(root) }))
		sub.Item(loc.GitCreateNewBranchFrom()).Disabled(busy).OnClick(action(func() { a.createBranchFromAt(root) }))
		sub.Separator()
		sub.Item(loc.GitRenameBranch()).Disabled(busy || (g != nil && (g.Detached || g.Unborn))).OnClick(action(func() { a.promptRenameBranchAt(root) }))
		sub.Item(loc.GitDeleteBranch()).Disabled(busy).OnClick(action(func() { a.deleteBranchAt(root) }))
		sub.Item(loc.GitDeleteRemoteBranch()).Disabled(busy).OnClick(action(func() { a.deleteRemoteBranchAt(root) }))
		sub.Separator()
		sub.Item(loc.GitPublishMenu()).Disabled(busy || !canPublish).OnClick(action(func() { a.publishGitAt(root, g) }))
	})

	m.Submenu(loc.GitSubmenuRemote(), func(sub *ui.Menu) {
		a.stylePopupMenu(sub)
		sub.Item(loc.GitAddRemote()).Disabled(busy).OnClick(action(func() { a.addRemoteAt(root) }))
		sub.Item(loc.GitRemoveRemote()).Disabled(busy).OnClick(action(func() { a.removeRemoteAt(root) }))
	})

	m.Submenu(loc.GitSubmenuStash(), func(sub *ui.Menu) {
		a.stylePopupMenu(sub)
		sub.Item(loc.GitStash()).Disabled(busy).OnClick(action(func() { a.stashPushAt(root, false) }))
		sub.Item(loc.GitStashIncludeUntracked()).Disabled(busy).OnClick(action(func() { a.stashPushAt(root, true) }))
		sub.Item(loc.GitStashStaged()).Disabled(busy).OnClick(action(func() { a.stashPushStagedAt(root) }))
		sub.Separator()
		sub.Item(loc.GitStashApplyLatest()).Disabled(busy).OnClick(action(func() { a.stashApplyOrPopAt(root, "", false) }))
		sub.Item(loc.GitStashApply()).Disabled(busy).OnClick(action(func() { a.pickStashAt(root, loc.GitStashApply(), false, false) }))
		sub.Separator()
		sub.Item(loc.GitStashPopLatest()).Disabled(busy).OnClick(action(func() { a.stashApplyOrPopAt(root, "", true) }))
		sub.Item(loc.GitStashPop()).Disabled(busy).OnClick(action(func() { a.pickStashAt(root, loc.GitStashPop(), true, false) }))
		sub.Separator()
		sub.Item(loc.GitStashDrop()).Disabled(busy).OnClick(action(func() { a.pickStashAt(root, loc.GitStashDrop(), false, true) }))
		sub.Item(loc.GitStashDropAll()).Disabled(busy).OnClick(action(func() { a.stashDropAllAt(root) }))
		sub.Separator()
		sub.Item(loc.GitStashView()).Disabled(busy).OnClick(action(func() { a.viewStashAt(root) }))
	})

	m.Submenu(loc.GitSubmenuTags(), func(sub *ui.Menu) {
		a.stylePopupMenu(sub)
		sub.Item(loc.GitCreateTag()).Disabled(busy).OnClick(action(func() { a.createTagAt(root) }))
		sub.Item(loc.GitDeleteTag()).Disabled(busy).OnClick(action(func() { a.deleteTagAt(root) }))
		sub.Item(loc.GitDeleteRemoteTag()).Disabled(busy).OnClick(action(func() { a.deleteRemoteTagAt(root) }))
		sub.Separator()
		sub.Item(loc.GitPushTags()).Disabled(busy).OnClick(action(func() { a.pushTagsAt(root) }))
	})

	m.Submenu(loc.GitSubmenuWorktrees(), func(sub *ui.Menu) {
		a.stylePopupMenu(sub)
		sub.Item(loc.GitCreateWorktree()).Disabled(busy).OnClick(action(func() { a.createWorktreeAt(root) }))
		sub.Item(loc.GitDeleteWorktree()).Disabled(busy).OnClick(action(func() { a.deleteWorktreeAt(root) }))
		sub.Item(loc.GitPruneWorktrees()).Disabled(busy).OnClick(action(func() { a.pruneWorktreesAt(root) }))
	})

	m.Separator()
	m.Item(loc.GitViewHistory()).OnClick(action(func() {
		if root != a.gitRoot() {
			a.selectRepository(root)
		}
		a.showGitHistory()
	}))
	m.Item(loc.GitShowOutput()).OnClick(func() { a.showOutputChannel(outputChannelGit) })
}

func (a *app) withRepoStatus(root, label string, cached *gitview.Status, fn func(*gitview.Status)) {
	if cached != nil {
		fn(cached)
		return
	}
	var loaded gitview.Status
	a.readGitOp(root, label, func(ctx context.Context, dir string) error {
		var err error
		loaded, err = gitview.Read(ctx, dir)
		return err
	}, func() {
		status := loaded
		fn(&status)
	})
}

func (a *app) updateBranchAt(root, label string, run gitCommand) {
	if a.hasGitChangesAt(root) {
		a.notifyWarn("Git", loc.GitSaveBeforeAction(label))
		return
	}
	a.runGitAt(root, label, true, run, func() { a.notifySuccess("Git", loc.GitActionSucceeded(label)) })
}

func (a *app) fetchGitAt(root string) {
	a.runGitAt(root, loc.GitFetch(), false, gitview.Fetch, func() { a.onGitFetchSucceeded(false) })
}

func (a *app) fetchPruneAt(root string) {
	a.runGitAt(root, loc.GitFetchPrune(), false, gitview.FetchPrune, func() { a.onGitFetchSucceeded(false) })
}

func (a *app) fetchAllAt(root string) {
	a.runGitAt(root, loc.GitFetchAll(), false, gitview.FetchAll, func() { a.onGitFetchSucceeded(true) })
}

func (a *app) pullFromAt(root string, cached *gitview.Status) {
	var status gitview.Status
	var remotes []gitview.Remote
	a.readGitOp(root, loc.GitPullFrom(), func(ctx context.Context, dir string) error {
		var err error
		if cached != nil {
			status = *cached
		} else if status, err = gitview.Read(ctx, dir); err != nil {
			return err
		}
		remotes, err = gitview.Remotes(ctx, dir)
		return err
	}, func() {
		if a.picker.Peek() != nil || a.quick.open.Peek() || a.prefs.open.Peek() {
			return
		}
		g := &status
		if g.Subfolder {
			a.notifyWarn("Git", loc.GitOpenRoot())
			return
		}
		if g.Detached {
			a.notifyWarn("Git", loc.GitSwitchToLocal())
			return
		}
		if len(remotes) == 0 {
			a.notifyInfo("Git", loc.GitNoRemotes())
			return
		}
		items := make([]pickItem, 0, len(remotes))
		for _, r := range remotes {
			items = append(items, pickItem{ID: r.Name, Title: r.Name, Detail: r.URL, Icon: remoteIcon})
		}
		a.pick(loc.GitPullFromTitle(), items, func(remote string) {
			var branches []string
			a.readGitOp(root, loc.GitPullFrom(), func(ctx context.Context, dir string) error {
				var err error
				branches, err = gitview.RemoteBranches(ctx, dir, remote)
				return err
			}, func() {
				if a.picker.Peek() != nil || a.quick.open.Peek() || a.prefs.open.Peek() {
					return
				}
				runPull := func(branch string) {
					a.updateBranchAt(root, loc.GitPullFrom(), onBranch(g, func(ctx context.Context, dir string) error {
						return gitview.PullFrom(ctx, dir, remote, branch)
					}))
				}
				if len(branches) == 0 {
					a.promptGit(gitPrompt{
						title:       loc.GitPullFromBranchTitle(remote),
						label:       loc.GitPullFromBranchTitle(remote),
						placeholder: loc.GitPullFromBranchHint(),
						initial:     g.Branch,
						submit:      runPull,
					})
					return
				}
				branchItems := make([]pickItem, 0, len(branches))
				for _, b := range branches {
					branchItems = append(branchItems, pickItem{ID: b, Title: remote + "/" + b, Icon: remoteIcon})
				}
				a.pick(loc.GitPullFromBranchTitle(remote), branchItems, runPull)
			})
		})
	})
}

func (a *app) pushToAt(root string, cached *gitview.Status) {
	var status gitview.Status
	var remotes []gitview.Remote
	a.readGitOp(root, loc.GitPushTo(), func(ctx context.Context, dir string) error {
		var err error
		if cached != nil {
			status = *cached
		} else if status, err = gitview.Read(ctx, dir); err != nil {
			return err
		}
		remotes, err = gitview.Remotes(ctx, dir)
		return err
	}, func() {
		if a.picker.Peek() != nil || a.quick.open.Peek() || a.prefs.open.Peek() {
			return
		}
		g := &status
		if g.Detached || g.Unborn {
			a.notifyWarn("Git", loc.GitSwitchToLocal())
			return
		}
		if len(remotes) == 0 {
			a.notifyInfo("Git", loc.GitNoRemotes())
			return
		}
		items := make([]pickItem, 0, len(remotes))
		for _, r := range remotes {
			items = append(items, pickItem{ID: r.Name, Title: r.Name, Detail: r.URL, Icon: remoteIcon})
		}
		a.pick(loc.GitPushToTitle(), items, func(remote string) {
			a.askGitAt(root, gitQuestion{
				title:  loc.GitPushToQuestion(g.Branch, remote),
				accept: loc.GitPush(),
				run: func() {
					a.runGitAt(root, loc.GitPushTo(), false, onBranch(g, func(ctx context.Context, dir string) error {
						return gitview.PushTo(ctx, dir, remote)
					}), func() {
						a.notifySuccess("Git", loc.GitActionSucceeded(loc.GitPush()))
					})
				},
			})
		})
	})
}

func (a *app) pullGitAt(root string, cached *gitview.Status) {
	a.withRepoStatus(root, loc.GitPull(), cached, func(g *gitview.Status) {
		if g.Subfolder {
			a.notifyWarn("Git", loc.GitOpenRoot())
			return
		}
		if g.Upstream == "" {
			a.notifyWarn("Git", loc.GitSetUpstream())
			return
		}
		a.updateBranchAt(root, loc.GitPull(), onBranch(g, gitview.Pull))
	})
}

func (a *app) pullRebaseAt(root string, cached *gitview.Status) {
	a.withRepoStatus(root, loc.GitPullRebase(), cached, func(g *gitview.Status) {
		if g.Subfolder {
			a.notifyWarn("Git", loc.GitOpenRoot())
			return
		}
		if g.Upstream == "" {
			a.notifyWarn("Git", loc.GitSetUpstream())
			return
		}
		a.updateBranchAt(root, loc.GitPullRebase(), onBranch(g, gitview.PullRebase))
	})
}

func (a *app) pushGitAt(root string, cached *gitview.Status) {
	a.withRepoStatus(root, loc.GitPush(), cached, func(g *gitview.Status) {
		label, run := loc.GitPush(), gitview.Push
		title, message := loc.GitPushQuestion(g.Branch, g.Upstream), ""
		if g.Upstream == "" {
			if g.Detached || g.Unborn {
				a.notifyWarn("Git", loc.GitSwitchToLocal())
				return
			}
			label, run = loc.GitPublishBranch(), gitview.Publish
			title = loc.GitPublishQuestion(g.Branch)
			message = loc.GitPublishMessage(g.Branch)
		}
		a.askGitAt(root, gitQuestion{title: title, message: message, accept: label, run: func() {
			a.runGitAt(root, label, false, onBranch(g, run), func() { a.notifySuccess("Git", loc.GitActionSucceeded(label)) })
		}})
	})
}

func (a *app) publishGitAt(root string, cached *gitview.Status) {
	a.withRepoStatus(root, loc.GitPublishBranch(), cached, func(g *gitview.Status) {
		if g.Upstream != "" {
			a.notifyInfo("Git", loc.GitAlreadyPublished())
			return
		}
		if g.Detached || g.Unborn {
			a.notifyWarn("Git", loc.GitSwitchToLocal())
			return
		}
		a.askGitAt(root, gitQuestion{
			title:   loc.GitPublishQuestion(g.Branch),
			message: loc.GitPublishMessage(g.Branch),
			accept:  loc.GitPublishBranch(),
			run: func() {
				a.runGitAt(root, loc.GitPublishBranch(), false, onBranch(g, gitview.Publish), func() {
					a.notifySuccess("Git", loc.GitActionSucceeded(loc.GitPublishBranch()))
				})
			},
		})
	})
}

func (a *app) syncGitAt(root string, cached *gitview.Status) {
	a.withRepoStatus(root, loc.GitSyncChanges(), cached, func(g *gitview.Status) {
		if g.Subfolder {
			a.notifyWarn("Git", loc.GitOpenRoot())
			return
		}
		if g.Upstream == "" {
			a.notifyWarn("Git", loc.GitSetUpstream())
			return
		}
		a.confirmOrRunSync(root, g.Upstream, func() {
			a.updateBranchAt(root, loc.GitSyncChanges(), onBranch(g, syncWithCachedAskpass(a, ui.Current(), gitview.Pull, onBranch(g, gitview.Push))))
		})
	})
}

func formatRelativeTime(t, now time.Time) string {
	if t.IsZero() {
		return ""
	}
	d := now.Sub(t)
	if d < time.Minute {
		return loc.GitTimeJustNow()
	}
	if d < time.Hour {
		return loc.GitTimeMinutesAgo(int(d / time.Minute))
	}
	if d < 24*time.Hour {
		return loc.GitTimeHoursAgo(int(d / time.Hour))
	}
	days := int(d / (24 * time.Hour))
	if days < 30 {
		return loc.GitTimeDaysAgo(days)
	}
	months := days / 30
	if months < 12 {
		return loc.GitTimeMonthsAgo(months)
	}
	return loc.GitTimeYearsAgo(days / 365)
}

func refPickItem(ref gitview.RefInfo, now time.Time) pickItem {
	var detailParts []string
	if ref.Kind == gitview.RefLocalBranch && ref.HasUpstream {
		detailParts = append(detailParts, fmt.Sprintf("%d↓ %d↑", ref.Behind, ref.Ahead))
	}
	if ago := formatRelativeTime(ref.Date, now); ago != "" {
		detailParts = append(detailParts, ago)
	}
	var subParts []string
	if ref.Author != "" {
		subParts = append(subParts, ref.Author)
	}
	if ref.Hash != "" {
		subParts = append(subParts, ref.Hash)
	}
	if ref.Subject != "" {
		subParts = append(subParts, ref.Subject)
	}
	item := pickItem{
		Title:    ref.Name,
		Detail:   strings.Join(detailParts, " · "),
		Subtitle: strings.Join(subParts, " · "),
	}
	switch ref.Kind {
	case gitview.RefLocalBranch:
		item.ID = "branch/" + ref.Name
		item.Group = loc.GitSubmenuBranch()
		item.Icon = gitIcon
	case gitview.RefRemoteBranch:
		item.ID = "remote/" + ref.Name
		item.Group = loc.GitRemoteBranches()
		item.Icon = remoteIcon
	case gitview.RefTag:
		item.ID = "tag/" + ref.Name
		item.Group = loc.GitSubmenuTags()
		item.Icon = repoTagIcon
	}
	return item
}

func refFullSpec(id string) string {
	switch {
	case strings.HasPrefix(id, "branch/"):
		return "refs/heads/" + strings.TrimPrefix(id, "branch/")
	case strings.HasPrefix(id, "remote/"):
		return "refs/remotes/" + strings.TrimPrefix(id, "remote/")
	case strings.HasPrefix(id, "tag/"):
		return "refs/tags/" + strings.TrimPrefix(id, "tag/")
	}
	return ""
}

func (a *app) chooseBranchAt(root string) {
	var refs []gitview.RefInfo
	var status gitview.Status
	a.readGitOp(root, loc.GitReadBranches(), func(ctx context.Context, dir string) error {
		var err error
		if status, err = gitview.Read(ctx, dir); err != nil {
			return err
		}
		refs, err = gitview.CheckoutRefs(ctx, dir)
		return err
	}, func() {
		if a.picker.Peek() != nil || a.quick.open.Peek() || a.prefs.open.Peek() {
			return
		}
		now := time.Now()
		refItems := make([]pickItem, 0, len(refs))
		for _, ref := range refs {
			refItems = append(refItems, refPickItem(ref, now))
		}
		items := make([]pickItem, 0, len(refItems)+3)
		items = append(items,
			pickItem{ID: "create", Title: loc.GitCreateNewBranch(), Icon: stageIcon, Keywords: "new branch"},
			pickItem{ID: "create-from", Title: loc.GitCreateNewBranchFrom(), Icon: stageIcon, Keywords: "new branch from ref"},
			pickItem{ID: "checkout-detached", Title: loc.GitCheckoutDetached(), Icon: gitIcon, Keywords: "detached head"},
		)
		items = append(items, refItems...)
		a.pick(loc.GitChooseRef(), items, func(id string) {
			switch {
			case id == "create":
				a.promptCreateBranchAt(root)
			case id == "create-from":
				a.pick(loc.GitChooseBranchSource(), refItems, func(src string) {
					spec := refFullSpec(src)
					if spec == "" {
						return
					}
					a.promptGit(gitPrompt{
						title:       loc.GitCreateBranch(),
						label:       loc.GitNewBranch(),
						placeholder: loc.GitBranchHint(),
						submit: func(name string) {
							a.updateBranchAt(root, loc.GitCreateBranch(), func(ctx context.Context, dir string) error {
								return gitview.CreateBranchFrom(ctx, dir, name, spec)
							})
						},
					})
				})
			case id == "checkout-detached":
				a.pick(loc.GitChooseDetachedRef(), refItems, func(target string) {
					spec := refFullSpec(target)
					if spec == "" {
						return
					}
					a.updateBranchAt(root, loc.GitSwitchBranch(), func(ctx context.Context, dir string) error {
						return gitview.CheckoutDetached(ctx, dir, spec)
					})
				})
			case strings.HasPrefix(id, "branch/"):
				if name := strings.TrimPrefix(id, "branch/"); name != status.Branch || status.Detached {
					a.switchBranchAt(root, name, false)
				}
			case strings.HasPrefix(id, "remote/"):
				name := strings.TrimPrefix(id, "remote/")
				a.updateBranchAt(root, loc.GitSwitchBranch(), func(ctx context.Context, dir string) error {
					return gitview.SwitchRemote(ctx, dir, name)
				})
			case strings.HasPrefix(id, "tag/"):
				name := strings.TrimPrefix(id, "tag/")
				a.updateBranchAt(root, loc.GitSwitchBranch(), func(ctx context.Context, dir string) error {
					return gitview.SwitchTag(ctx, dir, name)
				})
			}
		})
	})
}

func (a *app) promptCreateBranchAt(root string) {
	a.promptGit(gitPrompt{
		title:       loc.GitCreateBranch(),
		label:       loc.GitNewBranch(),
		placeholder: loc.GitBranchHint(),
		submit: func(name string) {
			a.switchBranchAt(root, name, true)
		},
	})
}

func (a *app) switchBranchAt(root, name string, create bool) {
	label := loc.GitSwitchBranch()
	if create {
		label = loc.GitCreateBranch()
	}
	a.updateBranchAt(root, label, func(ctx context.Context, dir string) error {
		return gitview.Switch(ctx, dir, name, create)
	})
}

func (a *app) promptRenameBranchAt(root string) {
	a.promptGit(gitPrompt{
		title:       loc.GitRenameBranchTitle(),
		label:       loc.GitRenameBranchTitle(),
		placeholder: loc.GitRenameBranchHint(),
		submit: func(name string) {
			a.runGitAt(root, loc.GitRenameBranchTitle(), false, func(ctx context.Context, dir string) error {
				return gitview.RenameBranch(ctx, dir, name)
			}, func() {
				a.scm.rescan()
				a.notifySuccess("Git", loc.GitActionSucceeded(loc.GitRenameBranchTitle()))
			})
		},
	})
}

func (a *app) pickBranchActionAt(root, title, label string, writesFiles bool, run func(context.Context, string, string) error) {
	var refs []gitview.RefInfo
	var status gitview.Status
	a.readGitOp(root, loc.GitReadBranches(), func(ctx context.Context, dir string) error {
		var err error
		if status, err = gitview.Read(ctx, dir); err != nil {
			return err
		}
		refs, err = gitview.CheckoutRefs(ctx, dir)
		return err
	}, func() {
		if a.picker.Peek() != nil || a.quick.open.Peek() || a.prefs.open.Peek() {
			return
		}
		now := time.Now()
		var items []pickItem
		for _, ref := range refs {
			if ref.Kind != gitview.RefLocalBranch || (!status.Detached && ref.Name == status.Branch) {
				continue
			}
			item := refPickItem(ref, now)
			item.ID = ref.Name
			items = append(items, item)
		}
		if len(items) == 0 {
			a.notifyInfo("Git", loc.GitNoOtherBranches())
			return
		}
		a.pick(title, items, func(branch string) {
			if writesFiles {
				a.updateBranchAt(root, label, func(ctx context.Context, dir string) error {
					return run(ctx, dir, branch)
				})
				return
			}
			a.runGitAt(root, label, false, func(ctx context.Context, dir string) error {
				return run(ctx, dir, branch)
			}, func() {
				a.notifySuccess("Git", loc.GitActionSucceeded(label))
			})
		})
	})
}

func (a *app) deleteBranchAt(root string) {
	var refs []gitview.RefInfo
	var status gitview.Status
	a.readGitOp(root, loc.GitReadBranches(), func(ctx context.Context, dir string) error {
		var err error
		if status, err = gitview.Read(ctx, dir); err != nil {
			return err
		}
		refs, err = gitview.CheckoutRefs(ctx, dir)
		return err
	}, func() {
		if a.picker.Peek() != nil || a.quick.open.Peek() || a.prefs.open.Peek() {
			return
		}
		now := time.Now()
		var items []pickItem
		for _, ref := range refs {
			if ref.Kind != gitview.RefLocalBranch || (!status.Detached && ref.Name == status.Branch) {
				continue
			}
			item := refPickItem(ref, now)
			item.ID = ref.Name
			items = append(items, item)
		}
		if len(items) == 0 {
			a.notifyInfo("Git", loc.GitNoOtherBranches())
			return
		}
		a.pick(loc.GitDeleteBranchTitle(), items, func(branch string) {
			a.askGitAt(root, gitQuestion{
				title:  loc.GitDeleteBranchQuestion(branch),
				accept: loc.Delete(),
				run: func() {
					a.runGitAt(root, loc.GitDeleteBranch(), false, func(ctx context.Context, dir string) error {
						return gitview.DeleteBranch(ctx, dir, branch)
					}, func() {
						a.notifySuccess("Git", loc.GitActionSucceeded(loc.GitDeleteBranch()))
					})
				},
			})
		})
	})
}

func (a *app) stageAt(root string, changes []gitview.Change) {
	if len(changes) == 0 || !a.savedForGitAt(root, changes) {
		return
	}
	a.runGitAt(root, loc.GitStageChanges(), false, func(ctx context.Context, dir string) error {
		return gitview.Stage(ctx, dir, changes)
	}, nil)
}

func (a *app) unstageAt(root string, changes []gitview.Change) {
	if len(changes) == 0 {
		return
	}
	a.runGitAt(root, loc.GitUnstage(), false, func(ctx context.Context, dir string) error {
		return gitview.Unstage(ctx, dir, changes)
	}, nil)
}

func (a *app) discardAt(root string, changes []gitview.Change) {
	if len(changes) == 0 || !a.savedForGitAt(root, changes) {
		return
	}
	var tracked, untracked []gitview.Change
	for _, ch := range changes {
		if ch.Staged || ch.Status == "U" {
			return
		}
		if ch.Status == "?" {
			untracked = append(untracked, ch)
		} else {
			tracked = append(tracked, ch)
		}
	}
	q := discardQuestion(tracked, untracked)
	trash := a.files.trash
	q.run = func() {
		a.runGitAt(root, loc.GitDiscardChanges(), true, func(ctx context.Context, dir string) error {
			if len(untracked) > 0 {
				g, err := gitview.Read(ctx, dir)
				if err != nil {
					return err
				}
				current := make(map[gitview.Change]bool)
				for _, ch := range g.Changes {
					current[ch] = true
				}
				for _, ch := range untracked {
					if !current[ch] {
						return errors.New(loc.GitUntrackedChanged())
					}
				}
			}
			if len(tracked) > 0 {
				if err := gitview.Discard(ctx, dir, tracked); err != nil {
					return err
				}
			}
			for _, ch := range untracked {
				if err := workspace.CheckEntry(dir, workspace.Entry{Path: filepath.FromSlash(ch.Path)}); err != nil {
					return err
				}
				if err := trash(filepath.Join(dir, ch.Path)); err != nil {
					return err
				}
			}
			return nil
		}, nil)
	}
	a.askGitAt(root, q)
}

func (a *app) stageAllAt(root string) {
	a.withRepoStatus(root, loc.GitStageAll(), nil, func(g *gitview.Status) {
		work := groupChanges(g)[workChanges]
		if len(work) == 0 {
			a.notifyInfo("Git", loc.GitNoChanges())
			return
		}
		a.stageAt(root, work)
	})
}

func (a *app) unstageAllAt(root string) {
	a.withRepoStatus(root, loc.GitUnstageAll(), nil, func(g *gitview.Status) {
		staged := groupChanges(g)[indexChanges]
		if len(staged) == 0 {
			a.notifyInfo("Git", loc.GitNoStagedChanges())
			return
		}
		a.unstageAt(root, staged)
	})
}

func (a *app) discardAllAt(root string) {
	a.withRepoStatus(root, loc.GitDiscardAll(), nil, func(g *gitview.Status) {
		work := groupChanges(g)[workChanges]
		if len(work) == 0 {
			a.notifyInfo("Git", loc.GitNoChanges())
			return
		}
		a.discardAt(root, work)
	})
}

func (a *app) commitMenuAt(root string, all, stagedOnly bool) {
	a.commitMenuOptionsAt(root, all, stagedOnly, false, nil)
}

func (a *app) commitMenuWithAfterAt(root string, all, stagedOnly bool, after func()) {
	a.commitMenuOptionsAt(root, all, stagedOnly, false, after)
}

func (a *app) commitMenuOptionsAt(root string, all, stagedOnly, signoff bool, after func()) {
	var cached *gitview.Status
	if root == a.gitRoot() {
		cached = a.git.Peek()
	}
	commitStaged := gitview.CommitStaged
	stageAndCommit := gitview.StageAndCommit
	if signoff {
		commitStaged = gitview.CommitStagedSignedOff
		stageAndCommit = gitview.StageAndCommitSignedOff
	}
	a.withRepoStatus(root, loc.GitCommit(), cached, func(g *gitview.Status) {
		if len(g.Changes) == 0 {
			a.notifyInfo("Git", loc.GitNoChanges())
			return
		}
		groups := groupChanges(g)
		if len(groups[conflicts]) > 0 {
			a.notifyWarn("Git", loc.GitResolveBeforeCommit())
			return
		}
		staged, work := groups[indexChanges], groups[workChanges]
		if stagedOnly && len(staged) == 0 {
			a.notifyInfo("Git", loc.GitNoStagedChanges())
			return
		}
		draft := a.scm.drafts[root]
		if root == a.gitRoot() {
			draft = a.scm.draft.Peek()
		}
		runWithMessage := func(msg string) {
			if strings.TrimSpace(msg) == "" {
				a.notifyWarn("Git", loc.GitEnterMessage())
				return
			}
			done := func() {
				if root == a.gitRoot() && a.scm.draft.Peek() == msg {
					a.scm.draft.Set("")
				}
				delete(a.scm.drafts, root)
				a.notifySuccess("Git", loc.GitCommittedTo(branchLabel(g)))
				if after != nil {
					after()
				}
			}
			if all {
				if !a.savedForGitAt(root, work) {
					return
				}
				a.runGitAt(root, loc.GitCommitAll(), false, onBranch(g, func(ctx context.Context, dir string) error {
					if len(work) > 0 {
						if err := gitview.Stage(ctx, dir, work); err != nil {
							return err
						}
					}
					next, err := gitview.Read(ctx, dir)
					if err != nil {
						return err
					}
					return commitStaged(ctx, dir, msg, groupChanges(&next)[indexChanges])
				}), done)
				return
			}
			if len(staged) != 0 {
				a.runGitAt(root, loc.GitCommit(), false, onBranch(g, func(ctx context.Context, dir string) error {
					return commitStaged(ctx, dir, msg, staged)
				}), done)
				return
			}
			if !a.savedForGitAt(root, work) {
				return
			}
			a.askGitAt(root, gitQuestion{title: loc.GitStageCommitQuestion(), accept: loc.GitYes(), run: func() {
				a.runGitAt(root, loc.GitCommit(), false, onBranch(g, func(ctx context.Context, dir string) error {
					return stageAndCommit(ctx, dir, msg, work)
				}), done)
			}})
		}
		if strings.TrimSpace(draft) != "" {
			runWithMessage(draft)
			return
		}
		a.promptGit(gitPrompt{
			title:       loc.GitCommit(),
			label:       loc.GitCommitMessage(),
			placeholder: loc.GitEnterMessage(),
			submit:      runWithMessage,
		})
	})
}

func (a *app) commitAmendAt(root string) {
	a.commitAmendModeAt(root, false, false)
}

func (a *app) commitAmendModeAt(root string, all, stagedOnly bool) {
	label := loc.GitCommitAmend()
	if stagedOnly {
		label = loc.GitCommitAmendStaged()
	} else if all {
		label = loc.GitCommitAmendAll()
	}
	var msg string
	var status gitview.Status
	a.readGitOp(root, label, func(ctx context.Context, dir string) error {
		var err error
		if status, err = gitview.Read(ctx, dir); err != nil {
			return err
		}
		msg, err = gitview.LastCommitMessage(ctx, dir)
		return err
	}, func() {
		g := &status
		groups := groupChanges(g)
		if len(groups[conflicts]) > 0 {
			a.notifyWarn("Git", loc.GitResolveBeforeCommit())
			return
		}
		staged, work := groups[indexChanges], groups[workChanges]
		if stagedOnly && len(staged) == 0 {
			a.notifyInfo("Git", loc.GitNoStagedChanges())
			return
		}
		if all && !a.savedForGitAt(root, work) {
			return
		}
		a.promptGit(gitPrompt{
			title:       label,
			label:       loc.GitCommitMessage(),
			placeholder: loc.GitCommitAmendHint(),
			initial:     msg,
			submit: func(next string) {
				a.runGitAt(root, label, false, onBranch(g, func(ctx context.Context, dir string) error {
					switch {
					case stagedOnly:
						return gitview.CommitAmendStaged(ctx, dir, next, staged)
					case all:
						return gitview.CommitAmendAll(ctx, dir, next, work)
					default:
						return gitview.CommitAmend(ctx, dir, next)
					}
				}), func() {
					a.notifySuccess("Git", loc.GitActionSucceeded(label))
				})
			},
		})
	})
}

func (a *app) abortRebaseAt(root string) {
	a.askGitAt(root, gitQuestion{
		title:  loc.GitAbortRebaseQuestion(),
		accept: loc.GitAbortRebase(),
		run: func() {
			a.updateBranchAt(root, loc.GitAbortRebase(), gitview.AbortRebase)
		},
	})
}

func cloneFolderName(rawURL string) string {
	s := strings.TrimRight(strings.TrimSpace(rawURL), "/")
	if i := strings.LastIndexAny(s, "/:"); i >= 0 {
		s = s[i+1:]
	}
	s = strings.TrimSuffix(s, ".git")
	if s == "" || s == "." || s == ".." || strings.ContainsAny(s, "/\\") {
		return "repository"
	}
	return s
}

func (a *app) cloneRepository() {
	c := ui.Current()
	a.promptGit(gitPrompt{
		title:       loc.GitCloneUrlTitle(),
		label:       loc.GitCloneUrlTitle(),
		placeholder: loc.GitCloneUrlHint(),
		submit: func(url string) {
			opts := a.openDialogOptions(true)
			opts.Title = loc.GitCloneParentTitle()
			go func() {
				paths, err := mygo.Dialog.Open(opts)
				c.Post(func() {
					if err != nil {
						a.notifyError("Git", err.Error(), "")
						return
					}
					if len(paths) == 0 {
						return
					}
					name := cloneFolderName(url)
					target := filepath.Join(paths[0], name)
					if _, err := os.Stat(target); err == nil {
						a.notifyWarn("Git", loc.GitCloneDirExists(name))
						return
					}
					a.runClone(url, target)
				})
			}()
		},
	})
}

func (a *app) runClone(url, target string) {
	c := ui.Current()
	if a.scm.running.Peek() != "" {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	ctx = a.gitAskpassContext(c, ctx)
	a.scm.running.Set(loc.GitClone())
	go func() {
		defer cancel()
		err := gitview.Clone(ctx, url, target)
		c.Post(func() {
			a.scm.running.Set("")
			if err != nil {
				a.notifyError("Git", loc.GitActionFailed(loc.GitClone()), err.Error())
				return
			}
			a.notifySuccess("Git", loc.GitActionSucceeded(loc.GitClone()))
			a.openPath(target)
		})
	}()
}

func (a *app) createBranchFromAt(root string) {
	var refs []gitview.RefInfo
	a.readGitOp(root, loc.GitReadBranches(), func(ctx context.Context, dir string) error {
		var err error
		refs, err = gitview.CheckoutRefs(ctx, dir)
		return err
	}, func() {
		if a.picker.Peek() != nil || a.quick.open.Peek() || a.prefs.open.Peek() {
			return
		}
		now := time.Now()
		refItems := make([]pickItem, 0, len(refs))
		for _, ref := range refs {
			refItems = append(refItems, refPickItem(ref, now))
		}
		a.pick(loc.GitChooseBranchSource(), refItems, func(src string) {
			spec := refFullSpec(src)
			if spec == "" {
				return
			}
			a.promptGit(gitPrompt{
				title:       loc.GitCreateBranch(),
				label:       loc.GitNewBranch(),
				placeholder: loc.GitBranchHint(),
				submit: func(name string) {
					a.updateBranchAt(root, loc.GitCreateBranch(), func(ctx context.Context, dir string) error {
						return gitview.CreateBranchFrom(ctx, dir, name, spec)
					})
				},
			})
		})
	})
}

func (a *app) deleteRemoteBranchAt(root string) {
	var refs []gitview.RefInfo
	var remotes []gitview.Remote
	a.readGitOp(root, loc.GitDeleteRemoteBranch(), func(ctx context.Context, dir string) error {
		var err error
		if remotes, err = gitview.Remotes(ctx, dir); err != nil {
			return err
		}
		refs, err = gitview.CheckoutRefs(ctx, dir)
		return err
	}, func() {
		if a.picker.Peek() != nil || a.quick.open.Peek() || a.prefs.open.Peek() {
			return
		}
		now := time.Now()
		var items []pickItem
		for _, ref := range refs {
			if ref.Kind != gitview.RefRemoteBranch {
				continue
			}
			item := refPickItem(ref, now)
			item.ID = ref.Name
			items = append(items, item)
		}
		if len(items) == 0 {
			a.notifyInfo("Git", loc.GitNoRemoteBranches())
			return
		}
		a.pick(loc.GitDeleteRemoteBranchTitle(), items, func(full string) {
			// Match longest remote prefix so remote names containing "/" resolve accurately.
			var remote, branch string
			for _, r := range remotes {
				if rest, ok := strings.CutPrefix(full, r.Name+"/"); ok && len(r.Name) > len(remote) {
					remote, branch = r.Name, rest
				}
			}
			if remote == "" || branch == "" {
				return
			}
			a.askGitAt(root, gitQuestion{
				title:  loc.GitDeleteRemoteBranchQuestion(full),
				accept: loc.Delete(),
				run: func() {
					a.runGitAt(root, loc.GitDeleteRemoteBranch(), false, func(ctx context.Context, dir string) error {
						return gitview.DeleteRemoteBranch(ctx, dir, remote, branch)
					}, func() {
						a.notifySuccess("Git", loc.GitActionSucceeded(loc.GitDeleteRemoteBranch()))
					})
				},
			})
		})
	})
}

func (a *app) undoLastCommitAt(root string) {
	a.askGitAt(root, gitQuestion{
		title:   loc.GitUndoLastCommitQuestion(),
		message: loc.GitUndoLastCommitMessage(),
		accept:  loc.GitUndoLastCommit(),
		run: func() {
			a.runGitAt(root, loc.GitUndoLastCommit(), false, gitview.UndoLastCommit, func() {
				a.notifySuccess("Git", loc.GitActionSucceeded(loc.GitUndoLastCommit()))
			})
		},
	})
}

func (a *app) addRemoteAt(root string) {
	a.promptGit(gitPrompt{
		title:       loc.GitAddRemoteUrlTitle(),
		label:       loc.GitAddRemoteUrlTitle(),
		placeholder: loc.GitAddRemoteUrlHint(),
		submit: func(url string) {
			a.promptGit(gitPrompt{
				title:       loc.GitAddRemoteNameTitle(),
				label:       loc.GitAddRemoteNameTitle(),
				placeholder: loc.GitAddRemoteNameHint(),
				initial:     "origin",
				submit: func(name string) {
					a.runGitAt(root, loc.GitAddRemote(), false, func(ctx context.Context, dir string) error {
						return gitview.AddRemote(ctx, dir, name, url)
					}, func() {
						a.notifySuccess("Git", loc.GitActionSucceeded(loc.GitAddRemote()))
					})
				},
			})
		},
	})
}

func (a *app) removeRemoteAt(root string) {
	var remotes []gitview.Remote
	a.readGitOp(root, loc.GitRemoveRemote(), func(ctx context.Context, dir string) error {
		var err error
		remotes, err = gitview.Remotes(ctx, dir)
		return err
	}, func() {
		if a.picker.Peek() != nil || a.quick.open.Peek() || a.prefs.open.Peek() {
			return
		}
		if len(remotes) == 0 {
			a.notifyInfo("Git", loc.GitNoRemotes())
			return
		}
		items := make([]pickItem, 0, len(remotes))
		for _, r := range remotes {
			items = append(items, pickItem{ID: r.Name, Title: r.Name, Detail: r.URL})
		}
		a.pick(loc.GitRemoveRemoteTitle(), items, func(name string) {
			a.askGitAt(root, gitQuestion{
				title:  loc.GitRemoveRemoteQuestion(name),
				accept: loc.Delete(),
				run: func() {
					a.runGitAt(root, loc.GitRemoveRemote(), false, func(ctx context.Context, dir string) error {
						return gitview.RemoveRemote(ctx, dir, name)
					}, func() {
						a.notifySuccess("Git", loc.GitActionSucceeded(loc.GitRemoveRemote()))
					})
				},
			})
		})
	})
}

func (a *app) stashPushAt(root string, includeUntracked bool) {
	label := loc.GitStash()
	if includeUntracked {
		label = loc.GitStashIncludeUntracked()
	}
	if a.hasGitChangesAt(root) {
		a.notifyWarn("Git", loc.GitSaveBeforeAction(label))
		return
	}
	a.promptGit(gitPrompt{
		title:       loc.GitStashMessageTitle(),
		label:       loc.GitStashMessageTitle(),
		placeholder: loc.GitStashMessageHint(),
		allowEmpty:  true,
		submit: func(msg string) {
			a.updateBranchAt(root, label, func(ctx context.Context, dir string) error {
				return gitview.StashPush(ctx, dir, msg, includeUntracked)
			})
		},
	})
}

func (a *app) stashApplyOrPopAt(root, ref string, pop bool) {
	label := loc.GitStashApplyLatest()
	run := func(ctx context.Context, dir string) error { return gitview.StashApply(ctx, dir, ref) }
	if pop {
		label = loc.GitStashPopLatest()
		run = func(ctx context.Context, dir string) error { return gitview.StashPop(ctx, dir, ref) }
	}
	a.updateBranchAt(root, label, run)
}

func (a *app) pickStashAt(root, title string, pop, drop bool) {
	var stashes []gitview.StashEntry
	a.readGitOp(root, title, func(ctx context.Context, dir string) error {
		var err error
		stashes, err = gitview.Stashes(ctx, dir)
		return err
	}, func() {
		if a.picker.Peek() != nil || a.quick.open.Peek() || a.prefs.open.Peek() {
			return
		}
		if len(stashes) == 0 {
			a.notifyInfo("Git", loc.GitNoStashes())
			return
		}
		items := make([]pickItem, 0, len(stashes))
		for _, st := range stashes {
			items = append(items, pickItem{ID: st.Ref, Title: st.Message, Hint: st.Ref})
		}
		a.pick(title, items, func(ref string) {
			if drop {
				a.askGitAt(root, gitQuestion{
					title:  loc.GitStashDropQuestion(ref),
					accept: loc.Delete(),
					run: func() {
						a.runGitAt(root, loc.GitStashDrop(), false, func(ctx context.Context, dir string) error {
							return gitview.StashDrop(ctx, dir, ref)
						}, func() {
							a.notifySuccess("Git", loc.GitActionSucceeded(loc.GitStashDrop()))
						})
					},
				})
				return
			}
			a.stashApplyOrPopAt(root, ref, pop)
		})
	})
}

func (a *app) stashPushStagedAt(root string) {
	if a.hasGitChangesAt(root) {
		a.notifyWarn("Git", loc.GitSaveBeforeAction(loc.GitStashStaged()))
		return
	}
	a.promptGit(gitPrompt{
		title:       loc.GitStashMessageTitle(),
		label:       loc.GitStashMessageTitle(),
		placeholder: loc.GitStashMessageHint(),
		allowEmpty:  true,
		submit: func(msg string) {
			a.updateBranchAt(root, loc.GitStashStaged(), func(ctx context.Context, dir string) error {
				return gitview.StashPushStaged(ctx, dir, msg)
			})
		},
	})
}

func (a *app) stashDropAllAt(root string) {
	a.askGitAt(root, gitQuestion{
		title:   loc.GitStashDropAllQuestion(),
		message: loc.GitStashDropAllMessage(),
		accept:  loc.Delete(),
		run: func() {
			a.runGitAt(root, loc.GitStashDropAll(), false, gitview.StashClear, func() {
				a.notifySuccess("Git", loc.GitActionSucceeded(loc.GitStashDropAll()))
			})
		},
	})
}

func (a *app) viewStashAt(root string) {
	var stashes []gitview.StashEntry
	a.readGitOp(root, loc.GitStashView(), func(ctx context.Context, dir string) error {
		var err error
		stashes, err = gitview.Stashes(ctx, dir)
		return err
	}, func() {
		if a.picker.Peek() != nil || a.quick.open.Peek() || a.prefs.open.Peek() {
			return
		}
		if len(stashes) == 0 {
			a.notifyInfo("Git", loc.GitNoStashes())
			return
		}
		items := make([]pickItem, 0, len(stashes))
		for _, st := range stashes {
			items = append(items, pickItem{ID: st.Ref, Title: st.Message, Hint: st.Ref})
		}
		a.pick(loc.GitStashViewTitle(), items, func(ref string) {
			var commit gitview.Commit
			var parent string
			var changes []gitview.Change
			a.readGitOp(root, loc.GitStashView(), func(ctx context.Context, dir string) error {
				var err error
				commit, parent, changes, err = gitview.StashFiles(ctx, dir, ref)
				return err
			}, func() {
				if a.picker.Peek() != nil || a.quick.open.Peek() || a.prefs.open.Peek() {
					return
				}
				if len(changes) == 0 {
					a.notifyInfo("Git", loc.GitNoCommitFiles())
					return
				}
				fileItems := make([]pickItem, 0, len(changes))
				for i, ch := range changes {
					fileItems = append(fileItems, pickItem{
						ID:     fmt.Sprint(i),
						Title:  filepath.Base(ch.Path),
						Detail: ch.Path,
						Hint:   ch.Status,
					})
				}
				a.pick(loc.GitStashViewFilesTitle(ref), fileItems, func(id string) {
					for i, ch := range changes {
						if fmt.Sprint(i) == id {
							c := commit
							a.loadDiff(&document{repoRoot: root, change: ch, commit: &c, parent: parent})
							return
						}
					}
				})
			})
		})
	})
}

func (a *app) deleteRemoteTagAt(root string) {
	var remotes []gitview.Remote
	a.readGitOp(root, loc.GitDeleteRemoteTag(), func(ctx context.Context, dir string) error {
		var err error
		remotes, err = gitview.Remotes(ctx, dir)
		return err
	}, func() {
		if a.picker.Peek() != nil || a.quick.open.Peek() || a.prefs.open.Peek() {
			return
		}
		if len(remotes) == 0 {
			a.notifyInfo("Git", loc.GitNoRemotes())
			return
		}
		items := make([]pickItem, 0, len(remotes))
		for _, r := range remotes {
			items = append(items, pickItem{ID: r.Name, Title: r.Name, Detail: r.URL, Icon: remoteIcon})
		}
		a.pick(loc.GitDeleteRemoteTagRemoteTitle(), items, func(remote string) {
			var tags []string
			a.readGitOp(root, loc.GitDeleteRemoteTag(), func(ctx context.Context, dir string) error {
				var err error
				tags, err = gitview.RemoteTags(ctx, dir, remote)
				return err
			}, func() {
				if a.picker.Peek() != nil || a.quick.open.Peek() || a.prefs.open.Peek() {
					return
				}
				if len(tags) == 0 {
					a.notifyInfo("Git", loc.GitNoTags())
					return
				}
				tagItems := make([]pickItem, 0, len(tags))
				for _, tag := range tags {
					tagItems = append(tagItems, pickItem{ID: tag, Title: tag, Icon: repoTagIcon})
				}
				a.pick(loc.GitDeleteRemoteTagTitle(remote), tagItems, func(tag string) {
					a.askGitAt(root, gitQuestion{
						title:  loc.GitDeleteRemoteTagQuestion(remote, tag),
						accept: loc.Delete(),
						run: func() {
							a.runGitAt(root, loc.GitDeleteRemoteTag(), false, func(ctx context.Context, dir string) error {
								return gitview.DeleteRemoteTag(ctx, dir, remote, tag)
							}, func() {
								a.notifySuccess("Git", loc.GitActionSucceeded(loc.GitDeleteRemoteTag()))
							})
						},
					})
				})
			})
		})
	})
}

func (a *app) pushTagsAt(root string) {
	a.askGitAt(root, gitQuestion{
		title:  loc.GitPushTagsQuestion(),
		accept: loc.GitPushTags(),
		run: func() {
			a.runGitAt(root, loc.GitPushTags(), false, gitview.PushTags, func() {
				a.notifySuccess("Git", loc.GitActionSucceeded(loc.GitPushTags()))
			})
		},
	})
}

func (a *app) createTagAt(root string) {
	a.promptGit(gitPrompt{
		title:       loc.GitCreateTagTitle(),
		label:       loc.GitCreateTagTitle(),
		placeholder: loc.GitCreateTagHint(),
		submit: func(name string) {
			a.runGitAt(root, loc.GitCreateTagTitle(), false, func(ctx context.Context, dir string) error {
				return gitview.CreateTag(ctx, dir, name)
			}, func() {
				a.notifySuccess("Git", loc.GitActionSucceeded(loc.GitCreateTagTitle()))
			})
		},
	})
}

func (a *app) deleteTagAt(root string) {
	var tags []string
	a.readGitOp(root, loc.GitDeleteTag(), func(ctx context.Context, dir string) error {
		var err error
		tags, err = gitview.Tags(ctx, dir)
		return err
	}, func() {
		if a.picker.Peek() != nil || a.quick.open.Peek() || a.prefs.open.Peek() {
			return
		}
		if len(tags) == 0 {
			a.notifyInfo("Git", loc.GitNoTags())
			return
		}
		items := make([]pickItem, 0, len(tags))
		for _, tag := range tags {
			items = append(items, pickItem{ID: tag, Title: tag})
		}
		a.pick(loc.GitDeleteTagTitle(), items, func(tag string) {
			a.askGitAt(root, gitQuestion{
				title:  loc.GitDeleteTagQuestion(tag),
				accept: loc.Delete(),
				run: func() {
					a.runGitAt(root, loc.GitDeleteTag(), false, func(ctx context.Context, dir string) error {
						return gitview.DeleteTag(ctx, dir, tag)
					}, func() {
						a.notifySuccess("Git", loc.GitActionSucceeded(loc.GitDeleteTag()))
					})
				},
			})
		})
	})
}

func (a *app) createWorktreeAt(root string) {
	a.promptGit(gitPrompt{
		title:       loc.GitCreateWorktreeBranchTitle(),
		label:       loc.GitCreateWorktreeBranchTitle(),
		placeholder: loc.GitCreateWorktreeBranchHint(),
		submit: func(branch string) {
			defaultDir := filepath.Base(root) + "-" + strings.ReplaceAll(branch, "/", "-")
			a.promptGit(gitPrompt{
				title:       loc.GitCreateWorktreePathTitle(),
				label:       loc.GitCreateWorktreePathTitle(),
				placeholder: loc.GitCreateWorktreePathHint(),
				initial:     defaultDir,
				submit: func(dir string) {
					a.runGitAt(root, loc.GitCreateWorktree(), false, func(ctx context.Context, r string) error {
						return gitview.AddWorktree(ctx, r, dir, branch)
					}, func() {
						a.scm.rescan()
						a.notifySuccess("Git", loc.GitActionSucceeded(loc.GitCreateWorktree()))
					})
				},
			})
		},
	})
}

func (a *app) deleteWorktreeAt(root string) {
	var wts []gitview.Repository
	a.readGitOp(root, loc.GitDeleteWorktree(), func(ctx context.Context, dir string) error {
		var err error
		wts, err = gitview.Worktrees(ctx, dir)
		return err
	}, func() {
		if a.picker.Peek() != nil || a.quick.open.Peek() || a.prefs.open.Peek() {
			return
		}
		var items []pickItem
		for _, wt := range wts {
			if !wt.Worktree {
				continue
			}
			items = append(items, pickItem{ID: wt.Path, Title: filepath.Base(wt.Path), Detail: wt.Path, Hint: wt.Branch})
		}
		if len(items) == 0 {
			a.notifyInfo("Git", loc.GitNoLinkedWorktrees())
			return
		}
		a.pick(loc.GitDeleteWorktreeTitle(), items, func(path string) {
			a.askGitAt(root, gitQuestion{
				title:  loc.GitDeleteWorktreeQuestion(path),
				accept: loc.Delete(),
				run: func() {
					a.runGitAt(root, loc.GitDeleteWorktree(), false, func(ctx context.Context, dir string) error {
						return gitview.RemoveWorktree(ctx, dir, path)
					}, func() {
						a.scm.rescan()
						a.notifySuccess("Git", loc.GitActionSucceeded(loc.GitDeleteWorktree()))
					})
				},
			})
		})
	})
}

func (a *app) pruneWorktreesAt(root string) {
	a.runGitAt(root, loc.GitPruneWorktrees(), false, gitview.PruneWorktrees, func() {
		a.scm.rescan()
		a.notifySuccess("Git", loc.GitActionSucceeded(loc.GitPruneWorktrees()))
	})
}
