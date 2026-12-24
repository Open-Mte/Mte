//go:build windows

// Package osutil centralizes small cross-platform OS primitives (process window
// flags, atomic file replacement, environment merging, and executable lookup)
// so callers stay uniform across macOS, Linux, and Windows.
package osutil

import (
	"os/exec"
	"syscall"

	"golang.org/x/sys/windows"
)

// HideWindow prevents a background subprocess from flashing a console window
// when launched from a Windows GUI application.
func HideWindow(cmd *exec.Cmd) {
	if cmd == nil {
		return
	}
	if cmd.SysProcAttr == nil {
		cmd.SysProcAttr = &syscall.SysProcAttr{}
	}
	cmd.SysProcAttr.CreationFlags |= windows.CREATE_NO_WINDOW
}
