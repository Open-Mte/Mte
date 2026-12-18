package textfile

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSaveToFirstWriteAndOverwrite(t *testing.T) {
	draft := Untitled("")
	if !draft.IsUntitled() || draft.Encoding() != UTF8 || !errors.Is(draft.Save(strings.NewReader("")), os.ErrInvalid) {
		t.Fatal("untitled documents should require a destination and default to UTF-8")
	}
	path := filepath.Join(t.TempDir(), "created.txt")
	got, err := draft.SaveTo(path, strings.NewReader("你好\r\n"), UTF8BOM)
	if err != nil || !draft.IsUntitled() || got.IsUntitled() || got.Encoding() != UTF8BOM {
		t.Fatal("Save As must leave the source untouched", err)
	}
	checkDisk(t, path, bom+"你好\r\n")
	if err := got.Save(strings.NewReader("updated")); err != nil {
		t.Fatal(err)
	}
	checkDisk(t, path, bom+"updated")
	other := sample(t, "old")
	target, err := got.SaveTo(other, strings.NewReader("copied"), UTF8)
	if err != nil || target.Encoding() != UTF8 || target.SameContent(got) {
		t.Fatal("missing new disk revision", err)
	}
	checkDisk(t, path, bom+"updated")
	checkDisk(t, other, "copied")
	// Saving back to one's own path is still subject to revision checks.
	if _, err := got.SaveTo(path, strings.NewReader("new"), UTF8); err != nil {
		t.Fatal(err)
	}
	if _, err := got.SaveTo(path, strings.NewReader("stale"), UTF8); !errors.Is(err, ErrChanged) {
		t.Fatalf("expected conflict on original path, got %v", err)
	}
	checkDisk(t, path, "new")
}

type competingCreator string

func (path competingCreator) WriteTo(w io.Writer) (int64, error) {
	if err := os.WriteFile(string(path), []byte("other"), 0600); err != nil {
		return 0, err
	}
	return strings.NewReader("mine").WriteTo(w)
}

func TestSaveToRejectsFailuresAndRaces(t *testing.T) {
	f := Untitled(UTF8)
	path := filepath.Join(t.TempDir(), "new")
	if _, err := f.SaveTo(path, partial{}, UTF8); err == nil {
		t.Fatal("partial write succeeded")
	}
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("partial write created a file", err)
	}
	if _, err := f.SaveTo(path, competingCreator(path), UTF8); !errors.Is(err, os.ErrExist) {
		t.Fatal("concurrently created destination should win", err)
	}
	checkDisk(t, path, "other")
	if _, err := f.SaveTo(path, partial{}, UTF8); err == nil {
		t.Fatal("failed overwrite succeeded")
	}
	checkDisk(t, path, "other")
	link := filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(path, link); err != nil {
		t.Skip(err)
	}
	if _, err := f.SaveTo(link, strings.NewReader("text"), UTF8); err == nil {
		t.Fatal("replaced a symlink")
	}
	checkDisk(t, path, "other")
}
