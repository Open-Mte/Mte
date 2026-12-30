package app

import (
	"strconv"
	"time"

	"github.com/egoist/mygo/ui"

	"mte/internal/gitview"
	"mte/internal/loc"
)

// A nil busy signal disables persistence when the settings directory is
// unavailable. Never overwrite a session that could not be decoded.
type sessionState struct {
	busy                      *ui.Signal[bool]
	pending                   chan struct{}
	blocked, working, closing bool
	queued                    []string
	queuedTasks               []cliOpenTask
}

func (a *app) sessionBusy() bool { return a.session.working }

func (a *app) sessionEnabled() bool {
	if a.session.busy == nil {
		return false
	}
	if a.root.Peek() == "" && a.manager != nil && !a.manager.ownsEmptySession(a) {
		return false
	}
	return true
}

func (a *app) sessionView() {
	s := &a.session
	if s.busy == nil {
		return
	}
	c := ui.Current()
	ui.Watch(s.busy.Get, func(open, _ bool) {
		if !open && s.working {
			s.busy.Set(true)
		}
	})
	ui.Dialog(s.busy, func(panel ui.Element) {
		if s.closing {
			ui.Text(loc.Saving())
		} else {
			ui.Text(loc.Opening())
		}
	})

	// Debounce recovery checkpoints. Moving a caret or scrolling doesn't
	// serialize all of the drafts again. A normal exit takes a final snapshot.
	ui.Effect(func() {
		if s.busy.Get() || s.blocked {
			return
		}
		for _, g := range a.tabs.allGroups() {
			for _, d := range g.tabs.Get() {
				if d.diff == nil {
					d.isPinned()
					d.preview.Get()
					d.kind()
				}
				if d.edit != nil {
					// The tab publishes text changes to its shared model.
					// Reading the editor directly also tracks caret movement.
					d.version.Get()
					d.ending.Get()
					d.saving.Get()
				}
			}
		}
		cancel := c.After(1250*time.Millisecond, func() {
			if !a.sessionEnabled() || s.working || s.blocked {
				return
			}
			if snap := a.captureSession(false); snap != nil && !snap.exceedsLimit() {
				a.writeSession(snap, nil)
			}
		})
		ui.OnCleanup(cancel)
	})
}

func (a *app) writeSession(snap *workspaceSession, finish func(error)) {
	c, store := ui.Current(), a.history.store
	prev, done := a.session.pending, make(chan struct{})
	a.session.pending = done
	go func() {
		if prev != nil {
			<-prev
		}
		err := snap.write(store)
		close(done)
		if finish != nil || err != nil {
			c.Post(func() {
				if finish != nil {
					finish(err)
				} else if err != nil {
					a.notifyError("", loc.SessionError(err.Error()), "")
				}
			})
		}
	}()
}

func (a *app) resumeSession(initial string) {
	s := &a.session
	if !a.sessionEnabled() {
		if initial != "" {
			a.openFile(initial, 0, 0)
		}
		return
	}
	c, store, root := ui.Current(), a.history.store, a.root.Peek()
	s.working, s.blocked = true, false
	if initial != "" {
		s.queued = []string{initial}
	} else {
		s.queued = nil
	}
	s.busy.Set(true)
	pending := s.pending
	go func() {
		if pending != nil {
			<-pending
		}
		maybeGit := gitview.MaybeRepository(root)
		snapshot, err := readSession(store, root)
		var docs []*document
		var missing int
		if snapshot != nil {
			docs, missing = a.loadSessionFiles(snapshot)
		}
		c.Post(func() {
			s.working = false
			s.busy.Set(false)
			if root == a.gitRoot() && a.git.Peek() == nil && a.gitError.Peek() == nil {
				a.gitHint = maybeGit
			}
			if err != nil {
				s.blocked = true
				a.notifyError("", loc.SessionRestoreError(err.Error()), "")
			} else if snapshot != nil {
				a.restoreTabs(snapshot, docs)
				if missing != 0 {
					a.notifyWarn("", loc.SessionMissing(strconv.Itoa(missing)))
				}
			}
			// CLI files or Dock selections take focus after restoring
			// other tabs, including the unsaved version of the same file.
			if paths := s.queued; len(paths) > 0 {
				s.queued = nil
				for _, path := range paths {
					a.openPath(path)
				}
			}
			if tasks := s.queuedTasks; len(tasks) > 0 {
				s.queuedTasks = nil
				a.openCLITasks(tasks)
			}
		})
	}()
}

// Explicitly changing folders still asks before discarding edits. Once the
// guard accepts, only the layout and disk-backed tabs follow the old folder.
func (a *app) leaveSession() {
	s := &a.session
	if a.sessionEnabled() && !s.blocked {
		if snap := a.captureSession(true); snap != nil {
			a.writeSession(snap, nil)
		}
	}
}

// requestCloseWindow always prompts when the window holds unsaved changes,
// then persists a clean session snapshot (omitting discarded drafts) before
// invoking closeWindow.
func (a *app) requestCloseWindow(closeWindow func()) {
	if a.session.working {
		return
	}
	a.guard(nil, func() {
		a.finishSessionClean(closeWindow)
	})
}

func (a *app) finishSessionClean(closeWindow func()) {
	s := &a.session
	if s.working {
		return
	}
	if !a.sessionEnabled() || s.blocked {
		closeWindow()
		return
	}
	snap := a.captureSession(true)
	if snap == nil || a.files.busy {
		a.notifyWarn("", loc.SavingBusy())
		return
	}
	s.working, s.closing = true, true
	s.busy.Set(true)
	a.writeSession(snap, func(err error) {
		if err != nil {
			a.notifyError("", loc.SessionError(err.Error()), "")
		}
		closeWindow()
	})
}

func (a *app) finishSession(closeWindow func()) {
	s := &a.session
	if s.working {
		return
	}
	if !a.sessionEnabled() || s.blocked {
		a.guard(nil, closeWindow)
		return
	}
	snap := a.captureSession(false)
	if snap == nil || a.files.busy {
		a.notifyWarn("", loc.SavingBusy())
		return
	}
	s.working, s.closing = true, true
	s.busy.Set(true)
	a.writeSession(snap, func(err error) {
		if err == nil {
			closeWindow()
			return
		}
		s.working, s.closing = false, false
		s.busy.Set(false)
		a.notifyError("", loc.SessionError(err.Error()), "")
		// Disk full or a read-only config directory must never silently
		// discard edits, or trap the user in a window that can't close.
		a.guard(nil, closeWindow)
	})
}
