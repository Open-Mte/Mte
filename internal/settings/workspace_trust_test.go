package settings

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestWorkspaceTrustPolicyInheritanceAndRevocation(t *testing.T) {
	base := t.TempDir()
	child := filepath.Join(base, "sub", "project")
	other := t.TempDir()
	if err := os.MkdirAll(child, 0o755); err != nil {
		t.Fatal(err)
	}

	var p WorkspaceTrustPolicy
	if p.IsTrusted(base) || p.IsTrusted(child) || p.IsTrusted("") {
		t.Fatalf("new policy must default to untrusted")
	}

	if !p.Trust(base) {
		t.Fatal("Trust(base) returned false")
	}
	if !p.IsTrusted(base) || !p.IsTrusted(child) {
		t.Fatalf("expected base and child to be trusted: %+v", p)
	}
	if p.IsTrusted(other) {
		t.Fatalf("unrelated directory must remain untrusted")
	}

	// Revoking a child beneath a trusted parent records an explicit untrusted entry.
	if !p.Untrust(child) {
		t.Fatal("Untrust(child) returned false")
	}
	if p.IsTrusted(child) {
		t.Fatalf("revoked child must not inherit parent trust: %+v", p)
	}
	if !p.IsTrusted(base) {
		t.Fatalf("revoking child must keep parent trusted: %+v", p)
	}

	// Re-trusting the child clears the restriction.
	if !p.Trust(child) || !p.IsTrusted(child) {
		t.Fatalf("re-trusting child failed: %+v", p)
	}

	// A symlink inside a trusted folder pointing to an untrusted external directory
	// must not inherit trust.
	link := filepath.Join(base, "ext-link")
	if err := os.Symlink(other, link); err == nil {
		if p.IsTrusted(link) {
			t.Fatalf("symlink escaping trusted parent must not inherit trust")
		}
	}

	// Persistence round-trip.
	store := Store{Dir: t.TempDir()}
	if err := store.SaveWorkspaceTrust(p); err != nil {
		t.Fatal(err)
	}
	loaded, err := store.LoadWorkspaceTrust()
	if err != nil {
		t.Fatal(err)
	}
	if !loaded.IsTrusted(base) || !loaded.IsTrusted(child) || loaded.IsTrusted(other) {
		t.Fatalf("loaded trust policy mismatch: %+v", loaded)
	}
}

func TestWorkspaceTrustPolicyCRUDAndMatch(t *testing.T) {
	base := t.TempDir()
	child := filepath.Join(base, "sub")
	second := t.TempDir()
	third := t.TempDir()
	if err := os.MkdirAll(child, 0o755); err != nil {
		t.Fatal(err)
	}

	var p WorkspaceTrustPolicy

	if _, err := p.AddTrusted("   "); !errors.Is(err, ErrInvalidTrustPath) {
		t.Fatalf("AddTrusted empty err = %v, want ErrInvalidTrustPath", err)
	}
	if _, err := p.AddTrusted("relative/path"); !errors.Is(err, ErrInvalidTrustPath) {
		t.Fatalf("AddTrusted relative err = %v, want ErrInvalidTrustPath", err)
	}

	addedBase, err := p.AddTrusted(base)
	if err != nil {
		t.Fatalf("AddTrusted(base) error = %v", err)
	}
	if _, err := p.AddTrusted(base); !errors.Is(err, ErrDuplicateTrustPath) {
		t.Fatalf("duplicate AddTrusted err = %v, want ErrDuplicateTrustPath", err)
	}
	if _, err := p.AddTrusted(second); err != nil {
		t.Fatalf("AddTrusted(second) error = %v", err)
	}

	// Direct and inherited match details.
	direct := p.Match(base)
	if !direct.Trusted || direct.Inherited || direct.Entry != addedBase {
		t.Fatalf("Match(base) = %+v, want direct match on %q", direct, addedBase)
	}
	inherited := p.Match(child)
	if !inherited.Trusted || !inherited.Inherited || inherited.Entry != addedBase {
		t.Fatalf("Match(child) = %+v, want inherited match on %q", inherited, addedBase)
	}

	// Explicit restriction under trusted ancestor.
	if !p.Untrust(child) {
		t.Fatal("Untrust(child) returned false")
	}
	restricted := p.Match(child)
	if restricted.Trusted || restricted.RestrictedBy == "" {
		t.Fatalf("Match(child) after Untrust = %+v, want restricted", restricted)
	}
	if !p.RemoveUntrusted(child) {
		t.Fatal("RemoveUntrusted(child) returned false")
	}
	if !p.IsTrusted(child) {
		t.Fatal("child should inherit trust again after RemoveUntrusted")
	}

	// In-place update preserves order and rejects duplicates/invalid paths.
	if _, _, err := p.UpdateTrusted(base, "not/abs"); !errors.Is(err, ErrInvalidTrustPath) {
		t.Fatalf("UpdateTrusted invalid err = %v, want ErrInvalidTrustPath", err)
	}
	if _, _, err := p.UpdateTrusted(base, second); !errors.Is(err, ErrDuplicateTrustPath) {
		t.Fatalf("UpdateTrusted duplicate err = %v, want ErrDuplicateTrustPath", err)
	}
	updated, changed, err := p.UpdateTrusted(base, third)
	if err != nil || !changed {
		t.Fatalf("UpdateTrusted(base -> third) = (%q, %v, %v), want changed", updated, changed, err)
	}
	if len(p.Trusted) != 2 || p.Trusted[0] != updated {
		t.Fatalf("UpdateTrusted should replace in place, got %+v", p.Trusted)
	}
	if p.IsTrusted(base) || !p.IsTrusted(third) {
		t.Fatalf("policy after UpdateTrusted mismatch: %+v", p)
	}

	// RemoveTrusted deletes the rule directly.
	if !p.RemoveTrusted(third) {
		t.Fatal("RemoveTrusted(third) returned false")
	}
	if p.IsTrusted(third) || len(p.Trusted) != 1 {
		t.Fatalf("policy after RemoveTrusted mismatch: %+v", p)
	}
}
