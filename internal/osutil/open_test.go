package osutil

import (
	"io"
	"os"
	"path/filepath"
	"testing"
)

func TestOpenReadSharedAllowsConcurrentWrite(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "shared.txt")
	if err := os.WriteFile(path, []byte("initial"), 0o644); err != nil {
		t.Fatal(err)
	}

	f, err := OpenReadShared(path)
	if err != nil {
		t.Fatalf("OpenReadShared failed: %v", err)
	}
	defer f.Close()

	got, err := io.ReadAll(f)
	if err != nil || string(got) != "initial" {
		t.Fatalf("ReadAll = %q, %v", got, err)
	}

	// Concurrent in-place overwrite must succeed while the shared read handle is open.
	if err := os.WriteFile(path, []byte("updated-content"), 0o644); err != nil {
		t.Fatalf("concurrent overwrite failed while OpenReadShared handle was open: %v", err)
	}

	buf := make([]byte, len("updated-content"))
	if n, err := f.ReadAt(buf, 0); err != nil || n != len(buf) || string(buf) != "updated-content" {
		t.Fatalf("ReadAt after overwrite = %q (%d), %v", buf, n, err)
	}

	if _, err := OpenReadShared(filepath.Join(dir, "does-not-exist")); !os.IsNotExist(err) {
		t.Fatalf("expected os.IsNotExist error, got %v", err)
	}
}
