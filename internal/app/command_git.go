package app

import (
	"errors"
	"path/filepath"
	"strings"

	"github.com/egoist/mygo/ui/editor"

	"mte/internal/gitview"
	"mte/internal/loc"
	"mte/internal/pathutil"
)

func (a *app) gitCommands(cmds *commandList, d *document) {
	root := a.gitRoot()
	if root == "" {
		return
	}
	diff := d != nil && d.diff != nil
	if diff {
		layout := a.diffUI.layout

		if d.diff.Layout == editor.DiffSplit {
			cmds.add(loc.CmdDiff(), loc.CmdInline(), "diff inline unified", "", func() { layout.Set(int(editor.DiffUnified)) })
		} else {
			cmds.add(loc.CmdDiff(), loc.CmdSideBySide(), "diff split side by side", "", func() { layout.Set(int(editor.DiffSplit)) })
		}
		if d.commit == nil && d.change.Status != "D" && pathutil.Same(d.path, filepath.Join(root, d.change.Path)) {
			cmds.add(loc.CmdDiff(), loc.GitOpenWorkingFile(), "open working file", "", func() { a.openChangeFile(d.change) })
		}
	}
	if a.scm.running.Get() != "" || a.scm.dialogOpen() || a.files.busy {
		return
	}
	add := func(title, aliases string, run func()) {
		cmds.add("Git", title, aliases, "", run)
	}
	if diff && d.commit == nil {
		cmds.add(loc.CmdDiff(), loc.GitRefreshDiff(), "git refresh diff", "", a.readGit)
	} else {
		add(loc.CmdRefreshStatus(), "refresh status", a.refreshGit)
	}
	g := a.git.Get()
	if g == nil {
		if root == a.root.Peek() && errors.Is(a.gitError.Get(), gitview.ErrNotRepository) {
			add(loc.GitInitRepository(), "init repository", a.initGit)
		}
		return
	}
	add(loc.GitViewHistory(), "history timeline graph 分支图 时间线", a.showGitHistory)
	add(loc.GitFetch(), "fetch", a.fetchGit)
	if !g.Subfolder && !a.hasGitChanges() {
		add(loc.GitSwitchBranch(), "checkout switch branch", a.chooseBranch)
		add(loc.GitCreateBranch(), "create new branch", func() { a.scm.creating.Set(true) })
		if g.Upstream != "" {
			add(loc.GitPull(), "pull", a.pullGit)
			add(loc.GitSyncChanges(), "sync changes", a.syncGit)
		}
	}
	if g.Upstream != "" {
		add(loc.GitPush(), "push", a.pushGit)
	} else if !g.Detached && !g.Unborn {
		add(loc.GitPublishBranch(), "publish branch push", a.pushGit)
	}

	groups := groupChanges(g)
	staged, work := groups[indexChanges], groups[workChanges]
	if len(staged) > 0 {
		add(loc.GitUnstageAll(), "unstage all changes", func() { a.unstage(staged) })
	}
	canStageAll := len(work) > 0 && a.unsavedGitFile(work) == nil
	if canStageAll {
		add(loc.GitStageAll(), "stage all changes", func() { a.stage(work) })
		add(loc.GitDiscardAll(), "discard all changes", func() { a.discard(work) })
	}
	if (len(staged) > 0 || canStageAll) && len(groups[conflicts]) == 0 && strings.TrimSpace(a.scm.draft.Get()) != "" {
		cmds.add("Git", loc.GitCommit(), "commit", a.keys.text("git.commit"), a.commit)
	}
	// A historical path or file comparison can also name an unrelated change on disk.
	if d == nil || d.commit != nil || d.isFileCompare() || d.isUntitled() {
		return
	}
	line := func(title, aliases, id string, run func()) {
		cmds.add("Git", title, aliases, a.keys.text(id), run)
	}
	if d.gitEdit != nil && !d.showingPreview() {
		if d.gitEdit.conflicts != nil {
			d.gitEdit.conflictCommands(add)
		} else {
			d.gitEdit.lineCommands(line)
		}
	}
	if diff && canPatchDiff(d) && d.diff.ActiveSide() == editor.DiffNew {
		if d.change.Staged {
			line(loc.GitUnstageLines(), "unstage selected ranges", unstageRanges, func() { a.runGitLineKey(d, unstageRanges) })
		} else {
			line(loc.GitStageLines(), "stage selected ranges", stageRanges, func() { a.runGitLineKey(d, stageRanges) })
			line(loc.GitRevertLines(), "revert selected ranges", revertRanges, func() { a.runGitLineKey(d, revertRanges) })
		}
	}
	// A single file can have both staged and unstaged changes. Actions in a
	// comparison affect only its visible side, as the diff toolbar does.
	path := filepath.ToSlash(a.gitRelative(d.path))
	folded := pathutil.Fold(path)
	for _, ch := range g.Changes {
		if ch.Path != path && (pathutil.Fold(ch.Path) != folded ||
			!pathutil.Same(d.path, filepath.Join(root, ch.Path))) {
			continue
		}
		if (!diff && !d.isGitPreview()) || ch.Staged != d.change.Staged {
			if ch.Staged {
				add(loc.CmdOpenStaged(), "open staged changes diff", func() { a.openDiff(ch) })
			} else if d.image == nil || d.isGitPreview() {
				add(loc.GitOpenChanges(), "open changes diff 查看差异", func() { a.openDiff(ch) })
			}
			if diff || d.isGitPreview() {
				continue
			}
		}
		one := []gitview.Change{ch}
		if ch.Status == "U" && a.prefs.get(mergeActions, workspaceScope) == "true" {
			add(loc.GitResolveFile(), "merge conflict", func() { a.openConflict(ch) })
		}
		switch {
		case ch.Staged:
			add(loc.GitUnstageChanges(), "unstage changes", func() { a.unstage(one) })
		case a.unsavedGitFile(one) == nil:
			add(loc.GitStageChanges(), "stage changes", func() { a.stage(one) })
			if ch.Status != "U" {
				add(loc.GitDiscardChanges(), "discard changes", func() { a.discard(one) })
			}
		}
	}
}
