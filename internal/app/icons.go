package app

import (
	"embed"
	"fmt"
	"sync"

	"github.com/egoist/mygo/ui"
)

// UI icons prefer verbatim SVGs from Microsoft Codicons (@vscode/codicons 0.0.46-24, CC BY 4.0)
// embedded under assets/codicons/ (see assets/codicons/LICENSE).
// Only icons without a Codicons equivalent live under assets/icons/.
// https://github.com/microsoft/vscode-codicons · https://creativecommons.org/licenses/by/4.0/
//
//go:embed assets/codicons/*.svg assets/icons/*.svg
var uiIconsFS embed.FS

// uiIcon names a standalone vector icon relative to assets/ without the .svg suffix
// (either "codicons/<name>" for upstream Codicons or "icons/<name>" for custom icons).
// Icons are parsed lazily on first render rather than at package init time.
type uiIcon string

var (
	uiIconCacheMu sync.RWMutex
	uiIconCache   = make(map[uiIcon]*ui.SVG)
)

func (id uiIcon) svg() *ui.SVG {
	if id == "" {
		return nil
	}
	uiIconCacheMu.RLock()
	svg := uiIconCache[id]
	uiIconCacheMu.RUnlock()
	if svg != nil {
		return svg
	}
	data, err := uiIconsFS.ReadFile("assets/" + string(id) + ".svg")
	if err != nil {
		panic(fmt.Sprintf("app: missing embedded ui icon %q: %v", id, err))
	}
	parsed := ui.MustParseSVG(data)
	uiIconCacheMu.Lock()
	if existing := uiIconCache[id]; existing != nil {
		uiIconCacheMu.Unlock()
		return existing
	}
	uiIconCache[id] = parsed
	uiIconCacheMu.Unlock()
	return parsed
}

const (
	// Custom MTE icons (no equivalent in Microsoft Codicons).
	appIcon       uiIcon = "icons/app"
	dockTabsIcon  uiIcon = "icons/dock-tabs"
	dockStackIcon uiIcon = "icons/dock-stack"
	videoLoopIcon uiIcon = "icons/video-loop"

	// Microsoft Codicons (@vscode/codicons 0.0.46-24, CC BY 4.0).
	filesIcon            uiIcon = "codicons/files"
	searchActivityIcon   uiIcon = "codicons/search-large"
	sourceControlIcon    uiIcon = "codicons/source-control"
	searchIcon           uiIcon = "codicons/search"
	gitIcon              uiIcon = "codicons/git-branch"
	openIcon             uiIcon = "codicons/folder-opened"
	folderIcon           uiIcon = "codicons/folder"
	fileIcon             uiIcon = "codicons/file"
	codeIcon             uiIcon = "codicons/code"
	rightIcon            uiIcon = "codicons/chevron-right"
	downIcon             uiIcon = "codicons/chevron-down"
	closeIcon            uiIcon = "codicons/close"
	refreshIcon          uiIcon = "codicons/refresh"
	layoutSidebarOffIcon uiIcon = "codicons/layout-sidebar-left-off"
	layoutSidebarOnIcon  uiIcon = "codicons/layout-sidebar-left"
	layoutPanelOffIcon   uiIcon = "codicons/layout-panel-off"
	layoutPanelOnIcon    uiIcon = "codicons/layout-panel"
	layoutRightOffIcon   uiIcon = "codicons/layout-sidebar-right-off"
	layoutRightOnIcon    uiIcon = "codicons/layout-sidebar-right"
	layoutCustomizeIcon  uiIcon = "codicons/layout"
	menuIcon             uiIcon = "codicons/menu"
	diffIcon             uiIcon = "codicons/diff"
	lockIcon             uiIcon = "codicons/lock"
	shieldIcon           uiIcon = "codicons/shield"
	splitRightIcon       uiIcon = "codicons/split-horizontal"
	splitDownIcon        uiIcon = "codicons/split-vertical"
	manageIcon           uiIcon = "codicons/settings-gear"
	gearIcon             uiIcon = "codicons/gear"

	confirmCheckIcon   uiIcon = "codicons/check"
	confirmCloseIcon   uiIcon = "codicons/close"
	confirmInfoIcon    uiIcon = "codicons/info"
	confirmWarningIcon uiIcon = "codicons/warning"

	diffArrowIcon uiIcon = "codicons/arrow-up"
	diffSpaceIcon uiIcon = "codicons/whitespace"
	diffFoldIcon  uiIcon = "codicons/map"

	findPreviousIcon  uiIcon = "codicons/arrow-up"
	findNextIcon      uiIcon = "codicons/arrow-down"
	findSelectionIcon uiIcon = "codicons/list-selection"

	exclusionEditIcon uiIcon = "codicons/edit"

	commitIcon    uiIcon = "codicons/check"
	gitCommitIcon uiIcon = "codicons/git-commit"
	accountIcon   uiIcon = "codicons/account"
	githubIcon    uiIcon = "codicons/github-inverted"
	moreGitIcon   uiIcon = "codicons/ellipsis"
	syncGitIcon   uiIcon = "codicons/sync"
	publishIcon   uiIcon = "codicons/cloud-upload"
	worktreeIcon  uiIcon = "codicons/worktree"
	subRepoIcon   uiIcon = "codicons/archive"
	repoTagIcon   uiIcon = "codicons/tag"
	gitDirtyIcon  uiIcon = "codicons/git-branch-changes"
	repoIcon      uiIcon = "codicons/repo"
	headIcon      uiIcon = "codicons/target"
	remoteIcon    uiIcon = "codicons/cloud"
	fetchIcon     uiIcon = "codicons/repo-fetch"
	pullIcon      uiIcon = "codicons/repo-pull"
	pushIcon      uiIcon = "codicons/repo-push"
	stageIcon     uiIcon = "codicons/add"
	unstageIcon   uiIcon = "codicons/remove"
	discardIcon   uiIcon = "codicons/discard"
	gitTreeIcon   uiIcon = "codicons/list-tree"
	gitListIcon   uiIcon = "codicons/list-flat"

	keyboardIcon  uiIcon = "codicons/record-keys"
	keyResetIcon  uiIcon = "codicons/debug-restart"
	keyRecordIcon uiIcon = "codicons/record"

	historyRestoreIcon uiIcon = "codicons/history"
	localSaveIcon      uiIcon = "codicons/clockface"

	hoverCopyIcon   uiIcon = "codicons/copy"
	hoverCheckIcon  uiIcon = "codicons/check"
	diagErrorIcon   uiIcon = "codicons/error"
	diagWarningIcon uiIcon = "codicons/warning"
	diagInfoIcon    uiIcon = "codicons/info"
	diagUpIcon      uiIcon = "codicons/chevron-up"
	lspStatusIcon   uiIcon = "codicons/plug"

	outputIcon       uiIcon = "codicons/output"
	outputFilterIcon uiIcon = "codicons/filter"
	clearOutputIcon  uiIcon = "codicons/clear-all"

	previewIcon uiIcon = "codicons/eye"

	videoPlayIcon   uiIcon = "codicons/play"
	videoPauseIcon  uiIcon = "codicons/debug-pause"
	videoVolumeIcon uiIcon = "codicons/unmute"
	videoMutedIcon  uiIcon = "codicons/mute"

	methodIcon  uiIcon = "codicons/symbol-method"
	typeIcon    uiIcon = "codicons/symbol-class"
	fieldIcon   uiIcon = "codicons/symbol-field"
	headingIcon uiIcon = "codicons/symbol-numeric"

	searchHistoryIcon   uiIcon = "codicons/history"
	clearResultsIcon    uiIcon = "codicons/clear-all"
	collapseResultsIcon uiIcon = "codicons/collapse-all"
	expandResultsIcon   uiIcon = "codicons/expand-all"
	searchMoreIcon      uiIcon = "codicons/ellipsis"
	searchExcludeIcon   uiIcon = "codicons/exclude"
	replaceAllIcon      uiIcon = "codicons/replace-all"
	replaceHitIcon      uiIcon = "codicons/replace"
	regexSearchIcon     uiIcon = "codicons/regex"

	settingsIcon         uiIcon = "codicons/settings"
	openSettingsJSONIcon uiIcon = "codicons/go-to-file"
	expandIcon           uiIcon = "codicons/screen-full"
	shrinkIcon           uiIcon = "codicons/screen-normal"
	filterIcon           uiIcon = "codicons/filter"

	newFileIcon   uiIcon = "codicons/new-file"
	newFolderIcon uiIcon = "codicons/new-folder"

	pinnedIcon      uiIcon = "codicons/pinned"
	navBackIcon     uiIcon = "codicons/arrow-left"
	navForwardIcon  uiIcon = "codicons/arrow-right"
	mergeWindowIcon uiIcon = "codicons/open-in-window"

	terminalIcon     uiIcon = "codicons/terminal"
	killTerminalIcon uiIcon = "codicons/trash"

	toastSuccessIcon uiIcon = "codicons/pass"
	bellIcon         uiIcon = "codicons/bell"
	bellDotIcon      uiIcon = "codicons/bell-dot"
	bellSlashIcon    uiIcon = "codicons/bell-slash"
	bellSlashDotIcon uiIcon = "codicons/bell-slash-dot"
)
