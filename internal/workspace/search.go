package workspace

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io/fs"
	"regexp"
	"regexp/syntax"
	"strings"
	"unicode"
	"unicode/utf8"

	"mte/internal/replacecase"
)

type SearchOptions struct {
	MatchCase, WholeWord, Regex bool
	// PreserveCase affects only replacement, never which results match.
	PreserveCase     bool
	Include, Exclude string
	// Folder is a literal workspace-relative directory, independent of
	// the comma-separated glob filters. Empty selects the whole workspace.
	Folder string
	// OpenFilesOnly uses just the supplied workspace-relative snapshots.
	OpenFilesOnly bool
	// Exclusions overrides the default search exclusions when non-nil.
	Exclusions *Exclusions
}

var (
	ErrSearchPattern       = errors.New("invalid search pattern")
	ErrSearchGlob          = errors.New("invalid file pattern")
	ErrReplacementTooLarge = errors.New("replacement exceeds 8 MiB")
)

type searchPattern struct {
	re, continuation *regexp.Regexp
	wholeWord        bool
}

func compileSearch(query string, opts SearchOptions) (searchPattern, error) {
	if !opts.Regex {
		query = regexp.QuoteMeta(query)
	}
	// Fold in the regexp so byte offsets always refer to the original text.
	if !opts.MatchCase {
		query = "(?i)" + query
	}
	re, err := regexp.Compile(query)
	if err != nil {
		return searchPattern{}, fmt.Errorf("%w: %w", ErrSearchPattern, err)
	}
	p := searchPattern{re: re, wholeWord: opts.WholeWord}
	if opts.Regex && strings.ContainsAny(query, "^\\") {
		// Searching a suffix as a fresh line would invent ^, \A and \b
		// boundaries. Consume one real preceding rune when resuming. Use
		// the parsed form so a final \Q literal cannot quote the wrapper.
		expr, err := syntax.Parse(query, syntax.Perl)
		if err != nil {
			return searchPattern{}, fmt.Errorf("%w: %w", ErrSearchPattern, err)
		}
		p.continuation, err = regexp.Compile("(?s:.)(?:" + expr.String() + ")")
		if err != nil {
			return searchPattern{}, fmt.Errorf("%w: %w", ErrSearchPattern, err)
		}
	}
	return p, nil
}

// next returns byte indices in the original line, including capture groups
// only when the caller needs them to expand a replacement.
func (p searchPattern) next(line []byte, at int, captures bool) []int {
	re, base := p.re, at
	if at > 0 && p.continuation != nil {
		_, width := utf8.DecodeLastRune(line[:at])
		base -= width
		re = p.continuation
	}
	var pos []int
	if captures {
		pos = re.FindSubmatchIndex(line[base:])
	} else {
		pos = re.FindIndex(line[base:])
	}
	if pos == nil {
		return nil
	}
	for i, n := range pos {
		if n >= 0 { // An unmatched optional group stays -1.
			pos[i] += base
		}
	}
	if base != at {
		_, width := utf8.DecodeRune(line[pos[0]:])
		pos[0] += width
	}
	return pos
}

func wholeWord(line []byte, start, end int) bool {
	word := func(r rune) bool {
		return r == '_' || unicode.IsLetter(r) || unicode.IsNumber(r) || unicode.IsMark(r)
	}
	before, _ := utf8.DecodeLastRune(line[:start])
	after, _ := utf8.DecodeRune(line[end:])
	return !word(before) && !word(after)
}

// The editor presents every line ending as LF, but search may see the raw
// bytes on disk. Hash that same logical document, not just the visible excerpt.
func snapshotHash(text []byte) [sha256.Size]byte {
	if i := bytes.IndexByte(text, '\r'); i >= 0 {
		normalized := make([]byte, 0, len(text))
		for i >= 0 {
			normalized = append(normalized, text[:i]...)
			normalized = append(normalized, '\n')
			text = bytes.TrimPrefix(text[i+1:], []byte{'\n'})
			i = bytes.IndexByte(text, '\r')
		}
		text = append(normalized, text...)
	}
	return sha256.Sum256(text)
}

// scan streams the same matches to search and replace. Iterate by line to
// keep anchors and byte offsets correct for LF, CR and CRLF, including the
// empty editor line following a final newline.
func (p searchPattern) scan(ctx context.Context, text []byte, mode searchMode, captures bool,
	visit func(m ContentMatch, lineStart int, line []byte, pos []int) error) error {
	rest := text
	var snapshot [sha256.Size]byte
	needHash := mode == searchReplaceable
	for lineNo := 1; ; lineNo++ {
		lineStart := len(text) - len(rest)
		line, next := splitLine(rest)
		prevEnd, counted, col := -1, 0, 1
		for at := 0; at <= len(line); {
			if err := ctx.Err(); err != nil {
				return err
			}
			pos := p.next(line, at, captures)
			if pos == nil {
				break
			}
			start, end := pos[0], pos[1]
			// Match regexp.FindAll's rule for an empty match immediately
			// after another match. Advance by one rune even if we skip it.
			accept := start != end || start != prevEnd
			prevEnd, at = end, end
			if start == end {
				_, width := utf8.DecodeRune(line[end:])
				at += max(1, width)
			}
			if !accept || p.wholeWord && !wholeWord(line, start, end) {
				continue
			}
			if needHash {
				snapshot = snapshotHash(text)
				needHash = false
			}
			m := ContentMatch{Line: lineNo, Column: start + 1, Length: end - start, snapshot: snapshot}
			if mode != searchLines {
				// Never recount a large prefix for every occurrence.
				col += utf8.RuneCount(line[counted:start])
				counted, m.DisplayColumn = start, col
			}
			m.preview(line, start, end)
			if err := visit(m, lineStart, line, pos); err != nil {
				return err
			}
			if mode == searchLines {
				break
			}
		}
		if next == nil {
			return ctx.Err()
		}
		rest = next
	}
}

// SearchEdit replaces text[Start:End] in the original snapshot. Match carries
// the same preview and position as SearchWithOptions, with its Path left empty.
type SearchEdit struct {
	Start, End int
	Text       string
	Match      ContentMatch
}

// ReplacementEdits plans edits in source order, without changing the snapshot.
// The boolean reports additional matches beyond limit. File filters do not
// apply to an individual snapshot.
func ReplacementEdits(ctx context.Context, text, query, replacement string, opts SearchOptions, limit int) ([]SearchEdit, bool, error) {
	if err := ctx.Err(); err != nil || query == "" {
		return nil, false, err
	}
	p, err := compileSearch(query, opts)
	if err != nil {
		return nil, false, err
	}
	if len(text) > maxBytes || len(replacement) > maxBytes {
		return nil, false, ErrReplacementTooLarge
	}
	var edits []SearchEdit
	var template []byte
	if literal, ok := replacecase.Literal(replacement, opts.Regex); ok {
		replacement = literal
	} else {
		template = []byte(replacement)
	}
	remaining := maxBytes
	err = p.scan(ctx, []byte(text), searchReplaceable, template != nil, func(m ContentMatch, offset int, line []byte, pos []int) error {
		if len(edits) >= limit {
			return fs.SkipAll
		}
		value := replacement
		if template != nil {
			pattern := template
			if opts.PreserveCase {
				pattern = []byte(replacecase.ApplyTemplate(string(line[pos[0]:pos[1]]), replacement))
			}
			var err error
			value, err = p.expand(ctx, pattern, line, pos, remaining)
			if err != nil {
				return err
			}
		} else if opts.PreserveCase {
			value = replacecase.Apply(string(line[pos[0]:pos[1]]), replacement)
		}
		remaining -= len(value)
		if remaining < 0 {
			return ErrReplacementTooLarge
		}
		edits = append(edits, SearchEdit{Start: offset + pos[0], End: offset + pos[1], Text: value, Match: m})
		return nil
	})
	if err == fs.SkipAll {
		return edits, true, nil
	}
	if err != nil {
		return nil, false, err
	}
	return edits, false, nil
}

// Expand at most one capture reference per step so repeated $1 references
// to a large match cannot allocate an unbounded output before the size check.
func (p searchPattern) expand(ctx context.Context, template, line []byte, pos []int, remaining int) (string, error) {
	var result []byte
	for len(template) > 0 {
		if err := ctx.Err(); err != nil {
			return "", err
		}
		n := 1
		if bytes.HasPrefix(template, []byte("$$")) {
			n++ // keep an escaped dollar together
		}
		if i := bytes.IndexByte(template[n:], '$'); i >= 0 {
			n += i
		} else {
			n = len(template)
		}
		result = p.re.Expand(result, template[:n], line, pos)
		if len(result) > remaining {
			return "", ErrReplacementTooLarge
		}
		template = template[n:]
	}
	return string(result), nil
}
