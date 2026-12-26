package gitview

import (
	"context"
	"errors"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"mte/internal/loc"
	"mte/internal/pathutil"
)

type RefKind int

const (
	RefLocalBranch RefKind = iota
	RefRemoteBranch
	RefTag
)

type RefInfo struct {
	Kind        RefKind
	Name        string
	Hash        string
	Author      string
	Subject     string
	Date        time.Time
	Ahead       int
	Behind      int
	HasUpstream bool
	Head        bool
}

type Remote struct {
	Name, URL string
}

type StashEntry struct {
	Ref, Message string
}

func validBranchName(ctx context.Context, root, name string) error {
	if name == "" || strings.HasPrefix(name, "-") || runOnly(ctx, root, "check-ref-format", "refs/heads/"+name) != nil {
		return errors.New(loc.GitInvalidBranch())
	}
	return nil
}

func validTagName(ctx context.Context, root, name string) error {
	if name == "" || strings.HasPrefix(name, "-") || runOnly(ctx, root, "check-ref-format", "refs/tags/"+name) != nil {
		return errors.New(loc.GitInvalidTag())
	}
	return nil
}

func validRemoteName(ctx context.Context, root, name string) error {
	if name == "" || strings.HasPrefix(name, "-") || strings.Contains(name, "=") ||
		runOnly(ctx, root, "check-ref-format", "refs/remotes/"+name+"/HEAD") != nil {
		return errors.New(loc.GitInvalidRemote())
	}
	return nil
}

func validRemoteURL(url string) error {
	url = strings.TrimSpace(url)
	if url == "" || strings.ContainsAny(url, "\r\n") {
		return errors.New(loc.GitUnsupportedProtocol())
	}
	host, path, ok := strings.Cut(url, ":")
	scp := ok && host != "" && filepath.VolumeName(url) == "" && !strings.ContainsAny(host, "/\\") &&
		!strings.HasPrefix(path, ":") && !strings.HasPrefix(path, "//")
	if !scp && !strings.HasPrefix(url, "https://") && !strings.HasPrefix(url, "http://") && !strings.HasPrefix(url, "ssh://") {
		return errors.New(loc.GitUnsupportedProtocol())
	}
	return nil
}

func validStashRef(ref string) error {
	if ref == "" {
		return nil
	}
	if !strings.HasPrefix(ref, "stash@{") || !strings.HasSuffix(ref, "}") || strings.ContainsAny(ref, " \t\r\n") {
		return errors.New(loc.GitInvalidStash())
	}
	return nil
}

func FetchPrune(ctx context.Context, root string) error {
	b, err := destination(ctx, root)
	if err != nil {
		return err
	}
	tracking := "refs/remotes/" + b.remote + "/*"
	return b.transfer(ctx, root, "fetch", "--no-recurse-submodules", "--no-auto-maintenance", "--prune",
		"--no-tags", "--refmap=", "--", b.remote, "refs/heads/*:"+tracking)
}

func PullRebase(ctx context.Context, root string) error {
	if err := requireRoot(ctx, root); err != nil {
		return err
	}
	if err := checkSigningPolicy(ctx, root, "commit.gpgSign"); err != nil {
		return err
	}
	b, err := destination(ctx, root)
	if err != nil {
		return err
	}
	if b.upstream == "" {
		return errors.New(loc.GitSetUpstream())
	}
	tracking := "refs/remotes/" + b.remote + "/" + strings.TrimPrefix(b.upstream, "refs/heads/")
	if err := b.transfer(ctx, root, "fetch", "--no-recurse-submodules", "--no-auto-maintenance", "--no-prune",
		"--no-tags", "--refmap=", "--", b.remote, b.upstream+":"+tracking); err != nil {
		return err
	}
	head, err := outputCommand(ctx, root, "symbolic-ref", "--quiet", "HEAD")
	if err != nil || gitLines(head) != b.local {
		return errors.New(loc.GitBranchChanged())
	}
	return updateTree(ctx, root, tracking, "-c", "submodule.recurse=false", "rebase", "--no-autostash", "--", tracking)
}

func LastCommitMessage(ctx context.Context, root string) (string, error) {
	if root == "" {
		return "", ErrNotRepository
	}
	out, err := outputCommand(ctx, root, "log", "-1", "--format=%B", "HEAD")
	if err != nil {
		return "", err
	}
	return strings.TrimRight(string(out), "\r\n"), nil
}

func CommitAmend(ctx context.Context, root, message string) error {
	if err := checkCommit(ctx, root, message); err != nil {
		return err
	}
	args, err := filterArgs(ctx, root)
	if err != nil {
		return err
	}
	commitArgs := append(args, "commit", "--amend", "--quiet", "--no-gpg-sign", "-F", "-")
	cmd := command(ctx, root, commitArgs...)
	cmd.Stdin = strings.NewReader(message)
	return runGitObserved(ctx, root, commitArgs, cmd)
}

func CommitAmendStaged(ctx context.Context, root, message string, staged []Change) error {
	if err := checkCommit(ctx, root, message); err != nil {
		return err
	}
	paths, err := checkedPaths(ctx, root, staged, true)
	if err != nil {
		return err
	}
	if err := checkIndex(ctx, root, paths); err != nil {
		return err
	}
	return CommitAmend(ctx, root, message)
}

func CommitAmendAll(ctx context.Context, root, message string, work []Change) error {
	if err := checkCommit(ctx, root, message); err != nil {
		return err
	}
	if len(work) > 0 {
		if err := Stage(ctx, root, work); err != nil {
			return err
		}
	}
	return CommitAmend(ctx, root, message)
}

func AbortRebase(ctx context.Context, root string) error {
	if err := requireRoot(ctx, root); err != nil {
		return err
	}
	return updateTree(ctx, root, "", "rebase", "--abort")
}

func UndoLastCommit(ctx context.Context, root string) error {
	if err := requireRoot(ctx, root); err != nil {
		return err
	}
	args := []string{"reset", "--soft", "HEAD~1"}
	return runGitObserved(ctx, root, args, command(ctx, root, args...))
}

func RenameBranch(ctx context.Context, root, newName string) error {
	if err := requireRoot(ctx, root); err != nil {
		return err
	}
	if err := validBranchName(ctx, root, newName); err != nil {
		return err
	}
	args := []string{"branch", "-m", "--", newName}
	return runGitObserved(ctx, root, args, command(ctx, root, args...))
}

func MergeBranch(ctx context.Context, root, branch string) error {
	if err := requireRoot(ctx, root); err != nil {
		return err
	}
	if err := checkSigningPolicy(ctx, root, "merge.verifySignatures"); err != nil {
		return err
	}
	if err := validBranchName(ctx, root, branch); err != nil {
		return err
	}
	return updateTree(ctx, root, "refs/heads/"+branch, "-c", "submodule.recurse=false", "merge",
		"--no-autostash", "--no-stat", "--no-overwrite-ignore", "--no-verify-signatures", "--", branch)
}

func RebaseBranch(ctx context.Context, root, branch string) error {
	if err := requireRoot(ctx, root); err != nil {
		return err
	}
	if err := checkSigningPolicy(ctx, root, "commit.gpgSign"); err != nil {
		return err
	}
	if err := validBranchName(ctx, root, branch); err != nil {
		return err
	}
	return updateTree(ctx, root, "refs/heads/"+branch, "-c", "submodule.recurse=false", "rebase",
		"--no-autostash", "--", branch)
}

func DeleteBranch(ctx context.Context, root, branch string) error {
	if err := requireRoot(ctx, root); err != nil {
		return err
	}
	if err := validBranchName(ctx, root, branch); err != nil {
		return err
	}
	args := []string{"branch", "-d", "--", branch}
	return runGitObserved(ctx, root, args, command(ctx, root, args...))
}

func Remotes(ctx context.Context, root string) ([]Remote, error) {
	if root == "" {
		return nil, ErrNotRepository
	}
	out, err := outputCommand(ctx, root, "remote")
	if err != nil || len(out) == 0 {
		return nil, err
	}
	var remotes []Remote
	for name := range strings.SplitSeq(gitLines(out), "\n") {
		if name == "" {
			continue
		}
		urlOut, _ := outputCommand(ctx, root, "remote", "get-url", name)
		remotes = append(remotes, Remote{Name: name, URL: gitLines(urlOut)})
	}
	return remotes, nil
}

func AddRemote(ctx context.Context, root, name, url string) error {
	if err := requireRoot(ctx, root); err != nil {
		return err
	}
	if err := validRemoteName(ctx, root, name); err != nil {
		return err
	}
	if err := validRemoteURL(url); err != nil {
		return err
	}
	args := []string{"remote", "add", "--", name, strings.TrimSpace(url)}
	return runGitObserved(ctx, root, args, command(ctx, root, args...))
}

func RemoveRemote(ctx context.Context, root, name string) error {
	if err := requireRoot(ctx, root); err != nil {
		return err
	}
	if err := validRemoteName(ctx, root, name); err != nil {
		return err
	}
	args := []string{"remote", "remove", name}
	return runGitObserved(ctx, root, args, command(ctx, root, args...))
}

func Stashes(ctx context.Context, root string) ([]StashEntry, error) {
	if root == "" {
		return nil, ErrNotRepository
	}
	out, err := outputCommand(ctx, root, "stash", "list", "--format=%gd%x00%gs")
	if err != nil || len(out) == 0 {
		return nil, err
	}
	var entries []StashEntry
	for line := range strings.SplitSeq(gitLines(out), "\n") {
		if line == "" {
			continue
		}
		ref, msg, ok := strings.Cut(line, "\x00")
		if ok && ref != "" {
			entries = append(entries, StashEntry{Ref: ref, Message: msg})
		}
	}
	return entries, nil
}

func StashPush(ctx context.Context, root, message string, includeUntracked bool) error {
	if err := requireRoot(ctx, root); err != nil {
		return err
	}
	args := []string{"stash", "push"}
	if includeUntracked {
		args = append(args, "--include-untracked")
	}
	if msg := strings.TrimSpace(message); msg != "" {
		args = append(args, "-m", msg)
	}
	return updateTree(ctx, root, "", args...)
}

func StashPushStaged(ctx context.Context, root, message string) error {
	if err := requireRoot(ctx, root); err != nil {
		return err
	}
	args := []string{"stash", "push", "--staged"}
	if msg := strings.TrimSpace(message); msg != "" {
		args = append(args, "-m", msg)
	}
	return updateTree(ctx, root, "", args...)
}

func StashClear(ctx context.Context, root string) error {
	if err := requireRoot(ctx, root); err != nil {
		return err
	}
	args := []string{"stash", "clear"}
	return runGitObserved(ctx, root, args, command(ctx, root, args...))
}

func StashFiles(ctx context.Context, root, ref string) (Commit, string, []Change, error) {
	if root == "" {
		return Commit{}, "", nil, ErrNotRepository
	}
	if ref == "" || validStashRef(ref) != nil {
		return Commit{}, "", nil, errors.New(loc.GitInvalidStash())
	}
	out, err := outputCommand(ctx, root, "show", "--no-patch", "--no-color", "--format=%H%x00%P%x00%s", ref, "--")
	if err != nil {
		return Commit{}, "", nil, err
	}
	parts := strings.SplitN(gitLines(out), "\x00", 3)
	if len(parts) < 3 || !commitID(parts[0]) {
		return Commit{}, "", nil, errors.New(loc.GitInvalidStash())
	}
	parents := strings.Fields(parts[1])
	parent := ""
	if len(parents) > 0 && commitID(parents[0]) {
		parent = parents[0]
	}
	changes, err := CommitFiles(ctx, root, parts[0], parent)
	if err != nil {
		return Commit{}, "", nil, err
	}
	return Commit{Hash: parts[0], Parents: parents, Subject: parts[2]}, parent, changes, nil
}

func StashPop(ctx context.Context, root, ref string) error {
	if err := requireRoot(ctx, root); err != nil {
		return err
	}
	if err := validStashRef(ref); err != nil {
		return err
	}
	args := []string{"stash", "pop"}
	if ref != "" {
		args = append(args, "--", ref)
	}
	return updateTree(ctx, root, "", args...)
}

func StashApply(ctx context.Context, root, ref string) error {
	if err := requireRoot(ctx, root); err != nil {
		return err
	}
	if err := validStashRef(ref); err != nil {
		return err
	}
	args := []string{"stash", "apply"}
	if ref != "" {
		args = append(args, "--", ref)
	}
	return updateTree(ctx, root, "", args...)
}

func StashDrop(ctx context.Context, root, ref string) error {
	if err := requireRoot(ctx, root); err != nil {
		return err
	}
	if err := validStashRef(ref); err != nil {
		return err
	}
	args := []string{"stash", "drop"}
	if ref != "" {
		args = append(args, "--", ref)
	}
	return runGitObserved(ctx, root, args, command(ctx, root, args...))
}

func Tags(ctx context.Context, root string) ([]string, error) {
	if root == "" {
		return nil, ErrNotRepository
	}
	out, err := outputCommand(ctx, root, "for-each-ref", "--sort=-creatordate", "--format=%(refname:strip=2)", "refs/tags/")
	if err != nil || len(out) == 0 {
		return nil, err
	}
	return strings.Split(gitLines(out), "\n"), nil
}

func CreateTag(ctx context.Context, root, name string) error {
	if err := requireRoot(ctx, root); err != nil {
		return err
	}
	if err := validTagName(ctx, root, name); err != nil {
		return err
	}
	args := []string{"tag", "--", name}
	return runGitObserved(ctx, root, args, command(ctx, root, args...))
}

func DeleteTag(ctx context.Context, root, name string) error {
	if err := requireRoot(ctx, root); err != nil {
		return err
	}
	if err := validTagName(ctx, root, name); err != nil {
		return err
	}
	args := []string{"tag", "-d", "--", name}
	return runGitObserved(ctx, root, args, command(ctx, root, args...))
}

func Worktrees(ctx context.Context, root string) ([]Repository, error) {
	if root == "" {
		return nil, ErrNotRepository
	}
	out, err := outputCommand(ctx, root, "worktree", "list", "--porcelain", "-z")
	if err != nil {
		return nil, err
	}
	return parseWorktrees(out), nil
}

func AddWorktree(ctx context.Context, root, dir, branch string) error {
	if err := requireRoot(ctx, root); err != nil {
		return err
	}
	if err := validBranchName(ctx, root, branch); err != nil {
		return err
	}
	dir = strings.TrimSpace(dir)
	if dir == "" || strings.HasPrefix(dir, "-") {
		return errors.New(loc.GitInvalidPath())
	}
	if !filepath.IsAbs(dir) {
		dir = filepath.Join(filepath.Dir(root), dir)
	}
	args := []string{"worktree", "add", "-b", branch, "--", dir}
	return runGitObserved(ctx, root, args, command(ctx, root, args...))
}

func RemoveWorktree(ctx context.Context, root, dir string) error {
	if err := requireRoot(ctx, root); err != nil {
		return err
	}
	if dir == "" || pathutil.Same(dir, root) {
		return errors.New(loc.GitInvalidPath())
	}
	args := []string{"worktree", "remove", "--", dir}
	return runGitObserved(ctx, root, args, command(ctx, root, args...))
}

func PruneWorktrees(ctx context.Context, root string) error {
	if err := requireRoot(ctx, root); err != nil {
		return err
	}
	args := []string{"worktree", "prune"}
	return runGitObserved(ctx, root, args, command(ctx, root, args...))
}

// CheckoutRefs reads local branches, remote branches and tags with commit
// metadata in a single for-each-ref invocation, ordered by most recent commit.
func CheckoutRefs(ctx context.Context, root string) ([]RefInfo, error) {
	if root == "" {
		return nil, ErrNotRepository
	}
	const format = "%(HEAD)%00%(refname)%00%(objectname:short=7)%00%(if)%(authorname)%(then)%(authorname)%(else)%(taggername)%(end)%00%(creatordate:unix)%00%(upstream:track,nobracket)%00%(contents:subject)%00%(upstream:short)%01"
	out, err := outputCommand(ctx, root, "for-each-ref", "--sort=-committerdate", "--format="+format,
		"refs/heads/", "refs/remotes/", "refs/tags/")
	if err != nil || len(out) == 0 {
		return nil, err
	}
	var locals, remotes, tags []RefInfo
	for rec := range strings.SplitSeq(string(out), "\x01") {
		rec = strings.TrimLeft(rec, "\r\n")
		if rec == "" {
			continue
		}
		fields := strings.Split(rec, "\x00")
		if len(fields) < 8 {
			continue
		}
		full := fields[1]
		var info RefInfo
		switch {
		case strings.HasPrefix(full, "refs/heads/"):
			info.Kind = RefLocalBranch
			info.Name = strings.TrimPrefix(full, "refs/heads/")
			info.Head = fields[0] == "*"
		case strings.HasPrefix(full, "refs/remotes/"):
			name := strings.TrimPrefix(full, "refs/remotes/")
			if strings.HasSuffix(name, "/HEAD") {
				continue
			}
			info.Kind = RefRemoteBranch
			info.Name = name
		case strings.HasPrefix(full, "refs/tags/"):
			info.Kind = RefTag
			info.Name = strings.TrimPrefix(full, "refs/tags/")
		default:
			continue
		}
		info.Hash = fields[2]
		info.Author = fields[3]
		if unix, err := strconv.ParseInt(strings.TrimSpace(fields[4]), 10, 64); err == nil && unix > 0 {
			info.Date = time.Unix(unix, 0)
		}
		info.Ahead, info.Behind = parseTrackCounts(fields[5])
		info.HasUpstream = fields[7] != "" && !strings.Contains(fields[5], "gone")
		info.Subject = fields[6]
		switch info.Kind {
		case RefLocalBranch:
			locals = append(locals, info)
		case RefRemoteBranch:
			remotes = append(remotes, info)
		case RefTag:
			tags = append(tags, info)
		}
	}
	result := make([]RefInfo, 0, len(locals)+len(remotes)+len(tags))
	result = append(result, locals...)
	result = append(result, remotes...)
	result = append(result, tags...)
	return result, nil
}

func parseTrackCounts(track string) (ahead, behind int) {
	for part := range strings.SplitSeq(track, ",") {
		part = strings.TrimSpace(part)
		if rest, ok := strings.CutPrefix(part, "ahead "); ok {
			ahead, _ = strconv.Atoi(strings.TrimSpace(rest))
		} else if rest, ok := strings.CutPrefix(part, "behind "); ok {
			behind, _ = strconv.Atoi(strings.TrimSpace(rest))
		}
	}
	return ahead, behind
}

func SwitchRemote(ctx context.Context, root, remoteRef string) error {
	if err := requireRoot(ctx, root); err != nil {
		return err
	}
	full := "refs/remotes/" + remoteRef
	if remoteRef == "" || strings.HasPrefix(remoteRef, "-") || runOnly(ctx, root, "check-ref-format", full) != nil {
		return errors.New(loc.GitInvalidBranch())
	}
	localName := ""
	if out, err := outputCommand(ctx, root, "remote"); err == nil {
		for r := range strings.SplitSeq(gitLines(out), "\n") {
			if r != "" && strings.HasPrefix(remoteRef, r+"/") && len(r) > len(remoteRef)-len(localName)-1 {
				localName = strings.TrimPrefix(remoteRef, r+"/")
			}
		}
	}
	if localName == "" {
		_, localName, _ = strings.Cut(remoteRef, "/")
	}
	if err := validBranchName(ctx, root, localName); err != nil {
		return err
	}
	if runOnly(ctx, root, "show-ref", "--verify", "--quiet", "refs/heads/"+localName) == nil {
		return updateTree(ctx, root, "refs/heads/"+localName, "switch", "--no-guess", "--no-recurse-submodules", "--no-overwrite-ignore", "--", localName)
	}
	return updateTree(ctx, root, full, "switch", "--no-recurse-submodules", "--no-overwrite-ignore", "--track", "-c", localName, "--", full)
}

func SwitchTag(ctx context.Context, root, tag string) error {
	if err := requireRoot(ctx, root); err != nil {
		return err
	}
	if err := validTagName(ctx, root, tag); err != nil {
		return err
	}
	full := "refs/tags/" + tag
	return updateTree(ctx, root, full, "switch", "--detach", "--no-recurse-submodules", "--no-overwrite-ignore", "--", full)
}

func CreateBranchFrom(ctx context.Context, root, name, startPoint string) error {
	if err := requireRoot(ctx, root); err != nil {
		return err
	}
	if err := validBranchName(ctx, root, name); err != nil {
		return err
	}
	if startPoint == "" || strings.HasPrefix(startPoint, "-") || runOnly(ctx, root, "rev-parse", "--verify", "--quiet", startPoint+"^{commit}") != nil {
		return errors.New(loc.GitInvalidBranch())
	}
	return updateTree(ctx, root, startPoint, "switch", "--no-guess", "--no-recurse-submodules", "--no-overwrite-ignore", "-c", name, "--", startPoint)
}

func CheckoutDetached(ctx context.Context, root, ref string) error {
	if err := requireRoot(ctx, root); err != nil {
		return err
	}
	if ref == "" || strings.HasPrefix(ref, "-") || runOnly(ctx, root, "rev-parse", "--verify", "--quiet", ref+"^{commit}") != nil {
		return errors.New(loc.GitInvalidBranch())
	}
	return updateTree(ctx, root, ref, "switch", "--detach", "--no-recurse-submodules", "--no-overwrite-ignore", "--", ref)
}
