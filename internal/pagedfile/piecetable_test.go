package pagedfile

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"testing"
)

func readAllPieceTable(t *testing.T, pt *PieceTable) []byte {
	t.Helper()
	var buf bytes.Buffer
	if _, err := pt.WriteTo(&buf); err != nil {
		t.Fatalf("WriteTo failed: %v", err)
	}
	// Also verify ReadAt matches WriteTo byte-for-byte.
	out := make([]byte, pt.Len())
	if len(out) > 0 {
		n, err := pt.ReadAt(out, 0)
		if err != nil && err != io.EOF {
			t.Fatalf("ReadAt failed: %v", err)
		}
		if n != len(out) || !bytes.Equal(out, buf.Bytes()) {
			t.Fatalf("ReadAt (%q) != WriteTo (%q)", out, buf.Bytes())
		}
	}
	return buf.Bytes()
}

func TestPieceTableOverwriteInsertDeleteUndoRedoAndSave(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "binary.dat")
	orig := []byte("0123456789ABCDEF")
	if err := os.WriteFile(path, orig, 0o644); err != nil {
		t.Fatal(err)
	}

	st, err := Open(path, Options{PageSize: 8, MaxPages: 4})
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	pt, err := NewPieceTable(st)
	if err != nil {
		t.Fatal(err)
	}
	if pt.Modified() || pt.Len() != 16 {
		t.Fatalf("initial PieceTable: modified=%v len=%d", pt.Modified(), pt.Len())
	}

	// 1. Overwrite bytes in the middle (Hex editor style).
	if err := pt.Overwrite(4, []byte("WXYZ")); err != nil {
		t.Fatal(err)
	}
	if got := string(readAllPieceTable(t, pt)); got != "0123WXYZ89ABCDEF" {
		t.Fatalf("after Overwrite: got %q", got)
	}

	// 2. Insert bytes.
	if err := pt.Insert(8, []byte("--")); err != nil {
		t.Fatal(err)
	}
	if got := string(readAllPieceTable(t, pt)); got != "0123WXYZ--89ABCDEF" {
		t.Fatalf("after Insert: got %q", got)
	}

	// 3. Delete spanning original + added pieces.
	if err := pt.Delete(6, 6); err != nil {
		t.Fatal(err)
	}
	if got := string(readAllPieceTable(t, pt)); got != "0123WXABCDEF" {
		t.Fatalf("after Delete: got %q", got)
	}

	// 4. Undo / Redo round-trip.
	if !pt.Undo() || string(readAllPieceTable(t, pt)) != "0123WXYZ--89ABCDEF" {
		t.Fatalf("after Undo 1: got %q", readAllPieceTable(t, pt))
	}
	if !pt.Undo() || string(readAllPieceTable(t, pt)) != "0123WXYZ89ABCDEF" {
		t.Fatalf("after Undo 2: got %q", readAllPieceTable(t, pt))
	}
	if !pt.Undo() || string(readAllPieceTable(t, pt)) != "0123456789ABCDEF" {
		t.Fatalf("after Undo 3: got %q", readAllPieceTable(t, pt))
	}
	// Undoing all the way back to the saved state must report Modified()==false.
	if pt.Modified() {
		t.Fatal("expected Modified()==false after undoing back to initial saved state")
	}
	if !pt.Redo() || !pt.Modified() {
		t.Fatal("expected Redo to restore Modified()==true")
	}
	if !pt.Redo() || !pt.Redo() {
		t.Fatal("expected remaining 2 Redo steps")
	}
	if got := string(readAllPieceTable(t, pt)); got != "0123WXABCDEF" {
		t.Fatalf("after 3 Redos: got %q", got)
	}

	// 5. Stream-save atomically via SaveAtomic to a target file (on Windows,
	//    replacing the open backing Store itself requires SaveAndReopen / SaveAndReset,
	//    which is tested in TestPieceTableDeltaUndoCompactBinarySearchAndSaveAndReset).
	outPath := filepath.Join(dir, "saved.dat")
	if err := os.WriteFile(outPath, orig, 0o644); err != nil {
		t.Fatal(err)
	}
	fp, err := fingerprintFile(outPath)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := SaveAtomic(context.Background(), outPath, SaveOptions{Expected: &fp}, func(w io.Writer) error {
		_, err := pt.WriteTo(w)
		return err
	}); err != nil {
		t.Fatalf("SaveAtomic(PieceTable) failed: %v", err)
	}
	pt.MarkSaved()
	if pt.Modified() {
		t.Fatal("expected Modified()==false after MarkSaved")
	}
	disk, err := os.ReadFile(outPath)
	if err != nil || string(disk) != "0123WXABCDEF" {
		t.Fatalf("saved file = %q err=%v", disk, err)
	}
}

func TestPieceTableDeltaUndoCompactBinarySearchAndSaveAndReset(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "edited.dat")
	orig := bytes.Repeat([]byte("abcdefghij"), 100) // 1000 bytes
	if err := os.WriteFile(path, orig, 0o644); err != nil {
		t.Fatal(err)
	}

	st, err := Open(path, Options{PageSize: 64, MaxPages: 8})
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	pt, err := NewPieceTable(st)
	if err != nil {
		t.Fatal(err)
	}

	// Keep a reference byte slice in sync across 250 scattered edits to verify
	// O(log P) pieceEnds binary search and compact pieceDelta undo records.
	expected := append([]byte(nil), orig...)
	for i := 0; i < 250; i++ {
		pos := int64((i * 37) % (len(expected) + 1))
		switch i % 3 {
		case 0:
			ins := []byte("XYZ")
			if err := pt.Insert(pos, ins); err != nil {
				t.Fatalf("Insert %d failed: %v", i, err)
			}
			expected = append(expected[:pos], append(ins, expected[pos:]...)...)
		case 1:
			if len(expected) < 4 {
				continue
			}
			if pos > int64(len(expected)-2) {
				pos = int64(len(expected) - 2)
			}
			ow := []byte("99")
			if err := pt.Overwrite(pos, ow); err != nil {
				t.Fatalf("Overwrite %d failed: %v", i, err)
			}
			copy(expected[pos:], ow)
		case 2:
			if len(expected) < 10 {
				continue
			}
			if pos > int64(len(expected)-2) {
				pos = int64(len(expected) - 2)
			}
			if err := pt.Delete(pos, 2); err != nil {
				t.Fatalf("Delete %d failed: %v", i, err)
			}
			expected = append(expected[:pos], expected[pos+2:]...)
		}
	}

	if got := readAllPieceTable(t, pt); !bytes.Equal(got, expected) {
		t.Fatalf("after 250 edits: len=%d want %d", len(got), len(expected))
	}

	// Verify every undo delta is compact (O(1) local window, never cloning all pieces).
	if len(pt.pieces) < 50 {
		t.Fatalf("expected many pieces after scattered edits, got %d", len(pt.pieces))
	}
	for i, d := range pt.undoStack {
		if len(d.oldPieces) > 6 {
			t.Fatalf("undo delta %d stored %d pieces (not O(1) compact)", i, len(d.oldPieces))
		}
	}

	// Undo all the way back to original and verify Modified()==false, then Redo all.
	steps := 0
	for pt.Undo() {
		steps++
	}
	if steps != 250 {
		t.Fatalf("undid %d steps, want 250", steps)
	}
	if pt.Modified() {
		t.Fatal("expected Modified()==false after full Undo back to original")
	}
	if got := readAllPieceTable(t, pt); !bytes.Equal(got, orig) {
		t.Fatal("content after full Undo != orig")
	}
	for pt.Redo() {
	}
	if got := readAllPieceTable(t, pt); !bytes.Equal(got, expected) {
		t.Fatal("content after full Redo != expected")
	}

	// SaveAndReset atomically writes, closes/reopens Store, and resets PieceTable to 1 original piece.
	fp := st.Fingerprint()
	if _, err := pt.SaveAndReset(context.Background(), SaveOptions{Expected: &fp}); err != nil {
		t.Fatalf("SaveAndReset failed: %v", err)
	}
	if pt.Modified() || pt.CanUndo() || pt.CanRedo() || len(pt.pieces) != 1 {
		t.Fatalf("after SaveAndReset: modified=%v undo=%v redo=%v pieces=%d",
			pt.Modified(), pt.CanUndo(), pt.CanRedo(), len(pt.pieces))
	}
	if got := readAllPieceTable(t, pt); !bytes.Equal(got, expected) {
		t.Fatal("PieceTable content after SaveAndReset != expected")
	}
	disk, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(disk, expected) {
		t.Fatalf("disk content after SaveAndReset mismatch: err=%v", err)
	}
}

func TestPieceTableSaveAndResetAbortsOnConcurrentEdit(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "concurrent_save.dat")
	orig := bytes.Repeat([]byte("A"), 128*1024)
	if err := os.WriteFile(path, orig, 0o644); err != nil {
		t.Fatal(err)
	}

	st, err := Open(path, Options{PageSize: 4096, MaxPages: 8})
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	pt, err := NewPieceTable(st)
	if err != nil {
		t.Fatal(err)
	}
	if err := pt.Overwrite(0, []byte("EDIT1")); err != nil {
		t.Fatal(err)
	}

	// Mutate PieceTable while SaveAndReset is streaming via OnProgress hook.
	mutated := false
	_, err = pt.SaveAndReset(context.Background(), SaveOptions{
		BufferSize: 16 * 1024,
		OnProgress: func(int64) {
			if !mutated {
				mutated = true
				_ = pt.Insert(5, []byte("_CONCURRENT_"))
			}
		},
	})
	if !errors.Is(err, ErrConcurrentEdit) {
		t.Fatalf("expected ErrConcurrentEdit, got %v", err)
	}
	// Disk file must remain untouched (orig) and PieceTable must retain the concurrent edit.
	disk, rerr := os.ReadFile(path)
	if rerr != nil || !bytes.Equal(disk, orig) {
		t.Fatalf("disk file was unexpectedly altered on aborted save: err=%v", rerr)
	}
	prefix, serr := pt.Slice(0, 17)
	if serr != nil || string(prefix) != "EDIT1_CONCURRENT_" {
		t.Fatalf("concurrent edit was lost: got %q err=%v", prefix, serr)
	}
	if !pt.Modified() {
		t.Fatal("expected Modified()==true after aborted save")
	}
}
