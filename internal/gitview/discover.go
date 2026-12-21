package gitview

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"

	"mte/internal/pathutil"
)

// Repository identifies a selectable working directory. Parent names another
// visible entry. Path retains the workspace's scope if it is a subdirectory.
type Repository struct {
	Path, Parent, Branch, Tag, Hash string
	Worktree, Submodule, Detached   bool
}

// DetachedHead reports the commit and, when available, an exact tag rather
// than a description based on an older ancestor.
func DetachedHead(ctx context.Context, root string) (hash, tag string) {
	out, err := command(ctx, root, "rev-parse", "--verify", "HEAD").Output()
	if err != nil {
		return "", ""
	}
	hash = gitLines(out)
	return hash, exactTag(ctx, root, hash)
}

func exactTag(ctx context.Context, root, hash string) string {
	if !commitID(hash) {
		return ""
	}
	out, err := command(ctx, root, "describe", "--tags", "--exact-match", hash).Output()
	if err != nil {
		return ""
	}
	return gitLines(out)
}

// Discover only scans the open folder, not the contents of linked worktrees
// outside it. Ordinary directories never need a Git process.
func Discover(ctx context.Context, workspace string) ([]Repository, error) {
	if workspace == "" {
		return nil, ErrNotRepository
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	workspace, err := filepath.Abs(workspace)
	if err != nil {
		return nil, err
	}
	workspace = pathutil.Spelling(workspace)
	physical, err := filepath.EvalSymlinks(workspace)
	if err != nil {
		return nil, err
	}
	candidates, err := repositoryCandidates(ctx, workspace)
	if err != nil {
		return nil, err
	}
	ignored, err := ignoredRepositories(ctx, candidates)
	if err != nil {
		return nil, err
	}
	var repos []Repository
	seen := make(map[string]bool)
	for _, dir := range candidates {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if seen[dir] || ignored[dir] {
			continue
		}
		prefix, err := worktreePrefix(ctx, dir)
		if err != nil || dir != workspace && prefix != "" {
			// Invalid or incomplete nested .git entries must not mask a
			// working sibling or be treated as their enclosing repository.
			if dir == workspace && !errors.Is(err, ErrNotRepository) {
				return nil, err
			}
			continue
		}
		out, err := command(ctx, dir, "worktree", "list", "--porcelain", "-z").Output()
		if err != nil {
			if dir == workspace {
				return nil, err
			}
			continue
		}
		entries := parseWorktrees(out)
		if len(entries) == 0 {
			continue
		}
		rel, _ := filepath.Rel(workspace, dir)
		top := filepath.Join(physical, rel)
		for range strings.Count(prefix, "/") {
			top = filepath.Dir(top)
		}
		// Git reports an absorbed submodule's administrative directory
		// for the first worktree. Its real checkout is the scanned path.
		current := 0
		for i, entry := range entries {
			if pathutil.Same(entry.Path, top) {
				current = i
				break
			}
		}
		repo := entries[current]
		repo.Path = dir
		for parent := dir; parent != workspace; {
			parent = filepath.Dir(parent)
			if seen[parent] {
				repo.Parent = parent
				break
			}
		}
		if dir != workspace || hasGitFile(dir) {
			super, _ := command(ctx, dir, "rev-parse", "--show-superproject-working-tree").Output()
			repo.Submodule = len(super) != 0
		}
		if repo.Detached {
			repo.Tag = exactTag(ctx, dir, repo.Hash)
		}
		repos = append(repos, repo)
		seen[dir] = true
		if len(entries) == 1 {
			continue
		}
		common := commonGitDir(ctx, dir)
		for i, entry := range entries {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			if i == current || common == "" || !filepath.IsAbs(entry.Path) {
				continue
			}
			entry.Path = checkoutSpelling(workspace, physical, entry.Path)
			// Registered worktrees may be in directories skipped by the
			// filesystem walk. Only Git's ignore rules should hide those.
			if _, checked := ignored[entry.Path]; !checked {
				if err := checkLinkedIgnore(ctx, workspace, entry.Path, ignored); err != nil {
					return nil, err
				}
			}
			if ignored[entry.Path] || seen[entry.Path] || !IsCheckoutRoot(ctx, entry.Path) || !pathutil.Same(common, commonGitDir(ctx, entry.Path)) {
				continue
			}
			entry.Parent = dir
			if entry.Detached {
				entry.Tag = exactTag(ctx, dir, entry.Hash)
			}
			repos = append(repos, entry)
			seen[entry.Path] = true
		}
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return repos, nil
}

// Git resolves /var to /private/var on macOS. Prefer the workspace's route
// when it addresses the same checkout, including a sibling worktree.
func checkoutSpelling(workspace, physical, dir string) string {
	rel, err := filepath.Rel(physical, dir)
	if err == nil {
		candidate := filepath.Join(workspace, rel)
		actual, err := filepath.EvalSymlinks(candidate)
		if err == nil && pathutil.Same(actual, dir) {
			return candidate
		}
	}
	return dir
}

func repositoryCandidates(ctx context.Context, workspace string) ([]string, error) {
	base, err := os.OpenRoot(workspace)
	if err != nil {
		return nil, err
	}
	defer base.Close()

	candidates := []string{workspace}
	err = fs.WalkDir(base.FS(), ".", func(path string, e fs.DirEntry, walkErr error) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		if path == "." {
			return walkErr
		}
		if walkErr != nil || e.Type()&fs.ModeSymlink != 0 {
			return nil
		}
		if strings.EqualFold(e.Name(), ".git") {
			if dir := filepath.Dir(filepath.FromSlash(path)); dir != "." && (e.IsDir() || e.Type().IsRegular()) {
				candidates = append(candidates, filepath.Join(workspace, dir))
			}
			if e.IsDir() {
				return fs.SkipDir
			}
		}
		if e.IsDir() {
			switch e.Name() {
			case "node_modules", ".venv", "__pycache__", ".next", "build", "dist", "target", "out":
				return fs.SkipDir
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	slices.Sort(candidates)
	return candidates, nil
}

// Ask Git once per enclosing repository, not once per directory. Check
// immediate children only: Git rejects paths inside a tracked submodule,
// and each nested checkout has its own ignore rules and index.
func ignoredRepositories(ctx context.Context, candidates []string) (map[string]bool, error) {
	// Candidates are sorted with the explicitly opened workspace first.
	workspace := candidates[0]
	children := make(map[string][]string, len(candidates))
	for _, dir := range candidates {
		for parent := dir; parent != workspace; {
			parent = filepath.Dir(parent)
			if _, found := children[parent]; found {
				children[parent] = append(children[parent], dir)
				break
			}
		}
		children[dir] = nil
	}
	ignored := make(map[string]bool, len(candidates))
	for _, dir := range candidates {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if ignored[dir] {
			for _, child := range children[dir] {
				ignored[child] = true
			}
			continue
		}
		ignored[dir] = false
		if len(children[dir]) == 0 {
			continue
		}
		if err := checkIgnored(ctx, dir, children[dir], ignored); err != nil {
			return nil, err
		}
	}
	return ignored, nil
}

func checkLinkedIgnore(ctx context.Context, workspace, path string, ignored map[string]bool) error {
	ignored[path] = false
	rel, err := filepath.Rel(workspace, path)
	if err != nil || !filepath.IsLocal(rel) {
		return nil
	}
	for dir := filepath.Dir(rel); dir != "."; dir = filepath.Dir(dir) {
		if ignored[filepath.Join(workspace, dir)] {
			ignored[path] = true
			return nil
		}
	}
	// Start outside the checkout so Git consults the enclosing repository.
	return checkIgnored(ctx, filepath.Dir(path), []string{path}, ignored)
}

func checkIgnored(ctx context.Context, dir string, children []string, ignored map[string]bool) error {
	if _, err := worktreePrefix(ctx, dir); err != nil {
		return ctx.Err() // A plain workspace may contain several independent roots.
	}
	var input strings.Builder
	for _, child := range children {
		rel, err := filepath.Rel(dir, child)
		if err != nil {
			return err
		}
		input.WriteString("./") // A leading colon must not introduce pathspec magic.
		input.WriteString(filepath.ToSlash(rel))
		input.WriteByte(0)
	}
	// Keep index checks enabled: tracked submodules are not ignored.
	cmd := command(ctx, dir, "check-ignore", "-z", "--stdin")
	cmd.Stdin = strings.NewReader(input.String())
	out, err := cmd.Output()
	var exit *exec.ExitError
	if err != nil && !(errors.As(err, &exit) && exit.ExitCode() == 1) {
		return err
	}
	for rel := range strings.SplitSeq(string(out), "\x00") {
		if rel != "" {
			ignored[filepath.Join(dir, filepath.FromSlash(rel))] = true
		}
	}
	return nil
}

func hasGitFile(dir string) bool {
	info, err := os.Lstat(filepath.Join(dir, ".git"))
	return err == nil && info.Mode().IsRegular()
}

// MaybeRepository reports whether dir or an ancestor contains a .git directory
// or gitdir file, without spawning a Git process.
func MaybeRepository(dir string) bool {
	if dir == "" {
		return false
	}
	dir = filepath.Clean(dir)
	for {
		info, err := os.Lstat(filepath.Join(dir, ".git"))
		if err == nil && (info.IsDir() || info.Mode().IsRegular()) {
			return true
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return false
		}
		dir = parent
	}
}

// IsCheckoutRoot rejects a vanished or invalid nested checkout even if Git
// can now discover its parent repository by searching upward.
func IsCheckoutRoot(ctx context.Context, dir string) bool {
	info, err := os.Lstat(dir)
	if err != nil || !info.IsDir() {
		return false
	}
	marker, err := os.Lstat(filepath.Join(dir, ".git"))
	if err != nil || !marker.IsDir() && !marker.Mode().IsRegular() {
		return false
	}
	prefix, err := worktreePrefix(ctx, dir)
	return err == nil && prefix == ""
}

func commonGitDir(ctx context.Context, dir string) string {
	out, err := command(ctx, dir, "rev-parse", "--path-format=absolute", "--git-common-dir").Output()
	if err != nil {
		return ""
	}
	return filepath.Clean(filepath.FromSlash(strings.TrimSuffix(strings.TrimSuffix(string(out), "\n"), "\r")))
}

// In -z porcelain the path can contain spaces, tabs and newlines. A blank
// record separates worktrees. The main checkout (or bare repository) is first.
func parseWorktrees(data []byte) []Repository {
	var entries []Repository
	linked := false
	for block := range strings.SplitSeq(string(data), "\x00\x00") {
		r := Repository{Worktree: linked}
		linked = true
		skip := false
		for field := range strings.SplitSeq(block, "\x00") {
			key, value, _ := strings.Cut(field, " ")
			switch key {
			case "worktree":
				r.Path = filepath.Clean(filepath.FromSlash(value))
			case "HEAD":
				if strings.Trim(value, "0") != "" {
					r.Hash = value
				}
			case "branch":
				r.Branch = strings.TrimPrefix(value, "refs/heads/")
			case "detached":
				r.Detached = true
			case "bare", "prunable":
				skip = true
			}
		}
		if !skip && r.Path != "" {
			entries = append(entries, r)
		}
	}
	return entries
}
