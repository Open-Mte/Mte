package app

import (
	"io"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"unicode"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"mte/internal/loc"
	"mte/internal/settings"
)

type profilePromptKind int

const (
	profilePromptCreate profilePromptKind = iota
	profilePromptRename
	profilePromptImportAsNew
)

type profileNameDialog struct {
	kind        profilePromptKind
	initial     string
	copyCurrent bool
	importData  []byte
}

type profileDeleteDialog struct {
	id   string
	name string
}

type profileState struct {
	store      settings.Store
	config     *ui.Signal[settings.ProfilesConfig]
	activeID   *ui.Signal[string]
	nameDialog *ui.Signal[*profileNameDialog]
	delDialog  *ui.Signal[*profileDeleteDialog]
}

func profilesConfigEqual(a, b settings.ProfilesConfig) bool {
	return a.Version == b.Version &&
		a.Active == b.Active &&
		slices.Equal(a.Profiles, b.Profiles) &&
		maps.Equal(a.Workspaces, b.Workspaces)
}

func newProfileState(store settings.Store, cfg settings.ProfilesConfig, activeID string) *profileState {
	if !cfg.Has(activeID) {
		activeID = settings.DefaultProfileID
	}
	return &profileState{
		store:      store.Base(),
		config:     ui.NewSignalFunc(cfg, profilesConfigEqual),
		activeID:   ui.NewSignal(activeID),
		nameDialog: ui.NewSignal[*profileNameDialog](nil),
		delDialog:  ui.NewSignal[*profileDeleteDialog](nil),
	}
}

func (a *app) baseStore() settings.Store {
	if a != nil && a.profiles != nil {
		return a.profiles.store
	}
	if a != nil && a.history != nil {
		return a.history.store.Base()
	}
	return settings.Store{}
}

func (a *app) peekActiveProfileID() string {
	if a == nil || a.profiles == nil {
		return settings.DefaultProfileID
	}
	return a.profiles.activeID.Peek()
}

func (a *app) activeProfileID() string {
	if a == nil || a.profiles == nil {
		return settings.DefaultProfileID
	}
	return a.profiles.activeID.Get()
}

func (a *app) profileStore() settings.Store {
	return a.baseStore().ForProfile(a.peekActiveProfileID())
}

func (a *app) activeProfileName() string {
	if a == nil || a.profiles == nil {
		return loc.ProfileDefault()
	}
	return a.profiles.config.Get().DisplayName(a.profiles.activeID.Get())
}

func (a *app) peekActiveProfileName() string {
	if a == nil || a.profiles == nil {
		return loc.ProfileDefault()
	}
	return a.profiles.config.Peek().DisplayName(a.profiles.activeID.Peek())
}

func (a *app) profileBadgeText() string {
	if a == nil || a.profiles == nil {
		return ""
	}
	id := a.profiles.activeID.Get()
	if id == settings.DefaultProfileID {
		return ""
	}
	name := strings.TrimSpace(a.profiles.config.Get().DisplayName(id))
	if name == "" {
		return ""
	}
	var runes []rune
	for _, r := range name {
		if unicode.IsSpace(r) {
			continue
		}
		runes = append(runes, unicode.ToUpper(r))
		if len(runes) == 2 {
			break
		}
	}
	return string(runes)
}

func (a *app) profileDialogOpen() bool {
	return a != nil && a.profiles != nil && (a.profiles.nameDialog.Peek() != nil || a.profiles.delDialog.Peek() != nil)
}

func (a *app) flushProfilePersistence() {
	if a.prefs != nil {
		a.prefs.wait()
	}
	if a.dock != nil {
		a.dock.waitSave()
	}
	if a.manager != nil {
		a.manager.waitConfig()
	}
}

func (a *app) applyProfileRuntime(id string) {
	if a.profiles == nil {
		return
	}
	a.flushProfilePersistence()
	a.profiles.activeID.Set(id)
	store := a.baseStore().ForProfile(id)
	a.prefs.store = store
	a.reloadSettingsScopeLocal(userScope, "", false)
	a.reloadKeybindings(store)
	a.reloadWorkbenchLayout(store)
	if a.manager != nil {
		a.manager.syncTheme(a)
		a.manager.syncMenuFor(a)
	}
}

func (a *app) reloadActiveProfile() {
	if a.profiles == nil {
		return
	}
	a.applyProfileRuntime(a.profiles.activeID.Peek())
}

func (a *app) syncWorkspaceProfile(root string) {
	if a.profiles == nil || a.profiles.store.Dir == "" {
		return
	}
	nextID, cfg, err := a.profiles.store.ResolveProfile(root)
	if err != nil {
		return
	}
	a.profiles.config.Set(cfg)
	if nextID != a.profiles.activeID.Peek() {
		a.applyProfileRuntime(nextID)
	}
}

func (a *app) switchProfile(id string) {
	if a.profiles == nil || a.profiles.store.Dir == "" {
		a.notifyInfo("", loc.SessionOnly())
		return
	}
	a.flushProfilePersistence()
	cfg, err := a.profiles.store.SetActiveProfile(id, a.root.Peek())
	if err != nil {
		a.notifyError("", err.Error(), "")
		return
	}
	a.profiles.config.Set(cfg)
	if id != a.profiles.activeID.Peek() {
		a.applyProfileRuntime(id)
	}
	if a.manager != nil {
		a.manager.syncProfiles(a, cfg, "", "")
	}
	a.notifySuccess("", loc.ProfileSwitched(cfg.DisplayName(id)))
}

func (a *app) createProfile(name string, copyCurrent bool) error {
	if a.profiles == nil || a.profiles.store.Dir == "" {
		a.notifyInfo("", loc.SessionOnly())
		return os.ErrInvalid
	}
	a.flushProfilePersistence()
	meta, cfg, err := a.profiles.store.CreateProfile(name, copyCurrent, a.peekActiveProfileID())
	if err != nil {
		return err
	}
	cfg, err = a.profiles.store.SetActiveProfile(meta.ID, a.root.Peek())
	if err != nil {
		return err
	}
	a.profiles.config.Set(cfg)
	a.applyProfileRuntime(meta.ID)
	if a.manager != nil {
		a.manager.syncProfiles(a, cfg, "", "")
	}
	a.notifySuccess("", loc.ProfileCreated(meta.Name))
	return nil
}

func (a *app) renameActiveProfile(newName string) error {
	if a.profiles == nil || a.profiles.store.Dir == "" {
		a.notifyInfo("", loc.SessionOnly())
		return os.ErrInvalid
	}
	id := a.peekActiveProfileID()
	meta, cfg, err := a.profiles.store.RenameProfile(id, newName)
	if err != nil {
		return err
	}
	a.profiles.config.Set(cfg)
	if a.manager != nil {
		a.manager.syncProfiles(a, cfg, "", "")
	}
	a.notifySuccess("", loc.ProfileRenamed(meta.Name))
	return nil
}

func (a *app) deleteProfile(id string) {
	if a.profiles == nil || a.profiles.store.Dir == "" {
		a.notifyInfo("", loc.SessionOnly())
		return
	}
	name := a.profiles.config.Peek().DisplayName(id)
	a.flushProfilePersistence()
	cfg, err := a.profiles.store.DeleteProfile(id)
	if err != nil {
		a.notifyError("", err.Error(), "")
		return
	}
	a.profiles.config.Set(cfg)
	if a.peekActiveProfileID() == id {
		a.applyProfileRuntime(settings.DefaultProfileID)
	}
	if a.manager != nil {
		a.manager.syncProfiles(a, cfg, "", id)
	}
	a.notifySuccess("", loc.ProfileDeleted(name))
}

func (a *app) openProfilePicker() {
	if a.profiles == nil || a.profiles.store.Dir == "" {
		a.notifyInfo("", loc.SessionOnly())
		return
	}
	if cfg, err := a.profiles.store.LoadProfiles(); err == nil {
		a.profiles.config.Set(cfg)
	}
	cfg := a.profiles.config.Peek()
	activeID := a.peekActiveProfileID()

	const (
		actionCreate = "__action:create__"
		actionExport = "__action:export__"
		actionImport = "__action:import__"
	)
	items := make([]pickItem, 0, len(cfg.Profiles)+4)
	defaultHint := ""
	if activeID == settings.DefaultProfileID {
		defaultHint = loc.ProfileActiveHint()
	}
	items = append(items, pickItem{
		ID:       "profile:" + settings.DefaultProfileID,
		Title:    loc.ProfileDefault(),
		Keywords: "default 默认 profile",
		Hint:     defaultHint,
		Group:    loc.Profiles(),
	})
	for _, p := range cfg.Profiles {
		hint := ""
		if p.ID == activeID {
			hint = loc.ProfileActiveHint()
		}
		items = append(items, pickItem{
			ID:       "profile:" + p.ID,
			Title:    p.Name,
			Keywords: p.ID + " profile",
			Hint:     hint,
			Group:    loc.Profiles(),
		})
	}
	items = append(items,
		pickItem{ID: actionCreate, Title: loc.ProfileCreate(), Keywords: "create new 新建 配置文件", Group: loc.Manage()},
		pickItem{ID: actionExport, Title: loc.ProfileExport(), Keywords: "export 导出 配置文件", Group: loc.Manage()},
		pickItem{ID: actionImport, Title: loc.ProfileImport(), Keywords: "import 导入 配置文件", Group: loc.Manage()},
	)
	a.pick(loc.ProfileSwitch(), items, func(choice string) {
		switch choice {
		case actionCreate:
			a.openCreateProfileDialog()
		case actionExport:
			a.exportProfileUI()
		case actionImport:
			a.importProfileUI()
		default:
			if id, ok := strings.CutPrefix(choice, "profile:"); ok {
				a.switchProfile(id)
			}
		}
	})
}

func (a *app) openCreateProfileDialog() {
	if a.profiles == nil || a.profiles.store.Dir == "" {
		a.notifyInfo("", loc.SessionOnly())
		return
	}
	a.profiles.nameDialog.Set(&profileNameDialog{
		kind:        profilePromptCreate,
		copyCurrent: true,
	})
}

func (a *app) openRenameProfileDialog() {
	if a.profiles == nil || a.profiles.store.Dir == "" {
		a.notifyInfo("", loc.SessionOnly())
		return
	}
	if a.peekActiveProfileID() == settings.DefaultProfileID {
		a.notifyWarn("", loc.ProfileCannotModifyDefault())
		return
	}
	a.profiles.nameDialog.Set(&profileNameDialog{
		kind:    profilePromptRename,
		initial: a.peekActiveProfileName(),
	})
}

func (a *app) openDeleteProfileDialog() {
	if a.profiles == nil || a.profiles.store.Dir == "" {
		a.notifyInfo("", loc.SessionOnly())
		return
	}
	id := a.peekActiveProfileID()
	if id == settings.DefaultProfileID {
		a.notifyWarn("", loc.ProfileCannotModifyDefault())
		return
	}
	a.profiles.delDialog.Set(&profileDeleteDialog{
		id:   id,
		name: a.peekActiveProfileName(),
	})
}

func defaultProfileExportFilename(name string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(strings.TrimSpace(name)) {
		switch {
		case (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '-' || r == '_':
			b.WriteRune(r)
		case unicode.IsSpace(r):
			b.WriteByte('-')
		case r > 127 && !unicode.IsPunct(r) && !unicode.IsSymbol(r):
			b.WriteRune(r)
		}
	}
	stem := strings.Trim(b.String(), "-")
	if stem == "" {
		stem = "mte-profile"
	}
	return stem + settings.ProfileFileExtension
}

func defaultProfileExportPath(name string) string {
	filename := defaultProfileExportFilename(name)
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return filename
	}
	desktop := filepath.Join(home, "Desktop")
	if info, err := os.Stat(desktop); err == nil && info.IsDir() {
		return filepath.Join(desktop, filename)
	}
	return filepath.Join(home, filename)
}

func (a *app) exportProfileUI() {
	if a.profiles == nil || a.profiles.store.Dir == "" {
		a.notifyInfo("", loc.SessionOnly())
		return
	}
	a.flushProfilePersistence()
	activeID := a.peekActiveProfileID()
	activeName := a.peekActiveProfileName()
	data, err := a.profiles.store.ExportProfile(activeID, activeName)
	if err != nil {
		a.notifyError("", loc.ProfileExportFailed(err.Error()), "")
		return
	}
	defaultPath := defaultProfileExportPath(activeName)
	c := ui.Current()
	choose := a.pickProfileExportPath
	parent := a.dialogParentFor(nil)
	exportTitle := loc.ProfileExportTitle()
	var exportFilters []mygo.FileFilter
	if a.platform() != "darwin" {
		exportFilters = []mygo.FileFilter{
			{Name: "MTE Profile / JSON (*.json)", Extensions: []string{"json"}},
			{Name: formatSaveFilterName(loc.AllFiles(), []string{"*"}), Extensions: []string{"*"}},
		}
	}
	go func() {
		var path string
		var dlgErr error
		if choose != nil {
			path, dlgErr = choose(defaultPath)
		} else {
			path, dlgErr = mygo.Dialog.Save(mygo.SaveDialogOptions{
				Parent:            parent,
				Title:             exportTitle,
				DefaultPath:       defaultPath,
				Filters:           exportFilters,
				CreateDirectories: true,
			})
		}
		if dlgErr != nil {
			c.Post(func() { a.notifyError("", loc.ProfileExportFailed(dlgErr.Error()), "") })
			return
		}
		if strings.TrimSpace(path) == "" {
			return
		}
		if err := os.WriteFile(path, data, 0o644); err != nil {
			c.Post(func() { a.notifyError("", loc.ProfileExportFailed(err.Error()), "") })
			return
		}
		c.Post(func() { a.notifySuccess("", loc.ProfileExported(activeName)) })
	}()
}

func (a *app) importProfileUI() {
	if a.profiles == nil || a.profiles.store.Dir == "" {
		a.notifyInfo("", loc.SessionOnly())
		return
	}
	c := ui.Current()
	choose := a.pickProfileImportPath
	parent := a.win
	go func() {
		var path string
		var dlgErr error
		if choose != nil {
			path, dlgErr = choose()
		} else {
			paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
				Parent:      parent,
				Title:       loc.ProfileImportTitle(),
				ButtonLabel: loc.Open(),
				Filters: []mygo.FileFilter{
					{Name: "MTE Profile / JSON", Extensions: []string{"json"}},
				},
			})
			dlgErr = err
			if len(paths) > 0 {
				path = paths[0]
			}
		}
		if dlgErr != nil {
			c.Post(func() { a.notifyError("", loc.ProfileImportFailed(dlgErr.Error()), "") })
			return
		}
		if strings.TrimSpace(path) == "" {
			return
		}
		data, err := readLimitedProfileFile(path)
		if err != nil {
			c.Post(func() { a.notifyError("", loc.ProfileImportFailed(err.Error()), "") })
			return
		}
		bundle, _, err := settings.ParseProfileBundle(data)
		if err != nil {
			c.Post(func() { a.notifyError("", loc.ProfileImportFailed(err.Error()), "") })
			return
		}
		label := bundle.Name
		if label == "" {
			label = strings.TrimSuffix(filepath.Base(path), settings.ProfileFileExtension)
			label = strings.TrimSuffix(label, filepath.Ext(label))
		}
		c.Post(func() {
			a.promptProfileImportMode(label, data)
		})
	}()
}

func readLimitedProfileFile(path string) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	const maxRead = 256 << 10
	data, err := io.ReadAll(io.LimitReader(f, maxRead+1))
	if err != nil {
		return nil, err
	}
	if len(data) > maxRead {
		return nil, loc.Error(loc.ProfileTooLarge)
	}
	return data, nil
}

func (a *app) promptProfileImportMode(sourceLabel string, data []byte) {
	activeName := a.peekActiveProfileName()
	items := []pickItem{
		{
			ID:       "merge",
			Title:    loc.ProfileImportMerge(activeName),
			Subtitle: loc.ProfileImportMergeDetail(),
			Keywords: "merge 合并",
		},
		{
			ID:       "overwrite",
			Title:    loc.ProfileImportOverwrite(activeName),
			Subtitle: loc.ProfileImportOverwriteDetail(),
			Keywords: "overwrite replace 覆盖 替换",
		},
		{
			ID:       "new",
			Title:    loc.ProfileImportAsNew(),
			Subtitle: loc.ProfileImportAsNewDetail(),
			Keywords: "new create 新建 配置文件",
		},
	}
	a.pick(loc.ProfileImportChooseMode(sourceLabel), items, func(choice string) {
		switch choice {
		case "merge":
			a.importProfileIntoActive(data, settings.ProfileImportMerge)
		case "overwrite":
			a.importProfileIntoActive(data, settings.ProfileImportOverwrite)
		case "new":
			a.profiles.nameDialog.Set(&profileNameDialog{
				kind:       profilePromptImportAsNew,
				initial:    sourceLabel,
				importData: data,
			})
		}
	})
}

func (a *app) importProfileIntoActive(data []byte, mode settings.ProfileImportMode) {
	if a.profiles == nil || a.profiles.store.Dir == "" {
		a.notifyInfo("", loc.SessionOnly())
		return
	}
	a.flushProfilePersistence()
	id := a.peekActiveProfileID()
	if _, err := a.profiles.store.ImportProfile(id, data, mode); err != nil {
		a.notifyError("", loc.ProfileImportFailed(err.Error()), "")
		return
	}
	a.applyProfileRuntime(id)
	if a.manager != nil {
		a.manager.syncProfiles(a, a.profiles.config.Peek(), id, "")
	}
	a.notifySuccess("", loc.ProfileImported(a.peekActiveProfileName()))
}

func (a *app) importProfileAsNew(name string, data []byte) error {
	if a.profiles == nil || a.profiles.store.Dir == "" {
		a.notifyInfo("", loc.SessionOnly())
		return os.ErrInvalid
	}
	a.flushProfilePersistence()
	meta, _, _, err := a.profiles.store.ImportProfileAsNew(name, data)
	if err != nil {
		return err
	}
	cfg, err := a.profiles.store.SetActiveProfile(meta.ID, a.root.Peek())
	if err != nil {
		return err
	}
	a.profiles.config.Set(cfg)
	a.applyProfileRuntime(meta.ID)
	if a.manager != nil {
		a.manager.syncProfiles(a, cfg, "", "")
	}
	a.notifySuccess("", loc.ProfileCreated(meta.Name))
	return nil
}

func (a *app) buildProfilesMenu(m *ui.Menu) {
	if a.profiles == nil || a.profiles.store.Dir == "" {
		m.Item(loc.SessionOnly()).Disabled(true)
		return
	}
	cfg := a.profiles.config.Peek()
	activeID := a.peekActiveProfileID()

	m.Item(loc.ProfileDefault()).Checked(activeID == settings.DefaultProfileID).OnClick(func() {
		a.switchProfile(settings.DefaultProfileID)
	})
	for _, p := range cfg.Profiles {
		id := p.ID
		m.Item(p.Name).Checked(activeID == id).OnClick(func() {
			a.switchProfile(id)
		})
	}
	m.Separator()
	m.Item(loc.ProfileCreate()).OnClick(a.openCreateProfileDialog)
	renameItem := m.Item(loc.ProfileRename()).OnClick(a.openRenameProfileDialog)
	deleteItem := m.Item(loc.ProfileDelete()).OnClick(a.openDeleteProfileDialog)
	if activeID == settings.DefaultProfileID {
		renameItem.Disabled(true)
		deleteItem.Disabled(true)
	}
	m.Separator()
	m.Item(loc.ProfileExport()).OnClick(a.exportProfileUI)
	m.Item(loc.ProfileImport()).OnClick(a.importProfileUI)
}

func (a *app) profileDialogs() {
	if a.profiles == nil {
		return
	}
	ui.DynamicOn(a.profiles.nameDialog.Get, func(dlg *profileNameDialog) {
		if dlg == nil {
			return
		}
		open := ui.NewSignal(true)
		draft := ui.NewSignal(dlg.initial)
		copyCurrent := ui.NewSignal(dlg.copyCurrent)
		errMsg := ui.NewSignal("")

		title := loc.ProfileCreateTitle()
		prompt := loc.ProfileCreatePrompt()
		confirmLabel := loc.ProfileCreateButton()
		if dlg.kind == profilePromptRename {
			title = loc.ProfileRenameTitle()
			prompt = loc.ProfileRenamePrompt()
			confirmLabel = loc.ProfileRenameButton()
		}

		submit := func() {
			name := strings.TrimSpace(draft.Peek())
			var err error
			switch dlg.kind {
			case profilePromptCreate:
				err = a.createProfile(name, copyCurrent.Peek())
			case profilePromptRename:
				err = a.renameActiveProfile(name)
			case profilePromptImportAsNew:
				err = a.importProfileAsNew(name, dlg.importData)
			}
			if err != nil {
				errMsg.Set(err.Error())
				return
			}
			open.Set(false)
		}

		quickPickPanel(open, title, func() {
			ui.Column().Style(s.Width(s.Fill), s.Padding(10), s.Gap(8)).
				OnShortcut(0, ui.KeyEscape, func() { open.Set(false) }).Children(func() {
				ui.Text(prompt).Style(s.FontSize(12), s.TextColor(pickMuted))
				in := ui.TextInputBase(draft).Placeholder(loc.ProfileNamePlaceholder()).OnSubmit(submit)
				in.Label(title).FocusRing(false).Style(a.themeStyle(tpPickInput))
				in.Focus()
				ui.Show(func() bool { return errMsg.Get() != "" }, func() {
					ui.Text(errMsg.Get).Style(s.FontSize(12), s.TextColor(red))
				})
				ui.Row().Style(fixedRow, s.Width(s.Fill), s.Gap(8)).Children(func() {
					if dlg.kind == profilePromptCreate {
						copyLabel := loc.ProfileCreateCopy(a.peekActiveProfileName())
						ui.Row().Style(flex, s.MinWidth(0), s.Align(s.Center), s.Overflow(s.Clip)).Children(func() {
							confirmFooterCheckbox(copyCurrent, copyLabel).KeepFocus()
						})
					} else {
						ui.Box().Style(flex)
					}
					ui.PrimaryButton(confirmLabel).Style(s.Height(26), s.PaddingX(12), s.Radius(3)).OnClick(submit)
					ui.Button(loc.Cancel()).Style(s.Height(26), s.PaddingX(10), s.Radius(3)).OnClick(func() { open.Set(false) })
				})
			})
		})
		ui.Watch(open.Get, func(shown, _ bool) {
			if !shown && a.profiles.nameDialog.Peek() == dlg {
				a.profiles.nameDialog.Set(nil)
				if !a.confirm.Peek() && !a.scm.dialogOpen() {
					a.activeEditor().Focus()
				}
			}
		})
	})

	confirmDialog(a.profiles.delDialog, func(req *profileDeleteDialog) confirmation {
		return confirmation{
			body: func() confirmBody {
				return confirmBody{
					message: loc.ProfileDeleteTitle(req.name),
					detail:  loc.ProfileDeleteDetail(),
					warning: true,
				}
			},
			action: loc.ProfileDeleteAction(),
			accept: func() { a.deleteProfile(req.id) },
		}
	})
}

func (a *app) applyRemoteProfiles(cfg settings.ProfilesConfig, modifiedProfileID, deletedProfileID string) {
	if a.profiles == nil {
		return
	}
	a.profiles.config.Set(cfg)
	activeID := a.profiles.activeID.Peek()
	if deletedProfileID != "" && activeID == deletedProfileID {
		a.applyProfileRuntime(settings.DefaultProfileID)
		return
	}
	if modifiedProfileID != "" && activeID == modifiedProfileID {
		a.reloadActiveProfile()
	}
}
