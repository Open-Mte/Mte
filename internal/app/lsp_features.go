package app

import (
	"cmp"
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"github.com/egoist/mygo/ui/editor"

	"mte/internal/lsp"
)

// lspCompletionItems adapts generic LSP completion items to MyGo's native
// completion menu. When buffer is non-nil, TextEdit ranges are reconciled
// against [req.Offset-len(req.Prefix), req.Offset]; edits that cannot be
// represented as a prefix replacement fall back to InsertText or Label.
// The caller remains responsible for requesting the server and checking the
// document version before showing the result.
func lspCompletionItems(buffer *editor.Buffer, req editor.CompletionRequest, items []lsp.CompletionItem, encoding lsp.PositionEncoding) []editor.Completion {
	var (
		text        string
		lineIndex   *lsp.LineIndex
		prefixStart = req.Offset - len(req.Prefix)
		caret       = req.Offset
	)
	if buffer != nil && prefixStart >= 0 {
		for _, item := range items {
			if item.TextEdit != nil {
				text = buffer.String()
				if caret <= len(text) {
					lineIndex, _ = lsp.NewLineIndex(text)
				}
				break
			}
		}
	}

	out := make([]editor.Completion, 0, len(items))
	for _, item := range items {
		if item.Label == "" {
			continue
		}
		insert, ok := resolveLSPCompletionTextEdit(text, lineIndex, prefixStart, caret, item.TextEdit, encoding)
		if !ok {
			insert = item.InsertText
		}
		comp := editor.Completion{
			Label:         item.Label,
			Detail:        item.Detail,
			Kind:          lspCompletionKind(item.Kind),
			Documentation: lspDocumentation(item.Documentation),
			FilterText:    item.FilterText,
		}
		if item.InsertTextFormat == lsp.InsertTextFormatSnippet {
			source := insert
			if source == "" {
				source = item.Label
			}
			if snippet, err := editor.ParseSnippet(source); err == nil {
				comp.Snippet = snippet
			}
		} else {
			comp.Insert = insert
		}
		out = append(out, comp)
	}
	return out
}

func resolveLSPCompletionTextEdit(text string, idx *lsp.LineIndex, prefixStart, caret int, edit *lsp.TextEdit, encoding lsp.PositionEncoding) (string, bool) {
	if edit == nil || idx == nil {
		return "", false
	}
	start, err := idx.PositionToOffset(edit.Range.Start, encoding)
	if err != nil {
		return "", false
	}
	end, err := idx.PositionToOffset(edit.Range.End, encoding)
	if err != nil || end < start || end != caret {
		return "", false
	}
	switch {
	case start == prefixStart:
		return edit.NewText, true
	case start < prefixStart:
		extra := text[start:prefixStart]
		if !strings.HasPrefix(edit.NewText, extra) {
			return "", false
		}
		return edit.NewText[len(extra):], true
	case start <= caret:
		return text[prefixStart:start] + edit.NewText, true
	default:
		return "", false
	}
}

func lspCompletionKind(kind int) editor.CompletionKind {
	switch kind {
	case 2: // Method
		return editor.CompletionMethod
	case 3, 4: // Function, Constructor
		return editor.CompletionFunction
	case 5, 10: // Field, Property
		return editor.CompletionField
	case 6: // Variable
		return editor.CompletionVariable
	case 7, 8, 13, 22, 25: // Class, Interface, Enum, Struct, TypeParameter
		return editor.CompletionType
	case 9: // Module
		return editor.CompletionModule
	case 14: // Keyword
		return editor.CompletionKeyword
	case 15: // Snippet
		return editor.CompletionSnippet
	case 20, 21: // EnumMember, Constant
		return editor.CompletionConstant
	default:
		return editor.CompletionText
	}
}

func lspDocumentation(value any) string {
	if value == nil {
		return ""
	}
	if text, ok := value.(string); ok {
		return text
	}
	if raw, ok := value.(map[string]any); ok {
		if text, ok := raw["value"].(string); ok {
			return text
		}
	}
	data, err := json.Marshal(value)
	if err != nil {
		return fmt.Sprint(value)
	}
	return string(data)
}

func lspDiagnostics(buffer *editor.Buffer, diagnostics []lsp.Diagnostic, encoding lsp.PositionEncoding) []editor.Diagnostic {
	if buffer == nil || len(diagnostics) == 0 {
		return nil
	}
	idx, err := lsp.NewLineIndex(buffer.String())
	if err != nil {
		return nil
	}
	result := make([]editor.Diagnostic, 0, len(diagnostics))
	for _, diagnostic := range diagnostics {
		start, err := idx.PositionToOffset(diagnostic.Range.Start, encoding)
		if err != nil {
			continue
		}
		end, err := idx.PositionToOffset(diagnostic.Range.End, encoding)
		if err != nil || end < start {
			continue
		}
		result = append(result, editor.Diagnostic{
			Start:    start,
			End:      end,
			Severity: lspDiagnosticSeverity(diagnostic.Severity),
			Message:  diagnostic.Message,
			Source:   diagnostic.Source,
		})
	}
	return result
}

func lspDiagnosticSeverity(severity int) editor.Severity {
	switch severity {
	case 1:
		return editor.SeverityError
	case 2:
		return editor.SeverityWarning
	case 3:
		return editor.SeverityInfo
	case 4:
		return editor.SeverityHint
	default:
		return editor.SeverityError
	}
}

func applyLSPTextEdits(buffer *editor.Buffer, edits []lsp.TextEdit, encoding lsp.PositionEncoding) error {
	if len(edits) == 0 {
		return nil
	}
	idx, err := lsp.NewLineIndex(buffer.String())
	if err != nil {
		return err
	}
	converted := make([]editor.Edit, 0, len(edits))
	for _, edit := range edits {
		start, err := idx.PositionToOffset(edit.Range.Start, encoding)
		if err != nil {
			return err
		}
		end, err := idx.PositionToOffset(edit.Range.End, encoding)
		if err != nil {
			return err
		}
		if end < start {
			return fmt.Errorf("LSP edit range ends before it starts")
		}
		converted = append(converted, editor.Edit{Start: start, End: end, Text: edit.NewText})
	}
	slices.SortStableFunc(converted, func(a, b editor.Edit) int {
		if c := cmp.Compare(a.Start, b.Start); c != 0 {
			return c
		}
		return cmp.Compare(a.End, b.End)
	})
	for i := 1; i < len(converted); i++ {
		if converted[i].Start < converted[i-1].End {
			return fmt.Errorf("overlapping LSP edits")
		}
	}
	buffer.Edit(converted...)
	return nil
}
