package app

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"

	"mte/internal/loc"
	"mte/internal/lsp"
	"mte/internal/settings"
	"mte/internal/textfile"
)

func TestLSPLanguageIDAndProjectRoot(t *testing.T) {
	if got := lspLanguageID(editor.LanguageNamed("Go"), "main.go"); got != "go" {
		t.Fatalf("Go langID = %q", got)
	}
	if got := lspLanguageID(editor.LanguageNamed("TypeScript"), "App.tsx"); got != "typescriptreact" {
		t.Fatalf("TSX langID = %q", got)
	}
	if got := lspLanguageID(editor.LanguageNamed("JavaScript"), "App.jsx"); got != "javascriptreact" {
		t.Fatalf("JSX langID = %q", got)
	}

	ws := t.TempDir()
	sub := filepath.Join(ws, "services", "api")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(ws, "services", "go.mod"), []byte("module example.com/svc\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(sub, "main.go")
	if got := lspProjectRoot(ws, file, []string{"go.work", "go.mod"}); got != filepath.Join(ws, "services") {
		t.Fatalf("project root = %q, want %q", got, filepath.Join(ws, "services"))
	}
}

func TestResolveLSPServerOverrideAndDisable(t *testing.T) {
	ws := t.TempDir()
	bin := filepath.Join(ws, "fake-lsp")
	content := "#!/bin/sh\n"
	if runtime.GOOS == "windows" {
		bin += ".cmd"
		content = "@echo off\r\n"
	}
	if err := os.WriteFile(bin, []byte(content), 0o755); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(ws, "main.go")

	// Relative command resolved against workspace root.
	resolved, missing := resolveLSPServer(ws, file, "go", map[string]settings.LSPServerConfig{
		"go": {Command: []string{"./fake-lsp", "--stdio"}},
	}, []string{"PATH="})
	if missing != "" || resolved == nil || resolved.command[0] != bin {
		t.Fatalf("resolved = (%+v, %q)", resolved, missing)
	}

	// Missing custom command reports missingCmd.
	resolved, missing = resolveLSPServer(ws, file, "go", map[string]settings.LSPServerConfig{
		"go": {Command: []string{"definitely-missing-lsp-binary"}},
	}, []string{"PATH="})
	if resolved != nil || missing != "definitely-missing-lsp-binary" {
		t.Fatalf("missing test = (%+v, %q)", resolved, missing)
	}

	// Disabled language suppresses auto-detection.
	disabled := false
	resolved, missing = resolveLSPServer(ws, file, "go", map[string]settings.LSPServerConfig{
		"go": {Enabled: &disabled},
	}, os.Environ())
	if resolved != nil || missing != "" {
		t.Fatalf("disabled test = (%+v, %q)", resolved, missing)
	}
}

func TestLSPManagerEndToEndFlow(t *testing.T) {
	ws := t.TempDir()
	mainPath := filepath.Join(ws, "main.go")
	defPath := filepath.Join(ws, "def.go")
	if err := os.WriteFile(mainPath, []byte("package main\n\nfunc main() {\n\tPr\n}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(defPath, []byte("package main\n\nfunc Print() {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	a := newApp(ws)
	events := make(chan func(), 64)
	a.lsp.postFunc = func(fn func()) { events <- fn }
	var toasts []ui.Toast
	a.lsp.toastFunc = func(toast ui.Toast) { toasts = append(toasts, toast) }
	a.lsp.envFunc = func() []string {
		return append(os.Environ(), "MTE_APP_LSP_HELPER=1", "MTE_APP_LSP_DEF_URI="+lsp.FileURI(defPath))
	}
	a.lsp.idleTimeout = time.Hour

	// Configure our test binary as the external Go language server at workspace scope.
	a.prefs.layers[workspaceScope].Set(settings.Values{
		settings.LSPServers: settings.FormatLSPServers(map[string]settings.LSPServerConfig{
			"go": {
				Command: []string{os.Args[0], "-test.run=TestAppLSPHelperProcess"},
				Settings: map[string]any{
					"gopls": map[string]any{"staticcheck": true},
				},
			},
		}),
	})
	defer a.lsp.reset(a)

	// Open document in two split views sharing one *textModel.
	text, f, err := textfile.OpenPreferred(mainPath, "", "")
	if err != nil {
		t.Fatal(err)
	}
	doc1 := a.textDocument(mainPath, text, f)
	a.initTextDocument(doc1, nil)
	a.addTab(doc1, 0, 0, false, nil)

	doc2 := a.copyView(doc1)
	g2 := a.addEditorGroup(a.tabs.active.Peek(), dropRight)
	g2.tabs.Set([]*document{doc2})
	g2.index.Set(0)

	pump := func(cond func() bool) {
		t.Helper()
		deadline := time.After(5 * time.Second)
		for !cond() {
			select {
			case fn := <-events:
				fn()
			case <-deadline:
				for _, srv := range a.lsp.serverList() {
					t.Logf("server %s state=%v err=%q logs=%v openDocs=%d diags=%d",
						srv.spec.name, srv.state, srv.errText, srv.logs, len(srv.openDocs), len(srv.diagnostics))
				}
				t.Logf("doc1 diags=%d doc2 diags=%d tabs=%d", len(doc1.edit.Diagnostics()), len(doc2.edit.Diagnostics()), len(a.tabs.Peek()))
				t.Fatal("timed out waiting for LSP condition")
			}
		}
	}

	a.lsp.reconcile(a)

	// Workspace-scoped overrides must pause for approval before spawning.
	pump(func() bool {
		st := a.lsp.statusFor(a, doc1)
		return st.needsApproval && st.pendingSpec != nil && len(toasts) > 0
	})
	if toasts[0].OnAction == nil {
		t.Fatalf("expected approval toast with OnAction, got %+v", toasts[0])
	}
	toasts[0].OnAction()

	// Wait until server is ready and diagnostics have arrived on both split views.
	pump(func() bool {
		_, srv, od := a.lsp.readyBinding(doc1)
		if srv == nil || od == nil {
			return false
		}
		errs, _ := a.lsp.diagnosticsCounts()
		return errs == 1 && len(doc1.edit.Diagnostics()) == 1 && len(doc2.edit.Diagnostics()) == 1
	})

	// Closing one split view must NOT close the shared LSP document or bump diagRevision.
	diagRevBefore := a.lsp.diagRevision.Peek()
	g2.tabs.Set(nil)
	a.lsp.reconcile(a)
	if _, srv, od := a.lsp.readyBinding(doc1); srv == nil || od == nil || !od.opened {
		t.Fatal("closing one split view unexpectedly closed shared LSP document")
	}
	if a.lsp.diagRevision.Peek() != diagRevBefore {
		t.Fatalf("diagRevision changed on split close: %d -> %d", diagRevBefore, a.lsp.diagRevision.Peek())
	}

	// Problems panel aggregation should list our diagnostic.
	problems, hidden := a.lsp.collectProblems()
	if hidden != 0 || len(problems) != 1 || problems[0].Message != "undefined: Pr" {
		t.Fatalf("problems = (%+v, %d)", problems, hidden)
	}

	// Format document via LSP and verify buffer edit.
	formatted := false
	a.formatDocumentWithLSP(doc1, func() { formatted = true })
	pump(func() bool { return formatted })
	if got := doc1.edit.Buffer.String(); !strings.Contains(got, "Print()") {
		t.Fatalf("formatted buffer = %q, want Print()", got)
	}

	// Jump to diagnostic moves caret to diagnostic start.
	a.jumpDiagnostic(doc1, true)
	if got := doc1.edit.Cursor(); got != doc1.edit.Diagnostics()[0].Start {
		t.Fatalf("cursor after jumpDiagnostic = %d, want %d", got, doc1.edit.Diagnostics()[0].Start)
	}

	// Go to definition opens def.go or resolves target cleanly (verify openLSPLocations path).
	var locs []lsp.Location
	b, srv, _ := a.lsp.readyBinding(doc1)
	if b == nil || srv == nil {
		t.Fatal("server not ready for definition check")
	}
	var raw json.RawMessage
	if err := srv.session.Request(t.Context(), "textDocument/definition", lsp.TextDocumentPositionParams{
		TextDocument: lsp.TextDocumentIdentifier{URI: b.uri},
		Position:     lsp.Position{Line: 3, Character: 2},
	}, &raw); err != nil {
		t.Fatal(err)
	}
	locs, err = lsp.DecodeLocations(raw)
	if err != nil || len(locs) != 1 || locs[0].URI != lsp.FileURI(defPath) {
		t.Fatalf("definition locations = %+v, %v", locs, err)
	}

	// Verify hover response decoding via session.
	var hover lsp.Hover
	if err := srv.session.Request(t.Context(), "textDocument/hover", lsp.TextDocumentPositionParams{
		TextDocument: lsp.TextDocumentIdentifier{URI: b.uri},
		Position:     lsp.Position{Line: 3, Character: 2},
	}, &hover); err != nil {
		t.Fatal(err)
	}
	if got := lsp.HoverText(hover.Contents); got != "func Print()" {
		t.Fatalf("hover text = %q, want func Print()", got)
	}

	// Verify completion merges LSP items ahead of local items.
	merged := mergeLSPCompletions(
		[]editor.Completion{{Label: "Print", Kind: editor.CompletionFunction}},
		[]editor.Completion{{Label: "Print", Kind: editor.CompletionText}, {Label: "localWord", Kind: editor.CompletionText}},
	)
	if len(merged) != 2 || merged[0].Kind != editor.CompletionFunction || merged[1].Label != "localWord" {
		t.Fatalf("merged completions = %+v", merged)
	}

	// Reset shuts down server and clears editor diagnostics.
	a.lsp.reset(a)
	if len(doc1.edit.Diagnostics()) != 0 {
		t.Fatalf("diagnostics after reset = %+v", doc1.edit.Diagnostics())
	}
	if len(a.lsp.servers) != 0 {
		t.Fatalf("servers after reset = %d", len(a.lsp.servers))
	}
}

func TestLSPHoverMarkdownRendering(t *testing.T) {
	a := newApp(t.TempDir())
	md := "```go\n\nfunc Find(s string) bool\n\n```\n\n---\n\nFind returns whether `s` exists.\n\n---\n\n[`Find` on pkg.go.dev](https://pkg.go.dev/example)"
	tt := ui.NewTester(func() {
		a.renderLSPHoverMarkdown(md)
	}, 640, 420)
	tt.Frame()
	joined := strings.Join(tt.Texts(), "\n")
	if !strings.Contains(joined, "func Find(s string) bool") {
		t.Fatalf("missing rendered code block in hover: %q", joined)
	}
	if !strings.Contains(joined, "Find returns whether") {
		t.Fatalf("missing rendered paragraph in hover: %q", joined)
	}
	if strings.Contains(joined, "```go") || strings.Contains(joined, "---") {
		t.Fatalf("raw markdown syntax leaked into hover card: %q", joined)
	}
	if strings.Contains(joined, "\ngo\n") || strings.HasPrefix(joined, "go\n") {
		t.Fatalf("hover code block should omit language header: %q", joined)
	}

	// Icon-only copy button exists on fenced code blocks (compact square, no text label)
	// and copies trimmed code to the clipboard.
	copyRect, ok := tt.Find(loc.Copy())
	if !ok {
		t.Fatalf("expected icon-only copy button (%q) on hover code block", loc.Copy())
	}
	if copyRect.W > 28 || copyRect.H > 28 {
		t.Fatalf("hover copy button should be a compact icon-only button, got rect %+v", copyRect)
	}
	if err := tt.Click(loc.Copy()); err != nil {
		t.Fatalf("failed to click hover copy button (%q): %v", loc.Copy(), err)
	}
	if got := tt.Clipboard(); got != "func Find(s string) bool" {
		t.Fatalf("hover copy button clipboard = %q, want %q", got, "func Find(s string) bool")
	}

	// Signature help (allowCodeCopy=false) and prose-only hover do not show a copy button.
	sigTT := ui.NewTester(func() {
		a.renderLSPHoverMarkdownOptions("```ts\nfunction foo(a: string): void\n```", false)
	}, 640, 420)
	sigTT.Frame()
	if _, ok := sigTT.Find(loc.Copy()); ok {
		t.Fatalf("signature help should not render a code copy button")
	}

	proseTT := ui.NewTester(func() {
		a.renderLSPHoverMarkdown("Represents the completion of an asynchronous operation")
	}, 640, 420)
	proseTT.Frame()
	if _, ok := proseTT.Find(loc.Copy()); ok {
		t.Fatalf("prose-only hover should not render a code copy button")
	}

	// Normalization across LSP dialects (TSX, CRLF, padded fences, stray rules).
	norm := normalizeHoverMarkdown("\r\n---\r\n```typescriptreact\r\n\r\ninterface Promise<T>\r\n\r\n```\r\nRepresents the completion\r\n---\r\n")
	wantNorm := "```tsx\ninterface Promise<T>\n```\nRepresents the completion"
	if norm != wantNorm {
		t.Fatalf("normalizeHoverMarkdown = %q, want %q", norm, wantNorm)
	}

	// Hover syntax colors match editor codeTheme (VS Code palette, not GitHub default).
	cc := hoverMarkdownCodeColors()
	defCodeTheme := defaultPaletteFor(mygo.ThemeSystem).codeTheme
	if cc.Tokens[editor.TokenKeyword].Color != defCodeTheme.Tokens[editor.TokenKeyword].Color ||
		cc.Tokens[editor.TokenType].Color != defCodeTheme.Tokens[editor.TokenType].Color {
		t.Fatalf("hover code colors should match editor codeTheme")
	}

	if line, col := parseFileLinkFragment("L42,7"); line != 42 || col != 7 {
		t.Fatalf("parseFileLinkFragment(L42,7) = (%d, %d)", line, col)
	}
	if line, col := parseFileLinkFragment("L10-L20"); line != 10 || col != 0 {
		t.Fatalf("parseFileLinkFragment(L10-L20) = (%d, %d)", line, col)
	}
}

func TestAppLSPHelperProcess(t *testing.T) {
	if os.Getenv("MTE_APP_LSP_HELPER") != "1" {
		return
	}
	type envelope struct {
		JSONRPC string           `json:"jsonrpc"`
		ID      *json.RawMessage `json:"id,omitempty"`
		Method  string           `json:"method,omitempty"`
		Params  json.RawMessage  `json:"params,omitempty"`
		Result  json.RawMessage  `json:"result,omitempty"`
	}
	writeMsg := func(msg envelope) {
		b, _ := json.Marshal(msg)
		fmt.Fprintf(os.Stdout, "Content-Length: %d\r\n\r\n%s", len(b), b)
	}
	readMsg := func(r *bufio.Reader) ([]byte, error) {
		length := -1
		for {
			line, err := r.ReadString('\n')
			if err != nil {
				return nil, err
			}
			line = strings.TrimSpace(line)
			if line == "" {
				break
			}
			if strings.HasPrefix(strings.ToLower(line), "content-length:") {
				v, _ := strconv.Atoi(strings.TrimSpace(line[len("content-length:"):]))
				length = v
			}
		}
		if length < 0 {
			return nil, io.EOF
		}
		body := make([]byte, length)
		_, err := io.ReadFull(r, body)
		return body, err
	}

	r := bufio.NewReader(os.Stdin)
	for {
		body, err := readMsg(r)
		if err != nil {
			os.Exit(0)
		}
		var msg envelope
		if json.Unmarshal(body, &msg) != nil {
			os.Exit(2)
		}
		switch msg.Method {
		case "initialize":
			writeMsg(envelope{
				JSONRPC: "2.0",
				ID:      msg.ID,
				Result: json.RawMessage(`{"capabilities":{
					"positionEncoding":"utf-8",
					"textDocumentSync":{"openClose":true,"change":1,"save":{"includeText":true}},
					"completionProvider":{"triggerCharacters":["."]},
					"hoverProvider":true,
					"definitionProvider":true,
					"documentFormattingProvider":true
				}}`),
			})
		case "textDocument/didOpen":
			var p struct {
				TextDocument struct {
					URI string `json:"uri"`
				} `json:"textDocument"`
			}
			_ = json.Unmarshal(msg.Params, &p)
			diagParams, _ := json.Marshal(lsp.PublishDiagnosticsParams{
				URI: p.TextDocument.URI,
				Diagnostics: []lsp.Diagnostic{{
					Range:    lsp.Range{Start: lsp.Position{Line: 3, Character: 1}, End: lsp.Position{Line: 3, Character: 3}},
					Severity: 1,
					Source:   "gopls",
					Message:  "undefined: Pr",
				}},
			})
			writeMsg(envelope{JSONRPC: "2.0", Method: "textDocument/publishDiagnostics", Params: diagParams})
		case "textDocument/formatting":
			edits, _ := json.Marshal([]lsp.TextEdit{{
				Range:   lsp.Range{Start: lsp.Position{Line: 3, Character: 1}, End: lsp.Position{Line: 3, Character: 3}},
				NewText: "Print()",
			}})
			writeMsg(envelope{JSONRPC: "2.0", ID: msg.ID, Result: edits})
		case "textDocument/definition":
			defURI := os.Getenv("MTE_APP_LSP_DEF_URI")
			locs, _ := json.Marshal([]lsp.Location{{
				URI:   defURI,
				Range: lsp.Range{Start: lsp.Position{Line: 2, Character: 5}, End: lsp.Position{Line: 2, Character: 10}},
			}})
			writeMsg(envelope{JSONRPC: "2.0", ID: msg.ID, Result: locs})
		case "textDocument/hover":
			writeMsg(envelope{
				JSONRPC: "2.0",
				ID:      msg.ID,
				Result:  json.RawMessage(`{"contents":{"kind":"markdown","value":"func Print()"}}`),
			})
		case "textDocument/completion":
			res, _ := json.Marshal(lsp.CompletionList{
				Items: []lsp.CompletionItem{{Label: "Print", Kind: 3, InsertText: "Print()"}},
			})
			writeMsg(envelope{JSONRPC: "2.0", ID: msg.ID, Result: res})
		case "shutdown":
			writeMsg(envelope{JSONRPC: "2.0", ID: msg.ID, Result: json.RawMessage("null")})
		case "exit":
			os.Exit(0)
		}
	}
}
