// Package workspace enumerates and searches files relative to an open folder.
package workspace

import (
	"bytes"
	"context"
	"crypto/sha256"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

type Entry struct {
	Path string
	Dir  bool
}

// List reads one level of the tree. An empty dir selects the workspace root.
func List(root, dir string) ([]Entry, error) {
	return ListFiltered(root, dir, nil)
}

// ListFiltered lists the visible entries in one workspace directory.
// With no rules the explorer keeps its usual ordering and visibility.
func ListFiltered(root, dir string, rules *Exclusions) ([]Entry, error) {
	r, err := os.OpenRoot(root)
	if err != nil {
		return nil, err
	}
	defer r.Close()
	if dir == "" {
		dir = "."
	}
	if err := checkDir(r, dir, nil); err != nil {
		return nil, err
	}
	if rules != nil && rules.Hidden(dir, true) {
		return nil, nil
	}
	items, err := fs.ReadDir(r.FS(), filepath.ToSlash(dir))
	if err != nil {
		return nil, err
	}
	// Keep ReadDir's lexical order within each group.
	entries := make([]Entry, 0, len(items))
	for _, dirs := range []bool{true, false} {
		for _, item := range items {
			if item.IsDir() != dirs || !visible(item) {
				continue
			}
			rel := filepath.Join(dir, item.Name())
			if rules == nil || !rules.Hidden(rel, dirs) {
				entries = append(entries, Entry{Path: rel, Dir: dirs})
			}
		}
	}
	return entries, nil
}

func visible(item fs.DirEntry) bool {
	return !strings.EqualFold(item.Name(), ".git") && (item.IsDir() || item.Type().IsRegular())
}

type Match struct {
	Path string
	// Line is zero for path matches. Text matches use one-based lines and byte columns.
	Line, Column int
	Text         string
}

// ContentMatch locates a single occurrence. Line, Column (UTF-8 bytes) and
// DisplayColumn (characters) are one-based. Text[Start:End] is the part of
// the occurrence visible in the preview, with zero-based byte offsets.
// Length is its full byte length in the source, even for a clipped preview.
type ContentMatch struct {
	Path, Text                  string
	Line, Column, DisplayColumn int
	Start, End                  int
	Length                      int
	// Include the unabridged source in the identity of replaceable hits.
	// Quick Open doesn't need this work.
	snapshot [sha256.Size]byte
}

var searchIgnoredDirs = [...]string{"node_modules", "vendor", ".venv", "__pycache__", "dist", "build", "target", "out", ".next"}

func ignoredDir(name string) bool { return slices.Contains(searchIgnoredDirs[:], name) }

// DefaultSearchExclusions returns a fresh copy of the default search globs.
func DefaultSearchExclusions() []string {
	patterns := make([]string, len(searchIgnoredDirs))
	for i, name := range searchIgnoredDirs {
		patterns[i] = "**/" + name
		if name != "node_modules" { // Also part of the explorer defaults.
			patterns[i] += "/"
		}
	}
	return patterns
}

// walkFiles shares the same traversal and exclusion rules across searches.
// The callback receives slash-separated paths relative to the root.
func walkFiles(ctx context.Context, r *os.Root, rules *Exclusions, visit func(string) error) error {
	return walkFilesIn(ctx, r, ".", rules, visit)
}

func walkFilesIn(ctx context.Context, r *os.Root, start string, rules *Exclusions, visit func(string) error) error {
	return fs.WalkDir(r.FS(), start, func(path string, item fs.DirEntry, walkErr error) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		if path == start {
			return walkErr
		}
		if walkErr != nil {
			return nil
		}
		// WalkDir reaches a child only after its parents passed these checks.
		hidden := item.IsDir() && ignoredDir(item.Name())
		if rules != nil {
			hidden = rules.hidden(strings.Split(path, "/"), item.IsDir())
		}
		if !visible(item) || hidden {
			if item.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		if item.IsDir() {
			return nil
		}
		return visit(path)
	})
}

const (
	maxBytes       = 8 << 20
	MaxSearchBytes = maxBytes
)

type searchMode int

const (
	searchPaths searchMode = iota
	searchLines
	searchOccurrences
	searchReplaceable
)

// Search matches a case-insensitive literal in relative paths or file contents.
// For content searches, buffers can supply editor snapshots by relative path.
// Unreadable descendants are skipped. Truncation means another match was found.
func Search(ctx context.Context, root, query string, content bool, limit int, buffers map[string]func() string) (matches []Match, truncated bool, err error) {
	mode := searchPaths
	if content {
		mode = searchLines
	}
	truncated, err = search(ctx, root, query, mode, SearchOptions{}, limit, buffers, func(m ContentMatch) {
		matches = append(matches, Match{Path: m.Path, Line: m.Line, Column: m.Column, Text: m.Text})
	})
	return
}

// SearchContent returns each non-overlapping occurrence in file order,
// including multiple matches on one line. It uses the same files as Search.
func SearchContent(ctx context.Context, root, query string, limit int, buffers map[string]func() string) ([]ContentMatch, bool, error) {
	return SearchContentFiltered(ctx, root, query, limit, buffers, nil)
}

// SearchPathsFiltered finds paths with the same literal matching as Search.
func SearchPathsFiltered(ctx context.Context, root, query string, limit int, rules *Exclusions) ([]ContentMatch, bool, error) {
	return searchMatches(ctx, root, query, searchPaths, SearchOptions{Exclusions: rules}, limit, nil)
}

// SearchContentFiltered applies workspace exclusions to Quick Open's text search.
func SearchContentFiltered(ctx context.Context, root, query string, limit int, buffers map[string]func() string, rules *Exclusions) ([]ContentMatch, bool, error) {
	return searchMatches(ctx, root, query, searchOccurrences, SearchOptions{Exclusions: rules}, limit, buffers)
}

// SearchWithOptions searches content in workspace order, applying path filters
// before reading a file or requesting its editor snapshot. Each hit carries a
// snapshot fingerprint for comparison with ReplacementEdits.
func SearchWithOptions(ctx context.Context, root, query string, opts SearchOptions, limit int, buffers map[string]func() string) ([]ContentMatch, bool, error) {
	return searchMatches(ctx, root, query, searchReplaceable, opts, limit, buffers)
}

func searchMatches(ctx context.Context, root, query string, mode searchMode, opts SearchOptions, limit int, buffers map[string]func() string) (matches []ContentMatch, truncated bool, err error) {
	truncated, err = search(ctx, root, query, mode, opts, limit, buffers, func(m ContentMatch) {
		matches = append(matches, m)
	})
	return
}

func search(ctx context.Context, root, query string, mode searchMode, opts SearchOptions, limit int, buffers map[string]func() string, emit func(ContentMatch)) (bool, error) {
	if err := ctx.Err(); err != nil || (mode != searchPaths && query == "") {
		return false, err
	}
	if mode == searchPaths {
		query = filepath.ToSlash(query)
	}
	pattern, err := compileSearch(query, opts)
	if err != nil {
		return false, err
	}
	filter, err := compileFilter(opts)
	if err != nil {
		return false, err
	}
	start := "."
	if dir := opts.Folder; dir != "" && dir != "." {
		if !validPath(dir) {
			return false, fs.ErrInvalid
		}
		start = filepath.ToSlash(dir)
		// Starting at a subtree must respect the rules that would have
		// pruned any of its ancestors on a walk from the workspace root.
		if opts.Exclusions.Hidden(dir, true) || opts.Exclusions == nil && slices.ContainsFunc(strings.Split(start, "/"), ignoredDir) {
			return false, nil
		}
	}
	var r *os.Root
	if !opts.OpenFilesOnly {
		r, err = os.OpenRoot(root)
		if err != nil {
			return false, err
		}
		defer r.Close()
		if start != "." {
			if err := checkDir(r, opts.Folder, nil); err != nil {
				return false, err
			}
		}
	}
	truncated := false
	add := func(m ContentMatch) error {
		if limit <= 0 {
			truncated = true
			return fs.SkipAll
		}
		emit(m)
		limit--
		return nil
	}
	var buf []byte
	visit := func(path string, snapshot func() string) error {
		if start != "." && !strings.HasPrefix(path, start+"/") || !filter.matches(path) {
			return nil
		}
		name := filepath.FromSlash(path)
		if mode == searchPaths {
			if pattern.re.MatchString(path) {
				return add(ContentMatch{Path: name})
			}
			return nil
		}
		var rest []byte
		if snapshot != nil {
			text := snapshot()
			if err := ctx.Err(); err != nil {
				return err
			}
			if len(text) > maxBytes || strings.IndexByte(text, 0) >= 0 || !utf8.ValidString(text) {
				return nil
			}
			// The editor already removed the file BOM. A leading U+FEFF
			// here is text and counts towards the cursor's byte offset.
			rest = []byte(text)
		} else {
			var ok bool
			buf, ok = readText(r, name, buf)
			if !ok {
				return nil
			}
			rest = bytes.TrimPrefix(buf, []byte("\xef\xbb\xbf"))
		}
		return pattern.scan(ctx, rest, mode, false, func(m ContentMatch, _ int, _ []byte, _ []int) error {
			m.Path = name
			return add(m)
		})
	}
	if opts.OpenFilesOnly {
		err = walkBuffers(ctx, buffers, opts.Exclusions, visit)
	} else {
		err = walkFilesIn(ctx, r, start, opts.Exclusions, func(path string) error {
			return visit(path, buffers[filepath.FromSlash(path)])
		})
	}
	return truncated, err
}

// CR, LF and CRLF each count as one line break.
func splitLine(text []byte) (line, rest []byte) {
	i := bytes.IndexAny(text, "\r\n")
	if i < 0 {
		return text, nil
	}
	n := i + 1
	if text[i] == '\r' && n < len(text) && text[n] == '\n' {
		n++
	}
	return text[:i], text[n:]
}

// Reuse one buffer across the walk. Validate the whole file before returning
// any results, so a binary file with an initial text header cannot leak in.
func readText(r *os.Root, name string, buf []byte) ([]byte, bool) {
	f, err := r.Open(name)
	if err != nil {
		return buf, false
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Size() > maxBytes {
		return buf, false
	}
	if int64(cap(buf)) < info.Size() {
		buf = make([]byte, info.Size())
	}
	buf = buf[:info.Size()]
	_, err = io.ReadFull(f, buf)
	return buf, err == nil && bytes.IndexByte(buf, 0) < 0 && utf8.Valid(buf)
}

func (m *ContentMatch) preview(line []byte, pos, matchEnd int) {
	start := max(0, pos-60)
	for start < pos && !utf8.RuneStart(line[start]) {
		start++
	}
	end := min(len(line), start+240)
	for end < len(line) && !utf8.RuneStart(line[end]) {
		end--
	}
	prefix, suffix := "", ""
	if start > 0 {
		prefix = "…"
	}
	if end < len(line) {
		suffix = "…"
	}
	if m.DisplayColumn == 0 {
		m.Text = prefix + string(bytes.TrimSpace(line[start:end])) + suffix
		return
	}
	// Trim context only. Spaces can be part of the literal search itself.
	left := bytes.TrimLeftFunc(line[start:pos], unicode.IsSpace)
	matchEnd = min(matchEnd, end)
	right := bytes.TrimRightFunc(line[matchEnd:end], unicode.IsSpace)
	m.Text = prefix + string(line[pos-len(left):matchEnd+len(right)]) + suffix
	m.Start = len(prefix) + len(left)
	m.End = m.Start + matchEnd - pos
}
