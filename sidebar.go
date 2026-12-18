package main

import (
	"context"
	"fmt"
	"maps"
	"path/filepath"
	"strings"
	"time"
	"unicode/utf8"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"mte/internal/workspace"
)

func (a *app) sidebar() {
	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Background(panelBG)).Children(func() {
		ui.Row().Style(fixedRow, s.Height(36), s.Padding(0, 8, 0, 17), s.Gap(2)).Children(func() {
			ui.Text(func() string { return []string{"资源管理器", "搜索", "源代码管理"}[a.panel.Get()] }).Style(single, s.FontSize(12))
			ui.Box().Style(flex)
			iconButton(openIcon, "选择工作区", func() { a.choosePath(true) })
			iconButton(refreshIcon, "刷新", a.reload)
		})
		ui.DynamicOn(a.root.Get, func(root string) {
			if root == "" {
				ui.Column().Style(s.Padding(16), s.Gap(14)).Children(func() {
					ui.Text("尚未打开文件夹").Style(s.TextColor(muted))
					ui.PrimaryButton("打开文件夹").OnClick(func() { a.choosePath(true) })
				})
				return
			}
			ui.DynamicOn(a.panel.Get, func(p panel) {
				switch p {
				case explorer:
					a.fileTree(root)
				case search:
					a.searchPane(root)
				case source:
					a.changesPane()
				}
			})
		})
	})
}

func hint(message string) { ui.Text(message).Style(small, s.Padding(12, 16)) }

type directoryRequest struct {
	dirs    []string
	refresh int
}

func (a *app) fileTree(root string) {
	c := ui.Current()
	collapsed := ui.NewSignal(false)
	ui.ButtonBase().Style(fixedRow, s.Justify(s.Start), s.PaddingX(8), s.Gap(6), s.Height(26), s.Hover(s.Background(hover))).
		Label("工作区目录").Tooltip(root).OnClick(func() { collapsed.Set(!collapsed.Peek()) }).Children(func() {
		icon(downIcon, 14).Style(s.When(collapsed, s.Rotate(-90)))
		ui.Text(strings.ToUpper(filepath.Base(root))).Style(single, s.FontWeight(s.Bold), s.FontSize(12))
	})

	// An empty non-nil child list gives folders a disclosure arrow before
	// their first expansion. Only read directories the user has opened.
	type contents map[string][]workspace.Entry
	files := ui.NewSignalFunc(contents{}, nil)
	message := ui.NewSignal("正在加载…")
	ui.WatchFunc(func() directoryRequest {
		return directoryRequest{a.expanded.Keys(), a.refresh.Get()}
	}, func(req, prev directoryRequest) {
		ctx, cancel := context.WithCancel(context.Background())
		ui.OnCleanup(cancel)
		cache := maps.Clone(files.Peek())
		if prev.refresh != req.refresh {
			cache = contents{}
		}
		go func() {
			var issue string
			for _, dir := range append(req.dirs, "") {
				if ctx.Err() != nil {
					return
				}
				if _, ok := cache[dir]; ok {
					continue
				}
				rows, err := workspace.List(root, dir)
				if err != nil {
					issue = err.Error()
					continue
				}
				cache[dir] = rows
			}
			c.Post(func() {
				if ctx.Err() != nil {
					return
				}
				files.Set(cache)
				if len(cache[""]) == 0 && issue == "" {
					issue = "文件夹为空"
				}
				message.Set(issue)
			})
		}()
	}, nil)
	ui.Text(message).Style(small, s.Padding(10, 16)).Hidden(func() bool { return message.Get() == "" })
	selected := ui.NewSignal("")
	ui.Watch(a.current, func(d, _ *document) {
		if d != nil {
			path := a.relative(d.path)
			selected.Set(path)
			if filepath.IsLocal(path) {
				for dir := filepath.Dir(path); dir != "."; dir = filepath.Dir(dir) {
					a.expanded.Add(dir)
				}
			}
		} else {
			selected.Set("")
		}
	})
	open := func(entry workspace.Entry, preview bool) {
		selected.Set(entry.Path)
		if entry.Dir {
			a.expanded.Toggle(entry.Path)
		} else {
			a.showFile(filepath.Join(root, entry.Path), 0, 0, preview)
		}
	}
	children := func(e workspace.Entry) []workspace.Entry {
		if !e.Dir {
			return nil
		}
		if kids := files.Get()[e.Path]; kids != nil {
			return kids
		}
		return []workspace.Entry{}
	}
	tree := ui.Tree(func() []workspace.Entry { return files.Get()[""] }, func(e workspace.Entry) string { return e.Path }, children,
		func(e workspace.Entry, r ui.TreeRow) {
			double := false
			r.Element().Tooltip(e.Path).OnPointer(func(ev ui.PointerEvent) {
				if ev.Kind == ui.PointerPress {
					double = ev.Clicks == 2
				}
			}).OnClick(func() {
				if !double || !e.Dir {
					open(e, !double)
				}
				double = false
			})
			if e.Dir {
				folderMark(e.Path, r.Expanded)
			} else {
				fileMark(e.Path)
			}
			ui.Text(filepath.Base(e.Path)).Style(single, flex, s.FontSize(13))
		}).Expanded(a.expanded).Select(selected).Indent(14).RowHeight(24).
		RowLabel(func(e workspace.Entry) string { return filepath.Base(e.Path) }).Label("文件树").Style(fill, s.Padding(0))
	tree.RowStyle(s.Of(s.Radius(0), s.Padding(0, 8), s.Gap(5), s.Hover(s.Background(hover))))
	tree.Hidden(collapsed)
	tree.OnKey(func(k ui.KeyEvent) bool {
		if k.Key != ui.KeyEnter || k.Mods != 0 {
			return false
		}
		path := selected.Peek()
		dir := filepath.Dir(path)
		if dir == "." {
			dir = ""
		}
		for _, e := range files.Peek()[dir] {
			if e.Path == path {
				open(e, false)
				return true
			}
		}
		return false
	})
}

const resultLimit = 300

type searchRequest struct {
	text          string
	mode, refresh int
	versions      map[*document]uint64
}

func (a *app) focusSearch() {
	if in := a.searchInput; in != nil && in.Valid() {
		in.SetTextSelection(0, utf8.RuneCountInString(a.query.Peek()))
		in.Focus()
	}
}

func (a *app) searchPane(root string) {
	c := ui.Current()
	results := ui.NewSignalFunc([]workspace.Match{}, nil)
	summary := ui.NewSignal("")
	selection := ui.NewSignal(workspace.Match{})
	open := func(m workspace.Match) {
		if m.Path != "" {
			a.openFile(filepath.Join(root, m.Path), m.Line, m.Column)
		}
	}
	ui.WatchFunc(func() searchRequest {
		q := searchRequest{text: a.query.Get(), mode: a.mode.Get(), refresh: a.refresh.Get()}
		if q.mode == 1 && q.text != "" {
			q.versions = make(map[*document]uint64)
			for _, d := range a.tabs.Get() {
				if d.dirty() {
					q.versions[d] = d.edit.Buffer.Version()
				}
			}
		}
		return q
	}, func(q, _ searchRequest) {
		results.Set(nil)
		selection.Set(workspace.Match{})
		if q.text == "" && q.mode == 1 {
			summary.Set("输入关键词搜索文件内容")
			return
		}
		summary.Set("正在搜索…")
		ctx, cancel := context.WithCancel(context.Background())
		stop := c.After(120*time.Millisecond, func() {
			// Search immutable snapshots so line numbers agree with what is
			// on screen, even if unsaved edits moved a match.
			buffers := map[string]func() string{}
			for d := range q.versions {
				buffers[a.relative(d.path)] = d.edit.Buffer.Snapshot().String
			}
			go func() {
				matches, more, err := workspace.Search(ctx, root, q.text, q.mode == 1, resultLimit, buffers)
				c.Post(func() {
					if ctx.Err() != nil {
						return
					}
					if err != nil {
						summary.Set(err.Error())
						return
					}
					results.Set(matches)
					if len(matches) > 0 {
						selection.Set(matches[0])
					}
					if more {
						summary.Set(fmt.Sprintf("仅显示前 %d 条结果", resultLimit))
					} else {
						summary.Set(fmt.Sprintf("%d 条结果", len(matches)))
					}
				})
			}()
		})
		ui.OnCleanup(func() { stop(); cancel() })
	}, func(x, y searchRequest) bool {
		return x.text == y.text && x.mode == y.mode && x.refresh == y.refresh && maps.Equal(x.versions, y.versions)
	})

	var list *ui.ListElement[workspace.Match, workspace.Match]
	ui.Column().Style(s.NoShrink(true), s.Padding(5, 12, 8, 12), s.Gap(9)).Children(func() {
		ui.Segmented(a.mode, "文件名", "文件内容").FillEqually().Label("搜索范围").OnChange(a.focusSearch)
		input := ui.SearchField(a.query).Placeholder(func() string {
			if a.mode.Get() == 0 {
				return "搜索文件名或路径"
			}
			return "搜索文件内容"
		}).OnSubmit(func() { open(selection.Peek()) })
		a.searchInput = input
		ui.OnCleanup(func() {
			if a.searchInput == input {
				a.searchInput = nil
			}
		})
		input.Label("搜索关键词").Style(s.Width(s.Fill)).OnKey(func(k ui.KeyEvent) bool {
			if k.Mods != 0 || k.Key != ui.KeyDown && k.Key != ui.KeyUp {
				return false
			}
			matches := results.Peek()
			for i, m := range matches {
				if m == selection.Peek() {
					if k.Key == ui.KeyUp {
						i--
					} else {
						i++
					}
					i = max(0, min(i, len(matches)-1))
					selection.Set(matches[i])
					list.ScrollTo(i, 0)
					break
				}
			}
			return true
		})
		a.focusSearch()
		ui.Text(summary).Style(small, single)
	})
	list = ui.List(results, func(m workspace.Match) workspace.Match { return m }, func(m workspace.Match, r ui.ListRow) {
		r.Element().OnClick(func() { selection.Set(m); open(m) }).Tooltip(m.Path)
		ui.Column().Style(s.Padding(5, 13), s.Gap(3), s.Width(s.Fill)).Children(func() {
			ui.Row().Style(fixedRow, s.Gap(6)).Children(func() {
				fileMark(m.Path)
				ui.Text(filepath.Base(m.Path)).Style(single, flex)
				if m.Line > 0 {
					ui.Textf(":%d", m.Line).Style(small)
				}
			})
			detail := m.Path
			if m.Line > 0 {
				detail = strings.TrimSpace(m.Text)
			}
			ui.Text(detail).Style(small, single, s.PaddingLeft(23))
		})
	}).Select(selection).RowHeight(47).OnActivate(open).Label("搜索结果").Style(fill)
	list.RowStyle(s.Of(s.Radius(0), s.Hover(s.Background(hover))))
}
