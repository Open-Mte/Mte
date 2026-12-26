//go:build darwin

package app

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/egoist/mygo"

	"mte/internal/loc"
)

const darwinCLITarget = "/usr/local/bin/" + cliCommandName

func darwinCLISource() (string, error) {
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
		candidate := filepath.Clean(filepath.Join(filepath.Dir(exe), "..", "Resources", "bin", cliCommandName))
		if info, statErr := os.Stat(candidate); statErr == nil && !info.IsDir() {
			return candidate, nil
		}
	}
	return "", errCLISourceMissing
}

func installCLICommand() (string, error) {
	source, err := darwinCLISource()
	if err != nil {
		return "", errors.New(loc.CliSourceMissing())
	}
	if err := installSymlinkAt(source, darwinCLITarget); err == nil {
		return loc.CliInstalled(darwinCLITarget), nil
	} else if errors.Is(err, errCLITargetConflict) {
		return "", errors.New(loc.CliTargetConflict(darwinCLITarget))
	} else if !errors.Is(err, os.ErrPermission) {
		return "", err
	}

	// /usr/local/bin requires administrator privileges: request via macOS auth prompt.
	shellCmd := fmt.Sprintf("mkdir -p %s && ln -sf %s %s",
		shellQuoteSingle(filepath.Dir(darwinCLITarget)),
		shellQuoteSingle(source),
		shellQuoteSingle(darwinCLITarget),
	)
	if err := runDarwinAdminShell(shellCmd); err != nil {
		return "", err
	}
	return loc.CliInstalled(darwinCLITarget), nil
}

func uninstallCLICommand() (string, error) {
	source, _ := darwinCLISource()
	if err := uninstallSymlinkAt(source, darwinCLITarget); err == nil {
		return loc.CliUninstalled(darwinCLITarget), nil
	} else if errors.Is(err, errCLINotInstalled) {
		return loc.CliNotInstalled(darwinCLITarget), nil
	} else if errors.Is(err, errCLITargetConflict) {
		return "", errors.New(loc.CliTargetConflict(darwinCLITarget))
	} else if !errors.Is(err, os.ErrPermission) {
		return "", err
	}

	shellCmd := fmt.Sprintf("rm -f %s", shellQuoteSingle(darwinCLITarget))
	if err := runDarwinAdminShell(shellCmd); err != nil {
		return "", err
	}
	return loc.CliUninstalled(darwinCLITarget), nil
}

func runDarwinAdminShell(shellCmd string) error {
	script := "do shell script " + appleScriptString(shellCmd) + " with administrator privileges"
	out, err := exec.Command("/usr/bin/osascript", "-e", script).CombinedOutput()
	if err != nil {
		msg := strings.TrimSpace(string(out))
		// AppleScript error -128 indicates user canceled the authorization dialog.
		if strings.Contains(msg, "(-128)") || strings.Contains(strings.ToLower(msg), "user canceled") {
			return errCLIInstallCanceled
		}
		if msg != "" {
			return errors.New(msg)
		}
		return err
	}
	return nil
}
