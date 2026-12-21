package app

import (
	"strconv"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"

	"mte/internal/loc"
)

func (a *app) editorCommands(cmds *commandList, d *document) {
	st := d.edit
	if st == nil && d.diff == nil {
		return
	}
	visitEditorCommands(d, func(group, title string, cmd editor.Command, names string) {
		cmds.add(group, title, names, a.keys.text(editorKeyID(cmd)), func() {
			if a.current() != d {
				return
			}
			if d.diff != nil {
				d.diff.Focus()
				d.diff.Run(cmd)
				return
			}
			a.activeEditor().Focus()
			if cmd == editor.ToggleSoftWrap {
				d.setWrap(!st.SoftWrap)
				return
			}
			st.Run(cmd)
		})
	})
}

// The keyboard shortcuts editor needs every command, even with no active
// document. The command palette passes a document to restrict the same list.
func visitEditorCommands(d *document, visit func(string, string, editor.Command, string)) {
	add := func(group, title string, cmd editor.Command, alias ...string) {
		names := cmd.String()
		if len(alias) > 0 {
			names += " " + strings.Join(alias, " ")
		}
		visit(group, title, cmd, names)
	}
	all := d == nil
	var st *editor.State
	if !all {
		st = d.edit
	}
	editable := all || st != nil && !st.ReadOnly

	add(loc.CmdEdit(), loc.CmdFind(), editor.Find, "在文件中查找 Find in File")
	if editable {
		add(loc.CmdEdit(), loc.CmdReplace(), editor.FindReplace, "查找和替换 Replace")
	}
	add(loc.View(), loc.WordWrap(), editor.ToggleSoftWrap, "切换自动换行 Toggle Word Wrap")
	add(loc.View(), loc.CmdLineNumbers(), editor.ToggleLineNumbers, "显示行号 隐藏行号 Toggle Line Numbers")
	if all || editable && st.Buffer.CanUndo() {
		add(loc.CmdEdit(), loc.CmdUndo(), editor.Undo)
	}
	if all || editable && st.Buffer.CanRedo() {
		add(loc.CmdEdit(), loc.CmdRedo(), editor.Redo)
	}
	if editable {
		add(loc.CmdEdit(), loc.Cut(), editor.Cut)
		add(loc.CmdEdit(), loc.Paste(), editor.Paste)
	}
	add(loc.CmdEdit(), loc.Copy(), editor.Copy)
	add(loc.CmdSelection(), loc.CmdSelectAll(), editor.SelectAll, "全部选择 Select All")

	var query editor.FindQuery
	hasSelection := true // DiffState owns its text selections internally.
	if st != nil {
		query = st.FindQuery()
		sel := ui.Untrack(st.Selection)
		hasSelection = sel.Anchor != sel.Head
	} else {
		if !all {
			query = d.diff.FindQuery()
		}
	}
	if st == nil || st.DiffBase != nil {
		add(loc.CmdGo(), loc.CmdNextChange(), editor.NextHunk, "下一处差异 Next Change")
		add(loc.CmdGo(), loc.CmdPrevChange(), editor.PreviousHunk, "上一处差异 Previous Change")
	}
	if all || query.Text != "" {
		add(loc.CmdEdit(), loc.CmdFindNext(), editor.FindNext)
		add(loc.CmdEdit(), loc.CmdFindPrevious(), editor.FindPrevious)
	}
	if hasSelection {
		add(loc.CmdEdit(), loc.CmdFindInSelection(), editor.FindInSelection, "在选区中查找")
		add(loc.CmdEdit(), loc.CmdFindSelection(), editor.UseSelectionForFind)
	}
	if editable {
		var lang *editor.Language
		if !all {
			lang = st.Buffer.Language()
		}
		if all || lang != nil && lang.LineComment != "" {
			add(loc.CmdEdit(), loc.CmdToggleComment(), editor.ToggleComment, "切换注释 Toggle Line Comment")
		}
		if all || lang != nil && lang.BlockComment[0] != "" {
			add(loc.CmdEdit(), loc.CmdToggleBlockComment(), editor.ToggleBlockComment, "Toggle Block Comment")
		}
		add(loc.CmdEdit(), loc.CmdIndent(), editor.Indent, "缩进行 Indent Line")
		add(loc.CmdEdit(), loc.CmdOutdent(), editor.Outdent, "取消行缩进 Outdent Line")
		add(loc.CmdEdit(), loc.CmdTab(), editor.Tab)
		add(loc.CmdEdit(), loc.CmdBacktab(), editor.Backtab)
		add(loc.CmdEdit(), loc.CmdNewline(), editor.Newline)
		add(loc.CmdEdit(), loc.CmdNewlineAbove(), editor.NewlineAbove, "Insert Line Above")
		add(loc.CmdEdit(), loc.CmdNewlineBelow(), editor.NewlineBelow, "Insert Line Below")
		add(loc.CmdEdit(), loc.CmdMoveLinesUp(), editor.MoveLinesUp, "Move Line Up")
		add(loc.CmdEdit(), loc.CmdMoveLinesDown(), editor.MoveLinesDown, "Move Line Down")
		add(loc.CmdEdit(), loc.CmdDuplicateLinesUp(), editor.DuplicateLinesUp, "Copy Line Up")
		add(loc.CmdEdit(), loc.CmdDuplicateLinesDown(), editor.DuplicateLinesDown, "Copy Line Down")
		add(loc.CmdEdit(), loc.CmdDuplicateSelection(), editor.DuplicateSelection)
		add(loc.CmdEdit(), loc.CmdJoinLines(), editor.JoinLines)
		add(loc.CmdEdit(), loc.CmdTranspose(), editor.Transpose)
		add(loc.CmdEdit(), loc.CmdDeleteLine(), editor.DeleteLine, "删除当前行 Delete Line")
		add(loc.CmdEdit(), loc.CmdBackspace(), editor.Backspace, "退格")
		add(loc.CmdEdit(), loc.CmdDelete(), editor.Delete)
		add(loc.CmdEdit(), loc.CmdDeleteWordLeft(), editor.DeleteWordLeft)
		add(loc.CmdEdit(), loc.CmdDeleteWordRight(), editor.DeleteWordRight)
		add(loc.CmdEdit(), loc.CmdDeleteSubwordLeft(), editor.DeleteSubwordLeft)
		add(loc.CmdEdit(), loc.CmdDeleteSubwordRight(), editor.DeleteSubwordRight)
		add(loc.CmdEdit(), loc.CmdDeleteToLineStart(), editor.DeleteToLineStart)
		add(loc.CmdEdit(), loc.CmdDeleteToLineEnd(), editor.DeleteToLineEnd)
		add(loc.CmdEdit(), loc.CmdCutToLineEnd(), editor.CutToLineEnd)
		add(loc.CmdEdit(), loc.CmdTrimTrailingWhitespace(), editor.TrimTrailingWhitespace, "删除行尾空白 Trim Trailing Whitespace")
		add(loc.CmdEdit(), loc.CmdSortLines(), editor.SortLines, "行排序 Sort Lines Ascending")
		add(loc.CmdEdit(), loc.CmdSortLinesInsensitive(), editor.SortLinesCaseInsensitive, "行排序")
		add(loc.CmdEdit(), loc.CmdReverseLines(), editor.ReverseLines)
		add(loc.CmdEdit(), loc.CmdUniqueLines(), editor.UniqueLines, "去重 Remove Duplicate Lines")
		add(loc.CmdEdit(), loc.CmdUppercase(), editor.Uppercase, "Transform to Uppercase")
		add(loc.CmdEdit(), loc.CmdLowercase(), editor.Lowercase, "Transform to Lowercase")
		add(loc.CmdEdit(), loc.CmdTitleCase(), editor.TitleCase)
		add(loc.CmdEdit(), loc.CmdSnakeCase(), editor.SnakeCase, "snake_case")
		add(loc.CmdEdit(), loc.CmdKebabCase(), editor.KebabCase, "kebab-case")
		add(loc.CmdEdit(), loc.CmdCamelCase(), editor.CamelCase)
		add(loc.CmdEdit(), loc.CmdPascalCase(), editor.PascalCase)
	}

	add(loc.CmdSelection(), loc.CmdSelectLine(), editor.SelectLine)
	add(loc.CmdSelection(), loc.CmdSelectNext(), editor.SelectNext, "将下一个匹配项添加到选择")
	add(loc.CmdSelection(), loc.CmdSelectPrevious(), editor.SelectPrevious)
	add(loc.CmdSelection(), loc.CmdSelectAllMatches(), editor.SelectAllMatches)
	add(loc.CmdSelection(), loc.CmdAddCursorAbove(), editor.AddCursorAbove)
	add(loc.CmdSelection(), loc.CmdAddCursorBelow(), editor.AddCursorBelow)
	add(loc.CmdSelection(), loc.CmdExpandSelection(), editor.SelectLarger, "Expand Selection")
	add(loc.CmdSelection(), loc.CmdShrinkSelection(), editor.SelectSmaller, "Shrink Selection")
	add(loc.CmdSelection(), loc.CmdUndoSelection(), editor.UndoSelection, "撤销选择 Cursor Undo")
	add(loc.CmdSelection(), loc.CmdRedoSelection(), editor.RedoSelection, "重做选择 Cursor Redo")
	if hasSelection {
		add(loc.CmdSelection(), loc.CmdSplitSelection(), editor.SplitSelectionIntoLines)
	}
	add(loc.CmdSelection(), loc.CmdCancelSelection(), editor.Cancel)
	if all || st != nil && !st.NoFolding {
		add(loc.View(), loc.CmdFold(), editor.Fold)
		add(loc.View(), loc.CmdToggleFold(), editor.ToggleFold)
		add(loc.View(), loc.CmdFoldAll(), editor.FoldAll, "折叠所有 Fold All")
		add(loc.View(), loc.CmdFoldRecursive(), editor.FoldRecursive)
		if hasSelection {
			add(loc.View(), loc.CmdFoldSelection(), editor.FoldSelection)
		}
		for level := 1; level <= 9; level++ {
			add(loc.View(), loc.CmdFoldLevel(strconv.Itoa(level)), editor.FoldLevel1+editor.Command(level-1))
		}
		if all || len(st.Folded()) > 0 {
			add(loc.View(), loc.CmdUnfold(), editor.Unfold)
			add(loc.View(), loc.CmdUnfoldAll(), editor.UnfoldAll, "展开所有 Unfold All")
			add(loc.View(), loc.CmdUnfoldRecursive(), editor.UnfoldRecursive)
		}
	}

	for _, op := range []struct {
		where          string
		move, selectTo editor.Command
	}{
		{loc.CmdPreviousChar(), editor.MoveLeft, editor.SelectLeft},
		{loc.CmdNextChar(), editor.MoveRight, editor.SelectRight},
		{loc.CmdPreviousLine(), editor.MoveUp, editor.SelectUp},
		{loc.CmdNextLine(), editor.MoveDown, editor.SelectDown},
		{loc.CmdPreviousWord(), editor.MoveWordLeft, editor.SelectWordLeft},
		{loc.CmdNextWord(), editor.MoveWordRight, editor.SelectWordRight},
		{loc.CmdPreviousSubword(), editor.MoveSubwordLeft, editor.SelectSubwordLeft},
		{loc.CmdNextSubword(), editor.MoveSubwordRight, editor.SelectSubwordRight},
		{loc.CmdLineStart(), editor.MoveLineStart, editor.SelectLineStart},
		{loc.CmdLineEnd(), editor.MoveLineEnd, editor.SelectLineEnd},
		{loc.CmdFileStart(), editor.MoveDocStart, editor.SelectDocStart},
		{loc.CmdFileEnd(), editor.MoveDocEnd, editor.SelectDocEnd},
		{loc.CmdPreviousParagraph(), editor.MoveParagraphUp, editor.SelectParagraphUp},
		{loc.CmdNextParagraph(), editor.MoveParagraphDown, editor.SelectParagraphDown},
		{loc.CmdPreviousPage(), editor.MovePageUp, editor.SelectPageUp},
		{loc.CmdNextPage(), editor.MovePageDown, editor.SelectPageDown},
		{loc.CmdMatchingBracket(), editor.MoveToBracket, editor.SelectToBracket},
	} {
		add(loc.CmdGo(), loc.CmdMoveTo(op.where), op.move)
		add(loc.CmdSelection(), loc.CmdSelectTo(op.where), op.selectTo)
	}
	add(loc.View(), loc.CmdCenterCursor(), editor.ScrollCursorCenter)
	add(loc.View(), loc.CmdScrollUp(), editor.ScrollLineUp)
	add(loc.View(), loc.CmdScrollDown(), editor.ScrollLineDown)
	if all || st != nil && st.OnDefinition != nil {
		add(loc.CmdGo(), loc.CmdGoToDefinition(), editor.GoToDefinition, "Go to Definition Find Symbols with the Same Name 转到定义 查找同名符号", loc.FindSameName())
	}
	if all || st != nil && st.OnHover != nil {
		add(loc.View(), loc.CmdShowHover(), editor.ShowHover, "Show Hover 显示悬停提示")
	}
	if all || editable && st.OnCompletion != nil {
		add(loc.CmdEdit(), loc.CmdShowCompletions(), editor.ShowCompletions, "Trigger Suggest 补全")
	}
	if all {
		// The palette already offers Quick Jump. The other built-ins depend
		// on a provider or an editable diff and are not always available.
		add(loc.CmdNavigation(), loc.QuickJump(), editor.GoToLine, "go to line 跳转到行")
		add(loc.CmdEdit(), loc.CmdRevertHunk(), editor.RevertHunk)
	}
}
