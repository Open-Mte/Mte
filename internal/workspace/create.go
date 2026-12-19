package workspace

import (
	"crypto/rand"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"mte/internal/loc"
)

// Create adds an empty file or folder below an existing tree directory
// (empty for the workspace root). Only parents named in name may be created.
func Create(root, dir, name string, folder bool) (string, error) {
	return create(root, dir, name, folder, nil)
}

// RestoreMissing publishes an archived file below the workspace without
// following linked parents or replacing a concurrently created file.
func RestoreMissing(root, name string, data []byte) error {
	if data == nil {
		data = []byte{}
	}
	_, err := create(root, "", name, false, data)
	return err
}

func create(root, dir, name string, folder bool, data []byte) (string, error) {
	if !validPath(name) || name == "." {
		return "", errors.New(loc.FilesInvalidPath())
	}
	parts := strings.Split(filepath.ToSlash(name), "/")
	for _, part := range parts {
		if strings.TrimSpace(part) == "" || strings.EqualFold(part, ".git") {
			return "", errors.New(loc.FilesReservedName())
		}
		if runtime.GOOS == "windows" && (strings.HasSuffix(part, ".") || strings.HasSuffix(part, " ")) {
			return "", errors.New(loc.FilesWindowsName())
		}
	}

	r, err := os.OpenRoot(root)
	if err != nil {
		return "", fmt.Errorf("%s%w", loc.FilesOpenWorkspaceFailed(), err)
	}
	defer r.Close()
	if dir == "" {
		dir = "."
	}
	if err := checkDir(r, dir, nil); err != nil {
		return "", errors.New(loc.FilesInvalidTarget())
	}

	dst := filepath.Join(dir, name)
	for len(parts) > 1 {
		next := filepath.Join(dir, parts[0])
		info, err := r.Lstat(next)
		if errors.Is(err, fs.ErrNotExist) {
			break
		}
		if err != nil {
			return "", fmt.Errorf("%s%w", loc.FilesCheckFolderFailed(next), err)
		}
		if !info.IsDir() {
			return "", errors.New(loc.FilesNotFolder(next))
		}
		dir, parts = next, parts[1:]
	}

	parent, err := r.OpenRoot(dir)
	if err != nil {
		return "", fmt.Errorf("%s%w", loc.FilesOpenTargetFailed(), err)
	}
	defer parent.Close()
	if err := createNew(parent, parts, folder, data); err != nil {
		if errors.Is(err, fs.ErrExist) {
			return "", errors.New(loc.FilesAlreadyExists(parts[0]))
		}
		if errors.Is(err, fs.ErrPermission) {
			return "", errors.New(loc.FilesCannotCreate())
		}
		return "", fmt.Errorf("%s%w", loc.FilesCreateFailed(dst), err)
	}
	return dst, nil
}

func createNew(r *os.Root, parts []string, folder bool, data []byte) error {
	if len(parts) == 1 && data == nil {
		return createItem(r, parts[0], folder, nil)
	}
	// Build the entire missing subtree privately. A failure or a
	// concurrent creator must not leave empty parents or replace data.
	tmp := ".mte-create-" + rand.Text()
	if err := r.Mkdir(tmp, 0o700); err != nil {
		return err
	}
	defer r.RemoveAll(tmp)
	target := filepath.Join(tmp, filepath.Join(parts...))
	if err := r.MkdirAll(filepath.Dir(target), 0o777); err != nil {
		return err
	}
	if err := createItem(r, target, folder, data); err != nil {
		return err
	}
	return renameExclusive(r, filepath.Join(tmp, parts[0]), parts[0])
}

func createItem(r *os.Root, path string, folder bool, data []byte) error {
	if folder {
		return r.Mkdir(path, 0o777)
	}
	mode := os.FileMode(0o666)
	if data != nil {
		mode = 0o600
	}
	f, err := r.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, mode)
	if err != nil {
		return err
	}
	if data != nil {
		_, err = f.Write(data)
		if err == nil {
			err = f.Sync()
		}
	}
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	return err
}

// PublishNew moves a completed temporary file into place without replacing
// an entry created since the Save As dialog closed. Both names must be in
// the same directory. This also works on volumes without hard links.
func PublishNew(tmp, dest string) error {
	dir := filepath.Dir(tmp)
	if dir != filepath.Dir(dest) {
		return os.ErrInvalid
	}
	r, err := os.OpenRoot(dir)
	if err != nil {
		return err
	}
	defer r.Close()
	return renameExclusive(r, filepath.Base(tmp), filepath.Base(dest))
}
