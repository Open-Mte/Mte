package app

import (
	"os"
	"path/filepath"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"mte/internal/loc"
	"mte/internal/settings"
)

type workspaceTrustDialogRequest struct {
	root   string
	revoke bool
}

type workspaceTrustManager struct {
	store        settings.Store
	policy       settings.WorkspaceTrustPolicy
	pending      chan struct{}
	revision     *ui.Signal[int]
	dialog       *ui.Signal[*workspaceTrustDialogRequest]
	chooseFolder func(parent *mygo.Window, title, defaultPath string, done func(string))
}

func newWorkspaceTrustManager(store settings.Store) *workspaceTrustManager {
	policy, _ := store.LoadWorkspaceTrust()
	return &workspaceTrustManager{
		store:    store,
		policy:   policy,
		revision: ui.NewSignal(0),
		dialog:   ui.NewSignal[*workspaceTrustDialogRequest](nil),
	}
}

func (m *workspaceTrustManager) bump() {
	if m == nil || m.revision == nil {
		return
	}
	m.revision.Update(func(n int) int { return n + 1 })
}

func (m *workspaceTrustManager) policySnapshot() settings.WorkspaceTrustPolicy {
	if m == nil {
		return settings.WorkspaceTrustPolicy{}
	}
	return m.policy.Clone()
}

func (m *workspaceTrustManager) match(root string) settings.WorkspaceTrustMatch {
	if m == nil || root == "" {
		return settings.WorkspaceTrustMatch{}
	}
	return m.policy.Match(root)
}

func (m *workspaceTrustManager) isTrusted(root string) bool {
	if m == nil || root == "" {
		return false
	}
	return m.policy.IsTrusted(root)
}

func (m *workspaceTrustManager) trust(root string) bool {
	if m == nil || root == "" {
		return false
	}
	if !m.policy.Trust(root) {
		return false
	}
	m.saveAsync()
	m.bump()
	return true
}

func (m *workspaceTrustManager) untrust(root string) bool {
	if m == nil || root == "" {
		return false
	}
	if !m.policy.Untrust(root) {
		return false
	}
	m.saveAsync()
	m.bump()
	return true
}

func (m *workspaceTrustManager) addTrusted(root string) (string, error) {
	if m == nil {
		return "", settings.ErrInvalidTrustPath
	}
	clean, err := m.policy.AddTrusted(root)
	if err != nil {
		return clean, err
	}
	m.saveAsync()
	m.bump()
	return clean, nil
}

func (m *workspaceTrustManager) updateTrusted(oldRoot, newRoot string) (string, bool, error) {
	if m == nil {
		return "", false, settings.ErrInvalidTrustPath
	}
	clean, changed, err := m.policy.UpdateTrusted(oldRoot, newRoot)
	if err != nil || !changed {
		return clean, changed, err
	}
	m.saveAsync()
	m.bump()
	return clean, true, nil
}

func (m *workspaceTrustManager) removeTrusted(root string) bool {
	if m == nil || root == "" {
		return false
	}
	if !m.policy.RemoveTrusted(root) {
		return false
	}
	m.saveAsync()
	m.bump()
	return true
}

func (m *workspaceTrustManager) removeUntrusted(root string) bool {
	if m == nil || root == "" {
		return false
	}
	if !m.policy.RemoveUntrusted(root) {
		return false
	}
	m.saveAsync()
	m.bump()
	return true
}

func (m *workspaceTrustManager) saveAsync() {
	if m == nil || m.store.Dir == "" {
		return
	}
	snapshot := m.policy.Clone()
	prev := m.pending
	done := make(chan struct{})
	m.pending = done
	store := m.store
	go func() {
		if prev != nil {
			<-prev
		}
		_ = store.SaveWorkspaceTrust(snapshot)
		close(done)
	}()
}

func (m *workspaceTrustManager) wait() {
	if m == nil || m.pending == nil {
		return
	}
	<-m.pending
	m.pending = nil
}

func (a *app) workspaceTrustEnabled() bool {
	if a == nil || a.prefs == nil {
		return true
	}
	return a.prefs.value(workspaceTrustEnabled, userScope) != "false"
}

func (a *app) workspaceTrustEnabledReactive() bool {
	if a == nil || a.prefs == nil {
		return true
	}
	return a.prefs.get(workspaceTrustEnabled, userScope) != "false"
}

func (a *app) isWorkspaceTrusted(root string) bool {
	if !a.workspaceTrustEnabled() {
		return true
	}
	if root == "" && a != nil {
		root = a.root.Peek()
	}
	if root == "" || a == nil || a.trust == nil {
		return false
	}
	return a.trust.isTrusted(root)
}

func (a *app) isWorkspaceTrustedReactive(root string) bool {
	if a == nil || a.trust == nil {
		return false
	}
	a.trust.revision.Get()
	enabled := a.workspaceTrustEnabledReactive()
	if root == "" {
		root = a.root.Get()
	}
	if !enabled {
		return true
	}
	if root == "" {
		return false
	}
	return a.trust.isTrusted(root)
}

func (a *app) notifyWorkspaceTrustChanged() {
	if a == nil || a.trust == nil {
		return
	}
	if a.manager != nil {
		a.manager.syncWorkspaceTrust(a, a.trust.policy)
	}
	if a.lsp != nil {
		a.lsp.onWorkspaceTrustChanged(a)
	}
}

func (a *app) trustWorkspace(root string) {
	if a == nil || a.trust == nil {
		return
	}
	if root == "" {
		root = a.root.Peek()
	}
	if root == "" {
		return
	}
	if a.trust.trust(root) {
		a.notifyWorkspaceTrustChanged()
	}
}

func (a *app) untrustWorkspace(root string) {
	if a == nil || a.trust == nil {
		return
	}
	if root == "" {
		root = a.root.Peek()
	}
	if root == "" {
		return
	}
	if a.trust.untrust(root) {
		a.notifyWorkspaceTrustChanged()
	}
}

func (a *app) addTrustedFolder(root string) (string, error) {
	if a == nil || a.trust == nil {
		return "", settings.ErrInvalidTrustPath
	}
	clean, err := a.trust.addTrusted(root)
	if err != nil {
		return clean, err
	}
	a.notifyWorkspaceTrustChanged()
	return clean, nil
}

func (a *app) updateTrustedFolder(oldRoot, newRoot string) (string, bool, error) {
	if a == nil || a.trust == nil {
		return "", false, settings.ErrInvalidTrustPath
	}
	clean, changed, err := a.trust.updateTrusted(oldRoot, newRoot)
	if err != nil || !changed {
		return clean, changed, err
	}
	a.notifyWorkspaceTrustChanged()
	return clean, true, nil
}

func (a *app) removeTrustedFolder(root string) bool {
	if a == nil || a.trust == nil {
		return false
	}
	if !a.trust.removeTrusted(root) {
		return false
	}
	a.notifyWorkspaceTrustChanged()
	return true
}

func (a *app) removeUntrustedFolder(root string) bool {
	if a == nil || a.trust == nil {
		return false
	}
	if !a.trust.removeUntrusted(root) {
		return false
	}
	a.notifyWorkspaceTrustChanged()
	return true
}

func (a *app) applyRemoteWorkspaceTrust(policy settings.WorkspaceTrustPolicy) {
	if a == nil || a.trust == nil {
		return
	}
	a.trust.policy = policy.Clone()
	a.trust.bump()
	if a.lsp != nil {
		a.lsp.onWorkspaceTrustChanged(a)
	}
}

func (a *app) openWorkspaceTrust() {
	if a == nil || a.trust == nil {
		return
	}
	a.dismissComparison()
	// Reuse an already-open Workspace Trust management tab in any editor group.
	for d := range a.tabs.views {
		if !d.workspaceTrust {
			continue
		}
		if g, i := a.tabs.locate(d); g != nil {
			if w := a.tabs.windowOf(g); w != nil && w.win != nil && !w.win.IsDestroyed() {
				w.win.Focus()
			} else if a.focusedAux != nil {
				a.focusMainWindow()
			}
			a.activate(g, i, 0, 0)
			return
		}
	}
	if a.focusedAux != nil {
		a.focusMainWindow()
	}
	doc := &document{
		workspaceTrust: true,
		editorKind:     ui.NewSignal(editorWorkspaceTrust),
	}
	a.addTab(doc, 0, 0, false, nil)
}

func (a *app) pickTrustFolder(c *ui.Context, d *document, title, defaultPath string, done func(string)) {
	if a == nil || a.trust == nil || done == nil {
		return
	}
	if defaultPath == "" {
		defaultPath = a.root.Peek()
	}
	if defaultPath == "" {
		defaultPath, _ = os.UserHomeDir()
	}
	parent := a.dialogParentFor(d)
	if a.trust.chooseFolder != nil {
		a.trust.chooseFolder(parent, title, defaultPath, func(path string) {
			if path == "" {
				return
			}
			if c != nil {
				c.Post(func() { done(path) })
			} else {
				done(path)
			}
		})
		return
	}
	go func() {
		paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
			Parent:      parent,
			Title:       title,
			ButtonLabel: loc.Open(),
			Directory:   true,
			DefaultPath: defaultPath,
		})
		if err != nil || len(paths) == 0 || paths[0] == "" {
			return
		}
		picked := paths[0]
		if c != nil {
			c.Post(func() { done(picked) })
		}
	}()
}

func (a *app) promptWorkspaceTrust(root string) {
	if a == nil || a.trust == nil {
		return
	}
	if root == "" {
		root = a.root.Peek()
	}
	if root == "" {
		return
	}
	a.trust.dialog.Set(&workspaceTrustDialogRequest{
		root:   root,
		revoke: a.trust.isTrusted(root),
	})
}

func (a *app) workspaceTrustDialog() {
	if a.trust == nil {
		return
	}
	confirmDialog(a.trust.dialog, func(req *workspaceTrustDialogRequest) confirmation {
		folder := filepath.Base(req.root)
		if folder == "" || folder == "." {
			folder = req.root
		}
		displayPath := shortenHomePath(req.root)
		if req.revoke {
			return confirmation{
				body: func() confirmBody {
					return confirmBody{
						message: loc.WorkspaceTrustRevokeTitle(folder),
						detail:  loc.WorkspaceTrustRevokeDetail(displayPath),
						warning: true,
					}
				},
				action: loc.WorkspaceTrustRevoke(),
				accept: func() { a.untrustWorkspace(req.root) },
			}
		}
		return confirmation{
			body: func() confirmBody {
				return confirmBody{
					message: loc.WorkspaceTrustTitle(folder),
					detail:  loc.WorkspaceTrustDetail(displayPath),
					warning: true,
				}
			},
			action: loc.WorkspaceTrustAllow(),
			accept: func() { a.trustWorkspace(req.root) },
		}
	})
}

// statusWorkspaceTrust shows a Restricted Mode indicator in the status bar
// whenever Workspace Trust is enabled and the active folder is not yet trusted.
func (a *app) statusWorkspaceTrust() {
	ui.Show(func() bool {
		if a.root.Get() == "" {
			return false
		}
		return !a.isWorkspaceTrustedReactive("")
	}, func() {
		ui.ButtonBase().Style(a.themeStyle(tpStatusAction), s.Gap(4)).
			Label(loc.WorkspaceTrustRestricted()).
			Tooltip(loc.WorkspaceTrustRestrictedTooltip()).
			KeepFocus().
			OnClick(a.openWorkspaceTrust).
			Children(func() {
				icon(lockIcon, 13).Style(s.TextColor(func() s.Color { return a.theme.sig.Get().amber }))
				ui.Text(loc.WorkspaceTrustRestricted()).Style(s.NoWrap(true), s.TextColor(func() s.Color { return a.theme.sig.Get().amber }))
			})
	})
}
