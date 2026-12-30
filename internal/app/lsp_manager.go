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
	"mte/internal/settings"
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
	lspLaneTypeDefinition
	lspLaneFormat
	lspLaneReferences
	lspLaneRename
	lspLaneCodeAction
	lspLaneSignature
	lspLaneHighlight
	lspLaneInlay
	lspLaneSemantic
)

const (
	lspInitializeTimeout   = 15 * time.Second
	lspRequestTimeout      = 2500 * time.Millisecond
	lspFormatTimeout       = 8 * time.Second
	lspChangeDebounce      = 80 * time.Millisecond
	lspIdleShutdownAfter   = 5 * time.Minute
	lspCrashToastCooldown  = 15 * time.Second
	lspMaxLogLines         = 250
	lspMaxProblems         = 1000
	lspMaxDocumentBytes    = 4 << 20
	lspMaxDocumentLines    = 100_000
	lspMaxPendingIncEvents = 256
	lspMaxPendingIncBytes  = 256 << 10
)

type lspOpenDoc struct {
	model         *textModel
	path          string
	uri           string
	langID        string
	syncedVersion uint64          // guarded by srv.syncMu
	opened        bool            // guarded by srv.syncMu / UI thread
	openSent      bool            // guarded by srv.syncMu
	openSnap      editor.Snapshot // immutable initial snapshot for didOpen
	encoding      lsp.PositionEncoding
	incremental   bool

	// deltaMu guards pending incremental edits accumulated by Buffer.OnEdit.
	// Lock order: srv.syncMu -> deltaMu, or binding.editMu -> deltaMu.
	// Never acquire srv.syncMu while holding deltaMu or binding.editMu.
	deltaMu      sync.Mutex
	deltaBaseVer uint64
	deltaHeadVer uint64
	pending      []lsp.ContentChangeEvent
	pendingBytes int
	forceFull    bool
}

func lspDocumentTooLarge(buf *editor.Buffer) bool {
	return buf != nil && (buf.Len() > lspMaxDocumentBytes || buf.LineCount() > lspMaxDocumentLines)
}

func snapshotOffsetToLSPPosition(snap editor.Snapshot, offset int, enc lsp.PositionEncoding) lsp.Position {
	offset = max(0, min(offset, snap.Len()))
	line := snap.LineOf(offset)
	lineStart := snap.LineStart(line)
	return lsp.Position{
		Line:      line,
		Character: lsp.CharacterWidth(snap.Slice(lineStart, offset), enc),
	}
}

func identifierAtSnapshotOffset(snap editor.Snapshot, offset int) string {
	if offset < 0 || offset > snap.Len() {
		return ""
	}
	line := snap.LineOf(offset)
	return identifierAtOffset(snap.Line(line), offset-snap.LineStart(line))
}

type lspManagedServer struct {
	wake             uint64
	spec             *resolvedLSPServer
	state            lspServerState
	session          *lsp.Session
	caps             lsp.ServerCapabilities
	errText          string
	openDocs         map[string]*lspOpenDoc // keyed by URI
	companionHolders map[*lspModelBinding]bool
	bridgedQueue     []pendingTSServerBridge
	diagnostics      map[string][]lsp.Diagnostic
	diagResultIDs    map[string]string
	logs             []string
	idleTimer        *time.Timer
	lastCrash        time.Time
	cancelStart      context.CancelFunc

	// syncMu serializes didOpen/didChange/didSave/didClose calls to this
	// server's session so concurrent debounced edits and on-demand flushes
	// never send stale buffer versions backwards.
	syncMu sync.Mutex
}

type lspModelBinding struct {
	model             *textModel
	path              string
	uri               string
	langID            string
	server            *lspManagedServer
	auxServers        []*lspManagedServer
	companionServer   *lspManagedServer
	pendingSpec       *resolvedLSPServer
	pendingAux        []*resolvedLSPServer
	pendingCompanion  *resolvedLSPServer
	needsApproval     bool
	projectDisabled   bool
	missingCmd        string
	unsupportedReason string
	install           *lspInstallPlan
	probeTicket       uint64
	offEdit           func()
	editMu            sync.Mutex
	editDocs          []*lspOpenDoc
	timerMu           sync.Mutex
	changeTimer       *time.Timer
}

func (b *lspModelBinding) allServers() []*lspManagedServer {
	if b == nil {
		return nil
	}
	out := make([]*lspManagedServer, 0, 1+len(b.auxServers))
	if b.server != nil {
		out = append(out, b.server)
	}
	for _, aux := range b.auxServers {
		if aux != nil && aux != b.server {
			out = append(out, aux)
		}
	}
	return out
}

func (b *lspModelBinding) hasServer(srv *lspManagedServer) bool {
	if b == nil || srv == nil {
		return false
	}
	if b.server == srv {
		return true
	}
	return slices.Contains(b.auxServers, srv)
}

func (b *lspModelBinding) hasReadyServer() bool {
	for _, srv := range b.allServers() {
		if srv.state == lspStateReady && srv.session != nil {
			return true
		}
	}
	return false
}

type lspDocStatus struct {
	enabled           bool
	langID            string
	name              string
	state             lspServerState
	errText           string
	missingCmd        string
	unsupportedReason string
	needsApproval     bool
	projectDisabled   bool
	pendingSpec       *resolvedLSPServer
	install           *lspInstallPlan
	server            *lspManagedServer
	auxServers        []*lspManagedServer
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
	renameDialog      *ui.Signal[*lspRenameState]
	output            *outputManager
	store             settings.Store
	policy            settings.LSPPolicy
	policyPending     chan struct{}
	epoch             uint64
	nextWake          uint64
	nextTicket        uint64
	servers           map[lspServerKey]*lspManagedServer
	models            map[*textModel]*lspModelBinding
	lanes             map[lspLane]context.CancelFunc
	laneGen           map[lspLane]uint64
	failedPrograms    map[string]bool
	offeredInstalls   map[string]bool
	offeredApprovals  map[string]bool
	peekCache         *lspPeekBufferCache
	hoverInDiagCard   bool

	// Overridable in tests to avoid spawning real login shells or waiting 5 min.
	envFunc     func() []string
	idleTimeout time.Duration
	postFunc    func(func())
	toastFunc   func(ui.Toast)

	postMu sync.RWMutex
	uiCtx  *ui.Context
}

func newLSPManager(output *outputManager, store settings.Store) *lspManager {
	policy, _ := store.LoadLSPPolicy()
	return &lspManager{
		revision:          ui.NewSignal(0),
		diagRevision:      ui.NewSignal(0),
		selectedProblem:   ui.NewSignal(""),
		collapsedFiles:    ui.NewSet[string](),
		collapsedProblems: ui.NewSet[string](),
		renameDialog:      ui.NewSignal[*lspRenameState](nil),
		output:            output,
		store:             store,
		policy:            policy,
		servers:           make(map[lspServerKey]*lspManagedServer),
		models:            make(map[*textModel]*lspModelBinding),
		lanes:             make(map[lspLane]context.CancelFunc),
		laneGen:           make(map[lspLane]uint64),
		failedPrograms:    make(map[string]bool),
		offeredInstalls:   make(map[string]bool),
		offeredApprovals:  make(map[string]bool),
		peekCache:         newLSPPeekBufferCache(),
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

// defaultLSPEnv can be overridden in tests so host-installed language servers
// (such as gopls on a developer machine) never leak into unrelated UI tests.
var defaultLSPEnv func() []string

func (m *lspManager) env() []string {
	if m.envFunc != nil {
		return m.envFunc()
	}
	if defaultLSPEnv != nil {
		return defaultLSPEnv()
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

func (m *lspManager) autoStartEnabled(a *app) bool {
	if a == nil || a.prefs == nil {
		return true
	}
	return a.prefs.get(lspAutoStart, userScope) != "false"
}

func (m *lspManager) mayAutoStart(a *app, spec *resolvedLSPServer) bool {
	if spec == nil {
		return false
	}
	if m.policy.IsDisabled(spec.root) || m.policy.IsIgnored(spec.root) {
		return false
	}
	if m.policy.IsApproved(spec.root, spec.approvalRecord()) {
		return true
	}
	// Security boundary:
	// 1. Never silently execute binaries or plugins located inside the project
	//    directory (e.g. node_modules/.bin, .venv/bin, project Vue plugins) or
	//    commands overridden by workspace settings without explicit approval.
	if spec.fromProject || spec.fromWorkspaceConfig {
		return false
	}
	// 2. Never silently start even a global PATH language server in an
	//    untrusted workspace, because global servers (e.g. rust-analyzer,
	//    typescript-language-server, vtsls, svelteserver) execute workspace
	//    build scripts, proc-macros, plugins, or project tsserver.js.
	if !a.isWorkspaceTrusted(spec.root) {
		return false
	}
	return m.autoStartEnabled(a)
}

func (m *lspManager) savePolicyAsync() {
	if m.store.Dir == "" {
		return
	}
	snapshot := m.policy.Clone()
	prev := m.policyPending
	done := make(chan struct{})
	m.policyPending = done
	store := m.store
	go func() {
		if prev != nil {
			<-prev
		}
		_ = store.SaveLSPPolicy(snapshot)
		close(done)
	}()
}

func (m *lspManager) waitPolicy() {
	if m.policyPending != nil {
		<-m.policyPending
		m.policyPending = nil
	}
}

func (m *lspManager) showToast(a *app, toast ui.Toast) {
	if m.toastFunc != nil {
		m.toastFunc(toast)
		return
	}
	if a == nil || a.win == nil {
		return
	}
	var actions []notificationAction
	if toast.Action != "" {
		actions = []notificationAction{{
			Label:   toast.Action,
			Primary: true,
			Run:     toast.OnAction,
		}}
	}
	a.notify(notificationRequest{
		ID:          toast.ID,
		Severity:    notificationSeverity(toast.Type),
		Title:       toast.Title,
		Description: toast.Description,
		Source:      "LSP",
		Actions:     actions,
		Timeout:     toast.Timeout,
		OnClose:     toast.OnClose,
	})
}

func (m *lspManager) onAutoStartChanged(a *app) {
	if a == nil || !m.enabled(a) {
		return
	}
	if !m.autoStartEnabled(a) {
		m.bump()
		return
	}
	started := false
	for _, b := range m.models {
		if b.server != nil || b.pendingSpec == nil || !b.needsApproval {
			continue
		}
		if m.mayAutoStart(a, b.pendingSpec) && (b.pendingCompanion == nil || m.mayAutoStart(a, b.pendingCompanion)) {
			spec := b.pendingSpec
			comp := b.pendingCompanion
			auxSpecs := b.pendingAux
			b.pendingSpec = nil
			b.pendingCompanion = nil
			b.pendingAux = nil
			b.needsApproval = false
			srv := m.ensureServer(a, spec)
			b.server = srv
			m.attachModelToServer(a, b, srv)
			if comp != nil {
				m.attachCompanionToBinding(a, b, comp)
			}
			for _, aux := range auxSpecs {
				if m.mayAutoStart(a, aux) {
					m.attachAuxToBinding(a, b, aux)
				}
			}
			started = true
		}
	}
	if started {
		m.bump()
	}
}

func (m *lspManager) onWorkspaceTrustChanged(a *app) {
	if a == nil || !m.enabled(a) {
		return
	}
	changed := false
	hadDiags := m.hasDiagnostics()

	// 1. Stop any running servers whose root is no longer trusted (unless
	//    explicitly approved per-command in lsp-policy.json).
	for key, srv := range m.servers {
		if srv.spec == nil || m.mayAutoStart(a, srv.spec) || m.policy.IsApproved(srv.spec.root, srv.spec.approvalRecord()) {
			continue
		}
		for _, b := range m.models {
			if b.companionServer == srv {
				delete(srv.companionHolders, b)
				b.companionServer = nil
				b.pendingCompanion = srv.spec
			}
			if idx := slices.Index(b.auxServers, srv); idx >= 0 {
				b.auxServers = slices.Delete(b.auxServers, idx, idx+1)
				b.pendingAux = append(b.pendingAux, srv.spec)
			}
			if b.server == srv {
				b.server = nil
				b.pendingSpec = srv.spec
				b.needsApproval = true
				for d := range a.tabs.views {
					if d.textModel == b.model && d.edit != nil {
						applyEditorDiagnostics(d, nil)
					}
				}
			}
		}
		m.stopServerAsync(srv)
		delete(m.servers, key)
		changed = true
	}

	// 2. Wake pending models that are now permitted under the updated trust state.
	for _, b := range m.models {
		if b.server == nil && b.pendingSpec != nil && b.needsApproval {
			if m.mayAutoStart(a, b.pendingSpec) && (b.pendingCompanion == nil || m.mayAutoStart(a, b.pendingCompanion)) {
				spec := b.pendingSpec
				comp := b.pendingCompanion
				auxSpecs := b.pendingAux
				b.pendingSpec = nil
				b.pendingCompanion = nil
				b.pendingAux = nil
				b.needsApproval = false
				srv := m.ensureServer(a, spec)
				b.server = srv
				m.attachModelToServer(a, b, srv)
				if comp != nil {
					m.attachCompanionToBinding(a, b, comp)
				}
				for _, aux := range auxSpecs {
					if m.mayAutoStart(a, aux) {
						m.attachAuxToBinding(a, b, aux)
					} else {
						b.pendingAux = append(b.pendingAux, aux)
					}
				}
				changed = true
				continue
			}
		}
		if len(b.pendingAux) > 0 {
			var remaining []*resolvedLSPServer
			for _, aux := range b.pendingAux {
				if m.mayAutoStart(a, aux) {
					m.attachAuxToBinding(a, b, aux)
					changed = true
				} else {
					remaining = append(remaining, aux)
				}
			}
			b.pendingAux = remaining
		}
	}
	if changed {
		m.bump()
		if hadDiags {
			m.bumpDiagnostics()
		}
	}
}

func (m *lspManager) attachAuxToBinding(a *app, b *lspModelBinding, auxSpec *resolvedLSPServer) {
	if a == nil || b == nil || auxSpec == nil {
		return
	}
	auxSrv := m.ensureServer(a, auxSpec)
	if !slices.Contains(b.auxServers, auxSrv) {
		b.auxServers = append(b.auxServers, auxSrv)
	}
	m.attachModelToServer(a, b, auxSrv)
}

func (m *lspManager) attachCompanionToBinding(a *app, b *lspModelBinding, compSpec *resolvedLSPServer) {
	if a == nil || b == nil || compSpec == nil {
		return
	}
	compSrv := m.ensureServer(a, compSpec)
	if compSrv.idleTimer != nil {
		compSrv.idleTimer.Stop()
		compSrv.idleTimer = nil
	}
	compSrv.companionHolders[b] = true
	b.companionServer = compSrv
}

func (m *lspManager) approveAndStart(a *app, spec *resolvedLSPServer) {
	if a == nil || spec == nil || !m.enabled(a) {
		return
	}
	record := spec.approvalRecord()
	changed := m.policy.Approve(spec.root, record)
	delete(m.failedPrograms, pathutil.Spelling(spec.command[0]))
	srv := m.ensureServer(a, spec)
	for _, b := range m.models {
		if b.server != nil || b.pendingSpec == nil {
			continue
		}
		if b.pendingSpec.key == spec.key {
			comp := b.pendingCompanion
			auxSpecs := b.pendingAux
			b.pendingSpec = nil
			b.pendingCompanion = nil
			b.pendingAux = nil
			b.needsApproval = false
			b.projectDisabled = false
			b.server = srv
			m.attachModelToServer(a, b, srv)
			if comp != nil {
				if m.policy.Approve(comp.root, comp.approvalRecord()) {
					changed = true
				}
				delete(m.failedPrograms, pathutil.Spelling(comp.command[0]))
				m.attachCompanionToBinding(a, b, comp)
			}
			for _, aux := range auxSpecs {
				if m.policy.Approve(aux.root, aux.approvalRecord()) {
					changed = true
				}
				delete(m.failedPrograms, pathutil.Spelling(aux.command[0]))
				m.attachAuxToBinding(a, b, aux)
			}
		}
	}
	if changed {
		m.savePolicyAsync()
	}
	m.bump()
}

func (m *lspManager) ignoreProject(a *app, root string) {
	if root == "" {
		return
	}
	if m.policy.Ignore(root) {
		m.savePolicyAsync()
	}
	m.bump()
}

func (m *lspManager) disableProject(a *app, root string) {
	if root == "" {
		return
	}
	if m.policy.Disable(root, func(rec string) bool {
		return lspApprovalBelongsToRoot(rec, root)
	}) {
		m.savePolicyAsync()
	}
	hadDiags := m.hasDiagnostics()
	for key, srv := range m.servers {
		if !pathutil.Same(srv.spec.root, root) {
			continue
		}
		for _, b := range m.models {
			if b.companionServer == srv {
				delete(srv.companionHolders, b)
				b.companionServer = nil
				b.pendingCompanion = srv.spec
			}
			if idx := slices.Index(b.auxServers, srv); idx >= 0 {
				b.auxServers = slices.Delete(b.auxServers, idx, idx+1)
				b.pendingAux = append(b.pendingAux, srv.spec)
			}
			if b.server == srv {
				b.server = nil
				b.pendingSpec = srv.spec
				b.needsApproval = false
				b.projectDisabled = true
				if a != nil {
					for d := range a.tabs.views {
						if d.textModel == b.model && d.edit != nil {
							applyEditorDiagnostics(d, nil)
						}
					}
				}
			}
		}
		m.stopServerAsync(srv)
		delete(m.servers, key)
	}
	for _, b := range m.models {
		if b.pendingSpec != nil && pathutil.Same(b.pendingSpec.root, root) {
			b.needsApproval = false
			b.projectDisabled = true
		}
	}
	m.bump()
	if hadDiags {
		m.bumpDiagnostics()
	}
}

func (m *lspManager) onInstallCompleted(a *app, plan *lspInstallPlan) {
	if a == nil || plan == nil || !m.enabled(a) {
		return
	}
	if m.envFunc == nil {
		resetLoginShellEnv()
	}
	delete(m.offeredInstalls, plan.serverName)
	// Clear failure records so newly installed servers can be probed cleanly.
	clear(m.failedPrograms)
	var affected []*lspModelBinding
	srvDef, hasDef := builtinServerNamed(plan.serverName)
	for _, b := range m.models {
		if b.server != nil && b.server.state == lspStateReady {
			continue
		}
		matches := b.langID == plan.langID ||
			(b.install != nil && b.install.serverName == plan.serverName) ||
			(hasDef && slices.Contains(srvDef.languages, b.langID))
		if matches {
			affected = append(affected, b)
		}
	}
	for _, b := range affected {
		if b.server != nil {
			m.detachBinding(a, b)
		}
		b.missingCmd = ""
		b.unsupportedReason = ""
		b.install = nil
		b.pendingSpec = nil
		b.needsApproval = false
		m.probeBinding(a, b)
	}
	m.showToast(a, ui.Toast{
		Title:       loc.LspInstallCompleted(plan.serverName),
		Description: plan.commandLine(),
		Type:        "info",
		Timeout:     6 * time.Second,
	})
	m.bump()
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
	for _, lane := range []lspLane{
		lspLaneCompletion, lspLaneHover, lspLaneDefinition, lspLaneTypeDefinition, lspLaneFormat,
		lspLaneReferences, lspLaneRename, lspLaneCodeAction, lspLaneSignature,
		lspLaneHighlight, lspLaneInlay, lspLaneSemantic,
	} {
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
	clear(m.failedPrograms)
	clear(m.offeredInstalls)
	clear(m.offeredApprovals)
	hadDiags := m.hasDiagnostics()
	for key, srv := range m.servers {
		m.stopServerAsync(srv)
		delete(m.servers, key)
	}
	if a != nil {
		for d := range a.tabs.views {
			if d.edit != nil && d.diff == nil {
				applyEditorDiagnostics(d, nil)
				d.setLSPInlays(nil)
				d.setLSPHighlights(nil)
				if len(d.edit.SemanticTokens) > 0 {
					d.edit.SemanticTokens = nil
					d.edit.Refresh()
				}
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
	m.failBridgedRequests(srv)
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
		if lspDocumentTooLarge(d.textModel.buffer) {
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
			if binding.hasReadyServer() {
				m.applyDiagnosticsToViews(a, binding.uri)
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
		b.offEdit = model.buffer.OnEdit(func(old, next editor.Snapshot, changes []editor.Change) {
			m.onBufferEdit(a, b, old, next, changes)
		})
		m.models[model] = b
		m.probeBinding(a, b)
	}
}

func (m *lspManager) detachBinding(a *app, b *lspModelBinding) {
	if b.offEdit != nil {
		b.offEdit()
		b.offEdit = nil
	}
	b.editMu.Lock()
	b.editDocs = nil
	b.editMu.Unlock()
	b.timerMu.Lock()
	if b.changeTimer != nil {
		b.changeTimer.Stop()
		b.changeTimer = nil
	}
	b.timerMu.Unlock()
	servers := b.allServers()
	b.server = nil
	b.auxServers = nil
	comp := b.companionServer
	b.companionServer = nil
	if comp != nil {
		delete(comp.companionHolders, b)
		m.scheduleIdleIfEmpty(comp)
	}
	if a != nil {
		for d := range a.tabs.views {
			if d.textModel == b.model && d.edit != nil {
				applyEditorDiagnostics(d, nil)
			}
		}
	}
	if len(servers) == 0 {
		return
	}
	for _, srv := range servers {
		openDoc, ok := srv.openDocs[b.uri]
		if ok && openDoc.model == b.model {
			delete(srv.openDocs, b.uri)
			if srv.session != nil && openDoc.opened {
				sess := srv.session
				uri := b.uri
				srvCopy := srv
				odCopy := openDoc
				go func() {
					srvCopy.syncMu.Lock()
					defer srvCopy.syncMu.Unlock()
					odCopy.opened = false
					if odCopy.openSent {
						_ = sess.CloseDocument(uri)
					}
				}()
			}
			m.scheduleIdleIfEmpty(srv)
		}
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
	wsConfigs := a.prefs.lspServerLayer(workspaceScope)
	failedSnapshot := make(map[string]bool, len(m.failedPrograms))
	for k, v := range m.failedPrograms {
		failedSnapshot[k] = v
	}

	go func() {
		env := m.env()
		res := resolveLSPServerDetailed(wsRoot, filePath, langID, configs, wsConfigs, env, failedSnapshot)
		m.post(func() {
			if m.epoch != epoch {
				return
			}
			cur, ok := m.models[b.model]
			if !ok || cur != b || cur.probeTicket != ticket {
				return
			}
			cur.missingCmd = res.missingCmd
			cur.unsupportedReason = res.unsupportedReason
			cur.install = res.install
			cur.pendingSpec = nil
			cur.pendingAux = nil
			cur.pendingCompanion = nil
			cur.needsApproval = false
			cur.projectDisabled = false

			if res.server == nil {
				// Even if no primary server is installed, attach any already-installed
				// auxiliary servers (e.g. oxlint, ruff) that are allowed to auto-start,
				// and retain gated ones so trusting the workspace wakes them immediately.
				for _, aux := range res.auxServers {
					if m.policy.IsDisabled(aux.root) {
						continue
					}
					if m.mayAutoStart(a, aux) {
						m.attachAuxToBinding(a, cur, aux)
					} else {
						cur.pendingAux = append(cur.pendingAux, aux)
					}
				}
				m.offerMissingOrUnsupported(a, cur, wsRoot)
				m.bump()
				return
			}
			spec := res.server
			if m.policy.IsDisabled(spec.root) {
				cur.pendingSpec = spec
				cur.pendingCompanion = res.companion
				cur.pendingAux = res.auxServers
				cur.projectDisabled = true
				m.bump()
				return
			}
			if !m.mayAutoStart(a, spec) || (res.companion != nil && !m.mayAutoStart(a, res.companion)) {
				cur.pendingSpec = spec
				cur.pendingCompanion = res.companion
				cur.pendingAux = res.auxServers
				cur.needsApproval = true
				m.offerApproval(a, spec)
				m.bump()
				return
			}
			// If this exact binary already failed during this session and no
			// other candidate was available, reattach to the error state instead
			// of respawning in a loop; explicit Restart clears failedPrograms.
			if existing, ok := m.servers[spec.key]; ok && existing.state == lspStateError && m.failedPrograms[pathutil.Spelling(spec.command[0])] {
				cur.server = existing
				m.bump()
				return
			}
			srv := m.ensureServer(a, spec)
			cur.server = srv
			m.attachModelToServer(a, cur, srv)
			if res.companion != nil {
				m.attachCompanionToBinding(a, cur, res.companion)
			} else if res.companionErr != "" {
				m.appendLogLevel(srv, outputLevelWarning, res.companionErr)
			}
			for _, aux := range res.auxServers {
				if m.policy.IsDisabled(aux.root) {
					continue
				}
				if m.mayAutoStart(a, aux) {
					m.attachAuxToBinding(a, cur, aux)
				} else {
					cur.pendingAux = append(cur.pendingAux, aux)
				}
			}
			m.bump()
		})
	}()
}

func (m *lspManager) offerApproval(a *app, spec *resolvedLSPServer) {
	if a == nil || spec == nil || m.policy.Excludes(spec.root) {
		return
	}
	rec := spec.approvalRecord()
	if m.offeredApprovals[rec] {
		return
	}
	m.offeredApprovals[rec] = true
	project := filepath.Base(spec.root)
	if project == "" || project == "." {
		project = spec.root
	}
	desc := loc.LspOfferTrust()
	if spec.fromProject || spec.fromWorkspaceConfig {
		desc = loc.LspOfferProjectBinary()
	}
	specCopy := spec
	m.showToast(a, ui.Toast{
		ID:          "lsp-approve:" + rec,
		Title:       loc.LspOfferTitle(project, spec.name),
		Description: desc,
		Type:        "info",
		Action:      loc.LspEnable(),
		Timeout:     15 * time.Second,
		OnAction:    func() { m.approveAndStart(a, specCopy) },
	})
}

func (m *lspManager) offerMissingOrUnsupported(a *app, b *lspModelBinding, wsRoot string) {
	if a == nil || b == nil {
		return
	}
	checkRoot := wsRoot
	if b.install != nil && b.install.root != "" {
		checkRoot = b.install.root
	}
	if checkRoot != "" && m.policy.Excludes(checkRoot) {
		return
	}
	if b.install != nil {
		key := b.install.serverName
		if m.offeredInstalls[key] {
			return
		}
		m.offeredInstalls[key] = true
		plan := *b.install
		if plan.available() {
			desc := plan.commandLine()
			if b.unsupportedReason != "" {
				desc = b.unsupportedReason
			}
			m.showToast(a, ui.Toast{
				ID:          "lsp-install:" + plan.serverName,
				Title:       loc.LspMissingServer(plan.serverName),
				Description: desc,
				Type:        "info",
				Action:      loc.LspInstallServer(plan.serverName),
				Timeout:     15 * time.Second,
				OnAction:    func() { a.installLSP(&plan) },
			})
			return
		}
		desc := plan.instructions()
		if b.unsupportedReason != "" {
			desc = b.unsupportedReason
		}
		m.showToast(a, ui.Toast{
			ID:          "lsp-install:" + plan.serverName,
			Title:       loc.LspMissingServer(plan.serverName),
			Description: desc,
			Type:        "info",
			Action:      loc.LspConfigureServers(),
			Timeout:     15 * time.Second,
			OnAction:    func() { a.openSettingsAt(settings.LSPServers) },
		})
		return
	}
	if b.unsupportedReason != "" {
		key := "unsupported:" + b.langID
		if m.offeredInstalls[key] {
			return
		}
		m.offeredInstalls[key] = true
		m.showToast(a, ui.Toast{
			ID:          "lsp-unsupported:" + b.langID,
			Title:       loc.LspStatus(),
			Description: b.unsupportedReason,
			Type:        "warning",
			Timeout:     12 * time.Second,
		})
	}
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
		wake:             m.nextWake,
		spec:             spec,
		state:            lspStateStarting,
		openDocs:         make(map[string]*lspOpenDoc),
		companionHolders: make(map[*lspModelBinding]bool),
		diagnostics:      make(map[string][]lsp.Diagnostic),
		diagResultIDs:    make(map[string]string),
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
				m.failBridgedRequests(srv)
				m.appendLogLevel(srv, outputLevelError, "start failed: "+err.Error())
				m.tryFallbackAfterFailure(a, srv)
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
			RequestHandler:     m.makeServerRequestHandler(a, srv, folders, epoch, wake),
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
				m.failBridgedRequests(srv)
				m.appendLogLevel(srv, outputLevelError, "initialize failed: "+srv.errText)
				m.tryFallbackAfterFailure(a, srv)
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

			// Open all documents currently bound to this server (primary or auxiliary).
			for _, b := range m.models {
				if b.hasServer(srv) {
					m.openBoundDocument(a, srv, b)
				}
			}
			m.flushBridgedRequests(srv)
			m.scheduleIdleIfEmpty(srv)
			m.bump()
			go m.consumeServerEvents(a, srv, sess, epoch, wake)
		})
	}()
}

func (m *lspManager) makeServerRequestHandler(a *app, srv *lspManagedServer, folders []lsp.WorkspaceFolder, epoch, wake uint64) lsp.Handler {
	spec := srv.spec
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
			if a == nil {
				return map[string]any{"applied": false, "failureReason": "editor unavailable"}, nil
			}
			var req lsp.ApplyWorkspaceEditParams
			if err := json.Unmarshal(params, &req); err != nil {
				return map[string]any{"applied": false, "failureReason": err.Error()}, nil
			}
			type applyResult struct {
				applied bool
				reason  string
			}
			done := make(chan applyResult, 1)
			m.post(func() {
				if m.epoch != epoch || srv.wake != wake || srv.state != lspStateReady {
					done <- applyResult{applied: false, reason: "language server session changed"}
					return
				}
				_, err := a.applyLSPWorkspaceEdit(req.Edit, srv.caps.PositionEncoding, srv.spec.root)
				if err != nil {
					done <- applyResult{applied: false, reason: err.Error()}
					return
				}
				done <- applyResult{applied: true}
			})
			select {
			case r := <-done:
				if r.applied {
					return map[string]any{"applied": true}, nil
				}
				return map[string]any{"applied": false, "failureReason": r.reason}, nil
			case <-time.After(5 * time.Second):
				return map[string]any{"applied": false, "failureReason": "timed out applying workspace edit"}, nil
			}
		case "workspace/inlayHint/refresh":
			if a != nil {
				m.post(func() {
					if m.epoch != epoch || srv.wake != wake || srv.state != lspStateReady {
						return
					}
					for d := range a.tabs.views {
						if d.diff == nil && d.edit != nil && !d.isUntitled() {
							a.requestLSPInlayHints(d)
						}
					}
				})
			}
			return nil, nil
		case "workspace/semanticTokens/refresh":
			if a != nil {
				m.post(func() {
					if m.epoch != epoch || srv.wake != wake || srv.state != lspStateReady {
						return
					}
					for d := range a.tabs.views {
						if d.diff == nil && d.edit != nil && !d.isUntitled() {
							a.requestLSPSemanticTokens(d)
						}
					}
				})
			}
			return nil, nil
		case "workspace/diagnostic/refresh":
			if a != nil {
				m.post(func() {
					if m.epoch != epoch || srv.wake != wake || srv.state != lspStateReady {
						return
					}
					m.pullDiagnosticsForServer(a, srv)
				})
			}
			return nil, nil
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
				m.applyDiagnosticsToViews(a, params.URI)
				if !same {
					m.bumpDiagnostics()
				}
			})
		case "tsserver/request":
			req, ok := parseTSServerRequest(ev.Params)
			if !ok {
				continue
			}
			m.post(func() {
				if m.epoch != epoch || m.servers[srv.spec.key] != srv || srv.wake != wake {
					return
				}
				m.bridgeTSServerRequest(srv, req)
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
		m.failBridgedRequests(srv)
		for _, od := range srv.openDocs {
			od.opened = false
		}
		m.appendLogLevel(srv, outputLevelError, "server exited: "+srv.errText)
		if time.Since(srv.lastCrash) >= lspCrashToastCooldown {
			srv.lastCrash = time.Now()
			m.showToast(a, ui.Toast{
				Title:       loc.LspServerCrashed(srv.spec.name),
				Description: firstLineSummary(srv.errText),
				Type:        "warning",
			})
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
		m.openBoundDocument(a, srv, b)
		if diags := srv.diagnostics[b.uri]; len(diags) > 0 {
			m.applyDiagnosticsToViews(a, b.uri)
		}
	}
}

func (m *lspManager) openBoundDocument(a *app, srv *lspManagedServer, b *lspModelBinding) {
	if srv.session == nil || srv.state != lspStateReady || !srv.caps.SyncOpenClose {
		return
	}
	if existing, ok := srv.openDocs[b.uri]; ok && existing.opened {
		return
	}
	snap := b.model.buffer.Snapshot()
	ver := snap.Version()
	od := &lspOpenDoc{
		model:         b.model,
		path:          b.path,
		uri:           b.uri,
		langID:        b.langID,
		syncedVersion: ver,
		opened:        true,
		openSnap:      snap,
		encoding:      srv.caps.PositionEncoding,
		incremental:   srv.caps.SyncChange == lsp.TextDocumentSyncIncremental,
		deltaBaseVer:  ver,
		deltaHeadVer:  ver,
	}
	srv.openDocs[b.uri] = od
	b.editMu.Lock()
	b.editDocs = append(b.editDocs, od)
	b.editMu.Unlock()
	sess := srv.session
	go func() {
		srv.syncMu.Lock()
		_ = m.ensureOpenedLocked(sess, od)
		srv.syncMu.Unlock()
		if srv.caps.DiagnosticPull && a != nil {
			m.post(func() {
				m.pullDiagnosticsForBinding(a, srv, b)
			})
		}
	}()
}

// ensureOpenedLocked sends textDocument/didOpen once before any didChange/didSave.
// Caller must hold srv.syncMu.
func (m *lspManager) ensureOpenedLocked(sess *lsp.Session, od *lspOpenDoc) error {
	if !od.opened {
		return nil
	}
	if od.openSent {
		return nil
	}
	text := od.openSnap.String()
	od.openSnap = editor.Snapshot{}
	if err := sess.OpenDocument(od.uri, od.langID, text); err != nil {
		return err
	}
	od.openSent = true
	return nil
}

// onBufferEdit records incremental deltas from Buffer.OnEdit and schedules a
// debounced flush. Runs with buffer unlocked on whichever goroutine edited it.
func (m *lspManager) onBufferEdit(a *app, b *lspModelBinding, old, next editor.Snapshot, changes []editor.Change) {
	if next.Len() > lspMaxDocumentBytes || next.LineCount() > lspMaxDocumentLines {
		m.post(func() { m.reconcile(a) })
		return
	}
	b.editMu.Lock()
	docs := slices.Clone(b.editDocs)
	b.editMu.Unlock()
	if len(docs) == 0 {
		return
	}

	oldVer, newVer := old.Version(), next.Version()
	wholeReplace := len(changes) == 1 && changes[0].OldStart == 0 && changes[0].OldEnd == old.Len()

	for _, od := range docs {
		od.deltaMu.Lock()
		switch {
		case !od.incremental || od.forceFull:
			od.deltaHeadVer = newVer
		case len(changes) == 0:
			if od.deltaHeadVer == oldVer {
				od.deltaHeadVer = newVer
			} else {
				od.forceFull = true
				od.pending = nil
				od.pendingBytes = 0
				od.deltaHeadVer = newVer
			}
		case od.deltaHeadVer != oldVer || wholeReplace:
			od.forceFull = true
			od.pending = nil
			od.pendingBytes = 0
			od.deltaHeadVer = newVer
		default:
			// Emit non-overlapping changes in reverse offset order so each
			// LSP sequential change uses the exact positions from old.
			for i := len(changes) - 1; i >= 0; i-- {
				c := changes[i]
				startPos := snapshotOffsetToLSPPosition(old, c.OldStart, od.encoding)
				endPos := snapshotOffsetToLSPPosition(old, c.OldEnd, od.encoding)
				inserted := next.Slice(c.NewStart, c.NewEnd)
				od.pending = append(od.pending, lsp.ContentChangeEvent{
					Range: &lsp.Range{Start: startPos, End: endPos},
					Text:  inserted,
				})
				od.pendingBytes += len(inserted)
			}
			if len(od.pending) > lspMaxPendingIncEvents || od.pendingBytes > lspMaxPendingIncBytes {
				od.forceFull = true
				od.pending = nil
				od.pendingBytes = 0
			}
			od.deltaHeadVer = newVer
		}
		od.deltaMu.Unlock()
	}
	m.scheduleBindingFlush(a, b)
}

func (m *lspManager) scheduleBindingFlush(a *app, b *lspModelBinding) {
	model := b.model
	b.timerMu.Lock()
	if b.changeTimer != nil {
		b.changeTimer.Stop()
	}
	b.changeTimer = time.AfterFunc(lspChangeDebounce, func() {
		m.post(func() {
			cur, ok := m.models[model]
			if !ok || cur != b || !cur.hasReadyServer() {
				return
			}
			cur.timerMu.Lock()
			cur.changeTimer = nil
			cur.timerMu.Unlock()
			m.flushBindingAsync(a, cur)
		})
	})
	b.timerMu.Unlock()
}

// notifyBufferChanged schedules a debounced textDocument/didChange for all
// ready language servers bound to the document's shared *textModel.
func (m *lspManager) notifyBufferChanged(a *app, d *document) {
	if d == nil || d.textModel == nil {
		return
	}
	b, ok := m.models[d.textModel]
	if !ok || !b.hasReadyServer() {
		return
	}
	if b.offEdit != nil {
		// Buffer.OnEdit already captured this edit and scheduled the flush.
		return
	}
	m.scheduleBindingFlush(a, b)
}

func (m *lspManager) flushBindingAsync(a *app, b *lspModelBinding) {
	snap := b.model.buffer.Snapshot()
	for _, srv := range b.allServers() {
		if srv == nil || srv.session == nil || srv.state != lspStateReady || srv.caps.SyncChange == lsp.TextDocumentSyncNone {
			continue
		}
		od, ok := srv.openDocs[b.uri]
		if !ok || !od.opened {
			continue
		}
		srvCopy := srv
		sess := srv.session
		go func() {
			if err := m.syncOpenDocLocked(srvCopy, sess, od, snap); err == nil && srvCopy.caps.DiagnosticPull && a != nil {
				m.post(func() {
					m.pullDiagnosticsForBinding(a, srvCopy, b)
				})
			}
		}()
	}
}

// syncOpenDocLocked sends incremental or full didChange if snap is newer than
// the last version sent. Safe to call from any background goroutine.
func (m *lspManager) syncOpenDocLocked(srv *lspManagedServer, sess *lsp.Session, od *lspOpenDoc, snap editor.Snapshot) error {
	srv.syncMu.Lock()
	defer srv.syncMu.Unlock()
	if !od.opened {
		return nil
	}
	if err := m.ensureOpenedLocked(sess, od); err != nil {
		return err
	}
	ver := snap.Version()
	if ver <= od.syncedVersion {
		return nil
	}

	var incEvents []lsp.ContentChangeEvent
	useInc := false
	od.deltaMu.Lock()
	if od.incremental && !od.forceFull && od.deltaBaseVer == od.syncedVersion && od.deltaHeadVer == ver {
		incEvents = od.pending
		od.pending = nil
		od.pendingBytes = 0
		od.deltaBaseVer = ver
		useInc = true
	} else {
		od.pending = nil
		od.pendingBytes = 0
		if od.deltaHeadVer == ver {
			od.forceFull = false
			od.deltaBaseVer = ver
		} else {
			// Another edit landed after snap; force full resync on next flush.
			od.forceFull = true
		}
	}
	od.deltaMu.Unlock()

	if useInc {
		if len(incEvents) == 0 {
			od.syncedVersion = ver
			return nil
		}
		if err := sess.ChangeDocumentIncremental(od.uri, incEvents); err != nil {
			od.deltaMu.Lock()
			od.forceFull = true
			od.pending = nil
			od.pendingBytes = 0
			od.deltaMu.Unlock()
			return err
		}
		od.syncedVersion = ver
		return nil
	}

	if err := sess.ChangeDocument(od.uri, snap.String()); err != nil {
		return err
	}
	od.syncedVersion = ver
	return nil
}

// notifySaved flushes any pending edit and sends textDocument/didSave to all
// ready servers bound to d.
func (m *lspManager) notifySaved(a *app, d *document) {
	if d == nil || d.textModel == nil {
		return
	}
	b, ok := m.models[d.textModel]
	if !ok || !b.hasReadyServer() {
		return
	}
	b.timerMu.Lock()
	if b.changeTimer != nil {
		b.changeTimer.Stop()
		b.changeTimer = nil
	}
	b.timerMu.Unlock()
	snap := d.buffer.Snapshot()
	for _, srv := range b.allServers() {
		if srv == nil || srv.session == nil || srv.state != lspStateReady {
			continue
		}
		od, ok := srv.openDocs[b.uri]
		if !ok || !od.opened {
			continue
		}
		srvCopy := srv
		sess := srv.session
		includeText := srv.caps.SyncSaveIncludeText
		sendSave := srv.caps.SyncSave
		go func() {
			_ = m.syncOpenDocLocked(srvCopy, sess, od, snap)
			if sendSave {
				srvCopy.syncMu.Lock()
				var savedText *string
				if includeText {
					text := snap.String()
					savedText = &text
				}
				_ = sess.SaveDocument(od.uri, savedText)
				srvCopy.syncMu.Unlock()
			}
			if srvCopy.caps.DiagnosticPull && a != nil {
				m.post(func() {
					m.pullDiagnosticsForBinding(a, srvCopy, b)
				})
			}
		}()
	}
}

func (m *lspManager) scheduleIdleIfEmpty(srv *lspManagedServer) {
	if len(srv.openDocs) > 0 || len(srv.companionHolders) > 0 || srv.state != lspStateReady {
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
			if cur != srv || cur.wake != wake || len(cur.openDocs) > 0 || len(cur.companionHolders) > 0 {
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

// applyDiagnosticsToViews merges diagnostics from all active servers for uri
// (primary + auxiliary linters such as oxlint/ruff) and updates every open
// editor view of that file without overwriting one server with another.
func (m *lspManager) applyDiagnosticsToViews(a *app, uri string) {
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
		var merged []editor.Diagnostic
		for _, srv := range m.servers {
			for diagURI, diags := range srv.diagnostics {
				if len(diags) == 0 {
					continue
				}
				diagPath, ok := lsp.URIPath(diagURI)
				if !ok || !pathutil.Same(diagPath, path) {
					continue
				}
				merged = append(merged, lspDiagnostics(buf, diags, srv.caps.PositionEncoding)...)
			}
		}
		applyEditorDiagnostics(d, merged)
	}
}

func applyEditorDiagnostics(d *document, diags []editor.Diagnostic) {
	if d == nil || d.edit == nil || d.edit.Buffer == nil {
		return
	}
	d.edit.SetDiagnostics(d.edit.Buffer.Version(), diags)
}

// tryFallbackAfterFailure marks a failed auto-selected server binary and
// re-probes its bound documents so another installed candidate for the same
// language (e.g. pyright after basedpyright, or vtsls/TS7 after ts-ls) can
// take over automatically without looping.
func (m *lspManager) tryFallbackAfterFailure(a *app, srv *lspManagedServer) {
	if a == nil || srv == nil || srv.spec == nil || !srv.spec.autoSelected {
		return
	}
	progKey := pathutil.Spelling(srv.spec.command[0])
	if m.failedPrograms[progKey] {
		return
	}
	m.failedPrograms[progKey] = true

	var affected []*lspModelBinding
	for _, b := range m.models {
		if b.server == srv {
			affected = append(affected, b)
		}
	}
	if len(affected) == 0 {
		return
	}
	// Check whether any bound language has an alternative built-in server.
	hasAlt := false
	for _, b := range affected {
		if len(builtinAutoServersForLanguage(b.langID)) > 1 || isTypeScriptLanguageID(b.langID) {
			hasAlt = true
			break
		}
	}
	if !hasAlt {
		return
	}
	m.appendLog(srv, "probing fallback language server candidate")
	for _, b := range affected {
		b.server = nil
		m.probeBinding(a, b)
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
		delete(m.failedPrograms, pathutil.Spelling(b.server.spec.command[0]))
		m.restartServer(a, b.server)
		return
	}
	if b.pendingSpec != nil {
		delete(m.failedPrograms, pathutil.Spelling(b.pendingSpec.command[0]))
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
	reattachCompanions := make([]*lspModelBinding, 0)
	for _, b := range m.models {
		if b.server == srv {
			b.server = nil
			if b.companionServer != nil {
				delete(b.companionServer.companionHolders, b)
				m.scheduleIdleIfEmpty(b.companionServer)
				b.companionServer = nil
			}
			affected = append(affected, b)
		} else if idx := slices.Index(b.auxServers, srv); idx >= 0 {
			b.auxServers = slices.Delete(b.auxServers, idx, idx+1)
			affected = append(affected, b)
		} else if b.companionServer == srv {
			delete(srv.companionHolders, b)
			b.companionServer = nil
			reattachCompanions = append(reattachCompanions, b)
		}
	}
	hadDiags := len(srv.diagnostics) > 0
	m.stopServerAsync(srv)
	delete(m.servers, key)
	if a != nil {
		for _, b := range affected {
			for d := range a.tabs.views {
				if d.textModel == b.model && d.edit != nil {
					applyEditorDiagnostics(d, nil)
				}
			}
			m.probeBinding(a, b)
		}
		if len(reattachCompanions) > 0 {
			for _, b := range reattachCompanions {
				m.attachCompanionToBinding(a, b, srv.spec)
			}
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
	st.unsupportedReason = b.unsupportedReason
	st.needsApproval = b.needsApproval
	st.projectDisabled = b.projectDisabled
	st.pendingSpec = b.pendingSpec
	st.install = b.install
	st.auxServers = slices.Clone(b.auxServers)
	if b.server != nil {
		st.server = b.server
		st.name = b.server.spec.name
		st.state = b.server.state
		st.errText = b.server.errText
	} else if len(b.auxServers) > 0 {
		st.server = b.auxServers[0]
		st.name = b.auxServers[0].spec.name
		st.state = b.auxServers[0].state
		st.errText = b.auxServers[0].errText
		st.auxServers = slices.Clone(b.auxServers[1:])
	} else if b.pendingSpec != nil {
		st.name = b.pendingSpec.name
	} else if b.install != nil {
		st.name = b.install.serverName
	}
	return st
}

type lspReadyTarget struct {
	binding *lspModelBinding
	server  *lspManagedServer
	openDoc *lspOpenDoc
}

// readyServersFor returns all ready language servers (primary first, then
// auxiliary servers such as oxlint/ruff) that have d open.
func (m *lspManager) readyServersFor(d *document) []lspReadyTarget {
	if d == nil || d.textModel == nil {
		return nil
	}
	b, ok := m.models[d.textModel]
	if !ok {
		return nil
	}
	var out []lspReadyTarget
	for _, srv := range b.allServers() {
		if srv == nil || srv.state != lspStateReady || srv.session == nil {
			continue
		}
		od := srv.openDocs[b.uri]
		if od == nil || !od.opened {
			continue
		}
		out = append(out, lspReadyTarget{binding: b, server: srv, openDoc: od})
	}
	return out
}

// readyServerWithCap returns the highest-priority ready server (primary first,
// then auxiliary) matching pred.
func (m *lspManager) readyServerWithCap(d *document, pred func(lsp.ServerCapabilities) bool) (*lspModelBinding, *lspManagedServer, *lspOpenDoc) {
	for _, t := range m.readyServersFor(d) {
		if pred(t.server.caps) {
			return t.binding, t.server, t.openDoc
		}
	}
	return nil, nil, nil
}

func (m *lspManager) readyBinding(d *document) (*lspModelBinding, *lspManagedServer, *lspOpenDoc) {
	targets := m.readyServersFor(d)
	if len(targets) == 0 {
		return nil, nil, nil
	}
	return targets[0].binding, targets[0].server, targets[0].openDoc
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
