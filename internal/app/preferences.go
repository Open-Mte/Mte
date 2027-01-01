package app

import (
	"errors"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strconv"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"

	"mte/internal/icontheme"
	"mte/internal/languages"
	"mte/internal/loc"
	"mte/internal/pathutil"
	"mte/internal/settings"
	"mte/internal/textfile"
	"mte/internal/theme"
	"mte/internal/workspace"
)

const (
	userScope = iota
	workspaceScope
)

const (
	indentMode                  = "editor.insertSpaces"
	tabSize                     = "editor.tabSize"
	fontSize                    = "editor.fontSize"
	wordWrap                    = "editor.wordWrap"
	wordSuggestions             = "editor.wordBasedSuggestions"
	keywordSuggestions          = "editor.suggest.showKeywords"
	snippetSuggestions          = "editor.suggest.showSnippets"
	snippetTemplates            = settings.Snippets
	lspEnabled                  = "lsp.enabled"
	lspAutoStart                = "lsp.autoStart"
	lspServers                  = settings.LSPServers
	formatPrefOnSave            = settings.FormatOnSave
	formatPrefFixOnSave         = settings.FormatFixOnSave
	formatPrefOnSaveExclude     = settings.FormatOnSaveExclude
	formatPrefCommands          = settings.FormatCommands
	lspHoverEnabled             = "editor.hover.enabled"
	lspInlayHintsEnabled        = "editor.inlayHints.enabled"
	gotoMultipleDefinitions     = "editor.gotoLocation.multipleDefinitions"
	gotoMultipleTypeDefinitions = "editor.gotoLocation.multipleTypeDefinitions"
	gotoMultipleReferences      = "editor.gotoLocation.multipleReferences"
	breadcrumbsEnabled          = "breadcrumbs.enabled"
	outlineEnabled              = "outline.enabled"
	outlineFollowCursor         = "outline.followCursor"
	outlineFilterOnType         = "outline.filterOnType"
	outlineSortOrder            = "outline.sortOrder"
	sameNameEnabled             = "editor.findSameName"
	terminalLinksEnabled        = "terminal.integrated.enableFileLinks"
	terminalDefaultProfile      = "terminal.integrated.defaultProfile"
	minimapEnabled              = "editor.minimap.enabled"
	minimapSide                 = "editor.minimap.side"
	lineNumbers                 = "editor.lineNumbers"
	diffHideUnchanged           = "diffEditor.hideUnchangedRegions.enabled"
	gitLineMarkers              = "scm.diffDecorations"
	scmDefaultViewMode          = "scm.defaultViewMode"
	scmDefaultViewSortKey       = "scm.defaultViewSortKey"
	gitBlameEnabled             = "git.blame.enabled"
	mergeActions                = "merge-conflict.codeLens.enabled"
	mergeByDefault              = "git.mergeEditor"
	gitIntegratedAskPass        = "git.useIntegratedAskPass"
	gitAutofetch                = "git.autofetch"
	gitAutofetchPeriod          = "git.autofetchPeriod"
	gitAutofetchPrompt          = "git.autofetchPrompt"
	gitAutorefresh              = "git.autorefresh"
	gitConfirmSync              = "git.confirmSync"
	localHistorySize            = "workbench.localHistory.maxFileSize"
	localHistoryCount           = "workbench.localHistory.maxFileEntries"
	localHistoryWindow          = "workbench.localHistory.mergeWindow"
	localHistoryExclude         = settings.HistoryExclude
	localHistoryEnabled         = "workbench.localHistory.enabled"
	searchExclude               = settings.SearchExclude
	searchUseIgnoreFiles        = settings.SearchUseIgnoreFiles
	searchUseGlobalIgnoreFiles  = settings.SearchUseGlobalIgnoreFiles
	searchSmartCase             = settings.SearchSmartCase
	searchCollapseResults       = settings.SearchCollapseResults
	searchMaxResults            = settings.SearchMaxResults
	searchHistoryEnabled        = "search.history.enabled"
	autoSave                    = "files.autoSave"
	autoSaveDelay               = "files.autoSaveDelay"
	fileEncoding                = "files.encoding"
	fileEOL                     = "files.eol"
	filesExclude                = settings.FilesExclude
	confirmDelete               = "explorer.confirmDelete"
	explorerAutoReveal          = "explorer.autoReveal"
	defaultLanguage             = "files.defaultLanguage"
	displayLanguage             = "workbench.displayLanguage"
	colorTheme                  = "workbench.colorTheme"
	iconTheme                   = "workbench.iconTheme"
	updateAutoCheck             = "update.automaticChecks"
	updateAutoDownload          = "update.automaticDownloads"
	workspaceTrustEnabled       = "security.workspace.trust.enabled"
	previewMode                 = "workbench.editor.enablePreview"
	editorAssociations          = settings.EditorAssociations
	sidebarVisible              = "window.showSidebar"
	restoreWindows              = "window.restoreWindows"
)

const (
	searchCollapseAuto   = "auto"
	searchCollapseExpand = "alwaysExpand"
	searchCollapseAlways = "alwaysCollapse"
)

func isUserOnlyPreference(key string) bool {
	return key == displayLanguage || key == updateAutoCheck || key == updateAutoDownload || key == lspAutoStart || key == workspaceTrustEnabled || key == restoreWindows
}

const (
	sectionCommon = "common"

	sectionEditor           = "editor"
	sectionEditorDisplay    = "editor.display"
	sectionEditorFormatting = "editor.formatting"
	sectionEditorMinimap    = "editor.minimap"
	sectionEditorSuggest    = "editor.suggest"

	sectionWorkbench           = "workbench"
	sectionWorkbenchAppearance = "workbench.appearance"
	sectionWorkbenchEditor     = "workbench.editor"
	sectionWorkbenchOutline    = "workbench.outline"

	sectionFiles             = "files"
	sectionFilesSaving       = "files.saving"
	sectionFilesExplorer     = "files.explorer"
	sectionFilesLocalHistory = "files.localHistory"

	sectionFeatures           = "features"
	sectionFeaturesSearch     = "features.search"
	sectionFeaturesTerminal   = "features.terminal"
	sectionFeaturesGit        = "features.git"
	sectionFeaturesMerge      = "features.merge"
	sectionFeaturesLSP        = "features.lsp"
	sectionFeaturesFormatting = "features.formatting"

	sectionApplication         = "application"
	sectionApplicationSecurity = "application.security"
	sectionApplicationUpdate   = "application.update"
)

type settingSection struct {
	id       string
	name     func(loc.Messages) string
	children []settingSection
}

var settingSections = []settingSection{
	{id: sectionCommon, name: loc.Messages.CommonSettings},
	{
		id: sectionEditor, name: loc.Messages.TextEditor,
		children: []settingSection{
			{id: sectionEditorDisplay, name: loc.Messages.SettingsEditorDisplay},
			{id: sectionEditorFormatting, name: loc.Messages.SettingsEditorFormatting},
			{id: sectionEditorMinimap, name: loc.Messages.SettingsEditorMinimap},
			{id: sectionEditorSuggest, name: loc.Messages.SettingsEditorSuggest},
		},
	},
	{
		id: sectionWorkbench, name: loc.Messages.Workbench,
		children: []settingSection{
			{id: sectionWorkbenchAppearance, name: loc.Messages.SettingsWorkbenchAppearance},
			{id: sectionWorkbenchEditor, name: loc.Messages.SettingsWorkbenchEditor},
			{id: sectionWorkbenchOutline, name: loc.Messages.SettingsWorkbenchOutline},
		},
	},
	{
		id: sectionFiles, name: loc.Messages.Files,
		children: []settingSection{
			{id: sectionFilesSaving, name: loc.Messages.SettingsFilesSaving},
			{id: sectionFilesExplorer, name: loc.Messages.Explorer},
			{id: sectionFilesLocalHistory, name: loc.Messages.SettingsFilesLocalHistory},
		},
	},
	{
		id: sectionFeatures, name: loc.Messages.SettingsFeatures,
		children: []settingSection{
			{id: sectionFeaturesSearch, name: loc.Messages.Search},
			{id: sectionFeaturesTerminal, name: loc.Messages.Terminal},
			{id: sectionFeaturesGit, name: loc.Messages.SettingsFeaturesGit},
			{id: sectionFeaturesMerge, name: loc.Messages.SettingsFeaturesMerge},
			{id: sectionFeaturesLSP, name: loc.Messages.SettingsEditorLsp},
			{id: sectionFeaturesFormatting, name: loc.Messages.SettingsFeaturesFormatting},
		},
	},
	{
		id: sectionApplication, name: loc.Messages.SettingsApplication,
		children: []settingSection{
			{id: sectionApplicationSecurity, name: loc.Messages.SettingsApplicationSecurity},
			{id: sectionApplicationUpdate, name: loc.Messages.SettingsApplicationUpdate},
		},
	},
}

type preference struct {
	key         string
	section     string
	common      bool
	name        func(loc.Messages) string
	description func() string
	initial     string
	options     []string // nil for checkboxes and structured settings
}

var preferences = []preference{
	{displayLanguage, sectionWorkbenchAppearance, true, loc.Messages.DisplayLanguage, loc.DisplayLanguageDescription, "system", []string{"system", "zh-Hans", "en"}},
	{colorTheme, sectionWorkbenchAppearance, true, loc.Messages.ColorTheme, loc.ColorThemeDescription, "system", []string{"light", "dark", "system"}},
	{iconTheme, sectionWorkbenchAppearance, false, loc.Messages.FileIconTheme, loc.FileIconThemeDescription, icontheme.DefaultID, []string{icontheme.BuiltinMaterialID, icontheme.BuiltinMinimalID, icontheme.BuiltinNoneID}},
	{sidebarVisible, sectionWorkbenchAppearance, false, loc.Messages.ShowSidebar, loc.ShowSidebarDescription, "true", nil},
	{restoreWindows, sectionWorkbenchAppearance, true, loc.Messages.RestoreLastWorkspace, loc.RestoreLastWorkspaceDescription, "true", nil},
	{fontSize, sectionEditorDisplay, true, loc.Messages.FontSize, loc.FontSizeDescription, "14", []string{"10", "11", "12", "13", "14", "15", "16", "17", "18", "19", "20", "22", "24", "26", "28", "32"}},
	{wordWrap, sectionEditorDisplay, true, loc.Messages.WordWrap, loc.WordWrapDescription, "false", nil},
	{lineNumbers, sectionEditorDisplay, false, loc.Messages.LineNumbers, loc.LineNumbersDescription, "on", []string{"on", "relative", "off"}},
	{diffHideUnchanged, sectionEditorDisplay, false, loc.Messages.DiffHideUnchanged, loc.DiffHideUnchangedDescription, "false", nil},
	{indentMode, sectionEditorFormatting, true, loc.Messages.InsertSpaces, loc.InsertSpacesDescription, "auto", []string{"auto", "spaces", "tabs"}},
	{tabSize, sectionEditorFormatting, true, loc.Messages.TabSize, loc.TabSizeDescription, "auto", []string{"auto", "1", "2", "3", "4", "5", "6", "7", "8"}},
	{minimapEnabled, sectionEditorMinimap, false, loc.Messages.MinimapEnabled, loc.MinimapEnabledDescription, "true", nil},
	{minimapSide, sectionEditorMinimap, false, loc.Messages.MinimapSide, loc.MinimapSideDescription, "right", []string{"right", "left"}},
	{wordSuggestions, sectionEditorSuggest, false, loc.Messages.WordSuggestions, loc.WordSuggestionsDescription, "true", nil},
	{keywordSuggestions, sectionEditorSuggest, false, loc.Messages.KeywordSuggestions, loc.KeywordSuggestionsDescription, "true", nil},
	{snippetSuggestions, sectionEditorSuggest, false, loc.Messages.SnippetSuggestions, loc.SnippetSuggestionsDescription, "true", nil},
	{snippetTemplates, sectionEditorSuggest, false, loc.Messages.SnippetTemplates, loc.SnippetTemplatesDescription, "", nil},
	{autoSave, sectionFilesSaving, true, loc.Messages.AutoSave, loc.AutoSaveDescription, "off", []string{"off", "afterDelay", "onFocusChange", "onWindowChange"}},
	{autoSaveDelay, sectionFilesSaving, false, loc.Messages.AutoSaveDelay, loc.AutoSaveDelayDescription, "1000", []string{"100", "250", "500", "750", "1000", "1500", "2000", "3000", "5000", "10000"}},
	{fileEncoding, sectionFilesSaving, true, loc.Messages.Encoding, loc.EncodingDescription, "auto", encodingOptions()},
	{fileEOL, sectionFilesSaving, true, loc.Messages.EndOfLine, loc.EndOfLineDescription, "auto", []string{"auto", "LF", "CRLF", "CR"}},
	{defaultLanguage, sectionFilesSaving, true, loc.Messages.DefaultLanguage, loc.DefaultLanguageDescription, "plain", []string{"plain"}},
	{confirmDelete, sectionFilesExplorer, true, loc.Messages.ConfirmDelete, loc.ConfirmDeleteDescription, "true", nil},
	{filesExclude, sectionFilesExplorer, false, loc.Messages.FilesExclude, loc.FilesExcludeDescription, "", nil},
	{explorerAutoReveal, sectionFilesExplorer, false, loc.Messages.ExplorerAutoReveal, loc.ExplorerAutoRevealDescription, "true", nil},
	{localHistoryEnabled, sectionFilesLocalHistory, false, loc.Messages.LocalHistoryEnabled, loc.LocalHistoryEnabledDescription, "true", nil},
	{localHistorySize, sectionFilesLocalHistory, false, loc.Messages.LocalHistorySize, loc.LocalHistorySizeDescription, "256", nil},
	{localHistoryCount, sectionFilesLocalHistory, false, loc.Messages.LocalHistoryCount, loc.LocalHistoryCountDescription, "50", nil},
	{localHistoryWindow, sectionFilesLocalHistory, false, loc.Messages.LocalHistoryWindow, loc.LocalHistoryWindowDescription, "10", nil},
	{localHistoryExclude, sectionFilesLocalHistory, false, loc.Messages.LocalHistoryExclude, loc.LocalHistoryExcludeDescription, "", nil},
	{previewMode, sectionWorkbenchEditor, false, loc.Messages.EnablePreview, loc.EnablePreviewDescription, "true", nil},
	{breadcrumbsEnabled, sectionWorkbenchEditor, false, loc.Messages.Breadcrumbs, loc.BreadcrumbsDescription, "true", nil},
	{editorAssociations, sectionWorkbenchEditor, false, loc.Messages.EditorAssociations, loc.EditorAssociationsDescription, "", nil},
	{outlineEnabled, sectionWorkbenchOutline, false, loc.Messages.FileOutline, loc.OutlineDescription, "true", nil},
	{outlineFollowCursor, sectionWorkbenchOutline, false, loc.Messages.OutlineFollowCursor, loc.OutlineFollowCursorDescription, "true", nil},
	{outlineFilterOnType, sectionWorkbenchOutline, false, loc.Messages.OutlineFilterOnType, loc.OutlineFilterOnTypeDescription, "true", nil},
	{outlineSortOrder, sectionWorkbenchOutline, false, loc.Messages.OutlineSortOrder, loc.OutlineSortOrderDescription, outlineSortPosition, []string{outlineSortPosition, outlineSortName, outlineSortCategory}},
	{searchExclude, sectionFeaturesSearch, false, loc.Messages.SearchExclude, loc.SearchExcludeDescription, "", nil},
	{searchUseIgnoreFiles, sectionFeaturesSearch, false, loc.Messages.SearchUseIgnoreFiles, loc.SearchUseIgnoreFilesDescription, "true", nil},
	{searchUseGlobalIgnoreFiles, sectionFeaturesSearch, false, loc.Messages.SearchUseGlobalIgnoreFiles, loc.SearchUseGlobalIgnoreFilesDescription, "true", nil},
	{searchSmartCase, sectionFeaturesSearch, false, loc.Messages.SearchSmartCase, loc.SearchSmartCaseDescription, "false", nil},
	{searchCollapseResults, sectionFeaturesSearch, false, loc.Messages.SearchCollapseResults, loc.SearchCollapseResultsDescription, searchCollapseAuto, []string{searchCollapseAuto, searchCollapseExpand, searchCollapseAlways}},
	{searchMaxResults, sectionFeaturesSearch, false, loc.Messages.SearchMaxResults, loc.SearchMaxResultsDescription, strconv.Itoa(defaultSearchMaxResults), nil},
	{searchHistoryEnabled, sectionFeaturesSearch, false, loc.Messages.SearchHistoryEnabled, loc.SearchHistoryEnabledDescription, "true", nil},
	{terminalDefaultProfile, sectionFeaturesTerminal, false, loc.Messages.TerminalDefaultProfile, loc.TerminalDefaultProfileDescription, "auto", []string{"auto"}},
	{terminalLinksEnabled, sectionFeaturesTerminal, false, loc.Messages.TerminalLinks, loc.TerminalLinksDescription, "true", nil},
	{gitLineMarkers, sectionFeaturesGit, false, loc.Messages.GitLineMarkers, loc.GitLineMarkersDescription, "true", nil},
	{scmDefaultViewMode, sectionFeaturesGit, false, loc.Messages.GitDefaultViewMode, loc.GitDefaultViewModeDescription, scmViewList, []string{scmViewList, scmViewTree}},
	{scmDefaultViewSortKey, sectionFeaturesGit, false, loc.Messages.GitDefaultViewSortKey, loc.GitDefaultViewSortKeyDescription, scmSortPath, []string{scmSortPath, scmSortName, scmSortStatus}},
	{gitBlameEnabled, sectionFeaturesGit, false, loc.Messages.GitBlame, loc.GitBlameDescription, "true", nil},
	{gitIntegratedAskPass, sectionFeaturesGit, false, loc.Messages.GitIntegratedAskPass, loc.GitIntegratedAskPassDescription, "true", nil},
	{gitAutofetch, sectionFeaturesGit, false, loc.Messages.GitAutofetch, loc.GitAutofetchDescription, "false", []string{"false", "true", "all"}},
	{gitAutofetchPeriod, sectionFeaturesGit, false, loc.Messages.GitAutofetchPeriod, loc.GitAutofetchPeriodDescription, "180", nil},
	{gitAutorefresh, sectionFeaturesGit, false, loc.Messages.GitAutorefresh, loc.GitAutorefreshDescription, "true", nil},
	{gitConfirmSync, sectionFeaturesGit, false, loc.Messages.GitConfirmSync, loc.GitConfirmSyncDescription, "true", nil},
	{mergeActions, sectionFeaturesMerge, false, loc.Messages.MergeActions, loc.MergeActionsDescription, "true", nil},
	{mergeByDefault, sectionFeaturesMerge, false, loc.Messages.MergeByDefault, loc.MergeByDefaultDescription, "false", nil},
	{lspEnabled, sectionFeaturesLSP, false, loc.Messages.LspEnabled, loc.LspEnabledDescription, "true", nil},
	{lspAutoStart, sectionFeaturesLSP, false, loc.Messages.LspAutoStart, loc.LspAutoStartDescription, "true", nil},
	{lspServers, sectionFeaturesLSP, false, loc.Messages.LspServers, loc.LspServersDescription, "", nil},
	{lspHoverEnabled, sectionFeaturesLSP, false, loc.Messages.LspHoverEnabled, loc.LspHoverEnabledDescription, "true", nil},
	{lspInlayHintsEnabled, sectionFeaturesLSP, false, loc.Messages.LspInlayHintsEnabled, loc.LspInlayHintsEnabledDescription, "true", nil},
	{gotoMultipleDefinitions, sectionFeaturesLSP, false, loc.Messages.LspMultipleDefinitions, loc.LspMultipleDefinitionsDescription, "peek", []string{"peek", "gotoAndPeek", "goto"}},
	{gotoMultipleTypeDefinitions, sectionFeaturesLSP, false, loc.Messages.LspMultipleTypeDefinitions, loc.LspMultipleTypeDefinitionsDescription, "peek", []string{"peek", "gotoAndPeek", "goto"}},
	{gotoMultipleReferences, sectionFeaturesLSP, false, loc.Messages.LspMultipleReferences, loc.LspMultipleReferencesDescription, "peek", []string{"peek", "gotoAndPeek", "goto"}},
	{sameNameEnabled, sectionFeaturesLSP, false, loc.Messages.FindSameName, loc.SameNameDescription, "true", nil},
	{formatPrefOnSave, sectionFeaturesFormatting, false, loc.Messages.FormatOnSave, loc.FormatOnSaveDescription, "false", nil},
	{formatPrefFixOnSave, sectionFeaturesFormatting, false, loc.Messages.FormatFixOnSave, loc.FormatFixOnSaveDescription, "false", nil},
	{formatPrefOnSaveExclude, sectionFeaturesFormatting, false, loc.Messages.FormatOnSaveExclude, loc.FormatOnSaveExcludeDescription, "", nil},
	{formatPrefCommands, sectionFeaturesFormatting, false, loc.Messages.FormatTools, loc.FormatToolsDescription, "", nil},
	{workspaceTrustEnabled, sectionApplicationSecurity, false, loc.Messages.WorkspaceTrustEnabled, loc.WorkspaceTrustEnabledDescription, "true", nil},
	{updateAutoCheck, sectionApplicationUpdate, false, loc.Messages.UpdateAutoCheck, loc.UpdateAutoCheckDescription, "true", nil},
	{updateAutoDownload, sectionApplicationUpdate, false, loc.Messages.UpdateAutoDownload, loc.UpdateAutoDownloadDescription, "false", nil},
}

func findSettingSection(id string) (*settingSection, *settingSection) {
	for i := range settingSections {
		sec := &settingSections[i]
		if sec.id == id {
			return sec, nil
		}
		for j := range sec.children {
			if sec.children[j].id == id {
				return sec, &sec.children[j]
			}
		}
	}
	return &settingSections[0], nil
}

func sectionPreferences(scope int, sectionID string) []preference {
	var out []preference
	for _, def := range preferences {
		if scope == workspaceScope && isUserOnlyPreference(def.key) {
			continue
		}
		if sectionID == sectionCommon {
			if def.common {
				out = append(out, def)
			}
			continue
		}
		if def.section == sectionID {
			out = append(out, def)
		}
	}
	return out
}

func sectionHasPreferences(scope int, id string) bool {
	parent, child := findSettingSection(id)
	if child != nil {
		return len(sectionPreferences(scope, child.id)) > 0
	}
	if parent.id == sectionCommon || len(parent.children) == 0 {
		return len(sectionPreferences(scope, parent.id)) > 0
	}
	for _, sub := range parent.children {
		if len(sectionPreferences(scope, sub.id)) > 0 {
			return true
		}
	}
	return false
}

func preferenceBreadcrumb(def preference, m loc.Messages) string {
	parent, child := findSettingSection(def.section)
	if child == nil {
		return parent.name(m) + ":"
	}
	return parent.name(m) + " › " + child.name(m) + ":"
}

// Per-file limits never exceed the archive-wide count or the editor's
// bounded text loader. Zero seconds turns off save coalescing.
func historyBounds(key string) (int, int, bool) {
	switch key {
	case localHistorySize:
		return 1, 4096, true
	case localHistoryCount:
		return 1, 512, true
	case localHistoryWindow:
		return 0, 86400, true
	case gitAutofetchPeriod:
		return 10, 86400, true
	case searchMaxResults:
		return 0, maxSearchMaxResults, true
	default:
		return 0, 0, false
	}
}

func encodingOptions() []string {
	out := []string{"auto"}
	for _, enc := range textfile.Encodings {
		out = append(out, string(enc))
	}
	return out
}

func languageOptions(reg *languages.Registry) []string {
	out := []string{"plain"}
	for _, l := range reg.All() {
		out = append(out, l.Name)
	}
	slices.Sort(out[1:])
	return out
}

func preferenceName(v string) string {
	switch v {
	case "zh-Hans":
		return "简体中文"
	case "en":
		return "English"
	case "light":
		return loc.Light()
	case "dark":
		return loc.Dark()
	case "system":
		return loc.FollowSystem()
	case "auto":
		return loc.AutoDetect()
	case "afterDelay":
		return loc.AutoSaveAfterDelay()
	case "onFocusChange":
		return loc.AutoSaveOnFocusChange()
	case "onWindowChange":
		return loc.AutoSaveOnWindowChange()
	case "spaces":
		return loc.Spaces()
	case "tabs":
		return loc.Tabs()
	case "on":
		return loc.Show()
	case "off":
		return loc.Hide()
	case "relative":
		return loc.Relative()
	case "left":
		return loc.MinimapLeft()
	case "right":
		return loc.MinimapRight()
	case "plain":
		return loc.PlainText()
	case outlineSortPosition:
		return loc.OutlineOrderPosition()
	case outlineSortName:
		return loc.OutlineOrderName()
	case outlineSortCategory:
		return loc.OutlineOrderCategory()
	case "peek":
		return loc.LspGotoModePeek()
	case "gotoAndPeek":
		return loc.LspGotoModeGotoAndPeek()
	case "goto":
		return loc.LspGotoModeGoto()
	case searchCollapseExpand:
		return loc.SearchCollapseExpand()
	case searchCollapseAlways:
		return loc.SearchCollapseAlways()
	}
	return v
}

type preferenceState struct {
	exclusions, searchExclusions *ui.Signal[*workspace.Exclusions]
	dialog                       settingsDialog
	store                        settings.Store
	langs                        *languages.Registry
	themes                       *theme.Registry
	iconThemes                   *icontheme.Registry
	open                         *ui.Signal[bool]
	layers                       [2]*ui.Signal[settings.Values]
	loadErr                      [2]error
	pending                      chan struct{}
	saveNote                     *ui.Signal[string]
}

func newPreferences(store settings.Store, root string, langs *languages.Registry, themes *theme.Registry) *preferenceState {
	return newPreferencesWithIconThemes(store, root, langs, themes, nil)
}

func newPreferencesWithIconThemes(store settings.Store, root string, langs *languages.Registry, themes *theme.Registry, iconThemes *icontheme.Registry) *preferenceState {
	p := &preferenceState{store: store, langs: langs, themes: themes, iconThemes: iconThemes, open: ui.NewSignal(false), saveNote: ui.NewSignal("")}
	p.exclusions = ui.NewSignal[*workspace.Exclusions](nil)
	p.searchExclusions = ui.NewSignal[*workspace.Exclusions](nil)
	p.load(userScope, "")
	p.load(workspaceScope, root)
	return p
}

func (p *preferenceState) sanitizeValues(v settings.Values) {
	// Ignore unknown values without changing the user's configuration file.
	for _, def := range preferences {
		if def.key == filesExclude || def.key == searchExclude || def.key == snippetTemplates || def.key == localHistoryExclude || def.key == lspServers || def.key == editorAssociations {
			continue // Structured settings have their own editors.
		}
		if x, ok := v[def.key]; ok {
			valid := slices.Contains(def.options, x)
			if def.key == defaultLanguage {
				valid = x == "plain" || (p.langs != nil && p.langs.Named(x) != nil)
			} else if def.key == colorTheme {
				valid = x == "system" || x == "light" || x == "dark" || (p.themes != nil && p.themes.Lookup(x) != nil)
			} else if def.key == iconTheme {
				valid = x == icontheme.BuiltinMaterialID || x == icontheme.BuiltinMinimalID || x == icontheme.BuiltinNoneID
				if !valid && p.iconThemes != nil {
					_, valid = p.iconThemes.Lookup(x)
				}
			} else if def.key == terminalDefaultProfile {
				valid = x == "auto" || isKnownTerminalProfileID(x)
			} else if lo, hi, number := historyBounds(def.key); number {
				n, err := strconv.Atoi(x)
				valid = err == nil && n >= lo && n <= hi
			} else if def.options == nil {
				valid = x == "true" || x == "false"
			}
			if !valid {
				delete(v, def.key)
			}
		}
	}
}

func (p *preferenceState) load(scope int, root string) {
	v := settings.Values{}
	p.loadErr[scope] = nil
	if p.store.Dir != "" && (scope == userScope || root != "") {
		p.wait()
		var err error
		v, err = p.store.Load(root)
		p.loadErr[scope] = err
		if err != nil {
			v = settings.Values{}
		}
	}
	p.sanitizeValues(v)
	p.layers[scope] = ui.NewSignalFunc(v, maps.Equal[settings.Values])
	if scope == workspaceScope {
		p.refreshExclusions()
	}
}

func (p *preferenceState) value(key string, scope int) string {
	return ui.Untrack(func() string { return p.get(key, scope) })
}

// Bindings follow the effective setting, including changes to workspace overrides.
func (p *preferenceState) get(key string, scope int) string {
	if isUserOnlyPreference(key) {
		scope = userScope
	}
	for i := scope; i >= userScope; i-- {
		if x, ok := p.layers[i].Get()[key]; ok {
			return x
		}
	}
	for _, def := range preferences {
		if def.key == key {
			return def.initial
		}
	}
	return ""
}

func (a *app) pref(key string) string { return a.prefs.value(key, workspaceScope) }

func (p *preferenceState) wait() {
	if p.pending != nil {
		<-p.pending
		p.pending = nil
	}
}

// Keep the UI responsive and order writes, including immediately before
// quitting or reopening a workspace. Each worker sees an immutable snapshot.
func (a *app) changePreference(scope int, key, value string) {
	p := a.prefs
	root := ""
	if scope == workspaceScope {
		if isUserOnlyPreference(key) {
			return
		}
		root = a.root.Peek()
		if root == "" {
			return
		}
	}
	if p.loadErr[scope] != nil {
		return
	}
	before := a.pref(key)
	next := maps.Clone(p.layers[scope].Peek())
	if value == "" {
		delete(next, key)
	} else {
		next[key] = value
	}
	p.layers[scope].Set(next)
	if key == filesExclude || key == searchExclude {
		// Pattern objects merge by key, so a user edit can still affect a
		// workspace that has its own exclusions.
		p.refreshExclusions()
	} else if key == settings.ColorCustomizations || key == settings.TokenColorCustomizations {
		a.applyTheme()
	} else if key == lspServers || key == lspEnabled {
		a.lsp.reset(a)
		a.lsp.reconcile(a)
	} else if key == lspAutoStart {
		a.lsp.onAutoStartChanged(a)
	} else if key == workspaceTrustEnabled {
		a.trust.bump()
		a.lsp.onWorkspaceTrustChanged(a)
	} else if a.pref(key) != before {
		a.applyPreference(key)
	}
	if p.store.Dir == "" {
		p.saveNote.Set(loc.SessionOnly())
		if scope == userScope && a.manager != nil {
			a.manager.syncUserPreference(a, key, next)
		}
		return
	}
	if scope == userScope && a.manager != nil {
		a.manager.syncUserPreference(a, key, next)
	}
	c := ui.Current()
	p.saveNote.Set(loc.Saving())
	if scope == userScope && a.manager != nil {
		var done chan struct{}
		done = a.manager.enqueueConfigWrite(func() error {
			return p.store.Save(root, next)
		}, func(err error) {
			c.Post(func() {
				if err != nil {
					a.notifyError("", loc.SettingsSaveError(err.Error()), "")
				}
				if p.pending == done {
					if err != nil {
						p.saveNote.Set(loc.SaveFailed())
					} else {
						p.saveNote.Set(loc.Saved())
					}
				}
			})
		})
		p.pending = done
		return
	}
	prev, done := p.pending, make(chan struct{})
	p.pending = done
	go func() {
		if prev != nil {
			<-prev
		}
		err := p.store.Save(root, next)
		close(done)
		c.Post(func() {
			if err != nil {
				a.notifyError("", loc.SettingsSaveError(err.Error()), "")
			}
			if p.pending == done {
				if err != nil {
					p.saveNote.Set(loc.SaveFailed())
				} else {
					p.saveNote.Set(loc.Saved())
				}
			}
		})
	}()
}

func (a *app) applyRemoteUserPreference(key string, next settings.Values) {
	p := a.prefs
	if p.loadErr[userScope] != nil {
		return
	}
	before := a.pref(key)
	p.layers[userScope].Set(next)
	if key == filesExclude || key == searchExclude {
		p.refreshExclusions()
	} else if key == settings.ColorCustomizations || key == settings.TokenColorCustomizations {
		a.applyTheme()
	} else if key == lspServers || key == lspEnabled {
		a.lsp.reset(a)
		a.lsp.reconcile(a)
	} else if key == lspAutoStart {
		a.lsp.onAutoStartChanged(a)
	} else if key == workspaceTrustEnabled {
		a.trust.bump()
		a.lsp.onWorkspaceTrustChanged(a)
	} else if key == formatPrefCommands || key == formatPrefOnSave || key == formatPrefFixOnSave || key == formatPrefOnSaveExclude {
		a.formatter.bump()
	} else if !isUserOnlyPreference(key) && a.pref(key) != before {
		a.applyPreference(key)
	}
}

// openAppDataDir opens the user data directory (AppData on Windows) in
// the system file manager, beside the settings stored in it.
func (a *app) openAppDataDir() {
	dir := a.baseStore().Dir
	if dir == "" {
		return
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		a.notifyError("", err.Error(), "")
		return
	}
	open := a.files.openPath
	if open == nil {
		open = mygo.Shell.OpenPath
	}
	if err := open(dir); err != nil {
		a.notifyError("", err.Error(), "")
	}
}

func (a *app) openSettingsJSON(scope int) {
	p := a.prefs
	if p == nil || p.store.Dir == "" {
		a.notifyInfo("", loc.SessionOnly())
		return
	}
	root := ""
	if scope == workspaceScope {
		root = a.root.Peek()
		if root == "" {
			return
		}
	}
	p.wait()
	path := p.store.Path(root)
	if path == "" {
		return
	}
	created := false
	if _, err := os.Stat(path); errors.Is(err, os.ErrNotExist) {
		created = true
		if vals := p.layers[scope].Peek(); len(vals) > 0 {
			if err := p.store.Save(root, vals); err != nil {
				a.notifyError("", loc.SettingsSaveError(err.Error()), "")
				return
			}
		} else {
			dirMode, fileMode := os.FileMode(0o700), os.FileMode(0o600)
			if scope == workspaceScope {
				dirMode, fileMode = 0o755, 0o644
			}
			if err := os.MkdirAll(filepath.Dir(path), dirMode); err != nil {
				a.notifyError("", loc.SettingsSaveError(err.Error()), "")
				return
			}
			if err := os.WriteFile(path, []byte("{}\n"), fileMode); err != nil {
				a.notifyError("", loc.SettingsSaveError(err.Error()), "")
				return
			}
		}
	}
	p.open.Set(false)
	if created && scope == workspaceScope {
		a.reload()
	}
	a.showFile(path, fileOpen{editorID: editorText})
}

func (a *app) reloadSettingsIfMatch(savedPath string) {
	if a == nil || a.prefs == nil || a.prefs.store.Dir == "" || savedPath == "" {
		return
	}
	if userPath := a.prefs.store.Path(""); userPath != "" && pathutil.Same(savedPath, userPath) {
		a.reloadSettingsScope(userScope, "")
		return
	}
	if root := a.root.Peek(); root != "" {
		if wsPath := a.prefs.store.Path(root); wsPath != "" && pathutil.Same(savedPath, wsPath) {
			a.reloadSettingsScope(workspaceScope, root)
		}
	}
}

func (a *app) reloadSettingsScope(scope int, root string) {
	a.reloadSettingsScopeLocal(scope, root, true)
}

func (a *app) reloadSettingsScopeLocal(scope int, root string, broadcast bool) {
	p := a.prefs
	v, err := p.store.Load(root)
	if err != nil {
		a.notifyError("", loc.SettingsReadFailure(err.Error()), "")
		return
	}
	p.sanitizeValues(v)

	prevLayer := p.layers[scope].Peek()
	prevEff := make(map[string]string, len(preferences)+2)
	for _, def := range preferences {
		prevEff[def.key] = a.pref(def.key)
	}
	prevColors := prevLayer[settings.ColorCustomizations]
	prevTokens := prevLayer[settings.TokenColorCustomizations]

	p.loadErr[scope] = nil
	p.layers[scope].Set(v)
	p.refreshExclusions()

	themeChanged := a.pref(colorTheme) != prevEff[colorTheme] ||
		v[settings.ColorCustomizations] != prevColors ||
		v[settings.TokenColorCustomizations] != prevTokens
	if themeChanged {
		a.applyTheme()
	}
	if a.pref(lspServers) != prevEff[lspServers] || a.pref(lspEnabled) != prevEff[lspEnabled] {
		a.lsp.reset(a)
		a.lsp.reconcile(a)
	}
	if a.pref(lspAutoStart) != prevEff[lspAutoStart] {
		a.lsp.onAutoStartChanged(a)
	}
	if a.pref(workspaceTrustEnabled) != prevEff[workspaceTrustEnabled] {
		a.trust.bump()
		a.lsp.onWorkspaceTrustChanged(a)
	}
	if a.pref(formatPrefCommands) != prevEff[formatPrefCommands] ||
		a.pref(formatPrefOnSave) != prevEff[formatPrefOnSave] ||
		a.pref(formatPrefFixOnSave) != prevEff[formatPrefFixOnSave] ||
		a.pref(formatPrefOnSaveExclude) != prevEff[formatPrefOnSaveExclude] {
		a.formatter.bump()
	}
	for _, def := range preferences {
		if def.key == colorTheme {
			continue
		}
		if a.pref(def.key) != prevEff[def.key] {
			a.applyPreference(def.key)
		}
	}
	if broadcast && scope == userScope && a.manager != nil {
		for _, def := range preferences {
			if v[def.key] != prevLayer[def.key] {
				a.manager.syncUserPreference(a, def.key, v)
			}
		}
		if v[settings.ColorCustomizations] != prevColors {
			a.manager.syncUserPreference(a, settings.ColorCustomizations, v)
		}
		if v[settings.TokenColorCustomizations] != prevTokens {
			a.manager.syncUserPreference(a, settings.TokenColorCustomizations, v)
		}
	}
}

func (a *app) switchPreferences(root string) {
	previous := a.pref(colorTheme)
	prevIconTheme := a.pref(iconTheme)
	prevColors := a.prefs.layers[workspaceScope].Peek()[settings.ColorCustomizations]
	prevTokens := a.prefs.layers[workspaceScope].Peek()[settings.TokenColorCustomizations]
	a.prefs.load(workspaceScope, root)
	a.prefs.saveNote.Set("")
	a.hidden.Set(a.pref(sidebarVisible) == "false")
	a.diffUI.collapse.Set(a.pref(diffHideUnchanged) == "true")
	a.scm.treeView.Set(a.pref(scmDefaultViewMode) == scmViewTree)
	a.scm.changeSort.Set(parseChangeSort(a.pref(scmDefaultViewSortKey)))
	nextColors := a.prefs.layers[workspaceScope].Peek()[settings.ColorCustomizations]
	nextTokens := a.prefs.layers[workspaceScope].Peek()[settings.TokenColorCustomizations]
	if a.pref(colorTheme) != previous || nextColors != prevColors || nextTokens != prevTokens {
		a.applyTheme()
	}
	if a.pref(iconTheme) != prevIconTheme {
		a.applyIconTheme()
	}
}

func (a *app) applyPreference(key string) {
	switch key {
	case localHistorySize, localHistoryCount, localHistoryWindow, localHistoryExclude, localHistoryEnabled, searchExclude, searchUseIgnoreFiles, searchUseGlobalIgnoreFiles, searchSmartCase, searchCollapseResults, searchMaxResults, editorAssociations, gitIntegratedAskPass, gitAutofetch, gitAutofetchPeriod, gitAutofetchPrompt, gitAutorefresh, gitConfirmSync, lspHoverEnabled, lspInlayHintsEnabled, gotoMultipleDefinitions, gotoMultipleTypeDefinitions, gotoMultipleReferences, formatPrefOnSave, formatPrefFixOnSave, formatPrefOnSaveExclude, formatPrefCommands:
		return
	case minimapEnabled, minimapSide, autoSave, autoSaveDelay, mergeByDefault, outlineFollowCursor, outlineFilterOnType, outlineSortOrder, explorerAutoReveal:
		return // The editor and file observers bind these directly.
	case displayLanguage:
		tag := a.pref(displayLanguage)
		if tag == "system" {
			tag = ""
		}
		if a.setLocale != nil {
			a.setLocale(tag)
		}
		return
	case updateAutoCheck:
		a.applyAutoCheckUpdates(a.pref(updateAutoCheck) == "true")
		return
	case updateAutoDownload:
		a.applyAutoDownloadUpdates(a.pref(updateAutoDownload) == "true")
		return
	case colorTheme, settings.ColorCustomizations, settings.TokenColorCustomizations:
		a.applyTheme()
		return
	case iconTheme:
		a.applyIconTheme()
		return
	case sidebarVisible:
		a.hidden.Set(a.pref(sidebarVisible) == "false")
		return
	case diffHideUnchanged:
		a.diffUI.collapse.Set(a.pref(diffHideUnchanged) == "true")
		return
	case scmDefaultViewMode:
		a.scm.treeView.Set(a.pref(scmDefaultViewMode) == scmViewTree)
		return
	case scmDefaultViewSortKey:
		a.scm.changeSort.Set(parseChangeSort(a.pref(scmDefaultViewSortKey)))
		return
	}
	for d := range a.tabs.views {
		if key == previewMode && a.pref(previewMode) == "false" {
			d.preview.Set(false)
		}
		if d.edit == nil {
			continue
		}
		switch key {
		case wordWrap:
			d.setWrap(a.pref(wordWrap) == "true")
		case indentMode, tabSize:
			a.configureIndent(d)
		case lineNumbers, fontSize:
			a.configureText(d.edit)
			d.edit.Refresh()
		}
	}
}

func (a *app) configureText(st *editor.State) {
	size, _ := strconv.Atoi(a.pref(fontSize))
	st.Font.Size = float32(size)
	switch a.pref(lineNumbers) {
	case "relative":
		st.LineNumbers = editor.LineNumbersRelative
	case "off":
		st.LineNumbers = editor.LineNumbersOff
	default:
		st.LineNumbers = editor.LineNumbersOn
	}
}

func (a *app) configureIndent(d *document) {
	ind := fileIndent(d.edit.Buffer)
	mode, width := a.pref(indentMode), a.pref(tabSize)
	if mode == "auto" && width == "auto" {
		d.edit.Indent, d.edit.TabSize = editor.IndentDetect, 0
		d.indent.Set(ind)
		d.edit.Refresh()
		return
	}
	if mode == "tabs" {
		ind.Style = editor.IndentTabs
	} else if mode == "spaces" {
		ind.Style = editor.IndentSpaces
	}
	if width != "auto" {
		ind.Width, _ = strconv.Atoi(width)
	}
	d.setIndent(ind)
}

func (d *document) setWrap(on bool) {
	d.edit.SoftWrap = on
	d.edit.Refresh()
}

func (a *app) configureDocument(d, previous *document) {
	st := d.edit
	a.configureText(st)
	if previous == nil {
		large := isLargeBuffer(st.Buffer)
		st.SoftWrap = !large && a.pref(wordWrap) == "true"
		if st.Buffer.Language() == nil && a.pref(defaultLanguage) != "plain" {
			st.Buffer.SetLanguage(a.languageNamed(a.pref(defaultLanguage)))
		}
		if st.Buffer.LineCount() == 1 {
			for _, e := range endings {
				if e.label == a.pref(fileEOL) {
					d.ending.Set(e.bytes)
				}
			}
		}
	}
	d.language = ui.NewSignal(st.Buffer.Language())
	d.indent = ui.NewSignal(editor.Indentation{})
	if previous != nil && previous.edit.Indent != editor.IndentDetect {
		d.indent.Set(previous.indent.Peek())
	} else {
		a.configureIndent(d)
	}
}
