package gitview

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func gitOutput(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.CommandContext(t.Context(), "git", args...)
	cmd.Dir = dir
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("%q: %v", args, err)
	}
	return strings.TrimSpace(string(out))
}

func TestBlameCommittedAndUncommittedLines(t *testing.T) {
	root, git, write := repository(t)
	write("sample.txt", "first\nsecond\nthird\n")
	git("add", "sample.txt")
	git("commit", "-m", "initial commit")
	firstHash := gitOutput(t, root, "rev-parse", "HEAD")

	write("sample.txt", "first\nsecond updated\nthird\n")
	git("add", "sample.txt")
	git("commit", "-m", "update second line")
	secondHash := gitOutput(t, root, "rev-parse", "HEAD")

	// Virtual working-tree content edits line 3 and appends line 4 without saving.
	content := "first\nsecond updated\nthird edited\nfourth new\n"
	res, err := Blame(t.Context(), root, "sample.txt", content)
	if err != nil {
		t.Fatalf("Blame failed: %v", err)
	}
	if len(res.Lines) != 4 {
		t.Fatalf("got %d lines, want 4", len(res.Lines))
	}

	c0 := res.CommitAt(0)
	if c0 == nil || c0.Hash != firstHash || c0.Subject != "initial commit" || c0.Author != "MTE tests" {
		t.Fatalf("unexpected line 0 blame: %+v", c0)
	}
	if c0.PreviousHash != "" || c0.Filename != "sample.txt" {
		t.Fatalf("unexpected line 0 provenance: %+v", c0)
	}
	if c0.Date.IsZero() {
		t.Fatal("expected non-zero author date")
	}

	c1 := res.CommitAt(1)
	if c1 == nil || c1.Hash != secondHash || c1.Subject != "update second line" {
		t.Fatalf("unexpected line 1 blame: %+v", c1)
	}
	if c1.PreviousHash != firstHash || c1.PreviousPath != "sample.txt" {
		t.Fatalf("unexpected line 1 parent: %+v", c1)
	}

	// Uncommitted edited and added lines must be nil.
	if res.CommitAt(2) != nil {
		t.Fatalf("expected uncommitted line 2 to be nil, got %+v", res.CommitAt(2))
	}
	if res.CommitAt(3) != nil {
		t.Fatalf("expected uncommitted line 3 to be nil, got %+v", res.CommitAt(3))
	}
	// Trailing empty line past final newline is out of range -> nil.
	if res.CommitAt(4) != nil || res.CommitAt(-1) != nil {
		t.Fatal("expected out-of-range lines to be nil")
	}
}

func TestBlameSubfolderAndStagedChanges(t *testing.T) {
	root, git, write := repository(t)
	sub := filepath.Join(root, "sub")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	write("sub/file.txt", "alpha\nbeta\n")
	git("add", "sub/file.txt")
	git("commit", "-m", "add sub file")

	// Stage a modification without committing it.
	write("sub/file.txt", "alpha\nbeta staged\n")
	git("add", "sub/file.txt")

	res, err := Blame(t.Context(), sub, "file.txt", "alpha\nbeta staged\n")
	if err != nil {
		t.Fatalf("Blame in subfolder failed: %v", err)
	}
	if c := res.CommitAt(0); c == nil || c.Subject != "add sub file" || c.Filename != "file.txt" {
		t.Fatalf("unexpected subfolder line 0 blame: %+v", c)
	}
	if c := res.CommitAt(1); c != nil {
		t.Fatalf("expected staged-but-uncommitted line to be nil, got %+v", c)
	}
}

func TestBlameEmptyAndUntracked(t *testing.T) {
	root, git, write := repository(t)
	write("a.txt", "hi\n")
	git("add", "a.txt")
	git("commit", "-m", "init")

	res, err := Blame(t.Context(), root, "a.txt", "")
	if err != nil || len(res.Lines) != 0 {
		t.Fatalf("empty content blame = (%+v, %v)", res, err)
	}

	write("untracked.txt", "hello\n")
	if _, err := Blame(t.Context(), root, "untracked.txt", "hello\n"); err == nil {
		t.Fatal("expected error for untracked file")
	}
}

func TestParseBlamePorcelainSharedCommitAndUncommitted(t *testing.T) {
	h1 := strings.Repeat("a", 40)
	h0 := strings.Repeat("0", 40)
	raw := strings.Join([]string{
		h1 + " 1 1 2",
		"author ml",
		"author-mail <ml@example.com>",
		"author-time 1700000000",
		"author-tz +0800",
		"summary feat: hello",
		"filename dir/app.go",
		"\tline one",
		h1 + " 2 2",
		"\tline two",
		h0 + " 3 3 1",
		"author Not Committed Yet",
		"author-mail <not.committed.yet>",
		"author-time 1700000100",
		"summary Version of dir/app.go from index",
		"filename dir/app.go",
		"\tline three",
	}, "\n") + "\n"

	res := parseBlamePorcelain(raw, "dir/")
	if len(res.Lines) != 3 {
		t.Fatalf("got %d lines, want 3", len(res.Lines))
	}
	if res.CommitAt(0) == nil || res.CommitAt(0) != res.CommitAt(1) {
		t.Fatalf("expected shared commit pointer for lines 0 and 1: %+v vs %+v", res.CommitAt(0), res.CommitAt(1))
	}
	if res.CommitAt(0).Author != "ml" || res.CommitAt(0).Email != "ml@example.com" ||
		res.CommitAt(0).Subject != "feat: hello" || res.CommitAt(0).Filename != "app.go" ||
		!res.CommitAt(0).Date.Equal(time.Unix(1700000000, 0)) {
		t.Fatalf("unexpected parsed commit: %+v", res.CommitAt(0))
	}
	if res.CommitAt(2) != nil {
		t.Fatalf("expected uncommitted line 2 to be nil, got %+v", res.CommitAt(2))
	}
}

func TestBlameTargetMultiAndNestedRepos(t *testing.T) {
	workspace := t.TempDir()
	if _, _, ok := BlameTarget(filepath.Join(workspace, "plain.txt")); ok {
		t.Fatal("expected non-repo file to return ok=false")
	}

	outer, _, writeOuter := repository(t)
	writeOuter("outer.txt", "a\n")
	inner := filepath.Join(outer, "nested")
	if err := os.MkdirAll(filepath.Join(inner, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	innerFile := filepath.Join(inner, "pkg", "inner.txt")
	if err := os.MkdirAll(filepath.Dir(innerFile), 0o755); err != nil {
		t.Fatal(err)
	}

	gotRoot, gotRel, ok := BlameTarget(filepath.Join(outer, "outer.txt"))
	if !ok || gotRoot != outer || gotRel != "outer.txt" {
		t.Fatalf("outer BlameTarget = (%q, %q, %v)", gotRoot, gotRel, ok)
	}
	gotRoot, gotRel, ok = BlameTarget(innerFile)
	if !ok || gotRoot != inner || gotRel != "pkg/inner.txt" {
		t.Fatalf("nested BlameTarget = (%q, %q, %v)", gotRoot, gotRel, ok)
	}
	if _, _, ok := BlameTarget(filepath.Join(outer, ".git", "config")); ok {
		t.Fatal("expected file inside .git to return ok=false")
	}
}
