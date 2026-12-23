package lsp

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"
)

func TestSessionDocumentLifecycle(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	client := startHelper(t, "")
	session, err := StartSession(ctx, client, SessionOptions{RootURI: stringPointer("file:///workspace")})
	if err != nil {
		t.Fatal(err)
	}
	const uri = "file:///workspace/main.go"
	if err := session.OpenDocument(uri, "go", "package main\n"); err != nil {
		t.Fatal(err)
	}
	if err := session.ChangeDocument(uri, "package main\n\nfunc main() {}\n"); err != nil {
		t.Fatal(err)
	}
	saved := "package main\n\nfunc main() {}\n"
	if err := session.SaveDocument(uri, &saved); err != nil {
		t.Fatal(err)
	}
	doc := session.docs[uri]
	if doc == nil || doc.Version != 2 || doc.Text != saved || doc.LanguageID != "go" {
		t.Fatalf("document = %+v", doc)
	}
	seen := map[string]bool{}
	deadline := time.After(time.Second)
	for len(seen) < 3 {
		select {
		case event := <-session.Events():
			var message struct {
				Message string `json:"message"`
			}
			if json.Unmarshal(event.Params, &message) == nil && strings.HasPrefix(message.Message, "textDocument/") {
				seen[message.Message] = true
			}
		case <-deadline:
			t.Fatalf("document notifications seen = %#v", seen)
		}
	}
	if err := session.CloseDocument(uri); err != nil {
		t.Fatal(err)
	}
	if _, ok := session.docs[uri]; ok {
		t.Fatal("closed document remained in session")
	}
	if err := session.Close(ctx); err != nil {
		t.Fatal(err)
	}
}

func TestSessionChangeDocumentIncremental(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	client := startHelper(t, "")
	session, err := StartSession(ctx, client, SessionOptions{RootURI: stringPointer("file:///workspace")})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = session.Close(ctx) }()

	const uri = "file:///workspace/inc.go"
	if err := session.OpenDocument(uri, "go", "package main\nvar x = 1\n"); err != nil {
		t.Fatal(err)
	}
	r := &Range{
		Start: Position{Line: 1, Character: 8},
		End:   Position{Line: 1, Character: 9},
	}
	if err := session.ChangeDocumentIncremental(uri, []ContentChangeEvent{{Range: r, Text: "42"}}); err != nil {
		t.Fatal(err)
	}
	doc := session.docs[uri]
	if doc == nil || doc.Version != 2 || doc.Text != "" {
		t.Fatalf("incremental doc state = %+v, want version=2 and cleared Text", doc)
	}
}

func TestSessionRejectsInvalidDocumentTransitions(t *testing.T) {
	client := startHelper(t, "")
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	session, err := StartSession(ctx, client, SessionOptions{})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = session.Close(ctx) }()
	if err := session.ChangeDocument("file:///missing", "x"); err == nil {
		t.Fatal("change of unopened document unexpectedly succeeded")
	}
	if err := session.OpenDocument("file:///one", "text", "one"); err != nil {
		t.Fatal(err)
	}
	if err := session.OpenDocument("file:///one", "text", "two"); err == nil {
		t.Fatal("duplicate document unexpectedly opened")
	}
	if err := session.CloseDocument("file:///missing"); err == nil {
		t.Fatal("close of unopened document unexpectedly succeeded")
	}
}

func TestSessionFloodDoesNotDeadlockAndClosesEvents(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	client := startHelper(t, "")
	session, err := StartSession(ctx, client, SessionOptions{})
	if err != nil {
		t.Fatal(err)
	}
	// Do not drain session.Events() while 200 notifications arrive alongside
	// a synchronous request; readLoop must not deadlock.
	var res string
	if err := session.Request(ctx, "mte/flood", nil, &res); err != nil {
		t.Fatalf("request during notification flood: %v", err)
	}
	if res != "flooded" {
		t.Fatalf("flood response = %q, want flooded", res)
	}
	if err := session.Close(ctx); err != nil {
		t.Fatal(err)
	}
	deadline := time.After(time.Second)
	for {
		select {
		case _, ok := <-session.Events():
			if !ok {
				return
			}
		case <-deadline:
			t.Fatal("session.Events() was not closed after Close")
		}
	}
}

func TestSessionHandlesWorkspaceConfigurationRequest(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	client := startHelper(t, "")
	session, err := StartSession(ctx, client, SessionOptions{})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = session.Close(ctx) }()

	var ok bool
	if err := session.Request(ctx, "mte/check-config", nil, &ok); err != nil || !ok {
		t.Fatalf("check-config = (%v, %v)", ok, err)
	}
	deadline := time.After(time.Second)
	for {
		select {
		case ev := <-session.Events():
			if ev.Method != "window/logMessage" {
				continue
			}
			var msg struct {
				Message string `json:"message"`
			}
			if json.Unmarshal(ev.Params, &msg) == nil && strings.HasPrefix(msg.Message, "config-result:") {
				if msg.Message != "config-result:[null,null]" {
					t.Fatalf("workspace/configuration result = %q, want [null,null]", msg.Message)
				}
				return
			}
		case <-deadline:
			t.Fatal("timed out waiting for workspace/configuration verification")
		}
	}
}

func stringPointer(value string) *string { return &value }
