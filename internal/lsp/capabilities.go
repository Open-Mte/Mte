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
	TypeDefinition         bool
	Formatting             bool
	RangeFormatting        bool
	References                  bool
	Rename                      bool
	RenamePrepare               bool
	CodeAction                  bool
	CodeActionResolve           bool
	SignatureHelp               bool
	SignatureHelpTriggerChars   []string
	SignatureHelpRetriggerChars []string
	DocumentHighlight           bool
	InlayHint                   bool
	SemanticTokensFull          bool
	SemanticTokenTypes          []string
	DiagnosticPull              bool
	DiagnosticIdentifier        string
	WorkspaceSymbol             bool
}

// DefaultClientCapabilities returns generic LSP 3.17 client capabilities for
// text synchronization, diagnostics, completion, hover, definition and formatting.
func DefaultClientCapabilities() map[string]any {
	return map[string]any{
		"general": map[string]any{
			"positionEncodings": []string{string(PositionEncodingUTF8), string(PositionEncodingUTF16)},
		},
		"workspace": map[string]any{
			"applyEdit":        true,
			"configuration":    true,
			"workspaceFolders": true,
			"workspaceEdit": map[string]any{
				"documentChanges": true,
			},
			"didChangeWatchedFiles": map[string]any{
				"dynamicRegistration": false,
			},
			"symbol": map[string]any{
				"dynamicRegistration": false,
			},
			"inlayHint": map[string]any{
				"refreshSupport": true,
			},
			"semanticTokens": map[string]any{
				"refreshSupport": true,
			},
			"diagnostics": map[string]any{
				"refreshSupport": true,
			},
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
			"typeDefinition": map[string]any{
				"dynamicRegistration": false,
				"linkSupport":         true,
			},
			"references": map[string]any{
				"dynamicRegistration": false,
			},
			"rename": map[string]any{
				"dynamicRegistration": false,
				"prepareSupport":      true,
			},
			"codeAction": map[string]any{
				"dynamicRegistration": false,
				"codeActionLiteralSupport": map[string]any{
					"codeActionKind": map[string]any{
						"valueSet": []string{
							"",
							"quickfix",
							"refactor",
							"refactor.extract",
							"refactor.inline",
							"refactor.rewrite",
							"source",
							"source.organizeImports",
							"source.fixAll",
						},
					},
				},
				"isPreferredSupport": true,
				"resolveSupport": map[string]any{
					"properties": []string{"edit"},
				},
			},
			"signatureHelp": map[string]any{
				"dynamicRegistration": false,
				"signatureInformation": map[string]any{
					"documentationFormat": []string{"markdown", "plaintext"},
					"parameterInformation": map[string]any{
						"labelOffsetSupport": true,
					},
					"activeParameterSupport": true,
				},
				"contextSupport": true,
			},
			"formatting": map[string]any{
				"dynamicRegistration": false,
			},
			"publishDiagnostics": map[string]any{
				"relatedInformation":     true,
				"versionSupport":         true,
				"codeDescriptionSupport": true,
				"dataSupport":            true,
			},
			"documentHighlight": map[string]any{
				"dynamicRegistration": false,
			},
			"inlayHint": map[string]any{
				"dynamicRegistration": false,
			},
			"semanticTokens": map[string]any{
				"dynamicRegistration": false,
				"requests": map[string]any{
					"full": true,
				},
				"tokenTypes": []string{
					"namespace", "type", "class", "enum", "interface", "struct", "typeParameter",
					"parameter", "variable", "property", "enumMember", "event", "function", "method",
					"macro", "keyword", "modifier", "comment", "string", "number", "regexp", "operator",
					"decorator",
				},
				"tokenModifiers": []string{
					"declaration", "definition", "readonly", "static", "deprecated",
					"abstract", "async", "modification", "documentation", "defaultLibrary",
				},
				"formats": []string{"relative"},
			},
			"diagnostic": map[string]any{
				"dynamicRegistration": false,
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
		TypeDefinitionProvider     json.RawMessage `json:"typeDefinitionProvider"`
		DocumentFormattingProvider json.RawMessage `json:"documentFormattingProvider"`
		DocumentRangeFormatting    json.RawMessage `json:"documentRangeFormattingProvider"`
		ReferencesProvider         json.RawMessage `json:"referencesProvider"`
		RenameProvider             json.RawMessage `json:"renameProvider"`
		CodeActionProvider         json.RawMessage `json:"codeActionProvider"`
		SignatureHelpProvider      json.RawMessage `json:"signatureHelpProvider"`
		DocumentHighlightProvider  json.RawMessage `json:"documentHighlightProvider"`
		InlayHintProvider          json.RawMessage `json:"inlayHintProvider"`
		SemanticTokensProvider     json.RawMessage `json:"semanticTokensProvider"`
		DiagnosticProvider         json.RawMessage `json:"diagnosticProvider"`
		WorkspaceSymbolProvider    json.RawMessage `json:"workspaceSymbolProvider"`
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
	caps.TypeDefinition = providerEnabled(wire.TypeDefinitionProvider)
	caps.Formatting = providerEnabled(wire.DocumentFormattingProvider)
	caps.RangeFormatting = providerEnabled(wire.DocumentRangeFormatting)
	caps.References = providerEnabled(wire.ReferencesProvider)
	parseRenameProvider(wire.RenameProvider, &caps)
	parseCodeActionProvider(wire.CodeActionProvider, &caps)
	parseSignatureHelpProvider(wire.SignatureHelpProvider, &caps)
	caps.DocumentHighlight = providerEnabled(wire.DocumentHighlightProvider)
	caps.InlayHint = providerEnabled(wire.InlayHintProvider)
	parseSemanticTokensProvider(wire.SemanticTokensProvider, &caps)
	parseDiagnosticProvider(wire.DiagnosticProvider, &caps)
	caps.WorkspaceSymbol = providerEnabled(wire.WorkspaceSymbolProvider)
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

func parseRenameProvider(raw json.RawMessage, caps *ServerCapabilities) {
	if !providerEnabled(raw) {
		return
	}
	caps.Rename = true
	var opts struct {
		PrepareProvider bool `json:"prepareProvider"`
	}
	if err := json.Unmarshal(raw, &opts); err == nil {
		caps.RenamePrepare = opts.PrepareProvider
	}
}

func parseCodeActionProvider(raw json.RawMessage, caps *ServerCapabilities) {
	if !providerEnabled(raw) {
		return
	}
	caps.CodeAction = true
	var opts struct {
		ResolveProvider bool `json:"resolveProvider"`
	}
	if err := json.Unmarshal(raw, &opts); err == nil {
		caps.CodeActionResolve = opts.ResolveProvider
	}
}

func parseSignatureHelpProvider(raw json.RawMessage, caps *ServerCapabilities) {
	if !providerEnabled(raw) {
		return
	}
	caps.SignatureHelp = true
	var opts struct {
		TriggerCharacters   []string `json:"triggerCharacters"`
		RetriggerCharacters []string `json:"retriggerCharacters"`
	}
	if err := json.Unmarshal(raw, &opts); err == nil {
		caps.SignatureHelpTriggerChars = opts.TriggerCharacters
		caps.SignatureHelpRetriggerChars = opts.RetriggerCharacters
	}
}

func parseSemanticTokensProvider(raw json.RawMessage, caps *ServerCapabilities) {
	if !providerEnabled(raw) {
		return
	}
	var opts struct {
		Legend struct {
			TokenTypes []string `json:"tokenTypes"`
		} `json:"legend"`
		Full json.RawMessage `json:"full"`
	}
	if err := json.Unmarshal(raw, &opts); err != nil {
		return
	}
	if len(opts.Legend.TokenTypes) == 0 {
		return
	}
	// If `full` is omitted or truthy (bool true or object), full semantic tokens are supported.
	fullTrim := bytes.TrimSpace(opts.Full)
	if len(fullTrim) > 0 && (bytes.Equal(fullTrim, []byte("false")) || bytes.Equal(fullTrim, []byte("null"))) {
		return
	}
	caps.SemanticTokensFull = true
	caps.SemanticTokenTypes = opts.Legend.TokenTypes
}

func parseDiagnosticProvider(raw json.RawMessage, caps *ServerCapabilities) {
	if !providerEnabled(raw) {
		return
	}
	caps.DiagnosticPull = true
	var opts struct {
		Identifier string `json:"identifier"`
	}
	if err := json.Unmarshal(raw, &opts); err == nil {
		caps.DiagnosticIdentifier = opts.Identifier
	}
}
