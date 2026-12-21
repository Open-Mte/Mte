package app

import (
	"testing"

	"github.com/egoist/mygo/ui/editor"

	"mte/internal/lsp"
)

func TestLSPCompletionItems(t *testing.T) {
	items := lspCompletionItems(nil, editor.CompletionRequest{}, []lsp.CompletionItem{
		{Label: "Print", Detail: "func", Kind: 3, InsertText: "Print()", Documentation: "writes output"},
		{Label: "Thing", Kind: 7},
		{Label: "Reader", Kind: 8},
		{Label: "pkg", Kind: 9},
		{Label: "Prop", Kind: 10},
		{Label: "return", Kind: 14},
		{Label: "forr", Kind: 15, InsertText: "for ${1:k}, ${2:v} := range ${3:xs} {\n\t$0\n}", InsertTextFormat: lsp.InsertTextFormatSnippet},
		{Label: "BadSnip", Kind: 15, InsertText: "${TM_FILENAME}", InsertTextFormat: lsp.InsertTextFormatSnippet},
		{Label: "MaxInt", Kind: 21},
		{Label: "Color", Kind: 16},
		{Label: "File", Kind: 17},
		{Label: "Event", Kind: 23},
	}, lsp.PositionEncodingUTF16)

	if len(items) != 12 {
		t.Fatalf("len(items) = %d, want 12", len(items))
	}
	if items[0].Kind != editor.CompletionFunction || items[0].Insert != "Print()" || items[0].Documentation != "writes output" {
		t.Fatalf("function item = %+v", items[0])
	}
	wantKinds := []editor.CompletionKind{
		editor.CompletionFunction, // 3 Function
		editor.CompletionType,     // 7 Class
		editor.CompletionType,     // 8 Interface
		editor.CompletionModule,   // 9 Module
		editor.CompletionField,    // 10 Property
		editor.CompletionKeyword,  // 14 Keyword
		editor.CompletionSnippet,  // 15 Snippet
		editor.CompletionSnippet,  // 15 Snippet (unsupported syntax falls back to Label)
		editor.CompletionConstant, // 21 Constant
		editor.CompletionText,     // 16 Color
		editor.CompletionText,     // 17 File
		editor.CompletionText,     // 23 Event
	}
	for i, want := range wantKinds {
		if items[i].Kind != want {
			t.Fatalf("items[%d] (%s) kind = %v, want %v", i, items[i].Label, items[i].Kind, want)
		}
	}
	if items[6].Snippet == nil || items[6].Insert != "" {
		t.Fatalf("parsed snippet item = %+v", items[6])
	}
	if items[7].Snippet != nil || items[7].Insert != "" {
		t.Fatalf("unsupported snippet should fall back to Label, got %+v", items[7])
	}
}

func TestLSPCompletionTextEditReconciliation(t *testing.T) {
	buffer := editor.NewBuffer("foo.ba tail")
	req := editor.CompletionRequest{Offset: 6, Prefix: "ba", Version: buffer.Version()}
	items := lspCompletionItems(buffer, req, []lsp.CompletionItem{
		{
			// Exact [prefixStart, caret] match.
			Label:    "bar",
			TextEdit: &lsp.TextEdit{Range: lsp.Range{Start: lsp.Position{Character: 4}, End: lsp.Position{Character: 6}}, NewText: "bar()"},
		},
		{
			// Wider edit covering "foo.ba" -> "foo.baz" trims matching prefix "foo.".
			Label:    "baz",
			TextEdit: &lsp.TextEdit{Range: lsp.Range{Start: lsp.Position{Character: 0}, End: lsp.Position{Character: 6}}, NewText: "foo.baz"},
		},
		{
			// Edit ending after caret cannot be represented as prefix replacement; falls back.
			Label:      "badRange",
			InsertText: "fallback",
			TextEdit:   &lsp.TextEdit{Range: lsp.Range{Start: lsp.Position{Character: 4}, End: lsp.Position{Character: 11}}, NewText: "corrupt"},
		},
		{
			// Sub-range starting inside prefix preserves leading prefix bytes.
			Label:    "bang",
			TextEdit: &lsp.TextEdit{Range: lsp.Range{Start: lsp.Position{Character: 5}, End: lsp.Position{Character: 6}}, NewText: "ang"},
		},
	}, lsp.PositionEncodingUTF16)

	wantInserts := []string{"bar()", "baz", "fallback", "bang"}
	for i, want := range wantInserts {
		if items[i].Insert != want {
			t.Fatalf("items[%d] (%s) Insert = %q, want %q", i, items[i].Label, items[i].Insert, want)
		}
	}
}

func TestLSPDiagnosticsAndEdits(t *testing.T) {
	buffer := editor.NewBuffer("a😀b\n")
	diagnostics := lspDiagnostics(buffer, []lsp.Diagnostic{{
		Range:    lsp.Range{Start: lsp.Position{Character: 1}, End: lsp.Position{Character: 9999}},
		Severity: 2, Message: "warning", Source: "server",
	}}, lsp.PositionEncodingUTF16)
	if len(diagnostics) != 1 || diagnostics[0].Start != 1 || diagnostics[0].End != 6 || diagnostics[0].Severity != editor.SeverityWarning {
		t.Fatalf("diagnostics = %+v", diagnostics)
	}
	if err := applyLSPTextEdits(buffer, []lsp.TextEdit{{
		Range: lsp.Range{Start: lsp.Position{Character: 0}, End: lsp.Position{Character: 1}}, NewText: "x",
	}, {Range: lsp.Range{Start: lsp.Position{Character: 3}, End: lsp.Position{Character: 9999}}, NewText: "!"}}, lsp.PositionEncodingUTF16); err != nil {
		t.Fatal(err)
	}
	if got := buffer.String(); got != "x😀!\n" {
		t.Fatalf("edited text = %q", got)
	}
}

func TestApplyLSPTextEditsOrderAndOverlap(t *testing.T) {
	// Multiple zero-width insertions at the same position must keep LSP array order,
	// and a zero-width insertion at the same start as a replacement must succeed
	// regardless of alphabetical order of Text.
	buffer := editor.NewBuffer("hello")
	err := applyLSPTextEdits(buffer, []lsp.TextEdit{
		{Range: lsp.Range{Start: lsp.Position{Character: 0}, End: lsp.Position{Character: 0}}, NewText: "z"},
		{Range: lsp.Range{Start: lsp.Position{Character: 0}, End: lsp.Position{Character: 0}}, NewText: "a"},
		{Range: lsp.Range{Start: lsp.Position{Character: 0}, End: lsp.Position{Character: 5}}, NewText: "world"},
	}, lsp.PositionEncodingUTF16)
	if err != nil {
		t.Fatalf("same-start insert+replace failed: %v", err)
	}
	if got := buffer.String(); got != "zaworld" {
		t.Fatalf("edited text = %q, want zaworld", got)
	}

	// True overlapping edits must still be rejected.
	for _, tc := range []struct {
		name  string
		edits []lsp.TextEdit
	}{
		{
			name: "partial overlap",
			edits: []lsp.TextEdit{
				{Range: lsp.Range{Start: lsp.Position{Character: 1}, End: lsp.Position{Character: 4}}, NewText: "x"},
				{Range: lsp.Range{Start: lsp.Position{Character: 3}, End: lsp.Position{Character: 5}}, NewText: "y"},
			},
		},
		{
			name: "same start two non-empty",
			edits: []lsp.TextEdit{
				{Range: lsp.Range{Start: lsp.Position{Character: 1}, End: lsp.Position{Character: 2}}, NewText: "x"},
				{Range: lsp.Range{Start: lsp.Position{Character: 1}, End: lsp.Position{Character: 3}}, NewText: "y"},
			},
		},
		{
			name: "insert strictly inside replacement",
			edits: []lsp.TextEdit{
				{Range: lsp.Range{Start: lsp.Position{Character: 1}, End: lsp.Position{Character: 5}}, NewText: "x"},
				{Range: lsp.Range{Start: lsp.Position{Character: 3}, End: lsp.Position{Character: 3}}, NewText: "y"},
			},
		},
	} {
		b := editor.NewBuffer("abcdef")
		if err := applyLSPTextEdits(b, tc.edits, lsp.PositionEncodingUTF16); err == nil {
			t.Fatalf("%s: expected overlap error, got text %q", tc.name, b.String())
		}
	}
}

func TestLSPDiagnosticsSkipInvalidRanges(t *testing.T) {
	buffer := editor.NewBuffer("abc")
	got := lspDiagnostics(buffer, []lsp.Diagnostic{{
		Range: lsp.Range{Start: lsp.Position{Line: 9}, End: lsp.Position{Line: 9}}, Message: "invalid",
	}}, lsp.PositionEncodingUTF16)
	if len(got) != 0 {
		t.Fatalf("invalid diagnostics = %+v", got)
	}
}
