// Package lsp implements the transport and request lifecycle of a Language
// Server Protocol client. Language-specific features belong to callers.
package lsp

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"

	"mte/internal/osutil"
)

var (
	ErrClosed       = errors.New("lsp client is closed")
	ErrProtocol     = errors.New("invalid lsp message")
	ErrServerExited = errors.New("lsp server exited")
)

// Options controls a language server process. Command must contain the
// executable followed by its arguments. The client does not select or install
// language servers.
type Options struct {
	Command []string
	Dir     string
	Env     []string
	Handler Handler
}

// Handler receives requests and notifications initiated by the server. A nil
// result is valid for a request and is encoded as JSON null.
type Handler func(method string, params json.RawMessage) (result any, err error)

const (
	maxStderrBytes     = 64 * 1024
	maxMessageBytes    = 64 << 20
	maxHeaderLines     = 64
	maxHeaderLineBytes = 8 << 10
)

type Client struct {
	cmd          *exec.Cmd
	stdin        io.WriteCloser
	stderr       io.ReadCloser
	mu           sync.Mutex
	write        sync.Mutex
	stdinClosed  bool
	stderrMu     sync.Mutex
	stderrBuf    bytes.Buffer
	pending      map[int64]chan response
	handler      Handler
	done         chan struct{}
	exited       chan struct{}
	notifyMu     sync.Mutex
	notifyQueue  []envelope
	notifyWake   chan struct{}
	notifyDone   chan struct{}
	closeOnce    sync.Once
	shutdownOnce sync.Once
	shutdownErr  error
	nextID       atomic.Int64
	err          error
}

type response struct {
	result json.RawMessage
	err    error
}

type envelope struct {
	JSONRPC string           `json:"jsonrpc"`
	ID      *json.RawMessage `json:"id,omitempty"`
	Method  string           `json:"method,omitempty"`
	Params  json.RawMessage  `json:"params,omitempty"`
	Result  json.RawMessage  `json:"result,omitempty"`
	Error   *rpcError        `json:"error,omitempty"`
}

type rpcError struct {
	Code    int             `json:"code"`
	Message string          `json:"message"`
	Data    json.RawMessage `json:"data,omitempty"`
}

func (e *rpcError) Error() string {
	if e == nil {
		return ""
	}
	return fmt.Sprintf("LSP error %d: %s", e.Code, e.Message)
}

// Start launches the configured language server and starts its message reader.
// ctx only cancels starting the process; the server remains running until
// Shutdown is called or the process exits on its own.
func Start(ctx context.Context, options Options) (*Client, error) {
	if len(options.Command) == 0 || options.Command[0] == "" {
		return nil, errors.New("lsp command is empty")
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	cmd := exec.Command(options.Command[0], options.Command[1:]...)
	cmd.Dir = options.Dir
	if options.Env != nil {
		cmd.Env = options.Env
	}
	osutil.HideWindow(cmd)
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, fmt.Errorf("lsp stdin: %w", err)
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		_ = stdin.Close()
		return nil, fmt.Errorf("lsp stdout: %w", err)
	}
	stderr, err := cmd.StderrPipe()
	if err != nil {
		_ = stdin.Close()
		return nil, fmt.Errorf("lsp stderr: %w", err)
	}
	if err := cmd.Start(); err != nil {
		_ = stdin.Close()
		_ = stderr.Close()
		return nil, fmt.Errorf("start lsp server: %w", err)
	}
	c := &Client{
		cmd:        cmd,
		stdin:      stdin,
		stderr:     stderr,
		pending:    make(map[int64]chan response),
		handler:    options.Handler,
		done:       make(chan struct{}),
		exited:     make(chan struct{}),
		notifyWake: make(chan struct{}, 1),
		notifyDone: make(chan struct{}),
	}
	go c.notifyLoop()
	go c.readLoop(stdout)
	go c.readStderr()
	go c.waitLoop()
	return c, nil
}

// Done returns a channel that is closed when the client connection ends or the
// language server exits.
func (c *Client) Done() <-chan struct{} { return c.done }

// SetHandler replaces the callback for server-initiated requests and
// notifications. The callback must be safe to call from a background goroutine.
func (c *Client) SetHandler(handler Handler) {
	c.mu.Lock()
	c.handler = handler
	c.mu.Unlock()
}

// Request sends an LSP request and decodes its result into result. A nil result
// discards the response body.
func (c *Client) Request(ctx context.Context, method string, params any, result any) error {
	id := c.nextID.Add(1)
	ch := make(chan response, 1)
	c.mu.Lock()
	if c.isDoneLocked() {
		err := c.err
		c.mu.Unlock()
		if err == nil {
			return ErrClosed
		}
		return err
	}
	c.pending[id] = ch
	c.mu.Unlock()

	raw, err := rawParams(params)
	if err != nil {
		c.removePending(id)
		return fmt.Errorf("encode %s parameters: %w", method, err)
	}
	if err := c.send(envelope{JSONRPC: "2.0", ID: rawID(id), Method: method, Params: raw}); err != nil {
		c.removePending(id)
		return err
	}
	select {
	case res := <-ch:
		if res.err != nil {
			return res.err
		}
		if result == nil || len(res.result) == 0 || bytes.Equal(res.result, []byte("null")) {
			return nil
		}
		if err := json.Unmarshal(res.result, result); err != nil {
			return fmt.Errorf("decode %s response: %w", method, err)
		}
		return nil
	case <-ctx.Done():
		c.removePending(id)
		_ = c.Notify(context.Background(), "$/cancelRequest", map[string]int64{"id": id})
		return ctx.Err()
	case <-c.done:
		c.removePending(id)
		return c.closedError()
	}
}

// Notify sends an LSP notification without waiting for a response.
func (c *Client) Notify(ctx context.Context, method string, params any) error {
	select {
	case <-ctx.Done():
		return ctx.Err()
	default:
	}
	raw, err := rawParams(params)
	if err != nil {
		return fmt.Errorf("encode %s parameters: %w", method, err)
	}
	return c.send(envelope{JSONRPC: "2.0", Method: method, Params: raw})
}

// Initialize performs the standard LSP initialization handshake. The caller
// supplies the protocol parameters so this package remains language agnostic.
func (c *Client) Initialize(ctx context.Context, params any, result any) error {
	if err := c.Request(ctx, "initialize", params, result); err != nil {
		return err
	}
	return c.Notify(ctx, "initialized", map[string]any{})
}

// Shutdown asks the server to stop and waits for its process. If graceful
// shutdown fails or ctx expires, the server process is killed so it is not
// leaked. It is safe to call more than once.
func (c *Client) Shutdown(ctx context.Context) error {
	c.shutdownOnce.Do(func() {
		select {
		case <-c.exited:
			c.shutdownErr = nil
			return
		default:
		}
		if err := c.Request(ctx, "shutdown", nil, nil); err != nil {
			c.shutdownErr = err
		} else if err := c.Notify(context.Background(), "exit", nil); err != nil && !errors.Is(err, ErrClosed) {
			c.shutdownErr = err
		}
		c.closeStdin()
		if c.shutdownErr == nil {
			select {
			case <-c.exited:
				return
			case <-ctx.Done():
				c.shutdownErr = ctx.Err()
			}
		}
		c.killProcess()
		<-c.exited
	})
	return c.shutdownErr
}

func (c *Client) closeStdin() {
	c.write.Lock()
	defer c.write.Unlock()
	if !c.stdinClosed {
		c.stdinClosed = true
		_ = c.stdin.Close()
	}
}

func (c *Client) killProcess() {
	if c.cmd != nil && c.cmd.Process != nil {
		_ = c.cmd.Process.Kill()
	}
}

// Stderr returns the language server's captured standard error output.
func (c *Client) Stderr() string {
	c.stderrMu.Lock()
	defer c.stderrMu.Unlock()
	return c.stderrBuf.String()
}

func (c *Client) send(message envelope) error {
	data, err := json.Marshal(message)
	if err != nil {
		return err
	}
	c.write.Lock()
	defer c.write.Unlock()
	if c.stdinClosed {
		return c.closedError()
	}
	select {
	case <-c.done:
		return c.closedError()
	default:
	}
	_, err = fmt.Fprintf(c.stdin, "Content-Length: %d\r\n\r\n%s", len(data), data)
	if err != nil {
		return fmt.Errorf("write lsp message: %w", err)
	}
	return nil
}

func (c *Client) readLoop(stdout io.Reader) {
	r := bufio.NewReader(stdout)
	for {
		body, err := readMessage(r)
		if err != nil {
			c.closeWithError(err)
			return
		}
		var message envelope
		if err := json.Unmarshal(body, &message); err != nil || message.JSONRPC != "2.0" {
			c.closeWithError(fmt.Errorf("%w: %v", ErrProtocol, err))
			return
		}
		if message.ID != nil && message.Method == "" {
			var responseErr error
			if message.Error != nil {
				responseErr = message.Error
			}
			c.finishResponse(*message.ID, response{result: message.Result, err: responseErr})
			continue
		}
		if message.ID != nil {
			go c.handleServerMessage(message)
		} else {
			c.enqueueNotification(message)
		}
	}
}

func (c *Client) enqueueNotification(message envelope) {
	c.notifyMu.Lock()
	c.notifyQueue = append(c.notifyQueue, message)
	c.notifyMu.Unlock()
	select {
	case c.notifyWake <- struct{}{}:
	default:
	}
}

func (c *Client) notifyLoop() {
	defer close(c.notifyDone)
	for {
		c.notifyMu.Lock()
		if len(c.notifyQueue) == 0 {
			c.notifyMu.Unlock()
			select {
			case <-c.notifyWake:
				continue
			case <-c.done:
				return
			}
		}
		msg := c.notifyQueue[0]
		c.notifyQueue[0] = envelope{}
		c.notifyQueue = c.notifyQueue[1:]
		if len(c.notifyQueue) == 0 {
			c.notifyQueue = nil
		}
		c.notifyMu.Unlock()
		c.handleServerMessage(msg)
	}
}

func (c *Client) waitLoop() {
	defer close(c.exited)
	err := c.cmd.Wait()
	if err != nil {
		c.closeWithError(fmt.Errorf("%w: %v", ErrServerExited, err))
	} else {
		c.closeWithError(ErrServerExited)
	}
}

func (c *Client) handleServerMessage(message envelope) {
	c.mu.Lock()
	handler := c.handler
	c.mu.Unlock()
	if handler == nil {
		if message.ID != nil {
			_ = c.send(envelope{JSONRPC: "2.0", ID: message.ID, Error: &rpcError{Code: -32601, Message: "method not supported"}})
		}
		return
	}
	result, err := handler(message.Method, message.Params)
	if message.ID == nil {
		return
	}
	if err != nil {
		_ = c.send(envelope{JSONRPC: "2.0", ID: message.ID, Error: &rpcError{Code: -32603, Message: err.Error()}})
		return
	}
	raw, encodeErr := rawResult(result)
	if encodeErr != nil {
		_ = c.send(envelope{JSONRPC: "2.0", ID: message.ID, Error: &rpcError{Code: -32603, Message: encodeErr.Error()}})
		return
	}
	_ = c.send(envelope{JSONRPC: "2.0", ID: message.ID, Result: raw})
}

func (c *Client) readStderr() {
	_, _ = io.Copy(&lockedBuffer{mu: &c.stderrMu, buffer: &c.stderrBuf, limit: maxStderrBytes}, c.stderr)
}

func (c *Client) finishResponse(idRaw json.RawMessage, result response) {
	var id int64
	if err := json.Unmarshal(idRaw, &id); err != nil {
		return
	}
	c.mu.Lock()
	ch := c.pending[id]
	delete(c.pending, id)
	c.mu.Unlock()
	if ch != nil {
		ch <- result
	}
}

func (c *Client) removePending(id int64) {
	c.mu.Lock()
	delete(c.pending, id)
	c.mu.Unlock()
}

func (c *Client) closeWithError(err error) {
	c.closeOnce.Do(func() {
		c.mu.Lock()
		c.err = err
		pending := c.pending
		c.pending = make(map[int64]chan response)
		c.mu.Unlock()
		close(c.done)
		for _, ch := range pending {
			ch <- response{err: err}
		}
	})
}

func (c *Client) isDoneLocked() bool {
	select {
	case <-c.done:
		return true
	default:
		return false
	}
}

func (c *Client) closedError() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.err != nil {
		return c.err
	}
	return ErrClosed
}

func rawID(id int64) *json.RawMessage {
	raw := json.RawMessage(strconv.FormatInt(id, 10))
	return &raw
}

func rawParams(value any) (json.RawMessage, error) {
	if value == nil {
		return nil, nil
	}
	b, err := json.Marshal(value)
	if err != nil {
		return nil, err
	}
	return b, nil
}

func rawResult(value any) (json.RawMessage, error) {
	if value == nil {
		return json.RawMessage("null"), nil
	}
	b, err := json.Marshal(value)
	if err != nil {
		return nil, err
	}
	return b, nil
}

type lockedBuffer struct {
	mu     *sync.Mutex
	buffer *bytes.Buffer
	limit  int
}

func (b *lockedBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.limit > 0 {
		if len(p) >= b.limit {
			b.buffer.Reset()
			_, err := b.buffer.Write(p[len(p)-b.limit:])
			return len(p), err
		}
		if overflow := b.buffer.Len() + len(p) - b.limit; overflow > 0 {
			b.buffer.Next(overflow)
		}
	}
	return b.buffer.Write(p)
}

func readHeaderLine(r *bufio.Reader, maxLen int) (string, error) {
	var buf []byte
	for {
		chunk, err := r.ReadSlice('\n')
		if len(buf)+len(chunk) > maxLen {
			return "", fmt.Errorf("%w: header line too long", ErrProtocol)
		}
		if err == nil {
			if len(buf) == 0 {
				return string(chunk), nil
			}
			buf = append(buf, chunk...)
			return string(buf), nil
		}
		if errors.Is(err, bufio.ErrBufferFull) {
			buf = append(buf, chunk...)
			continue
		}
		return "", err
	}
}

func readMessage(r *bufio.Reader) ([]byte, error) {
	length := -1
	for lines := 0; ; lines++ {
		if lines >= maxHeaderLines {
			return nil, fmt.Errorf("%w: too many headers", ErrProtocol)
		}
		line, err := readHeaderLine(r, maxHeaderLineBytes)
		if err != nil {
			return nil, err
		}
		line = strings.TrimSpace(line)
		if len(line) == 0 {
			break
		}
		const prefix = "Content-Length:"
		if len(line) >= len(prefix) && strings.EqualFold(line[:len(prefix)], prefix) {
			value, err := strconv.Atoi(strings.TrimSpace(line[len(prefix):]))
			if err != nil || value < 0 {
				return nil, fmt.Errorf("%w: bad content length", ErrProtocol)
			}
			if value > maxMessageBytes {
				return nil, fmt.Errorf("%w: content length %d exceeds limit", ErrProtocol, value)
			}
			length = value
		}
	}
	if length < 0 {
		return nil, fmt.Errorf("%w: missing content length", ErrProtocol)
	}
	body := make([]byte, length)
	if _, err := io.ReadFull(r, body); err != nil {
		return nil, err
	}
	return body, nil
}
