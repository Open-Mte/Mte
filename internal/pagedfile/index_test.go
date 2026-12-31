package pagedfile

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf8"
)

func TestSparseIndexLineProgressiveAndGrow(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "huge.log")
	var sb strings.Builder
	const totalLines = 5000
	for i := 0; i < totalLines; i++ {
		fmt.Fprintf(&sb, "row-%05d payload=value-%d\n", i, i*7)
	}
	// Add a trailing line without newline to verify EOF handling and Grow merge.
	sb.WriteString("partial-tail")
	if err := os.WriteFile(path, []byte(sb.String()), 0o644); err != nil {
		t.Fatal(err)
	}

	st, err := Open(path, Options{PageSize: 4096, MaxPages: 16})
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	// Synchronously index only first 250 lines with checkpoint stride 64.
	idx, err := NewSparseIndex(st, NewLineSplitter, IndexOptions{
		CheckpointStride: 64,
		InitialRecords:   250,
		ScanChunkSize:    8192,
	})
	if err != nil {
		t.Fatal(err)
	}
	if idx.Complete() || idx.RecordCount() != 250 {
		t.Fatalf("initial sync index: complete=%v count=%d, want false/250", idx.Complete(), idx.RecordCount())
	}
	// Indexing via ReadRawAt must NOT have polluted the viewport LRU.
	if st.Stats().PagesCached != 0 {
		t.Fatalf("indexing polluted viewport LRU: %+v", st.Stats())
	}

	// Finish indexing in background.
	progressCalls := 0
	if err := <-idx.StartBackground(context.Background(), func(IndexProgress) {
		progressCalls++
	}); err != nil {
		t.Fatalf("background index failed: %v", err)
	}
	if !idx.Complete() || idx.RecordCount() != totalLines+1 {
		t.Fatalf("after background index: complete=%v count=%d want true/%d", idx.Complete(), idx.RecordCount(), totalLines+1)
	}
	if progressCalls == 0 {
		t.Fatal("expected at least one progress callback")
	}

	// Verify random-access reads and LocateOffset across sparse checkpoints.
	rows, err := idx.ReadRecordRange(4321, 5, 0)
	if err != nil || len(rows) != 5 {
		t.Fatalf("ReadRecordRange(4321,5): len=%d err=%v", len(rows), err)
	}
	want4321 := fmt.Sprintf("row-%05d payload=value-%d\n", 4321, 4321*7)
	if string(rows[0].Bytes) != want4321 {
		t.Fatalf("row 4321 = %q, want %q", rows[0].Bytes, want4321)
	}
	located, err := idx.LocateOffset(rows[0].Span.Start + 5)
	if err != nil || located.Index != 4321 || located != rows[0].Span {
		t.Fatalf("LocateOffset got %+v err=%v, want %+v", located, err, rows[0].Span)
	}

	// Verify trailing unterminated record.
	lastRec, err := idx.ReadRecord(totalLines, 0)
	if err != nil || string(lastRec.Bytes) != "partial-tail" {
		t.Fatalf("trailing record = %q err=%v", lastRec.Bytes, err)
	}

	// External tail append completes "partial-tail" and adds 2 more lines.
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_APPEND, 0)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = f.WriteString("-completed\nline-extra-1\nline-extra-2\n")
	_ = f.Close()

	if err := idx.Grow(context.Background(), nil); err != nil {
		t.Fatalf("Grow failed: %v", err)
	}
	if idx.RecordCount() != totalLines+3 {
		t.Fatalf("after Grow count = %d, want %d", idx.RecordCount(), totalLines+3)
	}
	grown, err := idx.ReadRecordRange(totalLines, 3, 0)
	if err != nil || len(grown) != 3 {
		t.Fatalf("ReadRecordRange after Grow: len=%d err=%v", len(grown), err)
	}
	if string(grown[0].Bytes) != "partial-tail-completed\n" || string(grown[2].Bytes) != "line-extra-2\n" {
		t.Fatalf("unexpected grown rows: %q / %q", grown[0].Bytes, grown[2].Bytes)
	}
}

func TestSparseIndexCSVQuotedMultilineAndTruncation(t *testing.T) {
	csvData := "id,note,amount\n" +
		"1,\"line one\nline two\n\"\"quoted\"\"\",12.50\n" +
		"2,\"plain, comma\",99.00\n" +
		"3,\"multi\n\nblank\",0.50\n"

	st, err := OpenReaderAt(bytes.NewReader([]byte(csvData)), int64(len(csvData)), Options{
		PageSize: 16, // tiny page size to stress cross-page quote state
		MaxPages: 4,
	})
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	idx, err := NewSparseIndex(st, NewCSVRecordSplitter, IndexOptions{
		CheckpointStride: 2,
		InitialRecords:   -1,
		ScanChunkSize:    17, // awkward chunk size crossing quote boundaries
	})
	if err != nil {
		t.Fatal(err)
	}
	if !idx.Complete() || idx.RecordCount() != 4 {
		t.Fatalf("CSV records = %d complete=%v, want 4/true", idx.RecordCount(), idx.Complete())
	}

	rec1, err := idx.ReadRecord(1, 0)
	if err != nil {
		t.Fatal(err)
	}
	want1 := "1,\"line one\nline two\n\"\"quoted\"\"\",12.50\n"
	if string(rec1.Bytes) != want1 {
		t.Fatalf("CSV record 1 = %q, want %q", rec1.Bytes, want1)
	}

	// Verify maxRecordBytes truncation protection.
	trunc, err := idx.ReadRecord(1, 10)
	if err != nil || !trunc.Truncated || len(trunc.Bytes) != 10 {
		t.Fatalf("expected truncated 10-byte record, got len=%d truncated=%v err=%v", len(trunc.Bytes), trunc.Truncated, err)
	}
}

func TestSparseIndexCSVBareMidFieldQuote(t *testing.T) {
	csvData := "id,title,price\n" +
		"1,15\" MacBook Pro,9999\n" +
		"2,\"quoted \"\"inner\"\"\nline2\",88\n" +
		"3,plain,10\n"

	st, err := OpenReaderAt(bytes.NewReader([]byte(csvData)), int64(len(csvData)), Options{
		PageSize: 16,
		MaxPages: 4,
	})
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	idx, err := NewSparseIndex(st, NewCSVRecordSplitter, IndexOptions{
		CheckpointStride: 2,
		InitialRecords:   -1,
		ScanChunkSize:    13, // awkward prime chunk size crossing "" and bare "
	})
	if err != nil {
		t.Fatal(err)
	}
	if !idx.Complete() || idx.RecordCount() != 4 {
		t.Fatalf("bare quote CSV record count = %d complete=%v, want 4/true", idx.RecordCount(), idx.Complete())
	}
	rec1, err := idx.ReadRecord(1, 0)
	if err != nil || string(rec1.Bytes) != "1,15\" MacBook Pro,9999\n" {
		t.Fatalf("rec 1 = %q err=%v", rec1.Bytes, err)
	}
	rec2, err := idx.ReadRecord(2, 0)
	if err != nil || string(rec2.Bytes) != "2,\"quoted \"\"inner\"\"\nline2\",88\n" {
		t.Fatalf("rec 2 = %q err=%v", rec2.Bytes, err)
	}
	rec3, err := idx.ReadRecord(3, 0)
	if err != nil || string(rec3.Bytes) != "3,plain,10\n" {
		t.Fatalf("rec 3 = %q err=%v", rec3.Bytes, err)
	}
}

func TestSparseIndexInitialMaxBytesAndConcurrentGrow(t *testing.T) {
	// 1. Single huge line with no newlines must stop synchronously at InitialMaxBytes.
	singleLine := bytes.Repeat([]byte("A"), 64*1024)
	stMem, err := OpenReaderAt(bytes.NewReader(singleLine), int64(len(singleLine)), Options{})
	if err != nil {
		t.Fatal(err)
	}
	defer stMem.Close()

	idxMem, err := NewSparseIndex(stMem, NewLineSplitter, IndexOptions{
		InitialRecords:  4096,
		InitialMaxBytes: 4096,
		ScanChunkSize:   2048,
	})
	if err != nil {
		t.Fatal(err)
	}
	if idxMem.Complete() || idxMem.Progress().IndexedBytes != 4096 {
		t.Fatalf("expected InitialMaxBytes to cap sync open at 4096, got %+v", idxMem.Progress())
	}
	if err := <-idxMem.StartBackground(context.Background(), nil); err != nil {
		t.Fatal(err)
	}
	if !idxMem.Complete() || idxMem.RecordCount() != 1 {
		t.Fatalf("after background completion: complete=%v records=%d", idxMem.Complete(), idxMem.RecordCount())
	}

	// 2. Concurrent StartBackground + Grow must serialize safely under -race.
	dir := t.TempDir()
	path := filepath.Join(dir, "concurrent.log")
	initial := bytes.Repeat([]byte("log-entry-line-content\n"), 2000)
	if err := os.WriteFile(path, initial, 0o644); err != nil {
		t.Fatal(err)
	}
	st, err := Open(path, Options{PageSize: 4096, MaxPages: 8})
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	idx, err := NewSparseIndex(st, NewLineSplitter, IndexOptions{
		CheckpointStride: 64,
		InitialRecords:   50,
		ScanChunkSize:    2048,
	})
	if err != nil {
		t.Fatal(err)
	}
	bgDone := idx.StartBackground(context.Background(), nil)

	f, err := os.OpenFile(path, os.O_WRONLY|os.O_APPEND, 0)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = f.Write(bytes.Repeat([]byte("appended-line\n"), 500))
	_ = f.Close()

	if err := idx.Grow(context.Background(), nil); err != nil {
		t.Fatalf("concurrent Grow failed: %v", err)
	}
	if err := <-bgDone; err != nil {
		t.Fatalf("background index failed: %v", err)
	}
	if !idx.Complete() || idx.RecordCount() != 2500 {
		t.Fatalf("expected 2500 complete records after concurrent Grow, got complete=%v count=%d", idx.Complete(), idx.RecordCount())
	}
}

func TestSparseIndexGiantSingleLineBoundedReadAndProvisionalOpen(t *testing.T) {
	// 512 KiB single-line file with no newlines (simulates multi-GB minified JSON).
	const totalSize = 512 * 1024
	singleLine := bytes.Repeat([]byte("J"), totalSize)
	st, err := OpenReaderAt(bytes.NewReader(singleLine), int64(len(singleLine)), Options{
		PageSize: 4096,
		MaxPages: 8,
	})
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	// Sync open stops at InitialMaxBytes = 16 KiB and exposes provisional record 0 immediately.
	idx, err := NewSparseIndex(st, NewLineSplitter, IndexOptions{
		InitialRecords:  4096,
		InitialMaxBytes: 16 * 1024,
		ScanChunkSize:   4096,
	})
	if err != nil {
		t.Fatal(err)
	}
	if idx.Complete() {
		t.Fatal("expected incomplete index immediately after InitialMaxBytes cap")
	}
	if idx.RecordCount() != 1 {
		t.Fatalf("expected provisional RecordCount=1 before background scan finishes, got %d", idx.RecordCount())
	}

	// Reading record 0 before background completion must return truncated prefix without scanning 512 KiB.
	recEarly, err := idx.ReadRecord(0, 8192)
	if err != nil {
		t.Fatalf("provisional ReadRecord(0) failed: %v", err)
	}
	if !recEarly.Truncated || len(recEarly.Bytes) != 8192 {
		t.Fatalf("provisional ReadRecord(0): len=%d truncated=%v, want 8192/true", len(recEarly.Bytes), recEarly.Truncated)
	}
	if misses := st.Stats().Misses; misses > 4 {
		t.Fatalf("provisional giant-line read touched too many LRU pages: misses=%d", misses)
	}

	// Finish background indexing, then verify ReadRecord(0, 8192) still stops early and does not thrash LRU.
	if err := <-idx.StartBackground(context.Background(), nil); err != nil {
		t.Fatal(err)
	}
	if !idx.Complete() || idx.RecordCount() != 1 {
		t.Fatalf("after background completion: complete=%v count=%d", idx.Complete(), idx.RecordCount())
	}
	missesBefore := st.Stats().Misses
	recFull, err := idx.ReadRecord(0, 8192)
	if err != nil {
		t.Fatalf("complete ReadRecord(0) failed: %v", err)
	}
	if !recFull.Truncated || len(recFull.Bytes) != 8192 {
		t.Fatalf("complete ReadRecord(0): len=%d truncated=%v, want 8192/true", len(recFull.Bytes), recFull.Truncated)
	}
	if delta := st.Stats().Misses - missesBefore; delta > 4 {
		t.Fatalf("bounded giant-line read scanned beyond cap: extra LRU misses=%d", delta)
	}

	// LocateOffset on giant single line must work cleanly without scanning all 512 KiB into LRU.
	missesBeforeLoc := st.Stats().Misses
	loc, err := idx.LocateOffset(100)
	if err != nil || loc.Index != 0 || loc.Start != 0 {
		t.Fatalf("LocateOffset(100) on giant line = %+v err=%v", loc, err)
	}
	if delta := st.Stats().Misses - missesBeforeLoc; delta > 6 {
		t.Fatalf("LocateOffset on giant line thrashed LRU: extra misses=%d", delta)
	}
}

func TestSparseIndexMixedGiantRowContinuationAndUTF8Truncation(t *testing.T) {
	// Row 0, 1: normal; Row 2: 64 KiB Chinese text; Row 3, 4: normal.
	giantUTF8 := strings.Repeat("中", 22000) + "\n" // 66,001 bytes
	content := "row0\nrow1\n" + giantUTF8 + "row3\nrow4\n"

	st, err := OpenReaderAt(bytes.NewReader([]byte(content)), int64(len(content)), Options{
		PageSize: 4096,
		MaxPages: 8,
	})
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	idx, err := NewSparseIndex(st, NewLineSplitter, IndexOptions{InitialRecords: -1})
	if err != nil {
		t.Fatal(err)
	}
	if idx.RecordCount() != 5 {
		t.Fatalf("RecordCount = %d, want 5", idx.RecordCount())
	}

	// Request all 5 rows with maxRecordBytes = 100 (intentionally NOT a multiple of 3 bytes!).
	rows, err := idx.ReadRecordRange(0, 5, 100)
	if err != nil {
		t.Fatalf("ReadRecordRange failed: %v", err)
	}
	if len(rows) != 5 {
		t.Fatalf("expected all 5 rows (including rows 3 & 4 after giant row 2), got %d", len(rows))
	}
	if string(rows[0].Bytes) != "row0\n" || string(rows[1].Bytes) != "row1\n" {
		t.Fatalf("unexpected rows 0..1: %q / %q", rows[0].Bytes, rows[1].Bytes)
	}
	if !rows[2].Truncated || len(rows[2].Bytes) != 99 || !utf8.Valid(rows[2].Bytes) {
		t.Fatalf("giant UTF-8 row 2 not cleanly truncated: truncated=%v len=%d valid=%v",
			rows[2].Truncated, len(rows[2].Bytes), utf8.Valid(rows[2].Bytes))
	}
	if string(rows[3].Bytes) != "row3\n" || string(rows[4].Bytes) != "row4\n" {
		t.Fatalf("rows after giant row lost/corrupted: %q / %q", rows[3].Bytes, rows[4].Bytes)
	}
	// Fast-skipping the 66 KiB tail of row 2 via ReadRawAt must not thrash LRU.
	if misses := st.Stats().Misses; misses > 6 {
		t.Fatalf("mixed giant row read thrashed viewport LRU: misses=%d", misses)
	}
}

func TestSparseIndexTSVDelimiterProvisionalLocateEditAndCancel(t *testing.T) {
	// 1. Custom TSV delimiter via NewDelimitedCSVRecordSplitter('\t').
	tsv := "id\tnote\tval\n1\t\"a\nb\"\t10\n2\tplain\t20\n"
	stTSV, err := OpenReaderAt(bytes.NewReader([]byte(tsv)), int64(len(tsv)), Options{PageSize: 16, MaxPages: 4})
	if err != nil {
		t.Fatal(err)
	}
	defer stTSV.Close()

	idxTSV, err := NewSparseIndex(stTSV, NewDelimitedCSVRecordSplitter('\t'), IndexOptions{
		CheckpointStride: 2,
		InitialRecords:   -1,
		ScanChunkSize:    11,
	})
	if err != nil {
		t.Fatal(err)
	}
	if idxTSV.Source() != stTSV || idxTSV.Stride() != 2 || idxTSV.CheckpointCount() < 2 || idxTSV.RecordCount() != 3 {
		t.Fatalf("TSV index meta unexpected: stride=%d cps=%d recs=%d", idxTSV.Stride(), idxTSV.CheckpointCount(), idxTSV.RecordCount())
	}
	rec1, err := idxTSV.ReadRecord(1, 0)
	if err != nil || string(rec1.Bytes) != "1\t\"a\nb\"\t10\n" {
		t.Fatalf("TSV rec 1 = %q err=%v", rec1.Bytes, err)
	}
	// Second call hits hot boundsCache fast path.
	spans, err := idxTSV.RecordBoundsRange(0, 3)
	if err != nil || len(spans) != 3 {
		t.Fatalf("RecordBoundsRange = %+v err=%v", spans, err)
	}
	spansHit, err := idxTSV.RecordBoundsRange(0, 3)
	if err != nil || len(spansHit) != 3 || spansHit[1] != spans[1] {
		t.Fatalf("RecordBoundsRange cache hit = %+v err=%v", spansHit, err)
	}

	// 2. Provisional giant single-line LocateOffset + ApplyEdit inserting '\n' + StartBackground cancel.
	giant := bytes.Repeat([]byte("Z"), 64*1024)
	doc, err := OpenDocumentReaderAt(bytes.NewReader(giant), int64(len(giant)), DocumentOptions{
		Store: Options{PageSize: 4096, MaxPages: 4},
		Index: IndexOptions{InitialRecords: 100, InitialMaxBytes: 8192, ScanChunkSize: 4096},
		NewSplitter: NewLineSplitter,
	})
	if err != nil {
		t.Fatal(err)
	}
	defer doc.Close()

	// LocateOffset while provisional must succeed immediately without scanning 64 KiB.
	loc, err := doc.LocateOffset(100)
	if err != nil || loc.Index != 0 || loc.Start != 0 {
		t.Fatalf("provisional LocateOffset(100) = %+v err=%v", loc, err)
	}
	// Insert '\n' inside provisional record 0 -> splits out real record 0 immediately.
	if err := doc.Insert(50, []byte("\n")); err != nil {
		t.Fatal(err)
	}
	r0, err := doc.ReadRecord(0, 0)
	if err != nil || len(r0.Bytes) != 51 || r0.Bytes[50] != '\n' {
		t.Fatalf("after inserting newline in provisional giant line: r0 len=%d err=%v", len(r0.Bytes), err)
	}

	// Cancelled StartBackground returns context.Canceled cleanly.
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := <-doc.StartBackgroundIndex(ctx, nil); err != context.Canceled {
		t.Fatalf("expected context.Canceled from StartBackgroundIndex, got %v", err)
	}

	// Out-of-range record read returns ErrRecordOutOfRange.
	if _, err := idxTSV.ReadRecord(99, 0); err != ErrRecordOutOfRange {
		t.Fatalf("expected ErrRecordOutOfRange, got %v", err)
	}

	// 3. LocateOffset past unindexed frontier returns ErrNotIndexed immediately (no full-file scan),
	//    and deleting across the unindexed frontier preserves already-indexed records before edit.Offset.
	var sb strings.Builder
	for i := 0; i < 200; i++ {
		fmt.Fprintf(&sb, "line-%04d\n", i) // 10 bytes per line = 2000 bytes
	}
	partialData := []byte(sb.String())
	pdoc, err := OpenDocumentReaderAt(bytes.NewReader(partialData), int64(len(partialData)), DocumentOptions{
		Store: Options{PageSize: 128, MaxPages: 4},
		Index: IndexOptions{
			CheckpointStride: 100,
			InitialRecords:   20, // indexes first 200 bytes only
			ScanChunkSize:    256,
		},
		NewSplitter: NewLineSplitter,
	})
	if err != nil {
		t.Fatal(err)
	}
	defer pdoc.Close()

	if _, err := pdoc.LocateOffset(1500); err != ErrNotIndexed {
		t.Fatalf("LocateOffset beyond unindexed frontier: got %v, want ErrNotIndexed", err)
	}
	// Delete [100, 500) crossing scanOff (200): first 10 lines ([0, 100)) must remain indexed!
	if err := pdoc.Delete(100, 400); err != nil {
		t.Fatal(err)
	}
	if pdoc.RecordCount() != 10 {
		t.Fatalf("RecordCount after cross-frontier delete = %d, want 10", pdoc.RecordCount())
	}
	r9, err := pdoc.ReadRecord(9, 0)
	if err != nil || string(r9.Bytes) != "line-0009\n" {
		t.Fatalf("row 9 after cross-frontier delete = %q err=%v", r9.Bytes, err)
	}
	// Completing background index afterwards must yield exact total remaining lines (200 - 40 = 160).
	if err := <-pdoc.StartBackgroundIndex(context.Background(), nil); err != nil {
		t.Fatal(err)
	}
	if pdoc.RecordCount() != 160 {
		t.Fatalf("RecordCount after completing background index = %d, want 160", pdoc.RecordCount())
	}

	// 4. LocateOffset inside a partial unterminated giant record after normal rows returns ErrNotIndexed
	//    so LocateOffset never returns an index >= RecordCount().
	mixedPartial := append([]byte("r0\nr1\n"), bytes.Repeat([]byte("X"), 32*1024)...)
	mdoc, err := OpenDocumentReaderAt(bytes.NewReader(mixedPartial), int64(len(mixedPartial)), DocumentOptions{
		Index: IndexOptions{
			InitialRecords:  100,
			InitialMaxBytes: 4096, // stops mid-way inside record 2 (after "r0\nr1\n" = 6 bytes)
			ScanChunkSize:   2048,
		},
		NewSplitter: NewLineSplitter,
	})
	if err != nil {
		t.Fatal(err)
	}
	defer mdoc.Close()
	if mdoc.RecordCount() != 2 {
		t.Fatalf("mixedPartial initial RecordCount = %d, want 2", mdoc.RecordCount())
	}
	if sp, err := mdoc.LocateOffset(4); err != nil || sp.Index != 1 {
		t.Fatalf("LocateOffset(4) in completed row 1 = %+v err=%v", sp, err)
	}
	if _, err := mdoc.LocateOffset(100); err != ErrNotIndexed {
		t.Fatalf("LocateOffset(100) inside incomplete giant row 2: got %v, want ErrNotIndexed", err)
	}
}

func BenchmarkSparseIndexLineScan(b *testing.B) {
	// 16 MiB synthetic log in memory via ReaderAt.
	line := []byte("2026-12-29T19:55:00Z INFO worker=7 request_id=abc123456789 status=200 latency_ms=12\n")
	buf := bytes.Repeat(line, (16<<20)/len(line))
	st, err := OpenReaderAt(bytes.NewReader(buf), int64(len(buf)), Options{})
	if err != nil {
		b.Fatal(err)
	}
	defer st.Close()

	b.SetBytes(int64(len(buf)))
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		idx, err := NewSparseIndex(st, NewLineSplitter, IndexOptions{InitialRecords: -1})
		if err != nil || !idx.Complete() {
			b.Fatalf("index failed: %v", err)
		}
	}
}
