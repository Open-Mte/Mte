package lsp

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sync"
)

const maxQueuedEvents = 1024

// WorkspaceFolder is an LSP workspace folder.
type WorkspaceFolder struct {
	URI  string `json:"uri"`
	Name string `json:"name"`
}

// SessionOptions contains language-neutral initialization data. The caller
// chooses the language server and supplies its command to Start.
type SessionOptions struct {
	ProcessID          *int
	RootURI            *string
	WorkspaceFolders   []WorkspaceFolder
	Capabilities       any
	InitializationOpts any
	ClientInfo         any
	RequestHandler     Handler
}

type initializeParams struct {
	ProcessID          *int              `json:"processId"`
	RootURI            *string           `json:"rootUri"`
	WorkspaceFolders   []WorkspaceFolder `json:"workspaceFolders,omitempty"`
	Capabilities       any               `json:"capabilities"`
	InitializationOpts any               `json:"initializationOptions,omitempty"`
	ClientInfo         any               `json:"clientInfo,omitempty"`
}

type initializeResult struct {
	Capabilities json.RawMessage `json:"capabilities"`
}

// Event is a notification initiated by the language server. The session does
// not interpret language-specific notifications.
type Event struct {
	Method string
	Params json.RawMessage
}

// Session connects a generic LSP client to a workspace and tracks open
// documents. It deliberately contains no language-specific behavior.
type Session struct {
	client *Client

	mu      sync.Mutex
	docOpMu sync.Mutex
	docs    map[string]*Document
	closed  bool

	events     chan Event
	eventMu    sync.Mutex
	eventQueue []Event
	eventWake  chan struct{}
	stop       chan struct{}
	stopOnce   sync.Once
	closeOnce  sync.Once
	closeErr   error

	capabilities     json.RawMessage
	workspaceFolders []WorkspaceFolder
	requestHandler   Handler
}

// Request sends a language-neutral request through the session.
func (s *Session) Request(ctx context.Context, method string, params, result any) error {
	if s.isClosed() {
		return ErrClosed
	}
	return s.client.Request(ctx, method, params, result)
}

// StartSession initializes an already-started client and creates a workspace
// session. The client handler is owned by the session after this call.
func StartSession(ctx context.Context, client *Client, options SessionOptions) (*Session, error) {
	if client == nil {
		return nil, errors.New("lsp session client is nil")
	}
	var folders []WorkspaceFolder
	if len(options.WorkspaceFolders) > 0 {
		folders = make([]WorkspaceFolder, len(options.WorkspaceFolders))
		copy(folders, options.WorkspaceFolders)
	}
	s := &Session{
		client:           client,
		docs:             make(map[string]*Document),
		events:           make(chan Event, 128),
		eventWake:        make(chan struct{}, 1),
		stop:             make(chan struct{}),
		workspaceFolders: folders,
		requestHandler:   options.RequestHandler,
	}
	go s.pumpEvents()
	client.SetHandler(s.handleServerMessage)
	var result initializeResult
	capabilities := options.Capabilities
	if capabilities == nil {
		capabilities = map[string]any{}
	}
	params := initializeParams{
		ProcessID:          options.ProcessID,
		RootURI:            options.RootURI,
		WorkspaceFolders:   options.WorkspaceFolders,
		Capabilities:       capabilities,
		InitializationOpts: options.InitializationOpts,
		ClientInfo:         options.ClientInfo,
	}
	if err := client.Initialize(ctx, params, &result); err != nil {
		s.stopEvents()
		return nil, err
	}
	s.capabilities = append(json.RawMessage(nil), result.Capabilities...)
	return s, nil
}

// Client returns the underlying transport client.
func (s *Session) Client() *Client { return s.client }

// Capabilities returns the raw server capabilities from initialize.
func (s *Session) Capabilities() json.RawMessage {
	return append(json.RawMessage(nil), s.capabilities...)
}

// Events returns server-initiated notifications and requests. The channel is
// closed when the session closes or the server exits.
func (s *Session) Events() <-chan Event { return s.events }

// OpenDocument sends textDocument/didOpen and records version 1.
func (s *Session) OpenDocument(uri, languageID, text string) error {
	if uri == "" {
		return errors.New("lsp document URI is empty")
	}
	s.docOpMu.Lock()
	defer s.docOpMu.Unlock()
	if s.isClosed() {
		return ErrClosed
	}
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return ErrClosed
	}
	if _, exists := s.docs[uri]; exists {
		s.mu.Unlock()
		return fmt.Errorf("lsp document already open: %s", uri)
	}
	s.mu.Unlock()

	doc := &Document{URI: uri, LanguageID: languageID, Version: 1, Text: text}
	if err := s.client.Notify(context.Background(), "textDocument/didOpen", didOpenParams{
		TextDocument: textDocumentItem{URI: uri, LanguageID: languageID, Version: doc.Version, Text: text},
	}); err != nil {
		return err
	}
	s.mu.Lock()
	if !s.closed {
		s.docs[uri] = doc
	}
	s.mu.Unlock()
	return nil
}

// ChangeDocument sends a full-text textDocument/didChange and advances the
// document version only after the notification is accepted by the transport.
func (s *Session) ChangeDocument(uri, text string) error {
	s.docOpMu.Lock()
	defer s.docOpMu.Unlock()
	if s.isClosed() {
		return ErrClosed
	}
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return ErrClosed
	}
	doc, ok := s.docs[uri]
	if !ok {
		s.mu.Unlock()
		return fmt.Errorf("lsp document is not open: %s", uri)
	}
	version := doc.Version + 1
	s.mu.Unlock()

	if err := s.client.Notify(context.Background(), "textDocument/didChange", didChangeParams{
		TextDocument:   versionedTextDocument{URI: uri, Version: version},
		ContentChanges: []ContentChangeEvent{{Text: text}},
	}); err != nil {
		return err
	}
	s.mu.Lock()
	if !s.closed {
		doc.Version, doc.Text = version, text
	}
	s.mu.Unlock()
	return nil
}

// ChangeDocumentIncremental sends incremental textDocument/didChange events
// and advances the document version without retaining a redundant full-text
// copy in Session.
func (s *Session) ChangeDocumentIncremental(uri string, changes []ContentChangeEvent) error {
	if len(changes) == 0 {
		return nil
	}
	s.docOpMu.Lock()
	defer s.docOpMu.Unlock()
	if s.isClosed() {
		return ErrClosed
	}
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return ErrClosed
	}
	doc, ok := s.docs[uri]
	if !ok {
		s.mu.Unlock()
		return fmt.Errorf("lsp document is not open: %s", uri)
	}
	version := doc.Version + 1
	s.mu.Unlock()

	if err := s.client.Notify(context.Background(), "textDocument/didChange", didChangeParams{
		TextDocument:   versionedTextDocument{URI: uri, Version: version},
		ContentChanges: changes,
	}); err != nil {
		return err
	}
	s.mu.Lock()
	if !s.closed {
		doc.Version = version
		doc.Text = ""
	}
	s.mu.Unlock()
	return nil
}

// SaveDocument sends textDocument/didSave. Supplying text includes the saved
// text for servers that request it. A nil pointer omits the text field.
func (s *Session) SaveDocument(uri string, text *string) error {
	s.docOpMu.Lock()
	defer s.docOpMu.Unlock()
	if s.isClosed() {
		return ErrClosed
	}
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return ErrClosed
	}
	doc, ok := s.docs[uri]
	if !ok {
		s.mu.Unlock()
		return fmt.Errorf("lsp document is not open: %s", uri)
	}
	s.mu.Unlock()

	if err := s.client.Notify(context.Background(), "textDocument/didSave", didSaveParams{TextDocument: textDocumentIdentifier{URI: uri}, Text: text}); err != nil {
		return err
	}
	if text != nil {
		s.mu.Lock()
		if !s.closed {
			doc.Text = *text
		}
		s.mu.Unlock()
	}
	return nil
}

// CloseDocument sends textDocument/didClose and removes the document from the
// session.
func (s *Session) CloseDocument(uri string) error {
	s.docOpMu.Lock()
	defer s.docOpMu.Unlock()
	if s.isClosed() {
		return ErrClosed
	}
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return ErrClosed
	}
	if _, ok := s.docs[uri]; !ok {
		s.mu.Unlock()
		return fmt.Errorf("lsp document is not open: %s", uri)
	}
	s.mu.Unlock()

	if err := s.client.Notify(context.Background(), "textDocument/didClose", didCloseParams{TextDocument: textDocumentIdentifier{URI: uri}}); err != nil {
		return err
	}
	s.mu.Lock()
	delete(s.docs, uri)
	s.mu.Unlock()
	return nil
}

// Close closes all open documents and then shuts down the underlying client.
func (s *Session) Close(ctx context.Context) error {
	s.closeOnce.Do(func() {
		s.docOpMu.Lock()
		s.mu.Lock()
		uris := make([]string, 0, len(s.docs))
		for uri := range s.docs {
			uris = append(uris, uri)
		}
		s.docs = make(map[string]*Document)
		s.closed = true
		s.mu.Unlock()

		var firstErr error
		for _, uri := range uris {
			if err := s.client.Notify(context.Background(), "textDocument/didClose", didCloseParams{TextDocument: textDocumentIdentifier{URI: uri}}); err != nil && !errors.Is(err, ErrClosed) && firstErr == nil {
				firstErr = err
			}
		}
		s.docOpMu.Unlock()

		if err := s.client.Shutdown(ctx); firstErr == nil {
			firstErr = err
		}
		s.stopEvents()
		s.closeErr = firstErr
	})
	return s.closeErr
}

func (s *Session) isClosed() bool {
	s.mu.Lock()
	closed := s.closed
	s.mu.Unlock()
	if closed {
		return true
	}
	select {
	case <-s.client.Done():
		s.markClosed()
		return true
	default:
		return false
	}
}

func (s *Session) markClosed() {
	s.mu.Lock()
	s.closed = true
	s.docs = make(map[string]*Document)
	s.mu.Unlock()
}

func (s *Session) stopEvents() {
	s.stopOnce.Do(func() {
		close(s.stop)
	})
}

func (s *Session) enqueueEvent(ev Event) {
	s.eventMu.Lock()
	if len(s.eventQueue) >= maxQueuedEvents {
		copy(s.eventQueue, s.eventQueue[1:])
		s.eventQueue[len(s.eventQueue)-1] = ev
	} else {
		s.eventQueue = append(s.eventQueue, ev)
	}
	s.eventMu.Unlock()
	select {
	case s.eventWake <- struct{}{}:
	default:
	}
}

func (s *Session) pumpEvents() {
	defer close(s.events)
	drainNonBlocking := func() {
		for {
			s.eventMu.Lock()
			if len(s.eventQueue) == 0 {
				s.eventMu.Unlock()
				return
			}
			ev := s.eventQueue[0]
			s.eventQueue[0] = Event{}
			s.eventQueue = s.eventQueue[1:]
			if len(s.eventQueue) == 0 {
				s.eventQueue = nil
			}
			s.eventMu.Unlock()
			select {
			case s.events <- ev:
			default:
				return
			}
		}
	}
	for {
		s.eventMu.Lock()
		if len(s.eventQueue) == 0 {
			s.eventMu.Unlock()
			select {
			case <-s.eventWake:
				continue
			case <-s.stop:
				drainNonBlocking()
				return
			case <-s.client.Done():
				s.markClosed()
				drainNonBlocking()
				return
			}
		}
		ev := s.eventQueue[0]
		s.eventQueue[0] = Event{}
		s.eventQueue = s.eventQueue[1:]
		if len(s.eventQueue) == 0 {
			s.eventQueue = nil
		}
		s.eventMu.Unlock()
		select {
		case s.events <- ev:
		case <-s.stop:
			return
		case <-s.client.Done():
			s.markClosed()
			return
		}
	}
}

func (s *Session) handleServerMessage(method string, params json.RawMessage) (any, error) {
	copied := append(json.RawMessage(nil), params...)
	s.enqueueEvent(Event{Method: method, Params: copied})
	if s.requestHandler != nil {
		return s.requestHandler(method, copied)
	}
	switch method {
	case "workspace/configuration":
		var req struct {
			Items []json.RawMessage `json:"items"`
		}
		if len(copied) > 0 && !bytes.Equal(copied, []byte("null")) {
			if err := json.Unmarshal(copied, &req); err != nil {
				return nil, err
			}
		}
		return make([]any, len(req.Items)), nil
	case "workspace/workspaceFolders":
		if len(s.workspaceFolders) == 0 {
			return nil, nil
		}
		out := make([]WorkspaceFolder, len(s.workspaceFolders))
		copy(out, s.workspaceFolders)
		return out, nil
	case "workspace/applyEdit":
		return map[string]any{
			"applied":       false,
			"failureReason": "workspace edits not supported",
		}, nil
	default:
		return nil, nil
	}
}

type textDocumentItem struct {
	URI        string `json:"uri"`
	LanguageID string `json:"languageId"`
	Version    int    `json:"version"`
	Text       string `json:"text"`
}

type textDocumentIdentifier struct {
	URI string `json:"uri"`
}

type versionedTextDocument struct {
	URI     string `json:"uri"`
	Version int    `json:"version"`
}

// ContentChangeEvent represents a single textDocument/didChange entry.
// When Range is nil, Text replaces the entire document content.
type ContentChangeEvent struct {
	Range *Range `json:"range,omitempty"`
	Text  string `json:"text"`
}

type didOpenParams struct {
	TextDocument textDocumentItem `json:"textDocument"`
}

type didChangeParams struct {
	TextDocument   versionedTextDocument `json:"textDocument"`
	ContentChanges []ContentChangeEvent  `json:"contentChanges"`
}

type didSaveParams struct {
	TextDocument textDocumentIdentifier `json:"textDocument"`
	Text         *string                `json:"text,omitempty"`
}

type didCloseParams struct {
	TextDocument textDocumentIdentifier `json:"textDocument"`
}
