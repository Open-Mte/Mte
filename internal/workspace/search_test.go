package workspace

import (
	"context"
	"errors"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"unicode/utf8"
)

func TestSearchOptionsWords(t *testing.T) {
	root := t.TempDir()
	write(t, root, "words", "K K k k_ _k 中k k中 k3 k\u0301 k!\r\n中文中 中文")
	for _, tc := range []struct {
		query     string
		sensitive bool
		want      []string
	}{
		{"k", false, []string{"K", "K", "k", "k"}},
		{"k", true, []string{"k", "k"}},
		{"中文", true, []string{"中文"}},
	} {
		opts := SearchOptions{MatchCase: tc.sensitive, WholeWord: true}
		rows, more, err := SearchWithOptions(t.Context(), root, tc.query, opts, len(tc.want), nil)
		if err != nil || more || len(rows) != len(tc.want) {
			t.Fatal(tc, rows, more, err)
		}
		for i, m := range rows {
			if got := m.Text[m.Start:m.End]; got != tc.want[i] || m.Length != len(got) {
				t.Fatalf("want %q, got %+v", tc.want[i], m)
			}
		}
	}
}

func TestSearchOptionsGlobs(t *testing.T) {
	root := t.TempDir()
	for _, f := range []string{"main.go", "README.md", "src/foo.go", "src/pkg/bar.go", "src/pkg/sub/doc.md", "src/test/a.go", "test/b.go", "vendor/foo.go"} {
		write(t, root, f, "hit")
	}
	for _, tc := range []struct {
		include, exclude string
		want             []string
	}{
		{"**/*.go", "**/test/**", []string{"main.go", "src/foo.go", "src/pkg/bar.go"}},
		{"*.go, *.md", "test, src/pkg", []string{"README.md", "main.go", "src/foo.go"}},
		{"src/", "**/*.go", []string{"src/pkg/sub/doc.md"}},
		{"src/**/b[ae]r.?o", "", []string{"src/pkg/bar.go"}},
		{"src/*.go", "", []string{"src/foo.go"}},
		{"./*.go", "", []string{"main.go"}},
		{"*.go", "*", nil},
	} {
		rows, more, err := SearchWithOptions(t.Context(), root, "hit", SearchOptions{Include: tc.include, Exclude: tc.exclude}, 100, nil)
		var got []string
		for _, m := range rows {
			got = append(got, filepath.ToSlash(m.Path))
		}
		if err != nil || more || !slices.Equal(tc.want, got) {
			t.Errorf("%+v got %v, %v, %v", tc, got, more, err)
		}
	}
}

func TestSearchOnlySnapshots(t *testing.T) {
	bad := func() string { t.Fatal("read a filtered snapshot"); return "" }
	buffers := map[string]func() string{
		filepath.FromSlash("src/unsaved.go"):   func() string { return "\ufeffKat" },
		"a.go":                                 func() string { return "kat kat" },
		"bad.go":                               func() string { return "kat\x00" },
		"invalid.go":                           func() string { return "kat\xff" },
		"absent.go":                            nil,
		filepath.FromSlash("vendor/foo.go"):    bad,
		filepath.FromSlash("../other.go"):      bad,
		filepath.FromSlash(".git/settings.go"): bad,
		"readme.md":                            bad,
		"skip.go":                              bad,
	}
	opts := SearchOptions{OpenFilesOnly: true, Include: "**/*.go", Exclude: "skip.go"}
	for limit := 0; limit <= 4; limit++ {
		rows, more, err := SearchWithOptions(t.Context(), filepath.Join(t.TempDir(), "missing"), "kat", opts, limit, buffers)
		if err != nil || more != (limit < 3) || len(rows) != min(limit, 3) {
			t.Fatal(limit, rows, more, err)
		}
		if len(rows) == 3 && (rows[0].Path != "a.go" || rows[1].Column != 5 || rows[2].Column != 4 || rows[2].DisplayColumn != 2 || rows[2].Length != 5) {
			t.Fatal(rows)
		}
	}
}

func TestSearchOptionsRegexBoundaries(t *testing.T) {
	// Compare the streaming matcher with the whole-line regexp result on
	// short strings, including adjacent, empty and anchored matches.
	for _, query := range []string{"^.", "^|$", "a*", ".*?", "\\A.|b", "\\b", "\\B", "\\b\\w", "a|^b", "a|\\Bb", "(?P<a>\\w+)|(.)", "a|\\Qbc"} {
		re := regexp.MustCompile(query)
		for _, line := range []string{"", "abc", "aaβa", "界💡c b abc", "ab ab"} {
			want := re.FindAllStringSubmatchIndex(line, 100)
			template := "$0:$1:$$:${a}:$2"
			got, more, err := ReplacementEdits(t.Context(), line, query, template, SearchOptions{Regex: true, MatchCase: true}, 100)
			if err != nil || more || len(got) != len(want) {
				t.Fatalf("%q %q got %+v want %v: %v", query, line, got, want, err)
			}
			for i, pos := range want {
				e := got[i]
				if e.Start != pos[0] || e.End != pos[1] || e.Match.Length != pos[1]-pos[0] ||
					e.Text != string(re.ExpandString(nil, template, line, pos)) ||
					e.Match.DisplayColumn != utf8.RuneCountInString(line[:pos[0]])+1 {
					t.Fatalf("%q %q got %+v want %v", query, line, e, pos)
				}
			}
		}
	}
}

func TestSearchReplacementConsistency(t *testing.T) {
	root := t.TempDir()
	write(t, root, "file", "disk")
	text := "x=a11 x=K42\r\n\r\nx=K9\rx=K2\n"
	buffers := map[string]func() string{"file": func() string { return text }}
	opts := SearchOptions{Regex: true, WholeWord: true}
	query := "x=(?P<key>k)([0-9]+)"
	rows, more, err := SearchWithOptions(t.Context(), root, query, opts, 3, buffers)
	if err != nil || more || len(rows) != 3 || rows[1].Line != 3 || rows[2].Line != 4 {
		t.Fatal(rows, more, err)
	}
	for limit := 0; limit <= 4; limit++ {
		got, more, err := ReplacementEdits(t.Context(), text, query, "$2:${key} $$", opts, limit)
		if err != nil || more != (limit < 3) || len(got) != min(limit, 3) {
			t.Fatal(got, more, err)
		}
		for i, e := range got {
			want := rows[i]
			want.Path = ""
			if e.Match != want || text[e.Start:e.End] != want.Text[want.Start:want.End] ||
				e.Text != []string{"42:K $", "9:K $", "2:K $"}[i] {
				t.Fatalf("got %+v want %+v", e, want)
			}
		}
	}
	rows, more, err = SearchWithOptions(t.Context(), root, "^$", SearchOptions{Regex: true}, 2, buffers)
	if err != nil || more || len(rows) != 2 || rows[0].Line != 2 || rows[1].Line != 5 || rows[1].Length != 0 {
		t.Fatal(rows, more, err)
	}
	literal, more, err := ReplacementEdits(t.Context(), "[.][.]", "[.]", "$1", SearchOptions{}, 2)
	if err != nil || more || len(literal) != 2 || literal[1].Text != "$1" || literal[1].Start != 3 {
		t.Fatal(literal, more, err)
	}
}

func TestSearchOptionsValidationAndLimits(t *testing.T) {
	for _, opts := range []SearchOptions{{Include: "src/["}, {Exclude: "../other"}, {Regex: true}} {
		want := ErrSearchGlob
		if opts.Regex {
			want = ErrSearchPattern
		}
		if _, _, err := SearchWithOptions(t.Context(), "", "[", opts, 4, nil); !errors.Is(err, want) {
			t.Fatal(opts, err)
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, _, err := ReplacementEdits(ctx, "test", "x", "y", SearchOptions{}, 1); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	opts := SearchOptions{Regex: true}
	edits, more, err := ReplacementEdits(t.Context(), strings.Repeat("a", maxBytes), "b*", "", opts, 300)
	if err != nil || !more || len(edits) != 300 || edits[299].Start != 299 {
		t.Fatal(len(edits), more, err)
	}
	edits, _, err = ReplacementEdits(t.Context(), strings.Repeat("a", 1<<15), "(.+)", strings.Repeat("$1", 300), opts, 300)
	if !errors.Is(err, ErrReplacementTooLarge) || edits != nil {
		t.Fatal(len(edits), err)
	}
}

func TestReplacementRequiresSameSnapshot(t *testing.T) {
	root := t.TempDir()
	line := strings.Repeat("x", 400)
	write(t, root, "file", "\ufefftitle\r\n"+line+"\rnote\n")
	opts := SearchOptions{Regex: true}
	hits, more, err := SearchWithOptions(t.Context(), root, "^x.+", opts, 2, nil)
	if err != nil || more || len(hits) != 1 || hits[0].Length != len(line) || len(hits[0].Text) >= len(line) {
		t.Fatal(hits, more, err)
	}
	hit := hits[0]
	hit.Path = ""
	for _, tc := range []struct {
		content string
		same    bool
	}{
		{"title\n" + line + "\nnote\n", true},
		{"title\n" + line[:399] + "y\nnote\n", false},
		{"title\n" + line + "\nedit\n", false},
	} {
		edits, more, err := ReplacementEdits(t.Context(), tc.content, "^x.+", "new", opts, 2)
		if err != nil || more || len(edits) != 1 || edits[0].Match.Text != hit.Text || (edits[0].Match == hit) != tc.same {
			t.Fatal(tc, edits, more, err)
		}
	}
}

func TestPreserveCaseReplacementEdits(t *testing.T) {
	opts := SearchOptions{Regex: true, PreserveCase: true}
	for _, tc := range []struct {
		text, query, replacement, want string
	}{
		{"FOO_bar", "foo_bar", "next_WORD", "NEXT_word"},
		{"FOO", "foo", "$$value", "$VALUE"},
		{"FOO", "(?P<name>foo)", "${name}", "FOO"},
		{"FOO", "(?P<my_name>foo)", "bar-$1-${my_name}-$$", "BAR-FOO-FOO-$"},
		{"FoO", "(?P<my_name>foo)", "bar-$my_name", "Bar-FoO"},
		{"foo", "^", "MiXeD", "MiXeD"},
		{"FOO", "foo", "", ""},
		// The preview contains only uppercase letters. The complete match
		// has mixed case, so only the first letter should be capitalized.
		{strings.Repeat("A", 300) + "b", "a+b", "example", "Example"},
	} {
		edits, more, err := ReplacementEdits(t.Context(), tc.text, tc.query, tc.replacement, opts, 1)
		if err != nil || more || len(edits) != 1 || edits[0].Text != tc.want {
			t.Errorf("%q -> %q: %+v, %v, %v", tc.query, tc.want, edits, more, err)
		}
	}
}
