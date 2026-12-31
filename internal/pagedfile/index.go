package pagedfile

import (
	"bytes"
	"context"
	"errors"
	"io"
	"slices"
	"sync"
	"time"
	"unicode/utf8"
)

const (
	// DefaultCheckpointStride stores one checkpoint every 1024 records.
	// For 10M records (~1 GB), checkpoints take ~230 KiB of RAM.
	DefaultCheckpointStride = 1024
	// DefaultInitialRecords is the number of records indexed synchronously on open
	// so the first viewport paints immediately.
	DefaultInitialRecords = 4096
	// DefaultInitialMaxBytes bounds synchronous initial indexing on open (4 MiB)
	// so a multi-GB single-line file without newlines never blocks the UI thread.
	DefaultInitialMaxBytes = 4 << 20
	// DefaultIndexScanChunk is the sequential read buffer size used for indexing
	// via ByteSource.ReadRawAt (bypasses the 64 KiB viewport LRU).
	DefaultIndexScanChunk = 256 << 10
	// DefaultMaxRecordBytes caps a single returned record to protect against
	// pathological single-line multi-hundred-MB files.
	DefaultMaxRecordBytes = 1 << 20
	// defaultBoundsCacheCap bounds the hot record-bounds cache size.
	defaultBoundsCacheCap = 2048
)

// ErrRecordOutOfRange is returned when requesting a record index outside the
// currently indexed range.
var ErrRecordOutOfRange = errors.New("pagedfile: record index out of range")

// ErrNotIndexed is returned by LocateOffset when the requested byte offset lies
// beyond the currently indexed prefix while background indexing is still running.
var ErrNotIndexed = errors.New("pagedfile: offset not yet indexed")

// RecordSplitter scans byte chunks sequentially and reports completed record
// boundaries while maintaining minimal state across chunks/checkpoints.
type RecordSplitter interface {
	// Scan visits chunk starting at file offset baseOff and invokes onRecord(endOff)
	// for every completed record boundary (endOff is the exclusive offset after the
	// record delimiter). Returning false from onRecord stops scanning early.
	Scan(baseOff int64, chunk []byte, onRecord func(endOff int64) bool)
	// Snapshot returns opaque splitter state to persist in a sparse checkpoint.
	Snapshot() uint64
	// Restore restores splitter state from a checkpoint Snapshot.
	Restore(state uint64)
}

// LineSplitter splits records on '\n' (supporting both LF and CRLF) using
// SIMD-accelerated bytes.IndexByte.
type LineSplitter struct{}

// NewLineSplitter creates a fresh LineSplitter.
func NewLineSplitter() RecordSplitter { return &LineSplitter{} }

func (l *LineSplitter) Scan(baseOff int64, chunk []byte, onRecord func(endOff int64) bool) {
	i := 0
	for i < len(chunk) {
		rel := bytes.IndexByte(chunk[i:], '\n')
		if rel < 0 {
			return
		}
		end := i + rel + 1
		if !onRecord(baseOff + int64(end)) {
			return
		}
		i = end
	}
}

func (l *LineSplitter) Snapshot() uint64 { return 0 }
func (l *LineSplitter) Restore(uint64)   {}

// CSVRecordSplitter splits RFC 4180 CSV records on unquoted '\n', preserving
// quote and field-boundary state across chunk boundaries and sparse checkpoints.
// Bare quotes appearing in the middle of an unquoted field (e.g. `15" MacBook`)
// do not open a quoted region, preventing malformed quotes from swallowing the
// remainder of a large file.
type CSVRecordSplitter struct {
	delim           byte
	inQuote         bool
	notAtFieldStart bool // false at BOF, after delim, or after '\n'
	justClosedQuote bool // true immediately after a closing '"' inside a quoted field
}

// NewCSVRecordSplitter creates a fresh quote-aware CSVRecordSplitter using ','.
func NewCSVRecordSplitter() RecordSplitter { return &CSVRecordSplitter{delim: ','} }

// NewDelimitedCSVRecordSplitter creates a CSVRecordSplitter for a custom single-byte delimiter.
func NewDelimitedCSVRecordSplitter(delim byte) func() RecordSplitter {
	if delim == 0 {
		delim = ','
	}
	return func() RecordSplitter { return &CSVRecordSplitter{delim: delim} }
}

func (c *CSVRecordSplitter) Scan(baseOff int64, chunk []byte, onRecord func(endOff int64) bool) {
	delim := c.delim
	if delim == 0 {
		delim = ','
	}
	i := 0
	for i < len(chunk) {
		if c.inQuote {
			rel := bytes.IndexByte(chunk[i:], '"')
			if rel < 0 {
				return
			}
			c.inQuote = false
			c.justClosedQuote = true
			c.notAtFieldStart = true
			i += rel + 1
			continue
		}
		if c.justClosedQuote {
			b := chunk[i]
			c.justClosedQuote = false
			switch b {
			case '"':
				// Escaped "" inside a quoted field.
				c.inQuote = true
				i++
				continue
			case delim:
				c.notAtFieldStart = false
				i++
				continue
			case '\n':
				c.notAtFieldStart = false
				i++
				if !onRecord(baseOff + int64(i)) {
					return
				}
				continue
			case '\r':
				i++
				continue
			default:
				c.notAtFieldStart = true
				i++
				continue
			}
		}
		if !c.notAtFieldStart {
			// At the start of a field: inspect the first byte to see if it opens a quote.
			b := chunk[i]
			switch b {
			case '"':
				c.inQuote = true
				c.notAtFieldStart = true
				i++
				continue
			case delim:
				i++
				continue
			case '\n':
				i++
				if !onRecord(baseOff + int64(i)) {
					return
				}
				continue
			case '\r':
				i++
				continue
			default:
				c.notAtFieldStart = true
				i++
				continue
			}
		}

		// Inside an unquoted field: bare quotes are ignored, so jump directly to
		// the next delimiter or newline using SIMD bytes.IndexByte.
		rem := chunk[i:]
		nl := bytes.IndexByte(rem, '\n')
		dl := bytes.IndexByte(rem, delim)
		switch {
		case nl < 0 && dl < 0:
			return
		case dl >= 0 && (nl < 0 || dl < nl):
			c.notAtFieldStart = false
			i += dl + 1
		default:
			end := i + nl + 1
			c.notAtFieldStart = false
			if !onRecord(baseOff + int64(end)) {
				return
			}
			i = end
		}
	}
}

func (c *CSVRecordSplitter) Snapshot() uint64 {
	var st uint64
	if c.inQuote {
		st |= 1
	}
	if c.notAtFieldStart {
		st |= 2
	}
	if c.justClosedQuote {
		st |= 4
	}
	return st
}

func (c *CSVRecordSplitter) Restore(state uint64) {
	c.inQuote = state&1 != 0
	c.notAtFieldStart = state&2 != 0
	c.justClosedQuote = state&4 != 0
}

// IndexOptions configures SparseIndex behavior.
type IndexOptions struct {
	CheckpointStride int           // Target records per checkpoint (default 1024).
	InitialRecords   int           // Records indexed synchronously on open (default 4096; <0 indexes all).
	InitialMaxBytes  int64         // Max bytes scanned synchronously on open when InitialRecords > 0 (default 4 MiB; <0 unlimited).
	ScanChunkSize    int           // Sequential read chunk size via ReadRawAt (default 256 KiB).
	ProgressInterval time.Duration // Minimum interval between background progress callbacks (default 50ms).
	StartOffset      int64         // Optional leading byte offset to skip (e.g. BOM length: 2 or 3).
	Encoding         Encoding      // Character encoding used for safe truncation boundaries (default UTF-8).
}

func (o IndexOptions) normalized() (stride, initial int, initialMaxBytes int64, chunk int, interval time.Duration) {
	stride = o.CheckpointStride
	if stride <= 0 {
		stride = DefaultCheckpointStride
	}
	initial = o.InitialRecords
	if initial == 0 {
		initial = DefaultInitialRecords
	}
	initialMaxBytes = o.InitialMaxBytes
	if initialMaxBytes == 0 && initial > 0 {
		initialMaxBytes = DefaultInitialMaxBytes
	}
	chunk = o.ScanChunkSize
	if chunk <= 0 {
		chunk = DefaultIndexScanChunk
	}
	interval = o.ProgressInterval
	if interval <= 0 {
		interval = 50 * time.Millisecond
	}
	return stride, initial, initialMaxBytes, chunk, interval
}

// Checkpoint records the exact byte offset and splitter state at the start of
// record index Record.
type Checkpoint struct {
	Record int64
	Offset int64
	State  uint64
}

// RecordSpan describes the half-open byte range [Start, End) of a single record.
type RecordSpan struct {
	Index int64
	Start int64
	End   int64
}

// RecordData holds the bytes read for a single record, capped at maxBytes.
type RecordData struct {
	Span      RecordSpan
	Bytes     []byte
	Truncated bool
}

// IndexProgress summarizes current indexing state for UI progress and
// scrollbar sizing.
type IndexProgress struct {
	Records      int64
	IndexedBytes int64
	TotalBytes   int64
	Complete     bool
	Err          error
}

// SparseIndex maintains variable-stride byte-offset checkpoints over any
// ByteSource (read-only Store or editable PieceTable), supporting instant
// initial paint, progressive background indexing, fast viewport range reads,
// incremental ApplyEdit synchronization, and incremental Grow() on tail appends.
type SparseIndex struct {
	source      ByteSource
	newSplitter func() RecordSplitter
	stride      int
	chunkSize   int
	interval    time.Duration
	encoding    Encoding

	// scanMu serializes per-chunk background indexing, Grow, and ApplyEdit so
	// foreground edits never block for long while keeping checkpoints consistent.
	scanMu sync.Mutex

	mu          sync.RWMutex
	startOffset int64        // Leading byte offset skipped (e.g. BOM length).
	checkpoints []Checkpoint // Strictly increasing by Record and Offset; checkpoints[0] == {0,startOffset,0}
	// Complete records ended by a delimiter up to lastCompleteOff.
	lastCompleteRec   int64
	lastCompleteOff   int64
	lastCompleteState uint64
	// Exact resume cursor (may lie past lastCompleteOff when stopped by InitialMaxBytes mid-record).
	scanOff   int64
	scanState uint64
	// Total known records (includes trailing unterminated record when complete,
	// or a single provisional record 0 when InitialMaxBytes stopped before the first delimiter).
	records      int64
	indexedBytes int64
	totalBytes   int64
	complete     bool
	hasTrailing  bool
	trailingRec  int64
	provisional  bool

	// Hot record-span cache (protected by cacheMu, independent of index growth).
	// boundsGen increments on every invalidation so concurrent readers never
	// insert stale pre-edit spans back into boundsCache.
	cacheMu     sync.Mutex
	boundsCache map[int64]RecordSpan
	boundsGen   uint64
}

// NewSparseIndex creates a SparseIndex over source (a *Store, *PieceTable, or
// custom ByteSource) and synchronously indexes up to opts.InitialRecords
// (capped by opts.InitialMaxBytes) so the first screen can render immediately.
// Call StartBackground to finish indexing the remainder off the UI thread.
func NewSparseIndex(source ByteSource, newSplitter func() RecordSplitter, opts IndexOptions) (*SparseIndex, error) {
	if source == nil {
		return nil, errors.New("pagedfile: nil source")
	}
	if newSplitter == nil {
		newSplitter = NewLineSplitter
	}
	stride, initial, initialMaxBytes, chunk, interval := opts.normalized()
	size := source.Size()
	startOff := max(int64(0), opts.StartOffset)
	if startOff > size {
		startOff = size
	}
	enc := opts.Encoding
	if enc == EncodingAuto {
		enc = EncodingUTF8
	}
	idx := &SparseIndex{
		source:          source,
		newSplitter:     newSplitter,
		stride:          stride,
		chunkSize:       chunk,
		interval:        interval,
		encoding:        enc,
		startOffset:     startOff,
		checkpoints:     []Checkpoint{{Record: 0, Offset: startOff, State: 0}},
		lastCompleteOff: startOff,
		scanOff:         startOff,
		indexedBytes:    startOff,
		totalBytes:      size,
		complete:        size <= startOff,
		boundsCache:     make(map[int64]RecordSpan, 256),
	}
	if size <= startOff {
		return idx, nil
	}
	if err := idx.scanRange(context.Background(), initial, initialMaxBytes, nil); err != nil {
		return nil, err
	}
	return idx, nil
}

// Source returns the underlying ByteSource.
func (idx *SparseIndex) Source() ByteSource { return idx.source }

// Store returns the underlying paged Store when source is a *Store or *PieceTable,
// or nil for custom ByteSource implementations.
func (idx *SparseIndex) Store() *Store {
	switch s := idx.source.(type) {
	case *Store:
		return s
	case *PieceTable:
		return s.Store()
	default:
		return nil
	}
}

// Stride returns the target checkpoint interval in records.
func (idx *SparseIndex) Stride() int { return idx.stride }

// Progress returns a thread-safe snapshot of indexing progress.
func (idx *SparseIndex) Progress() IndexProgress {
	idx.mu.RLock()
	defer idx.mu.RUnlock()
	return IndexProgress{
		Records:      idx.records,
		IndexedBytes: idx.indexedBytes,
		TotalBytes:   idx.totalBytes,
		Complete:     idx.complete,
	}
}

// RecordCount returns the number of records indexed so far.
func (idx *SparseIndex) RecordCount() int64 {
	idx.mu.RLock()
	defer idx.mu.RUnlock()
	return idx.records
}

// Complete reports whether the entire source has been indexed.
func (idx *SparseIndex) Complete() bool {
	idx.mu.RLock()
	defer idx.mu.RUnlock()
	return idx.complete
}

// CheckpointCount returns how many sparse checkpoints are currently stored.
func (idx *SparseIndex) CheckpointCount() int {
	idx.mu.RLock()
	defer idx.mu.RUnlock()
	return len(idx.checkpoints)
}

func (idx *SparseIndex) findCheckpointByRecordLocked(rec int64) int {
	lo, hi := 0, len(idx.checkpoints)-1
	for lo < hi {
		mid := (lo + hi + 1) / 2
		if idx.checkpoints[mid].Record <= rec {
			lo = mid
		} else {
			hi = mid - 1
		}
	}
	return lo
}

func (idx *SparseIndex) findCheckpointByOffsetLocked(off int64) int {
	lo, hi := 0, len(idx.checkpoints)-1
	for lo < hi {
		mid := (lo + hi + 1) / 2
		if idx.checkpoints[mid].Offset <= off {
			lo = mid
		} else {
			hi = mid - 1
		}
	}
	return lo
}

// StartBackground launches a goroutine to index the remainder of the source
// sequentially using ByteSource.ReadRawAt (without polluting the viewport LRU).
// Returns a channel closed when background indexing finishes or is canceled.
func (idx *SparseIndex) StartBackground(ctx context.Context, onProgress func(IndexProgress)) <-chan error {
	done := make(chan error, 1)
	if idx.Complete() {
		if onProgress != nil {
			onProgress(idx.Progress())
		}
		done <- nil
		close(done)
		return done
	}
	go func() {
		err := idx.scanRange(ctx, -1, -1, onProgress)
		done <- err
		close(done)
	}()
	return done
}

// Grow incrementally indexes newly appended bytes after the backing Store has
// grown on disk (Store.RefreshSize reports ChangeGrown). Safe to call even
// while StartBackground is running.
func (idx *SparseIndex) Grow(ctx context.Context, onProgress func(IndexProgress)) error {
	st := idx.Store()
	if st == nil {
		return errors.New("pagedfile: Grow requires a Store-backed index")
	}
	oldSize, newSize, kind, err := st.RefreshSize()
	if err != nil {
		return err
	}
	if kind == ChangeNone || newSize <= oldSize {
		return nil
	}
	if kind == ChangeReplaced {
		return ErrExternalModified
	}
	if pt, ok := idx.source.(*PieceTable); ok {
		if !pt.syncGrownOriginal(newSize) {
			return ErrExternalModified
		}
	}

	idx.scanMu.Lock()
	idx.mu.Lock()
	if idx.hasTrailing {
		dropRec := idx.trailingRec
		idx.hasTrailing = false
		idx.records = idx.lastCompleteRec
		idx.scanOff = idx.lastCompleteOff
		idx.scanState = idx.lastCompleteState
		idx.indexedBytes = idx.lastCompleteOff
		idx.cacheMu.Lock()
		delete(idx.boundsCache, dropRec)
		idx.boundsGen++
		idx.cacheMu.Unlock()
	}
	idx.totalBytes = newSize
	idx.complete = false
	idx.mu.Unlock()
	idx.scanMu.Unlock()

	return idx.scanRange(ctx, -1, -1, onProgress)
}

// ApplyEdit incrementally updates the sparse index after an edit replacing
// [edit.Offset, edit.Offset+edit.Deleted) with edit.Inserted bytes has been
// applied to the underlying ByteSource (such as PieceTable).
//
// Only the affected local checkpoint block is rescanned (continuing forward
// only until stateful splitters converge), while all subsequent checkpoints
// are shifted in memory in microseconds without touching disk.
func (idx *SparseIndex) ApplyEdit(edit EditSpan) error {
	return idx.applyEdit(edit, -1)
}

func (idx *SparseIndex) applyEdit(edit EditSpan, startOffOverride int64) error {
	if edit.Offset < 0 || edit.Deleted < 0 || edit.Inserted < 0 {
		return ErrNegativeOffset
	}
	if edit.Deleted == 0 && edit.Inserted == 0 && startOffOverride < 0 {
		return nil
	}
	deltaBytes := edit.Inserted - edit.Deleted

	idx.scanMu.Lock()
	defer idx.scanMu.Unlock()

	newTotalBytes := idx.source.Size()

	idx.cacheMu.Lock()
	clear(idx.boundsCache)
	idx.boundsGen++
	idx.cacheMu.Unlock()

	idx.mu.Lock()
	if startOffOverride >= 0 {
		clamped := min(startOffOverride, newTotalBytes)
		idx.startOffset = clamped
		idx.checkpoints[0].Offset = clamped
	} else if edit.Offset < idx.startOffset {
		// Editing inside the leading BOM invalidates the skipped BOM prefix.
		idx.startOffset = 0
		idx.checkpoints[0].Offset = 0
	}
	if newTotalBytes <= idx.startOffset {
		startOff := min(idx.startOffset, newTotalBytes)
		idx.startOffset = startOff
		idx.checkpoints = []Checkpoint{{Record: 0, Offset: startOff, State: 0}}
		idx.lastCompleteRec = 0
		idx.lastCompleteOff = startOff
		idx.lastCompleteState = 0
		idx.scanOff = startOff
		idx.scanState = 0
		idx.records = 0
		idx.indexedBytes = startOff
		idx.totalBytes = newTotalBytes
		idx.complete = true
		idx.hasTrailing = false
		idx.trailingRec = 0
		idx.provisional = false
		idx.mu.Unlock()
		return nil
	}

	// Edit lies strictly past the currently indexed frontier: only totalBytes changes.
	if !idx.complete && edit.Offset >= idx.scanOff {
		idx.totalBytes = newTotalBytes
		idx.mu.Unlock()
		return nil
	}

	wasComplete := idx.complete
	oldScanOff := idx.scanOff
	startCPIdx := idx.findCheckpointByOffsetLocked(edit.Offset)
	startCP := idx.checkpoints[startCPIdx]
	oldDelEnd := edit.Offset + edit.Deleted

	// Find the first checkpoint strictly after startCPIdx whose original offset
	// lies at or after oldDelEnd.
	endCPIdx := startCPIdx + 1
	for endCPIdx < len(idx.checkpoints) && idx.checkpoints[endCPIdx].Offset < oldDelEnd {
		endCPIdx++
	}
	idx.mu.Unlock()

	// Note: idx.scanMu is held, so no other goroutine can mutate idx.checkpoints
	// while we perform the short local rescan.
	splitter := idx.newSplitter()
	splitter.Restore(startCP.State)
	stride := int64(idx.stride)
	bufSize := min(idx.chunkSize, 64<<10)
	if bufSize < 4096 {
		bufSize = 4096
	}
	buf := make([]byte, bufSize)

	curRec := startCP.Record
	curOff := startCP.Offset
	lastCompleteRec := startCP.Record
	lastCompleteOff := startCP.Offset
	lastCompleteState := startCP.State
	lastCPRec := startCP.Record
	var localCPs []Checkpoint

	converged := false
	for {
		hasTargetCP := endCPIdx < len(idx.checkpoints)
		var targetCP Checkpoint
		var targetNewOff int64
		if hasTargetCP {
			targetCP = idx.checkpoints[endCPIdx]
			targetNewOff = targetCP.Offset + deltaBytes
			if targetNewOff < startCP.Offset {
				targetNewOff = startCP.Offset
			}
			if targetNewOff > newTotalBytes {
				targetNewOff = newTotalBytes
			}
		} else if wasComplete {
			targetNewOff = newTotalBytes
		} else {
			minFrontier := max(startCP.Offset, edit.Offset+edit.Inserted)
			targetNewOff = min(newTotalBytes, max(minFrontier, oldScanOff+deltaBytes))
		}

		for curOff < targetNewOff {
			want := int64(len(buf))
			if rem := targetNewOff - curOff; want > rem {
				want = rem
			}
			n, err := idx.source.ReadRawAt(buf[:want], curOff)
			if err != nil && err != io.EOF {
				return err
			}
			if n == 0 {
				break
			}
			splitter.Scan(curOff, buf[:n], func(endOff int64) bool {
				curRec++
				lastCompleteRec = curRec
				lastCompleteOff = endOff
				lastCompleteState = splitter.Snapshot()
				if curRec-lastCPRec >= stride {
					localCPs = append(localCPs, Checkpoint{
						Record: curRec,
						Offset: endOff,
						State:  lastCompleteState,
					})
					lastCPRec = curRec
				}
				return true
			})
			curOff += int64(n)
		}

		if !hasTargetCP {
			break
		}
		if lastCompleteOff == targetNewOff && splitter.Snapshot() == targetCP.State {
			converged = true
			break
		}
		// Stateful splitter state diverged or targetCP's preceding delimiter was deleted.
		// Absorb targetCP and continue scanning to the next checkpoint.
		endCPIdx++
	}

	idx.mu.Lock()
	defer idx.mu.Unlock()

	if converged {
		targetCP := idx.checkpoints[endCPIdx]
		targetNewOff := targetCP.Offset + deltaBytes
		deltaRecs := curRec - targetCP.Record

		// Avoid emitting a duplicate checkpoint right on targetNewOff.
		if n := len(localCPs); n > 0 && localCPs[n-1].Offset == targetNewOff {
			localCPs = localCPs[:n-1]
		}
		// If the entire span [startCP.Offset, targetCP.Offset) was deleted so
		// targetCP collapsed onto startCP, drop targetCP to keep offsets strictly increasing.
		replaceEnd := endCPIdx
		if targetNewOff == startCP.Offset {
			replaceEnd = endCPIdx + 1
		}
		idx.checkpoints = slices.Replace(idx.checkpoints, startCPIdx+1, replaceEnd, localCPs...)
		shiftedStart := startCPIdx + 1 + len(localCPs)
		for i := shiftedStart; i < len(idx.checkpoints); i++ {
			idx.checkpoints[i].Offset += deltaBytes
			idx.checkpoints[i].Record += deltaRecs
		}

		idx.lastCompleteRec += deltaRecs
		idx.lastCompleteOff += deltaBytes
		idx.scanOff += deltaBytes
		idx.indexedBytes += deltaBytes
		idx.totalBytes = newTotalBytes
		idx.records += deltaRecs
		if idx.hasTrailing {
			idx.trailingRec += deltaRecs
		}
		return nil
	}

	// Scanned to the indexed frontier or EOF.
	idx.checkpoints = append(idx.checkpoints[:startCPIdx+1], localCPs...)
	idx.lastCompleteRec = lastCompleteRec
	idx.lastCompleteOff = lastCompleteOff
	idx.lastCompleteState = lastCompleteState
	idx.scanOff = curOff
	idx.scanState = splitter.Snapshot()
	idx.indexedBytes = curOff
	idx.totalBytes = newTotalBytes

	if wasComplete || curOff >= newTotalBytes {
		idx.provisional = false
		idx.complete = true
		if idx.lastCompleteOff < newTotalBytes {
			idx.hasTrailing = true
			idx.trailingRec = idx.lastCompleteRec
			idx.records = idx.lastCompleteRec + 1
		} else {
			idx.hasTrailing = false
			idx.records = idx.lastCompleteRec
		}
	} else if idx.lastCompleteRec == 0 && curOff > idx.startOffset {
		idx.provisional = true
		idx.hasTrailing = false
		idx.records = 1
	} else {
		idx.provisional = false
		idx.hasTrailing = false
		idx.records = idx.lastCompleteRec
	}
	return nil
}

func (idx *SparseIndex) scanRange(ctx context.Context, maxNewRecords int, maxNewBytes int64, onProgress func(IndexProgress)) error {
	splitter := idx.newSplitter()
	buf := make([]byte, idx.chunkSize)
	stride := int64(idx.stride)
	scannedNew := 0
	var scannedBytes int64
	lastReport := time.Now()

	for {
		if err := ctx.Err(); err != nil {
			if onProgress != nil {
				p := idx.Progress()
				p.Err = err
				onProgress(p)
			}
			return err
		}

		// Acquire scanMu per chunk so foreground ApplyEdit/Grow calls never wait
		// behind a multi-second GB background scan.
		idx.scanMu.Lock()
		idx.mu.RLock()
		if idx.complete {
			idx.mu.RUnlock()
			idx.scanMu.Unlock()
			break
		}
		rec := idx.lastCompleteRec
		off := idx.scanOff
		state := idx.scanState
		totalBytes := idx.totalBytes
		lastCPRec := idx.checkpoints[len(idx.checkpoints)-1].Record
		idx.mu.RUnlock()

		if off >= totalBytes {
			idx.mu.Lock()
			idx.finalizeCompleteLocked()
			idx.mu.Unlock()
			idx.scanMu.Unlock()
			break
		}

		want := int64(len(buf))
		if rem := totalBytes - off; want > rem {
			want = rem
		}
		stoppedEarly := false
		if maxNewBytes > 0 {
			if remBudget := maxNewBytes - scannedBytes; remBudget <= 0 {
				idx.scanMu.Unlock()
				break
			} else if want > remBudget {
				want = remBudget
			}
		}

		n, err := idx.source.ReadRawAt(buf[:want], off)
		if err != nil && err != io.EOF {
			idx.scanMu.Unlock()
			if onProgress != nil {
				p := idx.Progress()
				p.Err = err
				onProgress(p)
			}
			return err
		}
		if n == 0 {
			idx.mu.Lock()
			idx.finalizeCompleteLocked()
			idx.mu.Unlock()
			idx.scanMu.Unlock()
			break
		}

		splitter.Restore(state)
		var batchCP []Checkpoint
		var lastEnd int64 = -1
		var lastState uint64

		splitter.Scan(off, buf[:n], func(endOff int64) bool {
			rec++
			scannedNew++
			lastEnd = endOff
			lastState = splitter.Snapshot()
			if rec-lastCPRec >= stride {
				batchCP = append(batchCP, Checkpoint{
					Record: rec,
					Offset: endOff,
					State:  lastState,
				})
				lastCPRec = rec
			}
			if maxNewRecords > 0 && scannedNew >= maxNewRecords {
				stoppedEarly = true
				return false
			}
			return true
		})

		nextOff := off + int64(n)
		nextState := splitter.Snapshot()
		if stoppedEarly && lastEnd >= 0 {
			nextOff = lastEnd
			nextState = lastState
		}
		scannedBytes += nextOff - off
		if maxNewBytes > 0 && scannedBytes >= maxNewBytes && nextOff < totalBytes {
			stoppedEarly = true
		}

		idx.mu.Lock()
		if len(batchCP) > 0 {
			idx.checkpoints = append(idx.checkpoints, batchCP...)
		}
		if lastEnd >= 0 {
			idx.lastCompleteRec = rec
			idx.lastCompleteOff = lastEnd
			idx.lastCompleteState = lastState
		}
		idx.scanOff = nextOff
		idx.scanState = nextState
		if rec == 0 && nextOff > idx.startOffset {
			idx.records = 1
			idx.provisional = true
		} else {
			idx.records = rec
			idx.provisional = false
		}
		idx.indexedBytes = nextOff
		done := false
		if !stoppedEarly && nextOff >= idx.totalBytes {
			idx.finalizeCompleteLocked()
			done = true
		}
		idx.mu.Unlock()
		idx.scanMu.Unlock()

		if stoppedEarly || done {
			break
		}
		if onProgress != nil && time.Since(lastReport) >= idx.interval {
			lastReport = time.Now()
			onProgress(idx.Progress())
		}
	}

	if onProgress != nil {
		onProgress(idx.Progress())
	}
	return nil
}

func (idx *SparseIndex) finalizeCompleteLocked() {
	idx.provisional = false
	if idx.lastCompleteOff < idx.totalBytes {
		idx.hasTrailing = true
		idx.trailingRec = idx.lastCompleteRec
		idx.records = idx.lastCompleteRec + 1
	} else {
		idx.hasTrailing = false
		idx.records = idx.lastCompleteRec
	}
	idx.scanOff = idx.totalBytes
	idx.indexedBytes = idx.totalBytes
	idx.complete = true
}

// RecordBounds returns the exact byte span [Start, End) of recordIndex.
func (idx *SparseIndex) RecordBounds(recordIndex int64) (RecordSpan, error) {
	spans, err := idx.RecordBoundsRange(recordIndex, 1)
	if err != nil {
		return RecordSpan{}, err
	}
	if len(spans) == 0 {
		return RecordSpan{}, ErrRecordOutOfRange
	}
	return spans[0], nil
}

// RecordBoundsRange returns the byte spans for up to count consecutive records
// starting at first in a single forward pass from the nearest sparse checkpoint.
func (idx *SparseIndex) RecordBoundsRange(first int64, count int) ([]RecordSpan, error) {
	if first < 0 || count <= 0 {
		return nil, nil
	}
	idx.mu.RLock()
	totalRecs := idx.records
	totalBytes := idx.totalBytes
	hasTrailing := idx.hasTrailing
	trailingRec := idx.trailingRec
	provisional := idx.provisional
	indexedBytes := idx.indexedBytes
	if first >= totalRecs {
		idx.mu.RUnlock()
		return nil, ErrRecordOutOfRange
	}
	if provisional && first == 0 {
		startOff := idx.startOffset
		idx.mu.RUnlock()
		return []RecordSpan{{Index: 0, Start: startOff, End: indexedBytes}}, nil
	}
	last := min(first+int64(count)-1, totalRecs-1)

	// Fast path: check if every requested span is already in the hot bounds cache.
	idx.cacheMu.Lock()
	boundsGen := idx.boundsGen
	allHit := true
	for r := first; r <= last; r++ {
		if _, ok := idx.boundsCache[r]; !ok {
			allHit = false
			break
		}
	}
	if allHit {
		out := make([]RecordSpan, 0, last-first+1)
		for r := first; r <= last; r++ {
			out = append(out, idx.boundsCache[r])
		}
		idx.cacheMu.Unlock()
		idx.mu.RUnlock()
		return out, nil
	}
	idx.cacheMu.Unlock()

	cpIdx := idx.findCheckpointByRecordLocked(first)
	cp := idx.checkpoints[cpIdx]
	idx.mu.RUnlock()

	splitter := idx.newSplitter()
	splitter.Restore(cp.State)

	readSize := idx.source.PageSize()
	if readSize < 4096 {
		readSize = 4096
	}
	buf := make([]byte, readSize)

	curRec := cp.Record
	recStart := cp.Offset
	off := cp.Offset
	out := make([]RecordSpan, 0, last-first+1)

	for off < totalBytes && curRec <= last {
		want := int64(len(buf))
		if rem := totalBytes - off; want > rem {
			want = rem
		}
		var n int
		var err error
		if off-recStart >= int64(DefaultMaxRecordBytes) {
			n, err = idx.source.ReadRawAt(buf[:want], off)
		} else {
			n, err = idx.source.ReadAt(buf[:want], off)
		}
		if err != nil && err != io.EOF {
			return nil, err
		}
		if n == 0 {
			break
		}
		splitter.Scan(off, buf[:n], func(endOff int64) bool {
			if curRec >= first && curRec <= last {
				out = append(out, RecordSpan{Index: curRec, Start: recStart, End: endOff})
			}
			curRec++
			recStart = endOff
			return curRec <= last
		})
		off += int64(n)
	}

	if hasTrailing && curRec == trailingRec && curRec >= first && curRec <= last && recStart < totalBytes {
		out = append(out, RecordSpan{Index: curRec, Start: recStart, End: totalBytes})
	}

	if len(out) > 0 {
		idx.cacheMu.Lock()
		if idx.boundsGen == boundsGen {
			if len(idx.boundsCache)+len(out) > defaultBoundsCacheCap {
				clear(idx.boundsCache)
			}
			for _, sp := range out {
				idx.boundsCache[sp.Index] = sp
			}
		}
		idx.cacheMu.Unlock()
	}
	return out, nil
}

// ReadRecordRange reads up to count consecutive records starting at first via
// the 64 KiB viewport LRU cache, truncating any individual record exceeding
// maxRecordBytes (defaults to DefaultMaxRecordBytes when <= 0) on a clean UTF-8
// rune boundary.
//
// For a pathological multi-GB single line without newlines, scanning stops
// immediately once maxRecordBytes have been read when it is the final requested
// record. When subsequent records are also requested after a giant record, the
// excess tail of the giant record is fast-skipped via ReadRawAt (never thrashing
// the viewport LRU) so all remaining viewport rows still render cleanly.
func (idx *SparseIndex) ReadRecordRange(first int64, count int, maxRecordBytes int) ([]RecordData, error) {
	if first < 0 || count <= 0 {
		return nil, nil
	}
	if maxRecordBytes <= 0 {
		maxRecordBytes = DefaultMaxRecordBytes
	}

	idx.mu.RLock()
	totalRecs := idx.records
	totalBytes := idx.totalBytes
	hasTrailing := idx.hasTrailing
	trailingRec := idx.trailingRec
	provisional := idx.provisional
	if first >= totalRecs {
		idx.mu.RUnlock()
		return nil, ErrRecordOutOfRange
	}
	last := min(first+int64(count)-1, totalRecs-1)

	// Fast path 1: provisional giant record 0 before first newline is indexed.
	if provisional && first == 0 {
		startOff := idx.startOffset
		indexed := idx.indexedBytes
		idx.mu.RUnlock()
		avail := max(int64(0), indexed-startOff)
		length := min(avail, int64(maxRecordBytes))
		truncated := avail > int64(maxRecordBytes) || (totalBytes-startOff) > int64(maxRecordBytes)
		var data []byte
		var err error
		if length > 0 {
			data, err = sliceByteSource(idx.source, startOff, int(length))
			if err != nil && err != io.EOF {
				return nil, err
			}
			if truncated {
				data = idx.encoding.TrimTruncated(data)
			}
		}
		return []RecordData{{
			Span:      RecordSpan{Index: 0, Start: startOff, End: startOff + int64(len(data))},
			Bytes:     data,
			Truncated: truncated,
		}}, nil
	}

	// Fast path 2: all requested spans already in hot boundsCache.
	idx.cacheMu.Lock()
	boundsGen := idx.boundsGen
	allHit := true
	for r := first; r <= last; r++ {
		if _, ok := idx.boundsCache[r]; !ok {
			allHit = false
			break
		}
	}
	if allHit {
		spans := make([]RecordSpan, 0, last-first+1)
		for r := first; r <= last; r++ {
			spans = append(spans, idx.boundsCache[r])
		}
		idx.cacheMu.Unlock()
		idx.mu.RUnlock()
		return idx.materializeSpans(spans, maxRecordBytes)
	}
	idx.cacheMu.Unlock()

	cpIdx := idx.findCheckpointByRecordLocked(first)
	cp := idx.checkpoints[cpIdx]
	idx.mu.RUnlock()

	splitter := idx.newSplitter()
	splitter.Restore(cp.State)

	readSize := idx.source.PageSize()
	if readSize < 4096 {
		readSize = 4096
	}
	buf := make([]byte, readSize)

	curRec := cp.Record
	recStart := cp.Offset
	off := cp.Offset
	var cacheSpans []RecordSpan
	out := make([]RecordData, 0, last-first+1)
	giantEmitted := false
	giantIdx := -1
	skipRaw := false

	for off < totalBytes && curRec <= last {
		// Detect when the active record exceeds maxRecordBytes.
		if off-recStart >= int64(maxRecordBytes) {
			if curRec >= first && !giantEmitted {
				data, err := sliceByteSource(idx.source, recStart, maxRecordBytes)
				if err != nil && err != io.EOF {
					return nil, err
				}
				data = idx.encoding.TrimTruncated(data)
				out = append(out, RecordData{
					Span:      RecordSpan{Index: curRec, Start: recStart, End: recStart + int64(len(data))},
					Bytes:     data,
					Truncated: true,
				})
				giantEmitted = true
				giantIdx = len(out) - 1
				if curRec == last {
					// No subsequent records requested: stop immediately without scanning further.
					break
				}
			}
			// Fast-skip excess bytes of a giant record via ReadRawAt so the
			// 64 KiB viewport LRU is not thrashed.
			skipRaw = true
		}

		want := int64(len(buf))
		if rem := totalBytes - off; want > rem {
			want = rem
		}
		var n int
		var err error
		if skipRaw {
			n, err = idx.source.ReadRawAt(buf[:want], off)
		} else {
			n, err = idx.source.ReadAt(buf[:want], off)
		}
		if err != nil && err != io.EOF {
			return nil, err
		}
		if n == 0 {
			break
		}

		var scanErr error
		splitter.Scan(off, buf[:n], func(endOff int64) bool {
			if curRec >= first && curRec <= last {
				sp := RecordSpan{Index: curRec, Start: recStart, End: endOff}
				cacheSpans = append(cacheSpans, sp)
				if giantEmitted {
					// Update span End to the true discovered boundary.
					out[giantIdx].Span.End = endOff
				} else {
					rd, merr := idx.materializeSpan(sp, maxRecordBytes)
					if merr != nil {
						scanErr = merr
						return false
					}
					out = append(out, rd)
				}
			}
			curRec++
			recStart = endOff
			giantEmitted = false
			giantIdx = -1
			skipRaw = false
			return curRec <= last
		})
		if scanErr != nil {
			return nil, scanErr
		}
		off += int64(n)
	}

	if !giantEmitted && hasTrailing && curRec == trailingRec && curRec >= first && curRec <= last && recStart < totalBytes {
		sp := RecordSpan{Index: curRec, Start: recStart, End: totalBytes}
		cacheSpans = append(cacheSpans, sp)
		rd, err := idx.materializeSpan(sp, maxRecordBytes)
		if err != nil {
			return nil, err
		}
		out = append(out, rd)
	}

	if len(cacheSpans) > 0 {
		idx.cacheMu.Lock()
		if idx.boundsGen == boundsGen {
			if len(idx.boundsCache)+len(cacheSpans) > defaultBoundsCacheCap {
				clear(idx.boundsCache)
			}
			for _, sp := range cacheSpans {
				idx.boundsCache[sp.Index] = sp
			}
		}
		idx.cacheMu.Unlock()
	}
	return out, nil
}

func (idx *SparseIndex) materializeSpan(sp RecordSpan, maxRecordBytes int) (RecordData, error) {
	length := sp.End - sp.Start
	truncated := false
	if length > int64(maxRecordBytes) {
		length = int64(maxRecordBytes)
		truncated = true
	}
	var data []byte
	var err error
	if length > 0 {
		data, err = sliceByteSource(idx.source, sp.Start, int(length))
		if err != nil && err != io.EOF {
			return RecordData{}, err
		}
		if truncated {
			data = idx.encoding.TrimTruncated(data)
		}
	}
	return RecordData{
		Span:      sp,
		Bytes:     data,
		Truncated: truncated,
	}, nil
}

func (idx *SparseIndex) materializeSpans(spans []RecordSpan, maxRecordBytes int) ([]RecordData, error) {
	out := make([]RecordData, len(spans))
	for i, sp := range spans {
		rd, err := idx.materializeSpan(sp, maxRecordBytes)
		if err != nil {
			return nil, err
		}
		out[i] = rd
	}
	return out, nil
}

// ReadRecord reads a single record at recordIndex.
func (idx *SparseIndex) ReadRecord(recordIndex int64, maxRecordBytes int) (RecordData, error) {
	rows, err := idx.ReadRecordRange(recordIndex, 1, maxRecordBytes)
	if err != nil {
		return RecordData{}, err
	}
	if len(rows) == 0 {
		return RecordData{}, ErrRecordOutOfRange
	}
	return rows[0], nil
}

// LocateOffset finds the record index containing byte offset off (using binary
// search over sparse checkpoints followed by a short bounded forward scan).
// On pathological multi-GB single lines, scanning stops once off is proven to
// lie inside the giant record instead of scanning the entire file.
func (idx *SparseIndex) LocateOffset(off int64) (RecordSpan, error) {
	if off < 0 {
		return RecordSpan{}, ErrNegativeOffset
	}
	idx.mu.RLock()
	totalRecs := idx.records
	totalBytes := idx.totalBytes
	hasTrailing := idx.hasTrailing
	trailingRec := idx.trailingRec
	provisional := idx.provisional
	complete := idx.complete
	indexedBytes := idx.indexedBytes
	lastCompleteOff := idx.lastCompleteOff
	startOff := idx.startOffset
	if totalRecs == 0 {
		idx.mu.RUnlock()
		return RecordSpan{}, ErrRecordOutOfRange
	}
	if off < startOff {
		off = startOff
	}
	if off >= totalBytes {
		off = max(startOff, totalBytes-1)
	}
	if provisional {
		end := indexedBytes
		if off >= end {
			end = totalBytes
		}
		idx.mu.RUnlock()
		return RecordSpan{Index: 0, Start: startOff, End: end}, nil
	}
	if !complete && off >= lastCompleteOff {
		idx.mu.RUnlock()
		return RecordSpan{}, ErrNotIndexed
	}

	cpIdx := idx.findCheckpointByOffsetLocked(off)
	cp := idx.checkpoints[cpIdx]
	nextBound := totalBytes
	if cpIdx+1 < len(idx.checkpoints) {
		nextBound = idx.checkpoints[cpIdx+1].Offset
	}
	idx.mu.RUnlock()

	splitter := idx.newSplitter()
	splitter.Restore(cp.State)
	readSize := idx.source.PageSize()
	if readSize < 4096 {
		readSize = 4096
	}
	buf := make([]byte, readSize)
	rawThreshold := int64(readSize * 4)

	curRec := cp.Record
	recStart := cp.Offset
	pos := cp.Offset
	var found RecordSpan
	matched := false

	for pos < totalBytes && !matched {
		// Once pos has passed off inside a giant record exceeding DefaultMaxRecordBytes,
		// we already know the exact record index and Start without scanning to EOF.
		if pos > off && recStart <= off && pos-recStart >= int64(DefaultMaxRecordBytes) {
			return RecordSpan{Index: curRec, Start: recStart, End: nextBound}, nil
		}
		want := int64(len(buf))
		if rem := totalBytes - pos; want > rem {
			want = rem
		}
		var n int
		var err error
		if pos-cp.Offset >= rawThreshold {
			n, err = idx.source.ReadRawAt(buf[:want], pos)
		} else {
			n, err = idx.source.ReadAt(buf[:want], pos)
		}
		if err != nil && err != io.EOF {
			return RecordSpan{}, err
		}
		if n == 0 {
			break
		}
		splitter.Scan(pos, buf[:n], func(endOff int64) bool {
			if off >= recStart && off < endOff {
				found = RecordSpan{Index: curRec, Start: recStart, End: endOff}
				matched = true
				return false
			}
			curRec++
			recStart = endOff
			return true
		})
		pos += int64(n)
	}
	if matched {
		return found, nil
	}
	if hasTrailing && curRec == trailingRec && off >= recStart && off < totalBytes {
		return RecordSpan{Index: curRec, Start: recStart, End: totalBytes}, nil
	}
	if !idx.Complete() && off >= recStart && off < totalBytes {
		return RecordSpan{Index: curRec, Start: recStart, End: nextBound}, nil
	}
	return RecordSpan{}, ErrRecordOutOfRange
}

func sliceByteSource(src ByteSource, off int64, n int) ([]byte, error) {
	if n <= 0 {
		return nil, nil
	}
	switch s := src.(type) {
	case *Store:
		return s.Slice(off, n)
	case *PieceTable:
		return s.Slice(off, n)
	default:
		out := make([]byte, n)
		got, err := src.ReadAt(out, off)
		if err != nil && err != io.EOF {
			return nil, err
		}
		return out[:got], nil
	}
}

// trimIncompleteUTF8 strips at most 3 trailing bytes if they form an incomplete
// multi-byte UTF-8 sequence at a truncation boundary, while leaving ASCII,
// complete UTF-8, and arbitrary binary bytes untouched.
func trimIncompleteUTF8(b []byte) []byte {
	n := len(b)
	if n == 0 {
		return b
	}
	limit := max(0, n-3)
	for i := n - 1; i >= limit; i-- {
		if utf8.RuneStart(b[i]) {
			if !utf8.FullRune(b[i:]) {
				return b[:i]
			}
			return b
		}
	}
	return b
}
