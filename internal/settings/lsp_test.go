package settings

import "testing"

func TestLSPServersSaveAndLoad(t *testing.T) {
	store := Store{Dir: t.TempDir()}
	disabled := false
	raw := FormatLSPServers(map[string]LSPServerConfig{
		"Go": {
			Command:  []string{"gopls", "-remote=auto"},
			Settings: map[string]any{"gopls": map[string]any{"staticcheck": true}},
		},
		"markdown": {Enabled: &disabled},
	})
	if err := store.Save("", Values{LSPServers: raw}); err != nil {
		t.Fatalf("Save: %v", err)
	}
	loaded, err := store.Load("")
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	parsed, err := ParseLSPServers(loaded[LSPServers])
	if err != nil {
		t.Fatalf("ParseLSPServers: %v", err)
	}
	if len(parsed) != 2 {
		t.Fatalf("parsed = %+v", parsed)
	}
	if got := parsed["go"].Command; len(got) != 2 || got[0] != "gopls" {
		t.Fatalf("go command = %+v", got)
	}
	if !parsed["markdown"].IsDisabled() {
		t.Fatalf("markdown disabled = false, want true")
	}
	if _, err := ParseLSPServers(`[]`); err == nil {
		t.Fatal("non-object lsp.servers unexpectedly accepted")
	}
}

func TestLSPPolicySaveLoadAndTransitions(t *testing.T) {
	store := Store{Dir: t.TempDir()}
	root := t.TempDir()
	rec := `["` + root + `","/usr/local/bin/gopls"]`

	policy, err := store.LoadLSPPolicy()
	if err != nil {
		t.Fatalf("LoadLSPPolicy empty: %v", err)
	}
	if policy.IsApproved(root, rec) || policy.Excludes(root) {
		t.Fatalf("unexpected initial policy: %+v", policy)
	}

	if !policy.Approve(root, rec) {
		t.Fatal("Approve returned false")
	}
	if !policy.IsApproved(root, rec) {
		t.Fatal("expected approved")
	}
	if !policy.Ignore(root) {
		t.Fatal("Ignore returned false")
	}
	if !policy.Excludes(root) || !policy.IsIgnored(root) || policy.IsDisabled(root) {
		t.Fatalf("unexpected ignored state: %+v", policy)
	}
	if !policy.Disable(root, func(r string) bool { return r == rec }) {
		t.Fatal("Disable returned false")
	}
	if !policy.IsDisabled(root) || policy.IsIgnored(root) || policy.IsApproved(root, rec) {
		t.Fatalf("unexpected disabled state: %+v", policy)
	}
	if err := store.SaveLSPPolicy(policy); err != nil {
		t.Fatalf("SaveLSPPolicy: %v", err)
	}
	reloaded, err := store.LoadLSPPolicy()
	if err != nil {
		t.Fatalf("LoadLSPPolicy: %v", err)
	}
	if !reloaded.IsDisabled(root) || reloaded.IsApproved(root, rec) {
		t.Fatalf("reloaded policy = %+v", reloaded)
	}
	if !reloaded.Approve(root, rec) || reloaded.IsDisabled(root) || !reloaded.IsApproved(root, rec) {
		t.Fatalf("re-approve after disable failed: %+v", reloaded)
	}
}
