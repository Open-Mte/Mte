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

	"mte/internal/lsp"
	"mte/internal/textfile"
)

func TestParseTSServerRequestAndDecodeBody(t *testing.T) {
	req, ok := parseTSServerRequest(json.RawMessage(`[42,"_vue:projectInfo",{"file":"/app/App.vue"}]`))
	if !ok || req.Nested || string(req.ID) != "42" || req.Command != "_vue:projectInfo" || string(req.Args) != `{"file":"/app/App.vue"}` {
		t.Fatalf("standard parse = (%+v, %v)", req, ok)
	}

	nested, ok := parseTSServerRequest(json.RawMessage(`[["req-1","quickinfo"]]`))
	if !ok || !nested.Nested || string(nested.ID) != `"req-1"` || nested.Command != "quickinfo" || string(nested.Args) != "null" {
		t.Fatalf("nested parse = (%+v, %v)", nested, ok)
	}

	if body := decodeTSServerBody(json.RawMessage(`{"body":{"configFileName":"/app/tsconfig.json"}}`)); string(body) != `{"configFileName":"/app/tsconfig.json"}` {
		t.Fatalf("decodeTSServerBody = %q", string(body))
	}
	if body := decodeTSServerBody(json.RawMessage(`null`)); body != nil {
		t.Fatalf("decodeTSServerBody(null) = %q, want nil", string(body))
	}
}

func TestVueCompanionStartForwardingAndProcessSharing(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("shell stubs use unix executable bits")
	}

	ws := t.TempDir()
	binDir := t.TempDir()
	write(t, ws, "package.json", `{"dependencies":{"vue":"^3.5.0"},"devDependencies":{"typescript":"^5.8.0"}}`)
	write(t, ws, "node_modules/typescript/lib/tsserver.js", "// ts5")
	vueFile := filepath.Join(ws, "App.vue")
	tsFile := filepath.Join(ws, "main.ts")
	write(t, ws, "App.vue", "<script setup lang=\"ts\">\nconst msg = 'hi'\n</script>\n<template>{{ msg }}</template>\n")
	write(t, ws, "main.ts", "import App from './App.vue'\nconsole.log(App)\n")

	// Install stubbed vue-language-server (with @vue/language-server package.json)
	// and typescript-language-server in global PATH binDir.
	write(t, binDir, "node_modules/@vue/language-server/package.json", `{"name":"@vue/language-server"}`)
	writeExecutableStub(t, filepath.Join(binDir, vueServerProgram),
		"#!/bin/sh\nMTE_VUE_BRIDGE_ROLE=vue exec \""+os.Args[0]+"\" -test.run=TestVueBridgeHelperProcess\n")
	writeExecutableStub(t, filepath.Join(binDir, tsServerProgram),
		"#!/bin/sh\nMTE_VUE_BRIDGE_ROLE=ts exec \""+os.Args[0]+"\" -test.run=TestVueBridgeHelperProcess\n")

	a := newApp(ws)
	a.trustWorkspace(ws)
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
					t.Logf("server %s state=%v err=%q logs=%v", srv.spec.name, srv.state, srv.errText, srv.logs)
				}
				t.Fatal("timed out waiting for Vue + TS bridge condition")
			}
		}
	}

	vText, vf, err := textfile.OpenPreferred(vueFile, "", "")
	if err != nil {
		t.Fatal(err)
	}
	vueDoc := a.textDocument(vueFile, vText, vf)
	a.initTextDocument(vueDoc, nil)
	a.addTab(vueDoc, 0, 0, false, nil)
	a.lsp.reconcile(a)

	// Wait until Vue receives the bridged tsserver/response from the companion
	// TypeScript server and publishes a diagnostic carrying the response payload.
	pump(func() bool {
		diags := a.lsp.diagnosticsForPath(vueFile)
		return len(diags) == 1 && strings.Contains(diags[0].Message, "tsconfig.json")
	})

	// Companion TS server must be alive and held by vueDoc's binding.
	if got := len(a.lsp.servers); got != 2 {
		t.Fatalf("running servers = %d, want 2 (vue + companion ts)", got)
	}

	// Opening main.ts in the same Vue project must reuse the exact same
	// companion typescript-language-server process rather than spawning a 3rd.
	tText, tf, err := textfile.OpenPreferred(tsFile, "", "")
	if err != nil {
		t.Fatal(err)
	}
	tsDoc := a.textDocument(tsFile, tText, tf)
	a.initTextDocument(tsDoc, nil)
	a.addTab(tsDoc, 0, 0, false, nil)
	a.lsp.reconcile(a)

	pump(func() bool {
		_, srv, _ := a.lsp.readyBinding(tsDoc)
		return srv != nil && srv.spec.name == tsServerProgram
	})
	if got := len(a.lsp.servers); got != 2 {
		t.Fatalf("running servers after opening main.ts = %d, want 2 (shared ts process)", got)
	}
}

func TestVueTsserverRequestRepliesNullWithoutCompanion(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("shell stubs use unix executable bits")
	}

	ws := t.TempDir()
	binDir := t.TempDir()
	write(t, ws, "package.json", `{"dependencies":{"vue":"^3.5.0"}}`)
	vueFile := filepath.Join(ws, "Solo.vue")
	write(t, ws, "Solo.vue", "<template><div>solo</div></template>\n")

	// Only vue-language-server is installed; no typescript-language-server.
	write(t, binDir, "node_modules/@vue/language-server/package.json", `{"name":"@vue/language-server"}`)
	writeExecutableStub(t, filepath.Join(binDir, vueServerProgram),
		"#!/bin/sh\nMTE_VUE_BRIDGE_ROLE=vue exec \""+os.Args[0]+"\" -test.run=TestVueBridgeHelperProcess\n")

	a := newApp(ws)
	a.trustWorkspace(ws)
	events := make(chan func(), 64)
	a.lsp.postFunc = func(fn func()) { events <- fn }
	a.lsp.envFunc = func() []string {
		return []string{"PATH=" + binDir}
	}
	a.lsp.idleTimeout = time.Hour
	defer a.lsp.reset(a)

	vText, vf, err := textfile.OpenPreferred(vueFile, "", "")
	if err != nil {
		t.Fatal(err)
	}
	vueDoc := a.textDocument(vueFile, vText, vf)
	a.initTextDocument(vueDoc, nil)
	a.addTab(vueDoc, 0, 0, false, nil)
	a.lsp.reconcile(a)

	deadline := time.After(5 * time.Second)
	for {
		diags := a.lsp.diagnosticsForPath(vueFile)
		if len(diags) == 1 && diags[0].Message == "tsserver:null" {
			return
		}
		select {
		case fn := <-events:
			fn()
		case <-deadline:
			t.Fatalf("expected immediate null fallback response, diags=%+v", a.lsp.diagnosticsForPath(vueFile))
		}
	}
}

func TestVueBridgeHelperProcess(t *testing.T) {
	role := os.Getenv("MTE_VUE_BRIDGE_ROLE")
	if role != "vue" && role != "ts" {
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
	var openedURI string
	var sawVuePlugin bool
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
			if role == "ts" && strings.Contains(string(msg.Params), vueTSPluginName) {
				sawVuePlugin = true
			}
			writeMsg(envelope{
				JSONRPC: "2.0",
				ID:      msg.ID,
				Result: json.RawMessage(`{"capabilities":{
					"positionEncoding":"utf-8",
					"textDocumentSync":{"openClose":true,"change":1}
				}}`),
			})
		case "textDocument/didOpen":
			var p struct {
				TextDocument struct {
					URI string `json:"uri"`
				} `json:"textDocument"`
			}
			_ = json.Unmarshal(msg.Params, &p)
			openedURI = p.TextDocument.URI
			if role == "vue" {
				// Emit a tsserver/request asking for projectInfo.
				writeMsg(envelope{
					JSONRPC: "2.0",
					Method:  "tsserver/request",
					Params:  json.RawMessage(`[42,"_vue:projectInfo",{"file":"/app/App.vue"}]`),
				})
			}
		case "workspace/executeCommand":
			if role == "ts" {
				var p struct {
					Command   string            `json:"command"`
					Arguments []json.RawMessage `json:"arguments"`
				}
				_ = json.Unmarshal(msg.Params, &p)
				if p.Command == "typescript.tsserverRequest" && sawVuePlugin {
					writeMsg(envelope{
						JSONRPC: "2.0",
						ID:      msg.ID,
						Result:  json.RawMessage(`{"body":{"configFileName":"/app/tsconfig.json"}}`),
					})
				} else {
					writeMsg(envelope{
						JSONRPC: "2.0",
						ID:      msg.ID,
						Result:  json.RawMessage(`null`),
					})
				}
			}
		case "tsserver/response":
			if role == "vue" && openedURI != "" {
				var pair []json.RawMessage
				_ = json.Unmarshal(msg.Params, &pair)
				summary := "tsserver:null"
				if len(pair) >= 2 && strings.TrimSpace(string(pair[1])) != "null" {
					summary = "tsserver:" + string(pair[1])
				}
				diagParams, _ := json.Marshal(lsp.PublishDiagnosticsParams{
					URI: openedURI,
					Diagnostics: []lsp.Diagnostic{{
						Range:    lsp.Range{Start: lsp.Position{Line: 0, Character: 0}, End: lsp.Position{Line: 0, Character: 1}},
						Severity: 3,
						Source:   "vue",
						Message:  summary,
					}},
				})
				writeMsg(envelope{JSONRPC: "2.0", Method: "textDocument/publishDiagnostics", Params: diagParams})
			}
		case "shutdown":
			writeMsg(envelope{JSONRPC: "2.0", ID: msg.ID, Result: json.RawMessage("null")})
		case "exit":
			os.Exit(0)
		}
	}
}
