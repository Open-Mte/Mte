package lsp

import (
	"encoding/json"
	"path/filepath"
	"testing"
)

func TestFileURIRoundTrip(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "hello world", "中文.go")
	uri := FileURI(path)
	got, ok := URIPath(uri)
	if !ok {
		t.Fatalf("URIPath(%q) failed", uri)
	}
	if got != filepath.Clean(path) {
		t.Fatalf("URIPath(%q) = %q, want %q", uri, got, filepath.Clean(path))
	}
	if _, ok := URIPath("https://example.com/main.go"); ok {
		t.Fatal("non-file URI unexpectedly accepted")
	}
}

func TestFileURIWindowsPaths(t *testing.T) {
	cases := []struct {
		path string
		want string
	}{
		{`C:\Users\dev\hello world\main.go`, "file:///C:/Users/dev/hello%20world/main.go"},
		{`\\fileserver\repo\src\main.go`, "file://fileserver/repo/src/main.go"},
		{`\\fileserver\share\hello world\a.go`, "file://fileserver/share/hello%20world/a.go"},
	}
	for _, tc := range cases {
		if got := fileURIForOS(tc.path, "windows"); got != tc.want {
			t.Errorf("fileURIForOS(%q, windows) = %q, want %q", tc.path, got, tc.want)
		}
	}
}

func TestParseServerCapabilities(t *testing.T) {
	caps := ParseServerCapabilities(json.RawMessage(`{
		"positionEncoding": "utf-8",
		"textDocumentSync": {"openClose": true, "change": 2, "save": {"includeText": true}},
		"completionProvider": {"triggerCharacters": [".", ":"], "resolveProvider": true},
		"hoverProvider": true,
		"definitionProvider": {"workDoneProgress": true},
		"typeDefinitionProvider": true,
		"documentFormattingProvider": true
	}`))
	if caps.PositionEncoding != PositionEncodingUTF8 {
		t.Fatalf("encoding = %q", caps.PositionEncoding)
	}
	if !caps.SyncOpenClose || caps.SyncChange != TextDocumentSyncIncremental || !caps.SyncSave || !caps.SyncSaveIncludeText {
		t.Fatalf("sync = %+v", caps)
	}
	if !caps.Completion || !caps.CompletionResolve || len(caps.CompletionTriggerChars) != 2 {
		t.Fatalf("completion = %+v", caps)
	}
	if !caps.Hover || !caps.Definition || !caps.TypeDefinition || !caps.Formatting || caps.References {
		t.Fatalf("providers = %+v", caps)
	}

	def := ParseServerCapabilities(nil)
	if def.PositionEncoding != PositionEncodingUTF16 || !def.SyncOpenClose || def.Completion {
		t.Fatalf("defaults = %+v", def)
	}
}

func TestDecodeFeaturePayloads(t *testing.T) {
	list, err := DecodeCompletionResult(json.RawMessage(`[{"label":"Alpha"}]`))
	if err != nil || len(list.Items) != 1 || list.Items[0].Label != "Alpha" {
		t.Fatalf("array completion = %+v, %v", list, err)
	}
	list, err = DecodeCompletionResult(json.RawMessage(`{"isIncomplete":true,"items":[{"label":"Beta"}]}`))
	if err != nil || !list.IsIncomplete || len(list.Items) != 1 || list.Items[0].Label != "Beta" {
		t.Fatalf("list completion = %+v, %v", list, err)
	}

	if got := HoverText(json.RawMessage(`{"kind":"markdown","value":"func Foo()"}`)); got != "func Foo()" {
		t.Fatalf("hover markup = %q", got)
	}
	if got := HoverText(json.RawMessage(`["sig", {"language":"go","value":"var x int"}]`)); got != "sig\n\nvar x int" {
		t.Fatalf("hover array = %q", got)
	}
	if got, md := HoverMarkdown(json.RawMessage(`{"kind":"markdown","value":"**hi**"}`)); !md || got != "**hi**" {
		t.Fatalf("hover markdown = (%q, %v)", got, md)
	}
	if got, md := HoverMarkdown(json.RawMessage(`{"kind":"plaintext","value":"a <T>"}`)); md || got != "a <T>" {
		t.Fatalf("hover plaintext = (%q, %v)", got, md)
	}
	if got, md := HoverMarkdown(json.RawMessage(`[{"language":"go","value":"var x int"},"docs"]`)); !md || got != "```go\nvar x int\n```\n\n---\n\ndocs" {
		t.Fatalf("hover marked array = (%q, %v)", got, md)
	}

	locs, err := DecodeLocations(json.RawMessage(`{"uri":"file:///a.go","range":{"start":{"line":1,"character":2},"end":{"line":1,"character":5}}}`))
	if err != nil || len(locs) != 1 || locs[0].URI != "file:///a.go" || locs[0].Range.Start.Line != 1 {
		t.Fatalf("single location = %+v, %v", locs, err)
	}
	locs, err = DecodeLocations(json.RawMessage(`[{"targetUri":"file:///b.go","targetRange":{"start":{"line":3,"character":0},"end":{"line":5,"character":0}},"targetSelectionRange":{"start":{"line":4,"character":2},"end":{"line":4,"character":8}}}]`))
	if err != nil || len(locs) != 1 || locs[0].URI != "file:///b.go" || locs[0].Range.Start.Line != 4 {
		t.Fatalf("location link = %+v, %v", locs, err)
	}

	var diagParams PublishDiagnosticsParams
	if err := json.Unmarshal([]byte(`{
		"uri": "file:///tsconfig.json",
		"diagnostics": [
			{
				"range": {"start": {"line": 0, "character": 0}, "end": {"line": 0, "character": 5}},
				"severity": 2,
				"code": 65541,
				"codeDescription": {"href": "https://aka.ms/ts6"},
				"source": "json",
				"message": "Line 1\n  Line 2",
				"tags": [1],
				"data": {"fix": "remove-unused"},
				"relatedInformation": [
					{
						"location": {"uri": "file:///tsconfig.json", "range": {"start": {"line": 0, "character": 0}, "end": {"line": 0, "character": 1}}},
						"message": "related detail"
					}
				]
			},
			{
				"range": {"start": {"line": 7, "character": 4}, "end": {"line": 7, "character": 13}},
				"severity": 1,
				"code": "TS5101",
				"source": "ts",
				"message": "deprecated"
			}
		]
	}`), &diagParams); err != nil {
		t.Fatalf("unmarshal diagnostics: %v", err)
	}
	if len(diagParams.Diagnostics) != 2 {
		t.Fatalf("len(diagnostics) = %d", len(diagParams.Diagnostics))
	}
	if diagParams.Diagnostics[0].Code != "65541" || diagParams.Diagnostics[0].CodeDescription == nil || diagParams.Diagnostics[0].CodeDescription.Href != "https://aka.ms/ts6" {
		t.Fatalf("diag[0] = %+v", diagParams.Diagnostics[0])
	}
	if len(diagParams.Diagnostics[0].Tags) != 1 || diagParams.Diagnostics[0].Tags[0] != 1 {
		t.Fatalf("diag[0].Tags = %+v, want [1]", diagParams.Diagnostics[0].Tags)
	}
	if string(diagParams.Diagnostics[0].Data) != `{"fix": "remove-unused"}` {
		t.Fatalf("diag[0].Data = %s", string(diagParams.Diagnostics[0].Data))
	}
	if len(diagParams.Diagnostics[0].RelatedInformation) != 1 || diagParams.Diagnostics[0].RelatedInformation[0].Message != "related detail" {
		t.Fatalf("diag[0].RelatedInformation = %+v", diagParams.Diagnostics[0].RelatedInformation)
	}
	if diagParams.Diagnostics[1].Code != "TS5101" {
		t.Fatalf("diag[1].Code = %q, want TS5101", diagParams.Diagnostics[1].Code)
	}
	if !DiagnosticsEqual(diagParams.Diagnostics, diagParams.Diagnostics) {
		t.Fatal("DiagnosticsEqual returned false for identical slices")
	}
	modified := append([]Diagnostic(nil), diagParams.Diagnostics...)
	modified[0].Data = json.RawMessage(`{"fix": "other"}`)
	if DiagnosticsEqual(diagParams.Diagnostics, modified) {
		t.Fatal("DiagnosticsEqual returned true when diagnostic data differed")
	}
	modifiedTag := append([]Diagnostic(nil), diagParams.Diagnostics...)
	modifiedTag[0].Tags = []int{2}
	if DiagnosticsEqual(diagParams.Diagnostics, modifiedTag) {
		t.Fatal("DiagnosticsEqual returned true when diagnostic tags differed")
	}
}
