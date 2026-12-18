package main

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"mte/internal/gitview"
	"mte/internal/loc"
)

var (
	commitIcon  = glyph(`<path d="m4 12 5 5L20 6"/>`)
	moreGitIcon = glyph(`<circle cx="4" cy="12" r="1"/><circle cx="12" cy="12" r="1"/><circle cx="20" cy="12" r="1"/>`)
	syncGitIcon = glyph(`<path d="M21 4v6h-6M3 20v-6h6M20 10a8 8 0 0 0-15-2m-1 6a8 8 0 0 0 15 2"/>`)
)

func (a *app) changesPane() {
	scanning := a.watchRepositories()
	a.repositorySection()
	ui.DynamicOn(a.scm.repo.Get, func(_ string) {
		a.repositoryPane(scanning)
	})
}

func (a *app) repositoryPane(scanning *ui.Signal[bool]) {
	ui.Show(func() bool { return a.git.Get() != nil }, func() {
		ui.Show(func() bool { return !a.hasRepositoryTree() || a.scm.hideRepos.Get() }, a.gitHeader)
		a.gitSections()
	}, func() {
		ui.Column().Style(s.Padding(12, 16), s.Gap(12)).Children(func() {
			ui.Text(func() string {
				if err := a.gitError.Get(); err != nil && !scanning.Get() {
					if errors.Is(err, gitview.ErrNotRepository) {
						return err.Error()
					}
					return loc.GitReadStatusFailed(err.Error())
				}
				return loc.GitReadingStatus()
			}).Style(small)
			ui.Show(func() bool {
				return !scanning.Get() && a.gitRoot() == a.root.Peek() && errors.Is(a.gitError.Get(), gitview.ErrNotRepository)
			}, func() {
				ui.PrimaryButton(loc.GitInitRepository()).Disabled(a.scm.busy).OnClick(a.initGit)
			})
		})
	})
}

func (a *app) initGit() {
	a.askGit(gitQuestion{title: loc.GitInitQuestion(), message: loc.GitInitMessage(a.root.Peek()),
		accept: loc.GitInit(), run: func() { a.runGit(loc.GitInitRepository(), true, gitview.Init, nil) }})
}

func (a *app) fetchGit() {
	a.runGit(loc.GitFetch(), false, gitview.Fetch, func() { ui.Current().Toast(loc.GitFetched()) })
}

func (a *app) pullGit() {
	if g := a.git.Peek(); g != nil && g.Upstream != "" {
		a.updateBranch(loc.GitPull(), onBranch(g, gitview.Pull))
	}
}

func branchLabel(g *gitview.Status) string {
	if g == nil {
		return ""
	}
	if g.Detached {
		return cmp.Or(g.Tag, shortCommitHash(g.Hash), loc.GitDetached())
	}
	return g.Branch
}

func (a *app) gitHeader() {
	branch := func() string { return branchLabel(a.git.Get()) }
	ui.Row().Style(fixedRow, s.Height(30), s.PaddingX(9), s.Gap(4)).Children(func() {
		ui.Row().Style(flex, s.Gap(5), s.Align(s.Center)).Hidden(func() bool { return a.width.Get() < 322 }).Children(func() {
			icon(repoIcon, 15)
			ui.Text(filepath.Base(a.gitRoot())).Style(single).Tooltip(a.gitRoot())
		})
		ui.ButtonBase().Label(loc.GitSwitchBranch()).Tooltip(branch).Disabled(a.scm.busy).OnClick(a.chooseBranch).
			Style(action, flex, s.NoShrink(false), s.PaddingX(3), s.Gap(6), s.Height(25), s.Justify(s.Start),
				s.When(func() bool { return a.width.Get() >= 322 }, s.Justify(s.End))).Children(func() {
			icon(gitIcon, 15).Style(s.TextColor(muted))
			ui.Text(branch).Style(single, s.FontWeight(s.Semibold))
			icon(downIcon, 12).Style(s.TextColor(muted))
		})
		ui.Show(func() bool { g := a.git.Get(); return g != nil && g.Upstream != "" }, func() {
			a.gitSyncButton(222)
		})
		ui.ButtonBase().Label(loc.GitMoreActions()).Tooltip(loc.GitMore()).Style(tool).Menu(a.gitMenu).
			Disabled(a.scm.busy).Children(func() { icon(moreGitIcon, 16) })
	})
}

func (a *app) gitSyncButton(minWidth float32) {
	ui.ButtonBase().Label(loc.GitSyncChanges()).Disabled(a.scm.busy).Tooltip(func() string {
		if g := a.git.Get(); g != nil {
			return loc.GitSyncTooltip(g.Upstream, g.Behind, g.Ahead)
		}
		return ""
	}).Style(action, s.Height(25), s.PaddingX(3), s.Gap(4)).OnClick(a.syncGit).Children(func() {
		icon(syncGitIcon, 15)
		ui.Text(func() string {
			if g := a.git.Get(); g != nil {
				return fmt.Sprintf("%d↓ %d↑", g.Behind, g.Ahead)
			}
			return ""
		}).Style(small, single, s.MaxWidth(74)).Hidden(func() bool {
			g := a.git.Get()
			return g == nil || g.Ahead+g.Behind == 0 || a.width.Get() < minWidth
		})
	})
}

func (a *app) gitChanges() {
	ui.Column().Style(s.Width(s.Fill), s.NoShrink(true), s.Padding(6, 12, 8, 12), s.Gap(6)).Children(func() {
		actions := map[string]func(){"git.commit": a.commit}
		input := ui.TextArea(a.scm.draft).Lines(1, 5).Placeholder(func() string {
			if key := a.keys.text("git.commit"); key != "" {
				return loc.GitCommitHint(key)
			}
			return loc.GitCommitMessage()
		})
		input.OnKey(func(k ui.KeyEvent) bool {
			return !input.Composing() && a.scopedKey(k, actions)
		}).Label(loc.GitCommitMessage()).Ref(&a.scm.input).Style(s.Width(s.Fill), s.MinWidth(0), s.MinHeight(30), s.Padding(6, 8), s.FontSize(13),
			s.Background(themed("#ffffff", "#313131")), s.Radius(3))
		ui.ButtonBase().Label(loc.GitCommit()).Tooltip(func() string {
			return strings.TrimSpace(loc.GitCommitTooltip(a.keys.text("git.commit")))
		}).
			OnClick(a.commit).Disabled(func() bool {
			g := a.git.Get()
			return a.scm.busy() || g == nil || len(g.Changes) == 0 || strings.TrimSpace(a.scm.draft.Get()) == ""
		}).Style(fixedRow, s.Width(s.Fill), s.Height(27), s.Radius(3), s.Gap(5), s.TextColor(s.Palette.AccentText),
			s.Background(blue), s.Hover(s.Background(themed("#0258a8", "#026ec1"))), s.Disabled(s.Opacity(0.58))).Children(func() {
			icon(commitIcon, 16).Hidden(a.scm.busy)
			ui.Text(func() string {
				if action := a.scm.running.Get(); action != "" {
					return loc.GitActionRunning(action)
				}
				return loc.GitCommit()
			}).Style(single, s.FontSize(13))
		})
	})
	ui.Show(func() bool { g := a.git.Get(); return g != nil && len(g.Changes) == 0 }, func() {
		hint(loc.GitNoChanges())
	})
	a.changeTree()
}

func (a *app) gitMenu(m *ui.Menu) {
	g := a.git.Peek()
	if g == nil {
		return
	}
	m.Item(loc.GitPull()).Disabled(g.Upstream == "").OnClick(a.selectedGitAction(a.pullGit))
	if g.Upstream == "" {
		m.Item(loc.GitPublishMenu()).Disabled(g.Detached || g.Unborn).OnClick(a.selectedGitAction(a.pushGit))
	} else {
		m.Item(loc.GitPushMenu()).OnClick(a.selectedGitAction(a.pushGit))
		m.Item(loc.GitSyncMenu()).OnClick(a.selectedGitAction(a.syncGit))
	}
	m.Item(loc.GitFetch()).OnClick(a.selectedGitAction(a.fetchGit))
	m.Separator()
	m.Item(loc.GitSwitchMenu()).OnClick(a.selectedGitAction(a.chooseBranch))
	m.Item(loc.GitCreateMenu()).OnClick(a.selectedGitAction(func() { a.scm.creating.Set(true) }))
	m.Item(loc.GitViewHistory()).OnClick(a.showGitHistory)
	m.Separator()
	groups := groupChanges(g)
	a.changeGroupMenu(m, indexChanges, groups[indexChanges])
	a.changeGroupMenu(m, workChanges, groups[workChanges])
}

func (a *app) chooseBranch() {
	var branches []string
	a.runGit(loc.GitReadBranches(), false, func(ctx context.Context, root string) error {
		var err error
		branches, err = gitview.Branches(ctx, root)
		return err
	}, func() {
		g := a.git.Peek()
		if g == nil || a.picker.Peek() != nil || a.quick.open.Peek() || a.prefs.open.Peek() {
			return
		}
		items := []pickItem{{ID: "create", Title: loc.GitCreateMenu(), Keywords: "new branch"}}
		for _, name := range branches {
			item := pickItem{ID: "branch/" + name, Title: name, Group: loc.GitLocalBranches()}
			if !g.Detached && name == g.Branch {
				item.Hint = loc.GitCurrent()
			}
			items = append(items, item)
		}
		a.pick(loc.GitChooseBranch(), items, func(id string) {
			if id == "create" {
				a.scm.creating.Set(true)
			} else if name := strings.TrimPrefix(id, "branch/"); name != g.Branch || g.Detached {
				a.switchBranch(name, false)
			}
		})
	})
}

func (a *app) switchBranch(name string, create bool) {
	label := loc.GitSwitchBranch()
	if create {
		label = loc.GitCreateBranch()
	}
	a.updateBranch(label, func(ctx context.Context, root string) error {
		return gitview.Switch(ctx, root, name, create)
	})
}

func (a *app) updateBranch(label string, run gitCommand) {
	if g := a.git.Peek(); g == nil || g.Subfolder {
		ui.Current().Toast(loc.GitOpenRoot())
		return
	}
	if a.hasGitChanges() {
		ui.Current().Toast(loc.GitSaveBeforeAction(label))
		return
	}
	a.runGit(label, true, run, func() { ui.Current().Toast(loc.GitActionSucceeded(label)) })
}

func (a *app) pushGit() {
	g := a.git.Peek()
	if g == nil {
		return
	}
	label, run := loc.GitPush(), gitview.Push
	message := loc.GitPushMessage(g.Branch, g.Upstream)
	if g.Upstream == "" {
		label, run = loc.GitPublishBranch(), gitview.Publish
		message = loc.GitPublishMessage(g.Branch)
	}
	a.askGit(gitQuestion{title: loc.GitConfirmAction(label), message: message, accept: label, run: func() {
		a.runGit(label, false, onBranch(g, run), func() { ui.Current().Toast(loc.GitActionSucceeded(label)) })
	}})
}

func (a *app) syncGit() {
	g := a.git.Peek()
	if g == nil || g.Upstream == "" {
		return
	}
	a.askGit(gitQuestion{title: loc.GitSyncQuestion(), accept: loc.GitSync(), message: loc.GitSyncMessage(g.Upstream), run: func() {
		a.updateBranch(loc.GitSyncChanges(), onBranch(g, func(ctx context.Context, root string) error {
			if err := gitview.Pull(ctx, root); err != nil {
				return err
			}
			return onBranch(g, gitview.Push)(ctx, root)
		}))
	}})
}

// The branch may have changed outside the editor during confirmation.
func onBranch(g *gitview.Status, run gitCommand) gitCommand {
	return func(ctx context.Context, root string) error {
		cur, err := gitview.Read(ctx, root)
		if err != nil {
			return err
		}
		if g.Branch != cur.Branch || g.Upstream != cur.Upstream || g.Detached != cur.Detached || g.Unborn != cur.Unborn {
			return errors.New(loc.GitUpstreamChanged())
		}
		return run(ctx, root)
	}
}

func (a *app) gitDialogs() {
	ui.DynamicOn(a.scm.question.Get, func(q *gitQuestion) {
		if q == nil {
			return
		}
		open := ui.NewSignal(true)
		ui.AlertDialog(open, q.title, q.message, ui.AlertButton{Label: loc.Cancel()},
			ui.AlertButton{Label: q.accept, Destructive: q.destructive, OnClick: q.run})
		ui.Watch(open.Get, func(on, _ bool) {
			if !on && a.scm.question.Peek() == q {
				a.scm.question.Set(nil)
			}
		})
	})
	quickPickPanel(a.scm.creating, loc.GitCreateBranch(), func() {
		name := ui.NewSignal("")
		ui.TextInputBase(name).Placeholder(loc.GitBranchHint()).OnSubmit(func() {
			if value := strings.TrimSpace(name.Peek()); value != "" {
				a.scm.creating.Set(false)
				a.switchBranch(value, true)
			}
		}).Label(loc.GitNewBranch()).Style(pickInput).FocusRing(false).Focus()
	})
}
