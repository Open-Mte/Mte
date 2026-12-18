package workspace

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestExclusionsExceptions(t *testing.T) {
	patterns := []string{
		"**/node_modules", "!node_modules/@types", "node_modules/@types/private",
		"**/.DS_Store", "**/cache/", "*.tmp", "src/[ab]?/generated*", "a,b",
		"!**/.git/config",
	}
	rules, err := CompileExclusions(patterns)
	if err != nil {
		t.Fatal(err)
	}
	patterns[0] = "unrelated"
	for _, tc := range []struct {
		rel         string
		dir, hidden bool
	}{
		{"", true, false}, {".", true, false}, {"node_modules", true, false}, {"node_modules", false, true},
		{"node_modules/@types", true, false}, {"node_modules/@types/index.d.ts", false, false},
		{"node_modules/@types/private", true, true}, {"node_modules/@types/private/a", false, true},
		{"node_modules/@types-old", true, true}, {"node_modules/pkg", true, true}, {"node_modules/pkg/a", false, true},
		{"pkg/node_modules", true, true}, {"pkg/node_modules/@types/index.d.ts", false, true},
		{"nested/.DS_Store", false, true}, {"foo/cache", true, true}, {"foo/cache", false, false},
		{"foo/cache/main.go", false, true}, {"a.tmp/foo.go", false, true}, {"a.tmp", false, true},
		{"src/ab/generated.code", false, true}, {"src/b1/generated", true, true}, {"src/c0/generated", true, false},
		{"a,b", false, true}, {"a", false, false},
		{".git/config", false, true}, {"src/.git/config", false, true},
	} {
		if got := rules.Hidden(filepath.FromSlash(tc.rel), tc.dir); got != tc.hidden {
			t.Errorf("Hidden(%q, %t) = %t", tc.rel, tc.dir, got)
		}
	}
}

func TestExclusionsGlobstarExceptionsPruneUnrelatedTrees(t *testing.T) {
	rules, err := CompileExclusions([]string{
		"**/.svn", "**/build/", "**/node_modules", "**/*.js",
		"!**/node_modules/@types", "!**/keep.js",
	})
	if err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	for _, name := range []string{
		".svn/keep.js", "build/node_modules/@types/a", "src/build/keep.js",
		"src/node_modules/other/keep.js", "src/node_modules/pkg/a", "src/drop.js",
	} {
		write(t, root, name, "hidden")
		if !rules.Hidden(name, false) {
			t.Errorf("unreachable file visible: %s", name)
		}
	}
	for _, name := range []string{".svn", "build", "src/build", "src/node_modules/pkg"} {
		if !rules.Hidden(name, true) {
			t.Errorf("unrelated directory visible: %s", name)
		}
	}
	allowed := []string{"src/keep.js", "src/node_modules/@types/a"}
	for _, name := range allowed {
		write(t, root, name, "visible")
		if rules.Hidden(name, false) {
			t.Errorf("exception not applied: %s", name)
		}
	}
	rows, more, err := SearchPathsFiltered(t.Context(), root, "", len(allowed), rules)
	if err != nil || more || len(rows) != len(allowed) {
		t.Fatal(rows, more, err)
	}
	for i, row := range rows {
		if filepath.ToSlash(row.Path) != allowed[i] {
			t.Fatal(rows)
		}
	}
}

func TestExclusionsValidation(t *testing.T) {
	for _, pattern := range []string{"", "!", "src/[", "!../parent", "dir/./file", "invalid\x00name"} {
		if _, err := CompileExclusions([]string{pattern}); !errors.Is(err, ErrSearchGlob) {
			t.Errorf("pattern %q: %v", pattern, err)
		}
	}
	rules, err := CompileExclusions([]string{"**", "!**"})
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range []*Exclusions{nil, rules} {
		if r.Hidden("src/file", false) || !r.Hidden("src/.GIT/config", false) || !r.Hidden(".git", true) {
			t.Fatal("hard exclusions changed")
		}
	}
}

func TestFilteredWorkspaceViews(t *testing.T) {
	root := t.TempDir()
	hidden := []string{".git/config", ".svn/a", ".hg/b", ".jj/c", ".DS_Store", "Thumbs.db", "node_modules/pkg/index.js", "pkg/node_modules/deep.js"}
	visible := []string{"main.go", "node_modules/@types/a.d.ts", "vendor/src.go"}
	for _, name := range slices.Concat(hidden, visible) {
		write(t, root, name, "needle")
	}
	rules, err := CompileExclusions([]string{"**/.git", "**/.svn", "**/.hg", "**/.jj", "**/.DS_Store", "**/Thumbs.db", "**/node_modules", "!node_modules/@types"})
	if err != nil {
		t.Fatal(err)
	}
	for dir, want := range map[string][]Entry{
		"":                 {{"node_modules", true}, {"pkg", true}, {"vendor", true}, {"main.go", false}},
		"node_modules":     {{filepath.Join("node_modules", "@types"), true}},
		"node_modules/pkg": nil,
		"pkg":              nil,
	} {
		got, err := ListFiltered(root, filepath.FromSlash(dir), rules)
		if err != nil || !slices.Equal(got, want) {
			t.Errorf("list %q: got %v, %v", dir, got, err)
		}
	}
	buffers := map[string]func() string{}
	for _, name := range hidden {
		buffers[filepath.FromSlash(name)] = func() string { t.Fatal("read excluded snapshot", name); return "" }
	}
	for _, name := range visible {
		buffers[filepath.FromSlash(name)] = func() string { return "needle" }
	}
	check := func(rows []ContentMatch, more bool, err error) {
		t.Helper()
		var got []string
		for _, m := range rows {
			got = append(got, filepath.ToSlash(m.Path))
		}
		if err != nil || more || !slices.Equal(got, visible) {
			t.Fatalf("got %v, more %v, err %v", got, more, err)
		}
	}
	check(SearchPathsFiltered(t.Context(), root, "", 3, rules))
	check(SearchContentFiltered(t.Context(), root, "needle", 3, buffers, rules))
	for _, only := range []bool{true, false} {
		check(SearchWithOptions(t.Context(), root, "needle", SearchOptions{OpenFilesOnly: only, Exclusions: rules}, 3, buffers))
	}
	idx, err := NewQuickIndexFiltered(t.Context(), root, rules)
	if err != nil {
		t.Fatal(err)
	}
	files, more, err := idx.Search(t.Context(), "", 3)
	for i := range files {
		files[i] = filepath.ToSlash(files[i])
	}
	if err != nil || more || !slices.Equal(files, visible) {
		t.Fatal(files, more, err)
	}
	if data, err := os.ReadFile(filepath.Join(root, "node_modules", "pkg", "index.js")); err != nil || string(data) != "needle" {
		t.Fatal("modified a hidden file")
	}
}

func TestFilteredDefaults(t *testing.T) {
	root := t.TempDir()
	write(t, root, "vendor/main.go", "hit")
	write(t, root, "src/main.go", "hit")
	write(t, root, "build", "ordinary file")
	defaults := DefaultSearchExclusions()
	original := slices.Clone(defaults)
	defaults[0] = "**"
	if !slices.Equal(original, DefaultSearchExclusions()) {
		t.Fatal("default list is mutable")
	}
	for _, tc := range []struct {
		patterns []string
		want     int
	}{
		{nil, 2}, {original, 2}, {[]string{}, 3}, {[]string{"**", "!**"}, 3},
	} {
		var r *Exclusions
		var err error
		if tc.patterns != nil {
			r, err = CompileExclusions(tc.patterns)
			if err != nil {
				t.Fatal(err)
			}
		}
		idx, err := NewQuickIndexFiltered(t.Context(), root, r)
		if err != nil || idx.Len() != tc.want {
			t.Fatalf("got %+v, %v for %v", idx, err, tc.patterns)
		}
		rows, more, err := SearchPathsFiltered(t.Context(), root, "", 5, r)
		if err != nil || more || len(rows) != tc.want {
			t.Fatal(rows, err)
		}
	}
}

func TestExclusionsCannotRevealSymlinks(t *testing.T) {
	root := t.TempDir()
	write(t, root, "src/main.go", "hit")
	if err := os.Symlink("src", filepath.Join(root, "alias")); err != nil {
		t.Skip(err)
	}
	rules, err := CompileExclusions([]string{"**", "!**"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ListFiltered(root, "alias", rules); err == nil {
		t.Fatal("listed a directory symlink")
	}
	if idx, err := NewQuickIndexFiltered(t.Context(), root, rules); err != nil || idx.Len() != 1 {
		t.Fatal("indexed a symlink", idx, err)
	}
}
