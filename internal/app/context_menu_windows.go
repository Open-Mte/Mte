//go:build windows

package app

import (
	"errors"
	"os"
	"syscall"

	"golang.org/x/sys/windows/registry"

	"mte/internal/loc"
)

const (
	winSHCNE_ASSOCCHANGED = 0x08000000
	winSHCNF_IDLIST       = 0x0000
)

var (
	shell32ContextMenu = syscall.NewLazyDLL("shell32.dll")
	procSHChangeNotify = shell32ContextMenu.NewProc("SHChangeNotify")
)

func installSystemContextMenu() (string, error) {
	exe, err := os.Executable()
	if err != nil || exe == "" {
		return "", errors.New("cannot locate MTE executable")
	}
	label := loc.ContextMenuOpenWithMTE()
	if label == "" {
		label = "Open with MTE"
	}
	for _, entry := range windowsContextMenuEntries(exe, label) {
		k, _, err := registry.CreateKey(registry.CURRENT_USER, entry.keyPath, registry.SET_VALUE)
		if err != nil {
			return "", err
		}
		if err := k.SetStringValue("", entry.label); err != nil {
			_ = k.Close()
			return "", err
		}
		if err := k.SetStringValue("Icon", entry.icon); err != nil {
			_ = k.Close()
			return "", err
		}
		_ = k.Close()

		cmdKey, _, err := registry.CreateKey(registry.CURRENT_USER, entry.keyPath+`\command`, registry.SET_VALUE)
		if err != nil {
			return "", err
		}
		if err := cmdKey.SetStringValue("", entry.command); err != nil {
			_ = cmdKey.Close()
			return "", err
		}
		_ = cmdKey.Close()
	}
	notifyShellAssociationsChanged()
	return loc.ContextMenuInstalled(), nil
}

func uninstallSystemContextMenu() (string, error) {
	var removed bool
	for _, entry := range windowsContextMenuEntries("", "") {
		if err := registry.DeleteKey(registry.CURRENT_USER, entry.keyPath+`\command`); err == nil {
			removed = true
		} else if !errors.Is(err, registry.ErrNotExist) {
			return "", err
		}
		if err := registry.DeleteKey(registry.CURRENT_USER, entry.keyPath); err == nil {
			removed = true
		} else if !errors.Is(err, registry.ErrNotExist) {
			return "", err
		}
	}
	if !removed {
		return loc.ContextMenuNotInstalled(), nil
	}
	notifyShellAssociationsChanged()
	return loc.ContextMenuUninstalled(), nil
}

func notifyShellAssociationsChanged() {
	_, _, _ = procSHChangeNotify.Call(winSHCNE_ASSOCCHANGED, winSHCNF_IDLIST, 0, 0)
}
