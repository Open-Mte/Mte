package settings

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"mte/internal/pathutil"
)

var (
	ErrInvalidTrustPath   = errors.New("invalid workspace trust path")
	ErrDuplicateTrustPath = errors.New("duplicate workspace trust path")
)

// WorkspaceTrustPolicy records directories explicitly trusted or marked as
// restricted by the user outside project directories.
type WorkspaceTrustPolicy struct {
	Trusted   []string `json:"trusted,omitempty"`
	Untrusted []string `json:"untrusted,omitempty"`
}

// WorkspaceTrustMatch describes how a directory resolves against a policy.
type WorkspaceTrustMatch struct {
	Trusted      bool
	Entry        string
	Inherited    bool
	RestrictedBy string
}

func (p WorkspaceTrustPolicy) Clone() WorkspaceTrustPolicy {
	return WorkspaceTrustPolicy{
		Trusted:   slices.Clone(p.Trusted),
		Untrusted: slices.Clone(p.Untrusted),
	}
}

// Match reports whether path is trusted, which trusted entry grants trust
// (exact or ancestor), or which explicit restriction overrides an ancestor.
func (p WorkspaceTrustPolicy) Match(path string) WorkspaceTrustMatch {
	target := normalizeTrustPath(path)
	if target == "" {
		return WorkspaceTrustMatch{}
	}
	targetReal := evalTrustPath(target)

	bestTrusted := -1
	bestTrustedEntry := ""
	bestTrustedExact := false
	for _, entry := range p.Trusted {
		if depth, exact, ok := trustMatchDepth(target, targetReal, entry); ok && depth > bestTrusted {
			bestTrusted = depth
			bestTrustedEntry = entry
			bestTrustedExact = exact
		}
	}
	if bestTrusted < 0 {
		return WorkspaceTrustMatch{}
	}
	bestUntrusted := -1
	bestUntrustedEntry := ""
	for _, entry := range p.Untrusted {
		if depth, _, ok := trustMatchDepth(target, targetReal, entry); ok && depth > bestUntrusted {
			bestUntrusted = depth
			bestUntrustedEntry = entry
		}
	}
	if bestTrusted > bestUntrusted {
		return WorkspaceTrustMatch{
			Trusted:   true,
			Entry:     bestTrustedEntry,
			Inherited: !bestTrustedExact,
		}
	}
	return WorkspaceTrustMatch{
		Trusted:      false,
		RestrictedBy: bestUntrustedEntry,
	}
}

// IsTrusted reports whether path is explicitly trusted or inherits trust from a
// trusted ancestor without a closer explicit restriction.
func (p WorkspaceTrustPolicy) IsTrusted(path string) bool {
	return p.Match(path).Trusted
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

// AddTrusted adds a new trusted folder entry, rejecting empty, relative, or
// duplicate entries.
func (p *WorkspaceTrustPolicy) AddTrusted(root string) (string, error) {
	clean, ok := normalizeExplicitTrustPath(root)
	if !ok {
		return "", ErrInvalidTrustPath
	}
	if containsTrustRoot(p.Trusted, clean) {
		return clean, ErrDuplicateTrustPath
	}
	removeTrustRoot(&p.Untrusted, clean)
	p.Trusted = append(p.Trusted, clean)
	return clean, nil
}

// UpdateTrusted replaces an existing trusted entry in place while rejecting
// invalid or duplicate targets.
func (p *WorkspaceTrustPolicy) UpdateTrusted(oldRoot, newRoot string) (string, bool, error) {
	oldClean := normalizeTrustPath(oldRoot)
	newClean, ok := normalizeExplicitTrustPath(newRoot)
	if !ok {
		return "", false, ErrInvalidTrustPath
	}
	idx := -1
	for i, entry := range p.Trusted {
		if pathutil.Same(normalizeTrustPath(entry), oldClean) {
			idx = i
			break
		}
	}
	if idx < 0 {
		return "", false, os.ErrNotExist
	}
	if pathutil.Same(oldClean, newClean) {
		if p.Trusted[idx] != newClean {
			p.Trusted[idx] = newClean
			return newClean, true, nil
		}
		return newClean, false, nil
	}
	for i, entry := range p.Trusted {
		if i != idx && pathutil.Same(normalizeTrustPath(entry), newClean) {
			return newClean, false, ErrDuplicateTrustPath
		}
	}
	p.Trusted[idx] = newClean
	removeTrustRoot(&p.Untrusted, newClean)
	return newClean, true, nil
}

// RemoveTrusted deletes a direct entry from the trusted list without adding an
// explicit restriction rule.
func (p *WorkspaceTrustPolicy) RemoveTrusted(root string) bool {
	clean := normalizeTrustPath(root)
	if clean == "" {
		return false
	}
	return removeTrustRoot(&p.Trusted, clean)
}

// RemoveUntrusted deletes an explicit restriction entry so the folder can
// follow ancestor or default trust rules again.
func (p *WorkspaceTrustPolicy) RemoveUntrusted(root string) bool {
	clean := normalizeTrustPath(root)
	if clean == "" {
		return false
	}
	return removeTrustRoot(&p.Untrusted, clean)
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

func expandTrustHome(path string) string {
	path = strings.TrimSpace(path)
	if path == "" {
		return ""
	}
	if path == "~" || strings.HasPrefix(path, "~/") || strings.HasPrefix(path, `~\`) {
		home, err := os.UserHomeDir()
		if err != nil || home == "" {
			return path
		}
		if path == "~" {
			return home
		}
		return filepath.Join(home, path[2:])
	}
	return path
}

func normalizeExplicitTrustPath(path string) (string, bool) {
	expanded := expandTrustHome(path)
	if expanded == "" || !filepath.IsAbs(expanded) {
		return "", false
	}
	return pathutil.Spelling(filepath.Clean(expanded)), true
}

func normalizeTrustPath(path string) string {
	path = expandTrustHome(path)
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

func trustMatchDepth(target, targetReal, rawEntry string) (int, bool, bool) {
	entry := normalizeTrustPath(rawEntry)
	if entry == "" {
		return -1, false, false
	}
	if pathutil.Same(target, entry) {
		return len(entry) + 1, true, true
	}
	if !pathutil.Contains(target, entry) {
		return -1, false, false
	}
	// Guard against symlinks inside a trusted parent pointing outside it.
	if targetReal != "" {
		if entryReal := evalTrustPath(entry); entryReal != "" && !pathutil.Contains(targetReal, entryReal) {
			return -1, false, false
		}
	}
	return len(entry), false, true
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
