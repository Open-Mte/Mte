package main

import (
	"path/filepath"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"mte/internal/loc"
	"mte/internal/workspace"
)

type createDraft struct {
	parent        string
	folder        bool
	name, problem *ui.Signal[string]
	saving        *ui.Signal[bool]
}

func createLabel(folder bool) string {
	if folder {
		return loc.FilesNewFolder()
	}
	return loc.FilesNewFile()
}

func (t *treeActions) startCreate(parent string, folder bool) {
	if !t.tree.Valid() || t.app.root.Peek() != t.root || t.app.files.busy {
		return
	}
	t.app.stopLoad()
	t.renaming.Set("")
	t.selected.Set("")
	t.creating.Set(&createDraft{
		parent: parent, folder: folder, name: ui.NewSignal(""), problem: ui.NewSignal(""), saving: ui.NewSignal(false),
	})
}

func (t *treeActions) createInput(lookup func(string) workspace.Entry) {
	ui.DynamicOn(t.creating.Get, func(d *createDraft) {
		if d == nil {
			return
		}
		ui.DynamicOn(d.name.Get, func(name string) {
			if d.folder {
				folderMark(name, func() bool { return false })
			} else {
				fileMark(name)
			}
		})
		invalid := func() bool { return d.problem.Get() != "" }
		input := ui.TextInputBase(d.name).ReadOnly(d.saving)
		input.Label(createLabel(d.folder)).Error(d.problem).FocusRing(false).
			Style(treeNameInput, s.When(invalid, s.BorderColor(red)))
		input.OnShortcut(0, ui.KeyEscape, func() {
			if !d.saving.Peek() {
				t.creating.Set(nil)
				t.selected.Set(d.parent)
				t.tree.Focus()
			}
		})
		input.OnFocus(func(on bool) {
			if !on {
				t.finishCreate(d, false)
			}
		})
		input.OnChange(func() {
			// Give immediate feedback from the tree. The exclusive write
			// still checks the actual disk on submit, even after a warning.
			name := d.name.Peek()
			if filepath.IsLocal(name) && lookup(filepath.Join(d.parent, name)).Path != "" {
				d.problem.Set(loc.FilesDuplicateName())
			} else {
				d.problem.Set("")
			}
		}).OnSubmit(func() { t.finishCreate(d, true) }).Focus()
		ui.Show(invalid, func() {
			ui.AttachTo(input.Element, ui.Placement{MatchWidth: true}, func(panel ui.Element) {
				panel.Style(s.Background(themed("#fef2f2", "#5a1d1d")), s.BorderWidth(1), s.BorderColor(red), s.Padding(4, 6))
				ui.Text(d.problem).Role(ui.RoleAlert).Style(s.FontSize(12), s.TextColor(bright))
			})
		})
	})
}

func (t *treeActions) finishCreate(d *createDraft, enter bool) {
	a := t.app
	if t.creating.Peek() != d || d.saving.Peek() || !t.tree.Valid() || t.root != a.root.Peek() {
		return
	}
	name := d.name.Peek()
	empty := strings.TrimSpace(name) == ""
	if !enter && (empty || d.problem.Peek() != "") {
		t.creating.Set(nil)
		return
	}
	if empty {
		d.problem.Set(loc.FilesEmptyName())
		return
	}
	if a.files.busy {
		d.problem.Set(loc.FileBusy())
		return
	}
	d.saving.Set(true)
	t.runChange(func() (string, error) {
		return workspace.Create(t.root, d.parent, name, d.folder)
	}, func(path string, err error) {
		if t.creating.Peek() != d || !t.tree.Valid() {
			return
		}
		if err != nil {
			d.saving.Set(false)
			if t.tree.FocusWithin() {
				d.problem.Set(err.Error())
			} else {
				t.creating.Set(nil)
				ui.Current().Toast(err.Error())
			}
			return
		}
		t.creating.Set(nil)
		t.created = path
		if !d.folder {
			a.openFile(filepath.Join(t.root, path), 0, 0)
		} else if enter {
			t.tree.Focus()
		}
	})
}
