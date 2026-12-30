package app

import (
	"context"
	"strconv"
	"time"

	"github.com/egoist/mygo/ui"

	"mte/internal/gitview"
	"mte/internal/loc"
)

const (
	defaultGitAutofetchPeriod = 180 * time.Second
	gitAutofetchPromptToastID = "git-autofetch-prompt"
)

func gitAutofetchInterval(raw string) time.Duration {
	secs, err := strconv.Atoi(raw)
	if err != nil || secs < 10 {
		return defaultGitAutofetchPeriod
	}
	if secs > 86400 {
		secs = 86400
	}
	return time.Duration(secs) * time.Second
}

type gitAutofetchScope struct {
	root   string
	mode   string
	period time.Duration
}

// Periodically fetch remote tracking refs in the background when git.autofetch
// is enabled ("true" or "all"), without prompting for interactive credentials.
func (a *app) watchGitAutofetch() {
	c := ui.Current()
	ui.Watch(func() gitAutofetchScope {
		return gitAutofetchScope{
			root:   a.activeGitRoot(),
			mode:   a.prefs.get(gitAutofetch, workspaceScope),
			period: gitAutofetchInterval(a.prefs.get(gitAutofetchPeriod, workspaceScope)),
		}
	}, func(scope, _ gitAutofetchScope) {
		if scope.root == "" || (scope.mode != "true" && scope.mode != "all") {
			return
		}
		var stopTimer func()
		var cancelFetch context.CancelFunc
		var inFlight bool
		disposed := false
		ui.OnCleanup(func() {
			disposed = true
			if stopTimer != nil {
				stopTimer()
			}
			if cancelFetch != nil {
				cancelFetch()
			}
		})
		var schedule func()
		runOnce := func() {
			if disposed {
				return
			}
			if inFlight || a.git.Peek() == nil || a.scm.running.Peek() != "" || a.scm.refreshing.Peek() || a.scm.dialogOpen() {
				schedule()
				return
			}
			workspaceRoot, root := a.root.Peek(), a.gitRoot()
			if workspaceRoot == "" || root != scope.root {
				schedule()
				return
			}
			inFlight = true
			a.scm.refreshing.Set(true)
			ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
			ctx = a.gitContext(ctx)
			if root != workspaceRoot {
				ctx = gitview.AtRoot(ctx)
			}
			if a.isWorkspaceTrusted(root) {
				ctx = gitview.WithTrusted(ctx)
			}
			cancelFetch = cancel
			fetchFn := a.scm.autoFetchRun
			mode := scope.mode
			go func() {
				defer cancel()
				err := checkGitTarget(ctx, workspaceRoot, root)
				if err == nil {
					if fetchFn != nil {
						err = fetchFn(ctx, root, mode)
					} else if mode == "all" {
						err = gitview.FetchAll(ctx, root)
					} else {
						err = gitview.Fetch(ctx, root)
					}
				}
				var status gitview.Status
				readErr := err
				if err == nil {
					status, readErr = gitview.Read(ctx, root)
				}
				canceled := ctx.Err() != nil
				c.Post(func() {
					inFlight = false
					if disposed || canceled || workspaceRoot != a.root.Peek() || root != a.gitRoot() {
						a.scm.refreshing.Set(false)
						return
					}
					if err != nil {
						// Background autofetch stays silent on offline/auth errors.
						a.scm.refreshing.Set(false)
						schedule()
						return
					}
					a.showGitStatus(status, readErr)
					schedule()
				})
			}()
		}
		schedule = func() {
			if disposed {
				return
			}
			stopTimer = c.After(scope.period, runOnce)
		}
		schedule()
	})
}

// Prompt the user to enable periodic background git fetch after a manual fetch
// succeeds while git.autofetch is disabled and the prompt has not been silenced.
func (a *app) onGitFetchSucceeded(allRemotes bool) {
	if a.pref(gitAutofetch) != "false" || a.pref(gitAutofetchPrompt) == "false" {
		a.notifySuccess("Git", loc.GitFetched())
		return
	}
	mode := "true"
	if allRemotes {
		mode = "all"
	}
	a.notify(notificationRequest{
		ID:          gitAutofetchPromptToastID,
		Severity:    notificationInfo,
		Title:       loc.GitFetched(),
		Description: loc.GitAutofetchPromptDescription(),
		Source:      "Git",
		Timeout:     15 * time.Second,
		Actions: []notificationAction{
			{
				Label:   loc.GitEnableAutofetch(),
				Primary: true,
				Run: func() {
					scope := userScope
					if a.prefs.layers[workspaceScope].Peek()[gitAutofetch] != "" {
						scope = workspaceScope
					}
					a.changePreference(scope, gitAutofetch, mode)
					a.notifySuccess("Git", loc.GitAutofetchEnabled())
				},
			},
			{
				Label: loc.DoNotRemindAgain(),
				Run: func() {
					a.changePreference(userScope, gitAutofetchPrompt, "false")
				},
			},
		},
	})
}
