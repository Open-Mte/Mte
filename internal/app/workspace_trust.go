package app

import (
	"path/filepath"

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
	store    settings.Store
	policy   settings.WorkspaceTrustPolicy
	pending  chan struct{}
	revision *ui.Signal[int]
	dialog   *ui.Signal[*workspaceTrustDialogRequest]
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

func (a *app) trustWorkspace(root string) {
	if a == nil {
		return
	}
	if root == "" {
		root = a.root.Peek()
	}
	if root == "" {
		return
	}
	if a.trust.trust(root) && a.manager != nil {
		a.manager.syncWorkspaceTrust(a, a.trust.policy)
	}
	if a.lsp != nil {
		a.lsp.onWorkspaceTrustChanged(a)
	}
}

func (a *app) untrustWorkspace(root string) {
	if a == nil {
		return
	}
	if root == "" {
		root = a.root.Peek()
	}
	if root == "" {
		return
	}
	if a.trust.untrust(root) && a.manager != nil {
		a.manager.syncWorkspaceTrust(a, a.trust.policy)
	}
	if a.lsp != nil {
		a.lsp.onWorkspaceTrustChanged(a)
	}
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
			OnClick(func() { a.promptWorkspaceTrust("") }).
			Children(func() {
				icon(lockIcon, 13).Style(s.TextColor(func() s.Color { return a.theme.sig.Get().amber }))
				ui.Text(loc.WorkspaceTrustRestricted()).Style(s.NoWrap(true), s.TextColor(func() s.Color { return a.theme.sig.Get().amber }))
			})
	})
}
