package gitview

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

const (
	askpassURLEnv   = "MTE_GIT_ASKPASS_URL"
	askpassTokenEnv = "MTE_GIT_ASKPASS_TOKEN"
	askpassHeader   = "X-MTE-Askpass-Token"
)

// AskpassKind classifies a credential or confirmation prompt from Git or OpenSSH.
type AskpassKind int

const (
	AskpassText AskpassKind = iota
	AskpassSecret
	AskpassConfirm
)

// AskpassRequest describes an interactive prompt intercepted via GIT_ASKPASS or SSH_ASKPASS.
type AskpassRequest struct {
	Kind        AskpassKind
	Prompt      string
	Host        string
	KeyPath     string
	Fingerprint string
}

// AskpassHandler prompts the user for credentials or confirmation.
// Returning ("", false) signals cancellation so Git/SSH aborts cleanly.
type AskpassHandler func(ctx context.Context, req AskpassRequest) (string, bool)

type askpassConfig struct {
	handler  AskpassHandler
	external bool
}

type askpassKey struct{}

// WithAskpass enables VS Code-style integrated GIT_ASKPASS / SSH_ASKPASS prompts
// for remote Git actions invoked with the returned context.
func WithAskpass(ctx context.Context, handler AskpassHandler) context.Context {
	if handler == nil {
		return ctx
	}
	return context.WithValue(ctx, askpassKey{}, askpassConfig{handler: handler})
}

// WithoutIntegratedAskpass disables MTE's integrated askpass override so Git and SSH
// use the user's system credential helpers and external askpass configuration.
func WithoutIntegratedAskpass(ctx context.Context) context.Context {
	return context.WithValue(ctx, askpassKey{}, askpassConfig{external: true})
}

func askpassFromContext(ctx context.Context) askpassConfig {
	if cfg, ok := ctx.Value(askpassKey{}).(askpassConfig); ok {
		return cfg
	}
	return askpassConfig{}
}

// Overridable in tests if needed; defaults to the running executable.
var askpassExecutable = os.Executable

type askpassPayload struct {
	Prompt string `json:"prompt"`
}

type askpassResponse struct {
	OK    bool   `json:"ok"`
	Value string `json:"value,omitempty"`
}

// RunAskpass handles execution when MTE is launched by Git or OpenSSH via
// GIT_ASKPASS / SSH_ASKPASS. Call it before initializing the GUI.
// It returns true if the process was invoked in askpass mode.
func RunAskpass(args []string) bool {
	handled, code := runAskpass(args, os.Stdout)
	if !handled {
		return false
	}
	if code != 0 {
		os.Exit(code)
	}
	return true
}

func runAskpass(args []string, stdout io.Writer) (bool, int) {
	url := os.Getenv(askpassURLEnv)
	if url == "" {
		return false, 0
	}
	token := os.Getenv(askpassTokenEnv)
	if token == "" {
		return true, 1
	}
	body, err := json.Marshal(askpassPayload{Prompt: strings.Join(args, " ")})
	if err != nil {
		return true, 1
	}
	req, err := http.NewRequest(http.MethodPost, url, bytes.NewReader(body))
	if err != nil {
		return true, 1
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set(askpassHeader, token)
	client := &http.Client{
		// Never route loopback IPC traffic through HTTP_PROXY / ALL_PROXY.
		Transport: &http.Transport{Proxy: nil},
	}
	resp, err := client.Do(req)
	if err != nil {
		return true, 1
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return true, 1
	}
	var reply askpassResponse
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&reply); err != nil || !reply.OK {
		return true, 1
	}
	if _, err := fmt.Fprintln(stdout, reply.Value); err != nil {
		return true, 1
	}
	return true, 0
}

type askpassServer struct {
	url       string
	token     string
	listener  net.Listener
	server    *http.Server
	cancelled atomic.Bool
}

func startAskpassServer(parentCtx context.Context, handler AskpassHandler) (*askpassServer, error) {
	var raw [32]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return nil, err
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, err
	}
	s := &askpassServer{
		url:      "http://" + ln.Addr().String() + "/askpass",
		token:    hex.EncodeToString(raw[:]),
		listener: ln,
	}
	var mu sync.Mutex
	mux := http.NewServeMux()
	mux.HandleFunc("/askpass", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		got := r.Header.Get(askpassHeader)
		if subtle.ConstantTimeCompare([]byte(got), []byte(s.token)) != 1 {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		var payload askpassPayload
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10)).Decode(&payload); err != nil {
			http.Error(w, "bad request", http.StatusBadRequest)
			return
		}
		mu.Lock()
		defer mu.Unlock()
		promptCtx, cancel := context.WithCancel(parentCtx)
		defer cancel()
		go func() {
			select {
			case <-r.Context().Done():
				cancel()
			case <-promptCtx.Done():
			}
		}()
		value, ok := handler(promptCtx, ParseAskpassPrompt(payload.Prompt))
		if !ok {
			if parentCtx.Err() == nil {
				s.cancelled.Store(true)
			}
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(askpassResponse{OK: false})
			return
		}
		s.cancelled.Store(false)
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(askpassResponse{OK: true, Value: value})
	})
	s.server = &http.Server{
		Handler:           mux,
		ReadHeaderTimeout: 5 * time.Second,
	}
	go func() {
		if err := s.server.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
			return
		}
	}()
	return s, nil
}

func (s *askpassServer) Close() {
	if s == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	_ = s.server.Shutdown(ctx)
	_ = s.listener.Close()
}

// ParseAskpassPrompt classifies and extracts structured fields from Git and OpenSSH prompts.
func ParseAskpassPrompt(raw string) AskpassRequest {
	prompt := strings.TrimSpace(raw)
	lower := strings.ToLower(prompt)
	req := AskpassRequest{
		Kind:   AskpassText,
		Prompt: prompt,
	}
	switch {
	case strings.Contains(lower, "are you sure you want to continue connecting"),
		strings.Contains(lower, "authenticity of host"):
		req.Kind = AskpassConfirm
		req.Host = extractSingleQuotedAfter(prompt, "host ")
		if req.Host == "" {
			req.Host = extractSingleQuoted(prompt)
		}
		req.Fingerprint = extractFingerprint(prompt)
	case strings.Contains(lower, "passphrase"):
		req.Kind = AskpassSecret
		req.KeyPath = extractSingleQuoted(prompt)
	case strings.Contains(lower, "password"),
		strings.Contains(lower, "token"),
		strings.Contains(lower, "secret"),
		strings.Contains(lower, "passcode"),
		strings.Contains(lower, "verification code"),
		strings.Contains(lower, " pin"),
		strings.HasPrefix(lower, "pin"):
		req.Kind = AskpassSecret
		req.Host = extractSingleQuoted(prompt)
	default:
		req.Host = extractSingleQuoted(prompt)
	}
	return req
}

func extractSingleQuoted(text string) string {
	start := strings.IndexByte(text, '\'')
	if start < 0 {
		return ""
	}
	rest := text[start+1:]
	end := strings.IndexByte(rest, '\'')
	if end < 0 {
		return ""
	}
	return strings.TrimSpace(rest[:end])
}

func extractSingleQuotedAfter(text, marker string) string {
	idx := strings.Index(strings.ToLower(text), strings.ToLower(marker))
	if idx < 0 {
		return ""
	}
	return extractSingleQuoted(text[idx+len(marker):])
}

func extractFingerprint(text string) string {
	for field := range strings.FieldsSeq(text) {
		trimmed := strings.TrimRight(field, ".,;)")
		if strings.HasPrefix(trimmed, "SHA256:") || strings.HasPrefix(trimmed, "MD5:") {
			return trimmed
		}
	}
	return ""
}

func envKey(pair string) string {
	key, _, _ := strings.Cut(pair, "=")
	if runtime.GOOS == "windows" {
		return strings.ToUpper(key)
	}
	return key
}

func setEnv(env []string, pairs ...string) []string {
	out := make([]string, len(env))
	copy(out, env)
	for _, pair := range pairs {
		want := envKey(pair)
		replaced := false
		for i, existing := range out {
			if envKey(existing) == want {
				out[i] = pair
				replaced = true
				break
			}
		}
		if !replaced {
			out = append(out, pair)
		}
	}
	return out
}

func hasNonEmptyEnv(env []string, name string) bool {
	want := envKey(name + "=")
	for _, pair := range env {
		if envKey(pair) == want {
			_, val, _ := strings.Cut(pair, "=")
			return val != ""
		}
	}
	return false
}
