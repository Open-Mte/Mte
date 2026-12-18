//go:build !android

package pathutil

import (
	"os"
	"strconv"

	"golang.org/x/sys/unix"
)

func diskPath(name string) string {
	// O_PATH works on directories and special files without reading them.
	fd, err := unix.Open(name, unix.O_PATH|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
	if err != nil {
		return ""
	}
	defer unix.Close(fd)
	actual, _ := os.Readlink("/proc/self/fd/" + strconv.Itoa(fd))
	return actual
}
