package app

import (
	"os"
	"sync"
)

// waitTracker coordinates `mte --wait` requests with open tabs and windows.
// When every document and window tracked by a wait session has closed (or the
// application quits), its sentinel file is removed so the waiting CLI exits.
type waitTracker struct {
	mu       sync.Mutex
	sessions map[*cliWaitSession]struct{}
}

type cliWaitSession struct {
	tracker  *waitTracker
	file     string
	pending  int
	docs     map[*document]*app
	windows  map[*app]struct{}
	released bool
}

func newWaitTracker() *waitTracker {
	return &waitTracker{
		sessions: make(map[*cliWaitSession]struct{}),
	}
}

func (t *waitTracker) start(waitFile string) *cliWaitSession {
	if t == nil || waitFile == "" {
		return nil
	}
	// Claim the sentinel file with our PID so the CLI process knows the main
	// instance owns this wait session and can detect crashes.
	validPath, err := claimCLIWaitFile(waitFile, os.Getpid())
	if err != nil {
		return nil
	}

	s := &cliWaitSession{
		tracker: t,
		file:    validPath,
		pending: 1, // held until the caller finishes registering all targets
		docs:    make(map[*document]*app),
		windows: make(map[*app]struct{}),
	}
	t.mu.Lock()
	t.sessions[s] = struct{}{}
	t.mu.Unlock()
	return s
}

func (s *cliWaitSession) addPending() {
	if s == nil {
		return
	}
	s.tracker.mu.Lock()
	if !s.released {
		s.pending++
	}
	s.tracker.mu.Unlock()
}

func (s *cliWaitSession) donePending() {
	if s == nil {
		return
	}
	s.tracker.mu.Lock()
	var removeFile string
	if !s.released {
		if s.pending > 0 {
			s.pending--
		}
		removeFile = s.checkReleaseLocked()
	}
	s.tracker.mu.Unlock()
	if removeFile != "" {
		_ = removeCLITempFile(removeFile, cliTempWait)
	}
}

func (s *cliWaitSession) trackDoc(a *app, d *document) {
	if s == nil || d == nil {
		return
	}
	s.tracker.mu.Lock()
	if !s.released {
		s.docs[d] = a
	}
	s.tracker.mu.Unlock()
}

func (s *cliWaitSession) trackWindow(a *app) {
	if s == nil || a == nil {
		return
	}
	s.tracker.mu.Lock()
	if !s.released {
		s.windows[a] = struct{}{}
	}
	s.tracker.mu.Unlock()
}

func (s *cliWaitSession) checkReleaseLocked() string {
	if s.released || s.pending > 0 || len(s.docs) > 0 || len(s.windows) > 0 {
		return ""
	}
	s.released = true
	delete(s.tracker.sessions, s)
	return s.file
}

func (t *waitTracker) onDocClosed(a *app, d *document) {
	if t == nil || d == nil {
		return
	}
	var removeFiles []string
	t.mu.Lock()
	for s := range t.sessions {
		changed := false
		if owner, ok := s.docs[d]; ok && (owner == nil || owner == a) {
			delete(s.docs, d)
			changed = true
		} else if d.textModel != nil {
			// A tracked document may have been split into multiple views;
			// release once the last view sharing that textModel closes.
			for tracked, owner := range s.docs {
				if (owner == nil || owner == a) && tracked.textModel == d.textModel {
					if a == nil || len(a.tabs.viewsOf(tracked)) == 0 {
						delete(s.docs, tracked)
						changed = true
					}
				}
			}
		}
		if changed {
			if f := s.checkReleaseLocked(); f != "" {
				removeFiles = append(removeFiles, f)
			}
		}
	}
	t.mu.Unlock()
	for _, f := range removeFiles {
		_ = removeCLITempFile(f, cliTempWait)
	}
}

func (t *waitTracker) onWindowClosed(a *app) {
	if t == nil || a == nil {
		return
	}
	var removeFiles []string
	t.mu.Lock()
	for s := range t.sessions {
		changed := false
		if _, ok := s.windows[a]; ok {
			delete(s.windows, a)
			changed = true
		}
		for tracked, owner := range s.docs {
			if owner == a {
				delete(s.docs, tracked)
				changed = true
			}
		}
		if changed {
			if f := s.checkReleaseLocked(); f != "" {
				removeFiles = append(removeFiles, f)
			}
		}
	}
	t.mu.Unlock()
	for _, f := range removeFiles {
		_ = removeCLITempFile(f, cliTempWait)
	}
}

func (t *waitTracker) releaseAll() {
	if t == nil {
		return
	}
	t.mu.Lock()
	files := make([]string, 0, len(t.sessions))
	for s := range t.sessions {
		s.released = true
		files = append(files, s.file)
	}
	clear(t.sessions)
	t.mu.Unlock()
	for _, f := range files {
		_ = removeCLITempFile(f, cliTempWait)
	}
}
