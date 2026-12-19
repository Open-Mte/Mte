package app

import (
	"path/filepath"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"

	"mte/internal/gitview"
	"mte/internal/loc"
	"mte/internal/pathutil"
)

const (
	stageRanges   = "git.stageSelectedRanges"
	unstageRanges = "git.unstageSelectedRanges"
	revertRanges  = "git.revertSelectedRanges"
)

func isGitLineKey(id string) bool {
	return id == stageRanges || id == unstageRanges || id == revertRanges
}

func gitLineKeySpecs() []keySpec {
	spec := func(id, title, when, aliases string, mods ui.Modifiers, key ui.Key) keySpec {
		h := keyOf(ui.Cmd, ui.KeyK)
		h.second = ui.KeyShortcut{Mods: mods, Key: key}
		return keySpec{id: id, group: "Git", title: title, when: when, aliases: aliases, defaults: []hotkey{h}}
	}
	return []keySpec{
		spec(stageRanges, loc.GitStageLines(), loc.KeyGitWorking(), "stage selected ranges", ui.Cmd|ui.Alt, ui.KeyS),
		spec(unstageRanges, loc.GitUnstageLines(), loc.KeyGitStaged(), "unstage selected ranges", ui.Cmd, ui.KeyN),
		spec(revertRanges, loc.GitRevertLines(), loc.KeyGitWorking(), "revert selected ranges", ui.Cmd, ui.KeyR),
	}
}

func canPatchDiff(d *document) bool {
	diff := d.diff
	return diff != nil && d.commit == nil && (gitview.CanUnstageHunks(d.change) || d.change.Status == "M") &&
		gitview.CanCompareLines(diff.Old.Len(), diff.Old.LineCount()) &&
		gitview.CanCompareLines(diff.New.Len(), diff.New.LineCount())
}

// Only an editor gets these chords. Resolve the target on the second
// stroke so switching panes cannot act on an old diff or on the left side.
func (a *app) gitLineKey(e ui.KeyEvent, stroke ui.KeyShortcut) bool {
	k := a.keys
	h := hotkey{first: stroke}
	if first := k.prefix.Peek(); !first.IsZero() {
		h = hotkey{first: first, second: stroke}
	}
	for _, id := range []string{stageRanges, unstageRanges, revertRanges} {
		for _, binding := range k.peek(id) {
			if binding != h {
				continue
			}
			d := a.current()
			if d == nil || !a.canRunMenu(false) || a.scm.running.Peek() != "" || a.files.busy {
				return false
			}
			if d.diff != nil {
				if !canPatchDiff(d) || d.diff.BarOpen() || d.diff.ActiveSide() != editor.DiffNew || d.change.Staged != (id == unstageRanges) {
					return false
				}
			} else if id == unstageRanges || d.gitEdit == nil || d.edit == nil || !d.edit.Focused() || d.gitEdit.change.Status != "M" {
				return false
			}
			if !e.Repeat {
				a.endChord()
				a.runGitLineKey(d, id)
			}
			return true
		}
	}
	return false
}

func (a *app) runGitLineKey(d *document, id string) {
	if a.current() != d {
		return
	}
	if d.diff == nil {
		if d.gitEdit != nil && d.edit != nil && id != unstageRanges {
			d.gitEdit.applySelection(id, d.edit.Selection())
		}
		return
	}
	diff := d.diff
	if !canPatchDiff(d) || diff.ActiveSide() != editor.DiffNew {
		return
	}
	r, ok := diff.SelectedLines()
	if !ok {
		line := diff.CursorPos().Line
		r = editor.DiffLineRange{Side: editor.DiffNew, Start: line, End: line}
	}
	if r.Side == editor.DiffNew {
		a.applyDiffLines(d, id, gitview.SelectedLines(diff.Hunks(), r.Start, r.End+1))
	}
}

func (a *app) applyDiffLines(d *document, id string, hunks []editor.DiffHunk) {
	root := a.gitRoot()
	if !canPatchDiff(d) || d.change.Staged != (id == unstageRanges) ||
		!pathutil.Same(d.path, filepath.Join(root, d.change.Path)) {
		return
	}
	before, after := snapshotBytes(d.diff.Old.Snapshot()), snapshotBytes(d.diff.New.Snapshot())
	if id == revertRanges {
		a.revertLines(d, before, after, hunks)
	} else {
		a.stageLines(root, d.change, before, after, hunks)
	}
}
