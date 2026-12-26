package lsp

import (
	"bytes"
	"encoding/json"
	"slices"
	"strings"
)

// The feature structures below cover the common editor-facing LSP messages.
// They remain generic and contain no language-specific behavior.

type TextDocumentPositionParams struct {
	TextDocument TextDocumentIdentifier `json:"textDocument"`
	Position     Position               `json:"position"`
}

type TextDocumentIdentifier struct {
	URI string `json:"uri"`
}

const (
	CompletionTriggerInvoked                         = 1
	CompletionTriggerCharacter                       = 2
	CompletionTriggerForIncompleteCompletions        = 3
)

type CompletionContext struct {
	TriggerKind      int    `json:"triggerKind"`
	TriggerCharacter string `json:"triggerCharacter,omitempty"`
}

type CompletionParams struct {
	TextDocument TextDocumentIdentifier `json:"textDocument"`
	Position     Position               `json:"position"`
	Context      *CompletionContext     `json:"context,omitempty"`
}

type CompletionList struct {
	IsIncomplete bool             `json:"isIncomplete"`
	Items        []CompletionItem `json:"items"`
}

const (
	InsertTextFormatPlainText = 1
	InsertTextFormatSnippet   = 2
)

type CompletionItem struct {
	Label               string          `json:"label"`
	Detail              string          `json:"detail,omitempty"`
	Kind                int             `json:"kind,omitempty"`
	Documentation       any             `json:"documentation,omitempty"`
	InsertText          string          `json:"insertText,omitempty"`
	InsertTextFormat    int             `json:"insertTextFormat,omitempty"`
	TextEdit            *TextEdit       `json:"textEdit,omitempty"`
	AdditionalTextEdits []TextEdit      `json:"additionalTextEdits,omitempty"`
	FilterText          string          `json:"filterText,omitempty"`
	SortText            string          `json:"sortText,omitempty"`
	Data                json.RawMessage `json:"data,omitempty"`
}

// DecodeCompletionResult decodes textDocument/completion responses, which LSP
// allows to be null, CompletionItem[], or CompletionList.
func DecodeCompletionResult(raw json.RawMessage) (CompletionList, error) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return CompletionList{}, nil
	}
	if trimmed[0] == '[' {
		var items []CompletionItem
		if err := json.Unmarshal(trimmed, &items); err != nil {
			return CompletionList{}, err
		}
		return CompletionList{Items: items}, nil
	}
	var list CompletionList
	if err := json.Unmarshal(trimmed, &list); err != nil {
		return CompletionList{}, err
	}
	return list, nil
}

type Hover struct {
	Contents json.RawMessage `json:"contents"`
	Range    *Range          `json:"range,omitempty"`
}

// HoverText extracts readable text from an LSP Hover.Contents payload
// (MarkupContent, string, MarkedString, or MarkedString[]).
func HoverText(raw json.RawMessage) string {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return ""
	}
	var s string
	if err := json.Unmarshal(trimmed, &s); err == nil {
		return strings.TrimSpace(s)
	}
	if trimmed[0] == '[' {
		var items []json.RawMessage
		if err := json.Unmarshal(trimmed, &items); err == nil {
			var parts []string
			for _, item := range items {
				if text := HoverText(item); text != "" {
					parts = append(parts, text)
				}
			}
			return strings.Join(parts, "\n\n")
		}
		return ""
	}
	var obj struct {
		Kind     string `json:"kind"`
		Language string `json:"language"`
		Value    string `json:"value"`
	}
	if err := json.Unmarshal(trimmed, &obj); err == nil {
		value := strings.TrimSpace(obj.Value)
		if value == "" {
			return ""
		}
		if obj.Language != "" && obj.Kind == "" {
			return value
		}
		return value
	}
	return ""
}

// HoverMarkdown extracts hover contents formatted for rendering and reports
// whether the content should be rendered as Markdown (true) or plain text (false).
func HoverMarkdown(raw json.RawMessage) (string, bool) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return "", false
	}
	var s string
	if err := json.Unmarshal(trimmed, &s); err == nil {
		return strings.TrimSpace(s), true
	}
	if trimmed[0] == '[' {
		var items []json.RawMessage
		if err := json.Unmarshal(trimmed, &items); err == nil {
			var parts []string
			for _, item := range items {
				if text, _ := HoverMarkdown(item); text != "" {
					parts = append(parts, text)
				}
			}
			return strings.Join(parts, "\n\n---\n\n"), len(parts) > 0
		}
		return "", false
	}
	var obj struct {
		Kind     string `json:"kind"`
		Language string `json:"language"`
		Value    string `json:"value"`
	}
	if err := json.Unmarshal(trimmed, &obj); err == nil {
		value := strings.TrimSpace(obj.Value)
		if value == "" {
			return "", false
		}
		if obj.Kind != "" {
			return value, !strings.EqualFold(obj.Kind, "plaintext")
		}
		if obj.Language != "" {
			fence := "```"
			for strings.Contains(value, fence) {
				fence += "`"
			}
			return fence + obj.Language + "\n" + value + "\n" + fence, true
		}
		return value, true
	}
	return "", false
}

type PublishDiagnosticsParams struct {
	URI         string       `json:"uri"`
	Version     *int         `json:"version,omitempty"`
	Diagnostics []Diagnostic `json:"diagnostics"`
}

// DiagnosticCode represents an LSP diagnostic code, which may be a string or an integer.
type DiagnosticCode string

func (c *DiagnosticCode) UnmarshalJSON(data []byte) error {
	trimmed := bytes.TrimSpace(data)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		*c = ""
		return nil
	}
	var s string
	if err := json.Unmarshal(trimmed, &s); err == nil {
		*c = DiagnosticCode(s)
		return nil
	}
	var num json.Number
	dec := json.NewDecoder(bytes.NewReader(trimmed))
	dec.UseNumber()
	if err := dec.Decode(&num); err == nil {
		*c = DiagnosticCode(num.String())
		return nil
	}
	*c = DiagnosticCode(string(trimmed))
	return nil
}

type DiagnosticCodeDescription struct {
	Href string `json:"href"`
}

type DiagnosticRelatedInformation struct {
	Location Location `json:"location"`
	Message  string   `json:"message"`
}

type Diagnostic struct {
	Range              Range                          `json:"range"`
	Severity           int                            `json:"severity,omitempty"`
	Code               DiagnosticCode                 `json:"code,omitempty"`
	CodeDescription    *DiagnosticCodeDescription     `json:"codeDescription,omitempty"`
	Source             string                         `json:"source,omitempty"`
	Message            string                         `json:"message"`
	Tags               []int                          `json:"tags,omitempty"`
	RelatedInformation []DiagnosticRelatedInformation `json:"relatedInformation,omitempty"`
	Data               json.RawMessage                `json:"data,omitempty"`
}

func (d Diagnostic) Equal(other Diagnostic) bool {
	if d.Range != other.Range || d.Severity != other.Severity || d.Code != other.Code || d.Source != other.Source || d.Message != other.Message {
		return false
	}
	if (d.CodeDescription == nil) != (other.CodeDescription == nil) {
		return false
	}
	if d.CodeDescription != nil && d.CodeDescription.Href != other.CodeDescription.Href {
		return false
	}
	return slices.Equal(d.Tags, other.Tags) &&
		slices.Equal(d.RelatedInformation, other.RelatedInformation) &&
		bytes.Equal(d.Data, other.Data)
}

func DiagnosticsEqual(a, b []Diagnostic) bool {
	return slices.EqualFunc(a, b, Diagnostic.Equal)
}

type Range struct {
	Start Position `json:"start"`
	End   Position `json:"end"`
}

type Location struct {
	URI   string `json:"uri"`
	Range Range  `json:"range"`
}

type LocationLink struct {
	OriginSelectionRange *Range `json:"originSelectionRange,omitempty"`
	TargetURI            string `json:"targetUri"`
	TargetRange          Range  `json:"targetRange"`
	TargetSelectionRange Range  `json:"targetSelectionRange"`
}

// DecodeLocations decodes textDocument/definition responses, which LSP allows
// to be null, Location, Location[], or LocationLink[].
func DecodeLocations(raw json.RawMessage) ([]Location, error) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return nil, nil
	}
	if trimmed[0] == '{' {
		var loc Location
		if err := json.Unmarshal(trimmed, &loc); err != nil {
			return nil, err
		}
		if loc.URI == "" {
			return nil, nil
		}
		return []Location{loc}, nil
	}
	var items []json.RawMessage
	if err := json.Unmarshal(trimmed, &items); err != nil {
		return nil, err
	}
	out := make([]Location, 0, len(items))
	for _, item := range items {
		var probe struct {
			URI       string `json:"uri"`
			TargetURI string `json:"targetUri"`
		}
		if err := json.Unmarshal(item, &probe); err != nil {
			return nil, err
		}
		if probe.TargetURI != "" {
			var link LocationLink
			if err := json.Unmarshal(item, &link); err != nil {
				return nil, err
			}
			r := link.TargetSelectionRange
			if r == (Range{}) {
				r = link.TargetRange
			}
			out = append(out, Location{URI: link.TargetURI, Range: r})
			continue
		}
		if probe.URI != "" {
			var loc Location
			if err := json.Unmarshal(item, &loc); err != nil {
				return nil, err
			}
			out = append(out, loc)
		}
	}
	return out, nil
}

type FormattingOptions map[string]any

type DocumentFormattingParams struct {
	TextDocument TextDocumentIdentifier `json:"textDocument"`
	Options      FormattingOptions      `json:"options"`
}

type DocumentRangeFormattingParams struct {
	TextDocument TextDocumentIdentifier `json:"textDocument"`
	Range        Range                  `json:"range"`
	Options      FormattingOptions      `json:"options"`
}

type TextEdit struct {
	Range   Range  `json:"range"`
	NewText string `json:"newText"`
}

type DidChangeConfigurationParams struct {
	Settings any `json:"settings"`
}

type ReferenceContext struct {
	IncludeDeclaration bool `json:"includeDeclaration"`
}

type ReferenceParams struct {
	TextDocument TextDocumentIdentifier `json:"textDocument"`
	Position     Position               `json:"position"`
	Context      ReferenceContext       `json:"context"`
}

type RenameParams struct {
	TextDocument TextDocumentIdentifier `json:"textDocument"`
	Position     Position               `json:"position"`
	NewName      string                 `json:"newName"`
}

type PrepareRenameResult struct {
	Range       *Range
	Placeholder string
}

// DecodePrepareRename decodes textDocument/prepareRename responses, which LSP
// allows to be null, Range, {range, placeholder}, or {defaultBehavior: true}.
func DecodePrepareRename(raw json.RawMessage) (PrepareRenameResult, bool, error) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return PrepareRenameResult{}, false, nil
	}
	var obj struct {
		Start           *Position `json:"start"`
		End             *Position `json:"end"`
		Range           *Range    `json:"range"`
		Placeholder     string    `json:"placeholder"`
		DefaultBehavior bool      `json:"defaultBehavior"`
	}
	if err := json.Unmarshal(trimmed, &obj); err != nil {
		return PrepareRenameResult{}, false, err
	}
	if obj.Range != nil {
		return PrepareRenameResult{Range: obj.Range, Placeholder: obj.Placeholder}, true, nil
	}
	if obj.Start != nil && obj.End != nil {
		r := Range{Start: *obj.Start, End: *obj.End}
		return PrepareRenameResult{Range: &r}, true, nil
	}
	if obj.DefaultBehavior {
		return PrepareRenameResult{}, true, nil
	}
	return PrepareRenameResult{}, false, nil
}

type VersionedTextDocumentIdentifier struct {
	URI     string `json:"uri"`
	Version *int   `json:"version"`
}

type TextDocumentEdit struct {
	TextDocument VersionedTextDocumentIdentifier `json:"textDocument"`
	Edits        []TextEdit                      `json:"edits"`
}

type WorkspaceEdit struct {
	Changes         map[string][]TextEdit `json:"changes,omitempty"`
	DocumentChanges []json.RawMessage     `json:"documentChanges,omitempty"`
}

type ApplyWorkspaceEditParams struct {
	Label string        `json:"label,omitempty"`
	Edit  WorkspaceEdit `json:"edit"`
}

// FileTextEdits groups the text edits to apply to a single document URI.
type FileTextEdits struct {
	URI   string
	Edits []TextEdit
}

// FlattenWorkspaceEdit normalizes both `changes` and `documentChanges` into an
// ordered slice of per-URI edits. Resource operations (create/rename/delete
// files) are reported via unsupportedOps so callers can decide how to handle.
func FlattenWorkspaceEdit(edit WorkspaceEdit) (files []FileTextEdits, unsupportedOps int) {
	index := make(map[string]int)
	appendEdits := func(uri string, edits []TextEdit) {
		if uri == "" || len(edits) == 0 {
			return
		}
		if idx, ok := index[uri]; ok {
			files[idx].Edits = append(files[idx].Edits, edits...)
			return
		}
		index[uri] = len(files)
		files = append(files, FileTextEdits{
			URI:   uri,
			Edits: slices.Clone(edits),
		})
	}
	if len(edit.DocumentChanges) > 0 {
		for _, raw := range edit.DocumentChanges {
			var probe struct {
				Kind string `json:"kind"`
			}
			if err := json.Unmarshal(raw, &probe); err == nil && probe.Kind != "" {
				unsupportedOps++
				continue
			}
			var docEdit TextDocumentEdit
			if err := json.Unmarshal(raw, &docEdit); err == nil {
				appendEdits(docEdit.TextDocument.URI, docEdit.Edits)
			}
		}
		return files, unsupportedOps
	}
	uris := make([]string, 0, len(edit.Changes))
	for uri := range edit.Changes {
		uris = append(uris, uri)
	}
	slices.Sort(uris)
	for _, uri := range uris {
		appendEdits(uri, edit.Changes[uri])
	}
	return files, unsupportedOps
}

type Command struct {
	Title     string            `json:"title"`
	Command   string            `json:"command"`
	Arguments []json.RawMessage `json:"arguments,omitempty"`
}

type ExecuteCommandParams struct {
	Command   string            `json:"command"`
	Arguments []json.RawMessage `json:"arguments,omitempty"`
}

type CodeActionContext struct {
	Diagnostics []Diagnostic `json:"diagnostics"`
	Only        []string     `json:"only,omitempty"`
	TriggerKind int          `json:"triggerKind,omitempty"`
}

type CodeActionParams struct {
	TextDocument TextDocumentIdentifier `json:"textDocument"`
	Range        Range                  `json:"range"`
	Context      CodeActionContext      `json:"context"`
}

type CodeAction struct {
	Title       string          `json:"title"`
	Kind        string          `json:"kind,omitempty"`
	IsPreferred bool            `json:"isPreferred,omitempty"`
	Disabled    *struct {
		Reason string `json:"reason"`
	} `json:"disabled,omitempty"`
	Edit    *WorkspaceEdit  `json:"edit,omitempty"`
	Command *Command        `json:"command,omitempty"`
	Data    json.RawMessage `json:"data,omitempty"`
	Raw     json.RawMessage `json:"-"`
}

// DecodeCodeActions decodes textDocument/codeAction responses, which LSP
// allows to contain a mix of CodeAction and legacy Command objects.
func DecodeCodeActions(raw json.RawMessage) ([]CodeAction, error) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return nil, nil
	}
	var items []json.RawMessage
	if err := json.Unmarshal(trimmed, &items); err != nil {
		return nil, err
	}
	out := make([]CodeAction, 0, len(items))
	for _, item := range items {
		var probe struct {
			Title   string          `json:"title"`
			Command json.RawMessage `json:"command"`
		}
		if err := json.Unmarshal(item, &probe); err != nil || strings.TrimSpace(probe.Title) == "" {
			continue
		}
		cmdTrim := bytes.TrimSpace(probe.Command)
		// Legacy Command has string `command` field rather than nested Command object.
		if len(cmdTrim) > 0 && cmdTrim[0] == '"' {
			var cmd Command
			if err := json.Unmarshal(item, &cmd); err == nil && cmd.Command != "" {
				out = append(out, CodeAction{
					Title:   cmd.Title,
					Command: &cmd,
					Raw:     bytes.Clone(item),
				})
			}
			continue
		}
		var act CodeAction
		if err := json.Unmarshal(item, &act); err != nil {
			continue
		}
		if act.Disabled != nil {
			continue
		}
		act.Raw = bytes.Clone(item)
		out = append(out, act)
	}
	return out, nil
}

const (
	SignatureHelpTriggerInvoked       = 1
	SignatureHelpTriggerCharacter     = 2
	SignatureHelpTriggerContentChange = 3
)

type SignatureHelpContext struct {
	TriggerKind      int    `json:"triggerKind"`
	TriggerCharacter string `json:"triggerCharacter,omitempty"`
	IsRetrigger      bool   `json:"isRetrigger"`
}

type SignatureHelpParams struct {
	TextDocument TextDocumentIdentifier `json:"textDocument"`
	Position     Position               `json:"position"`
	Context      *SignatureHelpContext  `json:"context,omitempty"`
}

type ParameterInformation struct {
	Label         json.RawMessage `json:"label"`
	Documentation json.RawMessage `json:"documentation,omitempty"`
}

type SignatureInformation struct {
	Label           string                 `json:"label"`
	Documentation   json.RawMessage        `json:"documentation,omitempty"`
	Parameters      []ParameterInformation `json:"parameters,omitempty"`
	ActiveParameter *int                   `json:"activeParameter,omitempty"`
}

type SignatureHelp struct {
	Signatures      []SignatureInformation `json:"signatures"`
	ActiveSignature int                    `json:"activeSignature"`
	ActiveParameter int                    `json:"activeParameter"`
}

// ParameterLabel extracts a readable label string for a ParameterInformation
// from either a string or a UTF-16 [start, end] offset pair into sigLabel.
func ParameterLabel(sigLabel string, raw json.RawMessage) string {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 {
		return ""
	}
	var s string
	if err := json.Unmarshal(trimmed, &s); err == nil {
		return s
	}
	var span [2]int
	if err := json.Unmarshal(trimmed, &span); err == nil && span[0] >= 0 && span[1] >= span[0] {
		// Convert UTF-16 offsets inside sigLabel.
		u16 := 0
		startByte, endByte := -1, -1
		for i, r := range sigLabel {
			if u16 == span[0] && startByte < 0 {
				startByte = i
			}
			if u16 == span[1] && endByte < 0 {
				endByte = i
				break
			}
			if r > 0xFFFF {
				u16 += 2
			} else {
				u16++
			}
		}
		if startByte >= 0 && endByte < 0 && u16 == span[1] {
			endByte = len(sigLabel)
		}
		if startByte >= 0 && endByte >= startByte && endByte <= len(sigLabel) {
			return sigLabel[startByte:endByte]
		}
	}
	return ""
}

// FormatSignatureHelpMarkdown formats a SignatureHelp response as Markdown
// suitable for rendering in the editor hover card.
func FormatSignatureHelpMarkdown(help SignatureHelp) string {
	if len(help.Signatures) == 0 {
		return ""
	}
	sigIdx := help.ActiveSignature
	if sigIdx < 0 || sigIdx >= len(help.Signatures) {
		sigIdx = 0
	}
	sig := help.Signatures[sigIdx]
	label := strings.TrimSpace(sig.Label)
	if label == "" {
		return ""
	}
	paramIdx := help.ActiveParameter
	if sig.ActiveParameter != nil {
		paramIdx = *sig.ActiveParameter
	}

	var b strings.Builder
	b.WriteString("```text\n")
	b.WriteString(label)
	b.WriteString("\n```")

	if paramIdx >= 0 && paramIdx < len(sig.Parameters) {
		p := sig.Parameters[paramIdx]
		pLabel := strings.TrimSpace(ParameterLabel(label, p.Label))
		pDoc, _ := HoverMarkdown(p.Documentation)
		if pLabel != "" || pDoc != "" {
			b.WriteString("\n\n")
			if pLabel != "" {
				b.WriteString("**`")
				b.WriteString(pLabel)
				b.WriteString("`**")
				if pDoc != "" {
					b.WriteString(" — ")
				}
			}
			b.WriteString(pDoc)
		}
	}

	if sigDoc, _ := HoverMarkdown(sig.Documentation); sigDoc != "" {
		b.WriteString("\n\n---\n\n")
		b.WriteString(sigDoc)
	}
	return b.String()
}

const (
	DocumentHighlightText  = 1
	DocumentHighlightRead  = 2
	DocumentHighlightWrite = 3
)

type DocumentHighlight struct {
	Range Range `json:"range"`
	Kind  int   `json:"kind,omitempty"`
}

const (
	InlayHintKindType      = 1
	InlayHintKindParameter = 2
)

type InlayHintParams struct {
	TextDocument TextDocumentIdentifier `json:"textDocument"`
	Range        Range                  `json:"range"`
}

type InlayHint struct {
	Position     Position        `json:"position"`
	Label        json.RawMessage `json:"label"`
	Kind         int             `json:"kind,omitempty"`
	PaddingLeft  bool            `json:"paddingLeft,omitempty"`
	PaddingRight bool            `json:"paddingRight,omitempty"`
}

// InlayHintLabel extracts plain text from either a string label or an array of
// InlayHintLabelPart objects.
func InlayHintLabel(raw json.RawMessage) string {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return ""
	}
	var s string
	if err := json.Unmarshal(trimmed, &s); err == nil {
		return s
	}
	var parts []struct {
		Value string `json:"value"`
	}
	if err := json.Unmarshal(trimmed, &parts); err == nil {
		var b strings.Builder
		for _, p := range parts {
			b.WriteString(p.Value)
		}
		return b.String()
	}
	return ""
}

type SemanticTokensParams struct {
	TextDocument TextDocumentIdentifier `json:"textDocument"`
}

type SemanticTokens struct {
	ResultID string   `json:"resultId,omitempty"`
	Data     []uint32 `json:"data"`
}

type DocumentDiagnosticParams struct {
	TextDocument     TextDocumentIdentifier `json:"textDocument"`
	Identifier       string                 `json:"identifier,omitempty"`
	PreviousResultID string                 `json:"previousResultId,omitempty"`
}

type DocumentDiagnosticReport struct {
	Kind     string       `json:"kind"` // "full" or "unchanged"
	ResultID string       `json:"resultId,omitempty"`
	Items    []Diagnostic `json:"items,omitempty"`
}

type WorkspaceSymbolParams struct {
	Query string `json:"query"`
}

type WorkspaceSymbolItem struct {
	Name          string   `json:"name"`
	Kind          int      `json:"kind"`
	ContainerName string   `json:"containerName,omitempty"`
	Location      Location `json:"location"`
}

// DecodeWorkspaceSymbols decodes workspace/symbol responses (SymbolInformation[]
// or WorkspaceSymbol[]).
func DecodeWorkspaceSymbols(raw json.RawMessage) ([]WorkspaceSymbolItem, error) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return nil, nil
	}
	var items []WorkspaceSymbolItem
	if err := json.Unmarshal(trimmed, &items); err != nil {
		return nil, err
	}
	out := make([]WorkspaceSymbolItem, 0, len(items))
	for _, it := range items {
		if strings.TrimSpace(it.Name) == "" || it.Location.URI == "" {
			continue
		}
		out = append(out, it)
	}
	return out, nil
}

const (
	FileChangeCreated = 1
	FileChangeChanged = 2
	FileChangeDeleted = 3
)

type FileEvent struct {
	URI  string `json:"uri"`
	Type int    `json:"type"`
}

type DidChangeWatchedFilesParams struct {
	Changes []FileEvent `json:"changes"`
}
