package textfile

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func sample(t *testing.T, data string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "sample.go")
	if err := os.WriteFile(path, []byte(data), 0750); err != nil {
		t.Fatal(err)
	}
	return path
}

func checkDisk(t *testing.T, path, want string) {
	t.Helper()
	got, err := os.ReadFile(path)
	if err != nil || string(got) != want {
		t.Fatalf("read %q, %v, want %q", got, err, want)
	}
	entries, err := os.ReadDir(filepath.Dir(path))
	if err != nil || len(entries) != 1 {
		t.Fatalf("unexpected temporary files %v, %v", entries, err)
	}
}

func TestRoundTrip(t *testing.T) {
	for _, prefix := range []string{"", bom} {
		path := sample(t, prefix+"原文\r\n")
		before, err := os.Stat(path)
		if err != nil {
			t.Fatal(err)
		}
		got, file, err := Open(path)
		if err != nil || got != "原文\r\n" {
			t.Fatalf("open %q, %v", got, err)
		}
		for i, next := range []string{"改动\r\n二\n三\r", "", "再写入"} {
			if err := file.Save(strings.NewReader(next)); err != nil {
				t.Fatal(err)
			}
			checkDisk(t, path, prefix+next)
			after, err := os.Stat(path)
			if err != nil || after.Mode() != before.Mode() {
				t.Fatalf("permissions changed: %v, %v", after, err)
			}
			if i == 0 && runtime.GOOS != "windows" && os.SameFile(before, after) {
				t.Error("expected atomic replacement")
			}
		}
	}
}

func TestReadOnly(t *testing.T) {
	path := sample(t, "old")
	if err := os.Chmod(path, 0444); err != nil {
		t.Fatal(err)
	}
	_, file, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := file.Save(strings.NewReader("local")); err == nil {
		t.Fatal("read-only file overwritten")
	}
	checkDisk(t, path, "old")
}

func TestExternalChange(t *testing.T) {
	path := sample(t, "old")
	_, file, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("new"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(path, info.ModTime(), info.ModTime()); err != nil {
		t.Fatal(err)
	}
	if err := file.Save(strings.NewReader("local")); !errors.Is(err, ErrChanged) {
		t.Fatalf("expected conflict, got %v", err)
	}
	checkDisk(t, path, "new")
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err := file.Save(strings.NewReader("local")); !errors.Is(err, ErrChanged) {
		t.Fatalf("expected conflict, got %v", err)
	}
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("deleted file reappeared")
	}
}

func TestUnsupportedFiles(t *testing.T) {
	for _, data := range []string{"a\x00b", "\xff\xfe\x00", strings.Repeat("a", maxBytes+1)} {
		if _, _, err := Open(sample(t, data)); err == nil {
			t.Fatal("unsupported content opened")
		}
	}
	if _, _, err := Open(t.TempDir()); err == nil {
		t.Fatal("directory opened")
	}
	link := filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(sample(t, "text"), link); err != nil {
		t.Skip(err)
	}
	if _, _, err := Open(link); err == nil {
		t.Fatal("symlink opened")
	}
}

type partial struct{}

func (partial) WriteTo(w io.Writer) (int64, error) {
	n, _ := io.WriteString(w, "partial")
	return int64(n), io.ErrUnexpectedEOF
}

func TestFailedSavePreservesFile(t *testing.T) {
	path := sample(t, bom+"old")
	_, file, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	for _, src := range []io.WriterTo{
		partial{}, strings.NewReader("\x00"), strings.NewReader("\xff"),
		strings.NewReader(strings.Repeat("a", maxBytes-len(bom)+1)),
	} {
		if err := file.Save(src); err == nil {
			t.Fatal("expected save to fail")
		}
		checkDisk(t, path, bom+"old")
	}
}
