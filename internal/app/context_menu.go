package app

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/egoist/mygo/ui"

	"mte/internal/loc"
)

const (
	contextMenuManagedMarker    = "# Managed by MTE"
	linuxKDEServiceMenuFilename = "mte-open.desktop"
	linuxNautilusScriptFilename = "Open with MTE"
)

type windowsContextMenuSpec struct {
	keyPath string
	label   string
	icon    string
	command string
}

func supportsSystemContextMenu() bool {
	return runtime.GOOS == "windows" || runtime.GOOS == "linux"
}

func (a *app) installSystemContextMenuUI() {
	c := ui.Current()
	go func() {
		msg, err := installSystemContextMenu()
		c.Post(func() {
			if err != nil {
				a.notifyError("", loc.ContextMenuInstallFailed(err.Error()), "")
				return
			}
			a.notifySuccess("", msg)
		})
	}()
}

func (a *app) uninstallSystemContextMenuUI() {
	c := ui.Current()
	go func() {
		msg, err := uninstallSystemContextMenu()
		c.Post(func() {
			if err != nil {
				a.notifyError("", loc.ContextMenuUninstallFailed(err.Error()), "")
				return
			}
			a.notifySuccess("", msg)
		})
	}()
}

func windowsContextMenuEntries(exePath, label string) []windowsContextMenuSpec {
	icon := exePath + ",0"
	fileCmd := fmt.Sprintf(`"%s" "%%1"`, exePath)
	dirCmd := fmt.Sprintf(`"%s" "%%V"`, exePath)
	return []windowsContextMenuSpec{
		{
			keyPath: `Software\Classes\*\shell\MTE`,
			label:   label,
			icon:    icon,
			command: fileCmd,
		},
		{
			keyPath: `Software\Classes\Directory\shell\MTE`,
			label:   label,
			icon:    icon,
			command: dirCmd,
		},
		{
			keyPath: `Software\Classes\Directory\Background\shell\MTE`,
			label:   label,
			icon:    icon,
			command: dirCmd,
		},
	}
}

func desktopExecEscape(path string) string {
	replacer := strings.NewReplacer(
		`\`, `\\`,
		`"`, `\"`,
		`$`, `\$`,
		"`", "\\`",
	)
	return `"` + replacer.Replace(path) + `"`
}

func linuxKDEServiceMenuContent(execPath string) string {
	return fmt.Sprintf(`%s
[Desktop Entry]
Type=Service
MimeType=all/allfiles;inode/directory;
Actions=openInMTE;
X-KDE-Priority=TopLevel

[Desktop Action openInMTE]
Name=Open with MTE
Name[zh_CN]=通过 MTE 打开
Icon=mte
Exec=%s %%F
`, contextMenuManagedMarker, desktopExecEscape(execPath))
}

func linuxNautilusScriptContent(execPath string) string {
	quoted := shellQuoteSingle(execPath)
	return fmt.Sprintf(`#!/bin/sh
%s
set -eu

if [ $# -gt 0 ]; then
	exec %s "$@"
elif [ -n "${NAUTILUS_SCRIPT_CURRENT_URI:-}" ]; then
	exec %s "$NAUTILUS_SCRIPT_CURRENT_URI"
else
	exec %s
fi
`, contextMenuManagedMarker, quoted, quoted, quoted)
}

func installLinuxContextMenuIn(dataHome, execPath string, includeNautilus bool) ([]string, error) {
	var written []string

	kdePath := filepath.Join(dataHome, "kio", "servicemenus", linuxKDEServiceMenuFilename)
	if err := os.MkdirAll(filepath.Dir(kdePath), 0o755); err != nil {
		return nil, err
	}
	if err := os.WriteFile(kdePath, []byte(linuxKDEServiceMenuContent(execPath)), 0o644); err != nil {
		return nil, err
	}
	written = append(written, kdePath)

	if includeNautilus {
		nautilusPath := filepath.Join(dataHome, "nautilus", "scripts", linuxNautilusScriptFilename)
		if err := os.MkdirAll(filepath.Dir(nautilusPath), 0o755); err != nil {
			return written, err
		}
		if err := os.WriteFile(nautilusPath, []byte(linuxNautilusScriptContent(execPath)), 0o755); err != nil {
			return written, err
		}
		written = append(written, nautilusPath)
	}
	return written, nil
}

func uninstallLinuxContextMenuIn(dataHome string) ([]string, error) {
	candidates := []string{
		filepath.Join(dataHome, "kio", "servicemenus", linuxKDEServiceMenuFilename),
		filepath.Join(dataHome, "nautilus", "scripts", linuxNautilusScriptFilename),
	}
	var removed []string
	for _, p := range candidates {
		data, err := os.ReadFile(p)
		if err != nil {
			if os.IsNotExist(err) {
				continue
			}
			return removed, err
		}
		if !strings.Contains(string(data), contextMenuManagedMarker) {
			continue
		}
		if err := os.Remove(p); err != nil {
			return removed, err
		}
		removed = append(removed, p)
	}
	return removed, nil
}
