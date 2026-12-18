package main

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"

	"mte/internal/gitview"
)

func (a *app) readGit() {
	if a.cancelGit != nil {
		a.cancelGit()
	}
	root := a.root.Peek()
	if root == "" {
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	a.cancelGit = cancel
	c := ui.Current()
	a.gitError.Set("")
	go func() {
		status, err := gitview.Read(ctx, root)
		c.Post(func() {
			if ctx.Err() != nil {
				return
			}
			if err != nil {
				a.git.Set(nil)
				message := err.Error()
				if !errors.Is(err, gitview.ErrNotRepository) {
					message = "无法读取 Git 状态 · " + message
				}
				a.gitError.Set(message)
				return
			}
			a.git.Set(&status)
		})
	}()
}

func (a *app) changesPane() {
	ui.DynamicOn(a.git.Get, func(g *gitview.Status) {
		if g == nil {
			ui.Text(func() string {
				if err := a.gitError.Get(); err != "" {
					return err
				}
				return "正在读取 Git 状态…"
			}).Style(small, s.Padding(12, 16))
			return
		}
		ui.Row().Style(fixedRow, s.Padding(6, 15), s.Gap(7)).Children(func() {
			icon(gitIcon, 15).Style(s.TextColor(muted))
			ui.Text(g.Branch).Style(single, s.FontWeight(s.Semibold))
		})
		if len(g.Changes) == 0 {
			hint("没有待显示的更改")
			return
		}
		var groups []gitview.Change
		children := map[bool][]gitview.Change{}
		for _, change := range g.Changes {
			children[change.Staged] = append(children[change.Staged], change)
		}
		for _, staged := range []bool{true, false} {
			if len(children[staged]) > 0 {
				groups = append(groups, gitview.Change{Staged: staged})
			}
		}
		selected := ui.NewSignal(gitview.Change{Status: "none"})
		ui.Watch(a.current, func(d, _ *document) {
			if d != nil && d.diff != nil {
				selected.Set(d.change)
			}
		})
		expanded := ui.NewSet(groups...)
		open := func(ch gitview.Change) {
			if ch.Path == "" {
				expanded.Toggle(ch)
				return
			}
			selected.Set(ch)
			a.openDiff(ch)
		}
		tree := ui.Tree(groups, func(ch gitview.Change) gitview.Change { return ch }, func(ch gitview.Change) []gitview.Change {
			if ch.Path == "" {
				return children[ch.Staged]
			}
			return nil
		}, func(ch gitview.Change, r ui.TreeRow) {
			r.Element().OnClick(func() { open(ch) })
			if ch.Path == "" {
				title := "更改"
				if ch.Staged {
					title = "已暂存的更改"
				}
				ui.Text(title).Style(single, flex, s.FontWeight(s.Semibold), s.FontSize(12))
				ui.Textf("%d", len(children[ch.Staged])).Style(small, s.PaddingRight(4))
				return
			}
			tip := ch.Path
			if ch.OldPath != "" {
				tip = ch.OldPath + " → " + ch.Path
			}
			r.Element().Tooltip(tip)
			color := amber
			switch ch.Status {
			case "?", "A":
				color = green
			case "U", "D":
				color = red
			case "R":
				color = link
			}
			fileMark(ch.Path)
			ui.Text(filepath.Base(ch.Path)).Style(single, s.TextColor(color))
			dir := filepath.Dir(ch.Path)
			if dir == "." {
				dir = ""
			}
			ui.Text(dir).Style(flex, single, small)
			ui.Text(ch.Status).Style(s.FontWeight(s.Semibold), s.TextColor(color), s.Width(16))
		}).Expanded(expanded).Select(selected).Indent(6).RowHeight(26).Label("Git 更改").Style(fill)
		tree.RowStyle(s.Of(s.Radius(0), s.Gap(5), s.Padding(0, 9), s.Hover(s.Background(hover))))
		tree.OnKey(func(e ui.KeyEvent) bool {
			if e.Key != ui.KeyEnter {
				return false
			}
			open(selected.Peek())
			return true
		})
	})
}

func (a *app) openDiff(ch gitview.Change) {
	root := a.root.Peek()
	status := a.git.Peek()
	layout := editor.DiffSplit
	if d := a.current(); d != nil && d.diff != nil {
		layout = d.diff.Layout
	}
	a.load(func(ctx context.Context) (*document, error) {
		old, newText, err := gitview.Compare(ctx, root, ch)
		if err != nil {
			return nil, fmt.Errorf("无法预览 %s · %w", ch.Path, err)
		}
		before, after := editor.NewBuffer(old), editor.NewBuffer(newText)
		before.SetLanguage(editor.LanguageForText(ch.Path, old))
		after.SetLanguage(editor.LanguageForText(ch.Path, newText))
		diff := &editor.DiffState{Old: before, New: after, Layout: layout, Font: codeFont, Theme: codeTheme,
			Bindings: appKeys, RenderGoToLine: renderGoToLine}
		return &document{path: filepath.Join(root, ch.Path), diff: diff, change: ch, status: status}, nil
	}, func(doc *document, err error) {
		if err != nil {
			ui.Current().Toast(err.Error())
			return
		}
		a.addTab(doc, 0, 0, false, nil)
	})
}

func (a *app) diffPage(d *document) {
	// Refresh from the latest index status, not the old tab's A/D/R flags.
	// This also updates an inactive comparison when it is shown again.
	ui.Watch(a.git.Get, func(status, _ *gitview.Status) {
		if status == nil || status == d.status || a.current() != d || a.loading.Peek() {
			return
		}
		for _, ch := range status.Changes {
			if ch.Path == d.change.Path && ch.Staged == d.change.Staged {
				a.openDiff(ch)
				return
			}
		}
		a.closeTab(d)
		ui.Current().Toast(d.title() + " 已无对应更改")
	})
	diff := d.diff
	layout := ui.NewSignal(int(diff.Layout))
	ui.Row().Style(fixedRow, s.Height(40), s.PaddingX(10), s.Gap(10), s.BorderWidth(0, 0, 1, 0), s.BorderColor(line)).Children(func() {
		label := "暂存区 → 工作区"
		switch {
		case d.change.Staged:
			label = "HEAD → 暂存区"
		case d.change.Status == "?":
			label = "未跟踪 → 工作区"
		case d.change.Status == "U":
			label = "冲突版本 → 工作区"
		}
		ui.Text(label).Style(small, single)
		ui.Text(func() string { n, _ := diff.Stats(); return fmt.Sprintf("+%d", n) }).Style(s.TextColor(green))
		ui.Text(func() string { _, n := diff.Stats(); return fmt.Sprintf("−%d", n) }).Style(s.TextColor(red))
		ui.Box().Style(flex)
		ui.Segmented(layout, "并排", "行内").Label("差异布局")
		if d.change.Status != "D" {
			iconButton(fileIcon, "打开工作区文件", func() { a.openFile(d.path, 0, 0) })
		}
		iconButton(refreshIcon, "刷新差异", a.readGit)
	})
	ui.DynamicOn(layout.Get, func(mode int) {
		diff.Layout = editor.DiffLayout(mode)
		editor.DiffView(diff).Style(fill)
		diff.Focus()
	})
}
