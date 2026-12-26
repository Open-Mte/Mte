// Package gitview reads Git status and diffs and runs explicit user actions.
package gitview

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"mte/internal/loc"
	"mte/internal/osutil"
)

var ErrNotRepository = loc.Error(loc.GitNotRepository)
var errTooLarge = loc.Error(loc.GitDiffTooLarge)

const (
	maxBytes           = 8 << 20
	maxPreviewBytes    = 64 << 20
	maxGitDirFileBytes = 64 << 10
)

type Change struct {
	Path, OldPath, Status string
	Staged                bool
}

type Status struct {
	Branch, Upstream                      string
	Hash, Tag                             string // exact revision for a detached HEAD
	Ahead, Behind                         int
	Detached, Unborn, Subfolder, Rebasing bool
	Changes                               []Change
}

type rootOnly struct{}

// AtRoot keeps Git from falling back to a containing repository if a selected
// checkout disappears. Ordinary workspace folders may still be subdirectories.
func AtRoot(ctx context.Context) context.Context {
	return context.WithValue(ctx, rootOnly{}, true)
}

func command(ctx context.Context, root string, args ...string) *exec.Cmd {
	flags := []string{"--no-pager", "--no-optional-locks", "-c", "core.fsmonitor=false", "-c", "core.hooksPath=" + os.DevNull}
	cmd := exec.CommandContext(ctx, "git", append(flags, args...)...)
	cmd.Dir = root
	osutil.HideWindow(cmd)
	// The chosen workspace owns the index even when MTE was launched from
	// a Git subprocess with an alternate working tree or temporary index.
	cmd.Env = slices.DeleteFunc(cmd.Environ(), func(pair string) bool {
		key, _, _ := strings.Cut(pair, "=")
		if runtime.GOOS == "windows" {
			key = strings.ToUpper(key)
		}
		switch key {
		case "GIT_DIR", "GIT_WORK_TREE", "GIT_COMMON_DIR", "GIT_INDEX_FILE", "GIT_OBJECT_DIRECTORY", "GIT_ALTERNATE_OBJECT_DIRECTORIES", "GIT_NAMESPACE", "GIT_PREFIX",
			askpassURLEnv, askpassTokenEnv:
			return true
		}
		return false
	})
	cmd.Env = append(cmd.Env, "LC_ALL=C", "GIT_NO_LAZY_FETCH=1", "GIT_ALLOW_PROTOCOL=", "GIT_TERMINAL_PROMPT=0")
	if ctx.Value(rootOnly{}) == true {
		cmd.Env = append(cmd.Env, "GIT_CEILING_DIRECTORIES="+filepath.Dir(root))
	}
	cmd.WaitDelay = 2 * time.Second
	return cmd
}

// Git metadata may be line-terminated with LF or CRLF. Never translate
// blob contents or NUL-delimited paths, which can contain literal newlines.
func gitLines(out []byte) string {
	return strings.TrimSuffix(strings.ReplaceAll(string(out), "\r\n", "\n"), "\n")
}

func runGit(cmd *exec.Cmd) error {
	out, err := cmd.CombinedOutput()
	if err == nil || len(out) == 0 {
		return err
	}
	message := strings.TrimSpace(string(out))
	switch {
	case strings.Contains(message, "Please tell me who you are"), strings.Contains(message, "unable to auto-detect email"):
		return errors.New(loc.GitConfigureIdentity())
	case strings.Contains(message, "would be overwritten"):
		return errors.New(loc.GitWouldOverwrite())
	case strings.Contains(message, "Not possible to fast-forward"), strings.Contains(message, "non-fast-forward"):
		return errors.New(loc.GitCannotFastForward())
	case strings.Contains(message, "Authentication failed"), strings.Contains(message, "terminal prompts disabled"), strings.Contains(message, "Permission denied (publickey)"):
		return errors.New(loc.GitAuthenticationFailed())
	}
	// Remote diagnostics can echo a URL containing credentials.
	words := strings.Fields(message)
	for i, word := range words {
		if strings.Contains(word, "://") {
			words[i] = loc.GitRemoteAddress()
		}
	}
	if message = strings.Join(words, " "); message == "" {
		return err
	}
	return errors.New(truncateMessage(message))
}

func truncateMessage(message string) string {
	if runes := []rune(message); len(runes) > 300 {
		return string(runes[:300]) + "…"
	}
	return message
}

// Even status can invoke clean filters when checking the work tree. Disable
// configured filter commands for this invocation only.
func filterArgs(ctx context.Context, root string) ([]string, error) {
	keys, err := outputCommand(ctx, root, "config", "--null", "--name-only", "--get-regexp",
		`^filter\..*\.(clean|smudge|process|required)$`)
	var exit *exec.ExitError
	if err != nil && !(errors.As(err, &exit) && exit.ExitCode() == 1) {
		return nil, err
	}
	var args []string
	for key := range strings.SplitSeq(string(keys), "\x00") {
		if key == "" {
			continue
		}
		if strings.Contains(key, "=") {
			return nil, errors.New(loc.GitDisableFiltersFailed())
		}
		args = append(args, "-c", key+"=")
	}
	return args, nil
}

func statusArgs(ctx context.Context, root string) ([]string, error) {
	args, err := filterArgs(ctx, root)
	if err != nil {
		return nil, err
	}
	return append(args, "status", "--porcelain=v1", "-bz", "--ahead-behind",
		"--ignore-submodules=all", "--renames", "--untracked-files=all", "--", "."), nil
}

// Match just the final two delimiters, preserving newlines in Unix paths.
func parseWorktreePrefix(out []byte) (string, bool) {
	if dir, ok := strings.CutSuffix(string(out), "\r\ntrue\r\n"); ok {
		return dir, true
	}
	return strings.CutSuffix(string(out), "\ntrue\n")
}

func worktreePrefix(ctx context.Context, root string) (string, error) {
	prefix, err := outputCommand(ctx, root, "rev-parse", "--show-prefix", "--is-inside-work-tree")
	if err != nil {
		var exit *exec.ExitError
		if errors.As(err, &exit) && bytes.Contains(exit.Stderr, []byte("not a git repository")) {
			return "", ErrNotRepository
		}
		return "", err
	}
	dir, ok := parseWorktreePrefix(prefix)
	if !ok {
		return "", ErrNotRepository
	}
	return dir, nil
}

// Read returns separate entries for index and work tree changes. Paths are
// slash-separated, relative to root even when root is a repository subfolder.
func Read(ctx context.Context, root string) (Status, error) {
	dir, err := worktreePrefix(ctx, root)
	if err != nil {
		return Status{}, err
	}
	args, err := statusArgs(ctx, root)
	if err != nil {
		return Status{}, err
	}
	out, err := outputCommand(ctx, root, args...)
	if err != nil {
		return Status{}, err
	}
	header, entries, _ := strings.Cut(string(out), "\x00")
	result := branchStatus(header)
	result.Subfolder = dir != ""
	result.Rebasing = isRebasing(root)
	if result.Detached {
		result.Hash, result.Tag = DetachedHead(ctx, root)
	}
	for entries != "" {
		var record, old string
		record, entries, _ = strings.Cut(entries, "\x00")
		if len(record) < 4 {
			return Status{}, errors.New(loc.GitParseStatusFailed())
		}
		xy := record[:2]
		// Porcelain -z lists the destination before the old name.
		if strings.ContainsAny(xy, "RC") {
			old, entries, _ = strings.Cut(entries, "\x00")
			var inside bool
			if old, inside = strings.CutPrefix(old, dir); !inside {
				continue
			}
		}
		path, inside := strings.CutPrefix(record[3:], dir)
		if !inside || !validPath(path) || old != "" && !validPath(old) {
			continue
		}
		add := func(status string, staged bool, from string) {
			result.Changes = append(result.Changes, Change{Path: path, OldPath: from, Status: status, Staged: staged})
		}
		switch xy {
		case "??":
			add("?", false, "")
		case "DD", "AU", "UD", "UA", "DU", "AA", "UU":
			add("U", false, "")
		default:
			if xy[0] != ' ' {
				add(xy[:1], true, old)
			}
			if xy[1] != ' ' {
				from := ""
				if xy[1] == 'R' || xy[1] == 'C' {
					from = old
				}
				add(xy[1:], false, from)
			}
		}
	}
	return result, nil
}

func isRebasing(root string) bool {
	if root == "" {
		return false
	}
	gitDir := filepath.Join(root, ".git")
	info, err := os.Stat(gitDir)
	if err != nil {
		return false
	}
	if !info.IsDir() {
		if !info.Mode().IsRegular() || info.Size() > maxGitDirFileBytes {
			return false
		}
		f, err := os.Open(gitDir)
		if err != nil {
			return false
		}
		defer f.Close()
		fInfo, err := f.Stat()
		if err != nil || !fInfo.Mode().IsRegular() || fInfo.Size() > maxGitDirFileBytes {
			return false
		}
		data, err := io.ReadAll(io.LimitReader(f, maxGitDirFileBytes+1))
		if err != nil || int64(len(data)) > maxGitDirFileBytes {
			return false
		}
		line := strings.TrimSpace(string(data))
		target, ok := strings.CutPrefix(line, "gitdir:")
		if !ok {
			return false
		}
		target = strings.TrimSpace(target)
		if !filepath.IsAbs(target) {
			target = filepath.Join(root, target)
		}
		gitDir = target
	}
	for _, name := range []string{"rebase-merge", "rebase-apply"} {
		if _, err := os.Stat(filepath.Join(gitDir, name)); err == nil {
			return true
		}
	}
	return false
}

func branchStatus(header string) Status {
	branch, tracking, _ := strings.Cut(strings.TrimPrefix(header, "## "), "...")
	branch, unborn := strings.CutPrefix(branch, "No commits yet on ")
	branch, detached := strings.CutSuffix(branch, " (no branch)")
	upstream, counts, _ := strings.Cut(tracking, " [")
	status := Status{Branch: branch, Detached: detached, Unborn: unborn, Upstream: upstream}
	for field := range strings.SplitSeq(strings.TrimSuffix(counts, "]"), ", ") {
		key, value, _ := strings.Cut(field, " ")
		switch key {
		case "ahead":
			status.Ahead, _ = strconv.Atoi(value)
		case "behind":
			status.Behind, _ = strconv.Atoi(value)
		}
	}
	return status
}

func validPath(path string) bool {
	_, err := filepath.Localize(path)
	if err != nil || path == "." || strings.ContainsRune(path, 0) {
		return false
	}
	for part := range strings.SplitSeq(path, "/") {
		if strings.EqualFold(part, ".git") {
			return false
		}
	}
	return true
}

// Compare reads HEAD vs index for staged changes and index vs disk otherwise.
// Unmerged files use the local side of the conflict, or the other available stage.
func Compare(ctx context.Context, root string, c Change) (before, after string, err error) {
	if !validPath(c.Path) || c.OldPath != "" && !validPath(c.OldPath) {
		return "", "", errors.New(loc.GitInvalidPath())
	}
	if err := ctx.Err(); err != nil {
		return "", "", err
	}
	old := c.Path
	if c.OldPath != "" {
		old = c.OldPath
	}
	switch {
	case c.Status == "?" || c.Status == "A":
	case c.Status == "U":
		for _, stage := range []string{":2:", ":3:", ":1:"} {
			before, err = blob(ctx, root, stage+"./"+old)
			var missing *exec.ExitError
			if !errors.As(err, &missing) {
				break
			}
		}
	case c.Staged:
		before, err = blob(ctx, root, "HEAD:./"+old)
	default:
		before, err = blob(ctx, root, ":./"+old)
	}
	if err != nil || c.Status == "D" {
		return before, "", err
	}
	if c.Staged {
		after, err = blob(ctx, root, ":./"+c.Path)
	} else {
		after, err = disk(root, c.Path)
		if c.Status == "U" && errors.Is(err, os.ErrNotExist) {
			err = nil
		}
	}
	return before, after, err
}

// PreviewBytes reads the raw bytes to preview a non-text change: HEAD for
// staged deletions, the index for staged changes or unstaged deletions, and
// disk (falling back to conflict stages when absent) otherwise.
func PreviewBytes(ctx context.Context, root string, c Change) ([]byte, error) {
	if !validPath(c.Path) || c.OldPath != "" && !validPath(c.OldPath) {
		return nil, errors.New(loc.GitInvalidPath())
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	old := c.Path
	if c.OldPath != "" {
		old = c.OldPath
	}
	switch {
	case c.Status == "D" && c.Staged:
		return blobBytes(ctx, root, "HEAD:./"+old, false)
	case c.Status == "D":
		return blobBytes(ctx, root, ":./"+old, false)
	case c.Staged:
		return blobBytes(ctx, root, ":./"+c.Path, false)
	case c.Status == "U":
		data, err := diskBytes(root, c.Path, false)
		if !errors.Is(err, os.ErrNotExist) {
			return data, err
		}
		for _, stage := range []string{":2:", ":3:", ":1:"} {
			data, err = blobBytes(ctx, root, stage+"./"+old, false)
			var missing *exec.ExitError
			if !errors.As(err, &missing) {
				return data, err
			}
		}
		return data, err
	default:
		return diskBytes(root, c.Path, false)
	}
}

func blobBytes(ctx context.Context, root, revision string, limit bool) ([]byte, error) {
	start := time.Now()
	args := []string{"cat-file", "blob", revision}
	cmd := command(ctx, root, args...)
	out, err := cmd.StdoutPipe()
	if err != nil {
		observe(ctx, root, args, start, err)
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		observe(ctx, root, args, start, err)
		return nil, err
	}
	data, err := readBytes(out, limit)
	out.Close()
	waitErr := cmd.Wait()
	if err != nil {
		observe(ctx, root, args, start, err)
		return nil, err
	}
	observe(ctx, root, args, start, waitErr)
	return data, waitErr
}

func blob(ctx context.Context, root, revision string) (string, error) {
	data, err := blobBytes(ctx, root, revision, true)
	if err != nil {
		return "", err
	}
	return decodeText(data)
}

func diskBytes(root, path string, limit bool) ([]byte, error) {
	base, err := os.OpenRoot(root)
	if err != nil {
		return nil, err
	}
	defer base.Close()
	path = filepath.FromSlash(path)
	for parent := filepath.Dir(path); parent != "."; parent = filepath.Dir(parent) {
		info, err := base.Lstat(parent)
		if err != nil {
			return nil, err
		}
		if !info.IsDir() {
			return nil, errors.New(loc.GitSymlinkDiff())
		}
	}
	info, err := base.Lstat(path)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, errors.New(loc.GitRegularFileDiff())
	}
	capBytes := int64(maxPreviewBytes)
	if limit {
		capBytes = maxBytes
	}
	if info.Size() > capBytes {
		return nil, errTooLarge
	}
	f, err := base.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return readBytes(f, limit)
}

func disk(root, path string) (string, error) {
	data, err := diskBytes(root, path, true)
	if err != nil {
		return "", err
	}
	return decodeText(data)
}

func readBytes(r io.Reader, limit bool) ([]byte, error) {
	capBytes := int64(maxPreviewBytes)
	if limit {
		capBytes = maxBytes
	}
	data, err := io.ReadAll(io.LimitReader(r, capBytes+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > capBytes {
		return nil, errTooLarge
	}
	return data, nil
}

func decodeText(data []byte) (string, error) {
	if bytes.IndexByte(data, 0) >= 0 || !utf8.Valid(data) {
		return "", errors.New(loc.GitBinaryDiff())
	}
	return string(data), nil
}
