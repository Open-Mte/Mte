package app

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"

	"mte/internal/loc"
	"mte/internal/lsp"
	"mte/internal/pathutil"
)

type lspServerState int

const (
	lspStateIdle lspServerState = iota
	lspStateStarting
	lspStateReady
	lspStateError
	lspStateStopped
)

type lspLane int

const (
	lspLaneCompletion lspLane = iota
	lspLaneHover
	lspLaneDefinition
	lspLaneFormat
)

const (
	lspInitializeTimeout = 15 * time.Second
	lspRequestTimeout    = 2500 * time.Millisecond
	lspFormatTimeout     = 8 * time.Second
	lspChangeDebounce    = 80 * time.Millisecond
	lspIdleShutdownAfter = 5 * time.Minute
	lspCrashToastCooldown = 15 * time.Second
	lspMaxLogLines       = 250
	lspMaxProblems       = 1000
)

type lspOpenDoc struct {
	model         *textModel
	path          string
	uri           string
	langID        string
	syncedVersion uint64
	opened        bool
}

type lspManagedServer struct {
	wake        uint64
	spec        *resolvedLSPServer
	state       lspServerState
	session     *lsp.Session
	caps        lsp.ServerCapabilities
	errText     string
	openDocs    map[string]*lspOpenDoc // keyed by URI
	diagnostics map[string][]lsp.Diagnostic
	logs        []string
	idleTimer   *time.Timer
	lastCrash   time.Time
	cancelStart context.CancelFunc

	// syncMu serializes didOpen/didChange/didSave/didClose calls to this
	// server's session so concurrent debounced edits and on-demand flushes
	// never send stale buffer versions backwards.
	syncMu sync.Mutex
}

type lspModelBinding struct {
	model       *textModel
	path        string
	uri         string
	langID      string
	server      *lspManagedServer
	missingCmd  string
	probeTicket uint64
	changeTimer *time.Timer
}

type lspDocStatus struct {
	enabled    bool
	langID     string
	name       string
	state      lspServerState
	errText    string
	missingCmd string
	server     *lspManagedServer
}

type lspProblemRelated struct {
	Path      string
	URI       string
	Line      int // 1-based
	Column    int // 1-based
	EndLine   int // 1-based
	EndColumn int // 1-based
	Message   string
}

type lspProblem struct {
	Path      string
	URI       string
	Owner     string
	Line      int // 1-based
	Column    int // 1-based
	EndLine   int // 1-based
	EndColumn int // 1-based
	Severity  editor.Severity
	Message   string
	Source    string
	Code      string
	CodeHref  string
	Related   []lspProblemRelated
}

func (p lspProblem) Equal(other lspProblem) bool {
	return p.Path == other.Path &&
		p.URI == other.URI &&
		p.Owner == other.Owner &&
		p.Line == other.Line &&
		p.Column == other.Column &&
		p.EndLine == other.EndLine &&
		p.EndColumn == other.EndColumn &&
		p.Severity == other.Severity &&
		p.Message == other.Message &&
		p.Source == other.Source &&
		p.Code == other.Code &&
		p.CodeHref == other.CodeHref &&
		slices.Equal(p.Related, other.Related)
}

type lspManager struct {
	revision          *ui.Signal[int]
	diagRevision      *ui.Signal[int]
	selectedProblem   *ui.Signal[string]
	collapsedFiles    *ui.Set[string]
	collapsedProblems *ui.Set[string]
	output            *outputManager
	epoch      uint64
	nextWake   uint64
	nextTicket uint64
	servers    map[lspServerKey]*lspManagedServer
	models     map[*textModel]*lspModelBinding
	lanes      map[lspLane]context.CancelFunc
	laneGen    map[lspLane]uint64

	// Overridable in tests to avoid spawning real login shells or waiting 5 min.
	envFunc     func() []string
	idleTimeout time.Duration
	postFunc    func(func())

	postMu sync.RWMutex
	uiCtx  *ui.Context
}

func newLSPManager(output *outputManager) *lspManager {
	return &lspManager{
		revision:          ui.NewSignal(0),
		diagRevision:      ui.NewSignal(0),
		selectedProblem:   ui.NewSignal(""),
		collapsedFiles:    ui.NewSet[string](),
		collapsedProblems: ui.NewSet[string](),
		output:            output,
		servers:           make(map[lspServerKey]*lspManagedServer),
		models:            make(map[*textModel]*lspModelBinding),
		lanes:             make(map[lspLane]context.CancelFunc),
		laneGen:           make(map[lspLane]uint64),
		idleTimeout:       lspIdleShutdownAfter,
	}
}

func (m *lspManager) bind(c *ui.Context) {
	m.postMu.Lock()
	m.uiCtx = c
	m.postMu.Unlock()
}

func (m *lspManager) post(fn func()) {
	if m.postFunc != nil {
		m.postFunc(fn)
		return
	}
	m.postMu.RLock()
	c := m.uiCtx
	m.postMu.RUnlock()
	if c != nil {
		c.Post(fn)
	}
}

func (m *lspManager) env() []string {
	if m.envFunc != nil {
		return m.envFunc()
	}
	return loginShellEnv()
}

func (m *lspManager) bump() {
	m.revision.Update(func(n int) int { return n + 1 })
}

func (m *lspManager) bumpDiagnostics() {
	m.diagRevision.Update(func(n int) int { return n + 1 })
}

func (m *lspManager) hasDiagnostics() bool {
	for _, srv := range m.servers {
		if len(srv.diagnostics) > 0 {
			return true
		}
	}
	return false
}

func (m *lspManager) enabled(a *app) bool {
	return a.prefs.get(lspEnabled, workspaceScope) != "false"
}

func (m *lspManager) cancelLane(lane lspLane) {
	m.laneGen[lane]++
	if cancel, ok := m.lanes[lane]; ok {
		cancel()
		delete(m.lanes, lane)
	}
}

func (m *lspManager) startLane(lane lspLane, timeout time.Duration) (context.Context, context.CancelFunc, uint64) {
	m.cancelLane(lane)
	gen := m.laneGen[lane]
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	m.lanes[lane] = cancel
	return ctx, cancel, gen
}

func (m *lspManager) laneActive(lane lspLane, gen uint64) bool {
	return m.laneGen[lane] == gen
}

func (m *lspManager) cancelAllLanes() {
	for _, lane := range []lspLane{lspLaneCompletion, lspLaneHover, lspLaneDefinition, lspLaneFormat} {
		m.cancelLane(lane)
	}
}

func (m *lspManager) appendLog(srv *lspManagedServer, line string) {
	m.appendLogLevel(srv, outputLevelInfo, line)
}

func (m *lspManager) appendLogLevel(srv *lspManagedServer, level outputLevel, line string) {
	line = strings.TrimRight(line, "\r\n")
	if line == "" {
		return
	}
	ts := time.Now().Format("15:04:05")
	entry := fmt.Sprintf("[%s] %s", ts, line)
	if len(srv.logs) >= lspMaxLogLines {
		copy(srv.logs, srv.logs[1:])
		srv.logs[len(srv.logs)-1] = entry
	} else {
		srv.logs = append(srv.logs, entry)
	}
	if m.output != nil && srv != nil && srv.spec != nil {
		meta := lspOutputChannelMeta(srv.spec)
		m.output.ensureChannel(meta)
		m.output.log(meta.id, level, line)
	}
}

// reset stops all running servers and invalidates in-flight probes.
// Called on workspace switch or when LSP is globally disabled.
func (m *lspManager) reset(a *app) {
	m.epoch++
	m.cancelAllLanes()
	for _, b := range m.models {
		if b.changeTimer != nil {
			b.changeTimer.Stop()
			b.changeTimer = nil
		}
	}
	clear(m.models)
	hadDiags := m.hasDiagnostics()
	for key, srv := range m.servers {
		m.stopServerAsync(srv)
		delete(m.servers, key)
	}
	if a != nil {
		for d := range a.tabs.views {
			if d.edit != nil && d.diff == nil {
				d.edit.SetDiagnostics(d.edit.Buffer.Version(), nil)
			}
		}
	}
	m.bump()
	if hadDiags {
		m.bumpDiagnostics()
	}
}

func (m *lspManager) stopServerAsync(srv *lspManagedServer) {
	if srv == nil {
		return
	}
	if srv.idleTimer != nil {
		srv.idleTimer.Stop()
		srv.idleTimer = nil
	}
	if srv.cancelStart != nil {
		srv.cancelStart()
		srv.cancelStart = nil
	}
	srv.state = lspStateStopped
	sess := srv.session
	srv.session = nil
	if sess != nil {
		go func() {
			ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
			defer cancel()
			_ = sess.Close(ctx)
		}()
	}
}

// reconcile aligns active LSP document bindings with the currently open tabs.
// Split views share a single *textModel and therefore a single LSP didOpen.
func (m *lspManager) reconcile(a *app) {
	if a == nil {
		return
	}
	if !m.enabled(a) {
		if len(m.servers) > 0 || len(m.models) > 0 {
			m.reset(a)
		}
		return
	}
	activeModels := make(map[*textModel]*document)
	for _, d := range a.tabs.Peek() {
		if d.diff != nil || d.edit == nil || d.textModel == nil || d.isUntitled() || d.path == "" {
			continue
		}
		if _, exists := activeModels[d.textModel]; !exists {
			activeModels[d.textModel] = d
		}
	}

	// Detach models that are no longer open in any tab.
	for model, binding := range m.models {
		if _, stillOpen := activeModels[model]; !stillOpen {
			m.detachBinding(a, binding)
			delete(m.models, model)
		}
	}

	// Attach new models or re-probe models whose path or language changed.
	for model, d := range activeModels {
		langID := lspLanguageID(d.language.Peek(), d.path)
		uri := lsp.FileURI(d.path)
		binding, exists := m.models[model]
		if exists && binding.path == d.path && binding.langID == langID {
			// Ensure diagnostics are applied to any newly created split view.
			if binding.server != nil && binding.server.state == lspStateReady {
				if diags := binding.server.diagnostics[binding.uri]; len(diags) > 0 {
					m.applyDiagnosticsToViews(a, binding.server, binding.uri, diags)
				}
			}
			continue
		}
		if exists {
			m.detachBinding(a, binding)
			delete(m.models, model)
		}
		if langID == "" || uri == "" {
			continue
		}
		b := &lspModelBinding{
			model:  model,
			path:   d.path,
			uri:    uri,
			langID: langID,
		}
		m.models[model] = b
		m.probeBinding(a, b)
	}
}

func (m *lspManager) detachBinding(a *app, b *lspModelBinding) {
	if b.changeTimer != nil {
		b.changeTimer.Stop()
		b.changeTimer = nil
	}
	srv := b.server
	b.server = nil
	if a != nil {
		for d := range a.tabs.views {
			if d.textModel == b.model && d.edit != nil {
				d.edit.SetDiagnostics(d.edit.Buffer.Version(), nil)
			}
		}
	}
	if srv == nil {
		return
	}
	openDoc, ok := srv.openDocs[b.uri]
	if ok && openDoc.model == b.model {
		delete(srv.openDocs, b.uri)
		if srv.session != nil && openDoc.opened {
			sess := srv.session
			uri := b.uri
			go func() {
				srv.syncMu.Lock()
				defer srv.syncMu.Unlock()
				_ = sess.CloseDocument(uri)
			}()
		}
		m.scheduleIdleIfEmpty(srv)
	}
	m.bump()
}

func (m *lspManager) probeBinding(a *app, b *lspModelBinding) {
	m.nextTicket++
	ticket := m.nextTicket
	b.probeTicket = ticket
	epoch := m.epoch
	wsRoot := a.root.Peek()
	filePath := b.path
	langID := b.langID
	configs := a.prefs.lspServersFor(workspaceScope)

	go func() {
		env := m.env()
		resolved, missingCmd := resolveLSPServer(wsRoot, filePath, langID, configs, env)
		m.post(func() {
			if m.epoch != epoch {
				return
			}
			cur, ok := m.models[b.model]
			if !ok || cur != b || cur.probeTicket != ticket {
				return
			}
			cur.missingCmd = missingCmd
			if resolved == nil {
				m.bump()
				return
			}
			srv := m.ensureServer(a, resolved)
			cur.server = srv
			m.attachModelToServer(a, cur, srv)
			m.bump()
		})
	}()
}

func (m *lspManager) ensureServer(a *app, spec *resolvedLSPServer) *lspManagedServer {
	if existing, ok := m.servers[spec.key]; ok {
		if existing.state == lspStateStarting || existing.state == lspStateReady {
			if existing.idleTimer != nil {
				existing.idleTimer.Stop()
				existing.idleTimer = nil
			}
			return existing
		}
		delete(m.servers, spec.key)
	}
	m.nextWake++
	srv := &lspManagedServer{
		wake:        m.nextWake,
		spec:        spec,
		state:       lspStateStarting,
		openDocs:    make(map[string]*lspOpenDoc),
		diagnostics: make(map[string][]lsp.Diagnostic),
	}
	if m.output != nil {
		m.output.ensureChannel(lspOutputChannelMeta(spec))
	}
	m.appendLog(srv, fmt.Sprintf("starting %s in %s", strings.Join(spec.command, " "), spec.root))
	m.servers[spec.key] = srv
	m.startServer(a, srv)
	return srv
}

func (m *lspManager) startServer(a *app, srv *lspManagedServer) {
	epoch := m.epoch
	wake := srv.wake
	spec := srv.spec
	ctx, cancel := context.WithTimeout(context.Background(), lspInitializeTimeout)
	srv.cancelStart = cancel

	go func() {
		client, err := lsp.Start(ctx, lsp.Options{
			Command: spec.command,
			Dir:     spec.root,
			Env:     spec.env,
		})
		if err != nil {
			m.post(func() {
				cancel()
				if m.epoch != epoch || m.servers[spec.key] != srv || srv.wake != wake {
					return
				}
				srv.cancelStart = nil
				srv.state = lspStateError
				srv.errText = err.Error()
				m.appendLogLevel(srv, outputLevelError, "start failed: "+err.Error())
				m.bump()
			})
			return
		}

		pid := os.Getpid()
		rootURI := lsp.FileURI(spec.root)
		folders := []lsp.WorkspaceFolder{{URI: rootURI, Name: filepath.Base(spec.root)}}
		sess, err := lsp.StartSession(ctx, client, lsp.SessionOptions{
			ProcessID:          &pid,
			RootURI:            &rootURI,
			WorkspaceFolders:   folders,
			Capabilities:       lsp.DefaultClientCapabilities(),
			InitializationOpts: spec.initOptions,
			ClientInfo:         map[string]string{"name": "MTE", "version": "0.1.0"},
			RequestHandler:     makeServerRequestHandler(spec, folders),
		})
		if err != nil {
			stderr := strings.TrimSpace(client.Stderr())
			shutCtx, shutCancel := context.WithTimeout(context.Background(), time.Second)
			_ = client.Shutdown(shutCtx)
			shutCancel()
			m.post(func() {
				cancel()
				if m.epoch != epoch || m.servers[spec.key] != srv || srv.wake != wake {
					return
				}
				srv.cancelStart = nil
				srv.state = lspStateError
				srv.errText = formatServerFailure(err, stderr)
				m.appendLogLevel(srv, outputLevelError, "initialize failed: "+srv.errText)
				m.bump()
			})
			return
		}

		caps := lsp.ParseServerCapabilities(sess.Capabilities())
		m.post(func() {
			cancel()
			if m.epoch != epoch || m.servers[spec.key] != srv || srv.wake != wake {
				go func() {
					c, stop := context.WithTimeout(context.Background(), 2*time.Second)
					defer stop()
					_ = sess.Close(c)
				}()
				return
			}
			srv.cancelStart = nil
			srv.session = sess
			srv.caps = caps
			srv.state = lspStateReady
			srv.errText = ""
			m.appendLog(srv, fmt.Sprintf("ready (encoding=%s)", caps.PositionEncoding))

			// Push configured runtime settings if present.
			if len(spec.settings) > 0 {
				go func() {
					_ = sess.Client().Notify(context.Background(), "workspace/didChangeConfiguration", lsp.DidChangeConfigurationParams{
						Settings: spec.settings,
					})
				}()
			}

			// Open all documents currently bound to this server.
			for _, b := range m.models {
				if b.server == srv {
					m.openBoundDocument(srv, b)
				}
			}
			m.scheduleIdleIfEmpty(srv)
			m.bump()
			go m.consumeServerEvents(a, srv, sess, epoch, wake)
		})
	}()
}

func makeServerRequestHandler(spec *resolvedLSPServer, folders []lsp.WorkspaceFolder) lsp.Handler {
	return func(method string, params json.RawMessage) (any, error) {
		switch method {
		case "workspace/configuration":
			var req struct {
				Items []struct {
					Section string `json:"section"`
				} `json:"items"`
			}
			if err := json.Unmarshal(params, &req); err != nil {
				return nil, err
			}
			res := make([]any, len(req.Items))
			for i, item := range req.Items {
				if len(spec.settings) == 0 {
					continue
				}
				if item.Section == "" {
					res[i] = spec.settings
				} else if v, ok := spec.settings[item.Section]; ok {
					res[i] = v
				} else if spec.section != "" && item.Section == spec.section {
					res[i] = spec.settings
				}
			}
			return res, nil
		case "workspace/workspaceFolders":
			return folders, nil
		case "workspace/applyEdit":
			return map[string]any{
				"applied":       false,
				"failureReason": "workspace edits not supported",
			}, nil
		default:
			return nil, nil
		}
	}
}

func (m *lspManager) consumeServerEvents(a *app, srv *lspManagedServer, sess *lsp.Session, epoch, wake uint64) {
	for ev := range sess.Events() {
		ev := ev
		switch ev.Method {
		case "textDocument/publishDiagnostics":
			var params lsp.PublishDiagnosticsParams
			if err := json.Unmarshal(ev.Params, &params); err != nil || params.URI == "" {
				continue
			}
			m.post(func() {
				if m.epoch != epoch || m.servers[srv.spec.key] != srv || srv.wake != wake {
					return
				}
				same := lsp.DiagnosticsEqual(srv.diagnostics[params.URI], params.Diagnostics)
				if !same {
					if len(params.Diagnostics) == 0 {
						delete(srv.diagnostics, params.URI)
					} else {
						srv.diagnostics[params.URI] = params.Diagnostics
					}
				}
				m.applyDiagnosticsToViews(a, srv, params.URI, params.Diagnostics)
				if !same {
					m.bumpDiagnostics()
				}
			})
		case "window/logMessage", "window/showMessage":
			var msg struct {
				Type    int    `json:"type"`
				Message string `json:"message"`
			}
			if err := json.Unmarshal(ev.Params, &msg); err != nil || strings.TrimSpace(msg.Message) == "" {
				continue
			}
			m.post(func() {
				if m.epoch != epoch || m.servers[srv.spec.key] != srv || srv.wake != wake {
					return
				}
				level := outputLevelInfo
				switch msg.Type {
				case 1:
					level = outputLevelError
				case 2:
					level = outputLevelWarning
				}
				m.appendLogLevel(srv, level, msg.Message)
			})
		}
	}
	// Session events closed: server exited or was shut down.
	stderr := strings.TrimSpace(sess.Client().Stderr())
	m.post(func() {
		if m.epoch != epoch || m.servers[srv.spec.key] != srv || srv.wake != wake {
			return
		}
		if srv.state == lspStateStopped {
			return
		}
		srv.state = lspStateError
		srv.session = nil
		srv.errText = formatServerFailure(lsp.ErrServerExited, stderr)
		for _, od := range srv.openDocs {
			od.opened = false
		}
		m.appendLogLevel(srv, outputLevelError, "server exited: "+srv.errText)
		if time.Since(srv.lastCrash) >= lspCrashToastCooldown {
			srv.lastCrash = time.Now()
			if a != nil && a.win != nil {
				ui.Current().AddToast(ui.Toast{
					Title:       loc.LspServerCrashed(srv.spec.name),
					Description: firstLineSummary(srv.errText),
					Type:        "warning",
				})
			}
		}
		m.bump()
	})
}

func (m *lspManager) attachModelToServer(a *app, b *lspModelBinding, srv *lspManagedServer) {
	if srv.idleTimer != nil {
		srv.idleTimer.Stop()
		srv.idleTimer = nil
	}
	if srv.state == lspStateReady {
		m.openBoundDocument(srv, b)
		if diags := srv.diagnostics[b.uri]; len(diags) > 0 {
			m.applyDiagnosticsToViews(a, srv, b.uri, diags)
		}
	}
}

func (m *lspManager) openBoundDocument(srv *lspManagedServer, b *lspModelBinding) {
	if srv.session == nil || srv.state != lspStateReady || !srv.caps.SyncOpenClose {
		return
	}
	if existing, ok := srv.openDocs[b.uri]; ok && existing.opened {
		return
	}
	snap := b.model.buffer.Snapshot()
	text := snap.String()
	ver := snap.Version()
	od := &lspOpenDoc{
		model:         b.model,
		path:          b.path,
		uri:           b.uri,
		langID:        b.langID,
		syncedVersion: ver,
		opened:        true,
	}
	srv.openDocs[b.uri] = od
	sess := srv.session
	go func() {
		srv.syncMu.Lock()
		defer srv.syncMu.Unlock()
		_ = sess.OpenDocument(od.uri, od.langID, text)
	}()
}

// notifyBufferChanged schedules a debounced textDocument/didChange for the
// document's shared *textModel.
func (m *lspManager) notifyBufferChanged(a *app, d *document) {
	if d == nil || d.textModel == nil {
		return
	}
	b, ok := m.models[d.textModel]
	if !ok || b.server == nil || b.server.state != lspStateReady {
		return
	}
	if b.changeTimer != nil {
		b.changeTimer.Stop()
	}
	epoch := m.epoch
	model := d.textModel
	b.changeTimer = time.AfterFunc(lspChangeDebounce, func() {
		m.post(func() {
			if m.epoch != epoch {
				return
			}
			cur, ok := m.models[model]
			if !ok || cur.server == nil || cur.server.state != lspStateReady || cur.server.session == nil {
				return
			}
			cur.changeTimer = nil
			m.flushBindingAsync(cur)
		})
	})
}

func (m *lspManager) flushBindingAsync(b *lspModelBinding) {
	srv := b.server
	if srv == nil || srv.session == nil || srv.state != lspStateReady || srv.caps.SyncChange == lsp.TextDocumentSyncNone {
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
	go func() {
		m.syncOpenDocLocked(srv, sess, od, text, ver)
	}()
}

// syncOpenDocLocked sends didChange if ver is newer than the last version sent.
// Safe to call from any background goroutine before issuing an LSP request.
func (m *lspManager) syncOpenDocLocked(srv *lspManagedServer, sess *lsp.Session, od *lspOpenDoc, text string, ver uint64) error {
	srv.syncMu.Lock()
	defer srv.syncMu.Unlock()
	if !od.opened {
		return nil
	}
	if ver <= od.syncedVersion {
		return nil
	}
	if err := sess.ChangeDocument(od.uri, text); err != nil {
		return err
	}
	od.syncedVersion = ver
	return nil
}

// notifySaved flushes any pending edit and sends textDocument/didSave.
func (m *lspManager) notifySaved(d *document) {
	if d == nil || d.textModel == nil {
		return
	}
	b, ok := m.models[d.textModel]
	if !ok || b.server == nil || b.server.state != lspStateReady || b.server.session == nil {
		return
	}
	if b.changeTimer != nil {
		b.changeTimer.Stop()
		b.changeTimer = nil
	}
	srv := b.server
	od, ok := srv.openDocs[b.uri]
	if !ok || !od.opened {
		return
	}
	snap := d.buffer.Snapshot()
	text := snap.String()
	ver := snap.Version()
	sess := srv.session
	includeText := srv.caps.SyncSaveIncludeText
	sendSave := srv.caps.SyncSave
	go func() {
		_ = m.syncOpenDocLocked(srv, sess, od, text, ver)
		if !sendSave {
			return
		}
		srv.syncMu.Lock()
		defer srv.syncMu.Unlock()
		var savedText *string
		if includeText {
			savedText = &text
		}
		_ = sess.SaveDocument(od.uri, savedText)
	}()
}

func (m *lspManager) scheduleIdleIfEmpty(srv *lspManagedServer) {
	if len(srv.openDocs) > 0 || srv.state != lspStateReady {
		return
	}
	if srv.idleTimer != nil {
		srv.idleTimer.Stop()
	}
	timeout := m.idleTimeout
	if timeout <= 0 {
		return
	}
	epoch := m.epoch
	wake := srv.wake
	key := srv.spec.key
	srv.idleTimer = time.AfterFunc(timeout, func() {
		m.post(func() {
			if m.epoch != epoch {
				return
			}
			cur := m.servers[key]
			if cur != srv || cur.wake != wake || len(cur.openDocs) > 0 {
				return
			}
			hadDiags := len(cur.diagnostics) > 0
			m.appendLog(cur, "idle timeout reached, shutting down")
			m.stopServerAsync(cur)
			delete(m.servers, key)
			m.bump()
			if hadDiags {
				m.bumpDiagnostics()
			}
		})
	})
}

func (m *lspManager) applyDiagnosticsToViews(a *app, srv *lspManagedServer, uri string, diags []lsp.Diagnostic) {
	if a == nil {
		return
	}
	path, ok := lsp.URIPath(uri)
	if !ok {
		return
	}
	for d := range a.tabs.views {
		if d.diff != nil || d.edit == nil || d.isUntitled() {
			continue
		}
		if !pathutil.Same(d.path, path) {
			continue
		}
		buf := d.edit.Buffer
		converted := lspDiagnostics(buf, diags, srv.caps.PositionEncoding)
		d.edit.SetDiagnostics(buf.Version(), converted)
	}
}

// restartForDocument restarts the language server serving d (or triggers a
// fresh probe if none is currently running).
func (m *lspManager) restartForDocument(a *app, d *document) {
	if d == nil || d.textModel == nil {
		return
	}
	b, ok := m.models[d.textModel]
	if !ok {
		m.reconcile(a)
		return
	}
	if b.server != nil {
		m.restartServer(a, b.server)
		return
	}
	m.probeBinding(a, b)
}

func (m *lspManager) restartByKey(a *app, key lspServerKey, name string) bool {
	if srv, ok := m.servers[key]; ok {
		m.restartServer(a, srv)
		return true
	}
	if name != "" {
		for _, srv := range m.serverList() {
			if srv.spec.name == name {
				m.restartServer(a, srv)
				return true
			}
		}
	}
	return false
}

func (m *lspManager) restartServer(a *app, srv *lspManagedServer) {
	if srv == nil {
		return
	}
	key := srv.spec.key
	affected := make([]*lspModelBinding, 0)
	for _, b := range m.models {
		if b.server == srv {
			b.server = nil
			affected = append(affected, b)
		}
	}
	hadDiags := len(srv.diagnostics) > 0
	m.stopServerAsync(srv)
	delete(m.servers, key)
	if a != nil {
		for _, b := range affected {
			for d := range a.tabs.views {
				if d.textModel == b.model && d.edit != nil {
					d.edit.SetDiagnostics(d.edit.Buffer.Version(), nil)
				}
			}
			m.probeBinding(a, b)
		}
	}
	m.bump()
	if hadDiags {
		m.bumpDiagnostics()
	}
}

func (m *lspManager) statusFor(a *app, d *document) lspDocStatus {
	if a == nil || !m.enabled(a) {
		return lspDocStatus{enabled: false}
	}
	if d == nil || d.textModel == nil || d.isUntitled() || d.diff != nil {
		return lspDocStatus{enabled: true}
	}
	langID := lspLanguageID(d.language.Peek(), d.path)
	st := lspDocStatus{enabled: true, langID: langID}
	b, ok := m.models[d.textModel]
	if !ok {
		return st
	}
	st.missingCmd = b.missingCmd
	if b.server != nil {
		st.server = b.server
		st.name = b.server.spec.name
		st.state = b.server.state
		st.errText = b.server.errText
	}
	return st
}

func (m *lspManager) readyBinding(d *document) (*lspModelBinding, *lspManagedServer, *lspOpenDoc) {
	if d == nil || d.textModel == nil {
		return nil, nil, nil
	}
	b, ok := m.models[d.textModel]
	if !ok || b.server == nil || b.server.state != lspStateReady || b.server.session == nil {
		return nil, nil, nil
	}
	od := b.server.openDocs[b.uri]
	if od == nil || !od.opened {
		return nil, nil, nil
	}
	return b, b.server, od
}

func (m *lspManager) diagnosticsCounts() (errs, warns int) {
	for _, srv := range m.servers {
		for _, diags := range srv.diagnostics {
			for _, diag := range diags {
				switch lspDiagnosticSeverity(diag.Severity) {
				case editor.SeverityError:
					errs++
				case editor.SeverityWarning:
					warns++
				}
			}
		}
	}
	return errs, warns
}

func normalizeDiagnosticMessage(msg string) string {
	msg = strings.ReplaceAll(msg, "\r\n", "\n")
	msg = strings.ReplaceAll(msg, "\r", "\n")
	return strings.TrimSpace(msg)
}

func lspProblemFromDiagnostic(path, uri, owner string, diag lsp.Diagnostic) lspProblem {
	endLine := diag.Range.End.Line + 1
	endCol := diag.Range.End.Character + 1
	startLine := diag.Range.Start.Line + 1
	startCol := diag.Range.Start.Character + 1
	if endLine < startLine || (endLine == startLine && endCol < startCol) {
		endLine, endCol = startLine, startCol
	}
	codeHref := ""
	if diag.CodeDescription != nil {
		codeHref = strings.TrimSpace(diag.CodeDescription.Href)
	}
	var related []lspProblemRelated
	if len(diag.RelatedInformation) > 0 {
		related = make([]lspProblemRelated, 0, len(diag.RelatedInformation))
		for _, info := range diag.RelatedInformation {
			relPath, _ := lsp.URIPath(info.Location.URI)
			rStartLine := info.Location.Range.Start.Line + 1
			rStartCol := info.Location.Range.Start.Character + 1
			rEndLine := info.Location.Range.End.Line + 1
			rEndCol := info.Location.Range.End.Character + 1
			if rEndLine < rStartLine || (rEndLine == rStartLine && rEndCol < rStartCol) {
				rEndLine, rEndCol = rStartLine, rStartCol
			}
			related = append(related, lspProblemRelated{
				Path:      relPath,
				URI:       info.Location.URI,
				Line:      rStartLine,
				Column:    rStartCol,
				EndLine:   rEndLine,
				EndColumn: rEndCol,
				Message:   normalizeDiagnosticMessage(info.Message),
			})
		}
	}
	if owner == "" {
		owner = diag.Source
	}
	return lspProblem{
		Path:      path,
		URI:       uri,
		Owner:     owner,
		Line:      startLine,
		Column:    startCol,
		EndLine:   endLine,
		EndColumn: endCol,
		Severity:  lspDiagnosticSeverity(diag.Severity),
		Message:   normalizeDiagnosticMessage(diag.Message),
		Source:    diag.Source,
		Code:      strings.TrimSpace(string(diag.Code)),
		CodeHref:  codeHref,
		Related:   related,
	}
}

func (m *lspManager) diagnosticsForPath(path string) []lspProblem {
	if path == "" {
		return nil
	}
	var out []lspProblem
	for _, srv := range m.servers {
		owner := ""
		if srv.spec != nil {
			owner = srv.spec.name
		}
		for uri, diags := range srv.diagnostics {
			diagPath, ok := lsp.URIPath(uri)
			if !ok || !pathutil.Same(diagPath, path) {
				continue
			}
			for _, diag := range diags {
				out = append(out, lspProblemFromDiagnostic(diagPath, uri, owner, diag))
			}
		}
	}
	return out
}

func (m *lspManager) collectProblems() ([]lspProblem, int) {
	var out []lspProblem
	total := 0
	for _, srv := range m.servers {
		owner := ""
		if srv.spec != nil {
			owner = srv.spec.name
		}
		for uri, diags := range srv.diagnostics {
			path, ok := lsp.URIPath(uri)
			if !ok {
				continue
			}
			for _, diag := range diags {
				total++
				out = append(out, lspProblemFromDiagnostic(path, uri, owner, diag))
			}
		}
	}
	slices.SortFunc(out, func(a, b lspProblem) int {
		if c := strings.Compare(a.Path, b.Path); c != 0 {
			return c
		}
		if c := cmp.Compare(a.Line, b.Line); c != 0 {
			return c
		}
		if c := cmp.Compare(a.Column, b.Column); c != 0 {
			return c
		}
		return cmp.Compare(a.Severity, b.Severity)
	})
	hidden := 0
	if len(out) > lspMaxProblems {
		hidden = len(out) - lspMaxProblems
		out = out[:lspMaxProblems]
	}
	return out, hidden
}

func (m *lspManager) serverList() []*lspManagedServer {
	list := make([]*lspManagedServer, 0, len(m.servers))
	for _, srv := range m.servers {
		list = append(list, srv)
	}
	slices.SortFunc(list, func(a, b *lspManagedServer) int {
		if c := strings.Compare(a.spec.name, b.spec.name); c != 0 {
			return c
		}
		return strings.Compare(a.spec.root, b.spec.root)
	})
	return list
}

func formatServerFailure(err error, stderr string) string {
	msg := ""
	if err != nil {
		msg = err.Error()
	}
	if stderr == "" {
		return msg
	}
	lines := strings.Split(stderr, "\n")
	var tail []string
	for i := len(lines) - 1; i >= 0 && len(tail) < 3; i-- {
		line := strings.TrimSpace(lines[i])
		if line == "" {
			continue
		}
		if len(line) > 160 {
			line = line[:160] + "…"
		}
		tail = append(tail, line)
	}
	slices.Reverse(tail)
	if len(tail) == 0 {
		return msg
	}
	if msg == "" {
		return strings.Join(tail, "\n")
	}
	return msg + "\n" + strings.Join(tail, "\n")
}

func firstLineSummary(text string) string {
	first, _, _ := strings.Cut(strings.TrimSpace(text), "\n")
	if len(first) > 140 {
		return first[:140] + "…"
	}
	return first
}
