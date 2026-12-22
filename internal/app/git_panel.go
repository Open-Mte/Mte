package app

import (
	"cmp"
	"context"
	"errors"
	"fmt"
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
	a.repositoryPane(scanning)
}

func (a *app) repositoryPane(scanning *ui.Signal[bool]) {
	// Keep the last loaded status on screen while switching repositories so the
	// changes and timeline sections update in place instead of unmounting.
	var last *gitview.Status
	shown := ui.NewMemo(func() *gitview.Status {
		if g := a.git.Get(); g != nil {
			last = g
			return g
		}
		if a.gitError.Get() != nil {
			last = nil
		}
		return last
	})
	ui.Show(func() bool { return shown.Get() != nil }, func() {
		a.gitSections(shown)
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
				return !scanning.Get() && a.activeGitRoot() == a.root.Peek() && errors.Is(a.gitError.Get(), gitview.ErrNotRepository)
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

func (a *app) gitSyncButton(minWidth float32, status func() *gitview.Status) ui.Element {
	return ui.ButtonBase().Label(loc.GitSyncChanges()).Disabled(a.scm.busy).Tooltip(func() string {
		if g := status(); g != nil {
			return loc.GitSyncTooltip(g.Upstream, g.Behind, g.Ahead)
		}
		return ""
	}).Style(action, s.Height(25), s.PaddingX(3), s.Gap(4)).OnClick(a.syncGit).Children(func() {
		icon(syncGitIcon, 15)
		ui.Text(func() string {
			if g := status(); g != nil {
				return fmt.Sprintf("%d↓ %d↑", g.Behind, g.Ahead)
			}
			return ""
		}).Style(small, single, s.MaxWidth(74)).Hidden(func() bool {
			g := status()
			return g == nil || g.Ahead+g.Behind == 0 || a.width.Get() < minWidth
		})
	})
}

func (a *app) gitChanges(shown *ui.Memo[*gitview.Status]) {
	ui.Column().Style(s.Width(s.Fill), s.NoShrink(true), s.Padding(4, 12, 8, 12), s.Gap(8)).Children(func() {
		actions := map[string]func(){"git.commit": a.commit}
		input := ui.TextArea(a.scm.draft).Lines(1, 5).Placeholder(func() string {
			if key := a.keys.text("git.commit"); key != "" {
				if branch := branchLabel(shown.Get()); branch != "" {
					return loc.GitCommitHintBranch(key, branch)
				}
				return loc.GitCommitHint(key)
			}
			return loc.GitCommitMessage()
		})
		input.OnKey(func(k ui.KeyEvent) bool {
			return !input.Composing() && a.scopedKey(k, actions)
		}).Label(loc.GitCommitMessage()).Ref(&a.scm.input).Style(s.Width(s.Fill), s.MinWidth(0), s.MinHeight(28), s.Padding(4, 8), s.FontSize(13),
			s.Background(themed("#ffffff", "#313131")), s.BorderColor(themed("#cecece", "#3c3c3c")), s.Radius(3))
		disabled := func() bool { return a.scm.busy() || shown.Get() == nil }
		splitHover := s.Hover(s.Background(themed("#0258a8", "#026ec1")))
		splitPress := s.Pressed(s.Background(themed("#004c93", "#0062ad")))
		ui.Row().Style(fixedRow, s.Width(s.Fill), s.Height(28), s.Radius(4), s.Overflow(s.Clip),
			s.Background(blue), s.When(disabled, s.Opacity(0.58))).Children(func() {
			ui.ButtonBase().Label(loc.GitCommit()).Tooltip(func() string {
				return strings.TrimSpace(loc.GitCommitTooltip(a.keys.text("git.commit")))
			}).OnClick(a.commit).Disabled(disabled).
				Style(fixedRow, flex, s.Height(s.Fill), s.Justify(s.Center), s.Gap(5), s.TextColor(s.Palette.AccentText), splitHover, splitPress).
				Children(func() {
					icon(commitIcon, 15).Hidden(a.scm.busy)
					ui.Text(func() string {
						if action := a.scm.running.Get(); action != "" {
							return loc.GitActionRunning(action)
						}
						return loc.GitCommit()
					}).Style(single, s.FontSize(13))
				})
			ui.Box().Style(s.Width(1), s.Height(16), s.Background(s.RGBA(255, 255, 255, 0.35)), s.NoShrink(true))
			ui.ButtonBase().Label(loc.GitMoreCommitActions()).Tooltip(loc.GitMoreCommitActions()).
				Disabled(disabled).Menu(a.commitSplitMenu).
				Style(fixedRow, s.Width(26), s.Height(s.Fill), s.Justify(s.Center), s.TextColor(s.Palette.AccentText), splitHover, splitPress).
				Children(func() { icon(downIcon, 13) })
		})
	})
	a.changeTree(shown)
}

func (a *app) gitMenu(m *ui.Menu) {
	a.gitMenuFor(m, a.gitRoot(), a.git.Peek())
}

func (a *app) chooseBranch() {
	a.chooseBranchAt(a.gitRoot())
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
	title, message := loc.GitPushQuestion(g.Branch, g.Upstream), ""
	if g.Upstream == "" {
		label, run = loc.GitPublishBranch(), gitview.Publish
		title = loc.GitPublishQuestion(g.Branch)
		message = loc.GitPublishMessage(g.Branch)
	}
	a.askGit(gitQuestion{title: title, message: message, accept: label, run: func() {
		a.runGit(label, false, onBranch(g, run), func() { ui.Current().Toast(loc.GitActionSucceeded(label)) })
	}})
}

func (a *app) syncGit() {
	g := a.git.Peek()
	if g == nil || g.Upstream == "" {
		return
	}
	a.askGit(gitQuestion{title: loc.GitSyncQuestion(g.Upstream), accept: loc.GitOk(), message: loc.GitSyncMessage(), run: func() {
		a.updateBranch(loc.GitSyncChanges(), onBranch(g, syncWithCachedAskpass(a, ui.Current(), gitview.Pull, onBranch(g, gitview.Push))))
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
	confirmDialog(a.scm.question, func(q *gitQuestion) confirmation {
		return confirmation{
			body: func() confirmBody {
				return confirmBody{message: q.title, detail: q.message, warning: true}
			},
			action: q.accept,
			accept: q.run,
		}
	})
	quickPickPanel(a.scm.creating, loc.GitCreateBranch(), func() {
		ui.Box().Style(s.Width(s.Fill), s.Padding(6)).Children(func() {
			name := ui.NewSignal("")
			ui.TextInputBase(name).Placeholder(loc.GitBranchHint()).OnSubmit(func() {
				if value := strings.TrimSpace(name.Peek()); value != "" {
					a.scm.creating.Set(false)
					a.switchBranch(value, true)
				}
			}).Label(loc.GitNewBranch()).Style(pickInput).FocusRing(false).Focus()
		})
	})
	a.gitPromptDialog()
	a.gitAskpassDialog()
}
