package settings

import (
	"crypto/sha256"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestPathsAndLazyCreation(t *testing.T) {
	base, err := os.UserConfigDir()
	if err != nil {
		t.Fatal(err)
	}
	s, err := Default()
	if err != nil || s.Path("") != filepath.Join(base, "MTE", "settings.json") {
		t.Fatalf("default = %v, %v", s, err)
	}
	tmp := t.TempDir()
	t.Chdir(tmp)
	s = Store{Dir: filepath.Join(tmp, "MTE")}
	abs, err := filepath.Abs("project")
	if err != nil {
		t.Fatal(err)
	}
	want := filepath.Join(s.Dir, "workspaces", fmt.Sprintf("%x.json", sha256.Sum256([]byte(abs))))
	if s.Path("./project") != want || s.Path(abs) != want {
		t.Fatalf("unexpected workspace path: %s", s.Path("./project"))
	}
	for _, root := range []string{"", abs} {
		got, err := s.Load(root)
		if err != nil || got == nil || len(got) != 0 {
			t.Fatalf("missing = %#v, %v", got, err)
		}
		if err := s.Save(root, got); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := os.Stat(s.Dir); !os.IsNotExist(err) {
		t.Fatalf("unexpected settings directory, stat = %v", err)
	}
}

func TestScopesAndReplacement(t *testing.T) {
	s := Store{Dir: filepath.Join(t.TempDir(), "MTE")}
	a, b := t.TempDir(), t.TempDir()
	want := map[string]Values{
		"": {"font": "用户", "key": ""},
		a:  {"font": "workspace A"},
		b:  {"font": "workspace B"},
	}
	for root, values := range want {
		if err := s.Save(root, values); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.Save(a, nil); err != nil {
		t.Fatal(err)
	}
	want[a] = Values{}
	for root, values := range want {
		got, err := s.Load(root)
		if err != nil || got == nil || !maps.Equal(got, values) {
			t.Fatalf("%q: got %#v, %v", root, got, err)
		}
		if runtime.GOOS != "windows" {
			path := s.Path(root)
			for name, mode := range map[string]os.FileMode{path: 0o600, filepath.Dir(path): 0o700} {
				info, err := os.Stat(name)
				if err != nil || info.Mode().Perm() != mode {
					t.Fatalf("expected %o for %s, got %v, %v", mode, name, info, err)
				}
			}
		}
		if root != "" {
			files, err := os.ReadDir(root)
			if err != nil || len(files) != 0 {
				t.Fatalf("workspace changed: %v, %v", files, err)
			}
		}
	}
}

func TestCorruptAndOversizedSettings(t *testing.T) {
	s := Store{Dir: t.TempDir()}
	for _, contents := range []string{"", "{", "null", "[]", `{"k":null}`, `{"k":1}`, "{\"k\":\"\xff\"}", strings.Repeat(" ", maxBytes) + "{}"} {
		if err := os.WriteFile(s.Path(""), []byte(contents), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := s.Load(""); err == nil {
			t.Fatalf("accepted invalid data of length %d", len(contents))
		}
	}
	if err := s.Save("", Values{"k": "saved"}); err != nil {
		t.Fatal(err)
	}
	if err := s.Save("", Values{"k": strings.Repeat("x", maxBytes)}); err == nil {
		t.Fatal("oversized save succeeded")
	}
	if got, err := s.Load(""); err != nil || got["k"] != "saved" {
		t.Fatalf("failed save overwrote file: %v, %v", got, err)
	}
}
