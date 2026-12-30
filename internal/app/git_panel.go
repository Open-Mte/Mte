package app

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"math"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"mte/internal/gitview"
	"mte/internal/loc"
)

func spinningIcon(id uiIcon, size float32, spinning func() bool, color s.Color) ui.Element {
	return spinningIconFn(id, size, spinning, func() s.Color { return color })
}

func spinningIconFn(id uiIcon, size float32, spinning func() bool, color func() s.Color) ui.Element {
	return ui.Box().Style(s.Width(size), s.Height(size), s.NoShrink(true)).Children(func() {
		ui.Show(spinning, func() {
			ui.Box().Style(s.Width(size), s.Height(size)).Draw(func(p *ui.Painter, b ui.Rect) {
				var angle float64
				if !p.ReduceMotion() {
					const period = int64(time.Second)
					angle = 2 * math.Pi * float64(p.Now().UnixNano()%period) / float64(period)
					p.AnimationFrame()
				}
				cx, cy := b.X+b.W/2, b.Y+b.H/2
				cos, sin := float32(math.Cos(angle)), float32(math.Sin(angle))
				m := ui.Matrix{
					A: cos, B: sin, C: -sin, D: cos,
					X: cx - cos*cx + sin*cy,
					Y: cy - sin*cx - cos*cy,
				}
				p.Transform(m, func() { p.Icon(id.svg(), b, color()) })
			})
		}, func() {
			icon(id, size)
		})
	})
}

func gitProgressBar(active func() bool) {
	ui.Show(active, func() {
		ui.Box().Style(s.Position(s.Absolute), s.Bottom(0), s.Left(0), s.Right(0), s.Height(2)).
			Draw(func(p *ui.Painter, b ui.Rect) {
				if b.W <= 0 {
					return
				}
				p.Clip(b, 0, func() {
					if p.ReduceMotion() {
						p.Fill(b, blue, 0)
						return
					}
					const period = int64(1400 * time.Millisecond)
					t := float64(p.Now().UnixNano()%period) / float64(period)
					// Smooth ease-in-out sweep with slightly wider bar through the middle.
					eased := 0.5 - 0.5*math.Cos(math.Pi*t)
					segW := max(float32(28), b.W*float32(0.14+0.12*math.Sin(math.Pi*t)))
					x := b.X - segW + (b.W+segW)*float32(eased)
					p.Fill(ui.Rect{X: x, Y: b.Y, W: segW, H: b.H}, blue, 1)
					p.AnimationFrame()
				})
			})
	})
}

func syncCountText(behind, ahead int) string {
	switch {
	case behind > 0 && ahead > 0:
		return fmt.Sprintf("%d↓ %d↑", behind, ahead)
	case behind > 0:
		return fmt.Sprintf("%d↓", behind)
	case ahead > 0:
		return fmt.Sprintf("%d↑", ahead)
	default:
		return ""
	}
}

func (a *app) changesPane() {
	a.repositorySection()
	a.repositoryPane(a.scm.scanning)
}

func (a *app) repositoryPane(scanning *ui.Signal[bool]) {
	a.repositoryPaneIn(scanning, nil)
}

func (a *app) repositoryPaneIn(scanning *ui.Signal[bool], els map[workbenchViewID]ui.Element) {
	// Keep the last loaded status on screen while switching repositories so the
	// changes and timeline sections update in place instead of unmounting.
	shown := a.gitStatusMemo()
	ui.Show(func() bool { return shown.Get() != nil }, func() {
		a.gitSectionsIn(shown, els)
	}, func() {
		a.gitEmptyOrError(scanning)
	})
}

func (a *app) initGit() {
	a.askGit(gitQuestion{title: loc.GitInitQuestion(), message: loc.GitInitMessage(a.root.Peek()),
		accept: loc.GitInit(), run: func() { a.runGit(loc.GitInitRepository(), true, gitview.Init, nil) }})
}

func (a *app) fetchGit() {
	a.runGit(loc.GitFetch(), false, gitview.Fetch, func() { a.onGitFetchSucceeded(false) })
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

func gitDirtySuffix(g *gitview.Status) string {
	if g == nil || len(g.Changes) == 0 {
		return ""
	}
	var staged, unstaged bool
	for _, ch := range g.Changes {
		if ch.Staged {
			staged = true
		} else {
			unstaged = true
		}
	}
	switch {
	case unstaged && staged:
		return "*+"
	case staged:
		return "+"
	default:
		return "*"
	}
}

func (a *app) gitSyncButton(minWidth float32, status func() *gitview.Status, spinning func() bool, onClick func()) ui.Element {
	return ui.ButtonBase().Label(loc.GitSyncChanges()).Tooltip(func() string {
		if g := status(); g != nil {
			return loc.GitSyncTooltip(g.Upstream, g.Behind, g.Ahead)
		}
		return ""
	}).Style(action, s.Height(25), s.PaddingX(3), s.Gap(4)).OnClick(func() {
		if a.scm.running.Peek() == "" {
			onClick()
		}
	}).Children(func() {
		spinningIcon(syncGitIcon, 15, spinning, ink)
		ui.Text(func() string {
			if g := status(); g != nil {
				return fmt.Sprintf("%d↓ %d↑", g.Behind, g.Ahead)
			}
			return ""
		}).Style(single, s.FontSize(12), s.MaxWidth(74)).Hidden(func() bool {
			g := status()
			return g == nil || g.Ahead+g.Behind == 0 || a.width.Get() < minWidth
		})
	})
}

type gitPrimaryMode int

const (
	gitPrimaryCommit gitPrimaryMode = iota
	gitPrimarySync
	gitPrimaryPublish
)

func primaryGitMode(g *gitview.Status) gitPrimaryMode {
	if g == nil || len(g.Changes) > 0 {
		return gitPrimaryCommit
	}
	if g.Upstream != "" {
		if g.Behind+g.Ahead > 0 {
			return gitPrimarySync
		}
		return gitPrimaryCommit
	}
	if !g.Detached && !g.Unborn {
		return gitPrimaryPublish
	}
	return gitPrimaryCommit
}

func (a *app) gitChanges(shown *ui.Memo[*gitview.Status]) {
	ui.Column().Style(s.Width(s.Fill), s.NoShrink(true), s.Padding(4, 12, 8, 12), s.Gap(8)).Children(func() {
		actions := map[string]func(){"git.commit": a.commit}
		placeholder := ui.NewMemo(func() string {
			if key := a.keys.text("git.commit"); key != "" {
				if branch := branchLabel(shown.Get()); branch != "" {
					return loc.GitCommitHintBranch(key, branch)
				}
				return loc.GitCommitHint(key)
			}
			return loc.GitCommitMessage()
		})
		ui.Box().Style(s.Width(s.Fill), s.MinWidth(0)).Children(func() {
			input := ui.TextArea(a.scm.draft).Lines(1, 5).Placeholder(placeholder.Get)
			input.OnKey(func(k ui.KeyEvent) bool {
				return !input.Composing() && a.scopedKey(k, actions)
			}).Label(loc.GitCommitMessage()).Ref(&a.scm.input).Style(s.Width(s.Fill), s.MinWidth(0), s.MinHeight(28), s.Padding(4, 8), s.FontSize(13),
				s.PlaceholderColor(s.Transparent), s.Background(s.Palette.Surface), s.BorderColor(s.Palette.Border), s.Radius(3))
			ui.Text(placeholder.Get).Role(ui.RoleNone).PassThrough(true).Hidden(func() bool {
				return a.scm.draft.Get() != "" || input.Composing()
			}).Style(single, s.Position(s.Absolute), s.Top(5), s.Left(9), s.Right(9), s.FontSize(13), a.fg(tpInputPlaceholder))
		})
		disabled := func() bool { return a.scm.busy() || shown.Get() == nil }
		splitHover := s.Hover(s.Background(s.Palette.AccentHover))
		splitPress := s.Pressed(s.Background(s.Palette.AccentPressed))
		mode := ui.NewMemo(func() gitPrimaryMode { return primaryGitMode(shown.Get()) })
		ui.DynamicOn(mode.Get, func(m gitPrimaryMode) {
			switch m {
			case gitPrimarySync:
				ui.ButtonBase().Label(loc.GitSyncChanges()).Tooltip(func() string {
					if g := shown.Get(); g != nil {
						return loc.GitSyncTooltip(g.Upstream, g.Behind, g.Ahead)
					}
					return loc.GitSyncChanges()
				}).OnClick(a.syncGit).Disabled(disabled).
					Style(fixedRow, s.Width(s.Fill), s.Height(28), s.Radius(4), s.Justify(s.Center), s.Gap(5),
						s.TextColor(s.Palette.AccentText), s.Background(blue), splitHover, splitPress, s.When(disabled, s.Opacity(0.58))).
					Children(func() {
						spinningIcon(syncGitIcon, 15, a.scm.animating, s.Palette.AccentText)
						ui.Text(func() string {
							if action := a.scm.running.Get(); action != "" {
								return loc.GitActionRunning(action)
							}
							if g := shown.Get(); g != nil {
								if counts := syncCountText(g.Behind, g.Ahead); counts != "" {
									return loc.GitSyncChanges() + " " + counts
								}
							}
							return loc.GitSyncChanges()
						}).Style(single, s.FontSize(13))
					})
			case gitPrimaryPublish:
				ui.ButtonBase().Label(loc.GitPublishBranch()).Tooltip(loc.GitPublishBranch()).
					OnClick(a.pushGit).Disabled(disabled).
					Style(fixedRow, s.Width(s.Fill), s.Height(28), s.Radius(4), s.Justify(s.Center), s.Gap(5),
						s.TextColor(s.Palette.AccentText), s.Background(blue), splitHover, splitPress, s.When(disabled, s.Opacity(0.58))).
					Children(func() {
						ui.Show(a.scm.busy, func() {
							spinningIcon(syncGitIcon, 15, func() bool { return true }, s.Palette.AccentText)
						}, func() {
							icon(publishIcon, 15)
						})
						ui.Text(func() string {
							if action := a.scm.running.Get(); action != "" {
								return loc.GitActionRunning(action)
							}
							return loc.GitPublishBranch()
						}).Style(single, s.FontSize(13))
					})
			default:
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
			}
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
		a.notifyWarn("Git", loc.GitOpenRoot())
		return
	}
	if a.hasGitChanges() {
		a.notifyWarn("Git", loc.GitSaveBeforeAction(label))
		return
	}
	a.runGit(label, true, run, func() { a.notifySuccess("Git", loc.GitActionSucceeded(label)) })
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
		a.runGit(label, false, onBranch(g, run), func() { a.notifySuccess("Git", loc.GitActionSucceeded(label)) })
	}})
}

func (a *app) syncGit() {
	g := a.git.Peek()
	if g == nil || g.Upstream == "" {
		return
	}
	a.confirmOrRunSync(a.gitRoot(), g.Upstream, func() {
		a.updateBranch(loc.GitSyncChanges(), onBranch(g, syncWithCachedAskpass(a, ui.Current(), gitview.Pull, onBranch(g, gitview.Push))))
	})
}

func (a *app) confirmOrRunSync(root, upstream string, run func()) {
	if a.pref(gitConfirmSync) == "false" {
		if !a.scm.dialogOpen() && a.scm.running.Peek() == "" && a.hasRepositoryTarget(root) {
			run()
		}
		return
	}
	skip := ui.NewSignal(false)
	a.askGitAt(root, gitQuestion{
		title:           loc.GitSyncQuestion(upstream),
		accept:          loc.GitOk(),
		message:         loc.GitSyncMessage(),
		dontRemind:      skip,
		dontRemindLabel: loc.DoNotRemindAgain(),
		run: func() {
			if skip.Peek() {
				a.disableConfirmSync()
			}
			run()
		},
	})
}

func (a *app) disableConfirmSync() {
	scope := userScope
	if a.prefs.layers[workspaceScope].Peek()[gitConfirmSync] != "" {
		scope = workspaceScope
	}
	a.changePreference(scope, gitConfirmSync, "false")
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
			action:      q.accept,
			accept:      q.run,
			footerCheck: q.dontRemind,
			footerLabel: q.dontRemindLabel,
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
			}).Label(loc.GitNewBranch()).Style(a.themeStyle(tpPickInput)).FocusRing(false).Focus()
		})
	})
	a.gitPromptDialog()
	a.gitAskpassDialog()
}
