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
	RelatedInformation []DiagnosticRelatedInformation `json:"relatedInformation,omitempty"`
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
	return slices.Equal(d.RelatedInformation, other.RelatedInformation)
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

type TextEdit struct {
	Range   Range  `json:"range"`
	NewText string `json:"newText"`
}

type DidChangeConfigurationParams struct {
	Settings any `json:"settings"`
}
