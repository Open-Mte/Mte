package app

import (
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/egoist/mygo"
)

const (
	cliWaitPollInterval     = 80 * time.Millisecond
	cliWaitUnclaimedTimeout = 10 * time.Second
)

type cliChildHandle interface {
	Wait() error
}

type cliRuntimeDeps struct {
	stdin        io.Reader
	stdout       io.Writer
	stderr       io.Writer
	executable   func() (string, error)
	getwd        func() (string, error)
	isDev        func() bool
	isTerminal   func() bool
	spawn        func(exe string, args []string, workingDir string) (cliChildHandle, error)
	processAlive func(pid int) bool
	pollInterval time.Duration
	unclaimedMax time.Duration
	signals      <-chan os.Signal
	installPATH          func() (string, error)
	uninstallPATH        func() (string, error)
	installContextMenu   func() (string, error)
	uninstallContextMenu func() (string, error)
}

func defaultCLIRuntimeDeps() cliRuntimeDeps {
	return cliRuntimeDeps{
		stdin:                os.Stdin,
		stdout:               os.Stdout,
		stderr:               os.Stderr,
		executable:           os.Executable,
		getwd:                os.Getwd,
		isDev:                mygo.IsDev,
		isTerminal:           isInteractiveTerminal,
		spawn:                spawnDetachedGUI,
		processAlive:         processAlive,
		pollInterval:         cliWaitPollInterval,
		unclaimedMax:         cliWaitUnclaimedTimeout,
		installPATH:          installCLICommand,
		uninstallPATH:        uninstallCLICommand,
		installContextMenu:   installSystemContextMenu,
		uninstallContextMenu: uninstallSystemContextMenu,
	}
}

func spawnDetachedGUI(exe string, args []string, workingDir string) (cliChildHandle, error) {
	cmd := exec.Command(exe, args...)
	cmd.Dir = workingDir
	cmd.SysProcAttr = detachedSysProcAttr()
	if devNull, err := os.OpenFile(os.DevNull, os.O_RDWR, 0); err == nil {
		cmd.Stdin = devNull
		cmd.Stdout = devNull
		cmd.Stderr = devNull
		defer devNull.Close()
	}
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	return cmd, nil
}

// runCLIIfNeeded intercepts CLI invocations (help, version, stdin, wait, or
// terminal launches that should detach from the shell) before GUI startup.
func runCLIIfNeeded(args []string) (handled bool, exitCode int) {
	deps := defaultCLIRuntimeDeps()
	wd, _ := deps.getwd()
	req, err := parseCLIArgs(args, wd)
	if err != nil {
		cleanup := attachCLIStreams()
		defer cleanup()
		fmt.Fprintf(os.Stderr, "%s: %v\nRun '%s --help' for usage.\n", cliCommandName, err, cliCommandName)
		return true, 2
	}
	if req.showHelp {
		cleanup := attachCLIStreams()
		defer cleanup()
		fmt.Fprint(os.Stdout, cliUsageText())
		return true, 0
	}
	if req.showVersion {
		cleanup := attachCLIStreams()
		defer cleanup()
		fmt.Fprintln(os.Stdout, cliVersionText())
		return true, 0
	}
	if req.installPath {
		cleanup := attachCLIStreams()
		defer cleanup()
		msg, err := deps.installPATH()
		if err != nil {
			fmt.Fprintf(os.Stderr, "%s: %v\n", cliCommandName, err)
			return true, 1
		}
		if msg != "" {
			fmt.Fprintln(os.Stdout, msg)
		}
		return true, 0
	}
	if req.uninstallPath {
		cleanup := attachCLIStreams()
		defer cleanup()
		msg, err := deps.uninstallPATH()
		if err != nil {
			fmt.Fprintf(os.Stderr, "%s: %v\n", cliCommandName, err)
			return true, 1
		}
		if msg != "" {
			fmt.Fprintln(os.Stdout, msg)
		}
		return true, 0
	}
	if req.installContextMenu {
		cleanup := attachCLIStreams()
		defer cleanup()
		msg, err := deps.installContextMenu()
		if err != nil {
			fmt.Fprintf(os.Stderr, "%s: %v\n", cliCommandName, err)
			return true, 1
		}
		if msg != "" {
			fmt.Fprintln(os.Stdout, msg)
		}
		return true, 0
	}
	if req.uninstallContextMenu {
		cleanup := attachCLIStreams()
		defer cleanup()
		msg, err := deps.uninstallContextMenu()
		if err != nil {
			fmt.Fprintf(os.Stderr, "%s: %v\n", cliCommandName, err)
			return true, 1
		}
		if msg != "" {
			fmt.Fprintln(os.Stdout, msg)
		}
		return true, 0
	}
	if !shouldRunCLILauncher(req, deps) {
		return false, 0
	}
	cleanup := attachCLIStreams()
	defer cleanup()
	deps.stdout = os.Stdout
	deps.stderr = os.Stderr
	sigCh := make(chan os.Signal, 2)
	signal.Notify(sigCh, os.Interrupt, syscall.SIGTERM)
	defer signal.Stop(sigCh)
	deps.signals = sigCh
	return true, runCLILauncher(req, wd, deps)
}

func shouldRunCLILauncher(req cliRequest, deps cliRuntimeDeps) bool {
	if req.launched {
		return false
	}
	if req.cliMode || req.wait || req.readStdin {
		return true
	}
	if deps.isDev != nil && deps.isDev() {
		return false
	}
	return deps.isTerminal != nil && deps.isTerminal()
}

func runCLILauncher(req cliRequest, workingDir string, deps cliRuntimeDeps) int {
	if deps.stderr == nil {
		deps.stderr = io.Discard
	}
	if deps.pollInterval <= 0 {
		deps.pollInterval = cliWaitPollInterval
	}
	if deps.unclaimedMax <= 0 {
		deps.unclaimedMax = cliWaitUnclaimedTimeout
	}

	var stdinFile string
	if req.readStdin {
		f, err := writeCLIStdinTemp(deps.stdin)
		if err != nil {
			fmt.Fprintf(deps.stderr, "%s: failed to read stdin: %v\n", cliCommandName, err)
			return 1
		}
		stdinFile = f
	}

	var waitFile string
	if req.wait {
		f, err := createCLIWaitFile()
		if err != nil {
			if stdinFile != "" {
				_ = removeCLITempFile(stdinFile, cliTempStdin)
			}
			fmt.Fprintf(deps.stderr, "%s: failed to initialize wait handle: %v\n", cliCommandName, err)
			return 1
		}
		waitFile = f
	}

	exe, err := deps.executable()
	if err != nil {
		if stdinFile != "" {
			_ = removeCLITempFile(stdinFile, cliTempStdin)
		}
		if waitFile != "" {
			_ = removeCLITempFile(waitFile, cliTempWait)
		}
		fmt.Fprintf(deps.stderr, "%s: failed to locate executable: %v\n", cliCommandName, err)
		return 1
	}

	guiArgs := buildGUILaunchArgs(req, stdinFile, waitFile)
	child, err := deps.spawn(exe, guiArgs, workingDir)
	if err != nil {
		if stdinFile != "" {
			_ = removeCLITempFile(stdinFile, cliTempStdin)
		}
		if waitFile != "" {
			_ = removeCLITempFile(waitFile, cliTempWait)
		}
		fmt.Fprintf(deps.stderr, "%s: failed to launch MTE: %v\n", cliCommandName, err)
		return 1
	}

	if waitFile == "" {
		return 0
	}

	childDone := make(chan error, 1)
	go func() {
		childDone <- child.Wait()
	}()
	return waitForCLIFile(waitFile, childDone, deps)
}

func writeCLIStdinTemp(r io.Reader) (string, error) {
	if r == nil {
		return "", errors.New("standard input unavailable")
	}
	dir, err := ensureCLITempDir()
	if err != nil {
		return "", err
	}
	f, err := os.CreateTemp(dir, cliStdinFilePrefix+"*"+cliStdinFileSuffix)
	if err != nil {
		return "", err
	}
	path := f.Name()
	_ = f.Chmod(0o600)
	if _, err := io.Copy(f, r); err != nil {
		_ = f.Close()
		_ = removeCLITempFile(path, cliTempStdin)
		return "", err
	}
	if err := f.Close(); err != nil {
		_ = removeCLITempFile(path, cliTempStdin)
		return "", err
	}
	return path, nil
}

func createCLIWaitFile() (string, error) {
	dir, err := ensureCLITempDir()
	if err != nil {
		return "", err
	}
	f, err := os.CreateTemp(dir, cliWaitFilePrefix+"*"+cliWaitFileSuffix)
	if err != nil {
		return "", err
	}
	path := f.Name()
	_ = f.Chmod(0o600)
	if _, err := f.WriteString("waiting\n"); err != nil {
		_ = f.Close()
		_ = removeCLITempFile(path, cliTempWait)
		return "", err
	}
	if err := f.Close(); err != nil {
		_ = removeCLITempFile(path, cliTempWait)
		return "", err
	}
	return path, nil
}

func waitForCLIFile(waitFile string, childDone <-chan error, deps cliRuntimeDeps) int {
	ticker := time.NewTicker(deps.pollInterval)
	defer ticker.Stop()

	var (
		childExited   bool
		childExitedAt time.Time
	)

	for {
		select {
		case <-deps.signals:
			_ = removeCLITempFile(waitFile, cliTempWait)
			return 130
		case err := <-childDone:
			childExited = true
			childExitedAt = time.Now()
			if err != nil {
				// If the GUI already completed and deleted the wait file, treat as success.
				if _, statErr := validateCLITempFilePath(waitFile, cliTempWait); errors.Is(statErr, os.ErrNotExist) {
					return 0
				}
				_ = removeCLITempFile(waitFile, cliTempWait)
				return 1
			}
		case <-ticker.C:
			data, err := readCLIWaitFile(waitFile)
			if err != nil {
				if errors.Is(err, os.ErrNotExist) {
					return 0
				}
				if errors.Is(err, errInvalidCLITempFile) {
					return 1
				}
				if childExited && time.Since(childExitedAt) >= deps.unclaimedMax {
					return 1
				}
				continue
			}
			if pid, ok := parseCLIWaitOwnerPID(string(data)); ok {
				if deps.processAlive != nil && !deps.processAlive(pid) {
					_ = removeCLITempFile(waitFile, cliTempWait)
					return 0
				}
				continue
			}
			if childExited && time.Since(childExitedAt) >= deps.unclaimedMax {
				_ = removeCLITempFile(waitFile, cliTempWait)
				return 0
			}
		}
	}
}

func parseCLIWaitOwnerPID(content string) (int, bool) {
	for line := range strings.SplitSeq(content, "\n") {
		if val, ok := strings.CutPrefix(strings.TrimSpace(line), "pid:"); ok {
			pid, err := strconv.Atoi(strings.TrimSpace(val))
			if err == nil && pid > 0 {
				return pid, true
			}
		}
	}
	return 0, false
}
