package filesearch

import (
	"bytes"
	"context"
	"errors"
	"io"
	"sync"
	"time"

	"mte/internal/pagedfile"
)

const (
	// DefaultScanChunkSize is the dedicated sequential read buffer size (256 KiB).
	// Reused in place across the entire file scan without touching the viewport LRU.
	DefaultScanChunkSize = 256 << 10
	// DefaultMaxMatches bounds retained match coordinates to prevent OOM on
	// high-frequency queries across GB-scale files.
	DefaultMaxMatches = 50_000
	// DefaultBatchSize is how many new matches accumulate before pushing a batch.
	DefaultBatchSize = 256
	// DefaultBatchInterval is the maximum delay between streaming progress callbacks.
	DefaultBatchInterval = 50 * time.Millisecond
	// DefaultHistogramBuckets is the default bucket count for scrollbar marks.
	DefaultHistogramBuckets = 256
)

// Source is a read-only random-access byte source scanned sequentially without
// polluting viewport LRU caches.
type Source interface {
	ReadScanAt(p []byte, off int64) (int, error)
	Size() int64
}

type storeSource struct{ s *pagedfile.Store }

func (s storeSource) ReadScanAt(p []byte, off int64) (int, error) { return s.s.ReadRawAt(p, off) }
func (s storeSource) Size() int64                                 { return s.s.Size() }

// StoreSource wraps a *pagedfile.Store so scanning calls ReadRawAt and never
// evicts hot pages from the 64 KiB viewport LRU cache.
func StoreSource(s *pagedfile.Store) Source { return storeSource{s: s} }

type pieceTableSource struct{ pt *pagedfile.PieceTable }

func (p pieceTableSource) ReadScanAt(b []byte, off int64) (int, error) { return p.pt.ReadRawAt(b, off) }
func (p pieceTableSource) Size() int64                                 { return p.pt.Len() }

// PieceTableSource wraps a *pagedfile.PieceTable so scanning sees live unsaved
// edits combined with original disk bytes without polluting the viewport LRU.
func PieceTableSource(pt *pagedfile.PieceTable) Source { return pieceTableSource{pt: pt} }

type byteSourceAdapter struct{ src pagedfile.ByteSource }

func (b byteSourceAdapter) ReadScanAt(p []byte, off int64) (int, error) {
	return b.src.ReadRawAt(p, off)
}
func (b byteSourceAdapter) Size() int64 { return b.src.Size() }

// ByteSource wraps any pagedfile.ByteSource (*Store, *PieceTable, or *Document)
// as a search Source that reads via ReadRawAt without polluting the viewport LRU.
func ByteSource(src pagedfile.ByteSource) Source { return byteSourceAdapter{src: src} }

// DocumentSource wraps a *pagedfile.Document so scanning sees live unsaved
// edits combined with original disk bytes without polluting the viewport LRU.
func DocumentSource(doc *pagedfile.Document) Source { return byteSourceAdapter{src: doc} }

type readerAtSource struct {
	r    io.ReaderAt
	size int64
}

func (r readerAtSource) ReadScanAt(p []byte, off int64) (int, error) {
	if off >= r.size {
		return 0, io.EOF
	}
	want := p
	eof := false
	if rem := r.size - off; int64(len(want)) > rem {
		want = want[:int(rem)]
		eof = true
	}
	total := 0
	for total < len(want) {
		n, err := r.r.ReadAt(want[total:], off+int64(total))
		total += n
		if err != nil {
			if err == io.EOF {
				return total, io.EOF
			}
			return total, err
		}
		if n == 0 {
			return total, io.EOF
		}
	}
	if eof {
		return total, io.EOF
	}
	return total, nil
}

func (r readerAtSource) Size() int64 { return r.size }

// ReaderSource wraps any io.ReaderAt with a known size as a search Source.
func ReaderSource(r io.ReaderAt, size int64) Source {
	return readerAtSource{r: r, size: max(0, size)}
}

// Match identifies a single matched byte span [Start, End) in the Source.
type Match struct {
	Start int64
	End   int64
}

// ScanOptions controls chunked streaming search and filtering.
type ScanOptions struct {
	ChunkSize        int           // Reusable scan buffer size (default 256 KiB).
	MaxMatches       int           // Hard cap on retained matches / filtered records (default 50,000).
	CountBeyondCap   bool          // Keep counting TotalMatches after hitting MaxMatches.
	BatchSize        int           // Matches per incremental callback batch (default 256).
	BatchInterval    time.Duration // Minimum interval for progress callbacks (default 50ms).
	HistogramBuckets int           // Scroll-mark distribution buckets (default 256; <0 disables).
	// RecordPredicate optionally refines FilterRecords matches (e.g. CSV per-column filter).
	// Only invoked on records that already pass the fast Matcher prefilter (or all records if Matcher is nil).
	RecordPredicate func(recordIndex int64, raw []byte) bool
	// MaxRecordBytes caps buffered record length during FilterRecords (default 1 MiB).
	MaxRecordBytes int
}

func (o ScanOptions) normalized() ScanOptions {
	if o.ChunkSize <= 0 {
		o.ChunkSize = DefaultScanChunkSize
	}
	if o.MaxMatches <= 0 {
		o.MaxMatches = DefaultMaxMatches
	}
	if o.BatchSize <= 0 {
		o.BatchSize = DefaultBatchSize
	}
	if o.BatchInterval <= 0 {
		o.BatchInterval = DefaultBatchInterval
	}
	if o.HistogramBuckets == 0 {
		o.HistogramBuckets = DefaultHistogramBuckets
	}
	if o.MaxRecordBytes <= 0 {
		o.MaxRecordBytes = pagedfile.DefaultMaxRecordBytes
	}
	return o
}

// ScanBatch is emitted incrementally during ScanAll.
type ScanBatch struct {
	NewMatches   []Match
	TotalMatches int64
	Capped       bool
	ScannedBytes int64
	TotalBytes   int64
	Done         bool
}

// ScanSummary is returned when ScanAll completes or hits MaxMatches.
type ScanSummary struct {
	Matches      []Match
	TotalMatches int64
	Capped       bool
	ScannedBytes int64
	TotalBytes   int64
	Buckets      []uint32
}

// FindNext scans forward from startOff using a dedicated reusable 256 KiB
// buffer and returns the very first match with Start >= startOff immediately.
func FindNext(ctx context.Context, src Source, m *Matcher, startOff int64, chunkSize int) (Match, bool, error) {
	if src == nil || m == nil {
		return Match{}, false, errors.New("filesearch: nil source or matcher")
	}
	size := src.Size()
	if startOff < 0 {
		startOff = 0
	}
	if startOff >= size {
		return Match{}, false, nil
	}
	if chunkSize <= 0 {
		chunkSize = DefaultScanChunkSize
	}
	overlap := m.OverlapBytes()
	// Include up to 4 bytes on both sides for WholeWord / regex boundary context.
	const wordCtx = 4
	tailGuard := overlap + wordCtx
	if chunkSize < tailGuard+wordCtx+64 {
		chunkSize = tailGuard + wordCtx + 64
	}
	buf := make([]byte, chunkSize)
	var scratch []byte
	enc := m.Encoding()
	utf16Mode := enc.IsUTF16()
	contentStart := detectSourceBOM(src, enc)

	emitFrom := max(startOff, contentStart)
	if utf16Mode && emitFrom%2 != 0 {
		emitFrom++
	}
	if emitFrom >= size {
		return Match{}, false, nil
	}
	for emitFrom < size {
		if err := ctx.Err(); err != nil {
			return Match{}, false, err
		}
		readOff := max(contentStart, emitFrom-wordCtx)
		if utf16Mode {
			readOff &^= 1
		}
		want := int64(len(buf))
		if rem := size - readOff; want > rem {
			want = rem
		}
		n, err := src.ReadScanAt(buf[:want], readOff)
		if err != nil && err != io.EOF {
			return Match{}, false, err
		}
		if n == 0 {
			break
		}
		minLocal := int(emitFrom - readOff)
		chunkEnd := readOff + int64(n)
		maxLocal := n
		if chunkEnd < size {
			maxLocal = chooseForwardChunkCut(buf[:n], minLocal, tailGuard, wordCtx, m.LineAligned(), enc)
		}

		var hit Match
		found := false
		m.ForEach(buf[:n], minLocal, maxLocal, &scratch, func(s, e int) bool {
			hit = Match{Start: readOff + int64(s), End: readOff + int64(e)}
			found = true
			return false
		})
		if found {
			return hit, true, nil
		}
		if chunkEnd >= size {
			break
		}
		nextEmit := readOff + int64(maxLocal)
		if nextEmit <= emitFrom {
			step := int64(enc.UnitBytes())
			nextEmit = emitFrom + step
		}
		emitFrom = nextEmit
	}
	return Match{}, false, nil
}

// FindPrev scans backward from beforeOff in 256 KiB windows and returns the
// nearest match strictly before beforeOff (Start < beforeOff).
func FindPrev(ctx context.Context, src Source, m *Matcher, beforeOff int64, chunkSize int) (Match, bool, error) {
	if src == nil || m == nil {
		return Match{}, false, errors.New("filesearch: nil source or matcher")
	}
	size := src.Size()
	if beforeOff > size {
		beforeOff = size
	}
	if beforeOff <= 0 {
		return Match{}, false, nil
	}
	if chunkSize <= 0 {
		chunkSize = DefaultScanChunkSize
	}
	overlap := m.OverlapBytes()
	const wordCtx = 4
	if chunkSize < overlap+wordCtx+64 {
		chunkSize = overlap + wordCtx + 64
	}
	buf := make([]byte, chunkSize)
	var scratch []byte
	enc := m.Encoding()
	utf16Mode := enc.IsUTF16()
	contentStart := detectSourceBOM(src, enc)
	if beforeOff <= contentStart {
		return Match{}, false, nil
	}

	// Window upper limit for match Start (exclusive).
	hiLimit := beforeOff
	alignedHi := false
	for hiLimit > contentStart {
		if err := ctx.Err(); err != nil {
			return Match{}, false, err
		}
		// Read a chunk ending at min(size, hiLimit + tailExtra) so matches
		// starting just before hiLimit have their full tail + WholeWord context.
		// When alignedHi is true, a single-line regex cannot cross the '\n'
		// immediately before hiLimit, so only wordCtx lookahead is needed.
		tailExtra := int64(overlap + wordCtx)
		if alignedHi && m.LineAligned() {
			tailExtra = wordCtx
		}
		readEnd := min(size, hiLimit+tailExtra)
		readOff := max(contentStart, readEnd-int64(len(buf)))
		if utf16Mode {
			readOff &^= 1
		}
		want := int(min(int64(len(buf)), readEnd-readOff))
		n, err := src.ReadScanAt(buf[:want], readOff)
		if err != nil && err != io.EOF {
			return Match{}, false, err
		}
		if n == 0 {
			break
		}
		minLocal := 0
		if readOff > contentStart {
			minLocal = min(n, wordCtx)
			if utf16Mode {
				minLocal &^= 1
			}
		}
		maxLocal := int(min(int64(n), hiLimit-readOff))
		nextAligned := false
		if readOff > contentStart && m.LineAligned() && minLocal < maxLocal {
			if afterNL, ok := findFirstNewlineEnd(buf[:n], minLocal, maxLocal, enc); ok && afterNL < maxLocal {
				minLocal = afterNL
				nextAligned = true
			}
		}

		var lastHit Match
		found := false
		m.ForEach(buf[:n], minLocal, maxLocal, &scratch, func(s, e int) bool {
			lastHit = Match{Start: readOff + int64(s), End: readOff + int64(e)}
			found = true
			return true
		})
		if found {
			return lastHit, true, nil
		}
		if readOff <= contentStart {
			break
		}
		nextHi := readOff + int64(minLocal)
		if nextHi >= hiLimit {
			nextHi = max(contentStart, hiLimit-int64(enc.UnitBytes()))
			nextAligned = false
		}
		hiLimit = nextHi
		alignedHi = nextAligned
	}
	return Match{}, false, nil
}

// ScanAll streams through src from byte 0 to EOF using a single reusable scan
// buffer (never polluting viewport LRU caches), invoking onBatch incrementally
// and capping stored matches at opts.MaxMatches.
func ScanAll(ctx context.Context, src Source, m *Matcher, opts ScanOptions, onBatch func(ScanBatch)) (ScanSummary, error) {
	if src == nil || m == nil {
		return ScanSummary{}, errors.New("filesearch: nil source or matcher")
	}
	opts = opts.normalized()
	size := src.Size()
	summary := ScanSummary{TotalBytes: size}
	if opts.HistogramBuckets > 0 {
		summary.Buckets = make([]uint32, opts.HistogramBuckets)
	}
	if size == 0 {
		if onBatch != nil {
			onBatch(ScanBatch{Done: true})
		}
		return summary, nil
	}

	overlap := m.OverlapBytes()
	const wordCtx = 4
	tailGuard := overlap + wordCtx
	chunkSize := max(opts.ChunkSize, tailGuard+wordCtx+64)
	buf := make([]byte, chunkSize)
	var scratch []byte
	enc := m.Encoding()
	utf16Mode := enc.IsUTF16()
	contentStart := detectSourceBOM(src, enc)

	var pending []Match
	lastReport := time.Now()
	emitFrom := contentStart
	lastMatchEnd := contentStart

	flushBatch := func(scanned int64, done bool) {
		if onBatch == nil {
			pending = pending[:0]
			return
		}
		var batchCopy []Match
		if len(pending) > 0 {
			batchCopy = append([]Match(nil), pending...)
			pending = pending[:0]
		}
		onBatch(ScanBatch{
			NewMatches:   batchCopy,
			TotalMatches: summary.TotalMatches,
			Capped:       summary.Capped,
			ScannedBytes: scanned,
			TotalBytes:   size,
			Done:         done,
		})
		lastReport = time.Now()
	}

	for emitFrom < size {
		if err := ctx.Err(); err != nil {
			return summary, err
		}
		readOff := max(contentStart, emitFrom-wordCtx)
		if utf16Mode {
			readOff &^= 1
		}
		want := int64(len(buf))
		if rem := size - readOff; want > rem {
			want = rem
		}
		n, err := src.ReadScanAt(buf[:want], readOff)
		if err != nil && err != io.EOF {
			return summary, err
		}
		if n == 0 {
			break
		}

		minLocal := int(emitFrom - readOff)
		chunkEnd := readOff + int64(n)
		maxLocal := n
		if chunkEnd < size {
			maxLocal = chooseForwardChunkCut(buf[:n], minLocal, tailGuard, wordCtx, m.LineAligned(), enc)
		}

		stopScan := false
		m.ForEach(buf[:n], minLocal, maxLocal, &scratch, func(s, e int) bool {
			absStart := readOff + int64(s)
			absEnd := readOff + int64(e)
			if absStart < lastMatchEnd {
				return true
			}
			lastMatchEnd = absEnd
			summary.TotalMatches++
			if len(summary.Buckets) > 0 {
				bi := int((float64(absStart) / float64(size)) * float64(len(summary.Buckets)))
				if bi >= len(summary.Buckets) {
					bi = len(summary.Buckets) - 1
				} else if bi < 0 {
					bi = 0
				}
				summary.Buckets[bi]++
			}
			if len(summary.Matches) < opts.MaxMatches {
				hit := Match{Start: absStart, End: absEnd}
				summary.Matches = append(summary.Matches, hit)
				pending = append(pending, hit)
			} else {
				summary.Capped = true
				if !opts.CountBeyondCap {
					stopScan = true
					return false
				}
			}
			return true
		})

		nextEmit := readOff + int64(maxLocal)
		if chunkEnd >= size {
			nextEmit = size
		} else if nextEmit <= emitFrom {
			nextEmit = emitFrom + int64(enc.UnitBytes())
		}
		summary.ScannedBytes = nextEmit
		emitFrom = nextEmit

		if stopScan {
			break
		}
		if len(pending) >= opts.BatchSize || (onBatch != nil && time.Since(lastReport) >= opts.BatchInterval) {
			flushBatch(summary.ScannedBytes, false)
		}
	}

	flushBatch(summary.ScannedBytes, true)
	return summary, nil
}

// FilterBatch is emitted incrementally during FilterRecords ("Show only matching lines/rows").
type FilterBatch struct {
	MatchedCount int
	Capped       bool
	ScannedBytes int64
	TotalBytes   int64
	Done         bool
}

// FilterResult holds the compact sparse record mapping for "Show only matching
// rows/lines" virtual scroll views (100k matched rows ≈ 800 KiB).
type FilterResult struct {
	mu           sync.RWMutex
	records      []int64
	capped       bool
	complete     bool
	scannedBytes int64
	totalBytes   int64
}

// Len returns the number of matched records currently available.
func (f *FilterResult) Len() int {
	f.mu.RLock()
	defer f.mu.RUnlock()
	return len(f.records)
}

// SourceRecord maps a virtual filtered row index [0..Len()-1] back to the real
// record index in SparseIndex (or -1 if out of bounds).
func (f *FilterResult) SourceRecord(visRow int) int64 {
	f.mu.RLock()
	defer f.mu.RUnlock()
	if visRow < 0 || visRow >= len(f.records) {
		return -1
	}
	return f.records[visRow]
}

// Snapshot returns a copy of all matched record indices.
func (f *FilterResult) Snapshot() []int64 {
	f.mu.RLock()
	defer f.mu.RUnlock()
	out := make([]int64, len(f.records))
	copy(out, f.records)
	return out
}

// Capped reports whether filtering hit ScanOptions.MaxMatches.
func (f *FilterResult) Capped() bool {
	f.mu.RLock()
	defer f.mu.RUnlock()
	return f.capped
}

// Complete reports whether the entire file has been scanned.
func (f *FilterResult) Complete() bool {
	f.mu.RLock()
	defer f.mu.RUnlock()
	return f.complete
}

// FilterRecords streams through src using a dedicated reusable 256 KiB buffer
// (never polluting the 64 KiB viewport LRU) and record boundaries produced by
// newSplitter, collecting only the compact matching record indices.
//
// Accepts any Source (StoreSource, PieceTableSource, or ReaderSource) so both
// read-only disk files and modified documents can be filtered uniformly.
// Either m (fast byte matcher), opts.RecordPredicate (custom per-record filter,
// such as CSV column filtering), or both may be provided.
func FilterRecords(
	ctx context.Context,
	src Source,
	newSplitter func() pagedfile.RecordSplitter,
	m *Matcher,
	opts ScanOptions,
	onBatch func(FilterBatch),
) (*FilterResult, error) {
	if src == nil {
		return nil, errors.New("filesearch: nil source")
	}
	if m == nil && opts.RecordPredicate == nil {
		return nil, errors.New("filesearch: matcher and predicate are both nil")
	}
	if newSplitter == nil {
		if m != nil {
			newSplitter = pagedfile.NewLineSplitterForEncoding(m.Encoding())
		} else {
			newSplitter = pagedfile.NewLineSplitter
		}
	}
	opts = opts.normalized()
	totalBytes := src.Size()
	res := &FilterResult{totalBytes: totalBytes}
	if totalBytes == 0 {
		res.complete = true
		if onBatch != nil {
			onBatch(FilterBatch{Done: true})
		}
		return res, nil
	}

	splitter := newSplitter()
	chunkBuf := make([]byte, opts.ChunkSize)
	var scratch []byte
	// carry holds the prefix of a record that started in a previous chunk (capped at MaxRecordBytes).
	var carry []byte
	carryTruncated := false

	var recIdx int64
	var pending []int64
	storedCount := 0
	lastReport := time.Now()
	stopped := false
	hitCap := false

	checkRecord := func(raw []byte) {
		matched := true
		if m != nil {
			matched = m.Contains(raw, &scratch)
		}
		if matched && opts.RecordPredicate != nil {
			matched = opts.RecordPredicate(recIdx, raw)
		}
		if matched {
			if storedCount+len(pending) >= opts.MaxMatches {
				hitCap = true
				stopped = true
				return
			}
			pending = append(pending, recIdx)
		}
		recIdx++
	}

	flush := func(scanned int64, done bool) {
		res.mu.Lock()
		if len(pending) > 0 {
			res.records = append(res.records, pending...)
			pending = pending[:0]
		}
		if hitCap {
			res.capped = true
		}
		res.scannedBytes = scanned
		if done {
			res.complete = !res.capped
		}
		storedCount = len(res.records)
		matchedCount := storedCount
		capped := res.capped
		res.mu.Unlock()

		if onBatch != nil {
			onBatch(FilterBatch{
				MatchedCount: matchedCount,
				Capped:       capped,
				ScannedBytes: scanned,
				TotalBytes:   totalBytes,
				Done:         done,
			})
		}
		lastReport = time.Now()
	}

	var off int64
	// Skip leading BOM bytes at byte 0 so record 0 starts cleanly on text content.
	if m != nil {
		off = detectSourceBOM(src, m.Encoding())
	}
	for off < totalBytes && !stopped {
		if err := ctx.Err(); err != nil {
			return res, err
		}
		want := int64(len(chunkBuf))
		if rem := totalBytes - off; want > rem {
			want = rem
		}
		n, err := src.ReadScanAt(chunkBuf[:want], off)
		if err != nil && err != io.EOF {
			return res, err
		}
		if n == 0 {
			break
		}

		chunk := chunkBuf[:n]
		segStart := 0
		splitter.Scan(off, chunk, func(endOff int64) bool {
			segEnd := int(endOff - off)
			if len(carry) == 0 && !carryTruncated {
				// Fast zero-copy path: entire record lives inside chunk.
				checkRecord(chunk[segStart:segEnd])
			} else {
				if !carryTruncated {
					room := opts.MaxRecordBytes - len(carry)
					piece := chunk[segStart:segEnd]
					if len(piece) > room {
						carry = append(carry, piece[:room]...)
					} else {
						carry = append(carry, piece...)
					}
				}
				checkRecord(carry)
				carry = carry[:0]
				carryTruncated = false
			}
			segStart = segEnd
			return !stopped
		})

		if !stopped && segStart < n {
			tail := chunk[segStart:n]
			if !carryTruncated {
				room := opts.MaxRecordBytes - len(carry)
				if len(tail) > room {
					carry = append(carry, tail[:room]...)
					carryTruncated = true
				} else {
					carry = append(carry, tail...)
				}
			}
		}

		off += int64(n)
		if len(pending) >= opts.BatchSize || (onBatch != nil && time.Since(lastReport) >= opts.BatchInterval) {
			flush(off, false)
		}
	}

	// Trailing record without terminating newline at EOF.
	if !stopped && (len(carry) > 0 || carryTruncated) {
		checkRecord(carry)
		carry = carry[:0]
	}

	flush(off, true)
	return res, nil
}

// detectSourceBOM returns the byte length of enc's leading BOM in src (0 if absent).
func detectSourceBOM(src Source, enc pagedfile.Encoding) int64 {
	bom := enc.BOM()
	if len(bom) == 0 || src.Size() < int64(len(bom)) {
		return 0
	}
	var buf [4]byte
	n, err := src.ReadScanAt(buf[:len(bom)], 0)
	if (err == nil || err == io.EOF) && n == len(bom) {
		return int64(enc.DetectBOMPrefix(buf[:n]))
	}
	return 0
}

// chooseForwardChunkCut selects the exclusive upper bound for match starts
// within chunk buf[:n] when more file bytes follow. For single-line regexes
// (or non-UTF-8 encodings), align cleanly on the last newline before the
// trailing wordCtx bytes so no line or multi-byte character is split mid-match;
// fall back to a clean character boundary near n-tailGuard if no newline exists.
func chooseForwardChunkCut(chunk []byte, minLocal, tailGuard, wordCtx int, lineAligned bool, enc pagedfile.Encoding) int {
	limit := len(chunk) - wordCtx
	if (lineAligned || !enc.IsUTF8Like()) && limit > minLocal {
		if afterNL, ok := findLastNewlineEnd(chunk, minLocal, limit, enc); ok {
			return afterNL
		}
	}
	cut := max(minLocal, len(chunk)-tailGuard)
	if enc.IsUTF16() {
		cut &^= 1
		if cut < minLocal {
			cut = minLocal
		}
		// Never split a UTF-16 surrogate pair across chunk boundaries.
		if cut > minLocal && !enc.IsCharBoundary(chunk, cut) && cut-2 >= minLocal {
			cut -= 2
		}
		return cut
	}
	if enc.IsMBCS() {
		aligned := len(enc.TrimTruncated(chunk[:cut]))
		if aligned >= minLocal {
			return aligned
		}
	}
	return cut
}

func findLastNewlineEnd(chunk []byte, minLocal, limit int, enc pagedfile.Encoding) (int, bool) {
	if !enc.IsUTF16() {
		if rel := bytes.LastIndexByte(chunk[minLocal:limit], '\n'); rel >= 0 {
			return minLocal + rel + 1, true
		}
		return 0, false
	}
	bigEndian := enc == pagedfile.EncodingUTF16BE
	// Scan backward on even 2-byte UTF-16 code-unit offsets.
	end := limit &^ 1
	for i := end - 2; i >= minLocal; i -= 2 {
		if !bigEndian {
			if chunk[i] == '\n' && chunk[i+1] == 0x00 {
				return i + 2, true
			}
		} else {
			if chunk[i] == 0x00 && chunk[i+1] == '\n' {
				return i + 2, true
			}
		}
	}
	return 0, false
}

func findFirstNewlineEnd(chunk []byte, minLocal, maxLocal int, enc pagedfile.Encoding) (int, bool) {
	if !enc.IsUTF16() {
		if rel := bytes.IndexByte(chunk[minLocal:maxLocal], '\n'); rel >= 0 {
			return minLocal + rel + 1, true
		}
		return 0, false
	}
	bigEndian := enc == pagedfile.EncodingUTF16BE
	start := minLocal
	if start%2 != 0 {
		start++
	}
	for i := start; i+1 < maxLocal; i += 2 {
		if !bigEndian {
			if chunk[i] == '\n' && chunk[i+1] == 0x00 {
				return i + 2, true
			}
		} else {
			if chunk[i] == 0x00 && chunk[i+1] == '\n' {
				return i + 2, true
			}
		}
	}
	return 0, false
}
