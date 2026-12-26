package gitview

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func repository(t *testing.T) (string, func(...string), func(string, string)) {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git unavailable")
	}
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	dir := t.TempDir()
	git := func(args ...string) {
		t.Helper()
		cmd := exec.CommandContext(t.Context(), "git", args...)
		cmd.Dir = dir
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("%q: %s %v", args, out, err)
		}
	}
	write := func(name, text string) {
		t.Helper()
		path := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0644); err != nil {
			t.Fatal(err)
		}
	}
	git("init", "-b", "main")
	git("config", "user.email", "test@example.invalid")
	git("config", "user.name", "MTE tests")
	return dir, git, write
}

func TestGitMetadataLineEndings(t *testing.T) {
	for _, eol := range []string{"\n", "\r\n"} {
		for _, prefix := range []string{"", "pkg/src/", "with\r\nnewline/"} {
			dir, ok := parseWorktreePrefix([]byte(prefix + eol + "true" + eol))
			if !ok || dir != prefix {
				t.Errorf("prefix %q with %q: got %q, %v", prefix, eol, dir, ok)
			}
		}
		if _, ok := parseWorktreePrefix([]byte(eol + "false" + eol)); ok {
			t.Errorf("accepted non-working tree with %q", eol)
		}
		if got := gitLines([]byte("main" + eol + "topic/本地" + eol)); got != "main\ntopic/本地" {
			t.Errorf("branch names with %q: %q", eol, got)
		}
	}
}

func TestNestedGitPathAndCRLF(t *testing.T) {
	dir, git, write := repository(t)
	ctx := t.Context()
	git("config", "core.autocrlf", "true")
	write("src/目录/a.txt", "first\r\n")
	git("add", ".")
	git("commit", "-m", "base")
	write("src/目录/a.txt", "second\r\n")
	root := filepath.Join(dir, "src")
	changes := rows(t, root, false)
	if len(changes) != 1 || changes[0].Path != "目录/a.txt" {
		t.Fatalf("worktree paths: %+v", changes)
	}
	before, after, err := Compare(ctx, root, changes[0])
	if err != nil || before != "first\n" || after != "second\r\n" {
		t.Fatalf("index vs disk: %q -> %q, %v", before, after, err)
	}
	if err := Stage(ctx, root, changes); err != nil {
		t.Fatal(err)
	}
	staged := rows(t, root, true)
	if len(staged) != 1 || staged[0].Path != "目录/a.txt" {
		t.Fatalf("index paths: %+v", staged)
	}
	before, after, err = Compare(ctx, root, staged[0])
	if err != nil || before != "first\n" || after != "second\n" {
		t.Fatalf("HEAD vs index: %q -> %q, %v", before, after, err)
	}
}

func TestReadCompare(t *testing.T) {
	dir, git, write := repository(t)
	write("src/original", "first\n")
	write("src/gone", "delete me")
	write("src/文件 1", "base")
	git("add", ".")
	s, err := Read(t.Context(), dir)
	if err != nil || s.Branch != "main" || len(s.Changes) != 3 {
		t.Fatalf("unborn branch: %+v, %v", s, err)
	}
	git("commit", "-m", "base")
	git("mv", "src/original", "src/renamed")
	write("src/added", "new")
	write("src/文件 1", "index")
	git("add", ".")
	write("src/renamed", "changed after rename")
	write("src/文件 1", "disk")
	write("src/-new", "untracked")
	write("outside", "not visible")
	if err := os.Remove(filepath.Join(dir, "src", "gone")); err != nil {
		t.Fatal(err)
	}

	want := map[Change][2]string{
		{Path: "renamed", OldPath: "original", Staged: true, Status: "R"}: {"first\n", "first\n"},
		{Path: "renamed", Status: "M"}:                                    {"first\n", "changed after rename"},
		{Path: "文件 1", Staged: true, Status: "M"}:                         {"base", "index"},
		{Path: "文件 1", Status: "M"}:                                       {"index", "disk"},
		{Path: "-new", Status: "?"}:                                       {"", "untracked"},
		{Path: "added", Staged: true, Status: "A"}:                        {"", "new"},
		{Path: "gone", Status: "D"}:                                       {"delete me", ""},
	}
	root := filepath.Join(dir, "src")
	s, err = Read(t.Context(), root)
	if err != nil || s.Branch != "main" {
		t.Fatalf("status: %+v, %v", s, err)
	}
	for _, c := range s.Changes {
		pair, ok := want[c]
		if !ok {
			t.Fatalf("unexpected change: %+v", c)
		}
		before, after, err := Compare(t.Context(), root, c)
		if err != nil || before != pair[0] || after != pair[1] {
			t.Errorf("%+v: %q -> %q, %v", c, before, after, err)
		}
		delete(want, c)
	}
	if len(want) != 0 {
		t.Errorf("missing entries: %+v", want)
	}
}

func TestReadDisablesFilters(t *testing.T) {
	dir, git, write := repository(t)
	write(".gitattributes", "a filter=guard")
	write("a", "one")
	git("add", ".")
	git("commit", "-m", "base")
	git("config", "filter.guard.clean", "touch invoked && cat")
	git("config", "filter.guard.required", "true")
	write("a", "two")
	s, err := Read(t.Context(), dir)
	if err != nil || len(s.Changes) != 1 || s.Changes[0].Status != "M" {
		t.Fatalf("status: %+v, %v", s, err)
	}
	if _, err := os.Stat(filepath.Join(dir, "invoked")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("filter was invoked: %v", err)
	}
}

func TestConflict(t *testing.T) {
	dir, git, write := repository(t)
	write("a", "base\n")
	git("add", ".")
	git("commit", "-m", "base")
	git("checkout", "-b", "other")
	write("a", "incoming\n")
	git("commit", "-am", "other")
	git("checkout", "main")
	write("a", "local\n")
	git("commit", "-am", "local")
	cmd := exec.CommandContext(t.Context(), "git", "merge", "other")
	cmd.Dir = dir
	if err := cmd.Run(); err == nil {
		t.Fatal("expected conflict")
	}
	s, err := Read(t.Context(), dir)
	if err != nil || len(s.Changes) != 1 || s.Changes[0].Status != "U" {
		t.Fatalf("status: %+v, %v", s, err)
	}
	before, after, err := Compare(t.Context(), dir, s.Changes[0])
	if err != nil || before != "local\n" || !strings.Contains(after, "<<<<<<<") {
		t.Fatalf("conflict: %q -> %q, %v", before, after, err)
	}
}

func TestLimits(t *testing.T) {
	dir, git, write := repository(t)
	write("binary", "text\x00more")
	write("invalid", "\xff")
	write("large", strings.Repeat("x", maxBytes+1))
	write("nested/a", "test")
	git("add", "large")
	for _, p := range []string{"binary", "invalid", "large", ".git/config", "nested/../nested/a", "/etc/passwd"} {
		if _, _, err := Compare(t.Context(), dir, Change{Path: p, Status: "?"}); err == nil {
			t.Errorf("accepted %q", p)
		}
	}
	t.Run("symlinks", func(t *testing.T) {
		if err := os.Symlink("nested", filepath.Join(dir, "link")); err != nil {
			t.Skip(err)
		}
		for _, p := range []string{"link", "link/a"} {
			if _, _, err := Compare(t.Context(), dir, Change{Path: p, Status: "?"}); err == nil {
				t.Errorf("accepted %q", p)
			}
		}
	})
	if _, _, err := Compare(t.Context(), dir, Change{Path: "large", Status: "A", Staged: true}); err == nil {
		t.Error("accepted large index blob")
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := Read(ctx, dir); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled read: %v", err)
	}
	if _, err := Read(t.Context(), t.TempDir()); !errors.Is(err, ErrNotRepository) {
		t.Fatalf("non-repository: %v", err)
	}
}

func TestPreviewBytes(t *testing.T) {
	dir, git, write := repository(t)
	ctx := t.Context()
	headBin := "\x89PNG\r\n\x1a\n\x00head\xff"
	indexBin := "\x89PNG\r\n\x1a\n\x00index\xff"
	workBin := "\x89PNG\r\n\x1a\n\x00work\xff"
	untrackedBin := "\x89PNG\r\n\x1a\n\x00new\xff"

	write("img.png", headBin)
	write("deleted-work.png", headBin)
	write("deleted-staged.png", headBin)
	git("add", ".")
	git("commit", "-m", "base")

	write("img.png", indexBin)
	git("add", "img.png")
	write("img.png", workBin)
	write("untracked.png", untrackedBin)
	if err := os.Remove(filepath.Join(dir, "deleted-work.png")); err != nil {
		t.Fatal(err)
	}
	git("rm", "deleted-staged.png")

	for _, tc := range []struct {
		name string
		ch   Change
		want string
	}{
		{"untracked", Change{Path: "untracked.png", Status: "?"}, untrackedBin},
		{"modified worktree", Change{Path: "img.png", Status: "M"}, workBin},
		{"modified staged", Change{Path: "img.png", Status: "M", Staged: true}, indexBin},
		{"deleted worktree", Change{Path: "deleted-work.png", Status: "D"}, headBin},
		{"deleted staged", Change{Path: "deleted-staged.png", Status: "D", Staged: true}, headBin},
	} {
		got, err := PreviewBytes(ctx, dir, tc.ch)
		if err != nil || string(got) != tc.want {
			t.Errorf("%s: got %q, %v; want %q", tc.name, got, err, tc.want)
		}
	}

	// Unmerged modify/delete conflict absent on disk falls back to conflict stage.
	git("commit", "-am", "main-change")
	git("checkout", "-b", "other", "HEAD~1")
	write("conflict.png", indexBin)
	git("add", "conflict.png")
	git("commit", "-m", "other-add")
	git("checkout", "main")
	write("conflict.png", workBin)
	git("add", "conflict.png")
	git("commit", "-m", "main-add")
	cmd := exec.CommandContext(ctx, "git", "merge", "other")
	cmd.Dir = dir
	if err := cmd.Run(); err == nil {
		t.Fatal("expected binary merge conflict")
	}
	if err := os.Remove(filepath.Join(dir, "conflict.png")); err != nil {
		t.Fatal(err)
	}
	got, err := PreviewBytes(ctx, dir, Change{Path: "conflict.png", Status: "U"})
	if err != nil || string(got) != workBin {
		t.Fatalf("conflict fallback: got %q, %v; want %q", got, err, workBin)
	}

	// Large image previews are allowed, while path checks still apply.
	largeImg := strings.Repeat("\x00", maxBytes+1)
	write("large.png", largeImg)
	if got, err := PreviewBytes(ctx, dir, Change{Path: "large.png", Status: "?"}); err != nil || len(got) != len(largeImg) {
		t.Fatalf("large image preview: got len=%d, %v; want %d", len(got), err, len(largeImg))
	}
	for _, p := range []string{".git/config", "../outside.png"} {
		if _, err := PreviewBytes(ctx, dir, Change{Path: p, Status: "?"}); err == nil {
			t.Errorf("accepted %q", p)
		}
	}
}

func TestIsRebasingBoundsGitDirFile(t *testing.T) {
	// Valid worktree .git pointer file still detects rebase-merge.
	realGitDir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(realGitDir, "rebase-merge"), 0o755); err != nil {
		t.Fatal(err)
	}
	validRoot := t.TempDir()
	if err := os.WriteFile(filepath.Join(validRoot, ".git"), []byte("gitdir: "+realGitDir+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if !isRebasing(validRoot) {
		t.Fatal("valid .git worktree pointer file should report rebasing=true")
	}

	// Oversized .git pointer file must be rejected without reading unbounded bytes.
	oversizedRoot := t.TempDir()
	payload := "gitdir: " + realGitDir + "\n" + strings.Repeat(" ", maxGitDirFileBytes)
	if err := os.WriteFile(filepath.Join(oversizedRoot, ".git"), []byte(payload), 0o644); err != nil {
		t.Fatal(err)
	}
	if isRebasing(oversizedRoot) {
		t.Fatal("oversized .git pointer file must return rebasing=false")
	}
}
