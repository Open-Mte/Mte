package settings

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"

	"mte/internal/pathutil"
)

// LSPPolicy records per-project LSP trust approvals, silenced prompts, and
// explicitly disabled project roots outside project directories.
type LSPPolicy struct {
	Approved []string `json:"approved,omitempty"`
	Ignored  []string `json:"ignored,omitempty"`
	Disabled []string `json:"disabled,omitempty"`
}

func (p LSPPolicy) Clone() LSPPolicy {
	return LSPPolicy{
		Approved: slices.Clone(p.Approved),
		Ignored:  slices.Clone(p.Ignored),
		Disabled: slices.Clone(p.Disabled),
	}
}

func (p LSPPolicy) IsDisabled(root string) bool {
	return containsRoot(p.Disabled, root)
}

func (p LSPPolicy) IsIgnored(root string) bool {
	return containsRoot(p.Ignored, root)
}

func (p LSPPolicy) Excludes(root string) bool {
	return p.IsDisabled(root) || p.IsIgnored(root)
}

func (p LSPPolicy) IsApproved(root, record string) bool {
	if record == "" || p.IsDisabled(root) {
		return false
	}
	return slices.Contains(p.Approved, record)
}

// Approve trusts record for root, clearing any disabled or ignored state for root.
func (p *LSPPolicy) Approve(root, record string) bool {
	if root == "" || record == "" {
		return false
	}
	changed := false
	if removeRoot(&p.Disabled, root) {
		changed = true
	}
	if removeRoot(&p.Ignored, root) {
		changed = true
	}
	if !slices.Contains(p.Approved, record) {
		p.Approved = append(p.Approved, record)
		changed = true
	}
	return changed
}

// Ignore silences automatic prompts and auto-start for root without removing
// prior explicit approvals.
func (p *LSPPolicy) Ignore(root string) bool {
	if root == "" || p.Excludes(root) {
		return false
	}
	p.Ignored = append(p.Ignored, filepath.Clean(root))
	return true
}

// Disable stops LSP for root and revokes all saved approvals belonging to root.
func (p *LSPPolicy) Disable(root string, belongsToRoot func(record string) bool) bool {
	if root == "" {
		return false
	}
	changed := false
	if belongsToRoot != nil {
		before := len(p.Approved)
		p.Approved = slices.DeleteFunc(p.Approved, belongsToRoot)
		if len(p.Approved) != before {
			changed = true
		}
	}
	if removeRoot(&p.Ignored, root) {
		changed = true
	}
	if !p.IsDisabled(root) {
		p.Disabled = append(p.Disabled, filepath.Clean(root))
		changed = true
	}
	return changed
}

func containsRoot(list []string, root string) bool {
	if root == "" {
		return false
	}
	for _, entry := range list {
		if pathutil.Same(entry, root) {
			return true
		}
	}
	return false
}

func removeRoot(list *[]string, root string) bool {
	if root == "" || len(*list) == 0 {
		return false
	}
	before := len(*list)
	*list = slices.DeleteFunc(*list, func(entry string) bool {
		return pathutil.Same(entry, root)
	})
	return len(*list) != before
}

func (s Store) LoadLSPPolicy() (LSPPolicy, error) {
	if s.Dir == "" {
		return LSPPolicy{}, nil
	}
	data, err := readData(filepath.Join(s.Dir, "lsp-policy.json"))
	if os.IsNotExist(err) {
		return LSPPolicy{}, nil
	}
	if err != nil {
		return LSPPolicy{}, err
	}
	var policy LSPPolicy
	if err := json.Unmarshal(data, &policy); err != nil {
		return LSPPolicy{}, err
	}
	return policy, nil
}

func (s Store) SaveLSPPolicy(policy LSPPolicy) error {
	if s.Dir == "" {
		return os.ErrInvalid
	}
	return writeJSON(filepath.Join(s.Dir, "lsp-policy.json"), policy)
}
