package app

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"

	"mte/internal/loc"
	"mte/internal/lsp"
	"mte/internal/textfile"
)

func TestFormatProblemsCopyVSCodeFormat(t *testing.T) {
	items := []lspProblem{
		{
			Path:      "/ws/tsconfig.json",
			URI:       "file:///ws/tsconfig.json",
			Owner:     "typescript",
			Line:      8,
			Column:    5,
			EndLine:   8,
			EndColumn: 14,
			Severity:  editor.SeverityError,
			Message:   "Option 'baseUrl' is deprecated.\n  Visit https://aka.ms/ts6",
			Source:    "ts",
			Code:      "5101",
			CodeHref:  "https://aka.ms/ts6",
			Related: []lspProblemRelated{{
				Path:      "/ws/tsconfig.json",
				URI:       "file:///ws/tsconfig.json",
				Line:      1,
				Column:    1,
				EndLine:   1,
				EndColumn: 2,
				Message:   "Related location",
			}},
		},
	}

	raw := formatProblemsCopyJSON(items)
	var decoded []map[string]any
	if err := json.Unmarshal([]byte(raw), &decoded); err != nil {
		t.Fatalf("formatProblemsCopyJSON invalid JSON: %v\n%s", err, raw)
	}
	if len(decoded) != 1 {
		t.Fatalf("len(decoded) = %d, want 1", len(decoded))
	}
	entry := decoded[0]
	if entry["resource"] != "/ws/tsconfig.json" || entry["owner"] != "typescript" || entry["source"] != "ts" {
		t.Fatalf("entry metadata = %+v", entry)
	}
	if entry["severity"] != float64(8) {
		t.Fatalf("severity = %v, want 8", entry["severity"])
	}
	if entry["startLineNumber"] != float64(8) || entry["startColumn"] != float64(5) ||
		entry["endLineNumber"] != float64(8) || entry["endColumn"] != float64(14) {
		t.Fatalf("entry range = %+v", entry)
	}
	codeObj, ok := entry["code"].(map[string]any)
	if !ok || codeObj["value"] != "5101" || codeObj["target"] != "https://aka.ms/ts6" {
		t.Fatalf("code = %#v", entry["code"])
	}
	relList, ok := entry["relatedInformation"].([]any)
	if !ok || len(relList) != 1 {
		t.Fatalf("relatedInformation = %#v", entry["relatedInformation"])
	}

	if got := formatProblemsCopyMessages(items); got != items[0].Message {
		t.Fatalf("formatProblemsCopyMessages = %q, want %q", got, items[0].Message)
	}
}

func TestProblemsPanelDetailsCollapseAndCopy(t *testing.T) {
	ws := t.TempDir()
	tsPath := filepath.Join(ws, "tsconfig.json")
	if err := os.WriteFile(tsPath, []byte("{\n  \"compilerOptions\": {\n    \"baseUrl\": \".\"\n  }\n}\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	a := newApp(ws)
	tsURI := lsp.FileURI(tsPath)
	msg1 := "Option 'baseUrl' is deprecated.\n  Visit https://aka.ms/ts6 for migration."
	msg2 := "Unable to load schema.\n  Error: socket hang up."
	srv := &lspManagedServer{
		spec:  &resolvedLSPServer{name: "tsserver"},
		state: lspStateReady,
		diagnostics: map[string][]lsp.Diagnostic{
			tsURI: {
				{
					Range:    lsp.Range{Start: lsp.Position{Line: 2, Character: 4}, End: lsp.Position{Line: 2, Character: 13}},
					Severity: 1,
					Source:   "ts",
					Message:  msg1,
				},
				{
					Range:           lsp.Range{Start: lsp.Position{Line: 0, Character: 0}, End: lsp.Position{Line: 0, Character: 1}},
					Severity:        2,
					Code:            "65541",
					CodeDescription: &lsp.DiagnosticCodeDescription{Href: "https://example.com/schema"},
					Source:          "json",
					Message:         msg2,
					RelatedInformation: []lsp.DiagnosticRelatedInformation{{
						Location: lsp.Location{
							URI:   tsURI,
							Range: lsp.Range{Start: lsp.Position{Line: 0, Character: 0}, End: lsp.Position{Line: 0, Character: 1}},
						},
						Message: "Schema lookup failed here",
					}},
				},
			},
		},
	}
	a.lsp.servers[lspServerKey{program: "tsserver", root: ws}] = srv
	a.lsp.bumpDiagnostics()

	tt := ui.NewTester(func() {
		ui.Box().Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
			a.problemsPanelView()
		})
	}, 900, 400)
	tt.Frame()

	joined := strings.Join(tt.Texts(), "\n")
	for _, want := range []string{
		"tsconfig.json",
		filepath.Base(ws),
		"Option 'baseUrl' is deprecated.",
		"Visit https://aka.ms/ts6 for migration.",
		"ts",
		formatProblemPosition(3, 5),
		"Unable to load schema.",
		"Error: socket hang up.",
		"json(65541)",
		formatProblemPosition(1, 1),
		"Schema lookup failed here",
	} {
		if !strings.Contains(joined, want) {
			t.Fatalf("Problems panel missing %q in:\n%s", want, joined)
		}
	}

	// Clicking the first problem selects it; Cmd+C copies VS Code JSON.
	if err := tt.Click(msg1); err != nil {
		t.Fatalf("click first problem: %v", err)
	}
	tt.Key(ui.Cmd, ui.KeyC)
	tt.Frame()
	var copied []map[string]any
	if err := json.Unmarshal([]byte(tt.Clipboard()), &copied); err != nil {
		t.Fatalf("Cmd+C clipboard is not JSON: %v (%q)", err, tt.Clipboard())
	}
	if len(copied) != 1 || copied[0]["message"] != msg1 || copied[0]["source"] != "ts" {
		t.Fatalf("Cmd+C copied = %+v", copied)
	}

	// Right-click context menu offers Copy, Copy Message, and Open Documentation.
	if err := tt.RightClick(msg2); err != nil {
		t.Fatalf("right click second problem: %v", err)
	}
	menu := openMenuLabels(tt)
	if len(menu) < 2 || menu[0] != loc.Copy() || menu[1] != loc.LspCopyMessage() {
		t.Fatalf("context menu labels = %q, want [%q, %q, ...]", menu, loc.Copy(), loc.LspCopyMessage())
	}
	chooseMenuItem(t, tt, loc.LspCopyMessage())
	if got := tt.Clipboard(); got != msg2 {
		t.Fatalf("Copy Message clipboard = %q, want %q", got, msg2)
	}

	// Right-click on file header copies all problems in that file.
	if err := tt.RightClick("tsconfig.json"); err != nil {
		t.Fatalf("right click file header: %v", err)
	}
	chooseMenuItem(t, tt, loc.Copy())
	var fileCopied []map[string]any
	if err := json.Unmarshal([]byte(tt.Clipboard()), &fileCopied); err != nil {
		t.Fatalf("file header Copy clipboard is not JSON: %v (%q)", err, tt.Clipboard())
	}
	if len(fileCopied) != 2 {
		t.Fatalf("file header Copy count = %d, want 2", len(fileCopied))
	}

	// Collapsing file header hides problems; clicking again expands them.
	if err := tt.Click("tsconfig.json"); err != nil {
		t.Fatalf("click file header to collapse: %v", err)
	}
	if strings.Contains(strings.Join(tt.Texts(), "\n"), "Option 'baseUrl' is deprecated.") {
		t.Fatal("problem still visible after collapsing file header")
	}
	if err := tt.Click("tsconfig.json"); err != nil {
		t.Fatalf("click file header to expand: %v", err)
	}
	if !strings.Contains(strings.Join(tt.Texts(), "\n"), "Option 'baseUrl' is deprecated.") {
		t.Fatal("problem not restored after expanding file header")
	}

	if u := tt.Untracked(); len(u) > 0 {
		t.Fatalf("untracked signal reads: %+v", u)
	}
	if se := tt.StaticEffects(); len(se) > 0 {
		t.Fatalf("static effects: %+v", se)
	}
}

func TestEditorDiagnosticHoverDetailsCopyAndViewProblem(t *testing.T) {
	ws := t.TempDir()
	modPath := filepath.Join(ws, "go.mod")
	content := "module example.com/demo\n\nrequire (\n\tgithub.com/example/dep v0.1.0 // indirect\n)\n"
	if err := os.WriteFile(modPath, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}

	a := newApp(ws)
	text, f, err := textfile.OpenPreferred(modPath, "", "")
	if err != nil {
		t.Fatal(err)
	}
	doc := a.textDocument(modPath, text, f)
	a.initTextDocument(doc, nil)
	a.addTab(doc, 0, 0, false, nil)

	modURI := lsp.FileURI(modPath)
	diagMsg := "github.com/example/dep should be direct\n  Run go mod tidy to fix."
	lspDiag := lsp.Diagnostic{
		Range:           lsp.Range{Start: lsp.Position{Line: 3, Character: 31}, End: lsp.Position{Line: 3, Character: 42}},
		Severity:        2,
		Code:            "tidy",
		CodeDescription: &lsp.DiagnosticCodeDescription{Href: "https://go.dev/ref/mod#go-mod-tidy"},
		Source:          "go mod tidy",
		Message:         diagMsg,
		RelatedInformation: []lsp.DiagnosticRelatedInformation{{
			Location: lsp.Location{
				URI:   modURI,
				Range: lsp.Range{Start: lsp.Position{Line: 0, Character: 0}, End: lsp.Position{Line: 0, Character: 6}},
			},
			Message: "declared in module root",
		}},
	}
	a.lsp.servers[lspServerKey{program: "gopls", root: ws}] = &lspManagedServer{
		spec:        &resolvedLSPServer{name: "gopls"},
		state:       lspStateReady,
		diagnostics: map[string][]lsp.Diagnostic{modURI: {lspDiag}},
	}
	a.lsp.bumpDiagnostics()
	doc.edit.SetDiagnostics(doc.edit.Buffer.Version(), lspDiagnostics(doc.edit.Buffer, []lsp.Diagnostic{lspDiag}, lsp.PositionEncodingUTF8))

	tt := ui.NewTester(func() {
		a.bindEditingAssist(doc)
		editor.View(doc.edit).Style(s.Width(s.Fill), s.Height(s.Fill))
	}, 900, 420)
	tt.Frame()

	// Move cursor onto diagnostic and trigger ShowHover.
	diags := doc.edit.Diagnostics()
	if len(diags) != 1 {
		t.Fatalf("len(diags) = %d, want 1", len(diags))
	}
	doc.edit.GoTo(doc.edit.Buffer.Pos(diags[0].Start + 1))
	doc.edit.Run(editor.ShowHover)
	tt.Frame()

	joined := strings.Join(tt.Texts(), "\n")
	for _, want := range []string{
		"github.com/example/dep should be direct",
		"Run go mod tidy to fix.",
		"go mod tidy(tidy)",
		"declared in module root",
		loc.LspViewProblem(),
		loc.LspCopyMessage(),
		loc.Copy(),
	} {
		if !strings.Contains(joined, want) {
			t.Fatalf("Diagnostic hover missing %q in:\n%s", want, joined)
		}
	}
	if strings.Contains(joined, "https://go.dev/ref/mod#go-mod-tidy") {
		t.Fatalf("Diagnostic hover should attach CodeHref to inline code link instead of rendering raw URL line:\n%s", joined)
	}

	// Click Copy Message in hover footer.
	if err := tt.Click(loc.LspCopyMessage()); err != nil {
		t.Fatalf("click hover Copy Message: %v", err)
	}
	if got := tt.Clipboard(); got != diagMsg {
		t.Fatalf("hover Copy Message clipboard = %q, want %q", got, diagMsg)
	}

	// Click Copy in hover footer.
	if err := tt.Click(loc.Copy()); err != nil {
		t.Fatalf("click hover Copy: %v", err)
	}
	var copied []map[string]any
	if err := json.Unmarshal([]byte(tt.Clipboard()), &copied); err != nil {
		t.Fatalf("hover Copy clipboard is not JSON: %v (%q)", err, tt.Clipboard())
	}
	if len(copied) != 1 || copied[0]["source"] != "go mod tidy" || copied[0]["message"] != diagMsg {
		t.Fatalf("hover Copy decoded = %+v", copied)
	}

	// Click View Problem in hover footer -> opens Problems panel and selects this problem.
	if err := tt.Click(loc.LspViewProblem()); err != nil {
		t.Fatalf("click hover View Problem: %v", err)
	}
	if !a.terminals.visible.Peek() || a.terminals.tab.Peek() != bottomTabProblems {
		t.Fatalf("View Problem did not open Problems panel: visible=%v tab=%v", a.terminals.visible.Peek(), a.terminals.tab.Peek())
	}
	if sel := a.lsp.selectedProblem.Peek(); !strings.Contains(sel, "go mod tidy") {
		t.Fatalf("View Problem did not select problem: selected=%q", sel)
	}

	if u := tt.Untracked(); len(u) > 0 {
		t.Fatalf("untracked signal reads: %+v", u)
	}
	if se := tt.StaticEffects(); len(se) > 0 {
		t.Fatalf("static effects: %+v", se)
	}
}
