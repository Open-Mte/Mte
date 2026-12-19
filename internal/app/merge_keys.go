package app

import (
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"

	"mte/internal/loc"
)

const (
	mergeCompleteID = "mergeEditor.acceptMerge"
	mergeSwitchID   = "mergeEditor.toggleBetweenInputs"
)

func mergeKeySpecs() []keySpec {
	group := loc.MergeEditor()
	return []keySpec{
		{id: mergeCompleteID, group: group, when: group, title: loc.MergeComplete(), aliases: "complete merge", defaults: []hotkey{keyOf(ui.Cmd, ui.KeyEnter)}},
		{id: mergeSwitchID, group: group, when: group, title: loc.MergeSwitchInputs(), aliases: "toggle between merge editor inputs", defaults: []hotkey{keyOf(ui.Cmd|ui.Shift, ui.KeyT)}},
	}
}

func (m *mergeEditor) toggleInputs() {
	if m.left.FocusWithin() {
		m.right.Focus()
	} else {
		m.left.Focus()
	}
}

func (m *mergeEditor) commands(a *app, cmds *commandList) {
	for _, spec := range mergeKeySpecs() {
		run := m.toggleInputs
		if spec.id == mergeCompleteID {
			if m.blocked() {
				continue
			}
			run = m.complete
		}
		cmds.add(spec.group, spec.title, spec.aliases, a.keys.text(spec.id), run)
	}
	cmds.add(loc.MergeEditor(), loc.MergeReturn(), "open result in text editor", "", func() {
		if m.g != nil {
			m.g.doc.merge.Set(nil)
		}
	})
}

// Scoped bindings take precedence over Reopen Closed Editor and Insert
// Line Below, but only in the three merge panes. A remap must release the
// old stroke for the workbench or native editor again.
func (m *mergeEditor) key(e ui.KeyEvent) bool {
	if m.g == nil {
		return false
	}
	a := m.g.a
	if !a.canRunMenu(false) {
		return false
	}
	h := keyOf(e.Mods, e.Key)
	first := a.keys.prefix.Peek()
	if !first.IsZero() {
		h = hotkey{first: first, second: h.first}
	}
	for _, id := range []string{mergeCompleteID, mergeSwitchID} {
		for _, binding := range a.keys.peek(id) {
			if h == binding {
				return a.scopedKey(e, map[string]func(){mergeCompleteID: m.complete, mergeSwitchID: m.toggleInputs})
			}
			if first.IsZero() && binding.first == h.first && !binding.second.IsZero() {
				if !e.Repeat {
					a.startChord(h.first)
				}
				return true
			}
		}
	}
	// Editor chords issued in a read-only input must never edit Result.
	if !first.IsZero() {
		if cmd, ok := a.keys.chords[h]; ok {
			for _, st := range []*editor.State{m.incoming, m.current, m.base} {
				if st != nil && st.Focused() {
					if !e.Repeat {
						a.endChord()
						st.Run(cmd)
					}
					return true
				}
			}
		}
	}
	return a.editorChord(e)
}

func (a *app) mergeOwnsKey(h hotkey) bool {
	if a.currentView().merge != nil {
		for _, id := range []string{mergeCompleteID, mergeSwitchID} {
			for _, binding := range a.keys.peek(id) {
				if binding.conflicts(h) {
					return true
				}
			}
		}
	}
	return false
}
