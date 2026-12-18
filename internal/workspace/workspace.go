// Package workspace enumerates and searches files relative to an open folder.
package workspace

import (
	"bytes"
	"context"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"unicode/utf8"
)

type Entry struct {
	Path string
	Dir  bool
}

// List reads one level of the tree. An empty dir selects the workspace root.
func List(root, dir string) ([]Entry, error) {
	r, err := os.OpenRoot(root)
	if err != nil {
		return nil, err
	}
	defer r.Close()
	if dir == "" {
		dir = "."
	}
	if !filepath.IsLocal(dir) || !fs.ValidPath(filepath.ToSlash(dir)) {
		return nil, fs.ErrInvalid
	}
	// An expanded directory may have become a symlink since its parent was read.
	for p := dir; p != "."; p = filepath.Dir(p) {
		info, err := r.Lstat(p)
		if err != nil {
			return nil, err
		}
		if !info.IsDir() || strings.EqualFold(info.Name(), ".git") {
			return nil, fs.ErrInvalid
		}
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
			entries = append(entries, Entry{Path: filepath.Join(dir, item.Name()), Dir: dirs})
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

func ignoredDir(name string) bool {
	switch name {
	case "node_modules", "vendor", ".venv", "__pycache__", "dist", "build", "target", "out", ".next":
		return true
	}
	return false
}

const maxBytes = 8 << 20

// Search matches a case-insensitive literal in relative paths or file contents.
// For content searches, buffers can supply editor snapshots by relative path.
// Unreadable descendants are skipped. Truncation means another match was found.
func Search(ctx context.Context, root, query string, content bool, limit int, buffers map[string]func() string) (matches []Match, truncated bool, err error) {
	if err := ctx.Err(); err != nil || (content && query == "") {
		return nil, false, err
	}
	r, err := os.OpenRoot(root)
	if err != nil {
		return nil, false, err
	}
	defer r.Close()
	if !content {
		query = filepath.ToSlash(query)
	}
	// QuoteMeta keeps the query literal. Unicode case folding preserves byte
	// offsets in the original text, even when letter case changes its length.
	pattern, err := regexp.Compile("(?i)" + regexp.QuoteMeta(query))
	if err != nil {
		return nil, false, err
	}
	add := func(m Match) error {
		if len(matches) >= limit {
			truncated = true
			return fs.SkipAll
		}
		matches = append(matches, m)
		return nil
	}
	var buf []byte
	err = fs.WalkDir(r.FS(), ".", func(path string, item fs.DirEntry, walkErr error) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		if path == "." {
			return walkErr
		}
		if walkErr != nil {
			return nil
		}
		if item.IsDir() {
			if !visible(item) || ignoredDir(item.Name()) {
				return fs.SkipDir
			}
			return nil
		}
		if !visible(item) {
			return nil
		}
		name := filepath.FromSlash(path)
		if !content {
			if pattern.MatchString(path) {
				return add(Match{Path: name})
			}
			return nil
		}
		var rest []byte
		if snapshot := buffers[name]; snapshot != nil {
			text := snapshot()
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
		for lineNo := 1; len(rest) > 0; lineNo++ {
			if err := ctx.Err(); err != nil {
				return err
			}
			line, next := splitLine(rest)
			rest = next
			if pos := pattern.FindIndex(line); pos != nil {
				if err := add(Match{Path: name, Line: lineNo, Column: pos[0] + 1, Text: preview(line, pos[0])}); err != nil {
					return err
				}
			}
		}
		return nil
	})
	return matches, truncated, err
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

func preview(line []byte, pos int) string {
	start := max(0, pos-60)
	for start < pos && !utf8.RuneStart(line[start]) {
		start++
	}
	end := min(len(line), start+240)
	for end < len(line) && !utf8.RuneStart(line[end]) {
		end--
	}
	text := string(bytes.TrimSpace(line[start:end]))
	if start > 0 {
		text = "…" + text
	}
	if end < len(line) {
		text += "…"
	}
	return text
}
