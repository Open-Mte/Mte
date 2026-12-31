package pagedfile

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestEncodingDetectBOMUTF16GBKBig5AndWin1252(t *testing.T) {
	// 1. UTF-8 BOM.
	u8bom := append([]byte{0xEF, 0xBB, 0xBF}, []byte("id,name\n1,张三\n")...)
	if enc, bom := DetectEncodingBytes(u8bom, false); enc != EncodingUTF8BOM || bom != 3 {
		t.Fatalf("UTF-8 BOM detect = (%q, %d)", enc, bom)
	}

	// 2. UTF-16 LE & BE with BOM (containing '上' = U+4E0A whose low/high byte is 0x0A!).
	text := "上海,第一行\n北京,第二行\n😀emoji\n"
	leBody, err := EncodingUTF16LE.EncodeString(text)
	if err != nil {
		t.Fatal(err)
	}
	leWithBOM := append(bytes.Clone(EncodingUTF16LE.BOM()), leBody...)
	if enc, bom := DetectEncodingBytes(leWithBOM, false); enc != EncodingUTF16LE || bom != 2 {
		t.Fatalf("UTF-16 LE BOM detect = (%q, %d)", enc, bom)
	}

	beBody, err := EncodingUTF16BE.EncodeString(text)
	if err != nil {
		t.Fatal(err)
	}
	beWithBOM := append(bytes.Clone(EncodingUTF16BE.BOM()), beBody...)
	if enc, bom := DetectEncodingBytes(beWithBOM, false); enc != EncodingUTF16BE || bom != 2 {
		t.Fatalf("UTF-16 BE BOM detect = (%q, %d)", enc, bom)
	}

	// 3. BOM-less UTF-16 LE & BE ASCII-heavy log.
	asciiLog := "2026-12-30 INFO server started\n2026-12-30 WARN low memory\n"
	leNoBOM, _ := EncodingUTF16LE.EncodeString(asciiLog)
	if enc, bom := DetectEncodingBytes(leNoBOM, false); enc != EncodingUTF16LE || bom != 0 {
		t.Fatalf("BOM-less UTF-16 LE detect = (%q, %d)", enc, bom)
	}
	beNoBOM, _ := EncodingUTF16BE.EncodeString(asciiLog)
	if enc, bom := DetectEncodingBytes(beNoBOM, false); enc != EncodingUTF16BE || bom != 0 {
		t.Fatalf("BOM-less UTF-16 BE detect = (%q, %d)", enc, bom)
	}

	// 4. GBK Chinese document.
	gbkText := strings.Repeat("结算单号,状态,金额\nHS001,成功,167.00\n", 20)
	gbkRaw, err := EncodingGBK.EncodeString(gbkText)
	if err != nil {
		t.Fatal(err)
	}
	if enc, bom := DetectEncodingBytes(gbkRaw, false); (enc != EncodingGBK && enc != EncodingGB18030) || bom != 0 {
		t.Fatalf("GBK detect = (%q, %d)", enc, bom)
	}

	// 5. Truncation safety across UTF-16 surrogate pair and GBK double-byte char.
	emojiLE, _ := EncodingUTF16LE.EncodeString("A😀B") // A(2) + hi(2) + lo(2) + B(2) = 8 bytes
	if got := EncodingUTF16LE.TrimTruncated(emojiLE[:5]); len(got) != 2 {
		t.Fatalf("UTF-16 LE surrogate truncation len=%d, want 2 (stripped unpaired high surrogate)", len(got))
	}
	gbkShort, _ := EncodingGBK.EncodeString("A中B") // A(1) + 中(2) + B(1) = 4 bytes
	if got := EncodingGBK.TrimTruncated(gbkShort[:2]); string(got) != "A" {
		t.Fatalf("GBK truncation = %x, want 'A'", got)
	}
}

func TestDocumentUTF16LEAndBESplittersBOMEditingAndCSV(t *testing.T) {
	// Include '上' (U+4E0A) whose byte is 0x0A — must NOT falsely split lines in UTF-16 LE or BE!
	lines := []string{
		"上海,100\n",
		"\"上线\n说明\",200\n",
		"上午😀完成,300\n",
	}
	fullText := strings.Join(lines, "")

	for _, enc := range []Encoding{EncodingUTF16LE, EncodingUTF16BE} {
		t.Run(string(enc), func(t *testing.T) {
			body, err := enc.EncodeString(fullText)
			if err != nil {
				t.Fatal(err)
			}
			raw := append(bytes.Clone(enc.BOM()), body...)

			// 1. Line splitter with awkward odd chunk size (13) to stress odd-byte pending state!
			docLine, err := OpenDocumentReaderAt(bytes.NewReader(raw), int64(len(raw)), DocumentOptions{
				Store:                  Options{PageSize: 16, MaxPages: 4},
				Index:                  IndexOptions{CheckpointStride: 2, InitialRecords: -1, ScanChunkSize: 13},
				NewSplitterForEncoding: NewLineSplitterForEncoding,
			})
			if err != nil {
				t.Fatal(err)
			}
			defer docLine.Close()

			if docLine.Encoding() != enc || docLine.BOMLen() != 2 || docLine.ContentStart() != 2 {
				t.Fatalf("meta = (%q, bom=%d), want (%q, 2)", docLine.Encoding(), docLine.BOMLen(), enc)
			}
			// fullText has 4 '\n' characters (one inside CSV quote).
			if docLine.RecordCount() != 4 {
				t.Fatalf("UTF-16 line count = %d, want 4", docLine.RecordCount())
			}
			row0, trunc, err := docLine.ReadRecordText(0, 0)
			if err != nil || trunc || row0 != "上海,100\n" {
				t.Fatalf("UTF-16 row 0 = %q trunc=%v err=%v", row0, trunc, err)
			}
			// InsertText at ContentStart() preserves BOM and incrementally updates UTF-16 index.
			if err := docLine.InsertText(docLine.ContentStart(), "新增行\n"); err != nil {
				t.Fatal(err)
			}
			if docLine.RecordCount() != 5 {
				t.Fatalf("after InsertText count = %d, want 5", docLine.RecordCount())
			}
			texts, err := docLine.ReadRecordRangeText(0, 2, 0)
			if err != nil || len(texts) != 2 || texts[0] != "新增行\n" || texts[1] != "上海,100\n" {
				t.Fatalf("after InsertText rows 0..1 = %q err=%v", texts, err)
			}
			// BOM at [0,2) must still be intact.
			bomCheck, _ := docLine.Slice(0, 2)
			if !bytes.Equal(bomCheck, enc.BOM()) {
				t.Fatalf("BOM corrupted: got %x want %x", bomCheck, enc.BOM())
			}

			// 2. UTF-16 CSV splitter respects quoted multiline field AND ignores U+4E0A.
			docCSV, err := OpenDocumentReaderAt(bytes.NewReader(raw), int64(len(raw)), DocumentOptions{
				Store: Options{PageSize: 16, MaxPages: 4},
				Index: IndexOptions{CheckpointStride: 2, InitialRecords: -1, ScanChunkSize: 11},
				NewSplitterForEncoding: func(e Encoding) func() RecordSplitter {
					return NewCSVRecordSplitterForEncoding(e, ',')
				},
			})
			if err != nil {
				t.Fatal(err)
			}
			defer docCSV.Close()

			if docCSV.RecordCount() != 3 {
				t.Fatalf("UTF-16 CSV record count = %d, want 3", docCSV.RecordCount())
			}
			csvTexts, err := docCSV.ReadRecordRangeText(0, 3, 0)
			if err != nil || len(csvTexts) != 3 {
				t.Fatalf("UTF-16 CSV ReadRecordRangeText: %q err=%v", csvTexts, err)
			}
			for i, want := range lines {
				if csvTexts[i] != want {
					t.Fatalf("UTF-16 CSV row %d = %q, want %q", i, csvTexts[i], want)
				}
			}
		})
	}
}

func TestDocumentGBKCSVAndUTF8BOMSkipSaveReload(t *testing.T) {
	dir := t.TempDir()

	// 1. GBK CSV file with Chinese + quoted multiline + safe truncation.
	gbkPath := filepath.Join(dir, "orders_gbk.csv")
	gbkContent := "订单号,备注,金额\n" +
		"HS001,\"第一行\n第二行\",100.00\n" +
		"HS002," + strings.Repeat("中文", 40) + ",200.00\n"
	gbkRaw, err := EncodingGBK.EncodeString(gbkContent)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(gbkPath, gbkRaw, 0o644); err != nil {
		t.Fatal(err)
	}

	doc, err := OpenDocument(gbkPath, DocumentOptions{
		Encoding: EncodingGBK,
		Index:    IndexOptions{InitialRecords: -1},
		NewSplitterForEncoding: func(e Encoding) func() RecordSplitter {
			return NewCSVRecordSplitterForEncoding(e, ',')
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer doc.Close()

	if doc.RecordCount() != 3 {
		t.Fatalf("GBK CSV count = %d, want 3", doc.RecordCount())
	}
	r1, _, err := doc.ReadRecordText(1, 0)
	if err != nil || r1 != "HS001,\"第一行\n第二行\",100.00\n" {
		t.Fatalf("GBK CSV row 1 = %q err=%v", r1, err)
	}
	// Truncate row 2 at an odd byte count inside GBK Chinese text: decoded string must not contain U+FFFD!
	r2Trunc, truncated, err := doc.ReadRecordText(2, 13)
	if err != nil || !truncated || strings.ContainsRune(r2Trunc, '\ufffd') {
		t.Fatalf("GBK truncated row 2 = %q truncated=%v err=%v", r2Trunc, truncated, err)
	}

	// Edit GBK document via InsertText and Save atomically.
	if err := doc.InsertText(doc.Len(), "HS003,新增,300.00\n"); err != nil {
		t.Fatal(err)
	}
	if _, err := doc.Save(context.Background(), SaveOptions{}); err != nil {
		t.Fatal(err)
	}
	if doc.RecordCount() != 4 {
		t.Fatalf("after GBK Save count = %d, want 4", doc.RecordCount())
	}

	// 2. UTF-8 BOM file: record 0 starts cleanly after 3-byte BOM; LocateOffset(0) maps to record 0.
	bomPath := filepath.Join(dir, "bom.csv")
	bomBytes := append([]byte{0xEF, 0xBB, 0xBF}, []byte("col1,col2\n1,2\n")...)
	if err := os.WriteFile(bomPath, bomBytes, 0o644); err != nil {
		t.Fatal(err)
	}
	bomDoc, err := OpenDocument(bomPath, DocumentOptions{
		Index:                  IndexOptions{InitialRecords: -1},
		NewSplitterForEncoding: NewLineSplitterForEncoding,
	})
	if err != nil {
		t.Fatal(err)
	}
	defer bomDoc.Close()

	if bomDoc.Encoding() != EncodingUTF8BOM || bomDoc.BOMLen() != 3 {
		t.Fatalf("BOM doc meta = (%q, %d)", bomDoc.Encoding(), bomDoc.BOMLen())
	}
	hdr, _, err := bomDoc.ReadRecordText(0, 0)
	if err != nil || hdr != "col1,col2\n" {
		t.Fatalf("BOM row 0 = %q (must not contain BOM), err=%v", hdr, err)
	}
	sp0, err := bomDoc.LocateOffset(0)
	if err != nil || sp0.Index != 0 || sp0.Start != 3 {
		t.Fatalf("LocateOffset(0) on BOM doc = %+v err=%v", sp0, err)
	}
	// Deleting the 3-byte BOM refreshes BOMLen() -> 0, and Undo restores BOMLen() -> 3 AND SparseIndex.startOffset -> 3.
	if err := bomDoc.Delete(0, 3); err != nil {
		t.Fatal(err)
	}
	if bomDoc.BOMLen() != 0 {
		t.Fatalf("after deleting BOM: BOMLen() = %d, want 0", bomDoc.BOMLen())
	}
	if !bomDoc.Undo() || bomDoc.BOMLen() != 3 {
		t.Fatalf("after Undo of BOM deletion: BOMLen() = %d, want 3", bomDoc.BOMLen())
	}
	hdrAfterUndo, _, err := bomDoc.ReadRecordText(0, 0)
	if err != nil || hdrAfterUndo != "col1,col2\n" {
		t.Fatalf("after Undo of BOM deletion: row 0 = %q (must skip restored BOM), err=%v", hdrAfterUndo, err)
	}
	spAfterUndo, err := bomDoc.LocateOffset(0)
	if err != nil || spAfterUndo.Index != 0 || spAfterUndo.Start != 3 {
		t.Fatalf("LocateOffset(0) after BOM Undo = %+v err=%v", spAfterUndo, err)
	}
}
