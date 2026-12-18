//go:build !ios

package pathutil

import (
	"unsafe"

	"golang.org/x/sys/unix"
)

func diskPath(name string) string {
	fd, err := unix.Open(name, unix.O_EVTONLY|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
	if err != nil {
		return ""
	}
	defer unix.Close(fd)
	var buf [unix.PathMax]byte
	if _, _, errno := unix.Syscall(unix.SYS_FCNTL, uintptr(fd), unix.F_GETPATH, uintptr(unsafe.Pointer(&buf[0]))); errno != 0 {
		return ""
	}
	return unix.ByteSliceToString(buf[:])
}
