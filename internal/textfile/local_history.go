package textfile

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"sync"
	"time"

	"mte/internal/loc"
)

const (
	HistorySizeLimit = 1 << 20
	historyPerFile   = 20
	historyTotal     = 512
	historyBytes     = 64 << 20
	// Reserve the longest supported encoding name and newline in each
	// entry so pruning does not have to open or stat archived files.
	historyHeader = len(Windows1252) + 1
)

// HistoryEligible uses the last on-disk size, which may differ from the
// editor's UTF-8 length. As with Fingerprint, exclude concurrent saves.
func (f *File) HistoryEligible() bool { return f.size <= HistorySizeLimit }

// Version retains the original bytes, including an optional BOM and mixed
// line endings. A preview never needs to re-encode text to restore it.
type Version struct {
	path     string
	encoding Encoding
	data     text
}

func (v Version) Encoding() Encoding { return v.encoding }

func (v Version) Restore(f *File, previous *Version) error {
	if v.path == "" || f.path != v.path {
		return os.ErrInvalid
	}
	if !f.HistoryEligible() {
		return errors.New(loc.LocalHistoryLarge())
	}
	// replace reuses its input to recheck the on-disk version immediately
	// before publishing. Leave the preview immutable if that check fails.
	return f.replace(slices.Clone(v.data), v.encoding, false, previous)
}

// Entries refer to a single flat, bounded directory in the user's config.
// Keep paths out of filenames and list the metadata without opening files.
type HistoryEntry struct {
	Time               time.Time
	Size               int
	path, file, digest string
}

var historyName = regexp.MustCompile(`^([0-9]{19})-([a-f0-9]{64})-([a-f0-9]{64})-([0-9]{1,7})\.mte$`)

func historyKey(path string) string {
	return fmt.Sprintf("%x", sha256.Sum256([]byte(filepath.Clean(path))))
}

func (e HistoryEntry) Read() (Version, string, error) {
	b, err := ReadBytes(e.file)
	if err != nil {
		return Version{}, "", err
	}
	enc, raw, ok := bytes.Cut(b, []byte{'\n'})
	if !ok || len(raw) != e.Size || len(raw) > HistorySizeLimit || fmt.Sprintf("%x", sha256.Sum256(b)) != e.digest {
		return Version{}, "", errors.New(loc.LocalHistoryDamaged())
	}
	v := Version{path: e.path, encoding: Encoding(enc), data: raw}
	content, err := decode(raw, v.encoding)
	if err != nil {
		return Version{}, "", err
	}
	return v, content, nil
}

// ReadDir sorts by filename, so the timestamp prefix gives newest first
// when traversed backwards. Pruning only happens after publishing a save.
func LocalHistory(dir, path string) ([]HistoryEntry, error) {
	return historyEntries(dir, path, false)
}

func historyEntries(dir, path string, prune bool) ([]HistoryEntry, error) {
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
		if err != nil || size > HistorySizeLimit {
			continue
		}
		file := filepath.Join(dir, e.Name())
		if count >= historyTotal || total+size+historyHeader > historyBytes || m[2] == key && len(versions) >= historyPerFile {
			if prune {
				if err := os.Remove(file); err != nil && !os.IsNotExist(err) {
					return nil, err
				}
			}
			continue
		}
		count++
		total += size + historyHeader
		if m[2] == key {
			versions = append(versions, HistoryEntry{time.Unix(0, at), size, path, file, m[3]})
		}
	}
	return versions, nil
}

var archiveMu sync.Mutex

// Archive runs in the save worker, after the atomic replacement. An error
// here should be reported separately from a failed document save.
func (v Version) Archive(dir string) error {
	if v.path == "" || dir == "" {
		return nil
	}
	// Save As may have replaced a binary destination the editor never opened.
	if _, err := decode(v.data, v.encoding); err != nil {
		return nil
	}
	archiveMu.Lock()
	defer archiveMu.Unlock()
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	data := append([]byte(string(v.encoding)+"\n"), v.data...)
	name := fmt.Sprintf("%019d-%s-%x-%d.mte", time.Now().UnixNano(), historyKey(v.path), sha256.Sum256(data), len(v.data))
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
	if err := os.Rename(tmp.Name(), filepath.Join(dir, name)); err != nil {
		return err
	}
	_, err = historyEntries(dir, v.path, true)
	return err
}
