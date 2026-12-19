package textfile

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestLocalHistoryRestoresExactBytes(t *testing.T) {
	dir := t.TempDir()
	const old = "\xd6\xd0\xce\xc4\r\n\rthird\n"
	path := sample(t, old)
	_, f, err := OpenAs(path, GBK)
	if err != nil {
		t.Fatal(err)
	}
	var prior Version
	if _, err := f.SaveWithPrevious("", strings.NewReader("new"), UTF8BOM, &prior); err != nil {
		t.Fatal(err)
	}
	if err := prior.Archive(dir); err != nil {
		t.Fatal(err)
	}
	checkDisk(t, path, bom+"new")
	items, err := LocalHistory(dir, path)
	if err != nil || len(items) != 1 || items[0].Size != len(old) {
		t.Fatal(items, err)
	}
	v, decoded, err := items[0].Read()
	if err != nil || v.Encoding() != GBK || decoded != "中文\r\n\rthird\n" {
		t.Fatal(v.Encoding(), decoded, err)
	}
	_, other, err := Open(sample(t, "same name"))
	if err != nil || !errors.Is(v.Restore(other, nil), os.ErrInvalid) {
		t.Fatal("wrong path", err)
	}
	if items, err := LocalHistory(dir, other.path); err != nil || len(items) != 0 {
		t.Fatal(items, err)
	}
	if err := os.WriteFile(path, []byte("external"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := v.Restore(f, nil); !errors.Is(err, ErrChanged) {
		t.Fatal("stale restore", err)
	}
	checkDisk(t, path, "external")
	if err := os.WriteFile(path, []byte(bom+"new"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := v.Restore(f, &prior); err != nil {
		t.Fatal(err)
	}
	checkDisk(t, path, old)
	if f.Encoding() != GBK || prior.Encoding() != UTF8BOM || string(prior.data) != bom+"new" {
		t.Fatal("lost encoding or rollback version")
	}
	if err := os.WriteFile(items[0].file, []byte("GBK\n"+strings.Repeat("x", len(old))), 0600); err != nil {
		t.Fatal(err)
	}
	if _, _, err := items[0].Read(); err == nil {
		t.Fatal("damaged history was accepted")
	}
}

func TestLocalHistorySaveAsAndLimits(t *testing.T) {
	dir := t.TempDir()
	path := sample(t, "")
	draft := Untitled(UTF8)
	var prior Version
	f, err := draft.SaveWithPrevious(path, strings.NewReader("one"), UTF8, &prior)
	if err != nil {
		t.Fatal(err)
	}
	if err := prior.Archive(dir); err != nil {
		t.Fatal(err)
	}
	items, err := LocalHistory(dir, path)
	if err != nil || len(items) != 1 || items[0].Size != 0 {
		t.Fatal(items, err)
	}
	if _, err = f.SaveWithPrevious("", strings.NewReader("one"), UTF8, &prior); err != nil || prior.path != "" {
		t.Fatal("duplicate", err)
	}
	for i := 0; i <= historyPerFile; i++ {
		if _, err = f.SaveWithPrevious("", strings.NewReader(fmt.Sprint(i)), UTF8, &prior); err != nil {
			t.Fatal(err)
		}
		if err := prior.Archive(dir); err != nil {
			t.Fatal(err)
		}
	}
	items, err = LocalHistory(dir, path)
	if err != nil || len(items) != historyPerFile {
		t.Fatal(len(items), err)
	}
	for i, entry := range items {
		_, text, err := entry.Read()
		if err != nil || text != fmt.Sprint(historyPerFile-i-1) {
			t.Fatalf("entry %d: %q %v", i, text, err)
		}
	}
	if _, err := f.SaveWithPrevious("", strings.NewReader(strings.Repeat("a", HistorySizeLimit+1)), UTF8, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := f.SaveWithPrevious("", strings.NewReader("smaller"), UTF8, &prior); err != nil || prior.path != "" {
		t.Fatal("oversize snapshot", err)
	}

	// A binary destination chosen for Save As is never retained.
	target := sample(t, "binary\x00bytes")
	if _, err := draft.SaveWithPrevious(target, strings.NewReader("new"), UTF8, &prior); err != nil {
		t.Fatal(err)
	}
	if err := prior.Archive(dir); err != nil {
		t.Fatal(err)
	}
	if items, err := LocalHistory(dir, target); err != nil || len(items) != 0 {
		t.Fatal(len(items), err)
	}
	if err := prior.Archive(""); err != nil {
		t.Fatal(err)
	}
	if entries, err := os.ReadDir(filepath.Dir(path)); err != nil || len(entries) != 1 {
		t.Fatal("history leaked into project", entries, err)
	}
}

func TestHistorySaveAndRecoverMissing(t *testing.T) {
	dir, root := t.TempDir(), t.TempDir()
	path := filepath.Join(root, "docs", "nested", "note.txt")
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	restore := func(s string) {
		f := Untitled(UTF8BOM)
		c := HistoryCapture{MaxSize: HistorySizeLimit, MaxEntries: 50}
		if _, err := f.SaveWithHistory(path, strings.NewReader(s), UTF8BOM, &c); err != nil {
			t.Fatal(err)
		}
		if err := c.Archive(dir, false); err != nil {
			t.Fatal(err)
		}
	}
	restore("hello\r\n世界\n")
	if err := os.RemoveAll(filepath.Join(root, "docs")); err != nil {
		t.Fatal(err)
	}
	if files, err := HistoryFiles(t.Context(), dir, t.TempDir()); err != nil || len(files) != 0 {
		t.Fatal("leaked other workspace", files, err)
	}
	files, err := HistoryFiles(t.Context(), dir, root)
	if err != nil || len(files) != 1 || files[0] != path {
		t.Fatal(files, err)
	}
	entries, err := TimelineHistory(dir, path)
	if err != nil || len(entries) != 1 {
		t.Fatal(entries, err)
	}
	v, _, err := entries[0].Read()
	if err != nil {
		t.Fatal(err)
	}
	if err := v.RestoreDeleted(t.TempDir()); err == nil {
		t.Fatal("escaped workspace")
	}
	if err := v.RestoreDeleted(root); err != nil {
		t.Fatal(err)
	}
	checkDisk(t, path, bom+"hello\r\n世界\n")
	if err := os.WriteFile(path, []byte("external"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := v.RestoreDeleted(root); err == nil {
		t.Fatal("overwrote existing entry")
	}
	checkDisk(t, path, "external")
	if err := os.RemoveAll(filepath.Join(root, "docs")); err != nil {
		t.Fatal(err)
	}
	outside := t.TempDir()
	if err := os.Symlink(outside, filepath.Join(root, "docs")); err == nil {
		if err := v.RestoreDeleted(root); err == nil {
			t.Fatal("followed symlink")
		}
		if _, err := os.Stat(filepath.Join(outside, "nested")); !os.IsNotExist(err) {
			t.Fatal(err)
		}
	}
}

func TestHistorySaveMergeAndRetention(t *testing.T) {
	dir := t.TempDir()
	path := sample(t, "original")
	_, f, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	save := func(s string, window time.Duration, limit int) []HistoryEntry {
		c := HistoryCapture{MaxEntries: limit, MaxSize: HistorySizeLimit, MergeWindow: window}
		if _, err := f.SaveWithHistory("", strings.NewReader(s), UTF8, &c); err != nil {
			t.Fatal(err)
		}
		if err := c.Archive(dir, false); err != nil {
			t.Fatal(err)
		}
		items, err := TimelineHistory(dir, path)
		if err != nil {
			t.Fatal(err)
		}
		return items
	}
	save("first", time.Minute, 50)
	if items := save("second", time.Minute, 50); len(items) != 2 {
		t.Fatal(items)
	}
	if items := save("third", 0, 50); len(items) != 3 {
		t.Fatal(items)
	}
	items := save("fourth", 0, 2)
	if len(items) != 2 {
		t.Fatal(items)
	}
	for i, want := range []string{"fourth", "third"} {
		if _, text, err := items[i].Read(); err != nil || text != want {
			t.Fatal(text, err)
		}
	}
}
