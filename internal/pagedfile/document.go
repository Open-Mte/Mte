package pagedfile

import (
	"context"
	"errors"
	"io"
	"sync"
	"sync/atomic"
)

// ErrNoIndex is returned by Document record methods when the Document was
// opened without a RecordSplitter (e.g. pure byte/Hex mode).
var ErrNoIndex = errors.New("pagedfile: document has no record index")

// DocumentOptions configures a unified format-agnostic Document session.
type DocumentOptions struct {
	Store Options
	Index IndexOptions
	// Encoding sets the document's text encoding. Leave empty (EncodingAuto) to
	// auto-detect encoding and BOM from the first 64 KiB on open.
	Encoding Encoding
	// NewSplitter enables progressive SparseIndex record indexing when non-nil
	// (e.g. NewLineSplitter, NewCSVRecordSplitter, or a custom RecordSplitter).
	// Leave nil for pure byte-addressed editors such as Hex viewers/editors.
	NewSplitter func() RecordSplitter
	// NewSplitterForEncoding, when non-nil, takes precedence over NewSplitter
	// and selects the encoding-aware RecordSplitter factory (for example
	// NewLineSplitterForEncoding) using the detected or configured Encoding.
	NewSplitterForEncoding func(Encoding) func() RecordSplitter
}

// Document is the unified, format-agnostic large-file session combining a
// paged Store (64 KiB LRU), a byte-level PieceTable (O(1) delta undo), and an
// optional variable-stride SparseIndex that automatically stays in sync across
// Insert, Delete, Overwrite, Undo, Redo, Grow, Reload, and Save.
//
// Document itself implements ByteSource and can be passed directly into
// filesearch.ByteSource (or filesearch.DocumentSource) so searching always
// reflects live unsaved edits without polluting the viewport LRU.
type Document struct {
	store                  *Store
	pt                     *PieceTable
	configuredEnc          Encoding
	newSplitter            func() RecordSplitter
	newSplitterForEncoding func(Encoding) func() RecordSplitter
	indexOpts              IndexOptions
	index                  atomic.Pointer[SparseIndex]

	encMu    sync.RWMutex
	encoding Encoding
	bomLen   int

	editMu sync.Mutex // serializes PieceTable edits with SparseIndex.ApplyEdit / Reload
}

// OpenDocument opens path as a unified Document session. When opts.NewSplitter
// is non-nil, the initial viewport records are indexed synchronously (bounded
// by opts.Index.InitialRecords and opts.Index.InitialMaxBytes); call
// StartBackgroundIndex to finish indexing the remainder off the UI thread.
func OpenDocument(path string, opts DocumentOptions) (*Document, error) {
	st, err := Open(path, opts.Store)
	if err != nil {
		return nil, err
	}
	doc, err := newDocumentFromStore(st, opts)
	if err != nil {
		_ = st.Close()
		return nil, err
	}
	return doc, nil
}

// OpenDocumentReaderAt wraps an arbitrary io.ReaderAt of known byte size in a
// unified Document session.
func OpenDocumentReaderAt(r io.ReaderAt, size int64, opts DocumentOptions) (*Document, error) {
	st, err := OpenReaderAt(r, size, opts.Store)
	if err != nil {
		return nil, err
	}
	doc, err := newDocumentFromStore(st, opts)
	if err != nil {
		_ = st.Close()
		return nil, err
	}
	return doc, nil
}

func newDocumentFromStore(st *Store, opts DocumentOptions) (*Document, error) {
	pt, err := NewPieceTable(st)
	if err != nil {
		return nil, err
	}
	doc := &Document{
		store:                  st,
		pt:                     pt,
		configuredEnc:          opts.Encoding,
		newSplitter:            opts.NewSplitter,
		newSplitterForEncoding: opts.NewSplitterForEncoding,
		indexOpts:              opts.Index,
	}
	if err := doc.initEncodingAndIndexLocked(); err != nil {
		return nil, err
	}
	return doc, nil
}

func (d *Document) initEncodingAndIndexLocked() error {
	enc := d.configuredEnc
	bomLen := 0
	if enc == EncodingAuto {
		var err error
		enc, bomLen, err = DetectEncoding(d.store)
		if err != nil {
			return err
		}
	} else {
		if bom := enc.BOM(); len(bom) > 0 && d.store.Size() >= int64(len(bom)) {
			prefix := make([]byte, len(bom))
			n, err := d.store.ReadRawAt(prefix, 0)
			if err != nil && err != io.EOF {
				return err
			}
			bomLen = enc.DetectBOMPrefix(prefix[:n])
		}
	}
	d.encMu.Lock()
	d.encoding = enc
	d.bomLen = bomLen
	d.encMu.Unlock()

	splitterFn := d.newSplitter
	if d.newSplitterForEncoding != nil {
		splitterFn = d.newSplitterForEncoding(enc)
	}
	if splitterFn != nil {
		iopts := d.indexOpts
		if iopts.Encoding == EncodingAuto {
			iopts.Encoding = enc
		}
		if iopts.StartOffset == 0 && bomLen > 0 {
			iopts.StartOffset = int64(bomLen)
		}
		idx, err := NewSparseIndex(d.pt, splitterFn, iopts)
		if err != nil {
			return err
		}
		d.index.Store(idx)
	}
	return nil
}

// Encoding returns the document's active character encoding.
func (d *Document) Encoding() Encoding {
	d.encMu.RLock()
	defer d.encMu.RUnlock()
	return d.encoding
}

// BOMLen returns the leading BOM byte count skipped by record indexing (0, 2, or 3).
func (d *Document) BOMLen() int {
	d.encMu.RLock()
	defer d.encMu.RUnlock()
	return d.bomLen
}

// ContentStart returns the byte offset where logical text content begins (after any BOM).
func (d *Document) ContentStart() int64 { return int64(d.BOMLen()) }

// DecodeRecord decodes rec.Bytes from the document's Encoding into a UTF-8 string.
func (d *Document) DecodeRecord(rec RecordData) (string, error) {
	return d.Encoding().DecodeString(rec.Bytes)
}

// ReadRecordText reads recordIndex, applies encoding-safe truncation at
// maxRecordBytes, and decodes the record into a UTF-8 string.
func (d *Document) ReadRecordText(recordIndex int64, maxRecordBytes int) (text string, truncated bool, err error) {
	rec, err := d.ReadRecord(recordIndex, maxRecordBytes)
	if err != nil {
		return "", false, err
	}
	s, err := d.DecodeRecord(rec)
	if err != nil {
		return "", rec.Truncated, err
	}
	return s, rec.Truncated, nil
}

// ReadRecordRangeText reads up to count consecutive records starting at first
// and decodes each into a UTF-8 string.
func (d *Document) ReadRecordRangeText(first int64, count int, maxRecordBytes int) ([]string, error) {
	recs, err := d.ReadRecordRange(first, count, maxRecordBytes)
	if err != nil {
		return nil, err
	}
	enc := d.Encoding()
	out := make([]string, len(recs))
	for i, r := range recs {
		s, err := enc.DecodeString(r.Bytes)
		if err != nil {
			return nil, err
		}
		out[i] = s
	}
	return out, nil
}

// InsertText encodes utf8Text into the document's Encoding and inserts the raw
// bytes at logical byte offset off.
func (d *Document) InsertText(off int64, utf8Text string) error {
	if utf8Text == "" {
		return nil
	}
	raw, err := d.Encoding().EncodeString(utf8Text)
	if err != nil {
		return err
	}
	return d.Insert(off, raw)
}

// OverwriteText encodes utf8Text into the document's Encoding and overwrites
// the raw bytes starting at logical byte offset off.
func (d *Document) OverwriteText(off int64, utf8Text string) error {
	if utf8Text == "" {
		return nil
	}
	raw, err := d.Encoding().EncodeString(utf8Text)
	if err != nil {
		return err
	}
	return d.Overwrite(off, raw)
}

// Close closes the underlying Store and releases cached pages.
func (d *Document) Close() error { return d.store.Close() }

// Path returns the filesystem path for file-backed documents, or "".
func (d *Document) Path() string { return d.store.Path() }

// Store returns the underlying paged Store.
func (d *Document) Store() *Store { return d.store }

// PieceTable returns the underlying byte-level PieceTable.
func (d *Document) PieceTable() *PieceTable { return d.pt }

// Index returns the current SparseIndex, or nil if opened without a splitter.
func (d *Document) Index() *SparseIndex { return d.index.Load() }

// Len returns the current logical byte length of the document.
func (d *Document) Len() int64 { return d.pt.Len() }

// Size implements ByteSource and returns the current logical byte length.
func (d *Document) Size() int64 { return d.pt.Len() }

// PageSize implements ByteSource and returns the backing Store's page size.
func (d *Document) PageSize() int { return d.store.PageSize() }

// ReadAt reads logical bytes at off via the 64 KiB viewport LRU cache.
func (d *Document) ReadAt(p []byte, off int64) (int, error) { return d.pt.ReadAt(p, off) }

// ReadRawAt reads logical bytes at off while bypassing the viewport LRU cache.
func (d *Document) ReadRawAt(p []byte, off int64) (int, error) { return d.pt.ReadRawAt(p, off) }

// Slice reads up to n logical bytes starting at off via ReadAt.
func (d *Document) Slice(off int64, n int) ([]byte, error) { return d.pt.Slice(off, n) }

// Modified reports whether the document has unsaved changes.
func (d *Document) Modified() bool { return d.pt.Modified() }

// Version monotonically increments on every mutation, undo, redo, reload, or reset.
func (d *Document) Version() uint64 { return d.pt.Version() }

// CanUndo reports whether an undo step is available.
func (d *Document) CanUndo() bool { return d.pt.CanUndo() }

// CanRedo reports whether a redo step is available.
func (d *Document) CanRedo() bool { return d.pt.CanRedo() }

// CheckChange checks whether the backing file changed on disk.
func (d *Document) CheckChange() (ChangeKind, Fingerprint, error) { return d.store.CheckChange() }

// StartBackgroundIndex finishes indexing the remainder of the document off the
// UI thread. When no splitter is configured, returns an already-closed channel.
func (d *Document) StartBackgroundIndex(ctx context.Context, onProgress func(IndexProgress)) <-chan error {
	idx := d.index.Load()
	if idx == nil {
		done := make(chan error, 1)
		done <- nil
		close(done)
		return done
	}
	return idx.StartBackground(ctx, onProgress)
}

// IndexProgress returns the current indexing progress snapshot.
func (d *Document) IndexProgress() IndexProgress {
	idx := d.index.Load()
	if idx == nil {
		sz := d.Len()
		return IndexProgress{IndexedBytes: sz, TotalBytes: sz, Complete: true}
	}
	return idx.Progress()
}

// RecordCount returns the number of records currently indexed (0 if no index).
func (d *Document) RecordCount() int64 {
	idx := d.index.Load()
	if idx == nil {
		return 0
	}
	return idx.RecordCount()
}

// ReadRecord reads a single record at recordIndex (truncated at maxRecordBytes).
func (d *Document) ReadRecord(recordIndex int64, maxRecordBytes int) (RecordData, error) {
	idx := d.index.Load()
	if idx == nil {
		return RecordData{}, ErrNoIndex
	}
	return idx.ReadRecord(recordIndex, maxRecordBytes)
}

// ReadRecordRange reads up to count consecutive records starting at first.
func (d *Document) ReadRecordRange(first int64, count int, maxRecordBytes int) ([]RecordData, error) {
	idx := d.index.Load()
	if idx == nil {
		return nil, ErrNoIndex
	}
	return idx.ReadRecordRange(first, count, maxRecordBytes)
}

// LocateOffset maps a logical byte offset to its enclosing RecordSpan.
func (d *Document) LocateOffset(off int64) (RecordSpan, error) {
	idx := d.index.Load()
	if idx == nil {
		return RecordSpan{}, ErrNoIndex
	}
	return idx.LocateOffset(off)
}

// Insert inserts data at logical byte offset off and incrementally updates the
// record index (if enabled).
func (d *Document) Insert(off int64, data []byte) error {
	if len(data) == 0 {
		return nil
	}
	d.editMu.Lock()
	defer d.editMu.Unlock()
	if err := d.pt.Insert(off, data); err != nil {
		return err
	}
	startOverride := d.maybeRefreshBOMLocked(off)
	if idx := d.index.Load(); idx != nil {
		return idx.applyEdit(EditSpan{Offset: off, Deleted: 0, Inserted: int64(len(data))}, startOverride)
	}
	return nil
}

// Delete removes length bytes starting at logical byte offset off and
// incrementally updates the record index (if enabled).
func (d *Document) Delete(off, length int64) error {
	if length == 0 {
		return nil
	}
	d.editMu.Lock()
	defer d.editMu.Unlock()
	if err := d.pt.Delete(off, length); err != nil {
		return err
	}
	startOverride := d.maybeRefreshBOMLocked(off)
	if idx := d.index.Load(); idx != nil {
		return idx.applyEdit(EditSpan{Offset: off, Deleted: length, Inserted: 0}, startOverride)
	}
	return nil
}

// Overwrite replaces len(data) bytes starting at off (extending EOF if needed)
// and incrementally updates the record index (if enabled).
func (d *Document) Overwrite(off int64, data []byte) error {
	if len(data) == 0 {
		return nil
	}
	d.editMu.Lock()
	defer d.editMu.Unlock()
	beforeLen := d.pt.Len()
	if err := d.pt.Overwrite(off, data); err != nil {
		return err
	}
	startOverride := d.maybeRefreshBOMLocked(off)
	if idx := d.index.Load(); idx != nil {
		delLen := min(int64(len(data)), max(0, beforeLen-off))
		return idx.applyEdit(EditSpan{Offset: off, Deleted: delLen, Inserted: int64(len(data))}, startOverride)
	}
	return nil
}

// Undo reverts the most recent edit and incrementally synchronizes the record index.
func (d *Document) Undo() bool {
	d.editMu.Lock()
	defer d.editMu.Unlock()
	span, ok := d.pt.UndoSpan()
	if !ok {
		return false
	}
	startOverride := d.maybeRefreshBOMLocked(span.Offset)
	if idx := d.index.Load(); idx != nil {
		_ = idx.applyEdit(span, startOverride)
	}
	return true
}

// Redo reapplies the most recently undone edit and incrementally synchronizes
// the record index.
func (d *Document) Redo() bool {
	d.editMu.Lock()
	defer d.editMu.Unlock()
	span, ok := d.pt.RedoSpan()
	if !ok {
		return false
	}
	startOverride := d.maybeRefreshBOMLocked(span.Offset)
	if idx := d.index.Load(); idx != nil {
		_ = idx.applyEdit(span, startOverride)
	}
	return true
}

// maybeRefreshBOMLocked rechecks the leading BOM prefix when an edit touches
// bytes within the BOM range. Returns the new startOffset (>= 0) when BOMLen
// changed so SparseIndex stays in sync, or -1 if unchanged.
func (d *Document) maybeRefreshBOMLocked(editOff int64) int64 {
	d.encMu.RLock()
	enc := d.encoding
	curBOM := d.bomLen
	d.encMu.RUnlock()

	maxBOM := max(curBOM, len(enc.BOM()))
	if maxBOM == 0 || editOff >= int64(maxBOM) {
		return -1
	}
	newBOM := 0
	if bom := enc.BOM(); len(bom) > 0 && d.pt.Len() >= int64(len(bom)) {
		var prefix [4]byte
		n, err := d.pt.ReadRawAt(prefix[:len(bom)], 0)
		if err == nil || err == io.EOF {
			newBOM = enc.DetectBOMPrefix(prefix[:n])
		}
	}
	if newBOM != curBOM {
		d.encMu.Lock()
		d.bomLen = newBOM
		d.encMu.Unlock()
		return int64(newBOM)
	}
	return -1
}

// Grow refreshes an unmodified document when the backing file purely grew at
// EOF on disk, incrementally extending both PieceTable and SparseIndex.
func (d *Document) Grow(ctx context.Context, onProgress func(IndexProgress)) error {
	d.editMu.Lock()
	defer d.editMu.Unlock()
	if idx := d.index.Load(); idx != nil {
		return idx.Grow(ctx, onProgress)
	}
	oldSize, newSize, kind, err := d.store.RefreshSize()
	if err != nil {
		return err
	}
	if kind == ChangeNone || newSize <= oldSize {
		return nil
	}
	if kind == ChangeReplaced {
		return ErrExternalModified
	}
	if !d.pt.syncGrownOriginal(newSize) {
		return ErrExternalModified
	}
	return nil
}

// Reload reopens the backing file from disk (e.g. after CheckChange reports
// ChangeReplaced), discards unsaved edits, resets PieceTable, and rebuilds the
// initial viewport SparseIndex (call StartBackgroundIndex if !Complete()).
func (d *Document) Reload() error {
	d.editMu.Lock()
	defer d.editMu.Unlock()
	if err := d.store.Reopen(); err != nil {
		return err
	}
	return d.resetFromStoreLocked()
}

func (d *Document) resetFromStoreLocked() error {
	d.pt.ResetAfterSave()
	return d.initEncodingAndIndexLocked()
}

// Save atomically streams the document to disk via PieceTable.SaveAndReset.
// Because logical byte content is preserved across the reset, SparseIndex stays
// valid without requiring a full rescan. Returns ErrConcurrentEdit if the
// document is modified while streaming to disk.
func (d *Document) Save(ctx context.Context, opts SaveOptions) (Fingerprint, error) {
	return d.pt.SaveAndReset(ctx, opts)
}

// SaveTransformed atomically streams transformed bytes produced by writeFn
// (such as filesearch.ReplaceAll) over the backing file, reopens Store, resets
// PieceTable, and rebuilds the initial SparseIndex viewport.
//
// If the Document is modified concurrently while writeFn streams to disk,
// SaveTransformed aborts before renaming on disk and returns ErrConcurrentEdit.
func (d *Document) SaveTransformed(ctx context.Context, opts SaveOptions, writeFn func(w io.Writer) error) (Fingerprint, error) {
	if writeFn == nil {
		return Fingerprint{}, errors.New("pagedfile: nil writeFn")
	}
	startVersion := d.pt.Version()
	return d.store.saveAndReopenHooked(ctx, opts, func(w io.Writer) error {
		if err := writeFn(w); err != nil {
			return err
		}
		if d.pt.Version() != startVersion {
			return ErrConcurrentEdit
		}
		return nil
	}, func(commit func() (Fingerprint, error)) (Fingerprint, error) {
		d.editMu.Lock()
		defer d.editMu.Unlock()
		if d.pt.Version() != startVersion {
			return Fingerprint{}, ErrConcurrentEdit
		}
		fp, err := commit()
		if err != nil {
			return Fingerprint{}, err
		}
		if err := d.resetFromStoreLocked(); err != nil {
			return fp, err
		}
		return fp, nil
	})
}
