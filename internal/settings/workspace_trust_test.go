package settings

import (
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
