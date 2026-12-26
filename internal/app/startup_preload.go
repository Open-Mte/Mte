package app

import (
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/egoist/mygo/ui/editor"

	"mte/internal/gitview"
	"mte/internal/pathutil"
	"mte/internal/settings"
	"mte/internal/textfile"
)

const (
	maxBootPreloadFiles     = 2
	maxBootPreloadHeadBytes = 256
)

type bootFilePreload struct {
	path      string
	preferred textfile.Encoding
	done      chan struct{}
	head      string // first-line prefix for shebang detection only
	file      *textfile.File
	buffer    *editor.Buffer
	err       error
}

func firstLinePrefix(text string) string {
	if len(text) > maxBootPreloadHeadBytes {
		text = text[:maxBootPreloadHeadBytes]
	}
	if i := strings.IndexByte(text, '\n'); i >= 0 {
		text = text[:i]
	}
	return strings.Clone(text)
}

type bootSessionPreload struct {
	root     string
	maybeGit bool
	snapshot *workspaceSession
	err      error
}

type bootPreload struct {
	mu      sync.Mutex
	ready   chan struct{} // closed once CLI path discovery & goroutine spawns finish
	waitAll sync.WaitGroup

	sessionDone chan struct{}
	session     *bootSessionPreload

	files []*bootFilePreload
}

// startBootPreload overlaps initial CLI file reading, buffer building, and
// session metadata lookup with macOS/desktop AppKit and NSWindow startup.
func startBootPreload(store settings.Store, args []string, preferred textfile.Encoding) *bootPreload {
	req, _ := parseCLIArgs(args, "")
	if len(req.targets) == 0 {
		return nil
	}
	paths := make([]string, len(req.targets))
	for i, t := range req.targets {
		paths[i] = t.path
	}
	bp := &bootPreload{
		ready:       make(chan struct{}),
		sessionDone: make(chan struct{}),
	}
	bp.waitAll.Add(1)
	go func() {
		defer bp.waitAll.Done()

		var sessionRoot string
		var filePaths []string
		for _, p := range paths {
			stat, err := os.Stat(p)
			if err != nil {
				continue
			}
			if stat.IsDir() {
				if sessionRoot == "" {
					sessionRoot = pathutil.Spelling(p)
				}
				continue
			}
			spelled := pathutil.Spelling(p)
			if sessionRoot == "" {
				sessionRoot = pathutil.Spelling(filepath.Dir(spelled))
			}
			if len(filePaths) < maxBootPreloadFiles && !isNonTextPreviewable(spelled) {
				filePaths = append(filePaths, spelled)
			}
		}

		var filePreloads []*bootFilePreload
		for _, fp := range filePaths {
			item := &bootFilePreload{
				path:      fp,
				preferred: preferred,
				done:      make(chan struct{}),
			}
			filePreloads = append(filePreloads, item)
			bp.waitAll.Add(1)
			go func(it *bootFilePreload) {
				defer bp.waitAll.Done()
				defer close(it.done)
				text, f, err := textfile.OpenPreferred(it.path, "", it.preferred)
				if err != nil {
					it.err = err
					return
				}
				it.head = firstLinePrefix(text)
				it.file = f
				it.buffer = editor.NewBuffer(text)
			}(item)
		}

		bp.mu.Lock()
		bp.files = filePreloads
		bp.mu.Unlock()
		close(bp.ready)

		defer close(bp.sessionDone)
		if sessionRoot == "" || store.Dir == "" {
			return
		}
		maybeGit := gitview.MaybeRepository(sessionRoot)
		snapshot, err := readSession(store, sessionRoot)
		bp.mu.Lock()
		bp.session = &bootSessionPreload{
			root:     sessionRoot,
			maybeGit: maybeGit,
			snapshot: snapshot,
			err:      err,
		}
		bp.mu.Unlock()
	}()
	return bp
}

func (bp *bootPreload) wait() {
	if bp == nil {
		return
	}
	bp.waitAll.Wait()
}

// tryTakeReadySession returns the preloaded session result without blocking
// when it has already finished for root.
func (bp *bootPreload) tryTakeReadySession(root string) (*bootSessionPreload, bool) {
	if bp == nil {
		return nil, false
	}
	select {
	case <-bp.sessionDone:
	default:
		return nil, false
	}
	bp.mu.Lock()
	defer bp.mu.Unlock()
	if bp.session == nil || !pathutil.Same(bp.session.root, root) {
		return nil, false
	}
	res := bp.session
	bp.session = nil
	return res, true
}

// takeFile returns a matching preloaded CLI file (consuming it once). When
// onlyIfReady is true, it returns nil if the background load is still running.
func (bp *bootPreload) takeFile(path string, preferred textfile.Encoding, onlyIfReady bool) *bootFilePreload {
	if bp == nil {
		return nil
	}
	if onlyIfReady {
		select {
		case <-bp.ready:
		default:
			return nil
		}
	} else {
		<-bp.ready
	}
	clean := filepath.Clean(path)
	bp.mu.Lock()
	defer bp.mu.Unlock()
	for i, it := range bp.files {
		if it == nil || it.preferred != preferred || !pathutil.Same(it.path, clean) {
			continue
		}
		if onlyIfReady {
			select {
			case <-it.done:
			default:
				return nil
			}
		}
		bp.files[i] = nil
		return it
	}
	return nil
}
