//go:build windows

package app

import (
	"errors"
	"os"
	"path/filepath"
	"syscall"
	"unsafe"

	"github.com/egoist/mygo"
	"golang.org/x/sys/windows/registry"

	"mte/internal/loc"
)

const (
	winHWND_BROADCAST    = 0xffff
	winWM_SETTINGCHANGE  = 0x001a
	winSMTO_ABORTIFHUNG  = 0x0002
)

var (
	user32CLI              = syscall.NewLazyDLL("user32.dll")
	procSendMessageTimeout = user32CLI.NewProc("SendMessageTimeoutW")
)

func windowsCLIBinDir() (string, error) {
	if resDir, err := mygo.App.Path(mygo.PathResources); err == nil && resDir != "" {
		binDir := filepath.Join(resDir, "bin")
		if info, err := os.Stat(filepath.Join(binDir, cliCommandName+".cmd")); err == nil && !info.IsDir() {
			return binDir, nil
		}
	}
	if exe, err := os.Executable(); err == nil && exe != "" {
		binDir := filepath.Join(filepath.Dir(exe), "bin")
		if info, err := os.Stat(filepath.Join(binDir, cliCommandName+".cmd")); err == nil && !info.IsDir() {
			return binDir, nil
		}
	}
	return "", errCLISourceMissing
}

func installCLICommand() (string, error) {
	binDir, err := windowsCLIBinDir()
	if err != nil {
		return "", errors.New(loc.CliSourceMissing())
	}
	if err := updateWindowsUserPath(func(cur string) (string, bool) {
		return addWindowsPathEntry(cur, binDir)
	}); err != nil {
		return "", err
	}
	return loc.CliInstalled(binDir), nil
}

func uninstallCLICommand() (string, error) {
	binDir, err := windowsCLIBinDir()
	if err != nil {
		return "", errors.New(loc.CliSourceMissing())
	}
	var removed bool
	if err := updateWindowsUserPath(func(cur string) (string, bool) {
		updated, changed := removeWindowsPathEntry(cur, binDir)
		removed = changed
		return updated, changed
	}); err != nil {
		return "", err
	}
	if !removed {
		return loc.CliNotInstalled(binDir), nil
	}
	return loc.CliUninstalled(binDir), nil
}

func updateWindowsUserPath(transform func(current string) (updated string, changed bool)) error {
	k, _, err := registry.CreateKey(registry.CURRENT_USER, `Environment`, registry.QUERY_VALUE|registry.SET_VALUE)
	if err != nil {
		return err
	}
	defer k.Close()

	cur, valType, err := k.GetStringValue("Path")
	if err != nil {
		if !errors.Is(err, registry.ErrNotExist) {
			return err
		}
		cur = ""
		valType = registry.EXPAND_SZ
	}

	updated, changed := transform(cur)
	if !changed {
		return nil
	}

	if valType == registry.SZ {
		if err := k.SetStringValue("Path", updated); err != nil {
			return err
		}
	} else {
		if err := k.SetExpandStringValue("Path", updated); err != nil {
			return err
		}
	}
	broadcastEnvironmentChange()
	return nil
}

func broadcastEnvironmentChange() {
	envPtr, err := syscall.UTF16PtrFromString("Environment")
	if err != nil {
		return
	}
	var result uintptr
	_, _, _ = procSendMessageTimeout.Call(
		winHWND_BROADCAST,
		winWM_SETTINGCHANGE,
		0,
		uintptr(unsafe.Pointer(envPtr)),
		winSMTO_ABORTIFHUNG,
		5000,
		uintptr(unsafe.Pointer(&result)),
	)
}
