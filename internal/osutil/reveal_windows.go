//go:build windows

package osutil

import (
	"os/exec"
	"path/filepath"
)

// revealCommand names the program that shows dir in the system file
// manager and the arguments it takes.
func revealCommand(dir string) (string, []string, error) {
	abs, err := filepath.Abs(dir)
	if err != nil {
		return "", nil, err
	}
	return "explorer.exe", []string{abs}, nil
}

// RevealInFileManager opens dir in the system file manager.
func RevealInFileManager(dir string) error {
	name, args, err := revealCommand(dir)
	if err != nil {
		return err
	}
	// explorer exits non-zero even when it succeeds, so start it without
	// waiting for the window.
	return exec.Command(name, args...).Start()
}
