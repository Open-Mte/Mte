package app

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"mte/internal/gitview"
	"mte/internal/loc"
	"mte/internal/pathutil"
	"mte/internal/workspace"
)

type gitControls struct {
	repositoryControls
	draft, running, runningRoot *ui.Signal[string]
	refreshing                  *ui.Signal[bool]
	input                       ui.Element
	creating                    *ui.Signal[bool]
	prompt                      *ui.Signal[*gitPrompt]
	question                    *ui.Signal[*gitQuestion]
	askpass                     *ui.Signal[*gitAskpassPrompt]
	hideChanges                 *ui.Signal[bool]
	treeView                    *ui.Signal[bool]
	changeSort                  *ui.Signal[changeSort]
	hideTimeline                *ui.Signal[bool]
	allBranches                 *ui.Signal[bool]
	cancelRead                  context.CancelFunc
	readGen                     int
	autoFetchRun                func(context.Context, string, string) error
}

func newGitControls() gitControls {
	return gitControls{
		repositoryControls: newRepositoryControls(),
		draft:              ui.NewSignal(""), running: ui.NewSignal(""), runningRoot: ui.NewSignal(""),
		refreshing: ui.NewSignal(false),
		creating:   ui.NewSignal(false), prompt: ui.NewSignal[*gitPrompt](nil),
		question: ui.NewSignal[*gitQuestion](nil),
		askpass:  ui.NewSignal[*gitAskpassPrompt](nil),
		treeView: ui.NewSignal(false), changeSort: ui.NewSignal(changeSortPath),
		hideChanges: ui.NewSignal(false), hideTimeline: ui.NewSignal(false), allBranches: ui.NewSignal(true),
	}
}

func (s gitControls) busy() bool { return s.running.Get() != "" }

func (s gitControls) animating() bool { return s.busy() || s.refreshing.Get() }

func (s gitControls) busyFor(root, activeRoot string) bool {
	if s.running.Get() != "" {
		r := s.runningRoot.Get()
		return r == "" || r == root
	}
	return s.refreshing.Get() && root == activeRoot
}

func (s gitControls) dialogOpen() bool {
	return s.creating.Peek() || s.prompt.Peek() != nil || s.question.Peek() != nil || s.askpass.Peek() != nil
}

type gitQuestion struct {
	title, message, accept string
	dontRemind             *ui.Signal[bool]
	dontRemindLabel        string
	run                    func()
}

func (a *app) askGit(q gitQuestion) {
	a.askGitAt(a.gitRoot(), q)
}

func (a *app) askGitAt(root string, q gitQuestion) {
	if !a.scm.dialogOpen() && a.scm.running.Peek() == "" && a.hasRepositoryTarget(root) {
		q.run = a.targetGitAction(root, q.run)
		a.scm.question.Set(&q)
	}
}

// A repository may disappear while a menu or confirmation is open. A
// matching relative path in a different repository is never the same action.
func (a *app) selectedGitAction(run func()) func() {
	root := a.gitRoot()
	return func() {
		if root == a.gitRoot() {
			run()
		}
	}
}

func (a *app) targetGitAction(root string, run func()) func() {
	return func() {
		if a.hasRepositoryTarget(root) {
			run()
		}
	}
}

func checkGitTarget(ctx context.Context, workspaceRoot, root string) error {
	if root == workspaceRoot {
		return nil // A workspace can be opened on a subdirectory of a repository.
	}
	if rel, err := filepath.Rel(workspaceRoot, root); err == nil && filepath.IsLocal(rel) {
		// A parent directory of a nested checkout could now be a symlink.
		if err := workspace.CheckEntry(workspaceRoot, workspace.Entry{Path: rel, Dir: true}); err != nil {
			return err
		}
	}
	if !gitview.IsCheckoutRoot(ctx, root) {
		return gitview.ErrNotRepository
	}
	return nil
}

type gitCommand func(context.Context, string) error

// A refresh can supersede another status read, never a write. Keep actions
// disabled until the new index and any changed editor buffers are visible.
func (a *app) runGit(label string, writesFiles bool, run gitCommand, success func()) {
	a.runGitAt(a.gitRoot(), label, writesFiles, run, success)
}

func (a *app) runGitAt(root, label string, writesFiles bool, run gitCommand, success func()) {
	workspaceRoot, c := a.root.Peek(), ui.Current()
	if root == "" || a.scm.running.Peek() != "" {
		return
	}
	if a.files.busy {
		a.notifyWarn("Git", loc.FileBusy())
		return
	}
	if writesFiles {
		for _, d := range a.tabs.Peek() {
			if d.edit != nil && pathInside(d.path, root) && d.saving.Peek() {
				a.notifyWarn("Git", loc.SavingBusy())
				return
			}
		}
		a.stopLoad()
		a.files.busy, a.files.moving = true, root
	}
	if root == a.gitRoot() && a.cancelGit != nil {
		a.cancelGit()
	}
	if a.scm.cancelRead != nil {
		a.scm.cancelRead()
		a.scm.cancelRead = nil
	}
	a.scm.readGen++
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	ctx = a.gitContext(ctx)
	if root != workspaceRoot {
		ctx = gitview.AtRoot(ctx)
	}
	if a.isWorkspaceTrusted(root) {
		ctx = gitview.WithTrusted(ctx)
	}
	ctx = a.gitAskpassContext(c, ctx)
	if root == a.gitRoot() {
		a.cancelGit = cancel
	}
	a.scm.runningRoot.Set(root)
	a.scm.running.Set(label)
	go func() {
		defer cancel()
		targetErr := checkGitTarget(ctx, workspaceRoot, root)
		var status gitview.Status
		err, readErr := targetErr, targetErr
		if targetErr == nil {
			err = run(ctx, root)
		}
		if ctx.Err() == context.DeadlineExceeded {
			err = errors.New(loc.GitTimedOut())
		}
		if targetErr == nil {
			status, readErr = gitview.Read(ctx, root)
		}
		c.Post(func() {
			sameWorkspace := func() bool { return workspaceRoot == a.root.Peek() }
			current := func() bool { return sameWorkspace() && root == a.gitRoot() }
			finish := func() {
				if writesFiles {
					a.files.busy, a.files.moving = false, ""
					a.quick.resetIndex(a.root.Peek())
					// A checkout, pull or restore can replace ignore rules.
					a.scm.rescan()
					a.refresh.Update(func(n int) int { return n + 1 })
				}
				a.scm.running.Set("")
				a.scm.runningRoot.Set("")
				if current() {
					if ctx.Err() == context.DeadlineExceeded {
						a.readGit()
					} else {
						a.showGitStatus(status, readErr)
					}
				} else if sameWorkspace() {
					if readErr == nil {
						a.updateRepositoryRefFor(root, status)
						if sr := a.scm.statusRepo.Peek(); sr != "" && pathutil.Same(root, sr) {
							st := status
							a.scm.statusGit.Set(&st)
						}
					} else {
						a.scm.rescan()
					}
				}
				if err != nil {
					a.showGitErrorToast(c, workspaceRoot, root, label, err, sameWorkspace())
				} else if sameWorkspace() && success != nil {
					success()
				}
			}
			if writesFiles && sameWorkspace() && targetErr == nil {
				a.stopLoad()
				a.refreshGitDocuments(root, finish)
			} else {
				finish()
			}
		})
	}()
}

// readGitOp runs a read-only Git lookup off the main thread without setting
// a.scm.running, so opening branch/tag/stash pickers never dims the sidebar.
func (a *app) readGitOp(root, label string, run gitCommand, done func()) {
	workspaceRoot, c := a.root.Peek(), ui.Current()
	if root == "" || a.scm.running.Peek() != "" {
		return
	}
	if a.scm.cancelRead != nil {
		a.scm.cancelRead()
	}
	a.scm.readGen++
	gen := a.scm.readGen
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	ctx = a.gitContext(ctx)
	if root != workspaceRoot {
		ctx = gitview.AtRoot(ctx)
	}
	if a.isWorkspaceTrusted(root) {
		ctx = gitview.WithTrusted(ctx)
	}
	a.scm.cancelRead = cancel
	go func() {
		defer cancel()
		err := checkGitTarget(ctx, workspaceRoot, root)
		if err == nil {
			err = run(ctx, root)
		}
		if ctx.Err() == context.Canceled {
			return
		}
		if ctx.Err() == context.DeadlineExceeded {
			err = errors.New(loc.GitTimedOut())
		}
		c.Post(func() {
			if gen != a.scm.readGen || workspaceRoot != a.root.Peek() || !a.hasRepositoryTarget(root) {
				return
			}
			if err != nil {
				a.showGitErrorToast(c, workspaceRoot, root, label, err, true)
				return
			}
			if done != nil {
				done()
			}
		})
	}()
}

func (a *app) showGitErrorToast(_ *ui.Context, workspaceRoot, root, label string, err error, sameWorkspace bool) {
	if sameWorkspace && errors.Is(err, gitview.ErrCustomCommands) && a.workspaceTrustEnabled() && !a.isWorkspaceTrusted(root) {
		trustRoot := workspaceRoot
		if trustRoot == "" || a.isWorkspaceTrusted(workspaceRoot) {
			trustRoot = root
		}
		a.notify(notificationRequest{
			Severity:    notificationError,
			Title:       loc.GitActionFailed(label),
			Description: err.Error(),
			Source:      "Git",
			Timeout:     12 * time.Second,
			Actions: []notificationAction{{
				Label:   loc.WorkspaceTrustEnableAction(),
				Primary: true,
				Run: func() {
					a.promptWorkspaceTrust(trustRoot)
				},
			}},
		})
		return
	}
	a.notifyError("Git", loc.GitActionFailed(label), err.Error())
}

func (a *app) hasGitChanges() bool {
	return a.hasGitChangesAt(a.gitRoot())
}

func (a *app) hasGitChangesAt(root string) bool {
	for _, d := range a.tabs.Peek() {
		if d.edit != nil && pathInside(d.path, root) && (d.modified() || d.saving.Peek()) {
			return true
		}
	}
	return false
}

func (a *app) unsavedGitFile(changes []gitview.Change) *document {
	return a.unsavedGitFileAt(a.gitRoot(), changes)
}

func (a *app) unsavedGitFileAt(root string, changes []gitview.Change) *document {
	// Git uses forward slashes on every platform. Fold only for the
	// candidate lookup: a case-sensitive directory can contain both names.
	var dirty map[string][]*document
	for _, d := range a.tabs.Peek() {
		if d.edit != nil && (d.modified() || d.saving.Peek()) {
			if dirty == nil {
				dirty = make(map[string][]*document)
			}
			rel := d.path
			if r, err := filepath.Rel(root, d.path); err == nil && filepath.IsLocal(r) {
				rel = r
			}
			key := pathutil.Fold(filepath.ToSlash(rel))
			dirty[key] = append(dirty[key], d)
		}
	}
	if len(dirty) == 0 {
		return nil
	}
	for _, ch := range changes {
		for _, name := range []string{ch.Path, ch.OldPath} {
			for _, d := range dirty[pathutil.Fold(name)] {
				if pathutil.Same(d.path, filepath.Join(root, name)) {
					return d
				}
			}
		}
	}
	return nil
}

func (a *app) savedForGit(changes []gitview.Change) bool {
	return a.savedForGitAt(a.gitRoot(), changes)
}

func (a *app) savedForGitAt(root string, changes []gitview.Change) bool {
	if d := a.unsavedGitFileAt(root, changes); d != nil {
		a.notifyWarn("Git", loc.GitSaveFirst(d.title()))
		return false
	}
	return true
}

func (a *app) stage(changes []gitview.Change) {
	if len(changes) == 0 {
		return
	}
	run := func() {
		if !a.savedForGit(changes) {
			return
		}
		a.runGit(loc.GitStageChanges(), false, func(ctx context.Context, root string) error {
			return gitview.Stage(ctx, root, changes)
		}, nil)
	}
	if len(changes) == 1 && changes[0].Status == "U" {
		if !a.savedForGit(changes) {
			return
		}
		a.askGit(gitQuestion{title: loc.GitMarkResolved(filepath.Base(changes[0].Path)), message: loc.GitResolvePrompt(),
			accept: loc.GitYes(), run: run})
		return
	}
	run()
}

func (a *app) unstage(changes []gitview.Change) {
	if len(changes) == 0 {
		return
	}
	a.runGit(loc.GitUnstage(), false, func(ctx context.Context, root string) error {
		return gitview.Unstage(ctx, root, changes)
	}, nil)
}

func (a *app) commit() {
	g, draft := a.git.Peek(), a.scm.draft.Peek()
	if g == nil || a.scm.running.Peek() != "" {
		return
	}
	if len(g.Changes) == 0 {
		a.notifyInfo("Git", loc.GitNoChanges())
		return
	}
	if strings.TrimSpace(draft) == "" {
		if a.scm.input.Valid() {
			a.scm.input.Focus()
		}
		a.notifyWarn("Git", loc.GitEnterMessage())
		return
	}
	groups := groupChanges(g)
	if len(groups[conflicts]) > 0 {
		a.notifyWarn("Git", loc.GitResolveBeforeCommit())
		return
	}
	done := func() {
		if a.scm.draft.Peek() == draft {
			a.scm.draft.Set("")
		}
		a.notifySuccess("Git", loc.GitCommittedTo(branchLabel(g)))
	}
	if staged := groups[indexChanges]; len(staged) != 0 {
		a.runGit(loc.GitCommit(), false, onBranch(g, func(ctx context.Context, root string) error {
			return gitview.CommitStaged(ctx, root, draft, staged)
		}), done)
		return
	}
	changes := groups[workChanges]
	if !a.savedForGit(changes) {
		return
	}
	a.askGit(gitQuestion{title: loc.GitStageCommitQuestion(), accept: loc.GitYes(),
		run: func() {
			a.runGit(loc.GitCommit(), false, onBranch(g, func(ctx context.Context, root string) error {
				return gitview.StageAndCommit(ctx, root, draft, changes)
			}), done)
		}})
}

func discardQuestion(tracked, untracked []gitview.Change) gitQuestion {
	var q gitQuestion
	n := len(tracked) + len(untracked)
	switch {
	case len(tracked) == 0:
		q.accept, q.message = loc.FilesMoveToTrash(trashName()), trashRecoveryDetail(n)
		if n == 1 {
			q.title = loc.GitDeleteUntrackedOne(filepath.Base(untracked[0].Path))
		} else {
			q.title = loc.GitDeleteUntrackedMany(n)
		}
	case len(untracked) > 0:
		q.title, q.accept = loc.GitDiscardMany(n), loc.GitDiscardFiles(n)
		q.message = loc.GitRestoreTracked(len(tracked)) + "\n" + loc.GitTrashUntracked(len(untracked), trashName())
	case n == 1:
		name := filepath.Base(tracked[0].Path)
		if tracked[0].Status == "D" {
			q.title, q.accept = loc.GitRestoreOne(name), loc.GitRestoreFile()
		} else {
			q.title, q.accept = loc.GitDiscardOne(name), loc.GitDiscardFile()
		}
	default:
		q.title, q.accept = loc.GitRestoreMany(n), loc.GitRestoreFiles(n)
		for _, ch := range tracked {
			if ch.Status != "D" {
				q.title, q.accept = loc.GitDiscardMany(n), loc.GitDiscardFiles(n)
				q.message = loc.GitDiscardAllWarning()
				break
			}
		}
	}
	return q
}

func (a *app) discard(changes []gitview.Change) {
	if len(changes) == 0 || !a.savedForGit(changes) {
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
		a.runGit(loc.GitDiscardChanges(), true, func(ctx context.Context, root string) error {
			// Never trash a path that has since been staged or replaced by a directory.
			if len(untracked) > 0 {
				g, err := gitview.Read(ctx, root)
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
				if err := gitview.Discard(ctx, root, tracked); err != nil {
					return err
				}
			}
			for _, ch := range untracked {
				if err := workspace.CheckEntry(root, workspace.Entry{Path: filepath.FromSlash(ch.Path)}); err != nil {
					return err
				}
				if err := trash(filepath.Join(root, ch.Path)); err != nil {
					return err
				}
			}
			return nil
		}, nil)
	}
	a.askGit(q)
}
