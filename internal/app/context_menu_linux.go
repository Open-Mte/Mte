//go:build linux

package app

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"

	"mte/internal/loc"
)

func linuxDataHome() (string, error) {
	if v := os.Getenv("XDG_DATA_HOME"); v != "" {
		return v, nil
	}
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return "", errors.New("cannot determine home directory")
	}
	return filepath.Join(home, ".local", "share"), nil
}

func hasLinuxNautilus(dataHome string) bool {
	if _, err := os.Stat(filepath.Join(dataHome, "nautilus")); err == nil {
		return true
	}
	_, err := exec.LookPath("nautilus")
	return err == nil
}

func installSystemContextMenu() (string, error) {
	execPath, err := linuxCLISource()
	if err != nil {
		return "", errors.New(loc.CliSourceMissing())
	}
	dataHome, err := linuxDataHome()
	if err != nil {
		return "", err
	}
	if _, err := installLinuxContextMenuIn(dataHome, execPath, hasLinuxNautilus(dataHome)); err != nil {
		return "", err
	}
	return loc.ContextMenuInstalled(), nil
}

func uninstallSystemContextMenu() (string, error) {
	dataHome, err := linuxDataHome()
	if err != nil {
		return "", err
	}
	removed, err := uninstallLinuxContextMenuIn(dataHome)
	if err != nil {
		return "", err
	}
	if len(removed) == 0 {
		return loc.ContextMenuNotInstalled(), nil
	}
	return loc.ContextMenuUninstalled(), nil
}
