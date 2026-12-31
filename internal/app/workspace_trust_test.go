package app

import (
	"math"
	"os"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"mte/internal/loc"
	"mte/internal/settings"
)

func TestWorkspaceTrustTabShowsAllAndCRUD(t *testing.T) {
	parentDir := t.TempDir()
	workspaceDir := filepath.Join(parentDir, "project")
	if err := os.MkdirAll(workspaceDir, 0o755); err != nil {
		t.Fatal(err)
	}
	otherDir := t.TempDir()
	pickedDir := t.TempDir()
	editedDir := t.TempDir()
	replacedDir := t.TempDir()

	store := settings.Store{Dir: t.TempDir()}
	if err := store.SaveWorkspaceTrust(settings.WorkspaceTrustPolicy{
		Trusted: []string{parentDir, otherDir},
	}); err != nil {
		t.Fatal(err)
	}

	a, tt, c := preferenceApp(t, workspaceDir, store)
	tt.Resize(1280, 900)

	// Open via Manage menu -> opens as an editor tab.
	click(t, tt, loc.Manage())
	until(t, tt, func() bool { return tt.HasExactText(loc.WorkspaceTrustManage()) })
	click(t, tt, loc.WorkspaceTrustManage())

	until(t, tt, func() bool {
		return a.current() != nil && a.current().workspaceTrust &&
			tt.HasExactText(loc.WorkspaceTrustHeaderTrusted()) &&
			tt.HasExactText(parentDir) &&
			tt.HasExactText(otherDir)
	})
	if !tt.HasExactText(loc.WorkspaceTrustInheritedHint()) {
		t.Fatalf("expected inherited hint for parent match, UI: %q", tt.Texts())
	}

	// Verify table header/row alignment and full-width row actions on the right.
	hostHdr, okH := tt.Find(loc.WorkspaceTrustColHost())
	pathHdr, okP := tt.Find(loc.WorkspaceTrustColPath())
	rowPath, okRP := tt.Find(parentDir)
	rowDel, okDel := tt.AccessByRole(ui.RoleButton, loc.WorkspaceTrustDeleteAction()+": "+parentDir)
	if !okH || !okP || !okRP || !okDel {
		t.Fatalf("missing expected table elements for alignment check: host=%v path=%v rowPath=%v del=%v", okH, okP, okRP, okDel)
	}
	if math.Abs(float64(pathHdr.X-rowPath.X)) > 1.5 {
		t.Fatalf("path column header X (%.1f) not aligned with row path X (%.1f)", pathHdr.X, rowPath.X)
	}
	if rowDel.Bounds.X <= hostHdr.X+400 {
		t.Fatalf("expected row delete action aligned on the right edge, got X=%.1f (host X=%.1f)", rowDel.Bounds.X, hostHdr.X)
	}

	// Opening again reuses the existing tab without duplicating it.
	c.Post(a.openWorkspaceTrust)
	tt.Frame()
	if got := len(a.tabs.Peek()); got != 1 {
		t.Fatalf("expected single Workspace Trust tab, got %d", got)
	}

	// 1. Add via folder picker ("Add Folder").
	a.trust.chooseFolder = func(_ *mygo.Window, _, _ string, done func(string)) {
		done(pickedDir)
	}
	click(t, tt, loc.WorkspaceTrustAddFolder())
	until(t, tt, func() bool { return tt.HasExactText(pickedDir) })
	a.trust.wait()

	// Duplicate folder picker selection shows warning toast and does not duplicate.
	click(t, tt, loc.WorkspaceTrustAddFolder())
	until(t, tt, func() bool { return tt.HasExactText(loc.WorkspaceTrustErrorDuplicatePath()) })
	click(t, tt, loc.Close())
	tt.Frame()
	if got := len(a.trust.policySnapshot().Trusted); got != 3 {
		t.Fatalf("expected 3 trusted entries after duplicate add, got %d", got)
	}

	// 2. Inline edit keeps row actions unchanged, validates on Enter, and auto-saves on blur.
	click(t, tt, loc.WorkspaceTrustEditAction()+": "+otherDir)
	until(t, tt, func() bool {
		_, ok := tt.Find(loc.WorkspaceTrustPathInputLabel())
		return ok
	})
	// Row action buttons stay in place (no Save/Cancel buttons replacing them).
	if _, ok := tt.AccessByRole(ui.RoleButton, loc.WorkspaceTrustDeleteAction()+": "+otherDir); !ok {
		t.Fatalf("expected row delete button to remain in place during inline edit")
	}
	tt.Type("relative/bad/path")
	tt.Key(0, ui.KeyEnter)
	until(t, tt, func() bool { return tt.HasExactText(loc.WorkspaceTrustErrorInvalidPath()) })

	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type(editedDir)
	// Losing focus automatically validates and saves the edited path.
	click(t, tt, loc.WorkspaceTrustHeaderTrusted())
	until(t, tt, func() bool { return tt.HasExactText(editedDir) && !tt.HasExactText(otherDir) })
	a.trust.wait()

	// Blurring with an invalid path shows error toast and keeps the existing entry intact.
	click(t, tt, loc.WorkspaceTrustEditAction()+": "+editedDir)
	until(t, tt, func() bool {
		_, ok := tt.Find(loc.WorkspaceTrustPathInputLabel())
		return ok
	})
	tt.Type("not/abs/on/blur")
	click(t, tt, loc.WorkspaceTrustHeaderTrusted())
	until(t, tt, func() bool { return tt.HasExactText(loc.WorkspaceTrustErrorInvalidPath()) && tt.HasExactText(editedDir) })
	click(t, tt, loc.Close())
	tt.Frame()

	// 3. Replace via folder picker action on a row.
	a.trust.chooseFolder = func(_ *mygo.Window, _, _ string, done func(string)) {
		done(replacedDir)
	}
	click(t, tt, loc.WorkspaceTrustBrowseAction()+": "+pickedDir)
	until(t, tt, func() bool { return tt.HasExactText(replacedDir) && !tt.HasExactText(pickedDir) })
	a.trust.wait()

	// 4. Delete an entry from the list.
	click(t, tt, loc.WorkspaceTrustDeleteAction()+": "+editedDir)
	until(t, tt, func() bool { return !tt.HasExactText(editedDir) })
	a.trust.wait()

	// Verify persisted policy matches final list.
	loaded, err := store.LoadWorkspaceTrust()
	if err != nil {
		t.Fatal(err)
	}
	if len(loaded.Trusted) != 2 || !loaded.IsTrusted(parentDir) || !loaded.IsTrusted(replacedDir) || loaded.IsTrusted(otherDir) || loaded.IsTrusted(editedDir) {
		t.Fatalf("unexpected persisted policy after CRUD: %+v", loaded)
	}
}

func TestWorkspaceTrustTabWithoutOpenFolder(t *testing.T) {
	savedDir := t.TempDir()
	store := settings.Store{Dir: t.TempDir()}
	if err := store.SaveWorkspaceTrust(settings.WorkspaceTrustPolicy{
		Trusted: []string{savedDir},
	}); err != nil {
		t.Fatal(err)
	}

	a, tt, _ := preferenceApp(t, "", store)
	tt.Resize(1100, 760)

	// Manage menu still offers Workspace Trust even when no folder is open.
	click(t, tt, loc.Manage())
	until(t, tt, func() bool { return tt.HasExactText(loc.WorkspaceTrustManage()) })
	click(t, tt, loc.WorkspaceTrustManage())

	until(t, tt, func() bool {
		return a.current() != nil && a.current().workspaceTrust &&
			tt.HasExactText(loc.WorkspaceTrustHeaderNoFolder()) &&
			tt.HasExactText(savedDir)
	})

	click(t, tt, loc.WorkspaceTrustDeleteAction()+": "+savedDir)
	until(t, tt, func() bool { return !tt.HasExactText(savedDir) && tt.HasExactText(loc.WorkspaceTrustEmpty()) })
	a.trust.wait()

	loaded, err := store.LoadWorkspaceTrust()
	if err != nil {
		t.Fatal(err)
	}
	if len(loaded.Trusted) != 0 {
		t.Fatalf("expected empty trusted list after deletion, got %+v", loaded.Trusted)
	}
}

func TestWorkspaceTrustTabStatusToggleAndRestrictionOverride(t *testing.T) {
	parentDir := t.TempDir()
	workspaceDir := filepath.Join(parentDir, "nested")
	if err := os.MkdirAll(workspaceDir, 0o755); err != nil {
		t.Fatal(err)
	}

	store := settings.Store{Dir: t.TempDir()}
	a, tt, _ := preferenceApp(t, workspaceDir, store)
	tt.Resize(1200, 960)

	// Clicking Restricted Mode in the status bar opens the Workspace Trust tab.
	until(t, tt, func() bool { return tt.HasExactText(loc.WorkspaceTrustRestricted()) })
	click(t, tt, loc.WorkspaceTrustRestricted())
	until(t, tt, func() bool {
		return a.current() != nil && a.current().workspaceTrust &&
			tt.HasExactText(loc.WorkspaceTrustHeaderRestricted()) &&
			tt.HasExactText(loc.WorkspaceTrustButtonTrust())
	})

	// Clicking Trust trusts the active folder immediately.
	click(t, tt, loc.WorkspaceTrustButtonTrust())
	until(t, tt, func() bool {
		return a.isWorkspaceTrusted(workspaceDir) &&
			tt.HasExactText(loc.WorkspaceTrustHeaderTrusted()) &&
			tt.HasExactText(loc.WorkspaceTrustButtonDontTrust())
	})

	// Add parentDir and revoke trust on workspaceDir -> creates an explicit restriction entry.
	if _, err := a.addTrustedFolder(parentDir); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	click(t, tt, loc.WorkspaceTrustButtonDontTrust())
	until(t, tt, func() bool {
		return !a.isWorkspaceTrusted(workspaceDir) &&
			tt.HasExactText(loc.WorkspaceTrustRestrictedSectionTitle()) &&
			tt.HasExactText(loc.WorkspaceTrustRestrictedByHint())
	})

	// Removing the explicit restriction restores inherited trust from parentDir.
	click(t, tt, loc.WorkspaceTrustRemoveRestriction()+": "+workspaceDir)
	until(t, tt, func() bool {
		return a.isWorkspaceTrusted(workspaceDir) &&
			tt.HasExactText(loc.WorkspaceTrustHeaderTrusted()) &&
			!tt.HasExactText(loc.WorkspaceTrustRestrictedSectionTitle())
	})
}
