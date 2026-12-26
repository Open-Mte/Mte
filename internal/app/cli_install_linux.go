//go:build linux

package app

import (
	"errors"
	"os"
	"path/filepath"

	"github.com/egoist/mygo"

	"mte/internal/loc"
)

const linuxSystemCLITarget = "/usr/bin/" + cliCommandName

func linuxUserCLITarget() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return "", errors.New("cannot determine home directory")
	}
	return filepath.Join(home, ".local", "bin", cliCommandName), nil
}

func linuxCLISource() (string, error) {
	if resDir, err := mygo.App.Path(mygo.PathResources); err == nil && resDir != "" {
		candidate := filepath.Join(resDir, "bin", cliCommandName)
		if info, statErr := os.Stat(candidate); statErr == nil && !info.IsDir() {
			return candidate, nil
		}
	}
	if exe, err := os.Executable(); err == nil && exe != "" {
		if resolved, err := filepath.EvalSymlinks(exe); err == nil {
			exe = resolved
		}
		candidate := filepath.Join(filepath.Dir(exe), "bin", cliCommandName)
		if info, statErr := os.Stat(candidate); statErr == nil && !info.IsDir() {
			return candidate, nil
		}
		if info, statErr := os.Stat(exe); statErr == nil && !info.IsDir() {
			return exe, nil
		}
	}
	return "", errCLISourceMissing
}

func installCLICommand() (string, error) {
	source, err := linuxCLISource()
	if err != nil {
		return "", errors.New(loc.CliSourceMissing())
	}
	target, err := linuxUserCLITarget()
	if err != nil {
		return "", err
	}
	if err := installSymlinkAt(source, target); err != nil {
		if errors.Is(err, errCLITargetConflict) {
			return "", errors.New(loc.CliTargetConflict(target))
		}
		return "", err
	}
	binDir := filepath.Dir(target)
	if !pathEnvContainsDir(os.Getenv("PATH"), binDir, false) {
		return loc.CliInstalledNeedPath(target, binDir), nil
	}
	return loc.CliInstalled(target), nil
}

func uninstallCLICommand() (string, error) {
	source, _ := linuxCLISource()
	target, err := linuxUserCLITarget()
	if err != nil {
		return "", err
	}
	if err := uninstallSymlinkAt(source, target); err != nil {
		if errors.Is(err, errCLINotInstalled) {
			if _, statErr := os.Lstat(linuxSystemCLITarget); statErr == nil {
				return loc.CliSystemManaged(linuxSystemCLITarget), nil
			}
			return loc.CliNotInstalled(target), nil
		}
		if errors.Is(err, errCLITargetConflict) {
			return "", errors.New(loc.CliTargetConflict(target))
		}
		return "", err
	}
	return loc.CliUninstalled(target), nil
}
