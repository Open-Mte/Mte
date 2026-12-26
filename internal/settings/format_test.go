package settings

import (
	"encoding/json"
	"os"
	"slices"
	"testing"
)

func TestParseAndStoreFlatFormatSettings(t *testing.T) {
	store := Store{Dir: t.TempDir()}

	excludes, err := ParseFormatOnSaveExclude(`["Markdown", "markdown", " yaml "]`)
	if err != nil {
		t.Fatalf("ParseFormatOnSaveExclude: %v", err)
	}
	if !slices.Equal(excludes, []string{"markdown", "yaml"}) {
		t.Fatalf("excludes = %v", excludes)
	}

	cmds, err := ParseFormatCommands(`{
		"Rust": "rustfmt --edition 2024",
		"typescript": "prettier --stdin-filepath {file}",
		"lua": ["stylua", "--stdin-filepath", "{file}", "-"]
	}`)
	if err != nil {
		t.Fatalf("ParseFormatCommands: %v", err)
	}
	if cmds["rust"] != "rustfmt --edition 2024" {
		t.Fatalf("rust command = %q", cmds["rust"])
	}
	if cmds["lua"] != "stylua --stdin-filepath {file} -" {
		t.Fatalf("lua command = %q", cmds["lua"])
	}

	if err := store.Save("", Values{
		FormatOnSave:        "true",
		FormatFixOnSave:     "true",
		FormatOnSaveExclude: FormatFormatOnSaveExclude(excludes),
		FormatCommands:      FormatFormatCommands(cmds),
	}); err != nil {
		t.Fatalf("Save: %v", err)
	}

	// Verify flat dot-separated keys on disk matching lsp.servers / files.exclude style.
	data, err := os.ReadFile(store.Path(""))
	if err != nil {
		t.Fatalf("ReadFile: %v", err)
	}
	var disk map[string]any
	if err := json.Unmarshal(data, &disk); err != nil {
		t.Fatalf("disk json: %v", err)
	}
	if disk["format.onSave"] != "true" || disk["format.fixOnSave"] != "true" {
		t.Fatalf("unexpected scalar format keys on disk: %s", string(data))
	}
	if _, ok := disk["format.onSaveExclude"].([]any); !ok {
		t.Fatalf("expected JSON array for format.onSaveExclude, got %T: %s", disk["format.onSaveExclude"], string(data))
	}
	if _, ok := disk["format.commands"].(map[string]any); !ok {
		t.Fatalf("expected JSON object for format.commands, got %T: %s", disk["format.commands"], string(data))
	}
	if _, legacy := disk["format"]; legacy {
		t.Fatalf("unexpected legacy nested format key on disk: %s", string(data))
	}

	loaded, err := store.Load("")
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if loaded[FormatOnSave] != "true" || loaded[FormatFixOnSave] != "true" {
		t.Fatalf("loaded bool keys = %q / %q", loaded[FormatOnSave], loaded[FormatFixOnSave])
	}
	parsedCmds, err := ParseFormatCommands(loaded[FormatCommands])
	if err != nil || parsedCmds["typescript"] != "prettier --stdin-filepath {file}" {
		t.Fatalf("round-trip format.commands = (%+v, %v)", parsedCmds, err)
	}
}

func TestLoadFormatBoolLiterals(t *testing.T) {
	store := Store{Dir: t.TempDir()}
	// Native JSON bool literals for format.onSave / format.fixOnSave load cleanly.
	if err := os.WriteFile(store.Path(""), []byte(`{"format.onSave": true, "format.fixOnSave": false}`), 0o600); err != nil {
		t.Fatal(err)
	}
	loadedBool, err := store.Load("")
	if err != nil || loadedBool[FormatOnSave] != "true" || loadedBool[FormatFixOnSave] != "false" {
		t.Fatalf("bool literal load = (%+v, %v)", loadedBool, err)
	}
}

func TestMergeFormatConfigs(t *testing.T) {
	tr, fa := true, false
	base := FormatConfig{
		OnSave:        &tr,
		OnSaveExclude: []string{"markdown"},
		Commands: map[string]string{
			"rust":       "rustfmt --edition 2024",
			"typescript": "prettier --stdin-filepath {file}",
		},
	}
	overlay := FormatConfig{
		OnSave: &fa,
		Commands: map[string]string{
			"typescript": "biome format --stdin-file-path {file}",
		},
	}
	merged := MergeFormatConfigs(base, overlay)
	if merged.OnSave == nil || *merged.OnSave {
		t.Fatalf("merged OnSave = %v, want false", merged.OnSave)
	}
	if !slices.Equal(merged.OnSaveExclude, []string{"markdown"}) {
		t.Fatalf("merged OnSaveExclude = %v", merged.OnSaveExclude)
	}
	if merged.Commands["rust"] != "rustfmt --edition 2024" {
		t.Fatalf("merged rust = %q", merged.Commands["rust"])
	}
	if merged.Commands["typescript"] != "biome format --stdin-file-path {file}" {
		t.Fatalf("merged typescript = %q", merged.Commands["typescript"])
	}
}

func TestSplitCommandArgs(t *testing.T) {
	args, err := SplitCommandArgs(`"my tool/prettier" --stdin-filepath '{file}' --tab-width 2`)
	if err != nil {
		t.Fatalf("SplitCommandArgs: %v", err)
	}
	want := []string{"my tool/prettier", "--stdin-filepath", "{file}", "--tab-width", "2"}
	if !slices.Equal(args, want) {
		t.Fatalf("args = %#v, want %#v", args, want)
	}
	if _, err := SplitCommandArgs(`prettier "unterminated`); err == nil {
		t.Fatal("expected error for unterminated quote")
	}
}

func TestFormatPolicyRoundTrip(t *testing.T) {
	store := Store{Dir: t.TempDir()}
	var p FormatPolicy
	rec := `["/proj","/proj/node_modules/.bin/prettier","--stdin-filepath"]`
	if !p.Approve(rec) {
		t.Fatal("expected first Approve to return true")
	}
	if p.Approve(rec) {
		t.Fatal("expected duplicate Approve to return false")
	}
	if !p.IsApproved(rec) {
		t.Fatal("expected record to be approved")
	}
	if err := store.SaveFormatPolicy(p); err != nil {
		t.Fatalf("SaveFormatPolicy: %v", err)
	}
	loaded, err := store.LoadFormatPolicy()
	if err != nil {
		t.Fatalf("LoadFormatPolicy: %v", err)
	}
	if !loaded.IsApproved(rec) {
		t.Fatal("loaded policy missing approved record")
	}
}
