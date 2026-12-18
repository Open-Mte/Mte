package main

import (
	"path"
	"slices"
	"strings"

	"mte/internal/gitview"
)

// Both Git views use slash-separated paths from Git. Build folders from the
// changes alone, including deleted files and paths absent from the worktree.
func gitFileTree[T any](changes []gitview.Change, folder func(path, label string, children []T) T, file func(gitview.Change) T) []T {
	type dir struct {
		path, name string
		dirs       []*dir
		files      []gitview.Change
	}
	root := &dir{}
	dirs := make(map[string]*dir)
	for _, ch := range changes {
		parent := root
		for i, r := range ch.Path {
			if r != '/' {
				continue
			}
			prefix := ch.Path[:i]
			if dirs[prefix] == nil {
				child := &dir{path: prefix, name: path.Base(prefix)}
				dirs[prefix] = child
				parent.dirs = append(parent.dirs, child)
			}
			parent = dirs[prefix]
		}
		parent.files = append(parent.files, ch)
	}

	var build func(*dir) []T
	build = func(d *dir) []T {
		slices.SortFunc(d.dirs, func(a, b *dir) int { return strings.Compare(a.name, b.name) })
		slices.SortFunc(d.files, func(a, b gitview.Change) int { return strings.Compare(a.Path, b.Path) })
		items := make([]T, 0, len(d.dirs)+len(d.files))
		for _, child := range d.dirs {
			label := child.name
			for len(child.dirs) == 1 && len(child.files) == 0 {
				child = child.dirs[0]
				label += " / " + child.name
			}
			items = append(items, folder(child.path, label, build(child)))
		}
		for _, ch := range d.files {
			items = append(items, file(ch))
		}
		return items
	}
	return build(root)
}
