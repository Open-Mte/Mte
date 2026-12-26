//go:build windows

package app

import (
	"os"
	"syscall"

	"golang.org/x/sys/windows"
)

const (
	winAttachParentProcess = ^uintptr(0) // (DWORD)-1
	winStillActive         = 259
)

var (
	kernel32CLI      = syscall.NewLazyDLL("kernel32.dll")
	procAttachConCLI = kernel32CLI.NewProc("AttachConsole")
	procFreeConCLI   = kernel32CLI.NewProc("FreeConsole")
)

func detachedSysProcAttr() *syscall.SysProcAttr {
	return &syscall.SysProcAttr{
		CreationFlags: windows.CREATE_NEW_PROCESS_GROUP | windows.DETACHED_PROCESS,
	}
}

// attachCLIStreams binds os.Stdout and os.Stderr to the parent console when
// running a windowsgui binary from cmd.exe / PowerShell without redirection.
func attachCLIStreams() func() {
	outOK := validStdHandle(windows.STD_OUTPUT_HANDLE)
	errOK := validStdHandle(windows.STD_ERROR_HANDLE)
	if outOK && errOK {
		return func() {}
	}
	r, _, _ := procAttachConCLI.Call(winAttachParentProcess)
	if r == 0 {
		return func() {}
	}
	var opened []*os.File
	if !outOK {
		if f, err := os.OpenFile("CONOUT$", os.O_WRONLY, 0); err == nil {
			os.Stdout = f
			opened = append(opened, f)
		}
	}
	if !errOK {
		if f, err := os.OpenFile("CONOUT$", os.O_WRONLY, 0); err == nil {
			os.Stderr = f
			opened = append(opened, f)
		}
	}
	return func() {
		for _, f := range opened {
			_ = f.Close()
		}
		_, _, _ = procFreeConCLI.Call()
	}
}

func validStdHandle(which uint32) bool {
	h, err := windows.GetStdHandle(which)
	if err != nil || h == 0 || h == windows.InvalidHandle {
		return false
	}
	var mode uint32
	if err := windows.GetConsoleMode(h, &mode); err == nil {
		return true
	}
	t, err := windows.GetFileType(h)
	return err == nil && t != windows.FILE_TYPE_UNKNOWN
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
	h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, uint32(pid))
	if err != nil {
		return false
	}
	defer windows.CloseHandle(h)
	var code uint32
	if err := windows.GetExitCodeProcess(h, &code); err != nil {
		return false
	}
	return code == winStillActive
}
