package workspace

import (
	"context"
	"fmt"
	"io/fs"
	"path"
	"path/filepath"
	"slices"
	"strings"
)

// Each pattern is a sequence of path components. A standalone ** matches
// zero or more components; all others follow path.Match.
type searchGlob []string

// parseGlob validates one pattern and normalizes paths for both the settings
// list and the comma-separated search fields. Only the latter split on commas.
func parseGlob(raw string) (searchGlob, bool, error) {
	item := strings.ReplaceAll(strings.TrimSpace(raw), "\\", "/")
	dir := strings.HasSuffix(item, "/")
	item = strings.TrimSuffix(item, "/")
	anchored := strings.Contains(item, "/")
	item = strings.TrimPrefix(strings.TrimPrefix(item, "./"), "/")
	if !fs.ValidPath(item) || item == "." || strings.ContainsRune(item, 0) {
		return nil, false, fmt.Errorf("%w: %s", ErrSearchGlob, raw)
	}
	parts := strings.Split(item, "/")
	for _, part := range parts {
		if _, err := path.Match(part, ""); err != nil {
			return nil, false, fmt.Errorf("%w: %s", ErrSearchGlob, raw)
		}
	}
	// A bare name applies at any depth.
	if !anchored {
		parts = append([]string{"**"}, parts...)
	}
	return parts, dir, nil
}

func parseGlobs(value string) ([]searchGlob, error) {
	var out []searchGlob
	for raw := range strings.SplitSeq(value, ",") {
		item := strings.TrimSpace(raw)
		if item == "" {
			continue
		}
		parts, dir, err := parseGlob(item)
		if err != nil {
			return nil, err
		}
		// A literal path can also designate a directory and its descendants.
		if dir {
			parts = append(parts, "*", "**")
		} else if !strings.ContainsAny(parts[len(parts)-1], "*?[") {
			parts = append(parts, "**")
		}
		out = append(out, parts)
	}
	return out, nil
}

// A prefix must have matched at least one component beyond a leading **.
// Otherwise !**/keep.js would force the traversal of every hidden subtree.
func (g searchGlob) match(parts []string) (matched, prefix bool) {
	// Retry only the most recent globstar, avoiding exponential recursion.
	i, j, star, retry := 0, 0, -1, 0
	prefixAtStar := false
	for j < len(parts) {
		if i < len(g) {
			if g[i] == "**" {
				star, retry = i, j
				prefixAtStar = prefix
				i++
				continue
			}
			if ok, _ := path.Match(g[i], parts[j]); ok {
				prefix = true
				i++
				j++
				continue
			}
		}
		if star < 0 {
			return false, false
		}
		retry++
		prefix = prefixAtStar
		i, j = star+1, retry
	}
	for i < len(g) && g[i] == "**" {
		i++
	}
	return i == len(g), prefix
}

type searchFilter struct{ include, exclude []searchGlob }

func compileFilter(opts SearchOptions) (searchFilter, error) {
	include, err := parseGlobs(opts.Include)
	if err != nil {
		return searchFilter{}, err
	}
	exclude, err := parseGlobs(opts.Exclude)
	return searchFilter{include, exclude}, err
}

func (f searchFilter) matches(name string) bool {
	if len(f.include)+len(f.exclude) == 0 {
		return true
	}
	parts := strings.Split(name, "/")
	matches := func(g searchGlob) bool { ok, _ := g.match(parts); return ok }
	return (len(f.include) == 0 || slices.ContainsFunc(f.include, matches)) && !slices.ContainsFunc(f.exclude, matches)
}

// Open-file search uses the supplied snapshots even if a file was deleted
// on disk. Keep outside-workspace paths and ignored subtrees out of scope.
func walkBuffers(ctx context.Context, buffers map[string]func() string, rules *Exclusions, visit func(string, func() string) error) error {
	var names []string
	for name, snapshot := range buffers {
		if err := ctx.Err(); err != nil {
			return err
		}
		if snapshot == nil || name == "" || name == "." || rules.Hidden(name, false) {
			continue
		}
		if rules == nil {
			parts := strings.Split(filepath.ToSlash(name), "/")
			if slices.ContainsFunc(parts[:len(parts)-1], ignoredDir) {
				continue
			}
		}
		names = append(names, name)
	}
	slices.Sort(names)
	for _, name := range names {
		if err := ctx.Err(); err != nil {
			return err
		}
		if err := visit(filepath.ToSlash(name), buffers[name]); err != nil {
			if err == fs.SkipAll {
				return nil
			}
			return err
		}
	}
	return ctx.Err()
}
