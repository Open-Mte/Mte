package gitview

import (
	"context"
	"os"
	"path/filepath"
)

// IgnoredPaths returns the ignored entries among the supplied workspace-relative
// paths. It only checks ancestors of listed entries, never walks the workspace.
func IgnoredPaths(ctx context.Context, root string, paths []string) (map[string]bool, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	// Check a checkout directory against its parent index, but its children
	// against its own. Git rejects paths inside a submodule in the parent.
	owners := map[string]string{".": root}
	var owner func(string) string
	owner = func(dir string) string {
		if repo, ok := owners[dir]; ok {
			return repo
		}
		repo := filepath.Join(root, dir)
		marker, err := os.Lstat(filepath.Join(repo, ".git"))
		if err != nil || !marker.IsDir() && !marker.Mode().IsRegular() {
			repo = owner(filepath.Dir(dir))
		}
		owners[dir] = repo
		return repo
	}
	batches := make(map[string][]string)
	for _, path := range paths {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if !validPath(filepath.ToSlash(path)) {
			continue
		}
		repo := owner(filepath.Dir(path))
		batches[repo] = append(batches[repo], filepath.Join(root, path))
	}
	matches := make(map[string]bool)
	for repo, batch := range batches {
		if err := checkIgnored(ctx, repo, batch, matches); err != nil {
			return nil, err
		}
	}
	ignored := make(map[string]bool, len(matches))
	for path := range matches {
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return nil, err
		}
		ignored[rel] = true
	}
	return ignored, ctx.Err()
}
