//go:build !android

package workspace

import (
	"os"

	"golang.org/x/sys/unix"
)

func renameAt(from *os.File, src string, to *os.File, dst string) error {
	// Fail safely if the kernel or filesystem lacks RENAME_NOREPLACE.
	return unix.Renameat2(int(from.Fd()), src, int(to.Fd()), dst, unix.RENAME_NOREPLACE)
}
