package filesearch

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"mte/internal/pagedfile"
)

func TestSearchFilterAndReplaceAllGBKAndUTF16(t *testing.T) {
	// Include '上' (U+4E0A) in UTF-16 and GBK chars whose 2nd byte is ASCII 'A' (0x41)!
	// In GBK, '丂' is 0x81 0x40, '丄' is 0x81 0x41 ('A' as trail byte!).
	text := "上海 丄 测试 order=101\n" +
		"北京 AA 测试 order=202\n" +
		"上海 order=303 结束\n"

	for _, enc := range []pagedfile.Encoding{
		pagedfile.EncodingGBK,
		pagedfile.EncodingUTF16LE,
		pagedfile.EncodingUTF16BE,
	} {
		t.Run(string(enc), func(t *testing.T) {
			body, err := enc.EncodeString(text)
			if err != nil {
				t.Fatal(err)
			}
			raw := append(bytes.Clone(enc.BOM()), body...)
			src := ReaderSource(bytes.NewReader(raw), int64(len(raw)))

			// 1. Case-sensitive literal SIMD search (Chinese across small chunks).
			mZH, err := Compile(Query{Mode: ModeLiteral, Pattern: "上海", CaseSensitive: true, Encoding: enc})
			if err != nil {
				t.Fatal(err)
			}
			sumZH, err := ScanAll(context.Background(), src, mZH, ScanOptions{ChunkSize: 28}, nil)
			if err != nil || sumZH.TotalMatches != 2 {
				t.Fatalf("literal '上海' ScanAll = %+v err=%v, want 2", sumZH, err)
			}
			hitPrev, ok, err := FindPrev(context.Background(), src, mZH, int64(len(raw)), 28)
			if err != nil || !ok || hitPrev != sumZH.Matches[1] {
				t.Fatalf("FindPrev '上海' = %+v ok=%v err=%v, want %+v", hitPrev, ok, err, sumZH.Matches[1])
			}

			// 2. Trail-byte / odd-offset false positive immunity:
			// Searching for "A" in GBK must NOT match the 0x41 trail byte inside '丄' (0x81 0x41)!
			mA, err := Compile(Query{Mode: ModeLiteral, Pattern: "A", CaseSensitive: true, Encoding: enc})
			if err != nil {
				t.Fatal(err)
			}
			sumA, err := ScanAll(context.Background(), src, mA, ScanOptions{ChunkSize: 28}, nil)
			if err != nil || sumA.TotalMatches != 2 {
				t.Fatalf("literal 'A' (must skip GBK trail byte 0x41) = %+v err=%v, want 2", sumA, err)
			}

			// 3. Case-insensitive literal search on non-UTF-8.
			mCI, err := Compile(Query{Mode: ModeLiteral, Pattern: "ORDER=", CaseSensitive: false, Encoding: enc})
			if err != nil {
				t.Fatal(err)
			}
			sumCI, err := ScanAll(context.Background(), src, mCI, ScanOptions{ChunkSize: 28}, nil)
			if err != nil || sumCI.TotalMatches != 3 {
				t.Fatalf("case-insensitive 'ORDER=' = %+v err=%v, want 3", sumCI, err)
			}

			// 4. Regex search + FilterRecords (auto-selects UTF-16 or 1-byte splitter and skips BOM!).
			mRe, err := Compile(Query{Mode: ModeRegex, Pattern: `order=(\d+)`, CaseSensitive: true, Encoding: enc})
			if err != nil {
				t.Fatal(err)
			}
			sumRe, err := ScanAll(context.Background(), src, mRe, ScanOptions{ChunkSize: 30}, nil)
			if err != nil || sumRe.TotalMatches != 3 {
				t.Fatalf("regex order=(\\d+) = %+v err=%v, want 3", sumRe, err)
			}
			fres, err := FilterRecords(context.Background(), src, nil, mZH, ScanOptions{ChunkSize: 24}, nil)
			if err != nil || fres.Len() != 2 || fres.SourceRecord(0) != 0 || fres.SourceRecord(1) != 2 {
				t.Fatalf("FilterRecords '上海' = %v err=%v, want [0, 2]", fres.Snapshot(), err)
			}

			// 5. Streaming ReplaceAll with regex capture template ($1) and BOM preservation!
			dir := t.TempDir()
			path := filepath.Join(dir, "doc.txt")
			if err := os.WriteFile(path, raw, 0o644); err != nil {
				t.Fatal(err)
			}
			doc, err := pagedfile.OpenDocument(path, pagedfile.DocumentOptions{
				Encoding:               enc,
				Index:                  pagedfile.IndexOptions{InitialRecords: -1},
				NewSplitterForEncoding: pagedfile.NewLineSplitterForEncoding,
			})
			if err != nil {
				t.Fatal(err)
			}
			defer doc.Close()

			rRes, _, err := ReplaceAllInDocument(context.Background(), doc, mRe, []byte("单号:$1"), pagedfile.SaveOptions{}, ReplaceOptions{
				ChunkSize:      32,
				ExpandTemplate: true,
			})
			if err != nil {
				t.Fatalf("ReplaceAllInDocument(%s) failed: %v", enc, err)
			}
			if rRes.Replacements != 3 || doc.RecordCount() != 3 {
				t.Fatalf("after ReplaceAllInDocument(%s): res=%+v recs=%d", enc, rRes, doc.RecordCount())
			}
			gotLines, err := doc.ReadRecordRangeText(0, 3, 0)
			if err != nil {
				t.Fatal(err)
			}
			wantText := strings.ReplaceAll(text, "order=", "单号:")
			if strings.Join(gotLines, "") != wantText {
				t.Fatalf("decoded after ReplaceAllInDocument(%s) = %q, want %q", enc, strings.Join(gotLines, ""), wantText)
			}
			// Verify BOM is still intact on disk for BOM encodings.
			if len(enc.BOM()) > 0 {
				disk, _ := os.ReadFile(path)
				if !bytes.HasPrefix(disk, enc.BOM()) {
					t.Fatalf("BOM lost after ReplaceAllInDocument(%s)", enc)
				}
			}
		})
	}
}

func TestBOMAnchorsUTF16FindNextStepAndTruncatedMBCSClause(t *testing.T) {
	// 1. (?m)^ and \A anchors on UTF-8 BOM and UTF-16 LE BOM must match line 0 right after BOM.
	for _, tc := range []struct {
		enc pagedfile.Encoding
		bom int64
	}{
		{pagedfile.EncodingUTF8BOM, 3},
		{pagedfile.EncodingUTF16LE, 2},
	} {
		t.Run("BOM-"+string(tc.enc), func(t *testing.T) {
			body, err := tc.enc.EncodeString("foo 1\nfoo 2\n")
			if err != nil {
				t.Fatal(err)
			}
			raw := append(bytes.Clone(tc.enc.BOM()), body...)
			src := ReaderSource(bytes.NewReader(raw), int64(len(raw)))

			mLine, err := Compile(Query{Mode: ModeRegex, Pattern: `(?m)^foo`, CaseSensitive: true, Encoding: tc.enc})
			if err != nil {
				t.Fatal(err)
			}
			sum, err := ScanAll(context.Background(), src, mLine, ScanOptions{ChunkSize: 32}, nil)
			if err != nil || sum.TotalMatches != 2 || sum.Matches[0].Start != tc.bom {
				t.Fatalf("ScanAll (?m)^foo on %s = %+v err=%v, want 2 matches starting at %d", tc.enc, sum, err, tc.bom)
			}

			// FindNext stepping by hit.Start + 1 must advance cleanly (never infinite loop on UTF-16!).
			hit1, ok1, err := FindNext(context.Background(), src, mLine, 0, 32)
			if err != nil || !ok1 || hit1.Start != tc.bom {
				t.Fatalf("FindNext(0) = %+v ok=%v err=%v", hit1, ok1, err)
			}
			hit2, ok2, err := FindNext(context.Background(), src, mLine, hit1.Start+1, 32)
			if err != nil || !ok2 || hit2.Start <= hit1.Start || hit2 != sum.Matches[1] {
				t.Fatalf("FindNext(hit1+1) = %+v ok=%v err=%v, want %+v", hit2, ok2, err, sum.Matches[1])
			}
			hit3, ok3, err := FindNext(context.Background(), src, mLine, hit2.Start+1, 32)
			if err != nil || ok3 {
				t.Fatalf("FindNext(hit2+1) expected no match, got %+v ok=%v err=%v", hit3, ok3, err)
			}

			// FindPrev from hit2.Start must find hit1 cleanly at tc.bom.
			prev, okPrev, err := FindPrev(context.Background(), src, mLine, hit2.Start, 32)
			if err != nil || !okPrev || prev != hit1 {
				t.Fatalf("FindPrev = %+v ok=%v err=%v, want %+v", prev, okPrev, err, hit1)
			}

			// \Afoo matches line 0 right after BOM.
			mStart, err := Compile(Query{Mode: ModeRegex, Pattern: `\Afoo`, CaseSensitive: true, Encoding: tc.enc})
			if err != nil {
				t.Fatal(err)
			}
			sumStart, err := ScanAll(context.Background(), src, mStart, ScanOptions{ChunkSize: 32}, nil)
			if err != nil || sumStart.TotalMatches != 1 || sumStart.Matches[0].Start != tc.bom {
				t.Fatalf("ScanAll \\Afoo on %s = %+v err=%v", tc.enc, sumStart, err)
			}
		})
	}

	// 2. Truncated trailing GBK half-char in raw buffer must not panic or out-of-bounds uMax.
	gbkRaw, _ := pagedfile.EncodingGBK.EncodeString("测试中")
	truncated := gbkRaw[:len(gbkRaw)-1] // Drop final trail byte -> incomplete GBK char at EOF.
	mRe, err := Compile(Query{Mode: ModeRegex, Pattern: `测试`, CaseSensitive: true, Encoding: pagedfile.EncodingGBK})
	if err != nil {
		t.Fatal(err)
	}
	var count int
	mRe.ForEach(truncated, 0, len(truncated), nil, func(s, e int) bool {
		count++
		return true
	})
	if count != 1 {
		t.Fatalf("truncated GBK ForEach matches = %d, want 1", count)
	}
}
