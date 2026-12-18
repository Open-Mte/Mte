package main

import (
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"time"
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

func relativePathShortcut() string {
	return ui.ShortcutText(ui.Cmd, ui.KeyK) + " " + ui.ShortcutText(ui.Cmd|ui.Shift, ui.KeyC)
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
			m.Separator()
		} else if isMarkdown(e.Path) {
			m.Item(loc.FilesPreview()).OnClick(func() {
				t.app.showFile(filepath.Join(t.root, e.Path), fileOpen{render: true})
			})
			m.Separator()
		}
		m.Item(revealLabel()).Shortcut(ui.Alt|ui.Shift, ui.KeyR).OnClick(func() { t.reveal(e) })
		if item || paste {
			m.Separator()
		}
		if item {
			m.Item(loc.Cut()).Shortcut(ui.Cmd, ui.KeyX).OnClick(func() { t.copy(e, true) })
			m.Item(loc.Copy()).Shortcut(ui.Cmd, ui.KeyC).OnClick(func() { t.copy(e, false) })
		}
		if paste {
			m.Item(loc.Paste()).Shortcut(ui.Cmd, ui.KeyV).OnClick(func() { t.paste(e) })
		}
		m.Separator()
		m.Item(loc.CopyPath()).Shortcut(ui.Alt|ui.Shift, ui.KeyC).OnClick(func() { t.copyPath(e, false) })
		if item {
			m.Item(loc.CopyRelativePath() + " [" + relativePathShortcut() + "]").OnClick(func() { t.copyPath(e, true) })
			m.Separator()
			m.Item(loc.RenameMenu()).Shortcut(0, ui.KeyF2).OnClick(func() { t.renaming.Set(e.Path) })
			m.Item(loc.Delete()).Shortcut(0, ui.KeyDelete).OnClick(func() { t.askDelete(e) })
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
	// AppKit validates the Edit menu against registered shortcuts. Limit
	// them to the tree itself so an inline input retains normal text editing.
	ui.Show(t.tree.Focused, func() {
		// Keep the original Ctrl shortcuts on Mac as well as Command.
		for _, mods := range slices.Compact([]ui.Modifiers{ui.Cmd, ui.Ctrl}) {
			ui.Shortcut(mods, ui.KeyX, func() { t.copy(selected(), true) })
			ui.Shortcut(mods, ui.KeyC, func() { t.copy(selected(), false) })
			ui.Shortcut(mods, ui.KeyV, func() { t.paste(selected()) })
		}
	})
	var prefix ui.Modifiers
	var expires time.Time
	t.tree.OnFocus(func(on bool) {
		if !on {
			prefix = 0
		}
	}).OnKey(func(k ui.KeyEvent) bool {
		// macOS sends Shift itself between the two strokes of Ctrl+K Ctrl+Shift+C.
		if k.Key == ui.KeyUnknown || !t.tree.Focused() {
			return false
		}
		e := selected()
		chord := prefix
		prefix = 0
		switch {
		case k.Key == ui.KeyK && (k.Mods == ui.Ctrl || k.Mods == ui.Cmd):
			prefix = k.Mods
			expires = c.Now().Add(3 * time.Second)
		case k.Key == ui.KeyR && k.Mods == ui.Alt|ui.Shift:
			t.reveal(e)
		case k.Key == ui.KeyC && k.Mods == ui.Alt|ui.Shift:
			t.copyPath(e, false)
		case k.Key == ui.KeyEscape && k.Mods == 0 && t.app.files.clip.Peek().cut:
			t.app.files.clip.Set(fileClip{})
		case e.Path == "":
			return false
		case chord != 0 && k.Key == ui.KeyC && k.Mods == chord|ui.Shift && c.Now().Before(expires):
			t.copyPath(e, true)
		case k.Key == ui.KeyF2 && k.Mods == 0:
			t.renaming.Set(e.Path)
		case k.Key == ui.KeyDelete && k.Mods == 0 || k.Key == ui.KeyBackspace && (k.Mods == 0 || k.Mods == ui.Cmd):
			t.askDelete(e)
		case k.Key == ui.KeyEnter && k.Mods == 0:
			open(e)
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
