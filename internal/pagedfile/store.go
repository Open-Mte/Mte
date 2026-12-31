package pagedfile

import (
	"container/list"
	"crypto/sha256"
	"errors"
	"io"
	"os"
	"sync"

	"mte/internal/osutil"
)

const (
	// DefaultPageSize is the default LRU page size (64 KiB).
	DefaultPageSize = 64 << 10
	// DefaultMaxPages is the default LRU capacity (256 pages = 16 MiB).
	DefaultMaxPages = 256
	// fingerprintSampleBytes is the prefix/suffix sample size used to verify
	// whether a file was purely appended to versus rewritten in place.
	fingerprintSampleBytes = 4 << 10
)

var (
	// ErrClosed is returned when reading from a closed Store.
	ErrClosed = errors.New("pagedfile: store is closed")
	// ErrNegativeOffset is returned when an offset or length is negative.
	ErrNegativeOffset = errors.New("pagedfile: negative offset")
	// ErrExternalModified is returned by SaveAtomic when the target file changed on disk.
	ErrExternalModified = errors.New("pagedfile: file modified externally")
)

// Options configures a paged Store.
type Options struct {
	PageSize int // Bytes per cached page (defaults to DefaultPageSize).
	MaxPages int // Maximum number of pages kept in the LRU (defaults to DefaultMaxPages).
}

func (o Options) normalized() (pageSize, maxPages int) {
	pageSize = o.PageSize
	if pageSize <= 0 {
		pageSize = DefaultPageSize
	}
	maxPages = o.MaxPages
	if maxPages <= 0 {
		maxPages = DefaultMaxPages
	}
	return pageSize, maxPages
}

// ChangeKind classifies how a backing file changed on disk compared to a
// previously recorded Fingerprint.
type ChangeKind uint8

const (
	ChangeNone     ChangeKind = iota // Unchanged on disk.
	ChangeGrown                      // Purely appended at EOF (existing prefix & previous tail unchanged).
	ChangeReplaced                   // Truncated, rewritten in place, or replaced.
)

// Fingerprint captures size, modification time, and head/tail content hashes
// for fast external-change and pure-append detection.
type Fingerprint struct {
	Size        int64
	ModTimeNano int64
	HeadHash    [sha256.Size]byte
	TailHash    [sha256.Size]byte
	Valid       bool
}

// StoreStats reports runtime cache metrics for diagnostics and testing.
type StoreStats struct {
	PageSize    int
	MaxPages    int
	PagesCached int
	Hits        uint64
	Misses      uint64
	Evictions   uint64
}

type cachePage struct {
	index int64
	data  []byte // slice of backing page buffer [:n]
	buf   []byte // full capacity pageSize buffer for reuse
}

// ByteSource is the format-agnostic random-access byte interface shared by
// read-only Stores, editable PieceTables, and unified Documents.
type ByteSource interface {
	io.ReaderAt
	ReadRawAt(p []byte, off int64) (int, error)
	Size() int64
	PageSize() int
}

// Store provides random-access reading backed by os.File.ReadAt (or any
// io.ReaderAt) with a bounded fixed-page LRU cache.
//
// Viewport rendering calls ReadAt / Slice to benefit from the hot 64 KiB LRU;
// sequential background tasks (indexing, full-file search, streaming save)
// call ReadRawAt to bypass the LRU and avoid cache pollution.
type Store struct {
	path     string
	file     *os.File
	reader   io.ReaderAt
	pageSize int
	maxPages int

	mu          sync.Mutex
	size        int64
	fileInfo    os.FileInfo
	fingerprint Fingerprint
	generation  uint64 // Incremented on cache invalidation, RefreshSize, or SaveAndReopen.
	closed      bool

	items     map[int64]*list.Element
	evictList *list.List
	freeBufs  [][]byte

	hits      uint64
	misses    uint64
	evictions uint64
}

// Open opens path for paged reading using os.File.ReadAt and a bounded LRU cache.
func Open(path string, opts Options) (*Store, error) {
	f, err := osutil.OpenReadShared(path)
	if err != nil {
		return nil, err
	}
	info, err := f.Stat()
	if err != nil {
		_ = f.Close()
		return nil, err
	}
	if info.IsDir() {
		_ = f.Close()
		return nil, &os.PathError{Op: "open", Path: path, Err: errors.New("is a directory")}
	}
	fp, err := computeFingerprint(f, info.Size(), info.ModTime().UnixNano())
	if err != nil {
		_ = f.Close()
		return nil, err
	}
	pageSize, maxPages := opts.normalized()
	return &Store{
		path:        path,
		file:        f,
		reader:      f,
		pageSize:    pageSize,
		maxPages:    maxPages,
		size:        info.Size(),
		fileInfo:    info,
		fingerprint: fp,
		items:       make(map[int64]*list.Element, min(maxPages, 64)),
		evictList:   list.New(),
	}, nil
}

// OpenReaderAt wraps an arbitrary io.ReaderAt of known byte size in a paged Store.
func OpenReaderAt(r io.ReaderAt, size int64, opts Options) (*Store, error) {
	if r == nil {
		return nil, errors.New("pagedfile: nil ReaderAt")
	}
	if size < 0 {
		return nil, ErrNegativeOffset
	}
	pageSize, maxPages := opts.normalized()
	fp, err := computeFingerprint(r, size, 0)
	if err != nil {
		return nil, err
	}
	return &Store{
		reader:      r,
		pageSize:    pageSize,
		maxPages:    maxPages,
		size:        size,
		fingerprint: fp,
		items:       make(map[int64]*list.Element, min(maxPages, 64)),
		evictList:   list.New(),
	}, nil
}

// Path returns the filesystem path for file-backed stores, or "" for ReaderAt stores.
func (s *Store) Path() string { return s.path }

// PageSize returns the configured page size in bytes.
func (s *Store) PageSize() int { return s.pageSize }

// Size returns the current logical byte length of the backing file.
func (s *Store) Size() int64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.size
}

// Fingerprint returns the store's currently recorded file fingerprint.
func (s *Store) Fingerprint() Fingerprint {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.fingerprint
}

// Stats returns a snapshot of cache hits, misses, evictions, and cached pages.
func (s *Store) Stats() StoreStats {
	s.mu.Lock()
	defer s.mu.Unlock()
	return StoreStats{
		PageSize:    s.pageSize,
		MaxPages:    s.maxPages,
		PagesCached: s.evictList.Len(),
		Hits:        s.hits,
		Misses:      s.misses,
		Evictions:   s.evictions,
	}
}

// Close closes the underlying os.File (if file-backed) and releases cached pages.
func (s *Store) Close() error {
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return nil
	}
	s.closed = true
	s.clearCacheLocked()
	s.freeBufs = nil
	f := s.file
	s.file = nil
	s.mu.Unlock()
	if f != nil {
		return f.Close()
	}
	return nil
}

// InvalidateCache drops all cached pages without closing the underlying file.
func (s *Store) InvalidateCache() {
	s.mu.Lock()
	s.clearCacheLocked()
	s.mu.Unlock()
}

// Reopen opens a fresh file handle for a file-backed Store (for example after
// CheckChange reports ChangeReplaced), refreshes its size and fingerprint, and
// invalidates all cached pages. If reopening fails, the previous handle remains
// intact and usable.
func (s *Store) Reopen() error {
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return ErrClosed
	}
	path := s.path
	s.mu.Unlock()

	if path == "" {
		return errors.New("pagedfile: Reopen requires a file-backed store")
	}
	f, err := osutil.OpenReadShared(path)
	if err != nil {
		return err
	}
	info, err := f.Stat()
	if err != nil {
		_ = f.Close()
		return err
	}
	if info.IsDir() {
		_ = f.Close()
		return &os.PathError{Op: "open", Path: path, Err: errors.New("is a directory")}
	}
	fp, err := computeFingerprint(f, info.Size(), info.ModTime().UnixNano())
	if err != nil {
		_ = f.Close()
		return err
	}

	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		_ = f.Close()
		return ErrClosed
	}
	oldFile := s.file
	s.file = f
	s.reader = f
	s.fileInfo = info
	s.size = info.Size()
	s.fingerprint = fp
	s.clearCacheLocked()
	s.mu.Unlock()

	if oldFile != nil {
		_ = oldFile.Close()
	}
	return nil
}

func (s *Store) clearCacheLocked() {
	s.generation++
	for e := s.evictList.Front(); e != nil; e = e.Next() {
		pg := e.Value.(*cachePage)
		if len(s.freeBufs) < s.maxPages && cap(pg.buf) >= s.pageSize {
			s.freeBufs = append(s.freeBufs, pg.buf[:s.pageSize])
		}
	}
	s.evictList.Init()
	clear(s.items)
}

// ReadAt implements io.ReaderAt using the bounded LRU page cache.
func (s *Store) ReadAt(p []byte, off int64) (int, error) {
	if off < 0 {
		return 0, ErrNegativeOffset
	}
	if len(p) == 0 {
		return 0, nil
	}
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return 0, ErrClosed
	}
	size := s.size
	s.mu.Unlock()

	if off >= size {
		return 0, io.EOF
	}
	want := len(p)
	eof := false
	if remaining := size - off; int64(want) > remaining {
		want = int(remaining)
		eof = true
	}

	copied := 0
	curOff := off
	ps := int64(s.pageSize)
	for copied < want {
		pageIdx := curOff / ps
		inPage := int(curOff % ps)
		n, err := s.readFromPage(pageIdx, inPage, p[copied:want])
		copied += n
		curOff += int64(n)
		if err != nil {
			return copied, err
		}
		if n == 0 {
			return copied, io.EOF
		}
	}
	if eof {
		return copied, io.EOF
	}
	return copied, nil
}

// ReadRawAt reads directly from the underlying file/ReaderAt without touching
// or polluting the viewport LRU cache. Intended for sequential background
// indexing, streaming search, and atomic save.
func (s *Store) ReadRawAt(p []byte, off int64) (int, error) {
	if off < 0 {
		return 0, ErrNegativeOffset
	}
	if len(p) == 0 {
		return 0, nil
	}
	for {
		s.mu.Lock()
		if s.closed {
			s.mu.Unlock()
			return 0, ErrClosed
		}
		r := s.reader
		size := s.size
		gen := s.generation
		s.mu.Unlock()

		if off >= size {
			return 0, io.EOF
		}
		target := p
		eof := false
		if remaining := size - off; int64(len(target)) > remaining {
			target = target[:int(remaining)]
			eof = true
		}
		n, err := readFullAt(r, target, off)
		if err != nil && err != io.EOF {
			// If SaveAndReopen swapped the underlying handle concurrently,
			// retry once against the newly reopened handle.
			s.mu.Lock()
			retry := !s.closed && s.generation != gen
			s.mu.Unlock()
			if retry {
				continue
			}
			return n, err
		}
		if eof || n < len(p) {
			return n, io.EOF
		}
		return n, nil
	}
}

// Slice reads up to n bytes starting at off via the LRU page cache and returns
// a newly allocated slice containing the bytes read.
func (s *Store) Slice(off int64, n int) ([]byte, error) {
	if off < 0 || n < 0 {
		return nil, ErrNegativeOffset
	}
	if n == 0 {
		return nil, nil
	}
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return nil, ErrClosed
	}
	size := s.size
	s.mu.Unlock()

	if off >= size {
		return nil, io.EOF
	}
	if remaining := size - off; int64(n) > remaining {
		n = int(remaining)
	}
	out := make([]byte, n)
	got, err := s.ReadAt(out, off)
	if err != nil && err != io.EOF {
		return nil, err
	}
	return out[:got], nil
}

// readFromPage copies bytes from cached page pageIdx starting at inPage into dst.
// Copying while holding s.mu guarantees that evicted page buffers can be recycled
// safely with zero data races under concurrent ReadAt calls. Generation checking
// prevents stale pages from an older file handle or pre-RefreshSize partial tail
// from being inserted into the cache after concurrent invalidation/reopen.
func (s *Store) readFromPage(pageIdx int64, inPage int, dst []byte) (int, error) {
	for {
		s.mu.Lock()
		if s.closed {
			s.mu.Unlock()
			return 0, ErrClosed
		}
		if elem, ok := s.items[pageIdx]; ok {
			s.evictList.MoveToFront(elem)
			s.hits++
			data := elem.Value.(*cachePage).data
			var n int
			if inPage < len(data) {
				n = copy(dst, data[inPage:])
			}
			s.mu.Unlock()
			return n, nil
		}
		s.misses++
		buf := s.allocBufLocked()
		r := s.reader
		ps := int64(s.pageSize)
		gen := s.generation
		s.mu.Unlock()

		nRead, err := readFullAt(r, buf, pageIdx*ps)
		if err != nil && err != io.EOF {
			s.mu.Lock()
			if !s.closed && len(s.freeBufs) < s.maxPages {
				s.freeBufs = append(s.freeBufs, buf)
			}
			retry := !s.closed && s.generation != gen
			s.mu.Unlock()
			if retry {
				continue
			}
			return 0, err
		}

		s.mu.Lock()
		if s.closed {
			s.mu.Unlock()
			return 0, ErrClosed
		}
		if s.generation != gen {
			// Cache was invalidated or file reopened while disk read was in flight.
			// Discard the potentially stale bytes and retry against the new generation.
			if len(s.freeBufs) < s.maxPages {
				s.freeBufs = append(s.freeBufs, buf)
			}
			s.mu.Unlock()
			continue
		}
		var data []byte
		if elem, ok := s.items[pageIdx]; ok {
			s.evictList.MoveToFront(elem)
			if len(s.freeBufs) < s.maxPages {
				s.freeBufs = append(s.freeBufs, buf)
			}
			data = elem.Value.(*cachePage).data
		} else {
			if s.evictList.Len() >= s.maxPages {
				if oldest := s.evictList.Back(); oldest != nil {
					s.evictList.Remove(oldest)
					oldPg := oldest.Value.(*cachePage)
					delete(s.items, oldPg.index)
					s.evictions++
					if len(s.freeBufs) < s.maxPages {
						s.freeBufs = append(s.freeBufs, oldPg.buf)
					}
				}
			}
			pg := &cachePage{index: pageIdx, data: buf[:nRead], buf: buf}
			elem := s.evictList.PushFront(pg)
			s.items[pageIdx] = elem
			data = pg.data
		}
		var n int
		if inPage < len(data) {
			n = copy(dst, data[inPage:])
		}
		s.mu.Unlock()
		return n, nil
	}
}

func (s *Store) allocBufLocked() []byte {
	if n := len(s.freeBufs); n > 0 {
		buf := s.freeBufs[n-1]
		s.freeBufs[n-1] = nil
		s.freeBufs = s.freeBufs[:n-1]
		return buf[:s.pageSize]
	}
	return make([]byte, s.pageSize)
}

// CheckChange inspects the backing file on disk and classifies whether it is
// unchanged, purely appended at EOF (ChangeGrown), or rewritten/replaced.
func (s *Store) CheckChange() (ChangeKind, Fingerprint, error) {
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return ChangeNone, Fingerprint{}, ErrClosed
	}
	path := s.path
	prev := s.fingerprint
	openInfo := s.fileInfo
	s.mu.Unlock()

	if path == "" {
		return ChangeNone, prev, nil
	}
	f, err := osutil.OpenReadShared(path)
	if err != nil {
		return ChangeReplaced, Fingerprint{}, err
	}
	defer f.Close()

	info, err := f.Stat()
	if err != nil {
		return ChangeReplaced, Fingerprint{}, err
	}
	newSize := info.Size()
	newMod := info.ModTime().UnixNano()
	sameFile := openInfo != nil && os.SameFile(openInfo, info)
	if !sameFile && openInfo != nil {
		// Different inode / replaced file: never treat as a pure append because
		// the open file descriptor still points at the old unlinked inode.
		cur, err := computeFingerprint(f, newSize, newMod)
		if err != nil {
			return ChangeReplaced, Fingerprint{}, err
		}
		return ChangeReplaced, cur, nil
	}

	// Always verify the lightweight 8 KiB head+tail sample even when size and
	// mtime match, because Windows NTFS/FAT32 mtime resolution (~15.6ms to 2s)
	// can miss rapid same-size in-place rewrites within the same clock tick.
	cur, err := computeFingerprint(f, newSize, newMod)
	if err != nil {
		return ChangeReplaced, Fingerprint{}, err
	}
	if newSize == prev.Size {
		if cur.HeadHash == prev.HeadHash && cur.TailHash == prev.TailHash {
			return ChangeNone, cur, nil
		}
		return ChangeReplaced, cur, nil
	}
	if newSize > prev.Size {
		// Verify both the previous head and the previous tail (at prev.Size) remain
		// identical so a rewrite that happens to end up larger is not misclassified
		// as a pure append. When prev.Size < fingerprintSampleBytes, oldTailHash
		// covers the entire [0, prev.Size) prefix.
		if prev.Size == 0 {
			return ChangeGrown, cur, nil
		}
		oldHeadOK := prev.Size < fingerprintSampleBytes || cur.HeadHash == prev.HeadHash
		if oldHeadOK {
			oldTailHash, err := hashRange(f, max(0, prev.Size-fingerprintSampleBytes), prev.Size)
			if err == nil && oldTailHash == prev.TailHash {
				return ChangeGrown, cur, nil
			}
		}
	}
	return ChangeReplaced, cur, nil
}

// RefreshSize checks whether a file-backed Store has purely grown on disk,
// updates its size & fingerprint, and invalidates only the previously partial
// last page so subsequent reads see the newly appended tail.
func (s *Store) RefreshSize() (oldSize, newSize int64, kind ChangeKind, err error) {
	kind, nextFP, err := s.CheckChange()
	if err != nil {
		return 0, 0, ChangeReplaced, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return 0, 0, ChangeNone, ErrClosed
	}
	oldSize = s.size
	switch kind {
	case ChangeNone:
		s.fingerprint = nextFP
		return oldSize, oldSize, ChangeNone, nil
	case ChangeGrown:
		s.generation++
		if oldSize > 0 {
			lastPage := (oldSize - 1) / int64(s.pageSize)
			if elem, ok := s.items[lastPage]; ok {
				s.evictList.Remove(elem)
				oldPg := elem.Value.(*cachePage)
				delete(s.items, lastPage)
				if len(s.freeBufs) < s.maxPages && cap(oldPg.buf) >= s.pageSize {
					s.freeBufs = append(s.freeBufs, oldPg.buf[:s.pageSize])
				}
			}
		}
		s.size = nextFP.Size
		s.fingerprint = nextFP
		return oldSize, nextFP.Size, ChangeGrown, nil
	default:
		return oldSize, nextFP.Size, ChangeReplaced, nil
	}
}

func computeFingerprint(r io.ReaderAt, size, modTimeNano int64) (Fingerprint, error) {
	fp := Fingerprint{
		Size:        size,
		ModTimeNano: modTimeNano,
		Valid:       true,
	}
	if size == 0 {
		return fp, nil
	}
	headEnd := min(size, int64(fingerprintSampleBytes))
	h, err := hashRange(r, 0, headEnd)
	if err != nil {
		return Fingerprint{}, err
	}
	fp.HeadHash = h
	tailStart := max(0, size-int64(fingerprintSampleBytes))
	if tailStart == 0 && size == headEnd {
		fp.TailHash = h
		return fp, nil
	}
	t, err := hashRange(r, tailStart, size)
	if err != nil {
		return Fingerprint{}, err
	}
	fp.TailHash = t
	return fp, nil
}

func hashRange(r io.ReaderAt, start, end int64) ([sha256.Size]byte, error) {
	length := int(end - start)
	if length <= 0 {
		return [sha256.Size]byte{}, nil
	}
	buf := make([]byte, length)
	n, err := readFullAt(r, buf, start)
	if err != nil && err != io.EOF {
		return [sha256.Size]byte{}, err
	}
	return sha256.Sum256(buf[:n]), nil
}

func readFullAt(r io.ReaderAt, buf []byte, off int64) (int, error) {
	total := 0
	for total < len(buf) {
		n, err := r.ReadAt(buf[total:], off+int64(total))
		total += n
		if err != nil {
			return total, err
		}
		if n == 0 {
			return total, io.EOF
		}
	}
	return total, nil
}
