package app

import (
	"path/filepath"

	"github.com/egoist/mygo/ui"

	"mte/internal/loc"
	"mte/internal/workspace"
)

// Use the selected tree entry, which may be a folder or a different file
// from the active tab. A blank selection targets the workspace itself.
func (t *treeActions) bindCommands(selected func() workspace.Entry, collapsed *ui.Signal[bool], rename func(string)) {
	a := t.app
	a.explorerCommands = func(cmds *commandList) {
		e := selected()
		if collapsed.Peek() || t.renaming.Peek() != "" || e.Path != t.selected.Peek() {
			return
		}
		for dir := filepath.Dir(e.Path); dir != "."; dir = filepath.Dir(dir) {
			if !a.expanded.PeekHas(dir) {
				return
			}
		}
		add := func(title, aliases, id string, run func()) {
			cmds.add(loc.Explorer(), title, aliases, a.keys.text(id), func() {
				// A pending refresh or workspace switch can replace the tree.
				if t.tree.Valid() && a.root.Peek() == t.root && selected() == e {
					run()
				}
			})
		}
		add(revealLabel(), "reveal in finder file explorer file manager", "explorer.reveal", func() { t.reveal(e) })
		add(loc.CopyPath(), "copy path 复制绝对路径", "explorer.copyPath", func() { t.copyPath(e, false) })
		if e.Dir {
			add(loc.SearchInFolder(), "find search in folder 文件夹内搜索", "explorer.findInFolder", func() { a.findInFolder(e.Path) })
		}
		if e.Path != "" {
			add(loc.CopyRelativePath(), "copy relative path", "explorer.copyRelativePath", func() { t.copyPath(e, true) })
			add(loc.Cut(), "cut file 剪切文件", "explorer.cut", func() { t.copy(e, true) })
			add(loc.Copy(), "copy file 复制文件", "explorer.copy", func() { t.copy(e, false) })
		}
		if a.files.busy {
			return
		}
		if clip := t.clipboard(); clip.Path != "" && !(clip.Dir && pathInside(e.Path, clip.Path)) {
			add(loc.Paste(), "paste file 粘贴文件", "explorer.paste", func() { t.paste(e) })
		}
		if e.Path != "" {
			add(loc.RenameMenu(), "rename file 重命名文件", "explorer.rename", func() { rename(e.Path) })
			add(loc.Delete(), "delete file 删除文件 移到"+trashName(), "explorer.delete", func() { t.askDelete(e) })
		}
	}
	ui.OnCleanup(func() { a.explorerCommands = nil })
}

// Quick Open may have selected an unmounted row. Find its position in
// the expanded tree only when starting an inline rename.
func (t *treeActions) rowIndex(files map[string][]workspace.Entry, path string) int {
	index := 0
	var visit func(string) bool
	visit = func(dir string) bool {
		for _, e := range files[dir] {
			if e.Path == path {
				return true
			}
			index++
			if e.Dir && t.app.expanded.PeekHas(e.Path) && visit(e.Path) {
				return true
			}
		}
		return false
	}
	if visit("") {
		return index
	}
	return -1
}
