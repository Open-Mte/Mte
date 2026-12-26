package app

import (
	"bufio"
	"context"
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
	"github.com/egoist/mygo/ui/editor"

	"mte/internal/lsp"
	"mte/internal/symbols"
	"mte/internal/textfile"
	"mte/internal/workspace"
)

func TestLSPSemanticTokensInlaysAndHighlightsDecoders(t *testing.T) {
	src := "const count = add(1, 2)\n"
	legend := []string{"keyword", "variable", "function", "number"}
	// Tokens: "const" (0,0,5,keyword), "count" (0,6,5,variable), "add" (0,14,3,function)
	data := []uint32{
		0, 0, 5, 0, 0,
		0, 6, 5, 1, 0,
		0, 8, 3, 2, 0,
	}
	toks := decodeLSPSemanticTokens(src, data, legend, lsp.PositionEncodingUTF8)
	if len(toks) != 3 {
		t.Fatalf("decoded %d semantic tokens, want 3: %+v", len(toks), toks)
	}
	if toks[0].Kind != editor.TokenKeyword || src[toks[0].Start:toks[0].End] != "const" {
		t.Fatalf("token[0] = %+v (%q)", toks[0], src[toks[0].Start:toks[0].End])
	}
	if toks[1].Kind != editor.TokenVariable || src[toks[1].Start:toks[1].End] != "count" {
		t.Fatalf("token[1] = %+v (%q)", toks[1], src[toks[1].Start:toks[1].End])
	}
	if toks[2].Kind != editor.TokenFunction || src[toks[2].Start:toks[2].End] != "add" {
		t.Fatalf("token[2] = %+v (%q)", toks[2], src[toks[2].Start:toks[2].End])
	}

	hints := []lsp.InlayHint{
		{Position: lsp.Position{Line: 0, Character: 11}, Label: json.RawMessage(`": number"`), Kind: lsp.InlayHintKindType},
		{Position: lsp.Position{Line: 0, Character: 18}, Label: json.RawMessage(`[{"value":"a:"}]`), Kind: lsp.InlayHintKindParameter, PaddingRight: true},
	}
	inlays := convertLSPInlayHints(src, hints, lsp.PositionEncodingUTF8)
	if len(inlays) != 2 || !inlays[0].Suffix || inlays[0].Text != ": number" || inlays[1].Suffix || inlays[1].Text != "a: " {
		t.Fatalf("convertLSPInlayHints = %+v", inlays)
	}

	bgs := convertLSPHighlights(src, []lsp.DocumentHighlight{
		{Range: lsp.Range{Start: lsp.Position{Line: 0, Character: 6}, End: lsp.Position{Line: 0, Character: 11}}, Kind: lsp.DocumentHighlightWrite},
		{Range: lsp.Range{Start: lsp.Position{Line: 0, Character: 14}, End: lsp.Position{Line: 0, Character: 17}}, Kind: lsp.DocumentHighlightRead},
	}, lsp.PositionEncodingUTF8)
	defP := defaultPaletteFor(mygo.ThemeSystem)
	if len(bgs) != 2 || bgs[0].Color != defP.lspHighlightWriteBG || bgs[1].Color != defP.lspHighlightReadBG {
		t.Fatalf("convertLSPHighlights = %+v", bgs)
	}
}

func TestLSPInlaysCoexistWithGitBlame(t *testing.T) {
	d := &document{
		textModel: &textModel{buffer: editor.NewBuffer("const x = 1\n")},
		edit:      &editor.State{Buffer: editor.NewBuffer("const x = 1\n")},
	}
	d.setBlameInlays([]editor.Inlay{{Offset: 11, Text: "Alice, 1d ago", Trailing: true}})
	d.setLSPInlays([]editor.Inlay{{Offset: 7, Text: ": number", Suffix: true}})
	if len(d.blameInlays) != 1 || len(d.lspInlays) != 1 || !d.hasInlays {
		t.Fatalf("expected both blame and LSP inlays tracked: blame=%+v lsp=%+v", d.blameInlays, d.lspInlays)
	}
	// Clearing blame inlays must preserve LSP inlays.
	d.setBlameInlays(nil)
	if len(d.lspInlays) != 1 || !d.hasInlays {
		t.Fatalf("clearing blame dropped LSP inlays: lsp=%+v hasInlays=%v", d.lspInlays, d.hasInlays)
	}
	d.setLSPInlays(nil)
	if d.hasInlays {
		t.Fatal("expected hasInlays false once both sources cleared")
	}
}

func TestLSPMergeWorkspaceSymbolsDeduplicates(t *testing.T) {
	lspHits := []*workspace.SymbolMatch{
		{Path: "src/app.ts", Symbol: symbols.Symbol{Name: "createApp", Kind: "function", Line: 4}, DisplayColumn: 1},
	}
	localHits := []*workspace.SymbolMatch{
		{Path: "src/app.ts", Symbol: symbols.Symbol{Name: "createApp", Kind: "function", Line: 4}, DisplayColumn: 1},
		{Path: "src/util.ts", Symbol: symbols.Symbol{Name: "helper", Kind: "function", Line: 10}, DisplayColumn: 1},
	}
	merged := mergeLSPWorkspaceSymbols(lspHits, localHits)
	if len(merged) != 2 || merged[0].Name != "createApp" || merged[1].Name != "helper" {
		t.Fatalf("mergeLSPWorkspaceSymbols = %+v", merged)
	}
}

func TestLSPVSCodeFeaturesEndToEnd(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("shell stubs use unix executable bits")
	}

	ws := t.TempDir()
	binDir := t.TempDir()
	watchedLog := filepath.Join(ws, "watched.log")
	write(t, ws, "go.mod", "module demo\n")
	goFile := filepath.Join(ws, "main.go")
	write(t, ws, "main.go", "package main\nfunc add(a int) int { return a }\n")

	writeExecutableStub(t, filepath.Join(binDir, "gopls"),
		"#!/bin/sh\nMTE_VSCODE_LSP=1 MTE_WATCHED_LOG=\""+watchedLog+"\" exec \""+os.Args[0]+"\" -test.run=TestVSCodeLSPHelperProcess\n")

	a := newApp(ws)
	a.trustWorkspace(ws)
	events := make(chan func(), 128)
	a.lsp.postFunc = func(fn func()) { events <- fn }
	a.lsp.envFunc = func() []string { return []string{"PATH=" + binDir} }
	a.lsp.idleTimeout = time.Hour
	defer a.lsp.reset(a)

	pump := func(cond func() bool) {
		t.Helper()
		deadline := time.After(5 * time.Second)
		for !cond() {
			select {
			case fn := <-events:
				fn()
			case <-deadline:
				t.Fatal("timed out waiting for VS Code LSP condition")
			}
		}
	}

	text, f, err := textfile.OpenPreferred(goFile, "", "")
	if err != nil {
		t.Fatal(err)
	}
	d := a.textDocument(goFile, text, f)
	a.initTextDocument(d, nil)
	a.addTab(d, 0, 0, false, nil)
	a.lsp.reconcile(a)

	// 1. Pull diagnostics populate editor diagnostics automatically on open.
	pump(func() bool {
		diags := a.lsp.diagnosticsForPath(goFile)
		return len(diags) == 1 && diags[0].Message == "pull diagnostic ok"
	})

	// 2. Document Highlights highlight occurrences at the caret.
	addOffset := strings.Index(d.edit.Buffer.String(), "add")
	d.edit.GoTo(d.edit.Buffer.Pos(addOffset))
	a.requestLSPDocumentHighlights(d)
	pump(func() bool { return len(d.edit.TextBackgrounds) == 2 })

	// 3. Inlay Hints populate d.lspInlays.
	a.requestLSPInlayHints(d)
	pump(func() bool { return len(d.lspInlays) == 1 && d.lspInlays[0].Text == ": int" })

	// 4. Semantic Tokens populate d.edit.SemanticTokens.
	a.requestLSPSemanticTokens(d)
	pump(func() bool { return len(d.edit.SemanticTokens) == 1 && d.edit.SemanticTokens[0].Kind == editor.TokenFunction })

	// 5. workspace/symbol returns semantic symbols via LSP.
	sessions := a.lsp.snapshotWorkspaceSymbolServers()
	symHits := queryLSPWorkspaceSymbols(context.Background(), sessions, ws, "add")
	if len(symHits) != 1 || symHits[0].Name != "add" || symHits[0].Kind != "function" {
		t.Fatalf("workspace/symbol hits = %+v", symHits)
	}

	// 6. workspace/didChangeWatchedFiles delivers file create/delete/rename events.
	a.lsp.notifyWatchedFiles(ws, []mygo.FileEvent{
		{Op: mygo.FileCreate, Path: "extra.go"},
		{Op: mygo.FileRemove, Path: "old.go"},
	})
	deadline := time.After(3 * time.Second)
	for {
		if data, err := os.ReadFile(watchedLog); err == nil && strings.Contains(string(data), "extra.go") && strings.Contains(string(data), "old.go") {
			break
		}
		select {
		case <-deadline:
			raw, _ := os.ReadFile(watchedLog)
			t.Fatalf("didChangeWatchedFiles not received, log=%q", string(raw))
		case <-time.After(20 * time.Millisecond):
		}
	}

	// 7. Cmd+Click / F12 on a symbol's own definition automatically opens Peek References (VS Code behavior).
	a.goToLSPDefinition(d, addOffset, false)
	pump(func() bool { return d.lspPeek != nil && d.lspPeek.kind == lspPeekReferences && len(d.lspPeek.locations) == 2 })
}

func TestVSCodeLSPHelperProcess(t *testing.T) {
	if os.Getenv("MTE_VSCODE_LSP") != "1" {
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
	var docURI string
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
			caps := `{"capabilities":{
				"positionEncoding":"utf-8",
				"textDocumentSync":{"openClose":true,"change":1},
				"definitionProvider":true,
				"referencesProvider":true,
				"documentHighlightProvider":true,
				"inlayHintProvider":true,
				"semanticTokensProvider":{"legend":{"tokenTypes":["keyword","function","variable"]},"full":true},
				"diagnosticProvider":{"identifier":"pull-test","interFileDependencies":false,"workspaceDiagnostics":false},
				"workspaceSymbolProvider":true
			}}`
			writeMsg(envelope{JSONRPC: "2.0", ID: msg.ID, Result: json.RawMessage(caps)})
		case "textDocument/didOpen":
			var p struct {
				TextDocument struct {
					URI string `json:"uri"`
				} `json:"textDocument"`
			}
			_ = json.Unmarshal(msg.Params, &p)
			docURI = p.TextDocument.URI
		case "textDocument/definition":
			res, _ := json.Marshal([]lsp.Location{{
				URI:   docURI,
				Range: lsp.Range{Start: lsp.Position{Line: 1, Character: 5}, End: lsp.Position{Line: 1, Character: 8}},
			}})
			writeMsg(envelope{JSONRPC: "2.0", ID: msg.ID, Result: res})
		case "textDocument/references":
			res, _ := json.Marshal([]lsp.Location{
				{URI: docURI, Range: lsp.Range{Start: lsp.Position{Line: 1, Character: 5}, End: lsp.Position{Line: 1, Character: 8}}},
				{URI: docURI, Range: lsp.Range{Start: lsp.Position{Line: 1, Character: 25}, End: lsp.Position{Line: 1, Character: 28}}},
			})
			writeMsg(envelope{JSONRPC: "2.0", ID: msg.ID, Result: res})
		case "textDocument/diagnostic":
			res, _ := json.Marshal(lsp.DocumentDiagnosticReport{
				Kind:     "full",
				ResultID: "r1",
				Items: []lsp.Diagnostic{{
					Range:    lsp.Range{Start: lsp.Position{Line: 1, Character: 5}, End: lsp.Position{Line: 1, Character: 8}},
					Severity: 2,
					Source:   "pull-test",
					Message:  "pull diagnostic ok",
				}},
			})
			writeMsg(envelope{JSONRPC: "2.0", ID: msg.ID, Result: res})
		case "textDocument/documentHighlight":
			res, _ := json.Marshal([]lsp.DocumentHighlight{
				{Range: lsp.Range{Start: lsp.Position{Line: 1, Character: 5}, End: lsp.Position{Line: 1, Character: 8}}, Kind: lsp.DocumentHighlightWrite},
				{Range: lsp.Range{Start: lsp.Position{Line: 1, Character: 29}, End: lsp.Position{Line: 1, Character: 30}}, Kind: lsp.DocumentHighlightRead},
			})
			writeMsg(envelope{JSONRPC: "2.0", ID: msg.ID, Result: res})
		case "textDocument/inlayHint":
			res, _ := json.Marshal([]lsp.InlayHint{
				{Position: lsp.Position{Line: 1, Character: 10}, Label: json.RawMessage(`": int"`), Kind: lsp.InlayHintKindType},
			})
			writeMsg(envelope{JSONRPC: "2.0", ID: msg.ID, Result: res})
		case "textDocument/semanticTokens/full":
			// Highlight "add" at line 1, col 5, len 3 as tokenType 1 ("function")
			res, _ := json.Marshal(lsp.SemanticTokens{Data: []uint32{1, 5, 3, 1, 0}})
			writeMsg(envelope{JSONRPC: "2.0", ID: msg.ID, Result: res})
		case "workspace/symbol":
			res, _ := json.Marshal([]lsp.WorkspaceSymbolItem{{
				Name: "add",
				Kind: 12,
				Location: lsp.Location{
					URI:   docURI,
					Range: lsp.Range{Start: lsp.Position{Line: 1, Character: 5}, End: lsp.Position{Line: 1, Character: 8}},
				},
			}})
			writeMsg(envelope{JSONRPC: "2.0", ID: msg.ID, Result: res})
		case "workspace/didChangeWatchedFiles":
			if logPath := os.Getenv("MTE_WATCHED_LOG"); logPath != "" {
				_ = os.WriteFile(logPath, msg.Params, 0o644)
			}
		case "shutdown":
			writeMsg(envelope{JSONRPC: "2.0", ID: msg.ID, Result: json.RawMessage("null")})
		case "exit":
			os.Exit(0)
		}
	}
}
