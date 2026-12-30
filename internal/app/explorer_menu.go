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

	"mte/internal/gitview"
	"mte/internal/loc"
	"mte/internal/pathutil"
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
	chosen             *ui.Set[string]
	files              func() map[string][]workspace.Entry
	creating           *ui.Signal[*createDraft]
	dropTarget         *ui.Signal[explorerDropHighlight]
	created            string
	pendingReveal      string
	deleting           []workspace.Entry
}

func (t *treeActions) selectOnly(path string) {
	if t.chosen != nil {
		t.chosen.Clear()
		if path != "" {
			t.chosen.Add(path)
		}
	}
	t.selected.Set(path)
}

func (t *treeActions) visibleSelected() []workspace.Entry {
	if t.chosen == nil || t.chosen.PeekLen() == 0 || t.files == nil {
		return nil
	}
	files := t.files()
	var out []workspace.Entry
	var visit func(string)
	visit = func(dir string) {
		for _, e := range files[dir] {
			if t.chosen.PeekHas(e.Path) {
				out = append(out, e)
			}
			if e.Dir && t.app.expanded.PeekHas(e.Path) {
				visit(e.Path)
			}
		}
	}
	visit("")
	return out
}

func (t *treeActions) menuTargets(e workspace.Entry) []workspace.Entry {
	if e.Path == "" {
		return nil
	}
	if t.chosen != nil && t.chosen.PeekHas(e.Path) {
		if sel := t.visibleSelected(); len(sel) > 0 {
			return sel
		}
	}
	return []workspace.Entry{e}
}

func (t *treeActions) selectedTargets(fallback func() workspace.Entry) []workspace.Entry {
	if sel := t.visibleSelected(); len(sel) > 0 {
		return sel
	}
	if e := fallback(); e.Path != "" {
		return []workspace.Entry{e}
	}
	return nil
}

func topLevelEntries(entries []workspace.Entry) []workspace.Entry {
	var out []workspace.Entry
	for _, e := range entries {
		if e.Path == "" {
			continue
		}
		nested := slices.ContainsFunc(entries, func(other workspace.Entry) bool {
			return other.Dir && other.Path != e.Path && pathInside(e.Path, other.Path)
		})
		if !nested {
			out = append(out, e)
		}
	}
	return out
}

func fileEntries(entries []workspace.Entry) []workspace.Entry {
	var out []workspace.Entry
	for _, e := range entries {
		if e.Path != "" && !e.Dir {
			out = append(out, e)
		}
	}
	return out
}

func (t *treeActions) menu(e workspace.Entry) func(*ui.Menu) {
	return func(m *ui.Menu) {
		t.app.stylePopupMenu(m)
		targets := t.menuTargets(e)
		if len(targets) > 1 {
			files := fileEntries(targets)
			canCompare := len(targets) == 2 && len(files) == 2
			if len(files) > 0 {
				t.app.scopedMenuItem(m, loc.FilesOpenToSide(), "explorer.openToSide").OnClick(func() { t.openManyToSide(files) })
			}
			if canCompare {
				m.Item(loc.FilesCompareSelected()).OnClick(func() { t.compareSelected(targets) })
			}
			if len(files) > 0 || canCompare {
				m.Separator()
			}
			t.app.scopedMenuItem(m, loc.Cut(), "explorer.cut").OnClick(func() { t.copyEntries(targets, true) })
			t.app.scopedMenuItem(m, loc.Copy(), "explorer.copy").OnClick(func() { t.copyEntries(targets, false) })
			m.Separator()
			t.app.scopedMenuItem(m, loc.CopyPath(), "explorer.copyPath").OnClick(func() { t.copyPaths(targets, false) })
			t.app.scopedMenuItem(m, loc.CopyRelativePath(), "explorer.copyRelativePath").OnClick(func() { t.copyPaths(targets, true) })
			m.Separator()
			t.app.scopedMenuItem(m, loc.Delete(), "explorer.delete").OnClick(func() { t.askDeleteMany(targets) })
			return
		}
		item := e.Path != ""
		paste := len(t.clipboard().entries) > 0
		full := filepath.Join(t.root, e.Path)
		if e.Dir {
			m.Item(loc.FilesNewFileMenu()).Disabled(t.app.files.busy).OnClick(func() { t.startCreate(e.Path, false) })
			m.Item(loc.FilesNewFolderMenu()).Disabled(t.app.files.busy).OnClick(func() { t.startCreate(e.Path, true) })
			if e.Path != "" && t.app.manager != nil {
				m.Item(loc.OpenInNewWindow()).OnClick(func() { t.app.openInNewWindow(full) })
			}
			m.Item(loc.OpenInTerminal()).OnClick(func() { t.app.openTerminal(full, false) })
			t.app.scopedMenuItem(m, loc.SearchInFolder(), "explorer.findInFolder").OnClick(func() { t.app.findInFolder(e.Path) })
			m.Separator()
			t.app.scopedMenuItem(m, revealLabel(), "explorer.reveal").OnClick(func() { t.reveal(e) })
		} else {
			if isMarkdown(e.Path) {
				m.Item(loc.FilesPreview()).OnClick(func() {
					t.app.showFile(full, fileOpen{editorID: editorMarkdownPreview})
				})
			}
			t.app.scopedMenuItem(m, loc.FilesOpenToSide(), "explorer.openToSide").OnClick(func() { t.openToSide(e) })
			m.Item(loc.FilesOpenWith()).OnClick(func() { t.app.pickEditorForPath(full) })
			m.Separator()
			t.app.scopedMenuItem(m, revealLabel(), "explorer.reveal").OnClick(func() { t.reveal(e) })
			m.Item(loc.OpenInTerminal()).OnClick(func() { t.app.openTerminal(filepath.Dir(full), false) })
			m.Separator()
			m.Item(loc.FilesSelectForCompare()).OnClick(func() { t.app.files.compare = full })
			if left := t.app.files.compare; left != "" && !pathutil.Same(left, full) {
				m.Item(loc.FilesCompareWithSelected()).OnClick(func() { t.app.openFileCompare(left, full) })
			}
			work, staged := t.gitChanges(e)
			if work != nil {
				ch := *work
				m.Item(loc.GitOpenChanges()).OnClick(func() { t.app.openDiff(ch) })
			}
			if staged != nil {
				ch := *staged
				m.Item(loc.CmdOpenStaged()).OnClick(func() { t.app.openDiff(ch) })
			}
			m.Item(loc.FilesOpenTimeline()).OnClick(func() { t.openTimeline(e) })
		}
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

func (t *treeActions) openToSide(e workspace.Entry) {
	if e.Path != "" && !e.Dir {
		t.app.openFileToSide(filepath.Join(t.root, e.Path))
	}
}

func (t *treeActions) openManyToSide(entries []workspace.Entry) {
	var paths []string
	for _, e := range entries {
		if e.Path != "" && !e.Dir {
			paths = append(paths, filepath.Join(t.root, e.Path))
		}
	}
	t.app.openFilesToSide(paths)
}

func (t *treeActions) compareSelected(entries []workspace.Entry) {
	if len(entries) == 2 && !entries[0].Dir && !entries[1].Dir {
		t.app.openFileCompare(filepath.Join(t.root, entries[0].Path), filepath.Join(t.root, entries[1].Path))
	}
}

func (t *treeActions) openTimeline(e workspace.Entry) {
	if e.Path == "" || e.Dir {
		return
	}
	t.app.showPanel(explorer)
	t.app.timelineFolded.Set(false)
	t.app.showFile(filepath.Join(t.root, e.Path), fileOpen{})
}

func (t *treeActions) gitChanges(e workspace.Entry) (work, staged *gitview.Change) {
	if e.Path == "" || e.Dir {
		return nil, nil
	}
	g := t.app.git.Peek()
	if g == nil || len(g.Changes) == 0 {
		return nil, nil
	}
	full := filepath.Join(t.root, e.Path)
	root := t.app.gitRoot()
	rel := filepath.ToSlash(t.app.gitRelative(full))
	folded := pathutil.Fold(rel)
	for i := range g.Changes {
		ch := &g.Changes[i]
		if ch.Path != rel && (pathutil.Fold(ch.Path) != folded || !pathutil.Same(full, filepath.Join(root, ch.Path))) {
			continue
		}
		if ch.Staged {
			staged = ch
		} else {
			work = ch
		}
	}
	return work, staged
}

func (t *treeActions) shortcuts(selected func() workspace.Entry, open func(workspace.Entry)) {
	c := ui.Current()
	active := c.WindowActive()
	ui.Watch(func() bool { return active.Get() && t.tree.Focused() }, func(focused, _ bool) {
		if focused && t.app.files.clip.Peek().cut && len(t.clipboard().entries) == 0 {
			t.app.files.clip.Set(fileClip{})
		}
	})
	withTargets := func(run func([]workspace.Entry)) func() {
		return func() {
			if targets := t.selectedTargets(selected); len(targets) > 0 {
				run(targets)
			}
		}
	}
	actions := map[string]func(){
		"explorer.openToSide":       withTargets(func(entries []workspace.Entry) { t.openManyToSide(fileEntries(entries)) }),
		"explorer.reveal":           func() { t.reveal(selected()) },
		"explorer.copyPath": func() {
			if targets := t.selectedTargets(selected); len(targets) > 0 {
				t.copyPaths(targets, false)
			} else {
				t.copyPath(selected(), false)
			}
		},
		"explorer.copyRelativePath": withTargets(func(entries []workspace.Entry) { t.copyPaths(entries, true) }),
		"explorer.cut":              withTargets(func(entries []workspace.Entry) { t.copyEntries(entries, true) }),
		"explorer.copy":             withTargets(func(entries []workspace.Entry) { t.copyEntries(entries, false) }),
		"explorer.paste":            func() { t.paste(selected()) },
		"explorer.rename": func() {
			if targets := t.selectedTargets(selected); len(targets) == 1 {
				t.renaming.Set(targets[0].Path)
			}
		},
		"explorer.delete": withTargets(t.askDeleteMany),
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
		if e := selected(); e.Dir && e.Path == t.selected.Peek() && t.chosen.PeekLen() <= 1 {
			bindings = folderActions
		}
		if t.app.scopedKey(k, bindings) {
			return true
		}
		switch {
		case k.Key == ui.KeyEscape && k.Mods == 0 && t.app.files.clip.Peek().cut:
			t.app.files.clip.Set(fileClip{})
		case k.Key == ui.KeyEscape && k.Mods == 0 && t.chosen != nil && t.chosen.PeekLen() > 1:
			t.selectOnly(t.selected.Peek())
		case k.Key == ui.KeyEnter && k.Mods == 0 && selected().Path != "":
			if targets := t.selectedTargets(selected); len(targets) > 1 {
				for _, e := range fileEntries(targets) {
					t.app.showFile(filepath.Join(t.root, e.Path), fileOpen{})
				}
			} else {
				open(selected())
			}
		default:
			return false
		}
		return true
	})
}

var treeNameInput = s.Of(flex, s.Height(22), s.PaddingX(3), s.Radius(2), s.FontSize(13),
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
		blockTreeInputKeys(input)
		input.Label(loc.FilesRename(name)).Style(treeNameInput).
			FocusRing(false).OnShortcut(0, ui.KeyEscape, func() { finish(false, true) })
		onBlurOutsideMenu(input, func() { finish(true, false) })
		input.Focus()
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
	entries []workspace.Entry
	cut     bool
}

func (c fileClip) equal(other fileClip) bool {
	return c.cut == other.cut && slices.Equal(c.entries, other.entries)
}

// Finder may copy the very same URL after an in-app cut. Only a pasteboard
// item from the cut operation may turn a subsequent paste into a move.
const cutMarker transfer.Format = "application/x-mte-cut"

func (t *treeActions) copyPath(e workspace.Entry, relative bool) {
	t.copyPaths([]workspace.Entry{e}, relative)
}

func (t *treeActions) copyPaths(entries []workspace.Entry, relative bool) {
	paths := make([]string, 0, len(entries))
	for _, e := range entries {
		path := e.Path
		if !relative {
			path = filepath.Join(t.root, path)
		}
		paths = append(paths, path)
	}
	t.app.files.clip.Set(fileClip{})
	ui.Current().WriteClipboard(strings.Join(paths, "\n"))
}

func (t *treeActions) copy(e workspace.Entry, cut bool) {
	if e.Path == "" {
		return
	}
	t.copyEntries([]workspace.Entry{e}, cut)
}

func (t *treeActions) copyEntries(entries []workspace.Entry, cut bool) {
	items := topLevelEntries(entries)
	if len(items) == 0 {
		return
	}
	paths := make([]string, len(items))
	for i, e := range items {
		paths[i] = filepath.Join(t.root, e.Path)
	}
	data, err := transfer.FileData(paths...)
	if err != nil {
		t.app.notifyError("", err.Error(), "")
		return
	}
	if cut {
		dataItems := data.Items()
		url, _ := dataItems[0].Read(transfer.FileList)
		dataItems[0] = transfer.NewItem(transfer.Bytes(transfer.FileList, url),
			transfer.Bytes(transfer.URIList, url), transfer.Bytes(cutMarker, []byte("1")))
		data = transfer.New(dataItems...)
	}
	ui.Current().Clipboard().SetData(data)
	t.app.files.clip.Set(fileClip{entries: items, cut: cut})
}

// Pasting requires both our own workspace selection and the corresponding
// system file URLs. Copying text anywhere else invalidates a pending cut.
func (t *treeActions) clipboard() fileClip {
	clip := t.app.files.clip.Peek()
	if len(clip.entries) == 0 {
		return fileClip{}
	}
	cb := ui.Current().Clipboard()
	formats := cb.Formats()
	if !slices.Contains(formats, transfer.FileList) || clip.cut && !slices.Contains(formats, cutMarker) {
		return fileClip{}
	}
	paths, _ := cb.Data(transfer.FileList).Files()
	if len(paths) != len(clip.entries) {
		return fileClip{}
	}
	for i, e := range clip.entries {
		if paths[i] != filepath.Join(t.root, e.Path) {
			return fileClip{}
		}
	}
	return clip
}
