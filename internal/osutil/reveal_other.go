//go:build !windows

package osutil

import (
	"os/exec"
	"path/filepath"
	"runtime"
)

// revealCommand names the program that shows dir in the system file
// manager and the arguments it takes.
func revealCommand(dir string) (string, []string, error) {
	abs, err := filepath.Abs(dir)
	if err != nil {
		return "", nil, err
	}
	if runtime.GOOS == "darwin" {
		return "open", []string{abs}, nil
	}
	return "xdg-open", []string{abs}, nil
}

// RevealInFileManager opens dir in the system file manager.
func RevealInFileManager(dir string) error {
	name, args, err := revealCommand(dir)
	if err != nil {
		return err
	}
	return exec.Command(name, args...).Start()
}
