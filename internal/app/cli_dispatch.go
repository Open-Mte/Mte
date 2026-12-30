package app

import (
	"context"
	"os"
	"path/filepath"

	"mte/internal/pathutil"
)

type cliOpenTask struct {
	file      cliFileTarget
	diff      cliDiffTarget
	stdinFile string
	wait      *cliWaitSession
}

func (t cliOpenTask) cancelWait() {
	if t.wait != nil {
		t.wait.donePending()
	}
}

func (a *app) startInitialLaunch(restoreSession bool, tasks []cliOpenTask) {
	if restoreSession {
		a.resumeSession("")
		if len(tasks) > 0 {
			if a.sessionBusy() {
				a.session.queuedTasks = append(a.session.queuedTasks, tasks...)
			} else {
				a.openCLITasks(tasks)
			}
		}
		return
	}
	if len(tasks) > 0 {
		a.openCLITasks(tasks)
	}
}

func (a *app) openCLITasks(tasks []cliOpenTask) {
	if len(tasks) == 0 {
		return
	}
	if a.sessionBusy() {
		if !a.session.closing {
			a.session.queuedTasks = append(a.session.queuedTasks, tasks...)
		} else {
			for _, t := range tasks {
				t.cancelWait()
			}
		}
		return
	}
	var step func(int)
	step = func(i int) {
		if i >= len(tasks) {
			return
		}
		task := tasks[i]
		next := func() { step(i + 1) }

		switch {
		case task.stdinFile != "":
			a.openStdinFile(task.stdinFile, func(d *document) {
				if d != nil {
					task.wait.trackDoc(a, d)
				}
				task.wait.donePending()
				next()
			})
		case task.diff.left != "" && task.diff.right != "":
			a.openFileCompareWith(task.diff.left, task.diff.right, func(d *document) {
				if d != nil {
					task.wait.trackDoc(a, d)
				}
				task.wait.donePending()
				next()
			})
		case task.file.path != "":
			info, err := os.Stat(task.file.path)
			if err != nil {
				if os.IsNotExist(err) {
					a.history.relocate(task.file.path, "")
				}
				a.notifyError("", err.Error(), "")
				task.wait.donePending()
				next()
				return
			}
			if info.IsDir() {
				a.openPath(task.file.path)
				task.wait.trackWindow(a)
				task.wait.donePending()
				next()
				return
			}
			if a.isStandaloneFile(task.file.path) {
				a.history.remember(pathutil.Spelling(filepath.Clean(task.file.path)), false)
			}
			a.showFile(task.file.path, fileOpen{
				pos: filePosition{
					line:            task.file.line,
					characterColumn: task.file.col,
				},
				onReady: func(d *document) {
					if d != nil {
						task.wait.trackDoc(a, d)
					}
					task.wait.donePending()
					next()
				},
			})
		default:
			task.wait.donePending()
			next()
		}
	}
	step(0)
}

func (a *app) openStdinFile(path string, onReady func(*document)) {
	root := a.root.Peek()
	a.load(func(ctx context.Context) (*document, error) {
		data, err := readAndRemoveCLIStdinFile(path)
		if err != nil {
			return nil, err
		}
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return &document{path: string(data)}, nil
	}, func(payload *document, err error) {
		if root != a.root.Peek() {
			if onReady != nil {
				onReady(nil)
			}
			return
		}
		if err != nil {
			a.notifyError("", err.Error(), "")
			if onReady != nil {
				onReady(nil)
			}
			return
		}
		doc := a.newUntitledWithText(payload.path)
		if onReady != nil {
			onReady(doc)
		}
	})
}

func (m *windowManager) dispatchCLITasks(w *app, tasks []cliOpenTask) {
	if len(tasks) == 0 {
		return
	}
	if w == nil || m.runOnWindow == nil {
		for _, t := range tasks {
			t.cancelWait()
		}
		return
	}
	// If the window is already destroyed (real window mode), release wait handles.
	if w.win != nil && w.win.IsDestroyed() {
		for _, t := range tasks {
			t.cancelWait()
		}
		return
	}
	m.runOnWindow(w, func() {
		if w.canRunMenu(false) || w.sessionBusy() {
			w.openCLITasks(tasks)
			return
		}
		for _, t := range tasks {
			t.cancelWait()
		}
	})
}

func (h *openHistory) startWindowsFromRequest(req cliRequest) []windowLaunch {
	return h.startWindowsFromRequestWithRestore(req, true)
}

func (h *openHistory) startWindowsFromRequestWithRestore(req cliRequest, restoreLast bool) []windowLaunch {
	if req.hasContent() {
		var launches []windowLaunch
		findLaunch := func(root string) int {
			for i, l := range launches {
				if l.root != "" && pathutil.Same(l.root, root) {
					return i
				}
			}
			return -1
		}
		for _, target := range req.targets {
			p := target.path
			stat, err := os.Stat(p)
			if err != nil {
				launches = append(launches, windowLaunch{
					files:          []string{p},
					fileTargets:    []cliFileTarget{target},
					restoreSession: true,
				})
				continue
			}
			if stat.IsDir() {
				root := pathutil.Spelling(p)
				h.remember(root, true)
				if findLaunch(root) < 0 {
					launches = append(launches, windowLaunch{root: root, restoreSession: true})
				}
				continue
			}
			file := pathutil.Spelling(p)
			target.path = file
			matched := -1
			for i, l := range launches {
				if l.root != "" && pathInside(file, l.root) {
					if matched < 0 || len(l.root) > len(launches[matched].root) {
						matched = i
					}
				}
			}
			if matched >= 0 {
				launches[matched].files = append(launches[matched].files, file)
				launches[matched].fileTargets = append(launches[matched].fileTargets, target)
				continue
			}
			dir := pathutil.Spelling(filepath.Dir(file))
			if i := findLaunch(dir); i >= 0 {
				launches[i].files = append(launches[i].files, file)
				launches[i].fileTargets = append(launches[i].fileTargets, target)
				continue
			}
			launches = append(launches, windowLaunch{
				root:           dir,
				files:          []string{file},
				fileTargets:    []cliFileTarget{target},
				restoreSession: true,
			})
		}
		if len(req.diffs) > 0 || len(req.stdinFiles) > 0 {
			if len(launches) == 0 {
				launches = append(launches, windowLaunch{restoreSession: false})
			}
			last := len(launches) - 1
			launches[last].diffs = append(launches[last].diffs, req.diffs...)
			launches[last].stdinFiles = append(launches[last].stdinFiles, req.stdinFiles...)
		}
		return launches
	}
	if req.windowMode == cliWindowNew || !restoreLast {
		return []windowLaunch{{restoreSession: false}}
	}
	if len(h.windows) > 0 {
		var launches []windowLaunch
		restoredEmpty := false
		for _, root := range h.windows {
			if root == "" {
				launches = append(launches, windowLaunch{restoreSession: !restoredEmpty})
				restoredEmpty = true
				continue
			}
			if stat, err := os.Stat(root); err == nil && stat.IsDir() {
				launches = append(launches, windowLaunch{root: pathutil.Spelling(root), restoreSession: true})
			}
		}
		if len(launches) > 0 {
			return launches
		}
	}
	root, file := h.startPath(nil)
	var files []string
	var fileTargets []cliFileTarget
	if file != "" {
		files = []string{file}
		fileTargets = []cliFileTarget{{path: file}}
	}
	return []windowLaunch{{root: root, files: files, fileTargets: fileTargets, restoreSession: true}}
}

func (m *windowManager) openLaunch(launch windowLaunch, waitSess *cliWaitSession) *app {
	fileTargets := launch.fileTargets
	if len(fileTargets) == 0 && len(launch.files) > 0 {
		fileTargets = make([]cliFileTarget, len(launch.files))
		for i, f := range launch.files {
			fileTargets[i] = cliFileTarget{path: f}
		}
	}
	var tasks []cliOpenTask
	for _, ft := range fileTargets {
		waitSess.addPending()
		tasks = append(tasks, cliOpenTask{file: ft, wait: waitSess})
	}
	for _, d := range launch.diffs {
		waitSess.addPending()
		tasks = append(tasks, cliOpenTask{diff: d, wait: waitSess})
	}
	for _, sf := range launch.stdinFiles {
		waitSess.addPending()
		tasks = append(tasks, cliOpenTask{stdinFile: sf, wait: waitSess})
	}
	w := m.openWithTasks(launch.root, tasks, launch.restoreSession)
	if len(tasks) == 0 {
		waitSess.trackWindow(w)
	}
	return w
}

func (m *windowManager) handleCLIRequest(req cliRequest) {
	waitSess := m.wait.start(req.waitFile)
	defer waitSess.donePending()

	if m.focusApp != nil {
		m.focusApp()
	}

	if !req.hasContent() {
		if req.windowMode == cliWindowNew || m.active == nil {
			w := m.openNewWindow()
			waitSess.trackWindow(w)
		} else {
			m.focus(m.active)
			waitSess.trackWindow(m.active)
		}
		return
	}

	var dirPaths []string
	var fileTargets []cliFileTarget
	for _, target := range req.targets {
		info, err := os.Stat(target.path)
		if err == nil && info.IsDir() {
			dirPaths = append(dirPaths, pathutil.Spelling(filepath.Clean(target.path)))
			continue
		}
		fileTargets = append(fileTargets, target)
	}

	hasTabTasks := len(fileTargets) > 0 || len(req.diffs) > 0 || len(req.stdinFiles) > 0

	switch req.windowMode {
	case cliWindowReuse:
		target := m.active
		if target == nil {
			target = m.openNewWindow()
		}
		m.focus(target)
		if len(dirPaths) > 0 {
			firstDir := dirPaths[0]
			if existing := m.findByRoot(firstDir); existing != nil && existing != target {
				m.history.remember(existing.root.Peek(), true)
				m.focus(existing)
				target = existing
			} else {
				m.runOnWindow(target, func() {
					if target.canRunMenu(false) {
						target.openPath(firstDir)
					}
				})
			}
			for _, extraDir := range dirPaths[1:] {
				w := m.open(extraDir, nil, true)
				m.history.remember(w.root.Peek(), true)
				if !hasTabTasks {
					waitSess.trackWindow(w)
				}
			}
		}
		tasks := buildCLITasks(fileTargets, req.diffs, req.stdinFiles, waitSess)
		if len(tasks) > 0 {
			m.dispatchCLITasks(target, tasks)
		} else {
			waitSess.trackWindow(target)
		}

	case cliWindowNew:
		var openedDirWins []*app
		for _, dir := range dirPaths {
			w := m.open(dir, nil, true)
			m.history.remember(w.root.Peek(), true)
			openedDirWins = append(openedDirWins, w)
			if !hasTabTasks {
				waitSess.trackWindow(w)
			}
		}
		if !hasTabTasks {
			return
		}
		winTasks := make(map[*app][]cliOpenTask)
		var fallbackWin *app
		var fallbackTasks []cliOpenTask
		if len(openedDirWins) > 0 {
			fallbackWin = openedDirWins[len(openedDirWins)-1]
		}
		for _, ft := range fileTargets {
			var matched *app
			bestLen := -1
			for _, w := range openedDirWins {
				r := w.root.Peek()
				if r != "" && pathInside(ft.path, r) && len(r) > bestLen {
					matched = w
					bestLen = len(r)
				}
			}
			waitSess.addPending()
			task := cliOpenTask{file: ft, wait: waitSess}
			if matched != nil {
				winTasks[matched] = append(winTasks[matched], task)
			} else {
				fallbackTasks = append(fallbackTasks, task)
			}
		}
		for _, diff := range req.diffs {
			waitSess.addPending()
			fallbackTasks = append(fallbackTasks, cliOpenTask{diff: diff, wait: waitSess})
		}
		for _, sf := range req.stdinFiles {
			waitSess.addPending()
			fallbackTasks = append(fallbackTasks, cliOpenTask{stdinFile: sf, wait: waitSess})
		}
		for w, tasks := range winTasks {
			m.focus(w)
			m.dispatchCLITasks(w, tasks)
		}
		if len(fallbackTasks) > 0 {
			if fallbackWin == nil {
				// Always open a fresh window when -n is explicitly requested.
				root := ""
				if len(req.diffs) == 0 && len(req.stdinFiles) == 0 && len(fileTargets) > 0 {
					if info, err := os.Stat(fileTargets[0].path); err == nil && !info.IsDir() {
						dir := pathutil.Spelling(filepath.Dir(fileTargets[0].path))
						if m.findByRoot(dir) == nil {
							root = dir
						}
					}
				}
				fallbackWin = m.openWithTasks(root, fallbackTasks, root != "")
				if root != "" {
					m.history.remember(fallbackWin.root.Peek(), true)
				}
			} else {
				m.focus(fallbackWin)
				m.dispatchCLITasks(fallbackWin, fallbackTasks)
			}
		}

	default:
		var lastDirWin *app
		for _, dir := range dirPaths {
			w := m.openExternalDir(dir)
			lastDirWin = w
			if !hasTabTasks {
				waitSess.trackWindow(w)
			}
		}
		if !hasTabTasks {
			return
		}
		var order []*app
		winTasks := make(map[*app][]cliOpenTask)
		addToWin := func(w *app, task cliOpenTask) {
			if _, ok := winTasks[w]; !ok {
				order = append(order, w)
			}
			winTasks[w] = append(winTasks[w], task)
		}

		var createdDefaultWin *app
		for _, ft := range fileTargets {
			waitSess.addPending()
			task := cliOpenTask{file: ft, wait: waitSess}
			if owner := m.findContaining(ft.path); owner != nil {
				addToWin(owner, task)
				continue
			}
			if lastDirWin != nil {
				addToWin(lastDirWin, task)
				continue
			}
			if m.active != nil {
				addToWin(m.active, task)
				continue
			}
			if createdDefaultWin == nil {
				root := ""
				if info, err := os.Stat(ft.path); err == nil && !info.IsDir() {
					root = pathutil.Spelling(filepath.Dir(ft.path))
				}
				createdDefaultWin = m.open(root, nil, root != "")
				if root != "" {
					m.history.remember(createdDefaultWin.root.Peek(), true)
				}
			}
			addToWin(createdDefaultWin, task)
		}
		if len(req.diffs) > 0 || len(req.stdinFiles) > 0 {
			target := lastDirWin
			if target == nil {
				target = m.active
			}
			if target == nil {
				target = createdDefaultWin
			}
			if target == nil {
				target = m.openNewWindow()
				createdDefaultWin = target
			}
			for _, diff := range req.diffs {
				waitSess.addPending()
				addToWin(target, cliOpenTask{diff: diff, wait: waitSess})
			}
			for _, sf := range req.stdinFiles {
				waitSess.addPending()
				addToWin(target, cliOpenTask{stdinFile: sf, wait: waitSess})
			}
		}
		for _, w := range order {
			m.focus(w)
			m.dispatchCLITasks(w, winTasks[w])
		}
	}
}

func (m *windowManager) openExternalDir(dir string) *app {
	if existing := m.findByRoot(dir); existing != nil {
		m.history.remember(existing.root.Peek(), true)
		m.focus(existing)
		return existing
	}
	if m.active != nil && m.active.isEmptyReusable() {
		target := m.active
		m.focus(target)
		m.runOnWindow(target, func() {
			if target.canRunMenu(false) {
				target.openPath(dir)
			}
		})
		return target
	}
	w := m.open(dir, nil, true)
	m.history.remember(w.root.Peek(), true)
	return w
}

func buildCLITasks(files []cliFileTarget, diffs []cliDiffTarget, stdinFiles []string, waitSess *cliWaitSession) []cliOpenTask {
	tasks := make([]cliOpenTask, 0, len(files)+len(diffs)+len(stdinFiles))
	for _, ft := range files {
		waitSess.addPending()
		tasks = append(tasks, cliOpenTask{file: ft, wait: waitSess})
	}
	for _, d := range diffs {
		waitSess.addPending()
		tasks = append(tasks, cliOpenTask{diff: d, wait: waitSess})
	}
	for _, sf := range stdinFiles {
		waitSess.addPending()
		tasks = append(tasks, cliOpenTask{stdinFile: sf, wait: waitSess})
	}
	return tasks
}
