package app

import (
	"runtime"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"

	"mte/internal/loc"
)

func editorKeyID(cmd editor.Command) string { return "editor." + cmd.String() }

var nativeEditorKeys = editor.DefaultBindings()

func editorHotkey(b editor.Binding) hotkey {
	return hotkey{
		first:  ui.KeyShortcut{Mods: b.Mods, Key: b.Key},
		second: ui.KeyShortcut{Mods: b.ThenMods, Key: b.ThenKey},
	}
}

func reservedEditorKey(h hotkey) bool {
	// The workbench reserves these for Source Control and Replace in Files,
	// and Alt+Left/Right on Windows for Go Back and Go Forward.
	return h == keyOf(ui.Cmd|ui.Shift, ui.KeyG) || h == keyOf(ui.Cmd|ui.Shift, ui.KeyH) ||
		runtime.GOOS == "windows" && (h == keyOf(ui.Alt, ui.KeyLeft) || h == keyOf(ui.Alt, ui.KeyRight))
}

func editorKeySpecs() []keySpec {
	defaults := make(map[editor.Command][]hotkey)
	for _, b := range nativeEditorKeys {
		h := editorHotkey(b)
		if reservedEditorKey(h) {
			continue
		}
		defaults[b.Command] = append(defaults[b.Command], h)
	}
	var specs []keySpec
	visitEditorCommands(nil, func(group, title string, cmd editor.Command, names string) {
		specs = append(specs, keySpec{id: editorKeyID(cmd), group: group, title: title,
			when: loc.KeyEditor(), aliases: names, defaults: defaults[cmd]})
	})
	return specs
}

// The bindings are immutable until the next keymap change. All open
// documents and split views share the same two slices.
type editorBindingSet struct {
	text, diff []editor.Binding
}

func (k *keymapState) indexEditorKeys() {
	bindings := make([]editor.Binding, 0, len(nativeEditorKeys))
	active := make(map[hotkey]bool, len(nativeEditorKeys))
	for cmd := editor.NoCommand + 1; cmd <= editor.ToggleLineNumbers; cmd++ {
		for _, h := range k.peek(editorKeyID(cmd)) {
			bindings = append(bindings, editor.Binding{Mods: h.first.Mods, Key: h.first.Key,
				ThenMods: h.second.Mods, ThenKey: h.second.Key, Command: cmd})
			active[h] = true
			active[hotkey{first: h.first}] = true
		}
	}
	// MyGo falls back to its native bindings for both strokes. Mask removed
	// keys, including a chord's first stroke when its last binding is gone.
	for _, b := range nativeEditorKeys {
		h := editorHotkey(b)
		if active[h] {
			continue
		}
		b.Command = editor.NoCommand
		if !active[hotkey{first: h.first}] {
			b.ThenMods, b.ThenKey = 0, 0
		}
		bindings = append(bindings, b)
	}
	k.editorKeys.text = bindings
	// The two sides of DiffView get keys before their parent. Let shared
	// chord prefixes reach the workbench's chord handler on the parent.
	var reserved []editor.Binding
	for prefix := range k.editorPrefixes {
		reserved = append(reserved, editor.Binding{Mods: prefix.Mods, Key: prefix.Key, Command: editor.NoCommand})
	}
	k.editorKeys.diff = append(reserved, bindings...)
}

func (a *app) refreshEditorKeys() {
	for d := range a.tabs.views {
		if d.edit != nil {
			d.edit.Bindings = a.keys.editorKeys.text
		}
		if d.diff != nil {
			d.diff.Bindings = a.keys.editorKeys.diff
		}
	}
}

// During a shared chord the second stroke belongs to the workbench, even
// when the focused diff side would normally consume it as a single key.
var blockedDiffKeys = func() []editor.Binding {
	blocked := make([]editor.Binding, 0, len(nativeEditorKeys))
	for _, b := range nativeEditorKeys {
		blocked = append(blocked, editor.Binding{Mods: b.Mods, Key: b.Key, Command: editor.NoCommand})
	}
	return blocked
}()

func (a *app) setDiffChord(d *document, active bool) {
	if d == nil || d.diff == nil {
		return
	}
	if active {
		d.diff.Bindings = blockedDiffKeys
	} else {
		d.diff.Bindings = a.keys.editorKeys.diff
	}
}
