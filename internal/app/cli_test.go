package app

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"mte/internal/loc"
	"mte/internal/settings"
)

func TestParseCLIArgs(t *testing.T) {
	dir := t.TempDir()
	colonFile := filepath.Join(dir, "weird:10.txt")
	if err := os.WriteFile(colonFile, []byte("ok"), 0o644); err != nil {
		t.Fatal(err)
	}

	req, err := parseCLIArgs([]string{
		cliFlagMode, "-n", "-r", "-g",
		"sub/main.go:42:7",
		"weird:10.txt",
		"-d", "a.txt", "b.txt",
		"-w", "-",
		"--", "-literal.txt", "-",
	}, dir)
	if err != nil {
		t.Fatalf("parseCLIArgs failed: %v", err)
	}
	if !req.cliMode || !req.gotoMode || !req.wait || !req.readStdin {
		t.Fatalf("unexpected flags: %+v", req)
	}
	if req.windowMode != cliWindowReuse {
		t.Fatalf("expected last window mode (-r) to win, got %v", req.windowMode)
	}
	if len(req.diffs) != 1 || req.diffs[0].left != filepath.Join(dir, "a.txt") || req.diffs[0].right != filepath.Join(dir, "b.txt") {
		t.Fatalf("unexpected diffs: %+v", req.diffs)
	}
	if len(req.targets) != 4 {
		t.Fatalf("expected 4 targets, got %d: %+v", len(req.targets), req.targets)
	}
	if req.targets[0] != (cliFileTarget{path: filepath.Join(dir, "sub", "main.go"), line: 42, col: 7}) {
		t.Fatalf("unexpected goto target[0]: %+v", req.targets[0])
	}
	if req.targets[1] != (cliFileTarget{path: colonFile, line: 0, col: 0}) {
		t.Fatalf("existing literal colon file should not be stripped: %+v", req.targets[1])
	}
	if req.targets[2].path != filepath.Join(dir, "-literal.txt") || req.targets[3].path != filepath.Join(dir, "-") {
		t.Fatalf("unexpected literal targets after --: %+v", req.targets[2:])
	}

	// Combined short flags and --goto= syntax.
	combined, err := parseCLIArgs([]string{cliFlagMode, "-nw", "--goto=foo.go:9", "-wd", "x.go", "y.go"}, dir)
	if err != nil {
		t.Fatalf("combined flags failed: %v", err)
	}
	if combined.windowMode != cliWindowNew || !combined.wait || !combined.gotoMode {
		t.Fatalf("unexpected combined flags: %+v", combined)
	}
	if len(combined.targets) != 1 || combined.targets[0].line != 9 || combined.targets[0].col != 0 {
		t.Fatalf("unexpected --goto= target: %+v", combined.targets)
	}
	if len(combined.diffs) != 1 || combined.diffs[0].left != filepath.Join(dir, "x.go") {
		t.Fatalf("unexpected -wd diff: %+v", combined.diffs)
	}

	// Windows drive letter preservation in --goto.
	winTarget := parseGotoSpec(`C:\proj\main.go:15:3`, "", func(string) (os.FileInfo, error) { return nil, os.ErrNotExist })
	if winTarget.line != 15 || winTarget.col != 3 || !strings.HasPrefix(winTarget.path, "C:") {
		t.Fatalf("unexpected Windows goto target: %+v", winTarget)
	}
	winNoLine := parseGotoSpec(`C:\proj\main.go`, "", func(string) (os.FileInfo, error) { return nil, os.ErrNotExist })
	if winNoLine.line != 0 || winNoLine.col != 0 {
		t.Fatalf("Windows drive colon should not be treated as line number: %+v", winNoLine)
	}

	// Unknown flags: error in CLI mode, ignored in OS/GUI launch mode.
	if _, err := parseCLIArgs([]string{cliFlagMode, "--no-such-flag"}, dir); err == nil {
		t.Fatal("expected error for unknown flag in CLI mode")
	}
	if _, err := parseCLIArgs([]string{"-psn_0_12345", "--unknown-os-flag", "file.go"}, dir); err != nil {
		t.Fatalf("non-CLI mode should ignore OS flags: %v", err)
	}
	// Missing diff operands.
	if _, err := parseCLIArgs([]string{cliFlagMode, "-d", "only-one.txt"}, dir); err == nil {
		t.Fatal("expected error when -d has fewer than 2 paths")
	}
	// Round-trip buildGUILaunchArgs -> parseCLIArgs.
	guiArgs := buildGUILaunchArgs(req, filepath.Join(dir, "stdin.tmp"), filepath.Join(dir, "wait.tmp"))
	rt, err := parseCLIArgs(guiArgs, "")
	if err != nil {
		t.Fatalf("round-trip parse failed: %v", err)
	}
	if !rt.launched || rt.windowMode != cliWindowReuse || rt.waitFile != filepath.Join(dir, "wait.tmp") {
		t.Fatalf("unexpected round-trip state: %+v", rt)
	}
	if len(rt.stdinFiles) != 1 || rt.stdinFiles[0] != filepath.Join(dir, "stdin.tmp") {
		t.Fatalf("unexpected round-trip stdinFiles: %+v", rt.stdinFiles)
	}
	if len(rt.diffs) != 1 || len(rt.targets) != 4 || rt.targets[0].line != 42 || rt.targets[0].col != 7 {
		t.Fatalf("unexpected round-trip targets/diffs: %+v", rt)
	}
}

type fakeCLIChild struct {
	wait func() error
}

func (f fakeCLIChild) Wait() error {
	if f.wait != nil {
		return f.wait()
	}
	return nil
}

func TestRunCLILauncherDetachStdinAndWait(t *testing.T) {
	dir := t.TempDir()

	// 1. Normal detached launch with stdin returns immediately and passes temp file.
	var spawnedExe string
	var spawnedArgs []string
	var spawnedDir string
	req, err := parseCLIArgs([]string{cliFlagMode, "-"}, dir)
	if err != nil {
		t.Fatal(err)
	}
	var stderr bytes.Buffer
	code := runCLILauncher(req, dir, cliRuntimeDeps{
		stdin:      strings.NewReader("hello from pipe\n"),
		stderr:     &stderr,
		executable: func() (string, error) { return "/fake/mte", nil },
		spawn: func(exe string, args []string, workingDir string) (cliChildHandle, error) {
			spawnedExe, spawnedArgs, spawnedDir = exe, args, workingDir
			return fakeCLIChild{}, nil
		},
	})
	if code != 0 {
		t.Fatalf("expected exit 0, got %d (stderr=%q)", code, stderr.String())
	}
	if spawnedExe != "/fake/mte" || spawnedDir != dir {
		t.Fatalf("unexpected spawn target: exe=%q dir=%q", spawnedExe, spawnedDir)
	}
	parsed, err := parseCLIArgs(spawnedArgs, "")
	if err != nil || !parsed.launched || len(parsed.stdinFiles) != 1 {
		t.Fatalf("unexpected spawned args %v: parsed=%+v err=%v", spawnedArgs, parsed, err)
	}
	stdinData, err := os.ReadFile(parsed.stdinFiles[0])
	if err != nil {
		t.Fatalf("failed reading temp stdin file: %v", err)
	}
	_ = os.Remove(parsed.stdinFiles[0])
	if string(stdinData) != "hello from pipe\n" {
		t.Fatalf("unexpected stdin temp content: %q", string(stdinData))
	}

	// 2. --wait blocks until the GUI removes the wait sentinel file.
	waitReq, err := parseCLIArgs([]string{cliFlagMode, "-w", "file.go"}, dir)
	if err != nil {
		t.Fatal(err)
	}
	code = runCLILauncher(waitReq, dir, cliRuntimeDeps{
		stderr:       &stderr,
		executable:   func() (string, error) { return "/fake/mte", nil },
		pollInterval: 10 * time.Millisecond,
		unclaimedMax: time.Second,
		processAlive: func(int) bool { return true },
		spawn: func(_ string, args []string, _ string) (cliChildHandle, error) {
			p, _ := parseCLIArgs(args, "")
			if p.waitFile == "" {
				t.Errorf("expected waitFile in spawned args: %v", args)
			}
			go func() {
				_ = os.WriteFile(p.waitFile, []byte("pid:4242\n"), 0o600)
				time.Sleep(35 * time.Millisecond)
				_ = os.Remove(p.waitFile)
			}()
			return fakeCLIChild{}, nil
		},
	})
	if code != 0 {
		t.Fatalf("expected wait exit 0, got %d", code)
	}

	// 3. --wait exits cleanly if the owning GUI PID dies unexpectedly.
	code = runCLILauncher(waitReq, dir, cliRuntimeDeps{
		stderr:       &stderr,
		executable:   func() (string, error) { return "/fake/mte", nil },
		pollInterval: 10 * time.Millisecond,
		unclaimedMax: time.Second,
		processAlive: func(pid int) bool { return pid != 99999 },
		spawn: func(_ string, args []string, _ string) (cliChildHandle, error) {
			p, _ := parseCLIArgs(args, "")
			_ = os.WriteFile(p.waitFile, []byte("pid:99999\n"), 0o600)
			return fakeCLIChild{}, nil
		},
	})
	if code != 0 {
		t.Fatalf("expected dead-owner wait exit 0, got %d", code)
	}

	// 4. --wait returns 130 on interrupt signal and cleans up wait file.
	sigCh := make(chan os.Signal, 1)
	var capturedWaitFile string
	code = runCLILauncher(waitReq, dir, cliRuntimeDeps{
		stderr:       &stderr,
		executable:   func() (string, error) { return "/fake/mte", nil },
		pollInterval: 10 * time.Millisecond,
		unclaimedMax: time.Second,
		signals:      sigCh,
		processAlive: func(int) bool { return true },
		spawn: func(_ string, args []string, _ string) (cliChildHandle, error) {
			p, _ := parseCLIArgs(args, "")
			capturedWaitFile = p.waitFile
			go func() {
				time.Sleep(25 * time.Millisecond)
				sigCh <- os.Interrupt
			}()
			return fakeCLIChild{wait: func() error { time.Sleep(time.Second); return nil }}, nil
		},
	})
	if code != 130 {
		t.Fatalf("expected exit 130 on interrupt, got %d", code)
	}
	if _, err := os.Stat(capturedWaitFile); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("expected wait file %q to be removed on interrupt, stat err=%v", capturedWaitFile, err)
	}

	// 5. shouldRunCLILauncher logic.
	if shouldRunCLILauncher(cliRequest{launched: true, cliMode: true}, cliRuntimeDeps{}) {
		t.Fatal("already-launched GUI must not re-enter CLI launcher")
	}
	if shouldRunCLILauncher(cliRequest{}, cliRuntimeDeps{isDev: func() bool { return true }, isTerminal: func() bool { return true }}) {
		t.Fatal("mygo dev launch without --mte-cli must not detach")
	}
	if !shouldRunCLILauncher(cliRequest{}, cliRuntimeDeps{isDev: func() bool { return false }, isTerminal: func() bool { return true }}) {
		t.Fatal("production interactive terminal launch should detach")
	}
}

func TestCLISecondInstanceGotoDiffStdinReuseNewAndWait(t *testing.T) {
	store := settings.Store{Dir: t.TempDir()}
	projA, projB := t.TempDir(), t.TempDir()
	write(t, projA, "main.go", "line1\nline2\nline3 hello\n")
	write(t, projA, "left.txt", "alpha\n")
	write(t, projA, "right.txt", "beta\n")
	write(t, projB, "other.txt", "from B\n")

	th := newTestWindowHarness(t, store, "darwin")
	focusAppCalls := 0
	th.mgr.focusApp = func() { focusAppCalls++ }

	winA := th.mgr.open(projA, nil, true)

	// 1. --goto opens file and moves caret to 1-based line:col.
	th.mgr.handleSecondInstance([]string{"-g", "main.go:3:6"}, projA)
	until(t, th.testers[winA], func() bool {
		return winA.current() != nil && filepath.Base(winA.current().path) == "main.go"
	})
	if focusAppCalls == 0 {
		t.Fatal("expected handleSecondInstance to call focusApp")
	}
	pos := winA.current().edit.CursorPos()
	if pos.Line != 2 || pos.Col != 5 {
		t.Fatalf("expected cursor at (line=2, col=5), got %+v", pos)
	}

	// 2. --diff opens file comparison tab.
	th.mgr.handleSecondInstance([]string{"-d", "left.txt", "right.txt"}, projA)
	until(t, th.testers[winA], func() bool {
		return winA.current() != nil && winA.current().isFileCompare()
	})
	if !winA.current().isFileCompare() {
		t.Fatal("expected active tab to be a file compare diff")
	}

	// 3. Stdin temp file opens untitled document with text and deletes temp file.
	stdinTmp := filepath.Join(t.TempDir(), "stdin.txt")
	if err := os.WriteFile(stdinTmp, []byte("piped content\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	th.mgr.handleSecondInstance([]string{cliFlagStdinFile + "=" + stdinTmp}, projA)
	until(t, th.testers[winA], func() bool {
		return winA.current() != nil && winA.current().isUntitled()
	})
	if got := winA.current().edit.Buffer.String(); got != "piped content\n" {
		t.Fatalf("unexpected stdin untitled content: %q", got)
	}
	if _, err := os.Stat(stdinTmp); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("expected temp stdin file to be removed, stat err=%v", err)
	}

	// 4. --wait tracks multiple files and deletes wait file only once all close.
	waitFile, err := createCLIWaitFile()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Remove(waitFile) })
	th.mgr.handleSecondInstance([]string{cliFlagWaitFile + "=" + waitFile, "left.txt", "right.txt"}, projA)
	until(t, th.testers[winA], func() bool {
		hasLeft, hasRight := false, false
		for _, d := range winA.tabs.Peek() {
			if d.diff == nil && filepath.Base(d.path) == "left.txt" {
				hasLeft = true
			}
			if d.diff == nil && filepath.Base(d.path) == "right.txt" {
				hasRight = true
			}
		}
		return hasLeft && hasRight
	})
	data, err := os.ReadFile(waitFile)
	if err != nil {
		t.Fatalf("wait file should still exist while files are open: %v", err)
	}
	if _, ok := parseCLIWaitOwnerPID(string(data)); !ok {
		t.Fatalf("expected wait file to be claimed with pid, got %q", string(data))
	}
	// Close left.txt: wait file must still exist because right.txt is open.
	var leftDoc, rightDoc *document
	for _, d := range winA.tabs.Peek() {
		if d.diff == nil && filepath.Base(d.path) == "left.txt" {
			leftDoc = d
		}
		if d.diff == nil && filepath.Base(d.path) == "right.txt" {
			rightDoc = d
		}
	}
	th.contexts[winA].Post(func() { winA.closeTab(leftDoc) })
	th.testers[winA].Frame()
	if _, err := os.Stat(waitFile); err != nil {
		t.Fatalf("wait file should remain until last tracked tab closes: %v", err)
	}
	// Close right.txt: wait file should now be removed.
	th.contexts[winA].Post(func() { winA.closeTab(rightDoc) })
	th.testers[winA].Frame()
	if _, err := os.Stat(waitFile); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("expected wait file to be deleted after all tracked tabs closed, err=%v", err)
	}

	// 5. --wait on missing file releases immediately instead of hanging.
	missingWait, err := createCLIWaitFile()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Remove(missingWait) })
	th.mgr.handleSecondInstance([]string{cliFlagWaitFile + "=" + missingWait, filepath.Join(projA, "does-not-exist.txt")}, projA)
	th.testers[winA].Frame()
	if _, err := os.Stat(missingWait); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("expected wait file for missing path to be released immediately, err=%v", err)
	}

	// 6. --reuse-window switches active window to projB in place without opening a 2nd window.
	th.mgr.handleSecondInstance([]string{"-r", projB}, "")
	until(t, th.testers[winA], func() bool { return winA.root.Peek() == projB })
	if len(th.mgr.windows) != 1 {
		t.Fatalf("expected -r to reuse winA without opening a second window, got %d windows", len(th.mgr.windows))
	}

	// 7. --new-window with a file inside projB opens a new window instead of reusing winA.
	th.mgr.handleSecondInstance([]string{"-n", filepath.Join(projB, "other.txt")}, "")
	if len(th.mgr.windows) != 2 {
		t.Fatalf("expected -n with file to open a 2nd window, got %d windows", len(th.mgr.windows))
	}
	win2 := th.mgr.windows[1]
	until(t, th.testers[win2], func() bool {
		return win2.current() != nil && filepath.Base(win2.current().path) == "other.txt"
	})

	// 8. --wait on folder tracks window close.
	folderWait, err := createCLIWaitFile()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Remove(folderWait) })
	th.mgr.handleSecondInstance([]string{cliFlagWaitFile + "=" + folderWait, projA}, "")
	if len(th.mgr.windows) != 3 {
		t.Fatalf("expected 3rd window for projA, got %d", len(th.mgr.windows))
	}
	win3 := th.mgr.windows[2]
	if _, err := os.Stat(folderWait); err != nil {
		t.Fatalf("wait file should exist while projA window is open: %v", err)
	}
	th.closeApp(win3)
	if _, err := os.Stat(folderWait); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("expected wait file to be removed when projA window closed, err=%v", err)
	}
}

func TestCLIColdStartOpenLaunch(t *testing.T) {
	store := settings.Store{Dir: t.TempDir()}
	proj := t.TempDir()
	write(t, proj, "notes.txt", "first\nsecond line\nthird\n")
	write(t, proj, "a.txt", "one\n")
	write(t, proj, "b.txt", "two\n")
	stdinTmp := filepath.Join(t.TempDir(), "cold-stdin.txt")
	if err := os.WriteFile(stdinTmp, []byte("cold piped\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	waitFile, err := createCLIWaitFile()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Remove(waitFile) })

	req, err := parseCLIArgs([]string{
		cliFlagLaunched,
		cliFlagWaitFile + "=" + waitFile,
		cliFlagStdinFile + "=" + stdinTmp,
		"-g", filepath.Join(proj, "notes.txt:2:4"),
		"-d", filepath.Join(proj, "a.txt"), filepath.Join(proj, "b.txt"),
	}, "")
	if err != nil {
		t.Fatal(err)
	}

	th := newTestWindowHarness(t, store, "darwin")
	launches := th.mgr.history.startWindowsFromRequest(req)
	if len(launches) != 1 {
		t.Fatalf("expected 1 cold-start launch, got %d: %+v", len(launches), launches)
	}
	waitSess := th.mgr.wait.start(req.waitFile)
	w := th.mgr.openLaunch(launches[0], waitSess)
	waitSess.donePending()

	until(t, th.testers[w], func() bool {
		return len(w.tabs.Peek()) == 3
	})
	var foundNotes, foundDiff, foundStdin bool
	for _, d := range w.tabs.Peek() {
		switch {
		case d.isFileCompare():
			foundDiff = true
		case d.isUntitled():
			foundStdin = d.edit.Buffer.String() == "cold piped\n"
		case filepath.Base(d.path) == "notes.txt":
			pos := d.edit.CursorPos()
			foundNotes = pos.Line == 1 && pos.Col == 3
		}
	}
	if !foundNotes || !foundDiff || !foundStdin {
		t.Fatalf("missing cold-start tabs: notes=%v diff=%v stdin=%v", foundNotes, foundDiff, foundStdin)
	}
	if _, err := os.Stat(waitFile); err != nil {
		t.Fatalf("wait file should exist until cold-start window closes: %v", err)
	}
	th.closeApp(w)
	if _, err := os.Stat(waitFile); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("expected cold-start wait file to be deleted when window closed, err=%v", err)
	}
}

func TestCLIInstallHelpers(t *testing.T) {
	// Windows PATH list manipulation (platform-independent).
	updated, changed := addWindowsPathEntry(`C:\Windows\System32;C:\Tools`, `C:\Users\me\AppData\Local\Programs\MTE\bin`)
	if !changed || updated != `C:\Windows\System32;C:\Tools;C:\Users\me\AppData\Local\Programs\MTE\bin` {
		t.Fatalf("unexpected addWindowsPathEntry: changed=%v updated=%q", changed, updated)
	}
	// Case-insensitive and trailing slash deduplication.
	updated2, changed2 := addWindowsPathEntry(updated, `c:/users/me/appdata/local/programs/mte/bin\`)
	if changed2 || updated2 != updated {
		t.Fatalf("expected duplicate Windows PATH entry to be skipped: changed=%v updated=%q", changed2, updated2)
	}
	removed, rChanged := removeWindowsPathEntry(updated, `C:\Users\me\AppData\Local\Programs\MTE\bin\`)
	if !rChanged || removed != `C:\Windows\System32;C:\Tools` {
		t.Fatalf("unexpected removeWindowsPathEntry: changed=%v removed=%q", rChanged, removed)
	}
	if _, rChanged2 := removeWindowsPathEntry(removed, `C:\Users\me\AppData\Local\Programs\MTE\bin`); rChanged2 {
		t.Fatal("expected second removal to report unchanged")
	}

	// Shell and AppleScript quoting.
	if got := shellQuoteSingle(`/Applications/My 'MTE'.app/bin/mte`); got != `'/Applications/My '\''MTE'\''.app/bin/mte'` {
		t.Fatalf("unexpected shellQuoteSingle: %q", got)
	}
	if got := appleScriptString(`mkdir -p "/usr/local/bin"`); got != `"mkdir -p \"/usr/local/bin\""` {
		t.Fatalf("unexpected appleScriptString: %q", got)
	}

	// Symlink install/uninstall tests (skip on Windows where symlinks require elevation).
	if runtime.GOOS != "windows" {
		tmp := t.TempDir()
		src := filepath.Join(tmp, "MTE.app", "Contents", "Resources", "bin", "mte")
		if err := os.MkdirAll(filepath.Dir(src), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(src, []byte("#!/bin/sh\n"), 0o755); err != nil {
			t.Fatal(err)
		}
		target := filepath.Join(tmp, "bin", "mte")

		if err := installSymlinkAt(src, target); err != nil {
			t.Fatalf("installSymlinkAt failed: %v", err)
		}
		linkDest, err := os.Readlink(target)
		if err != nil || linkDest != src {
			t.Fatalf("unexpected symlink dest %q, err=%v", linkDest, err)
		}
		// Re-installing over an existing MTE symlink succeeds.
		if err := installSymlinkAt(src, target); err != nil {
			t.Fatalf("re-install over MTE symlink failed: %v", err)
		}
		// Uninstall removes MTE symlink.
		if err := uninstallSymlinkAt(src, target); err != nil {
			t.Fatalf("uninstallSymlinkAt failed: %v", err)
		}
		if err := uninstallSymlinkAt(src, target); !errors.Is(err, errCLINotInstalled) {
			t.Fatalf("expected errCLINotInstalled on second uninstall, got %v", err)
		}

		// Must refuse to overwrite or remove an unrelated binary.
		if err := os.WriteFile(target, []byte("other tool"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := installSymlinkAt(src, target); !errors.Is(err, errCLITargetConflict) {
			t.Fatalf("expected errCLITargetConflict for non-MTE file, got %v", err)
		}
		if err := uninstallSymlinkAt(src, target); !errors.Is(err, errCLITargetConflict) {
			t.Fatalf("expected errCLITargetConflict on uninstall of non-MTE file, got %v", err)
		}
	}
}

func TestCLICommandPaletteIncludesInstallAndUninstall(t *testing.T) {
	a, _ := testApp(t, t.TempDir())
	cmds := a.availableCommands()
	var foundInstall, foundUninstall bool
	for _, c := range cmds {
		if c.group == loc.CmdShellCommand() && c.title == loc.CmdInstallCLI() {
			foundInstall = true
		}
		if c.group == loc.CmdShellCommand() && c.title == loc.CmdUninstallCLI() {
			foundUninstall = true
		}
	}
	if !foundInstall || !foundUninstall {
		t.Fatalf("expected Shell Command install/uninstall entries in command palette: install=%v uninstall=%v", foundInstall, foundUninstall)
	}
}

func TestDecodeFileURIAndContextMenuHelpers(t *testing.T) {
	// file:// URI decoding (Linux .desktop %U & Nautilus).
	if got, ok := decodeFileURI("file:///home/user/my%20project/%E4%B8%AD%E6%96%87.go"); !ok || got != "/home/user/my project/中文.go" {
		t.Fatalf("unexpected decoded Unix file URI: ok=%v got=%q", ok, got)
	}
	if got, ok := decodeFileURI("file://localhost/tmp/a%20b.txt"); !ok || got != "/tmp/a b.txt" {
		t.Fatalf("unexpected decoded localhost file URI: ok=%v got=%q", ok, got)
	}
	if got, ok := decodeFileURI("file:///C:/Users/me/app%20dir/main.go"); !ok || got != "C:/Users/me/app dir/main.go" {
		t.Fatalf("unexpected decoded Windows file URI: ok=%v got=%q", ok, got)
	}
	if _, ok := decodeFileURI("https://example.com/a.txt"); ok {
		t.Fatal("non-file URI should not decode as local path")
	}
	// Context menu internal CLI flags.
	reqInstall, err := parseCLIArgs([]string{cliFlagInstallContextMenu}, "")
	if err != nil || !reqInstall.installContextMenu {
		t.Fatalf("expected installContextMenu=true, got %+v err=%v", reqInstall, err)
	}
	reqUninstall, err := parseCLIArgs([]string{cliFlagUninstallContextMenu}, "")
	if err != nil || !reqUninstall.uninstallContextMenu {
		t.Fatalf("expected uninstallContextMenu=true, got %+v err=%v", reqUninstall, err)
	}

	// Windows context menu registry entries (file, directory, background).
	entries := windowsContextMenuEntries(`C:\Apps\MTE\MTE.exe`, "通过 MTE 打开")
	if len(entries) != 3 {
		t.Fatalf("expected 3 Windows context menu entries, got %d", len(entries))
	}
	if entries[0].keyPath != `Software\Classes\*\shell\MTE` || entries[0].command != `"C:\Apps\MTE\MTE.exe" "%1"` {
		t.Fatalf("unexpected file entry: %+v", entries[0])
	}
	if entries[1].keyPath != `Software\Classes\Directory\shell\MTE` || entries[1].command != `"C:\Apps\MTE\MTE.exe" "%V"` {
		t.Fatalf("unexpected directory entry: %+v", entries[1])
	}
	if entries[2].keyPath != `Software\Classes\Directory\Background\shell\MTE` || entries[2].command != `"C:\Apps\MTE\MTE.exe" "%V"` {
		t.Fatalf("unexpected background entry: %+v", entries[2])
	}
	if entries[0].icon != `C:\Apps\MTE\MTE.exe,0` || entries[0].label != "通过 MTE 打开" {
		t.Fatalf("unexpected icon/label: %+v", entries[0])
	}

	// Linux KDE ServiceMenu + Nautilus script install and safe uninstall.
	dataHome := t.TempDir()
	written, err := installLinuxContextMenuIn(dataHome, "/opt/mte/bin/mte", true)
	if err != nil || len(written) != 2 {
		t.Fatalf("installLinuxContextMenuIn failed: written=%v err=%v", written, err)
	}
	kdeBytes, err := os.ReadFile(filepath.Join(dataHome, "kio", "servicemenus", linuxKDEServiceMenuFilename))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(kdeBytes), "MimeType=all/allfiles;inode/directory;") ||
		!strings.Contains(string(kdeBytes), `Exec="/opt/mte/bin/mte" %F`) ||
		!strings.Contains(string(kdeBytes), "Name[zh_CN]=通过 MTE 打开") {
		t.Fatalf("unexpected KDE service menu content:\n%s", string(kdeBytes))
	}
	nautilusPath := filepath.Join(dataHome, "nautilus", "scripts", linuxNautilusScriptFilename)
	nautilusBytes, err := os.ReadFile(nautilusPath)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(nautilusBytes), "NAUTILUS_SCRIPT_CURRENT_URI") ||
		!strings.Contains(string(nautilusBytes), `exec '/opt/mte/bin/mte'`) {
		t.Fatalf("unexpected Nautilus script content:\n%s", string(nautilusBytes))
	}

	// Uninstall removes managed files.
	removed, err := uninstallLinuxContextMenuIn(dataHome)
	if err != nil || len(removed) != 2 {
		t.Fatalf("uninstallLinuxContextMenuIn failed: removed=%v err=%v", removed, err)
	}

	// Uninstall must never delete an unmanaged user script without our marker.
	if err := os.WriteFile(nautilusPath, []byte("#!/bin/sh\necho custom\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	removed2, err := uninstallLinuxContextMenuIn(dataHome)
	if err != nil || len(removed2) != 0 {
		t.Fatalf("expected unmanaged script to be preserved, removed=%v err=%v", removed2, err)
	}
	if _, err := os.Stat(nautilusPath); err != nil {
		t.Fatalf("unmanaged script should still exist: %v", err)
	}
}
