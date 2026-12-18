package gitview

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"testing"
)

func rows(t *testing.T, root string, staged bool) []Change {
	t.Helper()
	s, err := Read(t.Context(), root)
	if err != nil {
		t.Fatal(err)
	}
	var result []Change
	for _, ch := range s.Changes {
		if ch.Staged == staged {
			result = append(result, ch)
		}
	}
	return result
}

func TestStageLiteralPathsAndInitialCommit(t *testing.T) {
	dir, _, write := repository(t)
	ctx := t.Context()
	root := filepath.Join(dir, "src")
	names := []string{"--a", "[a]", "路径 1", "nested/文件"}
	if runtime.GOOS != "windows" {
		names = append(names, "a\nb", ":!a")
	}
	for _, name := range names {
		write("src/"+name, "first")
	}
	files := rows(t, root, false)
	write("src/a", "later")
	write("outside", "not shown")
	if err := Stage(ctx, root, files); err != nil {
		t.Fatal(err)
	}
	staged := rows(t, dir, true)
	if len(staged) != len(names) || len(rows(t, dir, false)) != 2 {
		t.Fatalf("staged extra files: %+v", staged)
	}
	if err := Unstage(ctx, root, rows(t, root, true)); err != nil {
		t.Fatal(err)
	}
	if staged := rows(t, dir, true); len(staged) != 0 {
		t.Fatalf("initial unstage: %+v", staged)
	}
	if err := StageAndCommit(ctx, root, "初始提交\n\n说明", files); err != nil {
		t.Fatal(err)
	}
	if s, err := Read(ctx, dir); err != nil || s.Unborn || len(s.Changes) != 2 {
		t.Fatalf("initial commit: %+v, %v", s, err)
	}
}

func TestDiscardAndCommitIndexOnly(t *testing.T) {
	dir, git, write := repository(t)
	ctx := t.Context()
	write("a", "base")
	write("b", "keep")
	git("add", ".")
	git("commit", "-m", "base")
	write("a", "index")
	if err := Stage(ctx, dir, rows(t, dir, false)); err != nil {
		t.Fatal(err)
	}
	write("a", "disk")
	if err := os.Remove(filepath.Join(dir, "b")); err != nil {
		t.Fatal(err)
	}
	changes := rows(t, dir, false)
	if err := Discard(ctx, dir, changes); err != nil {
		t.Fatal(err)
	}
	if err := Discard(ctx, dir, changes); err == nil {
		t.Fatal("accepted stale rows")
	}
	for path, want := range map[string]string{"a": "index", "b": "keep"} {
		if got, err := os.ReadFile(filepath.Join(dir, path)); err != nil || string(got) != want {
			t.Fatalf("restored %s: %q %v", path, got, err)
		}
	}
	write("a", "later")
	staged := rows(t, dir, true)
	if err := CommitStaged(ctx, dir, "  \n  ", staged); err == nil {
		t.Fatal("accepted empty message")
	}
	if err := CommitStaged(ctx, dir, "commit index", staged); err != nil {
		t.Fatal(err)
	}
	before, after, err := Compare(ctx, dir, Change{Path: "a", Status: "M"})
	if err != nil || before != "index" || after != "later" || len(rows(t, dir, true)) != 0 {
		t.Fatalf("unexpected work tree after commit: %q -> %q %v", before, after, err)
	}
}

func TestUnstageRename(t *testing.T) {
	dir, git, write := repository(t)
	write("src/old", "base")
	git("add", ".")
	git("commit", "-m", "base")
	git("mv", "src/old", "src/new")
	write("src/new", "changed after rename")
	root := filepath.Join(dir, "src")
	staged := rows(t, root, true)
	if err := Unstage(t.Context(), root, staged); err != nil {
		t.Fatal(err)
	}
	if len(rows(t, root, true)) != 0 || len(rows(t, root, false)) != 2 {
		t.Fatal("did not unstage both sides of rename")
	}
	if data, err := os.ReadFile(filepath.Join(root, "new")); err != nil || string(data) != "changed after rename" {
		t.Fatalf("modified renamed file: %q %v", data, err)
	}
}

func TestStageAndCommitRename(t *testing.T) {
	dir, git, write := repository(t)
	ctx := t.Context()
	write("old", "base")
	git("add", ".")
	git("commit", "-m", "base")
	if err := os.Rename(filepath.Join(dir, "old"), filepath.Join(dir, "new")); err != nil {
		t.Fatal(err)
	}
	git("add", "-N", "new")
	changes := rows(t, dir, false)
	if len(changes) != 1 || changes[0].OldPath != "old" {
		t.Fatalf("missing rename: %+v", changes)
	}
	if err := StageAndCommit(ctx, dir, "rename", changes); err != nil {
		t.Fatal(err)
	}
	if s, err := Read(ctx, dir); err != nil || len(s.Changes) > 0 {
		t.Fatalf("incomplete rename: %+v %v", s, err)
	}
}

func TestCommitRejectsHiddenAndAdditionalEntries(t *testing.T) {
	dir, git, write := repository(t)
	ctx := t.Context()
	git("config", "diff.relative", "true")
	write("src/a", "one")
	write("outside", "two")
	root := filepath.Join(dir, "src")
	git("add", "outside")
	if err := StageAndCommit(ctx, root, "should fail", rows(t, root, false)); !errors.Is(err, errIndexChanged) {
		t.Fatalf("accepted hidden entries: %v", err)
	}
	if len(rows(t, root, true)) != 0 {
		t.Fatal("staged files before checking hidden entries")
	}
	git("add", "src/a")
	staged := rows(t, root, true)
	if err := CommitStaged(ctx, root, "should fail", staged); !errors.Is(err, errIndexChanged) {
		t.Fatalf("accepted parent entries: %v", err)
	}
	git("reset", "--", "outside")
	write("src/b", "later")
	git("add", "src/b")
	if err := CommitStaged(ctx, root, "should fail", staged); !errors.Is(err, errIndexChanged) {
		t.Fatalf("accepted additional staged files: %v", err)
	}
	git("reset", "--", "src/b")
	if err := CommitStaged(ctx, root, "ok", staged); err != nil {
		t.Fatal(err)
	}
}

func TestIndexRejectsInvalidPathsAndFilters(t *testing.T) {
	dir, git, write := repository(t)
	ctx := t.Context()
	write(".gitattributes", "a filter=guard\n")
	write("a", "base")
	git("add", ".")
	git("commit", "-m", "base")
	git("config", "filter.guard.clean", "touch invoked && cat")
	git("config", "filter.guard.smudge", "touch invoked && cat")
	write("a", "keep")
	filtered := rows(t, dir, false)
	if err := Stage(ctx, dir, filtered); err == nil {
		t.Fatal("staged filtered file")
	}
	write(".gitattributes", "")
	if err := Discard(ctx, dir, filtered); err == nil {
		t.Fatal("restored filtered content without smudging")
	}
	if _, err := os.Stat(filepath.Join(dir, "invoked")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("filter invoked: %v", err)
	}
	for _, path := range []string{"", ".", ".git/config", "../outside", "/absolute", "a\x00b", "a/../b"} {
		if err := Stage(ctx, dir, []Change{{Path: path, Status: "?"}}); err == nil {
			t.Fatalf("accepted %q", path)
		}
	}
	write("new", "keep")
	if err := Discard(ctx, dir, []Change{{Path: "new", Status: "?"}}); err == nil {
		t.Fatal("accepted untracked file")
	}
	if err := Stage(ctx, dir, []Change{{Path: "new", Status: "?"}}); err != nil {
		t.Fatalf("unrelated filter blocked staging: %v", err)
	}
}

func TestIndexNeverExpandsFileToDirectory(t *testing.T) {
	dir, git, write := repository(t)
	ctx := t.Context()
	write("parent", "original")
	git("add", ".")
	git("commit", "-m", "base")
	if err := os.Remove(filepath.Join(dir, "parent")); err != nil {
		t.Fatal(err)
	}
	write("parent/new", "new file")
	for _, ch := range rows(t, dir, false) {
		if err := Stage(ctx, dir, []Change{ch}); err == nil {
			t.Fatalf("staging %s would include another file", ch.Path)
		}
	}
	if staged := rows(t, dir, true); len(staged) != 0 {
		t.Fatalf("unexpected staged files: %+v", staged)
	}
}

func TestUnstageRejectsPartialNestedFileReplacement(t *testing.T) {
	dir, git, write := repository(t)
	write("src/item", "original")
	git("add", ".")
	git("commit", "-m", "base")
	if err := os.Remove(filepath.Join(dir, "src", "item")); err != nil {
		t.Fatal(err)
	}
	write("src/item/new", "replacement")
	git("add", "--all")
	staged := rows(t, dir, true)
	if len(staged) != 2 {
		t.Fatalf("expected a deletion and an addition: %+v", staged)
	}
	for _, change := range staged {
		if err := Unstage(t.Context(), dir, []Change{change}); err == nil {
			t.Fatalf("accepted a partial reset of %q", change.Path)
		}
	}
	if got := rows(t, dir, true); !slices.Equal(got, staged) {
		t.Fatalf("index changed: %+v", got)
	}
	if err := Unstage(t.Context(), dir, staged); err != nil {
		t.Fatal(err)
	}
	if got := rows(t, dir, true); len(got) != 0 {
		t.Fatalf("incomplete reset: %+v", got)
	}
}

func TestDiscardRejectsParentSymlink(t *testing.T) {
	dir, git, write := repository(t)
	ctx := t.Context()
	write("src/a", "base")
	write(".gitignore", "/src\n")
	git("add", "-f", ".")
	git("commit", "-m", "base")
	if err := os.Rename(filepath.Join(dir, "src"), filepath.Join(dir, "moved")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("moved", filepath.Join(dir, "src")); err != nil {
		t.Skip(err)
	}
	if err := Discard(ctx, dir, []Change{{Path: "src/a", Status: "D"}}); err == nil {
		t.Fatal("replaced an ignored symlink while restoring a tracked child")
	}
	if link, err := os.Readlink(filepath.Join(dir, "src")); err != nil || link != "moved" {
		t.Fatalf("damaged symlink: %q %v", link, err)
	}
}

func TestSmartCommitSafety(t *testing.T) {
	dir, git, write := repository(t)
	ctx := t.Context()
	write("a", "one")
	git("config", "commit.gpgSign", "true")
	if err := StageAndCommit(ctx, dir, "signed", rows(t, dir, false)); err == nil {
		t.Fatal("bypassed required signing")
	}
	git("config", "commit.gpgSign", "false")
	if err := StageAndCommit(ctx, dir, "conflicts", []Change{{Path: "a", Status: "U"}}); err == nil {
		t.Fatal("accepted conflict")
	}
	if staged := rows(t, dir, true); len(staged) != 0 {
		t.Fatalf("staged before preflight: %+v", staged)
	}
	t.Setenv("GIT_AUTHOR_NAME", "")
	if err := StageAndCommit(ctx, dir, "missing identity", rows(t, dir, false)); err == nil {
		t.Fatal("expected missing author identity")
	}
	if staged := rows(t, dir, true); len(staged) != 1 {
		t.Fatalf("lost staged contents after failed commit: %+v", staged)
	}
}
