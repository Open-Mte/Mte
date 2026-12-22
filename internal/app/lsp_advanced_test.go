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

	"mte/internal/lsp"
	"mte/internal/settings"
	"mte/internal/textfile"
)

func TestLSPProtocolAdvancedDecoders(t *testing.T) {
	prep, ok, err := lsp.DecodePrepareRename(json.RawMessage(`{"range":{"start":{"line":1,"character":4},"end":{"line":1,"character":9}},"placeholder":"hello"}`))
	if err != nil || !ok || prep.Placeholder != "hello" || prep.Range == nil {
		t.Fatalf("DecodePrepareRename = (%+v, %v, %v)", prep, ok, err)
	}

	actions, err := lsp.DecodeCodeActions(json.RawMessage(`[
		{"title":"Fix import","kind":"quickfix","isPreferred":true,"edit":{"changes":{"file:///a.ts":[{"range":{"start":{"line":0,"character":0},"end":{"line":0,"character":0}},"newText":"import x;\n"}]}}},
		{"title":"Legacy Cmd","command":"demo.fix","arguments":[1]}
	]`))
	if err != nil || len(actions) != 2 || !actions[0].IsPreferred || actions[1].Command == nil || actions[1].Command.Command != "demo.fix" {
		t.Fatalf("DecodeCodeActions = (%+v, %v)", actions, err)
	}

	activeParam := 1
	md := lsp.FormatSignatureHelpMarkdown(lsp.SignatureHelp{
		ActiveSignature: 0,
		Signatures: []lsp.SignatureInformation{{
			Label:           "greet(name: string, times: number): void",
			Documentation:   json.RawMessage(`{"kind":"markdown","value":"Greets a user."}`),
			ActiveParameter: &activeParam,
			Parameters: []lsp.ParameterInformation{
				{Label: json.RawMessage(`"name: string"`)},
				{Label: json.RawMessage(`[20, 33]`), Documentation: json.RawMessage(`"Repeat count"`)},
			},
		}},
	})
	if !strings.Contains(md, "greet(name: string, times: number): void") || !strings.Contains(md, "**`times: number`**") || !strings.Contains(md, "Repeat count") {
		t.Fatalf("FormatSignatureHelpMarkdown = %q", md)
	}
}

func TestLSPHealthProbeVersionAndRustupMissingComponent(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("shell stubs use unix executable bits")
	}

	ws := t.TempDir()
	binDir := t.TempDir()
	writeExecutableStub(t, filepath.Join(binDir, "gopls"), "#!/bin/sh\nif [ \"$1\" = version ]; then echo 'golang.org/x/tools/gopls v0.18.0'; exit 0; fi\n")
	writeExecutableStub(t, filepath.Join(binDir, "npm"), "#!/bin/sh\n")
	// Simulate rustup proxy where rust-analyzer fails --version and component list lacks rust-analyzer.
	writeExecutableStub(t, filepath.Join(binDir, "rust-analyzer"), "#!/bin/sh\necho 'error: Unknown binary rust-analyzer' >&2\nexit 1\n")
	writeExecutableStub(t, filepath.Join(binDir, "rustup"), "#!/bin/sh\necho 'rustc-aarch64-apple-darwin'\necho 'cargo-aarch64-apple-darwin'\n")

	disabled := false
	configs := map[string]settings.LSPServerConfig{
		"lua": {Enabled: &disabled},
	}
	results := probeAllLSPHealth(context.Background(), ws, configs, nil, []string{"PATH=" + binDir})
	byKey := make(map[string]lspHealthEntry, len(results))
	for _, r := range results {
		byKey[r.key] = r
	}

	if got := byKey["go"]; got.kind != lspHealthReady || !strings.Contains(got.version, "v0.18.0") {
		t.Fatalf("go health = %+v", got)
	}
	if got := byKey["rust"]; got.kind != lspHealthMissing || got.install == nil || !got.install.available() || !strings.Contains(got.install.commandLine(), "rustup component add rust-analyzer") {
		t.Fatalf("rust missing component health = %+v", got)
	}
	if got := byKey["typescript"]; got.kind != lspHealthMissing || got.install == nil || !got.install.available() {
		t.Fatalf("typescript missing health = %+v", got)
	}
	if got := byKey["typescript:oxlint"]; got.kind != lspHealthMissing || got.install == nil || !got.install.available() {
		t.Fatalf("oxlint auxiliary health = %+v", got)
	}
	if got := byKey["lua"]; got.kind != lspHealthDisabled {
		t.Fatalf("lua disabled health = %+v", got)
	}
}

func TestLSPMultiServerParallelDiagnosticsCodeActionsRenameAndReferences(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("shell stubs use unix executable bits")
	}

	ws := t.TempDir()
	binDir := t.TempDir()
	write(t, ws, "package.json", `{"devDependencies":{"typescript":"^5.8.0"}}`)
	write(t, ws, "node_modules/typescript/lib/tsserver.js", "// ts5")
	openFile := filepath.Join(ws, "app.ts")
	diskFile := filepath.Join(ws, "util.ts")
	write(t, ws, "app.ts", "import { foo } from './util'\nconst val = foo()\n")
	write(t, ws, "util.ts", "export function foo() { return 1 }\n")

	// Install BOTH typescript-language-server (primary) and oxlint (auxiliary) on PATH.
	writeExecutableStub(t, filepath.Join(binDir, tsServerProgram),
		"#!/bin/sh\nMTE_ADV_LSP_ROLE=ts MTE_ADV_OTHER_URI=\""+lsp.FileURI(diskFile)+"\" exec \""+os.Args[0]+"\" -test.run=TestAdvancedLSPHelperProcess\n")
	writeExecutableStub(t, filepath.Join(binDir, "oxlint"),
		"#!/bin/sh\nMTE_ADV_LSP_ROLE=oxlint exec \""+os.Args[0]+"\" -test.run=TestAdvancedLSPHelperProcess\n")

	a := newApp(ws)
	events := make(chan func(), 128)
	a.lsp.postFunc = func(fn func()) { events <- fn }
	a.lsp.envFunc = func() []string {
		return []string{"PATH=" + binDir}
	}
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
				for _, srv := range a.lsp.serverList() {
					t.Logf("server %s state=%v err=%q diags=%d", srv.spec.name, srv.state, srv.errText, len(srv.diagnostics))
				}
				t.Fatal("timed out waiting for multi-LSP condition")
			}
		}
	}

	text, f, err := textfile.OpenPreferred(openFile, "", "")
	if err != nil {
		t.Fatal(err)
	}
	d := a.textDocument(openFile, text, f)
	a.initTextDocument(d, nil)
	a.addTab(d, 0, 0, false, nil)
	a.lsp.reconcile(a)

	// 1. Both primary (typescript-language-server) and auxiliary (oxlint) start in parallel
	//    and merge their diagnostics onto the same editor buffer without overwriting each other.
	pump(func() bool {
		st := a.lsp.statusFor(a, d)
		return st.server != nil && st.state == lspStateReady &&
			len(st.auxServers) == 1 && st.auxServers[0].state == lspStateReady &&
			len(d.edit.Diagnostics()) == 2
	})

	// 2. Code Actions aggregate across BOTH primary TS server and auxiliary oxlint,
	//    and executing an action via workspace/executeCommand -> workspace/applyEdit updates the buffer.
	d.edit.GoTo(d.edit.Buffer.Pos(len("import { ")))
	a.requestLSPCodeActions(d)
	pump(func() bool { return a.picker.Peek() != nil })
	p := a.picker.Peek()
	if len(p.items) != 2 {
		t.Fatalf("expected 2 merged code actions (ts + oxlint), got %+v", p.items)
	}
	// Trigger the oxlint quickfix action (via direct WorkspaceEdit) and verify edit applied.
	var oxlintItemID string
	for _, it := range p.items {
		if strings.Contains(it.Detail, "oxlint") {
			oxlintItemID = it.ID
			break
		}
	}
	if oxlintItemID == "" {
		t.Fatalf("missing oxlint code action in %+v", p.items)
	}
	p.choose(oxlintItemID)
	a.picker.Set(nil)
	if !strings.Contains(d.edit.Buffer.String(), "// oxlint-fixed") {
		t.Fatalf("expected oxlint code action edit in buffer, got %q", d.edit.Buffer.String())
	}

	// 3. Also verify server-initiated workspace/applyEdit via executeCommand from TS server.
	a.requestLSPCodeActions(d)
	pump(func() bool { return a.picker.Peek() != nil })
	p2 := a.picker.Peek()
	var tsItemID string
	for _, it := range p2.items {
		if strings.Contains(it.Detail, tsServerProgram) {
			tsItemID = it.ID
			break
		}
	}
	p2.choose(tsItemID)
	a.picker.Set(nil)
	pump(func() bool { return strings.Contains(d.edit.Buffer.String(), "// ts-cmd-applied") })

	// 4. Find References opens inline peek with both openFile and diskFile snippets.
	a.findLSPReferences(d)
	pump(func() bool { return d.lspPeek != nil })
	refPeek := d.lspPeek
	if len(refPeek.locations) != 2 {
		t.Fatalf("expected 2 reference peek locations, got %+v", refPeek.locations)
	}
	if len(refPeek.fileNodes) != 2 {
		t.Fatalf("expected 2 grouped reference files, got %+v", refPeek.fileNodes)
	}
	a.closeLSPPeek(d)

	// 5. Cross-file Rename updates BOTH open buffer (app.ts) and unopened disk file (util.ts).
	idxFoo := strings.Index(d.edit.Buffer.String(), "foo")
	d.edit.GoTo(d.edit.Buffer.Pos(idxFoo))
	a.startLSPRename(d)
	pump(func() bool { return a.lsp.renameDialog.Peek() != nil })
	renameState := a.lsp.renameDialog.Peek()
	if renameState.placeholder != "foo" {
		t.Fatalf("prepareRename placeholder = %q, want foo", renameState.placeholder)
	}
	a.lsp.renameDialog.Set(nil)
	a.commitLSPRename(renameState, "bar")
	pump(func() bool {
		return strings.Contains(d.edit.Buffer.String(), "import { bar }")
	})
	diskBytes, err := os.ReadFile(diskFile)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(diskBytes), "export function bar()") {
		t.Fatalf("expected unopened util.ts renamed on disk, got %q", string(diskBytes))
	}
}

func TestAdvancedLSPHelperProcess(t *testing.T) {
	role := os.Getenv("MTE_ADV_LSP_ROLE")
	if role != "ts" && role != "oxlint" {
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
	var docText string
	nextServerReqID := 100
	for {
		body, err := readMsg(r)
		if err != nil {
			os.Exit(0)
		}
		var msg envelope
		if json.Unmarshal(body, &msg) != nil {
			os.Exit(2)
		}
		if msg.Method == "" {
			// Response to server->client request (e.g. workspace/applyEdit).
			continue
		}
		switch msg.Method {
		case "initialize":
			caps := `{"capabilities":{
				"positionEncoding":"utf-8",
				"textDocumentSync":{"openClose":true,"change":1},
				"codeActionProvider":true,
				"referencesProvider":true,
				"renameProvider":{"prepareProvider":true},
				"signatureHelpProvider":{"triggerCharacters":["(",","]}
			}}`
			writeMsg(envelope{JSONRPC: "2.0", ID: msg.ID, Result: json.RawMessage(caps)})
		case "textDocument/didOpen":
			var p struct {
				TextDocument struct {
					URI  string `json:"uri"`
					Text string `json:"text"`
				} `json:"textDocument"`
			}
			_ = json.Unmarshal(msg.Params, &p)
			docURI = p.TextDocument.URI
			docText = p.TextDocument.Text
			source := "ts"
			message := "type error from ts"
			if role == "oxlint" {
				source = "oxlint"
				message = "lint warning from oxlint"
			}
			diagParams, _ := json.Marshal(lsp.PublishDiagnosticsParams{
				URI: docURI,
				Diagnostics: []lsp.Diagnostic{{
					Range:    lsp.Range{Start: lsp.Position{Line: 0, Character: 0}, End: lsp.Position{Line: 0, Character: 6}},
					Severity: 2,
					Source:   source,
					Message:  message,
				}},
			})
			writeMsg(envelope{JSONRPC: "2.0", Method: "textDocument/publishDiagnostics", Params: diagParams})
		case "textDocument/didChange":
			var p struct {
				ContentChanges []struct {
					Text string `json:"text"`
				} `json:"contentChanges"`
			}
			_ = json.Unmarshal(msg.Params, &p)
			if len(p.ContentChanges) > 0 {
				docText = p.ContentChanges[len(p.ContentChanges)-1].Text
			}
		case "textDocument/codeAction":
			if role == "oxlint" {
				actions, _ := json.Marshal([]lsp.CodeAction{{
					Title:       "Fix oxlint rule",
					Kind:        "quickfix",
					IsPreferred: true,
					Edit: &lsp.WorkspaceEdit{
						Changes: map[string][]lsp.TextEdit{
							docURI: {{
								Range:   lsp.Range{Start: lsp.Position{Line: 0, Character: 0}, End: lsp.Position{Line: 0, Character: 0}},
								NewText: "// oxlint-fixed\n",
							}},
						},
					},
				}})
				writeMsg(envelope{JSONRPC: "2.0", ID: msg.ID, Result: actions})
			} else {
				actions, _ := json.Marshal([]lsp.CodeAction{{
					Title: "TS Command Action",
					Kind:  "refactor",
					Command: &lsp.Command{
						Title:   "TS Command Action",
						Command: "ts.applyBanner",
					},
				}})
				writeMsg(envelope{JSONRPC: "2.0", ID: msg.ID, Result: actions})
			}
		case "workspace/executeCommand":
			if role == "ts" {
				// Ask client to apply an edit via workspace/applyEdit, then reply to executeCommand.
				reqID := json.RawMessage(strconv.Itoa(nextServerReqID))
				nextServerReqID++
				applyParams, _ := json.Marshal(lsp.ApplyWorkspaceEditParams{
					Label: "TS Banner",
					Edit: lsp.WorkspaceEdit{
						Changes: map[string][]lsp.TextEdit{
							docURI: {{
								Range:   lsp.Range{Start: lsp.Position{Line: 0, Character: 0}, End: lsp.Position{Line: 0, Character: 0}},
								NewText: "// ts-cmd-applied\n",
							}},
						},
					},
				})
				writeMsg(envelope{JSONRPC: "2.0", ID: &reqID, Method: "workspace/applyEdit", Params: applyParams})
				writeMsg(envelope{JSONRPC: "2.0", ID: msg.ID, Result: json.RawMessage("null")})
			}
		case "textDocument/references":
			otherURI := os.Getenv("MTE_ADV_OTHER_URI")
			locs, _ := json.Marshal([]lsp.Location{
				{URI: docURI, Range: lsp.Range{Start: lsp.Position{Line: 0, Character: 9}, End: lsp.Position{Line: 0, Character: 12}}},
				{URI: otherURI, Range: lsp.Range{Start: lsp.Position{Line: 0, Character: 16}, End: lsp.Position{Line: 0, Character: 19}}},
			})
			writeMsg(envelope{JSONRPC: "2.0", ID: msg.ID, Result: locs})
		case "textDocument/prepareRename":
			writeMsg(envelope{
				JSONRPC: "2.0",
				ID:      msg.ID,
				Result:  json.RawMessage(`{"range":{"start":{"line":0,"character":0},"end":{"line":0,"character":3}},"placeholder":"foo"}`),
			})
		case "textDocument/rename":
			var p lsp.RenameParams
			_ = json.Unmarshal(msg.Params, &p)
			otherURI := os.Getenv("MTE_ADV_OTHER_URI")
			// Find current line of "import { foo }" in docText.
			lineIdx := 0
			colIdx := 9
			for i, line := range strings.Split(docText, "\n") {
				if at := strings.Index(line, "foo"); at >= 0 {
					lineIdx = i
					colIdx = at
					break
				}
			}
			edit, _ := json.Marshal(lsp.WorkspaceEdit{
				Changes: map[string][]lsp.TextEdit{
					docURI: {{
						Range:   lsp.Range{Start: lsp.Position{Line: lineIdx, Character: colIdx}, End: lsp.Position{Line: lineIdx, Character: colIdx + 3}},
						NewText: p.NewName,
					}},
					otherURI: {{
						Range:   lsp.Range{Start: lsp.Position{Line: 0, Character: 16}, End: lsp.Position{Line: 0, Character: 19}},
						NewText: p.NewName,
					}},
				},
			})
			writeMsg(envelope{JSONRPC: "2.0", ID: msg.ID, Result: edit})
		case "shutdown":
			writeMsg(envelope{JSONRPC: "2.0", ID: msg.ID, Result: json.RawMessage("null")})
		case "exit":
			os.Exit(0)
		}
	}
}
