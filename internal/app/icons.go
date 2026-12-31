package app

import (
	"embed"
	"fmt"
	"sync"

	"github.com/egoist/mygo/ui"
)

//go:embed assets/icons/*.svg
var uiIconsFS embed.FS

// uiIcon names a standalone vector icon embedded under assets/icons/.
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
	data, err := uiIconsFS.ReadFile("assets/icons/" + string(id) + ".svg")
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
	appIcon              uiIcon = "app"
	filesIcon            uiIcon = "files"
	searchIcon           uiIcon = "search"
	gitIcon              uiIcon = "git"
	openIcon             uiIcon = "open"
	fileIcon             uiIcon = "file"
	codeIcon             uiIcon = "code"
	rightIcon            uiIcon = "right"
	downIcon             uiIcon = "down"
	closeIcon            uiIcon = "close"
	refreshIcon          uiIcon = "refresh"
	layoutSidebarOffIcon uiIcon = "layout-sidebar-off"
	layoutSidebarOnIcon  uiIcon = "layout-sidebar-on"
	layoutPanelOffIcon   uiIcon = "layout-panel-off"
	layoutPanelOnIcon    uiIcon = "layout-panel-on"
	layoutRightOffIcon  uiIcon = "layout-right-off"
	layoutRightOnIcon   uiIcon = "layout-right-on"
	layoutCustomizeIcon uiIcon = "layout-customize"
	menuIcon            uiIcon = "menu"
	dockTabsIcon         uiIcon = "dock-tabs"
	dockStackIcon        uiIcon = "dock-stack"
	diffIcon             uiIcon = "diff"
	lockIcon             uiIcon = "lock"
	shieldIcon           uiIcon = "shield"
	splitRightIcon       uiIcon = "split-right"
	splitDownIcon        uiIcon = "split-down"
	manageIcon           uiIcon = "manage"

	// SVG geometry adapted to our 24-unit grid from Microsoft Codicons (CC BY 4.0).
	// https://github.com/microsoft/vscode-codicons · https://creativecommons.org/licenses/by/4.0/
	confirmCheckIcon   uiIcon = "confirm-check"
	confirmCloseIcon   uiIcon = "confirm-close"
	confirmInfoIcon    uiIcon = "confirm-info"
	confirmWarningIcon uiIcon = "confirm-warning"

	diffArrowIcon uiIcon = "diff-arrow"
	diffSpaceIcon uiIcon = "diff-space"
	diffFoldIcon  uiIcon = "diff-fold"

	findPreviousIcon  uiIcon = "find-previous"
	findNextIcon      uiIcon = "find-next"
	findSelectionIcon uiIcon = "find-selection"

	exclusionEditIcon uiIcon = "exclusion-edit"

	commitIcon    uiIcon = "commit"
	gitCommitIcon uiIcon = "git-commit"
	accountIcon   uiIcon = "account"
	githubIcon    uiIcon = "github"
	moreGitIcon   uiIcon = "more-git"
	syncGitIcon  uiIcon = "sync-git"
	publishIcon  uiIcon = "publish"
	worktreeIcon uiIcon = "worktree"
	subRepoIcon  uiIcon = "sub-repo"
	repoTagIcon  uiIcon = "repo-tag"
	gitDirtyIcon uiIcon = "git-dirty"
	repoIcon     uiIcon = "repo"
	headIcon     uiIcon = "head"
	remoteIcon   uiIcon = "remote"
	fetchIcon    uiIcon = "fetch"
	pullIcon     uiIcon = "pull"
	pushIcon     uiIcon = "push"
	stageIcon    uiIcon = "stage"
	unstageIcon  uiIcon = "unstage"
	discardIcon  uiIcon = "discard"
	gitTreeIcon  uiIcon = "git-tree"
	gitListIcon  uiIcon = "git-list"

	keyboardIcon  uiIcon = "keyboard"
	keyResetIcon  uiIcon = "key-reset"
	keyRecordIcon uiIcon = "key-record"

	historyRestoreIcon uiIcon = "history-restore"
	localSaveIcon      uiIcon = "local-save"

	hoverCopyIcon   uiIcon = "hover-copy"
	hoverCheckIcon  uiIcon = "hover-check"
	diagErrorIcon   uiIcon = "diag-error"
	diagWarningIcon uiIcon = "diag-warning"
	diagInfoIcon    uiIcon = "diag-info"
	diagUpIcon      uiIcon = "diag-up"
	lspStatusIcon   uiIcon = "lsp-status"

	outputFilterIcon uiIcon = "output-filter"
	clearOutputIcon  uiIcon = "clear-output"

	previewIcon uiIcon = "preview"

	videoPlayIcon   uiIcon = "video-play"
	videoPauseIcon  uiIcon = "video-pause"
	videoVolumeIcon uiIcon = "video-volume"
	videoMutedIcon  uiIcon = "video-muted"
	videoLoopIcon   uiIcon = "video-loop"

	methodIcon  uiIcon = "method"
	typeIcon    uiIcon = "type"
	fieldIcon   uiIcon = "field"
	headingIcon uiIcon = "heading"

	searchHistoryIcon   uiIcon = "search-history"
	clearResultsIcon    uiIcon = "clear-results"
	collapseResultsIcon uiIcon = "collapse-results"
	expandResultsIcon   uiIcon = "expand-results"
	searchMoreIcon      uiIcon = "search-more"
	searchExcludeIcon   uiIcon = "search-exclude"
	replaceAllIcon      uiIcon = "replace-all"
	replaceHitIcon      uiIcon = "replace-hit"
	regexSearchIcon     uiIcon = "regex-search"

	settingsIcon         uiIcon = "settings"
	openSettingsJSONIcon uiIcon = "open-settings-json"
	expandIcon           uiIcon = "expand"
	shrinkIcon   uiIcon = "shrink"
	filterIcon   uiIcon = "filter"

	newFileIcon   uiIcon = "new-file"
	newFolderIcon uiIcon = "new-folder"

	pinnedIcon      uiIcon = "pinned"
	navBackIcon     uiIcon = "nav-back"
	navForwardIcon  uiIcon = "nav-forward"
	mergeWindowIcon uiIcon = "merge-window"

	terminalIcon     uiIcon = "terminal"
	killTerminalIcon uiIcon = "kill-terminal"

	toastSuccessIcon uiIcon = "toast-success"
	bellIcon         uiIcon = "bell"
	bellDotIcon      uiIcon = "bell-dot"
	bellSlashIcon    uiIcon = "bell-slash"
	bellSlashDotIcon uiIcon = "bell-slash-dot"
)
