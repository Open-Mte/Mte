package app

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/egoist/mygo/ui"

	"mte/internal/loc"
)

var (
	errCLIInstallCanceled = errors.New("cli install canceled")
	errCLITargetConflict  = errors.New("cli target conflict")
	errCLISourceMissing   = errors.New("cli source missing")
	errCLINotInstalled    = errors.New("cli not installed")
)

func (a *app) installCLICommandUI() {
	c := ui.Current()
	go func() {
		msg, err := installCLICommand()
		c.Post(func() {
			if err != nil {
				if errors.Is(err, errCLIInstallCanceled) {
					a.notifyInfo("", loc.CliInstallCanceled())
					return
				}
				a.notifyError("", loc.CliInstallFailed(err.Error()), "")
				return
			}
			a.notifySuccess("", msg)
		})
	}()
}

func (a *app) uninstallCLICommandUI() {
	c := ui.Current()
	go func() {
		msg, err := uninstallCLICommand()
		c.Post(func() {
			if err != nil {
				if errors.Is(err, errCLIInstallCanceled) {
					a.notifyInfo("", loc.CliInstallCanceled())
					return
				}
				a.notifyError("", loc.CliUninstallFailed(err.Error()), "")
				return
			}
			a.notifySuccess("", msg)
		})
	}()
}

func supportsCLIInstallCommand() bool {
	switch runtime.GOOS {
	case "darwin", "linux", "windows":
		return true
	default:
		return false
	}
}

// isMTESymlink reports whether target is a symlink belonging to an MTE install
// (or a broken symlink pointing to a previous MTE location).
func isMTESymlink(target, expectedSource string) (isSymlink bool, ownedByMTE bool, err error) {
	info, err := os.Lstat(target)
	if err != nil {
		if os.IsNotExist(err) {
			return false, false, nil
		}
		return false, false, err
	}
	if info.Mode()&os.ModeSymlink == 0 {
		return false, false, nil
	}
	dest, err := os.Readlink(target)
	if err != nil {
		return true, false, err
	}
	if !filepath.IsAbs(dest) {
		dest = filepath.Join(filepath.Dir(target), dest)
	}
	cleanDest := filepath.Clean(dest)
	cleanExpected := filepath.Clean(expectedSource)
	if expectedSource != "" && cleanDest == cleanExpected {
		return true, true, nil
	}
	lower := strings.ToLower(filepath.ToSlash(cleanDest))
	if strings.Contains(lower, "mte.app/") ||
		strings.HasSuffix(lower, "/bin/mte") && strings.Contains(lower, "mte") ||
		strings.HasSuffix(lower, "/mte") && strings.Contains(lower, "mte") {
		return true, true, nil
	}
	return true, false, nil
}

func installSymlinkAt(source, target string) error {
	if _, err := os.Stat(source); err != nil {
		return errCLISourceMissing
	}
	if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
		return err
	}
	if info, err := os.Lstat(target); err == nil {
		isLink, owned, linkErr := isMTESymlink(target, source)
		if linkErr != nil {
			return linkErr
		}
		if !isLink || !owned {
			_ = info
			return errCLITargetConflict
		}
		if err := os.Remove(target); err != nil {
			return err
		}
	} else if !os.IsNotExist(err) {
		return err
	}
	return os.Symlink(source, target)
}

func uninstallSymlinkAt(source, target string) error {
	if _, err := os.Lstat(target); err != nil {
		if os.IsNotExist(err) {
			return errCLINotInstalled
		}
		return err
	}
	isLink, owned, err := isMTESymlink(target, source)
	if err != nil {
		return err
	}
	if !isLink || !owned {
		return errCLITargetConflict
	}
	return os.Remove(target)
}

func pathEnvContainsDir(pathEnv, dir string, caseInsensitive bool) bool {
	if dir == "" {
		return false
	}
	want := normalizePathEntry(dir, caseInsensitive)
	for entry := range strings.SplitSeq(pathEnv, string(os.PathListSeparator)) {
		if entry == "" {
			continue
		}
		if normalizePathEntry(entry, caseInsensitive) == want {
			return true
		}
	}
	return false
}

func normalizePathEntry(entry string, caseInsensitive bool) string {
	s := strings.TrimSpace(entry)
	s = strings.Trim(s, `"`)
	s = strings.TrimRight(s, `/\`)
	if caseInsensitive {
		s = strings.ToLower(s)
		s = strings.ReplaceAll(s, "/", `\`)
	}
	return s
}

func addWindowsPathEntry(currentPath, dir string) (updated string, changed bool) {
	want := normalizePathEntry(dir, true)
	if want == "" {
		return currentPath, false
	}
	var parts []string
	for raw := range strings.SplitSeq(currentPath, ";") {
		trimmed := strings.TrimSpace(raw)
		if trimmed == "" {
			continue
		}
		if normalizePathEntry(trimmed, true) == want {
			return currentPath, false
		}
		parts = append(parts, trimmed)
	}
	parts = append(parts, strings.TrimRight(strings.TrimSpace(dir), `/\`))
	return strings.Join(parts, ";"), true
}

func removeWindowsPathEntry(currentPath, dir string) (updated string, changed bool) {
	want := normalizePathEntry(dir, true)
	if want == "" {
		return currentPath, false
	}
	var parts []string
	for raw := range strings.SplitSeq(currentPath, ";") {
		trimmed := strings.TrimSpace(raw)
		if trimmed == "" {
			continue
		}
		if normalizePathEntry(trimmed, true) == want {
			changed = true
			continue
		}
		parts = append(parts, trimmed)
	}
	if !changed {
		return currentPath, false
	}
	return strings.Join(parts, ";"), true
}

func shellQuoteSingle(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

func appleScriptString(s string) string {
	s = strings.ReplaceAll(s, `\`, `\\`)
	s = strings.ReplaceAll(s, `"`, `\"`)
	return `"` + s + `"`
}
