package app

import (
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/egoist/mygo"
)

const (
	cliCommandName             = "mte"
	cliFlagMode                = "--mte-cli"
	cliFlagLaunched            = "--mte-launched"
	cliFlagStdinFile           = "--mte-stdin-file"
	cliFlagWaitFile            = "--mte-wait-file"
	cliFlagInstallPath         = "--mte-install-path"
	cliFlagUninstallPath       = "--mte-uninstall-path"
	cliFlagInstallContextMenu  = "--mte-install-context-menu"
	cliFlagUninstallContextMenu = "--mte-uninstall-context-menu"
)

type cliWindowMode int

const (
	cliWindowDefault cliWindowMode = iota
	cliWindowNew
	cliWindowReuse
)

type cliFileTarget struct {
	path string
	line int // 1-based; 0 means unspecified
	col  int // 1-based character column; 0 means unspecified
}

type cliDiffTarget struct {
	left  string
	right string
}

type cliRequest struct {
	cliMode              bool
	launched             bool
	showHelp             bool
	showVersion          bool
	installPath          bool
	uninstallPath        bool
	installContextMenu   bool
	uninstallContextMenu bool
	windowMode           cliWindowMode
	gotoMode      bool
	wait          bool
	readStdin     bool
	stdinFiles    []string
	waitFile      string
	targets       []cliFileTarget
	diffs         []cliDiffTarget
}

func (r cliRequest) hasContent() bool {
	return len(r.targets) > 0 || len(r.diffs) > 0 || len(r.stdinFiles) > 0
}

func parseCLIArgs(args []string, workingDir string) (cliRequest, error) {
	return parseCLIArgsWithStat(args, workingDir, os.Stat)
}

func parseCLIArgsWithStat(args []string, workingDir string, statFn func(string) (os.FileInfo, error)) (cliRequest, error) {
	var req cliRequest
	if statFn == nil {
		statFn = os.Stat
	}

	type rawPositional struct {
		raw     string
		literal bool
	}
	var positionals []rawPositional

	literal := false
	for i := 0; i < len(args); i++ {
		arg := args[i]
		if arg == "" {
			continue
		}
		if literal {
			positionals = append(positionals, rawPositional{raw: arg, literal: true})
			continue
		}
		if arg == "--" {
			literal = true
			continue
		}
		if arg == "-" {
			req.readStdin = true
			continue
		}
		// Ignore macOS LaunchServices process serial number flag.
		if strings.HasPrefix(arg, "-psn_") {
			continue
		}

		// Handle internal flags.
		switch {
		case arg == cliFlagMode:
			req.cliMode = true
			continue
		case arg == cliFlagLaunched:
			req.launched = true
			continue
		case arg == cliFlagInstallPath:
			req.installPath = true
			continue
		case arg == cliFlagUninstallPath:
			req.uninstallPath = true
			continue
		case arg == cliFlagInstallContextMenu:
			req.installContextMenu = true
			continue
		case arg == cliFlagUninstallContextMenu:
			req.uninstallContextMenu = true
			continue
		case arg == cliFlagStdinFile:
			if i+1 >= len(args) {
				return cliRequest{}, fmt.Errorf("missing value for %s", cliFlagStdinFile)
			}
			i++
			valid, err := validateCLITempFilePath(args[i], cliTempStdin)
			if err != nil {
				return cliRequest{}, fmt.Errorf("invalid %s: %w", cliFlagStdinFile, err)
			}
			req.stdinFiles = append(req.stdinFiles, valid)
			continue
		case strings.HasPrefix(arg, cliFlagStdinFile+"="):
			val := strings.TrimPrefix(arg, cliFlagStdinFile+"=")
			if val == "" {
				return cliRequest{}, fmt.Errorf("missing value for %s", cliFlagStdinFile)
			}
			valid, err := validateCLITempFilePath(val, cliTempStdin)
			if err != nil {
				return cliRequest{}, fmt.Errorf("invalid %s: %w", cliFlagStdinFile, err)
			}
			req.stdinFiles = append(req.stdinFiles, valid)
			continue
		case arg == cliFlagWaitFile:
			if i+1 >= len(args) {
				return cliRequest{}, fmt.Errorf("missing value for %s", cliFlagWaitFile)
			}
			i++
			valid, err := validateCLITempFilePath(args[i], cliTempWait)
			if err != nil {
				return cliRequest{}, fmt.Errorf("invalid %s: %w", cliFlagWaitFile, err)
			}
			req.waitFile = valid
			continue
		case strings.HasPrefix(arg, cliFlagWaitFile+"="):
			val := strings.TrimPrefix(arg, cliFlagWaitFile+"=")
			if val == "" {
				return cliRequest{}, fmt.Errorf("missing value for %s", cliFlagWaitFile)
			}
			valid, err := validateCLITempFilePath(val, cliTempWait)
			if err != nil {
				return cliRequest{}, fmt.Errorf("invalid %s: %w", cliFlagWaitFile, err)
			}
			req.waitFile = valid
			continue
		}

		// Handle public long flags.
		switch {
		case arg == "-h" || arg == "--help":
			req.showHelp = true
			continue
		case arg == "-v" || arg == "--version":
			req.showVersion = true
			continue
		case arg == "-n" || arg == "--new-window":
			req.windowMode = cliWindowNew
			continue
		case arg == "-r" || arg == "--reuse-window":
			req.windowMode = cliWindowReuse
			continue
		case arg == "-w" || arg == "--wait":
			req.wait = true
			continue
		case arg == "-g" || arg == "--goto":
			req.gotoMode = true
			continue
		case strings.HasPrefix(arg, "--goto="):
			req.gotoMode = true
			val := strings.TrimPrefix(arg, "--goto=")
			if val == "" {
				return req, fmt.Errorf("missing file path for --goto")
			}
			positionals = append(positionals, rawPositional{raw: val})
			continue
		case arg == "-d" || arg == "--diff":
			if i+2 >= len(args) {
				return req, fmt.Errorf("%s requires two file paths: %s <file1> <file2>", arg, arg)
			}
			left := resolveCLIPath(args[i+1], workingDir)
			right := resolveCLIPath(args[i+2], workingDir)
			req.diffs = append(req.diffs, cliDiffTarget{left: left, right: right})
			i += 2
			continue
		}

		// Combined short flags like -nw, -rg, -wd.
		if strings.HasPrefix(arg, "-") && !strings.HasPrefix(arg, "--") && len(arg) > 2 {
			if ok, consumed, err := parseCombinedShortFlags(arg[1:], args[i+1:], workingDir, &req); ok {
				if err != nil {
					return req, err
				}
				i += consumed
				continue
			}
		}

		if strings.HasPrefix(arg, "-") {
			if req.cliMode {
				return req, fmt.Errorf("unknown option: %s", arg)
			}
			// Ignore unrecognized OS/launcher flags outside explicit CLI mode.
			continue
		}

		positionals = append(positionals, rawPositional{raw: arg})
	}

	for _, pos := range positionals {
		if req.gotoMode && !pos.literal {
			req.targets = append(req.targets, parseGotoSpec(pos.raw, workingDir, statFn))
		} else {
			req.targets = append(req.targets, cliFileTarget{path: resolveCLIPath(pos.raw, workingDir)})
		}
	}

	return req, nil
}

func parseCombinedShortFlags(cluster string, rest []string, workingDir string, req *cliRequest) (matched bool, consumed int, err error) {
	// Only accept if every rune in the cluster is a known short flag.
	for _, r := range cluster {
		switch r {
		case 'h', 'v', 'n', 'r', 'w', 'g', 'd':
		default:
			return false, 0, nil
		}
	}
	for idx, r := range cluster {
		switch r {
		case 'h':
			req.showHelp = true
		case 'v':
			req.showVersion = true
		case 'n':
			req.windowMode = cliWindowNew
		case 'r':
			req.windowMode = cliWindowReuse
		case 'w':
			req.wait = true
		case 'g':
			req.gotoMode = true
		case 'd':
			if idx != len(cluster)-1 {
				return true, 0, fmt.Errorf("-d must be the last flag in -%s", cluster)
			}
			if len(rest) < 2 {
				return true, 0, fmt.Errorf("-d requires two file paths: -d <file1> <file2>")
			}
			req.diffs = append(req.diffs, cliDiffTarget{
				left:  resolveCLIPath(rest[0], workingDir),
				right: resolveCLIPath(rest[1], workingDir),
			})
			consumed += 2
		}
	}
	return true, consumed, nil
}

func resolveCLIPath(raw, workingDir string) string {
	p := raw
	if decoded, ok := decodeFileURI(p); ok {
		p = decoded
	}
	if !filepath.IsAbs(p) && !looksLikeWindowsAbsPath(p) {
		if workingDir != "" {
			p = filepath.Join(workingDir, p)
		} else if abs, err := filepath.Abs(p); err == nil {
			p = abs
		}
	}
	return filepath.Clean(p)
}

// decodeFileURI converts local file:// URIs (e.g. from Linux .desktop %U or
// Nautilus NAUTILUS_SCRIPT_CURRENT_URI) into local filesystem paths.
func decodeFileURI(raw string) (string, bool) {
	if !strings.HasPrefix(strings.ToLower(raw), "file://") {
		return raw, false
	}
	u, err := url.Parse(raw)
	if err != nil || !strings.EqualFold(u.Scheme, "file") {
		return raw, false
	}
	if u.Host != "" && !strings.EqualFold(u.Host, "localhost") {
		return raw, false
	}
	p, err := url.PathUnescape(u.Path)
	if err != nil || p == "" {
		return raw, false
	}
	// Handle file:///C:/Users/... on Windows.
	if len(p) >= 3 && p[0] == '/' && isASCIIAlpha(p[1]) && p[2] == ':' {
		p = p[1:]
	}
	return p, true
}

func looksLikeWindowsAbsPath(p string) bool {
	return len(p) >= 3 && isASCIIAlpha(p[0]) && p[1] == ':' && (p[2] == '\\' || p[2] == '/')
}

func isASCIIAlpha(b byte) bool {
	return (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z')
}

// parseGotoSpec parses "file[:line[:col]]" while preserving existing literal
// filenames containing colons and Windows drive prefixes like "C:\path\a.go:10:2".
func parseGotoSpec(raw, workingDir string, statFn func(string) (os.FileInfo, error)) cliFileTarget {
	full := resolveCLIPath(raw, workingDir)
	if statFn != nil {
		if _, err := statFn(full); err == nil {
			return cliFileTarget{path: full}
		}
	}
	base, line, col := splitGotoSuffix(raw)
	if line > 0 {
		return cliFileTarget{
			path: resolveCLIPath(base, workingDir),
			line: line,
			col:  col,
		}
	}
	return cliFileTarget{path: full}
}

func splitGotoSuffix(raw string) (path string, line, col int) {
	prefix, last, ok := splitTrailingColonNumber(raw)
	if !ok {
		return raw, 0, 0
	}
	// Check if there is a second numeric suffix: path:line:col.
	if prefix2, mid, ok2 := splitTrailingColonNumber(prefix); ok2 {
		return prefix2, mid, last
	}
	return prefix, last, 0
}

func splitTrailingColonNumber(s string) (prefix string, n int, ok bool) {
	idx := strings.LastIndexByte(s, ':')
	if idx <= 0 || idx == len(s)-1 {
		return s, 0, false
	}
	// Do not strip a Windows drive letter like "C:10".
	if idx == 1 && isASCIIAlpha(s[0]) {
		return s, 0, false
	}
	numStr := s[idx+1:]
	val, err := strconv.Atoi(numStr)
	if err != nil || val <= 0 {
		return s, 0, false
	}
	return s[:idx], val, true
}

func buildGUILaunchArgs(req cliRequest, stdinFile, waitFile string) []string {
	out := []string{cliFlagLaunched}
	switch req.windowMode {
	case cliWindowNew:
		out = append(out, "--new-window")
	case cliWindowReuse:
		out = append(out, "--reuse-window")
	}
	if waitFile != "" {
		out = append(out, cliFlagWaitFile+"="+waitFile)
	}
	for _, sf := range req.stdinFiles {
		out = append(out, cliFlagStdinFile+"="+sf)
	}
	if stdinFile != "" {
		out = append(out, cliFlagStdinFile+"="+stdinFile)
	}
	for _, diff := range req.diffs {
		out = append(out, "--diff", diff.left, diff.right)
	}
	hasGoto := false
	for _, t := range req.targets {
		if t.line > 0 {
			hasGoto = true
			break
		}
	}
	if hasGoto {
		out = append(out, "--goto")
	}
	for _, t := range req.targets {
		if t.line > 0 {
			if t.col > 0 {
				out = append(out, fmt.Sprintf("%s:%d:%d", t.path, t.line, t.col))
			} else {
				out = append(out, fmt.Sprintf("%s:%d", t.path, t.line))
			}
		} else {
			if strings.HasPrefix(t.path, "-") {
				out = append(out, "--", t.path)
			} else {
				out = append(out, t.path)
			}
		}
	}
	return out
}

func cliVersionText() string {
	v := strings.TrimSpace(mygo.App.Version())
	if v == "" {
		v = "dev"
	}
	return "MTE " + v
}

func cliUsageText() string {
	return fmt.Sprintf(`%s

Usage: %s [options] [paths...]

To read from stdin, append '-' (e.g. 'echo hello | %s -').

Options:
  -d, --diff <file1> <file2>  Compare two files with each other.
  -g, --goto <file:line[:col]>
                              Open a file at the path on the specified line and character position.
  -n, --new-window            Force to open a new window.
  -r, --reuse-window          Force to open a file or folder in an already opened window.
  -w, --wait                  Wait for the files or window to be closed before returning.
  -v, --version               Print version.
  -h, --help                  Print usage.
`, cliVersionText(), cliCommandName, cliCommandName)
}
