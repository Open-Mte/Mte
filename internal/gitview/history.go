package gitview

import (
	"context"
	"errors"
	"math"
	"net"
	"net/url"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"mte/internal/loc"
)

type Commit struct {
	Hash, Subject, Author string
	Date                  time.Time
	Parents, Refs         []string
	Head, HasRemote       bool
}

type CommitDetails struct {
	Body       string
	Files      int
	Insertions int
	Deletions  int
}

type RemoteCommitLink struct {
	Provider string
	URL      string
}

// History walks the repository graph without a path filter. Filtering the
// walk to a subfolder would rewrite parents and hide some merge commits.
func History(ctx context.Context, root string, all bool, limit int) ([]Commit, bool, error) {
	return history(ctx, root, all, limit, "")
}

// FileHistory limits the walk to the active file. Use a literal pathspec so
// names containing glob characters never select another file's commits.
func FileHistory(ctx context.Context, root, path string, limit int) ([]Commit, bool, error) {
	if !validPath(path) {
		return nil, false, errors.New(loc.GitInvalidPath())
	}
	return history(ctx, root, false, limit, path)
}

func history(ctx context.Context, root string, all bool, limit int, path string) ([]Commit, bool, error) {
	if root == "" {
		return nil, false, ErrNotRepository
	}
	if limit <= 0 || limit >= math.MaxInt32 {
		return nil, false, errors.New(loc.GitInvalidCount())
	}
	// HEAD may be unborn even if the repository has other branches.
	head, err := outputCommand(ctx, root, "rev-parse", "--verify", "--quiet", "HEAD")
	var exit *exec.ExitError
	if err != nil && !(errors.As(err, &exit) && exit.ExitCode() == 1) {
		if exit != nil && strings.Contains(string(exit.Stderr), "not a git repository") {
			return nil, false, ErrNotRepository
		}
		return nil, false, err
	}
	args := []string{"log", "--topo-order", "--no-patch", "--no-color", "--no-notes", "--no-show-signature",
		"--encoding=UTF-8", "--decorate=full", "-z", "--format=%H%x00%P%x00%an%x00%aI%x00%s%x00%D",
		"--max-count=" + strconv.Itoa(limit+1)}
	tip := gitLines(head)
	if tip != "" {
		args = append(args, tip)
	} else if !all {
		return nil, false, nil
	}
	if all {
		args = append(args, "--branches", "--remotes", "--tags")
	}
	args = append(args, "--")
	if path != "" {
		args = append(args, ":(literal)"+path)
	}
	out, err := outputCommand(ctx, root, args...)
	if err != nil || len(out) == 0 {
		return nil, false, err
	}
	// -z terminates each record, including one ending with an empty %D.
	fields := strings.Split(strings.TrimSuffix(string(out), "\x00"), "\x00")
	if len(fields)%6 != 0 {
		return nil, false, errors.New(loc.GitParseHistoryFailed())
	}
	var commits []Commit
	for len(fields) > 0 {
		if len(commits) == limit {
			return commits, true, nil
		}
		date, err := time.Parse(time.RFC3339, fields[3])
		if err != nil {
			return nil, false, err
		}
		refs, remote := commitRefs(fields[5])
		commits = append(commits, Commit{
			Hash: fields[0], Head: fields[0] == tip, Parents: strings.Fields(fields[1]),
			Author: fields[2], Date: date, Subject: fields[4], Refs: refs, HasRemote: remote,
		})
		fields = fields[6:]
	}
	return commits, false, nil
}

func commitRefs(decorations string) ([]string, bool) {
	var branches, remotes, tags []string
	// Spaces are not valid in refnames. A comma alone, however, is valid.
	for ref := range strings.SplitSeq(decorations, ", ") {
		ref = strings.TrimPrefix(ref, "HEAD -> ")
		switch {
		case strings.HasPrefix(ref, "refs/heads/"):
			branches = append(branches, strings.TrimPrefix(ref, "refs/heads/"))
		case strings.HasPrefix(ref, "refs/remotes/") && !strings.HasSuffix(ref, "/HEAD"):
			remotes = append(remotes, strings.TrimPrefix(ref, "refs/remotes/"))
		case strings.HasPrefix(ref, "tag: refs/tags/"):
			tags = append(tags, strings.TrimPrefix(ref, "tag: refs/tags/"))
		}
	}
	return append(append(branches, remotes...), tags...), len(remotes) != 0
}

func commitID(id string) bool {
	// Only accept complete SHA-1 or SHA-256 object names, never options,
	// symbolic refs that can move, or revision expressions.
	return (len(id) == 40 || len(id) == 64) && strings.Trim(id, "0123456789abcdef") == ""
}

// CommitFiles compares one parent with the selected commit. A root commit
// has an empty parent and is compared against the empty tree.
func CommitFiles(ctx context.Context, root, hash, parent string) ([]Change, error) {
	if root == "" || !commitID(hash) || parent != "" && !commitID(parent) {
		return nil, errors.New(loc.GitInvalidCommit())
	}
	args := []string{"diff-tree", "-r", "-z", "--no-commit-id", "--relative", "--name-status",
		"--no-ext-diff", "--no-textconv", "--ignore-submodules=all", "--find-renames"}
	if parent == "" {
		args = append(args, "--root")
	} else {
		args = append(args, parent)
	}
	out, err := outputCommand(ctx, root, append(args, hash, "--", ".")...)
	if err != nil {
		return nil, err
	}
	var files []Change
	for data := string(out); data != ""; {
		status, rest, ok := strings.Cut(data, "\x00")
		if !ok || status == "" {
			return nil, errors.New(loc.GitParseCommitFilesFailed())
		}
		change := Change{Status: status[:1]}
		if change.Status == "R" || change.Status == "C" {
			change.OldPath, rest, _ = strings.Cut(rest, "\x00")
		}
		change.Path, data, _ = strings.Cut(rest, "\x00")
		if validPath(change.Path) && (change.OldPath == "" || validPath(change.OldPath)) {
			files = append(files, change)
		}
	}
	return files, nil
}

// CompareCommit reads both sides from the object database. Neither a
// checkout, an index update nor a local edit changes the comparison.
func CompareCommit(ctx context.Context, root, hash, parent string, ch Change) (before, after string, err error) {
	if root == "" || !commitID(hash) || parent != "" && !commitID(parent) || parent == "" && ch.Status != "A" {
		return "", "", errors.New(loc.GitInvalidCommit())
	}
	if !validPath(ch.Path) || ch.OldPath != "" && !validPath(ch.OldPath) {
		return "", "", errors.New(loc.GitInvalidPath())
	}
	if ch.Status != "A" {
		path := ch.Path
		if ch.OldPath != "" {
			path = ch.OldPath
		}
		before, err = blob(ctx, root, parent+":./"+path)
		if err != nil {
			return "", "", err
		}
	}
	if ch.Status != "D" {
		after, err = blob(ctx, root, hash+":./"+ch.Path)
	}
	return before, after, err
}

// CommitPreviewBytes reads the raw bytes for a non-text change in a commit:
// the commit's blob when present, or the parent's blob for a deletion.
func CommitPreviewBytes(ctx context.Context, root, hash, parent string, ch Change) ([]byte, error) {
	if root == "" || !commitID(hash) || parent != "" && !commitID(parent) || parent == "" && ch.Status != "A" {
		return nil, errors.New(loc.GitInvalidCommit())
	}
	if !validPath(ch.Path) || ch.OldPath != "" && !validPath(ch.OldPath) {
		return nil, errors.New(loc.GitInvalidPath())
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if ch.Status == "D" {
		path := ch.Path
		if ch.OldPath != "" {
			path = ch.OldPath
		}
		return blobBytes(ctx, root, parent+":./"+path, false)
	}
	return blobBytes(ctx, root, hash+":./"+ch.Path, false)
}

// ReadCommitDetails reads the commit message body and diff summary counts
// against parent. When parent is empty, Git compares against the first parent
// (or the empty tree for a root commit).
func ReadCommitDetails(ctx context.Context, root, hash, parent string) (CommitDetails, error) {
	if root == "" || !commitID(hash) || parent != "" && !commitID(parent) {
		return CommitDetails{}, errors.New(loc.GitInvalidCommit())
	}
	args := []string{"diff-tree", "-r", "-z", "--no-commit-id", "--numstat",
		"--no-ext-diff", "--no-textconv", "--ignore-submodules=all", "--find-renames"}
	if parent == "" {
		args = append(args, "--root", "-m", "--first-parent")
	} else {
		args = append(args, parent)
	}
	statOut, err := outputCommand(ctx, root, append(args, hash)...)
	if err != nil {
		return CommitDetails{}, err
	}
	files, insertions, deletions := parseNumstatZ(string(statOut))
	bodyOut, err := outputCommand(ctx, root, "log", "-1", "--no-patch", "--no-color",
		"--no-notes", "--no-show-signature", "--encoding=UTF-8", "--format=%b", hash)
	if err != nil {
		return CommitDetails{}, err
	}
	body := strings.TrimSpace(strings.ReplaceAll(string(bodyOut), "\r\n", "\n"))
	return CommitDetails{
		Body:       body,
		Files:      files,
		Insertions: insertions,
		Deletions:  deletions,
	}, nil
}

func parseNumstatZ(data string) (files, insertions, deletions int) {
	for data != "" {
		entry, rest, ok := strings.Cut(data, "\x00")
		if !ok {
			break
		}
		data = rest
		if entry == "" {
			continue
		}
		addStr, tail, ok := strings.Cut(entry, "\t")
		if !ok {
			continue
		}
		delStr, path, ok := strings.Cut(tail, "\t")
		if !ok {
			continue
		}
		if path == "" {
			// Under -z, rename/copy records emit an empty path after the second tab
			// followed by NUL-terminated old and new paths.
			_, data, _ = strings.Cut(data, "\x00")
			_, data, _ = strings.Cut(data, "\x00")
		}
		files++
		if addStr != "-" {
			if n, err := strconv.Atoi(addStr); err == nil && n > 0 {
				insertions += n
			}
		}
		if delStr != "-" {
			if n, err := strconv.Atoi(delStr); err == nil && n > 0 {
				deletions += n
			}
		}
	}
	return files, insertions, deletions
}

// ResolveRemoteCommitLink maps the repository's configured remotes and commit
// hash to a safe HTTPS commit URL on a recognized Git hosting provider.
func ResolveRemoteCommitLink(remotes []Remote, refs []string, hash string) RemoteCommitLink {
	if len(remotes) == 0 || !commitID(hash) {
		return RemoteCommitLink{}
	}
	tried := make(map[string]bool, len(remotes))
	tryName := func(name string) (RemoteCommitLink, bool) {
		if name == "" || tried[name] {
			return RemoteCommitLink{}, false
		}
		tried[name] = true
		for _, r := range remotes {
			if r.Name == name {
				if link := parseRemoteCommitURL(r.URL, hash); link.URL != "" {
					return link, true
				}
				return RemoteCommitLink{}, false
			}
		}
		return RemoteCommitLink{}, false
	}
	for _, ref := range refs {
		if name, _, ok := strings.Cut(ref, "/"); ok {
			if link, found := tryName(name); found {
				return link
			}
		}
	}
	if link, found := tryName("origin"); found {
		return link
	}
	for _, r := range remotes {
		if link, found := tryName(r.Name); found {
			return link
		}
	}
	return RemoteCommitLink{}
}

func parseRemoteCommitURL(rawURL, hash string) RemoteCommitLink {
	rawURL = strings.TrimSpace(rawURL)
	if rawURL == "" || strings.ContainsAny(rawURL, "\r\n") {
		return RemoteCommitLink{}
	}
	var rawHost, rawPath string
	switch {
	case strings.HasPrefix(rawURL, "https://"),
		strings.HasPrefix(rawURL, "http://"),
		strings.HasPrefix(rawURL, "ssh://"),
		strings.HasPrefix(rawURL, "git://"):
		u, err := url.Parse(rawURL)
		if err != nil || u.Host == "" {
			return RemoteCommitLink{}
		}
		rawHost, rawPath = u.Host, u.Path
	default:
		hostPart, pathPart, ok := strings.Cut(rawURL, ":")
		if !ok || hostPart == "" || filepath.VolumeName(rawURL) != "" ||
			strings.ContainsAny(hostPart, "/\\") ||
			strings.HasPrefix(pathPart, ":") || strings.HasPrefix(pathPart, "//") {
			return RemoteCommitLink{}
		}
		if _, afterAt, hasAt := strings.Cut(hostPart, "@"); hasAt {
			hostPart = afterAt
		}
		rawHost, rawPath = hostPart, pathPart
	}
	host := strings.ToLower(strings.TrimSpace(rawHost))
	if h, _, err := net.SplitHostPort(host); err == nil {
		host = h
	}
	if host == "" || strings.ContainsAny(host, "/\\@ \t") {
		return RemoteCommitLink{}
	}
	cleaned := strings.Trim(rawPath, "/")
	cleaned = strings.TrimSuffix(cleaned, ".git")
	cleaned = strings.Trim(cleaned, "/")
	if cleaned == "" {
		return RemoteCommitLink{}
	}
	parts := strings.Split(cleaned, "/")
	escaped := make([]string, 0, len(parts))
	for _, part := range parts {
		if part == "" || part == "." || part == ".." || strings.ContainsAny(part, " \t\r\n") {
			return RemoteCommitLink{}
		}
		escaped = append(escaped, url.PathEscape(part))
	}
	if len(escaped) < 2 {
		return RemoteCommitLink{}
	}
	repoPath := strings.Join(escaped, "/")
	switch {
	case host == "github.com":
		if len(escaped) != 2 {
			return RemoteCommitLink{}
		}
		return RemoteCommitLink{Provider: "GitHub", URL: "https://github.com/" + repoPath + "/commit/" + hash}
	case host == "gitlab.com" || strings.HasPrefix(host, "gitlab."):
		return RemoteCommitLink{Provider: "GitLab", URL: "https://" + host + "/" + repoPath + "/-/commit/" + hash}
	case host == "gitee.com":
		if len(escaped) != 2 {
			return RemoteCommitLink{}
		}
		return RemoteCommitLink{Provider: "Gitee", URL: "https://gitee.com/" + repoPath + "/commit/" + hash}
	case host == "bitbucket.org":
		if len(escaped) != 2 {
			return RemoteCommitLink{}
		}
		return RemoteCommitLink{Provider: "Bitbucket", URL: "https://bitbucket.org/" + repoPath + "/commits/" + hash}
	case host == "codeberg.org":
		if len(escaped) != 2 {
			return RemoteCommitLink{}
		}
		return RemoteCommitLink{Provider: "Codeberg", URL: "https://codeberg.org/" + repoPath + "/commit/" + hash}
	default:
		return RemoteCommitLink{}
	}
}
