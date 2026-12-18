package workspace

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf8"
)

// QuickIndex is an immutable snapshot of workspace paths. Concurrent queries
// can share it without holding a lock or accessing the filesystem.
type QuickIndex struct {
	files []quickFile
}

// Len reports how many paths a query may need to check.
func (idx *QuickIndex) Len() int { return len(idx.files) }

type quickFile struct {
	name, lower string
	baseStart   int
	mask        uint64
}

// Every byte of even a non-contiguous match must occur in the path.
// Collisions just leave more candidates for the exact ranking checks.
func byteMask(s string) uint64 {
	var mask uint64
	for i := 0; i < len(s); i++ {
		mask |= 1 << (s[i] & 63)
	}
	return mask
}

func (idx *QuickIndex) add(name string) {
	lower := strings.ToLower(name)
	idx.files = append(idx.files, quickFile{
		name: filepath.FromSlash(name), lower: lower,
		baseStart: strings.LastIndexByte(lower, '/') + 1, mask: byteMask(lower),
	})
}

// NewQuickIndex collects paths in walk order without reading file contents.
func NewQuickIndex(ctx context.Context, root string) (*QuickIndex, error) {
	return NewQuickIndexFiltered(ctx, root, nil)
}

// NewQuickIndexFiltered indexes only paths visible to workspace search.
func NewQuickIndexFiltered(ctx context.Context, root string, rules *Exclusions) (*QuickIndex, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	r, err := os.OpenRoot(root)
	if err != nil {
		return nil, err
	}
	defer r.Close()
	idx := &QuickIndex{}
	err = walkFiles(ctx, r, rules, func(name string) error {
		idx.add(name)
		return nil
	})
	if err != nil {
		return nil, err
	}
	return idx, nil
}

// QuickFiles is the one-shot form of QuickIndex.Search.
func QuickFiles(ctx context.Context, root, query string, limit int) ([]string, bool, error) {
	idx, err := NewQuickIndex(ctx, root)
	if err != nil {
		return nil, false, err
	}
	return idx.Search(ctx, query, limit)
}

// Search keeps at most limit entries per rank, preserving walk order for
// ties. A better match may occur anywhere, even after the first limit hits.
func (idx *QuickIndex) Search(ctx context.Context, query string, limit int) ([]string, bool, error) {
	if err := ctx.Err(); err != nil {
		return nil, false, err
	}
	query = strings.ToLower(filepath.ToSlash(strings.TrimSpace(query)))
	required := byteMask(query)
	var groups [7][]string
	count := 0
	for i := range idx.files {
		if i%256 == 0 && ctx.Err() != nil {
			return nil, false, ctx.Err()
		}
		f := &idx.files[i]
		if f.mask&required != required {
			continue
		}
		rank := f.rank(query)
		if rank < 0 {
			continue
		}
		count++
		if len(groups[rank]) < limit {
			groups[rank] = append(groups[rank], f.name)
		}
		if count > limit && len(groups[0]) >= limit {
			break
		}
	}
	if count == 0 || limit <= 0 {
		return nil, count > 0, nil
	}
	paths := make([]string, 0, min(count, limit))
	for _, group := range groups {
		paths = append(paths, group[:min(len(group), limit-len(paths))]...)
	}
	return paths, count > limit, nil
}

func (f *quickFile) rank(query string) int {
	if query == "" {
		return 0
	}
	name := f.lower
	base := name[f.baseStart:]
	switch {
	case base == query || name == query:
		return 0
	case strings.HasPrefix(base, query):
		return 1
	case strings.Contains(base, query):
		return 2
	case strings.HasPrefix(name, query):
		return 3
	case strings.Contains(name, query):
		return 4
	case subsequence(base, query):
		return 5
	case subsequence(name, query):
		return 6
	}
	return -1
}

func subsequence(text, query string) bool {
	for _, r := range query {
		i := strings.IndexRune(text, r)
		if i < 0 {
			return false
		}
		text = text[i+utf8.RuneLen(r):]
	}
	return true
}
