package app

import (
	"slices"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"mte/internal/loc"
)

type paletteCommand struct {
	group, title, aliases, shortcut string
	run                             func()
}

type commandList []paletteCommand

func (cmds *commandList) add(group, title, aliases, shortcut string, run func()) {
	*cmds = append(*cmds, paletteCommand{group, title, aliases, shortcut, run})
}

func (cmd paletteCommand) id() string { return cmd.group + "：" + cmd.title }

// Build from the same actions and context as the menus. Commands are never
// evaluated as shell text, even when no command matches what was typed.
func (a *app) availableCommands() commandList {
	var cmds commandList
	d := a.current()
	cmds.add(loc.CmdPreferences(), loc.CmdSettings(), "settings preferences", a.keys.text("workbench.settings"), a.openSettings)
	cmds.add(loc.CmdPreferences(), loc.KeyboardShortcuts(), "keyboard shortcuts keybindings", a.keys.text("workbench.keys"), a.openKeybindings)
	cmds.add(loc.CmdPreferences(), loc.ConfigureSnippets(), "Configure Snippets 自定义代码片段", "", a.configureSnippets)
	cmds.add(loc.CmdPreferences(), loc.LspConfigureServers(), "Configure Language Servers LSP 语言服务器配置", "", func() { a.openSettingsAt(lspServers) })
	cmds.add(loc.CmdPreferences(), loc.ColorTheme(), "color theme 切换主题 配色", "", a.openThemePicker)
	cmds.add(loc.CmdPreferences(), loc.CheckForUpdates(), "check for updates auto update 检查更新 自动更新", "", a.checkForUpdates)
	if supportsCLIInstallCommand() {
		cmds.add(loc.CmdShellCommand(), loc.CmdInstallCLI(), "shell command install mte cli path terminal 安装命令行", "", a.installCLICommandUI)
		cmds.add(loc.CmdShellCommand(), loc.CmdUninstallCLI(), "shell command uninstall remove mte cli path terminal 卸载命令行", "", a.uninstallCLICommandUI)
	}
	if supportsSystemContextMenu() {
		cmds.add(loc.CmdSystemMenu(), loc.CmdInstallContextMenu(), "context menu open with mte explorer file manager 右键菜单 添加 系统菜单", "", a.installSystemContextMenuUI)
		cmds.add(loc.CmdSystemMenu(), loc.CmdUninstallContextMenu(), "context menu remove uninstall open with mte 右键菜单 移除 系统菜单", "", a.uninstallSystemContextMenuUI)
	}
	cmds.add(loc.File(), loc.OpenFileMenu(), "open file", a.keys.text("workbench.openFile"), func() { a.choosePath(false) })
	cmds.add(loc.File(), loc.OpenFolderMenu(), "open folder workspace 打开工作区", a.keys.text("workbench.openFolder"), func() { a.choosePath(true) })
	if a.manager != nil {
		cmds.add(loc.File(), loc.OpenFolderNewWindow(), "open folder in new window 新窗口打开文件夹", a.keys.text("workbench.openFolderNewWindow"), a.chooseFolderNewWindow)
	}
	if len(a.history.recent.Get()) > 0 {
		cmds.add(loc.File(), loc.OpenRecentMenu(), "open recent 打开最近", a.keys.text("workbench.openRecent"), func() { a.openRecentPicker(false) })
		if a.manager != nil {
			cmds.add(loc.File(), loc.OpenRecentNewWindow(), "open recent in new window 在新窗口中打开最近", a.keys.text("workbench.openRecentNewWindow"), func() { a.openRecentPicker(true) })
		}
	}
	cmds.add(loc.CmdNavigation(), loc.QuickFiles(), "quick open 按文件名查找 搜索文件", a.keys.text("workbench.quickOpen"), a.quickOpen)
	if d != nil && !d.showingPreview() {
		cmds.add(loc.CmdNavigation(), loc.QuickJump(), "go to line 跳转到行", a.keys.text("editor.goToLine"), a.startJump)
		cmds.add(loc.CmdNavigation(), loc.QuickSymbol(), "go to symbol 搜索当前文件的符号", "", func() { a.quickMode("@") })
	}
	if d != nil {
		if d.canSave() && !pathInside(d.path, a.files.moving) {
			cmds.add(loc.File(), loc.Save(), "save", a.keys.text("workbench.save"), a.saveCurrent)
		}
		cmds.add(loc.File(), loc.CloseTab(), "close editor 关闭当前文件", a.keys.text("workbench.close"), a.closeCurrent)
	}
	cmds.add(loc.View(), loc.ToggleSidebar(), "toggle sidebar 显示侧边栏 隐藏侧边栏", a.keys.text("workbench.sidebar"), a.toggleSidebar)
	cmds.add(loc.View(), loc.ToggleSecondarySidebar(), "toggle secondary side bar auxiliary 辅助侧边栏 右侧栏", a.keys.text("workbench.secondarySidebar"), a.toggleSecondarySidebar)
	cmds.add(loc.View(), loc.ResetViewLocations(), "reset view locations 恢复默认面板布局 重置视图位置", "", a.resetAllViewLocations)
	a.fileAndNavigationCommands(&cmds, d)
	if m := a.currentView().merge; m != nil && m.g != nil {
		m.commands(a, &cmds)
	}
	a.terminalCommands(&cmds)
	cmds.add(loc.View(), loc.LspShowProblems(), "Problems 问题面板 诊断 diagnostics", "", a.toggleProblemsPanel)
	cmds.add(loc.View(), loc.OutputShow(), "Output 输出面板 日志", "", a.toggleOutputPanel)
	cmds.add(loc.View(), loc.OutputClear(), "Clear Output 清除输出", "", func() {
		snap := a.output.activeChannelSnapshot(a.output.selected.Peek())
		a.output.clearChannel(snap.meta.id)
	})
	cmds.add(loc.View(), loc.LspShowOutput(), "LSP Output 语言服务器输出 日志", "", func() { a.showLSPOutputPanel("") })
	cmds.add(loc.CmdEditor(), loc.LspRestartServer(), "Restart Language Server 重启语言服务器 LSP", "", func() { a.lsp.restartForDocument(a, d) })
	cmds.add(loc.View(), loc.ShowExplorer(), "show explorer", a.keys.text("workbench.explorer"), func() { a.showPanel(explorer) })
	cmds.add(loc.View(), loc.CmdShowSource(), "source control git", a.keys.text("workbench.git"), func() { a.showPanel(source) })
	if a.root.Get() != "" {
		cmds.add(loc.CmdNavigation(), loc.QuickWorkspaceSymbol(), "go to symbol in workspace # 搜索工作区的符号", "", func() { a.quickMode("#") })
		cmds.add(loc.Search(), loc.QuickText(), "quick text search % 快速搜索工作区内容", "", func() { a.quickMode("%") })
		cmds.add(loc.Search(), loc.FindInFiles(), "find in files 全局搜索 工作区搜索", a.keys.text("workbench.find"), func() { a.find(1) })
		cmds.add(loc.Search(), loc.CmdSearchByName(), "search files by name", "", func() { a.find(0) })
		cmds.add(loc.View(), loc.CmdRefreshExplorer(), "refresh explorer 重新加载工作区", "", a.reload)
	}
	if a.manager != nil {
		cmds.add(loc.Window(), loc.NewWindow(), "new window 新建窗口", a.keys.text("workbench.newWindow"), a.openNewWindow)
		cmds.add(loc.Window(), loc.SwitchWindow(), "switch window 切换窗口", a.keys.text("workbench.switchWindow"), a.switchWindowPicker)
	}
	if a.win != nil || a.manager != nil {
		cmds.add(loc.Window(), loc.CmdCloseWindow(), "close window 关闭窗口", a.keys.text("workbench.closeWindow"), a.closeCurrentWindow)
	}
	if a.win != nil {
		cmds.add(loc.View(), loc.CmdFullScreen(), "toggle full screen", "", a.win.ToggleFullScreen)
	}
	if d != nil && !d.showingPreview() {
		if d.edit != nil {
			a.documentCommands(&cmds, d)
		}
		a.editorCommands(&cmds, d)
	}
	if a.panel.Get() == explorer && !a.hidden.Get() && a.explorerCommands != nil {
		a.explorerCommands(&cmds)
	}
	a.gitCommands(&cmds, d)
	return cmds
}

func (a *app) documentCommands(cmds *commandList, d *document) {
	cmds.add(loc.CmdEditor(), loc.CmdChangeLanguage(), "选择语言 change language mode", "", func() { a.pickLanguage(d) })
	if d.edit.ReadOnly {
		return
	}

	cmds.add(loc.CmdEditor(), loc.LspFormatDocument(), "Format Document 格式化文档 LSP Formatter", "", func() { a.formatDocument(d, nil) })
	if sel := d.edit.Selection(); sel.Start() != sel.End() {
		cmds.add(loc.CmdEditor(), loc.FormatSelection(), "Format Selection 格式化选择 格式化选定内容 LSP Formatter", "", func() { a.formatSelection(d) })
	}
	cmds.add(loc.CmdEditor(), loc.LspCodeActions(), "Code Actions Quick Fix 快速修复 自动导包 LSP", a.keys.text("workbench.lsp.codeActions"), func() { a.requestLSPCodeActions(d) })
	cmds.add(loc.CmdEditor(), loc.LspRenameSymbol(), "Rename Symbol 重命名符号 LSP", a.keys.text("workbench.lsp.rename"), func() { a.startLSPRename(d) })
	cmds.add(loc.CmdGo(), loc.LspGoToTypeDefinition(), "Go to Type Definition 转到类型定义 LSP", a.keys.text("workbench.lsp.typeDefinition"), func() { a.goToLSPTypeDefinition(d) })
	cmds.add(loc.CmdGo(), loc.LspFindReferences(), "Find All References 查找所有引用 LSP", a.keys.text("workbench.lsp.references"), func() { a.findLSPReferences(d) })
	cmds.add(loc.CmdEditor(), loc.LspSignatureHelp(), "Signature Help Parameter Hints 参数提示 LSP", a.keys.text("workbench.lsp.signatureHelp"), func() { a.requestLSPSignatureHelp(d, 1, "") })
	cmds.add(loc.CmdGo(), loc.LspNextProblem(), "Next Problem 下一个问题 diagnostic", "", func() { a.jumpDiagnostic(d, true) })
	cmds.add(loc.CmdGo(), loc.LspPreviousProblem(), "Previous Problem 上一个问题 diagnostic", "", func() { a.jumpDiagnostic(d, false) })

	cmds.add(loc.CmdEditor(), loc.StatusIndent(), "indentation 更改缩进", "", func() { a.pickIndent(d) })
	cmds.add(loc.CmdEditor(), loc.InsertSnippet(), "Insert Snippet 插入代码片段", "", func() { a.pickSnippet(d) })
	if !d.saving.Get() {
		cmds.add(loc.File(), loc.CmdChangeEncoding(), "选择编码 change file encoding", "", func() { a.encodingAction(d) })
		cmds.add(loc.File(), loc.CmdChangeEnding(), "选择换行符 change end of line sequence eol crlf", "", func() { a.pickEnding(d) })
		for _, item := range encodingActions() {
			if d.isUntitled() && item.ID == "reopen" {
				continue
			}
			cmds.add(loc.File(), item.Title, item.Keywords, "", func() { a.runEncoding(d, item.ID) })
		}
	}
	for _, item := range indentActions() {
		if item.ID != "trim" { // Also registered by the editor.
			cmds.add(loc.CmdEditor(), item.Title, item.Keywords, "", func() { a.runIndent(d, item.ID) })
		}
	}
}

func compactCommand(text string) string {
	return strings.Join(strings.Fields(strings.ToLower(text)), "")
}

// Retain the menu order within a rank, preferring an exact title to a
// substring and a contiguous match to a fuzzy one.
func (cmds commandList) filter(text string) commandList {
	query := compactCommand(strings.TrimPrefix(text, ">"))
	query = strings.ReplaceAll(strings.ReplaceAll(query, "：", ""), ":", "")
	if query == "" {
		return cmds
	}
	var ranks [5]commandList
	for _, cmd := range cmds {
		title := compactCommand(strings.TrimSuffix(cmd.title, "…"))
		group := compactCommand(cmd.group)
		full := group + title
		aliases := compactCommand(cmd.aliases)
		rank := 0
		switch {
		case query == title || query == full || query == aliases || query == group:
		case strings.HasPrefix(title, query) || strings.HasPrefix(aliases, query):
			rank = 1
		case strings.Contains(full, query) || strings.Contains(group+aliases, query) || strings.Contains(compactCommand(cmd.shortcut), query):
			rank = 2
		case fuzzyMatch(full, query):
			rank = 3
		case slices.ContainsFunc(strings.Fields(strings.ToLower(cmd.aliases)), func(alias string) bool { return fuzzyMatch(alias, query) }):
			rank = 4
		default:
			continue
		}
		ranks[rank] = append(ranks[rank], cmd)
	}
	// Do not pad precise results (e.g. Git) with unrelated abbreviations.
	if len(ranks[0])+len(ranks[1])+len(ranks[2]) > 0 {
		return slices.Concat(ranks[:3]...)
	}
	return slices.Concat(ranks[3:]...)
}

// Let the modal restore focus before the action opens another dialog or
// edits text. Re-check availability against the current buffer and workspace.
func (a *app) executeCommand(id string) {
	if id == "" || !a.quick.open.Peek() {
		return
	}
	root, repo, doc, c := a.root.Peek(), a.gitRoot(), a.current(), ui.Current()
	a.quick.open.Set(false)
	c.Post(func() {
		if !a.canRunMenu(false) {
			return
		}
		if a.root.Peek() == root && a.gitRoot() == repo && a.current() == doc {
			for _, cmd := range a.availableCommands() {
				if cmd.id() == id {
					cmd.run()
					return
				}
			}
		}
		c.Toast(loc.CmdUnavailable())
	})
}

func (a *app) commandInput(query *ui.Signal[string], input *ui.TextInputElement) {
	c := ui.Current()
	commands := ui.NewMemoFunc(a.availableCommands, nil)
	results := ui.NewMemoFunc(func() commandList { return commands.Get().filter(query.Get()) }, nil)
	selected := ui.NewSignal("")
	key := paletteCommand.id
	var list *ui.ListElement[paletteCommand, string]
	input.OnSubmit(func() { a.executeCommand(selected.Peek()) }).OnTextKey(func(k ui.TextKey) bool {
		return movePick(k, results.Peek(), key, selected, list)
	})
	list = ui.List(func() []paletteCommand { return results.Get() }, key, func(cmd paletteCommand, row ui.ListRow) {
		r := row.Element().Style(a.listRowStyle(row.Selected)).OnClick(func() { a.executeCommand(cmd.id()) })
		ui.Effect(func() {
			if row.Selected() {
				input.ActiveDescendant(r)
			}
		})
		ui.Text(loc.CmdGroup(cmd.group)).Style(s.TextColor(muted), s.When(row.Selected, s.TextColor(pickStrong)))
		ui.Text(cmd.title).Style(single, flex)
		for _, key := range strings.Fields(cmd.shortcut) {
			ui.Text(key).Style(s.FontSize(11), s.Radius(3), s.Padding(1, 5), s.Background(s.Palette.SurfaceHover), s.BorderWidth(1), s.BorderColor(s.Palette.Border))
		}
	}).Select(selected).KeepFocus().SelectionColor(s.Transparent).SelectionTextColor(ink).
		RowStyle(s.Of(pickRowLayout, s.Gap(2))).
		RowHeight(24).RowLabel(func(cmd paletteCommand) string { return loc.CmdGroup(cmd.group) + cmd.title }).Label(loc.CmdAvailable())
	size := c.Size()
	list.ScrollbarStyle(pickScrollbar).Style(s.Width(s.Fill),
		s.When(func() bool { return len(results.Get()) > 0 }, pickListPad),
		s.Height(func() float32 {
			n := len(results.Get())
			if n == 0 {
				return 0
			}
			return min(24*float32(min(16, n))+8, max(0, size.Get().Height-pickPanelTop-80))
		}))
	input.Controls(list.Element)
	ui.OnCleanup(func() { input.ActiveDescendant(ui.Element{}); input.Controls(ui.Element{}) })
	type matchSet struct {
		query string
		items commandList
	}
	ui.WatchFunc(func() matchSet { return matchSet{query.Get(), results.Get()} }, func(now, last matchSet) {
		if now.query == last.query && slices.ContainsFunc(now.items, func(cmd paletteCommand) bool { return cmd.id() == selected.Peek() }) {
			return
		}
		if len(now.items) == 0 {
			selected.Set("")
			input.ActiveDescendant(ui.Element{})
		} else {
			selected.Set(now.items[0].id())
			list.ScrollTo(0, s.Start)
		}
	}, nil)
	ui.Show(func() bool { return len(results.Get()) == 0 }, func() {
		a.pickEmptyRow(loc.CmdNone)
	})
}
