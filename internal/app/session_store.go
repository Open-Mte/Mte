package app

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/egoist/mygo/ui/editor"

	"mte/internal/osutil"
	"mte/internal/settings"
	"mte/internal/textfile"
)

// Sessions live beside settings, never in the repository. A single atomic
// replacement commits the layout and every dirty buffer together.
type workspaceSession struct {
	Version int
	Root    string
	Files   []sessionFile
	Layout  *sessionLayout
}

type sessionFile struct {
	Path             string
	Untitled, Image  bool
	Encoding         textfile.Encoding
	Language, Ending string
	Baseline         [32]byte
	// A pointer distinguishes deleting all text from a clean file.
	Draft   *string `json:",omitempty"`
	pending *editor.Snapshot
}

type sessionLayout struct {
	First, Second *sessionLayout
	Stacked       bool
	Percent       float32
	Active        bool
	Index         int
	Tabs          []sessionTab
}

type sessionTab struct {
	File                      int
	PanelView                 string `json:",omitempty"`
	Pinned, Preview, Rendered bool
	Selections                []editor.Selection
	ScrollX                   float32
	ScrollY                   float64
}

func sessionPath(store settings.Store, root string) string {
	return filepath.Join(store.Dir, "sessions", fmt.Sprintf("%x.json", sha256.Sum256([]byte(root))))
}

// Reject an oversized snapshot before closing the window, never on the
// next launch after telling the user it was safe to exit.
const maxSessionBytes = 128 << 20

func (s *workspaceSession) exceedsLimit() bool {
	total := 0
	for i := range s.Files {
		if f := &s.Files[i]; f.pending != nil {
			total += f.pending.Len()
			if total > maxSessionBytes {
				return true
			}
		}
	}
	return false
}

func (s *workspaceSession) write(store settings.Store) error {
	path := sessionPath(store, s.Root)
	if len(s.Files) == 0 && s.Layout == nil {
		if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
		return nil
	}
	size := 0
	for i := range s.Files {
		f := &s.Files[i]
		if f.pending == nil {
			continue
		}
		size += f.pending.Len()
		if size > maxSessionBytes {
			return fmt.Errorf("session > %d MiB", maxSessionBytes>>20)
		}
		var b strings.Builder
		b.Grow(f.pending.Len())
		if _, err := f.pending.WriteTo(&b); err != nil {
			return err
		}
		text := b.String()
		f.Draft = &text
		f.pending = nil
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	out, err := os.CreateTemp(dir, ".session-*")
	if err != nil {
		return err
	}
	defer os.Remove(out.Name())
	enc := json.NewEncoder(out)
	enc.SetEscapeHTML(false)
	if err = enc.Encode(s); err == nil {
		var n int64
		n, err = out.Seek(0, io.SeekCurrent)
		if err == nil && n > maxSessionBytes {
			err = fmt.Errorf("session > %d MiB", maxSessionBytes>>20)
		}
	}
	if err == nil {
		err = out.Sync()
	}
	if e := out.Close(); err == nil {
		err = e
	}
	if err != nil {
		return err
	}
	return osutil.ReplaceFile(out.Name(), path)
}

func readSession(store settings.Store, root string) (*workspaceSession, error) {
	file, err := os.Open(sessionPath(store, root))
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, maxSessionBytes+1))
	if err != nil {
		return nil, err
	}
	if len(data) > maxSessionBytes {
		return nil, os.ErrInvalid
	}
	var s workspaceSession
	if err = json.Unmarshal(data, &s); err != nil {
		return nil, err
	}
	if s.Version != 1 || s.Root != root || s.Layout == nil {
		return nil, os.ErrInvalid
	}
	for _, f := range s.Files {
		if f.Path == "" || (f.Untitled && (filepath.Base(f.Path) != f.Path || f.Image)) ||
			(!f.Untitled && !filepath.IsAbs(f.Path)) ||
			(!f.Image && !slices.Contains(textfile.Encodings, f.Encoding)) {
			return nil, os.ErrInvalid
		}
	}
	seen := make([]bool, len(s.Files))
	var valid func(*sessionLayout) bool
	valid = func(l *sessionLayout) bool {
		if l == nil {
			return false
		}
		if l.First != nil || l.Second != nil {
			return l.Percent > 0 && l.Percent < 100 && valid(l.First) && valid(l.Second)
		}
		for _, t := range l.Tabs {
			if t.PanelView != "" {
				if t.File != -1 {
					return false
				}
				continue
			}
			if t.File < 0 || t.File >= len(s.Files) {
				return false
			}
			seen[t.File] = true
		}
		return true
	}
	if !valid(s.Layout) || slices.Contains(seen, false) {
		return nil, os.ErrInvalid
	}
	return &s, nil
}
