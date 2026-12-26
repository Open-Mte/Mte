//go:build !windows && !linux

package app

import "errors"

func installSystemContextMenu() (string, error) {
	return "", errors.New("system context menu registration is not supported on this platform")
}

func uninstallSystemContextMenu() (string, error) {
	return "", errors.New("system context menu uninstallation is not supported on this platform")
}
