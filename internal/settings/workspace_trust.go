package settings

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"

	"mte/internal/pathutil"
)

// WorkspaceTrustPolicy records directories explicitly trusted or marked as
// restricted by the user outside project directories.
type WorkspaceTrustPolicy struct {
	Trusted   []string `json:"trusted,omitempty"`
	Untrusted []string `json:"untrusted,omitempty"`
}

func (p WorkspaceTrustPolicy) Clone() WorkspaceTrustPolicy {
	return WorkspaceTrustPolicy{
		Trusted:   slices.Clone(p.Trusted),
		Untrusted: slices.Clone(p.Untrusted),
	}
}

// IsTrusted reports whether path is explicitly trusted or inherits trust from a
// trusted ancestor without a closer explicit restriction.
func (p WorkspaceTrustPolicy) IsTrusted(path string) bool {
	target := normalizeTrustPath(path)
	if target == "" {
		return false
	}
	targetReal := evalTrustPath(target)

	bestTrusted := -1
	for _, entry := range p.Trusted {
		if depth, ok := trustMatchDepth(target, targetReal, entry); ok && depth > bestTrusted {
			bestTrusted = depth
		}
	}
	if bestTrusted < 0 {
		return false
	}
	bestUntrusted := -1
	for _, entry := range p.Untrusted {
		if depth, ok := trustMatchDepth(target, targetReal, entry); ok && depth > bestUntrusted {
			bestUntrusted = depth
		}
	}
	return bestTrusted > bestUntrusted
}

// Trust marks root as trusted, clearing any explicit restriction for root.
func (p *WorkspaceTrustPolicy) Trust(root string) bool {
	clean := normalizeTrustPath(root)
	if clean == "" {
		return false
	}
	changed := removeTrustRoot(&p.Untrusted, clean)
	if !containsTrustRoot(p.Trusted, clean) {
		p.Trusted = append(p.Trusted, clean)
		changed = true
	}
	return changed
}

// Untrust revokes direct trust for root and, if an ancestor remains trusted,
// adds an explicit restriction for root so it stays untrusted.
func (p *WorkspaceTrustPolicy) Untrust(root string) bool {
	clean := normalizeTrustPath(root)
	if clean == "" {
		return false
	}
	changed := removeTrustRoot(&p.Trusted, clean)
	if p.IsTrusted(clean) && !containsTrustRoot(p.Untrusted, clean) {
		p.Untrusted = append(p.Untrusted, clean)
		changed = true
	}
	return changed
}

func normalizeTrustPath(path string) string {
	if path == "" {
		return ""
	}
	abs, err := filepath.Abs(path)
	if err == nil && abs != "" {
		path = abs
	}
	return pathutil.Spelling(filepath.Clean(path))
}

func evalTrustPath(path string) string {
	if path == "" {
		return ""
	}
	realPath, err := filepath.EvalSymlinks(path)
	if err != nil {
		return ""
	}
	return pathutil.Spelling(filepath.Clean(realPath))
}

func trustMatchDepth(target, targetReal, rawEntry string) (int, bool) {
	entry := normalizeTrustPath(rawEntry)
	if entry == "" {
		return -1, false
	}
	if pathutil.Same(target, entry) {
		return len(entry) + 1, true
	}
	if !pathutil.Contains(target, entry) {
		return -1, false
	}
	// Guard against symlinks inside a trusted parent pointing outside it.
	if targetReal != "" {
		if entryReal := evalTrustPath(entry); entryReal != "" && !pathutil.Contains(targetReal, entryReal) {
			return -1, false
		}
	}
	return len(entry), true
}

func containsTrustRoot(list []string, root string) bool {
	for _, entry := range list {
		if pathutil.Same(normalizeTrustPath(entry), root) {
			return true
		}
	}
	return false
}

func removeTrustRoot(list *[]string, root string) bool {
	if root == "" || len(*list) == 0 {
		return false
	}
	before := len(*list)
	*list = slices.DeleteFunc(*list, func(entry string) bool {
		return pathutil.Same(normalizeTrustPath(entry), root)
	})
	return len(*list) != before
}

func (s Store) LoadWorkspaceTrust() (WorkspaceTrustPolicy, error) {
	if s.Dir == "" {
		return WorkspaceTrustPolicy{}, nil
	}
	data, err := readData(filepath.Join(s.Dir, "workspace-trust.json"))
	if os.IsNotExist(err) {
		return WorkspaceTrustPolicy{}, nil
	}
	if err != nil {
		return WorkspaceTrustPolicy{}, err
	}
	var policy WorkspaceTrustPolicy
	if err := json.Unmarshal(data, &policy); err != nil {
		return WorkspaceTrustPolicy{}, err
	}
	return policy, nil
}

func (s Store) SaveWorkspaceTrust(policy WorkspaceTrustPolicy) error {
	if s.Dir == "" {
		return os.ErrInvalid
	}
	return writeJSON(filepath.Join(s.Dir, "workspace-trust.json"), policy)
}
