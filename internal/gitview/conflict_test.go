package gitview

import (
	"slices"
	"strings"
	"testing"
)

func TestConflictRegions(t *testing.T) {
	for _, eol := range []string{"\n", "\r\n"} {
		text := strings.Join([]string{
			"heading", "========", "<<<<<<< HEAD", "current", "||||||| base", "ancestor", "=======", "incoming", ">>>>>>> feature",
			"", "<<<<<<<<<< left", "==========", ">>>>>>>>>> right",
		}, eol)
		got, broken := Conflicts(text)
		want := []Conflict{{2, 4, 6, 8}, {10, -1, 11, 12}}
		if broken || !slices.Equal(got, want) {
			t.Fatalf("got %#v, broken=%v", got, broken)
		}
	}
	for _, s := range []string{
		"<<<<<<< HEAD\nx", "<<<<<<< HEAD\n>>>>>>> incoming",
		"<<<<<<< A\n<<<<<<< B\n=======\n>>>>>>> C\n=======\n>>>>>>> D",
		"<<<<<<< HEAD\n=======\n=======\n>>>>>>> other",
		"=======\n>>>>>>> branch",
	} {
		if got, broken := Conflicts(s); !broken || len(got) != 0 {
			t.Errorf("accepted %q: %+v", s, got)
		}
	}
	if got, broken := Conflicts("--------\n========\ntext <<<<<<< label\n>>>>>>>counter"); broken || len(got) != 0 {
		t.Fatalf("ordinary text flagged: %+v", got)
	}
}
