//go:build !windows

package app

import (
	"errors"
	"fmt"
	"os"
	"syscall"
)

const cliOpenNoFollowFlag = syscall.O_NOFOLLOW

func cliTempDirName() string {
	return fmt.Sprintf("mte-cli-%d", os.Getuid())
}

func verifyCLITempDirOwner(info os.FileInfo) error {
	st, ok := info.Sys().(*syscall.Stat_t)
	if !ok {
		return nil
	}
	if st.Uid != uint32(os.Getuid()) {
		return errors.New("CLI temp directory is not owned by current user")
	}
	return nil
}

func verifyCLITempDirSecurity(root *os.Root, info os.FileInfo) error {
	if err := verifyCLITempDirOwner(info); err != nil {
		return err
	}
	if info.Mode().Perm()&0o077 != 0 {
		if err := root.Chmod(".", 0o700); err != nil {
			return err
		}
		updated, err := root.Stat(".")
		if err != nil {
			return err
		}
		if err := verifyCLITempDirOwner(updated); err != nil {
			return err
		}
		if updated.Mode().Perm()&0o077 != 0 {
			return errors.New("CLI temp directory permissions are too broad")
		}
	}
	return nil
}

func verifyCLITempRegularFile(info os.FileInfo) error {
	st, ok := info.Sys().(*syscall.Stat_t)
	if !ok {
		return nil
	}
	if st.Uid != uint32(os.Getuid()) {
		return errors.New("CLI temp file is not owned by current user")
	}
	if st.Nlink != 1 {
		return errors.New("CLI temp file must not be hard-linked")
	}
	return nil
}

func verifyCLITempOpenFile(_ *os.File, info os.FileInfo) error {
	return verifyCLITempRegularFile(info)
}

func detachedSysProcAttr() *syscall.SysProcAttr {
	return &syscall.SysProcAttr{Setsid: true}
}

func attachCLIStreams() func() {
	return func() {}
}

func isInteractiveTerminal() bool {
	return isCharDevice(os.Stdin) || isCharDevice(os.Stdout)
}

func isCharDevice(f *os.File) bool {
	if f == nil {
		return false
	}
	info, err := f.Stat()
	if err != nil {
		return false
	}
	return info.Mode()&os.ModeCharDevice != 0
}

func processAlive(pid int) bool {
	if pid <= 0 {
		return false
	}
	err := syscall.Kill(pid, 0)
	return err == nil || errors.Is(err, syscall.EPERM)
}
