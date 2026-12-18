package workspace

import (
	"path/filepath"
	"strings"
)

// Exclusions is an immutable, ordered set of visibility rules. A non-nil
// empty set disables the optional exclusions, including the search defaults.
type Exclusions struct {
	rules         []exclusion
	hasExceptions bool
}

type exclusion struct {
	glob               searchGlob
	include, directory bool
}

// CompileExclusions validates one glob per entry. A leading ! re-includes
// a path. A rule that matches a directory also applies to its descendants.
func CompileExclusions(patterns []string) (*Exclusions, error) {
	e := &Exclusions{}
	for _, raw := range patterns {
		item, include := strings.CutPrefix(strings.TrimSpace(raw), "!")
		g, directory, err := parseGlob(item)
		if err != nil {
			return nil, err
		}
		if g[len(g)-1] != "**" {
			g = append(g, "**")
		}
		e.hasExceptions = e.hasExceptions || include
		e.rules = append(e.rules, exclusion{g, include, directory})
	}
	return e, nil
}

// Hidden reports whether the workspace-relative path should be skipped. A
// hidden directory is safe to prune. Directory entries on the way to an
// exception stay visible, while unrelated siblings remain excluded.
func (e *Exclusions) Hidden(rel string, dir bool) bool {
	if rel == "" || rel == "." {
		return false
	}
	if !validPath(rel) {
		return true
	}
	parts := strings.Split(filepath.ToSlash(rel), "/")
	for _, part := range parts {
		if strings.EqualFold(part, ".git") {
			return true
		}
	}
	if e == nil {
		return false
	}
	// A direct lookup (such as a recent path or an open editor) must not
	// reveal a file that traversal would never reach through its parents.
	if e.hasExceptions {
		for n := 1; n < len(parts); n++ {
			if e.hidden(parts[:n], true) {
				return true
			}
		}
	}
	return e.hidden(parts, dir)
}

func (e *Exclusions) hidden(parts []string, dir bool) bool {
	// Last match wins. A trailing slash can match a directory or a file's
	// ancestor, never the file itself.
	for i := len(e.rules) - 1; i >= 0; i-- {
		r := e.rules[i]
		path := parts
		if r.directory && !dir {
			if len(path) == 1 {
				continue
			}
			path = path[:len(path)-1]
		}
		match, prefix := r.glob.match(path)
		if match || r.include && dir && prefix {
			return !r.include
		}
	}
	return false
}
