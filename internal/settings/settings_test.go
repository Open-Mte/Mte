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

func TestWorkspaceSpellingAndLegacySettings(t *testing.T) {
	store := Store{Dir: t.TempDir()}
	base := t.TempDir()
	root, alias := filepath.Join(base, "Project"), filepath.Join(base, "project")
	if err := os.Mkdir(root, 0755); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(alias); os.IsNotExist(err) {
		if err := os.Mkdir(alias, 0755); err != nil {
			t.Fatal(err)
		}
		if store.Path(root) == store.Path(alias) {
			t.Fatal("merged separate projects")
		}
		return
	}
	if store.Path(alias) != store.Path(root) {
		t.Fatal("workspace aliases split the configuration")
	}
	if err := writeJSON(store.workspacePath(alias), Values{"tabSize": "8"}); err != nil {
		t.Fatal(err)
	}
	if got, err := store.Load(alias); err != nil || got["tabSize"] != "8" {
		t.Fatalf("old settings: %v, %v", got, err)
	}
	if got, err := store.Load(root); err != nil || got["tabSize"] != "8" {
		t.Fatalf("restored settings: %v, %v", got, err)
	}
	if err := store.Save(root, nil); err != nil {
		t.Fatal(err)
	}
	if got, err := store.Load(alias); err != nil || len(got) != 0 {
		t.Fatalf("reset restored the legacy value: %v, %v", got, err)
	}
	if err := store.Save(alias, Values{"tabSize": "4"}); err != nil {
		t.Fatal(err)
	}
	if got, err := store.Load(root); err != nil || got["tabSize"] != "4" {
		t.Fatalf("shared settings: %v, %v", got, err)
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

func TestExcludeObjectRoundTrip(t *testing.T) {
	s := Store{Dir: t.TempDir()}
	data := []byte(`{"files.exclude":{"**/node_modules":false,"!generated/keep":true,"**/*.log":true},"editor.fontSize":"14"}`)
	if err := os.WriteFile(s.Path(""), data, 0600); err != nil {
		t.Fatal(err)
	}
	v, err := s.Load("")
	if err != nil || v["editor.fontSize"] != "14" {
		t.Fatal(v, err)
	}
	rules, err := ParseExclusions(v[FilesExclude])
	if err != nil || !maps.Equal(rules, map[string]bool{"**/node_modules": false, "!generated/keep": true, "**/*.log": true}) {
		t.Fatal(rules, err)
	}
	v["editor.fontSize"] = "15"
	if err := s.Save("", v); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(s.Path(""))
	if err != nil || !strings.Contains(string(raw), `"files.exclude": {`) || !strings.Contains(string(raw), `"**/node_modules": false`) {
		t.Fatal(string(raw), err)
	}
	reloaded, err := s.Load("")
	if err != nil || !maps.Equal(v, reloaded) {
		t.Fatal(reloaded, err)
	}
	for _, bad := range []string{`null`, `"string"`, `[]`, `{"**/build":null}`, `{"**/bin":"true"}`} {
		if err := s.Save("", Values{FilesExclude: bad}); err == nil {
			t.Errorf("saved invalid rules %s", bad)
		}
		if err := os.WriteFile(s.Path(""), []byte(`{"files.exclude":`+bad+`}`), 0600); err != nil {
			t.Fatal(err)
		}
		if _, err := s.Load(""); err == nil {
			t.Errorf("loaded invalid rules %s", bad)
		}
	}
}

func TestThemeCustomizationRoundTrip(t *testing.T) {
	s := Store{Dir: t.TempDir()}
	data := []byte(`{
		"workbench.colorTheme": "dark",
		"workbench.colorCustomizations": {"statusBar.background": "#112233", "[MTE Dark]": {"editor.background": "#121212"}},
		"editor.tokenColorCustomizations": {"keyword": "#ff00ff", "comment": {"foreground": "#778899", "fontStyle": "italic"}}
	}`)
	if err := os.WriteFile(s.Path(""), data, 0600); err != nil {
		t.Fatal(err)
	}
	v, err := s.Load("")
	if err != nil {
		t.Fatal(err)
	}
	if v[ColorCustomizations] == "" || v[TokenColorCustomizations] == "" {
		t.Fatalf("missing customizations: %#v", v)
	}
	if err := s.Save("", v); err != nil {
		t.Fatal(err)
	}
	reloaded, err := s.Load("")
	if err != nil || !maps.Equal(v, reloaded) {
		t.Fatalf("round-trip mismatch: %#v vs %#v (err=%v)", reloaded, v, err)
	}
	for _, bad := range []string{`null`, `"#fff"`, `[]`} {
		if err := os.WriteFile(s.Path(""), []byte(`{"workbench.colorCustomizations":`+bad+`}`), 0600); err != nil {
			t.Fatal(err)
		}
		if _, err := s.Load(""); err == nil {
			t.Errorf("loaded invalid colorCustomizations %s", bad)
		}
	}
}
