//go:build darwin || (linux && !android) || windows

package workspace

import (
	"crypto/rand"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"mte/internal/loc"
)

// Bind both parents to the workspace. The filesystem checks for a
// conflicting destination as part of the rename itself.
func renameExclusive(r *os.Root, src, dst string) error {
	from, err := r.Open(filepath.Dir(src))
	if err != nil {
		return err
	}
	defer from.Close()
	to := from
	if filepath.Dir(src) != filepath.Dir(dst) {
		to, err = r.Open(filepath.Dir(dst))
		if err != nil {
			return err
		}
		defer to.Close()
	}
	old, name := filepath.Base(src), filepath.Base(dst)
	err = renameAt(from, old, to, name)
	if from != to || !errors.Is(err, fs.ErrExist) || !strings.EqualFold(old, name) {
		return err
	}
	// Some case-insensitive filesystems report a collision with the
	// source itself. A distinct destination must always be left alone.
	before, e := r.Lstat(src)
	if e != nil {
		return e
	}
	after, e := r.Lstat(dst)
	if e != nil || !os.SameFile(before, after) {
		return err
	}
	return renameCase(from, old, name)
}

func renameCase(dir *os.File, old, name string) error {
	// Even a hard link to the same inode is an independent entry.
	items, err := dir.ReadDir(-1)
	if err != nil {
		return err
	}
	for _, item := range items {
		if item.Name() == name {
			return fs.ErrExist
		}
	}
	tmp := ".mte-rename-" + rand.Text()
	if err := renameAt(dir, old, dir, tmp); err != nil {
		return err
	}
	if err := renameAt(dir, tmp, dir, name); err != nil {
		if restore := renameAt(dir, tmp, dir, old); restore != nil {
			return errors.New(loc.FilesRenameFailed(err.Error(), filepath.Join(dir.Name(), tmp), restore.Error()))
		}
		return err
	}
	return nil
}
