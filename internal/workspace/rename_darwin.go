package workspace

import (
	"os"

	"golang.org/x/sys/unix"
)

func renameAt(from *os.File, src string, to *os.File, dst string) error {
	return unix.RenameatxNp(int(from.Fd()), src, int(to.Fd()), dst, unix.RENAME_EXCL)
}
