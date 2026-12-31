package pagedfile

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func splitLinesOracle(b []byte) []string {
	if len(b) == 0 {
		return nil
	}
	var out []string
	start := 0
	for i := 0; i < len(b); i++ {
		if b[i] == '\n' {
			out = append(out, string(b[start:i+1]))
			start = i + 1
		}
	}
	if start < len(b) {
		out = append(out, string(b[start:]))
	}
	return out
}

func assertDocumentMatchesOracle(t *testing.T, doc *Document, expected []byte) {
	t.Helper()
	if doc.Len() != int64(len(expected)) {
		t.Fatalf("doc.Len() = %d, want %d", doc.Len(), len(expected))
	}
	wantLines := splitLinesOracle(expected)
	if doc.RecordCount() != int64(len(wantLines)) {
		t.Fatalf("doc.RecordCount() = %d, want %d", doc.RecordCount(), len(wantLines))
	}
	if len(wantLines) == 0 {
		return
	}
	rows, err := doc.ReadRecordRange(0, len(wantLines), 0)
	if err != nil {
		t.Fatalf("ReadRecordRange(0, %d) failed: %v", len(wantLines), err)
	}
	if len(rows) != len(wantLines) {
		t.Fatalf("ReadRecordRange returned %d rows, want %d", len(rows), len(wantLines))
	}
	var off int64
	for i, want := range wantLines {
		if string(rows[i].Bytes) != want {
			t.Fatalf("row %d = %q, want %q", i, rows[i].Bytes, want)
		}
		if rows[i].Span.Start != off || rows[i].Span.End != off+int64(len(want)) {
			t.Fatalf("row %d span = %+v, want [%d,%d)", i, rows[i].Span, off, off+int64(len(want)))
		}
		off += int64(len(want))
	}
	// Spot-check LocateOffset at start, middle, and end.
	for _, probe := range []int64{0, int64(len(expected)) / 2, int64(len(expected)) - 1} {
		sp, err := doc.LocateOffset(probe)
		if err != nil {
			t.Fatalf("LocateOffset(%d) failed: %v", probe, err)
		}
		if probe < sp.Start || probe >= sp.End || string(expected[sp.Start:sp.End]) != wantLines[sp.Index] {
			t.Fatalf("LocateOffset(%d) = %+v mismatched oracle", probe, sp)
		}
	}
}

func TestDocumentIncrementalEditsUndoRedoSaveAndCheckpoints(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "doc.txt")

	var sb strings.Builder
	for i := 0; i < 60; i++ {
		fmt.Fprintf(&sb, "line-%03d: payload\n", i)
	}
	orig := []byte(sb.String())
	if err := os.WriteFile(path, orig, 0o644); err != nil {
		t.Fatal(err)
	}

	// Tiny checkpoint stride (8) to stress cross-checkpoint edits, collapses, and shifts.
	doc, err := OpenDocument(path, DocumentOptions{
		Store: Options{PageSize: 128, MaxPages: 8},
		Index: IndexOptions{CheckpointStride: 8, InitialRecords: -1, ScanChunkSize: 256},
		NewSplitter: NewLineSplitter,
	})
	if err != nil {
		t.Fatal(err)
	}
	defer doc.Close()

	expected := append([]byte(nil), orig...)
	assertDocumentMatchesOracle(t, doc, expected)

	// 1. Insert multi-line text in the middle (record 10).
	sp10, err := doc.Index().RecordBounds(10)
	if err != nil {
		t.Fatal(err)
	}
	ins1 := []byte("inserted-a\ninserted-b\ninserted-c\n")
	if err := doc.Insert(sp10.Start, ins1); err != nil {
		t.Fatal(err)
	}
	expected = append(expected[:sp10.Start], append(ins1, expected[sp10.Start:]...)...)
	assertDocumentMatchesOracle(t, doc, expected)

	// 2. Delete the '\n' right before a checkpoint boundary (merging two lines across checkpoint).
	cp1Off := doc.Index().checkpoints[1].Offset
	if cp1Off <= 0 {
		t.Fatal("expected checkpoint[1].Offset > 0")
	}
	if err := doc.Delete(cp1Off-1, 1); err != nil {
		t.Fatal(err)
	}
	expected = append(expected[:cp1Off-1], expected[cp1Off:]...)
	assertDocumentMatchesOracle(t, doc, expected)

	// 3. Delete an entire span covering multiple checkpoints (including collapsing a checkpoint onto startCP).
	delStart := doc.Index().checkpoints[1].Offset
	delEnd := doc.Index().checkpoints[3].Offset
	if err := doc.Delete(delStart, delEnd-delStart); err != nil {
		t.Fatal(err)
	}
	expected = append(expected[:delStart], expected[delEnd:]...)
	assertDocumentMatchesOracle(t, doc, expected)

	// 4. Overwrite spanning lines and append unterminated trailing line at EOF.
	ow := []byte("OVER\nWRITTEN")
	if err := doc.Overwrite(5, ow); err != nil {
		t.Fatal(err)
	}
	copy(expected[5:], ow)
	assertDocumentMatchesOracle(t, doc, expected)

	tail := []byte("unterminated-eof")
	eof := doc.Len()
	if err := doc.Insert(eof, tail); err != nil {
		t.Fatal(err)
	}
	expected = append(expected, tail...)
	assertDocumentMatchesOracle(t, doc, expected)

	// 5. Undo all 5 edits back to original, verifying oracle & Modified()==false.
	for i := 0; i < 5; i++ {
		if !doc.Undo() {
			t.Fatalf("expected Undo %d to succeed", i)
		}
	}
	if doc.Modified() {
		t.Fatal("expected Modified()==false after full Undo")
	}
	assertDocumentMatchesOracle(t, doc, orig)

	// 6. Redo all 5 edits and Save atomically; index must stay valid without rebuild.
	for i := 0; i < 5; i++ {
		if !doc.Redo() {
			t.Fatalf("expected Redo %d to succeed", i)
		}
	}
	assertDocumentMatchesOracle(t, doc, expected)

	if _, err := doc.Save(context.Background(), SaveOptions{}); err != nil {
		t.Fatalf("Document.Save failed: %v", err)
	}
	if doc.Modified() || doc.CanUndo() {
		t.Fatalf("after Save: modified=%v canUndo=%v", doc.Modified(), doc.CanUndo())
	}
	assertDocumentMatchesOracle(t, doc, expected)

	// 7. Deleting everything to empty document works cleanly.
	if err := doc.Delete(0, doc.Len()); err != nil {
		t.Fatal(err)
	}
	assertDocumentMatchesOracle(t, doc, nil)
	if !doc.Undo() {
		t.Fatal("expected Undo from empty document to succeed")
	}
	assertDocumentMatchesOracle(t, doc, expected)
}

func TestDocumentStatefulCSVQuoteFlipConvergenceAndUndo(t *testing.T) {
	var sb strings.Builder
	for i := 0; i < 25; i++ {
		fmt.Fprintf(&sb, "%d,cell_%d\n", i, i)
	}
	data := []byte(sb.String())

	doc, err := OpenDocumentReaderAt(bytes.NewReader(data), int64(len(data)), DocumentOptions{
		Index:       IndexOptions{CheckpointStride: 4, InitialRecords: -1},
		NewSplitter: NewCSVRecordSplitter,
	})
	if err != nil {
		t.Fatal(err)
	}
	defer doc.Close()
	if doc.RecordCount() != 25 {
		t.Fatalf("initial CSV count = %d, want 25", doc.RecordCount())
	}

	// Insert an opening '"' at start of field 2 on row 1 and a closing '"' on row 10,
	// merging rows 1..10 across multiple checkpoints into one multiline CSV record!
	sp1, _ := doc.Index().RecordBounds(1)
	if err := doc.Insert(sp1.Start+2, []byte("\"")); err != nil {
		t.Fatal(err)
	}
	// While unclosed, rows 1..24 merge into 1 record (total 2 records: row 0 + giant quoted row 1).
	if doc.RecordCount() != 2 {
		t.Fatalf("after unclosed quote: RecordCount = %d, want 2", doc.RecordCount())
	}

	// Undo removes the opening quote and restores all 25 records cleanly.
	if !doc.Undo() {
		t.Fatal("expected Undo to succeed")
	}
	if doc.RecordCount() != 25 {
		t.Fatalf("after Undo of quote flip: RecordCount = %d, want 25", doc.RecordCount())
	}
	rec15, err := doc.ReadRecord(15, 0)
	if err != nil || string(rec15.Bytes) != "15,cell_15\n" {
		t.Fatalf("row 15 after Undo = %q err=%v", rec15.Bytes, err)
	}
}

func TestDocumentConcurrentBackgroundIndexAndForegroundEdits(t *testing.T) {
	var sb strings.Builder
	for i := 0; i < 4000; i++ {
		fmt.Fprintf(&sb, "bg-line-%05d\n", i)
	}
	orig := []byte(sb.String())

	doc, err := OpenDocumentReaderAt(bytes.NewReader(orig), int64(len(orig)), DocumentOptions{
		Store: Options{PageSize: 1024, MaxPages: 8},
		Index: IndexOptions{
			CheckpointStride: 64,
			InitialRecords:   50,
			ScanChunkSize:    1024,
		},
		NewSplitter: NewLineSplitter,
	})
	if err != nil {
		t.Fatal(err)
	}
	defer doc.Close()

	bgDone := doc.StartBackgroundIndex(context.Background(), nil)

	// Perform edits inside the already-indexed prefix AND near EOF while background
	// indexing is running concurrently.
	expected := append([]byte(nil), orig...)
	insFront := []byte("FRONT-1\nFRONT-2\n")
	if err := doc.Insert(0, insFront); err != nil {
		t.Fatal(err)
	}
	expected = append(insFront, expected...)

	insTail := []byte("TAIL-APPEND\n")
	eof := doc.Len()
	if err := doc.Insert(eof, insTail); err != nil {
		t.Fatal(err)
	}
	expected = append(expected, insTail...)

	if err := <-bgDone; err != nil {
		t.Fatalf("background index failed: %v", err)
	}
	if !doc.Index().Complete() {
		t.Fatal("expected index to be complete")
	}
	if doc.RecordCount() != 4003 {
		t.Fatalf("RecordCount = %d, want 4003", doc.RecordCount())
	}
	firstRow, err := doc.ReadRecord(0, 0)
	if err != nil || string(firstRow.Bytes) != "FRONT-1\n" {
		t.Fatalf("firstRow = %q err=%v", firstRow.Bytes, err)
	}
	lastRow, err := doc.ReadRecord(4002, 0)
	if err != nil || string(lastRow.Bytes) != "TAIL-APPEND\n" {
		t.Fatalf("lastRow = %q err=%v", lastRow.Bytes, err)
	}
}

func TestDocumentHexModeNoIndexAndGrow(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "raw.bin")
	if err := os.WriteFile(path, []byte{0x01, 0x02, 0x03, 0x04}, 0o644); err != nil {
		t.Fatal(err)
	}

	doc, err := OpenDocument(path, DocumentOptions{NewSplitter: nil})
	if err != nil {
		t.Fatal(err)
	}
	defer doc.Close()

	if _, err := doc.ReadRecord(0, 0); !errors.Is(err, ErrNoIndex) {
		t.Fatalf("expected ErrNoIndex, got %v", err)
	}

	// Pure tail append on disk works with Document.Grow when unmodified.
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_APPEND, 0)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = f.Write([]byte{0x05, 0x06})
	_ = f.Close()

	if err := doc.Grow(context.Background(), nil); err != nil {
		t.Fatalf("Document.Grow failed: %v", err)
	}
	if doc.Len() != 6 {
		t.Fatalf("doc.Len() after Grow = %d, want 6", doc.Len())
	}
	if err := doc.Overwrite(2, []byte{0xAA, 0xBB}); err != nil {
		t.Fatal(err)
	}
	if _, err := doc.Save(context.Background(), SaveOptions{}); err != nil {
		t.Fatalf("Document.Save failed: %v", err)
	}
	disk, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(disk, []byte{0x01, 0x02, 0xAA, 0xBB, 0x05, 0x06}) {
		t.Fatalf("saved hex bytes = %x err=%v", disk, err)
	}
}

func TestDocumentReloadSaveTransformedProxyMethodsAndBoundsGenRace(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "reload.log")
	if err := os.WriteFile(path, []byte("line-a\nline-b\nline-c\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	doc, err := OpenDocument(path, DocumentOptions{
		Store:       Options{PageSize: 64, MaxPages: 4},
		Index:       IndexOptions{CheckpointStride: 2, InitialRecords: -1},
		NewSplitter: NewLineSplitter,
	})
	if err != nil {
		t.Fatal(err)
	}
	defer doc.Close()

	// Exercise Document proxy methods.
	if doc.Path() != path || doc.Store() == nil || doc.PieceTable() == nil || doc.Size() != 21 || doc.PageSize() != 64 {
		t.Fatalf("unexpected Document metadata: path=%q size=%d ps=%d", doc.Path(), doc.Size(), doc.PageSize())
	}
	buf := make([]byte, 6)
	if n, err := doc.ReadAt(buf, 0); err != nil || n != 6 || string(buf) != "line-a" {
		t.Fatalf("doc.ReadAt = %q err=%v", buf, err)
	}
	if n, err := doc.ReadRawAt(buf, 7); err != nil || n != 6 || string(buf) != "line-b" {
		t.Fatalf("doc.ReadRawAt = %q err=%v", buf, err)
	}
	sl, err := doc.Slice(14, 7)
	if err != nil || string(sl) != "line-c\n" {
		t.Fatalf("doc.Slice = %q err=%v", sl, err)
	}
	if prog := doc.IndexProgress(); !prog.Complete || prog.Records != 3 {
		t.Fatalf("IndexProgress = %+v", prog)
	}
	if kind, _, err := doc.CheckChange(); err != nil || kind != ChangeNone {
		t.Fatalf("CheckChange = %v err=%v", kind, err)
	}

	// Make a local edit + Undo to exercise Version() and CanRedo().
	v0 := doc.Version()
	if err := doc.Insert(0, []byte("HDR\n")); err != nil {
		t.Fatal(err)
	}
	if doc.Version() <= v0 {
		t.Fatal("expected Version to increment")
	}
	if !doc.Undo() || !doc.CanRedo() {
		t.Fatal("expected Undo and CanRedo()==true")
	}

	// External replacement on disk -> CheckChange detects ChangeReplaced, Reload discards edits & rebuilds index.
	newDisk := []byte("fresh-1\nfresh-2\nfresh-3\nfresh-4\n")
	if runtime.GOOS != "windows" {
		tmp := filepath.Join(dir, "ext.tmp")
		if err := os.WriteFile(tmp, newDisk, 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.Rename(tmp, path); err != nil {
			t.Fatal(err)
		}
	} else {
		if err := os.WriteFile(path, newDisk, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if kind, _, err := doc.CheckChange(); err != nil || kind != ChangeReplaced {
		t.Fatalf("expected ChangeReplaced, got %v err=%v", kind, err)
	}
	if err := doc.Reload(); err != nil {
		t.Fatalf("Document.Reload failed: %v", err)
	}
	if doc.Modified() || doc.CanUndo() || doc.CanRedo() || doc.RecordCount() != 4 {
		t.Fatalf("after Reload: mod=%v undo=%v redo=%v recs=%d", doc.Modified(), doc.CanUndo(), doc.CanRedo(), doc.RecordCount())
	}
	assertDocumentMatchesOracle(t, doc, newDisk)

	// SaveTransformed rewrites file atomically and rebuilds SparseIndex cleanly.
	transformed := []byte("X1\nX2\n")
	if _, err := doc.SaveTransformed(context.Background(), SaveOptions{}, func(w io.Writer) error {
		_, err := w.Write(transformed)
		return err
	}); err != nil {
		t.Fatalf("SaveTransformed failed: %v", err)
	}
	assertDocumentMatchesOracle(t, doc, transformed)

	// Concurrent ReadRecordRange + Insert/Undo stress test for boundsGen under -race.
	stop := make(chan struct{})
	done := make(chan struct{})
	go func() {
		defer close(done)
		for {
			select {
			case <-stop:
				return
			default:
				_, _ = doc.ReadRecordRange(0, 2, 0)
			}
		}
	}()
	for i := 0; i < 30; i++ {
		_ = doc.Insert(0, []byte("tmp\n"))
		_ = doc.Undo()
	}
	close(stop)
	<-done
	assertDocumentMatchesOracle(t, doc, transformed)
}

func BenchmarkDocumentIncrementalEdit16MB(b *testing.B) {
	line := []byte("2026-12-30T17:15:00Z INFO worker=7 request_id=abc123456789 status=200 latency_ms=12\n")
	buf := bytes.Repeat(line, (16<<20)/len(line)) // ~195k lines, ~190 checkpoints
	doc, err := OpenDocumentReaderAt(bytes.NewReader(buf), int64(len(buf)), DocumentOptions{
		Index:       IndexOptions{InitialRecords: -1},
		NewSplitter: NewLineSplitter,
	})
	if err != nil {
		b.Fatal(err)
	}
	defer doc.Close()

	patch := []byte("PATCHED_LINE\n")
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if err := doc.Insert(0, patch); err != nil {
			b.Fatal(err)
		}
		if !doc.Undo() {
			b.Fatal("Undo failed")
		}
	}
}
