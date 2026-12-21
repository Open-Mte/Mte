package app

import (
	"path/filepath"
	"slices"

	"github.com/egoist/mygo/ui"

	"mte/internal/loc"
	"mte/internal/pathutil"
	"mte/internal/workspace"
)

// Use the selected tree entries, which may be multiple items, a folder or a
// different file from the active tab. A blank selection targets the workspace.
func (t *treeActions) bindCommands(selected func() workspace.Entry, collapsed *ui.Signal[bool], rename func(string)) {
	a := t.app
	a.explorerCommands = func(cmds *commandList) {
		e := selected()
		if collapsed.Peek() || t.renaming.Peek() != "" || e.Path != t.selected.Peek() {
			return
		}
		if targets := t.visibleSelected(); len(targets) > 1 {
			addMany := func(title, aliases, id string, run func()) {
				cmds.add(loc.Explorer(), title, aliases, a.keys.text(id), func() {
					if t.tree.Valid() && a.root.Peek() == t.root && slices.Equal(t.visibleSelected(), targets) {
						run()
					}
				})
			}
			files := fileEntries(targets)
			if len(files) > 0 {
				addMany(loc.FilesOpenToSide(), "open to the side 在侧边打开", "explorer.openToSide", func() { t.openManyToSide(files) })
			}
			if len(targets) == 2 && len(files) == 2 {
				addMany(loc.FilesCompareSelected(), "compare selected 比较已选项目", "", func() { t.compareSelected(targets) })
			}
			addMany(loc.CopyPath(), "copy path 复制绝对路径", "explorer.copyPath", func() { t.copyPaths(targets, false) })
			addMany(loc.CopyRelativePath(), "copy relative path", "explorer.copyRelativePath", func() { t.copyPaths(targets, true) })
			addMany(loc.Cut(), "cut file 剪切文件", "explorer.cut", func() { t.copyEntries(targets, true) })
			addMany(loc.Copy(), "copy file 复制文件", "explorer.copy", func() { t.copyEntries(targets, false) })
			if !a.files.busy {
				addMany(loc.Delete(), "delete file 删除文件 移到"+trashName(), "explorer.delete", func() { t.askDeleteMany(targets) })
			}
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
		} else if e.Path != "" {
			full := filepath.Join(t.root, e.Path)
			add(loc.FilesOpenToSide(), "open to the side 在侧边打开", "explorer.openToSide", func() { t.openToSide(e) })
			add(loc.FilesSelectForCompare(), "select for compare 选择以进行比较", "", func() { a.files.compare = full })
			if left := a.files.compare; left != "" && !pathutil.Same(left, full) {
				add(loc.FilesCompareWithSelected(), "compare with selected 与已选项目进行比较", "", func() { a.openFileCompare(left, full) })
			}
			add(loc.FilesOpenTimeline(), "open timeline 打开时间线", "", func() { t.openTimeline(e) })
		}
		if e.Path != "" {
			add(loc.CopyRelativePath(), "copy relative path", "explorer.copyRelativePath", func() { t.copyPath(e, true) })
			add(loc.Cut(), "cut file 剪切文件", "explorer.cut", func() { t.copy(e, true) })
			add(loc.Copy(), "copy file 复制文件", "explorer.copy", func() { t.copy(e, false) })
		}
		if a.files.busy {
			return
		}
		if clip := t.clipboard(); len(clip.entries) > 0 && !slices.ContainsFunc(clip.entries, func(item workspace.Entry) bool {
			return item.Dir && pathInside(e.Path, item.Path)
		}) {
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
