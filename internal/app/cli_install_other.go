//go:build !darwin && !linux && !windows

package app

import "errors"

func installCLICommand() (string, error) {
	return "", errors.New("CLI installation is not supported on this platform")
}

func uninstallCLICommand() (string, error) {
	return "", errors.New("CLI uninstallation is not supported on this platform")
}
