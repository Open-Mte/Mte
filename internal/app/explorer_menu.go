package app

import (
	"maps"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"unicode/utf8"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/transfer"
	"github.com/egoist/mygo/ui"

	"mte/internal/loc"
	"mte/internal/workspace"
)

func revealLabel() string {
	reveal, _ := fileManagerLabels(runtime.GOOS)
	return reveal
}

func trashName() string {
	_, trash := fileManagerLabels(runtime.GOOS)
	return trash
}

func fileManagerLabels(goos string) (reveal, trash string) {
	switch goos {
	case "darwin":
		return loc.FilesRevealFinder(), loc.FilesTrash()
	case "windows":
		return loc.FilesRevealExplorer(), loc.FilesRecycleBin()
	default:
		return loc.FilesRevealManager(), loc.FilesLinuxTrash()
	}
}

// One set of actions per mounted tree. An empty path denotes the blank
// area below the rows, which can receive a paste but cannot be moved.
type treeActions struct {
	app                *app
	root               string
	tree               *ui.TreeElement[workspace.Entry, string]
	selected, renaming *ui.Signal[string]
	creating           *ui.Signal[*createDraft]
	created            string
	deleting           workspace.Entry
}

func (t *treeActions) menu(e workspace.Entry) func(*ui.Menu) {
	return func(m *ui.Menu) {
		item := e.Path != ""
		paste := t.clipboard().Path != ""
		if e.Dir {
			m.Item(loc.FilesNewFileMenu()).Disabled(t.app.files.busy).OnClick(func() { t.startCreate(e.Path, false) })
			m.Item(loc.FilesNewFolderMenu()).Disabled(t.app.files.busy).OnClick(func() { t.startCreate(e.Path, true) })
			m.Item(loc.OpenInTerminal()).OnClick(func() { t.app.openTerminal(filepath.Join(t.root, e.Path), false) })
			t.app.scopedMenuItem(m, loc.SearchInFolder(), "explorer.findInFolder").OnClick(func() { t.app.findInFolder(e.Path) })
			m.Separator()
		} else if isMarkdown(e.Path) {
			m.Item(loc.FilesPreview()).OnClick(func() {
				t.app.showFile(filepath.Join(t.root, e.Path), fileOpen{render: true})
			})
			m.Separator()
		}
		t.app.scopedMenuItem(m, revealLabel(), "explorer.reveal").OnClick(func() { t.reveal(e) })
		if item || paste {
			m.Separator()
		}
		if item {
			t.app.scopedMenuItem(m, loc.Cut(), "explorer.cut").OnClick(func() { t.copy(e, true) })
			t.app.scopedMenuItem(m, loc.Copy(), "explorer.copy").OnClick(func() { t.copy(e, false) })
		}
		if paste {
			t.app.scopedMenuItem(m, loc.Paste(), "explorer.paste").OnClick(func() { t.paste(e) })
		}
		m.Separator()
		t.app.scopedMenuItem(m, loc.CopyPath(), "explorer.copyPath").OnClick(func() { t.copyPath(e, false) })
		if item {
			t.app.scopedMenuItem(m, loc.CopyRelativePath(), "explorer.copyRelativePath").OnClick(func() { t.copyPath(e, true) })
			m.Separator()
			t.app.scopedMenuItem(m, loc.RenameMenu(), "explorer.rename").OnClick(func() { t.renaming.Set(e.Path) })
			t.app.scopedMenuItem(m, loc.Delete(), "explorer.delete").OnClick(func() { t.askDelete(e) })
		}
	}
}

func (t *treeActions) shortcuts(selected func() workspace.Entry, open func(workspace.Entry)) {
	c := ui.Current()
	active := c.WindowActive()
	ui.Watch(func() bool { return active.Get() && t.tree.Focused() }, func(focused, _ bool) {
		if focused && t.app.files.clip.Peek().cut && t.clipboard().Path == "" {
			t.app.files.clip.Set(fileClip{})
		}
	})
	withItem := func(run func(workspace.Entry)) func() {
		return func() {
			if e := selected(); e.Path != "" {
				run(e)
			}
		}
	}
	actions := map[string]func(){
		"explorer.reveal":           func() { t.reveal(selected()) },
		"explorer.copyPath":         func() { t.copyPath(selected(), false) },
		"explorer.copyRelativePath": withItem(func(e workspace.Entry) { t.copyPath(e, true) }),
		"explorer.cut":              func() { t.copy(selected(), true) },
		"explorer.copy":             func() { t.copy(selected(), false) },
		"explorer.paste":            func() { t.paste(selected()) },
		"explorer.rename":           withItem(func(e workspace.Entry) { t.renaming.Set(e.Path) }),
		"explorer.delete":           withItem(t.askDelete),
	}
	folderActions := maps.Clone(actions)
	folderActions["explorer.findInFolder"] = func() { t.app.findInFolder(selected().Path) }
	// AppKit validates the Edit menu against registered shortcuts. Limit
	// them to the tree itself so an inline input retains normal text editing.
	ui.Show(t.tree.Focused, func() {
		ui.DynamicOn(t.app.keys.version.Get, func(_ int) {
			for id, run := range actions {
				for _, key := range t.app.keys.peek(id) {
					if key.second.IsZero() {
						ui.Shortcut(key.first.Mods, key.first.Key, run)
					}
				}
			}
		})
	})
	t.tree.OnKey(func(k ui.KeyEvent) bool {
		if !t.tree.Focused() {
			return false
		}
		bindings := actions
		if e := selected(); e.Dir && e.Path == t.selected.Peek() {
			bindings = folderActions
		}
		if t.app.scopedKey(k, bindings) {
			return true
		}
		switch {
		case k.Key == ui.KeyEscape && k.Mods == 0 && t.app.files.clip.Peek().cut:
			t.app.files.clip.Set(fileClip{})
		case k.Key == ui.KeyEnter && k.Mods == 0 && selected().Path != "":
			open(selected())
		default:
			return false
		}
		return true
	})
}

var treeNameInput = s.Of(flex, s.Height(22), s.PaddingX(3), s.FontSize(13),
	s.TextColor(ink), s.Background(canvas), s.BorderWidth(1), s.BorderColor(s.Palette.Focus))

func (t *treeActions) name(e workspace.Entry, row ui.TreeRow, status func() explorerGitStatus) {
	name := filepath.Base(e.Path)
	ui.Show(func() bool { return t.renaming.Get() == e.Path }, func() {
		draft := ui.NewSignal(name)
		finish := func(accept, focus bool) {
			if t.renaming.Peek() != e.Path {
				return
			}
			t.renaming.Set("")
			if focus {
				t.tree.Focus()
			}
			if accept && draft.Peek() != name {
				t.rename(e, draft.Peek())
			}
		}
		input := ui.TextInputBase(draft).OnSubmit(func() { finish(true, true) })
		input.Label(loc.FilesRename(name)).Style(treeNameInput).
			FocusRing(false).OnShortcut(0, ui.KeyEscape, func() { finish(false, true) }).
			OnFocus(func(on bool) {
				if !on {
					finish(true, false)
				}
			}).Focus()
		stem := name
		if i := strings.LastIndexByte(name, '.'); !e.Dir && i > 0 {
			stem = name[:i]
		}
		input.SetTextSelection(0, utf8.RuneCountInString(stem))
	}, func() {
		t.gitName(e, row, status)
	})
}

type fileClip struct {
	workspace.Entry
	cut bool
}

// Finder may copy the very same URL after an in-app cut. Only a pasteboard
// item from the cut operation may turn a subsequent paste into a move.
const cutMarker transfer.Format = "application/x-mte-cut"

func (t *treeActions) copyPath(e workspace.Entry, relative bool) {
	path := e.Path
	if !relative {
		path = filepath.Join(t.root, path)
	}
	t.app.files.clip.Set(fileClip{})
	ui.Current().WriteClipboard(path)
}

func (t *treeActions) copy(e workspace.Entry, cut bool) {
	if e.Path == "" {
		return
	}
	data, err := transfer.FileData(filepath.Join(t.root, e.Path))
	if err != nil {
		ui.Current().Toast(err.Error())
		return
	}
	if cut {
		url, _ := data.Read(transfer.FileList)
		data = transfer.New(transfer.NewItem(transfer.Bytes(transfer.FileList, url),
			transfer.Bytes(transfer.URIList, url), transfer.Bytes(cutMarker, []byte("1"))))
	}
	ui.Current().Clipboard().SetData(data)
	t.app.files.clip.Set(fileClip{e, cut})
}

// Pasting requires both our own workspace selection and the corresponding
// system file URL. Copying text anywhere else invalidates a pending cut.
func (t *treeActions) clipboard() fileClip {
	clip := t.app.files.clip.Peek()
	if clip.Path != "" {
		cb := ui.Current().Clipboard()
		formats := cb.Formats()
		if !slices.Contains(formats, transfer.FileList) || clip.cut && !slices.Contains(formats, cutMarker) {
			return fileClip{}
		}
		paths, _ := cb.Data(transfer.FileList).Files()
		if len(paths) == 1 && paths[0] == filepath.Join(t.root, clip.Path) {
			return clip
		}
	}
	return fileClip{}
}
