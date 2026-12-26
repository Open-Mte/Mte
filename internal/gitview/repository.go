package gitview

import (
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"

	"mte/internal/loc"
)

func Init(ctx context.Context, root string) error {
	if root == "" {
		return ErrNotRepository
	}
	// An incomplete .git directory or a symlink may not be recognized by
	// rev-parse. Never populate an existing path during initialization.
	if _, err := os.Lstat(filepath.Join(root, ".git")); err == nil {
		return errors.New(loc.GitExistingDirectory())
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	// Also exclude bare repositories, .git itself and nested folders.
	_, err := outputCommand(ctx, root, "rev-parse", "--git-dir")
	if err == nil {
		return errors.New(loc.GitAlreadyRepository())
	}
	var exit *exec.ExitError
	if !errors.As(err, &exit) || !bytes.Contains(exit.Stderr, []byte("not a git repository")) {
		return err
	}
	initArgs := []string{"init", "--quiet"}
	return runGitObserved(ctx, root, initArgs, command(ctx, root, initArgs...))
}

func Branches(ctx context.Context, root string) ([]string, error) {
	if root == "" {
		return nil, ErrNotRepository
	}
	out, err := outputCommand(ctx, root, "for-each-ref", "--sort=refname", "--format=%(refname:strip=2)", "refs/heads/")
	if err != nil || len(out) == 0 {
		return nil, err
	}
	return strings.Split(gitLines(out), "\n"), nil
}

func requireRoot(ctx context.Context, root string) error {
	if root == "" {
		return ErrNotRepository
	}
	dir, err := worktreePrefix(ctx, root)
	if err != nil {
		return err
	}
	if dir != "" {
		return errors.New(loc.GitOpenRoot())
	}
	return nil
}

func Switch(ctx context.Context, root, name string, create bool) error {
	if err := requireRoot(ctx, root); err != nil {
		return err
	}
	target := "refs/heads/" + name
	if strings.HasPrefix(name, "-") || runOnly(ctx, root, "check-ref-format", target) != nil {
		return errors.New(loc.GitInvalidBranch())
	}
	mode := "--"
	if create {
		mode, target = "-c", ""
	}
	return updateTree(ctx, root, target, "switch", "--no-guess", "--no-recurse-submodules", "--no-overwrite-ignore", mode, name)
}

func updateTree(ctx context.Context, root, target string, args ...string) error {
	flags, err := filterArgs(ctx, root)
	if err != nil {
		return err
	}
	// A new branch reuses the current index. For a different tree, check
	// incoming attributes too before bypassing configured smudge drivers.
	if target != "" && len(flags) > 0 {
		paths, err := outputCommand(ctx, root, "diff", "--cached", "--name-only", "-z", "--no-renames",
			"--no-ext-diff", "--no-textconv", target, "--")
		if err != nil {
			return err
		}
		if len(paths) > 0 {
			if err := checkFilters(ctx, root, string(paths), "--source="+target); err != nil {
				return err
			}
		}
	}
	fullArgs := append(flags, args...)
	return runGitObserved(ctx, root, fullArgs, command(ctx, root, fullArgs...))
}

type remoteBranch struct {
	local, remote, upstream string
}

func destination(ctx context.Context, root string) (remoteBranch, error) {
	var b remoteBranch
	if root == "" {
		return b, ErrNotRepository
	}
	// Keep fully qualified branch names. Splitting an upstream display
	// name on "/" would confuse remote names containing slashes.
	refs, err := outputCommand(ctx, root, "for-each-ref", "--format=%(HEAD) %(refname)%00%(upstream:remotename)%00%(upstream:remoteref)", "refs/heads/")
	if err != nil {
		return b, err
	}
	for row := range strings.SplitSeq(gitLines(refs), "\n") {
		if suffix, ok := strings.CutPrefix(row, "* "); ok {
			b.local, suffix, _ = strings.Cut(suffix, "\x00")
			b.remote, b.upstream, _ = strings.Cut(suffix, "\x00")
			break
		}
	}
	if b.remote == "" {
		// A missing remote or broken refspec can make %(upstream) empty.
		// Never reinterpret an existing tracking branch as publishable.
		if b.local != "" && runOnly(ctx, root, "config", "--get", "branch."+strings.TrimPrefix(b.local, "refs/heads/")+".merge") == nil {
			return b, errors.New(loc.GitResolveUpstreamFailed())
		}
		out, err := outputCommand(ctx, root, "remote")
		if err != nil {
			return b, err
		}
		names := strings.Fields(string(out))
		switch {
		case slices.Contains(names, "origin"):
			b.remote = "origin"
		case len(names) == 1:
			b.remote = names[0]
		case len(names) == 0:
			return b, errors.New(loc.GitNoRemotes())
		default:
			return b, errors.New(loc.GitMultipleRemotes())
		}
	}
	if strings.HasPrefix(b.remote, "-") || strings.Contains(b.remote, "=") ||
		runOnly(ctx, root, "check-ref-format", "refs/remotes/"+b.remote+"/HEAD") != nil {
		return b, errors.New(loc.GitInvalidRemote())
	}
	if b.upstream != "" && (!strings.HasPrefix(b.upstream, "refs/heads/") || runOnly(ctx, root, "check-ref-format", b.upstream) != nil) {
		return b, errors.New(loc.GitInvalidUpstream())
	}
	return b, nil
}

func prepareRemoteTransfer(ctx context.Context) (flags []string, envUpdates []string, srv *askpassServer, err error) {
	cfg := askpassFromContext(ctx)
	switch {
	case cfg.handler != nil:
		exe, e := askpassExecutable()
		if e != nil {
			return nil, nil, nil, e
		}
		srv, e = startAskpassServer(ctx, cfg.handler)
		if e != nil {
			return nil, nil, nil, e
		}
		envUpdates = []string{
			"GIT_ALLOW_PROTOCOL=https:http:ssh",
			"GIT_ASKPASS=" + exe,
			"SSH_ASKPASS=" + exe,
			"SSH_ASKPASS_REQUIRE=force",
			"GCM_INTERACTIVE=never",
			askpassURLEnv + "=" + srv.url,
			askpassTokenEnv + "=" + srv.token,
		}
	case cfg.external:
		envUpdates = []string{
			"GIT_ALLOW_PROTOCOL=https:http:ssh",
		}
	default:
		flags = append(flags, "-c", "credential.interactive=false")
		envUpdates = []string{
			"GIT_ALLOW_PROTOCOL=https:http:ssh",
			"GIT_ASKPASS=",
			"SSH_ASKPASS=",
			"SSH_ASKPASS_REQUIRE=force",
			"GCM_INTERACTIVE=never",
		}
	}
	return flags, envUpdates, srv, nil
}

// Only explicit remote actions enable transport. Never run repository-
// supplied helpers, or invoke a local receive-pack with its own hooks.
func (b remoteBranch) validateRemote(ctx context.Context, root, op string) error {
	query := []string{"remote", "get-url", "--all"}
	if op == "push" {
		query = append(query, "--push")
	}
	out, err := outputCommand(ctx, root, append(query, b.remote)...)
	if err != nil {
		return errors.New(loc.GitReadUrlFailed())
	}
	url := gitLines(out)
	if strings.Contains(url, "\n") {
		return errors.New(loc.GitMultipleUrls())
	}
	host, path, ok := strings.Cut(url, ":")
	// A Windows drive letter followed by a colon is not an SSH host.
	scp := ok && host != "" && filepath.VolumeName(url) == "" && !strings.ContainsAny(host, "/\\") &&
		!strings.HasPrefix(path, ":") && !strings.HasPrefix(path, "//")
	if !scp && !strings.HasPrefix(url, "https://") && !strings.HasPrefix(url, "http://") && !strings.HasPrefix(url, "ssh://") {
		return errors.New(loc.GitUnsupportedProtocol())
	}
	// Keep system and user credential/SSH helpers (e.g. macOS Keychain,
	// global core.sshCommand), but reject repository-local or worktree-local
	// transport, SSH, askpass, and protocol override commands.
	keys, err := outputCommand(ctx, root, "config", "--null", "--show-scope", "--name-only", "--get-regexp",
		`^(credential(\..*)?\.helper|remote\..*\.(vcs|uploadpack|receivepack)|core\.(alternaterefscommand|sshcommand|askpass)|ssh\.variant|protocol(\..*)?\.allow|branch\..*\.mergeoptions)$`)
	var exit *exec.ExitError
	if err != nil && !(errors.As(err, &exit) && exit.ExitCode() == 1) {
		return err
	}
	if bytes.Contains(keys, []byte("local\x00")) || bytes.Contains(keys, []byte("worktree\x00")) {
		return errors.New(loc.GitCustomCommands())
	}
	return nil
}

func (b remoteBranch) transfer(ctx context.Context, root string, args ...string) error {
	if err := b.validateRemote(ctx, root, args[0]); err != nil {
		return err
	}
	extraFlags, envUpdates, srv, err := prepareRemoteTransfer(ctx)
	if err != nil {
		return err
	}
	if srv != nil {
		defer srv.Close()
	}
	flags := append([]string{"-c", "remote." + b.remote + ".mirror=false"}, extraFlags...)
	fullArgs := append(flags, args...)
	cmd := command(ctx, root, fullArgs...)
	cmd.Env = setEnv(cmd.Env, envUpdates...)
	if srv != nil && runtime.GOOS != "windows" && !hasNonEmptyEnv(cmd.Env, "DISPLAY") {
		cmd.Env = setEnv(cmd.Env, "DISPLAY=:0")
	}
	err = runGitObserved(ctx, root, fullArgs, cmd)
	if err != nil && srv != nil && srv.cancelled.Load() {
		return errors.New(loc.GitAuthenticationCancelled())
	}
	return err
}

func (b remoteBranch) transferOutput(ctx context.Context, root string, args ...string) ([]byte, error) {
	if err := b.validateRemote(ctx, root, args[0]); err != nil {
		return nil, err
	}
	extraFlags, envUpdates, srv, err := prepareRemoteTransfer(ctx)
	if err != nil {
		return nil, err
	}
	if srv != nil {
		defer srv.Close()
	}
	flags := append([]string{"-c", "remote." + b.remote + ".mirror=false"}, extraFlags...)
	fullArgs := append(flags, args...)
	cmd := command(ctx, root, fullArgs...)
	cmd.Env = setEnv(cmd.Env, envUpdates...)
	if srv != nil && runtime.GOOS != "windows" && !hasNonEmptyEnv(cmd.Env, "DISPLAY") {
		cmd.Env = setEnv(cmd.Env, "DISPLAY=:0")
	}
	out, err := cmd.Output()
	if err != nil && srv != nil && srv.cancelled.Load() {
		return nil, errors.New(loc.GitAuthenticationCancelled())
	}
	return out, err
}

func Clone(ctx context.Context, url, targetDir string) error {
	url = strings.TrimSpace(url)
	if err := validRemoteURL(url); err != nil {
		return err
	}
	targetDir = strings.TrimSpace(targetDir)
	if targetDir == "" || strings.HasPrefix(targetDir, "-") {
		return errors.New(loc.GitInvalidPath())
	}
	parent := filepath.Dir(targetDir)
	extraFlags, envUpdates, srv, err := prepareRemoteTransfer(ctx)
	if err != nil {
		return err
	}
	if srv != nil {
		defer srv.Close()
	}
	fullArgs := append(extraFlags, "clone", "--no-recurse-submodules", "--", url, targetDir)
	cmd := command(ctx, parent, fullArgs...)
	cmd.Env = setEnv(cmd.Env, envUpdates...)
	if srv != nil && runtime.GOOS != "windows" && !hasNonEmptyEnv(cmd.Env, "DISPLAY") {
		cmd.Env = setEnv(cmd.Env, "DISPLAY=:0")
	}
	err = runGitObserved(ctx, parent, fullArgs, cmd)
	if err != nil && srv != nil && srv.cancelled.Load() {
		return errors.New(loc.GitAuthenticationCancelled())
	}
	return err
}

func DeleteRemoteBranch(ctx context.Context, root, remote, branch string) error {
	if root == "" {
		return ErrNotRepository
	}
	if err := checkSigningPolicy(ctx, root, "push.gpgSign"); err != nil {
		return err
	}
	if err := validRemoteName(ctx, root, remote); err != nil {
		return err
	}
	if err := validBranchName(ctx, root, branch); err != nil {
		return err
	}
	b := remoteBranch{remote: remote}
	return b.transfer(ctx, root, "push", "--no-force", "--no-mirror", "--no-follow-tags", "--no-signed", "--no-recurse-submodules",
		"--delete", "--", remote, "refs/heads/"+branch)
}

func RemoteTags(ctx context.Context, root, remote string) ([]string, error) {
	if root == "" {
		return nil, ErrNotRepository
	}
	if err := validRemoteName(ctx, root, remote); err != nil {
		return nil, err
	}
	b := remoteBranch{remote: remote}
	out, err := b.transferOutput(ctx, root, "ls-remote", "--tags", "--refs", "--", remote)
	if err != nil || len(out) == 0 {
		return nil, err
	}
	var tags []string
	for line := range strings.SplitSeq(gitLines(out), "\n") {
		_, ref, ok := strings.Cut(line, "\t")
		if !ok {
			continue
		}
		if name, ok := strings.CutPrefix(ref, "refs/tags/"); ok && name != "" {
			tags = append(tags, name)
		}
	}
	slices.Sort(tags)
	return tags, nil
}

func DeleteRemoteTag(ctx context.Context, root, remote, tag string) error {
	if root == "" {
		return ErrNotRepository
	}
	if err := checkSigningPolicy(ctx, root, "push.gpgSign"); err != nil {
		return err
	}
	if err := validRemoteName(ctx, root, remote); err != nil {
		return err
	}
	if err := validTagName(ctx, root, tag); err != nil {
		return err
	}
	b := remoteBranch{remote: remote}
	return b.transfer(ctx, root, "push", "--no-force", "--no-mirror", "--no-follow-tags", "--no-signed", "--no-recurse-submodules",
		"--delete", "--", remote, "refs/tags/"+tag)
}

func PushTags(ctx context.Context, root string) error {
	b, err := destination(ctx, root)
	if err != nil {
		return err
	}
	if err := checkSigningPolicy(ctx, root, "push.gpgSign"); err != nil {
		return err
	}
	return b.transfer(ctx, root, "push", "--no-force", "--no-mirror", "--no-signed", "--no-recurse-submodules", "--tags", "--", b.remote)
}

func Fetch(ctx context.Context, root string) error {
	return fetch(ctx, root, false)
}

func FetchAll(ctx context.Context, root string) error {
	if root == "" {
		return ErrNotRepository
	}
	out, err := outputCommand(ctx, root, "remote")
	if err != nil {
		return err
	}
	names := strings.Fields(string(out))
	if len(names) == 0 {
		return errors.New(loc.GitNoRemotes())
	}
	var firstErr error
	for _, remote := range names {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if strings.HasPrefix(remote, "-") || strings.Contains(remote, "=") ||
			runOnly(ctx, root, "check-ref-format", "refs/remotes/"+remote+"/HEAD") != nil {
			continue
		}
		b := remoteBranch{remote: remote}
		tracking := "refs/remotes/" + remote + "/*"
		if err := b.transfer(ctx, root, "fetch", "--no-recurse-submodules", "--no-auto-maintenance", "--no-prune",
			"--no-tags", "--refmap=", "--", remote, "refs/heads/*:"+tracking); err != nil && firstErr == nil {
			firstErr = err
		}
	}
	return firstErr
}

// Never silently drop a signing policy, or launch a configured signing
// program from the editor. Git also accepts "if-asked" for push.gpgSign.
func checkSigningPolicy(ctx context.Context, root, key string) error {
	out, err := outputCommand(ctx, root, "config", "--bool", "--default=false", "--get", key)
	if err != nil || strings.TrimSpace(string(out)) != "false" {
		return errors.New(loc.GitSigningPolicy(key))
	}
	return nil
}

func Pull(ctx context.Context, root string) error {
	if err := requireRoot(ctx, root); err != nil {
		return err
	}
	if err := checkSigningPolicy(ctx, root, "merge.verifySignatures"); err != nil {
		return err
	}
	return fetch(ctx, root, true)
}

func fetch(ctx context.Context, root string, pull bool) error {
	b, err := destination(ctx, root)
	if err != nil {
		return err
	}
	ref := "refs/heads/*"
	if pull {
		if b.upstream == "" {
			return errors.New(loc.GitSetUpstream())
		}
		ref = b.upstream
	}
	// Do not let a configured fetch refspec overwrite local branches.
	tracking := "refs/remotes/" + b.remote + "/" + strings.TrimPrefix(ref, "refs/heads/")
	if err := b.transfer(ctx, root, "fetch", "--no-recurse-submodules", "--no-auto-maintenance", "--no-prune",
		"--no-tags", "--refmap=", "--", b.remote, ref+":"+tracking); err != nil || !pull {
		return err
	}
	head, err := outputCommand(ctx, root, "symbolic-ref", "--quiet", "HEAD")
	if err != nil || gitLines(head) != b.local {
		return errors.New(loc.GitBranchChanged())
	}
	return updateTree(ctx, root, tracking, "-c", "submodule.recurse=false", "merge", "--ff-only",
		"--no-autostash", "--no-stat", "--no-overwrite-ignore", "--no-verify-signatures", "--", tracking)
}

func PullFrom(ctx context.Context, root, remote, branch string) error {
	if err := requireRoot(ctx, root); err != nil {
		return err
	}
	if err := checkSigningPolicy(ctx, root, "merge.verifySignatures"); err != nil {
		return err
	}
	if err := validRemoteName(ctx, root, remote); err != nil {
		return err
	}
	if err := validBranchName(ctx, root, branch); err != nil {
		return err
	}
	headOut, err := outputCommand(ctx, root, "symbolic-ref", "--quiet", "HEAD")
	if err != nil {
		return errors.New(loc.GitSwitchToLocal())
	}
	local := gitLines(headOut)
	if !strings.HasPrefix(local, "refs/heads/") {
		return errors.New(loc.GitSwitchToLocal())
	}
	b := remoteBranch{local: local, remote: remote, upstream: "refs/heads/" + branch}
	tracking := "refs/remotes/" + b.remote + "/" + branch
	if err := b.transfer(ctx, root, "fetch", "--no-recurse-submodules", "--no-auto-maintenance", "--no-prune",
		"--no-tags", "--refmap=", "--", b.remote, b.upstream+":"+tracking); err != nil {
		return err
	}
	head, err := outputCommand(ctx, root, "symbolic-ref", "--quiet", "HEAD")
	if err != nil || gitLines(head) != b.local {
		return errors.New(loc.GitBranchChanged())
	}
	return updateTree(ctx, root, tracking, "-c", "submodule.recurse=false", "merge", "--ff-only",
		"--no-autostash", "--no-stat", "--no-overwrite-ignore", "--no-verify-signatures", "--", tracking)
}

func RemoteBranches(ctx context.Context, root, remote string) ([]string, error) {
	if root == "" {
		return nil, ErrNotRepository
	}
	if err := validRemoteName(ctx, root, remote); err != nil {
		return nil, err
	}
	prefix := "refs/remotes/" + remote + "/"
	out, err := outputCommand(ctx, root, "for-each-ref", "--sort=-committerdate", "--format=%(refname)", prefix)
	if err != nil || len(out) == 0 {
		return nil, err
	}
	var branches []string
	for line := range strings.SplitSeq(gitLines(out), "\n") {
		name, ok := strings.CutPrefix(line, prefix)
		if !ok || name == "" || name == "HEAD" {
			continue
		}
		branches = append(branches, name)
	}
	return branches, nil
}

func Push(ctx context.Context, root string) error {
	return push(ctx, root, false)
}

func Publish(ctx context.Context, root string) error {
	return push(ctx, root, true)
}

func PushTo(ctx context.Context, root, remote string) error {
	if root == "" {
		return ErrNotRepository
	}
	if err := validRemoteName(ctx, root, remote); err != nil {
		return err
	}
	refs, err := outputCommand(ctx, root, "for-each-ref", "--format=%(HEAD) %(refname)%00%(upstream:remoteref)", "refs/heads/")
	if err != nil {
		return err
	}
	var local, existingUpstream string
	for row := range strings.SplitSeq(gitLines(refs), "\n") {
		if suffix, ok := strings.CutPrefix(row, "* "); ok {
			local, existingUpstream, _ = strings.Cut(suffix, "\x00")
			break
		}
	}
	if local == "" {
		return errors.New(loc.GitSwitchToLocal())
	}
	setUpstream := existingUpstream == "" &&
		runOnly(ctx, root, "config", "--get", "branch."+strings.TrimPrefix(local, "refs/heads/")+".merge") != nil
	return pushBranch(ctx, root, remoteBranch{local: local, remote: remote, upstream: local}, setUpstream)
}

func push(ctx context.Context, root string, publish bool) error {
	b, err := destination(ctx, root)
	if err != nil {
		return err
	}
	if b.local == "" {
		return errors.New(loc.GitSwitchToLocal())
	}
	if publish {
		if b.upstream != "" {
			return errors.New(loc.GitAlreadyPublished())
		}
		b.upstream = b.local
	} else if b.upstream == "" {
		return errors.New(loc.GitNotPublished())
	}
	return pushBranch(ctx, root, b, publish)
}

func pushBranch(ctx context.Context, root string, b remoteBranch, setUpstream bool) error {
	if err := checkSigningPolicy(ctx, root, "push.gpgSign"); err != nil {
		return err
	}
	if b.local == "" {
		return errors.New(loc.GitSwitchToLocal())
	}
	args := []string{"push", "--no-force", "--no-mirror", "--no-follow-tags", "--no-signed", "--no-recurse-submodules"}
	if setUpstream {
		args = append(args, "--set-upstream")
	}
	// Even an explicit, non-force push updates a local tracking ref using
	// remote.<name>.fetch. A mirror mapping can rewrite other local heads.
	specs, err := outputCommand(ctx, root, "config", "--get-all", "remote."+b.remote+".fetch")
	if err != nil {
		return errors.New(loc.GitReadRefspecFailed())
	}
	prefix := "refs/remotes/" + b.remote + "/"
	mapped := false
	for spec := range strings.SplitSeq(gitLines(specs), "\n") {
		src, dst, _ := strings.Cut(strings.TrimPrefix(spec, "+"), ":")
		if !strings.HasPrefix(dst, prefix) {
			return errors.New(loc.GitUnsafeRefspec())
		}
		if src == "refs/heads/*" && dst == prefix+"*" || src == b.upstream && dst == prefix+strings.TrimPrefix(src, "refs/heads/") {
			mapped = true
		}
	}
	if !mapped {
		return errors.New(loc.GitNoTrackingRef())
	}
	return b.transfer(ctx, root, append(args, "--", b.remote, b.local+":"+b.upstream)...)
}
