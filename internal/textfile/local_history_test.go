package textfile

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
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
