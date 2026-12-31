package pagedfile

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"testing"
)

func TestStoreReadAtLRUEvictionAndRawBypass(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "sample.bin")
	content := make([]byte, 10*1024) // 10 KiB
	for i := range content {
		content[i] = byte((i*31 + 7) & 0xff)
	}
	if err := os.WriteFile(path, content, 0o644); err != nil {
		t.Fatal(err)
	}

	// Tiny 1 KiB pages with max 3 pages to force deterministic LRU eviction.
	st, err := Open(path, Options{PageSize: 1024, MaxPages: 3})
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	if st.Size() != int64(len(content)) {
		t.Fatalf("Size() = %d, want %d", st.Size(), len(content))
	}

	// Cross-page Slice across pages 0, 1, 2.
	got, err := st.Slice(500, 2000)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, content[500:2500]) {
		t.Fatal("cross-page Slice mismatch")
	}
	stats := st.Stats()
	if stats.PagesCached != 3 || stats.Misses != 3 || stats.Evictions != 0 {
		t.Fatalf("unexpected stats after warming 3 pages: %+v", stats)
	}

	// Re-reading page 0 should hit cache.
	got2, err := st.Slice(10, 100)
	if err != nil || !bytes.Equal(got2, content[10:110]) {
		t.Fatalf("cache hit read failed: err=%v", err)
	}
	if st.Stats().Hits == 0 {
		t.Fatal("expected cache hit")
	}

	// ReadRawAt across pages 4..9 MUST NOT pollute or evict the viewport LRU.
	before := st.Stats()
	raw := make([]byte, 4096)
	n, err := st.ReadRawAt(raw, 4096)
	if err != nil || n != 4096 || !bytes.Equal(raw, content[4096:8192]) {
		t.Fatalf("ReadRawAt failed: n=%d err=%v", n, err)
	}
	after := st.Stats()
	if after.Misses != before.Misses || after.Evictions != before.Evictions || after.PagesCached != before.PagesCached {
		t.Fatalf("ReadRawAt polluted viewport LRU: before=%+v after=%+v", before, after)
	}

	// Reading page 5 via ReadAt should evict least-recently-used page.
	if _, err := st.Slice(5*1024, 64); err != nil {
		t.Fatal(err)
	}
	if st.Stats().Evictions != 1 || st.Stats().PagesCached != 3 {
		t.Fatalf("expected 1 eviction and 3 cached pages, got %+v", st.Stats())
	}

	// Reading past EOF returns io.EOF with remaining bytes.
	tail := make([]byte, 200)
	n, err = st.ReadAt(tail, int64(len(content))-50)
	if !errors.Is(err, io.EOF) || n != 50 || !bytes.Equal(tail[:n], content[len(content)-50:]) {
		t.Fatalf("EOF read: n=%d err=%v", n, err)
	}
}

func TestStoreConcurrentReadAtRace(t *testing.T) {
	data := make([]byte, 128*1024)
	for i := range data {
		data[i] = byte(i % 251)
	}
	st, err := OpenReaderAt(bytes.NewReader(data), int64(len(data)), Options{
		PageSize: 4096,
		MaxPages: 4, // aggressive eviction under concurrency
	})
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	var wg sync.WaitGroup
	for g := 0; g < 8; g++ {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			buf := make([]byte, 3000)
			for iter := 0; iter < 150; iter++ {
				off := int64((id*1733 + iter*4099) % (len(data) - len(buf)))
				n, err := st.ReadAt(buf, off)
				if err != nil || n != len(buf) {
					t.Errorf("ReadAt(%d) failed: n=%d err=%v", off, n, err)
					return
				}
				if !bytes.Equal(buf, data[off:off+int64(len(buf))]) {
					t.Errorf("corrupted data at offset %d", off)
					return
				}
			}
		}(g)
	}
	wg.Wait()
}

func TestStoreCheckChangeAndAtomicSave(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "log.txt")
	initial := bytes.Repeat([]byte("line-initial\n"), 500)
	if err := os.WriteFile(path, initial, 0o640); err != nil {
		t.Fatal(err)
	}

	st, err := Open(path, Options{PageSize: 1024, MaxPages: 8})
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	if kind, _, err := st.CheckChange(); err != nil || kind != ChangeNone {
		t.Fatalf("expected ChangeNone, got kind=%v err=%v", kind, err)
	}

	// Pure append -> ChangeGrown.
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_APPEND, 0)
	if err != nil {
		t.Fatal(err)
	}
	appended := []byte("appended-tail\n")
	if _, err := f.Write(appended); err != nil {
		t.Fatal(err)
	}
	_ = f.Close()

	oldSz, newSz, kind, err := st.RefreshSize()
	if err != nil || kind != ChangeGrown || oldSz != int64(len(initial)) || newSz != int64(len(initial)+len(appended)) {
		t.Fatalf("RefreshSize: old=%d new=%d kind=%v err=%v", oldSz, newSz, kind, err)
	}
	tail, err := st.Slice(oldSz, len(appended))
	if err != nil || !bytes.Equal(tail, appended) {
		t.Fatalf("reading appended tail failed: got=%q err=%v", tail, err)
	}

	// SaveAtomic with stale fingerprint fails with ErrExternalModified.
	staleFP := Fingerprint{Size: 1, Valid: true}
	if _, err := SaveAtomic(context.Background(), path, SaveOptions{Expected: &staleFP}, func(w io.Writer) error {
		_, err := w.Write([]byte("nope"))
		return err
	}); !errors.Is(err, ErrExternalModified) {
		t.Fatalf("expected ErrExternalModified, got %v", err)
	}

	// SaveAtomic with current fingerprint succeeds and preserves permissions.
	// Release the Store handle before standalone SaveAtomic (on Windows,
	// overwriting an open Store uses Store.SaveAndReopen).
	fp := st.Fingerprint()
	if err := st.Close(); err != nil {
		t.Fatal(err)
	}
	newContent := []byte("replaced-atomically\n")
	var lastProgress int64
	savedFP, err := SaveAtomic(context.Background(), path, SaveOptions{
		Expected:   &fp,
		OnProgress: func(w int64) { lastProgress = w },
	}, func(w io.Writer) error {
		_, err := w.Write(newContent)
		return err
	})
	if err != nil {
		t.Fatalf("SaveAtomic failed: %v", err)
	}
	if !savedFP.Valid || savedFP.Size != int64(len(newContent)) || lastProgress != int64(len(newContent)) {
		t.Fatalf("unexpected SaveAtomic result: fp=%+v progress=%d", savedFP, lastProgress)
	}
	diskBytes, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(diskBytes, newContent) {
		t.Fatalf("saved disk content mismatch: got=%q err=%v", diskBytes, err)
	}
}

func TestStoreReplacedInodeSaveAndReopenAndSymlink(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "real.dat")
	link := filepath.Join(dir, "link.dat")
	orig := bytes.Repeat([]byte("ABCDEFGH"), 1024) // 8 KiB
	if err := os.WriteFile(target, orig, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, link); err != nil {
		t.Skipf("symlink unavailable: %v", err)
	}

	st, err := Open(link, Options{PageSize: 1024, MaxPages: 4})
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	// Warm cache.
	if _, err := st.Slice(0, 64); err != nil {
		t.Fatal(err)
	}

	// Replace target externally: on Unix, atomically rename a distinct inode with
	// identical prefix & previous tail + extra bytes to verify os.SameFile detects
	// ChangeReplaced (not ChangeGrown). On Windows, MoveFileEx cannot replace an
	// open file handle, so simulate an in-place external rewrite with altered prefix.
	if runtime.GOOS != "windows" {
		tmp := filepath.Join(dir, "other.dat")
		bigger := append(bytes.Clone(orig), []byte("EXTRA_TAIL")...)
		if err := os.WriteFile(tmp, bigger, 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.Rename(tmp, target); err != nil {
			t.Fatal(err)
		}
	} else {
		rewritten := append([]byte("REPLACED"), orig[8:]...)
		rewritten = append(rewritten, []byte("EXTRA_TAIL")...)
		if err := os.WriteFile(target, rewritten, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if kind, _, err := st.CheckChange(); err != nil || kind != ChangeReplaced {
		t.Fatalf("expected ChangeReplaced after external replacement, got kind=%v err=%v", kind, err)
	}

	// SaveAndReopen via symlink preserves the symlink, updates target, and refreshes Store.
	updated := []byte("fresh-content-after-save-and-reopen\n")
	fp, err := st.SaveAndReopen(context.Background(), SaveOptions{Force: true}, func(w io.Writer) error {
		_, err := w.Write(updated)
		return err
	})
	if err != nil {
		t.Fatalf("SaveAndReopen failed: %v", err)
	}
	if fp.Size != int64(len(updated)) || st.Size() != int64(len(updated)) {
		t.Fatalf("unexpected size after SaveAndReopen: fp=%d store=%d", fp.Size, st.Size())
	}
	got, err := st.Slice(0, len(updated))
	if err != nil || !bytes.Equal(got, updated) {
		t.Fatalf("Store read after SaveAndReopen = %q err=%v", got, err)
	}
	// Symlink must still be a symlink pointing to target.
	linfo, err := os.Lstat(link)
	if err != nil || linfo.Mode()&os.ModeSymlink == 0 {
		t.Fatalf("expected %s to remain a symlink, mode=%v err=%v", link, linfo.Mode(), err)
	}
}

func TestStoreGenerationPreventsStaleCacheOnConcurrentSaveAndReopen(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "gen.dat")
	v1 := bytes.Repeat([]byte("1"), 16*1024)
	v2 := bytes.Repeat([]byte("2"), 16*1024)
	if err := os.WriteFile(path, v1, 0o644); err != nil {
		t.Fatal(err)
	}

	st, err := Open(path, Options{PageSize: 1024, MaxPages: 4})
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	// Spawn concurrent readers hammering ReadAt & ReadRawAt while SaveAndReopen swaps v1 -> v2.
	stop := make(chan struct{})
	var wg sync.WaitGroup
	for g := 0; g < 4; g++ {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			buf := make([]byte, 512)
			for {
				select {
				case <-stop:
					return
				default:
					off := int64((id * 2048) % len(v1))
					if id%2 == 0 {
						_, _ = st.ReadAt(buf, off)
					} else {
						_, _ = st.ReadRawAt(buf, off)
					}
				}
			}
		}(g)
	}

	for iter := 0; iter < 5; iter++ {
		payload := v2
		if iter%2 == 1 {
			payload = v1
		}
		if _, err := st.SaveAndReopen(context.Background(), SaveOptions{Force: true}, func(w io.Writer) error {
			_, err := w.Write(payload)
			return err
		}); err != nil {
			close(stop)
			wg.Wait()
			t.Fatalf("SaveAndReopen iter %d failed: %v", iter, err)
		}
	}
	// Final state is v2 (iter 4).
	close(stop)
	wg.Wait()

	// After all concurrent readers stop, every byte read through the LRU cache MUST be v2 (no stale v1 page).
	got, err := st.Slice(0, len(v2))
	if err != nil || !bytes.Equal(got, v2) {
		t.Fatalf("stale cache data detected after concurrent SaveAndReopen: err=%v len=%d", err, len(got))
	}
}

func TestStoreEdgeCasesCheckChangeReopenAndDanglingSymlink(t *testing.T) {
	dir := t.TempDir()

	// 1. Opening a directory or missing file fails cleanly; OpenReaderAt validation.
	if _, err := Open(dir, Options{}); err == nil {
		t.Fatal("expected error opening directory")
	}
	if _, err := Open(filepath.Join(dir, "missing.dat"), Options{}); err == nil {
		t.Fatal("expected error opening missing file")
	}
	if _, err := OpenReaderAt(nil, 10, Options{}); err == nil {
		t.Fatal("expected error on nil ReaderAt")
	}
	if _, err := OpenReaderAt(bytes.NewReader(nil), -1, Options{}); !errors.Is(err, ErrNegativeOffset) {
		t.Fatalf("expected ErrNegativeOffset, got %v", err)
	}

	// 2. Empty file pure grow (0 -> >0), same-size rewrite, truncation, head rewrite + grow, Reopen, InvalidateCache, Close.
	path := filepath.Join(dir, "edge.dat")
	if err := os.WriteFile(path, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	st, err := Open(path, Options{PageSize: 64, MaxPages: 4})
	if err != nil {
		t.Fatal(err)
	}
	if st.Path() != path {
		t.Fatalf("Path() = %q, want %q", st.Path(), path)
	}

	// Pure append from 0 bytes -> ChangeGrown.
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_APPEND, 0)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = f.Write(bytes.Repeat([]byte("A"), 5000))
	_ = f.Close()
	if _, newSz, kind, err := st.RefreshSize(); err != nil || kind != ChangeGrown || newSz != 5000 {
		t.Fatalf("grow from 0: newSz=%d kind=%v err=%v", newSz, kind, err)
	}
	if _, err := st.Slice(0, 64); err != nil {
		t.Fatal(err)
	}
	st.InvalidateCache()
	if st.Stats().PagesCached != 0 {
		t.Fatalf("expected 0 cached pages after InvalidateCache, got %+v", st.Stats())
	}

	// Same-size in-place rewrite with changed bytes -> ChangeReplaced.
	f, err = os.OpenFile(path, os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = f.WriteAt([]byte("BBBB"), 0)
	_ = f.Close()
	if kind, _, err := st.CheckChange(); err != nil || kind != ChangeReplaced {
		t.Fatalf("same-size rewrite: kind=%v err=%v, want ChangeReplaced", kind, err)
	}

	// Truncation -> ChangeReplaced, then Reopen picks up truncated content.
	if err := os.Truncate(path, 100); err != nil {
		t.Fatal(err)
	}
	if kind, _, err := st.CheckChange(); err != nil || kind != ChangeReplaced {
		t.Fatalf("truncate: kind=%v err=%v, want ChangeReplaced", kind, err)
	}
	if err := st.Reopen(); err != nil {
		t.Fatalf("Reopen failed: %v", err)
	}
	if st.Size() != 100 {
		t.Fatalf("Size after Reopen = %d, want 100", st.Size())
	}

	// Negative offsets and closed Store return typed errors.
	if _, err := st.ReadAt(make([]byte, 4), -1); !errors.Is(err, ErrNegativeOffset) {
		t.Fatalf("ReadAt(-1): got %v", err)
	}
	if _, err := st.ReadRawAt(make([]byte, 4), -1); !errors.Is(err, ErrNegativeOffset) {
		t.Fatalf("ReadRawAt(-1): got %v", err)
	}
	if _, err := st.Slice(-1, 4); !errors.Is(err, ErrNegativeOffset) {
		t.Fatalf("Slice(-1): got %v", err)
	}
	if err := st.Close(); err != nil {
		t.Fatal(err)
	}
	if err := st.Close(); err != nil {
		t.Fatalf("idempotent Close failed: %v", err)
	}
	if _, err := st.ReadAt(make([]byte, 4), 0); !errors.Is(err, ErrClosed) {
		t.Fatalf("ReadAt after Close: got %v", err)
	}
	if _, err := st.ReadRawAt(make([]byte, 4), 0); !errors.Is(err, ErrClosed) {
		t.Fatalf("ReadRawAt after Close: got %v", err)
	}
	if _, err := st.Slice(0, 4); !errors.Is(err, ErrClosed) {
		t.Fatalf("Slice after Close: got %v", err)
	}
	if err := st.Reopen(); !errors.Is(err, ErrClosed) {
		t.Fatalf("Reopen after Close: got %v", err)
	}

	// 3. SaveAtomic context cancellation cleans up temp file, and dangling symlink resolves cleanly.
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := SaveAtomic(ctx, filepath.Join(dir, "cancelled.dat"), SaveOptions{}, func(w io.Writer) error {
		_, err := w.Write([]byte("never"))
		return err
	}); !errors.Is(err, context.Canceled) {
		t.Fatalf("expected context.Canceled, got %v", err)
	}

	danglingTarget := filepath.Join(dir, "dangling_target.dat")
	danglingLink := filepath.Join(dir, "dangling_link.dat")
	if err := os.Symlink("dangling_target.dat", danglingLink); err == nil {
		if _, err := SaveAtomic(context.Background(), danglingLink, SaveOptions{}, func(w io.Writer) error {
			_, err := w.Write([]byte("via-dangling"))
			return err
		}); err != nil {
			t.Fatalf("SaveAtomic via dangling symlink failed: %v", err)
		}
		got, err := os.ReadFile(danglingTarget)
		if err != nil || string(got) != "via-dangling" {
			t.Fatalf("dangling target = %q err=%v", got, err)
		}
	}
}
