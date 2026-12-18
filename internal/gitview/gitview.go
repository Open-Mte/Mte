// Package gitview reads changes without modifying the index or the work tree.
package gitview

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"unicode/utf8"
)

var ErrNotRepository = errors.New("当前文件夹不是 Git 工作区")
var errTooLarge = errors.New("差异预览单侧文件不能超过 8 MiB")

const maxBytes = 8 << 20

type Change struct {
	Path, OldPath, Status string
	Staged                bool
}

type Status struct {
	Branch  string
	Changes []Change
}

func command(ctx context.Context, root string, args ...string) *exec.Cmd {
	flags := []string{"--no-pager", "--no-optional-locks", "-c", "core.fsmonitor=false", "-c", "core.hooksPath=" + os.DevNull}
	cmd := exec.CommandContext(ctx, "git", append(flags, args...)...)
	cmd.Dir = root
	cmd.Env = append(cmd.Environ(), "LC_ALL=C", "GIT_NO_LAZY_FETCH=1", "GIT_ALLOW_PROTOCOL=", "GIT_TERMINAL_PROMPT=0")
	return cmd
}

// Even status can invoke clean filters when checking the work tree. Disable
// configured filter commands for this invocation only.
func statusArgs(ctx context.Context, root string) ([]string, error) {
	keys, err := command(ctx, root, "config", "--null", "--name-only", "--get-regexp",
		`^filter\..*\.(clean|smudge|process|required)$`).Output()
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
			return nil, errors.New("无法停用 Git 过滤器")
		}
		args = append(args, "-c", key+"=")
	}
	return append(args, "status", "--porcelain=v1", "-bz", "--no-ahead-behind",
		"--ignore-submodules=all", "--renames", "--untracked-files=all", "--", "."), nil
}

// Read returns separate entries for index and work tree changes. Paths are
// slash-separated, relative to root even when root is a repository subfolder.
func Read(ctx context.Context, root string) (Status, error) {
	prefix, err := command(ctx, root, "rev-parse", "--show-prefix", "--is-inside-work-tree").Output()
	if err != nil {
		var exit *exec.ExitError
		if errors.As(err, &exit) && bytes.Contains(exit.Stderr, []byte("not a git repository")) {
			return Status{}, ErrNotRepository
		}
		return Status{}, err
	}
	dir, ok := strings.CutSuffix(string(prefix), "\ntrue\n")
	if !ok {
		return Status{}, ErrNotRepository
	}
	args, err := statusArgs(ctx, root)
	if err != nil {
		return Status{}, err
	}
	out, err := command(ctx, root, args...).Output()
	if err != nil {
		return Status{}, err
	}
	header, entries, _ := strings.Cut(string(out), "\x00")
	branch, _, _ := strings.Cut(strings.TrimPrefix(header, "## "), "...")
	branch = strings.TrimPrefix(branch, "No commits yet on ")
	branch = strings.TrimSuffix(branch, " (no branch)")
	result := Status{Branch: branch}
	for entries != "" {
		var record, old string
		record, entries, _ = strings.Cut(entries, "\x00")
		if len(record) < 4 {
			return Status{}, errors.New("无法解析 Git 文件状态")
		}
		xy := record[:2]
		// Porcelain -z lists the destination before the old name.
		if strings.ContainsAny(xy, "RC") {
			old, entries, _ = strings.Cut(entries, "\x00")
			old = strings.TrimPrefix(old, dir)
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
				add(xy[1:], false, "")
			}
		}
	}
	return result, nil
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
		return "", "", errors.New("无效的 Git 文件路径")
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

func blob(ctx context.Context, root, revision string) (string, error) {
	cmd := command(ctx, root, "cat-file", "blob", revision)
	out, err := cmd.StdoutPipe()
	if err != nil {
		return "", err
	}
	if err := cmd.Start(); err != nil {
		return "", err
	}
	text, err := readText(out)
	out.Close()
	waitErr := cmd.Wait()
	if err != nil {
		return "", err
	}
	return text, waitErr
}

func disk(root, path string) (string, error) {
	base, err := os.OpenRoot(root)
	if err != nil {
		return "", err
	}
	defer base.Close()
	path = filepath.FromSlash(path)
	for parent := filepath.Dir(path); parent != "."; parent = filepath.Dir(parent) {
		info, err := base.Lstat(parent)
		if err != nil {
			return "", err
		}
		if !info.IsDir() {
			return "", errors.New("不支持通过符号链接预览差异")
		}
	}
	info, err := base.Lstat(path)
	if err != nil {
		return "", err
	}
	if !info.Mode().IsRegular() {
		return "", errors.New("仅支持普通文件的差异预览")
	}
	if info.Size() > maxBytes {
		return "", errTooLarge
	}
	f, err := base.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	return readText(f)
}

func readText(r io.Reader) (string, error) {
	var data strings.Builder
	if _, err := io.Copy(&data, io.LimitReader(r, maxBytes+1)); err != nil {
		return "", err
	}
	if data.Len() > maxBytes {
		return "", errTooLarge
	}
	text := data.String()
	if strings.IndexByte(text, 0) >= 0 || !utf8.ValidString(text) {
		return "", errors.New("不支持二进制或非 UTF-8 文件的差异预览")
	}
	return text, nil
}
