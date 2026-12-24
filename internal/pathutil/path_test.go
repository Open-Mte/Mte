package pathutil

import (
	"os"
	"path/filepath"
	"testing"
)

func TestSpellingUsesTheVolume(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "Project")
	if err := os.Mkdir(dir, 0755); err != nil {
		t.Fatal(err)
	}
	first := filepath.Join(dir, "Note.txt")
	if err := os.WriteFile(first, []byte("first"), 0600); err != nil {
		t.Fatal(err)
	}
	second := filepath.Join(dir, "note.txt")
	if _, err := os.Stat(second); os.IsNotExist(err) {
		if err := os.WriteFile(second, []byte("second"), 0600); err != nil {
			t.Fatal(err)
		}
		if Same(first, second) || Spelling(second) != second {
			t.Fatal("merged distinct entries")
		}
	} else if err != nil {
		t.Fatal(err)
	} else {
		alias := filepath.Join(root, "project", "note.txt")
		if !Same(first, alias) || Spelling(alias) != first {
			t.Fatalf("alias %q resolves to %q, want %q", alias, Spelling(alias), first)
		}
	}
	if Spelling(first) != first || Spelling("") != "" || Same(first, filepath.Join(root, "Note.txt")) {
		t.Fatal("changed spelling of an unrelated path")
	}
}

func TestSpellingPreservesLinks(t *testing.T) {
	root := t.TempDir()
	target := filepath.Join(root, "target")
	if err := os.Mkdir(target, 0755); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(root, "link")
	if err := os.Symlink(target, link); err != nil {
		t.Skip(err)
	}
	name := filepath.Join(link, "note.txt")
	if err := os.WriteFile(name, nil, 0600); err != nil {
		t.Fatal(err)
	}
	if Spelling(name) != name || Spelling(link) != link {
		t.Fatal("replaced the path through a symlink with its target")
	}
}

func TestCaseDistinctHardLinks(t *testing.T) {
	dir := t.TempDir()
	a, b := filepath.Join(dir, "File"), filepath.Join(dir, "file")
	if err := os.WriteFile(a, []byte("text"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Link(a, b); err != nil {
		t.Skipf("cannot create two case-distinct links on this volume: %v", err)
	}
	if Same(a, b) {
		t.Fatal("merged two independently replaceable names")
	}
}

func TestContainsWindowsCaseInsensitive(t *testing.T) {
	cases := []struct {
		path, parent string
		want         bool
	}{
		{`c:\Repo\src\main.go`, `C:\repo`, true},
		{`C:\Repo`, `c:\repo`, true},
		{`C:\Repo\src/main.go`, `C:\repo\src`, true},
		{`c:\a.go`, `C:\`, true},
		{`C:\repo-other\a.go`, `C:\repo`, false},
		{`D:\repo\a.go`, `C:\repo`, false},
	}
	for _, tc := range cases {
		if got := containsForOS(tc.path, tc.parent, "windows"); got != tc.want {
			t.Errorf("containsForOS(%q, %q, windows) = %v, want %v", tc.path, tc.parent, got, tc.want)
		}
	}
}
