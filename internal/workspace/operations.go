package workspace

import (
	"crypto/rand"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"mte/internal/loc"
)

func validPath(name string) bool {
	return filepath.IsLocal(name) && fs.ValidPath(filepath.ToSlash(name)) && !strings.ContainsRune(name, 0)
}

// Recheck expanded directories: any component could have become a symlink.
// Compare identities, not spelling, to catch pasting a folder inside itself
// through a different capitalization on case-insensitive volumes.
func checkDir(r *os.Root, dir string, exclude fs.FileInfo) error {
	if !validPath(dir) {
		return fs.ErrInvalid
	}
	for p := dir; p != "."; p = filepath.Dir(p) {
		info, err := r.Lstat(p)
		if err != nil {
			return err
		}
		if !info.IsDir() || strings.EqualFold(info.Name(), ".git") {
			return fs.ErrInvalid
		}
		if exclude != nil && os.SameFile(info, exclude) {
			return errors.New(loc.FilesPasteIntoSelf())
		}
	}
	return nil
}

// CheckEntry verifies that a tree item still exists with the same type
// beneath the workspace, before handing it to the system file manager.
func CheckEntry(root string, e Entry) error {
	r, err := os.OpenRoot(root)
	if err != nil {
		return err
	}
	defer r.Close()
	_, err = checkEntry(r, e)
	return err
}

func checkEntry(r *os.Root, e Entry) (fs.FileInfo, error) {
	if !validPath(e.Path) || e.Path == "." || strings.EqualFold(filepath.Base(e.Path), ".git") {
		return nil, fs.ErrInvalid
	}
	if err := checkDir(r, filepath.Dir(e.Path), nil); err != nil {
		return nil, err
	}
	info, err := r.Lstat(e.Path)
	if err != nil {
		return nil, err
	}
	if info.IsDir() != e.Dir || !e.Dir && !info.Mode().IsRegular() {
		return nil, errors.New(loc.FilesTypeChanged())
	}
	return info, nil
}

// Rename changes only the item's basename and returns its new relative path.
func Rename(root string, e Entry, name string) (string, error) {
	if !validPath(name) || filepath.Base(name) != name || name == "." || strings.TrimSpace(name) == "" || strings.EqualFold(name, ".git") {
		return "", errors.New(loc.FilesInvalidName())
	}
	return transfer(root, e, filepath.Dir(e.Path), name, true)
}

// Paste copies or moves an item into dir (empty for the workspace root).
// Only copies receive an incremented name on collision.
func Paste(root string, e Entry, dir string, cut bool) (string, error) {
	if dir == "" {
		dir = "."
	}
	return transfer(root, e, dir, filepath.Base(e.Path), cut)
}

func transfer(root string, e Entry, dir, name string, move bool) (string, error) {
	// Input paths can use / even on Windows. Match Join's spelling
	// before checking for an in-place move, without cleaning unsafe paths.
	e.Path = filepath.FromSlash(e.Path)
	r, err := os.OpenRoot(root)
	if err != nil {
		return "", err
	}
	defer r.Close()
	info, err := checkEntry(r, e)
	if err != nil {
		return "", err
	}
	if err := checkDir(r, dir, info); err != nil {
		return "", err
	}
	src := e.Path
	if move && filepath.Join(dir, name) == src {
		return src, nil
	}
	if !move {
		// Publish a complete copy in one rename. A failed copy only ever
		// cleans up its own staging directory, never the requested path.
		tmp := filepath.Join(dir, ".mte-copy-"+rand.Text())
		if err := r.Mkdir(tmp, 0o700); err != nil {
			return "", err
		}
		defer r.RemoveAll(tmp)
		src = filepath.Join(tmp, name)
		if err := copyItem(r, e.Path, src); err != nil {
			return "", err
		}
	}
	for {
		dst := filepath.Join(dir, name)
		err := renameExclusive(r, src, dst)
		if err == nil {
			return dst, nil
		}
		if !errors.Is(err, fs.ErrExist) {
			return "", err
		}
		if move {
			return "", errors.New(loc.FilesAlreadyExists(name))
		}
		name = nextCopyName(name, e.Dir)
	}
}

func nextCopyName(name string, dir bool) string {
	ext := filepath.Ext(name)
	if dir || ext == name {
		ext = ""
	}
	stem := strings.TrimSuffix(name, ext)
	if strings.HasSuffix(stem, " copy") {
		return stem + " 2" + ext
	}
	const suffix = " copy "
	if i := strings.LastIndex(stem, suffix); i >= 0 {
		if n, err := strconv.ParseUint(stem[i+len(suffix):], 10, 32); err == nil && n > 0 {
			return stem[:i] + suffix + strconv.FormatUint(n+1, 10) + ext
		}
	}
	return stem + " copy" + ext
}

func copyItem(r *os.Root, src, dst string) error {
	info, err := r.Lstat(src)
	if err != nil {
		return err
	}
	mode := info.Mode()
	switch {
	case mode.IsDir():
		items, err := fs.ReadDir(r.FS(), filepath.ToSlash(src))
		if err != nil {
			return err
		}
		if err := r.Mkdir(dst, mode.Perm()|0o700); err != nil {
			return err
		}
		for _, item := range items {
			name := item.Name()
			if strings.EqualFold(name, ".git") {
				continue
			}
			if err := copyItem(r, filepath.Join(src, name), filepath.Join(dst, name)); err != nil {
				return err
			}
		}
		return r.Chmod(dst, mode.Perm())
	case mode&fs.ModeSymlink != 0:
		target, err := r.Readlink(src)
		if err != nil {
			return err
		}
		return r.Symlink(target, dst)
	case mode.IsRegular():
		in, err := r.Open(src)
		if err != nil {
			return err
		}
		defer in.Close()
		out, err := r.OpenFile(dst, os.O_WRONLY|os.O_CREATE|os.O_EXCL, mode.Perm())
		if err != nil {
			return err
		}
		_, err = io.Copy(out, in)
		return errors.Join(err, out.Close())
	default:
		return errors.New(loc.FilesCannotCopySpecial(src))
	}
}
