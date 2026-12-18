package gitview

import (
	"os/exec"
	"syscall"

	"golang.org/x/sys/windows"
)

// A GUI process has no console for git.exe to inherit. Avoid opening a
// console window for every background status check and Git operation.
func configureGitProcess(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: windows.CREATE_NO_WINDOW}
}
