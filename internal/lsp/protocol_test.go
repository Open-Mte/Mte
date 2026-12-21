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

func TestParseServerCapabilities(t *testing.T) {
	caps := ParseServerCapabilities(json.RawMessage(`{
		"positionEncoding": "utf-8",
		"textDocumentSync": {"openClose": true, "change": 2, "save": {"includeText": true}},
		"completionProvider": {"triggerCharacters": [".", ":"], "resolveProvider": true},
		"hoverProvider": true,
		"definitionProvider": {"workDoneProgress": true},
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
	if !caps.Hover || !caps.Definition || !caps.Formatting || caps.References {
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
}
