package app

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

type cliTempFileKind int

const (
	cliTempStdin cliTempFileKind = iota
	cliTempWait
)

const (
	cliStdinFilePrefix = "mte-stdin-"
	cliStdinFileSuffix = ".txt"
	cliWaitFilePrefix  = "mte-wait-"
	cliWaitFileSuffix  = ".wait"
)

var errInvalidCLITempFile = errors.New("invalid MTE CLI temp file")

// cliTempDir returns the dedicated user-scoped directory for MTE CLI temp
// files. Preferring os.UserCacheDir avoids TMPDIR/TEMP mismatches between a
// GUI launched by the desktop environment and a CLI launched from a customized
// shell.
func cliTempDir() string {
	if cacheDir, err := os.UserCacheDir(); err == nil && cacheDir != "" {
		return filepath.Join(filepath.Clean(cacheDir), "MTE", "cli-tmp")
	}
	return filepath.Join(filepath.Clean(os.TempDir()), cliTempDirName())
}

func ensureCLITempDir() (string, error) {
	dir := cliTempDir()
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	root, _, err := openCLITempRoot(dir)
	if err != nil {
		return "", err
	}
	_ = root.Close()
	return dir, nil
}

func openCLITempRoot(expectedDir string) (*os.Root, os.FileInfo, error) {
	expectedInfo, err := os.Lstat(expectedDir)
	if err != nil {
		return nil, nil, err
	}
	if expectedInfo.Mode()&os.ModeType != os.ModeDir {
		return nil, nil, fmt.Errorf("%w: CLI temp directory %q is not a real directory", errInvalidCLITempFile, expectedDir)
	}
	if err := verifyCLITempDirOwner(expectedInfo); err != nil {
		return nil, nil, fmt.Errorf("%w: %v", errInvalidCLITempFile, err)
	}
	root, err := os.OpenRoot(expectedDir)
	if err != nil {
		return nil, nil, err
	}
	rootInfo, err := root.Stat(".")
	if err != nil {
		_ = root.Close()
		return nil, nil, err
	}
	if rootInfo.Mode()&os.ModeType != os.ModeDir || !os.SameFile(expectedInfo, rootInfo) {
		_ = root.Close()
		return nil, nil, fmt.Errorf("%w: CLI temp directory %q changed during open", errInvalidCLITempFile, expectedDir)
	}
	if err := verifyCLITempDirSecurity(root, rootInfo); err != nil {
		_ = root.Close()
		return nil, nil, fmt.Errorf("%w: %v", errInvalidCLITempFile, err)
	}
	return root, rootInfo, nil
}

func validCLITempFileName(base string, kind cliTempFileKind) bool {
	if base == "" || base == "." || base == ".." || strings.ContainsAny(base, `/\`) {
		return false
	}
	var prefix, suffix string
	switch kind {
	case cliTempStdin:
		prefix, suffix = cliStdinFilePrefix, cliStdinFileSuffix
	case cliTempWait:
		prefix, suffix = cliWaitFilePrefix, cliWaitFileSuffix
	default:
		return false
	}
	rest, ok := strings.CutPrefix(base, prefix)
	if !ok {
		return false
	}
	token, ok := strings.CutSuffix(rest, suffix)
	if !ok || token == "" {
		return false
	}
	for i := 0; i < len(token); i++ {
		c := token[i]
		isAlphaNum := (c >= '0' && c <= '9') || (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z')
		if !isAlphaNum && c != '-' && c != '_' {
			return false
		}
	}
	return true
}

func hasParentDirSegment(raw string) bool {
	for _, seg := range strings.FieldsFunc(raw, func(r rune) bool { return r == '/' || r == '\\' }) {
		if seg == ".." {
			return true
		}
	}
	return false
}

func sameCanonicalDir(a, b string) bool {
	if runtime.GOOS == "windows" {
		return strings.EqualFold(a, b)
	}
	return a == b
}

// openValidatedCLITempRoot verifies that raw points to an existing regular,
// non-symlink, non-hardlinked file with the expected MTE name directly inside
// cliTempDir(). Callers must close the returned os.Root.
func openValidatedCLITempRoot(raw string, kind cliTempFileKind) (*os.Root, string, os.FileInfo, string, error) {
	if raw == "" || hasParentDirSegment(raw) {
		return nil, "", nil, "", fmt.Errorf("%w: path is empty or contains traversal", errInvalidCLITempFile)
	}
	if !filepath.IsAbs(raw) {
		return nil, "", nil, "", fmt.Errorf("%w: path must be absolute", errInvalidCLITempFile)
	}
	clean := filepath.Clean(raw)
	base := filepath.Base(clean)
	if !validCLITempFileName(base, kind) {
		return nil, "", nil, "", fmt.Errorf("%w: unexpected temp file name %q", errInvalidCLITempFile, base)
	}

	expectedDir := cliTempDir()
	root, expectedInfo, err := openCLITempRoot(expectedDir)
	if err != nil {
		return nil, "", nil, "", err
	}

	parent := filepath.Dir(clean)
	parentInfo, err := os.Lstat(parent)
	if err != nil {
		_ = root.Close()
		return nil, "", nil, "", err
	}
	if parentInfo.Mode()&os.ModeType != os.ModeDir {
		_ = root.Close()
		return nil, "", nil, "", fmt.Errorf("%w: temp file parent is not a real directory", errInvalidCLITempFile)
	}
	if !os.SameFile(expectedInfo, parentInfo) {
		_ = root.Close()
		return nil, "", nil, "", fmt.Errorf("%w: temp file is outside MTE temp directory", errInvalidCLITempFile)
	}
	realExpected, err := filepath.EvalSymlinks(expectedDir)
	if err != nil {
		_ = root.Close()
		return nil, "", nil, "", err
	}
	realParent, err := filepath.EvalSymlinks(parent)
	if err != nil {
		_ = root.Close()
		return nil, "", nil, "", err
	}
	if !sameCanonicalDir(realExpected, realParent) {
		_ = root.Close()
		return nil, "", nil, "", fmt.Errorf("%w: temp file directory mismatch", errInvalidCLITempFile)
	}

	info, err := root.Lstat(base)
	if err != nil {
		_ = root.Close()
		return nil, "", nil, "", err
	}
	if !info.Mode().IsRegular() {
		_ = root.Close()
		return nil, "", nil, "", fmt.Errorf("%w: temp file must be a regular non-symlink file", errInvalidCLITempFile)
	}
	if err := verifyCLITempRegularFile(info); err != nil {
		_ = root.Close()
		return nil, "", nil, "", fmt.Errorf("%w: %v", errInvalidCLITempFile, err)
	}
	return root, base, info, filepath.Join(expectedDir, base), nil
}

func validateCLITempFilePath(raw string, kind cliTempFileKind) (string, error) {
	root, _, _, canonical, err := openValidatedCLITempRoot(raw, kind)
	if err != nil {
		return "", err
	}
	_ = root.Close()
	return canonical, nil
}

func readAndRemoveCLIStdinFile(raw string) ([]byte, error) {
	root, base, linfo, _, err := openValidatedCLITempRoot(raw, cliTempStdin)
	if err != nil {
		return nil, err
	}
	defer root.Close()

	f, err := root.OpenFile(base, os.O_RDONLY|cliOpenNoFollowFlag, 0)
	if err != nil {
		return nil, err
	}
	finfo, err := f.Stat()
	if err != nil {
		_ = f.Close()
		return nil, err
	}
	if !finfo.Mode().IsRegular() || !os.SameFile(linfo, finfo) {
		_ = f.Close()
		return nil, fmt.Errorf("%w: stdin temp file changed during open", errInvalidCLITempFile)
	}
	if err := verifyCLITempOpenFile(f, finfo); err != nil {
		_ = f.Close()
		return nil, fmt.Errorf("%w: %v", errInvalidCLITempFile, err)
	}
	data, readErr := io.ReadAll(f)
	_ = f.Close()

	if cur, err := root.Lstat(base); err == nil && cur.Mode().IsRegular() && os.SameFile(linfo, cur) && verifyCLITempRegularFile(cur) == nil {
		_ = root.Remove(base)
	}
	if readErr != nil {
		return nil, readErr
	}
	return data, nil
}

func claimCLIWaitFile(raw string, pid int) (string, error) {
	root, base, linfo, canonical, err := openValidatedCLITempRoot(raw, cliTempWait)
	if err != nil {
		return "", err
	}
	defer root.Close()

	// Open the existing regular file without O_CREATE or O_TRUNC; verify its
	// identity on the open descriptor before truncating and writing the PID.
	f, err := root.OpenFile(base, os.O_WRONLY|cliOpenNoFollowFlag, 0)
	if err != nil {
		return "", err
	}
	finfo, err := f.Stat()
	if err != nil {
		_ = f.Close()
		return "", err
	}
	if !finfo.Mode().IsRegular() || !os.SameFile(linfo, finfo) {
		_ = f.Close()
		return "", fmt.Errorf("%w: wait temp file changed during open", errInvalidCLITempFile)
	}
	if err := verifyCLITempOpenFile(f, finfo); err != nil {
		_ = f.Close()
		return "", fmt.Errorf("%w: %v", errInvalidCLITempFile, err)
	}
	if err := f.Truncate(0); err != nil {
		_ = f.Close()
		return "", err
	}
	if _, err := fmt.Fprintf(f, "pid:%d\n", pid); err != nil {
		_ = f.Close()
		return "", err
	}
	if err := f.Close(); err != nil {
		return "", err
	}
	return canonical, nil
}

func readCLIWaitFile(raw string) ([]byte, error) {
	root, base, linfo, _, err := openValidatedCLITempRoot(raw, cliTempWait)
	if err != nil {
		return nil, err
	}
	defer root.Close()

	f, err := root.OpenFile(base, os.O_RDONLY|cliOpenNoFollowFlag, 0)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	finfo, err := f.Stat()
	if err != nil {
		return nil, err
	}
	if !finfo.Mode().IsRegular() || !os.SameFile(linfo, finfo) {
		return nil, fmt.Errorf("%w: wait temp file changed during open", errInvalidCLITempFile)
	}
	if err := verifyCLITempOpenFile(f, finfo); err != nil {
		return nil, fmt.Errorf("%w: %v", errInvalidCLITempFile, err)
	}
	return io.ReadAll(f)
}

func removeCLITempFile(raw string, kind cliTempFileKind) error {
	root, base, _, _, err := openValidatedCLITempRoot(raw, kind)
	if err != nil {
		return err
	}
	defer root.Close()
	return root.Remove(base)
}
