package lsp

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"sync"
	"testing"
	"time"
)

var clientMu sync.Mutex

func TestClientInitializeRequestNotifyAndShutdown(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	command := []string{os.Args[0], "-test.run=TestLSPHelperProcess"}
	client, err := Start(ctx, Options{
		Command: command,
		Env:     append(os.Environ(), "MTE_LSP_HELPER=1"),
	})
	if err != nil {
		t.Fatal(err)
	}

	serverNotification := make(chan string, 1)
	client.SetHandler(func(method string, params json.RawMessage) (any, error) {
		if method == "window/logMessage" {
			var p struct {
				Message string `json:"message"`
			}
			if err := json.Unmarshal(params, &p); err != nil {
				return nil, err
			}
			serverNotification <- p.Message
		}
		return nil, nil
	})

	var initialized struct {
		Capabilities map[string]any `json:"capabilities"`
	}
	if err := client.Initialize(ctx, map[string]any{"processId": nil}, &initialized); err != nil {
		t.Fatalf("initialize: %v (%T)", err, err)
	}
	if initialized.Capabilities == nil {
		t.Fatal("initialize response did not decode")
	}

	var echoed string
	if err := client.Request(ctx, "mte/echo", map[string]string{"value": "hello"}, &echoed); err != nil {
		t.Fatal(err)
	}
	if echoed != "hello" {
		t.Fatalf("echo = %q, want hello", echoed)
	}
	if err := client.Notify(ctx, "mte/note", map[string]string{"value": "seen"}); err != nil {
		t.Fatal(err)
	}
	select {
	case got := <-serverNotification:
		if got != "ready" {
			t.Fatalf("notification = %q, want ready", got)
		}
	case <-ctx.Done():
		t.Fatal("timed out waiting for server notification")
	}
	if err := client.Shutdown(ctx); err != nil {
		t.Fatal(err)
	}
	if err := client.Shutdown(ctx); err != nil {
		t.Fatalf("second shutdown: %v", err)
	}
}

func TestClientRejectsEmptyCommand(t *testing.T) {
	if _, err := Start(context.Background(), Options{}); err == nil {
		t.Fatal("empty command unexpectedly started")
	}
}

func TestReadMessage(t *testing.T) {
	body, err := readMessage(bufio.NewReader(strings.NewReader("Content-Type: application/vscode-jsonrpc; charset=utf-8\r\nContent-Length: 7\r\n\r\n{\"x\":1}")))
	if err != nil {
		t.Fatal(err)
	}
	if string(body) != `{"x":1}` {
		t.Fatalf("body = %q", body)
	}
}

func TestReadMessageRejectsOversizedFramesAndHeaders(t *testing.T) {
	oversized := fmt.Sprintf("Content-Length: %d\r\n\r\n{}", maxMessageBytes+1)
	if _, err := readMessage(bufio.NewReader(strings.NewReader(oversized))); !errors.Is(err, ErrProtocol) {
		t.Fatalf("oversized Content-Length err = %v, want ErrProtocol", err)
	}

	hugeHeader := "X-Pad: " + strings.Repeat("a", maxHeaderLineBytes+16) + "\r\nContent-Length: 2\r\n\r\n{}"
	if _, err := readMessage(bufio.NewReader(strings.NewReader(hugeHeader))); !errors.Is(err, ErrProtocol) {
		t.Fatalf("oversized header line err = %v, want ErrProtocol", err)
	}

	var manyHeaders strings.Builder
	for range maxHeaderLines + 1 {
		manyHeaders.WriteString("X-Test: 1\r\n")
	}
	manyHeaders.WriteString("Content-Length: 2\r\n\r\n{}")
	if _, err := readMessage(bufio.NewReader(strings.NewReader(manyHeaders.String()))); !errors.Is(err, ErrProtocol) {
		t.Fatalf("too many headers err = %v, want ErrProtocol", err)
	}
}

func TestClientPropagatesServerError(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	client := startHelper(t, "")
	defer func() { _ = client.Shutdown(ctx) }()
	if err := client.Initialize(ctx, nil, nil); err != nil {
		t.Fatal(err)
	}
	if err := client.Request(ctx, "mte/error", nil, nil); err == nil || err.Error() != "LSP error -32001: rejected" {
		t.Fatalf("error response = %v", err)
	}
}

func TestClientRequestCancellation(t *testing.T) {
	client := startHelper(t, "")
	defer func() { _ = client.Shutdown(context.Background()) }()
	ctx, cancel := context.WithTimeout(context.Background(), 40*time.Millisecond)
	defer cancel()
	if err := client.Request(ctx, "mte/hang", nil, nil); err != context.DeadlineExceeded {
		t.Fatalf("cancel error = %v", err)
	}
}

func TestClientServerRequestAndStderr(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	client := startHelper(t, "server-request")
	defer func() { _ = client.Shutdown(ctx) }()
	configured := make(chan struct{}, 1)
	client.SetHandler(func(method string, params json.RawMessage) (any, error) {
		if method == "workspace/configuration" {
			return []map[string]any{{"enabled": true}}, nil
		}
		if method == "window/logMessage" {
			var p struct {
				Message string `json:"message"`
			}
			if err := json.Unmarshal(params, &p); err != nil {
				return nil, err
			}
			if p.Message == "configured" {
				configured <- struct{}{}
			}
		}
		return nil, nil
	})
	if err := client.Initialize(ctx, nil, nil); err != nil {
		t.Fatal(err)
	}
	select {
	case <-configured:
	case <-ctx.Done():
		t.Fatal("timed out waiting for server request")
	}
	if !strings.Contains(client.Stderr(), "helper stderr") {
		t.Fatalf("stderr = %q", client.Stderr())
	}
}

func TestClientReportsServerExit(t *testing.T) {
	client := startHelper(t, "crash")
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if err := client.Request(ctx, "mte/after-crash", nil, nil); err == nil {
		t.Fatal("request after server exit unexpectedly succeeded")
	}
}

func TestClientStartContextDoesNotKillServer(t *testing.T) {
	startCtx, cancelStart := context.WithCancel(context.Background())
	client, err := Start(startCtx, Options{
		Command: []string{os.Args[0], "-test.run=TestLSPHelperProcess"},
		Env:     append(os.Environ(), "MTE_LSP_HELPER=1"),
	})
	if err != nil {
		cancelStart()
		t.Fatal(err)
	}
	// Cancelling the startup context must not terminate the running server.
	cancelStart()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	defer func() { _ = client.Shutdown(ctx) }()

	if err := client.Initialize(ctx, nil, nil); err != nil {
		t.Fatalf("initialize after startup ctx cancel: %v", err)
	}
	var echoed string
	if err := client.Request(ctx, "mte/echo", map[string]string{"value": "alive"}, &echoed); err != nil {
		t.Fatalf("echo after startup ctx cancel: %v", err)
	}
	if echoed != "alive" {
		t.Fatalf("echo = %q, want alive", echoed)
	}
}

func TestClientShutdownKillsUnresponsiveServer(t *testing.T) {
	client := startHelper(t, "hang-shutdown")
	initCtx, cancelInit := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancelInit()
	if err := client.Initialize(initCtx, nil, nil); err != nil {
		t.Fatal(err)
	}

	shutCtx, cancelShut := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancelShut()
	if err := client.Shutdown(shutCtx); err == nil {
		t.Fatal("expected timeout error when shutting down hung server")
	}
	select {
	case <-client.Done():
	case <-time.After(time.Second):
		t.Fatal("hung server was not killed on shutdown timeout")
	}
}

func TestClientServerRequestCanCallClientRequest(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	client := startHelper(t, "server-request")
	defer func() { _ = client.Shutdown(ctx) }()

	configured := make(chan struct{}, 1)
	client.SetHandler(func(method string, params json.RawMessage) (any, error) {
		if method == "workspace/configuration" {
			var echoed string
			if err := client.Request(ctx, "mte/echo", map[string]string{"value": "nested"}, &echoed); err != nil {
				return nil, err
			}
			return []map[string]any{{"echo": echoed}}, nil
		}
		if method == "window/logMessage" {
			var p struct {
				Message string `json:"message"`
			}
			if json.Unmarshal(params, &p) == nil && p.Message == "configured" {
				configured <- struct{}{}
			}
		}
		return nil, nil
	})
	if err := client.Initialize(ctx, nil, nil); err != nil {
		t.Fatal(err)
	}
	select {
	case <-configured:
	case <-ctx.Done():
		t.Fatal("timed out waiting for re-entrant server request")
	}
}

func TestLockedBufferBoundsStderr(t *testing.T) {
	var b lockedBuffer
	b.mu = &clientMu
	b.buffer = &bytes.Buffer{}
	b.limit = 8
	_, _ = b.Write([]byte("12345"))
	_, _ = b.Write([]byte("67890"))
	if got := b.buffer.String(); got != "34567890" {
		t.Fatalf("tail = %q, want 34567890", got)
	}
	_, _ = b.Write([]byte("abcdefghijk"))
	if got := b.buffer.String(); got != "defghijk" {
		t.Fatalf("oversized write tail = %q, want defghijk", got)
	}
}

func startHelper(t *testing.T, mode string) *Client {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	t.Cleanup(cancel)
	env := append(os.Environ(), "MTE_LSP_HELPER=1", "MTE_LSP_MODE="+mode)
	client, err := Start(ctx, Options{
		Command: []string{os.Args[0], "-test.run=TestLSPHelperProcess"},
		Env:     env,
	})
	if err != nil {
		t.Fatal(err)
	}
	return client
}

func TestLSPHelperProcess(t *testing.T) {
	if os.Getenv("MTE_LSP_HELPER") != "1" {
		return
	}
	if os.Getenv("MTE_LSP_MODE") == "crash" {
		fmt.Fprintln(os.Stderr, "helper stderr")
		os.Exit(7)
	}
	r := bufio.NewReader(os.Stdin)
	for {
		body, err := readMessage(r)
		if err != nil {
			if err == io.EOF {
				os.Exit(0)
			}
			os.Exit(2)
		}
		var msg envelope
		if err := json.Unmarshal(body, &msg); err != nil {
			os.Exit(3)
		}
		switch msg.Method {
		case "initialize":
			fmt.Fprintln(os.Stderr, "helper stderr")
			writeHelper(envelope{JSONRPC: "2.0", ID: msg.ID, Result: json.RawMessage(`{"capabilities":{}}`)})
			writeHelper(envelope{JSONRPC: "2.0", Method: "window/logMessage", Params: json.RawMessage(`{"message":"ready"}`)})
			if os.Getenv("MTE_LSP_MODE") == "server-request" {
				writeHelper(envelope{JSONRPC: "2.0", ID: rawID(99), Method: "workspace/configuration", Params: json.RawMessage(`{"items":[]}`)})
			}
		case "mte/echo":
			var p struct {
				Value string `json:"value"`
			}
			_ = json.Unmarshal(msg.Params, &p)
			value, _ := json.Marshal(p.Value)
			writeHelper(envelope{JSONRPC: "2.0", ID: msg.ID, Result: value})
		case "mte/error":
			writeHelper(envelope{JSONRPC: "2.0", ID: msg.ID, Error: &rpcError{Code: -32001, Message: "rejected"}})
		case "mte/hang":
			// Hold the request open until the client cancels it.
		case "$/cancelRequest":
			// The test only needs to verify that the client returns on context cancellation.
		case "mte/flood":
			for i := 0; i < 200; i++ {
				writeHelper(envelope{JSONRPC: "2.0", Method: "window/logMessage", Params: json.RawMessage(fmt.Sprintf(`{"message":"flood-%d"}`, i))})
			}
			writeHelper(envelope{JSONRPC: "2.0", ID: msg.ID, Result: json.RawMessage(`"flooded"`)})
		case "mte/check-config":
			writeHelper(envelope{JSONRPC: "2.0", ID: rawID(101), Method: "workspace/configuration", Params: json.RawMessage(`{"items":[{"section":"go"},{"section":"ts"}]}`)})
			writeHelper(envelope{JSONRPC: "2.0", ID: msg.ID, Result: json.RawMessage(`true`)})
		case "textDocument/didOpen", "textDocument/didChange", "textDocument/didSave", "textDocument/didClose":
			writeHelper(envelope{JSONRPC: "2.0", Method: "window/logMessage", Params: json.RawMessage(fmt.Sprintf(`{"message":%q}`, msg.Method))})
		default:
			if msg.ID != nil && string(*msg.ID) == "99" {
				writeHelper(envelope{JSONRPC: "2.0", Method: "window/logMessage", Params: json.RawMessage(`{"message":"configured"}`)})
			}
			if msg.ID != nil && string(*msg.ID) == "101" {
				writeHelper(envelope{JSONRPC: "2.0", Method: "window/logMessage", Params: json.RawMessage(fmt.Sprintf(`{"message":"config-result:%s"}`, string(msg.Result)))})
			}
		case "shutdown":
			if os.Getenv("MTE_LSP_MODE") == "hang-shutdown" {
				continue
			}
			writeHelper(envelope{JSONRPC: "2.0", ID: msg.ID, Result: json.RawMessage("null")})
		case "exit":
			os.Exit(0)
		}
	}
}

func writeHelper(message envelope) {
	data, err := json.Marshal(message)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(4)
	}
	fmt.Fprintf(os.Stdout, "Content-Length: %d\r\n\r\n%s", len(data), data)
}
