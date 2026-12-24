package gitview

import (
	"context"
	"errors"
	"os"
	"path"
	"path/filepath"
	"strings"

	"mte/internal/loc"
)

var errIndexChanged = loc.Error(loc.GitIndexChanged)

// Stage and Unstage take the rows displayed when the action was requested.
// Even the group actions must never include newly arrived or hidden files.
func Stage(ctx context.Context, root string, changes []Change) error {
	return changeFiles(ctx, root, changes, "add", "--all", nil)
}

func Unstage(ctx context.Context, root string, changes []Change) error {
	// Path-limited reset also works before the first commit.
	return changeFiles(ctx, root, changes, "reset", "--quiet", nil)
}

// Discard restores tracked files from the index, preserving staged edits.
func Discard(ctx context.Context, root string, changes []Change) error {
	for _, ch := range changes {
		if ch.Status != "M" && ch.Status != "D" && ch.Status != "T" {
			return errors.New(loc.GitRestoreTrackedOnly())
		}
	}
	return changeFiles(ctx, root, changes, "restore", "--worktree", nil)
}

type indexPaths map[string]bool

func (p indexPaths) add(ch Change) {
	p[ch.Path] = true
	if ch.Status == "R" && ch.OldPath != "" {
		p[ch.OldPath] = true
	}
}

func checkedPaths(ctx context.Context, root string, changes []Change, staged bool) (indexPaths, error) {
	if root == "" || len(changes) == 0 {
		return nil, errors.New(loc.GitNoChangesAvailable())
	}
	current, err := Read(ctx, root)
	if err != nil {
		return nil, err
	}
	available := make(map[Change]bool, len(current.Changes))
	names := make(indexPaths, len(current.Changes))
	for _, ch := range current.Changes {
		if ch.Staged == staged {
			available[ch] = true
			names.add(ch)
		}
	}
	paths := make(indexPaths, len(changes))
	for _, ch := range changes {
		if !available[ch] || ch.Status == "R" && ch.OldPath == "" {
			return nil, errors.New(loc.GitFileStatusChanged())
		}
		paths.add(ch)
	}
	// Even literal Git pathspecs select descendants when a file and a
	// directory replace each other. Don't silently include their changes.
	// Git uses slash-separated names even on Windows.
	for name := range names {
		for dir := path.Dir(name); dir != "."; dir = path.Dir(dir) {
			if names[dir] && paths[dir] != paths[name] {
				return nil, errors.New(loc.GitOtherChanges(dir))
			}
		}
	}
	return paths, nil
}

// Git can otherwise replace a symlink in a parent component when restoring
// a missing file, or recursively add files beneath a replacement directory.
func checkTargets(root string, paths indexPaths) error {
	base, err := os.OpenRoot(root)
	if err != nil {
		return err
	}
	defer base.Close()
	for target := range paths {
		for name := target; name != "."; name = path.Dir(name) {
			info, err := base.Lstat(filepath.FromSlash(name))
			if errors.Is(err, os.ErrNotExist) {
				continue
			}
			if err != nil {
				return err
			}
			if name == target && info.IsDir() || name != target && !info.IsDir() {
				return errors.New(loc.GitFileTypeChanged(name))
			}
		}
	}
	return nil
}

func changeFiles(ctx context.Context, root string, changes []Change, action, flag string, verify func() error) error {
	paths, err := checkedPaths(ctx, root, changes, action == "reset")
	if err != nil {
		return err
	}
	var input strings.Builder
	for path := range paths {
		input.WriteString(path)
		input.WriteByte(0)
	}
	if action != "reset" {
		if err := checkTargets(root, paths); err != nil {
			return err
		}
		for _, ch := range changes {
			if ch.Status == "U" {
				if err := checkResolution(root, ch.Path); err != nil {
					return err
				}
			}
		}
		if err := checkFilters(ctx, root, input.String()); err != nil {
			return err
		}
	}
	args, err := filterArgs(ctx, root)
	if err != nil {
		return err
	}
	args = append(args, "--literal-pathspecs", action, flag, "--pathspec-from-file=-", "--pathspec-file-nul")
	cmd := command(ctx, root, args...)
	cmd.Stdin = strings.NewReader(input.String())
	if verify != nil {
		if err := verify(); err != nil {
			return err
		}
	}
	return runGitObserved(ctx, root, args, cmd)
}

// Bypassing a clean/smudge driver could stage a raw LFS file or write a
// pointer into the working tree. Check both versions of .gitattributes.
func checkFilters(ctx context.Context, root, paths string, extra ...string) error {
	for _, source := range append([]string{"", "--cached"}, extra...) {
		args := []string{"check-attr", "-z", "--stdin"}
		if source != "" {
			args = append(args, source)
		}
		cmd := command(ctx, root, append(args, "filter")...)
		cmd.Stdin = strings.NewReader(paths)
		data, err := cmd.Output()
		if err != nil {
			return err
		}
		fields := strings.Split(string(data), "\x00")
		for i := 0; i+2 < len(fields); i += 3 {
			if fields[i+2] != "unspecified" && fields[i+2] != "unset" {
				return errors.New(loc.GitFileUsesFilter(fields[i]))
			}
		}
	}
	return nil
}

// CommitStaged commits the index, never a set of paths read from disk.
func CommitStaged(ctx context.Context, root, message string, staged []Change) error {
	return commitStaged(ctx, root, message, staged, false)
}

func CommitStagedSignedOff(ctx context.Context, root, message string, staged []Change) error {
	return commitStaged(ctx, root, message, staged, true)
}

func commitStaged(ctx context.Context, root, message string, staged []Change, signoff bool) error {
	if err := checkCommit(ctx, root, message); err != nil {
		return err
	}
	paths, err := checkedPaths(ctx, root, staged, true)
	if err != nil {
		return err
	}
	return commitWithOptions(ctx, root, message, paths, signoff)
}

// StageAndCommit is only for an explicitly confirmed commit with an empty
// index. A failed commit leaves the files staged for inspection and retry.
func StageAndCommit(ctx context.Context, root, message string, changes []Change) error {
	return stageAndCommit(ctx, root, message, changes, false)
}

func StageAndCommitSignedOff(ctx context.Context, root, message string, changes []Change) error {
	return stageAndCommit(ctx, root, message, changes, true)
}

func stageAndCommit(ctx context.Context, root, message string, changes []Change, signoff bool) error {
	if err := checkCommit(ctx, root, message); err != nil {
		return err
	}
	paths := make(indexPaths, len(changes))
	for _, ch := range changes {
		if ch.Status == "U" {
			return errors.New(loc.GitResolveAndStage())
		}
		paths.add(ch)
	}
	if err := checkIndex(ctx, root, nil); err != nil {
		return err
	}
	if err := Stage(ctx, root, changes); err != nil {
		return err
	}
	return commitWithOptions(ctx, root, message, paths, signoff)
}

func checkCommit(ctx context.Context, root, message string) error {
	if root == "" || strings.TrimSpace(message) == "" || strings.ContainsRune(message, 0) {
		return errors.New(loc.GitInvalidMessage())
	}
	return checkSigningPolicy(ctx, root, "commit.gpgSign")
}

// A commit includes the entire repository index. Compare both sides of
// renames, including staged submodules and paths outside this workspace.
func checkIndex(ctx context.Context, root string, expected indexPaths) error {
	dir, err := worktreePrefix(ctx, root)
	if err != nil {
		return err
	}
	out, err := outputCommand(ctx, root, "diff", "--cached", "--name-only", "-z", "--no-relative",
		"--no-renames", "--no-ext-diff", "--no-textconv", "--ignore-submodules=none")
	if err != nil {
		return err
	}
	n := 0
	for path := range strings.SplitSeq(string(out), "\x00") {
		if path == "" {
			continue
		}
		relative, inside := strings.CutPrefix(path, dir)
		if !inside || !expected[relative] {
			return errIndexChanged
		}
		n++
	}
	if n != len(expected) {
		return errIndexChanged
	}
	return nil
}

func commitWithOptions(ctx context.Context, root, message string, paths indexPaths, signoff bool) error {
	args, err := filterArgs(ctx, root)
	if err != nil {
		return err
	}
	if err := checkIndex(ctx, root, paths); err != nil {
		return err
	}
	commitArgs := append(args, "commit", "--quiet", "--no-gpg-sign")
	if signoff {
		commitArgs = append(commitArgs, "--signoff")
	}
	commitArgs = append(commitArgs, "-F", "-")
	cmd := command(ctx, root, commitArgs...)
	cmd.Stdin = strings.NewReader(message)
	return runGitObserved(ctx, root, commitArgs, cmd)
}
