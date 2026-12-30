package app

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os/exec"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"

	"mte/internal/loc"
	"mte/internal/lsp"
	"mte/internal/osutil"
	"mte/internal/settings"
)

const formatterExecTimeout = 10 * time.Second

type formatApprovalRequest struct {
	plan   formatPlan
	accept func()
	reject func()
}

type formatterManager struct {
	store    settings.Store
	policy   settings.FormatPolicy
	uiCtx    *ui.Context
	envFunc  func() []string
	approval *ui.Signal[*formatApprovalRequest]
	revision *ui.Signal[int]

	epoch         uint64
	gen           uint64
	cancel        context.CancelFunc
	policyPending chan struct{}
}

func newFormatterManager(store settings.Store) *formatterManager {
	policy, _ := store.LoadFormatPolicy()
	return &formatterManager{
		store:    store,
		policy:   policy,
		approval: ui.NewSignal[*formatApprovalRequest](nil),
		revision: ui.NewSignal(0),
	}
}

func (m *formatterManager) bind(c *ui.Context) {
	if m == nil {
		return
	}
	m.uiCtx = c
}

func (m *formatterManager) post(fn func()) {
	if m != nil && m.uiCtx != nil {
		m.uiCtx.Post(fn)
		return
	}
	fn()
}

func (m *formatterManager) bump() {
	if m == nil || m.revision == nil {
		return
	}
	m.revision.Set(m.revision.Peek() + 1)
}

func (m *formatterManager) reset() {
	if m == nil {
		return
	}
	m.epoch++
	if m.cancel != nil {
		m.cancel()
		m.cancel = nil
	}
	if req := m.approval.Peek(); req != nil {
		m.approval.Set(nil)
		if req.reject != nil {
			req.reject()
		}
	}
	m.bump()
}

func (m *formatterManager) startRun(timeout time.Duration) (context.Context, context.CancelFunc, uint64, uint64) {
	if m.cancel != nil {
		m.cancel()
	}
	m.gen++
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	m.cancel = cancel
	return ctx, cancel, m.epoch, m.gen
}

func (m *formatterManager) active(epoch, gen uint64) bool {
	return m != nil && m.epoch == epoch && m.gen == gen
}

func (m *formatterManager) env(a *app) []string {
	if m != nil && m.envFunc != nil {
		return m.envFunc()
	}
	if a != nil && a.lsp != nil {
		return a.lsp.env()
	}
	return loginShellEnv()
}

func (m *formatterManager) approve(plan formatPlan) {
	if m == nil {
		return
	}
	rec := plan.approvalRecord()
	if m.policy.Approve(rec) {
		snapshot := m.policy.Clone()
		store := m.store
		if store.Dir != "" {
			prev := m.policyPending
			done := make(chan struct{})
			m.policyPending = done
			go func() {
				if prev != nil {
					<-prev
				}
				_ = store.SaveFormatPolicy(snapshot)
				close(done)
			}()
		}
		m.bump()
	}
}

func (m *formatterManager) wait() {
	if m == nil || m.policyPending == nil {
		return
	}
	<-m.policyPending
	m.policyPending = nil
}

func (m *formatterManager) isApproved(plan formatPlan) bool {
	if m == nil {
		return false
	}
	return m.policy.IsApproved(plan.approvalRecord())
}

func (a *app) effectiveFormatConfig() settings.FormatConfig {
	return settings.MergeFormatConfigs(
		a.prefs.formatLayer(userScope),
		a.prefs.formatLayer(workspaceScope),
	)
}

func (a *app) isFormatOnSaveEnabled() bool {
	return a.pref(formatPrefOnSave) == "true"
}

func (a *app) isFixOnSaveEnabled() bool {
	return a.pref(formatPrefFixOnSave) == "true"
}

func (a *app) documentFormatLangID(d *document) string {
	if d == nil || d.edit == nil {
		return ""
	}
	lang := d.language.Peek()
	if lang == nil {
		lang = d.edit.Buffer.Language()
	}
	return lspLanguageID(lang, d.path)
}

// formatDocument executes the unified formatting flow for the whole document.
// When done is non-nil (e.g., save pipeline), done is always invoked once
// formatting completes, fails, is rejected, or is skipped.
func (a *app) formatDocument(d *document, done func()) {
	a.formatDocumentRange(d, -1, -1, done)
}

// formatSelection formats only the currently selected line range of d, using
// the same priority order as formatDocument (explicit/project tool -> LSP
// rangeFormatting or filtered formatting -> auto-detected external tool).
func (a *app) formatSelection(d *document) {
	if d == nil || d.edit == nil || d.edit.ReadOnly || d.saving.Peek() {
		return
	}
	sel := d.edit.Selection()
	if sel.Start() == sel.End() {
		a.formatDocument(d, nil)
		return
	}
	text := d.edit.Buffer.Snapshot().String()
	rangeStart, rangeEnd := selectionLineByteRange(text, sel.Start(), sel.End())
	if rangeStart >= rangeEnd {
		return
	}
	a.formatDocumentRange(d, rangeStart, rangeEnd, nil)
}

func (a *app) formatDocumentRange(d *document, rangeStart, rangeEnd int, done func()) {
	fromSave := done != nil
	isSelection := rangeStart >= 0 && rangeEnd > rangeStart
	finish := func() {
		if done != nil {
			done()
		}
	}
	if d == nil || d.edit == nil || d.edit.ReadOnly || d.saving.Peek() {
		finish()
		return
	}
	langID := a.documentFormatLangID(d)
	if langID == "" {
		if !fromSave {
			a.notifyInfo("", loc.LspFormatterUnavailable())
		}
		finish()
		return
	}

	snap := d.edit.Buffer.Snapshot()
	ver := snap.Version()
	ind := d.indent.Peek()
	tabSize := ind.Width
	if tabSize <= 0 {
		tabSize = 4
	}
	ending := append([]byte(nil), d.ending.Peek()...)
	wsRoot := a.root.Peek()
	filePath := d.path
	userCfg := a.prefs.formatLayer(userScope)
	wsCfg := a.prefs.formatLayer(workspaceScope)

	_, lspSrv, _ := a.lsp.readyServerWithCap(d, func(c lsp.ServerCapabilities) bool {
		if isSelection {
			return c.RangeFormatting || c.Formatting
		}
		return c.Formatting
	})
	lspReady := lspSrv != nil
	lspName := ""
	if lspSrv != nil && lspSrv.spec != nil {
		lspName = lspSrv.spec.name
	}

	_, cancel, epoch, gen := a.formatter.startRun(formatterExecTimeout)

	go func() {
		env := a.formatter.env(a)
		plan := resolveFormatPlan(formatResolveInput{
			workspaceRoot: wsRoot,
			filePath:      filePath,
			langID:        langID,
			tabSize:       tabSize,
			userCfg:       userCfg,
			wsCfg:         wsCfg,
			lspReady:      lspReady,
			lspServerName: lspName,
			env:           env,
		})

		a.formatter.post(func() {
			if !a.formatter.active(epoch, gen) || a.currentViewOf(d) == nil || d.saving.Peek() || d.edit.Buffer.Version() != ver {
				cancel()
				finish()
				return
			}

			switch plan.kind {
			case formatPlanDisabled:
				cancel()
				if !fromSave {
					a.notifyInfo("", loc.FormatDisabledForLanguage(langID))
				}
				finish()
				return

			case formatPlanNone:
				cancel()
				if !fromSave {
					a.notifyInfo("", loc.LspFormatterUnavailable())
				}
				finish()
				return

			case formatPlanError:
				cancel()
				if !fromSave {
					a.notifyError("", loc.LspFormatFailed(plan.errText), "")
				}
				finish()
				return

			case formatPlanLSP:
				cancel()
				a.formatRangeWithLSP(d, rangeStart, rangeEnd, done)
				return

			case formatPlanExternal:
				trusted := a.isWorkspaceTrusted(plan.root)
				if plan.requiresApprovalFor(trusted) && !a.formatter.isApproved(plan) {
					cancel()
					a.formatter.approval.Set(&formatApprovalRequest{
						plan: plan,
						accept: func() {
							a.formatter.approve(plan)
							if a.currentViewOf(d) == nil || d.saving.Peek() || d.edit.Buffer.Version() != ver {
								finish()
								return
							}
							_, _, nextEpoch, nextGen := a.formatter.startRun(formatterExecTimeout)
							a.executeExternalFormatPlan(d, plan, snap.String(), ver, ending, rangeStart, rangeEnd, env, nextEpoch, nextGen, fromSave, finish)
						},
						reject: func() {
							finish()
						},
					})
					return
				}
				cancel()
				_, _, nextEpoch, nextGen := a.formatter.startRun(formatterExecTimeout)
				a.executeExternalFormatPlan(d, plan, snap.String(), ver, ending, rangeStart, rangeEnd, env, nextEpoch, nextGen, fromSave, finish)
			}
		})
	}()
}

func (a *app) executeExternalFormatPlan(
	d *document,
	plan formatPlan,
	inputText string,
	ver uint64,
	ending []byte,
	rangeStart, rangeEnd int,
	env []string,
	epoch, gen uint64,
	fromSave bool,
	finish func(),
) {
	isSelection := rangeStart >= 0 && rangeEnd > rangeStart
	ctx, cancel := context.WithTimeout(context.Background(), formatterExecTimeout)
	a.formatter.cancel = cancel

	go func() {
		defer cancel()
		outText, err := runExternalFormatter(ctx, plan, inputText, env)
		var edits []editor.Edit
		if err == nil {
			normalized := normalizeFormatterLineEndings(outText, ending)
			if isSelection {
				edits = computeFormatSelectionEdits(inputText, normalized, rangeStart, rangeEnd)
			} else {
				edits = computeFormatEdits(inputText, normalized)
			}
		}

		a.formatter.post(func() {
			if !a.formatter.active(epoch, gen) {
				finish()
				return
			}
			if err != nil {
				if !fromSave && !errors.Is(err, context.Canceled) {
					a.notifyError("", loc.LspFormatFailed(err.Error()), "")
				}
				finish()
				return
			}
			if a.currentViewOf(d) == nil || d.saving.Peek() || d.edit.Buffer.Version() != ver {
				finish()
				return
			}
			if len(edits) > 0 {
				d.edit.Buffer.Edit(edits...)
				stepName := loc.LspFormatDocument()
				if isSelection {
					stepName = loc.FormatSelection()
				}
				d.edit.Buffer.NameStep(stepName)
				for _, v := range a.tabs.viewsOf(d) {
					v.refreshBuffer()
				}
				a.lsp.notifyBufferChanged(a, d)
			}
			finish()
		})
	}()
}

func runExternalFormatter(ctx context.Context, plan formatPlan, input string, env []string) (string, error) {
	cmd := exec.CommandContext(ctx, plan.program, plan.args...)
	if plan.workDir != "" {
		cmd.Dir = plan.workDir
	}
	if len(env) > 0 {
		cmd.Env = env
	}
	osutil.HideWindow(cmd)
	cmd.Stdin = strings.NewReader(input)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	err := cmd.Run()
	if err != nil {
		if ctx.Err() == context.DeadlineExceeded {
			return "", fmt.Errorf("%s timed out", plan.toolName)
		}
		if ctx.Err() == context.Canceled {
			return "", context.Canceled
		}
		msg := firstNonEmptyLine(stderr.String())
		if msg == "" {
			msg = err.Error()
		}
		return "", fmt.Errorf("%s: %s", plan.toolName, msg)
	}
	return stdout.String(), nil
}

func firstNonEmptyLine(s string) string {
	for line := range strings.SplitSeq(s, "\n") {
		line = strings.TrimSpace(line)
		if line != "" {
			if len(line) > 160 {
				return line[:160] + "…"
			}
			return line
		}
	}
	return ""
}

// runSavePipeline executes the save workflow in deterministic order:
// Fix (optional LSP code actions) -> Format (optional, respecting onSaveExclude) -> Save.
func (a *app) runSavePipeline(d *document, save func()) {
	if d == nil || d.edit == nil || d.isUntitled() || d.edit.ReadOnly {
		save()
		return
	}
	cfg := a.effectiveFormatConfig()
	langID := a.documentFormatLangID(d)
	if isLanguageExcludedFromFormatOnSave(cfg.OnSaveExclude, langID) {
		save()
		return
	}
	doFormat := func() {
		if a.currentViewOf(d) == nil || !d.canSave() {
			return
		}
		if a.isFormatOnSaveEnabled() {
			a.formatDocument(d, save)
			return
		}
		save()
	}
	if a.isFixOnSaveEnabled() {
		a.fixDocumentOnSaveWithLSP(d, doFormat)
		return
	}
	doFormat()
}

// fixDocumentOnSaveWithLSP requests source.fixAll / source.organizeImports
// code actions from ready LSP servers and applies any returned edits before
// formatting and saving. Always invokes done.
func (a *app) fixDocumentOnSaveWithLSP(d *document, done func()) {
	finish := func() {
		if done != nil {
			done()
		}
	}
	if d == nil || d.edit == nil || d.edit.ReadOnly || d.saving.Peek() {
		finish()
		return
	}
	targets := a.lsp.readyServersFor(d)
	var active []lspReadyTarget
	for _, t := range targets {
		if t.server.caps.CodeAction {
			active = append(active, t)
		}
	}
	if len(active) == 0 {
		finish()
		return
	}

	snap := d.edit.Buffer.Snapshot()
	ver := snap.Version()
	endPos, err := lsp.OffsetToPosition(snap.String(), snap.Len(), lsp.PositionEncodingUTF16)
	if err != nil {
		finish()
		return
	}
	fullRange := lsp.Range{Start: lsp.Position{Line: 0, Character: 0}, End: endPos}

	ctx, cancel, gen := a.lsp.startLane(lspLaneCodeAction, lspFormatTimeout)
	epoch := a.lsp.epoch

	type query struct {
		target lspReadyTarget
		params lsp.CodeActionParams
		wake   uint64
	}
	queries := make([]query, 0, len(active))
	for _, t := range active {
		queries = append(queries, query{
			target: t,
			wake:   t.server.wake,
			params: lsp.CodeActionParams{
				TextDocument: lsp.TextDocumentIdentifier{URI: t.binding.uri},
				Range:        fullRange,
				Context: lsp.CodeActionContext{
					Only: []string{"source.fixAll", "source.organizeImports"},
				},
			},
		})
	}

	go func() {
		defer cancel()
		var collected []lspCodeActionCandidate
		for _, q := range queries {
			if err := a.lsp.syncOpenDocLocked(q.target.server, q.target.server.session, q.target.openDoc, snap); err != nil {
				continue
			}
			var raw json.RawMessage
			if err := q.target.server.session.Request(ctx, "textDocument/codeAction", q.params, &raw); err != nil {
				continue
			}
			actions, err := lsp.DecodeCodeActions(raw)
			if err != nil {
				continue
			}
			for _, act := range actions {
				if act.Disabled != nil {
					continue
				}
				if !strings.HasPrefix(act.Kind, "source.fixAll") && !strings.HasPrefix(act.Kind, "source.organizeImports") {
					continue
				}
				// Resolve lazily if the server omits Edit until codeAction/resolve.
				if act.Edit == nil && act.Command == nil && q.target.server.caps.CodeActionResolve && len(act.Raw) > 0 {
					var resolved lsp.CodeAction
					if err := q.target.server.session.Request(ctx, "codeAction/resolve", act.Raw, &resolved); err == nil {
						act = resolved
					}
				}
				if act.Edit != nil {
					collected = append(collected, lspCodeActionCandidate{
						server: q.target.server,
						action: act,
					})
				}
			}
		}

		a.lsp.post(func() {
			if !a.lsp.laneActive(lspLaneCodeAction, gen) || a.lsp.epoch != epoch {
				finish()
				return
			}
			if a.currentViewOf(d) == nil || d.saving.Peek() || d.edit.Buffer.Version() != ver {
				finish()
				return
			}
			for _, cand := range collected {
				if cand.action.Edit == nil || cand.server == nil {
					continue
				}
				if _, err := a.applyLSPWorkspaceEdit(*cand.action.Edit, cand.server.caps.PositionEncoding, cand.server.spec.root); err == nil {
					d.edit.Buffer.NameStep(loc.LspCodeActions())
				}
			}
			finish()
		})
	}()
}

// formatApprovalDialog renders the project formatter tool authorization modal.
func (a *app) formatApprovalDialog() {
	confirmDialog(a.formatter.approval, func(req *formatApprovalRequest) confirmation {
		return confirmation{
			body: func() confirmBody {
				detail := loc.FormatApproveDetail(req.plan.displayCommand(), shortenHomePath(req.plan.root))
				if !req.plan.fromProject && !req.plan.fromWorkspaceConfig && req.plan.configFile != "" {
					detail = loc.FormatApproveConfigDetail(req.plan.displayCommand(), shortenHomePath(req.plan.configFile), shortenHomePath(req.plan.root))
				}
				return confirmBody{
					message: loc.FormatApproveTitle(req.plan.toolName),
					detail:  detail,
					warning: true,
				}
			},
			action: loc.FormatApproveAllow(),
			accept: func() {
				if req.accept != nil {
					req.accept()
				}
			},
			cancel: func() {
				if req.reject != nil {
					req.reject()
				}
			},
		}
	})
}
