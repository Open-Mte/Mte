//go:build (!darwin && !linux && !windows) || android

package workspace

import (
	"errors"
	"io/fs"
	"os"
)

// Best effort outside the supported desktop platforms.
func renameExclusive(r *os.Root, src, dst string) error {
	if _, err := r.Lstat(dst); err == nil {
		return fs.ErrExist
	} else if !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return r.Rename(src, dst)
}
