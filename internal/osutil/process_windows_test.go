//go:build windows

package osutil

import (
	"os/exec"
	"testing"

	"golang.org/x/sys/windows"
)

func TestHideWindowSetsCreateNoWindow(t *testing.T) {
	cmd := exec.Command("cmd.exe")
	HideWindow(cmd)
	if cmd.SysProcAttr == nil || cmd.SysProcAttr.CreationFlags&windows.CREATE_NO_WINDOW == 0 {
		t.Fatal("HideWindow did not set CREATE_NO_WINDOW")
	}
}
