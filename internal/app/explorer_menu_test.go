package app

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/egoist/mygo/transfer"
	"github.com/egoist/mygo/ui"

	"mte/internal/loc"
	"mte/internal/settings"
)

func explorerMenu(t *testing.T, tt *ui.Tester, target string) []string {
	t.Helper()
	if err := tt.RightClick(target); err != nil {
		t.Fatal(err)
	}
	menu := openMenuLabels(tt)
	if len(menu) == 0 {
		t.Fatalf("missing context menu on %q", target)
	}
	return menu
}

func chooseExplorerItem(t *testing.T, tt *ui.Tester, label string) {
	t.Helper()
	chooseMenuItem(t, tt, label)
}

func TestExplorerContextMenu(t *testing.T) {
	root := t.TempDir()
	write(t, root, filepath.Join("src", "文 件.go"), "package main")
	a, tt := testApp(t, root)
	until(t, tt, func() bool { return tt.HasExactText("src") })
	for _, rel := range []string{"src", filepath.Join("src", "文 件.go")} {
		target := filepath.Base(rel)
		menu := explorerMenu(t, tt, target)
		want := []string{revealLabel(), "-", "剪切", "复制", "-", "复制路径", "复制相对路径", "-", "重命名…", "删除"}
		if target == "src" {
			want = append([]string{"新建文件…", "新建文件夹…", "在集成终端中打开", "在文件夹中查找…", "-"}, want...)
		} else {
			want = []string{"在侧边打开", "-", revealLabel(), "在集成终端中打开", "-", "选择以进行比较", "打开时间线", "-", "剪切", "复制", "-", "复制路径", "复制相对路径", "-", "重命名…", "删除"}
		}
		if !slices.Equal(menu, want) {
			t.Fatalf("unexpected groups on %q: %q", target, menu)
		}
		if target != "src" {
			sideKey := ui.KeyShortcut{Mods: ui.Ctrl, Key: ui.KeyEnter}
			if !menuItemHasShortcut(tt, "在侧边打开", sideKey) {
				t.Fatalf("open to side shortcut = %q, want %q", menuItemShortcutText(tt, "在侧边打开"), sideKey.String())
			}
		}
		copyKey := ui.KeyShortcut{Mods: ui.Cmd, Key: ui.KeyC}
		if !menuItemHasShortcut(tt, "复制", copyKey) {
			t.Fatalf("copy shortcut = %q, want %q", menuItemShortcutText(tt, "复制"), copyKey.String())
		}
		if a.usesPopoverMenus() {
			wantChord := a.keys.text("explorer.copyRelativePath")
			if got := menuItemShortcutText(tt, "复制相对路径"); got != wantChord {
				t.Fatalf("copy relative path chord hint = %q, want %q", got, wantChord)
			}
		} else if got := menuItemShortcutText(tt, "复制相对路径"); got != "" {
			t.Fatalf("copy relative path chord accelerator = %q, want empty", got)
		}
		row, ok := tt.AccessByRole(ui.RoleTreeItem, target)
		if !ok || !row.Selected || row.Expanded || a.current() != nil || a.loading.Peek() {
			t.Fatalf("right-click should select %q without opening it", target)
		}
		chooseExplorerItem(t, tt, "复制路径")
		if got := tt.Clipboard(); got != filepath.Join(root, rel) {
			t.Fatalf("absolute path for %q: %q", target, got)
		}
		explorerMenu(t, tt, target)
		chooseExplorerItem(t, tt, "复制相对路径")
		if got := tt.Clipboard(); got != rel {
			t.Fatalf("relative path for %q: %q", target, got)
		}
		if target == "src" {
			click(t, tt, "src")
			until(t, tt, func() bool { return tt.HasExactText("文 件.go") })
		}
	}
	explorerMenu(t, tt, "文 件.go")
	chooseExplorerItem(t, tt, "复制")
	data := tt.ClipboardData()
	paths, err := data.Files()
	if err != nil || !slices.Contains(data.Formats(), transfer.FileList) || !slices.Equal(paths, []string{filepath.Join(root, "src", "文 件.go")}) {
		t.Fatalf("clipboard files: %q, %v", paths, err)
	}
	if !slices.Contains(explorerMenu(t, tt, "src"), "粘贴") {
		t.Fatal("missing paste after copy")
	}
	closeOpenMenu(tt)
	tt.SetClipboard("unrelated text")
	explorerMenu(t, tt, "src")
	if found, enabled := menuItemEnabled(tt, "粘贴"); found && enabled {
		t.Fatal("clipboard text should invalidate the previous file copy")
	}
}

func TestExplorerCutPaste(t *testing.T) {
	root := t.TempDir()
	write(t, root, filepath.Join("folder", "other.txt"), "other")
	write(t, root, "move.txt", "content")
	_, tt := testApp(t, root)
	until(t, tt, func() bool { return tt.HasExactText("move.txt") })
	click(t, tt, "folder")
	until(t, tt, func() bool { return tt.HasExactText("other.txt") })
	src, dst := filepath.Join(root, "move.txt"), filepath.Join(root, "folder", "move.txt")
	// With only three rows, the center of the tree is blank space.
	for i, target := range []string{"folder", "文件树"} {
		explorerMenu(t, tt, "move.txt")
		chooseExplorerItem(t, tt, "剪切")
		if _, err := os.Stat(src); err != nil {
			t.Fatalf("cut moved source before paste: %v", err)
		}
		menu := explorerMenu(t, tt, target)
		if target == "文件树" && !slices.Equal(menu, []string{"新建文件…", "新建文件夹…", "在集成终端中打开", "在文件夹中查找…", "-", revealLabel(), "-", "粘贴", "-", "复制路径"}) {
			t.Fatalf("workspace menu: %q", menu)
		}
		chooseExplorerItem(t, tt, "粘贴")
		until(t, tt, func() bool {
			row, ok := tt.AccessByRole(ui.RoleTreeItem, "move.txt")
			return ok && row.Level == 2-i
		})
		if _, err := os.Stat(src); !os.IsNotExist(err) {
			t.Fatalf("source still exists after move: %v", err)
		}
		if b, err := os.ReadFile(dst); err != nil || string(b) != "content" {
			t.Fatalf("destination %q: %q, %v", dst, b, err)
		}
		src, dst = dst, src
	}
}

func TestExplorerCreateFileInCollapsedFolder(t *testing.T) {
	root := t.TempDir()
	write(t, root, filepath.Join("src", "existing.txt"), "existing")
	a, tt := testApp(t, root)
	until(t, tt, func() bool { return tt.HasExactText("src") })
	explorerMenu(t, tt, "src")
	chooseExplorerItem(t, tt, "新建文件…")
	until(t, tt, func() bool { return tt.Focused("新建文件") })
	if !a.expanded.PeekHas("src") {
		t.Fatal("creating a file did not expand its parent")
	}
	tt.Type("新 文件.txt")
	tt.Key(0, ui.KeyEnter)
	until(t, tt, func() bool { return a.current() != nil })
	path := filepath.Join(root, "src", "新 文件.txt")
	if d := a.current(); d.path != path || d.preview.Peek() {
		t.Fatalf("new tab: %q, preview=%v", d.path, d.preview.Peek())
	}
	if data, err := os.ReadFile(path); err != nil || len(data) != 0 {
		t.Fatalf("new file: %q, %v", data, err)
	}
}

func TestExplorerCreateFolderAtRoot(t *testing.T) {
	root := t.TempDir()
	a, tt := testApp(t, root)
	until(t, tt, func() bool { return tt.HasExactText("文件夹为空") })
	for _, target := range []string{"工作区目录", "文件树"} {
		start := func(name string) {
			t.Helper()
			explorerMenu(t, tt, target)
			chooseExplorerItem(t, tt, "新建文件夹…")
			until(t, tt, func() bool { return tt.Focused("新建文件夹") })
			tt.Type(name)
		}
		start("cancelled")
		tt.Key(0, ui.KeyEscape)
		if tt.HasExactText("新建文件夹") || a.files.busy {
			t.Fatal("Escape did not cancel folder creation")
		}
		name := "from-" + target
		start(name)
		tt.Key(0, ui.KeyEnter)
		until(t, tt, func() bool {
			row, ok := tt.AccessByRole(ui.RoleTreeItem, name)
			return ok && row.Level == 1 && row.Expandable
		})
		if info, err := os.Stat(filepath.Join(root, name)); err != nil || !info.IsDir() {
			t.Fatalf("folder from %q: %v", target, err)
		}
		if _, err := os.Stat(filepath.Join(root, "cancelled")); !os.IsNotExist(err) {
			t.Fatalf("cancelled creation reached disk: %v", err)
		}
	}
}

func TestExplorerRename(t *testing.T) {
	root := t.TempDir()
	write(t, root, filepath.Join("dir.v1", "旧名.txt"), "original")
	a, tt := testApp(t, root)
	until(t, tt, func() bool { return tt.HasExactText("dir.v1") })
	click(t, tt, "dir.v1")
	until(t, tt, func() bool { return tt.HasExactText("旧名.txt") })
	click(t, tt, "旧名.txt")
	until(t, tt, func() bool { return a.current() != nil })
	tt.Type("edited ")
	edit := a.current().edit
	explorerMenu(t, tt, "旧名.txt")
	chooseExplorerItem(t, tt, "重命名…")
	tt.Type("cancel")
	tt.Key(0, ui.KeyEscape)
	if !tt.Focused("文件树") || a.files.busy {
		t.Fatalf("cancel rename: %q", tt.Texts())
	}
	tt.Key(0, ui.KeyF2)
	tt.Type("renamed")
	tt.Key(0, ui.KeyEnter)
	until(t, tt, func() bool { return tt.HasExactText("关闭 renamed.txt") })
	if _, err := os.Stat(filepath.Join(root, "dir.v1", "旧名.txt")); !os.IsNotExist(err) {
		t.Fatalf("old file: %v", err)
	}
	explorerMenu(t, tt, "dir.v1")
	chooseExplorerItem(t, tt, "重命名…")
	tt.Type("new")
	tt.Key(0, ui.KeyEnter)
	until(t, tt, func() bool {
		row, ok := tt.AccessByRole(ui.RoleTreeItem, "new")
		return ok && row.Selected && row.Expanded && tt.Focused("文件树")
	})
	want := filepath.Join(root, "new", "renamed.txt")
	if a.current().path != want || a.current().edit != edit || !a.current().modified() || a.expanded.PeekHas("dir.v1") {
		t.Fatalf("lost buffer or expansion after rename: %s, %q", a.current().path, tt.Texts())
	}
	tt.Key(ui.Cmd, ui.KeyS)
	until(t, tt, func() bool { return !a.current().modified() })
	if data, err := os.ReadFile(want); err != nil || string(data) != "edited original" {
		t.Fatalf("save after rename: %q, %v", data, err)
	}
}

func TestExplorerShortcuts(t *testing.T) {
	root := t.TempDir()
	write(t, root, "note.txt", "original")
	a, tt := testApp(t, root)
	until(t, tt, func() bool { return tt.HasExactText("note.txt") })
	var revealed string
	a.files.reveal = func(path string) { revealed = path }
	explorerMenu(t, tt, "note.txt")
	chooseExplorerItem(t, tt, revealLabel())
	if revealed != filepath.Join(root, "note.txt") {
		t.Fatal(revealed)
	}
	tt.Key(ui.Alt|ui.Shift, ui.KeyC)
	if tt.Clipboard() != revealed {
		t.Fatalf("copy path: %s", tt.Clipboard())
	}
	for _, mods := range slices.Compact([]ui.Modifiers{ui.Cmd, ui.Ctrl}) {
		tt.SetClipboard("")
		tt.Key(mods, ui.KeyK)
		tt.CodeDown(mods|ui.Shift, ui.CodeShiftLeft)
		tt.Key(mods|ui.Shift, ui.KeyC)
		tt.CodeUp(0, ui.CodeShiftLeft)
		if tt.Clipboard() != "note.txt" {
			t.Fatalf("copy relative path (%v): %s", mods, tt.Clipboard())
		}
	}
	if ui.Cmd != ui.Super {
		tt.Key(ui.Super, ui.KeyX)
		if a.files.clip.Peek().cut {
			t.Fatal("file tree intercepted a system shortcut")
		}
	}
	tt.Key(ui.Ctrl, ui.KeyX)
	if !a.files.clip.Peek().cut {
		t.Fatal("cut shortcut ignored")
	}
	tt.Key(0, ui.KeyEscape)
	if a.files.clip.Peek().cut {
		t.Fatal("cut not cancelled")
	}
	tt.Key(ui.Cmd, ui.KeyC)
	tt.Key(ui.Cmd, ui.KeyV)
	until(t, tt, func() bool { return tt.HasExactText("note copy.txt") })
	click(t, tt, "note.txt")
	until(t, tt, func() bool { return a.current() != nil })
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Key(ui.Cmd, ui.KeyC)
	if tt.Clipboard() != "original" {
		t.Fatalf("file shortcut took over editor copy: %q", tt.Clipboard())
	}
}

func TestExplorerTrash(t *testing.T) {
	root, trash := t.TempDir(), t.TempDir()
	write(t, root, filepath.Join("src", "f"), "file")
	write(t, root, "src-other", "other")
	a, tt := testApp(t, root)
	until(t, tt, func() bool { return tt.HasExactText("src") })
	click(t, tt, "src-other")
	until(t, tt, func() bool { return a.current() != nil })
	tt.Type("keep ")
	click(t, tt, "src")
	until(t, tt, func() bool { return tt.HasExactText("f") })
	click(t, tt, "f")
	until(t, tt, func() bool { return len(a.tabs.Peek()) == 2 })
	tt.Type("dirty ")
	a.files.trash = func(path string) error { return os.Rename(path, filepath.Join(trash, filepath.Base(path))) }
	explorerMenu(t, tt, "src")
	chooseExplorerItem(t, tt, "删除")
	if !tt.HasExactText("你正在删除文件夹 src，但其中 1 个文件中有未保存的更改。是否要继续?") ||
		!tt.HasExactText("如果不保存，你的更改将丢失。") || !tt.Focused("移动到"+trashName()) || tt.HasExactText("不再询问") {
		t.Fatalf("missing warning: %q", tt.Texts())
	}
	tt.Key(0, ui.KeyEscape)
	if a.files.confirm.Peek() || len(a.tabs.Peek()) != 2 || a.files.busy || a.current().edit.Buffer.String() != "dirty file" {
		t.Fatal("cancel removed tab or started delete")
	}
	tt.Key(0, ui.KeyDelete)
	if !tt.Focused(loc.FilesMoveToTrash(trashName())) {
		t.Fatal("Delete did not focus the move to trash button")
	}
	tt.Key(0, ui.KeyEnter)
	until(t, tt, func() bool { return len(a.tabs.Peek()) == 1 && !a.expanded.PeekHas("src") })
	if data, err := os.ReadFile(filepath.Join(trash, "src", "f")); err != nil || string(data) != "file" {
		t.Fatalf("trash: %q, %v", data, err)
	}
	if a.current().title() != "src-other" || !a.current().modified() {
		t.Fatal("unrelated tab affected")
	}
}

func TestExplorerTrashConfirmationPreference(t *testing.T) {
	root, trash := t.TempDir(), t.TempDir()
	store := settings.Store{Dir: t.TempDir()}
	for _, name := range []string{"first.txt", "second.txt", "dirty.txt"} {
		write(t, root, name, name)
	}
	a, tt, _ := preferenceApp(t, root, store)
	a.files.trash = func(path string) error { return os.Rename(path, filepath.Join(trash, filepath.Base(path))) }
	remove := func(name string) {
		t.Helper()
		until(t, tt, func() bool { return tt.HasExactText(name) })
		explorerMenu(t, tt, name)
		chooseExplorerItem(t, tt, "删除")
	}
	action := loc.FilesMoveToTrash(trashName())
	checkSkip := func() {
		t.Helper()
		remove("first.txt")
		if !tt.Focused(action) || !tt.HasExactText("不再询问") || tt.Checked("不再询问") {
			t.Fatalf("expected a focused delete action and an unchecked option: %q", tt.Texts())
		}
		click(t, tt, "不再询问")
		if !tt.Checked("不再询问") {
			t.Fatal("could not check the delete confirmation option")
		}
	}
	checkSkip()
	tt.Key(0, ui.KeyEscape)
	a.prefs.wait()
	if saved, err := store.Load(""); err != nil || saved[confirmDelete] != "" || a.pref(confirmDelete) != "true" {
		t.Fatalf("cancel changed the delete preference: %v, %v", saved, err)
	}
	if data, err := os.ReadFile(filepath.Join(root, "first.txt")); err != nil || string(data) != "first.txt" || a.files.busy || a.files.confirm.Peek() {
		t.Fatalf("cancel did not keep the file: %q, %v", data, err)
	}

	checkSkip()
	click(t, tt, action)
	until(t, tt, func() bool { return !a.files.busy && !tt.HasExactText("first.txt") })
	a.prefs.wait()
	if saved, err := store.Load(""); err != nil || saved[confirmDelete] != "false" || a.pref(confirmDelete) != "false" {
		t.Fatalf("confirmation did not persist the delete preference: %v, %v", saved, err)
	}
	remove("second.txt")
	if a.files.confirm.Peek() {
		t.Fatal("a clean file still prompted after opting out")
	}
	until(t, tt, func() bool { return !a.files.busy && !tt.HasExactText("second.txt") })
	for _, name := range []string{"first.txt", "second.txt"} {
		if data, err := os.ReadFile(filepath.Join(trash, name)); err != nil || string(data) != name {
			t.Fatalf("trash %s: %q, %v", name, data, err)
		}
	}

	doc := openPreferenceFile(t, a, tt, "dirty.txt")
	tt.Type("draft ")
	remove("dirty.txt")
	if !a.files.confirm.Peek() || !tt.Focused(action) || tt.HasExactText("不再询问") || !tt.HasExactText("如果不保存，你的更改将丢失。") {
		t.Fatalf("missing unsaved changes confirmation: %q", tt.Texts())
	}
	tt.Key(0, ui.KeyEscape)
	if a.files.confirm.Peek() || a.files.busy || a.current() != doc || doc.edit.Buffer.String() != "draft dirty.txt" {
		t.Fatal("cancel lost the unsaved changes")
	}
	checkBytes(t, doc, "dirty.txt")
}

func TestExplorerPasteboardReplacement(t *testing.T) {
	root := t.TempDir()
	write(t, root, "a.txt", "data")
	write(t, root, filepath.Join("dir", "b.txt"), "other")
	a, tt := testApp(t, root)
	until(t, tt, func() bool { return tt.HasExactText("a.txt") })
	explorerMenu(t, tt, "a.txt")
	chooseExplorerItem(t, tt, "剪切")
	tt.SetWindowActive(false)
	// A normal Finder copy of the same path must never cause a move.
	data, err := transfer.FileData(filepath.Join(root, "a.txt"))
	if err != nil {
		t.Fatal(err)
	}
	tt.SetClipboardData(data)
	tt.SetWindowActive(true)
	explorerMenu(t, tt, "dir")
	if a.files.clip.Peek().cut || slices.Contains(openMenuLabels(tt), "粘贴") {
		t.Fatal("stale cut after clipboard replacement")
	}
}

func TestExplorerFailedOperations(t *testing.T) {
	root := t.TempDir()
	write(t, root, "a.txt", "a")
	write(t, root, "b.txt", "b")
	a, tt := testApp(t, root)
	until(t, tt, func() bool { return tt.HasExactText("a.txt") })
	click(t, tt, "a.txt")
	until(t, tt, func() bool { return a.current() != nil })
	doc := a.current()
	tt.Type("edit ")
	explorerMenu(t, tt, "a.txt")
	chooseExplorerItem(t, tt, "重命名…")
	if !tt.Focused(loc.FilesRename("a.txt")) {
		t.Fatalf("rename input not focused: %q", tt.Texts())
	}
	tt.Type("b")
	tt.Key(0, ui.KeyEnter)
	until(t, tt, func() bool { return !a.files.busy })
	if !tt.HasText("已存在同名") {
		t.Fatalf("missing duplicate rename error: %q", tt.Texts())
	}
	a.files.trash = func(string) error { return os.ErrPermission }
	explorerMenu(t, tt, "a.txt")
	chooseExplorerItem(t, tt, "删除")
	if !tt.HasExactText("你正在删除具有未保存更改的 a.txt。是否要继续?") || !tt.HasExactText("如果不保存，你的更改将丢失。") {
		t.Fatalf("missing warning: %q", tt.Texts())
	}
	click(t, tt, loc.FilesMoveToTrash(trashName()))
	until(t, tt, func() bool { return !a.files.busy })
	if a.current() != doc || !doc.modified() || doc.path != filepath.Join(root, "a.txt") || a.files.moving != "" {
		t.Fatal("failed operation changed document state")
	}
	tt.Key(ui.Cmd, ui.KeyS)
	until(t, tt, func() bool { return !doc.modified() })
	for name, want := range map[string]string{"a.txt": "edit a", "b.txt": "b"} {
		if got, err := os.ReadFile(filepath.Join(root, name)); err != nil || string(got) != want {
			t.Fatalf("%s = %q, %v", name, got, err)
		}
	}
}

func TestExplorerTrashKeepsInterveningEdits(t *testing.T) {
	root, trash := t.TempDir(), t.TempDir()
	write(t, root, "a.txt", "a")
	a, tt := testApp(t, root)
	until(t, tt, func() bool { return tt.HasExactText("a.txt") })
	click(t, tt, "a.txt")
	until(t, tt, func() bool { return a.current() != nil })
	d := a.current()
	resume := make(chan struct{})
	a.files.trash = func(path string) error { <-resume; return os.Rename(path, filepath.Join(trash, "a.txt")) }
	explorerMenu(t, tt, "a.txt")
	chooseExplorerItem(t, tt, "删除")
	click(t, tt, loc.FilesMoveToTrash(trashName()))
	d.edit.Insert("keep ")
	close(resume)
	until(t, tt, func() bool { return !a.files.busy })
	if a.current() != d || d.edit.Buffer.String() != "keep a" {
		t.Fatal("lost edit after confirmation")
	}
}

func TestExplorerNewNameRetry(t *testing.T) {
	root := t.TempDir()
	write(t, root, "go.mod", "keep")
	a, tt := testApp(t, root)
	until(t, tt, func() bool { return tt.HasExactText("go.mod") })
	click(t, tt, "工作区目录")
	explorerMenu(t, tt, "工作区目录")
	chooseExplorerItem(t, tt, "新建文件…")
	until(t, tt, func() bool { return tt.Focused("新建文件") })
	tt.Key(0, ui.KeyEnter)
	if !tt.HasText("名称不能为空") || !tt.Focused("新建文件") {
		t.Fatal(tt.Texts())
	}
	tt.Type("go.mod")
	if !tt.HasText("已存在同名") {
		t.Fatal("missing inline conflict warning")
	}
	tt.Key(0, ui.KeyEnter)
	until(t, tt, func() bool { return !a.files.busy && tt.HasText("已存在同名") })
	if !tt.Focused("新建文件") || a.current() != nil {
		t.Fatalf("name conflict: %q", tt.Texts())
	}
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("lib/src/新建.go")
	tt.Key(0, ui.KeyEnter)
	until(t, tt, func() bool {
		row, ok := tt.AccessByRole(ui.RoleTreeItem, "新建.go")
		return a.current() != nil && ok && row.Level == 3 && row.Selected
	})
	if a.current().path != filepath.Join(root, "lib", "src", "新建.go") || !a.current().edit.Focused() {
		t.Fatal("new file was not focused")
	}
	if got, err := os.ReadFile(filepath.Join(root, "go.mod")); err != nil || string(got) != "keep" {
		t.Fatalf("existing file changed: %q %v", got, err)
	}
}

func TestExplorerNewFolderWithinFolder(t *testing.T) {
	root := t.TempDir()
	write(t, root, "src/readme", "keep")
	a, tt := testApp(t, root)
	until(t, tt, func() bool { return tt.HasExactText("src") })
	explorerMenu(t, tt, "src")
	chooseExplorerItem(t, tt, "新建文件夹…")
	tt.Type("nested")
	tt.Key(0, ui.KeyEnter)
	until(t, tt, func() bool {
		row, ok := tt.AccessByRole(ui.RoleTreeItem, "nested")
		return ok && row.Expandable && row.Level == 2 && row.Selected
	})
	if !tt.Focused("文件树") || a.current() != nil {
		t.Fatalf("new folder: %q", tt.Texts())
	}
}

func TestExplorerNewFileFromEmptyHint(t *testing.T) {
	for _, goos := range []string{"darwin", "windows", "linux"} {
		t.Run(goos, func(t *testing.T) {
			root := t.TempDir()
			a, tt := testAppOnPlatform(t, root, goos, 1180, 760)
			until(t, tt, func() bool { return tt.HasExactText("文件夹为空") })
			explorerMenu(t, tt, "文件夹为空")
			chooseExplorerItem(t, tt, "新建文件…")
			tt.Type("note.txt")
			if tt.HasExactText("文件夹为空") {
				t.Fatal("empty hint overlaps input")
			}
			// A right-click in the field should edit its text, never submit it.
			menu := explorerMenu(t, tt, "新建文件")
			if slices.Contains(menu, "新建文件…") || a.files.busy {
				t.Fatalf("unexpected input menu: %q", menu)
			}
			if !a.usesPopoverMenus() && !tt.Focused("新建文件") {
				t.Fatalf("input lost focus on system menu: %q", menu)
			}
			closeOpenMenu(tt)
			if !tt.Focused("新建文件") || a.files.busy {
				t.Fatalf("input lost focus after closing menu: %q", tt.Texts())
			}
			tt.Key(0, ui.KeyEnter)
			until(t, tt, func() bool { return a.current() != nil })
			tt.Type("abc")
			if !a.current().modified() || a.current().path != filepath.Join(root, "note.txt") {
				t.Fatal("new file was not editable")
			}
		})
	}
}

func TestExplorerOpenToSideAndFileTerminal(t *testing.T) {
	root := t.TempDir()
	write(t, root, "a.txt", "alpha")
	write(t, root, filepath.Join("sub", "b.txt"), "beta")
	a, tt := testApp(t, root)
	openPreferenceFile(t, a, tt, "a.txt")
	click(t, tt, "sub")
	until(t, tt, func() bool { return tt.HasExactText("b.txt") })

	// Open in integrated terminal from a file opens its parent folder.
	sessions := fakeTerminals(a)
	explorerMenu(t, tt, "b.txt")
	chooseExplorerItem(t, tt, loc.OpenInTerminal())
	if len(*sessions) != 1 || (*sessions)[0].dir != filepath.Join(root, "sub") {
		t.Fatalf("file terminal dir = %+v, want %q", *sessions, filepath.Join(root, "sub"))
	}

	// Open to the side from context menu creates a right split keeping a.txt on the left.
	explorerMenu(t, tt, "b.txt")
	chooseExplorerItem(t, tt, loc.FilesOpenToSide())
	until(t, tt, func() bool {
		return len(a.tabs.layout.Peek().groups()) == 2 && a.current() != nil && a.current().title() == "b.txt"
	})
	groups := a.tabs.layout.Peek().groups()
	if groups[0].current().title() != "a.txt" || groups[1].current().title() != "b.txt" {
		t.Fatalf("unexpected split tabs: left=%v right=%v", groups[0].current().title(), groups[1].current().title())
	}

	// Ctrl+Enter on a focused file in the tree opens it to the side of the active group.
	a.selectGroup(groups[0])
	tt.Frame()
	explorerMenu(t, tt, "a.txt")
	closeOpenMenu(tt)
	tt.Key(ui.Ctrl, ui.KeyEnter)
	until(t, tt, func() bool {
		return a.tabs.active.Peek() == groups[1] && a.current().title() == "a.txt"
	})
	if groups[0].current().edit.Buffer != groups[1].current().edit.Buffer {
		t.Fatal("open to side did not share the live buffer for an already-open file")
	}
}

func TestExplorerSelectForCompare(t *testing.T) {
	root, git := gitWorkspace(t)
	write(t, root, "left.txt", "one\ntwo\n")
	write(t, root, "right.txt", "one\nTWO\n")
	git("add", ".")
	git("commit", "-m", "init")
	a, tt := testApp(t, root)
	d := openPreferenceFile(t, a, tt, "left.txt")
	d.edit.Insert("draft ")

	explorerMenu(t, tt, "left.txt")
	if slices.Contains(openMenuLabels(tt), loc.FilesCompareWithSelected()) {
		t.Fatal("compare with selected should be hidden before selection")
	}
	chooseExplorerItem(t, tt, loc.FilesSelectForCompare())

	// Same file should not offer comparing with itself.
	if slices.Contains(explorerMenu(t, tt, "left.txt"), loc.FilesCompareWithSelected()) {
		t.Fatal("file offered to compare with itself")
	}
	closeOpenMenu(tt)

	menu := explorerMenu(t, tt, "right.txt")
	if !slices.Contains(menu, loc.FilesCompareWithSelected()) {
		t.Fatalf("missing compare with selected: %q", menu)
	}
	chooseExplorerItem(t, tt, loc.FilesCompareWithSelected())
	until(t, tt, func() bool { return a.current() != nil && a.current().isFileCompare() })
	cmpDoc := a.current()
	if cmpDoc.title() != "left.txt ↔ right.txt" {
		t.Fatalf("unexpected compare title: %q", cmpDoc.title())
	}
	if cmpDoc.diff.Old.String() != "draft one\ntwo\n" || cmpDoc.diff.New.String() != "one\nTWO\n" {
		t.Fatalf("unexpected diff sides: old=%q new=%q", cmpDoc.diff.Old.String(), cmpDoc.diff.New.String())
	}

	// A Git refresh must never close a file-to-file comparison.
	until(t, tt, func() bool { return a.git.Peek() != nil })
	next := *a.git.Peek()
	a.git.Set(&next)
	tt.Frame()
	if a.current() != cmpDoc {
		t.Fatal("Git refresh closed the file comparison tab")
	}

	// Closing and reopening restores the file comparison.
	tt.Key(ui.Cmd, ui.KeyW)
	if a.current() == cmpDoc {
		t.Fatal("failed to close file comparison tab")
	}
	tt.Key(ui.Cmd|ui.Shift, ui.KeyT)
	until(t, tt, func() bool { return a.current() != nil && a.current().isFileCompare() })
	if a.current().title() != "left.txt ↔ right.txt" {
		t.Fatalf("reopened compare title = %q", a.current().title())
	}
}

func TestExplorerOpenGitChangesAndTimeline(t *testing.T) {
	root, git := gitWorkspace(t)
	write(t, root, "clean.txt", "clean\n")
	write(t, root, "both.txt", "base\n")
	git("add", ".")
	git("commit", "-m", "initial commit")
	write(t, root, "both.txt", "staged\n")
	git("add", "both.txt")
	write(t, root, "both.txt", "working\n")

	a, tt := testApp(t, root)
	until(t, tt, func() bool { return a.git.Peek() != nil && len(a.git.Peek().Changes) == 2 && tt.HasExactText("both.txt") })

	cleanMenu := explorerMenu(t, tt, "clean.txt")
	if slices.Contains(cleanMenu, loc.GitOpenChanges()) || slices.Contains(cleanMenu, loc.CmdOpenStaged()) {
		t.Fatalf("clean file should not offer git diff actions: %q", cleanMenu)
	}
	closeOpenMenu(tt)

	bothMenu := explorerMenu(t, tt, "both.txt")
	if !slices.Contains(bothMenu, loc.GitOpenChanges()) || !slices.Contains(bothMenu, loc.CmdOpenStaged()) {
		t.Fatalf("partially staged file missing git diff actions: %q", bothMenu)
	}
	chooseExplorerItem(t, tt, loc.GitOpenChanges())
	until(t, tt, func() bool { return a.current() != nil && a.current().diff != nil && !a.current().change.Staged })
	if a.current().diff.Old.String() != "staged\n" || a.current().diff.New.String() != "working\n" {
		t.Fatalf("working diff mismatch: old=%q new=%q", a.current().diff.Old.String(), a.current().diff.New.String())
	}

	explorerMenu(t, tt, "both.txt")
	chooseExplorerItem(t, tt, loc.CmdOpenStaged())
	until(t, tt, func() bool { return a.current() != nil && a.current().diff != nil && a.current().change.Staged })
	if a.current().diff.Old.String() != "base\n" || a.current().diff.New.String() != "staged\n" {
		t.Fatalf("staged diff mismatch: old=%q new=%q", a.current().diff.Old.String(), a.current().diff.New.String())
	}

	// Open Timeline opens the file and expands the timeline section.
	if !a.timelineFolded.Peek() {
		t.Fatal("timeline should start collapsed")
	}
	explorerMenu(t, tt, "clean.txt")
	chooseExplorerItem(t, tt, loc.FilesOpenTimeline())
	until(t, tt, func() bool { return !a.timelineFolded.Peek() && a.current() != nil && a.current().title() == "clean.txt" && tt.HasText("initial commit") })
}

func clickRowWith(t *testing.T, tt *ui.Tester, target string, mods ui.Modifiers) {
	t.Helper()
	tt.HoldModifiers(mods)
	defer tt.HoldModifiers(0)
	if err := tt.Click(target); err != nil {
		t.Fatal(err)
	}
}

func TestExplorerMultiSelectCompare(t *testing.T) {
	root := t.TempDir()
	write(t, root, "a.txt", "alpha\n")
	write(t, root, "b.txt", "beta\n")
	write(t, root, "c.txt", "gamma\n")
	a, tt := testApp(t, root)
	until(t, tt, func() bool { return tt.HasExactText("c.txt") })

	// Normal click opens a.txt; Cmd+Click adds c.txt without opening it.
	click(t, tt, "a.txt")
	until(t, tt, func() bool { return a.current() != nil && a.current().title() == "a.txt" })
	clickRowWith(t, tt, "c.txt", ui.Cmd)
	if a.current().title() != "a.txt" {
		t.Fatalf("Cmd+Click should not open c.txt, current = %q", a.current().title())
	}
	for _, name := range []string{"a.txt", "c.txt"} {
		if row, ok := tt.AccessByRole(ui.RoleTreeItem, name); !ok || !row.Selected {
			t.Fatalf("%q should be selected in multi-selection", name)
		}
	}

	// Right-clicking an already-selected row keeps the multi-selection and offers Compare Selected.
	menu := explorerMenu(t, tt, "c.txt")
	wantTwo := []string{"在侧边打开", "比较已选项目", "-", "剪切", "复制", "-", "复制路径", "复制相对路径", "-", "删除"}
	if !slices.Equal(menu, wantTwo) {
		t.Fatalf("unexpected 2-file menu: %q, want %q", menu, wantTwo)
	}
	chooseExplorerItem(t, tt, loc.FilesCompareSelected())
	until(t, tt, func() bool { return a.current() != nil && a.current().isFileCompare() })
	if a.current().title() != "a.txt ↔ c.txt" {
		t.Fatalf("compare title = %q, want a.txt ↔ c.txt", a.current().title())
	}
	if a.current().diff.Old.String() != "alpha\n" || a.current().diff.New.String() != "gamma\n" {
		t.Fatalf("unexpected diff contents: old=%q new=%q", a.current().diff.Old.String(), a.current().diff.New.String())
	}

	// Shift+Click selects a contiguous range of 3 files; Compare Selected is hidden for 3 items.
	click(t, tt, "a.txt")
	until(t, tt, func() bool { return a.current() != nil && a.current().title() == "a.txt" })
	clickRowWith(t, tt, "c.txt", ui.Shift)
	for _, name := range []string{"a.txt", "b.txt", "c.txt"} {
		if row, ok := tt.AccessByRole(ui.RoleTreeItem, name); !ok || !row.Selected {
			t.Fatalf("%q should be selected after Shift+Click", name)
		}
	}
	menu = explorerMenu(t, tt, "b.txt")
	if slices.Contains(menu, loc.FilesCompareSelected()) || !slices.Contains(menu, loc.Delete()) {
		t.Fatalf("unexpected 3-file menu: %q", menu)
	}
	closeOpenMenu(tt)

	// Escape collapses multi-selection to the single lead item.
	tt.Key(0, ui.KeyEscape)
	if row, ok := tt.AccessByRole(ui.RoleTreeItem, "a.txt"); ok && row.Selected {
		t.Fatal("Escape did not collapse multi-selection")
	}

	// Right-clicking an unselected row replaces multi-selection with that single item.
	click(t, tt, "a.txt")
	clickRowWith(t, tt, "c.txt", ui.Cmd)
	menu = explorerMenu(t, tt, "b.txt")
	if !slices.Contains(menu, loc.FilesSelectForCompare()) || slices.Contains(menu, loc.FilesCompareSelected()) {
		t.Fatalf("right-click on unselected row did not switch to single-item menu: %q", menu)
	}
	closeOpenMenu(tt)
}

func TestExplorerMultiSelectActions(t *testing.T) {
	root, trash := t.TempDir(), t.TempDir()
	write(t, root, "a.txt", "alpha")
	write(t, root, "b.txt", "beta")
	write(t, root, "c.txt", "gamma")
	write(t, root, filepath.Join("dest", "keep.txt"), "keep")
	a, tt := testApp(t, root)
	until(t, tt, func() bool { return tt.HasExactText("dest") && tt.HasExactText("c.txt") })
	a.files.trash = func(path string) error { return os.Rename(path, filepath.Join(trash, filepath.Base(path))) }

	// Multi-select a.txt and b.txt for Copy Path, Copy Relative Path, Open to Side, and Cut+Paste.
	click(t, tt, "a.txt")
	until(t, tt, func() bool { return a.current() != nil && a.current().title() == "a.txt" })
	clickRowWith(t, tt, "b.txt", ui.Cmd)

	explorerMenu(t, tt, "b.txt")
	chooseExplorerItem(t, tt, loc.CopyPath())
	wantAbs := filepath.Join(root, "a.txt") + "\n" + filepath.Join(root, "b.txt")
	if got := tt.Clipboard(); got != wantAbs {
		t.Fatalf("multi copy path = %q, want %q", got, wantAbs)
	}

	explorerMenu(t, tt, "b.txt")
	chooseExplorerItem(t, tt, loc.CopyRelativePath())
	if got := tt.Clipboard(); got != "a.txt\nb.txt" {
		t.Fatalf("multi copy relative path = %q, want %q", got, "a.txt\nb.txt")
	}

	// Open multiple selected files to the side creates one side group with both files.
	explorerMenu(t, tt, "b.txt")
	chooseExplorerItem(t, tt, loc.FilesOpenToSide())
	until(t, tt, func() bool {
		groups := a.tabs.layout.Peek().groups()
		return len(groups) == 2 && len(groups[1].tabs.Peek()) == 2
	})

	// Multi-cut a.txt and b.txt and paste both into dest.
	click(t, tt, "a.txt")
	clickRowWith(t, tt, "b.txt", ui.Cmd)
	explorerMenu(t, tt, "b.txt")
	chooseExplorerItem(t, tt, loc.Cut())
	explorerMenu(t, tt, "dest")
	chooseExplorerItem(t, tt, loc.Paste())
	until(t, tt, func() bool {
		rowA, okA := tt.AccessByRole(ui.RoleTreeItem, "a.txt")
		rowB, okB := tt.AccessByRole(ui.RoleTreeItem, "b.txt")
		return okA && okB && rowA.Level == 2 && rowB.Level == 2 && !a.files.busy
	})
	for _, name := range []string{"a.txt", "b.txt"} {
		if _, err := os.Stat(filepath.Join(root, name)); !os.IsNotExist(err) {
			t.Fatalf("%s still at old location after multi-cut: %v", name, err)
		}
	}

	// Multi-delete with one dirty file warns with counts, then moves both to trash.
	click(t, tt, "a.txt")
	until(t, tt, func() bool { return a.current() != nil && a.current().path == filepath.Join(root, "dest", "a.txt") && a.current().edit.Focused() })
	tt.Type("edited ")
	if !a.current().modified() {
		t.Fatal("failed to edit moved a.txt")
	}
	click(t, tt, "a.txt")
	clickRowWith(t, tt, "b.txt", ui.Cmd)
	explorerMenu(t, tt, "b.txt")
	chooseExplorerItem(t, tt, loc.Delete())
	if !tt.HasExactText(loc.FilesDeleteDirtyMany(2, 1)) || !tt.HasExactText(loc.FilesUnsavedLoss()) {
		t.Fatalf("missing multi-delete dirty warning: %q", tt.Texts())
	}
	click(t, tt, loc.FilesMoveToTrash(trashName()))
	until(t, tt, func() bool { return !a.files.busy && !tt.HasExactText("a.txt") && !tt.HasExactText("b.txt") })
	for _, name := range []string{"a.txt", "b.txt"} {
		if _, err := os.Stat(filepath.Join(trash, name)); err != nil {
			t.Fatalf("%s missing from trash: %v", name, err)
		}
	}

	// Multi-delete of clean items shows count confirmation.
	click(t, tt, "c.txt")
	clickRowWith(t, tt, "keep.txt", ui.Cmd)
	explorerMenu(t, tt, "keep.txt")
	chooseExplorerItem(t, tt, loc.Delete())
	if !tt.HasExactText(loc.FilesConfirmDeleteMany(2)) {
		t.Fatalf("missing clean multi-delete confirmation: %q", tt.Texts())
	}
	click(t, tt, loc.FilesMoveToTrash(trashName()))
	until(t, tt, func() bool { return !a.files.busy && !tt.HasExactText("c.txt") && !tt.HasExactText("keep.txt") })
}

func TestExplorerCreatePositionAndKeyInput(t *testing.T) {
	root := t.TempDir()
	write(t, root, filepath.Join("assets", "logo.svg"), "<svg/>")
	write(t, root, filepath.Join("src", "alpha", "a.go"), "package alpha")
	write(t, root, filepath.Join("src", "beta", "b.go"), "package beta")
	write(t, root, filepath.Join("src", "main.go"), "package main")
	write(t, root, "a.txt", "a")
	write(t, root, "z.txt", "z")
	a, tt := testApp(t, root)
	until(t, tt, func() bool { return tt.HasExactText("z.txt") })

	findY := func(label string) float32 {
		t.Helper()
		r, ok := tt.Find(label)
		if !ok {
			t.Fatalf("missing %q in %q", label, tt.Texts())
		}
		return r.Y
	}
	pressHeader := func(label string) {
		t.Helper()
		if err := tt.Hover(loc.FilesWorkspaceFolder()); err != nil {
			t.Fatal(err)
		}
		click(t, tt, label)
	}

	// Root New File sits after all folders and before all files, matching VS Code.
	pressHeader(loc.FilesNewFileMenu())
	until(t, tt, func() bool { return tt.Focused(loc.FilesNewFile()) })
	if row, ok := tt.AccessByRole(ui.RoleTreeItem, loc.FilesNewFile()); !ok || row.Expandable {
		t.Fatalf("new file row should not show a folder chevron: ok=%v expandable=%v", ok, row.Expandable)
	}
	if yAssets, ySrc, yIn, yA, yZ := findY("assets"), findY("src"), findY(loc.FilesNewFile()), findY("a.txt"), findY("z.txt"); !(yAssets < ySrc && ySrc < yIn && yIn < yA && yA < yZ) {
		t.Fatalf("root new file Y order wrong: assets=%v src=%v input=%v a.txt=%v z.txt=%v", yAssets, ySrc, yIn, yA, yZ)
	}
	// Typing keys and vertical navigation must not trigger tree type-ahead or selection changes.
	tt.Key(0, ui.KeyA)
	tt.Key(0, ui.KeyDown)
	tt.Key(0, ui.KeyUp)
	if row, ok := tt.AccessByRole(ui.RoleTreeItem, "assets"); ok && row.Selected {
		t.Fatal("typing in new file input triggered tree type-ahead and selected assets")
	}
	if !tt.Focused(loc.FilesNewFile()) {
		t.Fatal("new file input lost focus after key presses")
	}
	tt.Key(0, ui.KeyEscape)

	// Root New Folder sits above all folders with a folder chevron, matching VS Code.
	pressHeader(loc.FilesNewFolderMenu())
	until(t, tt, func() bool { return tt.Focused(loc.FilesNewFolder()) })
	if row, ok := tt.AccessByRole(ui.RoleTreeItem, loc.FilesNewFolder()); !ok || !row.Expandable {
		t.Fatalf("new folder row should show a folder chevron: ok=%v expandable=%v", ok, row.Expandable)
	}
	if yIn, yAssets, yA := findY(loc.FilesNewFolder()), findY("assets"), findY("a.txt"); !(yIn < yAssets && yAssets < yA) {
		t.Fatalf("root new folder Y order wrong: input=%v assets=%v a.txt=%v", yIn, yAssets, yA)
	}
	tt.Key(0, ui.KeyA)
	if row, ok := tt.AccessByRole(ui.RoleTreeItem, "assets"); ok && row.Selected {
		t.Fatal("typing in new folder input triggered tree type-ahead and selected assets")
	}
	tt.Type("app")
	tt.Key(0, ui.KeyEnter)
	until(t, tt, func() bool { return !a.files.busy && tt.HasExactText("app") })

	// Collapsed subfolder New File expands the folder and places input after its subfolders.
	explorerMenu(t, tt, "src")
	chooseExplorerItem(t, tt, loc.FilesNewFileMenu())
	until(t, tt, func() bool {
		return tt.Focused(loc.FilesNewFile()) && tt.HasExactText("beta") && tt.HasExactText("main.go")
	})
	if ySrc, yAlpha, yBeta, yIn, yMain := findY("src"), findY("alpha"), findY("beta"), findY(loc.FilesNewFile()), findY("main.go"); !(ySrc < yAlpha && yAlpha < yBeta && yBeta < yIn && yIn < yMain) {
		t.Fatalf("subfolder new file Y order wrong: src=%v alpha=%v beta=%v input=%v main.go=%v", ySrc, yAlpha, yBeta, yIn, yMain)
	}
	tt.Type("util.go")
	tt.Key(0, ui.KeyEnter)
	until(t, tt, func() bool { return a.current() != nil && a.current().path == filepath.Join(root, "src", "util.go") })

	// Subfolder New Folder sits directly under its parent folder, before sibling subfolders.
	explorerMenu(t, tt, "src")
	chooseExplorerItem(t, tt, loc.FilesNewFolderMenu())
	until(t, tt, func() bool { return tt.Focused(loc.FilesNewFolder()) })
	if ySrc, yIn, yAlpha := findY("src"), findY(loc.FilesNewFolder()), findY("alpha"); !(ySrc < yIn && yIn < yAlpha) {
		t.Fatalf("subfolder new folder Y order wrong: src=%v input=%v alpha=%v", ySrc, yIn, yAlpha)
	}
	tt.Key(0, ui.KeyEscape)

	// Rename input must also ignore tree type-ahead when letter keys are pressed.
	explorerMenu(t, tt, "z.txt")
	chooseExplorerItem(t, tt, loc.RenameMenu())
	tt.Key(0, ui.KeyA)
	if row, ok := tt.AccessByRole(ui.RoleTreeItem, "assets"); ok && row.Selected {
		t.Fatal("typing in rename input triggered tree type-ahead and selected assets")
	}
	tt.Key(0, ui.KeyEscape)
}

func TestExplorerNewFileScrollsPastManyFolders(t *testing.T) {
	root := t.TempDir()
	for i := range 35 {
		write(t, root, filepath.Join("dir-"+string(rune('a'+i/26))+string(rune('a'+i%26)), "keep.txt"), "keep")
	}
	write(t, root, "root.txt", "root")
	a, tt := testApp(t, root)
	until(t, tt, func() bool { return tt.HasExactText("dir-aa") })

	if err := tt.Hover(loc.FilesWorkspaceFolder()); err != nil {
		t.Fatal(err)
	}
	click(t, tt, loc.FilesNewFileMenu())
	until(t, tt, func() bool { return tt.Focused(loc.FilesNewFile()) })
	tt.Type("after-dirs.txt")
	tt.Key(0, ui.KeyEnter)
	until(t, tt, func() bool { return a.current() != nil && a.current().path == filepath.Join(root, "after-dirs.txt") })
}
