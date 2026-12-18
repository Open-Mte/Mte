package gitview

import (
	"errors"
	"os"
	"path/filepath"
	"strings"

	"mte/internal/loc"
	"mte/internal/textfile"
)

// Conflict describes zero-based marker lines. Base is -1 in a two-sided
// conflict. Keep the source ranges so accepting a side need only delete
// bytes, preserving the exact line endings of everything that survives.
type Conflict struct {
	Start, Base, Divider, End int
}

func (c Conflict) CurrentEnd() int {
	if c.Base >= 0 {
		return c.Base
	}
	return c.Divider
}

// Conflicts also reports incomplete markers. Never offer a one-click edit
// for an ambiguous region, e.g. a nested start or a missing separator.
func Conflicts(text string) (regions []Conflict, incomplete bool) {
	text = strings.TrimPrefix(text, "\uFEFF")
	var c Conflict
	width := 0
	n := -1
	for raw := range strings.SplitSeq(text, "\n") {
		n++
		line := strings.TrimSuffix(raw, "\r")
		if len(line) < 7 {
			continue
		}
		switch line[0] {
		case '<', '|', '=', '>':
		default:
			continue
		}
		k := 1
		for k < len(line) && line[k] == line[0] {
			k++
		}
		if k < 7 || k < len(line) && line[k] != ' ' && line[k] != '\t' {
			continue
		}
		switch line[0] {
		case '<':
			if width != 0 {
				return nil, true
			}
			width = k
			c = Conflict{Start: n, Base: -1, Divider: -1}
		case '|':
			if width == k && c.Divider == -1 && c.Base == -1 {
				c.Base = n
			}
		case '=':
			// A line of equals signs can also be a Markdown heading.
			if k == width && k == len(line) {
				if c.Divider != -1 {
					return nil, true
				}
				c.Divider = n
			}
		case '>':
			if width != k || c.Divider < 0 {
				return nil, true
			}
			c.End = n
			regions = append(regions, c)
			width = 0
		}
	}
	return regions, width != 0
}

// Only unmerged files are checked. A manual deletion, a non-text file or
// a conflict outside the text editor's size limit still has the existing
// explicit confirmation path in Source Control.
func checkResolution(root, path string) error {
	name := filepath.Join(root, path)
	info, err := os.Lstat(name)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() || info.Size() > maxBytes {
		return nil
	}
	data, err := textfile.ReadBytes(name)
	if err != nil {
		return err
	}
	// Git writes ASCII markers even in files using legacy encodings.
	text := string(data)
	if strings.HasPrefix(text, "\xff\xfe") || strings.HasPrefix(text, "\xfe\xff") {
		if decoded, _, err := textfile.Open(name); err == nil {
			text = decoded
		}
	}
	if strings.Contains(text, "\r") {
		text = strings.ReplaceAll(strings.ReplaceAll(text, "\r\n", "\n"), "\r", "\n")
	}
	regions, broken := Conflicts(text)
	if broken || len(regions) != 0 {
		return errors.New(loc.GitCheckMarkers())
	}
	return nil
}
