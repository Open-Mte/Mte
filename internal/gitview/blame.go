package gitview

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"mte/internal/loc"
)

// BlameCommit holds commit metadata shared by all lines attributed to a commit.
type BlameCommit struct {
	Hash         string
	Author       string
	Email        string
	Date         time.Time
	Subject      string
	Filename     string
	PreviousHash string
	PreviousPath string
}

// BlameResult stores 0-based line blame entries for a file snapshot.
// Uncommitted lines have a nil entry.
type BlameResult struct {
	Lines []*BlameCommit
}

// CommitAt returns the commit for zero-based line, or nil if uncommitted or out of range.
func (r *BlameResult) CommitAt(line int) *BlameCommit {
	if r == nil || line < 0 || line >= len(r.Lines) {
		return nil
	}
	return r.Lines[line]
}

// BlameTarget locates the innermost enclosing Git checkout directory for filePath
// and returns that checkout root along with the slash-separated relative path.
func BlameTarget(filePath string) (root, rel string, ok bool) {
	if filePath == "" {
		return "", "", false
	}
	clean := filepath.Clean(filePath)
	dir := filepath.Dir(clean)
	for {
		info, err := os.Lstat(filepath.Join(dir, ".git"))
		if err == nil && (info.IsDir() || info.Mode().IsRegular()) {
			r, err := filepath.Rel(dir, clean)
			if err != nil || !filepath.IsLocal(r) {
				return "", "", false
			}
			slash := filepath.ToSlash(r)
			if !validPath(slash) {
				return "", "", false
			}
			return dir, slash, true
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return "", "", false
		}
		dir = parent
	}
}

// Blame runs git blame against HEAD for path using content as the virtual
// working-tree text. Lines modified or added relative to HEAD are returned as nil.
func Blame(ctx context.Context, root, path, content string) (*BlameResult, error) {
	if root == "" {
		return nil, ErrNotRepository
	}
	if !validPath(path) {
		return nil, errors.New(loc.GitInvalidPath())
	}
	if content == "" {
		return &BlameResult{}, nil
	}
	if !CanCompareLines(len(content), strings.Count(content, "\n")+1) {
		return nil, errors.New(loc.GitLineDiffTooLarge())
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	prefix, err := worktreePrefix(ctx, root)
	if err != nil {
		return nil, err
	}
	args, err := filterArgs(ctx, root)
	if err != nil {
		return nil, err
	}
	args = append(args, "-c", "core.quotePath=false", "--literal-pathspecs", "blame", "--porcelain", "--encoding=UTF-8", "--contents", "-", "--", path)
	start := time.Now()
	cmd := command(ctx, root, args...)
	cmd.Stdin = strings.NewReader(content)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	outPipe, err := cmd.StdoutPipe()
	if err != nil {
		observe(ctx, root, args, start, err)
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		observe(ctx, root, args, start, err)
		return nil, err
	}
	const maxBlameOutput = 32 << 20
	raw, readErr := io.ReadAll(io.LimitReader(outPipe, maxBlameOutput+1))
	outPipe.Close()
	waitErr := cmd.Wait()
	if readErr != nil {
		observe(ctx, root, args, start, readErr)
		return nil, readErr
	}
	if len(raw) > maxBlameOutput {
		observe(ctx, root, args, start, errTooLarge)
		return nil, errTooLarge
	}
	observe(ctx, root, args, start, waitErr)
	if waitErr != nil {
		return nil, waitErr
	}
	return parseBlamePorcelain(string(raw), prefix), nil
}

func isUncommittedHash(hash string) bool {
	return len(hash) > 0 && strings.Trim(hash, "0") == ""
}

func relativeToRoot(repoPath, prefix string) string {
	if repoPath == "" {
		return ""
	}
	rel, ok := strings.CutPrefix(repoPath, prefix)
	if !ok || !validPath(rel) {
		return ""
	}
	return rel
}

func unquoteGitPath(s string) string {
	if len(s) >= 2 && s[0] == '"' && s[len(s)-1] == '"' {
		if u, err := strconv.Unquote(s); err == nil {
			return u
		}
	}
	return s
}

func parseBlamePorcelain(out, prefix string) *BlameResult {
	result := &BlameResult{}
	if out == "" {
		return result
	}
	commits := make(map[string]*BlameCommit)
	var current *BlameCommit
	finalLine := 0
	uncommitted := false

	for len(out) > 0 {
		var line string
		line, out, _ = strings.Cut(out, "\n")
		line = strings.TrimSuffix(line, "\r")

		if strings.HasPrefix(line, "\t") {
			if finalLine > 0 {
				if finalLine > len(result.Lines) {
					grown := make([]*BlameCommit, finalLine)
					copy(grown, result.Lines)
					result.Lines = grown
				}
				if !uncommitted {
					result.Lines[finalLine-1] = current
				}
			}
			current = nil
			finalLine = 0
			uncommitted = false
			continue
		}

		if finalLine == 0 {
			fields := strings.Fields(line)
			if len(fields) < 3 || !commitID(fields[0]) {
				continue
			}
			n, err := strconv.Atoi(fields[2])
			if err != nil || n <= 0 {
				continue
			}
			hash := fields[0]
			finalLine = n
			if isUncommittedHash(hash) {
				uncommitted = true
				current = nil
				continue
			}
			uncommitted = false
			c, ok := commits[hash]
			if !ok {
				c = &BlameCommit{Hash: hash}
				commits[hash] = c
			}
			current = c
			continue
		}

		if current == nil {
			continue
		}
		key, val, ok := strings.Cut(line, " ")
		if !ok {
			continue
		}
		switch key {
		case "author":
			if current.Author == "" {
				current.Author = val
			}
		case "author-mail":
			if current.Email == "" {
				current.Email = strings.TrimSuffix(strings.TrimPrefix(val, "<"), ">")
			}
		case "author-time":
			if current.Date.IsZero() {
				if sec, err := strconv.ParseInt(val, 10, 64); err == nil {
					current.Date = time.Unix(sec, 0)
				}
			}
		case "summary":
			if current.Subject == "" {
				current.Subject = val
			}
		case "filename":
			if current.Filename == "" {
				current.Filename = relativeToRoot(unquoteGitPath(val), prefix)
			}
		case "previous":
			if current.PreviousHash == "" {
				if prevHash, prevPath, ok := strings.Cut(val, " "); ok && commitID(prevHash) {
					current.PreviousHash = prevHash
					current.PreviousPath = relativeToRoot(unquoteGitPath(prevPath), prefix)
				}
			}
		}
	}
	return result
}
