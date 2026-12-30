package app

import (
	"errors"
	"maps"
	"slices"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"

	"mte/internal/loc"
	"mte/internal/settings"
)

// The zero hotkey means unassigned. Each stroke has its own modifiers.
type hotkey struct {
	first, second ui.KeyShortcut
}

func keyOf(mods ui.Modifiers, key ui.Key) hotkey {
	return hotkey{first: ui.KeyShortcut{Mods: mods, Key: key}}
}

// MyGo handles these keys but does not provide menu labels for them yet.
var extraKeyNames = map[ui.Key]string{
	ui.KeyBackquote: "`", ui.KeyBackslash: "\\", ui.KeyBracketLeft: "[", ui.KeyBracketRight: "]",
	ui.KeyQuote: "'", ui.KeySemicolon: ";", ui.KeyInsert: "Insert", ui.KeyContextMenu: "Menu",
}

func strokeName(k ui.KeyShortcut, display bool) string {
	name := extraKeyNames[k.Key]
	if name != "" {
		k.Key = ui.KeyA
	}
	var s string
	if display {
		s = k.String()
	} else {
		s = k.Accelerator()
	}
	if name != "" {
		return strings.TrimSuffix(s, "A") + name
	}
	return s
}

func (h hotkey) format(display bool) string {
	s := strokeName(h.first, display)
	if !h.second.IsZero() {
		s += " " + strokeName(h.second, display)
	}
	return s
}

func (h hotkey) String() string      { return h.format(true) }
func (h hotkey) accelerator() string { return h.format(false) }

func parseStroke(s string) (ui.KeyShortcut, bool) {
	prefix := s[:strings.LastIndexByte(s, '+')+1]
	var mods ui.Modifiers
	for _, mod := range strings.FieldsFunc(prefix, func(r rune) bool { return r == '+' }) {
		switch strings.ToLower(mod) {
		case "ctrl":
			mods |= ui.Ctrl
		case "super", "cmd":
			mods |= ui.Super
		case "shift":
			mods |= ui.Shift
		case "alt":
			mods |= ui.Alt
		default:
			return ui.KeyShortcut{}, false
		}
	}
	for k := ui.KeyEnter; k <= ui.KeyZ; k++ {
		stroke := ui.KeyShortcut{Key: k}
		if name := strokeName(stroke, false); name != "" && strings.EqualFold(s[len(prefix):], name) {
			stroke.Mods = mods
			return stroke, true
		}
	}
	return ui.KeyShortcut{}, false
}

func parseHotkey(s string) (hotkey, bool) {
	first, second, chord := strings.Cut(s, " ")
	k, ok := parseStroke(first)
	h := hotkey{first: k}
	if ok && chord {
		h.second, ok = parseStroke(second)
	}
	return h, ok
}

type keySpec struct {
	id, group, title, when, aliases string
	defaults                        []hotkey
}

type keyRow struct {
	id, group, title, when, aliases string
	index                           int
	binding                         hotkey
	modified                        bool
}

func allKeySpecs() []keySpec {
	return slices.Concat(workbenchKeySpecs(), editorKeySpecs(), scopedKeySpecs(), gitLineKeySpecs(), mergeKeySpecs())
}

type keyTable map[string][]hotkey

type keymapState struct {
	open, recording *ui.Signal[bool]
	version         *ui.Signal[int]
	defaults        keyTable
	current         keyTable
	global          map[hotkey]string
	globalPrefixes  map[ui.KeyShortcut]bool
	editorPrefixes  map[ui.KeyShortcut]bool
	chords          map[hotkey]editor.Command
	editorKeys      editorBindingSet
	overrides       settings.Keybindings
	loadErr         error
	prefix          *ui.Signal[ui.KeyShortcut]
	cancel          func()
	diff            *document
}

func newKeymap(store settings.Store) *keymapState {
	k := &keymapState{open: ui.NewSignal(false), recording: ui.NewSignal(false), version: ui.NewSignal(0),
		prefix: ui.NewSignal(ui.KeyShortcut{}), defaults: make(keyTable)}
	for _, spec := range allKeySpecs() {
		k.defaults[spec.id] = spec.defaults
	}
	k.loadFromStore(store)
	return k
}

func (k *keymapState) loadFromStore(store settings.Store) {
	k.overrides, k.loadErr = store.LoadKeybindings()
	keys := maps.Clone(k.defaults)
	for id, names := range k.overrides {
		if _, ok := k.defaults[id]; !ok {
			continue
		}
		if names == nil {
			k.loadErr = errors.New(loc.KeyInvalidFile())
			break
		}
		list := make([]hotkey, len(names))
		for i, name := range names {
			h, ok := parseHotkey(name)
			if !ok || !validBinding(id, h) {
				k.loadErr = errors.New(loc.KeyInvalidFile())
				break
			}
			list[i] = h
		}
		keys[id] = list
	}
	if k.loadErr != nil {
		keys = maps.Clone(k.defaults)
	}
	k.current = keys
	k.indexBindings()
}

func (a *app) reloadKeybindings(store settings.Store) {
	if a.keys == nil {
		return
	}
	a.keys.loadFromStore(store)
	a.refreshEditorKeys()
	a.keys.version.Set(a.keys.version.Peek() + 1)
}

func (k *keymapState) peek(id string) []hotkey { return k.current[id] }
func (k *keymapState) get(id string) []hotkey {
	k.version.Get()
	return k.peek(id)
}
func (k *keymapState) text(id string) string {
	if keys := k.get(id); len(keys) > 0 {
		return keys[0].String()
	}
	return ""
}

func (k *keymapState) hint(label, id string) func() string {
	return func() string {
		if keys := k.text(id); keys != "" {
			return label + "  " + keys
		}
		return label
	}
}

func (a *app) keyRows() []keyRow {
	k := a.keys
	k.version.Get()
	var rows []keyRow
	for _, spec := range allKeySpecs() {
		bindings := k.peek(spec.id)
		r := keyRow{id: spec.id, group: spec.group, title: spec.title, when: spec.when, aliases: spec.aliases, index: -1,
			modified: !slices.Equal(bindings, spec.defaults)}
		if len(bindings) == 0 {
			rows = append(rows, r)
		}
		for i, h := range bindings {
			r.index, r.binding = i, h
			rows = append(rows, r)
		}
	}
	return rows
}

func sameKeyScope(left, right string) bool {
	x, _, _ := strings.Cut(left, ".")
	y, _, _ := strings.Cut(right, ".")
	if x == "search" && y == "search" {
		// Input-only and tree-only commands can share a stroke (Cmd+Down
		// on macOS). Search toggles apply in either context.
		return searchKeyScope(left)&searchKeyScope(right) != 0
	}
	if isGitLineKey(left) && y == "editor" || isGitLineKey(right) && x == "editor" {
		return true
	}
	if x == "mergeEditor" || y == "mergeEditor" {
		return x == y
	}
	if x == y || x == "workbench" || y == "workbench" {
		return true
	}
	if y == "find" {
		right, x = left, y
	}
	return x == "find" && (right == "editor.find" || right == "editor.findReplace" ||
		right == "editor.findInSelection" || right == "editor.findNext" || right == "editor.findPrevious")
}

// Single strokes shadow all chords that share their prefix.
func (h hotkey) conflicts(other hotkey) bool {
	return h.first == other.first && (h.second.IsZero() || other.second.IsZero() || h.second == other.second)
}

func (a *app) keyConflict(row keyRow, next hotkey) string {
	if next.first.IsZero() || row.index >= 0 && row.binding == next {
		return ""
	}
	for _, other := range a.keyRows() {
		if (other.id == row.id && other.index == row.index) || !sameKeyScope(row.id, other.id) {
			continue
		}
		if other.binding.conflicts(next) {
			return other.title
		}
	}
	return ""
}

func validBinding(id string, h hotkey) bool {
	if strokeName(h.first, false) == "" || !h.second.IsZero() && strokeName(h.second, false) == "" {
		return false
	}
	if h.first.Mods&^ui.Shift != 0 || (h.first.Key >= ui.KeyF1 && h.first.Key <= ui.KeyF12) {
		return true
	}
	if strings.HasPrefix(id, "workbench.") || strings.HasPrefix(id, "terminal.") {
		return false
	}
	// Never take the first character of ordinary typing as a command.
	switch h.first.Key {
	case ui.KeyEnter, ui.KeyEscape, ui.KeyTab, ui.KeyDelete, ui.KeyBackspace, ui.KeyInsert, ui.KeyLeft, ui.KeyRight, ui.KeyUp, ui.KeyDown, ui.KeyHome, ui.KeyEnd, ui.KeyPageUp, ui.KeyPageDown:
		return true
	}
	return false
}

func (a *app) changeKey(row keyRow, next hotkey) error {
	list := slices.Clone(a.keys.peek(row.id))
	if row.index >= len(list) || row.index < -1 {
		return errors.New(loc.CmdUnavailable())
	}
	if next.first.IsZero() {
		if row.index < 0 {
			return nil
		}
		list = slices.Delete(list, row.index, row.index+1)
	} else {
		if !validBinding(row.id, next) {
			return errors.New(loc.KeyInvalid())
		}
		if conflict := a.keyConflict(row, next); conflict != "" {
			return errors.New(loc.KeyConflict(conflict))
		}
		if row.index < 0 {
			list = append(list, next)
		} else {
			list[row.index] = next
		}
	}
	return a.applyKeys(row.id, list)
}

func (a *app) resetKey(row keyRow) error {
	rows := a.keyRows()
	for _, h := range a.keys.defaults[row.id] {
		for _, other := range rows {
			if other.id == row.id || !other.modified || !sameKeyScope(row.id, other.id) {
				continue
			}
			if other.binding.conflicts(h) {
				return errors.New(loc.KeyConflict(other.title))
			}
		}
	}
	return a.applyKeys(row.id, a.keys.defaults[row.id])
}

func (a *app) applyKeys(id string, list []hotkey) error {
	k := a.keys
	if k.loadErr != nil {
		return k.loadErr
	}
	defaults, ok := k.defaults[id]
	if !ok {
		return errors.New(loc.CmdUnavailable())
	}
	if slices.Equal(k.peek(id), list) {
		return nil
	}
	overrides := maps.Clone(k.overrides)
	if slices.Equal(list, defaults) {
		delete(overrides, id)
	} else {
		names := make([]string, len(list))
		for i, h := range list {
			names[i] = h.accelerator()
		}
		overrides[id] = names
	}
	k.current[id] = list
	k.indexBindings()
	k.overrides = overrides
	a.refreshEditorKeys()
	k.version.Set(k.version.Peek() + 1)
	if a.manager != nil {
		a.manager.syncKeymap(a, id, list, overrides)
	}
	// Share the ordered settings queue so quitting also flushes the last edit.
	p := a.prefs
	if p.store.Dir != "" {
		c := ui.Current()
		if a.manager != nil {
			p.pending = a.manager.enqueueConfigWrite(func() error {
				return p.store.SaveKeybindings(overrides)
			}, func(err error) {
				if err != nil {
					c.Post(func() { a.notifyError("", loc.SettingsSaveError(err.Error()), "") })
				}
			})
			return nil
		}
		prev, done := p.pending, make(chan struct{})
		p.pending = done
		go func() {
			if prev != nil {
				<-prev
			}
			err := p.store.SaveKeybindings(overrides)
			close(done)
			if err != nil {
				c.Post(func() { a.notifyError("", loc.SettingsSaveError(err.Error()), "") })
			}
		}()
	}
	return nil
}

func (a *app) applyRemoteKeymap(id string, list []hotkey, overrides settings.Keybindings) {
	k := a.keys
	if k.loadErr != nil {
		return
	}
	if _, ok := k.defaults[id]; !ok {
		return
	}
	k.current[id] = list
	k.indexBindings()
	k.overrides = overrides
	a.refreshEditorKeys()
	k.version.Set(k.version.Peek() + 1)
}
