package lsp

import (
	"bytes"
	"encoding/json"
)

// TextDocumentSyncKind values defined by LSP 3.17.
const (
	TextDocumentSyncNone        = 0
	TextDocumentSyncFull        = 1
	TextDocumentSyncIncremental = 2
)

// ServerCapabilities is the normalized subset of LSP server capabilities used
// by MTE to route editor requests and negotiate encoding and sync behavior.
type ServerCapabilities struct {
	PositionEncoding       PositionEncoding
	SyncOpenClose          bool
	SyncChange             int
	SyncSave               bool
	SyncSaveIncludeText    bool
	Completion             bool
	CompletionTriggerChars []string
	CompletionResolve      bool
	Hover                  bool
	Definition             bool
	Formatting             bool
	RangeFormatting        bool
	References             bool
	Rename                 bool
	CodeAction             bool
}

// DefaultClientCapabilities returns generic LSP 3.17 client capabilities for
// text synchronization, diagnostics, completion, hover, definition and formatting.
func DefaultClientCapabilities() map[string]any {
	return map[string]any{
		"general": map[string]any{
			"positionEncodings": []string{string(PositionEncodingUTF8), string(PositionEncodingUTF16)},
		},
		"workspace": map[string]any{
			"configuration":    true,
			"workspaceFolders": true,
		},
		"textDocument": map[string]any{
			"synchronization": map[string]any{
				"dynamicRegistration": false,
				"didSave":             true,
			},
			"completion": map[string]any{
				"dynamicRegistration": false,
				"completionItem": map[string]any{
					"snippetSupport":      true,
					"documentationFormat": []string{"markdown", "plaintext"},
					"resolveSupport": map[string]any{
						"properties": []string{"documentation", "detail", "additionalTextEdits"},
					},
				},
			},
			"hover": map[string]any{
				"dynamicRegistration": false,
				"contentFormat":       []string{"markdown", "plaintext"},
			},
			"definition": map[string]any{
				"dynamicRegistration": false,
				"linkSupport":         true,
			},
			"formatting": map[string]any{
				"dynamicRegistration": false,
			},
			"publishDiagnostics": map[string]any{
				"versionSupport": true,
			},
		},
	}
}

// ParseServerCapabilities decodes raw initialize result capabilities into a
// normalized ServerCapabilities value. Unknown or missing fields fall back to
// LSP defaults (including utf-16 position encoding).
func ParseServerCapabilities(raw json.RawMessage) ServerCapabilities {
	caps := ServerCapabilities{
		PositionEncoding: PositionEncodingUTF16,
		SyncOpenClose:    true,
		SyncChange:       TextDocumentSyncFull,
		SyncSave:         true,
	}
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return caps
	}
	var wire struct {
		PositionEncoding           string          `json:"positionEncoding"`
		TextDocumentSync           json.RawMessage `json:"textDocumentSync"`
		CompletionProvider         json.RawMessage `json:"completionProvider"`
		HoverProvider              json.RawMessage `json:"hoverProvider"`
		DefinitionProvider         json.RawMessage `json:"definitionProvider"`
		DocumentFormattingProvider json.RawMessage `json:"documentFormattingProvider"`
		DocumentRangeFormatting    json.RawMessage `json:"documentRangeFormattingProvider"`
		ReferencesProvider         json.RawMessage `json:"referencesProvider"`
		RenameProvider             json.RawMessage `json:"renameProvider"`
		CodeActionProvider         json.RawMessage `json:"codeActionProvider"`
	}
	if err := json.Unmarshal(trimmed, &wire); err != nil {
		return caps
	}
	if enc := PositionEncoding(wire.PositionEncoding); enc.valid() {
		caps.PositionEncoding = enc
	}
	parseTextDocumentSync(wire.TextDocumentSync, &caps)
	parseCompletionProvider(wire.CompletionProvider, &caps)
	caps.Hover = providerEnabled(wire.HoverProvider)
	caps.Definition = providerEnabled(wire.DefinitionProvider)
	caps.Formatting = providerEnabled(wire.DocumentFormattingProvider)
	caps.RangeFormatting = providerEnabled(wire.DocumentRangeFormatting)
	caps.References = providerEnabled(wire.ReferencesProvider)
	caps.Rename = providerEnabled(wire.RenameProvider)
	caps.CodeAction = providerEnabled(wire.CodeActionProvider)
	return caps
}

func parseTextDocumentSync(raw json.RawMessage, caps *ServerCapabilities) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return
	}
	var kind int
	if err := json.Unmarshal(trimmed, &kind); err == nil {
		caps.SyncChange = kind
		caps.SyncOpenClose = kind != TextDocumentSyncNone
		caps.SyncSave = kind != TextDocumentSyncNone
		return
	}
	var opts struct {
		OpenClose *bool           `json:"openClose"`
		Change    *int            `json:"change"`
		Save      json.RawMessage `json:"save"`
	}
	if err := json.Unmarshal(trimmed, &opts); err != nil {
		return
	}
	if opts.OpenClose != nil {
		caps.SyncOpenClose = *opts.OpenClose
	}
	if opts.Change != nil {
		caps.SyncChange = *opts.Change
	}
	saveTrimmed := bytes.TrimSpace(opts.Save)
	if len(saveTrimmed) > 0 && !bytes.Equal(saveTrimmed, []byte("null")) {
		var saveBool bool
		if err := json.Unmarshal(saveTrimmed, &saveBool); err == nil {
			caps.SyncSave = saveBool
			return
		}
		var saveObj struct {
			IncludeText bool `json:"includeText"`
		}
		if err := json.Unmarshal(saveTrimmed, &saveObj); err == nil {
			caps.SyncSave = true
			caps.SyncSaveIncludeText = saveObj.IncludeText
		}
	}
}

func parseCompletionProvider(raw json.RawMessage, caps *ServerCapabilities) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) || bytes.Equal(trimmed, []byte("false")) {
		return
	}
	caps.Completion = true
	var opts struct {
		TriggerCharacters []string `json:"triggerCharacters"`
		ResolveProvider   bool     `json:"resolveProvider"`
	}
	if err := json.Unmarshal(trimmed, &opts); err == nil {
		caps.CompletionTriggerChars = opts.TriggerCharacters
		caps.CompletionResolve = opts.ResolveProvider
	}
}

func providerEnabled(raw json.RawMessage) bool {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) || bytes.Equal(trimmed, []byte("false")) {
		return false
	}
	return true
}
