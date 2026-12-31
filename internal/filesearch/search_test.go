package filesearch

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"mte/internal/pagedfile"
)

func TestFindNextFindPrevAndScanAllAcrossChunkBoundaries(t *testing.T) {
	// Place matches right across small 64-byte chunk boundaries.
	text := strings.Repeat("alpha beta gamma delta\n", 40)
	text = text[:60] + "NEEDLE_HERE" + text[71:185] + "needle_here" + text[196:]
	st, err := pagedfile.OpenReaderAt(bytes.NewReader([]byte(text)), int64(len(text)), pagedfile.Options{
		PageSize: 64,
		MaxPages: 4,
	})
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	// Warm page 0 into viewport LRU so we can verify search never pollutes/evicts it.
	if _, err := st.Slice(0, 32); err != nil {
		t.Fatal(err)
	}
	statsBefore := st.Stats()

	m, err := Compile(Query{Mode: ModeLiteral, Pattern: "needle_here", CaseSensitive: false})
	if err != nil {
		t.Fatal(err)
	}
	src := StoreSource(st)

	// FindNext from 0 finds offset 60.
	hit1, ok, err := FindNext(context.Background(), src, m, 0, 64)
	if err != nil || !ok || hit1.Start != 60 || hit1.End != 71 {
		t.Fatalf("FindNext(0) = %+v ok=%v err=%v, want [60,71)", hit1, ok, err)
	}
	// FindNext from 61 finds offset 185.
	hit2, ok, err := FindNext(context.Background(), src, m, 61, 64)
	if err != nil || !ok || hit2.Start != 185 || hit2.End != 196 {
		t.Fatalf("FindNext(61) = %+v ok=%v err=%v, want [185,196)", hit2, ok, err)
	}
	// FindPrev from 185 finds offset 60.
	prev, ok, err := FindPrev(context.Background(), src, m, 185, 64)
	if err != nil || !ok || prev != hit1 {
		t.Fatalf("FindPrev(185) = %+v ok=%v err=%v, want %+v", prev, ok, err, hit1)
	}

	// ScanAll finds both matches with histogram buckets and zero LRU pollution.
	var batches int
	summary, err := ScanAll(context.Background(), src, m, ScanOptions{
		ChunkSize:        64,
		HistogramBuckets: 16,
	}, func(ScanBatch) {
		batches++
	})
	if err != nil {
		t.Fatal(err)
	}
	if summary.TotalMatches != 2 || len(summary.Matches) != 2 || summary.Matches[0] != hit1 || summary.Matches[1] != hit2 {
		t.Fatalf("ScanAll summary = %+v", summary)
	}
	if batches == 0 {
		t.Fatal("expected incremental batch callback")
	}

	statsAfter := st.Stats()
	if statsAfter.PagesCached != statsBefore.PagesCached || statsAfter.Misses != statsBefore.Misses || statsAfter.Evictions != statsBefore.Evictions {
		t.Fatalf("search polluted viewport LRU: before=%+v after=%+v", statsBefore, statsAfter)
	}
}

func TestHexBytesRegexPrefilterWholeWordAndPieceTableSearch(t *testing.T) {
	// 1. Hex byte sequence search across PieceTable edits.
	raw := []byte{0x00, 0x11, 0x22, 0x33, 0x44, 0x55, 0x66, 0x77, 0x88, 0x99}
	st, err := pagedfile.OpenReaderAt(bytes.NewReader(raw), int64(len(raw)), pagedfile.Options{PageSize: 4, MaxPages: 2})
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	pt, err := pagedfile.NewPieceTable(st)
	if err != nil {
		t.Fatal(err)
	}
	if err := pt.Overwrite(3, []byte{0xDE, 0xAD, 0xBE, 0xEF}); err != nil {
		t.Fatal(err)
	}
	patBytes, err := ParseHexPattern("DE AD BE EF")
	if err != nil {
		t.Fatal(err)
	}
	hexMatcher, err := Compile(Query{Mode: ModeBytes, Bytes: patBytes})
	if err != nil {
		t.Fatal(err)
	}
	hit, ok, err := FindNext(context.Background(), PieceTableSource(pt), hexMatcher, 0, 128)
	if err != nil || !ok || hit.Start != 3 || hit.End != 7 {
		t.Fatalf("Hex search over PieceTable = %+v ok=%v err=%v, want [3,7)", hit, ok, err)
	}

	// 2. Regex with literal prefilter + WholeWord.
	doc := "foo bar foobar ERROR_404_TIMEOUT ok ERROR_500_TIMEOUT\n"
	reMatcher, err := Compile(Query{Mode: ModeRegex, Pattern: `ERROR_\d+_TIMEOUT`, CaseSensitive: true})
	if err != nil {
		t.Fatal(err)
	}
	if len(reMatcher.prefilter) == 0 {
		t.Fatal("expected regex literal prefilter to be extracted")
	}
	sum, err := ScanAll(context.Background(), ReaderSource(bytes.NewReader([]byte(doc)), int64(len(doc))), reMatcher, ScanOptions{}, nil)
	if err != nil || sum.TotalMatches != 2 {
		t.Fatalf("regex ScanAll = %+v err=%v, want 2 matches", sum, err)
	}

	wwMatcher, err := Compile(Query{Mode: ModeLiteral, Pattern: "bar", CaseSensitive: true, WholeWord: true})
	if err != nil {
		t.Fatal(err)
	}
	sumWW, err := ScanAll(context.Background(), ReaderSource(bytes.NewReader([]byte(doc)), int64(len(doc))), wwMatcher, ScanOptions{}, nil)
	if err != nil || sumWW.TotalMatches != 1 || sumWW.Matches[0].Start != 4 {
		t.Fatalf("WholeWord ScanAll = %+v err=%v, want 1 match at 4", sumWW, err)
	}
}

func TestFilterRecordsShowOnlyMatchingLinesAndCSVCap(t *testing.T) {
	var sb strings.Builder
	sb.WriteString("id,status,note\n")
	for i := 1; i <= 300; i++ {
		status := "SUCCEEDED"
		if i%10 == 0 {
			status = "FAILED"
		}
		fmt.Fprintf(&sb, "%d,%s,\"row %d\nline2\"\n", i, status, i)
	}
	data := []byte(sb.String())
	st, err := pagedfile.OpenReaderAt(bytes.NewReader(data), int64(len(data)), pagedfile.Options{
		PageSize: 256,
		MaxPages: 4,
	})
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	m, err := Compile(Query{Mode: ModeLiteral, Pattern: "FAILED", CaseSensitive: true})
	if err != nil {
		t.Fatal(err)
	}

	// Filter CSV records using quote-aware CSVRecordSplitter + custom predicate.
	res, err := FilterRecords(context.Background(), StoreSource(st), pagedfile.NewCSVRecordSplitter, m, ScanOptions{
		ChunkSize: 128, // force multi-chunk CSV records
		RecordPredicate: func(recIdx int64, raw []byte) bool {
			return recIdx > 0 && bytes.Contains(raw, []byte(",FAILED,"))
		},
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !res.Complete() || res.Capped() || res.Len() != 30 {
		t.Fatalf("FilterRecords: len=%d complete=%v capped=%v, want 30/true/false", res.Len(), res.Complete(), res.Capped())
	}
	if res.SourceRecord(0) != 10 || res.SourceRecord(29) != 300 {
		t.Fatalf("unexpected filtered record indices: first=%d last=%d", res.SourceRecord(0), res.SourceRecord(29))
	}

	// Verify MaxMatches cap stops cleanly.
	capped, err := FilterRecords(context.Background(), StoreSource(st), pagedfile.NewCSVRecordSplitter, m, ScanOptions{
		ChunkSize:  128,
		MaxMatches: 5,
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !capped.Capped() || capped.Len() != 5 {
		t.Fatalf("expected capped at 5, got len=%d capped=%v", capped.Len(), capped.Capped())
	}

	// FilterRecords also works directly over a modified PieceTableSource.
	pt, err := pagedfile.NewPieceTable(st)
	if err != nil {
		t.Fatal(err)
	}
	if err := pt.Insert(pt.Len(), []byte("301,FAILED,\"added\"\n")); err != nil {
		t.Fatal(err)
	}
	resPT, err := FilterRecords(context.Background(), PieceTableSource(pt), pagedfile.NewCSVRecordSplitter, m, ScanOptions{ChunkSize: 128}, nil)
	if err != nil || resPT.Len() != 31 {
		t.Fatalf("FilterRecords(PieceTableSource): len=%d err=%v, want 31", resPT.Len(), err)
	}
}

func TestWholeWordAndRegexAnchorsAtChunkBoundaries(t *testing.T) {
	// Place "foobar" across multiple offsets so chunk boundaries split right between "foo" and "bar".
	var sb strings.Builder
	for i := 0; i < 40; i++ {
		sb.WriteString("foobar ")
	}
	// Put a single real whole-word "foo" near the end, and a real line-start "bar" after '\n'.
	sb.WriteString("\nfoo\nbar\n")
	data := []byte(sb.String())
	src := ReaderSource(bytes.NewReader(data), int64(len(data)))

	// WholeWord "foo" must NOT falsely match any "foobar" split across small 70-byte chunks.
	ww, err := Compile(Query{Mode: ModeLiteral, Pattern: "foo", CaseSensitive: true, WholeWord: true})
	if err != nil {
		t.Fatal(err)
	}
	sumWW, err := ScanAll(context.Background(), src, ww, ScanOptions{ChunkSize: 70}, nil)
	if err != nil || sumWW.TotalMatches != 1 {
		t.Fatalf("WholeWord across chunk boundaries: got %d matches (%+v) err=%v, want 1", sumWW.TotalMatches, sumWW.Matches, err)
	}
	hitNext, ok, err := FindNext(context.Background(), src, ww, 0, 70)
	if err != nil || !ok || hitNext != sumWW.Matches[0] {
		t.Fatalf("FindNext WholeWord = %+v ok=%v err=%v, want %+v", hitNext, ok, err, sumWW.Matches[0])
	}

	// Regex `\bbar` must NOT falsely match "bar" inside "foobar" at chunk starts or mid-line,
	// and must match only the standalone "\nbar\n" at the end.
	reWord, err := Compile(Query{Mode: ModeRegex, Pattern: `\bbar`, CaseSensitive: true})
	if err != nil {
		t.Fatal(err)
	}
	sumWord, err := ScanAll(context.Background(), src, reWord, ScanOptions{ChunkSize: 70}, nil)
	if err != nil || sumWord.TotalMatches != 1 {
		t.Fatalf(`regex \bbar across chunks: got %d matches (%+v) err=%v, want 1`, sumWord.TotalMatches, sumWord.Matches, err)
	}

	// Regex `(?m)^bar` must match ONLY after '\n', never at mid-line chunk boundaries.
	reLine, err := Compile(Query{Mode: ModeRegex, Pattern: `(?m)^bar`, CaseSensitive: true})
	if err != nil {
		t.Fatal(err)
	}
	sumLine, err := ScanAll(context.Background(), src, reLine, ScanOptions{ChunkSize: 70}, nil)
	if err != nil || sumLine.TotalMatches != 1 || sumLine.Matches[0] != sumWord.Matches[0] {
		t.Fatalf(`regex (?m)^bar across chunks: got %+v err=%v, want 1 match at %+v`, sumLine.Matches, err, sumWord.Matches[0])
	}

	// Regex `\Abar` must NOT match anywhere (file starts with "foobar", not "bar").
	reStart, err := Compile(Query{Mode: ModeRegex, Pattern: `\Abar`, CaseSensitive: true})
	if err != nil {
		t.Fatal(err)
	}
	sumStart, err := ScanAll(context.Background(), src, reStart, ScanOptions{ChunkSize: 70}, nil)
	if err != nil || sumStart.TotalMatches != 0 {
		t.Fatalf(`regex \Abar should match 0 times, got %+v err=%v`, sumStart.Matches, err)
	}
}

func TestRegexLineAlignedChunkingForLongSingleLineMatches(t *testing.T) {
	// Build lines where a single-line regex match spans 420 bytes (> default 256-byte regex overlap)
	// and sits across small 560-byte chunk boundaries.
	prefix := strings.Repeat("short-normal-line-padding\n", 14) // 364 bytes
	longMatch := "START_" + strings.Repeat("x", 400) + "_END"    // 410 bytes
	suffix := "\n" + strings.Repeat("trailing-line-padding-text\n", 15)
	data := []byte(prefix + longMatch + suffix)
	wantStart := int64(len(prefix))
	wantEnd := wantStart + int64(len(longMatch))

	m, err := Compile(Query{Mode: ModeRegex, Pattern: `START_.*_END`, CaseSensitive: true})
	if err != nil {
		t.Fatal(err)
	}
	if !m.LineAligned() {
		t.Fatal("expected single-line regex START_.*_END to enable LineAligned chunking")
	}

	// Multiline dotall regex (?s)START_.*_END must disable LineAligned.
	mMulti, err := Compile(Query{Mode: ModeRegex, Pattern: `(?s)START_.*_END`, CaseSensitive: true})
	if err != nil {
		t.Fatal(err)
	}
	if mMulti.LineAligned() {
		t.Fatal("expected (?s) multiline regex to disable LineAligned chunking")
	}

	src := ReaderSource(bytes.NewReader(data), int64(len(data)))
	const smallChunk = 560

	sum, err := ScanAll(context.Background(), src, m, ScanOptions{ChunkSize: smallChunk}, nil)
	if err != nil || sum.TotalMatches != 1 || sum.Matches[0].Start != wantStart || sum.Matches[0].End != wantEnd {
		t.Fatalf("ScanAll long line regex: got %+v err=%v, want [%d,%d)", sum.Matches, err, wantStart, wantEnd)
	}

	hitNext, ok, err := FindNext(context.Background(), src, m, 0, smallChunk)
	if err != nil || !ok || hitNext.Start != wantStart || hitNext.End != wantEnd {
		t.Fatalf("FindNext long line regex: got %+v ok=%v err=%v, want [%d,%d)", hitNext, ok, err, wantStart, wantEnd)
	}

	hitPrev, ok, err := FindPrev(context.Background(), src, m, int64(len(data)), smallChunk)
	if err != nil || !ok || hitPrev.Start != wantStart || hitPrev.End != wantEnd {
		t.Fatalf("FindPrev long line regex: got %+v ok=%v err=%v, want [%d,%d)", hitPrev, ok, err, wantStart, wantEnd)
	}
}

func TestLongNonASCIICaseInsensitiveLiteralOverlap(t *testing.T) {
	// >300-byte Chinese + ASCII literal with CaseSensitive: false crosses small chunk cut.
	pattern := strings.Repeat("测试数据ABC", 30) // 450 bytes
	prefix := strings.Repeat("前缀填充", 50)      // 600 bytes
	suffix := strings.Repeat("后缀填充", 50)
	doc := prefix + strings.ToLower(pattern) + suffix

	m, err := Compile(Query{Mode: ModeLiteral, Pattern: pattern, CaseSensitive: false})
	if err != nil {
		t.Fatal(err)
	}
	if m.OverlapBytes() < len(pattern) {
		t.Fatalf("OverlapBytes() = %d, want >= %d", m.OverlapBytes(), len(pattern))
	}
	sum, err := ScanAll(context.Background(), ReaderSource(bytes.NewReader([]byte(doc)), int64(len(doc))), m, ScanOptions{ChunkSize: 700}, nil)
	if err != nil || sum.TotalMatches != 1 || sum.Matches[0].Start != int64(len(prefix)) {
		t.Fatalf("long non-ASCII literal ScanAll = %+v err=%v", sum, err)
	}
}

func TestStreamingReplaceAllLiteralRegexTemplateCapAndDocumentSource(t *testing.T) {
	// 1. Literal ReplaceAll across small chunk boundaries with match length change.
	orig := strings.Repeat("alpha NEEDLE_123 beta\n", 40)
	src := ReaderSource(bytes.NewReader([]byte(orig)), int64(len(orig)))
	mLit, err := Compile(Query{Mode: ModeLiteral, Pattern: "NEEDLE_123", CaseSensitive: true})
	if err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	res, err := ReplaceAll(context.Background(), src, mLit, []byte("REPLACED_LONGER_TOKEN"), &out, ReplaceOptions{
		ChunkSize: 80,
	})
	if err != nil {
		t.Fatal(err)
	}
	want := strings.ReplaceAll(orig, "NEEDLE_123", "REPLACED_LONGER_TOKEN")
	if res.Replacements != 40 || res.Capped || out.String() != want {
		t.Fatalf("ReplaceAll literal: res=%+v match=%v", res, out.String() == want)
	}

	// 2. MaxReplacements cap preserves trailing bytes verbatim.
	out.Reset()
	resCap, err := ReplaceAll(context.Background(), src, mLit, []byte("X"), &out, ReplaceOptions{
		ChunkSize:       80,
		MaxReplacements: 3,
	})
	if err != nil {
		t.Fatal(err)
	}
	wantCap := strings.Replace(orig, "NEEDLE_123", "X", 3)
	if !resCap.Capped || resCap.Replacements != 3 || out.String() != wantCap {
		t.Fatalf("ReplaceAll capped: res=%+v match=%v", resCap, out.String() == wantCap)
	}

	// 3. Regex with capture template expansion ($1) + (?m)^ anchor across small chunks
	//    over a modified pagedfile.Document via DocumentSource without polluting LRU.
	docText := "id=101 ok\nid=202 ok\nid=303 ok\n"
	doc, err := pagedfile.OpenDocumentReaderAt(bytes.NewReader([]byte(docText)), int64(len(docText)), pagedfile.DocumentOptions{
		Store:       pagedfile.Options{PageSize: 32, MaxPages: 4},
		NewSplitter: pagedfile.NewLineSplitter,
	})
	if err != nil {
		t.Fatal(err)
	}
	defer doc.Close()
	if err := doc.Insert(doc.Len(), []byte("id=404 ok\n")); err != nil {
		t.Fatal(err)
	}
	// Warm viewport cache to confirm ReplaceAll does not pollute LRU.
	if _, err := doc.Slice(0, 10); err != nil {
		t.Fatal(err)
	}
	statsBefore := doc.Store().Stats()

	mRe, err := Compile(Query{Mode: ModeRegex, Pattern: `(?m)^id=(\d+)`, CaseSensitive: true})
	if err != nil {
		t.Fatal(err)
	}
	out.Reset()
	resRe, err := ReplaceAll(context.Background(), DocumentSource(doc), mRe, []byte("user:$1"), &out, ReplaceOptions{
		ChunkSize:      16,
		ExpandTemplate: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	wantRe := "user:101 ok\nuser:202 ok\nuser:303 ok\nuser:404 ok\n"
	if resRe.Replacements != 4 || out.String() != wantRe {
		t.Fatalf("ReplaceAll regex template: res=%+v got=%q want=%q", resRe, out.String(), wantRe)
	}
	statsAfter := doc.Store().Stats()
	if statsAfter.PagesCached != statsBefore.PagesCached || statsAfter.Misses != statsBefore.Misses {
		t.Fatalf("ReplaceAll polluted viewport LRU: before=%+v after=%+v", statsBefore, statsAfter)
	}

	// 4. Zero-width regex (?m)^ prefixing across small chunks.
	zwInput := "one\ntwo\nthree\n"
	mZW, err := Compile(Query{Mode: ModeRegex, Pattern: `(?m)^`, CaseSensitive: true})
	if err != nil {
		t.Fatal(err)
	}
	out.Reset()
	resZW, err := ReplaceAll(context.Background(), ReaderSource(bytes.NewReader([]byte(zwInput)), int64(len(zwInput))), mZW, []byte("> "), &out, ReplaceOptions{
		ChunkSize: 8,
	})
	if err != nil || resZW.Replacements != 3 || out.String() != "> one\n> two\n> three\n" {
		t.Fatalf("ReplaceAll zero-width: res=%+v got=%q err=%v", resZW, out.String(), err)
	}

	// 5. End-to-end ReplaceAllInDocument atomically replaces on disk and rebuilds index.
	dir := t.TempDir()
	path := filepath.Join(dir, "replace_doc.txt")
	if err := os.WriteFile(path, []byte("foo 1\nfoo 2\nbar 3\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	fdoc, err := pagedfile.OpenDocument(path, pagedfile.DocumentOptions{
		Index:       pagedfile.IndexOptions{InitialRecords: -1},
		NewSplitter: pagedfile.NewLineSplitter,
	})
	if err != nil {
		t.Fatal(err)
	}
	defer fdoc.Close()

	mFoo, err := Compile(Query{Mode: ModeLiteral, Pattern: "foo", CaseSensitive: true})
	if err != nil {
		t.Fatal(err)
	}
	rRes, _, err := ReplaceAllInDocument(context.Background(), fdoc, mFoo, []byte("baz\nextra"), pagedfile.SaveOptions{}, ReplaceOptions{ChunkSize: 16})
	if err != nil {
		t.Fatalf("ReplaceAllInDocument failed: %v", err)
	}
	if rRes.Replacements != 2 || fdoc.Modified() || fdoc.RecordCount() != 5 {
		t.Fatalf("after ReplaceAllInDocument: res=%+v mod=%v recs=%d", rRes, fdoc.Modified(), fdoc.RecordCount())
	}
	disk, err := os.ReadFile(path)
	if err != nil || string(disk) != "baz\nextra 1\nbaz\nextra 2\nbar 3\n" {
		t.Fatalf("disk after ReplaceAllInDocument = %q err=%v", disk, err)
	}
}

func TestSearchEdgeCasesValidationCancelCountBeyondCapAndPredicateOnly(t *testing.T) {
	// 1. Query validation and ParseHexPattern error cases.
	if _, err := ParseHexPattern("   "); !errors.Is(err, ErrEmptyPattern) {
		t.Fatalf("empty hex: got %v", err)
	}
	if _, err := ParseHexPattern("ABC"); !errors.Is(err, ErrInvalidPattern) {
		t.Fatalf("odd hex: got %v", err)
	}
	if _, err := ParseHexPattern("ZZ"); !errors.Is(err, ErrInvalidPattern) {
		t.Fatalf("bad hex: got %v", err)
	}
	if _, err := Compile(Query{Mode: ModeLiteral, Pattern: ""}); !errors.Is(err, ErrEmptyPattern) {
		t.Fatalf("empty literal: got %v", err)
	}
	if _, err := Compile(Query{Mode: ModeBytes, Bytes: nil}); !errors.Is(err, ErrEmptyPattern) {
		t.Fatalf("empty bytes: got %v", err)
	}
	if _, err := Compile(Query{Mode: ModeRegex, Pattern: "[unclosed"}); !errors.Is(err, ErrInvalidPattern) {
		t.Fatalf("bad regex: got %v", err)
	}

	// 2. ScanAll CountBeyondCap + ByteSource adapter + empty source.
	data := []byte(strings.Repeat("hit ", 50))
	st, err := pagedfile.OpenReaderAt(bytes.NewReader(data), int64(len(data)), pagedfile.Options{})
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	m, err := Compile(Query{Mode: ModeLiteral, Pattern: "hit", CaseSensitive: true})
	if err != nil {
		t.Fatal(err)
	}
	sum, err := ScanAll(context.Background(), ByteSource(st), m, ScanOptions{
		MaxMatches:     5,
		CountBeyondCap: true,
	}, nil)
	if err != nil || !sum.Capped || len(sum.Matches) != 5 || sum.TotalMatches != 50 {
		t.Fatalf("CountBeyondCap: sum=%+v err=%v, want capped=true stored=5 total=50", sum, err)
	}

	// 3. FilterRecords with predicate only (matcher == nil) + Snapshot() + empty source.
	lines := []byte("a\nbb\nccc\ndddd\n")
	fres, err := FilterRecords(context.Background(), ReaderSource(bytes.NewReader(lines), int64(len(lines))), nil, nil, ScanOptions{
		RecordPredicate: func(idx int64, raw []byte) bool { return len(raw) >= 4 },
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	snap := fres.Snapshot()
	if len(snap) != 2 || snap[0] != 2 || snap[1] != 3 || fres.SourceRecord(-1) != -1 {
		t.Fatalf("predicate-only FilterRecords snapshot = %v", snap)
	}
	emptyRes, err := FilterRecords(context.Background(), ReaderSource(bytes.NewReader(nil), 0), nil, m, ScanOptions{}, nil)
	if err != nil || !emptyRes.Complete() || emptyRes.Len() != 0 {
		t.Fatalf("empty FilterRecords = %+v err=%v", emptyRes, err)
	}

	// 4. Context cancellation across FindNext, FindPrev, ScanAll, FilterRecords, ReplaceAll.
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	src := ByteSource(st)
	if _, _, err := FindNext(ctx, src, m, 0, 64); !errors.Is(err, context.Canceled) {
		t.Fatalf("FindNext cancel: got %v", err)
	}
	if _, _, err := FindPrev(ctx, src, m, src.Size(), 64); !errors.Is(err, context.Canceled) {
		t.Fatalf("FindPrev cancel: got %v", err)
	}
	if _, err := ScanAll(ctx, src, m, ScanOptions{}, nil); !errors.Is(err, context.Canceled) {
		t.Fatalf("ScanAll cancel: got %v", err)
	}
	if _, err := FilterRecords(ctx, src, nil, m, ScanOptions{}, nil); !errors.Is(err, context.Canceled) {
		t.Fatalf("FilterRecords cancel: got %v", err)
	}
	var sink bytes.Buffer
	if _, err := ReplaceAll(ctx, src, m, []byte("x"), &sink, ReplaceOptions{}); !errors.Is(err, context.Canceled) {
		t.Fatalf("ReplaceAll cancel: got %v", err)
	}
}

func BenchmarkStreamSearchLiteral16MB(b *testing.B) {
	line := []byte("2026-12-29T19:55:00Z INFO worker=7 request_id=abc123456789 status=200 latency_ms=12\n")
	buf := bytes.Repeat(line, (16<<20)/len(line))
	copy(buf[len(buf)-100:], []byte("ERROR_NEEDLE_MATCH"))
	st, err := pagedfile.OpenReaderAt(bytes.NewReader(buf), int64(len(buf)), pagedfile.Options{})
	if err != nil {
		b.Fatal(err)
	}
	defer st.Close()

	m, err := Compile(Query{Mode: ModeLiteral, Pattern: "ERROR_NEEDLE_MATCH", CaseSensitive: true})
	if err != nil {
		b.Fatal(err)
	}
	src := StoreSource(st)

	b.ReportAllocs()
	b.SetBytes(int64(len(buf)))
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		sum, err := ScanAll(context.Background(), src, m, ScanOptions{}, nil)
		if err != nil || sum.TotalMatches != 1 {
			b.Fatalf("ScanAll failed: sum=%+v err=%v", sum, err)
		}
	}
}
