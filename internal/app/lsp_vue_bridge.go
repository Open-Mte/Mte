package app

import (
	"bytes"
	"context"
	"encoding/json"
	"strings"
	"time"

	"mte/internal/lsp"
	"mte/internal/pathutil"
)

const lspBridgeTimeout = 10 * time.Second

// tsServerRequest represents a `tsserver/request` notification emitted by
// @vue/language-server asking the client to proxy a tsserver command through
// the companion TypeScript server hosting @vue/typescript-plugin.
type tsServerRequest struct {
	ID      json.RawMessage
	Command string
	Args    json.RawMessage
	Nested  bool
}

type pendingTSServerBridge struct {
	from     *lspManagedServer
	fromWake uint64
	request  tsServerRequest
}

// isVuePluginHost reports whether spec represents a TypeScript language server
// configured with @vue/typescript-plugin.
func isVuePluginHost(spec *resolvedLSPServer) bool {
	return spec != nil && strings.Contains(spec.key.initOptions, vueTSPluginName)
}

// parseTSServerRequest decodes `[id, command, args]` or legacy `[[id, command, args]]`.
func parseTSServerRequest(params json.RawMessage) (tsServerRequest, bool) {
	trimmed := bytes.TrimSpace(params)
	if len(trimmed) == 0 || trimmed[0] != '[' {
		return tsServerRequest{}, false
	}
	var items []json.RawMessage
	if err := json.Unmarshal(trimmed, &items); err != nil || len(items) == 0 {
		return tsServerRequest{}, false
	}
	first := bytes.TrimSpace(items[0])
	if len(first) > 0 && first[0] == '[' {
		req, ok := parseTSServerRequest(first)
		if !ok {
			return tsServerRequest{}, false
		}
		req.Nested = true
		return req, true
	}
	if len(items) < 2 {
		return tsServerRequest{}, false
	}
	if len(first) == 0 || (first[0] != '"' && first[0] != '-' && (first[0] < '0' || first[0] > '9')) {
		return tsServerRequest{}, false
	}
	var command string
	if err := json.Unmarshal(items[1], &command); err != nil || command == "" {
		return tsServerRequest{}, false
	}
	args := json.RawMessage("null")
	if len(items) >= 3 && len(bytes.TrimSpace(items[2])) > 0 {
		args = bytes.Clone(bytes.TrimSpace(items[2]))
	}
	return tsServerRequest{
		ID:      bytes.Clone(first),
		Command: command,
		Args:    args,
	}, true
}

func sendTSServerResponse(sess *lsp.Session, req tsServerRequest, body json.RawMessage) {
	if sess == nil {
		return
	}
	payload := bytes.TrimSpace(body)
	if len(payload) == 0 {
		payload = json.RawMessage("null")
	}
	pair := []json.RawMessage{req.ID, payload}
	var params any = pair
	if req.Nested {
		params = [][]json.RawMessage{pair}
	}
	_ = sess.Client().Notify(context.Background(), "tsserver/response", params)
}

func decodeTSServerBody(raw json.RawMessage) json.RawMessage {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return nil
	}
	if trimmed[0] == '{' {
		var envelope map[string]json.RawMessage
		if err := json.Unmarshal(trimmed, &envelope); err == nil {
			if body, ok := envelope["body"]; ok {
				return bytes.TrimSpace(body)
			}
		}
	}
	return trimmed
}

// resolveVueCompanionTSServer builds the companion typescript-language-server
// configured with @vue/typescript-plugin for a Vue server at vueProg in root.
// TypeScript 7's native `tsc` cannot host tsserver plugins and is skipped.
func resolveVueCompanionTSServer(root, workspaceRoot, vueProg string, env []string) (*resolvedLSPServer, string) {
	pkgDir := vueLanguageServerPackageDir(vueProg)
	if pkgDir == "" {
		return nil, "missing @vue/language-server package for @vue/typescript-plugin"
	}
	prog, fromProject, ok := findExecutableWithOrigin(
		tsServerProgram,
		root,
		workspaceRoot,
		[]string{"node_modules/.bin/typescript-language-server"},
		env,
	)
	if !ok {
		return nil, "typescript-language-server not found for Vue script support"
	}
	if !tsServerUsable(root, prog) {
		return nil, "typescript-language-server requires TypeScript 5/6 tsserver.js for Vue plugin support"
	}
	initOpts := map[string]any{
		"plugins": []map[string]any{
			{
				"name":      vueTSPluginName,
				"location":  pkgDir,
				"languages": []string{"vue"},
			},
		},
	}
	srv := buildResolvedServer(tsServerProgram, root, []string{prog, "--stdio"}, env, initOpts, nil, "")
	srv.fromProject = fromProject || isInsideProjectRoots(pkgDir, root, workspaceRoot)
	srv.autoSelected = true
	return srv, ""
}

// bridgeTSServerRequest forwards a Vue server's tsserver/request to the
// companion TypeScript server hosting @vue/typescript-plugin in the same root.
// Queues requests while the companion is still initializing, or replies null
// immediately if no live companion exists so Vue never stalls waiting.
func (m *lspManager) bridgeTSServerRequest(from *lspManagedServer, req tsServerRequest) {
	if from == nil || from.spec == nil || from.session == nil {
		return
	}
	var target *lspManagedServer
	for _, cand := range m.servers {
		if cand == from || cand.spec == nil || !isVuePluginHost(cand.spec) {
			continue
		}
		if !pathutil.Same(cand.spec.root, from.spec.root) {
			continue
		}
		if cand.state == lspStateReady {
			target = cand
			break
		}
		if cand.state == lspStateStarting && target == nil {
			target = cand
		}
	}
	if target == nil {
		sess := from.session
		go sendTSServerResponse(sess, req, nil)
		return
	}
	if target.state == lspStateStarting {
		target.bridgedQueue = append(target.bridgedQueue, pendingTSServerBridge{
			from:     from,
			fromWake: from.wake,
			request:  req,
		})
		return
	}
	m.forwardTSServerRequest(from, from.wake, target, req)
}

func (m *lspManager) forwardTSServerRequest(from *lspManagedServer, fromWake uint64, target *lspManagedServer, req tsServerRequest) {
	if from == nil || from.session == nil || target == nil || target.session == nil {
		if from != nil && from.session != nil {
			sess := from.session
			go sendTSServerResponse(sess, req, nil)
		}
		return
	}
	fromSess := from.session
	targetSess := target.session
	args := req.Args
	if len(bytes.TrimSpace(args)) == 0 {
		args = json.RawMessage("null")
	}
	params := map[string]any{
		"command": "typescript.tsserverRequest",
		"arguments": []any{
			req.Command,
			args,
			map[string]any{"isAsync": true, "lowPriority": true},
		},
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), lspBridgeTimeout)
		defer cancel()
		var raw json.RawMessage
		err := targetSess.Request(ctx, "workspace/executeCommand", params, &raw)
		var body json.RawMessage
		if err == nil {
			body = decodeTSServerBody(raw)
		}
		sendTSServerResponse(fromSess, req, body)
	}()
}

func (m *lspManager) flushBridgedRequests(target *lspManagedServer) {
	if target == nil || len(target.bridgedQueue) == 0 {
		return
	}
	queued := target.bridgedQueue
	target.bridgedQueue = nil
	for _, item := range queued {
		if item.from == nil || item.from.wake != item.fromWake || item.from.state != lspStateReady || item.from.session == nil {
			continue
		}
		m.forwardTSServerRequest(item.from, item.fromWake, target, item.request)
	}
}

func (m *lspManager) failBridgedRequests(target *lspManagedServer) {
	if target == nil || len(target.bridgedQueue) == 0 {
		return
	}
	queued := target.bridgedQueue
	target.bridgedQueue = nil
	for _, item := range queued {
		if item.from == nil || item.from.wake != item.fromWake || item.from.session == nil {
			continue
		}
		sess := item.from.session
		req := item.request
		go sendTSServerResponse(sess, req, nil)
	}
}
