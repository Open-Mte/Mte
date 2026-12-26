package app

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"

	"mte/internal/lsp"
	"mte/internal/settings"
	"mte/internal/textfile"
)

func TestLSPIncrementalSyncAndLargeFileGuard(t *testing.T) {
	if os.Getenv("MTE_TEST_LSP_INC_HELPER") == "1" {
		runLSPIncrementalMockServer()
		return
	}

	root := t.TempDir()
	mainPath := filepath.Join(root, "main.go")
	initial := "package main\n// 😀 greeting\nvar a = 1\nvar b = 2\n"
	if err := os.WriteFile(mainPath, []byte(initial), 0600); err != nil {
		t.Fatal(err)
	}

	a := newApp(root)
	a.trustWorkspace(root)
	events := make(chan func(), 128)
	a.lsp.postFunc = func(fn func()) { events <- fn }
	a.lsp.toastFunc = func(ui.Toast) {}
	a.lsp.envFunc = func() []string {
		return append(os.Environ(), "MTE_TEST_LSP_INC_HELPER=1")
	}
	a.lsp.idleTimeout = time.Hour
	a.prefs.layers[userScope].Set(settings.Values{
		lspEnabled:   "true",
		lspAutoStart: "true",
		settings.LSPServers: settings.FormatLSPServers(map[string]settings.LSPServerConfig{
			"go": {
				Command: []string{os.Args[0], "-test.run=^TestLSPIncrementalSyncAndLargeFileGuard$"},
			},
		}),
	})
	defer a.lsp.reset(a)

	pump := func(cond func() bool) {
		t.Helper()
		deadline := time.After(6 * time.Second)
		for !cond() {
			select {
			case fn := <-events:
				fn()
			case <-deadline:
				t.Fatalf("timed out waiting for incremental LSP condition")
			}
		}
	}

	text, f, err := textfile.OpenPreferred(mainPath, "", "")
	if err != nil {
		t.Fatal(err)
	}
	d := a.textDocument(mainPath, text, f)
	a.initTextDocument(d, nil)
	a.addTab(d, 0, 0, false, nil)

	a.lsp.reconcile(a)
	pump(func() bool {
		b, srv, _ := a.lsp.readyBinding(d)
		return b != nil && srv != nil && srv.caps.SyncChange == lsp.TextDocumentSyncIncremental
	})

	b, srv, od := a.lsp.readyBinding(d)
	queryServerText := func() (string, int) {
		t.Helper()
		if err := a.lsp.syncOpenDocLocked(srv, srv.session, od, d.edit.Buffer.Snapshot()); err != nil {
			t.Fatalf("syncOpenDocLocked: %v", err)
		}
		var hover lsp.Hover
		if err := srv.session.Request(t.Context(), "textDocument/hover", lsp.TextDocumentPositionParams{
			TextDocument: lsp.TextDocumentIdentifier{URI: b.uri},
			Position:     lsp.Position{Line: 0, Character: 0},
		}, &hover); err != nil {
			t.Fatalf("hover request: %v", err)
		}
		raw := lsp.HoverText(hover.Contents)
		countStr, body, ok := strings.Cut(raw, "\n---\n")
		if !ok {
			t.Fatalf("unexpected mock hover payload: %q", raw)
		}
		body = strings.TrimSuffix(body, "<END>")
		n, err := strconv.Atoi(countStr)
		if err != nil {
			t.Fatalf("bad inc count %q: %v", countStr, err)
		}
		return body, n
	}

	// 1. Single edit on a line containing a supplementary emoji (UTF-16 surrogate pair).
	greetPos := strings.Index(d.edit.Buffer.String(), "greeting")
	d.edit.Buffer.Edit(editor.Edit{Start: greetPos, End: greetPos + len("greeting"), Text: "hello"})
	if got, incCount := queryServerText(); got != d.edit.Buffer.String() || incCount < 1 {
		t.Fatalf("after emoji-line edit: incCount=%d got=%q want=%q", incCount, got, d.edit.Buffer.String())
	}

	// 2. Multi-cursor / multi-range edit in one transaction (tests reverse-order emission).
	cur := d.edit.Buffer.String()
	posA := strings.Index(cur, "1")
	posB := strings.Index(cur, "2")
	d.edit.Buffer.Edit(
		editor.Edit{Start: posA, End: posA + 1, Text: "100"},
		editor.Edit{Start: posB, End: posB + 1, Text: "2000"},
	)
	if got, incCount := queryServerText(); got != d.edit.Buffer.String() || incCount < 3 {
		t.Fatalf("after multi-edit: incCount=%d got=%q want=%q", incCount, got, d.edit.Buffer.String())
	}

	// 3. Undo must also sync incrementally and match buffer byte-for-byte.
	if !d.edit.Buffer.Undo() {
		t.Fatal("expected Undo to succeed")
	}
	if got, _ := queryServerText(); got != d.edit.Buffer.String() {
		t.Fatalf("after undo: got=%q want=%q", got, d.edit.Buffer.String())
	}

	// 4. Growing past lspMaxDocumentBytes must automatically detach the LSP binding.
	huge := strings.Repeat("x", lspMaxDocumentBytes+1024)
	d.edit.Buffer.Edit(editor.Edit{Start: d.edit.Buffer.Len(), End: d.edit.Buffer.Len(), Text: huge})
	pump(func() bool {
		_, ok := a.lsp.models[d.textModel]
		return !ok
	})

	// Reconciling an already-large document must keep it unbound.
	a.lsp.reconcile(a)
	if _, ok := a.lsp.models[d.textModel]; ok {
		t.Fatal("large document should not attach to LSP")
	}
}

func TestInlayColors(t *testing.T) {
	src := "line0\n"
	hints := convertLSPInlayHints(src, []lsp.InlayHint{{
		Position: lsp.Position{Line: 0, Character: 5},
		Label:    json.RawMessage(`": int"`),
		Kind:     lsp.InlayHintKindType,
	}}, lsp.PositionEncodingUTF16)
	defP := defaultPaletteFor(mygo.ThemeSystem)
	if len(hints) != 1 || hints[0].Color != defP.lspInlay {
		t.Fatalf("LSP inlay color = %+v, want %v", hints, defP.lspInlay)
	}
	if defP.lspInlay == defP.blameInlay {
		t.Fatal("expected distinct colors for LSP inlay hints and Git blame inlays")
	}
}

func runLSPIncrementalMockServer() {
	r := bufio.NewReader(os.Stdin)
	w := bufio.NewWriter(os.Stdout)

	type envelope struct {
		JSONRPC string          `json:"jsonrpc"`
		ID      json.RawMessage `json:"id,omitempty"`
		Method  string          `json:"method,omitempty"`
		Params  json.RawMessage `json:"params,omitempty"`
		Result  any             `json:"result,omitempty"`
	}
	writeMsg := func(v any) {
		body, _ := json.Marshal(v)
		_, _ = fmt.Fprintf(w, "Content-Length: %d\r\n\r\n", len(body))
		_, _ = w.Write(body)
		_ = w.Flush()
	}

	docText := ""
	incCount := 0
	for {
		contentLength := 0
		for {
			line, err := r.ReadString('\n')
			if err != nil {
				return
			}
			line = strings.TrimRight(line, "\r\n")
			if line == "" {
				break
			}
			if k, v, ok := strings.Cut(line, ":"); ok && strings.EqualFold(strings.TrimSpace(k), "Content-Length") {
				contentLength, _ = strconv.Atoi(strings.TrimSpace(v))
			}
		}
		if contentLength <= 0 {
			continue
		}
		payload := make([]byte, contentLength)
		if _, err := io.ReadFull(r, payload); err != nil {
			return
		}
		var msg envelope
		if err := json.Unmarshal(payload, &msg); err != nil {
			continue
		}
		switch msg.Method {
		case "initialize":
			writeMsg(envelope{
				JSONRPC: "2.0",
				ID:      msg.ID,
				Result: json.RawMessage(`{"capabilities":{
					"positionEncoding":"utf-16",
					"textDocumentSync":{"openClose":true,"change":2},
					"hoverProvider":true
				}}`),
			})
		case "textDocument/didOpen":
			var p struct {
				TextDocument struct {
					Text string `json:"text"`
				} `json:"textDocument"`
			}
			_ = json.Unmarshal(msg.Params, &p)
			docText = p.TextDocument.Text
		case "textDocument/didChange":
			var p struct {
				ContentChanges []lsp.ContentChangeEvent `json:"contentChanges"`
			}
			_ = json.Unmarshal(msg.Params, &p)
			for _, ch := range p.ContentChanges {
				if ch.Range == nil {
					docText = ch.Text
					continue
				}
				incCount++
				idx, err := lsp.NewLineIndex(docText)
				if err != nil {
					continue
				}
				startOff, err1 := idx.PositionToOffset(ch.Range.Start, lsp.PositionEncodingUTF16)
				endOff, err2 := idx.PositionToOffset(ch.Range.End, lsp.PositionEncodingUTF16)
				if err1 != nil || err2 != nil {
					continue
				}
				docText = docText[:startOff] + ch.Text + docText[endOff:]
			}
		case "textDocument/hover":
			contents, _ := json.Marshal(fmt.Sprintf("%d\n---\n%s<END>", incCount, docText))
			writeMsg(envelope{
				JSONRPC: "2.0",
				ID:      msg.ID,
				Result: lsp.Hover{
					Contents: contents,
				},
			})
		case "shutdown":
			writeMsg(envelope{JSONRPC: "2.0", ID: msg.ID, Result: nil})
		case "exit":
			return
		}
	}
}
