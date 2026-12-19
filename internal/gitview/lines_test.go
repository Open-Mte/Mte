package gitview

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui/editor"
)

func TestLineChangesAndSelection(t *testing.T) {
	for _, tc := range []struct {
		before, after string
		want          []editor.DiffHunk
	}{
		{"", "", nil},
		{"\ufeffa\r\nb\r", "a\nb\n", nil},
		{"", "a\nb\n", []editor.DiffHunk{{NewEnd: 2}}},
		{"a\nb\n", "", []editor.DiffHunk{{OldEnd: 2}}},
		{"a\nb\nc", "a\nb\n", []editor.DiffHunk{{OldStart: 2, OldEnd: 3, NewStart: 2, NewEnd: 2}}},
		{"a\n", "a", []editor.DiffHunk{{OldEnd: 1, NewEnd: 1}}},
		{"a", "a\n", []editor.DiffHunk{{OldEnd: 1, NewEnd: 1}}},
		{"a\nb\nc\nd\ne\n", "A\nb\nnew\nc\ne\n", []editor.DiffHunk{
			{OldEnd: 1, NewEnd: 1}, {OldStart: 2, OldEnd: 2, NewStart: 2, NewEnd: 3},
			{OldStart: 3, OldEnd: 4, NewStart: 4, NewEnd: 4},
		}},
	} {
		got := LineChanges(tc.before, tc.after)
		if !slices.Equal(got, tc.want) {
			t.Errorf("%q to %q: %+v, want %+v", tc.before, tc.after, got, tc.want)
		}
		if len(tc.want) != 0 {
			if text, err := stagedText(tc.before, tc.after, got); err != nil || text != tc.after {
				t.Errorf("staging all %q to %q got %q, %v", tc.before, tc.after, text, err)
			}
		}
	}

	for _, tc := range []struct {
		before, after string
		start, end    int
		want          string
	}{
		{"a\nb\nc\n", "A\nB\nC\n", 1, 2, "a\nB\nc\n"},
		{"a\nb\n", "a\nx\ny\nb\n", 2, 3, "a\ny\nb\n"},
		{"a\nb\nc\nd\n", "A\nb\nd\n", 2, 3, "a\nb\nd\n"},
		{"a\nb\nc\nd\n", "A\nb\nC\nD\n", 0, 3, "A\nb\nC\nd\n"},
		{"\ufeffa\r\nb\nc\r", "A\r\nB\nC\r", 1, 2, "\ufeffa\r\nB\nc\r"},
		{"a", "a\nb", 1, 2, "a\nb"},
		{"a\nb\nc", "A\nB", 1, 2, "a\nB\nc"},
	} {
		selected := SelectedLines(LineChanges(tc.before, tc.after), tc.start, tc.end)
		got, err := stagedText(tc.before, tc.after, selected)
		if err != nil || got != tc.want {
			t.Errorf("%q to %q [%d,%d): %q, %v, want %q", tc.before, tc.after, tc.start, tc.end, got, err, tc.want)
		}
	}
}

func TestStageHunksLiteralNestedAndMixedIndex(t *testing.T) {
	dir, git, write := repository(t)
	root := filepath.Join(dir, "src")
	path := "目录/a 1 [0].txt"
	if runtime.GOOS != "windows" {
		path += "\n\"z"
	}
	ctx := t.Context()
	git("config", "core.autocrlf", "false")
	write("src/"+path, "base\na\nb\nc\nd\ne\nf\n")
	write("outside", "base\n")
	git("add", ".")
	git("commit", "-m", "base")
	before := "staged\na\nb\nc\nd\ne\nf\n"
	after := "staged\nA\nb\nnew\nc\ne\nF"
	write("src/"+path, before)
	write("outside", "keep staged\n")
	git("add", ".")
	write("src/"+path, after)
	write("outside", "not staged\n")
	if got, err := IndexText(ctx, root, path); err != nil || got != before {
		t.Fatalf("read index: %q %v", got, err)
	}
	h := LineChanges(before, after)
	if len(h) != 4 {
		t.Fatalf("expect 4 changes, got %+v", h)
	}
	if err := StageHunks(ctx, root, path, before, after, h[1:3]); err != nil {
		t.Fatal(err)
	}
	want := "staged\na\nb\nnew\nc\ne\nf\n"
	if got, err := IndexText(ctx, root, path); got != want || err != nil {
		t.Fatalf("partial index: %q %v", got, err)
	}
	if got, err := IndexText(ctx, dir, "outside"); got != "keep staged\n" || err != nil {
		t.Fatalf("another staged file changed: %q %v", got, err)
	}
	if got, err := disk(root, path); got != after || err != nil {
		t.Fatalf("working tree changed: %q %v", got, err)
	}
	if err := StageHunks(ctx, root, path, before, after, h[:1]); !errors.Is(err, errIndexChanged) {
		t.Fatalf("stale index: %v", err)
	}
	write("src/"+path, after+"more")
	if err := StageHunks(ctx, root, path, want, after, LineChanges(want, after)); err == nil {
		t.Fatal("accepted stale working tree")
	}
	if got, err := IndexText(ctx, root, path); got != want || err != nil {
		t.Fatalf("stale request modified index: %q %v", got, err)
	}
}

func TestStageSelectedSavedBytes(t *testing.T) {
	dir, git, write := repository(t)
	root := filepath.Join(dir, "src")
	ctx := t.Context()
	git("config", "core.autocrlf", "false")
	write(".gitattributes", "src/normalize text\n")
	for _, tc := range []struct {
		name, before, disk, editor, want string
		start, end                       int
	}{
		{"normalize", "a\nb\nc\n", "A\r\nB\r\nC\r\n", "A\r\nB\r\nC\r\n", "a\nB\nc\n", 1, 2},
		{"crlf", "a\r\nb\r\nc\r\n", "A\r\nB\r\nC\r\n", "A\r\nB\r\nC\r\n", "a\r\nB\r\nc\r\n", 1, 2},
		{"cr", "a\rb\rc\r", "A\rB\rC\r", "A\rB\rC\r", "a\rB\rc\r", 1, 2},
		{"mixed", "a\r\nb\nc\rd\n", "A\nB\r\nC\nD\n", "A\nB\r\nC\nD\n", "a\r\nB\r\nc\rd\n", 1, 2},
		{"bom", "\ufeffa\nb\n", "\ufeffA\nB\n", "A\nB\n", "\ufeffA\nb\n", 0, 1},
		{"space", "a\nb\n", "a\t \nb", "a\t \nb", "a\t \nb\n", 0, 1},
		{"last", "a\nb\n", "a\nb", "a\nb", "a\nb", 1, 2},
		{"empty", "", "a\nb\nc\n", "a\nb\nc\n", "b\n", 1, 2},
		{"cleared", "a\nb\n", "", "", "", 0, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			write("src/"+tc.name, tc.before)
			git("add", "--", "src/"+tc.name)
			write("src/"+tc.name, tc.disk)
			selected := SelectedLines(LineChanges(tc.before, tc.editor), tc.start, tc.end)
			if err := StageHunks(ctx, root, tc.name, tc.before, tc.editor, selected); err != nil {
				t.Fatal(err)
			}
			if got, err := IndexText(ctx, root, tc.name); err != nil || got != tc.want {
				t.Fatalf("index: %q %v", got, err)
			}
			if got, err := disk(root, tc.name); err != nil || got != tc.disk {
				t.Fatalf("disk: %q %v", got, err)
			}
		})
	}
}

func TestStageHunksExactLocationsAndPathspecs(t *testing.T) {
	dir, git, write := repository(t)
	ctx := t.Context()
	git("config", "core.autocrlf", "false")
	git("config", "apply.whitespace", "fix")
	git("config", "apply.ignoreWhitespace", "change")
	// Identical context on either side of two edits, plus deletions at
	// both ends. Only the second replacement and the deletions are selected.
	context := "a\nb\nc\nd\n"
	before := "first\n" + context + "old\n" + context + "old\n" + context + "last\n"
	after := context + "first edit\n" + context + "second edit\t \n" + context
	want := context + "old\n" + context + "second edit\t \n" + context
	all := LineChanges(before, after)
	if len(all) != 4 {
		t.Fatalf("expected four changes: %+v", all)
	}
	pick := []editor.DiffHunk{all[0], all[2], all[3]}
	names := []string{"--file", "a b/a b", "[a]"}
	if runtime.GOOS != "windows" {
		names = append(names, ":(glob)*", ":!a", "a \tb\nc")
	}
	for _, path := range append(names, "a") {
		write(path, before)
	}
	git("add", ".")
	for _, path := range append(names, "a") {
		write(path, after)
	}
	for _, path := range names {
		if err := StageHunks(ctx, dir, path, before, after, pick); err != nil {
			t.Fatalf("staging %q: %v", path, err)
		}
		if got, err := IndexText(ctx, dir, path); err != nil || got != want {
			t.Fatalf("index %q: %q %v", path, got, err)
		}
	}
	if got, err := IndexText(ctx, dir, "a"); err != nil || got != before {
		t.Fatalf("expanded pathspec: %q %v", got, err)
	}
}

func TestStageHunksGuards(t *testing.T) {
	dir, git, write := repository(t)
	ctx := t.Context()
	write(".gitattributes", "guard filter=guard\n")
	write("a", "a\n")
	write("guard", "a\n")
	write("binary", "a\x00b")
	write("many", strings.Repeat("\n", 50_000))
	git("add", ".")
	git("config", "filter.guard.clean", "touch invoked && cat")
	write("a", "A\n")
	write("guard", "A\n")
	write("new", "A\n")
	h := LineChanges("a\n", "A\n")
	for _, path := range []string{"", "../a", ".git/config", "binary", "many", "new"} {
		if _, err := IndexText(ctx, dir, path); err == nil {
			t.Fatalf("accepted %q", path)
		}
	}
	for _, path := range []string{"../a", "guard", "new"} {
		if err := StageHunks(ctx, dir, path, "a\n", "A\n", h); err == nil {
			t.Fatalf("staged %s", path)
		}
	}
	if _, err := os.Stat(filepath.Join(dir, "invoked")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("filter executed: %v", err)
	}
	for _, bad := range [][]editor.DiffHunk{nil, {{OldStart: -1}}, {{NewEnd: 5}}, {h[0], h[0]}} {
		if _, err := stagedText("a\n", "A\n", bad); err == nil {
			t.Fatalf("accepted invalid selection %+v", bad)
		}
	}
}

func TestUnstageHunksKeepsUnselectedChangesAndDisk(t *testing.T) {
	dir, git, write := repository(t)
	ctx := t.Context()
	git("config", "core.autocrlf", "false")
	root, name := filepath.Join(dir, "src"), "a [1].txt"
	path := "src/" + name
	head, index := "\ufeffone\r\ntwo\nthree\rfour\n", "\ufeffONE\r\nTWO\nthree\rFOUR\n"
	write(path, head)
	write("other", "before")
	git("add", ".")
	git("commit", "-m", "base")
	write(path, index)
	write("other", "keep staged")
	git("add", ".")
	write(path, "completely different on disk")
	write("other", "not staged")
	ch := Change{Path: name, Staged: true, Status: "M"}
	hunks := LineChanges(head, index)
	if len(hunks) != 2 {
		t.Fatalf("hunks = %+v", hunks)
	}
	if err := UnstageHunks(ctx, root, ch, head, index, SelectedLines(hunks, 1, 2)); err != nil {
		t.Fatal(err)
	}
	want := "\ufeffONE\r\ntwo\nthree\rFOUR\n"
	if got, err := IndexText(ctx, root, name); err != nil || got != want {
		t.Fatalf("index %q %v", got, err)
	}
	if err := UnstageHunks(ctx, root, ch, head, index, hunks[1:]); !errors.Is(err, errIndexChanged) {
		t.Fatalf("stale index accepted: %v", err)
	}
	if err := UnstageHunks(ctx, root, ch, "bad"+head, want, LineChanges("bad"+head, want)); !errors.Is(err, errIndexChanged) {
		t.Fatalf("stale HEAD accepted: %v", err)
	}
	if err := UnstageHunks(ctx, root, ch, head, want, LineChanges(head, want)[1:]); err != nil {
		t.Fatal(err)
	}
	if got, err := IndexText(ctx, root, name); err != nil || got != "\ufeffONE\r\ntwo\nthree\rfour\n" {
		t.Fatalf("index %q %v", got, err)
	}
	if got, err := IndexText(ctx, dir, "other"); err != nil || got != "keep staged" {
		t.Fatalf("other index entry %q %v", got, err)
	}
	if got, err := disk(root, name); err != nil || got != "completely different on disk" {
		t.Fatalf("working copy %q %v", got, err)
	}
}

func TestUnstageHunksAdditionAndDeletion(t *testing.T) {
	dir, git, write := repository(t)
	ctx := t.Context()
	const data = "alpha\nbeta\ngamma\n"
	write("added", data)
	git("add", ".")
	ch := Change{Path: "added", Staged: true, Status: "A"}
	hs := LineChanges("", data)
	if err := UnstageHunks(ctx, dir, ch, "", data, SelectedLines(hs, 1, 2)); err != nil {
		t.Fatal(err)
	}
	const rest = "alpha\ngamma\n"
	if got, err := IndexText(ctx, dir, "added"); err != nil || got != rest {
		t.Fatalf("partial addition %q %v", got, err)
	}
	if err := UnstageHunks(ctx, dir, ch, "", rest, LineChanges("", rest)); err != nil {
		t.Fatal(err)
	}
	if got, err := disk(dir, "added"); err != nil || got != data {
		t.Fatalf("expected untracked file %q %v", got, err)
	}
	if _, err := IndexText(ctx, dir, "added"); err == nil {
		t.Fatal("unstaged file still present in index")
	}
	git("add", ".")
	git("commit", "-m", "add")
	git("rm", "added")
	ch.Status = "D"
	if err := UnstageHunks(ctx, dir, ch, data, "", LineChanges(data, "")); err != nil {
		t.Fatal(err)
	}
	if got, err := IndexText(ctx, dir, "added"); err != nil || got != data {
		t.Fatalf("deleted index entry %q %v", got, err)
	}
	if _, err := os.Stat(filepath.Join(dir, "added")); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("unstaging recreated the working copy", err)
	}
}

func TestRevertedTextValidatesSelection(t *testing.T) {
	for _, tc := range []struct {
		before, after string
		start, end    int
		want          string
	}{
		{"one\ntwo\nthree", "ONE\nTWO\nTHREE", 1, 2, "ONE\ntwo\nTHREE"},
		{"x\ny", "a\nb\nc", 2, 3, "a\nb\n"},
		{"a\nb\nc\n", "a\nc\n", 1, 2, "a\nb\nc\n"},
		{"a\nb\n", "a\nX\nY\nb\n", 2, 3, "a\nX\nb\n"},
		{"one\ntwo", "ONE\nTWO\nextra", 1, 2, "ONE\ntwo\nextra"},
	} {
		all := LineChanges(tc.before, tc.after)
		selected := SelectedLines(all, tc.start, tc.end)
		if got, err := applySelection(tc.before, tc.after, selected, true); err != nil || got != tc.want {
			t.Errorf("%q -> %q lines %d:%d: %q, %v", tc.before, tc.after, tc.start, tc.end, got, err)
		}
	}
	for _, bad := range [][]editor.DiffHunk{nil, {{OldStart: -1}}, {{NewEnd: 3}}, {{NewEnd: 1, OldEnd: 1}, {NewEnd: 1, OldEnd: 1}}} {
		if _, err := RevertEdits("a\n", "A\n", bad); err == nil {
			t.Fatal("accepted", bad)
		}
	}
}

func TestRevertEditsPreservesWorkingLineEndings(t *testing.T) {
	const head = "one\ntwo\nthree\nfour\n"
	const raw = "ONE\r\nTWO\r\nthree\rFOUR\n"
	hs := SelectedLines(LineChanges(head, raw), 1, 4)
	edits, err := RevertEdits(head, raw, hs)
	if err != nil || len(edits) != 2 || edits[0].Start != 4 || edits[0].End != 8 || edits[1].Start != 14 {
		t.Fatal(edits, err)
	}
	buf := editor.NewBuffer(raw)
	buf.Edit(edits...)
	var out strings.Builder
	buf.WriteTo(&out)
	if got := out.String(); got != "ONE\r\ntwo\r\nthree\rfour\n" {
		t.Fatalf("mixed endings changed: %q", got)
	}
	buf.Undo()
	out.Reset()
	buf.WriteTo(&out)
	if out.String() != raw {
		t.Fatal("undo did not restore mixed endings")
	}
}
