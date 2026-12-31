package app

import (
	"cmp"
	"context"
	"fmt"
	"path"
	"path/filepath"
	"slices"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"mte/internal/gitview"
	"mte/internal/loc"
)

type changeSort int

const (
	changeSortPath changeSort = iota
	changeSortName
	changeSortStatus
)

const (
	scmViewList   = "list"
	scmViewTree   = "tree"
	scmSortPath   = "path"
	scmSortName   = "name"
	scmSortStatus = "status"
)

func parseChangeSort(value string) changeSort {
	switch value {
	case scmSortName:
		return changeSortName
	case scmSortStatus:
		return changeSortStatus
	default:
		return changeSortPath
	}
}

func (s changeSort) prefValue() string {
	switch s {
	case changeSortName:
		return scmSortName
	case changeSortStatus:
		return scmSortStatus
	default:
		return scmSortPath
	}
}

func (a *app) setSCMPreference(key, value string) {
	if a.prefs == nil {
		return
	}
	scope := userScope
	if a.root.Peek() != "" && a.prefs.layers[workspaceScope].Peek()[key] != "" {
		scope = workspaceScope
	}
	a.changePreference(scope, key, value)
}

func (a *app) setChangesTreeView(tree bool) {
	a.scm.treeView.Set(tree)
	value := scmViewList
	if tree {
		value = scmViewTree
	}
	a.setSCMPreference(scmDefaultViewMode, value)
}

func (a *app) setChangesSort(order changeSort) {
	a.scm.changeSort.Set(order)
	a.setSCMPreference(scmDefaultViewSortKey, order.prefValue())
}

// Group IDs stay fixed across locale changes and status refreshes.
const (
	conflicts    = "合并更改"
	indexChanges = "已暂存的更改"
	workChanges  = "更改"
)

func changeGroupLabel(group string) string {
	switch group {
	case conflicts:
		return loc.GitMergeChanges()
	case indexChanges:
		return loc.GitStagedChanges()
	}
	return loc.GitChanges()
}

func groupChanges(g *gitview.Status) map[string][]gitview.Change {
	groups := make(map[string][]gitview.Change)
	if g != nil {
		for _, ch := range g.Changes {
			key := workChanges
			if ch.Staged {
				key = indexChanges
			} else if ch.Status == "U" {
				key = conflicts
			}
			groups[key] = append(groups[key], ch)
		}
	}
	return groups
}

func (a *app) changeViewButton() {
	tree := a.scm.treeView
	label := func() string {
		if tree.Get() {
			return loc.GitShowList()
		}
		return loc.GitShowTree()
	}
	ui.ButtonBase().Label(label).Tooltip(label).Style(tool, s.Width(23), s.Height(23)).KeepFocus().
		OnClick(func() { a.setChangesTreeView(!tree.Peek()) }).Children(func() {
		ui.Show(tree, func() { icon(gitListIcon, 15) }, func() { icon(gitTreeIcon, 15) })
	})
}

// A folder belongs to a single status group. Files keep their original
// change as the key across both layouts, including partially staged files.
type changeRow struct {
	group, dir string
	file       gitview.Change
}

type changeRows struct {
	roots    []changeRow
	groups   map[string][]gitview.Change
	children map[changeRow][]changeRow
	folders  map[changeRow]string // displayed labels can change as paths compact
}

func compareChanges(a, b gitview.Change, order changeSort) int {
	switch order {
	case changeSortName:
		if d := strings.Compare(strings.ToLower(path.Base(a.Path)), strings.ToLower(path.Base(b.Path))); d != 0 {
			return d
		}
		return strings.Compare(a.Path, b.Path)
	case changeSortStatus:
		if d := cmp.Compare(a.Status, b.Status); d != 0 {
			return d
		}
		return strings.Compare(a.Path, b.Path)
	default:
		return strings.Compare(a.Path, b.Path)
	}
}

func makeChangeRows(g *gitview.Status, tree bool, order changeSort) *changeRows {
	rows := &changeRows{groups: groupChanges(g), children: make(map[changeRow][]changeRow), folders: make(map[changeRow]string)}
	for _, group := range []string{conflicts, indexChanges, workChanges} {
		items := rows.groups[group]
		if len(items) == 0 {
			continue
		}
		header := changeRow{group: group}
		rows.roots = append(rows.roots, header)
		if !tree {
			sorted := slices.Clone(items)
			slices.SortFunc(sorted, func(a, b gitview.Change) int { return compareChanges(a, b, order) })
			for _, ch := range sorted {
				rows.children[header] = append(rows.children[header], changeRow{file: ch})
			}
			continue
		}
		rows.children[header] = gitFileTree(items, func(dir, label string, children []changeRow) changeRow {
			folder := changeRow{group: group, dir: dir}
			rows.folders[folder] = label
			rows.children[folder] = children
			return folder
		}, func(ch gitview.Change) changeRow { return changeRow{file: ch} })
		if order != changeSortPath {
			sortTreeFiles(rows.children, header, order)
		}
	}
	return rows
}

func sortTreeFiles(children map[changeRow][]changeRow, parent changeRow, order changeSort) {
	items := children[parent]
	firstFile := len(items)
	for i, it := range items {
		if it.dir != "" {
			sortTreeFiles(children, it, order)
		} else if firstFile == len(items) {
			firstFile = i
		}
	}
	if firstFile < len(items) {
		slices.SortFunc(items[firstFile:], func(a, b changeRow) int {
			return compareChanges(a.file, b.file, order)
		})
	}
}

func (a *app) changeTree(status *ui.Memo[*gitview.Status]) {
	rows := ui.NewMemo(func() *changeRows { return makeChangeRows(status.Get(), a.scm.treeView.Get(), a.scm.changeSort.Get()) })
	expanded := ui.NewSet(changeRow{group: conflicts}, changeRow{group: indexChanges}, changeRow{group: workChanges})
	selected := ui.NewSignal(changeRow{})
	var tree *ui.TreeElement[changeRow, changeRow]
	// Open new directories once. Refreshes and a round trip through the
	// flat list should leave a manually collapsed directory closed.
	var known map[changeRow]string
	shownRoot := a.gitRoot()
	ui.Watch(rows.Get, func(current, _ *changeRows) {
		if root := a.gitRoot(); root != shownRoot {
			shownRoot = root
			known = nil
			selected.Set(changeRow{})
			expanded.Clear()
			expanded.Add(changeRow{group: conflicts})
			expanded.Add(changeRow{group: indexChanges})
			expanded.Add(changeRow{group: workChanges})
			if tree != nil && len(current.roots) > 0 {
				tree.ScrollTo(0, s.Start)
			}
		}
		if !a.scm.treeView.Peek() {
			return
		}
		for item := range current.folders {
			if _, ok := known[item]; !ok {
				expanded.Add(item)
			}
		}
		for item := range known {
			if _, ok := current.folders[item]; !ok {
				expanded.Delete(item)
			}
		}
		known = current.folders
	})
	ui.Watch(a.current, func(d, _ *document) {
		if d != nil && (d.diff != nil || d.isGitPreview()) && d.commit == nil {
			selected.Set(changeRow{file: d.change})
		}
	})
	open := func(item changeRow) {
		if a.git.Peek() == nil {
			return
		}
		if item.group != "" {
			expanded.Toggle(item)
		} else if item.file.Path != "" {
			selected.Set(item)
			if isNonTextPreviewable(item.file.Path) {
				a.openDiff(item.file)
			} else if item.file.Status == "U" && a.pref(mergeByDefault) == "true" {
				a.openMerge(item.file)
			} else if item.file.Status == "U" && a.pref(mergeActions) == "true" {
				a.openConflict(item.file)
			} else {
				a.openDiff(item.file)
			}
		}
	}
	tree = ui.Tree(func() []changeRow { return rows.Get().roots }, func(item changeRow) changeRow { return item },
		func(item changeRow) []changeRow { return rows.Get().children[item] }, func(item changeRow, r ui.TreeRow) {
			row := r.Element().Group().Style(a.treeRowStyle(r.Selected)).OnClick(func() { open(item) })
			if item.dir != "" {
				row.Tooltip(filepath.FromSlash(item.dir))
				a.folderMark(item.dir, r.Expanded)
				ui.Text(func() string { return rows.Get().folders[item] }).Style(single, flex)
				color := tpAmber
				if item.group == conflicts {
					color = tpRed
				}
				ui.Box().Style(s.Width(7), s.Height(7), s.Radius(4), a.bg(color), s.Opacity(0.55), s.MarginRight(5), s.NoShrink(true))
				return
			}
			if group := item.group; group != "" {
				items := func() []gitview.Change { return rows.Peek().groups[group] }
				ui.Text(func() string { return changeGroupLabel(group) }).Style(single, flex, s.FontSize(13))
				if group != conflicts {
					row.ContextMenu(func(m *ui.Menu) {
						a.stylePopupMenu(m)
						a.changeGroupMenu(m, group, items())
					})
					ui.Row().Style(fixedRow, s.Gap(1), s.Opacity(0), s.GroupHover(s.Opacity(1)), s.GroupFocusWithin(s.Opacity(1))).Children(func() {
						if group == indexChanges {
							a.changeButton(unstageIcon, loc.GitUnstageAll(), func() {
								if a.git.Peek() != nil {
									a.unstage(items())
								}
							})
						} else {
							a.changeButton(discardIcon, loc.GitDiscardAll(), func() {
								if a.git.Peek() != nil {
									a.discard(items())
								}
							})
							a.changeButton(stageIcon, loc.GitStageAll(), func() {
								if a.git.Peek() != nil {
									a.stage(items())
								}
							})
						}
					})
				}
				ui.Box().Style(s.MinWidth(18), s.Height(18), s.PaddingX(5), s.Radius(9),
					s.Justify(s.Center), s.Align(s.Center), s.NoShrink(true),
					a.bg(tpBadgeBG)).Children(func() {
					ui.Text(func() string { return fmt.Sprint(len(rows.Get().groups[group])) }).
						Style(s.FontSize(11), s.FontWeight(s.Semibold), a.fg(tpBadgeFG))
				})
				return
			}
			hovered := ui.NewSignal(false)
			row.OnHover(hovered.Set)
			a.changeFileRow(row, item.file, hovered)
		}).Expanded(expanded).Select(selected).RowHeight(24).
		RowStyle(s.Of(s.Radius(0), s.Gap(5), s.Padding(0, 10, 0, 9))).
		Label(loc.GitChangesTree()).Style(fill)
	tree.SelectionColor(s.Transparent).SelectionTextColor(ink)
	tree.Prefix(func(r ui.TreeRow) {
		depth := r.Depth()
		ui.Row().Style(fixedRow).Children(func() {
			if depth > 0 {
				guide := ui.Box().Style(s.Height(24), s.Width(6), s.When(a.scm.treeView, s.Width(float32(min(depth, 6)*12)))).
					Draw(func(p *ui.Painter, b ui.Rect) {
						col := a.palette().line
						for x := b.X + 8; x < b.X+b.W; x += 12 {
							p.Line(x, b.Y, x, b.Y+b.H, 1, col)
						}
					})
				ui.Watch(a.theme.sig.Get, func(_, prev *themePalette) {
					if prev != nil {
						guide.Repaint()
					}
				})
			}
			r.Arrow().Style(s.Width(16), s.Height(24), s.Justify(s.Center)).Children(func() {
				if r.HasChildren() {
					icon(downIcon, 14).Style(s.When(func() bool { return !r.Expanded() }, s.Rotate(-90)))
				}
			})
		})
	})
	tree.OnShortcut(0, ui.KeyEnter, func() { open(selected.Peek()) })
}

func changeStatusBadge(status string) (string, func(*themePalette) s.Color) {
	if mark := explorerMarks[status]; mark != nil {
		return mark.badge, mark.color
	}
	return status, tpAmber
}

func (a *app) changeFileRow(row ui.Element, ch gitview.Change, hovered *ui.Signal[bool]) {
	row.ContextMenu(func(m *ui.Menu) {
		a.stylePopupMenu(m)
		a.changeMenu(m, ch)
	})
	tip := filepath.FromSlash(ch.Path)
	if ch.OldPath != "" {
		tip = filepath.FromSlash(ch.OldPath) + " → " + tip
	}
	row.Tooltip(tip)
	badge, color := changeStatusBadge(ch.Status)
	a.fileMark(ch.Path)
	ui.Text(filepath.Base(ch.Path)).Style(single, s.FontSize(13), s.TextColor(ink), s.Strikethrough(ch.Status == "D"))
	dir := filepath.Dir(ch.Path)
	if dir == "." {
		dir = ""
	}
	ui.Text(func() string {
		if a.scm.treeView.Get() {
			return ""
		}
		return dir
	}).Style(flex, single, small)
	ui.Row().Style(fixedRow).Hidden(func() bool { return !hovered.Get() }).Children(func() {
		if ch.Status != "D" {
			a.changeButton(fileIcon, loc.OpenFile(), func() {
				if a.git.Peek() != nil {
					a.openChangeFile(ch)
				}
			}).Hidden(func() bool { return a.width.Get() < 222 })
		}
		one := []gitview.Change{ch}
		if ch.Staged {
			a.changeButton(unstageIcon, loc.GitUnstageChanges(), func() {
				if a.git.Peek() != nil {
					a.unstage(one)
				}
			})
		} else {
			if ch.Status != "U" {
				a.changeButton(discardIcon, loc.GitDiscardChanges(), func() {
					if a.git.Peek() != nil {
						a.discard(one)
					}
				})
			}
			a.changeButton(stageIcon, loc.GitStageChanges(), func() {
				if a.git.Peek() != nil {
					a.stage(one)
				}
			})
		}
	})
	ui.Text(badge).Style(s.FontSize(12), s.FontWeight(s.Semibold), a.fg(color), s.Width(18), s.TextAlign(s.Center), s.NoShrink(true))
}

func (a *app) changeButton(id uiIcon, title string, run func()) ui.Element {
	return iconButton(id, title, run).TabStop(false).Style(s.Width(21), s.Height(21)).Disabled(a.scm.busy)
}

func (a *app) openChangeFile(ch gitview.Change) {
	a.openFile(filepath.Join(a.gitRoot(), ch.Path), 0, 0)
}

func (a *app) changeGroupMenu(m *ui.Menu, group string, items []gitview.Change) {
	disabled := a.scm.running.Peek() != "" || a.git.Peek() == nil || len(items) == 0
	if group == indexChanges {
		m.Item(loc.GitUnstageAll()).Disabled(disabled).OnClick(a.selectedGitAction(func() { a.unstage(items) }))
	} else {
		m.Item(loc.GitStageAll()).Disabled(disabled).OnClick(a.selectedGitAction(func() { a.stage(items) }))
		m.Item(loc.GitDiscardAllMenu()).Danger().Disabled(disabled).OnClick(a.selectedGitAction(func() { a.discard(items) }))
	}
}

func (a *app) changeMenu(m *ui.Menu, ch gitview.Change) {
	if a.git.Peek() == nil {
		return
	}
	one := []gitview.Change{ch}
	path := filepath.Join(a.gitRoot(), ch.Path)
	disabled := a.scm.running.Peek() != ""
	if ch.Status == "U" && !isNonTextPreviewable(ch.Path) {
		m.Item(loc.MergeOpen()).Disabled(disabled).OnClick(a.selectedGitAction(func() { a.openMerge(ch) }))
		m.Item(loc.GitResolveFile()).OnClick(a.selectedGitAction(func() { a.openConflict(ch) }))
	}
	m.Item(loc.GitOpenChanges()).OnClick(a.selectedGitAction(func() { a.openDiff(ch) }))
	if ch.Status != "D" {
		m.Item(loc.OpenFile()).OnClick(func() { a.openFile(path, 0, 0) })
		m.Item(revealLabel()).OnClick(func() { a.files.reveal(path) })
	}
	m.Separator()
	if ch.Staged {
		m.Item(loc.GitUnstageChanges()).Disabled(disabled).OnClick(a.selectedGitAction(func() { a.unstage(one) }))
	} else {
		m.Item(loc.GitStageChanges()).Disabled(disabled).OnClick(a.selectedGitAction(func() { a.stage(one) }))
		if ch.Status != "U" {
			m.Item(loc.GitDiscardMenu()).Danger().Disabled(disabled).OnClick(a.selectedGitAction(func() { a.discard(one) }))
		}
	}
	m.Item(loc.GitAddToGitignore()).Disabled(disabled || ch.Path == ".gitignore").OnClick(a.selectedGitAction(func() { a.addToGitignore(ch) }))
	m.Separator()
	m.Item(loc.CopyPath()).OnClick(func() { ui.Current().WriteClipboard(path) })
	m.Item(loc.CopyRelativePath()).OnClick(func() { ui.Current().WriteClipboard(filepath.FromSlash(ch.Path)) })
}

func (a *app) addToGitignore(ch gitview.Change) {
	root := a.gitRoot()
	if root == "" || ch.Path == "" || ch.Path == ".gitignore" {
		return
	}
	if !a.savedForGitAt(root, []gitview.Change{{Path: ".gitignore"}}) {
		return
	}
	added := false
	a.runGitAt(root, loc.GitAddToGitignore(), true, func(ctx context.Context, dir string) error {
		var err error
		added, err = gitview.AddToGitignore(ctx, dir, ch.Path)
		return err
	}, func() {
		if added {
			a.notifySuccess("Git", loc.GitAddedToGitignore(ch.Path))
		} else {
			a.notifyInfo("Git", loc.GitAlreadyInGitignore(ch.Path))
		}
	})
}
