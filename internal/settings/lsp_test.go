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
