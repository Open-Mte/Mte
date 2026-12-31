package pagedfile

import (
	"context"
	"errors"
	"io"
	"slices"
	"sort"
	"sync"
)

// ErrConcurrentEdit is returned by PieceTable.SaveAndReset when the document is
// modified concurrently while a streaming save is in progress, preventing
// silent data loss.
var ErrConcurrentEdit = errors.New("pagedfile: document modified during save")

// EditSpan describes a logical byte mutation replacing [Offset, Offset+Deleted)
// with Inserted new bytes. Used to keep SparseIndex incrementally synchronized
// across Insert, Delete, Overwrite, Undo, and Redo.
type EditSpan struct {
	Offset   int64
	Deleted  int64
	Inserted int64
}

// PieceSource identifies whether a byte Piece resides in the original paged
// Store on disk or in the in-memory append-only add buffer.
type PieceSource uint8

const (
	SourceOriginal PieceSource = iota
	SourceAdded
)

// Piece describes a contiguous byte span in either the original Store or the
// in-memory add buffer.
type Piece struct {
	Source PieceSource
	Offset int64
	Length int64
}

// pieceDelta records only the local contiguous sub-slice of pieces replaced by
// a single edit (typically 1-4 pieces), giving O(1) memory per undo step rather
// than cloning the entire piece list.
type pieceDelta struct {
	startIdx   int
	oldPieces  []Piece
	newPieces  []Piece
	oldLen     int64
	newLen     int64
	oldStateID uint64
	newStateID uint64
	span       EditSpan
}

// PieceTable layers byte-level Overwrite, Insert, Delete, Undo, and Redo on top
// of a read-only paged Store without copying the underlying file into RAM.
// Ideal for GB-scale Hex editors and large byte/text editors.
type PieceTable struct {
	store *Store

	mu           sync.RWMutex
	pieces       []Piece
	pieceEnds    []int64 // cumulative logical end offset of each piece for O(log P) lookup
	addBuf       []byte
	length       int64
	undoStack    []pieceDelta
	redoStack    []pieceDelta
	version      uint64
	curStateID   uint64
	savedStateID uint64
	nextStateID  uint64
	maxUndoStep  int
}

// NewPieceTable initializes an unmodified PieceTable backed by store.
func NewPieceTable(store *Store) (*PieceTable, error) {
	if store == nil {
		return nil, errors.New("pagedfile: nil store")
	}
	size := store.Size()
	var pieces []Piece
	var ends []int64
	if size > 0 {
		pieces = []Piece{{Source: SourceOriginal, Offset: 0, Length: size}}
		ends = []int64{size}
	}
	return &PieceTable{
		store:       store,
		pieces:      pieces,
		pieceEnds:   ends,
		length:      size,
		maxUndoStep: 1000,
	}, nil
}

// Store returns the backing read-only Store.
func (pt *PieceTable) Store() *Store { return pt.store }

// Len returns the current logical byte length of the edited document.
func (pt *PieceTable) Len() int64 {
	pt.mu.RLock()
	defer pt.mu.RUnlock()
	return pt.length
}

// Size implements ByteSource and returns the current logical byte length.
func (pt *PieceTable) Size() int64 { return pt.Len() }

// PageSize implements ByteSource and returns the backing Store's page size.
func (pt *PieceTable) PageSize() int { return pt.store.PageSize() }

// Slice reads up to n logical bytes starting at off via ReadAt and returns a
// newly allocated slice containing the bytes read.
func (pt *PieceTable) Slice(off int64, n int) ([]byte, error) {
	if off < 0 || n < 0 {
		return nil, ErrNegativeOffset
	}
	if n == 0 {
		return nil, nil
	}
	length := pt.Len()
	if off >= length {
		return nil, io.EOF
	}
	if rem := length - off; int64(n) > rem {
		n = int(rem)
	}
	out := make([]byte, n)
	got, err := pt.ReadAt(out, off)
	if err != nil && err != io.EOF {
		return nil, err
	}
	return out[:got], nil
}

// Version monotonically increments on every mutation, undo, redo, or reset.
func (pt *PieceTable) Version() uint64 {
	pt.mu.RLock()
	defer pt.mu.RUnlock()
	return pt.version
}

// Modified reports whether the logical document differs from the last saved state.
// Undoing back to the saved state accurately reports false.
func (pt *PieceTable) Modified() bool {
	pt.mu.RLock()
	defer pt.mu.RUnlock()
	return pt.curStateID != pt.savedStateID
}

// MarkSaved records the current logical state as saved (without discarding undo
// history when the backing Store file itself has not been rewritten).
func (pt *PieceTable) MarkSaved() {
	pt.mu.Lock()
	pt.savedStateID = pt.curStateID
	pt.mu.Unlock()
}

// ResetAfterSave rebinds the PieceTable to a single clean SourceOriginal piece
// covering the current Store.Size() after Store.SaveAndReopen replaces the
// backing file on disk. Prior undo entries referencing old disk offsets are
// cleared so subsequent reads/undos never reference stale file positions.
func (pt *PieceTable) ResetAfterSave() {
	size := pt.store.Size()
	pt.mu.Lock()
	pt.resetLocked(size)
	pt.mu.Unlock()
}

func (pt *PieceTable) resetLocked(size int64) {
	if size > 0 {
		pt.pieces = []Piece{{Source: SourceOriginal, Offset: 0, Length: size}}
		pt.pieceEnds = []int64{size}
	} else {
		pt.pieces = nil
		pt.pieceEnds = nil
	}
	pt.addBuf = nil
	pt.length = size
	pt.undoStack = nil
	pt.redoStack = nil
	pt.nextStateID++
	pt.curStateID = pt.nextStateID
	pt.savedStateID = pt.curStateID
	pt.version++
}

// syncGrownOriginal updates an unmodified PieceTable after the backing Store
// purely grew on disk (via Store.RefreshSize). Returns false if the PieceTable
// has local modifications or undo history referencing prior offsets.
func (pt *PieceTable) syncGrownOriginal(newSize int64) bool {
	pt.mu.Lock()
	defer pt.mu.Unlock()
	if pt.curStateID != pt.savedStateID || len(pt.undoStack) > 0 || len(pt.redoStack) > 0 {
		return false
	}
	if newSize > 0 {
		pt.pieces = []Piece{{Source: SourceOriginal, Offset: 0, Length: newSize}}
		pt.pieceEnds = []int64{newSize}
	} else {
		pt.pieces = nil
		pt.pieceEnds = nil
	}
	pt.length = newSize
	pt.version++
	return true
}

// SaveAndReset streams the PieceTable atomically over the backing Store's file
// via Store.SaveAndReopen (safe on Windows, macOS, Linux, and symlinks) and
// resets the PieceTable cleanly to the newly saved file on success.
//
// If the PieceTable is edited concurrently while streaming to disk, SaveAndReset
// aborts before committing on disk and returns ErrConcurrentEdit so no edits
// are silently lost.
func (pt *PieceTable) SaveAndReset(ctx context.Context, opts SaveOptions) (Fingerprint, error) {
	startVersion := pt.Version()
	return pt.store.saveAndReopenHooked(ctx, opts, func(w io.Writer) error {
		if _, werr := pt.WriteTo(w); werr != nil {
			return werr
		}
		if pt.Version() != startVersion {
			return ErrConcurrentEdit
		}
		return nil
	}, func(commit func() (Fingerprint, error)) (Fingerprint, error) {
		pt.mu.Lock()
		defer pt.mu.Unlock()
		if pt.version != startVersion {
			return Fingerprint{}, ErrConcurrentEdit
		}
		fp, err := commit()
		if err != nil {
			return Fingerprint{}, err
		}
		pt.resetLocked(fp.Size)
		return fp, nil
	})
}

// CanUndo reports whether an undo step is available.
func (pt *PieceTable) CanUndo() bool {
	pt.mu.RLock()
	defer pt.mu.RUnlock()
	return len(pt.undoStack) > 0
}

// CanRedo reports whether a redo step is available.
func (pt *PieceTable) CanRedo() bool {
	pt.mu.RLock()
	defer pt.mu.RUnlock()
	return len(pt.redoStack) > 0
}

// Pieces returns a snapshot copy of the active piece list.
func (pt *PieceTable) Pieces() []Piece {
	pt.mu.RLock()
	defer pt.mu.RUnlock()
	return slices.Clone(pt.pieces)
}

// ReadAt reads logical bytes at off using Store's 64 KiB viewport LRU cache for
// original-file spans and the in-memory addBuf for modified spans.
func (pt *PieceTable) ReadAt(p []byte, off int64) (int, error) {
	return pt.readAtMode(p, off, false)
}

// ReadRawAt reads logical bytes at off while bypassing Store's viewport LRU
// cache (intended for sequential streaming search and save).
func (pt *PieceTable) ReadRawAt(p []byte, off int64) (int, error) {
	return pt.readAtMode(p, off, true)
}

func (pt *PieceTable) readAtMode(p []byte, off int64, raw bool) (int, error) {
	if off < 0 {
		return 0, ErrNegativeOffset
	}
	if len(p) == 0 {
		return 0, nil
	}
	pt.mu.RLock()
	if off >= pt.length {
		pt.mu.RUnlock()
		return 0, io.EOF
	}
	want := len(p)
	eof := false
	if rem := pt.length - off; int64(want) > rem {
		want = int(rem)
		eof = true
	}

	// Locate the first piece containing off in O(log P) via binary search.
	type readSeg struct {
		piece Piece
		inOff int64
		size  int
	}
	var segs []readSeg
	rem := want
	targetOff := off
	startIdx := sort.Search(len(pt.pieceEnds), func(i int) bool {
		return pt.pieceEnds[i] > targetOff
	})
	for i := startIdx; i < len(pt.pieces) && rem > 0; i++ {
		pc := pt.pieces[i]
		var cur int64
		if i > 0 {
			cur = pt.pieceEnds[i-1]
		}
		inOff := targetOff - cur
		avail := pc.Length - inOff
		take := int(min(int64(rem), avail))
		segs = append(segs, readSeg{piece: pc, inOff: inOff, size: take})
		targetOff += int64(take)
		rem -= take
	}
	// Copy added-buffer segments immediately while holding RLock.
	type diskJob struct {
		dstOff int
		srcOff int64
		size   int
	}
	var diskJobs []diskJob
	dstPos := 0
	for _, seg := range segs {
		if seg.piece.Source == SourceAdded {
			start := seg.piece.Offset + seg.inOff
			copy(p[dstPos:dstPos+seg.size], pt.addBuf[start:start+int64(seg.size)])
		} else {
			diskJobs = append(diskJobs, diskJob{
				dstOff: dstPos,
				srcOff: seg.piece.Offset + seg.inOff,
				size:   seg.size,
			})
		}
		dstPos += seg.size
	}
	pt.mu.RUnlock()

	for _, job := range diskJobs {
		var n int
		var err error
		if raw {
			n, err = pt.store.ReadRawAt(p[job.dstOff:job.dstOff+job.size], job.srcOff)
		} else {
			n, err = pt.store.ReadAt(p[job.dstOff:job.dstOff+job.size], job.srcOff)
		}
		if err != nil && err != io.EOF {
			return job.dstOff + n, err
		}
		if n < job.size {
			return job.dstOff + n, io.EOF
		}
	}

	if eof {
		return want, io.EOF
	}
	return want, nil
}

// Insert inserts data at logical byte offset off (0 <= off <= Len()).
func (pt *PieceTable) Insert(off int64, data []byte) error {
	if len(data) == 0 {
		return nil
	}
	pt.mu.Lock()
	defer pt.mu.Unlock()
	if off < 0 || off > pt.length {
		return ErrNegativeOffset
	}
	addOff := int64(len(pt.addBuf))
	pt.addBuf = append(pt.addBuf, data...)
	added := Piece{Source: SourceAdded, Offset: addOff, Length: int64(len(data))}
	pt.applyEditLocked(off, 0, added)
	return nil
}

// Delete removes length bytes starting at logical byte offset off.
func (pt *PieceTable) Delete(off, length int64) error {
	if length == 0 {
		return nil
	}
	pt.mu.Lock()
	defer pt.mu.Unlock()
	if off < 0 || length < 0 || off+length > pt.length {
		return ErrNegativeOffset
	}
	pt.applyEditLocked(off, length, Piece{})
	return nil
}

// Overwrite replaces len(data) bytes starting at off (extending EOF if off+len(data) > Len()).
func (pt *PieceTable) Overwrite(off int64, data []byte) error {
	if len(data) == 0 {
		return nil
	}
	pt.mu.Lock()
	defer pt.mu.Unlock()
	if off < 0 || off > pt.length {
		return ErrNegativeOffset
	}
	delLen := min(int64(len(data)), pt.length-off)
	addOff := int64(len(pt.addBuf))
	pt.addBuf = append(pt.addBuf, data...)
	added := Piece{Source: SourceAdded, Offset: addOff, Length: int64(len(data))}
	pt.applyEditLocked(off, delLen, added)
	return nil
}

// Undo reverts the most recent Insert, Delete, or Overwrite in O(1) undo memory.
func (pt *PieceTable) Undo() bool {
	_, ok := pt.UndoSpan()
	return ok
}

// UndoSpan reverts the most recent edit and returns the reverse EditSpan so
// callers (such as Document / SparseIndex) can update indices incrementally.
func (pt *PieceTable) UndoSpan() (EditSpan, bool) {
	pt.mu.Lock()
	defer pt.mu.Unlock()
	if len(pt.undoStack) == 0 {
		return EditSpan{}, false
	}
	d := pt.undoStack[len(pt.undoStack)-1]
	pt.undoStack = pt.undoStack[:len(pt.undoStack)-1]
	pt.redoStack = append(pt.redoStack, d)

	pt.pieces = slices.Replace(pt.pieces, d.startIdx, d.startIdx+len(d.newPieces), d.oldPieces...)
	pt.length = d.oldLen
	pt.curStateID = d.oldStateID
	pt.rebuildPieceEndsLocked()
	pt.version++
	rev := EditSpan{
		Offset:   d.span.Offset,
		Deleted:  d.span.Inserted,
		Inserted: d.span.Deleted,
	}
	return rev, true
}

// Redo reapplies the most recently undone edit.
func (pt *PieceTable) Redo() bool {
	_, ok := pt.RedoSpan()
	return ok
}

// RedoSpan reapplies the most recently undone edit and returns its EditSpan so
// callers (such as Document / SparseIndex) can update indices incrementally.
func (pt *PieceTable) RedoSpan() (EditSpan, bool) {
	pt.mu.Lock()
	defer pt.mu.Unlock()
	if len(pt.redoStack) == 0 {
		return EditSpan{}, false
	}
	d := pt.redoStack[len(pt.redoStack)-1]
	pt.redoStack = pt.redoStack[:len(pt.redoStack)-1]
	pt.undoStack = append(pt.undoStack, d)

	pt.pieces = slices.Replace(pt.pieces, d.startIdx, d.startIdx+len(d.oldPieces), d.newPieces...)
	pt.length = d.newLen
	pt.curStateID = d.newStateID
	pt.rebuildPieceEndsLocked()
	pt.version++
	return d.span, true
}

// WriteTo streams the full logical document into w using a single 256 KiB
// reusable buffer via Store.ReadRawAt (never polluting the viewport LRU).
func (pt *PieceTable) WriteTo(w io.Writer) (int64, error) {
	pt.mu.RLock()
	pieces := slices.Clone(pt.pieces)
	addLen := len(pt.addBuf)
	addSnapshot := pt.addBuf[:addLen:addLen]
	pt.mu.RUnlock()

	buf := make([]byte, DefaultIndexScanChunk)
	var written int64
	for _, pc := range pieces {
		if pc.Length <= 0 {
			continue
		}
		if pc.Source == SourceAdded {
			n, err := w.Write(addSnapshot[pc.Offset : pc.Offset+pc.Length])
			written += int64(n)
			if err != nil {
				return written, err
			}
			continue
		}
		rem := pc.Length
		off := pc.Offset
		for rem > 0 {
			chunk := int(min(int64(len(buf)), rem))
			nRead, err := pt.store.ReadRawAt(buf[:chunk], off)
			if nRead > 0 {
				nw, werr := w.Write(buf[:nRead])
				written += int64(nw)
				if werr != nil {
					return written, werr
				}
				rem -= int64(nRead)
				off += int64(nRead)
			}
			if err != nil {
				if err == io.EOF && rem == 0 {
					break
				}
				return written, err
			}
		}
	}
	return written, nil
}

func (pt *PieceTable) rebuildPieceEndsLocked() {
	if cap(pt.pieceEnds) < len(pt.pieces) {
		pt.pieceEnds = make([]int64, len(pt.pieces))
	} else {
		pt.pieceEnds = pt.pieceEnds[:len(pt.pieces)]
	}
	var sum int64
	for i, pc := range pt.pieces {
		sum += pc.Length
		pt.pieceEnds[i] = sum
	}
}

// applyEditLocked replaces [off, off+delLen) with ins, recording only the small
// local piece window in undoStack (O(1) memory per edit).
func (pt *PieceTable) applyEditLocked(off, delLen int64, ins Piece) {
	delEnd := off + delLen

	// Locate the minimal contiguous piece window [lo, hi) affected by [off, delEnd),
	// expanding by at most 1 piece on either side so adjacent coalescing stays exact.
	lo := sort.Search(len(pt.pieceEnds), func(i int) bool {
		return pt.pieceEnds[i] > off
	})
	if lo > 0 {
		lo--
	}
	hi := sort.Search(len(pt.pieceEnds), func(i int) bool {
		return pt.pieceEnds[i] > delEnd
	})
	if hi < len(pt.pieces) {
		hi++
	}
	if hi < lo {
		hi = lo
	}

	oldPieces := slices.Clone(pt.pieces[lo:hi])
	var cur int64
	if lo > 0 {
		cur = pt.pieceEnds[lo-1]
	}

	newPieces := make([]Piece, 0, len(oldPieces)+2)
	inserted := false
	appendMerged := func(pc Piece) {
		if pc.Length <= 0 {
			return
		}
		if n := len(newPieces); n > 0 {
			prev := &newPieces[n-1]
			if prev.Source == pc.Source && prev.Offset+prev.Length == pc.Offset {
				prev.Length += pc.Length
				return
			}
		}
		newPieces = append(newPieces, pc)
	}

	for _, pc := range oldPieces {
		pcEnd := cur + pc.Length
		if pcEnd <= off {
			appendMerged(pc)
		} else if cur >= delEnd {
			if !inserted {
				appendMerged(ins)
				inserted = true
			}
			appendMerged(pc)
		} else {
			if cur < off {
				appendMerged(Piece{Source: pc.Source, Offset: pc.Offset, Length: off - cur})
			}
			if !inserted {
				appendMerged(ins)
				inserted = true
			}
			if pcEnd > delEnd {
				delta := delEnd - cur
				appendMerged(Piece{Source: pc.Source, Offset: pc.Offset + delta, Length: pcEnd - delEnd})
			}
		}
		cur = pcEnd
	}
	if !inserted {
		appendMerged(ins)
	}

	oldLen := pt.length
	newLen := oldLen - delLen + ins.Length
	oldState := pt.curStateID
	pt.nextStateID++
	newState := pt.nextStateID

	if len(pt.undoStack) >= pt.maxUndoStep {
		copy(pt.undoStack, pt.undoStack[1:])
		pt.undoStack = pt.undoStack[:len(pt.undoStack)-1]
	}
	pt.undoStack = append(pt.undoStack, pieceDelta{
		startIdx:   lo,
		oldPieces:  oldPieces,
		newPieces:  newPieces,
		oldLen:     oldLen,
		newLen:     newLen,
		oldStateID: oldState,
		newStateID: newState,
		span: EditSpan{
			Offset:   off,
			Deleted:  delLen,
			Inserted: ins.Length,
		},
	})
	pt.redoStack = pt.redoStack[:0]

	pt.pieces = slices.Replace(pt.pieces, lo, hi, newPieces...)
	pt.length = newLen
	pt.curStateID = newState
	pt.rebuildPieceEndsLocked()
	pt.version++
}
