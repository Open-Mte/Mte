package textfile

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"sync"
	"time"

	"mte/internal/loc"
	"mte/internal/osutil"
	"mte/internal/workspace"
)

const (
	HistorySizeLimit = 256 << 10
	historyPerFile   = 50
	historyTotal     = 512
	historyBytes     = 64 << 20
)

// HistoryCapture is owned by a single save worker. A nil capture keeps
// history disabled without retaining either copy of the document.
type HistoryCapture struct {
	MaxSize, MaxEntries int
	MergeWindow         time.Duration
	before, after       Version
}

// HistoryEligible uses the last on-disk size, which can differ from the
// editor's UTF-8 length. As with Fingerprint, exclude concurrent saves.
func (f *File) HistoryEligible(limit int) bool { return f.size <= int64(limit) }

// Version retains the original bytes, including an optional BOM and mixed
// line endings. A preview never needs to re-encode text to restore it.
type Version struct {
	path     string
	encoding Encoding
	data     []byte
}

func (v Version) Encoding() Encoding { return v.encoding }

func (v Version) Restore(f *File, previous *Version) error {
	history := &HistoryCapture{MaxSize: HistorySizeLimit}
	err := v.RestoreWithHistory(f, history)
	if err == nil && previous != nil {
		*previous = history.before
	}
	return err
}

func (v Version) RestoreWithHistory(f *File, history *HistoryCapture) error {
	if v.path == "" || f.path != v.path || history == nil {
		return os.ErrInvalid
	}
	if !f.HistoryEligible(history.MaxSize) {
		return errors.New(loc.LocalHistoryLarge())
	}
	return f.replace(v.encoding, false, history, func(w io.Writer) error {
		_, err := w.Write(v.data)
		return err
	})
}

// HistoryEntry refers to the private, bounded directory. The filename
// contains only hashes and metadata. An older archive is still accessible
// by opening the original path, but contains no recoverable path itself.
type HistoryEntry struct {
	Time                     time.Time
	Size                     int
	path, file, digest, kind string
}

var historyName = regexp.MustCompile(`^([0-9]{19})-([a-f0-9]{64})-([a-f0-9]{64})-([0-9]{1,7})(?:-(prior|save|format|restore))?\.mte$`)

func historyKey(path string) string {
	return fmt.Sprintf("%x", sha256.Sum256([]byte(filepath.Clean(path))))
}

func (e HistoryEntry) version() (Version, error) {
	b, err := ReadBytes(e.file)
	if err != nil {
		return Version{}, err
	}
	enc, raw, ok := bytes.Cut(b, []byte{'\n'})
	path := e.path
	if ok && e.kind != "" {
		var p []byte
		p, raw, ok = bytes.Cut(raw, []byte{0})
		path = string(p)
		ok = ok && (e.path == "" || path == e.path) && filepath.IsAbs(path) && filepath.Clean(path) == path
	}
	if !ok || len(raw) != e.Size || fmt.Sprintf("%x", sha256.Sum256(b)) != e.digest {
		return Version{}, errors.New(loc.LocalHistoryDamaged())
	}
	return Version{path: path, encoding: Encoding(enc), data: raw}, nil
}

func (e HistoryEntry) Read() (Version, string, error) {
	v, err := e.version()
	if err != nil {
		return Version{}, "", err
	}
	content, err := decode(v.data, v.encoding)
	if err != nil {
		return Version{}, "", err
	}
	return v, content, nil
}

// LocalHistory is the previous-versions dialog. The Timeline also shows
// the most recent save, which can be recovered after a deletion.
func LocalHistory(dir, path string) ([]HistoryEntry, error) {
	items, err := TimelineHistory(dir, path)
	if len(items) > 0 && items[0].kind != "" && items[0].kind != "prior" {
		items = items[1:]
	}
	return items, err
}

func TimelineHistory(dir, path string) ([]HistoryEntry, error) {
	return historyEntries(dir, path, 0)
}

// HistoryFiles only runs on explicit request. Verify each archived path
// before listing it, and never offer files from a different workspace.
func HistoryFiles(ctx context.Context, dir, root string) ([]string, error) {
	items, err := historyEntries(dir, "", 0)
	if err != nil {
		return nil, err
	}
	var paths []string
	seen := make(map[string]bool)
	for _, e := range items {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if e.kind == "" {
			continue
		}
		key := historyName.FindStringSubmatch(filepath.Base(e.file))[2]
		if seen[key] {
			continue
		}
		v, err := e.version()
		if err != nil || historyKey(v.path) != key {
			continue
		}
		seen[key] = true
		rel, err := filepath.Rel(root, v.path)
		if err == nil && filepath.IsLocal(rel) && rel != "." {
			paths = append(paths, v.path)
		}
	}
	return paths, nil
}

// ReadDir sorts by filename. Read newest first and prune only after a
// successful save, keeping the application's total bounded across projects.
func historyEntries(dir, path string, pruneLimit int) ([]HistoryEntry, error) {
	entries, err := os.ReadDir(dir)
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	key := historyKey(path)
	var versions []HistoryEntry
	var count, total int
	for _, e := range slices.Backward(entries) {
		if !e.Type().IsRegular() {
			continue
		}
		m := historyName.FindStringSubmatch(e.Name())
		if m == nil {
			continue
		}
		at, err := strconv.ParseInt(m[1], 10, 64)
		size, _ := strconv.Atoi(m[4])
		if err != nil || size > maxBytes {
			continue
		}
		file := filepath.Join(dir, e.Name())
		// Only pruning needs actual metadata sizes, including path headers.
		if pruneLimit > 0 {
			info, err := e.Info()
			if os.IsNotExist(err) {
				continue
			}
			if err != nil {
				return nil, err
			}
			if count >= historyTotal || int64(total)+info.Size() > historyBytes || m[2] == key && len(versions) >= pruneLimit {
				if err := os.Remove(file); err != nil && !os.IsNotExist(err) {
					return nil, err
				}
				continue
			}
			total += int(info.Size())
		}
		count++
		if count > historyTotal {
			break
		}
		if path == "" || m[2] == key {
			versions = append(versions, HistoryEntry{time.Unix(0, at), size, path, file, m[3], m[5]})
		}
	}
	return versions, nil
}

var archiveMu sync.Mutex

func (v Version) Archive(dir string) error {
	return (&HistoryCapture{before: v, MaxEntries: historyPerFile}).Archive(dir, false)
}

// Archive records the last saved file, not just the version it replaced.
// Retain the pre-edit baseline on first save and after external changes.
// Only coalesce consecutive ordinary saves of the same file and encoding.
func (h *HistoryCapture) Archive(dir string, restored bool) error {
	if h == nil || dir == "" || h.MaxEntries < 1 {
		return nil
	}
	path := h.before.path
	if h.after.path != "" {
		path = h.after.path
	}
	if path == "" {
		return nil
	}
	archiveMu.Lock()
	defer archiveMu.Unlock()
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	entries, err := TimelineHistory(dir, path)
	if err != nil {
		return err
	}
	now := time.Now()
	matches := false
	var last HistoryEntry
	if len(entries) > 0 {
		last = entries[0]
		v, err := last.version()
		matches = err == nil && h.before.path != "" && v.encoding == h.before.encoding && bytes.Equal(v.data, h.before.data)
		if err == nil && h.after.path != "" && h.before.path == "" && v.encoding == h.after.encoding && bytes.Equal(v.data, h.after.data) {
			return nil
		}
	}
	if !matches && h.before.path != "" {
		// Save As may have replaced a binary destination the editor never opened.
		if _, err := decode(h.before.data, h.before.encoding); err == nil {
			if err := h.before.publish(dir, "prior", now.Add(-time.Nanosecond)); err != nil {
				return err
			}
		}
	}
	if h.after.path != "" {
		kind := "save"
		if restored {
			kind = "restore"
		} else if h.before.path != "" && h.before.encoding != h.after.encoding {
			kind = "format"
		}
		if err := h.after.publish(dir, kind, now); err != nil {
			return err
		}
		if matches && kind == "save" && last.kind == "save" && !last.Time.After(now) && now.Sub(last.Time) < h.MergeWindow {
			if err := os.Remove(last.file); err != nil && !os.IsNotExist(err) {
				return err
			}
		}
	}
	_, err = historyEntries(dir, path, h.MaxEntries)
	return err
}

func (v Version) publish(dir, kind string, at time.Time) error {
	data := append([]byte(string(v.encoding)+"\n"+v.path+"\x00"), v.data...)
	name := fmt.Sprintf("%019d-%s-%x-%d-%s.mte", at.UnixNano(), historyKey(v.path), sha256.Sum256(data), len(v.data), kind)
	tmp, err := os.CreateTemp(dir, ".version-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	_, err = tmp.Write(data)
	if closeErr := tmp.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	return osutil.ReplaceFile(tmp.Name(), filepath.Join(dir, name))
}

// RestoreDeleted uses only the verified path encoded with this version.
// The workspace operation validates every directory and publishes atomically.
func (v Version) RestoreDeleted(root string) error {
	rel, err := filepath.Rel(root, v.path)
	if err != nil || !filepath.IsLocal(rel) || rel == "." {
		return os.ErrInvalid
	}
	return workspace.RestoreMissing(root, rel, v.data)
}

func (e HistoryEntry) Label() string {
	switch e.kind {
	case "save", "format":
		return loc.HistorySaved()
	case "restore":
		return loc.HistoryRestored()
	default:
		return loc.HistoryBefore()
	}
}
