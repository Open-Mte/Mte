package app

import (
	"context"
	"encoding/json"
	"path/filepath"
	"strings"
	"sync"

	"github.com/egoist/mygo"

	"mte/internal/lsp"
	"mte/internal/pathutil"
	"mte/internal/symbols"
	"mte/internal/workspace"
)

// pullDiagnosticsForBinding sends a textDocument/diagnostic pull request to
// srv when the server advertises LSP 3.17 pull diagnostics. Results merge into
// srv.diagnostics[uri] alongside push publishDiagnostics.
func (m *lspManager) pullDiagnosticsForBinding(a *app, srv *lspManagedServer, b *lspModelBinding) {
	if a == nil || srv == nil || b == nil || srv.session == nil || srv.state != lspStateReady || !srv.caps.DiagnosticPull {
		return
	}
	od, ok := srv.openDocs[b.uri]
	if !ok || !od.opened {
		return
	}
	snap := b.model.buffer.Snapshot()
	text := snap.String()
	ver := snap.Version()
	sess := srv.session
	uri := b.uri
	epoch := m.epoch
	wake := srv.wake
	prevID := srv.diagResultIDs[uri]
	ident := srv.caps.DiagnosticIdentifier

	go func() {
		if err := m.syncOpenDocLocked(srv, sess, od, text, ver); err != nil {
			return
		}
		ctx, cancel := context.WithTimeout(context.Background(), lspRequestTimeout)
		defer cancel()
		var report lsp.DocumentDiagnosticReport
		params := lsp.DocumentDiagnosticParams{
			TextDocument:     lsp.TextDocumentIdentifier{URI: uri},
			Identifier:       ident,
			PreviousResultID: prevID,
		}
		if err := sess.Request(ctx, "textDocument/diagnostic", params, &report); err != nil {
			return
		}
		m.post(func() {
			if m.epoch != epoch || m.servers[srv.spec.key] != srv || srv.wake != wake {
				return
			}
			if report.ResultID != "" {
				if srv.diagResultIDs == nil {
					srv.diagResultIDs = make(map[string]string)
				}
				srv.diagResultIDs[uri] = report.ResultID
			}
			if strings.EqualFold(report.Kind, "unchanged") {
				return
			}
			same := lsp.DiagnosticsEqual(srv.diagnostics[uri], report.Items)
			if !same {
				if len(report.Items) == 0 {
					delete(srv.diagnostics, uri)
				} else {
					srv.diagnostics[uri] = report.Items
				}
			}
			m.applyDiagnosticsToViews(a, uri)
			if !same {
				m.bumpDiagnostics()
			}
		})
	}()
}

func (m *lspManager) pullDiagnosticsForServer(a *app, srv *lspManagedServer) {
	if a == nil || srv == nil || !srv.caps.DiagnosticPull || srv.state != lspStateReady {
		return
	}
	for _, b := range m.models {
		if b.hasServer(srv) {
			m.pullDiagnosticsForBinding(a, srv, b)
		}
	}
}

// notifyWatchedFiles translates workspace file-watcher events into LSP
// workspace/didChangeWatchedFiles notifications for all ready servers whose
// root contains the affected paths.
func (m *lspManager) notifyWatchedFiles(root string, events []mygo.FileEvent) {
	if root == "" || len(events) == 0 || len(m.servers) == 0 {
		return
	}
	type resolvedEvent struct {
		absPath string
		uri     string
		change  int
	}
	var resolved []resolvedEvent
	addPath := func(rel string, change int) {
		abs := root
		if rel != "" && rel != "." {
			abs = filepath.Join(root, filepath.FromSlash(rel))
		}
		uri := lsp.FileURI(abs)
		if uri == "" {
			return
		}
		resolved = append(resolved, resolvedEvent{absPath: abs, uri: uri, change: change})
	}
	for _, ev := range events {
		switch ev.Op {
		case mygo.FileCreate:
			addPath(ev.Path, lsp.FileChangeCreated)
		case mygo.FileRemove:
			addPath(ev.Path, lsp.FileChangeDeleted)
		case mygo.FileRename:
			if ev.OldPath != "" {
				addPath(ev.OldPath, lsp.FileChangeDeleted)
			}
			if ev.Path != "" {
				addPath(ev.Path, lsp.FileChangeCreated)
			}
		default:
			addPath(ev.Path, lsp.FileChangeChanged)
		}
	}
	if len(resolved) == 0 {
		return
	}
	for _, srv := range m.servers {
		if srv == nil || srv.state != lspStateReady || srv.session == nil || srv.spec == nil {
			continue
		}
		srvRoot := srv.spec.root
		var changes []lsp.FileEvent
		for _, ev := range resolved {
			if srvRoot == "" || pathInside(ev.absPath, srvRoot) || pathutil.Same(ev.absPath, srvRoot) || pathInside(srvRoot, ev.absPath) {
				changes = append(changes, lsp.FileEvent{URI: ev.uri, Type: ev.change})
			}
		}
		if len(changes) == 0 {
			continue
		}
		sess := srv.session
		params := lsp.DidChangeWatchedFilesParams{Changes: changes}
		go func() {
			_ = sess.Client().Notify(context.Background(), "workspace/didChangeWatchedFiles", params)
		}()
	}
}

// hasWorkspaceSymbolServers reports whether any ready server supports workspace/symbol.
func (m *lspManager) hasWorkspaceSymbolServers() bool {
	for _, srv := range m.servers {
		if srv != nil && srv.state == lspStateReady && srv.session != nil && srv.caps.WorkspaceSymbol {
			return true
		}
	}
	return false
}

// queryWorkspaceSymbols queries workspace/symbol across all ready servers that
// advertise workspaceSymbolProvider and converts results to workspace.SymbolMatch.
// Safe to call from a background goroutine after snapshotting servers on the UI thread.
func (m *lspManager) snapshotWorkspaceSymbolServers() []*lsp.Session {
	var sessions []*lsp.Session
	for _, srv := range m.servers {
		if srv != nil && srv.state == lspStateReady && srv.session != nil && srv.caps.WorkspaceSymbol {
			sessions = append(sessions, srv.session)
		}
	}
	return sessions
}

func queryLSPWorkspaceSymbols(ctx context.Context, sessions []*lsp.Session, root, query string) []*workspace.SymbolMatch {
	if len(sessions) == 0 {
		return nil
	}
	var (
		mu  sync.Mutex
		wg  sync.WaitGroup
		out []*workspace.SymbolMatch
	)
	for _, sess := range sessions {
		sess := sess
		wg.Add(1)
		go func() {
			defer wg.Done()
			var raw json.RawMessage
			if err := sess.Request(ctx, "workspace/symbol", lsp.WorkspaceSymbolParams{Query: query}, &raw); err != nil {
				return
			}
			items, err := lsp.DecodeWorkspaceSymbols(raw)
			if err != nil || len(items) == 0 {
				return
			}
			local := make([]*workspace.SymbolMatch, 0, len(items))
			for _, it := range items {
				absPath, ok := lsp.URIPath(it.Location.URI)
				if !ok || absPath == "" {
					continue
				}
				rel := absPath
				if root != "" {
					if r, err := filepath.Rel(root, absPath); err == nil && filepath.IsLocal(r) {
						rel = filepath.ToSlash(r)
					}
				}
				line := max(0, it.Location.Range.Start.Line)
				col := max(0, it.Location.Range.Start.Character)
				local = append(local, &workspace.SymbolMatch{
					Path: rel,
					Symbol: symbols.Symbol{
						Name:      it.Name,
						Kind:      lspSymbolKindName(it.Kind),
						Container: it.ContainerName,
						Line:      line,
						Column:    col,
					},
					DisplayColumn: col + 1,
				})
			}
			mu.Lock()
			out = append(out, local...)
			mu.Unlock()
		}()
	}
	wg.Wait()
	return out
}

func mergeLSPWorkspaceSymbols(lspHits, localHits []*workspace.SymbolMatch) []*workspace.SymbolMatch {
	if len(lspHits) == 0 {
		return localHits
	}
	if len(localHits) == 0 {
		return lspHits
	}
	type symKey struct {
		path string
		line int
		name string
	}
	seen := make(map[symKey]bool, len(lspHits))
	out := make([]*workspace.SymbolMatch, 0, len(lspHits)+len(localHits))
	for _, h := range lspHits {
		k := symKey{path: pathutil.Spelling(h.Path), line: h.Line, name: h.Name}
		if seen[k] {
			continue
		}
		seen[k] = true
		out = append(out, h)
	}
	for _, h := range localHits {
		k := symKey{path: pathutil.Spelling(h.Path), line: h.Line, name: h.Name}
		if seen[k] {
			continue
		}
		seen[k] = true
		out = append(out, h)
	}
	return out
}

func lspSymbolKindName(kind int) string {
	switch kind {
	case 2, 3, 4: // Module, Namespace, Package
		return "module"
	case 5: // Class
		return "class"
	case 6: // Method
		return "method"
	case 7: // Property
		return "property"
	case 8: // Field
		return "field"
	case 9, 12: // Constructor, Function
		return "function"
	case 10, 22: // Enum, EnumMember
		return "enum"
	case 11: // Interface
		return "interface"
	case 13: // Variable
		return "variable"
	case 14: // Constant
		return "constant"
	case 23: // Struct
		return "struct"
	case 26: // TypeParameter
		return "type"
	default:
		return "symbol"
	}
}
