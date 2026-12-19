package gitview

import (
	"context"
	"crypto/sha256"
	"errors"
	"strings"

	"mte/internal/loc"
	"mte/internal/textfile"
)

// MergeInputs is pinned to the index records Git produced for this path.
// Stage 3 is Incoming and stage 2 Current, even during a rebase. There
// need not be a common ancestor for an add/add conflict.
type MergeInputs struct {
	Incoming, Current, Base string
	HasBase                 bool
	entries                 string
}

func mergeEntries(ctx context.Context, root, path string) (string, error) {
	if root == "" || !validPath(path) {
		return "", errors.New(loc.GitInvalidPath())
	}
	out, err := command(ctx, root, "--literal-pathspecs", "ls-files", "-u", "-z", "--", path).Output()
	if err != nil {
		return "", err
	}
	if len(out) == 0 {
		return "", errors.New(loc.GitFileStatusChanged())
	}
	return string(out), nil
}

func ReadMergeInputs(ctx context.Context, root, path string) (*MergeInputs, error) {
	entries, err := mergeEntries(ctx, root, path)
	if err != nil {
		return nil, err
	}
	var ids [4]string
	for entry := range strings.SplitSeq(strings.TrimSuffix(entries, "\x00"), "\x00") {
		header, name, _ := strings.Cut(entry, "\t")
		fields := strings.Fields(header)
		if name != path || len(fields) != 3 || !commitID(fields[1]) ||
			(fields[0] != "100644" && fields[0] != "100755") ||
			len(fields[2]) != 1 || fields[2] < "1" || fields[2] > "3" {
			return nil, errors.New(loc.GitFileStatusChanged())
		}
		ids[fields[2][0]-'0'] = fields[1]
	}
	if ids[2] == "" || ids[3] == "" {
		// A delete/modify conflict has no two text inputs to compare.
		return nil, errors.New(loc.GitConflictManual())
	}
	m := &MergeInputs{entries: entries, HasBase: ids[1] != ""}
	for i, target := range []*string{nil, &m.Base, &m.Current, &m.Incoming} {
		if ids[i] == "" {
			continue
		}
		raw, err := blob(ctx, root, ids[i])
		if err != nil {
			return nil, err
		}
		if *target, err = lineText(raw); err != nil {
			return nil, err
		}
	}
	return m, nil
}

// Check both the unmerged index records and the exact file on disk.
func (m *MergeInputs) Check(ctx context.Context, root, path string, saved [32]byte) error {
	entries, err := mergeEntries(ctx, root, path)
	if err != nil {
		return err
	}
	if entries != m.entries {
		return errors.New(loc.GitFileStatusChanged())
	}
	raw, err := disk(root, path)
	if err != nil {
		return err
	}
	if sha256.Sum256([]byte(raw)) != saved {
		return textfile.ErrChanged
	}
	return nil
}

// StageResult rechecks the saved resolution after status and attribute
// queries, immediately before staging this path alone.
func (m *MergeInputs) StageResult(ctx context.Context, root string, change Change, saved [32]byte) error {
	if change.Status != "U" || change.Staged {
		return errors.New(loc.GitFileStatusChanged())
	}
	return changeFiles(ctx, root, []Change{change}, "add", "--all", func() error {
		return m.Check(ctx, root, change.Path, saved)
	})
}
